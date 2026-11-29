//go:build sqlite

// File manifest and session snapshots on SQLite (tenant schema v5).
//
// Every row lives in the owning tenant's file and every statement carries
// tenant_id. UUIDs, paths and hashes are TEXT; mode/size/updated_seq are
// INTEGER; updated_at/created_at are INTEGER Unix microseconds. The columns and
// defaults mirror PostgreSQL's file_manifest/session_snapshot, so the
// PostgreSQL SQL in file_manifest.go and this file answer the same contract
// (internal/fileplugin.Manifest).
//
// An upsert batch is one tenant transaction with one statement per row: SQLite
// has no pgx.Batch, and the writer lock makes the batch atomic. DeleteStale
// chunks the path list the same way PostgreSQL does; every chunk is its own
// statement and the updated_seq comparison stays strict.

package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

func (b *sqliteBackend) getFileManifestEntry(ctx context.Context, tenantID, sessionID uuid.UUID, path string) (FileManifestRow, bool, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return FileManifestRow{}, false, fmt.Errorf("store: get file manifest: %w", err)
	}
	defer release()
	var (
		row  FileManifestRow
		mode int64
	)
	err = db.QueryRow(ctx, `
		SELECT path, hash, mode, size, updated_seq, COALESCE(last_task_id, '')
		FROM file_manifest
		WHERE tenant_id = $1 AND session_id = $2 AND path = $3`,
		tenantID.String(), sessionID.String(), path).
		Scan(&row.Path, &row.Hash, &mode, &row.Size, &row.UpdatedSeq, &row.LastTaskID)
	if errors.Is(err, ErrNotFound) {
		return FileManifestRow{}, false, nil
	}
	if err != nil {
		return FileManifestRow{}, false, fmt.Errorf("store: get file manifest: %w", err)
	}
	row.Mode = int32(mode)
	return row, true, nil
}

func (b *sqliteBackend) listFileManifestEntries(ctx context.Context, tenantID, sessionID uuid.UUID) ([]FileManifestRow, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("store: list file manifest: %w", err)
	}
	defer release()
	rows, err := db.Query(ctx, `
		SELECT path, hash, mode, size, updated_seq, COALESCE(last_task_id, '')
		FROM file_manifest
		WHERE tenant_id = $1 AND session_id = $2
		ORDER BY path COLLATE BINARY`, tenantID.String(), sessionID.String())
	if err != nil {
		return nil, fmt.Errorf("store: list file manifest: %w", err)
	}
	defer rows.Close()
	entries := make([]FileManifestRow, 0)
	for rows.Next() {
		var (
			row  FileManifestRow
			mode int64
		)
		if err := rows.Scan(&row.Path, &row.Hash, &mode, &row.Size, &row.UpdatedSeq, &row.LastTaskID); err != nil {
			return nil, fmt.Errorf("store: scan file manifest: %w", err)
		}
		row.Mode = int32(mode)
		entries = append(entries, row)
	}
	return entries, rows.Err()
}

func (b *sqliteBackend) upsertFileManifestEntries(ctx context.Context, tenantID, sessionID uuid.UUID, entries []FileManifestRow) error {
	if len(entries) == 0 {
		return nil
	}
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("store: upsert file manifest: %w", err)
	}
	defer release()
	tx, err := db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("store: upsert file manifest: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	now := microsNow()
	for _, entry := range entries {
		if _, err := tx.Exec(ctx, `
			INSERT INTO file_manifest (tenant_id, session_id, path, hash, mode, size, updated_seq, last_task_id, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, NULLIF($8, ''), $9)
			ON CONFLICT (tenant_id, session_id, path) DO UPDATE
			SET hash = excluded.hash,
			    mode = excluded.mode,
			    size = excluded.size,
			    updated_seq = excluded.updated_seq,
			    last_task_id = excluded.last_task_id,
			    updated_at = excluded.updated_at
			WHERE file_manifest.updated_seq <= excluded.updated_seq`,
			tenantID.String(), sessionID.String(), entry.Path, entry.Hash, entry.Mode, entry.Size,
			entry.UpdatedSeq, entry.LastTaskID, now); err != nil {
			return fmt.Errorf("store: upsert file manifest: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("store: upsert file manifest: %w", err)
	}
	return nil
}

func (b *sqliteBackend) deleteFileManifestEntry(ctx context.Context, tenantID, sessionID uuid.UUID, path string) error {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("store: delete file manifest: %w", err)
	}
	defer release()
	if _, err := db.Exec(ctx,
		`DELETE FROM file_manifest WHERE tenant_id = $1 AND session_id = $2 AND path = $3`,
		tenantID.String(), sessionID.String(), path); err != nil {
		return fmt.Errorf("store: delete file manifest: %w", err)
	}
	return nil
}

func (b *sqliteBackend) deleteStaleFileManifestEntries(ctx context.Context, tenantID, sessionID uuid.UUID, paths []string, maxSeq int64) error {
	if len(paths) == 0 {
		return nil
	}
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("store: delete stale file manifest rows: %w", err)
	}
	defer release()
	const chunk = 1000
	for start := 0; start < len(paths); start += chunk {
		end := start + chunk
		if end > len(paths) {
			end = len(paths)
		}
		var (
			query strings.Builder
			args  = make([]any, 0, end-start+3)
		)
		query.WriteString(`DELETE FROM file_manifest WHERE tenant_id = $1 AND session_id = $2 AND path IN (`)
		args = append(args, tenantID.String(), sessionID.String())
		for i, path := range paths[start:end] {
			if i > 0 {
				query.WriteString(", ")
			}
			fmt.Fprintf(&query, "$%d", len(args)+1)
			args = append(args, path)
		}
		fmt.Fprintf(&query, `) AND updated_seq < $%d`, len(args)+1)
		args = append(args, maxSeq)
		if _, err := db.Exec(ctx, query.String(), args...); err != nil {
			return fmt.Errorf("store: delete stale file manifest rows: %w", err)
		}
	}
	return nil
}

func (b *sqliteBackend) putSessionSnapshot(ctx context.Context, tenantID, sessionID uuid.UUID, seq int64, treeHash string) error {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("store: put session snapshot: %w", err)
	}
	defer release()
	if _, err := db.Exec(ctx, `
		INSERT INTO session_snapshot (tenant_id, session_id, seq, tree_hash, created_at)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (tenant_id, session_id, seq) DO NOTHING`,
		tenantID.String(), sessionID.String(), seq, treeHash, microsNow()); err != nil {
		return fmt.Errorf("store: put session snapshot: %w", err)
	}
	return nil
}

func (b *sqliteBackend) getSessionSnapshot(ctx context.Context, tenantID, sessionID uuid.UUID, seq int64) (string, bool, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return "", false, fmt.Errorf("store: read session snapshot: %w", err)
	}
	defer release()
	var raw string
	err = db.QueryRow(ctx, `
		SELECT tree_hash FROM session_snapshot
		WHERE tenant_id = $1 AND session_id = $2 AND seq = $3`,
		tenantID.String(), sessionID.String(), seq).Scan(&raw)
	if errors.Is(err, ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("store: read session snapshot: %w", err)
	}
	return raw, true, nil
}

func (b *sqliteBackend) getSessionSnapshotAtOrBefore(ctx context.Context, tenantID, sessionID uuid.UUID, seq int64) (SessionSnapshotRow, bool, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return SessionSnapshotRow{}, false, fmt.Errorf("store: read session snapshot at or before: %w", err)
	}
	defer release()
	var row SessionSnapshotRow
	err = db.QueryRow(ctx, `
		SELECT tree_hash, seq FROM session_snapshot
		WHERE tenant_id = $1 AND session_id = $2 AND seq <= $3
		ORDER BY seq DESC LIMIT 1`,
		tenantID.String(), sessionID.String(), seq).Scan(&row.TreeHash, &row.Seq)
	if errors.Is(err, ErrNotFound) {
		return SessionSnapshotRow{}, false, nil
	}
	if err != nil {
		return SessionSnapshotRow{}, false, fmt.Errorf("store: read session snapshot at or before: %w", err)
	}
	return row, true, nil
}
