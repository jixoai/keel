package kernel

// Edge-wake tests for the SQLite kernel store. They pin PG pgTxn.Append's
// semantics over tenant files: a committed user.message and the "there is
// work" signal are one transaction, an executing run stays running, a queued
// run stays queued, an external session is never woken, and a duplicate submit
// wakes nothing.

import (
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/store/storage"
)

func sqliteRunCount(t *testing.T, f *sqliteLogFixture, scope Scope) int {
	t.Helper()
	var n int64
	if err := f.st.TenantRead(f.ctx, scope.TenantID, func(q store.TenantQuerier) error {
		return q.QueryRow(f.ctx,
			`SELECT count(*) FROM runs WHERE tenant_id = ?1 AND session_id = ?2`,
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
	// A pending finish caused by unread input is a continuation of the same
	// task, so the retry origin stays automatic. A new user.task wake clears it.
	var (
		generation int64
		automatic  bool
		assigned   bool
		wakeGen    int64
	)
	read := func() {
		t.Helper()
		if err := f.st.TenantRead(ctx, scope.TenantID, func(q store.TenantQuerier) error {
			return q.QueryRow(ctx,
				`SELECT run_generation, attempt_automatic, run_generation_assigned,
				        run_wake_generation
				   FROM runs WHERE tenant_id = ?1 AND session_id = ?2`,
				scope.TenantID.String(), scope.SessionID.String()).
				Scan(&generation, &automatic, &assigned, &wakeGen)
		}); err != nil {
			t.Fatal(err)
		}
	}
	read()
	if generation != 2 || wakeGen != 2 || !automatic || !assigned {
		t.Fatalf("after partial finish generation=%d wake=%d auto=%v assigned=%v, want 2/2/true/true",
			generation, wakeGen, automatic, assigned)
	}
	if err := f.st.EnqueueRun(ctx, scope.TenantID, scope.SessionID); err != nil {
		t.Fatal(err)
	}
	read()
	if generation != 2 || wakeGen != 2 || !automatic {
		t.Fatalf("EnqueueRun after partial finish changed identity: generation=%d wake=%d auto=%v",
			generation, wakeGen, automatic)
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
			 WHERE tenant_id = ?1 AND session_id = ?2`,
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
			 VALUES (?1, ?2, 'queued', 1)`,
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

// sqliteWakeRunState reads the run columns the placement wake touches.
func sqliteWakeRunState(t *testing.T, f *sqliteLogFixture, scope Scope) (status string, queueSeq sql.NullInt64, pendingInput bool) {
	t.Helper()
	if err := f.st.TenantRead(f.ctx, scope.TenantID, func(q store.TenantQuerier) error {
		return q.QueryRow(f.ctx,
			`SELECT status, queue_seq, pending_input FROM runs
			  WHERE tenant_id = ?1 AND session_id = ?2`,
			scope.TenantID.String(), scope.SessionID.String()).
			Scan(&status, &queueSeq, &pendingInput)
	}); err != nil {
		t.Fatalf("read run wake state: %v", err)
	}
	return status, queueSeq, pendingInput
}

func sqliteSeedPlacementRun(t *testing.T, f *sqliteLogFixture, scope Scope, status string, groupID *uuid.UUID, queueSeq *int64) {
	t.Helper()
	if err := f.st.TenantScoped(f.ctx, scope.TenantID, func(tx store.TenantTx) error {
		group := any(nil)
		if groupID != nil {
			group = groupID.String()
		}
		queue := any(nil)
		if queueSeq != nil {
			queue = *queueSeq
		}
		_, err := tx.Exec(f.ctx,
			`INSERT INTO runs (tenant_id, session_id, status, group_id, queue_seq, pending_input)
			 VALUES (?1, ?2, ?3, ?4, ?5, 1)`,
			scope.TenantID.String(), scope.SessionID.String(), status, group, queue)
		return err
	}); err != nil {
		t.Fatalf("seed %s run: %v", status, err)
	}
}

func sqlitePlacementSequence(t *testing.T, f *sqliteLogFixture, tenantID uuid.UUID) (int64, bool) {
	t.Helper()
	var seq int64
	err := f.st.TenantRead(f.ctx, tenantID, func(q store.TenantQuerier) error {
		return q.QueryRow(f.ctx,
			`SELECT next_seq FROM placement_sequence WHERE tenant_id = ?1`,
			tenantID.String()).Scan(&seq)
	})
	if errors.Is(err, storage.ErrNotFound) {
		return 0, false
	}
	if err != nil {
		t.Fatalf("read placement sequence: %v", err)
	}
	return seq, true
}

// TestSQLiteEdgeWakeQueuesATerminalGroupedRun pins the P1 parity branch: a
// settled (done/failed) run inside a placement group must wake to `queued`
// with a fresh placement_sequence key, never to `pending` (which would create
// an active row outside the placement gate and could oversell the tenant
// quota). A terminal run outside a group keeps the ungated pending wake.
func TestSQLiteEdgeWakeQueuesATerminalGroupedRun(t *testing.T) {
	for _, terminal := range []string{RunStatusDone, RunStatusFailed} {
		t.Run(terminal, func(t *testing.T) {
			f := newSQLiteLogFixture(t)
			ctx := f.ctx
			scope := f.scope()
			groupID := uuid.New()
			sqliteSeedPlacementRun(t, f, scope, terminal, &groupID, nil)
			k := New(f.log, Options{})

			if _, err := k.Commit(ctx, CommitRequest{
				Scope: scope, Kind: KindUserMessage, RequestID: "terminal-" + terminal,
				Payload: sqliteUserPayload(t, "wake a settled grouped run"),
			}); err != nil {
				t.Fatalf("commit: %v", err)
			}
			status, seq, pending := sqliteWakeRunState(t, f, scope)
			if status != RunStatusQueued || !pending {
				t.Fatalf("run after wake = %q pending=%v, want queued with pending_input", status, pending)
			}
			if !seq.Valid || seq.Int64 <= 0 {
				t.Fatalf("queued run queue_seq = %v, want a fresh positive key", seq)
			}
			if got, ok := sqlitePlacementSequence(t, f, scope.TenantID); !ok || got != 1 {
				t.Fatalf("placement_sequence next_seq = %d (present=%v), want 1", got, ok)
			}
			// A queued row is not claimable: only promotion opens the gate.
			if _, err := k.ClaimScope(ctx, scope, "runtime-a", time.Minute); !errors.Is(err, ErrNoRunnable) {
				t.Fatalf("claim of a woken grouped run = %v, want ErrNoRunnable", err)
			}
			// A repeated input keeps the existing FIFO key (the promotion, not a
			// second wake, moves the row).
			if _, err := k.Commit(ctx, CommitRequest{
				Scope: scope, Kind: KindUserMessage, RequestID: "terminal-" + terminal + "-again",
				Payload: sqliteUserPayload(t, "still waiting"),
			}); err != nil {
				t.Fatalf("second commit: %v", err)
			}
			status, again, pending := sqliteWakeRunState(t, f, scope)
			if status != RunStatusQueued || !pending || !again.Valid || again.Int64 != seq.Int64 {
				t.Fatalf("run after repeated wake = %q pending=%v seq=%v, want queued/%d", status, pending, again, seq.Int64)
			}
			if got, _ := sqlitePlacementSequence(t, f, scope.TenantID); got != 1 {
				t.Fatalf("repeated wake allocated another queue key: next_seq=%d", got)
			}
		})
	}
}

// TestSQLiteGroupedWakeAdvancesGenerationAndClearsOrigin pins the grouped
// terminal fast path against the same generation/origin contract as PG: the
// wake advances run_generation once, records the wake generation, clears the
// automatic retry origin, and a following EnqueueRun repair does not advance it
// again.
func TestSQLiteGroupedWakeAdvancesGenerationAndClearsOrigin(t *testing.T) {
	for _, terminal := range []string{RunStatusDone, RunStatusFailed} {
		t.Run(terminal, func(t *testing.T) {
			f := newSQLiteLogFixture(t)
			scope := f.scope()
			groupID := uuid.New()
			sqliteSeedPlacementRun(t, f, scope, terminal, &groupID, nil)
			if err := f.st.TenantScoped(f.ctx, scope.TenantID, func(tx store.TenantTx) error {
				_, err := tx.Exec(f.ctx,
					`UPDATE runs SET run_generation = 5, attempt_automatic = 1,
					        run_generation_assigned = 1, run_wake_generation = 5
					  WHERE tenant_id = ?1 AND session_id = ?2`,
					scope.TenantID.String(), scope.SessionID.String())
				return err
			}); err != nil {
				t.Fatal(err)
			}
			k := New(f.log, Options{})
			if _, err := k.Commit(f.ctx, CommitRequest{
				Scope: scope, Kind: KindUserMessage, RequestID: "grouped-generation-" + terminal,
				Payload: sqliteUserPayload(t, "new task"),
			}); err != nil {
				t.Fatalf("commit: %v", err)
			}
			read := func() (generation int64, automatic, assigned bool, wakeGeneration int64) {
				t.Helper()
				if err := f.st.TenantRead(f.ctx, scope.TenantID, func(q store.TenantQuerier) error {
					return q.QueryRow(f.ctx,
						`SELECT run_generation, attempt_automatic, run_generation_assigned,
						        run_wake_generation
						   FROM runs WHERE tenant_id = ?1 AND session_id = ?2`,
						scope.TenantID.String(), scope.SessionID.String()).
						Scan(&generation, &automatic, &assigned, &wakeGeneration)
				}); err != nil {
					t.Fatal(err)
				}
				return
			}
			generation, automatic, assigned, wakeGeneration := read()
			if generation != 6 || wakeGeneration != 6 {
				t.Fatalf("wake generation=%d wake_generation=%d, want both 6", generation, wakeGeneration)
			}
			if automatic {
				t.Fatal("grouped wake kept the automatic retry origin")
			}
			if !assigned {
				t.Fatal("grouped wake did not mark its generation assigned")
			}
			// The HTTP repair after the committed input is idempotent.
			if err := f.st.EnqueueRun(f.ctx, scope.TenantID, scope.SessionID); err != nil {
				t.Fatal(err)
			}
			generation, automatic, assigned, wakeGeneration = read()
			if generation != 6 || wakeGeneration != 6 || automatic || !assigned {
				t.Fatalf("enqueue repair changed wake identity: generation=%d wake=%d auto=%v assigned=%v",
					generation, wakeGeneration, automatic, assigned)
			}
		})
	}
}

// TestSQLiteEdgeWakeUngroupedTerminalStaysPending pins the other half: a
// terminal row with no placement group cannot be queued (the kernel cannot
// invent a group), so it keeps PostgreSQL's ungated pending wake.
func TestSQLiteEdgeWakeUngroupedTerminalStaysPending(t *testing.T) {
	for _, terminal := range []string{RunStatusDone, RunStatusFailed} {
		t.Run(terminal, func(t *testing.T) {
			f := newSQLiteLogFixture(t)
			ctx := f.ctx
			scope := f.scope()
			sqliteSeedPlacementRun(t, f, scope, terminal, nil, nil)
			k := New(f.log, Options{})
			if _, err := k.Commit(ctx, CommitRequest{
				Scope: scope, Kind: KindUserMessage, RequestID: "ungrouped-" + terminal,
				Payload: sqliteUserPayload(t, "wake an ungrouped settled run"),
			}); err != nil {
				t.Fatalf("commit: %v", err)
			}
			status, seq, pending := sqliteWakeRunState(t, f, scope)
			if status != RunStatusPending || !pending || seq.Valid {
				t.Fatalf("ungrouped terminal wake = %q pending=%v seq=%v, want pending with NULL queue_seq",
					status, pending, seq)
			}
			if _, ok := sqlitePlacementSequence(t, f, scope.TenantID); ok {
				t.Fatal("ungrouped wake allocated a placement queue key")
			}
		})
	}
}
