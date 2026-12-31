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
	// session to exist. The store's write path reports ErrNoSession for a
	// missing or foreign session (404, no existence leak).
	current, err := s.cfg.Store.GetSessionAccessMode(r.Context(), tenantID, sessionID)
	if err != nil {
		if errors.Is(err, store.ErrNoSession) || errors.Is(err, store.ErrNotFound) {
			writeErr(w, http.StatusNotFound, store.ErrNoSession)
			return
		}
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if current == mode {
		writeJSON(w, http.StatusOK, map[string]any{
			"sessionId":  sessionID.String(),
			"accessMode": current,
			"changed":    false,
		})
		return
	}
	persisted, changed, err := s.cfg.Store.SetSessionAccessMode(r.Context(), tenantID, sessionID, mode)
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
		s.auditSessionAccessMode(r, tenantID, sessionID, current, persisted)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sessionId":  sessionID.String(),
		"accessMode": persisted,
		"changed":    changed,
	})
}

// auditSessionAccessMode records one accepted mode change in auth_events:
// before and after mode plus the actor; never any session content.
func (s *Server) auditSessionAccessMode(r *http.Request, tenantID, sessionID uuid.UUID, before, after string) {
	if s.cfg.Store == nil || s.cfg.Logger == nil {
		return
	}
	event := store.AuthEvent{
		TenantID: tenantID,
		Kind:     auditSessionAccessMode,
		Result:   store.AuthResultOK,
		Detail: map[string]any{
			"sessionId": sessionID.String(),
			"before":    before,
			"after":     after,
		},
	}
	if principal, ok := auth.PrincipalFromContext(r.Context()); ok && principal.AccountID != uuid.Nil {
		actor := principal.AccountID
		event.ActorAccountID = &actor
	}
	if _, err := s.cfg.Store.RecordAuthEvent(context.WithoutCancel(r.Context()), event); err != nil {
		s.cfg.Logger.Warn("audit session access mode",
			"tenant_id", tenantID, "session_id", sessionID, "err", err)
	}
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
