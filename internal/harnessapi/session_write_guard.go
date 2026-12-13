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

// requireWritableSession guards one session write.
//
// A nil SessionStore means this deployment has no durable freeze feature at
// all: freeze/unfreeze themselves answer 503 (see session_freeze.go), the
// capability reports false, and there are therefore no frozen rows to protect.
// Refusing every write instead would break a harness-only deployment rather
// than make it stricter. `session_query.go` already treats the same seam as
// "absent feature", so nil is an established shape here, not a misconfiguration.
// A wired store still refuses archived and frozen sessions.
func (s *Server) requireWritableSession(w http.ResponseWriter, r *http.Request, tenantID, sessionID uuid.UUID) bool {
	if s.cfg.SessionStore == nil {
		return true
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
