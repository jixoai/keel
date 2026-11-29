package fileplugin

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/layerfs"
	"github.com/jixoai/keel/internal/store"
)

// StoreManifest is the durable Manifest over the core store. PostgreSQL and
// SQLite are selected by the store itself, so the file plugin never holds a
// *pgxpool.Pool and the same adapter serves both backends. The store owns the
// SQL and the tenant-file routing (tenant schema v5 on SQLite); this adapter
// owns the contract's entry validation and translates the store's rows.
type StoreManifest struct {
	core *store.Store
}

var _ Manifest = (*StoreManifest)(nil)

// NewStoreManifest builds the durable manifest over an opened store.
func NewStoreManifest(core *store.Store) (*StoreManifest, error) {
	if core == nil {
		return nil, errors.New("fileplugin: a store is required")
	}
	return &StoreManifest{core: core}, nil
}

func manifestEntry(row store.FileManifestRow, hash layerfs.Hash) Entry {
	return Entry{
		Path:       row.Path,
		Hash:       hash,
		Mode:       uint32(row.Mode),
		Size:       row.Size,
		UpdatedSeq: row.UpdatedSeq,
		LastTaskID: row.LastTaskID,
	}
}

// Get implements Manifest.
func (m *StoreManifest) Get(ctx context.Context, tenantID, sessionID uuid.UUID, path string) (Entry, bool, error) {
	row, found, err := m.core.GetFileManifestEntry(ctx, tenantID, sessionID, path)
	if err != nil {
		return Entry{}, false, fmt.Errorf("fileplugin: read manifest: %w", err)
	}
	if !found {
		return Entry{}, false, nil
	}
	hash, err := layerfs.ParseHash(row.Hash)
	if err != nil {
		return Entry{}, false, err
	}
	return manifestEntry(row, hash), true, nil
}

// List implements Manifest.
func (m *StoreManifest) List(ctx context.Context, tenantID, sessionID uuid.UUID) ([]Entry, error) {
	rows, err := m.core.ListFileManifestEntries(ctx, tenantID, sessionID)
	if err != nil {
		return nil, fmt.Errorf("fileplugin: list manifest: %w", err)
	}
	entries := make([]Entry, 0, len(rows))
	for _, row := range rows {
		hash, err := layerfs.ParseHash(row.Hash)
		if err != nil {
			return nil, err
		}
		entries = append(entries, manifestEntry(row, hash))
	}
	return entries, nil
}

// Upsert implements Manifest. Every entry is validated before the store writes,
// so a malformed batch leaves the projection untouched on both backends.
func (m *StoreManifest) Upsert(ctx context.Context, tenantID, sessionID uuid.UUID, entries []Entry) error {
	if len(entries) == 0 {
		return nil
	}
	rows := make([]store.FileManifestRow, 0, len(entries))
	for _, entry := range entries {
		if entry.Path == "" || !entry.Hash.Valid() {
			return Errorf(CodeInvalid, "manifest entry %q is malformed", entry.Path)
		}
		rows = append(rows, store.FileManifestRow{
			Path:       entry.Path,
			Hash:       entry.Hash.String(),
			Mode:       int32(entry.Mode),
			Size:       entry.Size,
			UpdatedSeq: entry.UpdatedSeq,
			LastTaskID: entry.LastTaskID,
		})
	}
	if err := m.core.UpsertFileManifestEntries(ctx, tenantID, sessionID, rows); err != nil {
		return fmt.Errorf("fileplugin: manifest upsert: %w", err)
	}
	return nil
}

// Delete implements Manifest.
func (m *StoreManifest) Delete(ctx context.Context, tenantID, sessionID uuid.UUID, path string) error {
	if err := m.core.DeleteFileManifestEntry(ctx, tenantID, sessionID, path); err != nil {
		return fmt.Errorf("fileplugin: delete manifest: %w", err)
	}
	return nil
}

// DeleteStale implements Manifest.
func (m *StoreManifest) DeleteStale(ctx context.Context, tenantID, sessionID uuid.UUID, paths []string, maxSeq int64) error {
	if len(paths) == 0 {
		return nil
	}
	if err := m.core.DeleteStaleFileManifestEntries(ctx, tenantID, sessionID, paths, maxSeq); err != nil {
		return fmt.Errorf("fileplugin: delete stale manifest rows: %w", err)
	}
	return nil
}

// PutSnapshot implements Manifest.
func (m *StoreManifest) PutSnapshot(ctx context.Context, tenantID, sessionID uuid.UUID, seq int64, tree layerfs.Hash) error {
	if err := m.core.PutSessionSnapshot(ctx, tenantID, sessionID, seq, tree.String()); err != nil {
		return fmt.Errorf("fileplugin: put snapshot: %w", err)
	}
	return nil
}

// Snapshot implements Manifest.
func (m *StoreManifest) Snapshot(ctx context.Context, tenantID, sessionID uuid.UUID, seq int64) (layerfs.Hash, bool, error) {
	raw, found, err := m.core.GetSessionSnapshot(ctx, tenantID, sessionID, seq)
	if err != nil {
		return "", false, fmt.Errorf("fileplugin: read snapshot: %w", err)
	}
	if !found {
		return "", false, nil
	}
	tree, err := layerfs.ParseHash(raw)
	if err != nil {
		return "", false, err
	}
	return tree, true, nil
}

// SnapshotAtOrBefore implements Manifest.
func (m *StoreManifest) SnapshotAtOrBefore(ctx context.Context, tenantID, sessionID uuid.UUID, seq int64) (layerfs.Hash, int64, bool, error) {
	row, found, err := m.core.GetSessionSnapshotAtOrBefore(ctx, tenantID, sessionID, seq)
	if err != nil {
		return "", 0, false, fmt.Errorf("fileplugin: read snapshot at or before: %w", err)
	}
	if !found {
		return "", 0, false, nil
	}
	tree, err := layerfs.ParseHash(row.TreeHash)
	if err != nil {
		return "", 0, false, err
	}
	return tree, row.Seq, true, nil
}
