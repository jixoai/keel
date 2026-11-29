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

// TestAcquireRefusesNonPostgresBackend pins the escape hatch's typed refusal:
// a store without a pgx pool returns ErrUnsupported instead of panicking in a
// nil dereference.
func TestAcquireRefusesNonPostgresBackend(t *testing.T) {
	st := &Store{}
	if pool := st.Pool(); pool != nil {
		t.Fatalf("zero Store Pool() = %v, want nil", pool)
	}
	if _, err := st.Acquire(context.Background()); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Acquire error = %v, want ErrUnsupported", err)
	}
}
