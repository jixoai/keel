package kernel

// Durable streaming drafts on SQLite (issue #680). Draft rows live in the
// owning tenant file, carry explicit tenant/session predicates and are never
// read by the transcript, checkpoint or SSE paths.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/store/storage"
)

// AppendDraft stores one bounded draft chunk (upsert by attempt+seq so a
// retried frame cannot duplicate a chunk).
func (s *SQLiteStore) AppendDraft(ctx context.Context, tenantID, sessionID uuid.UUID, chunk DraftChunk) error {
	createdAt := chunk.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	err := s.st.TenantScoped(ctx, tenantID, func(tx store.TenantTx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO assistant_drafts (tenant_id, session_id, attempt_id, seq, kind, payload, created_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)
			 ON CONFLICT (tenant_id, session_id, attempt_id, seq)
			 DO UPDATE SET kind = excluded.kind, payload = excluded.payload`,
			tenantID.String(), sessionID.String(), chunk.AttemptID, chunk.Seq,
			chunk.Kind, chunk.Payload, createdAt.UnixMicro())
		return err
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return sqliteSessionNotFound(tenantID, sessionID)
		}
		return fmt.Errorf("kernel: append draft: %w", sqliteFail(err))
	}
	// A missing session would have no row and the INSERT above would fail the
	// foreign-key/tenant check; probe existence only when nothing was written is
	// not observable here, so the guarded write is the boundary (same pattern as
	// SaveCheckpoint).
	exists, existsErr := s.SessionExists(ctx, tenantID, sessionID)
	if existsErr != nil {
		return existsErr
	}
	if !exists {
		return sqliteSessionNotFound(tenantID, sessionID)
	}
	return nil
}

// DeleteDraftAttempt removes every chunk of one attempt.
func (s *SQLiteStore) DeleteDraftAttempt(ctx context.Context, tenantID, sessionID uuid.UUID, attemptID string) (int64, error) {
	var deleted int64
	err := s.st.TenantScoped(ctx, tenantID, func(tx store.TenantTx) error {
		tag, err := tx.Exec(ctx,
			`DELETE FROM assistant_drafts
			  WHERE tenant_id = ?1 AND session_id = ?2 AND attempt_id = ?3`,
			tenantID.String(), sessionID.String(), attemptID)
		if err != nil {
			return err
		}
		deleted = tag.RowsAffected()
		return nil
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return 0, sqliteSessionNotFound(tenantID, sessionID)
		}
		return 0, fmt.Errorf("kernel: delete draft attempt: %w", sqliteFail(err))
	}
	return deleted, nil
}

// DeleteDraftAttemptsExcept removes every attempt's chunks except keep.
func (s *SQLiteStore) DeleteDraftAttemptsExcept(ctx context.Context, tenantID, sessionID uuid.UUID, keep string) (int64, error) {
	var deleted int64
	err := s.st.TenantScoped(ctx, tenantID, func(tx store.TenantTx) error {
		tag, err := tx.Exec(ctx,
			`DELETE FROM assistant_drafts
			  WHERE tenant_id = ?1 AND session_id = ?2 AND attempt_id <> ?3`,
			tenantID.String(), sessionID.String(), keep)
		if err != nil {
			return err
		}
		deleted = tag.RowsAffected()
		return nil
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return 0, sqliteSessionNotFound(tenantID, sessionID)
		}
		return 0, fmt.Errorf("kernel: delete stale drafts: %w", sqliteFail(err))
	}
	return deleted, nil
}

// ListDraft returns one attempt's chunks in sequence order.
func (s *SQLiteStore) ListDraft(ctx context.Context, tenantID, sessionID uuid.UUID, attemptID string, limit int) ([]DraftChunk, error) {
	if limit <= 0 {
		return nil, nil
	}
	out := make([]DraftChunk, 0, limit)
	err := s.st.TenantRead(ctx, tenantID, func(q store.TenantQuerier) error {
		rows, err := q.Query(ctx,
			`SELECT attempt_id, seq, kind, payload, created_at FROM assistant_drafts
			  WHERE tenant_id = ?1 AND session_id = ?2 AND attempt_id = ?3
			  ORDER BY seq LIMIT ?4`,
			tenantID.String(), sessionID.String(), attemptID, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				chunk   DraftChunk
				created int64
			)
			if err := rows.Scan(&chunk.AttemptID, &chunk.Seq, &chunk.Kind, &chunk.Payload, &created); err != nil {
				return err
			}
			chunk.CreatedAt = time.UnixMicro(created).UTC()
			out = append(out, chunk)
		}
		return rows.Err()
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return nil, sqliteSessionNotFound(tenantID, sessionID)
		}
		return nil, fmt.Errorf("kernel: list draft: %w", sqliteFail(err))
	}
	return out, nil
}

// PruneDrafts deletes the oldest chunks until the retained total is within
// maxBytes.
func (s *SQLiteStore) PruneDrafts(ctx context.Context, tenantID, sessionID uuid.UUID, maxBytes int64) (int64, error) {
	if maxBytes <= 0 {
		return 0, nil
	}
	var pruned int64
	err := s.st.TenantScoped(ctx, tenantID, func(tx store.TenantTx) error {
		var total int64
		if err := tx.QueryRow(ctx,
			`SELECT COALESCE(SUM(LENGTH(CAST(payload AS BLOB))), 0) FROM assistant_drafts
			  WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String()).Scan(&total); err != nil {
			if errors.Is(err, storage.ErrNotFound) {
				total = 0
			} else {
				return err
			}
		}
		if total <= maxBytes {
			return nil
		}
		rows, err := tx.Query(ctx,
			`SELECT attempt_id, seq, LENGTH(CAST(payload AS BLOB)) FROM assistant_drafts
			  WHERE tenant_id = ?1 AND session_id = ?2
			  ORDER BY created_at, attempt_id, seq`,
			tenantID.String(), sessionID.String())
		if err != nil {
			return err
		}
		type draftKey struct {
			attemptID string
			seq       int64
		}
		var (
			keys   []draftKey
			excess = total - maxBytes
			freed  int64
		)
		for rows.Next() {
			var (
				k     draftKey
				bytes int64
			)
			if err := rows.Scan(&k.attemptID, &k.seq, &bytes); err != nil {
				rows.Close()
				return err
			}
			keys = append(keys, k)
			freed += bytes
			if freed >= excess {
				break
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		for _, k := range keys {
			tag, err := tx.Exec(ctx,
				`DELETE FROM assistant_drafts
				  WHERE tenant_id = ?1 AND session_id = ?2 AND attempt_id = ?3 AND seq = ?4`,
				tenantID.String(), sessionID.String(), k.attemptID, k.seq)
			if err != nil {
				return err
			}
			pruned += tag.RowsAffected()
		}
		return nil
	})
	if err != nil {
		if sqliteTenantAbsent(err) {
			return 0, sqliteSessionNotFound(tenantID, sessionID)
		}
		return 0, fmt.Errorf("kernel: prune drafts: %w", sqliteFail(err))
	}
	return pruned, nil
}
