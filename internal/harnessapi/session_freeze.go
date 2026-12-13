package harnessapi

// Session freeze/unfreeze metadata actions (change keel-session-freeze).
//
// These routes are deliberately outside the content-write guard: a frozen
// session can still be frozen (idempotent), explicitly unfrozen, archived or
// shared. Authority is `session.freeze` PLUS the session owner relation, and
// unfreeze additionally needs a scope at least as wide as the one recorded by
// the freeze.

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/store"
)

var errFreezeAuthorityInsufficient = errors.New("freeze authority is insufficient")

type freezeRequest struct {
	Reason string `json:"reason"`
}

type freezeResponse struct {
	SessionID           string     `json:"sessionId"`
	Frozen              bool       `json:"frozen"`
	FrozenAt            *time.Time `json:"frozenAt"`
	FrozenByAccountID   *string    `json:"frozenByAccountId"`
	FrozenByDisplayName string     `json:"frozenByDisplayName,omitempty"`
	FrozenByScope       string     `json:"frozenByScope"`
	FreezeReason        string     `json:"freezeReason"`
	Changed             bool       `json:"changed"`
}

func (s *Server) freezeSession(w http.ResponseWriter, r *http.Request) {
	s.applyFreezeAction(w, r, true)
}

func (s *Server) unfreezeSession(w http.ResponseWriter, r *http.Request) {
	s.applyFreezeAction(w, r, false)
}

func (s *Server) applyFreezeAction(w http.ResponseWriter, r *http.Request, freeze bool) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	sessionID, ok := sessionFrom(w, r)
	if !ok {
		return
	}
	if s.cfg.SessionStore == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("session freeze is not wired"))
		return
	}
	existing, err := s.cfg.SessionStore.ReadSessionWriteState(r.Context(), tenantID, sessionID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if !existing.Exists {
		writeErr(w, http.StatusNotFound, ErrSessionNotFound)
		return
	}
	principal, decision, ok := s.authorizeFreeze(w, r, tenantID, sessionID)
	if !ok {
		return
	}
	var body freezeRequest
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	reason := strings.TrimSpace(body.Reason)
	if reason == "" {
		writeErr(w, http.StatusBadRequest, errors.New("reason is required"))
		return
	}
	opts := store.SessionFreezeOptions{
		Freeze:         freeze,
		ActorAccountID: principal.AccountID,
		Scope:          string(decision.Scope),
		Reason:         reason,
		Now:            time.Now().UTC(),
	}
	if !freeze {
		opts.AuthorizeUnfreeze = func(recorded string) error {
			recordedScope := access.Scope(recorded)
			if !recordedScope.Valid() || !decision.Scope.Covers(recordedScope) {
				return errFreezeAuthorityInsufficient
			}
			return nil
		}
	}
	state, changed, err := s.cfg.SessionStore.SetSessionFrozen(r.Context(), tenantID, sessionID, opts)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNoSession):
			writeErr(w, http.StatusNotFound, ErrSessionNotFound)
		case errors.Is(err, errFreezeAuthorityInsufficient):
			writeJSON(w, http.StatusForbidden, map[string]any{
				"error": "unfreeze requires a session.freeze scope at least as wide as the recorded lock",
				"code":  "freeze_authority_insufficient",
			})
		default:
			writeErr(w, http.StatusInternalServerError, err)
		}
		return
	}
	if state.Frozen() {
		if projected, projectionErr := s.cfg.SessionStore.ReadSessionFreezeProjection(r.Context(), tenantID, sessionID); projectionErr == nil {
			state.FrozenByDisplayName = projected.FrozenByDisplayName
		}
	}
	if err := s.auditFreezeAction(r, tenantID, principal, freeze, decision.Scope, reason, changed); err != nil {
		// The state change is already durable; an idempotent retry re-runs this
		// audit append, so a transient failure is repairable.
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.identityChanged(tenantID, IdentityEventSessions)
	writeJSON(w, http.StatusOK, freezeResponseOf(sessionID, state, changed))
}

// authorizeFreeze requires both the high-risk key and the owner relation. The
// access engine's super-admin path short-circuits relations, so the owner tuple
// is checked explicitly here rather than inferred from a successful decision.
func (s *Server) authorizeFreeze(w http.ResponseWriter, r *http.Request, tenantID, sessionID uuid.UUID) (access.Principal, access.Decision, bool) {
	if s.cfg.Access == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("the identity surface is not wired in this deployment"))
		return access.Principal{}, access.Decision{}, false
	}
	principal, err := s.cfg.Access.Principal(r.Context(), tenantID)
	if err != nil {
		writeIdentityError(w, http.StatusUnauthorized, "invalid_session", "authentication required")
		return access.Principal{}, access.Decision{}, false
	}
	decision, err := s.cfg.Access.Authorize(r.Context(), principal, access.KeySessionFreeze, access.Resource{
		TenantID: tenantID, Type: "session", ID: sessionID.String(),
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return access.Principal{}, access.Decision{}, false
	}
	if decision.Denied() {
		writeDenied(w, decision)
		return access.Principal{}, access.Decision{}, false
	}
	owner, err := s.cfg.SessionStore.HasResourceRelation(r.Context(), tenantID, "session", sessionID.String(),
		store.RelationOwner, store.RelationSubjectAccount, principal.AccountID.String())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return access.Principal{}, access.Decision{}, false
	}
	if !owner {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error": "session.freeze requires the session owner relation",
			"code":  "freeze_authority_insufficient",
		})
		return access.Principal{}, access.Decision{}, false
	}
	return principal, decision, true
}

func (s *Server) auditFreezeAction(r *http.Request, tenantID uuid.UUID, principal access.Principal, freeze bool, scope access.Scope, reason string, changed bool) error {
	kind := store.AuthEventSessionUnfrozen
	action := "unfreeze"
	if freeze {
		kind = store.AuthEventSessionFrozen
		action = "freeze"
	}
	actor := principal.AccountID
	event := store.AuthEvent{
		TenantID:       tenantID,
		AccountID:      &actor,
		ActorAccountID: &actor,
		Kind:           kind,
		Result:         store.AuthResultOK,
		Detail: map[string]any{
			"sessionId": r.PathValue("id"),
			"action":    action,
			"scope":     string(scope),
			"reason":    reason,
			"changed":   changed,
		},
	}
	_, err := s.cfg.SessionStore.RecordAuthEvent(r.Context(), event)
	return err
}

func freezeResponseOf(sessionID uuid.UUID, state store.SessionFreezeState, changed bool) freezeResponse {
	out := freezeResponse{
		SessionID:           sessionID.String(),
		Frozen:              state.Frozen(),
		FrozenByScope:       state.FrozenByScope,
		FreezeReason:        state.FreezeReason,
		FrozenByDisplayName: state.FrozenByDisplayName,
		Changed:             changed,
	}
	if state.FrozenAt != nil {
		at := state.FrozenAt.UTC()
		out.FrozenAt = &at
	}
	if state.FrozenByAccountID != nil {
		id := state.FrozenByAccountID.String()
		out.FrozenByAccountID = &id
	}
	return out
}
