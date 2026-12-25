package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/collab"
	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/superagent"
	"github.com/jixoai/keel/internal/superagentstore"
)

// TestSuperagentSQLiteNamespaceLeaseAndRestart opens the plugin's own SQLite
// namespace, proves the process-local writer lease excludes a second writer,
// then closes the provider (which must drop the lease with the handle) and
// reopens the same file. The work item survives and the lease is acquirable
// again, so a restart never deadlocks on a stale holder.
func TestSuperagentSQLiteNamespaceLeaseAndRestart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "superagent.db")
	cfg, err := superagentConfigFromProject(deploymentconfig.SuperagentModuleConfig{
		Enabled:         true,
		Source:          superagent.SourceFixture,
		OrchestratorBot: "orchestrator",
		WorkerBot:       "worker",
		Interval:        time.Second,
	}, deploymentconfig.Secrets{})
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	storageCfg := superagentProjectStorageConfig{SQLitePath: path, BusyTimeout: 250 * time.Millisecond}
	storage, err := openSuperagentProjectStorage(ctx, cfg, storageCfg)
	if err != nil {
		t.Fatalf("open super-agent storage: %v", err)
	}
	// Hold the provider until the test ends even if an assertion fails earlier:
	// on Windows SQLite locks the file until every connection closes, so a
	// leaked handle turns the t.TempDir cleanup into a second, misleading
	// failure. Close is idempotent, so the explicit restart close below still
	// proves the lease-clearing behavior.
	t.Cleanup(func() {
		if err := storage.Close(); err != nil {
			t.Errorf("close super-agent storage: %v", err)
		}
	})
	if storage.Domain == nil || storage.Namespace == nil || storage.Provider == nil {
		t.Fatal("storage is missing the domain, namespace or provider")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat namespace file: %v", err)
	}
	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("namespace file mode = %o, want 600", perm)
		}
	}

	tenant := uuid.New()
	item := collab.WorkItem{
		ID: uuid.New(), TenantID: tenant, ModeID: collab.ModeSuperagent,
		Title: "restart ticket", Status: collab.WorkItemOpen,
	}
	created, err := storage.Domain.CreateWorkItem(ctx, item)
	if err != nil {
		t.Fatalf("create work item: %v", err)
	}
	lease, err := storage.Domain.AcquireWriterLease(ctx, tenant)
	if err != nil {
		t.Fatalf("acquire lease: %v", err)
	}
	if err := lease.Healthy(ctx); err != nil {
		t.Fatalf("healthy lease: %v", err)
	}
	if _, err := storage.Domain.AcquireWriterLease(ctx, tenant); !errors.Is(err, superagent.ErrWriterLeaseHeld) {
		t.Fatalf("second lease = %v, want ErrWriterLeaseHeld", err)
	}
	if err := lease.Release(ctx); err != nil {
		t.Fatalf("release lease: %v", err)
	}
	if err := lease.Healthy(ctx); !errors.Is(err, superagent.ErrWriterLeaseHeld) {
		t.Fatalf("healthy after release = %v, want ErrWriterLeaseHeld", err)
	}

	// Hold a fresh lease across the close: the namespace CloseHook must clear
	// the process-local registry, or reopening the same file would deadlock.
	held, err := storage.Domain.AcquireWriterLease(ctx, tenant)
	if err != nil {
		t.Fatalf("acquire held lease: %v", err)
	}
	if err := storage.Close(); err != nil {
		t.Fatalf("close super-agent storage: %v", err)
	}
	if err := held.Healthy(ctx); !errors.Is(err, superagent.ErrWriterLeaseHeld) {
		t.Fatalf("healthy after namespace close = %v, want ErrWriterLeaseHeld", err)
	}

	reopened, err := openSuperagentProjectStorage(ctx, cfg, storageCfg)
	if err != nil {
		t.Fatalf("reopen super-agent storage: %v", err)
	}
	defer reopened.Close()
	stored, err := reopened.Domain.GetWorkItem(ctx, tenant, item.ID)
	if err != nil {
		t.Fatalf("read work item after restart: %v", err)
	}
	if stored.Title != created.Title || stored.ID != created.ID {
		t.Fatalf("restart row = %+v, want %+v", stored, created)
	}
	regained, err := reopened.Domain.AcquireWriterLease(ctx, tenant)
	if err != nil {
		t.Fatalf("reacquire lease after restart: %v", err)
	}
	if err := regained.Release(ctx); err != nil {
		t.Fatalf("release reacquired lease: %v", err)
	}
	if _, err := reopened.Domain.GetWorkItem(ctx, uuid.New(), item.ID); !errors.Is(err, collab.ErrWorkItemNotFound) {
		t.Fatalf("cross-tenant read = %v, want ErrWorkItemNotFound", err)
	}
}

// TestSuperagentSQLiteNamespaceIsIndependent proves the superagent file is its
// own namespace: it has the plugin tables and no board tables.
func TestSuperagentSQLiteNamespaceIsIndependent(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "superagent.db")
	cfg := superagentConfig{
		Enabled: true, Source: superagent.SourceFixture, OrchestratorBot: "o", WorkerBot: "w",
	}
	storage, err := openSuperagentProjectStorage(ctx, cfg, superagentProjectStorageConfig{SQLitePath: path})
	if err != nil {
		t.Fatalf("open storage: %v", err)
	}
	defer storage.Close()
	if _, err := storage.Namespace.DB().Exec(ctx, `SELECT 1 FROM superagent_work_items`); err != nil {
		t.Fatalf("superagent table is unreadable: %v", err)
	}
	if _, err := storage.Namespace.DB().Exec(ctx, `SELECT 1 FROM board_tenant_sync_entries`); err == nil {
		t.Fatal("superagent namespace can read a board table")
	}
	if _, err := storage.Domain.CreateWorkItem(ctx, collab.WorkItem{
		ID: uuid.New(), TenantID: uuid.New(), ModeID: collab.ModeSuperagent,
		Title: "independent", Status: collab.WorkItemOpen,
	}); err != nil {
		t.Fatalf("create work item: %v", err)
	}
}

// TestSuperagentSQLiteNamespaceBaseDir proves the derivation branch: with only
// a BaseDir the plugin file uses the namespace's default file name, and a
// closed provider makes the domain store fail (no silent use-after-close).
func TestSuperagentSQLiteNamespaceBaseDir(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	cfg := superagentConfig{
		Enabled: true, Source: superagent.SourceFixture, OrchestratorBot: "o", WorkerBot: "w",
	}
	storage, err := openSuperagentProjectStorage(ctx, cfg, superagentProjectStorageConfig{BaseDir: base})
	if err != nil {
		t.Fatalf("open storage: %v", err)
	}
	path := filepath.Join(base, superagentstore.Definition().SQLiteFile)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("default namespace file %s: %v", path, err)
	}
	if err := storage.Domain.Ping(ctx); err != nil {
		t.Fatalf("ping before close: %v", err)
	}
	if err := storage.Close(); err != nil {
		t.Fatalf("close storage: %v", err)
	}
	if err := storage.Domain.Ping(ctx); err == nil {
		t.Fatal("domain store still answers after the provider closed")
	}
	if _, err := storage.Domain.ListWorkItems(ctx, uuid.New(), collab.WorkFilter{}); err == nil {
		t.Fatal("domain list still answers after the provider closed")
	}
}
