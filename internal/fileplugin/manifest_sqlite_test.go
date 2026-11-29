//go:build sqlite

package fileplugin_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/fileplugin"
	"github.com/jixoai/keel/internal/fileplugin/conformance"
	"github.com/jixoai/keel/internal/layerfs"
	"github.com/jixoai/keel/internal/store"
)

func openSQLiteManifestStore(t *testing.T, controlPath string) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + controlPath,
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	return st
}

// provisioningManifest creates the control catalog row the multi-file SQLite
// layout requires before a tenant file can be resolved. The shared conformance
// suite names tenants with random UUIDs and has no provisioning hook;
// production callers create tenants through CreateTenant.
type provisioningManifest struct {
	fileplugin.Manifest
	core *store.Store
}

func (p provisioningManifest) provision(tenantID uuid.UUID) error {
	if tenantID == uuid.Nil {
		return nil
	}
	_, err := p.core.CreateTenantReport(context.Background(), tenantID, "file-manifest-conformance")
	return err
}

func (p provisioningManifest) Get(ctx context.Context, tenantID, sessionID uuid.UUID, path string) (fileplugin.Entry, bool, error) {
	if err := p.provision(tenantID); err != nil {
		return fileplugin.Entry{}, false, err
	}
	return p.Manifest.Get(ctx, tenantID, sessionID, path)
}

func (p provisioningManifest) List(ctx context.Context, tenantID, sessionID uuid.UUID) ([]fileplugin.Entry, error) {
	if err := p.provision(tenantID); err != nil {
		return nil, err
	}
	return p.Manifest.List(ctx, tenantID, sessionID)
}

func (p provisioningManifest) Upsert(ctx context.Context, tenantID, sessionID uuid.UUID, entries []fileplugin.Entry) error {
	if err := p.provision(tenantID); err != nil {
		return err
	}
	return p.Manifest.Upsert(ctx, tenantID, sessionID, entries)
}

func (p provisioningManifest) Delete(ctx context.Context, tenantID, sessionID uuid.UUID, path string) error {
	if err := p.provision(tenantID); err != nil {
		return err
	}
	return p.Manifest.Delete(ctx, tenantID, sessionID, path)
}

func (p provisioningManifest) DeleteStale(ctx context.Context, tenantID, sessionID uuid.UUID, paths []string, maxSeq int64) error {
	if err := p.provision(tenantID); err != nil {
		return err
	}
	return p.Manifest.DeleteStale(ctx, tenantID, sessionID, paths, maxSeq)
}

func (p provisioningManifest) PutSnapshot(ctx context.Context, tenantID, sessionID uuid.UUID, seq int64, tree layerfs.Hash) error {
	if err := p.provision(tenantID); err != nil {
		return err
	}
	return p.Manifest.PutSnapshot(ctx, tenantID, sessionID, seq, tree)
}

func (p provisioningManifest) Snapshot(ctx context.Context, tenantID, sessionID uuid.UUID, seq int64) (layerfs.Hash, bool, error) {
	if err := p.provision(tenantID); err != nil {
		return "", false, err
	}
	return p.Manifest.Snapshot(ctx, tenantID, sessionID, seq)
}

func (p provisioningManifest) SnapshotAtOrBefore(ctx context.Context, tenantID, sessionID uuid.UUID, seq int64) (layerfs.Hash, int64, bool, error) {
	if err := p.provision(tenantID); err != nil {
		return "", 0, false, err
	}
	return p.Manifest.SnapshotAtOrBefore(ctx, tenantID, sessionID, seq)
}

// TestSQLiteManifestConformance runs the shared manifest contract against a
// SQLite tenant file.
func TestSQLiteManifestConformance(t *testing.T) {
	st := openSQLiteManifestStore(t, filepath.Join(t.TempDir(), "control.db"))
	conformance.Run(t, func(t *testing.T) fileplugin.Manifest {
		manifest, err := fileplugin.NewStoreManifest(st)
		if err != nil {
			t.Fatalf("store manifest: %v", err)
		}
		return provisioningManifest{Manifest: manifest, core: st}
	})
}

// TestSQLiteManifestTenantIsolationAndRestart proves the manifest rows live in
// the owning tenant's file (two tenants, two files), are invisible across
// tenants, and survive a store close/reopen on the same control database.
func TestSQLiteManifestTenantIsolationAndRestart(t *testing.T) {
	ctx := context.Background()
	controlPath := filepath.Join(t.TempDir(), "control.db")
	st := openSQLiteManifestStore(t, controlPath)
	tenantA, tenantB := uuid.New(), uuid.New()
	sessionA, sessionB := uuid.New(), uuid.New()
	for _, tenant := range []uuid.UUID{tenantA, tenantB} {
		created, err := st.CreateTenantReport(ctx, tenant, "manifest-"+tenant.String()[:8])
		if err != nil || !created {
			t.Fatalf("create tenant %s: created=%v err=%v", tenant, created, err)
		}
	}
	if err := st.CreateSession(ctx, tenantA, sessionA); err != nil {
		t.Fatalf("create session A: %v", err)
	}
	if err := st.CreateSession(ctx, tenantB, sessionB); err != nil {
		t.Fatalf("create session B: %v", err)
	}
	manifest, err := fileplugin.NewStoreManifest(st)
	if err != nil {
		t.Fatalf("store manifest: %v", err)
	}
	rowA := fileplugin.Entry{Path: "same.txt", Hash: layerfs.HashBytes([]byte("A")), Mode: 0o644, Size: 1, UpdatedSeq: 4}
	rowB := fileplugin.Entry{Path: "same.txt", Hash: layerfs.HashBytes([]byte("B")), Mode: 0o600, Size: 2, UpdatedSeq: 9, LastTaskID: "task-b"}
	if err := manifest.Upsert(ctx, tenantA, sessionA, []fileplugin.Entry{rowA}); err != nil {
		t.Fatalf("upsert A: %v", err)
	}
	if err := manifest.Upsert(ctx, tenantB, sessionB, []fileplugin.Entry{rowB}); err != nil {
		t.Fatalf("upsert B: %v", err)
	}
	snapA := layerfs.HashBytes([]byte("tree-a"))
	snapB := layerfs.HashBytes([]byte("tree-b"))
	if err := manifest.PutSnapshot(ctx, tenantA, sessionA, 4, snapA); err != nil {
		t.Fatalf("snapshot A: %v", err)
	}
	if err := manifest.PutSnapshot(ctx, tenantB, sessionB, 9, snapB); err != nil {
		t.Fatalf("snapshot B: %v", err)
	}

	for _, tenant := range []uuid.UUID{tenantA, tenantB} {
		tenantFile := filepath.Join(controlPath+".tenants", tenant.String()+".db")
		if info, err := os.Stat(tenantFile); err != nil || info.Size() == 0 {
			t.Fatalf("tenant file %s: info=%v err=%v", tenantFile, info, err)
		}
	}

	// Close and reopen the same control database: the tenant files are the
	// durable projection, not an in-process cache.
	st.Close()
	reopened := openSQLiteManifestStore(t, controlPath)
	manifest, err = fileplugin.NewStoreManifest(reopened)
	if err != nil {
		t.Fatalf("store manifest after restart: %v", err)
	}
	gotA, ok, err := manifest.Get(ctx, tenantA, sessionA, "same.txt")
	if err != nil || !ok || gotA != rowA {
		t.Fatalf("tenant A row after restart = %+v ok=%v err=%v, want %+v", gotA, ok, err, rowA)
	}
	gotB, ok, err := manifest.Get(ctx, tenantB, sessionB, "same.txt")
	if err != nil || !ok || gotB != rowB {
		t.Fatalf("tenant B row after restart = %+v ok=%v err=%v, want %+v", gotB, ok, err, rowB)
	}
	if list, err := manifest.List(ctx, tenantA, sessionA); err != nil || len(list) != 1 || list[0] != rowA {
		t.Fatalf("tenant A list after restart = %+v err=%v", list, err)
	}
	if tree, ok, err := manifest.Snapshot(ctx, tenantA, sessionA, 4); err != nil || !ok || tree != snapA {
		t.Fatalf("tenant A snapshot after restart = %q ok=%v err=%v", tree, ok, err)
	}
	if tree, ok, err := manifest.Snapshot(ctx, tenantB, sessionB, 9); err != nil || !ok || tree != snapB {
		t.Fatalf("tenant B snapshot after restart = %q ok=%v err=%v", tree, ok, err)
	}
	// The isolation still holds after the reopen.
	if _, ok, err := manifest.Get(ctx, tenantA, sessionA, "same.txt"); err != nil || !ok {
		t.Fatalf("tenant A row missing after restart: ok=%v err=%v", ok, err)
	}
	if err := manifest.DeleteStale(ctx, tenantA, sessionA, []string{"same.txt"}, 100); err != nil {
		t.Fatalf("stale sweep A after restart: %v", err)
	}
	if _, ok, err := manifest.Get(ctx, tenantB, sessionB, "same.txt"); err != nil || !ok {
		t.Fatalf("tenant B row after tenant A stale sweep = ok=%v err=%v", ok, err)
	}
}

// TestSQLiteManifestConcurrentWriters exercises the tenant transaction and the
// updated_seq guard with concurrent writers: the highest sequence wins the
// shared path regardless of commit order, and every writer's own path lands.
func TestSQLiteManifestConcurrentWriters(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteManifestStore(t, filepath.Join(t.TempDir(), "control.db"))
	tenant, session := uuid.New(), uuid.New()
	if _, err := st.CreateTenantReport(ctx, tenant, "manifest-concurrent"); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	manifest, err := fileplugin.NewStoreManifest(st)
	if err != nil {
		t.Fatalf("store manifest: %v", err)
	}
	const (
		workers = 8
		rounds  = 20
	)
	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			<-start
			for round := 0; round < rounds; round++ {
				seq := int64(worker*rounds + round + 1)
				shared := fileplugin.Entry{
					Path:       "shared.txt",
					Hash:       layerfs.HashBytes([]byte(fmt.Sprintf("shared-%d-%d", worker, round))),
					Mode:       0o644,
					Size:       1,
					UpdatedSeq: seq,
				}
				own := fileplugin.Entry{
					Path:       fmt.Sprintf("workers/%d.txt", worker),
					Hash:       layerfs.HashBytes([]byte(fmt.Sprintf("own-%d-%d", worker, round))),
					Mode:       0o644,
					Size:       1,
					UpdatedSeq: seq,
				}
				if err := manifest.Upsert(ctx, tenant, session, []fileplugin.Entry{shared, own}); err != nil {
					errs <- err
					return
				}
			}
		}(i)
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent upsert: %v", err)
	}
	list, err := manifest.List(ctx, tenant, session)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != workers+1 {
		t.Fatalf("listed %d rows, want %d", len(list), workers+1)
	}
	wantSeq := int64(workers * rounds)
	wantHash := layerfs.HashBytes([]byte(fmt.Sprintf("shared-%d-%d", workers-1, rounds-1)))
	shared, ok, err := manifest.Get(ctx, tenant, session, "shared.txt")
	if err != nil || !ok {
		t.Fatalf("shared row = ok=%v err=%v", ok, err)
	}
	if shared.UpdatedSeq != wantSeq || shared.Hash != wantHash {
		t.Fatalf("shared row = seq %d hash %s, want seq %d hash %s",
			shared.UpdatedSeq, shared.Hash, wantSeq, wantHash)
	}
}
