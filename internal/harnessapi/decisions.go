package harnessapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/approval"
	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/policyconsent"
	"github.com/jixoai/keel/internal/sandbox"
)

// GuardianAnswerGate is the owner gate for HTTP answers to server-owned sandbox
// guardian decisions. The decision route is already gated by session.write;
// this gate adds the sandbox-owner and exact-parent-session rule the tool path
// applies, and returns the strict caller deadline the broker enforces under
// its keyed lock. The product layer wires it to the sandbox service.
type GuardianAnswerGate interface {
	AuthorizeGuardianAnswer(ctx context.Context, tenantID, sessionID, decisionID uuid.UUID, caller sandbox.Caller) (time.Time, error)
}

// GuardianAnswerGateByKind is the optional kind-aware extension of
// GuardianAnswerGate (change keel-bash-host-exec, #621; task 2.7). The answer
// route dispatches by the pending decision's kind+scope: a sandbox guardian
// keeps the sandbox owner rule; a bash host-exec guardian checks the declaring
// policy subject's authority and exact parent session. A gate that implements
// only GuardianAnswerGate refuses a non-sandbox guardian kind (fail closed).
type GuardianAnswerGateByKind interface {
	GuardianAnswerGate
	// AuthorizeGuardianAnswerKind enforces the authority rule for kind+scope and
	// returns the strict caller deadline. The pending decision's Kind is the
	// dispatch input; no separate predicate can drift from it.
	AuthorizeGuardianAnswerKind(ctx context.Context, kind string, tenantID, sessionID, decisionID uuid.UUID, caller sandbox.Caller) (time.Time, error)
}

// Approval decisions: open (agent side or, for integration tests, over HTTP),
// list, read, answer. The decision id is the idempotency key of an answer; the
// opener's requestId is the idempotency key of the question itself.

// reservedSessionID reports whether a client-supplied session id belongs to a
// server-owned derived namespace (policy approvals or plugin approvals). Such
// rows must never be created, claimed or addressed through client routes.
func (s *Server) reservedSessionID(tenantID, sessionID uuid.UUID) bool {
	if sessionID == uuid.Nil {
		return false
	}
	return sessionID == policyconsent.Session(tenantID) || sessionID == pluginApprovalSession(tenantID)
}

// ReservedSessionID reports whether sessionID belongs to a server-derived
// decision namespace for tenantID. The serve layer's POST /v1/sessions guard
// uses the same predicate (including the policy approval session).
func (s *Server) ReservedSessionID(tenantID, sessionID uuid.UUID) bool {
	return s.reservedSessionID(tenantID, sessionID)
}

// refusePolicyApprovalSession guards the generic session decision routes from
// the tenant-derived policy approval namespace: those rows are read and
// answered only through /v1/policy-approvals/{decisionId}, gated by
// shell.exec.policy and (for answers) the human-only rule.
func (s *Server) refusePolicyApprovalSession(w http.ResponseWriter, tenantID, sessionID uuid.UUID, message string) bool {
	if sessionID != policyconsent.Session(tenantID) {
		return false
	}
	writeErr(w, http.StatusNotFound, errors.New(message))
	return true
}

func (s *Server) listDecisions(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	sessionID, ok := sessionFrom(w, r)
	if !ok {
		return
	}
	if s.cfg.Decisions == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("decisions are not wired"))
		return
	}
	if s.refusePolicyApprovalSession(w, tenantID, sessionID, "policy approval decisions are managed through /v1/policy-approvals/{decisionId}") {
		return
	}
	decisions, err := s.cfg.Decisions.List(r.Context(), tenantID, sessionID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	// Never expose server-owned policy approvals on a generic session route.
	filtered := make([]harnessext.Decision, 0, len(decisions))
	for _, decision := range decisions {
		if policyconsent.IsDecisionKind(decision.Kind) {
			continue
		}
		filtered = append(filtered, decision)
	}
	writeJSON(w, http.StatusOK, map[string]any{"decisions": filtered})
}

// Decision feature keys advertised by /v1/capabilities and enforced by the
// decision handlers from the same gate.
const (
	FeatureDecisionBatchClarify = "decision.batchClarify"
	FeatureDecisionSkip         = "decision.skip"
)

// decisionFeatureEnabled is the server-side half of the decision feature gate:
// a feature the deployment does not declare is refused by the handlers
// (fail closed), never guessed from a service version.
func (s *Server) decisionFeatureEnabled(feature string) bool {
	if s.cfg.Decisions == nil {
		return false
	}
	switch feature {
	case FeatureDecisionBatchClarify, FeatureDecisionSkip:
		return true
	}
	return false
}

// openDecisionRequest is the HTTP form of harnessext.OpenDecisionRequest.
type openDecisionRequest struct {
	RequestID string `json:"requestId"`
	// RunID/AttemptID optionally attribute the question to durable execution
	// identities (the approve tool supplies them from the ambient RunScope).
	RunID         string                        `json:"runId,omitempty"`
	AttemptID     string                        `json:"attemptId,omitempty"`
	Kind          string                        `json:"kind"`
	Prompt        string                        `json:"prompt"`
	Options       []harnessext.DecisionOption   `json:"options"`
	Questions     []harnessext.DecisionQuestion `json:"questions"`
	AllowFreeText bool                          `json:"allowFreeText"`
	// Sensitive declares a free-text answer as secret (masked input). It is a
	// client-declared presentation fact, default false.
	Sensitive bool  `json:"sensitive"`
	TimeoutMs int64 `json:"timeoutMs"`
}

func (s *Server) openDecision(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	sessionID, ok := sessionFrom(w, r)
	if !ok {
		return
	}
	if s.cfg.Decisions == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("decisions are not wired"))
		return
	}
	if s.refusePolicyApprovalSession(w, tenantID, sessionID, "policy approval decisions are managed through /v1/policy-approvals/{decisionId}") {
		return
	}
	if !s.requireWritableSession(w, r, tenantID, sessionID) {
		return
	}
	var body openDecisionRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	// The plugin.* namespace is server-owned: lifecycle approvals open through
	// the plugin approval gate, never through the generic session question API.
	// Allowing a client to mint one lets it craft its own "approval" row.
	if strings.HasPrefix(body.Kind, "plugin.") {
		writeErr(w, http.StatusBadRequest, errors.New("decision kind namespace \"plugin.\" is reserved for server-owned approvals"))
		return
	}
	// The guardian kind is server-owned too: the sandbox guardian transport opens
	// it when a run hits a guardian rule. A client-minted guardian question would
	// have no pending request behind it (so decision_ask could never answer it)
	// and would be a forged approval row in the session's audit.
	if approval.IsGuardianKind(body.Kind) {
		writeErr(w, http.StatusBadRequest, errors.New("guardian decision kinds are reserved for the guardian transports"))
		return
	}
	// Policy loosening approvals are server-owned too: only the policy handler
	// opens them, through the consent gate, bound to the exact change.
	if policyconsent.IsDecisionKind(body.Kind) {
		writeErr(w, http.StatusBadRequest, errors.New("decision kind namespace \"policy.\" is reserved for server-owned policy approvals"))
		return
	}
	if len(body.Questions) > 0 && !s.decisionFeatureEnabled(FeatureDecisionBatchClarify) {
		writeErr(w, http.StatusBadRequest, errors.New("decision.batchClarify is not advertised by this deployment"))
		return
	}
	decision, created, err := s.cfg.Decisions.Open(r.Context(), harnessext.OpenDecisionRequest{
		TenantID:      tenantID,
		SessionID:     sessionID,
		RunID:         body.RunID,
		AttemptID:     body.AttemptID,
		RequestID:     body.RequestID,
		Kind:          body.Kind,
		Prompt:        body.Prompt,
		Options:       body.Options,
		Questions:     body.Questions,
		AllowFreeText: body.AllowFreeText,
		Sensitive:     body.Sensitive,
		Timeout:       time.Duration(body.TimeoutMs) * time.Millisecond,
	})
	if err != nil {
		if errors.Is(err, harnessext.ErrInvalidDecision) {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{"decision": decision, "created": created})
}

func (s *Server) getDecision(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	sessionID, ok := sessionFrom(w, r)
	if !ok {
		return
	}
	decisionID, ok := decisionFrom(w, r)
	if !ok {
		return
	}
	if s.cfg.Decisions == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("decisions are not wired"))
		return
	}
	if s.refusePolicyApprovalSession(w, tenantID, sessionID, "policy approval decisions are managed through /v1/policy-approvals/{decisionId}") {
		return
	}
	decision, found := s.cfg.Decisions.Get(r.Context(), tenantID, sessionID, decisionID)
	if !found || policyconsent.IsDecisionKind(decision.Kind) {
		writeErr(w, http.StatusNotFound, errors.New("decision not found"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"decision": decision})
}

// answerDecisionRequest is the answer body. Exactly one of optionId/text is
// normally supplied; a decision that allows free text may carry both. Skip
// records a deliberate skip with empty optionId/text; QuestionID targets one
// question of a multi-question decision.
type answerDecisionRequest struct {
	OptionID   string `json:"optionId"`
	Text       string `json:"text"`
	Skip       bool   `json:"skip,omitempty"`
	QuestionID string `json:"questionId,omitempty"`
	// Actor optionally names the human answering (the web app sends no actor;
	// an authenticated operator UI may). X-Keel-Actor wins when both are set.
	Actor string `json:"actor,omitempty"`
}

// decisionAnswerBody is the one answer response shape of every route that
// answers a decision (session decisions, plugin lifecycle approvals, plugin
// bridge approvals). The bytes are the same as when each route wrote the map
// inline; one helper keeps `remaining` from drifting between them.
func decisionAnswerBody(decision harnessext.Decision, duplicate bool) map[string]any {
	return map[string]any{
		"decision":  decision,
		"duplicate": duplicate,
		"status":    decision.Status,
		"remaining": decision.Remaining,
	}
}

// writeDecisionAnswerError maps one answer failure to its status. Every route
// that answers a decision uses the same mapping, so a 409 (closed/conflict),
// a 404 (unknown row) or a 400 (invalid answer) cannot differ by route.
func writeDecisionAnswerError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, harnessext.ErrDecisionNotFound):
		writeErr(w, http.StatusNotFound, err)
	case errors.Is(err, harnessext.ErrDecisionClosed),
		errors.Is(err, harnessext.ErrDecisionConflict):
		writeErr(w, http.StatusConflict, err)
	case errors.Is(err, harnessext.ErrInvalidDecision):
		writeErr(w, http.StatusBadRequest, err)
	default:
		writeErr(w, http.StatusInternalServerError, err)
	}
}

func (s *Server) answerDecision(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	sessionID, ok := sessionFrom(w, r)
	if !ok {
		return
	}
	decisionID, ok := decisionFrom(w, r)
	if !ok {
		return
	}
	if s.cfg.Decisions == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("decisions are not wired"))
		return
	}
	var body answerDecisionRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if body.Skip && !s.decisionFeatureEnabled(FeatureDecisionSkip) {
		writeErr(w, http.StatusBadRequest, errors.New("decision.skip is not advertised by this deployment"))
		return
	}
	bodyActor := body.Actor
	recordedText := body.Text
	// A plugin decision answered inside a run is still a plugin lifecycle
	// approval: the same key and bot rules apply as at /v1/plugin-approvals.
	// A guardian decision is server-owned and owner-scoped: session.write alone
	// is not enough, because the parent session can be shared with a team or
	// machine principal that is not the sandbox owner. The returned deadline is
	// passed to the broker so the answer and the guardian's timeout settle are
	// linearizable.
	actor, actorKind := "", ""
	var guardianDeadline time.Time
	if s.refusePolicyApprovalSession(w, tenantID, sessionID, "policy approval decisions are answered only through /v1/policy-approvals/{decisionId}") {
		return
	}
	if pending, found := s.cfg.Decisions.Get(r.Context(), tenantID, sessionID, decisionID); found {
		if policyconsent.IsDecisionKind(pending.Kind) {
			writeErr(w, http.StatusBadRequest, errors.New("policy approval decisions are answered only through /v1/policy-approvals/{decisionId}"))
			return
		}
		if approval.IsGuardianKind(pending.Kind) {
			var allowed bool
			actor, actorKind, guardianDeadline, allowed = s.authorizeGuardianDecisionAnswer(w, r, tenantID, sessionID, decisionID, pending.Kind)
			if !allowed {
				return
			}
		} else {
			var allowed bool
			actor, actorKind, allowed = s.authorizePluginDecisionAnswer(w, r, tenantID, pending)
			if !allowed {
				return
			}
		}
	}
	if !s.requireWritableSession(w, r, tenantID, sessionID) {
		return
	}
	decision, duplicate, err := s.cfg.Decisions.Answer(r.Context(), harnessext.AnswerDecisionRequest{
		TenantID:   tenantID,
		SessionID:  sessionID,
		DecisionID: decisionID,
		OptionID:   body.OptionID,
		Text:       body.Text,
		Skip:       body.Skip,
		QuestionID: body.QuestionID,
		Deadline:   guardianDeadline,
		Actor:      actor,
		ActorKind:  actorKind,
	})
	if err != nil {
		writeDecisionAnswerError(w, err)
		return
	}
	response := decisionAnswerBody(decision, duplicate)
	if s.cfg.Approvals != nil && isApprovalDecision(decision) && decision.Status == harnessext.DecisionAnswered {
		provenanceActor := strings.TrimSpace(r.Header.Get("X-Keel-Actor"))
		if provenanceActor == "" {
			provenanceActor = bodyActor
		}
		// A guardian answer has an authenticated owner principal; use it when the
		// client supplied no advisory actor, so the provenance row never says
		// "unknown" for an answer the server could attribute.
		if provenanceActor == "" && approval.IsGuardianKind(decision.Kind) {
			provenanceActor = actor
		}
		record, err := s.recordApprovalAnswer(r, decision, provenanceActor, recordedText)
		if err != nil {
			// The decision is answered durably; the audit is not. Retrying the
			// same answer is idempotent and writes the missing record.
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		response["provenance"] = record
	}
	writeJSON(w, http.StatusOK, response)
}

// authorizeGuardianDecisionAnswer enforces the sandbox owner and exact
// parent-session rule on the HTTP answer path. The returned actor/kind are
// recorded on the decision answer so the sandbox.guardian audit row names the
// decider even when the answer arrived over HTTP; the returned deadline is
// passed to the broker so a post-deadline answer is refused atomically.
func (s *Server) authorizeGuardianDecisionAnswer(w http.ResponseWriter, r *http.Request, tenantID, sessionID, decisionID uuid.UUID, kind string) (string, string, time.Time, bool) {
	if s.cfg.GuardianAnswers == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("guardian answers are not wired"))
		return "", "", time.Time{}, false
	}
	// A host-exec guardian decision is checked by the host-exec gate (declaring
	// policy subject authority + exact parent session); the sandbox owner rule
	// does not apply to it. A gate without the kind-aware extension refuses.
	if kind != approval.KindGuardian {
		if _, kindAware := s.cfg.GuardianAnswers.(GuardianAnswerGateByKind); !kindAware {
			writeErr(w, http.StatusForbidden, errors.New("this deployment's guardian answer gate cannot authorize the request kind"))
			return "", "", time.Time{}, false
		}
	}
	if s.cfg.Access == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("the identity surface is not wired in this deployment"))
		return "", "", time.Time{}, false
	}
	principal, err := s.cfg.Access.Principal(r.Context(), tenantID)
	if err != nil {
		writeIdentityError(w, http.StatusUnauthorized, "invalid_session", "authentication required")
		return "", "", time.Time{}, false
	}
	caller := sandbox.Caller{
		TenantID:  principal.TenantID,
		AccountID: principal.AccountID,
		BotID:     principal.BotID,
		SessionID: sessionID,
	}
	var deadline time.Time
	if gate, ok := s.cfg.GuardianAnswers.(GuardianAnswerGateByKind); ok {
		deadline, err = gate.AuthorizeGuardianAnswerKind(r.Context(), kind, tenantID, sessionID, decisionID, caller)
	} else if kind == approval.KindGuardian {
		deadline, err = s.cfg.GuardianAnswers.AuthorizeGuardianAnswer(r.Context(), tenantID, sessionID, decisionID, caller)
	} else {
		// A kind-aware guardian kind with a legacy gate is refused (fail closed).
		writeErr(w, http.StatusForbidden, errors.New("this deployment's guardian answer gate cannot authorize the request kind"))
		return "", "", time.Time{}, false
	}
	if err != nil {
		writeErr(w, http.StatusForbidden, err)
		return "", "", time.Time{}, false
	}
	actor, actorKind := guardianPrincipalActor(principal)
	return actor, actorKind, deadline, true
}

// guardianPrincipalActor is the audit attribution of an HTTP guardian answer:
// the Bot handle for a bot key, the account id for a human/service principal.
func guardianPrincipalActor(principal access.Principal) (string, string) {
	if principal.BotID != "" {
		return principal.BotID, "bot"
	}
	if principal.AccountID != uuid.Nil {
		return principal.AccountID.String(), "account"
	}
	return "", ""
}

// adjustDecisionDeadlineRequest is the countdown control body. Mode is pause,
// resume or extend; seconds is required for extend and is added to the
// remaining countdown. requestId makes an extend retry idempotent.
type adjustDecisionDeadlineRequest struct {
	Mode      string `json:"mode"`
	Seconds   int64  `json:"seconds"`
	RequestID string `json:"requestId"`
}

// adjustDecisionDeadline pauses/resumes/extends a decision's countdown. It is a
// session write (the same gate as answering) and the row stays open while
// paused, so a frozen decision is still answerable.
func (s *Server) adjustDecisionDeadline(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	sessionID, ok := sessionFrom(w, r)
	if !ok {
		return
	}
	decisionID, ok := decisionFrom(w, r)
	if !ok {
		return
	}
	if s.cfg.Decisions == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("decisions are not wired"))
		return
	}
	var body adjustDecisionDeadlineRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if s.refusePolicyApprovalSession(w, tenantID, sessionID, "policy approval decisions are managed through /v1/policy-approvals/{decisionId}") {
		return
	}
	pending, found := s.cfg.Decisions.Get(r.Context(), tenantID, sessionID, decisionID)
	if found && policyconsent.IsDecisionKind(pending.Kind) {
		writeErr(w, http.StatusBadRequest, errors.New("policy approval decisions are managed through /v1/policy-approvals/{decisionId}"))
		return
	}
	// A plugin lifecycle approval lives in the tenant's derived plugin session
	// (pluginApprovalSession): a decision namespace, not a durable session row.
	// The session-level gates cannot apply there. session.write needs a
	// relation the derived session does not have, and requireWritableSession
	// answers 404 for the missing row — the bug this branch closes. The plugin
	// answer gate is that resource's write authority instead: a machine key is
	// refused and a human needs the action's plugin.lifecycle.* key, the same
	// rule as answering it. Only the lifecycle kinds actually minted there get
	// the exemption; any other plugin.* kind keeps both session gates.
	pluginOwned := found && sessionID == pluginApprovalSession(tenantID) &&
		pluginLifecycleDecisionKind(pending.Kind)
	if !pluginOwned {
		if !s.authorizeSessionResource(w, r, tenantID, sessionID, access.KeySessionWrite) {
			return
		}
	}
	// A plugin decision is a lifecycle approval: pausing/extending its
	// fail-closed timeout is as sensitive as answering it. A machine key must
	// not hold the countdown open, and the caller needs the lifecycle key.
	//
	// A guardian decision is server-owned. session.write alone is not enough:
	// the sandbox owner (or the host-exec declaring authority) must authorize
	// the countdown change with the same gate the answer route uses, otherwise
	// a team/machine principal sharing the session could freeze a fail-closed
	// prompt indefinitely.
	actor, actorKind := "", ""
	if found {
		var allowed bool
		if approval.IsGuardianKind(pending.Kind) {
			actor, actorKind, _, allowed = s.authorizeGuardianDecisionAnswer(w, r, tenantID, sessionID, decisionID, pending.Kind)
		} else {
			actor, actorKind, allowed = s.authorizePluginDecisionAnswer(w, r, tenantID, pending)
		}
		if !allowed {
			return
		}
	}
	if !pluginOwned && !s.requireWritableSession(w, r, tenantID, sessionID) {
		return
	}
	if actor == "" {
		actor, actorKind = decisionControlActor(r)
	}
	decision, duplicate, err := s.cfg.Decisions.AdjustDecisionDeadline(r.Context(), harnessext.AdjustDecisionDeadlineRequest{
		TenantID:   tenantID,
		SessionID:  sessionID,
		DecisionID: decisionID,
		Mode:       body.Mode,
		Seconds:    body.Seconds,
		RequestID:  body.RequestID,
		Actor:      actor,
		ActorKind:  actorKind,
	})
	if err != nil {
		switch {
		case errors.Is(err, harnessext.ErrDecisionNotFound):
			writeErr(w, http.StatusNotFound, err)
		case errors.Is(err, harnessext.ErrDecisionClosed),
			errors.Is(err, harnessext.ErrDecisionConflict),
			errors.Is(err, harnessext.ErrDecisionAdjustmentLimit):
			writeErr(w, http.StatusConflict, err)
		case errors.Is(err, harnessext.ErrInvalidDecision):
			writeErr(w, http.StatusBadRequest, err)
		default:
			writeErr(w, http.StatusInternalServerError, err)
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"decision":  decision.WireView(),
		"duplicate": duplicate,
		"status":    decision.Status,
	})
}

// decisionControlActor attributes a countdown change to the authenticated
// caller. An explicit X-Keel-Actor wins (operator UI); otherwise the edge
// principal's account id is the actor. It is audit attribution only.
func decisionControlActor(r *http.Request) (string, string) {
	if actor := strings.TrimSpace(r.Header.Get("X-Keel-Actor")); actor != "" {
		return trimActor(actor), ""
	}
	if principal, ok := auth.PrincipalFromContext(r.Context()); ok && principal.AccountID != uuid.Nil {
		return principal.AccountID.String(), principal.Kind
	}
	return "", ""
}

func decisionFrom(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	decisionID, err := uuid.Parse(r.PathValue("decisionId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("decision id must be a UUID"))
		return uuid.Nil, false
	}
	return decisionID, true
}
