package harnessapi

import (
	"context"
	"database/sql"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/store/storage"
)

// PGSessionLister answers GET /v1/sessions with keyset pagination: the cursor
// is (updated_at, session_id), so pages are stable even while sessions are
// being written (no OFFSET drift, no duplicates).
//
// On PostgreSQL the read seam is the storage contract, not a driver pool: the
// fallback is the store's control-database handle (Store.ControlDB()) and the
// RLS path is the existing tenant-scoped transaction (Store.TenantScoped).
// When the store has the RLS tenant pool, every page query runs inside a
// tenant-scoped transaction (set_config('app.tenant_id')): the listing is then
// filtered twice — once by its own predicate, once by row-level security. That
// is the request-path proof the spec asks for ("应用连接 MUST 是非 owner 角色，
// 并在事务内设置 app.tenant_id"), not just a storage-seam demonstration.
//
// On SQLite the same projection is the tenant-file query in
// sessions_sqlite.go (Store.TenantRead). The PostgreSQL SQL never runs against
// a SQLite handle; the search/export query seams (session_query_pg.go) remain
// PostgreSQL-only and keep failing closed with their historical error.
type PGSessionLister struct {
	db     storage.DB
	store  *store.Store
	sqlite bool
}

// NewPGSessionLister builds the production session lister over a store.
func NewPGSessionLister(st *store.Store) *PGSessionLister {
	if st == nil {
		return nil
	}
	switch st.Backend() {
	case store.BackendPostgres:
		return &PGSessionLister{db: st.ControlDB(), store: st}
	case store.BackendSQLite:
		// The tenant-file projection lives in sessions_sqlite.go; the
		// PostgreSQL SQL must never run against the control file.
		return &PGSessionLister{store: st, sqlite: true}
	default:
		return &PGSessionLister{store: st}
	}
}

// sessionSelect is the whole list projection in one round trip: the session
// row, its run status, the last event time, and the title source — the text of
// the session's first user.message, read with a lateral so the page never
// degrades into a per-row query. Only the payload's "text" field is read: the
// title must never pick up selection/attachments JSON. Archived sessions
// (deleted from the user's view by DELETE /v1/sessions/{id}) leave the list;
// their ledger rows stay.
const sessionSelect = `SELECT s.session_id, s.created_at, s.updated_at,
       GREATEST(s.next_seq - 1, 0) AS last_seq,
       COALESCE(r.status, '') AS run_status,
       (SELECT max(e.created_at) FROM events e
         WHERE e.tenant_id = s.tenant_id AND e.session_id = s.session_id) AS last_message_at,
       COALESCE(first_input.text, '') AS first_input_text,
       COALESCE(owner_rel.subject_id, s.account_id::text, '') AS owner_account_id,
       COALESCE(s.created_by_account_id::text, '') AS created_by_account_id,
       COALESCE(owner_account.display_name, owner_account.username, '') AS owner_display_name,
       EXISTS (
         SELECT 1 FROM resource_relations rr
          WHERE rr.tenant_id = s.tenant_id AND rr.resource_type = 'session'
            AND rr.resource_id = s.session_id::text
            AND rr.relation IN ('viewer', 'editor')
       ) AS shared
  FROM sessions s
  LEFT JOIN runs r ON r.tenant_id = s.tenant_id AND r.session_id = s.session_id
  LEFT JOIN LATERAL (
       SELECT e.payload ->> 'text' AS text
         FROM events e
        WHERE e.tenant_id = s.tenant_id AND e.session_id = s.session_id
          AND e.kind = 'user.message'
        ORDER BY e.seq
        LIMIT 1
  ) first_input ON true
  LEFT JOIN LATERAL (
       SELECT rr.subject_id
         FROM resource_relations rr
        WHERE rr.tenant_id = s.tenant_id AND rr.resource_type = 'session'
          AND rr.resource_id = s.session_id::text
          AND rr.relation = 'owner' AND rr.subject_type = 'account'
        ORDER BY rr.subject_id
        LIMIT 1
  ) owner_rel ON true
  LEFT JOIN accounts owner_account
    ON owner_account.tenant_id = s.tenant_id
   AND owner_account.account_id::text = owner_rel.subject_id
 WHERE s.tenant_id = $1
   AND s.archived_at IS NULL`

// ListSessionSummaries reads one page, newest activity first.
func (l *PGSessionLister) ListSessionSummaries(ctx context.Context, tenantID uuid.UUID, limit int, after string) (SessionPage, error) {
	if l == nil {
		return SessionPage{}, fmt.Errorf("harnessapi: session lister is not configured")
	}
	if l.sqlite {
		return l.listSessionSummariesSQLite(ctx, tenantID, limit, after)
	}
	if l.db == nil {
		return SessionPage{}, fmt.Errorf("harnessapi: session lister is not configured")
	}
	if limit <= 0 || limit > maxSessionsLimit {
		limit = defaultSessionsLimit
	}
	query := sessionSelect + `
 ORDER BY s.updated_at DESC, s.session_id DESC
 LIMIT $2`
	args := []any{tenantID, limit + 1}
	if after != "" {
		cursor, err := decodeSessionCursor(after)
		if err != nil {
			return SessionPage{}, err
		}
		query = sessionSelect + `
   AND (s.updated_at, s.session_id) < ($2::timestamptz, $3::uuid)
 ORDER BY s.updated_at DESC, s.session_id DESC
 LIMIT $4`
		args = []any{tenantID, cursor.updatedAt, cursor.sessionID, limit + 1}
	}
	type row struct {
		summary SessionSummary
		updated time.Time
		id      uuid.UUID
	}
	collected := make([]row, 0, limit+1)
	// collect reads one page into collected. It runs inside the tenant-scoped
	// transaction when the store has the RLS pool, so the rows are fully drained
	// before the transaction commits (a portal cannot outlive its transaction).
	collect := func(querier storage.Queryer) error {
		rows, err := querier.Query(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				sessionID     uuid.UUID
				createdAt     time.Time
				updatedAt     time.Time
				lastSeq       int64
				runStatus     string
				lastMessageAt sql.NullTime
				firstInput    sql.NullString
				ownerAccount  string
				createdBy     string
				ownerName     string
				shared        bool
			)
			if err := rows.Scan(&sessionID, &createdAt, &updatedAt, &lastSeq, &runStatus, &lastMessageAt, &firstInput,
				&ownerAccount, &createdBy, &ownerName, &shared); err != nil {
				return fmt.Errorf("harnessapi: scan session: %w", err)
			}
			summary := SessionSummary{
				SessionID:          sessionID.String(),
				CreatedAt:          createdAt.UTC(),
				UpdatedAt:          updatedAt.UTC(),
				LastSeq:            lastSeq,
				RunStatus:          runStatus,
				Title:              deriveSessionTitle(firstInput.String),
				OwnerAccountID:     ownerAccount,
				CreatedByAccountID: createdBy,
				OwnerDisplayName:   ownerName,
				Shared:             shared,
			}
			if lastMessageAt.Valid {
				at := lastMessageAt.Time.UTC()
				summary.LastMessageAt = &at
			}
			collected = append(collected, row{summary: summary, updated: updatedAt, id: sessionID})
		}
		return rows.Err()
	}
	if l.store != nil && l.store.RLSEnabled() {
		if err := l.store.TenantScoped(ctx, tenantID, func(tx store.TenantTx) error {
			return collect(tx)
		}); err != nil {
			return SessionPage{}, fmt.Errorf("harnessapi: list sessions: %w", err)
		}
	} else if err := collect(l.db); err != nil {
		return SessionPage{}, fmt.Errorf("harnessapi: list sessions: %w", err)
	}

	page := SessionPage{HasMore: len(collected) > limit}
	if page.HasMore {
		collected = collected[:limit]
	}
	page.Sessions = make([]SessionSummary, 0, len(collected))
	for _, entry := range collected {
		page.Sessions = append(page.Sessions, entry.summary)
	}
	if page.HasMore && len(collected) > 0 {
		last := collected[len(collected)-1]
		page.NextCursor = encodeSessionCursor(last.updated, last.id)
	}
	return page, nil
}

type sessionCursor struct {
	updatedAt time.Time
	sessionID uuid.UUID
}

func encodeSessionCursor(updatedAt time.Time, sessionID uuid.UUID) string {
	raw := strconv.FormatInt(updatedAt.UnixMicro(), 10) + ":" + sessionID.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeSessionCursor(cursor string) (sessionCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(cursor))
	if err != nil {
		return sessionCursor{}, fmt.Errorf("%w: not base64url", ErrBadCursor)
	}
	parts := strings.SplitN(string(raw), ":", 2)
	if len(parts) != 2 {
		return sessionCursor{}, fmt.Errorf("%w: expected <unixMicro>:<uuid>", ErrBadCursor)
	}
	micros, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return sessionCursor{}, fmt.Errorf("%w: bad timestamp", ErrBadCursor)
	}
	sessionID, err := uuid.Parse(parts[1])
	if err != nil {
		return sessionCursor{}, fmt.Errorf("%w: bad session id", ErrBadCursor)
	}
	return sessionCursor{updatedAt: time.UnixMicro(micros).UTC(), sessionID: sessionID}, nil
}
