package kernel

// Bounded read facts on PostgreSQL (issue #680), mirroring the SQLite
// implementation and the in-memory folds. Every query carries tenant_id and
// session_id and answers ErrNotFound for a foreign or missing session.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

func pgSessionOrNotFound(ctx context.Context, s *PGStore, tenantID, sessionID uuid.UUID) error {
	ok, err := s.SessionExists(ctx, tenantID, sessionID)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("kernel: session %s/%s: %w", tenantID, sessionID, ErrNotFound)
	}
	return nil
}

// LatestEventSeq returns the newest committed sequence of the session.
func (s *PGStore) LatestEventSeq(ctx context.Context, tenantID, sessionID uuid.UUID) (int64, error) {
	var seq int64
	if err := s.db.QueryRow(ctx,
		`SELECT COALESCE(MAX(seq), 0) FROM events
		  WHERE tenant_id = $1 AND session_id = $2`,
		tenantID, sessionID).Scan(&seq); err != nil {
		return 0, fmt.Errorf("kernel: latest event seq: %w", pgFail(err))
	}
	if seq == 0 {
		if err := pgSessionOrNotFound(ctx, s, tenantID, sessionID); err != nil {
			return 0, err
		}
	}
	return seq, nil
}

// EventAt returns one event by sequence.
func (s *PGStore) EventAt(ctx context.Context, tenantID, sessionID uuid.UUID, seq int64) (Event, bool, error) {
	var ev Event
	err := s.db.QueryRow(ctx,
		`SELECT seq, kind, payload FROM events
		  WHERE tenant_id = $1 AND session_id = $2 AND seq = $3`,
		tenantID, sessionID, seq).Scan(&ev.Seq, &ev.Kind, &ev.Payload)
	if errors.Is(err, storage.ErrNotFound) {
		if err := pgSessionOrNotFound(ctx, s, tenantID, sessionID); err != nil {
			return Event{}, false, err
		}
		return Event{}, false, nil
	}
	if err != nil {
		return Event{}, false, fmt.Errorf("kernel: event at: %w", pgFail(err))
	}
	return ev, true, nil
}

// LastEventOfKind returns the newest event of kind.
func (s *PGStore) LastEventOfKind(ctx context.Context, tenantID, sessionID uuid.UUID, kind EventKind) (Event, bool, error) {
	var ev Event
	err := s.db.QueryRow(ctx,
		`SELECT seq, kind, payload FROM events
		  WHERE tenant_id = $1 AND session_id = $2 AND kind = $3
		  ORDER BY seq DESC LIMIT 1`,
		tenantID, sessionID, string(kind)).Scan(&ev.Seq, &ev.Kind, &ev.Payload)
	if errors.Is(err, storage.ErrNotFound) {
		if err := pgSessionOrNotFound(ctx, s, tenantID, sessionID); err != nil {
			return Event{}, false, err
		}
		return Event{}, false, nil
	}
	if err != nil {
		return Event{}, false, fmt.Errorf("kernel: last event of kind: %w", pgFail(err))
	}
	return ev, true, nil
}

// HasEventKind reports whether the session carries any event of kind.
func (s *PGStore) HasEventKind(ctx context.Context, tenantID, sessionID uuid.UUID, kind EventKind) (bool, error) {
	var exists bool
	if err := s.db.QueryRow(ctx,
		`SELECT EXISTS (
		   SELECT 1 FROM events
		    WHERE tenant_id = $1 AND session_id = $2 AND kind = $3)`,
		tenantID, sessionID, string(kind)).Scan(&exists); err != nil {
		return false, fmt.Errorf("kernel: has event kind: %w", pgFail(err))
	}
	if !exists {
		if err := pgSessionOrNotFound(ctx, s, tenantID, sessionID); err != nil {
			return false, err
		}
	}
	return exists, nil
}

// CountEventsOfKindAfter counts events of kind above afterSeq.
func (s *PGStore) CountEventsOfKindAfter(ctx context.Context, tenantID, sessionID uuid.UUID, kind EventKind, afterSeq int64) (int64, error) {
	var n int64
	if err := s.db.QueryRow(ctx,
		`SELECT COUNT(*) FROM events
		  WHERE tenant_id = $1 AND session_id = $2 AND kind = $3 AND seq > $4`,
		tenantID, sessionID, string(kind), afterSeq).Scan(&n); err != nil {
		return 0, fmt.Errorf("kernel: count events of kind: %w", pgFail(err))
	}
	if n == 0 {
		if err := pgSessionOrNotFound(ctx, s, tenantID, sessionID); err != nil {
			return 0, err
		}
	}
	return n, nil
}

// EventsOfKindAfter returns a bounded ascending page of events of kind.
func (s *PGStore) EventsOfKindAfter(ctx context.Context, tenantID, sessionID uuid.UUID, kind EventKind, afterSeq int64, limit int) ([]Event, error) {
	if limit <= 0 {
		return nil, nil
	}
	rows, err := s.db.Query(ctx,
		`SELECT seq, kind, payload FROM events
		  WHERE tenant_id = $1 AND session_id = $2 AND kind = $3 AND seq > $4
		  ORDER BY seq LIMIT $5`,
		tenantID, sessionID, string(kind), afterSeq, limit)
	if err != nil {
		return nil, fmt.Errorf("kernel: events of kind: %w", pgFail(err))
	}
	defer rows.Close()
	out := make([]Event, 0, limit)
	for rows.Next() {
		var ev Event
		if err := rows.Scan(&ev.Seq, &ev.Kind, &ev.Payload); err != nil {
			return nil, fmt.Errorf("kernel: scan event: %w", pgFail(err))
		}
		out = append(out, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("kernel: events of kind: %w", pgFail(err))
	}
	if len(out) == 0 {
		if err := pgSessionOrNotFound(ctx, s, tenantID, sessionID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ExistsEventKindBetween reports whether an event of kind sits in
// (afterSeq, beforeSeq).
func (s *PGStore) ExistsEventKindBetween(ctx context.Context, tenantID, sessionID uuid.UUID, kind EventKind, afterSeq, beforeSeq int64) (bool, error) {
	var exists bool
	if err := s.db.QueryRow(ctx,
		`SELECT EXISTS (
		   SELECT 1 FROM events
		    WHERE tenant_id = $1 AND session_id = $2 AND kind = $3
		      AND seq > $4 AND ($5 <= 0 OR seq < $5))`,
		tenantID, sessionID, string(kind), afterSeq, beforeSeq).Scan(&exists); err != nil {
		return false, fmt.Errorf("kernel: exists event kind between: %w", pgFail(err))
	}
	if !exists {
		if err := pgSessionOrNotFound(ctx, s, tenantID, sessionID); err != nil {
			return false, err
		}
	}
	return exists, nil
}

// UnreadInputs computes the consumption fold with bounded narrow projection
// queries (mirroring SQLiteStore.UnreadInputs and the in-memory fold): user
// inputs (seq + requestId), withdraw request ids and newest-first assistant
// consumption facts (seq/stopReason/inputSeqs). Linear in the log and bounded
// page memory; a decades-long session never scans or joins the full log.
func (s *PGStore) UnreadInputs(ctx context.Context, tenantID, sessionID uuid.UUID, readWatermark int64) (UnreadInputState, error) {
	var (
		users     []userFactRow
		withdrawn = map[string]bool{}
		answered  = map[int64]bool{}
		boundary  int64
		known     bool
		exists    bool
	)
	checkExists := func() error {
		var found bool
		if err := s.db.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM sessions WHERE tenant_id = $1 AND session_id = $2)`,
			tenantID, sessionID).Scan(&found); err != nil {
			return err
		}
		exists = found
		return nil
	}
	if err := checkExists(); err != nil {
		return UnreadInputState{}, fmt.Errorf("kernel: unread inputs session probe: %w", pgFail(err))
	}
	if !exists {
		return UnreadInputState{}, fmt.Errorf("kernel: session %s/%s: %w", tenantID, sessionID, ErrNotFound)
	}

	urows, err := s.db.Query(ctx,
		`SELECT seq,
		        CASE WHEN jsonb_typeof(payload->'requestId') = 'string'
		             THEN COALESCE(payload->>'requestId', '') ELSE '' END
		   FROM events
		  WHERE tenant_id = $1 AND session_id = $2 AND kind = $3
		  ORDER BY seq`,
		tenantID, sessionID, string(KindUserMessage))
	if err != nil {
		return UnreadInputState{}, fmt.Errorf("kernel: unread inputs users: %w", pgFail(err))
	}
	for urows.Next() {
		var f userFactRow
		if err := urows.Scan(&f.seq, &f.requestID); err != nil {
			urows.Close()
			return UnreadInputState{}, fmt.Errorf("kernel: scan user input: %w", pgFail(err))
		}
		users = append(users, f)
	}
	if err := urows.Err(); err != nil {
		urows.Close()
		return UnreadInputState{}, fmt.Errorf("kernel: unread inputs users: %w", pgFail(err))
	}
	urows.Close()

	wrows, err := s.db.Query(ctx,
		`SELECT payload->>'requestId' FROM events
		  WHERE tenant_id = $1 AND session_id = $2 AND kind = $3
		    AND jsonb_typeof(payload->'requestId') = 'string'`,
		tenantID, sessionID, string(KindInputWithdraw))
	if err != nil {
		return UnreadInputState{}, fmt.Errorf("kernel: unread inputs withdraw: %w", pgFail(err))
	}
	for wrows.Next() {
		var requestID *string
		if err := wrows.Scan(&requestID); err != nil {
			wrows.Close()
			return UnreadInputState{}, fmt.Errorf("kernel: scan withdraw: %w", pgFail(err))
		}
		if requestID != nil && *requestID != "" {
			withdrawn[*requestID] = true
		}
	}
	if err := wrows.Err(); err != nil {
		wrows.Close()
		return UnreadInputState{}, fmt.Errorf("kernel: unread inputs withdraw: %w", pgFail(err))
	}
	wrows.Close()

	lastAssistant := int64(0)
	exhausted := false
	for pages := 0; pages < unreadScanMaxPages; pages++ {
		arows, err := s.db.Query(ctx,
			`SELECT seq,
			        COALESCE(CASE WHEN jsonb_typeof(payload->'stopReason') = 'string'
			                      THEN payload->>'stopReason' END, ''),
			        CASE WHEN jsonb_typeof(payload->'inputSeqs') = 'array'
			             THEN payload->'inputSeqs' ELSE NULL END
			   FROM events
			  WHERE tenant_id = $1 AND session_id = $2 AND kind = $3
			    AND ($4 <= 0 OR seq < $4)
			  ORDER BY seq DESC LIMIT $5`,
			tenantID, sessionID, string(KindAssistantMessage), lastAssistant, 500)
		if err != nil {
			return UnreadInputState{}, fmt.Errorf("kernel: unread inputs assistants: %w", pgFail(err))
		}
		pageCount := 0
		stop := false
		for arows.Next() {
			var (
				seq        int64
				stopReason string
				seqsRaw    []byte
			)
			if err := arows.Scan(&seq, &stopReason, &seqsRaw); err != nil {
				arows.Close()
				return UnreadInputState{}, fmt.Errorf("kernel: scan assistant input seqs: %w", pgFail(err))
			}
			pageCount++
			lastAssistant = seq
			var inputSeqs []int64
			if len(seqsRaw) > 0 && string(seqsRaw) != "null" {
				if err := json.Unmarshal(seqsRaw, &inputSeqs); err != nil {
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
			return UnreadInputState{}, fmt.Errorf("kernel: unread inputs assistants: %w", pgFail(err))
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
		return UnreadInputState{}, ErrUnreadInputScanTruncated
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

// LatestSelection returns the newest input selection fact.
func (s *PGStore) LatestSelection(ctx context.Context, tenantID, sessionID uuid.UUID) (json.RawMessage, error) {
	var before int64
	for {
		rows, err := s.db.Query(ctx,
			`SELECT seq, payload->'selection' AS selection FROM events
			  WHERE tenant_id = $1 AND session_id = $2
			    AND kind IN ($3, $4)
			    AND payload->'selection' IS NOT NULL
			    AND payload->'selection' <> 'null'::jsonb
			    AND ($5 <= 0 OR seq < $5)
			  ORDER BY seq DESC LIMIT $6`,
			tenantID, sessionID, string(KindUserMessage), string(KindResumeAttempt),
			before, latestSelectionScanLimit)
		if err != nil {
			return nil, fmt.Errorf("kernel: latest selection: %w", pgFail(err))
		}
		type candidate struct {
			seq int64
			sel []byte
		}
		var candidates []candidate
		for rows.Next() {
			var seq int64
			var sel []byte
			if err := rows.Scan(&seq, &sel); err != nil {
				rows.Close()
				return nil, fmt.Errorf("kernel: scan selection: %w", pgFail(err))
			}
			candidates = append(candidates, candidate{seq, sel})
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, fmt.Errorf("kernel: latest selection: %w", pgFail(err))
		}
		rows.Close()
		if len(candidates) == 0 {
			if err := pgSessionOrNotFound(ctx, s, tenantID, sessionID); err != nil {
				return nil, err
			}
			return nil, nil
		}
		for _, c := range candidates {
			trimmed := strings.TrimSpace(string(c.sel))
			if trimmed == "" || trimmed == "null" {
				continue
			}
			return json.RawMessage(trimmed), nil
		}
		if len(candidates) < latestSelectionScanLimit {
			return nil, nil
		}
		before = candidates[len(candidates)-1].seq
	}
}

// LatestAssistantAnswerSeq returns the newest assistant.message seq that is
// not a terminal failure.
func (s *PGStore) LatestAssistantAnswerSeq(ctx context.Context, tenantID, sessionID uuid.UUID) (int64, error) {
	var seq int64
	err := s.db.QueryRow(ctx,
		`SELECT seq FROM events
		  WHERE tenant_id = $1 AND session_id = $2 AND kind = $3
		    AND COALESCE(payload->>'stopReason', '') NOT IN ('error', 'aborted')
		  ORDER BY seq DESC LIMIT 1`,
		tenantID, sessionID, string(KindAssistantMessage)).Scan(&seq)
	if errors.Is(err, storage.ErrNotFound) {
		if err := pgSessionOrNotFound(ctx, s, tenantID, sessionID); err != nil {
			return 0, err
		}
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("kernel: latest assistant answer: %w", pgFail(err))
	}
	return seq, nil
}

// CompactionsByRequest returns compaction events naming requestID, newest
// first, bounded by beforeSeq and limit.
func (s *PGStore) CompactionsByRequest(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string, beforeSeq int64, limit int) ([]Event, error) {
	if limit <= 0 {
		return nil, nil
	}
	rows, err := s.db.Query(ctx,
		`SELECT seq, kind, payload FROM events
		  WHERE tenant_id = $1 AND session_id = $2 AND kind = $3
		    AND payload->>'requestId' = $4
		    AND ($5 <= 0 OR seq < $5)
		  ORDER BY seq DESC LIMIT $6`,
		tenantID, sessionID, string(KindCompaction), requestID, beforeSeq, limit)
	if err != nil {
		return nil, fmt.Errorf("kernel: compactions by request: %w", pgFail(err))
	}
	defer rows.Close()
	out := make([]Event, 0, limit)
	for rows.Next() {
		var ev Event
		if err := rows.Scan(&ev.Seq, &ev.Kind, &ev.Payload); err != nil {
			return nil, fmt.Errorf("kernel: scan event: %w", pgFail(err))
		}
		out = append(out, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("kernel: compactions by request: %w", pgFail(err))
	}
	if len(out) == 0 {
		if err := pgSessionOrNotFound(ctx, s, tenantID, sessionID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// unused import guard for database/sql (candidate scanning uses bytes).
var _ = sql.RawBytes(nil)
