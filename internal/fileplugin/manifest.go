package fileplugin

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/layerfs"
)

// Manifest is the session-scoped path → hash projection. It is the only place
// paths exist; layerfs never sees them.
type Manifest interface {
	Get(ctx context.Context, tenantID, sessionID uuid.UUID, path string) (Entry, bool, error)
	List(ctx context.Context, tenantID, sessionID uuid.UUID) ([]Entry, error)
	Upsert(ctx context.Context, tenantID, sessionID uuid.UUID, entries []Entry) error
	Delete(ctx context.Context, tenantID, sessionID uuid.UUID, path string) error
	// DeleteStale removes manifest rows that a capture no longer sees in the
	// execution space. maxSeq is the settling event's seq: only rows established
	// by an earlier event are eligible, so a concurrent newer mutation survives.
	DeleteStale(ctx context.Context, tenantID, sessionID uuid.UUID, paths []string, maxSeq int64) error
	// PutSnapshot records the tree hash at an event sequence (fork O(1)).
	PutSnapshot(ctx context.Context, tenantID, sessionID uuid.UUID, seq int64, tree layerfs.Hash) error
	Snapshot(ctx context.Context, tenantID, sessionID uuid.UUID, seq int64) (layerfs.Hash, bool, error)
	// SnapshotAtOrBefore returns the newest snapshot at or before seq. A fork
	// origin is usually not itself a capture seq; the caller verifies that no
	// file mutation happened between the returned seq and the origin, which
	// makes the older tree an exact view of the origin.
	SnapshotAtOrBefore(ctx context.Context, tenantID, sessionID uuid.UUID, seq int64) (layerfs.Hash, int64, bool, error)
}

// MemoryManifest is the in-memory manifest (tests and a deployment without the
// migration applied). It enforces the same updated_seq monotonicity as the
// PostgreSQL projection.
type MemoryManifest struct {
	mu        sync.Mutex
	entries   map[string]Entry
	snapshots map[string]layerfs.Hash
}

// NewMemoryManifest builds an empty manifest.
func NewMemoryManifest() *MemoryManifest {
	return &MemoryManifest{entries: make(map[string]Entry), snapshots: make(map[string]layerfs.Hash)}
}

func memoryKey(tenantID, sessionID uuid.UUID, suffix string) string {
	return tenantID.String() + "/" + sessionID.String() + "/" + suffix
}

// Get implements Manifest.
func (m *MemoryManifest) Get(_ context.Context, tenantID, sessionID uuid.UUID, path string) (Entry, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.entries[memoryKey(tenantID, sessionID, path)]
	return entry, ok, nil
}

// List implements Manifest.
func (m *MemoryManifest) List(_ context.Context, tenantID, sessionID uuid.UUID) ([]Entry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	prefix := memoryKey(tenantID, sessionID, "")
	entries := make([]Entry, 0)
	for key, entry := range m.entries {
		if len(key) >= len(prefix) && key[:len(prefix)] == prefix {
			entries = append(entries, entry)
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	return entries, nil
}

// Upsert implements Manifest.
func (m *MemoryManifest) Upsert(_ context.Context, tenantID, sessionID uuid.UUID, entries []Entry) error {
	for _, entry := range entries {
		if entry.Path == "" || !entry.Hash.Valid() {
			return Errorf(CodeInvalid, "manifest entry %q is malformed", entry.Path)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, entry := range entries {
		key := memoryKey(tenantID, sessionID, entry.Path)
		if existing, ok := m.entries[key]; ok && existing.UpdatedSeq > entry.UpdatedSeq {
			continue
		}
		m.entries[key] = entry
	}
	return nil
}

// Delete implements Manifest.
func (m *MemoryManifest) Delete(_ context.Context, tenantID, sessionID uuid.UUID, path string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.entries, memoryKey(tenantID, sessionID, path))
	return nil
}

// DeleteStale implements Manifest.
func (m *MemoryManifest) DeleteStale(_ context.Context, tenantID, sessionID uuid.UUID, paths []string, maxSeq int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, path := range paths {
		key := memoryKey(tenantID, sessionID, path)
		entry, ok := m.entries[key]
		if !ok || entry.UpdatedSeq >= maxSeq {
			continue
		}
		delete(m.entries, key)
	}
	return nil
}

// PutSnapshot implements Manifest.
func (m *MemoryManifest) PutSnapshot(_ context.Context, tenantID, sessionID uuid.UUID, seq int64, tree layerfs.Hash) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := memoryKey(tenantID, sessionID, fmt.Sprintf("snapshot/%d", seq))
	if _, exists := m.snapshots[key]; !exists {
		m.snapshots[key] = tree
	}
	return nil
}

// Snapshot implements Manifest.
func (m *MemoryManifest) Snapshot(_ context.Context, tenantID, sessionID uuid.UUID, seq int64) (layerfs.Hash, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	tree, ok := m.snapshots[memoryKey(tenantID, sessionID, fmt.Sprintf("snapshot/%d", seq))]
	return tree, ok, nil
}

// SnapshotAtOrBefore implements Manifest.
func (m *MemoryManifest) SnapshotAtOrBefore(_ context.Context, tenantID, sessionID uuid.UUID, seq int64) (layerfs.Hash, int64, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	prefix := memoryKey(tenantID, sessionID, "snapshot/")
	bestSeq, best := int64(-1), layerfs.Hash("")
	for key, tree := range m.snapshots {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		candidate, err := strconv.ParseInt(strings.TrimPrefix(key, prefix), 10, 64)
		if err != nil || candidate > seq || candidate < bestSeq {
			continue
		}
		bestSeq, best = candidate, tree
	}
	if bestSeq < 0 {
		return "", 0, false, nil
	}
	return best, bestSeq, true, nil
}
