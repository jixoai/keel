// File manifest and session snapshots: the file plugin's durable projection.
//
// file_manifest is the per-session path → content-hash projection (the bytes
// live in layerfs/blobs; this row is the mount and the cas precondition) and
// session_snapshot records the tree hash captured at an event seq, so a
// fork/rollback can materialize the prefix at O(1). The store owns the SQL for
// both backends; internal/fileplugin's Manifest adapter validates inputs and
// translates these rows, so the file plugin never holds a PostgreSQL pool.
//
// PostgreSQL keeps text/hex hashes, integer modes, bigint seqs and now()
// timestamps exactly as the original fileplugin SQL did. SQLite stores the same
// values in the tenant file (TEXT hash/path/UUID, INTEGER mode/size/seq, INTEGER
// Unix-microsecond updated_at/created_at; sqlite_file_manifest.go, tenant schema
// v5). Every query carries tenant_id; the SQLite implementation routes to the
// owning tenant's file and never spans files.

package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// FileManifestRow is one session-scoped path projection.
type FileManifestRow struct {
	Path string
	// Hash is the bare sha256 hex digest (layerfs.Hash.String()).
	Hash       string
	Mode       int32
	Size       int64
	UpdatedSeq int64
	// LastTaskID is empty when the row has no attribution.
	LastTaskID string
}

// SessionSnapshotRow is one recorded tree hash.
type SessionSnapshotRow struct {
	Seq int64
	// TreeHash is the bare sha256 hex digest of the layerfs tree object.
	TreeHash string
}

// GetFileManifestEntry reads one path's projection. found=false is a missing
// row (not an error); a foreign tenant's row and a missing row are
// indistinguishable.
func (s *Store) GetFileManifestEntry(ctx context.Context, tenantID, sessionID uuid.UUID, path string) (FileManifestRow, bool, error) {
	if s.sqlite != nil {
		return s.sqlite.getFileManifestEntry(ctx, tenantID, sessionID, path)
	}
	var row FileManifestRow
	err := s.pool.QueryRow(ctx, `
		SELECT path, hash, mode, size, updated_seq, COALESCE(last_task_id, '')
		FROM file_manifest
		WHERE tenant_id = $1 AND session_id = $2 AND path = $3`,
		tenantID, sessionID, path).
		Scan(&row.Path, &row.Hash, &row.Mode, &row.Size, &row.UpdatedSeq, &row.LastTaskID)
	if errors.Is(err, ErrNotFound) {
		return FileManifestRow{}, false, nil
	}
	if err != nil {
		return FileManifestRow{}, false, fmt.Errorf("store: get file manifest: %w", err)
	}
	return row, true, nil
}

// ListFileManifestEntries lists one session's projection ordered by path.
func (s *Store) ListFileManifestEntries(ctx context.Context, tenantID, sessionID uuid.UUID) ([]FileManifestRow, error) {
	if s.sqlite != nil {
		return s.sqlite.listFileManifestEntries(ctx, tenantID, sessionID)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT path, hash, mode, size, updated_seq, COALESCE(last_task_id, '')
		FROM file_manifest
		WHERE tenant_id = $1 AND session_id = $2
		ORDER BY path COLLATE "C"`, tenantID, sessionID)
	if err != nil {
		return nil, fmt.Errorf("store: list file manifest: %w", err)
	}
	defer rows.Close()
	entries := make([]FileManifestRow, 0)
	for rows.Next() {
		var row FileManifestRow
		if err := rows.Scan(&row.Path, &row.Hash, &row.Mode, &row.Size, &row.UpdatedSeq, &row.LastTaskID); err != nil {
			return nil, fmt.Errorf("store: scan file manifest: %w", err)
		}
		entries = append(entries, row)
	}
	return entries, rows.Err()
}

// UpsertFileManifestEntries writes the rows in one transaction. The
// updated_seq guard makes an out-of-order capture (or a replayed event) unable
// to overwrite a newer projection.
func (s *Store) UpsertFileManifestEntries(ctx context.Context, tenantID, sessionID uuid.UUID, entries []FileManifestRow) error {
	if s.sqlite != nil {
		return s.sqlite.upsertFileManifestEntries(ctx, tenantID, sessionID, entries)
	}
	if len(entries) == 0 {
		return nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("store: upsert file manifest: %w", err)
	}
	defer tx.Rollback(ctx)
	rawTx, ok := pgxTx(tx)
	if !ok {
		return fmt.Errorf("%w: file manifest upsert batch requires PostgreSQL in this slice", ErrUnsupported)
	}
	const statement = `
		INSERT INTO file_manifest (tenant_id, session_id, path, hash, mode, size, updated_seq, last_task_id, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, NULLIF($8, ''), now())
		ON CONFLICT (tenant_id, session_id, path) DO UPDATE
		SET hash = EXCLUDED.hash,
		    mode = EXCLUDED.mode,
		    size = EXCLUDED.size,
		    updated_seq = EXCLUDED.updated_seq,
		    last_task_id = EXCLUDED.last_task_id,
		    updated_at = now()
		WHERE file_manifest.updated_seq <= EXCLUDED.updated_seq`
	batch := &pgx.Batch{}
	flush := func() error {
		if batch.Len() == 0 {
			return nil
		}
		if err := rawTx.SendBatch(ctx, batch).Close(); err != nil {
			return fmt.Errorf("store: upsert file manifest: %w", err)
		}
		batch = &pgx.Batch{}
		return nil
	}
	for _, entry := range entries {
		batch.Queue(statement, tenantID, sessionID, entry.Path, entry.Hash, entry.Mode, entry.Size,
			entry.UpdatedSeq, entry.LastTaskID)
		if batch.Len() >= 500 {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	if err := flush(); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("store: upsert file manifest: %w", err)
	}
	return nil
}

// DeleteFileManifestEntry removes one path projection.
func (s *Store) DeleteFileManifestEntry(ctx context.Context, tenantID, sessionID uuid.UUID, path string) error {
	if s.sqlite != nil {
		return s.sqlite.deleteFileManifestEntry(ctx, tenantID, sessionID, path)
	}
	if _, err := s.pool.Exec(ctx,
		`DELETE FROM file_manifest WHERE tenant_id = $1 AND session_id = $2 AND path = $3`,
		tenantID, sessionID, path); err != nil {
		return fmt.Errorf("store: delete file manifest: %w", err)
	}
	return nil
}

// DeleteStaleFileManifestEntries removes the given paths that a capture no
// longer sees. Only rows written before maxSeq are eligible, so a row a
// concurrent, later settlement refreshed survives.
func (s *Store) DeleteStaleFileManifestEntries(ctx context.Context, tenantID, sessionID uuid.UUID, paths []string, maxSeq int64) error {
	if s.sqlite != nil {
		return s.sqlite.deleteStaleFileManifestEntries(ctx, tenantID, sessionID, paths, maxSeq)
	}
	if len(paths) == 0 {
		return nil
	}
	const chunk = 1000
	for start := 0; start < len(paths); start += chunk {
		end := start + chunk
		if end > len(paths) {
			end = len(paths)
		}
		if _, err := s.pool.Exec(ctx, `
			DELETE FROM file_manifest
			WHERE tenant_id = $1 AND session_id = $2
			  AND path = ANY($3)
			  AND updated_seq < $4`,
			tenantID, sessionID, paths[start:end], maxSeq); err != nil {
			return fmt.Errorf("store: delete stale file manifest rows: %w", err)
		}
	}
	return nil
}

// PutSessionSnapshot records the tree hash at an event sequence. A repeated
// sequence keeps the first recorded tree (ON CONFLICT DO NOTHING).
func (s *Store) PutSessionSnapshot(ctx context.Context, tenantID, sessionID uuid.UUID, seq int64, treeHash string) error {
	if s.sqlite != nil {
		return s.sqlite.putSessionSnapshot(ctx, tenantID, sessionID, seq, treeHash)
	}
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO session_snapshot (tenant_id, session_id, seq, tree_hash)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (tenant_id, session_id, seq) DO NOTHING`,
		tenantID, sessionID, seq, treeHash); err != nil {
		return fmt.Errorf("store: put session snapshot: %w", err)
	}
	return nil
}

// GetSessionSnapshot reads the exact snapshot at seq. found=false is a missing
// row (not an error).
func (s *Store) GetSessionSnapshot(ctx context.Context, tenantID, sessionID uuid.UUID, seq int64) (string, bool, error) {
	if s.sqlite != nil {
		return s.sqlite.getSessionSnapshot(ctx, tenantID, sessionID, seq)
	}
	var raw string
	err := s.pool.QueryRow(ctx, `
		SELECT tree_hash FROM session_snapshot
		WHERE tenant_id = $1 AND session_id = $2 AND seq = $3`,
		tenantID, sessionID, seq).Scan(&raw)
	if errors.Is(err, ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("store: read session snapshot: %w", err)
	}
	return raw, true, nil
}

// GetSessionSnapshotAtOrBefore returns the newest snapshot at or before seq.
// found=false is a missing row (not an error).
func (s *Store) GetSessionSnapshotAtOrBefore(ctx context.Context, tenantID, sessionID uuid.UUID, seq int64) (SessionSnapshotRow, bool, error) {
	if s.sqlite != nil {
		return s.sqlite.getSessionSnapshotAtOrBefore(ctx, tenantID, sessionID, seq)
	}
	var row SessionSnapshotRow
	err := s.pool.QueryRow(ctx, `
		SELECT tree_hash, seq FROM session_snapshot
		WHERE tenant_id = $1 AND session_id = $2 AND seq <= $3
		ORDER BY seq DESC LIMIT 1`,
		tenantID, sessionID, seq).Scan(&row.TreeHash, &row.Seq)
	if errors.Is(err, ErrNotFound) {
		return SessionSnapshotRow{}, false, nil
	}
	if err != nil {
		return SessionSnapshotRow{}, false, fmt.Errorf("store: read session snapshot at or before: %w", err)
	}
	return row, true, nil
}
