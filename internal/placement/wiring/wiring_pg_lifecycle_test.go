package wiring

// The PostgreSQL placement lifecycle suite is replaced by the SQLite-only
// invariant: a PostgreSQL core cannot build the placement gate at all. The
// SQLite lifecycle tests (wiring_sqlite_test.go) remain the contract suite.

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/placement"
	"github.com/jixoai/keel/internal/store"
)

func openPGWiringTestStore(t *testing.T) *store.Store {
	t.Helper()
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
	return st
}

func TestPGWiringBoundedGroupClaimPersistsEstimator(t *testing.T) {
	ctx := context.Background()
	st := openPGWiringTestStore(t)
	log, err := kernel.NewPGTestOnly(ctx, st.ControlDB(), kernel.WithPlacementAdmission(
		func(context.Context, uuid.UUID) (int, error) { return 0, nil }))
	if err != nil {
		t.Fatalf("new PG kernel log: %v", err)
	}
	kern := kernel.New(log, kernel.Options{})
	if _, err := New(Config{
		Store:                    st,
		Kernel:                   kern,
		WorkerID:                 "pg-mem",
		DefaultMaxConcurrentRuns: 1,
		DefaultMemoryLimitBytes:  100,
		MemoryEstimator:          StaticMemoryEstimator(40),
	}); !errorsIsBackendUnsupported(err) {
		t.Fatalf("wiring over PostgreSQL = %v, want ErrBackendUnsupported", err)
	}
}

func TestPGWiringPlacementLeaseRefreshAdoptionAndNonOwnerFilter(t *testing.T) {
	ctx := context.Background()
	st := openPGWiringTestStore(t)
	log, err := kernel.NewPGTestOnly(ctx, st.ControlDB(), kernel.WithPlacementAdmission(
		func(context.Context, uuid.UUID) (int, error) { return 0, nil }))
	if err != nil {
		t.Fatalf("new PG kernel log: %v", err)
	}
	_ = placement.Pack
	if _, err := New(Config{
		Store:    st,
		Kernel:   kernel.New(log, kernel.Options{}),
		WorkerID: "w-owner",
		LeaseTTL: 60_000_000_000,
	}); !errorsIsBackendUnsupported(err) {
		t.Fatalf("wiring over PostgreSQL = %v, want ErrBackendUnsupported", err)
	}
}
