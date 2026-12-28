package wiring

// PostgreSQL is an external mount provider for non-core namespaces, never a
// kernel/core backend: placement wiring must refuse a non-SQLite core store
// with the typed ErrBackendUnsupported sentinel. With KEEL_TEST_DSN this
// asserts the refusal against a real PostgreSQL store; without it the test is
// skipped like the rest of the PG integration suite.

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/jixoai/keel/internal/store"
)

func TestNewRefusesPostgresBackend(t *testing.T) {
	dsn := os.Getenv("KEEL_TEST_DSN")
	if dsn == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{DSN: dsn})
	if err != nil {
		t.Fatalf("open PG store: %v", err)
	}
	t.Cleanup(st.Close)
	rt, err := New(Config{Store: st, Kernel: nopCommitter{}, WorkerID: "pg-gate"})
	if !errors.Is(err, store.ErrBackendUnsupported) {
		t.Fatalf("wiring over PostgreSQL = %v (runtime %+v), want ErrBackendUnsupported", err, rt)
	}
}

func errorsIsBackendUnsupported(err error) bool {
	return errors.Is(err, store.ErrBackendUnsupported)
}
