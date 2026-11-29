//go:build sqlite

package main

// The serve/admin graphs are still PostgreSQL-only. A SQLite DSN must fail
// typed at startup instead of reaching the pgx-only components with a nil pool.

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/handoff"
	"github.com/jixoai/keel/internal/store"
)

func TestServeRejectsSQLiteDSN(t *testing.T) {
	path := filepath.Join(t.TempDir(), "control.db")
	err := runServe(context.Background(), serveOptions{
		DSN:      "sqlite:" + path,
		Addr:     "127.0.0.1:0",
		AuthMode: authModeOff,
		Insecure: true,
	})
	if !errors.Is(err, store.ErrBackendUnsupported) {
		t.Fatalf("runServe(SQLite) = %v, want ErrBackendUnsupported", err)
	}
}

func TestAdminRejectsSQLiteDSN(t *testing.T) {
	path := filepath.Join(t.TempDir(), "control.db")
	t.Setenv("KEEL_DSN", "sqlite:"+path)
	_, err := adminStore(context.Background(), io.Discard)
	if !errors.Is(err, store.ErrBackendUnsupported) {
		t.Fatalf("adminStore(SQLite) = %v, want ErrBackendUnsupported", err)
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
	if st.Pool() != nil {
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
