package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// noLeaseDB declares no capabilities. Its embedded nil storage.DB is never
// called: a capability refusal must happen before any query.
type noLeaseDB struct{ storage.DB }

func (noLeaseDB) Capabilities() storage.Capabilities { return storage.Capabilities{} }

// TestMCPOAuthRefreshLockRefusesNonLeaseBackend pins the operation-boundary
// capability gate: an adapter without cross-process leases must be refused with
// ErrUnsupported before the callback runs, not silently run unlocked.
func TestMCPOAuthRefreshLockRefusesNonLeaseBackend(t *testing.T) {
	st := &Store{lockPool: noLeaseDB{}}
	err := st.WithMCPOAuthRefreshLock(context.Background(), uuid.New(), "server", time.Second, func(context.Context) error {
		t.Fatal("callback ran without the lease capability")
		return nil
	})
	if !errors.Is(err, ErrUnsupported) {
		t.Fatalf("error = %v, want ErrUnsupported", err)
	}
	if !strings.Contains(err.Error(), "cross_process_leases") {
		t.Fatalf("error %q does not name the missing capability", err)
	}
}

// TestPoolSeamsRefuseNonPostgresBackend pins the typed refusal of the remaining
// PostgreSQL-only seams: a store without a pgx pool reports no stats and the
// LISTEN loop fails with ErrUnsupported instead of panicking in a nil
// dereference.
func TestPoolSeamsRefuseNonPostgresBackend(t *testing.T) {
	st := &Store{}
	if pool := st.PoolForTest(); pool != nil {
		t.Fatalf("zero Store PoolForTest() = %v, want nil", pool)
	}
	if stats := st.PoolStats(); stats != nil {
		t.Fatalf("zero Store PoolStats() = %v, want nil", stats)
	}
	if err := st.ListenNotifications(context.Background(), "keel_events", func(string) {}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("ListenNotifications error = %v, want ErrUnsupported", err)
	}
}
