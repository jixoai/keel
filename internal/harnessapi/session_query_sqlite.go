package harnessapi

// SQLite transcript search and export (change keel-storage-mounts, task 4.2).
//
// The PostgreSQL query in session_query_pg.go keeps its LATERAL joins and
// jsonb operators. SQLite has neither, so the same page semantics are written
// against the tenant file with SQLite expressions:
//
//   - events.created_at is INTEGER Unix microseconds (converted here);
//   - event text is json_extract(e.payload, '$.text') (no ->> operator);
//   - the first-user-message / last-message sources are correlated subqueries
//     instead of LATERAL joins;
//   - the keyset comparison is the portable OR form; a uuid is TEXT and orders
//     by the file's byte order;
//   - the assistant-content concatenation is a small Go walk over the parsed
//     content array, because SQLite has no jsonb_array_elements/string_agg
//     equivalent that preserves the PostgreSQL ordering rule.
//
// Bounds are identical to PostgreSQL: one keyset page of at most
// maxSearchLimit hits, limit+1 fetched to prove hasMore, the snippet capped at
// searchTextPreview characters, and the query itself capped by the HTTP layer.
// The transcript partial index (tenant schema v17, events_transcript_created)
// is what keeps the ordered scan on user/assistant rows; every page still ends
// with a bounded keyset predicate and LIMIT, so no read is an unbounded table
// scan.
//
// The read runs on Store.TenantRead (a WAL read, no writer lock), which is the
// SQLite analogue of the PostgreSQL control-database handle this projection
// uses. Nothing here writes.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/sessiontitle"
	"github.com/jixoai/keel/internal/store"
)

// sqliteMessageSearchSelect is the message page projection. Only
// json_extract(e.payload, '$.text') is read from the event; the title source is
// the session's first user.message, read as one correlated index probe per
// output row (PostgreSQL's LEFT JOIN LATERAL, expressed as the subquery SQLite
// supports). The probe is on (tenant_id, session_id, seq), so its cost is
// proportional to the page, not to the tenant's history.
const sqliteMessageSearchSelect = `SELECT e.session_id, e.seq, e.kind, e.created_at,
       substr(CAST(json_extract(e.payload, '$.text') AS TEXT), 1, 4096) AS text,
       COALESCE((SELECT json_extract(e2.payload, '$.text') FROM events e2
                  WHERE e2.tenant_id = e.tenant_id AND e2.session_id = e.session_id
                    AND e2.kind = 'user.message'
                  ORDER BY e2.seq LIMIT 1), '') AS first_input_text
  FROM events e
  JOIN sessions s
    ON s.tenant_id = e.tenant_id AND s.session_id = e.session_id`

// SearchMessages answers one keyset page of transcript matches on SQLite.
func (q *PGSessionQuery) searchMessagesSQLite(ctx context.Context, tenantID uuid.UUID, filter MessageSearchFilter) (MessageHitPage, error) {
	if filter.Limit <= 0 || filter.Limit > maxSearchLimit {
		filter.Limit = defaultSearchLimit
	}
	exists, err := q.store.TenantExists(ctx, tenantID)
	if err != nil {
		return MessageHitPage{}, fmt.Errorf("harnessapi: search messages: %w", err)
	}
	if !exists {
		// PostgreSQL answers an unknown tenant with an empty page, not an error.
		return MessageHitPage{Hits: []MessageHit{}}, nil
	}
	predicate := `
 WHERE e.tenant_id = ?1
   AND s.archived_at IS NULL
   AND e.kind IN ('user.message', 'assistant.message')
   AND json_type(e.payload, '$.text') IS NOT NULL
   AND instr(lower(CAST(json_extract(e.payload, '$.text') AS TEXT)), lower(?2)) > 0`
	args := []any{tenantID.String(), filter.Text}
	if filter.HasSession {
		args = append(args, filter.SessionID.String())
		predicate += fmt.Sprintf(" AND e.session_id = ?%d", len(args))
	}
	if filter.Kind != "" {
		args = append(args, filter.Kind)
		predicate += fmt.Sprintf(" AND e.kind = ?%d", len(args))
	}
	if filter.After != "" {
		cursor, err := decodeMessageCursor(filter.After)
		if err != nil {
			return MessageHitPage{}, err
		}
		args = append(args, cursor.at.UnixMicro(), cursor.sessionID.String(), cursor.seq)
		predicate += fmt.Sprintf(` AND (e.created_at < ?%d
		      OR (e.created_at = ?%d AND e.session_id < ?%d)
		      OR (e.created_at = ?%d AND e.session_id = ?%d AND e.seq < ?%d))`,
			len(args)-2, len(args)-2, len(args)-1, len(args)-2, len(args)-1, len(args))
	}
	args = append(args, filter.Limit+1)
	query := sqliteMessageSearchSelect + predicate +
		fmt.Sprintf(` ORDER BY e.created_at DESC, e.session_id DESC, e.seq DESC LIMIT ?%d`, len(args))

	hits := make([]MessageHit, 0, filter.Limit+1)
	var last messageCursor
	err = q.store.TenantRead(ctx, tenantID, func(db store.TenantQuerier) error {
		rows, err := db.Query(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("harnessapi: search messages: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var (
				rawSession string
				seq        int64
				kind       string
				atMicros   int64
				text       sql.NullString
				firstText  string
			)
			if err := rows.Scan(&rawSession, &seq, &kind, &atMicros, &text, &firstText); err != nil {
				return fmt.Errorf("harnessapi: scan message hit: %w", err)
			}
			sessionID, err := uuid.Parse(rawSession)
			if err != nil {
				return fmt.Errorf("harnessapi: scan message hit: %w", err)
			}
			at := time.UnixMicro(atMicros).UTC()
			// The cursor names the last row that will be RETURNED; the extra
			// row proves hasMore but must not move the cursor.
			if len(hits) < filter.Limit {
				last = messageCursor{at: at, sessionID: sessionID, seq: seq}
			}
			hits = append(hits, MessageHit{
				SessionID:    sessionID.String(),
				SessionTitle: sessiontitle.Derive(firstText),
				Seq:          seq,
				Kind:         kind,
				Role:         strings.TrimSuffix(kind, ".message"),
				At:           at,
				Snippet:      messageSnippet(text.String, filter.Text),
			})
		}
		return rows.Err()
	})
	if err != nil {
		return MessageHitPage{}, err
	}
	page := MessageHitPage{HasMore: len(hits) > filter.Limit}
	if page.HasMore {
		hits = hits[:filter.Limit]
	}
	page.Hits = hits
	if page.HasMore && len(hits) > 0 {
		page.NextCursor = encodeMessageCursor(last.at, last.sessionID, last.seq)
	}
	return page, nil
}

// sqliteSessionSearchSelect mirrors the list's title source and adds the last
// transcript message (the second searchable field). Both are correlated probes
// on (tenant_id, session_id, seq) evaluated only for the sessions the page
// returns; archived_at filters the same soft-deleted rows the list hides.
const sqliteSessionSearchSelect = `SELECT s.session_id, s.created_at, s.updated_at,
       (SELECT max(e.created_at) FROM events e
         WHERE e.tenant_id = s.tenant_id AND e.session_id = s.session_id) AS last_message_at,
       COALESCE((SELECT json_extract(e2.payload, '$.text') FROM events e2
                  WHERE e2.tenant_id = s.tenant_id AND e2.session_id = s.session_id
                    AND e2.kind = 'user.message'
                  ORDER BY e2.seq LIMIT 1), '') AS first_input_text,
COALESCE((SELECT json_extract(e4.payload, '$.text') FROM events e4
                 WHERE e4.tenant_id = s.tenant_id AND e4.session_id = s.session_id
                   AND e4.kind IN ('user.message', 'assistant.message')
                   AND json_type(e4.payload, '$.text') IS NOT NULL
                 ORDER BY e4.seq DESC LIMIT 1), '') AS last_input_text,
       s.frozen_at AS frozen_at,
       COALESCE(s.frozen_by_account_id, '') AS frozen_by_account_id,
       COALESCE((SELECT COALESCE(a.display_name, a.username, '')
                   FROM accounts a
                  WHERE a.tenant_id = s.tenant_id
                    AND a.account_id = s.frozen_by_account_id), '') AS frozen_by_display_name,
       COALESCE(s.freeze_reason, '') AS freeze_reason
  FROM sessions s`

// sqliteFirstInputPredicate is the session-search filter over the two probe
// sources. It has to repeat the probes because a WHERE clause cannot reference
// two select-list aliases portably; the repeated probes are the same index
// lookups the select list performs, and SQLite evaluates them per row only while
// the scan is already bounded by the (tenant, updated_at) keyset.
const sqliteFirstInputPredicate = `instr(lower(COALESCE((SELECT json_extract(e2.payload, '$.text') FROM events e2
                  WHERE e2.tenant_id = s.tenant_id AND e2.session_id = s.session_id
                    AND e2.kind = 'user.message'
                  ORDER BY e2.seq LIMIT 1), '')), lower(?2)) > 0
        OR instr(lower(COALESCE((SELECT json_extract(e4.payload, '$.text') FROM events e4
                  WHERE e4.tenant_id = s.tenant_id AND e4.session_id = s.session_id
                    AND e4.kind IN ('user.message', 'assistant.message')
                    AND json_type(e4.payload, '$.text') IS NOT NULL
                  ORDER BY e4.seq DESC LIMIT 1), '')), lower(?2)) > 0`

// SearchSessions answers one keyset page of sessions whose derived title or
// last transcript message contains the query on SQLite.
func (q *PGSessionQuery) searchSessionsSQLite(ctx context.Context, tenantID uuid.UUID, filter SessionSearchFilter) (SessionSearchPage, error) {
	if filter.Limit <= 0 || filter.Limit > maxSearchLimit {
		filter.Limit = defaultSearchLimit
	}
	exists, err := q.store.TenantExists(ctx, tenantID)
	if err != nil {
		return SessionSearchPage{}, fmt.Errorf("harnessapi: search sessions: %w", err)
	}
	if !exists {
		return SessionSearchPage{Hits: []SessionHit{}}, nil
	}
	predicate := `
 WHERE s.tenant_id = ?1
   AND s.archived_at IS NULL
   AND (` + sqliteFirstInputPredicate + `)`
	args := []any{tenantID.String(), filter.Text}
	if filter.After != "" {
		cursor, err := decodeSessionCursor(filter.After)
		if err != nil {
			return SessionSearchPage{}, err
		}
		args = append(args, cursor.updatedAt.UnixMicro(), cursor.sessionID.String())
		predicate += fmt.Sprintf(` AND (s.updated_at < ?%d
		      OR (s.updated_at = ?%d AND s.session_id < ?%d))`,
			len(args)-1, len(args)-1, len(args))
	}
	args = append(args, filter.Limit+1)
	query := sqliteSessionSearchSelect + predicate +
		fmt.Sprintf(` ORDER BY s.updated_at DESC, s.session_id DESC LIMIT ?%d`, len(args))

	hits := make([]SessionHit, 0, filter.Limit+1)
	var last sessionCursor
	err = q.store.TenantRead(ctx, tenantID, func(db store.TenantQuerier) error {
		rows, err := db.Query(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("harnessapi: search sessions: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var (
				rawSession      string
				createdAtMicros int64
				updatedAtMicros int64
				lastMessageAt   sql.NullInt64
				firstText       sql.NullString
				lastText        sql.NullString
				frozenAt        sql.NullInt64
				frozenBy        string
				frozenByName    string
				freezeReason    string
			)
			if err := rows.Scan(&rawSession, &createdAtMicros, &updatedAtMicros, &lastMessageAt, &firstText, &lastText,
				&frozenAt, &frozenBy, &frozenByName, &freezeReason); err != nil {
				return fmt.Errorf("harnessapi: scan session hit: %w", err)
			}
			sessionID, err := uuid.Parse(rawSession)
			if err != nil {
				return fmt.Errorf("harnessapi: scan session hit: %w", err)
			}
			createdAt := time.UnixMicro(createdAtMicros).UTC()
			updatedAt := time.UnixMicro(updatedAtMicros).UTC()
			matched := firstText.String
			if !containsFold(matched, filter.Text) {
				matched = lastText.String
			}
			hit := SessionHit{
				SessionID:           sessionID.String(),
				Title:               sessiontitle.Derive(firstText.String),
				CreatedAt:           createdAt,
				UpdatedAt:           updatedAt,
				Snippet:             messageSnippet(matched, filter.Text),
				FrozenByAccountID:   frozenBy,
				FrozenByDisplayName: frozenByName,
				FreezeReason:        freezeReason,
			}
			if frozenAt.Valid {
				at := time.UnixMicro(frozenAt.Int64).UTC()
				hit.Frozen = true
				hit.FrozenAt = &at
			}
			if lastMessageAt.Valid {
				at := time.UnixMicro(lastMessageAt.Int64).UTC()
				hit.LastMessageAt = &at
			}
			// Same rule as the message page: the extra row proves hasMore but
			// never moves the cursor.
			if len(hits) < filter.Limit {
				last = sessionCursor{updatedAt: updatedAt, sessionID: sessionID}
			}
			hits = append(hits, hit)
		}
		return rows.Err()
	})
	if err != nil {
		return SessionSearchPage{}, err
	}
	page := SessionSearchPage{HasMore: len(hits) > filter.Limit}
	if page.HasMore {
		hits = hits[:filter.Limit]
	}
	page.Hits = hits
	if page.HasMore && len(hits) > 0 {
		page.NextCursor = encodeSessionCursor(last.updatedAt, last.sessionID)
	}
	return page, nil
}

// sqliteExportableTextWhere is PostgreSQL's `text_of IS NOT NULL AND
// text_of <> ”` filter, expressed over the tenant payload with exactly the
// same text_of expression:
//
//	assistant: COALESCE(NULLIF(string_agg(runs, E'\n'), ''), payload.text)
//	others:    payload.text
//
// SQLite's group_concat skips a NULL run and keeps an empty one, so
// group_concat(run, char(10)) is string_agg(run, E'\n'); wrapping it in NULLIF
// then reproduces the fallback to payload.text. Evaluating the whole expression
// in SQL (rather than an approximation) keeps the WHERE and the exported text
// in agreement on the edge cases (two empty runs join to a newline, one empty
// run does not), and the filter runs before LIMIT so an empty-text event can
// never consume a page slot.
const sqliteExportableTextWhere = `(
        COALESCE(NULLIF(CASE kind
            WHEN 'assistant.message' THEN (
                SELECT group_concat(json_extract(elem.value, '$.text'), char(10))
                  FROM json_each(
                      CASE WHEN json_type(payload, '$.content') = 'array'
                           THEN payload -> '$.content'
                           ELSE '[]' END) elem
                 WHERE json_extract(elem.value, '$.type') = 'text'
            )
            ELSE NULL
        END, ''), CAST(json_extract(payload, '$.text') AS TEXT), '') <> ''
    )`

// ExportMessages answers one bounded page of a session's text transcript on
// SQLite. Only user/assistant messages are exported; the text is the payload's
// "text" field, with the assistant content array flattened in Go (the same
// text-run rule the PostgreSQL string_agg applies).
func (q *PGSessionQuery) exportMessagesSQLite(ctx context.Context, tenantID, sessionID uuid.UUID, filter ExportFilter) (ExportPage, error) {
	if filter.Limit <= 0 || filter.Limit > maxExportLimit {
		filter.Limit = defaultExportLimit
	}
	if filter.AfterSeq < 0 {
		filter.AfterSeq = 0
	}
	exists, err := q.store.TenantExists(ctx, tenantID)
	if err != nil {
		return ExportPage{}, fmt.Errorf("harnessapi: export messages: %w", err)
	}
	if !exists {
		return ExportPage{SessionID: sessionID.String()}, nil
	}
	page := ExportPage{SessionID: sessionID.String()}
	err = q.store.TenantRead(ctx, tenantID, func(db store.TenantQuerier) error {
		var firstText sql.NullString
		err := db.QueryRow(ctx,
			`SELECT json_extract(payload, '$.text')
			   FROM events
			  WHERE tenant_id = ?1 AND session_id = ?2 AND kind = 'user.message'
			  ORDER BY seq
			  LIMIT 1`,
			tenantID.String(), sessionID.String()).Scan(&firstText)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return fmt.Errorf("harnessapi: export title: %w", err)
		}
		if firstText.Valid {
			page.Title = sessiontitle.Derive(firstText.String)
		}
		// The select list projects the same text_of expression the WHERE
		// filters on, so the exported text and the page admission are one
		// definition. length() counts UTF-8 characters, which is the
		// truncation signal PostgreSQL's length(text_of) supplies.
		rows, err := db.Query(ctx,
			`SELECT seq, kind, created_at,
			        COALESCE(NULLIF(CASE kind
			            WHEN 'assistant.message' THEN (
			                SELECT group_concat(json_extract(elem.value, '$.text'), char(10))
			                  FROM json_each(
			                      CASE WHEN json_type(payload, '$.content') = 'array'
			                           THEN payload -> '$.content'
			                           ELSE '[]' END) elem
			                 WHERE json_extract(elem.value, '$.type') = 'text'
			            )
			            ELSE NULL
			        END, ''), CAST(json_extract(payload, '$.text') AS TEXT), '') AS text,
			        length(COALESCE(NULLIF(CASE kind
			            WHEN 'assistant.message' THEN (
			                SELECT group_concat(json_extract(elem.value, '$.text'), char(10))
			                  FROM json_each(
			                      CASE WHEN json_type(payload, '$.content') = 'array'
			                           THEN payload -> '$.content'
			                           ELSE '[]' END) elem
			                 WHERE json_extract(elem.value, '$.type') = 'text'
			            )
			            ELSE NULL
			        END, ''), CAST(json_extract(payload, '$.text') AS TEXT), '')) AS total_chars
			   FROM events
			  WHERE tenant_id = ?1 AND session_id = ?2 AND seq > ?3
			    AND kind IN ('user.message', 'assistant.message')
			    AND `+sqliteExportableTextWhere+`
			  ORDER BY seq
			  LIMIT ?4`,
			tenantID.String(), sessionID.String(), filter.AfterSeq, filter.Limit+1)
		if err != nil {
			return fmt.Errorf("harnessapi: export messages: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var (
				seq      int64
				kind     string
				atMicros int64
				text     string
				total    int64
			)
			if err := rows.Scan(&seq, &kind, &atMicros, &text, &total); err != nil {
				return fmt.Errorf("harnessapi: scan exported message: %w", err)
			}
			message := ExportMessage{
				Seq: seq, Kind: kind,
				Role: strings.TrimSuffix(kind, ".message"),
				At:   time.UnixMicro(atMicros).UTC(),
			}
			if total > exportMessageChars {
				// Cut at the rune boundary: the same bound PostgreSQL's left()
				// applies, reported as truncated.
				message.Text = truncateRunes(text, exportMessageChars)
				message.TextTruncated = true
			} else {
				message.Text = text
				message.TextTruncated = false
			}
			page.Messages = append(page.Messages, message)
		}
		return rows.Err()
	})
	if err != nil {
		return ExportPage{}, err
	}
	page.HasMore = len(page.Messages) > filter.Limit
	if page.HasMore {
		page.Messages = page.Messages[:filter.Limit]
	}
	if len(page.Messages) > 0 {
		page.NextAfterSeq = page.Messages[len(page.Messages)-1].Seq
	}
	return page, nil
}

// truncateRunes cuts text to at most limit runes without splitting one.
func truncateRunes(text string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}
