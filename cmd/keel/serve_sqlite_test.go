//go:build sqlite

package main

// The serve graph assembles the SQLite core profile (see
// serve_lite_e2e_test.go). The operator commands open SQLite through the
// layered config (--project, or the global config when --project is absent).

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/handoff"
	"github.com/jixoai/keel/internal/store"
)

func TestAdminWithoutProjectRejectsLegacyDSN(t *testing.T) {
	t.Setenv("KEEL_HOME", t.TempDir())
	t.Setenv("KEEL_DSN", "sqlite:"+filepath.Join(t.TempDir(), "control.db"))
	_, err := parseAdminTarget("", "")
	if err == nil || !strings.Contains(err.Error(), "no --project and global config") {
		t.Fatalf("parseAdminTarget without a config = %v, want a readable config error", err)
	}
}

// TestServeHandoffRegistryUsesControlDBOnSQLite pins the handoff wiring: the
// registry is built from the control database, not from Pool(). SQLite has no
// pgx pool, so this path must work with Pool() nil rather than panic.
func TestServeHandoffRegistryUsesControlDBOnSQLite(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "control.db"),
	})
	if err != nil {
		t.Fatalf("open SQLite store: %v", err)
	}
	defer st.Close()
	if st.PoolForTest() != nil {
		t.Fatal("SQLite store exposed a PostgreSQL pool")
	}
	reg, err := openHandoffRegistry(ctx, st)
	if err != nil {
		t.Fatalf("open handoff registry over SQLite control DB: %v", err)
	}
	id := "serve-wiring-" + uuid.NewString()
	if err := reg.SaveRuntime(ctx, handoff.RuntimeRecord{
		RuntimeID: id,
		Status:    handoff.RuntimeReady,
		StartedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("save runtime through serve wiring: %v", err)
	}
	got, err := reg.Runtime(ctx, id)
	if err != nil {
		t.Fatalf("read runtime through serve wiring: %v", err)
	}
	if got.RuntimeID != id || got.Status != handoff.RuntimeReady {
		t.Fatalf("runtime = %+v, want id %s and status ready", got, id)
	}
}
