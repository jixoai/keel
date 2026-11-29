// Package conformance is the shared test suite every fileplugin.Manifest
// implementation must pass (change keel-storage-dialects, task 3.3). It is a
// normal package (not a _test.go file) so the in-memory manifest, the store
// adapter on PostgreSQL and the store adapter on SQLite run exactly these
// assertions.
package conformance

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/fileplugin"
	"github.com/jixoai/keel/internal/layerfs"
)

// Factory builds one isolated implementation. It must be usable immediately;
// opening or migrating a backend is the factory's job.
type Factory func(t *testing.T) fileplugin.Manifest

// Run executes the full manifest contract suite and returns every tenant id it
// used, so a durable factory can delete the rows it created.
func Run(t *testing.T, newManifest Factory) []uuid.UUID {
	t.Helper()
	used := make([]uuid.UUID, 0, 6)
	newTenant := func() uuid.UUID {
		id := uuid.New()
		used = append(used, id)
		return id
	}
	t.Run("get list and fields", func(t *testing.T) { runGetList(t, newManifest(t), newTenant()) })
	t.Run("list byte order", func(t *testing.T) { runListByteOrder(t, newManifest(t), newTenant()) })
	t.Run("upsert ordering", func(t *testing.T) { runUpsertOrdering(t, newManifest(t), newTenant()) })
	t.Run("delete and delete stale", func(t *testing.T) { runDelete(t, newManifest(t), newTenant()) })
	t.Run("delete stale across chunks", func(t *testing.T) { runDeleteStaleChunks(t, newManifest(t), newTenant()) })
	t.Run("snapshots", func(t *testing.T) { runSnapshots(t, newManifest(t), newTenant()) })
	t.Run("malformed entries", func(t *testing.T) { runMalformed(t, newManifest(t), newTenant()) })
	t.Run("tenant isolation", func(t *testing.T) { runTenantIsolation(t, newManifest(t), newTenant(), newTenant()) })
	return used
}

func hash(seed string) layerfs.Hash { return layerfs.HashBytes([]byte(seed)) }

func entry(path, seed string, seq int64) fileplugin.Entry {
	return fileplugin.Entry{
		Path:       path,
		Hash:       hash(seed),
		Mode:       0o644,
		Size:       int64(len(seed)),
		UpdatedSeq: seq,
	}
}

func runGetList(t *testing.T, manifest fileplugin.Manifest, tenant uuid.UUID) {
	ctx := context.Background()
	session := uuid.New()
	if got, ok, err := manifest.Get(ctx, tenant, session, "missing.txt"); err != nil || ok || got != (fileplugin.Entry{}) {
		t.Fatalf("get missing = %+v ok=%v err=%v", got, ok, err)
	}
	if list, err := manifest.List(ctx, tenant, session); err != nil || len(list) != 0 {
		t.Fatalf("empty list = %+v err=%v", list, err)
	}
	entries := []fileplugin.Entry{
		entry("a.txt", "alpha", 10),
		entry("dir/b.txt", "beta", 10),
		entry("z.txt", "zeta", 10),
	}
	entries[0].Mode = 0o600
	entries[0].LastTaskID = "task-1"
	if err := manifest.Upsert(ctx, tenant, session, entries); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	got, ok, err := manifest.Get(ctx, tenant, session, "a.txt")
	if err != nil || !ok {
		t.Fatalf("get a.txt = ok=%v err=%v", ok, err)
	}
	if got != entries[0] {
		t.Fatalf("get a.txt = %+v, want %+v", got, entries[0])
	}
	list, err := manifest.List(ctx, tenant, session)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 3 || list[0].Path != "a.txt" || list[1].Path != "dir/b.txt" || list[2].Path != "z.txt" {
		t.Fatalf("list = %+v", list)
	}
	if list[0] != entries[0] {
		t.Fatalf("listed a.txt = %+v, want %+v", list[0], entries[0])
	}
}

func runListByteOrder(t *testing.T, manifest fileplugin.Manifest, tenant uuid.UUID) {
	ctx := context.Background()
	session := uuid.New()
	paths := []string{"a.txt", "A.txt", "B.txt", "z.txt"}
	entries := make([]fileplugin.Entry, 0, len(paths))
	for index, path := range paths {
		entries = append(entries, entry(path, path, int64(index+1)))
	}
	if err := manifest.Upsert(ctx, tenant, session, entries); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	list, err := manifest.List(ctx, tenant, session)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	got := make([]string, 0, len(list))
	for _, item := range list {
		got = append(got, item.Path)
	}
	if len(got) != 4 || got[0] != "A.txt" || got[1] != "B.txt" || got[2] != "a.txt" || got[3] != "z.txt" {
		t.Fatalf("byte-order list = %v", got)
	}
}

func runUpsertOrdering(t *testing.T, manifest fileplugin.Manifest, tenant uuid.UUID) {
	ctx := context.Background()
	session := uuid.New()
	const path = "log.txt"
	newer := entry(path, "seq-10", 10)
	newer.LastTaskID = "task-10"
	if err := manifest.Upsert(ctx, tenant, session, []fileplugin.Entry{newer}); err != nil {
		t.Fatalf("upsert newer: %v", err)
	}
	// An older event cannot overwrite a newer projection.
	if err := manifest.Upsert(ctx, tenant, session, []fileplugin.Entry{entry(path, "seq-9", 9)}); err != nil {
		t.Fatalf("upsert older: %v", err)
	}
	got, _, err := manifest.Get(ctx, tenant, session, path)
	if err != nil || got != newer {
		t.Fatalf("after older upsert = %+v err=%v, want %+v", got, err, newer)
	}
	// The guard is <=: the same sequence refreshes the row.
	same := entry(path, "seq-10-again", 10)
	if err := manifest.Upsert(ctx, tenant, session, []fileplugin.Entry{same}); err != nil {
		t.Fatalf("upsert same seq: %v", err)
	}
	got, _, err = manifest.Get(ctx, tenant, session, path)
	if err != nil || got != same {
		t.Fatalf("after same-seq upsert = %+v err=%v, want %+v", got, err, same)
	}
	// LastTaskID is nullable: an empty value clears a previous attribution.
	later := entry(path, "seq-11", 11)
	if err := manifest.Upsert(ctx, tenant, session, []fileplugin.Entry{later}); err != nil {
		t.Fatalf("upsert later: %v", err)
	}
	got, _, err = manifest.Get(ctx, tenant, session, path)
	if err != nil || got != later || got.LastTaskID != "" {
		t.Fatalf("after later upsert = %+v err=%v, want %+v", got, err, later)
	}

	// A batch applies its statements in order: the older statement is skipped,
	// the newer one wins.
	if err := manifest.Upsert(ctx, tenant, session, []fileplugin.Entry{entry(path, "batch-10", 10)}); err != nil {
		t.Fatalf("upsert batch baseline: %v", err)
	}
	batchNewer := entry(path, "batch-12", 12)
	if err := manifest.Upsert(ctx, tenant, session, []fileplugin.Entry{
		entry(path, "batch-8", 8),
		batchNewer,
	}); err != nil {
		t.Fatalf("upsert batch: %v", err)
	}
	got, _, err = manifest.Get(ctx, tenant, session, path)
	if err != nil || got != batchNewer {
		t.Fatalf("after batch upsert = %+v err=%v, want %+v", got, err, batchNewer)
	}
}

func runDelete(t *testing.T, manifest fileplugin.Manifest, tenant uuid.UUID) {
	ctx := context.Background()
	session := uuid.New()
	entries := []fileplugin.Entry{
		entry("a.txt", "a", 5),
		entry("b.txt", "b", 5),
		entry("c.txt", "c", 10),
		entry("d.txt", "d", 20),
	}
	if err := manifest.Upsert(ctx, tenant, session, entries); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if err := manifest.Delete(ctx, tenant, session, "a.txt"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, ok, err := manifest.Get(ctx, tenant, session, "a.txt"); err != nil || ok {
		t.Fatalf("deleted entry = ok=%v err=%v", ok, err)
	}
	if err := manifest.Delete(ctx, tenant, session, "missing.txt"); err != nil {
		t.Fatalf("delete missing: %v", err)
	}
	// Only rows written before maxSeq are eligible. c.txt was written at exactly
	// maxSeq and survives the strict comparison.
	if err := manifest.DeleteStale(ctx, tenant, session, []string{"b.txt", "c.txt", "missing.txt"}, 10); err != nil {
		t.Fatalf("delete stale: %v", err)
	}
	list, err := manifest.List(ctx, tenant, session)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 2 || list[0].Path != "c.txt" || list[1].Path != "d.txt" {
		t.Fatalf("after delete stale = %+v", list)
	}
	// An empty path list is a no-op, and d.txt was not named.
	if err := manifest.DeleteStale(ctx, tenant, session, nil, 100); err != nil {
		t.Fatalf("delete stale empty: %v", err)
	}
	if _, ok, err := manifest.Get(ctx, tenant, session, "d.txt"); err != nil || !ok {
		t.Fatalf("d.txt after empty stale = ok=%v err=%v", ok, err)
	}
}

// runDeleteStaleChunks crosses the batching boundary both durable backends use
// (PostgreSQL deletes in chunks of 1000; SQLite rebuilds the IN list in the
// same chunks) and re-pins the strict updated_seq cutoff on every chunk.
func runDeleteStaleChunks(t *testing.T, manifest fileplugin.Manifest, tenant uuid.UUID) {
	ctx := context.Background()
	session := uuid.New()
	const total = 1205
	entries := make([]fileplugin.Entry, 0, total)
	paths := make([]string, 0, total)
	for i := 0; i < total; i++ {
		path := fmt.Sprintf("bulk/%04d.txt", i)
		seq := int64(5)
		if i%2 == 1 {
			seq = 10
		}
		entries = append(entries, fileplugin.Entry{
			Path:       path,
			Hash:       layerfs.HashBytes([]byte(path)),
			Mode:       0o644,
			Size:       int64(i),
			UpdatedSeq: seq,
		})
		paths = append(paths, path)
	}
	if err := manifest.Upsert(ctx, tenant, session, entries); err != nil {
		t.Fatalf("upsert bulk: %v", err)
	}
	if err := manifest.DeleteStale(ctx, tenant, session, paths, 10); err != nil {
		t.Fatalf("delete stale bulk: %v", err)
	}
	list, err := manifest.List(ctx, tenant, session)
	if err != nil {
		t.Fatalf("list bulk: %v", err)
	}
	if len(list) != total/2 {
		t.Fatalf("rows after bulk stale = %d, want %d", len(list), total/2)
	}
	for _, row := range list {
		if row.UpdatedSeq != 10 {
			t.Fatalf("row %s survived with seq %d, want the maxSeq cutoff rows only", row.Path, row.UpdatedSeq)
		}
	}
}

func runSnapshots(t *testing.T, manifest fileplugin.Manifest, tenant uuid.UUID) {
	ctx := context.Background()
	session := uuid.New()
	if tree, ok, err := manifest.Snapshot(ctx, tenant, session, 5); err != nil || ok || tree != "" {
		t.Fatalf("missing snapshot = %q ok=%v err=%v", tree, ok, err)
	}
	if tree, seq, ok, err := manifest.SnapshotAtOrBefore(ctx, tenant, session, 5); err != nil || ok || tree != "" || seq != 0 {
		t.Fatalf("missing snapshot at or before = %q/%d ok=%v err=%v", tree, seq, ok, err)
	}
	first, second := hash("tree-5"), hash("tree-10")
	if err := manifest.PutSnapshot(ctx, tenant, session, 5, first); err != nil {
		t.Fatalf("put 5: %v", err)
	}
	if err := manifest.PutSnapshot(ctx, tenant, session, 10, second); err != nil {
		t.Fatalf("put 10: %v", err)
	}
	if tree, ok, err := manifest.Snapshot(ctx, tenant, session, 5); err != nil || !ok || tree != first {
		t.Fatalf("snapshot 5 = %q ok=%v err=%v", tree, ok, err)
	}
	// A repeated sequence keeps the first tree.
	if err := manifest.PutSnapshot(ctx, tenant, session, 10, hash("tree-10-again")); err != nil {
		t.Fatalf("put duplicate: %v", err)
	}
	if tree, ok, err := manifest.Snapshot(ctx, tenant, session, 10); err != nil || !ok || tree != second {
		t.Fatalf("snapshot 10 after duplicate = %q ok=%v err=%v", tree, ok, err)
	}
	cases := []struct {
		query   int64
		want    layerfs.Hash
		wantSeq int64
		found   bool
	}{
		{4, "", 0, false},
		{5, first, 5, true},
		{7, first, 5, true},
		{10, second, 10, true},
		{100, second, 10, true},
	}
	for _, tc := range cases {
		tree, seq, ok, err := manifest.SnapshotAtOrBefore(ctx, tenant, session, tc.query)
		if err != nil || ok != tc.found || tree != tc.want || seq != tc.wantSeq {
			t.Fatalf("snapshot at or before %d = %q/%d ok=%v err=%v, want %q/%d ok=%v",
				tc.query, tree, seq, ok, err, tc.want, tc.wantSeq, tc.found)
		}
	}
	// Another session in the same tenant has its own snapshot space.
	if _, ok, err := manifest.Snapshot(ctx, tenant, uuid.New(), 5); err != nil || ok {
		t.Fatalf("foreign session snapshot = ok=%v err=%v", ok, err)
	}
}

func runMalformed(t *testing.T, manifest fileplugin.Manifest, tenant uuid.UUID) {
	ctx := context.Background()
	session := uuid.New()
	for _, malformed := range []fileplugin.Entry{
		{Path: "", Hash: hash("empty-path"), Mode: 0o644, UpdatedSeq: 1},
		{Path: "bad-hash.txt", Hash: layerfs.Hash("not-a-hash"), Mode: 0o644, UpdatedSeq: 1},
	} {
		err := manifest.Upsert(ctx, tenant, session, []fileplugin.Entry{malformed})
		if fileplugin.CodeOf(err) != fileplugin.CodeInvalid {
			t.Fatalf("malformed %q error = %v, want invalid_arguments", malformed.Path, err)
		}
		if !strings.Contains(err.Error(), "is malformed") {
			t.Fatalf("malformed error %q does not name the malformed entry", err)
		}
	}
	if list, err := manifest.List(ctx, tenant, session); err != nil || len(list) != 0 {
		t.Fatalf("malformed upsert wrote rows: %+v err=%v", list, err)
	}
	mixed := []fileplugin.Entry{
		entry("valid.txt", "valid", 1),
		{Path: "bad-hash.txt", Hash: layerfs.Hash("not-a-hash"), Mode: 0o644, UpdatedSeq: 2},
	}
	if err := manifest.Upsert(ctx, tenant, session, mixed); fileplugin.CodeOf(err) != fileplugin.CodeInvalid {
		t.Fatalf("mixed malformed batch error = %v, want invalid_arguments", err)
	}
	if list, err := manifest.List(ctx, tenant, session); err != nil || len(list) != 0 {
		t.Fatalf("mixed malformed batch wrote rows: %+v err=%v", list, err)
	}
	if err := manifest.Upsert(ctx, tenant, session, nil); err != nil {
		t.Fatalf("empty upsert: %v", err)
	}
}

func runTenantIsolation(t *testing.T, manifest fileplugin.Manifest, tenantA, tenantB uuid.UUID) {
	ctx := context.Background()
	sessionA, sessionB := uuid.New(), uuid.New()
	first, second := hash("tenant-a"), hash("tenant-b")
	if err := manifest.Upsert(ctx, tenantA, sessionA, []fileplugin.Entry{{
		Path: "same.txt", Hash: first, Mode: 0o644, Size: 1, UpdatedSeq: 1,
	}}); err != nil {
		t.Fatalf("upsert tenant A: %v", err)
	}
	if err := manifest.Upsert(ctx, tenantB, sessionB, []fileplugin.Entry{{
		Path: "same.txt", Hash: second, Mode: 0o600, Size: 2, UpdatedSeq: 9,
	}}); err != nil {
		t.Fatalf("upsert tenant B: %v", err)
	}
	gotA, ok, err := manifest.Get(ctx, tenantA, sessionA, "same.txt")
	if err != nil || !ok || gotA.Hash != first || gotA.UpdatedSeq != 1 {
		t.Fatalf("tenant A row = %+v ok=%v err=%v", gotA, ok, err)
	}
	gotB, ok, err := manifest.Get(ctx, tenantB, sessionB, "same.txt")
	if err != nil || !ok || gotB.Hash != second || gotB.UpdatedSeq != 9 {
		t.Fatalf("tenant B row = %+v ok=%v err=%v", gotB, ok, err)
	}
	if list, err := manifest.List(ctx, tenantA, sessionA); err != nil || len(list) != 1 {
		t.Fatalf("tenant A list = %+v err=%v", list, err)
	}
	// A stale sweep in one tenant cannot remove the other tenant's row.
	if err := manifest.DeleteStale(ctx, tenantA, sessionA, []string{"same.txt"}, 100); err != nil {
		t.Fatalf("delete stale tenant A: %v", err)
	}
	if _, ok, err := manifest.Get(ctx, tenantB, sessionB, "same.txt"); err != nil || !ok {
		t.Fatalf("tenant B row after tenant A stale = ok=%v err=%v", ok, err)
	}
	// Snapshots are tenant-scoped too.
	if err := manifest.PutSnapshot(ctx, tenantA, sessionA, 3, first); err != nil {
		t.Fatalf("put tenant A snapshot: %v", err)
	}
	if err := manifest.PutSnapshot(ctx, tenantB, sessionB, 3, second); err != nil {
		t.Fatalf("put tenant B snapshot: %v", err)
	}
	if tree, ok, err := manifest.Snapshot(ctx, tenantA, sessionA, 3); err != nil || !ok || tree != first {
		t.Fatalf("tenant A snapshot = %q ok=%v err=%v", tree, ok, err)
	}
	if tree, ok, err := manifest.Snapshot(ctx, tenantB, sessionB, 3); err != nil || !ok || tree != second {
		t.Fatalf("tenant B snapshot = %q ok=%v err=%v", tree, ok, err)
	}
}
