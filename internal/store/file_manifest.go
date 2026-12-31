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

	"github.com/google/uuid"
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

	return s.sqlite.getFileManifestEntry(ctx, tenantID, sessionID, path)

}

// ListFileManifestEntries lists one session's projection ordered by path.
func (s *Store) ListFileManifestEntries(ctx context.Context, tenantID, sessionID uuid.UUID) ([]FileManifestRow, error) {

	return s.sqlite.listFileManifestEntries(ctx, tenantID, sessionID)

}

// UpsertFileManifestEntries writes the rows in one transaction. The
// updated_seq guard makes an out-of-order capture (or a replayed event) unable
// to overwrite a newer projection.
func (s *Store) UpsertFileManifestEntries(ctx context.Context, tenantID, sessionID uuid.UUID, entries []FileManifestRow) error {

	return s.sqlite.upsertFileManifestEntries(ctx, tenantID, sessionID, entries)

}

// DeleteFileManifestEntry removes one path projection.
func (s *Store) DeleteFileManifestEntry(ctx context.Context, tenantID, sessionID uuid.UUID, path string) error {

	return s.sqlite.deleteFileManifestEntry(ctx, tenantID, sessionID, path)

}

// DeleteStaleFileManifestEntries removes the given paths that a capture no
// longer sees. Only rows written before maxSeq are eligible, so a row a
// concurrent, later settlement refreshed survives.
func (s *Store) DeleteStaleFileManifestEntries(ctx context.Context, tenantID, sessionID uuid.UUID, paths []string, maxSeq int64) error {

	return s.sqlite.deleteStaleFileManifestEntries(ctx, tenantID, sessionID, paths, maxSeq)

}

// PutSessionSnapshot records the tree hash at an event sequence. A repeated
// sequence keeps the first recorded tree (ON CONFLICT DO NOTHING).
func (s *Store) PutSessionSnapshot(ctx context.Context, tenantID, sessionID uuid.UUID, seq int64, treeHash string) error {

	return s.sqlite.putSessionSnapshot(ctx, tenantID, sessionID, seq, treeHash)

}

// GetSessionSnapshot reads the exact snapshot at seq. found=false is a missing
// row (not an error).
func (s *Store) GetSessionSnapshot(ctx context.Context, tenantID, sessionID uuid.UUID, seq int64) (string, bool, error) {

	return s.sqlite.getSessionSnapshot(ctx, tenantID, sessionID, seq)

}

// GetSessionSnapshotAtOrBefore returns the newest snapshot at or before seq.
// found=false is a missing row (not an error).
func (s *Store) GetSessionSnapshotAtOrBefore(ctx context.Context, tenantID, sessionID uuid.UUID, seq int64) (SessionSnapshotRow, bool, error) {

	return s.sqlite.getSessionSnapshotAtOrBefore(ctx, tenantID, sessionID, seq)

}
