package harnessapi

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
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
       COALESCE(rh.status, rl.status, '') AS run_status,
       (SELECT max(e.created_at) FROM events e
         WHERE e.tenant_id = s.tenant_id AND e.session_id = s.session_id) AS last_message_at,
       (SELECT max(e.created_at) FROM events e
         WHERE e.tenant_id = s.tenant_id AND e.session_id = s.session_id
           AND e.kind = 'user.message') AS last_user_message_at,
       (SELECT max(s2.created_at) FROM sessions s2
         WHERE s2.tenant_id = s.tenant_id AND s2.bot_id = s.bot_id
           AND s2.archived_at IS NULL
           AND NOT EXISTS (
             SELECT 1 FROM resource_relations rr
              WHERE rr.tenant_id = s2.tenant_id AND rr.resource_type = 'session'
                AND rr.resource_id = s2.session_id::text
                AND rr.relation IN ('viewer', 'editor')
                AND NOT (rr.relation = 'editor' AND rr.subject_type = 'account' AND rr.subject_id = rr.created_by::text))) AS latest_session_created_at,
       COALESCE(first_input.text, '') AS first_input_text,
       COALESCE(owner_rel.subject_id, s.account_id::text, '') AS owner_account_id,
COALESCE(s.created_by_account_id::text, '') AS created_by_account_id,
	       s.frozen_at AS frozen_at,
	       COALESCE(s.frozen_by_account_id::text, '') AS frozen_by_account_id,
	       COALESCE(frozen_account.display_name, frozen_account.username, '') AS frozen_by_display_name,
	       COALESCE(s.freeze_reason, '') AS freeze_reason,
	       COALESCE(owner_account.display_name, owner_account.username, '') AS owner_display_name,
       EXISTS (
         SELECT 1 FROM resource_relations rr
          WHERE rr.tenant_id = s.tenant_id AND rr.resource_type = 'session'
            AND rr.resource_id = s.session_id::text
            AND rr.relation IN ('viewer', 'editor')
                AND NOT (rr.relation = 'editor' AND rr.subject_type = 'account' AND rr.subject_id = rr.created_by::text)
       ) AS shared,
       COALESCE(b.bot_id, '') AS bot_id,
       COALESCE(b.name, '') AS bot_name,
       COALESCE(bot_role.name, '') AS bot_title,
       COALESCE(bot_profile.account_id::text, '') AS bot_account_id,
       COALESCE(b.avatar::text, '') AS bot_avatar,
       s.updated_at AS work_sort
  FROM sessions s
  LEFT JOIN runs rh ON rh.tenant_id = s.tenant_id AND rh.run_id = s.head_run_id
  LEFT JOIN runs rl ON rl.tenant_id = s.tenant_id AND rl.run_id = s.last_run_id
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
  LEFT JOIN accounts frozen_account
    ON frozen_account.tenant_id = s.tenant_id
   AND frozen_account.account_id = s.frozen_by_account_id
  LEFT JOIN bots b
    ON b.tenant_id = s.tenant_id AND b.bot_id = s.bot_id
  LEFT JOIN profiles bot_profile
    ON bot_profile.tenant_id = b.tenant_id AND bot_profile.profile_id = b.profile_id
  LEFT JOIN roles bot_role
    ON bot_role.tenant_id = bot_profile.tenant_id AND bot_role.role_id = bot_profile.role_id
 WHERE s.tenant_id = $1
   AND s.archived_at IS NULL`

// botActivityJoin computes the Bot-level ordering key: the Owner's latest
// user.message across every session of this Bot. Bot replies never appear.
const botActivityJoin = `LEFT JOIN LATERAL (
       SELECT max(e.created_at) AS at
         FROM events e
         JOIN sessions s3 ON s3.tenant_id = e.tenant_id AND s3.session_id = e.session_id
        WHERE s3.tenant_id = s.tenant_id AND s3.bot_id = s.bot_id
          AND s3.archived_at IS NULL AND e.kind = 'user.message'
          AND NOT EXISTS (
            SELECT 1 FROM resource_relations rr
             WHERE rr.tenant_id = s3.tenant_id AND rr.resource_type = 'session'
               AND rr.resource_id = s3.session_id::text
               AND rr.relation IN ('viewer', 'editor')
                AND NOT (rr.relation = 'editor' AND rr.subject_type = 'account' AND rr.subject_id = rr.created_by::text))
  ) bot_activity ON true`

const sharedSessionExists = `EXISTS (
         SELECT 1 FROM resource_relations rr
          WHERE rr.tenant_id = s.tenant_id AND rr.resource_type = 'session'
            AND rr.resource_id = s.session_id::text
            AND rr.relation IN ('viewer', 'editor')
            AND NOT (rr.relation = 'editor' AND rr.subject_type = 'account' AND rr.subject_id = rr.created_by::text))`

// ListSessionSummaries reads the default Sessions projection (updated_at).
func (l *PGSessionLister) ListSessionSummaries(ctx context.Context, tenantID uuid.UUID, limit int, after string) (SessionPage, error) {
	return l.listSessionSummaries(ctx, tenantID, "sessions", limit, after)
}

// ListSessionSummariesMode reads one of the server-ordered work projections.
// Bots: the Bot's latest Owner message, then session updated_at. Projects:
// session created_at (the L2 "latest" key). Both exclude shared sessions, as
// the work-navigation spec requires.
func (l *PGSessionLister) ListSessionSummariesMode(ctx context.Context, tenantID uuid.UUID, mode string, limit int, after string) (SessionPage, error) {
	if mode != "bots" && mode != "projects" {
		return SessionPage{}, fmt.Errorf("harnessapi: unknown session mode %q", mode)
	}
	if l != nil && l.sqlite {
		return l.listSessionSummariesSQLiteMode(ctx, tenantID, mode, limit, after)
	}
	return l.listSessionSummaries(ctx, tenantID, mode, limit, after)
}

func (l *PGSessionLister) listSessionSummaries(ctx context.Context, tenantID uuid.UUID, mode string, limit int, after string) (SessionPage, error) {
	if l == nil {
		return SessionPage{}, fmt.Errorf("harnessapi: session lister is not configured")
	}
	if l.sqlite {
		return l.listSessionSummariesSQLiteMode(ctx, tenantID, mode, limit, after)
	}
	if l.db == nil {
		return SessionPage{}, fmt.Errorf("harnessapi: session lister is not configured")
	}
	if limit <= 0 || limit > maxSessionsLimit {
		limit = defaultSessionsLimit
	}
	query := sessionSelect
	sortExpr := "s.updated_at"
	if mode != "sessions" {
		query = strings.Replace(query, "s.updated_at AS work_sort", "@@SORT@@ AS work_sort", 1)
		// Bots and Projects never render shared sessions.
		query += " AND NOT " + sharedSessionExists
	}
	switch mode {
	case "sessions":
		query += `
			ORDER BY s.updated_at DESC, s.session_id DESC
			LIMIT $2`
		if after != "" {
			cursor, err := decodeSessionCursor(after)
			if err != nil {
				return SessionPage{}, err
			}
			query = sessionSelect + `
			   AND (s.updated_at, s.session_id) < ($2::timestamptz, $3::uuid)
			 ORDER BY s.updated_at DESC, s.session_id DESC
			 LIMIT $4`
			return l.collectSessionPage(ctx, tenantID, mode, limit, query,
				[]any{tenantID, cursor.updatedAt, cursor.sessionID, limit + 1})
		}
		return l.collectSessionPage(ctx, tenantID, mode, limit, query, []any{tenantID, limit + 1})
	case "bots":
		query = strings.Replace(query, " WHERE s.tenant_id = $1", " "+botActivityJoin+" WHERE s.tenant_id = $1", 1)
		query = strings.Replace(query, "@@SORT@@", "COALESCE(bot_activity.at, 'epoch'::timestamptz)", 1)
		sortExpr = "COALESCE(bot_activity.at, 'epoch'::timestamptz)"
		query += " AND s.bot_id IS NOT NULL"
		query += `
			ORDER BY ` + sortExpr + ` DESC, s.updated_at DESC, s.session_id DESC
			LIMIT $2`
		if after != "" {
			cursor, err := decodeWorkCursor(after, "bots")
			if err != nil {
				return SessionPage{}, err
			}
			query = strings.TrimSuffix(query, `
			ORDER BY `+sortExpr+` DESC, s.updated_at DESC, s.session_id DESC
			LIMIT $2`)
			query += `
			   AND (` + sortExpr + `, s.updated_at, s.session_id) < ($2::timestamptz, $3::timestamptz, $4::uuid)
			 ORDER BY ` + sortExpr + ` DESC, s.updated_at DESC, s.session_id DESC
			 LIMIT $5`
			return l.collectSessionPage(ctx, tenantID, mode, limit, query,
				[]any{tenantID, cursor.sort, cursor.updated, cursor.id, limit + 1})
		}
		return l.collectSessionPage(ctx, tenantID, mode, limit, query, []any{tenantID, limit + 1})
	case "projects":
		query = strings.Replace(query, "@@SORT@@", "s.created_at", 1)
		sortExpr = "s.created_at"
		query += ` AND EXISTS (
			SELECT 1 FROM project_sessions ps
			 WHERE ps.tenant_id = s.tenant_id AND ps.session_id = s.session_id)`
		query += `
			ORDER BY s.created_at DESC, s.session_id DESC
			LIMIT $2`
		if after != "" {
			cursor, err := decodeWorkCursor(after, "projects")
			if err != nil {
				return SessionPage{}, err
			}
			query = strings.Replace(sessionSelect, "s.updated_at AS work_sort", "s.created_at AS work_sort", 1) + ` AND NOT ` + sharedSessionExists + ` AND EXISTS (
				SELECT 1 FROM project_sessions ps
				 WHERE ps.tenant_id = s.tenant_id AND ps.session_id = s.session_id)
			   AND (s.created_at, s.session_id) < ($2::timestamptz, $3::uuid)
			 ORDER BY s.created_at DESC, s.session_id DESC
			 LIMIT $4`
			return l.collectSessionPage(ctx, tenantID, mode, limit, query,
				[]any{tenantID, cursor.sort, cursor.id, limit + 1})
		}
		return l.collectSessionPage(ctx, tenantID, mode, limit, query, []any{tenantID, limit + 1})
	default:
		return SessionPage{}, fmt.Errorf("harnessapi: unknown session mode %q", mode)
	}
}

func (l *PGSessionLister) collectSessionPage(ctx context.Context, tenantID uuid.UUID, mode string, limit int, query string, args []any) (SessionPage, error) {
	type row struct {
		summary  SessionSummary
		updated  time.Time
		sortTime time.Time
		id       uuid.UUID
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
				lastUserAt    sql.NullTime
				latestCreated sql.NullTime
				firstInput    sql.NullString
				ownerAccount  string
				createdBy     string
				frozenAt      sql.NullTime
				frozenBy      string
				frozenByName  string
				freezeReason  string
				ownerName     string
				shared        bool
				botID         string
				botName       string
				botTitle      string
				botAccount    string
				botAvatar     sql.NullString
				workSort      time.Time
			)
			if err := rows.Scan(&sessionID, &createdAt, &updatedAt, &lastSeq, &runStatus,
				&lastMessageAt, &lastUserAt, &latestCreated, &firstInput,
				&ownerAccount, &createdBy, &frozenAt, &frozenBy, &frozenByName, &freezeReason,
				&ownerName, &shared,
				&botID, &botName, &botTitle, &botAccount, &botAvatar, &workSort); err != nil {
				return fmt.Errorf("harnessapi: scan session: %w", err)
			}
			summary := SessionSummary{
				SessionID:           sessionID.String(),
				CreatedAt:           createdAt.UTC(),
				UpdatedAt:           updatedAt.UTC(),
				LastSeq:             lastSeq,
				RunStatus:           runStatus,
				Title:               deriveSessionTitle(firstInput.String),
				OwnerAccountID:      ownerAccount,
				CreatedByAccountID:  createdBy,
				FrozenByAccountID:   frozenBy,
				FrozenByDisplayName: frozenByName,
				FreezeReason:        freezeReason,
				OwnerDisplayName:    ownerName,
				Shared:              shared,
			}
			if frozenAt.Valid {
				at := frozenAt.Time.UTC()
				summary.Frozen = true
				summary.FrozenAt = &at
			}
			if lastMessageAt.Valid {
				at := lastMessageAt.Time.UTC()
				summary.LastMessageAt = &at
			}
			if lastUserAt.Valid {
				at := lastUserAt.Time.UTC()
				summary.LastUserMessageAt = &at
			}
			if latestCreated.Valid {
				at := latestCreated.Time.UTC()
				summary.LatestSessionCreatedAt = &at
			}
			if botID != "" {
				summary.Bot = &SessionBotSummary{
					ID: botID, Name: botName, Title: botTitle, AccountID: botAccount,
				}
				if botAvatar.Valid && botAvatar.String != "" {
					summary.Bot.Avatar = json.RawMessage(botAvatar.String)
				}
			}
			collected = append(collected, row{summary: summary, updated: updatedAt, sortTime: workSort, id: sessionID})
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
		switch mode {
		case "sessions":
			page.NextCursor = encodeSessionCursor(last.updated, last.id)
		case "bots":
			page.NextCursor = encodeWorkCursor("bots", last.sortTime, last.updated, last.id)
		case "projects":
			page.NextCursor = encodeWorkCursor("projects", last.sortTime, last.updated, last.id)
		}
	}
	if l.store != nil && len(page.Sessions) > 0 {
		chips, err := l.attachProjectChips(ctx, tenantID, page.Sessions)
		if err != nil {
			return SessionPage{}, fmt.Errorf("harnessapi: list sessions: %w", err)
		}
		page.Sessions = chips
	}
	return page, nil
}

// attachProjectChips resolves the page's Project chips in one store query so a
// direct lister caller sees the same projection the HTTP handler returns.
func (l *PGSessionLister) attachProjectChips(ctx context.Context, tenantID uuid.UUID, sessions []SessionSummary) ([]SessionSummary, error) {
	ids := make([]uuid.UUID, 0, len(sessions))
	for _, summary := range sessions {
		if id, err := uuid.Parse(summary.SessionID); err == nil {
			ids = append(ids, id)
		}
	}
	chips, err := l.store.ListProjectChipsForSessions(ctx, tenantID, ids)
	if err != nil {
		return nil, err
	}
	for i := range sessions {
		id, err := uuid.Parse(sessions[i].SessionID)
		if err != nil {
			continue
		}
		sessions[i].ProjectChips = chips[id]
		if sessions[i].ProjectChips == nil {
			sessions[i].ProjectChips = []store.ProjectChip{}
		}
	}
	return sessions, nil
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

// workCursor is the keyset of a server-ordered work mode. Bots order by
// (bot activity, session updated_at, id); Projects by (created_at, id). The
// mode is part of the cursor so a cursor cannot be replayed into another
// projection and silently skip rows.
type workCursor struct {
	sort    time.Time
	updated time.Time
	id      uuid.UUID
}

func encodeWorkCursor(mode string, sort, updated time.Time, id uuid.UUID) string {
	raw := "v1:" + mode + ":" +
		strconv.FormatInt(sort.UnixMicro(), 10) + ":" +
		strconv.FormatInt(updated.UnixMicro(), 10) + ":" + id.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeWorkCursor(cursor, mode string) (workCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(cursor))
	if err != nil {
		return workCursor{}, fmt.Errorf("%w: not base64url", ErrBadCursor)
	}
	parts := strings.Split(string(raw), ":")
	if len(parts) != 5 || parts[0] != "v1" || parts[1] != mode {
		return workCursor{}, fmt.Errorf("%w: expected %s work cursor", ErrBadCursor, mode)
	}
	sortMicros, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil {
		return workCursor{}, fmt.Errorf("%w: bad sort timestamp", ErrBadCursor)
	}
	updatedMicros, err := strconv.ParseInt(parts[3], 10, 64)
	if err != nil {
		return workCursor{}, fmt.Errorf("%w: bad updated timestamp", ErrBadCursor)
	}
	id, err := uuid.Parse(parts[4])
	if err != nil {
		return workCursor{}, fmt.Errorf("%w: bad session id", ErrBadCursor)
	}
	return workCursor{
		sort:    time.UnixMicro(sortMicros).UTC(),
		updated: time.UnixMicro(updatedMicros).UTC(),
		id:      id,
	}, nil
}
