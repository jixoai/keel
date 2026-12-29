package kernel

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

// LoadEventsReverse is the PG form of SQLiteStore.LoadEventsReverse: up to
// limit events with seq < beforeSeq, returned in ascending seq order. An empty
// page is checked against the sessions row so a foreign or missing session
// answers ErrNotFound.
func (s *PGStore) LoadEventsReverse(ctx context.Context, tenantID, sessionID uuid.UUID, beforeSeq int64, limit int) ([]Event, error) {
	if limit == 0 {
		return []Event{}, nil
	}
	rows, err := s.db.Query(ctx,
		`SELECT seq, kind, payload FROM events
		 WHERE tenant_id = $1 AND session_id = $2
		   AND ($3 <= 0 OR seq < $3)
		 ORDER BY seq DESC LIMIT $4`, tenantID, sessionID, beforeSeq, limit)
	if err != nil {
		return nil, fmt.Errorf("kernel: load events reverse: %w", err)
	}
	defer rows.Close()
	out := make([]Event, 0, limit)
	for rows.Next() {
		var ev Event
		if err := rows.Scan(&ev.Seq, &ev.Kind, &ev.Payload); err != nil {
			return nil, fmt.Errorf("kernel: scan event: %w", err)
		}
		out = append(out, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	if len(out) == 0 {
		exists, err := s.SessionExists(ctx, tenantID, sessionID)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, fmt.Errorf("kernel: session %s/%s: %w", tenantID, sessionID, ErrNotFound)
		}
	}
	return out, nil
}

// LoadTurnBoundaries is the PG form of SQLiteStore.LoadTurnBoundaries: up to
// limit user.message seqs in ascending order, bounded by afterSeq/beforeSeq.
func (s *PGStore) LoadTurnBoundaries(ctx context.Context, tenantID, sessionID uuid.UUID, afterSeq, beforeSeq int64, limit int, reverse bool) ([]int64, error) {
	if limit <= 0 {
		return []int64{}, nil
	}
	order := "ASC"
	if reverse {
		order = "DESC"
	}
	query := `SELECT seq FROM events
		WHERE tenant_id = $1 AND session_id = $2 AND kind = 'user.message'
		  AND COALESCE(payload->>'delivery', '') <> 'guide'
		  AND ($3 <= 0 OR seq > $3)
		  AND ($4 <= 0 OR seq < $4)
		ORDER BY seq ` + order + ` LIMIT $5`
	rows, err := s.db.Query(ctx, query, tenantID, sessionID, afterSeq, beforeSeq, limit)
	if err != nil {
		return nil, fmt.Errorf("kernel: load turn boundaries: %w", err)
	}
	defer rows.Close()
	out := make([]int64, 0, limit)
	for rows.Next() {
		var seq int64
		if err := rows.Scan(&seq); err != nil {
			return nil, fmt.Errorf("kernel: scan turn boundary: %w", err)
		}
		out = append(out, seq)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if reverse {
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return out, nil
}

// CountTurnBoundaries is the PG form of SQLiteStore.CountTurnBoundaries.
func (s *PGStore) CountTurnBoundaries(ctx context.Context, tenantID, sessionID uuid.UUID, beforeSeq int64) (int, error) {
	var count int
	if err := s.db.QueryRow(ctx,
		`SELECT COUNT(*) FROM events
		 WHERE tenant_id = $1 AND session_id = $2 AND kind = 'user.message'
		   AND COALESCE(payload->>'delivery', '') <> 'guide'
		   AND ($3 <= 0 OR seq < $3)`,
		tenantID, sessionID, beforeSeq).Scan(&count); err != nil {
		return 0, fmt.Errorf("kernel: count turn boundaries: %w", err)
	}
	return count, nil
}
