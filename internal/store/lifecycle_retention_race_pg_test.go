package store

import (
	"context"
	"errors"
	"os"
	"strings"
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

// waitPGEpochShareWaiter waits until a backend is blocked on the shared tenant
// stop epoch lock, proving retention reached the epoch before any session/Run
// lock. The holder mimics BeginStop's exclusive epoch row lock.
func waitPGEpochShareWaiter(t *testing.T, st *Store) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var n int
		if err := st.ControlDB().QueryRow(context.Background(),
			`SELECT count(*) FROM pg_stat_activity
			  WHERE datname = current_database()
			    AND state = 'active' AND wait_event_type = 'Lock'
			    AND query LIKE '%FROM tenant_stop_epochs%'
			    AND pid <> pg_backend_pid()`).Scan(&n); err != nil {
			t.Fatalf("probe blocked epoch waiter: %v", err)
		}
		if n > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for retention to block on shared tenant stop epoch")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestPGRetentionTakesSharedStopEpochBeforeSessionLocks pins P2-1: retention
// takes the shared tenant stop epoch before any session/Run lock, so it can
// never hold a session while waiting for an epoch held by BeginStop (which
// takes the exclusive epoch then locks sessions ascending). A concurrent
// exclusive epoch holder makes retention wait before it touches the session.
func TestPGRetentionTakesSharedStopEpochBeforeSessionLocks(t *testing.T) {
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
	if err := st.EnsureTenantStopEpoch(ctx, tenant); err != nil {
		t.Fatalf("ensure tenant stop epoch: %v", err)
	}
	session, card := lcSessionWithCard(t, st, tenant)
	run, err := st.CreateRun(ctx, CreateRunRequest{
		TenantID: tenant, SessionID: session, TaskID: card.TaskID,
	})
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().UTC().Add(-100 * 24 * time.Hour)
	lcSetRun(t, st, tenant, run.Run.RunID, RunStatusDone, 1, &old)

	// Connection 1 takes the exclusive epoch row lock exactly as BeginStop's
	// incrementEpochExclusive does.
	holder, err := st.ControlDB().Begin(ctx)
	if err != nil {
		t.Fatalf("begin epoch holder: %v", err)
	}
	defer holder.Rollback(ctx)
	var epoch int64
	if err := holder.QueryRow(ctx,
		`SELECT epoch FROM tenant_stop_epochs WHERE tenant_id = $1 FOR UPDATE`, tenant).Scan(&epoch); err != nil {
		t.Fatalf("lock tenant stop epoch exclusively: %v", err)
	}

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
	waitPGEpochShareWaiter(t, st)

	// With retention blocked on the epoch it must not already hold the candidate
	// session lock: a third connection can take it NOWAIT immediately.
	probe, err := st.ControlDB().Begin(ctx)
	if err != nil {
		t.Fatalf("begin session probe: %v", err)
	}
	var probed uuid.UUID
	if err := probe.QueryRow(ctx,
		`SELECT session_id FROM sessions WHERE tenant_id = $1 AND session_id = $2 FOR UPDATE NOWAIT`,
		tenant, session).Scan(&probed); err != nil {
		_ = probe.Rollback(ctx)
		t.Fatalf("retention held a session lock while waiting on the stop epoch: %v", err)
	}
	if err := probe.Rollback(ctx); err != nil {
		t.Fatalf("rollback session probe: %v", err)
	}
	select {
	case early := <-pruneCh:
		t.Fatalf("retention completed while epoch was exclusively held: %+v err=%v", early.res, early.err)
	default:
	}

	if err := holder.Rollback(ctx); err != nil {
		t.Fatalf("release epoch lock: %v", err)
	}
	done := <-pruneCh
	if done.err != nil {
		t.Fatalf("retention after epoch release: %v", done.err)
	}
	if done.res.Runs != 1 {
		t.Fatalf("retention result = %+v, want 1 pruned run", done.res)
	}
	if _, err := st.GetRunRecord(ctx, tenant, run.Run.RunID); err == nil {
		t.Fatal("old terminal run survived retention after epoch release")
	}
}

// waitPGBlockedQuery waits until one backend is actively blocked on a lock and
// its current statement matches fragment. The store tests are sequential, so
// the fragment identifies the operation under test.
func waitPGBlockedQuery(t *testing.T, st *Store, fragment string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var n int
		if err := st.ControlDB().QueryRow(context.Background(),
			`SELECT count(*) FROM pg_stat_activity
			  WHERE datname = current_database()
			    AND state = 'active' AND wait_event_type = 'Lock'
			    AND query LIKE '%' || $1 || '%'
			    AND pid <> pg_backend_pid()`, fragment).Scan(&n); err != nil {
			t.Fatalf("probe blocked query %q: %v", fragment, err)
		}
		if n > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for a backend blocked on %q", fragment)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestPGBeginStopTakesEpochBeforeStopBatchFK pins P2-1: BeginStop must take the
// exclusive stop epoch before inserting stop_batches (whose scope columns take
// FK KEY SHARE locks). The gate transaction holds FOR NO KEY UPDATE on the
// session, which is compatible with the FK KEY SHARE but blocks retention's
// later FOR UPDATE. The old insert-before-epoch order puts BeginStop's FK lock
// under retention's session wait while BeginStop waits for retention's shared
// epoch: a deadlock. The new order waits on the epoch before any FK lock.
func TestPGBeginStopTakesEpochBeforeStopBatchFK(t *testing.T) {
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
	if err := st.EnsureTenantStopEpoch(ctx, tenant); err != nil {
		t.Fatalf("ensure tenant stop epoch: %v", err)
	}
	session, card := lcSessionWithCard(t, st, tenant)
	run, err := st.CreateRun(ctx, CreateRunRequest{
		TenantID: tenant, SessionID: session, TaskID: card.TaskID,
	})
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().UTC().Add(-100 * 24 * time.Hour)
	lcSetRun(t, st, tenant, run.Run.RunID, RunStatusDone, 1, &old)

	gate, err := st.ControlDB().Begin(ctx)
	if err != nil {
		t.Fatalf("begin session gate: %v", err)
	}
	defer gate.Rollback(ctx)
	var gated uuid.UUID
	if err := gate.QueryRow(ctx,
		`SELECT session_id FROM sessions WHERE tenant_id = $1 AND session_id = $2 FOR NO KEY UPDATE`,
		tenant, session).Scan(&gated); err != nil {
		t.Fatalf("take session key-share-compatible gate: %v", err)
	}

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
	// Retention has acquired the shared epoch and is blocked on the normal
	// session FOR UPDATE behind the gate.
	waitPGBlockedQuery(t, st, "FROM sessions")

	stopCh := make(chan struct {
		res StopResult
		err error
	}, 1)
	go func() {
		res, err := st.BeginStop(ctx, BeginStopRequest{
			TenantID: tenant, RequestID: "epoch-before-stop-batch-fk",
			Scope: StopScope{Kind: StopScopeSession, SessionID: &session},
		})
		stopCh <- struct {
			res StopResult
			err error
		}{res, err}
	}()
	// The new order blocks here before the stop_batches insert; the old order
	// already holds the scope_session FK KEY SHARE and blocks on the same epoch.
	waitPGBlockedQuery(t, st, "FROM tenant_stop_epochs")

	if err := gate.Rollback(ctx); err != nil {
		t.Fatalf("release session gate: %v", err)
	}

	var pruned struct {
		res PruneRunHistoryResult
		err error
	}
	select {
	case pruned = <-pruneCh:
	case <-time.After(10 * time.Second):
		t.Fatal("retention did not finish after the gate released")
	}
	if pruned.err != nil {
		t.Fatalf("retention under concurrent BeginStop: %v", pruned.err)
	}
	var stopped struct {
		res StopResult
		err error
	}
	select {
	case stopped = <-stopCh:
	case <-time.After(10 * time.Second):
		t.Fatal("BeginStop did not finish after the gate released")
	}
	if stopped.err != nil {
		t.Fatalf("BeginStop under retention: %v", stopped.err)
	}
	if len(stopped.res.Targets) != 0 {
		t.Fatalf("BeginStop targets after retention pruned the old Run = %+v, want none", stopped.res.Targets)
	}
	if _, found, err := st.GetStopBatch(ctx, tenant, "epoch-before-stop-batch-fk"); err != nil || !found {
		t.Fatalf("BeginStop batch found=%v err=%v, want durable replay row", found, err)
	}
}

// TestPGBeginStopRunScopeValidatesUnderEpoch pins P2-2: a run-scoped BeginStop
// racing retention deletion of its old terminal Run must validate the scope
// under the exclusive stop epoch, so it returns typed ErrStopScopeNotFound
// instead of failing on a stop_batches scope_run_id FK (SQLSTATE 23503) after
// retention commits the delete.
func TestPGBeginStopRunScopeValidatesUnderEpoch(t *testing.T) {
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
	if err := st.EnsureTenantStopEpoch(ctx, tenant); err != nil {
		t.Fatalf("ensure tenant stop epoch: %v", err)
	}
	session, card := lcSessionWithCard(t, st, tenant)
	run, err := st.CreateRun(ctx, CreateRunRequest{
		TenantID: tenant, SessionID: session, TaskID: card.TaskID,
	})
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().UTC().Add(-100 * 24 * time.Hour)
	lcSetRun(t, st, tenant, run.Run.RunID, RunStatusDone, 1, &old)

	// Session gate blocks retention's FOR UPDATE after it holds the shared
	// epoch; BeginStop blocks on the exclusive epoch before touching any FK.
	gate, err := st.ControlDB().Begin(ctx)
	if err != nil {
		t.Fatalf("begin session gate: %v", err)
	}
	defer gate.Rollback(ctx)
	var gated uuid.UUID
	if err := gate.QueryRow(ctx,
		`SELECT session_id FROM sessions WHERE tenant_id = $1 AND session_id = $2 FOR NO KEY UPDATE`,
		tenant, session).Scan(&gated); err != nil {
		t.Fatalf("take session key-share-compatible gate: %v", err)
	}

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
	waitPGBlockedQuery(t, st, "FROM sessions")

	stopCh := make(chan struct {
		res StopResult
		err error
	}, 1)
	go func() {
		res, err := st.BeginStop(ctx, BeginStopRequest{
			TenantID: tenant, RequestID: "run-scope-race-retention",
			Scope: StopScope{Kind: StopScopeRun, RunID: &run.Run.RunID},
		})
		stopCh <- struct {
			res StopResult
			err error
		}{res, err}
	}()
	waitPGBlockedQuery(t, st, "FROM tenant_stop_epochs")

	if err := gate.Rollback(ctx); err != nil {
		t.Fatalf("release session gate: %v", err)
	}

	var pruned struct {
		res PruneRunHistoryResult
		err error
	}
	select {
	case pruned = <-pruneCh:
	case <-time.After(10 * time.Second):
		t.Fatal("retention did not finish after the gate released")
	}
	if pruned.err != nil {
		t.Fatalf("retention under concurrent run-scoped BeginStop: %v", pruned.err)
	}
	if pruned.res.Runs != 1 {
		t.Fatalf("retention result = %+v, want the old scope Run pruned", pruned.res)
	}
	if _, err := st.GetRunRecord(ctx, tenant, run.Run.RunID); err == nil {
		t.Fatal("old scope Run survived retention")
	}

	var stopped struct {
		res StopResult
		err error
	}
	select {
	case stopped = <-stopCh:
	case <-time.After(10 * time.Second):
		t.Fatal("BeginStop did not finish after retention released the epoch")
	}
	if !errors.Is(stopped.err, ErrStopScopeNotFound) {
		t.Fatalf("run-scoped BeginStop after retention deleted scope = %v, want ErrStopScopeNotFound (no FK 23503)", stopped.err)
	}
	if stopped.err != nil && (strings.Contains(stopped.err.Error(), "insert stop batch") ||
		strings.Contains(stopped.err.Error(), "23503")) {
		t.Fatalf("run-scoped BeginStop surfaced an internal FK error: %v", stopped.err)
	}
	if stopped.res.StopID != uuid.Nil {
		t.Fatalf("failed BeginStop returned stop result %+v, want zero", stopped.res)
	}
	if _, found, err := st.GetStopBatch(ctx, tenant, "run-scope-race-retention"); err != nil || found {
		t.Fatalf("failed run-scoped BeginStop batch found=%v err=%v, want absent", found, err)
	}
	if epoch, err := st.GetTenantStopEpoch(ctx, tenant); err != nil || epoch != 0 {
		t.Fatalf("failed run-scoped BeginStop epoch = %d err=%v, want unchanged 0", epoch, err)
	}
}
