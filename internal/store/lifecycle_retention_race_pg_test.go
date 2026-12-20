package store

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
)

// waitPGLockWaiters waits until at least want distinct backends are waiting on
// PostgreSQL locks. The test holds one row lock from its own transaction; the
// competing transactions each queue behind it.
func waitPGLockWaiters(t *testing.T, st *Store, want int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var n int
		if err := st.ControlDB().QueryRow(context.Background(),
			`SELECT count(DISTINCT pid) FROM pg_locks WHERE NOT granted`).Scan(&n); err != nil {
			t.Fatalf("probe pg_locks: %v", err)
		}
		if n >= want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %d blocked backends (have %d)", want, n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestPGRetentionDeleteRacesConcurrentRequeueRun is the P1-2 two-connection
// regression: retention must lock session -> Run before re-checking state and
// deleting, so a concurrent RequeueRun that revives a failed old Run wins and
// retention skips it instead of deleting the freshly pending Run (or its
// attempts) behind its back.
func TestPGRetentionDeleteRacesConcurrentRequeueRun(t *testing.T) {
	dsn := os.Getenv("KEEL_TEST_DSN")
	if dsn == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	ctx := context.Background()
	st, err := Open(ctx, Config{DSN: dsn})
	if err != nil {
		t.Fatalf("open PG store: %v", err)
	}
	t.Cleanup(st.Close)

	tenant := lcTenant(t, st)
	session, card := lcSessionWithCard(t, st, tenant)
	run, err := st.CreateRun(ctx, CreateRunRequest{
		TenantID: tenant, SessionID: session, TaskID: card.TaskID,
	})
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().UTC().Add(-100 * 24 * time.Hour)
	lcSetRun(t, st, tenant, run.Run.RunID, RunStatusFailed, 1, &old)
	attemptID := uuid.New()
	lcInsertAttempt(t, st, tenant, RunAttemptRecord{
		AttemptID: attemptID, RunID: run.Run.RunID, Owner: "w1", LeaseEpoch: 1,
		Status: AttemptStatusFailed, Outcome: "failed",
	})

	// Connection 1 holds the Run row lock. RequeueRun takes session -> Run in
	// order and queues on this lock; retention then queues behind RequeueRun.
	// Releasing the held lock lets RequeueRun commit first.
	lockTx, err := st.ControlDB().Begin(ctx)
	if err != nil {
		t.Fatalf("begin lock tx: %v", err)
	}
	defer lockTx.Rollback(ctx)
	var lockedID uuid.UUID
	if err := lockTx.QueryRow(ctx,
		`SELECT run_id FROM runs WHERE tenant_id = $1 AND run_id = $2 FOR UPDATE`,
		tenant, run.Run.RunID).Scan(&lockedID); err != nil {
		t.Fatalf("lock run row: %v", err)
	}

	requeueCh := make(chan struct {
		out RequeueOutcome
		err error
	}, 1)
	go func() {
		out, err := st.RequeueRun(ctx, tenant, session)
		requeueCh <- struct {
			out RequeueOutcome
			err error
		}{out, err}
	}()
	waitPGLockWaiters(t, st, 1)

	pruneCh := make(chan struct {
		res PruneRunHistoryResult
		err error
	}, 1)
	go func() {
		res, err := st.PruneRunHistory(ctx, tenant, PruneRunHistoryOptions{Retention: RunRetentionMinimum})
		pruneCh <- struct {
			res PruneRunHistoryResult
			err error
		}{res, err}
	}()
	waitPGLockWaiters(t, st, 2)

	if err := lockTx.Rollback(ctx); err != nil {
		t.Fatalf("release held run lock: %v", err)
	}

	requeued := <-requeueCh
	if requeued.err != nil {
		t.Fatalf("requeue: %v", requeued.err)
	}
	if requeued.out.Status != "requeued" {
		t.Fatalf("requeue outcome = %+v, want requeued", requeued.out)
	}
	pruned := <-pruneCh
	if pruned.err != nil {
		t.Fatalf("prune: %v", pruned.err)
	}
	if pruned.res.Runs != 0 {
		t.Fatalf("prune after requeue = %+v, want the revived Run kept", pruned.res)
	}

	kept, err := st.GetRunRecord(ctx, tenant, run.Run.RunID)
	if err != nil {
		t.Fatalf("revived run was deleted by retention: %v", err)
	}
	if kept.Status != RunStatusPending {
		t.Fatalf("revived run status = %q, want pending", kept.Status)
	}
	if n := lcScalarInt(t, st, tenant, func(e *lcEngine) (string, []any) {
		return `SELECT count(*) FROM run_attempts WHERE tenant_id = ` + e.d.p(1) + ` AND run_id = ` + e.d.p(2),
			[]any{e.d.uuidArg(tenant), e.d.uuidArg(run.Run.RunID)}
	}); n != 1 {
		t.Fatalf("run_attempts after race = %d, want 1 (not partially deleted)", n)
	}
}
