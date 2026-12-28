package kernel

// Durable streaming drafts on PostgreSQL (issue #680), mirroring the SQLite
// implementation. Every statement carries tenant_id and session_id.

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// AppendDraft stores one bounded draft chunk.
func (s *PGStore) AppendDraft(ctx context.Context, tenantID, sessionID uuid.UUID, chunk DraftChunk) error {
	createdAt := chunk.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	if _, err := s.db.Exec(ctx,
		`INSERT INTO assistant_drafts (tenant_id, session_id, attempt_id, seq, kind, payload, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)
		 ON CONFLICT (tenant_id, session_id, attempt_id, seq)
		 DO UPDATE SET kind = EXCLUDED.kind, payload = EXCLUDED.payload`,
		tenantID, sessionID, chunk.AttemptID, chunk.Seq, chunk.Kind, chunk.Payload, createdAt); err != nil {
		return fmt.Errorf("kernel: append draft: %w", pgFail(err))
	}
	if err := pgSessionOrNotFound(ctx, s, tenantID, sessionID); err != nil {
		return err
	}
	return nil
}

// DeleteDraftAttempt removes every chunk of one attempt.
func (s *PGStore) DeleteDraftAttempt(ctx context.Context, tenantID, sessionID uuid.UUID, attemptID string) (int64, error) {
	tag, err := s.db.Exec(ctx,
		`DELETE FROM assistant_drafts
		  WHERE tenant_id = $1 AND session_id = $2 AND attempt_id = $3`,
		tenantID, sessionID, attemptID)
	if err != nil {
		return 0, fmt.Errorf("kernel: delete draft attempt: %w", pgFail(err))
	}
	return tag.RowsAffected(), nil
}

// DeleteDraftAttemptsExcept removes every attempt's chunks except keep.
func (s *PGStore) DeleteDraftAttemptsExcept(ctx context.Context, tenantID, sessionID uuid.UUID, keep string) (int64, error) {
	tag, err := s.db.Exec(ctx,
		`DELETE FROM assistant_drafts
		  WHERE tenant_id = $1 AND session_id = $2 AND attempt_id <> $3`,
		tenantID, sessionID, keep)
	if err != nil {
		return 0, fmt.Errorf("kernel: delete stale drafts: %w", pgFail(err))
	}
	return tag.RowsAffected(), nil
}

// ListDraft returns one attempt's chunks in sequence order.
func (s *PGStore) ListDraft(ctx context.Context, tenantID, sessionID uuid.UUID, attemptID string, limit int) ([]DraftChunk, error) {
	if limit <= 0 {
		return nil, nil
	}
	rows, err := s.db.Query(ctx,
		`SELECT attempt_id, seq, kind, payload, created_at FROM assistant_drafts
		  WHERE tenant_id = $1 AND session_id = $2 AND attempt_id = $3
		  ORDER BY seq LIMIT $4`,
		tenantID, sessionID, attemptID, limit)
	if err != nil {
		return nil, fmt.Errorf("kernel: list draft: %w", pgFail(err))
	}
	defer rows.Close()
	out := make([]DraftChunk, 0, limit)
	for rows.Next() {
		var chunk DraftChunk
		if err := rows.Scan(&chunk.AttemptID, &chunk.Seq, &chunk.Kind, &chunk.Payload, &chunk.CreatedAt); err != nil {
			return nil, fmt.Errorf("kernel: scan draft: %w", pgFail(err))
		}
		out = append(out, chunk)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("kernel: list draft: %w", pgFail(err))
	}
	return out, nil
}

// PruneDrafts deletes the oldest chunks until the retained total is within
// maxBytes.
func (s *PGStore) PruneDrafts(ctx context.Context, tenantID, sessionID uuid.UUID, maxBytes int64) (int64, error) {
	if maxBytes <= 0 {
		return 0, nil
	}
	var total int64
	if err := s.db.QueryRow(ctx,
		`SELECT COALESCE(SUM(octet_length(payload)), 0) FROM assistant_drafts
		  WHERE tenant_id = $1 AND session_id = $2`, tenantID, sessionID).Scan(&total); err != nil {
		return 0, fmt.Errorf("kernel: draft total: %w", pgFail(err))
	}
	if total <= maxBytes {
		return 0, nil
	}
	excess := total - maxBytes
	rows, err := s.db.Query(ctx,
		`WITH ranked AS (
		   SELECT attempt_id, seq, octet_length(payload) AS bytes,
		          SUM(octet_length(payload)) OVER (ORDER BY created_at, attempt_id, seq) AS running
		     FROM assistant_drafts
		    WHERE tenant_id = $1 AND session_id = $2
		 )
		 SELECT attempt_id, seq FROM ranked
		  WHERE running - bytes < $3
		  ORDER BY running`, tenantID, sessionID, excess)
	if err != nil {
		return 0, fmt.Errorf("kernel: prune drafts select: %w", pgFail(err))
	}
	type draftKey struct {
		attemptID string
		seq       int64
	}
	var keys []draftKey
	for rows.Next() {
		var k draftKey
		if err := rows.Scan(&k.attemptID, &k.seq); err != nil {
			rows.Close()
			return 0, fmt.Errorf("kernel: prune drafts scan: %w", pgFail(err))
		}
		keys = append(keys, k)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, fmt.Errorf("kernel: prune drafts: %w", pgFail(err))
	}
	rows.Close()
	var pruned int64
	for _, k := range keys {
		tag, err := s.db.Exec(ctx,
			`DELETE FROM assistant_drafts
			  WHERE tenant_id = $1 AND session_id = $2 AND attempt_id = $3 AND seq = $4`,
			tenantID, sessionID, k.attemptID, k.seq)
		if err != nil {
			return pruned, fmt.Errorf("kernel: prune draft delete: %w", pgFail(err))
		}
		pruned += tag.RowsAffected()
	}
	return pruned, nil
}

var _ = storage.ErrNotFound
