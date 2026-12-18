package harnessapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/collab"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/logsafe"
	"github.com/jixoai/keel/internal/placement"
	"github.com/jixoai/keel/internal/pluginassembly"
	"github.com/jixoai/keel/internal/store"
)

// Extension query/control plane: plugins, triggers and sub-agents. Reads are
// tenant-scoped; writes go through the same authentication middleware as every
// other route.

func (s *Server) listPlugins(w http.ResponseWriter, r *http.Request) {
	if _, ok := tenantFrom(w, r); !ok {
		return
	}
	if s.cfg.Plugins == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("plugins are not wired"))
		return
	}
	snapshot := s.cfg.Plugins.Snapshot()
	body := map[string]any{
		"generation": snapshot.Generation,
		"plugins":    snapshot.Plugins,
		"hooks":      snapshot.Hooks,
		"tools":      snapshot.Tools,
	}
	if s.cfg.Hooks != nil {
		body["hookStats"] = s.cfg.Hooks.Stats()
	}
	if static := s.staticPluginStatuses(); static != nil {
		body["static"] = static
	}
	writeJSON(w, http.StatusOK, body)
}

// staticPluginStatuses is the process-plugin assembly projection shared by the
// managed inventory (GET /v1/plugins) and the compiled-in snapshot.
func (s *Server) staticPluginStatuses() []pluginassembly.Status {
	if s.cfg.StaticPlugins == nil {
		return nil
	}
	return s.cfg.StaticPlugins()
}

func (s *Server) listTriggers(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	if s.cfg.Triggers == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("triggers are not wired"))
		return
	}
	// The engine is process-wide; the list is the caller tenant's slice. A
	// preview of another tenant's prompts/audit was the cross-tenant read this
	// route used to leak.
	writeJSON(w, http.StatusOK, map[string]any{"triggers": s.cfg.Triggers.ListForTenant(tenantID)})
}

// fireTriggerRequest is the manual/webhook fire body.
type fireTriggerRequest struct {
	IdempotencyKey string `json:"idempotencyKey"`
	Reason         string `json:"reason"`
}

func (s *Server) fireTrigger(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	triggerID := r.PathValue("id")
	if triggerID == "" {
		writeErr(w, http.StatusBadRequest, errors.New("trigger id is required"))
		return
	}
	if s.cfg.Triggers == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("triggers are not wired"))
		return
	}
	// Read the raw body once: the HMAC signature covers the exact bytes, so
	// decoding them and re-marshalling would break every valid signature.
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, s.cfg.MaxBody))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	var body fireTriggerRequest
	if len(bytes.TrimSpace(raw)) != 0 {
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&body); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	key := body.IdempotencyKey
	if key == "" {
		key = r.Header.Get("Idempotency-Key")
	}
	reason := body.Reason
	// A signed request is a webhook delivery even when the sender does not set
	// the convenience header, and a signature cannot be downgraded by a body
	// that says "manual": the signature headers are the selector.
	if r.Header.Get("X-Keel-Webhook") == "1" ||
		r.Header.Get("X-Keel-Signature") != "" ||
		r.Header.Get("X-Keel-Timestamp") != "" {
		reason = "webhook"
	} else if reason == "" {
		reason = "manual"
	}
	// The reason is provenance written into the turn payload: a closed set, so a
	// caller cannot dress a manual fire up as a schedule, and bounded.
	switch reason {
	case "manual", "schedule", "webhook":
	default:
		writeErr(w, http.StatusBadRequest, errors.New(`reason must be "manual", "schedule" or "webhook"`))
		return
	}
	if len(reason) > 32 {
		writeErr(w, http.StatusBadRequest, errors.New("reason is too long"))
		return
	}
	// A manual fire records the caller as created_by_account_id; an unattended
	// fire records the Bot's own account. The identity comes from the edge,
	// never from the body.
	var createdBy uuid.UUID
	if s.cfg.Access != nil {
		principal, err := s.cfg.Access.Principal(r.Context(), tenantID)
		if err != nil {
			writeIdentityError(w, http.StatusUnauthorized, "invalid_session", "authentication required")
			return
		}
		createdBy = principal.AccountID
	}
	result, err := s.cfg.Triggers.Fire(r.Context(), triggerID, tenantID, harnessext.FireRequest{
		IdempotencyKey:     key,
		Reason:             reason,
		WebhookTimestamp:   r.Header.Get("X-Keel-Timestamp"),
		WebhookSignature:   r.Header.Get("X-Keel-Signature"),
		WebhookBody:        raw,
		CreatedByAccountID: createdBy,
	})
	if err != nil {
		switch {
		case errors.Is(err, harnessext.ErrTriggerNotFound):
			writeErr(w, http.StatusNotFound, err)
		case errors.Is(err, harnessext.ErrTriggerDisabled):
			writeErr(w, http.StatusConflict, err)
		case errors.Is(err, harnessext.ErrTriggerBotArchived),
			errors.Is(err, store.ErrConflict):
			// The trigger exists but its Bot (or the pinned session) can no
			// longer own a new session.
			writeErr(w, http.StatusConflict, err)
		case errors.Is(err, store.ErrDecisionModelSessionSubject):
			// A decision model is a capability endpoint, never a session subject.
			writeRefusal(w, http.StatusBadRequest, "decision_model_not_session_subject", err)
		case errors.Is(err, harnessext.ErrTriggerBotMissing),
			errors.Is(err, harnessext.ErrTriggerBotTenant):
			// A fire whose Bot cannot be resolved in this tenant is forbidden;
			// 404 would leak whether the handle exists elsewhere.
			writeErr(w, http.StatusForbidden, err)
		case errors.Is(err, harnessext.ErrTriggerBotUnavailable):
			writeErr(w, http.StatusServiceUnavailable, err)
		case errors.Is(err, harnessext.ErrTriggerKeyRequired),
			errors.Is(err, harnessext.ErrInvalidTrigger):
			writeErr(w, http.StatusBadRequest, err)
		case errors.Is(err, harnessext.ErrTriggerWebhookUnauthorized):
			writeErr(w, http.StatusUnauthorized, err)
		case errors.Is(err, harnessext.ErrTriggerWebhookUnconfigured):
			// Fail closed: a webhook trigger with no HMAC secret accepts no
			// signed delivery. The tenant still cannot see the (absent) secret.
			writeErr(w, http.StatusForbidden, err)
		case errors.Is(err, harnessext.ErrTriggerBusy):
			w.Header().Set("Retry-After", "1")
			writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": err.Error(), "result": result})
		case errors.Is(err, kernel.ErrQuota):
			writeErr(w, http.StatusTooManyRequests, err)
		case errors.Is(err, harnessext.ErrTriggerStartFailed):
			// The trigger ran but its turn could not start: the body carries the
			// audit result (attempts, idempotency key) so the caller can retry.
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error(), "result": result})
		default:
			writeErr(w, http.StatusInternalServerError, err)
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": result})
}

// TriggerCRUDOwner is the owner every trigger created through the HTTP CRUD
// surface carries. It is a stable, non-plugin token: a plugin or builtin
// registration is observable but never mutable here (read-only), and Delete/
// PATCH authorize on this exact value.
const TriggerCRUDOwner = "api"

// maxTriggerIDBytes bounds a trigger id. The id is both a path segment and the
// seed of the scheduled idempotency key, so an unbounded value would grow every
// audit row and request id that mentions it.
const maxTriggerIDBytes = 128

// validTriggerID accepts an id that is safe as a URL path segment and as an
// idempotency-key component: ASCII letters/digits and . _ - : only. Anything
// else (spaces, slashes, percent-encoding, control bytes) is refused instead of
// being silently normalized into a different id.
func validTriggerID(id string) error {
	if id == "" {
		return errors.New("trigger id is required")
	}
	if len(id) > maxTriggerIDBytes {
		return fmt.Errorf("trigger id must be at most %d bytes", maxTriggerIDBytes)
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.', r == '_', r == '-', r == ':':
		default:
			return fmt.Errorf("trigger id %q must contain only letters, digits, '.', '_', '-' or ':'", id)
		}
	}
	return nil
}

// getTrigger is GET /v1/triggers/{id}: one trigger's status inside the caller's
// tenant. A foreign tenant's trigger answers the same 404 as a missing one.
func (s *Server) getTrigger(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	if s.cfg.Triggers == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("triggers are not wired"))
		return
	}
	id := r.PathValue("id")
	status, found := s.cfg.Triggers.GetForTenant(id, tenantID)
	if !found {
		writeErr(w, http.StatusNotFound, harnessext.ErrTriggerNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"trigger": status})
}

// createTrigger is POST /v1/triggers. The body is a TriggerSpec; TenantID and
// Owner are server-owned and never taken from the body (a caller cannot create
// a trigger in another tenant, and cannot claim to be a plugin). The engine's
// RegisterContext is the only validator: id/kind/prompt/botId, the schedule,
// the bounds and the Bot's existence are one implementation, so the wire path
// and the plugin/boot path can never disagree.
func (s *Server) createTrigger(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	if s.cfg.Triggers == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("triggers are not wired"))
		return
	}
	var spec harnessext.TriggerSpec
	if err := decodeBody(w, r, s.cfg.MaxBody, &spec); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	spec.ID = strings.TrimSpace(spec.ID)
	if err := validTriggerID(spec.ID); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	// Server-owned facts. TenantID is the caller's edge tenant; Owner is the
	// CRUD token. WebhookSecret is json:"-" so a body can never supply it, and
	// the environment-resolved value is the only source (fail closed otherwise).
	spec.TenantID = tenantID.String()
	spec.Owner = TriggerCRUDOwner
	spec.WebhookSecret = ""
	if _, err := s.cfg.Triggers.RegisterContext(r.Context(), spec); err != nil {
		writeTriggerWriteError(w, err)
		return
	}
	status, found := s.cfg.Triggers.GetForTenant(spec.ID, tenantID)
	if !found {
		// Registration succeeded, so this is a bug, not a client error.
		writeErr(w, http.StatusInternalServerError, errors.New("trigger registered but not readable"))
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"trigger": status})
}

// patchTriggerRequest is the closed PATCH body: exactly the mutable fields, as
// pointers so "absent" and "explicit zero" are distinguishable.
type patchTriggerRequest struct {
	Enabled       *bool   `json:"enabled"`
	Schedule      *string `json:"schedule"`
	Prompt        *string `json:"prompt"`
	CatchUpLimit  *int    `json:"catchUpLimit"`
	MaxAttempts   *int    `json:"maxAttempts"`
	MaxConcurrent *int    `json:"maxConcurrent"`
}

func (p patchTriggerRequest) empty() bool {
	return p.Enabled == nil && p.Schedule == nil && p.Prompt == nil &&
		p.CatchUpLimit == nil && p.MaxAttempts == nil && p.MaxConcurrent == nil
}

// patchTrigger is PATCH /v1/triggers/{id}. It only changes the fields the body
// names; the identity (ID, tenant, Bot, kind, owner) is preserved by the engine.
// The engine validates the replacement BEFORE it swaps, so a rejected update
// leaves the old registration live ("unregister old, register new, restore on
// failure" without the unsafe absent window).
func (s *Server) patchTrigger(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	if s.cfg.Triggers == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("triggers are not wired"))
		return
	}
	id := r.PathValue("id")
	if err := validTriggerID(id); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	var body patchTriggerRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if body.empty() {
		writeErr(w, http.StatusBadRequest, errors.New(
			"at least one of enabled, schedule, prompt, catchUpLimit, maxAttempts or maxConcurrent is required"))
		return
	}
	// The wire cannot express "reset to the engine default" (that value is
	// already materialized on create), so a non-positive bound is a client error
	// instead of a silent re-default. Each upper bound is the engine's own.
	if body.MaxAttempts != nil && *body.MaxAttempts < 1 {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("%w: maxAttempts must be at least 1", harnessext.ErrInvalidTrigger))
		return
	}
	if body.MaxConcurrent != nil && *body.MaxConcurrent < 1 {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("%w: maxConcurrent must be at least 1", harnessext.ErrInvalidTrigger))
		return
	}
	if body.CatchUpLimit != nil && *body.CatchUpLimit < 0 {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("%w: catchUpLimit must not be negative", harnessext.ErrInvalidTrigger))
		return
	}
	status, err := s.cfg.Triggers.UpdateContext(r.Context(), id, TriggerCRUDOwner, tenantID,
		func(spec harnessext.TriggerSpec) (harnessext.TriggerSpec, error) {
			// Only the named fields move. Everything else (id, tenant, bot,
			// kind, owner, sessionId, webhook secret source) stays as registered.
			if body.Enabled != nil {
				spec.Enabled = *body.Enabled
			}
			if body.Schedule != nil {
				// A webhook has no schedule: accepting the field would store a
				// value that can never run, so it is a client error instead.
				if spec.Kind == harnessext.TriggerWebhook {
					return spec, fmt.Errorf("%w: a webhook trigger has no schedule", harnessext.ErrInvalidTrigger)
				}
				spec.Schedule = *body.Schedule
			}
			if body.Prompt != nil {
				spec.Prompt = *body.Prompt
			}
			if body.CatchUpLimit != nil {
				spec.CatchUpLimit = *body.CatchUpLimit
			}
			if body.MaxAttempts != nil {
				spec.MaxAttempts = *body.MaxAttempts
			}
			if body.MaxConcurrent != nil {
				spec.MaxConcurrent = *body.MaxConcurrent
			}
			return spec, nil
		})
	if err != nil {
		writeTriggerWriteError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"trigger": status})
}

// deleteTrigger is DELETE /v1/triggers/{id}: 204 on success, 404 for a missing
// or foreign-tenant id, 403 for a registration this API does not own.
func (s *Server) deleteTrigger(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	if s.cfg.Triggers == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("triggers are not wired"))
		return
	}
	id := r.PathValue("id")
	if err := validTriggerID(id); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.cfg.Triggers.Delete(id, TriggerCRUDOwner, tenantID); err != nil {
		writeTriggerWriteError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// writeTriggerWriteError maps the engine's typed refusals onto the CRUD edge.
// ErrTriggerExists is checked before ErrInvalidTrigger because a duplicate
// registration wraps both (the conflict is the more precise answer).
func writeTriggerWriteError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, harnessext.ErrTriggerExists):
		writeErr(w, http.StatusConflict, err)
	case errors.Is(err, harnessext.ErrTriggerReadOnly):
		writeRefusal(w, http.StatusForbidden, "trigger_read_only", err)
	case errors.Is(err, harnessext.ErrTriggerClosed):
		writeErr(w, http.StatusServiceUnavailable, err)
	case errors.Is(err, harnessext.ErrInvalidTrigger):
		writeErr(w, http.StatusBadRequest, err)
	case errors.Is(err, harnessext.ErrTriggerNotFound):
		writeErr(w, http.StatusNotFound, err)
	default:
		writeErr(w, http.StatusInternalServerError, err)
	}
}

// SubagentLinkReader is the durable spawn-link projection the sub-agent reads
// fall back to when the in-process registry is cold (after a restart). A nil
// seam keeps the registry-only behavior.
type SubagentLinkReader interface {
	// ListSubagentTree returns the spawned descendants of rootSessionID in
	// depth order. Forks are absent by construction.
	ListSubagentTree(ctx context.Context, tenantID, rootSessionID uuid.UUID) ([]harnessext.SubagentLink, error)
	// SubagentLink returns one session's spawn link (found=false for a root or
	// an unknown session).
	SubagentLink(ctx context.Context, tenantID, childID uuid.UUID) (harnessext.SubagentLink, bool, error)
}

// subagentRecordFromLink projects a durable link onto the wire record the
// existing sub-agent UI consumes. Task/agent/usage live in the child ledger and
// the registry, not in the link; a cold-registry read reports the link facts and
// an unknown status instead of inventing them.
func subagentRecordFromLink(link harnessext.SubagentLink) harnessext.SubagentRecord {
	status := "unknown"
	switch link.RunStatus {
	case "running", "pending", "queued":
		status = "running"
	case "done":
		status = "done"
	case "failed":
		status = "failed"
	case "cancelled":
		status = "cancelled"
	}
	return harnessext.SubagentRecord{
		ID:              link.SessionID.String(),
		TenantID:        link.TenantID.String(),
		ParentSessionID: link.ParentSessionID.String(),
		SessionID:       link.SessionID.String(),
		Status:          status,
		Origin:          "spawn",
		Depth:           link.Depth,
		ModeID:          link.ModeID,
		MaxDepth:        link.MaxDepth,
		MaxChildren:     link.MaxChildren,
		Budget:          link.Budget,
	}
}

func (s *Server) listSubagents(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	if s.cfg.Subagents == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("sub-agents are not wired"))
		return
	}
	limit, err := queryInt(r, "limit", 50, 1, 200)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	// The durable tree read (post-restart): the in-process registry is empty,
	// but the spawn projection still knows the delegation tree. The records are
	// link facts only; task/usage stay in the child ledger.
	if rawRoot := r.URL.Query().Get("rootSessionId"); rawRoot != "" {
		rootID, err := uuid.Parse(rawRoot)
		if err != nil {
			writeErr(w, http.StatusBadRequest, errors.New("rootSessionId must be a UUID"))
			return
		}
		if s.cfg.SubagentLinks == nil {
			writeErr(w, http.StatusServiceUnavailable, errors.New("the durable sub-agent tree is not wired"))
			return
		}
		links, err := s.cfg.SubagentLinks.ListSubagentTree(r.Context(), tenantID, rootID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		if len(links) > limit {
			links = links[:limit]
		}
		candidates := make([]string, 0, len(links))
		for _, link := range links {
			candidates = append(candidates, link.SessionID.String())
		}
		allowed, ok := s.visibleSessionIDs(w, r, tenantID, access.KeySessionRead, candidates)
		if !ok {
			return
		}
		records := make([]harnessext.SubagentRecord, 0, len(links))
		for _, link := range links {
			if allowed[link.SessionID.String()] {
				records = append(records, subagentRecordFromLink(link))
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"subagents": records})
		return
	}
	var parent *uuid.UUID
	if raw := r.URL.Query().Get("parentSessionId"); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			writeErr(w, http.StatusBadRequest, errors.New("parentSessionId must be a UUID"))
			return
		}
		parent = &parsed
	}
	records := s.cfg.Subagents.List(tenantID, parent)
	// Merge the durable projection: the registry is a warm index, so a restart
	// (or a partial registry) must not hide children that still exist. The
	// registry record wins because it carries task/agent/usage.
	if parent != nil && s.cfg.SubagentLinks != nil {
		if links, err := s.cfg.SubagentLinks.ListSubagentTree(r.Context(), tenantID, *parent); err == nil {
			known := make(map[string]bool, len(records))
			for _, record := range records {
				known[record.SessionID] = true
			}
			for _, link := range links {
				if link.ParentSessionID != *parent || known[link.SessionID.String()] {
					continue
				}
				known[link.SessionID.String()] = true
				records = append(records, subagentRecordFromLink(link))
			}
		}
	}
	if len(records) > limit {
		records = records[:limit]
	}
	// Sub-agent records are session resources: the list is relation-filtered,
	// never every sub-agent in the tenant.
	candidates := make([]string, 0, len(records))
	for _, record := range records {
		if parsed, err := uuid.Parse(record.SessionID); err == nil {
			candidates = append(candidates, parsed.String())
		}
	}
	allowed, ok := s.visibleSessionIDs(w, r, tenantID, access.KeySessionRead, candidates)
	if !ok {
		return
	}
	filtered := records[:0]
	for _, record := range records {
		if allowed[record.SessionID] {
			filtered = append(filtered, record)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"subagents": filtered})
}

func (s *Server) getSubagent(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	sessionID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("sub-agent id must be a UUID"))
		return
	}
	if s.cfg.Subagents == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("sub-agents are not wired"))
		return
	}
	record, found := s.cfg.Subagents.Get(sessionID)
	if !found || record.TenantID != tenantID.String() {
		// The registry is a warm index; the durable link answers after a restart.
		if s.cfg.SubagentLinks != nil {
			link, ok, linkErr := s.cfg.SubagentLinks.SubagentLink(r.Context(), tenantID, sessionID)
			if linkErr != nil {
				writeErr(w, http.StatusInternalServerError, linkErr)
				return
			}
			if ok {
				record, found = subagentRecordFromLink(link), true
			}
		}
		if !found || record.TenantID != tenantID.String() {
			writeErr(w, http.StatusNotFound, errors.New("sub-agent not found"))
			return
		}
	}
	if !s.authorizeSessionResource(w, r, tenantID, sessionID, access.KeySessionRead) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"subagent": record})
}

// requireSubagentBotInvoke closes the botId bypass on the HTTP sub-agent
// routes (A4.2b1): a caller naming a Bot target needs
// bot.invoke on it, exactly like the model-facing `agent` tool. A call naming
// no target spawns the parent's own Bot and needs no extra capability (the
// route's session.write/relation gate already authorized the parent).
func (s *Server) requireSubagentBotInvoke(w http.ResponseWriter, r *http.Request, tenantID uuid.UUID, botID string, selection json.RawMessage) bool {
	// The runner's childSelection() prefers a non-empty selection over the
	// top-level field, so checking only one would let the authorization and the
	// actual child binding name different Bots (the exact hole toolauth's
	// agentTargets closes on the model-facing path). Authorize the union.
	targets := uniqueSubagentTargets(strings.TrimSpace(botID), selectionBotID(selection))
	if len(targets) == 0 {
		return true
	}
	if s.cfg.Access == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("the identity surface is not wired in this deployment"))
		return false
	}
	principal, err := s.cfg.Access.Principal(r.Context(), tenantID)
	if err != nil {
		writeIdentityError(w, http.StatusUnauthorized, "invalid_session", "authentication required")
		return false
	}
	for _, target := range targets {
		decision, err := s.cfg.Access.Authorize(r.Context(), principal, access.KeyBotInvoke, access.Resource{
			TenantID: tenantID, Type: "bot", ID: target,
		})
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return false
		}
		if decision.Denied() {
			writeDenied(w, decision)
			return false
		}
		// bot.invoke is high risk: every accepted target is audited like the
		// HTTP invoke route. A failed audit write refuses the call.
		if err := s.cfg.Access.AuditInvoke(r.Context(), tenantID, principal, target, uuid.Nil, "authorized"); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return false
		}
	}
	return true
}

// uniqueSubagentTargets trims and deduplicates the Bot targets the HTTP edge
// must authorize. An empty target is not a capability: it means the child runs
// the parent's own binding.
func uniqueSubagentTargets(targets ...string) []string {
	seen := make(map[string]bool, len(targets))
	out := make([]string, 0, len(targets))
	for _, target := range targets {
		target = strings.TrimSpace(target)
		if target == "" || seen[target] {
			continue
		}
		seen[target] = true
		out = append(out, target)
	}
	return out
}

// selectionBotID extracts a botId from a selection fact. A fact that names a
// team is not a bot target (the team decides its captain); it is left to the
// existing team validation.
func selectionBotID(selection json.RawMessage) string {
	if len(strings.TrimSpace(string(selection))) == 0 {
		return ""
	}
	var fact struct {
		BotID     string `json:"botId"`
		TeamBotID string `json:"teamBotId"`
	}
	if err := json.Unmarshal(selection, &fact); err != nil {
		return ""
	}
	if strings.TrimSpace(fact.TeamBotID) != "" {
		return ""
	}
	return strings.TrimSpace(fact.BotID)
}

// spawnSubagentRequest is the additive HTTP form of the spawn primitive. The
// model-facing agent tool uses the same runner.
type spawnSubagentRequest struct {
	Task           string            `json:"task"`
	Agent          string            `json:"agent"`
	BotID          string            `json:"botId"`
	Selection      json.RawMessage   `json:"selection"`
	IdempotencyKey string            `json:"idempotencyKey"`
	Budget         harnessext.Budget `json:"budget"`
	Wait           bool              `json:"wait"`
	// MaxDepth narrows this spawn's depth cap (0 refuses it). It can never widen
	// the deployment setting; the runner refuses that as an invalid request.
	MaxDepth *int `json:"maxDepth,omitempty"`
}

func (s *Server) spawnSubagent(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	parentID, ok := sessionFrom(w, r)
	if !ok {
		return
	}
	if s.cfg.Subagents == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("sub-agents are not wired"))
		return
	}
	var body spawnSubagentRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if !s.requireSubagentBotInvoke(w, r, tenantID, body.BotID, body.Selection) {
		return
	}
	if !s.requireWritableSession(w, r, tenantID, parentID) {
		return
	}
	record, err := s.cfg.Subagents.SpawnAsync(r.Context(), harnessext.SpawnRequest{
		TenantID:        tenantID,
		ParentSessionID: parentID,
		Task:            body.Task,
		Agent:           body.Agent,
		BotID:           body.BotID,
		Selection:       body.Selection,
		IdempotencyKey:  body.IdempotencyKey,
		Budget:          body.Budget,
		MaxDepth:        body.MaxDepth,
	})
	if err != nil {
		writeSubagentError(w, err)
		return
	}
	if !body.Wait {
		writeJSON(w, http.StatusAccepted, map[string]any{"subagent": record})
		return
	}
	budget := body.Budget
	// The Host may have narrowed the child budget to the mode ceiling; the wait
	// enforces the same turns/tokens, and an unset request timeout inherits the
	// effective one. The transport default remains the floor when neither set a
	// timeout. A fork record carries no Host budget, so this is a no-op there.
	if record.Budget != nil {
		budget.MaxTurns = record.Budget.MaxTurns
		budget.MaxTokens = record.Budget.MaxTokens
		if budget.TimeoutMs <= 0 {
			budget.TimeoutMs = record.Budget.TimeoutMs
		}
	}
	if budget.TimeoutMs <= 0 {
		budget.TimeoutMs = s.cfg.SubagentWaitDefault.Milliseconds()
	}
	sessionID, err := uuid.Parse(record.SessionID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	// The wait is bounded by its own budget, not by the HTTP request: a client
	// that disconnects must not cancel the sub-agent it started.
	waitCtx, cancelWait := context.WithTimeout(context.WithoutCancel(r.Context()),
		time.Duration(budget.TimeoutMs)*time.Millisecond)
	defer cancelWait()
	result, err := s.cfg.Subagents.Wait(waitCtx, tenantID, sessionID, budget, body.Agent)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	if latest, found := s.cfg.Subagents.Get(sessionID); found {
		record = latest
	}
	writeJSON(w, http.StatusOK, map[string]any{"subagent": record, "result": result})
}

// writeSubagentError maps the runner's typed errors to the HTTP edge. Capacity
// is 429 + Retry-After exactly like the input/trigger paths (W2's admission
// vocabulary); a terminal resume is a normal 200 answer, not an error.
func writeSubagentError(w http.ResponseWriter, err error) {
	var capacity *placement.CapacityError
	switch {
	case errors.Is(err, store.ErrDecisionModelSessionSubject):
		// A spawned child belongs to the named member Bot. A decision model can
		// never be that subject: it is called through decision_ask instead.
		writeRefusal(w, http.StatusBadRequest, "decision_model_not_session_subject", err)
	case errors.Is(err, harnessext.ErrSubagentDepthExceeded):
		writeRefusal(w, http.StatusConflict, "subagent_depth_exceeded", err)
	case errors.Is(err, harnessext.ErrSubagentChildrenExceeded):
		writeRefusal(w, http.StatusConflict, "subagent_children_exceeded", err)
	case errors.Is(err, harnessext.ErrSubagentMaxDepthWidened):
		writeRefusal(w, http.StatusBadRequest, "subagent_max_depth_widened", err)
	case errors.Is(err, harnessext.ErrSubagentLinkInvalid):
		writeRefusal(w, http.StatusConflict, "subagent_link_invalid", err)
	case errors.Is(err, collab.ErrPermissionDenied), collab.IsCode(err, collab.CodePermissionDenied):
		writeRefusal(w, http.StatusForbidden, "permission_denied", err)
	case collab.IsCode(err, collab.CodeConcurrencyExceeded):
		w.Header().Set("Retry-After", "1")
		writeRefusal(w, http.StatusTooManyRequests, "concurrency_exceeded", err)
	case collab.IsCode(err, collab.CodeBudgetExceeded):
		w.Header().Set("Retry-After", "1")
		writeRefusal(w, http.StatusTooManyRequests, "budget_exceeded", err)
	case collab.IsCode(err, collab.CodeParentNotFound), collab.IsCode(err, collab.CodeParentInactive),
		errors.Is(err, harnessext.ErrParentSessionNotFound), errors.Is(err, harnessext.ErrSubagentNotFound):
		writeErr(w, http.StatusNotFound, err)
	case errors.Is(err, collab.ErrAuditUnavailable):
		writeErr(w, http.StatusServiceUnavailable, err)
	case errors.Is(err, kernel.ErrQuota):
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusTooManyRequests, err)
	case errors.As(err, &capacity):
		// Ceil, exactly like the input/trigger paths: a sub-second wait still
		// advertises one second.
		seconds := int((capacity.RetryAfter + time.Second - 1) / time.Second)
		if seconds < 1 {
			seconds = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeErr(w, http.StatusTooManyRequests, err)
	case errors.Is(err, kernel.ErrExternalSession):
		writeErr(w, http.StatusConflict, err)
	case errors.Is(err, harnessext.ErrForkSnapshotMissing):
		writeErr(w, http.StatusConflict, err)
	case errors.Is(err, harnessext.ErrForkUnavailable), errors.Is(err, harnessext.ErrResumeUnavailable),
		errors.Is(err, harnessext.ErrCancelUnavailable):
		writeErr(w, http.StatusServiceUnavailable, err)
	default:
		writeErr(w, http.StatusBadRequest, err)
	}
}

// writeRefusal is the typed sub-agent refusal: the stable code is machine
// readable next to the redacted message.
func writeRefusal(w http.ResponseWriter, status int, code string, err error) {
	writeJSON(w, status, map[string]any{"error": logsafe.Redact(err.Error()), "code": code})
}

// forkSubagentRequest is the additive HTTP form of agent.fork. The model-facing
// tool uses the same runner.
type forkSubagentRequest struct {
	EventSeq       int64             `json:"eventSeq"`
	Task           string            `json:"task"`
	Title          string            `json:"title"`
	TaskID         string            `json:"taskId"`
	Agent          string            `json:"agent"`
	BotID          string            `json:"botId"`
	Selection      json.RawMessage   `json:"selection"`
	IdempotencyKey string            `json:"idempotencyKey"`
	Budget         harnessext.Budget `json:"budget"`
	Wait           bool              `json:"wait"`
}

func (s *Server) forkSubagent(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	parentID, ok := sessionFrom(w, r)
	if !ok {
		return
	}
	if s.cfg.Subagents == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("sub-agents are not wired"))
		return
	}
	var body forkSubagentRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if !s.requireSubagentBotInvoke(w, r, tenantID, body.BotID, body.Selection) {
		return
	}
	if !s.requireWritableSession(w, r, tenantID, parentID) {
		return
	}
	record, err := s.cfg.Subagents.ForkAsync(r.Context(), harnessext.ForkRequest{
		TenantID:        tenantID,
		ParentSessionID: parentID,
		EventSeq:        body.EventSeq,
		Task:            body.Task,
		Title:           body.Title,
		TaskID:          body.TaskID,
		Agent:           body.Agent,
		BotID:           body.BotID,
		Selection:       body.Selection,
		IdempotencyKey:  body.IdempotencyKey,
		Budget:          body.Budget,
	})
	if err != nil {
		writeSubagentError(w, err)
		return
	}
	if !body.Wait {
		writeJSON(w, http.StatusAccepted, map[string]any{"subagent": record})
		return
	}
	budget := body.Budget
	// The Host may have narrowed the child budget to the mode ceiling; the wait
	// enforces the same turns/tokens, and an unset request timeout inherits the
	// effective one. The transport default remains the floor when neither set a
	// timeout. A fork record carries no Host budget, so this is a no-op there.
	if record.Budget != nil {
		budget.MaxTurns = record.Budget.MaxTurns
		budget.MaxTokens = record.Budget.MaxTokens
		if budget.TimeoutMs <= 0 {
			budget.TimeoutMs = record.Budget.TimeoutMs
		}
	}
	if budget.TimeoutMs <= 0 {
		budget.TimeoutMs = s.cfg.SubagentWaitDefault.Milliseconds()
	}
	sessionID, err := uuid.Parse(record.SessionID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	waitCtx, cancelWait := context.WithTimeout(context.WithoutCancel(r.Context()),
		time.Duration(budget.TimeoutMs)*time.Millisecond)
	defer cancelWait()
	result, err := s.cfg.Subagents.Wait(waitCtx, tenantID, sessionID, budget, body.Agent)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	if latest, found := s.cfg.Subagents.Get(sessionID); found {
		record = latest
	}
	writeJSON(w, http.StatusOK, map[string]any{"subagent": record, "result": result})
}

type resumeSubagentRequest struct {
	SessionID string          `json:"sessionId"`
	RequestID string          `json:"requestId"`
	Reason    string          `json:"reason"`
	Selection json.RawMessage `json:"selection"`
	BotID     string          `json:"botId"`
}

// resumeSubagent implements POST /v1/sessions/{id}/resume (supervision spec):
// idempotent, continues the same child, and answers a terminal run explicitly
// instead of pretending to resume it.
func (s *Server) resumeSubagent(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	parentID, ok := sessionFrom(w, r)
	if !ok {
		return
	}
	if s.cfg.Subagents == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("sub-agents are not wired"))
		return
	}
	var body resumeSubagentRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	sessionID, err := uuid.Parse(body.SessionID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("sessionId must be a UUID"))
		return
	}
	// A botId/selection changes the binding the resumed child runs as;
	// the caller needs bot.invoke on that target exactly like a fresh spawn.
	if !s.requireSubagentBotInvoke(w, r, tenantID, body.BotID, body.Selection) {
		return
	}
	if !s.requireWritableSession(w, r, tenantID, parentID) {
		return
	}
	result, err := s.cfg.Subagents.Resume(r.Context(), harnessext.ResumeRequest{
		TenantID:        tenantID,
		ParentSessionID: parentID,
		SessionID:       sessionID,
		RequestID:       body.RequestID,
		Selection:       body.Selection,
		BotID:           body.BotID,
	})
	if err != nil {
		writeSubagentError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"resume": result})
}

type cancelSubagentRequest struct {
	Reason string `json:"reason"`
}

// cancelSubagent implements POST /v1/subagents/{id}/cancel. The parent session
// is the query parameter (the child id alone cannot authorize a stop).
func (s *Server) cancelSubagent(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	if s.cfg.Subagents == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("sub-agents are not wired"))
		return
	}
	childID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("sub-agent id must be a UUID"))
		return
	}
	parentID, err := uuid.Parse(r.URL.Query().Get("parentSessionId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("parentSessionId must be a UUID"))
		return
	}
	// Stopping a child is a write on the parent session: the query parameter is
	// the authorizing resource, never the child id alone.
	if !s.authorizeSessionResource(w, r, tenantID, parentID, access.KeySessionWrite) {
		return
	}
	if !s.requireWritableSession(w, r, tenantID, parentID) {
		return
	}
	var body cancelSubagentRequest
	if r.ContentLength > 0 {
		if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	// The parent relation is checked without side effects: the query parameter
	// authorized the *parent*, and the child must actually belong to it.
	if err := s.cfg.Subagents.VerifyChild(r.Context(), tenantID, parentID, childID); err != nil {
		writeSubagentError(w, err)
		return
	}
	// One subtree entry: it cancels the child and every descendant, checks each
	// CancelResult, persists cancelled state and audits.
	result, err := s.cfg.Subagents.CancelSubtree(r.Context(), tenantID, childID, body.Reason)
	if err != nil {
		writeSubagentError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cancel": result})
}
