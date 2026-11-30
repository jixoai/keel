//go:build sqlite

package kernel

// Edge-wake tests for the SQLite kernel store. They pin PG pgTxn.Append's
// semantics over tenant files: a committed user.message and the "there is
// work" signal are one transaction, an executing run stays running, a queued
// run stays queued, an external session is never woken, and a duplicate submit
// wakes nothing.

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/store"
)

func sqliteRunCount(t *testing.T, f *sqliteLogFixture, scope Scope) int {
	t.Helper()
	var n int64
	if err := f.st.TenantRead(f.ctx, scope.TenantID, func(q store.TenantQuerier) error {
		return q.QueryRow(f.ctx,
			`SELECT count(*) FROM runs WHERE tenant_id = $1 AND session_id = $2`,
			scope.TenantID.String(), scope.SessionID.String()).Scan(&n)
	}); err != nil {
		t.Fatalf("count runs: %v", err)
	}
	return int(n)
}

func TestSQLiteEdgeCommitWakesTheRun(t *testing.T) {
	f := newSQLiteLogFixture(t)
	ctx := f.ctx
	scope := f.scope() // no run row yet
	k := New(f.log, Options{})

	// The commit alone queues the run: no store enqueue, no handler.
	first, err := k.Commit(ctx, CommitRequest{
		Scope: scope, Kind: KindUserMessage, RequestID: "wake-1",
		Payload: sqliteUserPayload(t, "hello"),
	})
	if err != nil || first.Seq != 1 {
		t.Fatalf("commit = %+v err=%v", first, err)
	}
	pin, err := k.RunPin(ctx, scope)
	if err != nil {
		t.Fatalf("run pin after the edge commit: %v", err)
	}
	if pin.Status != RunStatusPending || !pin.PendingInput {
		t.Fatalf("run after wake = %+v, want pending with pending_input", pin)
	}
	if n := sqliteRunCount(t, f, scope); n != 1 {
		t.Fatalf("run rows after wake = %d, want 1", n)
	}

	claim, err := k.ClaimScope(ctx, scope, "runtime-a", time.Minute)
	if err != nil {
		t.Fatalf("claim after the edge commit: %v", err)
	}
	if !claim.PendingInput {
		t.Fatalf("claim did not deliver the woken input: %+v", claim)
	}

	// A second input while the run is executing keeps it running; the finish
	// probe (read-through watermark) is what re-queues it.
	second, err := k.Commit(ctx, CommitRequest{
		Scope: scope, Kind: KindUserMessage, RequestID: "wake-2",
		Payload: sqliteUserPayload(t, "still here"),
	})
	if err != nil || second.Seq <= first.Seq {
		t.Fatalf("second commit = %+v err=%v", second, err)
	}
	pin, err = k.RunPin(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if pin.Status != RunStatusRunning || !pin.PendingInput {
		t.Fatalf("run after mid-flight input = %+v, want running with pending_input", pin)
	}

	// The owner finishes with the truthful read point: the second input forces a
	// re-queue instead of being stranded.
	if err := k.Finish(ctx, FinishRequest{
		Lease: claim, Cursor: second.Seq, ReadThrough: first.Seq,
	}); err != nil {
		t.Fatalf("finish: %v", err)
	}
	pin, err = k.RunPin(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if pin.Status != RunStatusPending || !pin.PendingInput {
		t.Fatalf("run after partial finish = %+v, want pending with the flag", pin)
	}
	if pin.ReadWatermark != first.Seq {
		t.Fatalf("watermark = %d, want %d", pin.ReadWatermark, first.Seq)
	}

	// A deduplicated replay wakes nothing new and appends nothing.
	replay, err := k.Commit(ctx, CommitRequest{
		Scope: scope, Kind: KindUserMessage, RequestID: "wake-1",
		Payload: sqliteUserPayload(t, "hello"),
	})
	if err != nil || !replay.Deduped || replay.Seq != first.Seq {
		t.Fatalf("replay = %+v err=%v", replay, err)
	}
	if n := sqliteRunCount(t, f, scope); n != 1 {
		t.Fatalf("replay created a second run row: %d", n)
	}
}

func TestSQLiteEdgeWakeNeverTouchesExternalSessions(t *testing.T) {
	f := newSQLiteLogFixture(t)
	ctx := f.ctx
	scope := f.scope()
	if err := f.st.TenantScoped(ctx, scope.TenantID, func(tx store.TenantTx) error {
		_, err := tx.Exec(ctx,
			`UPDATE sessions SET state_owner = 'external'
			 WHERE tenant_id = $1 AND session_id = $2`,
			scope.TenantID.String(), scope.SessionID.String())
		return err
	}); err != nil {
		t.Fatalf("mark external: %v", err)
	}
	k := New(f.log, Options{})

	// The internal edge seam still records the message for an external session;
	// the wake must not invent a native run row for it.
	if _, err := k.Commit(ctx, CommitRequest{
		Scope: scope, Kind: KindUserMessage, RequestID: "ext-input",
		Payload: sqliteUserPayload(t, "backend message"),
	}); err != nil {
		t.Fatalf("external edge commit: %v", err)
	}
	if n := sqliteRunCount(t, f, scope); n != 0 {
		t.Fatalf("external session got %d run rows, want 0", n)
	}
	if _, err := k.RunPin(ctx, scope); !errors.Is(err, ErrNoRunnable) {
		t.Fatalf("external run pin = %v, want ErrNoRunnable", err)
	}
	if _, err := k.ClaimScope(ctx, scope, "runtime-a", time.Minute); !errors.Is(err, ErrNoRunnable) {
		t.Fatalf("external claim = %v, want ErrNoRunnable", err)
	}
}

func TestSQLiteEdgeWakeKeepsAPlacementQueuedRunQueued(t *testing.T) {
	f := newSQLiteLogFixture(t)
	ctx := f.ctx
	scope := f.scope()
	if err := f.st.TenantScoped(ctx, scope.TenantID, func(tx store.TenantTx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO runs (tenant_id, session_id, status, queue_seq)
			 VALUES ($1, $2, 'queued', 1)`,
			scope.TenantID.String(), scope.SessionID.String())
		return err
	}); err != nil {
		t.Fatalf("seed queued run: %v", err)
	}
	k := New(f.log, Options{})

	if _, err := k.Commit(ctx, CommitRequest{
		Scope: scope, Kind: KindUserMessage, RequestID: "queued-wake",
		Payload: sqliteUserPayload(t, "wake a waiting run"),
	}); err != nil {
		t.Fatalf("commit: %v", err)
	}
	pin, err := k.RunPin(ctx, scope)
	if err != nil {
		t.Fatalf("run pin: %v", err)
	}
	if pin.Status != RunStatusQueued || !pin.PendingInput {
		t.Fatalf("queued run after wake = %+v, want queued with pending_input", pin)
	}
	// A queued run is not claimable: promotion, not the wake, opens the gate.
	if _, err := k.ClaimScope(ctx, scope, "runtime-a", time.Minute); !errors.Is(err, ErrNoRunnable) {
		t.Fatalf("claim of a woken queued run = %v, want ErrNoRunnable", err)
	}
}

// TestSQLiteEdgeWakeSharesTheAppendTransaction proves the wake is not a second
// commit: while the session transaction is open (and after a rollback) no run
// row is visible, so a crash between the append and a separate bookkeeping
// write cannot strand the input.
func TestSQLiteEdgeWakeSharesTheAppendTransaction(t *testing.T) {
	f := newSQLiteLogFixture(t)
	ctx := f.ctx
	scope := f.scope()

	txn, err := f.log.BeginSession(ctx, scope.TenantID, scope.SessionID)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := txn.Append(ctx, KindUserMessage, sqliteUserPayload(t, "uncommitted"), ""); err != nil {
		t.Fatalf("append: %v", err)
	}
	// The append and its wake are invisible under the open transaction.
	if n := sqliteRunCount(t, f, scope); n != 0 {
		t.Fatalf("uncommitted wake created %d run rows", n)
	}
	if err := txn.Rollback(ctx); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if n := sqliteRunCount(t, f, scope); n != 0 {
		t.Fatalf("rolled-back wake left %d run rows", n)
	}

	// The committed append materializes both facts.
	txn, err = f.log.BeginSession(ctx, scope.TenantID, scope.SessionID)
	if err != nil {
		t.Fatalf("begin again: %v", err)
	}
	if _, err := txn.Append(ctx, KindUserMessage, sqliteUserPayload(t, "committed"), ""); err != nil {
		t.Fatalf("append again: %v", err)
	}
	if err := txn.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if n := sqliteRunCount(t, f, scope); n != 1 {
		t.Fatalf("committed wake run rows = %d, want 1", n)
	}
}

// TestSQLiteEdgeWakeConcurrentCommitsOneRun pins the upsert under concurrency:
// every racing user.message gets its own seq, but the session keeps exactly one
// run row.
func TestSQLiteEdgeWakeConcurrentCommitsOneRun(t *testing.T) {
	f := newSQLiteLogFixture(t)
	ctx := f.ctx
	scope := f.scope()
	k := New(f.log, Options{})

	const writers = 8
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		seqs []int64
		errs []error
	)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			receipt, err := k.Commit(ctx, CommitRequest{
				Scope: scope, Kind: KindUserMessage, RequestID: fmt.Sprintf("wake-%d", i),
				Payload: sqliteUserPayload(t, fmt.Sprintf("w%d", i)),
			})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
				return
			}
			seqs = append(seqs, receipt.Seq)
		}(i)
	}
	wg.Wait()
	if len(errs) != 0 {
		t.Fatalf("concurrent commits: %v", errs)
	}
	if len(seqs) != writers {
		t.Fatalf("committed seqs = %d, want %d", len(seqs), writers)
	}
	seen := make(map[int64]bool, writers)
	for _, seq := range seqs {
		if seen[seq] {
			t.Fatalf("duplicate seq %d", seq)
		}
		seen[seq] = true
	}
	if n := sqliteRunCount(t, f, scope); n != 1 {
		t.Fatalf("concurrent wakes produced %d run rows, want 1", n)
	}
	pin, err := k.RunPin(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if pin.Status != RunStatusPending || !pin.PendingInput {
		t.Fatalf("run after concurrent wakes = %+v", pin)
	}
}
