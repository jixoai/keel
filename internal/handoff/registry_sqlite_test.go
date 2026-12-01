//go:build sqlite

package handoff

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

// openSQLiteRegistry opens a control database through the SQLite store and
// builds the registry from Store.ControlDB(). The PostgreSQL pool must stay
// nil, which is the whole point of the control-handle port.
func openSQLiteRegistry(t *testing.T, path string) (*store.Store, Registry) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{Backend: store.BackendSQLite, DSN: "sqlite:" + path})
	if err != nil {
		t.Fatalf("open SQLite store: %v", err)
	}
	if st.PoolForTest() != nil {
		st.Close()
		t.Fatal("SQLite store exposed a PostgreSQL pool")
	}
	if st.ControlDB() == nil {
		st.Close()
		t.Fatal("SQLite store exposed no control database")
	}
	if st.Backend() != store.BackendSQLite {
		st.Close()
		t.Fatalf("store backend = %q, want sqlite", st.Backend())
	}
	reg, err := NewRegistry(ctx, st.ControlDB(), Dialect(st.Backend()), true)
	if err != nil {
		st.Close()
		t.Fatalf("open SQLite handoff registry: %v", err)
	}
	return st, reg
}

func TestSQLiteRegistryConformance(t *testing.T) {
	runRegistryConformance(t, func(t *testing.T) Registry {
		st, reg := openSQLiteRegistry(t, filepath.Join(t.TempDir(), "control.db"))
		t.Cleanup(st.Close)
		return reg
	})
}

// TestSQLiteRegistryRestartDurability proves the audit survives a process
// restart, is stored as INTEGER Unix microseconds, and never opens a tenant
// file: runtime_instances/handoffs are control-level tables.
func TestSQLiteRegistryRestartDurability(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "control.db")
	base := time.Date(2101, 3, 1, 0, 0, 0, 0, time.UTC)
	runtimeID := "conformance-rt-" + uuid.NewString()
	handoffID := "conformance-ho-" + uuid.NewString()
	tenant, session := uuid.New(), uuid.New()

	st, reg := openSQLiteRegistry(t, path)
	if err := reg.SaveRuntime(ctx, RuntimeRecord{
		RuntimeID: runtimeID,
		LoadoutID: "keel-default",
		Revision:  2,
		Status:    RuntimeReady,
		Mode:      ModeHandoff,
		Deadline:  base.Add(time.Minute),
		InFlight:  1,
		StartedAt: base,
		ReadyAt:   base.Add(time.Second),
	}); err != nil {
		st.Close()
		t.Fatalf("save runtime: %v", err)
	}
	if err := reg.SaveHandoff(ctx, HandoffRecord{
		ID: handoffID, TenantID: tenant, SessionID: session, Mode: ModeHandoff,
		FromRuntime: "conformance-a", ToRuntime: "conformance-b",
		FromEpoch: 1, ToEpoch: 2, Status: HandoffStarted, StartedAt: base,
	}); err != nil {
		st.Close()
		t.Fatalf("save handoff: %v", err)
	}
	// The tenant directory exists (boot creates it) but the handoff audit must
	// not have opened or created a tenant file.
	entries, err := os.ReadDir(path + ".tenants")
	if err != nil {
		st.Close()
		t.Fatalf("read tenant directory: %v", err)
	}
	if len(entries) != 0 {
		st.Close()
		t.Fatalf("handoff audit created %d tenant file(s); it must use only the control database", len(entries))
	}
	st.Close()

	st, reg = openSQLiteRegistry(t, path)
	defer st.Close()
	got, err := reg.Runtime(ctx, runtimeID)
	if err != nil {
		t.Fatalf("read runtime after restart: %v", err)
	}
	if got.LoadoutID != "keel-default" || got.Revision != 2 || got.InFlight != 1 ||
		!got.StartedAt.Equal(base) || !got.ReadyAt.Equal(base.Add(time.Second)) ||
		!got.Deadline.Equal(base.Add(time.Minute)) {
		t.Fatalf("runtime after restart = %+v", got)
	}
	ho, err := reg.Handoff(ctx, handoffID)
	if err != nil {
		t.Fatalf("read handoff after restart: %v", err)
	}
	if ho.TenantID != tenant || ho.SessionID != session || ho.FromEpoch != 1 ||
		ho.ToEpoch != 2 || !ho.StartedAt.Equal(base) {
		t.Fatalf("handoff after restart = %+v", ho)
	}

	// The column is INTEGER Unix microseconds, not a driver time string.
	var raw int64
	if err := st.ControlDB().QueryRow(ctx,
		`SELECT started_at FROM handoffs WHERE handoff_id = $1`, handoffID).Scan(&raw); err != nil {
		t.Fatalf("read raw started_at: %v", err)
	}
	if raw != base.UnixMicro() {
		t.Fatalf("started_at = %d, want %d micros", raw, base.UnixMicro())
	}
}

// TestSQLiteRegistryUpsertPreservesLifecycle is the PostgreSQL upsert rule on
// SQLite: a later save must not erase an already-recorded ready/drain/stop
// mark, while a new non-zero mark wins.
func TestSQLiteRegistryUpsertPreservesLifecycle(t *testing.T) {
	ctx := context.Background()
	st, reg := openSQLiteRegistry(t, filepath.Join(t.TempDir(), "control.db"))
	defer st.Close()
	base := time.Date(2101, 3, 2, 0, 0, 0, 0, time.UTC)
	id := "conformance-rt-" + uuid.NewString()
	if err := reg.SaveRuntime(ctx, RuntimeRecord{
		RuntimeID: id, Status: RuntimeReady, StartedAt: base, ReadyAt: base.Add(time.Second),
	}); err != nil {
		t.Fatalf("save runtime: %v", err)
	}
	if err := reg.SaveRuntime(ctx, RuntimeRecord{
		RuntimeID: id, Status: RuntimeDraining, StartedAt: base, DrainAt: base.Add(2 * time.Second),
	}); err != nil {
		t.Fatalf("drain runtime: %v", err)
	}
	got, err := reg.Runtime(ctx, id)
	if err != nil {
		t.Fatalf("read runtime: %v", err)
	}
	if !got.ReadyAt.Equal(base.Add(time.Second)) {
		t.Fatalf("ready_at = %s after a zero save, want the first value", got.ReadyAt)
	}
	if !got.DrainAt.Equal(base.Add(2 * time.Second)) {
		t.Fatalf("drain_started_at = %s, want the drained value", got.DrainAt)
	}
}
