package store

// Owner-facing session listing (issue jixoai/keel#716).
//
// GET /v1/sessions projects a session summary from the session row, its first
// user.message (the title source, internal/sessiontitle) and the Bot binding.
// The owner tool needs the same basic face for a Bot-filterable, bounded list,
// but the visibility filter stays in the caller (access.Visible over
// resource_relations): this store method only returns the bounded candidate
// window scoped by tenant and optional botId. Archived sessions are excluded
// unless includeArchived is true, matching the HTTP list.
//
// The SQL reuses the projects.go dialect seam (projectQuery / projectRead /
// projectTime / projectTextID), so PostgreSQL and SQLite run one statement set.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/sessiontitle"
)

// SessionBrief is the thin list row the owner tool (and any other bounded
// caller) reads: identity, Bot binding, title, archive mark and timestamps.
type SessionBrief struct {
	TenantID  uuid.UUID
	SessionID uuid.UUID
	BotID     string
	Title     string
	Archived  bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ListSessionBriefs returns up to limit sessions of a tenant, newest
// updated_at first, optionally only those owned by botID. Archived sessions are
// included only when includeArchived is true. limit is clamped by
// identityListLimit; the caller still must apply access.Visible to the
// returned ids before exposing any row.
func (s *Store) ListSessionBriefs(ctx context.Context, tenantID uuid.UUID, botID string, includeArchived bool, limit int) ([]SessionBrief, error) {
	if tenantID == uuid.Nil {
		return nil, invalidIdentity("list session briefs", "tenant id is required")
	}
	botID = strings.TrimSpace(botID)
	bounded := identityListLimit(limit)
	payload := "e.payload"
	if s.sqlite == nil {
		payload = "e.payload::text"
	}
	query := `SELECT ` + s.projectTextID("s.session_id") + `, COALESCE(s.bot_id, ''),
       ` + s.projectTime("s.created_at") + `, ` + s.projectTime("s.updated_at") + `,
       CASE WHEN s.archived_at IS NULL THEN 0 ELSE 1 END,
       COALESCE((SELECT ` + payload + ` FROM events e
                  WHERE e.tenant_id = s.tenant_id AND e.session_id = s.session_id
                    AND e.kind = 'user.message'
                  ORDER BY e.seq LIMIT 1), '')
  FROM sessions s
 WHERE s.tenant_id = ?
   AND (? = '' OR s.bot_id = ?)
   AND (? = 1 OR s.archived_at IS NULL)
 ORDER BY s.updated_at DESC, s.session_id DESC
 LIMIT ?`
	archivedArg := 0
	if includeArchived {
		archivedArg = 1
	}
	var out []SessionBrief
	err := s.projectRead(ctx, tenantID, func(db projectDB) error {
		rows, err := db.Query(ctx, s.projectQuery(query),
			s.projectIDArg(tenantID), botID, botID, archivedArg, bounded)
		if err != nil {
			return err
		}
		defer rows.Close()
		out = make([]SessionBrief, 0, 8)
		for rows.Next() {
			var (
				rawID            string
				brief            SessionBrief
				created, updated sql.NullInt64
				archived         int64
				firstPayload     string
			)
			if err := rows.Scan(&rawID, &brief.BotID, &created, &updated, &archived, &firstPayload); err != nil {
				return err
			}
			sessionID, err := uuid.Parse(rawID)
			if err != nil {
				return fmt.Errorf("store: parse session id: %w", err)
			}
			brief.TenantID = tenantID
			brief.SessionID = sessionID
			brief.Archived = archived != 0
			if created.Valid {
				brief.CreatedAt = time.UnixMicro(created.Int64).UTC()
			}
			if updated.Valid {
				brief.UpdatedAt = time.UnixMicro(updated.Int64).UTC()
			}
			brief.Title = sessionTitleFromPayload(firstPayload)
			out = append(out, brief)
		}
		return rows.Err()
	})
	if errors.Is(err, ErrNoTenant) {
		return []SessionBrief{}, nil
	}
	if err != nil {
		return nil, identityWriteError("list session briefs", err)
	}
	return out, nil
}

// sessionTitleFromPayload derives the display title from the stored first
// user.message payload. Only its "text" field is read; a malformed or missing
// payload has no title, mirroring the HTTP list projection.
func sessionTitleFromPayload(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var payload struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return ""
	}
	return sessiontitle.Derive(payload.Text)
}
