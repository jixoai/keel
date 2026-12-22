package harnessapi

// Durable Stop API (change: keel-durable-run-lifecycle, design 5.1).
//
// One store transaction performs the whole stop (epoch, target locks, attempts,
// run_cancels, events). The HTTP layer adds only the three things that cannot
// live in the store transaction:
//
//   - route/scope validation (the path id is the scope resource);
//   - a bounded wait for exact local attempts (remote targets never wait);
//   - target-scoped decision cancellation (never a session-wide sweep).
//
// statusBefore/statusAfter come from run_cancels (historical); status/terminal
// are re-read from runs. Replaying the same request id returns the same stop id,
// epoch and target identities while refreshing the current fields.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/store"
)

const (
	stopDefaultCancelWait = 5 * time.Second
	stopMaxCancelWait     = 30 * time.Second
)

type stopRouteKind int

const (
	stopRouteSession stopRouteKind = iota
	stopRouteRun
	stopRouteTenant
	stopRouteSubagent
)

type stopRequest struct {
	RequestID string `json:"requestId"`
	// Scope is optional and route-constrained. Empty uses the route default.
	Scope  string `json:"scope,omitempty"`
	Reason string `json:"reason,omitempty"`
	// CancelWaitMs optionally shortens the local-attempt wait for tests/API
	// clients. Zero uses the 5s default; values are clamped to 30s.
	CancelWaitMs int64 `json:"cancelWaitMs,omitempty"`
}

type stopTargetView struct {
	RunID        string  `json:"runId"`
	AttemptID    *string `json:"attemptId,omitempty"`
	StatusBefore string  `json:"statusBefore"`
	StatusAfter  string  `json:"statusAfter"`
	Status       string  `json:"status"`
	Terminal     bool    `json:"terminal"`
}

type stopResponse struct {
	StopID             string           `json:"stopId"`
	Epoch              int64            `json:"epoch"`
	Status             string           `json:"status"`
	AllTerminal        bool             `json:"allTerminal"`
	CancelWaitMs       int64            `json:"cancelWaitMs,omitempty"`
	Targets            []stopTargetView `json:"targets"`
	DecisionsCancelled int              `json:"decisionsCancelled"`
}

// stopSession handles POST /v1/sessions/{id}/stop.
func (s *Server) stopSession(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	sessionID, ok := sessionFrom(w, r)
	if !ok {
		return
	}
	if !s.requireWritableSession(w, r, tenantID, sessionID) {
		return
	}
	var body stopRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.executeStop(w, r, tenantID, stopRouteSession, sessionID, body, nil)
}

// stopRun handles POST /v1/runs/{id}/stop. The run route has no session in its
// path, so the handler resolves the Run's session and applies the same
// session.write relation and freeze guard a session route gets from the matrix.
func (s *Server) stopRun(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	runID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("run id must be a UUID"))
		return
	}
	if s.cfg.Stops == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("run stop is not wired"))
		return
	}
	run, err := s.cfg.Stops.GetRunRecord(r.Context(), tenantID, runID)
	if err != nil {
		if errors.Is(err, store.ErrRunNotFound) || errors.Is(err, store.ErrNotFound) {
			writeErr(w, http.StatusNotFound, errors.New("run not found"))
			return
		}
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if !s.authorizeSessionResource(w, r, tenantID, run.SessionID, "session.write") {
		return
	}
	if !s.requireWritableSession(w, r, tenantID, run.SessionID) {
		return
	}
	var body stopRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.executeStop(w, r, tenantID, stopRouteRun, runID, body, nil)
}

// stopTenant handles POST /v1/tenants/{id}/stop. The path tenant is the scope;
// a mismatch with the authenticated tenant is refused before any write.
func (s *Server) stopTenant(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	pathTenant, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("tenant id must be a UUID"))
		return
	}
	if pathTenant != tenantID {
		writeErrCode(w, http.StatusForbidden, "tenant_mismatch",
			errors.New("the path tenant does not match the authenticated tenant"))
		return
	}
	if s.cfg.Stops == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("tenant stop is not wired"))
		return
	}
	if existence, ok := s.cfg.Stops.(interface {
		TenantExists(context.Context, uuid.UUID) (bool, error)
	}); ok {
		exists, err := existence.TenantExists(r.Context(), tenantID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		if !exists {
			writeErr(w, http.StatusNotFound, errors.New("tenant not found"))
			return
		}
	}
	var body stopRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.executeStop(w, r, tenantID, stopRouteTenant, tenantID, body, nil)
}

// cancelSubagent maps the historical /v1/subagents/{id}/cancel route onto the
// child session's session_subtree stop. The path id is the child, not the
// parent; repeated calls with one requestId return one stop and a different
// child under the same id is a conflict.
func (s *Server) cancelSubagent(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	childID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("sub-agent id must be a UUID"))
		return
	}
	if !s.authorizeSessionResource(w, r, tenantID, childID, "session.write") {
		return
	}
	if !s.requireWritableSession(w, r, tenantID, childID) {
		return
	}
	var body stopRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	found, err := s.isKnownSubagent(r.Context(), tenantID, childID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if !found {
		writeErr(w, http.StatusNotFound, harnessext.ErrSubagentNotFound)
		return
	}
	s.executeStop(w, r, tenantID, stopRouteSubagent, childID, body, func(ctx context.Context, result store.StopResult) {
		if s.cfg.Subagents == nil {
			return
		}
		ids := make([]uuid.UUID, 0, len(result.Targets))
		for _, target := range result.Targets {
			if target.SessionID != uuid.Nil {
				ids = append(ids, target.SessionID)
			}
		}
		s.cfg.Subagents.RecordDuablyStoppedSessions(ctx, tenantID, ids, strings.TrimSpace(body.Reason))
	})
}

func (s *Server) isKnownSubagent(ctx context.Context, tenantID, childID uuid.UUID) (bool, error) {
	if s.cfg.SubagentLinks != nil {
		_, found, err := s.cfg.SubagentLinks.SubagentLink(ctx, tenantID, childID)
		if err != nil {
			return false, err
		}
		if found {
			return true, nil
		}
	}
	// The production stop service is *store.Store, whose spawn-link projection
	// is the restart-safe authority. This keeps the child-only route working in
	// deployments that did not separately wire SubagentLinks.
	if links, ok := s.cfg.Stops.(interface {
		SubagentLink(context.Context, uuid.UUID, uuid.UUID) (store.SubagentLinkRow, bool, error)
	}); ok {
		_, found, err := links.SubagentLink(ctx, tenantID, childID)
		if err != nil {
			return false, err
		}
		if found {
			return true, nil
		}
	}
	if s.cfg.Subagents != nil {
		if record, ok := s.cfg.Subagents.Get(childID); ok && strings.TrimSpace(record.ParentSessionID) != "" {
			return true, nil
		}
	}
	return false, nil
}

func (s *Server) executeStop(w http.ResponseWriter, r *http.Request, tenantID uuid.UUID, route stopRouteKind, resourceID uuid.UUID, body stopRequest, after func(context.Context, store.StopResult)) {
	requestID := strings.TrimSpace(body.RequestID)
	if requestID == "" {
		writeErrCode(w, http.StatusBadRequest, "request_id_required", store.ErrStopRequestIDRequired)
		return
	}
	scope, ok := stopScopeForRoute(route, resourceID, tenantID, body.Scope)
	if !ok {
		writeErrCode(w, http.StatusBadRequest, "scope_route_mismatch",
			fmt.Errorf("%w: scope %q is not allowed on this route", store.ErrStopRouteMismatch, body.Scope))
		return
	}
	if s.cfg.Stops == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("stop is not wired"))
		return
	}
	reason := strings.TrimSpace(body.Reason)
	begin := store.BeginStopRequest{
		TenantID: tenantID, RequestID: requestID, Scope: scope, Reason: reason,
	}
	result, err := s.cfg.Stops.BeginStop(r.Context(), begin)
	if err != nil {
		writeStopError(w, err)
		return
	}

	waitWindow := stopDefaultCancelWait
	if body.CancelWaitMs > 0 {
		waitWindow = time.Duration(body.CancelWaitMs) * time.Millisecond
		if waitWindow > stopMaxCancelWait {
			waitWindow = stopMaxCancelWait
		}
	}

	// Only exact local attempts are awaited. A remote target is a current 202
	// immediately; waiting on a session or a run id would be a guess.
	if s.cfg.StopLocal != nil {
		locals := make([]store.StopTarget, 0)
		for _, target := range result.Targets {
			if target.Status != store.RunStatusCanceling || target.AttemptID == nil ||
				target.SessionID == uuid.Nil {
				continue
			}
			if s.cfg.StopLocal.CancelAttempt(tenantID, target.SessionID, target.RunID, *target.AttemptID) {
				locals = append(locals, target)
			}
		}
		if len(locals) > 0 {
			waitCtx, cancel := context.WithTimeout(r.Context(), waitWindow)
			var wg sync.WaitGroup
			for _, target := range locals {
				target := target
				wg.Add(1)
				go func() {
					defer wg.Done()
					s.cfg.StopLocal.WaitAttempt(waitCtx, tenantID, target.SessionID, target.RunID, *target.AttemptID)
				}()
			}
			wg.Wait()
			cancel()
			// Replaying our own request refreshes status/terminal from runs while
			// preserving the historical statusBefore/statusAfter and identity.
			if refreshed, replayErr := s.cfg.Stops.BeginStop(r.Context(), begin); replayErr == nil {
				result = refreshed
			}
		}
	}

	// Decisions are cancelled per target Run/Attempt, never session-wide: a
	// newer Run in the same session keeps its open approval.
	decisionsCancelled := 0
	if s.cfg.Decisions != nil {
		bySession := make(map[uuid.UUID][]harnessext.DecisionCancelTarget)
		allTargets := make([]harnessext.DecisionCancelTarget, 0, len(result.Targets))
		for _, target := range result.Targets {
			if target.SessionID == uuid.Nil {
				continue
			}
			decisionTarget := harnessext.DecisionCancelTarget{
				RunID: target.RunID.String(), Terminal: target.Terminal,
			}
			if target.AttemptID != nil {
				decisionTarget.AttemptID = target.AttemptID.String()
			}
			bySession[target.SessionID] = append(bySession[target.SessionID], decisionTarget)
			allTargets = append(allTargets, decisionTarget)
		}
		reason := "run stop"
		for sessionID, targets := range bySession {
			decisionsCancelled += s.cfg.Decisions.CancelTargets(r.Context(), tenantID, sessionID, targets, reason)
		}
		// A guardian/elicitation decision may be opened on the parent session
		// while attributed to the child Run. Cancel by the same target Run ids
		// there too; the matcher never falls back to a session-wide sweep.
		if links, ok := s.cfg.Stops.(interface {
			SubagentLink(context.Context, uuid.UUID, uuid.UUID) (store.SubagentLinkRow, bool, error)
		}); ok {
			seenParents := make(map[uuid.UUID]struct{})
			for sessionID := range bySession {
				link, found, err := links.SubagentLink(r.Context(), tenantID, sessionID)
				if err != nil {
					s.cfg.Logger.Warn("stop: resolve sub-agent parent for decisions",
						"session_id", sessionID, "err", err)
					continue
				}
				if !found || link.ParentSessionID == uuid.Nil || link.ParentSessionID == sessionID {
					continue
				}
				if _, seen := seenParents[link.ParentSessionID]; seen {
					continue
				}
				seenParents[link.ParentSessionID] = struct{}{}
				decisionsCancelled += s.cfg.Decisions.CancelTargets(
					r.Context(), tenantID, link.ParentSessionID, allTargets, reason)
			}
		}
	}
	if after != nil {
		after(r.Context(), result)
	}
	// A durable stop closes the sessions in its scope: notify the hosting
	// process once per unique session id. That covers non-terminal targets and
	// sessions whose only Runs are already terminal (empty targets, but a
	// pending BrowserPort needs_human lease renewal may still exist); a 409
	// conflict, scope mismatch or scope with no Run at all never notifies. The
	// sub-agent cancel route also names its child session: when that route
	// settled any target or has terminal Runs in scope, the child is notified
	// even if its own Run was not among the targets.
	if s.cfg.StopRenewals != nil && (len(result.Targets) > 0 || len(result.ScopeSessions) > 0) {
		seen := make(map[uuid.UUID]struct{}, len(result.Targets)+len(result.ScopeSessions)+1)
		notify := func(sessionID uuid.UUID) {
			if sessionID == uuid.Nil {
				return
			}
			if _, duplicate := seen[sessionID]; duplicate {
				return
			}
			seen[sessionID] = struct{}{}
			s.cfg.StopRenewals(tenantID.String(), sessionID.String())
		}
		for _, target := range result.Targets {
			notify(target.SessionID)
		}
		for _, sessionID := range result.ScopeSessions {
			notify(sessionID)
		}
		if route == stopRouteSubagent {
			notify(resourceID)
		}
	}

	// A zero-target batch (already terminal, or a scope with no native Run) is
	// an explicit no-op: 200/canceled/allTerminal with an empty targets array.
	// The client must not read it as "a run was stopped"; external sessions are
	// refused earlier with 409.
	allTerminal := true
	for _, target := range result.Targets {
		if !target.Terminal {
			allTerminal = false
			break
		}
	}
	status := "canceling"
	if allTerminal {
		status = "canceled"
	}
	targets := make([]stopTargetView, 0, len(result.Targets))
	for _, target := range result.Targets {
		view := stopTargetView{
			RunID: target.RunID.String(), StatusBefore: target.StatusBefore,
			StatusAfter: target.StatusAfter, Status: target.Status, Terminal: target.Terminal,
		}
		if target.AttemptID != nil {
			attemptID := target.AttemptID.String()
			view.AttemptID = &attemptID
		}
		targets = append(targets, view)
	}
	response := stopResponse{
		StopID: result.StopID.String(), Epoch: result.Epoch, Status: status,
		AllTerminal: allTerminal, Targets: targets, DecisionsCancelled: decisionsCancelled,
	}
	code := http.StatusOK
	if !allTerminal {
		code = http.StatusAccepted
		response.CancelWaitMs = waitWindow.Milliseconds()
	}
	writeJSON(w, code, response)
}

// stopScopeForRoute enforces the fixed route/scope table. The path id is the
// scope resource for every route; the subagent route is always the child's
// session_subtree.
func stopScopeForRoute(route stopRouteKind, resourceID, tenantID uuid.UUID, rawScope string) (store.StopScope, bool) {
	scope := strings.TrimSpace(rawScope)
	switch route {
	case stopRouteSession:
		if scope == "" {
			scope = store.StopScopeSessionSubtree
		}
		if scope != store.StopScopeSession && scope != store.StopScopeSessionSubtree {
			return store.StopScope{}, false
		}
		return store.StopScope{Kind: scope, Route: "session", ResourceID: resourceID, SessionID: &resourceID}, true
	case stopRouteRun:
		if scope == "" {
			scope = store.StopScopeRun
		}
		if scope != store.StopScopeRun && scope != store.StopScopeRootRun {
			return store.StopScope{}, false
		}
		return store.StopScope{Kind: scope, Route: "run", ResourceID: resourceID, RunID: &resourceID}, true
	case stopRouteTenant:
		if scope != "" && scope != store.StopScopeTenant {
			return store.StopScope{}, false
		}
		return store.StopScope{Kind: store.StopScopeTenant, Route: "tenant", ResourceID: tenantID}, true
	case stopRouteSubagent:
		if scope != "" && scope != store.StopScopeSessionSubtree {
			return store.StopScope{}, false
		}
		return store.StopScope{Kind: store.StopScopeSessionSubtree, Route: "subagent", ResourceID: resourceID, SessionID: &resourceID}, true
	}
	return store.StopScope{}, false
}

func writeStopError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrStopRequestIDRequired):
		writeErrCode(w, http.StatusBadRequest, "request_id_required", err)
	case errors.Is(err, store.ErrStopRouteMismatch), errors.Is(err, store.ErrInvalidStopScope):
		writeErrCode(w, http.StatusBadRequest, "scope_route_mismatch", err)
	case errors.Is(err, store.ErrStopScopeNotFound):
		writeErr(w, http.StatusNotFound, errors.New("stop scope not found"))
	case errors.Is(err, store.ErrExternalSession):
		writeErrCode(w, http.StatusConflict, "external_session",
			errors.New("session is owned by an external backend; there is no native run to stop"))
	case errors.Is(err, store.ErrLineageTooDeep):
		writeErrCode(w, http.StatusBadRequest, "lineage_too_deep", err)
	case errors.Is(err, store.ErrStopRequestConflict):
		writeErrCode(w, http.StatusConflict, "stop_request_conflict", err)
	default:
		writeErr(w, http.StatusInternalServerError, err)
	}
}
