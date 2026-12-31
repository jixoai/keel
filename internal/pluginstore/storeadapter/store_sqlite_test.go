package storeadapter_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/pluginstore"
	"github.com/jixoai/keel/internal/pluginstore/conformance"
	"github.com/jixoai/keel/internal/pluginstore/storeadapter"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/store/sqliteadapter"
)

func openSQLiteStore(t *testing.T, controlPath string) *store.Store {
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

// provisioningStore creates the control catalog row the SQLite layout requires
// before a tenant file can be resolved. The shared conformance suite names
// tenants with random UUIDs and has no provisioning hook; production callers
// create tenants through CreateTenant.
type provisioningStore struct {
	pluginstore.Store
	core *store.Store
}

func (p provisioningStore) provision(tenantID uuid.UUID) error {
	if tenantID == uuid.Nil {
		return nil
	}
	_, err := p.core.CreateTenantReport(context.Background(), tenantID, "conformance")
	return err
}

func (p provisioningStore) GetState(ctx context.Context, tenantID uuid.UUID, pluginID, key string) (string, bool, error) {
	if err := p.provision(tenantID); err != nil {
		return "", false, err
	}
	return p.Store.GetState(ctx, tenantID, pluginID, key)
}

func (p provisioningStore) PutState(ctx context.Context, tenantID uuid.UUID, pluginID, key, value string) error {
	if err := p.provision(tenantID); err != nil {
		return err
	}
	return p.Store.PutState(ctx, tenantID, pluginID, key, value)
}

func (p provisioningStore) DeleteState(ctx context.Context, tenantID uuid.UUID, pluginID, key string) (bool, error) {
	if err := p.provision(tenantID); err != nil {
		return false, err
	}
	return p.Store.DeleteState(ctx, tenantID, pluginID, key)
}

func (p provisioningStore) ListState(ctx context.Context, tenantID uuid.UUID, pluginID string) ([]pluginstore.StateEntry, error) {
	if err := p.provision(tenantID); err != nil {
		return nil, err
	}
	return p.Store.ListState(ctx, tenantID, pluginID)
}

func (p provisioningStore) GetConfig(ctx context.Context, tenantID uuid.UUID, pluginID string) (pluginstore.Config, bool, error) {
	if err := p.provision(tenantID); err != nil {
		return pluginstore.Config{}, false, err
	}
	return p.Store.GetConfig(ctx, tenantID, pluginID)
}

func (p provisioningStore) PutConfig(ctx context.Context, tenantID uuid.UUID, pluginID string, document json.RawMessage) (pluginstore.Config, error) {
	if err := p.provision(tenantID); err != nil {
		return pluginstore.Config{}, err
	}
	return p.Store.PutConfig(ctx, tenantID, pluginID, document)
}

func (p provisioningStore) PutDependency(ctx context.Context, tenantID uuid.UUID, dependency pluginstore.Dependency) (pluginstore.Dependency, error) {
	if err := p.provision(tenantID); err != nil {
		return pluginstore.Dependency{}, err
	}
	return p.Store.PutDependency(ctx, tenantID, dependency)
}

func (p provisioningStore) ListDependencies(ctx context.Context, tenantID uuid.UUID) ([]pluginstore.Dependency, error) {
	if err := p.provision(tenantID); err != nil {
		return nil, err
	}
	return p.Store.ListDependencies(ctx, tenantID)
}

// TestSQLiteConformance runs the shared plugin contract against the store
// adapter on the tenant-file layout.
func TestSQLiteConformance(t *testing.T) {
	controlPath := filepath.Join(t.TempDir(), "control.db")
	st := openSQLiteStore(t, controlPath)
	adapter := storeadapter.New(st)
	conformance.Run(t, func(t *testing.T) pluginstore.Store {
		return provisioningStore{Store: adapter, core: st}
	})
}

// TestSQLitePluginPlatformTenantFilesAndRestart proves the plugin rows land in
// the owning tenant's file (not the control database and not the other
// tenant's file) and survive a close/reopen of the store.
func TestSQLitePluginPlatformTenantFilesAndRestart(t *testing.T) {
	ctx := context.Background()
	controlPath := filepath.Join(t.TempDir(), "control.db")
	tenantDir := controlPath + ".tenants"
	st := openSQLiteStore(t, controlPath)
	adapter := storeadapter.New(st)

	tenantA, tenantB := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenantA, "tenant-a"); err != nil {
		t.Fatalf("create tenant A: %v", err)
	}
	if err := st.CreateTenant(ctx, tenantB, "tenant-b"); err != nil {
		t.Fatalf("create tenant B: %v", err)
	}

	if err := adapter.PutState(ctx, tenantA, "keel.board", "cursor", "A"); err != nil {
		t.Fatalf("put A state: %v", err)
	}
	if err := adapter.PutState(ctx, tenantB, "keel.board", "cursor", "B"); err != nil {
		t.Fatalf("put B state: %v", err)
	}
	if _, err := adapter.PutConfig(ctx, tenantA, "keel.superagent", json.RawMessage(`{"channel":"a"}`)); err != nil {
		t.Fatalf("put A config: %v", err)
	}
	if _, err := adapter.PutConfig(ctx, tenantB, "keel.superagent", json.RawMessage(`{"channel":"b"}`)); err != nil {
		t.Fatalf("put B config: %v", err)
	}
	if _, err := adapter.PutConfig(ctx, tenantA, "keel.board", json.RawMessage(`{"bad"`)); err == nil {
		t.Fatal("malformed config JSON was accepted on SQLite")
	}
	for tenantID, state := range map[uuid.UUID]string{
		tenantA: pluginstore.DependencyReady,
		tenantB: pluginstore.DependencyStopped,
	} {
		if _, err := adapter.PutDependency(ctx, tenantID, pluginstore.Dependency{
			PluginID: "keel.superagent", Requires: []string{"keel.board"},
			State: state, Reason: "test",
		}); err != nil {
			t.Fatalf("put dependency for %s: %v", tenantID, err)
		}
	}

	for tenantID, want := range map[uuid.UUID]string{tenantA: "A", tenantB: "B"} {
		value, ok, err := adapter.GetState(ctx, tenantID, "keel.board", "cursor")
		if err != nil || !ok || value != want {
			t.Fatalf("tenant %s state = %q ok=%v err=%v, want %q", tenantID, value, ok, err, want)
		}
	}
	for tenantID, want := range map[uuid.UUID]string{tenantA: `{"channel":"a"}`, tenantB: `{"channel":"b"}`} {
		config, ok, err := adapter.GetConfig(ctx, tenantID, "keel.superagent")
		if err != nil || !ok || !sameJSON(config.Document, json.RawMessage(want)) {
			t.Fatalf("tenant %s config = %+v ok=%v err=%v, want %s", tenantID, config, ok, err, want)
		}
	}

	for tenantID := range map[uuid.UUID]bool{tenantA: true, tenantB: true} {
		path := filepath.Join(tenantDir, tenantID.String()+".db")
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("tenant file %s: %v", path, err)
		}
	}

	// Close the store before inspecting the files directly, so the check sees
	// exactly what a restart would.
	st.Close()

	control, err := sqliteadapter.Open(ctx, sqliteadapter.Config{
		Path: controlPath, Schema: sqliteadapter.ControlSchema,
	})
	if err != nil {
		t.Fatalf("open control file: %v", err)
	}
	var pluginTables int64
	if err := control.QueryRow(ctx,
		`SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name IN ('plugin_state', 'plugin_config', 'plugin_dependency')`).
		Scan(&pluginTables); err != nil {
		t.Fatalf("inspect control schema: %v", err)
	}
	if pluginTables != 0 {
		t.Fatalf("control database contains %d plugin platform tables, want 0", pluginTables)
	}
	control.Close()

	for tenantID, want := range map[uuid.UUID]string{tenantA: "A", tenantB: "B"} {
		path := filepath.Join(tenantDir, tenantID.String()+".db")
		db, err := sqliteadapter.Open(ctx, sqliteadapter.Config{Path: path})
		if err != nil {
			t.Fatalf("open tenant file %s: %v", path, err)
		}
		var (
			rows  int64
			value string
		)
		if err := db.QueryRow(ctx, `SELECT count(*) FROM plugin_state`).Scan(&rows); err != nil {
			t.Fatalf("%s plugin_state count: %v", path, err)
		}
		if rows != 1 {
			t.Fatalf("%s plugin_state rows = %d, want 1", path, rows)
		}
		if err := db.QueryRow(ctx, `SELECT value FROM plugin_state WHERE tenant_id = ?1`, tenantID.String()).Scan(&value); err != nil {
			t.Fatalf("%s plugin_state value: %v", path, err)
		}
		if value != want {
			t.Fatalf("%s plugin_state value = %q, want %q", path, value, want)
		}
		db.Close()
	}

	// Reopen the same control database: rows must still be there and the
	// dependency vocabulary preserved.
	reopened := openSQLiteStore(t, controlPath)
	reopenedAdapter := storeadapter.New(reopened)
	for tenantID, want := range map[uuid.UUID]string{tenantA: "A", tenantB: "B"} {
		value, ok, err := reopenedAdapter.GetState(ctx, tenantID, "keel.board", "cursor")
		if err != nil || !ok || value != want {
			t.Fatalf("after restart tenant %s state = %q ok=%v err=%v, want %q", tenantID, value, ok, err, want)
		}
		dependencies, err := reopenedAdapter.ListDependencies(ctx, tenantID)
		if err != nil || len(dependencies) != 1 {
			t.Fatalf("after restart tenant %s dependencies = %+v err=%v", tenantID, dependencies, err)
		}
		if dependencies[0].UpdatedAt.IsZero() {
			t.Fatalf("after restart tenant %s dependency updated_at is zero", tenantID)
		}
		config, ok, err := reopenedAdapter.GetConfig(ctx, tenantID, "keel.superagent")
		if err != nil || !ok {
			t.Fatalf("after restart tenant %s config = %+v ok=%v err=%v", tenantID, config, ok, err)
		}
		wantConfig := json.RawMessage(`{"channel":"a"}`)
		if tenantID == tenantB {
			wantConfig = json.RawMessage(`{"channel":"b"}`)
		}
		if !sameJSON(config.Document, wantConfig) {
			t.Fatalf("after restart tenant %s config = %s, want %s", tenantID, config.Document, wantConfig)
		}
	}
}

// TestSQLitePluginPlatformConcurrentWriters keeps the adapter honest under the
// writer serialization the tenant file applies: distinct keys all land, and a
// concurrent same-key race leaves one complete row.
func TestSQLitePluginPlatformConcurrentWriters(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteStore(t, filepath.Join(t.TempDir(), "control.db"))
	adapter := storeadapter.New(st)
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "concurrent"); err != nil {
		t.Fatalf("create tenant: %v", err)
	}

	const workers, perWorker = 8, 5
	errs := make(chan error, workers*(perWorker+2))
	var wg sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				if err := adapter.PutState(ctx, tenant, "keel.board", fmt.Sprintf("k-%d-%d", worker, i), "v"); err != nil {
					errs <- fmt.Errorf("put distinct state: %w", err)
					return
				}
			}
			if err := adapter.PutState(ctx, tenant, "keel.board", "shared", "last"); err != nil {
				errs <- fmt.Errorf("put shared state: %w", err)
			}
			if _, err := adapter.PutDependency(ctx, tenant, pluginstore.Dependency{
				PluginID: "keel.superagent", Requires: []string{"keel.board"},
				State: pluginstore.DependencyReady, Reason: "concurrent",
			}); err != nil {
				errs <- fmt.Errorf("put dependency: %w", err)
			}
		}(worker)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	entries, err := adapter.ListState(ctx, tenant, "keel.board")
	if err != nil {
		t.Fatalf("list state: %v", err)
	}
	if want := workers*perWorker + 1; len(entries) != want {
		t.Fatalf("state entries = %d, want %d", len(entries), want)
	}
	value, ok, err := adapter.GetState(ctx, tenant, "keel.board", "shared")
	if err != nil || !ok || value != "last" {
		t.Fatalf("shared state = %q ok=%v err=%v", value, ok, err)
	}
	dependencies, err := adapter.ListDependencies(ctx, tenant)
	if err != nil || len(dependencies) != 1 || dependencies[0].State != pluginstore.DependencyReady {
		t.Fatalf("dependencies = %+v err=%v", dependencies, err)
	}
}

// sameJSON reports whether two JSON documents mean the same value.
func sameJSON(left, right []byte) bool {
	var a, b any
	if json.Unmarshal(left, &a) != nil || json.Unmarshal(right, &b) != nil {
		return false
	}
	leftCanonical, _ := json.Marshal(a)
	rightCanonical, _ := json.Marshal(b)
	return string(leftCanonical) == string(rightCanonical)
}
