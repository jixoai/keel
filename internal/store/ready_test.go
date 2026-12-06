package store

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
)

func readyTestStore(t *testing.T) *Store {
	t.Helper()
	dsn := os.Getenv("KEEL_TEST_DSN")
	if dsn == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	st, err := Open(context.Background(), Config{DSN: dsn})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	// Readiness covers the kernel's additive columns, and cmd/runtime applies
	// the kernel migration at boot. Tests that check readiness directly must do
	// the same, so `go test ./internal/store` on a fresh database is not racy
	// against whichever package migrates first. (The handoff tables are applied
	// only by the readiness tests; see applyHandoffSchema.)
	applyKernelSchema(t, st)
	return st
}

func TestCheckReady(t *testing.T) {
	st := readyTestStore(t)
	applyHandoffSchema(t, st)
	if err := st.CheckReady(context.Background()); err != nil {
		t.Fatalf("ready: %v", err)
	}
}

// TestCheckReadyRequiresEveryKernelColumn moved to ready_probe_pgtest_test.go:
// it needs CREATE SCHEMA / ALTER TABLE rights, so it runs under -tags pgtest.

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
	// ClaimRun is a global queue shared with every other package's kernel
	// claims. Retry with a fresh session if a concurrent claim took our row;
	// the assertion needs our own run to come back with previous_status=running.
	for attempt := 0; attempt < 5; attempt++ {
		tenant, session := runTestSession(t, st)
		if err := st.EnqueueRun(ctx, tenant, session); err != nil {
			t.Fatal(err)
		}
		makeOldest := func() {
			t.Helper()
			if _, err := st.PoolForTest().Exec(ctx,
				`UPDATE runs SET updated_at = now() - interval '100 years'
				 WHERE tenant_id = $1 AND session_id = $2`, tenant, session); err != nil {
				t.Fatal(err)
			}
		}
		makeOldest()
		first, err := st.ClaimRun(ctx, 10*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		if first.TenantID != tenant || first.SessionID != session {
			continue // another package's claim won the race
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
