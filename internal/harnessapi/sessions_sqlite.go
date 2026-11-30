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
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

const sqliteSessionSelect = `SELECT s.session_id, s.created_at, s.updated_at,
       CASE WHEN s.next_seq > 0 THEN s.next_seq - 1 ELSE 0 END AS last_seq,
       COALESCE(r.status, '') AS run_status,
       (SELECT max(e.created_at) FROM events e
         WHERE e.tenant_id = s.tenant_id AND e.session_id = s.session_id) AS last_message_at,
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
       COALESCE((SELECT COALESCE(a.display_name, a.username, '')
                   FROM accounts a
                  WHERE a.tenant_id = s.tenant_id
                    AND a.account_id = COALESCE(
                        (SELECT rr.subject_id FROM resource_relations rr
                          WHERE rr.tenant_id = s.tenant_id AND rr.resource_type = 'session'
                            AND rr.resource_id = s.session_id
                            AND rr.relation = 'owner' AND rr.subject_type = 'account'
                          ORDER BY rr.subject_id LIMIT 1),
                        s.account_id)), '') AS owner_display_name,
       EXISTS (
         SELECT 1 FROM resource_relations rr
          WHERE rr.tenant_id = s.tenant_id AND rr.resource_type = 'session'
            AND rr.resource_id = s.session_id
            AND rr.relation IN ('viewer', 'editor')
       ) AS shared
  FROM sessions s
  LEFT JOIN runs r ON r.tenant_id = s.tenant_id AND r.session_id = s.session_id
 WHERE s.tenant_id = $1
   AND s.archived_at IS NULL`

func (l *PGSessionLister) listSessionSummariesSQLite(ctx context.Context, tenantID uuid.UUID, limit int, after string) (SessionPage, error) {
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
	query := sqliteSessionSelect + `
 ORDER BY s.updated_at DESC, s.session_id DESC
 LIMIT $2`
	args := []any{tenantID.String(), limit + 1}
	if after != "" {
		cursor, err := decodeSessionCursor(after)
		if err != nil {
			return SessionPage{}, err
		}
		query = sqliteSessionSelect + `
   AND (s.updated_at < $2 OR (s.updated_at = $2 AND s.session_id < $3))
 ORDER BY s.updated_at DESC, s.session_id DESC
 LIMIT $4`
		args = []any{tenantID.String(), cursor.updatedAt.UnixMicro(), cursor.sessionID.String(), limit + 1}
	}
	type row struct {
		summary SessionSummary
		updated time.Time
		id      uuid.UUID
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
				firstInput    string
				ownerAccount  string
				createdBy     string
				ownerName     string
				shared        int64
			)
			if err := rows.Scan(&rawSession, &createdAt, &updatedAt, &lastSeq, &runStatus,
				&lastMessageAt, &firstInput, &ownerAccount, &createdBy, &ownerName, &shared); err != nil {
				return fmt.Errorf("harnessapi: scan session: %w", err)
			}
			sessionID, err := uuid.Parse(rawSession)
			if err != nil {
				return fmt.Errorf("harnessapi: scan session: %w", err)
			}
			summary := SessionSummary{
				SessionID:          sessionID.String(),
				CreatedAt:          time.UnixMicro(createdAt).UTC(),
				UpdatedAt:          time.UnixMicro(updatedAt).UTC(),
				LastSeq:            lastSeq,
				RunStatus:          runStatus,
				Title:              deriveSessionTitle(firstInput),
				OwnerAccountID:     ownerAccount,
				CreatedByAccountID: createdBy,
				OwnerDisplayName:   ownerName,
				Shared:             shared != 0,
			}
			if lastMessageAt.Valid {
				at := time.UnixMicro(lastMessageAt.Int64).UTC()
				summary.LastMessageAt = &at
			}
			collected = append(collected, row{summary: summary,
				updated: summary.UpdatedAt, id: sessionID})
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
		page.NextCursor = encodeSessionCursor(last.updated, last.id)
	}
	return page, nil
}
