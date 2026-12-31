package httpapi

// Session access-mode API (change keel-composer-model-context-access, #745).
//
//	PATCH /v1/sessions/{id}/access-mode   {"accessMode": "ask"|"auto"|"full"}
//
// The read rides GET /v1/sessions/{id} (sessionView, pending_inputs.go). The
// write is a session metadata action: the outer accessgate requires
// session.write on the session resource; a frozen session keeps its policy
// (freeze is a content lock, not a metadata lock — same class as freeze/
// unfreeze), so this route is not freeze-guarded. Every accepted change is
// audited in auth_events as `session.access_mode` (before/after mode, actor);
// an unchanged write is an idempotent `changed:false` with no second audit row.
//
// Human-only: switching a session to `full` lifts the human confirmation gate
// for host commands, sandboxes and destructive MCP tools. A bot or service
// credential holding session.write (the tenant-admin and bot-operator presets
// carry it, and a Bot's Harness may name it) must never escalate its own
// session: the handler requires an authenticated human principal and refuses a
// machine key outright (the same rule as policy and plugin approvals). It also
// requires the authorization surface to be wired, so an auth-less runtime
// (cmd/runtime) cannot reach the route. The audit row is fail-closed: when the
// audit write fails the mode change is rolled back and the request answers 500,
// never a silent success.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/store"
)

const (
	// codeAccessModeInvalid is the stable refusal code for an unknown mode.
	codeAccessModeInvalid = "invalid_access_mode"
	// codeAccessModeMachineForbidden is the stable refusal code for a machine
	// principal (bot or service key) attempting an access-mode change.
	codeAccessModeMachineForbidden = "machine_principal_forbidden"
	// codeAccessModeAuditFailed is the stable refusal code when the audit row
	// could not be written and the mode was rolled back.
	codeAccessModeAuditFailed = "audit_failed"
	// auditSessionAccessMode is the auth_events kind of an accepted mode change.
	auditSessionAccessMode = "session.access_mode"
)

// registerAccessModeRoutes mounts the session access-mode write.
func (s *Server) registerAccessModeRoutes() {
	s.mux.HandleFunc("PATCH /v1/sessions/{id}/access-mode", s.patchSessionAccessMode)
}

// sessionAccessModeBody is the PATCH body. A missing or blank field is refused
// instead of silently resetting to the default: a client that means `ask`
// says `ask`.
type sessionAccessModeBody struct {
	AccessMode string `json:"accessMode"`
}

func (s *Server) patchSessionAccessMode(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, errors.New("X-Tenant-ID is required"))
		return
	}
	sessionID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("bad session id: %w", err))
		return
	}
	if s.cfg.Store == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("store is not wired"))
		return
	}
	if !s.authorizeSessionAccessModeWrite(w, r, tenantID) {
		return
	}
	var body sessionAccessModeBody
	if err := decodeBody(w, r, s.cfg.MaxBody, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	mode := strings.TrimSpace(body.AccessMode)
	if mode == "" {
		writeInputCode(w, http.StatusBadRequest, codeAccessModeInvalid, "accessMode is required (ask, auto or full)")
		return
	}
	if !store.ValidAccessMode(mode) {
		writeInputCode(w, http.StatusBadRequest, codeAccessModeInvalid,
			fmt.Sprintf("accessMode must be ask, auto or full, got %q", mode))
		return
	}
	// A read is allowed on an archived session; a metadata write needs the
	// session to exist. The store's transition reports ErrNoSession for a
	// missing or foreign session (404, no existence leak) and returns the
	// before/after pair read and written inside one transaction, so the audit
	// row can never carry a stale "before" under concurrent writers.
	before, persisted, changed, err := s.cfg.Store.TransitionSessionAccessMode(r.Context(), tenantID, sessionID, mode)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrInvalidAccessMode):
			writeInputCode(w, http.StatusBadRequest, codeAccessModeInvalid, err.Error())
		case errors.Is(err, store.ErrNoSession) || errors.Is(err, store.ErrNotFound):
			writeErr(w, http.StatusNotFound, store.ErrNoSession)
		default:
			writeErr(w, http.StatusInternalServerError, err)
		}
		return
	}
	if changed {
		if err := s.auditSessionAccessMode(r, tenantID, sessionID, before, persisted); err != nil {
			// Fail closed: a mode change without its audit row is rolled back
			// and reported as an error, so a retry can write both again.
			if _, _, _, rollbackErr := s.cfg.Store.TransitionSessionAccessMode(context.WithoutCancel(r.Context()), tenantID, sessionID, before); rollbackErr != nil {
				s.cfg.Logger.Error("session access mode audit failed and rollback failed",
					"tenant_id", tenantID, "session_id", sessionID, "err", rollbackErr)
			}
			writeInputCode(w, http.StatusInternalServerError, codeAccessModeAuditFailed,
				"the access-mode audit row could not be written; the change was rolled back")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sessionId":  sessionID.String(),
		"accessMode": persisted,
		"changed":    changed,
	})
}

// authorizeSessionAccessModeWrite enforces "who may change the mode": an
// authenticated human principal (browser session or the local desktop
// administrator) with the authorization surface wired. A machine key (bot or
// service) is refused outright even when its account holds session.write and an
// editor relation: a bot must never lift the human confirmation gate for its
// own session. A principal from another tenant is refused. The outer accessgate
// still decides the session.write key + relation for the human; this check is
// the human-only rule it cannot express.
func (s *Server) authorizeSessionAccessModeWrite(w http.ResponseWriter, r *http.Request, tenantID uuid.UUID) bool {
	edge, ok := auth.PrincipalFromContext(r.Context())
	if !ok || edge.AccountID == uuid.Nil {
		writeInputCode(w, http.StatusUnauthorized, "authentication_required",
			"authentication required to change a session's access mode")
		return false
	}
	if edge.IsMachine() {
		writeInputCode(w, http.StatusForbidden, codeAccessModeMachineForbidden,
			"a machine key cannot change a session's access mode; a human must decide")
		return false
	}
	if edge.TenantID != uuid.Nil && edge.TenantID != tenantID {
		writeInputCode(w, http.StatusForbidden, "tenant_mismatch",
			"the principal belongs to another tenant")
		return false
	}
	if s.cfg.Access == nil {
		writeInputCode(w, http.StatusServiceUnavailable, "access_unwired",
			"the authorization surface is not wired in this deployment")
		return false
	}
	return true
}

// auditSessionAccessMode records one accepted mode change in auth_events:
// before and after mode plus the actor identity (account, kind, bot id, key
// id); never any session content. A write failure is returned to the caller,
// which rolls the mode back and answers 500 (fail closed).
func (s *Server) auditSessionAccessMode(r *http.Request, tenantID, sessionID uuid.UUID, before, after string) error {
	if s.cfg.Store == nil {
		return errors.New("store is not wired for the access-mode audit")
	}
	detail := map[string]any{
		"sessionId": sessionID.String(),
		"before":    before,
		"after":     after,
	}
	event := store.AuthEvent{
		TenantID: tenantID,
		Kind:     auditSessionAccessMode,
		Result:   store.AuthResultOK,
		Detail:   detail,
	}
	if principal, ok := auth.PrincipalFromContext(r.Context()); ok {
		if principal.AccountID != uuid.Nil {
			actor := principal.AccountID
			event.ActorAccountID = &actor
			detail["actorAccountId"] = principal.AccountID.String()
		}
		detail["actorKind"] = principal.Kind
		if principal.BotID != "" {
			detail["botId"] = principal.BotID
		}
		if principal.KeyID != uuid.Nil {
			detail["keyId"] = principal.KeyID.String()
		}
	}
	if _, err := recordAccessModeAuditEvent(s.cfg.Store, context.WithoutCancel(r.Context()), event); err != nil {
		return err
	}
	return nil
}

// recordAccessModeAuditEvent is the audit write seam: production is
// (*store.Store).RecordAuthEvent; a white-box test swaps it to prove the
// fail-closed rollback when the audit store refuses the row.
var recordAccessModeAuditEvent = func(st *store.Store, ctx context.Context, event store.AuthEvent) (int64, error) {
	return st.RecordAuthEvent(ctx, event)
}

// sessionAccessModeOf reads a session's mode for the session view projection:
// a missing/foreign session is simply absent from the body (the caller already
// proved existence through SessionOwner), and an unknown value never leaks.
func (s *Server) sessionAccessModeOf(r *http.Request, tenantID, sessionID uuid.UUID) (string, bool) {
	if s.cfg.Store == nil {
		return "", false
	}
	mode, err := s.cfg.Store.GetSessionAccessMode(r.Context(), tenantID, sessionID)
	if err != nil || !store.ValidAccessMode(mode) {
		return "", false
	}
	return mode, true
}
