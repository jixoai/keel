package harnessapi

// SQLite session list projection (change keel-runtime-architecture; SQLite
// parity slice).
//
// The PostgreSQL lister in sessions_pg.go keeps its LATERAL/row-value SQL. A
// SQLite store has no PostgreSQL pool and its tenant rows live in a per-tenant
// file, so the same projection is written against the tenant file with SQLite
// expressions:
//
//   - times are INTEGER Unix microseconds, scanned and converted here;
//   - the first user.message text is json_extract(e.payload, '$.text') (SQLite
//     has no ->> operator);
//   - the owner relation and owner account are correlated subqueries instead of
//     LATERAL joins, and the owner account is cast through the stored TEXT id;
//   - the keyset comparison is the portable OR form, because a uuid is TEXT
//     and its ordering is the file's own byte order.
//
// The visibility filter stays in the HTTP layer: this method returns the same
// bounded candidate page the PostgreSQL path does.

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

const sqliteSessionSelect = `SELECT s.session_id, s.created_at, s.updated_at,
       CASE WHEN s.next_seq > 0 THEN s.next_seq - 1 ELSE 0 END AS last_seq,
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
                AND rr.resource_id = s2.session_id
                AND rr.relation IN ('viewer', 'editor')
               AND NOT (rr.relation = 'editor' AND rr.subject_type = 'account' AND rr.subject_id = rr.created_by))) AS latest_session_created_at,
       COALESCE((SELECT json_extract(e.payload, '$.text') FROM events e
                  WHERE e.tenant_id = s.tenant_id AND e.session_id = s.session_id
                    AND e.kind = 'user.message'
                  ORDER BY e.seq LIMIT 1), '') AS first_input_text,
       COALESCE((SELECT rr.subject_id FROM resource_relations rr
                  WHERE rr.tenant_id = s.tenant_id AND rr.resource_type = 'session'
                    AND rr.resource_id = s.session_id
                    AND rr.relation = 'owner' AND rr.subject_type = 'account'
                  ORDER BY rr.subject_id LIMIT 1),
                COALESCE(s.account_id, '')) AS owner_account_id,
COALESCE(s.created_by_account_id, '') AS created_by_account_id,
	       s.frozen_at AS frozen_at,
	       COALESCE(s.frozen_by_account_id, '') AS frozen_by_account_id,
	       COALESCE((SELECT COALESCE(a.display_name, a.username, '')
	                   FROM accounts a
	                  WHERE a.tenant_id = s.tenant_id
	                    AND a.account_id = s.frozen_by_account_id), '') AS frozen_by_display_name,
	       COALESCE(s.freeze_reason, '') AS freeze_reason,
	       COALESCE((SELECT COALESCE(a.display_name, a.username, '')
                   FROM accounts a
                  WHERE a.tenant_id = s.tenant_id
                    AND a.account_id = (
                        SELECT rr.subject_id FROM resource_relations rr
                         WHERE rr.tenant_id = s.tenant_id AND rr.resource_type = 'session'
                           AND rr.resource_id = s.session_id
                           AND rr.relation = 'owner' AND rr.subject_type = 'account'
                         ORDER BY rr.subject_id LIMIT 1)), '') AS owner_display_name,
       EXISTS (
         SELECT 1 FROM resource_relations rr
          WHERE rr.tenant_id = s.tenant_id AND rr.resource_type = 'session'
            AND rr.resource_id = s.session_id
            AND rr.relation IN ('viewer', 'editor')
               AND NOT (rr.relation = 'editor' AND rr.subject_type = 'account' AND rr.subject_id = rr.created_by)
       ) AS shared,
       COALESCE(b.bot_id, '') AS bot_id,
       COALESCE(b.name, '') AS bot_name,
       COALESCE(bot_role.name, '') AS bot_title,
       COALESCE(bot_profile.account_id, '') AS bot_account_id,
       COALESCE(b.avatar, '') AS bot_avatar,
       s.updated_at AS work_sort
  FROM sessions s
  LEFT JOIN runs rh ON rh.tenant_id = s.tenant_id AND rh.run_id = s.head_run_id
  LEFT JOIN runs rl ON rl.tenant_id = s.tenant_id AND rl.run_id = s.last_run_id
  LEFT JOIN bots b ON b.tenant_id = s.tenant_id AND b.bot_id = s.bot_id
  LEFT JOIN profiles bot_profile
    ON bot_profile.tenant_id = b.tenant_id AND bot_profile.profile_id = b.profile_id
  LEFT JOIN roles bot_role
    ON bot_role.tenant_id = bot_profile.tenant_id AND bot_role.role_id = bot_profile.role_id
 WHERE s.tenant_id = ?1
   AND s.archived_at IS NULL`

const sqliteBotActivity = `SELECT max(e.created_at)
         FROM events e
         JOIN sessions s3 ON s3.tenant_id = e.tenant_id AND s3.session_id = e.session_id
        WHERE s3.tenant_id = s.tenant_id AND s3.bot_id = s.bot_id
          AND s3.archived_at IS NULL AND e.kind = 'user.message'
          AND NOT EXISTS (
            SELECT 1 FROM resource_relations rr
             WHERE rr.tenant_id = s3.tenant_id AND rr.resource_type = 'session'
               AND rr.resource_id = s3.session_id
               AND rr.relation IN ('viewer', 'editor')
               AND NOT (rr.relation = 'editor' AND rr.subject_type = 'account' AND rr.subject_id = rr.created_by))`

const sqliteSharedSessionExists = `EXISTS (
         SELECT 1 FROM resource_relations rr
          WHERE rr.tenant_id = s.tenant_id AND rr.resource_type = 'session'
            AND rr.resource_id = s.session_id
            AND rr.relation IN ('viewer', 'editor')
            AND NOT (rr.relation = 'editor' AND rr.subject_type = 'account' AND rr.subject_id = rr.created_by))`

func (l *PGSessionLister) listSessionSummariesSQLite(ctx context.Context, tenantID uuid.UUID, limit int, after string) (SessionPage, error) {
	return l.listSessionSummariesSQLiteMode(ctx, tenantID, "sessions", limit, after)
}

func (l *PGSessionLister) listSessionSummariesSQLiteMode(ctx context.Context, tenantID uuid.UUID, mode string, limit int, after string) (SessionPage, error) {
	if l.store == nil {
		return SessionPage{}, fmt.Errorf("harnessapi: session lister is not configured")
	}
	if limit <= 0 || limit > maxSessionsLimit {
		limit = defaultSessionsLimit
	}
	exists, err := l.store.TenantExists(ctx, tenantID)
	if err != nil {
		return SessionPage{}, fmt.Errorf("harnessapi: list sessions: %w", err)
	}
	if !exists {
		// PostgreSQL answers an unknown tenant with an empty page, not an error.
		return SessionPage{Sessions: []SessionSummary{}}, nil
	}
	query := sqliteSessionSelect
	var args []any
	switch mode {
	case "sessions":
		query += `
 ORDER BY s.updated_at DESC, s.session_id DESC
 LIMIT ?2`
		args = []any{tenantID.String(), limit + 1}
		if after != "" {
			cursor, err := decodeSessionCursor(after)
			if err != nil {
				return SessionPage{}, err
			}
			query = sqliteSessionSelect + `
   AND (s.updated_at < ?2 OR (s.updated_at = ?2 AND s.session_id < ?3))
 ORDER BY s.updated_at DESC, s.session_id DESC
 LIMIT ?4`
			args = []any{tenantID.String(), cursor.updatedAt.UnixMicro(), cursor.sessionID.String(), limit + 1}
		}
	case "bots":
		activity := "COALESCE((" + sqliteBotActivity + "), 0)"
		query = strings.Replace(query, "s.updated_at AS work_sort", activity+" AS work_sort", 1)
		query += " AND s.bot_id IS NOT NULL AND NOT " + sqliteSharedSessionExists
		query += `
 ORDER BY ` + activity + ` DESC, s.updated_at DESC, s.session_id DESC
 LIMIT ?2`
		args = []any{tenantID.String(), limit + 1}
		if after != "" {
			cursor, err := decodeWorkCursor(after, "bots")
			if err != nil {
				return SessionPage{}, err
			}
			query = strings.Replace(sqliteSessionSelect, "s.updated_at AS work_sort", activity+" AS work_sort", 1)
			query += " AND s.bot_id IS NOT NULL AND NOT " + sqliteSharedSessionExists
			query += `
   AND (` + activity + ` < ? OR (` + activity + ` = ? AND (s.updated_at < ? OR (s.updated_at = ? AND s.session_id < ?))))
 ORDER BY ` + activity + ` DESC, s.updated_at DESC, s.session_id DESC
 LIMIT ?`
			args = []any{tenantID.String(), cursor.sort.UnixMicro(), cursor.sort.UnixMicro(),
				cursor.updated.UnixMicro(), cursor.updated.UnixMicro(), cursor.id.String(), limit + 1}
		}
	case "projects":
		query = strings.Replace(query, "s.updated_at AS work_sort", "s.created_at AS work_sort", 1)
		query += ` AND NOT ` + sqliteSharedSessionExists + ` AND EXISTS (
			SELECT 1 FROM project_sessions ps
			 WHERE ps.tenant_id = s.tenant_id AND ps.session_id = s.session_id)`
		query += `
 ORDER BY s.created_at DESC, s.session_id DESC
 LIMIT ?2`
		args = []any{tenantID.String(), limit + 1}
		if after != "" {
			cursor, err := decodeWorkCursor(after, "projects")
			if err != nil {
				return SessionPage{}, err
			}
			query = strings.Replace(sqliteSessionSelect, "s.updated_at AS work_sort", "s.created_at AS work_sort", 1)
			query += ` AND NOT ` + sqliteSharedSessionExists + ` AND EXISTS (
				SELECT 1 FROM project_sessions ps
				 WHERE ps.tenant_id = s.tenant_id AND ps.session_id = s.session_id)`
			query += `
   AND (s.created_at < ? OR (s.created_at = ? AND s.session_id < ?))
 ORDER BY s.created_at DESC, s.session_id DESC
 LIMIT ?`
			args = []any{tenantID.String(), cursor.sort.UnixMicro(), cursor.sort.UnixMicro(), cursor.id.String(), limit + 1}
		}
	default:
		return SessionPage{}, fmt.Errorf("harnessapi: unknown session mode %q", mode)
	}
	type row struct {
		summary  SessionSummary
		updated  time.Time
		sortTime time.Time
		id       uuid.UUID
	}
	collected := make([]row, 0, limit+1)
	err = l.store.TenantRead(ctx, tenantID, func(q store.TenantQuerier) error {
		rows, err := q.Query(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				rawSession    string
				createdAt     int64
				updatedAt     int64
				lastSeq       int64
				runStatus     string
				lastMessageAt sql.NullInt64
				lastUserAt    sql.NullInt64
				latestCreated sql.NullInt64
				firstInput    string
				ownerAccount  string
				createdBy     string
				frozenAt      sql.NullInt64
				frozenBy      string
				frozenByName  string
				freezeReason  string
				ownerName     string
				shared        int64
				botID         string
				botName       string
				botTitle      string
				botAccount    string
				botAvatar     string
				workSort      int64
			)
			if err := rows.Scan(&rawSession, &createdAt, &updatedAt, &lastSeq, &runStatus,
				&lastMessageAt, &lastUserAt, &latestCreated, &firstInput,
				&ownerAccount, &createdBy, &frozenAt, &frozenBy, &frozenByName, &freezeReason,
				&ownerName, &shared,
				&botID, &botName, &botTitle, &botAccount, &botAvatar, &workSort); err != nil {
				return fmt.Errorf("harnessapi: scan session: %w", err)
			}
			sessionID, err := uuid.Parse(rawSession)
			if err != nil {
				return fmt.Errorf("harnessapi: scan session: %w", err)
			}
			summary := SessionSummary{
				SessionID:           sessionID.String(),
				CreatedAt:           time.UnixMicro(createdAt).UTC(),
				UpdatedAt:           time.UnixMicro(updatedAt).UTC(),
				LastSeq:             lastSeq,
				RunStatus:           runStatus,
				Title:               deriveSessionTitle(firstInput),
				OwnerAccountID:      ownerAccount,
				CreatedByAccountID:  createdBy,
				FrozenByAccountID:   frozenBy,
				FrozenByDisplayName: frozenByName,
				FreezeReason:        freezeReason,
				OwnerDisplayName:    ownerName,
				Shared:              shared != 0,
			}
			if frozenAt.Valid {
				at := time.UnixMicro(frozenAt.Int64).UTC()
				summary.Frozen = true
				summary.FrozenAt = &at
			}
			if lastMessageAt.Valid {
				at := time.UnixMicro(lastMessageAt.Int64).UTC()
				summary.LastMessageAt = &at
			}
			if lastUserAt.Valid {
				at := time.UnixMicro(lastUserAt.Int64).UTC()
				summary.LastUserMessageAt = &at
			}
			if latestCreated.Valid {
				at := time.UnixMicro(latestCreated.Int64).UTC()
				summary.LatestSessionCreatedAt = &at
			}
			if botID != "" {
				summary.Bot = &SessionBotSummary{
					ID: botID, Name: botName, Title: botTitle, AccountID: botAccount,
				}
				if botAvatar != "" {
					summary.Bot.Avatar = json.RawMessage(botAvatar)
				}
			}
			collected = append(collected, row{summary: summary,
				updated: summary.UpdatedAt, sortTime: time.UnixMicro(workSort).UTC(), id: sessionID})
		}
		return rows.Err()
	})
	if err != nil {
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
