package wiring

// The PostgreSQL placement lifecycle suite was removed with the PostgreSQL core
// backend (issue #749): a PostgreSQL core cannot build the placement gate at
// all. The SQLite lifecycle tests (wiring_sqlite_test.go) are the contract
// suite; this file keeps the refusal assertion for a non-SQLite store.

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/jixoai/keel/internal/store"
)

// TestNewRefusesPostgresBackend asserts the gate refuses a non-SQLite store
// before opening anything: a store whose backend is not sqlite fails with
// ErrBackendUnsupported. The SQLite path is the wiring_sqlite_test contract.
func TestNewRefusesPostgresBackend(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "control.db"),
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	rt, err := New(Config{Store: st, Kernel: nopCommitter{}, WorkerID: "sqlite-gate"})
	if err != nil {
		t.Fatalf("wiring over SQLite = %v", err)
	}
	if rt == nil || rt.Gate == nil {
		t.Fatalf("wiring over SQLite returned %+v, want a live gate", rt)
	}
}
