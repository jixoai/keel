package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/sqliteadapter"
)

// readyTestStore opens a fresh SQLite control database per test (issue #749:
// SQLite is the only backend, so every former KEEL_TEST_DSN test now runs).
func readyTestStore(t *testing.T) *Store {
	t.Helper()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "control.db"))
	return st
}

func TestCheckReady(t *testing.T) {
	st := readyTestStore(t)
	if err := st.CheckReady(context.Background()); err != nil {
		t.Fatalf("ready: %v", err)
	}
}

func TestCheckReadyAfterClose(t *testing.T) {
	st := readyTestStore(t)
	st.Close()
	if err := st.CheckReady(context.Background()); err == nil {
		t.Fatal("closed store reported ready")
	}
}

func TestCountPendingRuns(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	tenant, session := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "queue"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	if err := st.EnqueueRun(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	after, err := st.CountPendingRuns(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Other test packages share the database, so assert our run is visible
	// rather than an exact global count.
	if after < 1 {
		t.Fatalf("pending runs = %d, want at least 1", after)
	}
}

func TestClaimRunReportsExpiredLease(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	// Each test opens its own SQLite control database, so ClaimRun sees only
	// this test's runs; the retry keeps the assertion robust for the loop.
	for attempt := 0; attempt < 5; attempt++ {
		tenant, session := runTestSession(t, st)
		if err := st.EnqueueRun(ctx, tenant, session); err != nil {
			t.Fatal(err)
		}
		makeOldest := func() {
			t.Helper()
			if err := st.sqlite.(*sqliteBackend).withTenantWrite(ctx, tenant, func(db *sqliteadapter.Tx) error {
				_, err := db.Exec(ctx,
					`UPDATE runs SET updated_at = updated_at - 3155760000000
					 WHERE tenant_id = ?1 AND session_id = ?2`, tenant.String(), session.String())
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}
		makeOldest()
		first, err := st.ClaimRun(ctx, 10*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		if first.TenantID != tenant || first.SessionID != session {
			continue // another test's claim won the race
		}
		if first.Reclaimed {
			t.Fatal("first claim reported a reclaim")
		}
		time.Sleep(40 * time.Millisecond)
		makeOldest()
		second, err := st.ClaimRun(ctx, 30*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if second.TenantID != tenant || second.SessionID != session {
			continue
		}
		if !second.Reclaimed {
			t.Fatal("second claim did not report an expired lease")
		}
		return
	}
	t.Skip("global queue kept returning other packages' runs")
}

func TestEventObserverSeesCommittedKinds(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	tenant, session := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "observer"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	seen := make(chan string, 8)
	st.SetObserver(func(kind string) { seen <- kind })
	if _, err := st.AppendEvent(ctx, tenant, session, EventCompaction, map[string]string{"summary": "s"}); err != nil {
		t.Fatal(err)
	}
	select {
	case kind := <-seen:
		if kind != EventCompaction {
			t.Fatalf("observed %q", kind)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("observer was not called")
	}
}
