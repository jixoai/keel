package kernel

// Bounded read facts on SQLite (issue #680).
//
// Every method answers from (tenant_id, session_id, seq) primary key lookups,
// kind-filtered rows, or compact JSON projections; none reads a full event log
// into memory. The SQL predicates mirror the in-memory folds and the
// PostgreSQL implementations one for one.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/store/storage"
)

// sqliteSessionOrNotFound answers a missing session after an empty/zero probe,
// mirroring LoadEvents' ErrNotFound boundary.
func (s *SQLiteStore) sqliteSessionOrNotFound(ctx context.Context, tenantID, sessionID uuid.UUID) error {
	ok, err := s.SessionExists(ctx, tenantID, sessionID)
	if err != nil {
		return err
	}
	if !ok {
		return sqliteSessionNotFound(tenantID, sessionID)
	}
	return nil
}

// LatestEventSeq returns the newest committed sequence of the session.
func (s *SQLiteStore) LatestEventSeq(ctx context.Context, tenantID, sessionID uuid.UUID) (int64, error) {
	var seq int64
	err := s.st.TenantRead(ctx, tenantID, func(q store.TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT COALESCE(MAX(seq), 0) FROM events
			  WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String()).Scan(&seq)
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return 0, sqliteSessionNotFound(tenantID, sessionID)
		}
		return 0, fmt.Errorf("kernel: latest event seq: %w", sqliteFail(err))
	}
	if seq == 0 {
		if err := s.sqliteSessionOrNotFound(ctx, tenantID, sessionID); err != nil {
			return 0, err
		}
	}
	return seq, nil
}

// EventAt returns one event by sequence.
func (s *SQLiteStore) EventAt(ctx context.Context, tenantID, sessionID uuid.UUID, seq int64) (Event, bool, error) {
	var (
		ev     Event
		found  bool
		rowErr error
	)
	err := s.st.TenantRead(ctx, tenantID, func(q store.TenantQuerier) error {
		var payload []byte
		rowErr = q.QueryRow(ctx,
			`SELECT seq, kind, payload FROM events
			  WHERE tenant_id = ?1 AND session_id = ?2 AND seq = ?3`,
			tenantID.String(), sessionID.String(), seq).Scan(&ev.Seq, &ev.Kind, &payload)
		if rowErr == nil {
			ev.Payload = payload
		}
		if errors.Is(rowErr, storage.ErrNotFound) {
			rowErr = nil
			return nil
		}
		if rowErr != nil {
			return rowErr
		}
		found = true
		return nil
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return Event{}, false, sqliteSessionNotFound(tenantID, sessionID)
		}
		return Event{}, false, fmt.Errorf("kernel: event at: %w", sqliteFail(err))
	}
	if !found {
		if err := s.sqliteSessionOrNotFound(ctx, tenantID, sessionID); err != nil {
			return Event{}, false, err
		}
	}
	return ev, found, nil
}

// LastEventOfKind returns the newest event of kind.
func (s *SQLiteStore) LastEventOfKind(ctx context.Context, tenantID, sessionID uuid.UUID, kind EventKind) (Event, bool, error) {
	var (
		ev     Event
		found  bool
		rowErr error
	)
	err := s.st.TenantRead(ctx, tenantID, func(q store.TenantQuerier) error {
		var payload []byte
		rowErr = q.QueryRow(ctx,
			`SELECT seq, kind, payload FROM events
			  WHERE tenant_id = ?1 AND session_id = ?2 AND kind = ?3
			  ORDER BY seq DESC LIMIT 1`,
			tenantID.String(), sessionID.String(), string(kind)).Scan(&ev.Seq, &ev.Kind, &payload)
		if rowErr == nil {
			ev.Payload = payload
		}
		if errors.Is(rowErr, storage.ErrNotFound) {
			rowErr = nil
			return nil
		}
		if rowErr != nil {
			return rowErr
		}
		found = true
		return nil
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return Event{}, false, sqliteSessionNotFound(tenantID, sessionID)
		}
		return Event{}, false, fmt.Errorf("kernel: last event of kind: %w", sqliteFail(err))
	}
	if !found {
		if err := s.sqliteSessionOrNotFound(ctx, tenantID, sessionID); err != nil {
			return Event{}, false, err
		}
	}
	return ev, found, nil
}

// HasEventKind reports whether the session carries any event of kind.
func (s *SQLiteStore) HasEventKind(ctx context.Context, tenantID, sessionID uuid.UUID, kind EventKind) (bool, error) {
	var exists int64
	err := s.st.TenantRead(ctx, tenantID, func(q store.TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT EXISTS (
			   SELECT 1 FROM events
			    WHERE tenant_id = ?1 AND session_id = ?2 AND kind = ?3)`,
			tenantID.String(), sessionID.String(), string(kind)).Scan(&exists)
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return false, sqliteSessionNotFound(tenantID, sessionID)
		}
		return false, fmt.Errorf("kernel: has event kind: %w", sqliteFail(err))
	}
	if exists == 0 {
		if err := s.sqliteSessionOrNotFound(ctx, tenantID, sessionID); err != nil {
			return false, err
		}
	}
	return exists != 0, nil
}

// CountEventsOfKindAfter counts events of kind above afterSeq.
func (s *SQLiteStore) CountEventsOfKindAfter(ctx context.Context, tenantID, sessionID uuid.UUID, kind EventKind, afterSeq int64) (int64, error) {
	var n int64
	err := s.st.TenantRead(ctx, tenantID, func(q store.TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT COUNT(*) FROM events
			  WHERE tenant_id = ?1 AND session_id = ?2 AND kind = ?3 AND seq > ?4`,
			tenantID.String(), sessionID.String(), string(kind), afterSeq).Scan(&n)
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return 0, sqliteSessionNotFound(tenantID, sessionID)
		}
		return 0, fmt.Errorf("kernel: count events of kind: %w", sqliteFail(err))
	}
	if n == 0 {
		if err := s.sqliteSessionOrNotFound(ctx, tenantID, sessionID); err != nil {
			return 0, err
		}
	}
	return n, nil
}

// EventsOfKindAfter returns a bounded ascending page of events of kind.
func (s *SQLiteStore) EventsOfKindAfter(ctx context.Context, tenantID, sessionID uuid.UUID, kind EventKind, afterSeq int64, limit int) ([]Event, error) {
	if limit <= 0 {
		return nil, nil
	}
	out := make([]Event, 0, limit)
	err := s.st.TenantRead(ctx, tenantID, func(q store.TenantQuerier) error {
		rows, err := q.Query(ctx,
			`SELECT seq, kind, payload FROM events
			  WHERE tenant_id = ?1 AND session_id = ?2 AND kind = ?3 AND seq > ?4
			  ORDER BY seq LIMIT ?5`,
			tenantID.String(), sessionID.String(), string(kind), afterSeq, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				ev      Event
				payload []byte
			)
			if err := rows.Scan(&ev.Seq, &ev.Kind, &payload); err != nil {
				return err
			}
			ev.Payload = payload
			out = append(out, ev)
		}
		return rows.Err()
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return nil, sqliteSessionNotFound(tenantID, sessionID)
		}
		return nil, fmt.Errorf("kernel: events of kind: %w", sqliteFail(err))
	}
	if len(out) == 0 {
		if err := s.sqliteSessionOrNotFound(ctx, tenantID, sessionID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ExistsEventKindBetween reports whether an event of kind sits in
// (afterSeq, beforeSeq).
func (s *SQLiteStore) ExistsEventKindBetween(ctx context.Context, tenantID, sessionID uuid.UUID, kind EventKind, afterSeq, beforeSeq int64) (bool, error) {
	var exists int64
	err := s.st.TenantRead(ctx, tenantID, func(q store.TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT EXISTS (
			   SELECT 1 FROM events
			    WHERE tenant_id = ?1 AND session_id = ?2 AND kind = ?3
			      AND seq > ?4 AND (?5 <= 0 OR seq < ?5))`,
			tenantID.String(), sessionID.String(), string(kind), afterSeq, beforeSeq).Scan(&exists)
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return false, sqliteSessionNotFound(tenantID, sessionID)
		}
		return false, fmt.Errorf("kernel: exists event kind between: %w", sqliteFail(err))
	}
	if exists == 0 {
		if err := s.sqliteSessionOrNotFound(ctx, tenantID, sessionID); err != nil {
			return false, err
		}
	}
	return exists != 0, nil
}

// userFactRow is one narrow user.input projection the unread-input fold
// consumes: the sequence and its requestId (for withdraw matching).
type userFactRow struct {
	seq       int64
	requestID string
}

// UnreadInputs computes the consumption fold with bounded, narrow projection
// queries: user inputs (seq + requestId only), withdraw request ids, and the
// assistant consumption facts (newest-first keyset pages of seq/stopReason/
// inputSeqs). It mirrors the in-memory fold exactly (terminal failures consume
// nothing; the pre-upgrade boundary keeps the watermark decision; withdrawn
// inputs are never owed) and stays linear in the log instead of the quadratic
// correlated SQL subquery it replaces (issue #680).
func (s *SQLiteStore) UnreadInputs(ctx context.Context, tenantID, sessionID uuid.UUID, readWatermark int64) (UnreadInputState, error) {
	var (
		users     []userFactRow
		withdrawn = map[string]bool{}
		answered  = map[int64]bool{}
		boundary  int64
		known     bool
		exists    bool
	)
	err := s.st.TenantRead(ctx, tenantID, func(q store.TenantQuerier) error {
		var found int64
		if err := q.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM sessions WHERE tenant_id = ?1 AND session_id = ?2)`,
			tenantID.String(), sessionID.String()).Scan(&found); err != nil {
			return err
		}
		exists = found != 0
		if !exists {
			return nil
		}
		rows, err := q.Query(ctx,
			`SELECT seq,
			        CASE WHEN json_valid(payload) AND json_type(payload, '$.requestId') = 'text'
			             THEN COALESCE(json_extract(payload, '$.requestId'), '') ELSE '' END
			   FROM events
			  WHERE tenant_id = ?1 AND session_id = ?2 AND kind = ?3
			  ORDER BY seq`,
			tenantID.String(), sessionID.String(), string(KindUserMessage))
		if err != nil {
			return err
		}
		for rows.Next() {
			var f userFactRow
			if err := rows.Scan(&f.seq, &f.requestID); err != nil {
				rows.Close()
				return err
			}
			users = append(users, f)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()

		wrows, err := q.Query(ctx,
			`SELECT json_extract(payload, '$.requestId') FROM events
			  WHERE tenant_id = ?1 AND session_id = ?2 AND kind = ?3
			    AND json_valid(payload) AND json_type(payload, '$.requestId') = 'text'`,
			tenantID.String(), sessionID.String(), string(KindInputWithdraw))
		if err != nil {
			return err
		}
		for wrows.Next() {
			var requestID sql.NullString
			if err := wrows.Scan(&requestID); err != nil {
				wrows.Close()
				return err
			}
			if requestID.Valid && requestID.String != "" {
				withdrawn[requestID.String] = true
			}
		}
		if err := wrows.Err(); err != nil {
			wrows.Close()
			return err
		}
		wrows.Close()

		// Assistant consumption facts, newest first, bounded pages.
		lastAssistant := int64(0)
		exhausted := false
		for pages := 0; pages < unreadScanMaxPages; pages++ {
			arows, err := q.Query(ctx,
				`SELECT seq,
				        CASE WHEN json_valid(payload) AND json_type(payload, '$.stopReason') = 'text'
				             THEN COALESCE(json_extract(payload, '$.stopReason'), '') ELSE '' END,
				        CASE WHEN json_valid(payload) AND json_type(payload, '$.inputSeqs') = 'array'
				             THEN json_extract(payload, '$.inputSeqs') ELSE NULL END
				   FROM events
				  WHERE tenant_id = ?1 AND session_id = ?2 AND kind = ?3
				    AND (?4 <= 0 OR seq < ?4)
				  ORDER BY seq DESC LIMIT ?5`,
				tenantID.String(), sessionID.String(), string(KindAssistantMessage), lastAssistant, 500)
			if err != nil {
				return err
			}
			pageCount := 0
			stop := false
			for arows.Next() {
				var (
					seq        int64
					stopReason string
					seqsJSON   sql.NullString
				)
				if err := arows.Scan(&seq, &stopReason, &seqsJSON); err != nil {
					arows.Close()
					return err
				}
				pageCount++
				lastAssistant = seq
				var inputSeqs []int64
				if seqsJSON.Valid && seqsJSON.String != "" && seqsJSON.String != "null" {
					if err := json.Unmarshal([]byte(seqsJSON.String), &inputSeqs); err != nil {
						inputSeqs = nil
					}
				}
				if len(inputSeqs) == 0 {
					continue
				}
				if !known || seq < boundary {
					boundary = seq
				}
				known = true
				if stopReason == "error" || stopReason == "aborted" {
					continue
				}
				for _, s := range inputSeqs {
					answered[s] = true
				}
				// Early stop: once every user input below this answer is
				// consumed, older answers cannot add anything.
				wantMore := false
				for _, u := range users {
					if !answered[u.seq] && u.seq < seq {
						wantMore = true
						break
					}
				}
				if !wantMore {
					stop = true
					break
				}
			}
			if err := arows.Err(); err != nil {
				arows.Close()
				return err
			}
			arows.Close()
			if stop || pageCount < 500 {
				exhausted = true
				break
			}
		}
		if !exhausted {
			// The page cap ended the walk without reaching a proven stop or the
			// oldest assistant: fail closed rather than return an incomplete fold.
			return ErrUnreadInputScanTruncated
		}
		return nil
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return UnreadInputState{}, sqliteSessionNotFound(tenantID, sessionID)
		}
		return UnreadInputState{}, fmt.Errorf("kernel: unread inputs: %w", sqliteFail(err))
	}
	if !exists {
		return UnreadInputState{}, sqliteSessionNotFound(tenantID, sessionID)
	}
	if !known {
		return UnreadInputState{}, nil
	}
	unread := map[int64]bool{}
	for _, u := range users {
		if answered[u.seq] {
			continue
		}
		if withdrawn[u.requestID] {
			continue
		}
		if u.seq < boundary && readWatermark > 0 && u.seq <= readWatermark {
			continue
		}
		unread[u.seq] = true
	}
	return UnreadInputState{Unread: unread, Known: true}, nil
}

// latestSelectionScanLimit bounds one page of candidate input rows scanned for
// a selection fact.
const latestSelectionScanLimit = 100

// LatestSelection returns the newest input selection fact.
func (s *SQLiteStore) LatestSelection(ctx context.Context, tenantID, sessionID uuid.UUID) (json.RawMessage, error) {
	var (
		out    json.RawMessage
		exists bool
		before int64
	)
	type selectionCandidate struct {
		seq       int64
		selection sql.NullString
	}
	for {
		var (
			pageFound  bool
			candidates []selectionCandidate
		)
		err := s.st.TenantRead(ctx, tenantID, func(q store.TenantQuerier) error {
			var found int64
			if err := q.QueryRow(ctx,
				`SELECT EXISTS (SELECT 1 FROM sessions WHERE tenant_id = ?1 AND session_id = ?2)`,
				tenantID.String(), sessionID.String()).Scan(&found); err != nil {
				return err
			}
			exists = found != 0
			if !exists {
				return nil
			}
			rows, err := q.Query(ctx,
				`SELECT seq, payload -> '$.selection' FROM events
				  WHERE tenant_id = ?1 AND session_id = ?2
				    AND kind IN (?3, ?4)
				    AND json_valid(payload)
				    AND json_type(payload, '$.selection') IS NOT NULL
				    AND json_type(payload, '$.selection') <> 'null'
				    AND (?5 <= 0 OR seq < ?5)
				  ORDER BY seq DESC LIMIT ?6`,
				tenantID.String(), sessionID.String(), string(KindUserMessage),
				string(KindResumeAttempt), before, latestSelectionScanLimit)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var seq int64
				var sel sql.NullString
				if err := rows.Scan(&seq, &sel); err != nil {
					return err
				}
				candidates = append(candidates, selectionCandidate{seq, sel})
			}
			return rows.Err()
		})
		if err != nil {
			if sqliteTenantAbsent(err) {
				return nil, sqliteSessionNotFound(tenantID, sessionID)
			}
			return nil, fmt.Errorf("kernel: latest selection: %w", sqliteFail(err))
		}
		if !exists {
			return nil, sqliteSessionNotFound(tenantID, sessionID)
		}
		for _, c := range candidates {
			if !c.selection.Valid {
				continue
			}
			trimmed := strings.TrimSpace(c.selection.String)
			if trimmed == "" || trimmed == "null" {
				continue
			}
			out = json.RawMessage(trimmed)
			pageFound = true
			break
		}
		if pageFound || len(candidates) < latestSelectionScanLimit {
			return out, nil
		}
		before = candidates[len(candidates)-1].seq
	}
}

// LatestAssistantAnswerSeq returns the newest assistant.message seq that is
// not a terminal failure. A malformed payload counts as an answer (matching
// the transcript pin rule).
func (s *SQLiteStore) LatestAssistantAnswerSeq(ctx context.Context, tenantID, sessionID uuid.UUID) (int64, error) {
	var (
		seq    int64
		found  bool
		rowErr error
	)
	err := s.st.TenantRead(ctx, tenantID, func(q store.TenantQuerier) error {
		rowErr = q.QueryRow(ctx,
			`SELECT seq FROM events
			  WHERE tenant_id = ?1 AND session_id = ?2 AND kind = ?3
			    AND (NOT json_valid(payload)
			         OR json_type(payload, '$.stopReason') IS NULL
			         OR json_type(payload, '$.stopReason') <> 'text'
			         OR COALESCE(json_extract(payload, '$.stopReason'), '')
			            NOT IN ('error', 'aborted'))
			  ORDER BY seq DESC LIMIT 1`,
			tenantID.String(), sessionID.String(), string(KindAssistantMessage)).Scan(&seq)
		if errors.Is(rowErr, storage.ErrNotFound) {
			rowErr = nil
			return nil
		}
		if rowErr != nil {
			return rowErr
		}
		found = true
		return nil
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return 0, sqliteSessionNotFound(tenantID, sessionID)
		}
		return 0, fmt.Errorf("kernel: latest assistant answer: %w", sqliteFail(err))
	}
	if !found {
		if err := s.sqliteSessionOrNotFound(ctx, tenantID, sessionID); err != nil {
			return 0, err
		}
	}
	return seq, nil
}

// CompactionsByRequest returns compaction events naming requestID, newest
// first, bounded by beforeSeq and limit.
func (s *SQLiteStore) CompactionsByRequest(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string, beforeSeq int64, limit int) ([]Event, error) {
	if limit <= 0 {
		return nil, nil
	}
	out := make([]Event, 0, limit)
	err := s.st.TenantRead(ctx, tenantID, func(q store.TenantQuerier) error {
		rows, err := q.Query(ctx,
			`SELECT seq, kind, payload FROM events
			  WHERE tenant_id = ?1 AND session_id = ?2 AND kind = ?3
			    AND json_valid(payload)
			    AND json_type(payload, '$.requestId') = 'text'
			    AND json_extract(payload, '$.requestId') = ?4
			    AND (?5 <= 0 OR seq < ?5)
			  ORDER BY seq DESC LIMIT ?6`,
			tenantID.String(), sessionID.String(), string(KindCompaction), requestID, beforeSeq, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				ev      Event
				payload []byte
			)
			if err := rows.Scan(&ev.Seq, &ev.Kind, &payload); err != nil {
				return err
			}
			ev.Payload = payload
			out = append(out, ev)
		}
		return rows.Err()
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return nil, sqliteSessionNotFound(tenantID, sessionID)
		}
		return nil, fmt.Errorf("kernel: compactions by request: %w", sqliteFail(err))
	}
	if len(out) == 0 {
		if err := s.sqliteSessionOrNotFound(ctx, tenantID, sessionID); err != nil {
			return nil, err
		}
	}
	return out, nil
}
