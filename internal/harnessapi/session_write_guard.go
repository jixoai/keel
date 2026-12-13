package harnessapi

// Shared write-guard adapter for the product API (change keel-session-freeze).
//
// Every session content/execution handler calls requireWritableSession. The
// archive-vs-freeze decision itself lives in internal/sessionstate; this file
// only maps its typed errors onto the product API's stable wire codes.

import (
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/sessionstate"
)

const (
	codeSessionArchived = "session_archived"
	codeSessionFrozen   = "session_frozen"
)

// requireWritableSession guards one session write. A missing SessionStore is
// fail-closed: a deployment that forgot the store must not silently accept
// writes to frozen sessions. Tests that need the guard wire a real store.
func (s *Server) requireWritableSession(w http.ResponseWriter, r *http.Request, tenantID, sessionID uuid.UUID) bool {
	if s.cfg.SessionStore == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": "session state store is not wired",
			"code":  "session_state_unavailable",
		})
		return false
	}
	err := sessionstate.RequireWritable(r.Context(), s.cfg.SessionStore, tenantID, sessionID)
	switch {
	case err == nil:
		return true
	case errors.Is(err, sessionstate.ErrStoreUnavailable):
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": err.Error(),
			"code":  "session_state_unavailable",
		})
	case errors.Is(err, sessionstate.ErrSessionNotFound):
		writeErr(w, http.StatusNotFound, ErrSessionNotFound)
	case errors.Is(err, sessionstate.ErrSessionArchived):
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": err.Error(),
			"code":  codeSessionArchived,
		})
	case errors.Is(err, sessionstate.ErrSessionFrozen):
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": err.Error(),
			"code":  codeSessionFrozen,
		})
	default:
		writeErr(w, http.StatusInternalServerError, err)
	}
	return false
}
