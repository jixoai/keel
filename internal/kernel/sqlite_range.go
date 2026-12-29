package kernel

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

// LoadEventsReverse reads up to limit events with seq < beforeSeq, newest
// first while scanning, returned in ascending seq order (the ordering every
// reader expects). It is the reverse cursor counterpart of LoadEvents used by
// the turn-aligned range read (internal/kernel/range.go). An empty page is
// checked against the session row so a foreign or missing session answers
// ErrNotFound.
func (s *SQLiteStore) LoadEventsReverse(ctx context.Context, tenantID, sessionID uuid.UUID, beforeSeq int64, limit int) ([]Event, error) {
	if limit < 0 {
		return nil, fmt.Errorf("kernel: load events reverse: limit must be >= 0")
	}
	if limit == 0 {
		return []Event{}, nil
	}
	out := make([]Event, 0, limit)
	err := s.st.TenantRead(ctx, tenantID, func(q store.TenantQuerier) error {
		rows, err := q.Query(ctx,
			`SELECT seq, kind, payload FROM events
			 WHERE tenant_id = ?1 AND session_id = ?2
			   AND (?3 <= 0 OR seq < ?3)
			 ORDER BY seq DESC LIMIT ?4`,
			tenantID.String(), sessionID.String(), beforeSeq, limit)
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
		return nil, fmt.Errorf("kernel: load events reverse: %w", sqliteFail(err))
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	if len(out) == 0 {
		exists, existsErr := s.SessionExists(ctx, tenantID, sessionID)
		if existsErr != nil {
			return nil, existsErr
		}
		if !exists {
			return nil, sqliteSessionNotFound(tenantID, sessionID)
		}
	}
	return out, nil
}

// LoadTurnBoundaries returns up to limit user.message seqs in ascending order.
// afterSeq (when > 0) and beforeSeq (when > 0) bound the search strictly.
// reverse scans newest-first from beforeSeq (then reverses for the caller),
// which is the tail/older-page lookup; forward scans from afterSeq, which is
// the newer-page lookup. The user.message boundary is the chat surface's turn
// identity (docs/CHAT-SURFACE.md §4), so this lookup is the turn-aligned page
// edge without reading rows.
func (s *SQLiteStore) LoadTurnBoundaries(ctx context.Context, tenantID, sessionID uuid.UUID, afterSeq, beforeSeq int64, limit int, reverse bool) ([]int64, error) {
	if limit <= 0 {
		return []int64{}, nil
	}
	query := `SELECT seq FROM events
		WHERE tenant_id = ?1 AND session_id = ?2 AND kind = 'user.message'
		  AND COALESCE(CASE WHEN json_valid(payload) THEN json_extract(payload, '$.delivery') END, '') <> 'guide'`
	args := []any{tenantID.String(), sessionID.String()}
	next := 3
	if afterSeq > 0 {
		query += fmt.Sprintf(" AND seq > ?%d", next)
		args = append(args, afterSeq)
		next++
	}
	if beforeSeq > 0 {
		query += fmt.Sprintf(" AND seq < ?%d", next)
		args = append(args, beforeSeq)
		next++
	}
	if reverse {
		query += " ORDER BY seq DESC"
	} else {
		query += " ORDER BY seq ASC"
	}
	query += fmt.Sprintf(" LIMIT ?%d", next)
	args = append(args, limit)
	out := make([]int64, 0, limit)
	err := s.st.TenantRead(ctx, tenantID, func(q store.TenantQuerier) error {
		rows, err := q.Query(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var seq int64
			if err := rows.Scan(&seq); err != nil {
				return err
			}
			out = append(out, seq)
		}
		return rows.Err()
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return nil, sqliteSessionNotFound(tenantID, sessionID)
		}
		return nil, fmt.Errorf("kernel: load turn boundaries: %w", sqliteFail(err))
	}
	if reverse {
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return out, nil
}

// CountTurnBoundaries counts user.message boundaries with seq < beforeSeq
// (beforeSeq <= 0 = the whole session). It labels a range page with absolute
// turn ordinals (jixoai/keel#687) without widening the LogStore seam.
func (s *SQLiteStore) CountTurnBoundaries(ctx context.Context, tenantID, sessionID uuid.UUID, beforeSeq int64) (int, error) {
	var count int
	err := s.st.TenantRead(ctx, tenantID, func(q store.TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT COUNT(*) FROM events
			 WHERE tenant_id = ?1 AND session_id = ?2 AND kind = 'user.message'
			   AND COALESCE(CASE WHEN json_valid(payload) THEN json_extract(payload, '$.delivery') END, '') <> 'guide'
			   AND (?3 <= 0 OR seq < ?3)`,
			tenantID.String(), sessionID.String(), beforeSeq).Scan(&count)
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return 0, sqliteSessionNotFound(tenantID, sessionID)
		}
		return 0, fmt.Errorf("kernel: count turn boundaries: %w", sqliteFail(err))
	}
	return count, nil
}
