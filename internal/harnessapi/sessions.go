package harnessapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/sessiontitle"
	"github.com/jixoai/keel/internal/store"
)

// Session listing and cancellation.
const (
	defaultSessionsLimit = 50
	maxSessionsLimit     = 200
	// sessionTitleLimit bounds the derived list title, in runes, including the
	// trailing ellipsis of a cut title. The rule itself lives in
	// internal/sessiontitle: the list, the search hits and the export page all
	// read one derivation.
	sessionTitleLimit = sessiontitle.Limit
)

// ErrBadCursor is a malformed pagination cursor (400).
var ErrBadCursor = errors.New("harnessapi: malformed pagination cursor")

// SessionBotSummary is the Bot identity embedded in a session row so the
// three work projections never need an N+1 Bot lookup. Title is the Bot's
// role/persona name (the product's "头衔").
type SessionBotSummary struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Title     string          `json:"title"`
	AccountID string          `json:"accountId,omitempty"`
	Avatar    json.RawMessage `json:"avatar,omitempty"`
}

// SessionSummary is one row of GET /v1/sessions. The six spec fields are
// sessionId, createdAt, updatedAt, lastSeq, runStatus, lastMessageAt;
// parentSessionId is additive and only present for sub-agent sessions.
type SessionSummary struct {
	SessionID string    `json:"sessionId"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	LastSeq   int64     `json:"lastSeq"`
	RunStatus string    `json:"runStatus"`
	// LastMessageAt is always present (null when the session has no events):
	// the spec makes it part of every item, not an omission.
	LastMessageAt *time.Time `json:"lastMessageAt"`
	// LastUserMessageAt is the Owner's latest active message in THIS session.
	// Bot replies do not advance it. Always present, null when no user message.
	LastUserMessageAt *time.Time `json:"lastUserMessageAt"`
	// LatestSessionCreatedAt is the newest session creation time among all
	// sessions of the same Bot. It is the aggregate that Projects L2 orders by.
	LatestSessionCreatedAt *time.Time `json:"latestSessionCreatedAt"`
	// Bot is nil for a pre-A4 unowned session.
	Bot             *SessionBotSummary `json:"bot,omitempty"`
	ParentSessionID string             `json:"parentSessionId,omitempty"`
	// Title is the display name the list renders: derived from the session's
	// FIRST user message by deriveSessionTitle, empty when the session has no
	// user message. Always present, so the client never has to fall back to
	// rendering the session id.
	Title string `json:"title"`
	// OwnerAccountID is the account named by the session's owner relation (the
	// Bot's Account, or the creator for an account-owned session). The list
	// uses it to separate 「我的」 from 「共享给我」 without a second read.
	OwnerAccountID string `json:"ownerAccountId,omitempty"`
	// CreatedByAccountID is the initiator, which may differ from the owner.
	CreatedByAccountID string `json:"createdByAccountId,omitempty"`
	// Freeze metadata (change keel-session-freeze). A frozen session stays in
	// the list; the client renders it read-only with actor and reason.
	Frozen              bool       `json:"frozen"`
	FrozenAt            *time.Time `json:"frozenAt,omitempty"`
	FrozenByAccountID   string     `json:"frozenByAccountId,omitempty"`
	FrozenByDisplayName string     `json:"frozenByDisplayName,omitempty"`
	FreezeReason        string     `json:"freezeReason,omitempty"`
	// OwnerDisplayName is the owner account's display name (best effort), so a
	// shared row can say 「由 X 共享」 without exposing credentials.
	OwnerDisplayName string `json:"ownerDisplayName,omitempty"`
	// Shared reports that at least one viewer/editor tuple exists on this
	// session: the owner has shared it with somebody.
	Shared bool `json:"shared"`
	// SharedWithMe is computed against the caller after the visibility filter:
	// a visible session owned by another account is a session shared with me.
	SharedWithMe bool `json:"sharedWithMe"`
	// ProjectChips are the session's Project memberships, server-ordered by
	// project activity. Always present as an array.
	ProjectChips []store.ProjectChip `json:"projectChips"`
}

// deriveSessionTitle is the harnessapi face of internal/sessiontitle: the
// title is a projection of the FIRST user.message text only, never of
// selection/attachments, and appending later messages never moves it. The
// package owns the rule; this wrapper keeps the list call site and its tests
// local.
func deriveSessionTitle(text string) string {
	return sessiontitle.Derive(text)
}

// SessionPage is one keyset page. NextCursor is empty on the last page.
type SessionPage struct {
	Sessions   []SessionSummary
	NextCursor string
	HasMore    bool
}

// SessionLister is the keyset session query. The production implementation is
// PGSessionLister (internal/harnessapi); tests supply a fake.
type SessionLister interface {
	ListSessionSummaries(ctx context.Context, tenantID uuid.UUID, limit int, after string) (SessionPage, error)
}

// SessionModeLister is the optional server-side work projection: mode is
// "bots" or "projects" (sessions is the default flat list). Implementations
// MUST order rows themselves; the client never sorts a mode.
type SessionModeLister interface {
	ListSessionSummariesMode(ctx context.Context, tenantID uuid.UUID, mode string, limit int, after string) (SessionPage, error)
}

// listSessions implements GET /v1/sessions?limit=&after=.
func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	if s.cfg.Sessions == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("session listing is not wired"))
		return
	}
	// Session visibility is a relation, not a scope: the list is filtered through
	// the engine's VisibleResources (A4.1). A deployment without the access seam
	// fails closed instead of listing every session in the tenant.
	if s.cfg.Access == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("session listing requires the identity access surface"))
		return
	}
	principal, err := s.cfg.Access.Principal(r.Context(), tenantID)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, errors.New("authentication required"))
		return
	}
	limit, err := queryInt(r, "limit", defaultSessionsLimit, 1, maxSessionsLimit)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	mode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("view")))
	if mode == "" {
		mode = strings.ToLower(strings.TrimSpace(r.URL.Query().Get("mode")))
	}
	switch mode {
	case "", "sessions":
		mode = "sessions"
	case "bots", "projects":
	default:
		writeErr(w, http.StatusBadRequest, fmt.Errorf("unknown view %q (want bots, projects or sessions)", mode))
		return
	}
	after := r.URL.Query().Get("after")
	var page SessionPage
	if mode == "sessions" {
		page, err = s.cfg.Sessions.ListSessionSummaries(r.Context(), tenantID, limit, after)
	} else if modeLister, ok := s.cfg.Sessions.(SessionModeLister); ok {
		page, err = modeLister.ListSessionSummariesMode(r.Context(), tenantID, mode, limit, after)
	} else {
		writeErr(w, http.StatusNotImplemented, fmt.Errorf("the %s work projection is not supported by this deployment", mode))
		return
	}
	if err != nil {
		if errors.Is(err, ErrBadCursor) {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if len(page.Sessions) > 0 {
		candidates := make([]string, 0, len(page.Sessions))
		for _, summary := range page.Sessions {
			candidates = append(candidates, summary.SessionID)
		}
		visible, err := s.cfg.Access.Visible(r.Context(), principal, access.KeySessionRead, "session", candidates)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		if !visible.Allowed() {
			writeDenied(w, visible.Decision)
			return
		}
		allowed := make(map[string]bool, len(visible.IDs))
		for _, id := range visible.IDs {
			allowed[id] = true
		}
		filtered := page.Sessions[:0]
		for _, summary := range page.Sessions {
			if allowed[summary.SessionID] {
				filtered = append(filtered, summary)
			}
		}
		page.Sessions = filtered
	}
	// Project chips are a store-side join, not a per-row client lookup. A
	// deployment without the identity store still answers with empty arrays.
	if s.cfg.Identity != nil && len(page.Sessions) > 0 {
		ids := make([]uuid.UUID, 0, len(page.Sessions))
		for _, summary := range page.Sessions {
			if id, err := uuid.Parse(summary.SessionID); err == nil {
				ids = append(ids, id)
			}
		}
		chips, err := s.cfg.Identity.ListProjectChipsForSessions(r.Context(), tenantID, ids)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		for i := range page.Sessions {
			id, err := uuid.Parse(page.Sessions[i].SessionID)
			if err != nil {
				continue
			}
			page.Sessions[i].ProjectChips = chips[id]
		}
	}
	for i := range page.Sessions {
		if page.Sessions[i].ProjectChips == nil {
			page.Sessions[i].ProjectChips = []store.ProjectChip{}
		}
		summary := &page.Sessions[i]
		// The visibility filter above is the authority: a row that survived it is
		// readable. If its owner is another account, it reached me through a
		// share (direct, group or team), so the list can offer 「共享给我」.
		if summary.OwnerAccountID != "" && summary.OwnerAccountID != principal.AccountID.String() {
			summary.SharedWithMe = true
		}
		if summary.RunStatus == "" {
			summary.RunStatus = "idle"
		}
		if s.cfg.RunStatus != nil {
			if sessionID, err := uuid.Parse(summary.SessionID); err == nil {
				if override, ok := s.cfg.RunStatus(tenantID, sessionID); ok && override != "" {
					summary.RunStatus = override
				}
			}
		}
		if summary.ParentSessionID == "" && s.cfg.Parents != nil {
			if sessionID, err := uuid.Parse(summary.SessionID); err == nil {
				if parent, ok := s.cfg.Parents.ParentOf(sessionID); ok {
					summary.ParentSessionID = parent
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sessions":   page.Sessions,
		"nextCursor": page.NextCursor,
		"hasMore":    page.HasMore,
	})
}

// archiveSession implements DELETE /v1/sessions/{id}: a soft delete. The
// session leaves the list; every event, run and usage row stays — the ledger
// is the metering and audit truth and a product call never deletes it.
// Idempotent: deleting an existing (already archived) session succeeds again;
// a missing or foreign session is a 404, never a silent success.
func (s *Server) archiveSession(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := tenantFrom(w, r)
	if !ok {
		return
	}
	sessionID, ok := sessionFrom(w, r)
	if !ok {
		return
	}
	if s.cfg.ArchiveSession == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("session archiving is not wired"))
		return
	}
	found, err := s.cfg.ArchiveSession(r.Context(), tenantID, sessionID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if !found {
		writeErr(w, http.StatusNotFound, errors.New("session not found"))
		return
	}
	s.identityChanged(tenantID, IdentityEventSessions)
	writeJSON(w, http.StatusOK, map[string]any{"sessionId": sessionID.String(), "archived": true})
}

// cancelSession implements POST /v1/sessions/{id}/cancel. It is idempotent: a
// repeated call reports the same terminal state, never a second cancellation.
func (s *Server) cancelSession(w http.ResponseWriter, r *http.Request) {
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
	if s.cfg.Cancel == nil {
		writeJSON(w, http.StatusNotImplemented, map[string]any{
			"error":  "cancel seam is not wired: the kernel needs a run-cancellation primitive (Finish with Outcome=cancelled) or the worker must register with harnessext.RunControl",
			"status": "not_wired",
		})
		return
	}
	result, err := s.cfg.Cancel(r.Context(), tenantID, sessionID)
	if err != nil {
		switch {
		case errors.Is(err, ErrSessionNotFound):
			writeErr(w, http.StatusNotFound, errors.New("session not found"))
		case errors.Is(err, ErrExternalSession):
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":  "session is owned by an external backend; there is no native run to cancel",
				"status": result.Status,
				"detail": result.Detail,
			})
		case errors.Is(err, harnessext.ErrCancelUnavailable):
			writeJSON(w, http.StatusNotImplemented, map[string]any{
				"error":  err.Error(),
				"status": result.Status,
				"detail": result.Detail,
			})
		default:
			writeErr(w, http.StatusInternalServerError, err)
		}
		return
	}
	decisionsCancelled := 0
	if result.Cancelled && s.cfg.Decisions != nil {
		decisionsCancelled = s.cfg.Decisions.CancelSession(r.Context(), tenantID, sessionID, "session cancelled")
	}
	status := http.StatusOK
	if result.Status == "cancelling" {
		status = http.StatusAccepted
	}
	writeJSON(w, status, map[string]any{
		"sessionId":          sessionID,
		"status":             result.Status,
		"runStatus":          result.RunStatus,
		"cancelled":          result.Cancelled,
		"detail":             result.Detail,
		"decisionsCancelled": decisionsCancelled,
	})
}
