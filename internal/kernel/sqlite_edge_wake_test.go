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

	// A second input while the Run is executing creates a queued successor Run
	// (immutable identity per accepted input); the head stays running.
	second, err := k.Commit(ctx, CommitRequest{
		Scope: scope, Kind: KindUserMessage, RequestID: "wake-2",
		Payload: sqliteUserPayload(t, "still here"),
	})
	if err != nil || second.Seq <= first.Seq {
		t.Fatalf("second commit = %+v err=%v", second, err)
	}
	if n := sqliteRunCount(t, f, scope); n != 2 {
		t.Fatalf("runs after mid-flight input = %d, want 2 immutable Runs", n)
	}
	pin, err = k.RunPin(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if pin.Status != RunStatusRunning || !pin.PendingInput {
		t.Fatalf("head after mid-flight input = %+v, want running", pin)
	}

	// The first Run settles done; finishing head promotes the queued successor,
	// whose own start_seq/read_watermark bound it to the second input only.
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
		t.Fatalf("promoted successor = %+v, want pending with pending_input", pin)
	}
	if pin.ReadWatermark != second.Seq-1 {
		t.Fatalf("successor watermark = %d, want %d (its own start_seq-1)", pin.ReadWatermark, second.Seq-1)
	}

	// A deduplicated replay wakes nothing new and creates no Run.
	replay, err := k.Commit(ctx, CommitRequest{
		Scope: scope, Kind: KindUserMessage, RequestID: "wake-1",
		Payload: sqliteUserPayload(t, "hello"),
	})
	if err != nil || !replay.Deduped || replay.Seq != first.Seq {
		t.Fatalf("replay = %+v err=%v", replay, err)
	}
	if n := sqliteRunCount(t, f, scope); n != 2 {
		t.Fatalf("replay changed run rows: %d, want 2", n)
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
		runID := uuid.New()
		now := time.Now().UnixMicro()
		_, err := tx.Exec(ctx,
			`INSERT INTO runs (tenant_id, run_id, session_id, task_id, kind, status,
			        queue_reason, queue_block_reason, parent_run_id, root_run_id, created_epoch,
			        start_seq, cursor_seq, read_watermark, pending_input, attempt_count, group_id,
			        queue_seq, memory_bytes, last_error, created_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, 'user_turn', 'queued',
			        'placement', NULL, NULL, ?2, 0, 0, 0, 0, 0, 0, NULL, 1, 0, NULL, ?5, ?5)`,
			scope.TenantID.String(), runID.String(), scope.SessionID.String(), uuid.New().String(), now)
		if err == nil {
			_, err = tx.Exec(ctx,
				`UPDATE sessions SET head_run_id = ?3, last_run_id = ?3
				 WHERE tenant_id = ?1 AND session_id = ?2`,
				scope.TenantID.String(), scope.SessionID.String(), runID.String())
		}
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
	if pin.Status != RunStatusQueued {
		t.Fatalf("head after wake = %+v, want the placement-queued head still queued", pin)
	}
	if n := sqliteRunCount(t, f, scope); n != 2 {
		t.Fatalf("runs after wake = %d, want 2 (queued head + queued session successor)", n)
	}
	// The placement-queued head is not claimable; the new input sits in a
	// queued/session successor rather than bypassing the head with pending.
	if _, err := k.ClaimScope(ctx, scope, "runtime-a", time.Minute); !errors.Is(err, ErrNoRunnable) {
		t.Fatalf("claim of a queued head = %v, want ErrNoRunnable", err)
	}
	var successorPending int64
	if err := f.st.TenantRead(ctx, scope.TenantID, func(q store.TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT pending_input FROM runs
			  WHERE tenant_id = ?1 AND session_id = ?2 AND status = 'queued' AND queue_reason = 'session'`,
			scope.TenantID.String(), scope.SessionID.String()).Scan(&successorPending)
	}); err != nil {
		t.Fatalf("read queued successor: %v", err)
	}
	if successorPending == 0 {
		t.Fatal("queued successor does not carry the committed input")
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
	if n := sqliteRunCount(t, f, scope); n != writers {
		t.Fatalf("concurrent wakes produced %d run rows, want %d (one immutable Run per input)", n, writers)
	}
	pin, err := k.RunPin(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if pin.Status != RunStatusPending || !pin.PendingInput {
		t.Fatalf("head after concurrent wakes = %+v, want pending with pending_input", pin)
	}
	if n := sqliteRunCount(t, f, scope); n != writers {
		t.Fatalf("run rows = %d, want %d", n, writers)
	}
}

// sqliteWakeRunState reads the head Run's columns (only the head is a claim or
// queue transition candidate when a session has multiple immutable Runs).
func sqliteWakeRunState(t *testing.T, f *sqliteLogFixture, scope Scope) (status string, queueSeq sql.NullInt64, pendingInput bool) {
	t.Helper()
	if err := f.st.TenantRead(f.ctx, scope.TenantID, func(q store.TenantQuerier) error {
		return q.QueryRow(f.ctx,
			`SELECT r.status, r.queue_seq, r.pending_input
			   FROM sessions s
			   JOIN runs r ON r.tenant_id = s.tenant_id AND r.run_id = s.head_run_id
			  WHERE s.tenant_id = ?1 AND s.session_id = ?2`,
			scope.TenantID.String(), scope.SessionID.String()).
			Scan(&status, &queueSeq, &pendingInput)
	}); err != nil {
		t.Fatalf("read head run wake state: %v", err)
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
		if groupID != nil {
			if _, err := tx.Exec(f.ctx,
				`INSERT INTO groups (tenant_id, group_id, name) VALUES (?1, ?2, ?3)`,
				scope.TenantID.String(), groupID.String(), "seed-"+groupID.String()); err != nil {
				return err
			}
		}
		runID := uuid.New()
		now := time.Now().UnixMicro()
		reason := any(nil)
		if status == RunStatusQueued {
			reason = "placement"
		}
		_, err := tx.Exec(f.ctx,
			`INSERT INTO runs (tenant_id, run_id, session_id, task_id, kind, status,
			        queue_reason, queue_block_reason, parent_run_id, root_run_id, created_epoch,
			        start_seq, cursor_seq, read_watermark, pending_input, attempt_count, group_id,
			        queue_seq, memory_bytes, last_error, created_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, 'user_turn', ?5, ?6, NULL, NULL, ?2, 0,
			        0, 0, 0, 1, 0, ?7, ?8, 0, NULL, ?9, ?9)`,
			scope.TenantID.String(), runID.String(), scope.SessionID.String(), uuid.New().String(),
			status, reason, group, queue, now)
		if err == nil {
			_, err = tx.Exec(f.ctx,
				`UPDATE sessions SET head_run_id = ?3, last_run_id = ?3
				 WHERE tenant_id = ?1 AND session_id = ?2`,
				scope.TenantID.String(), scope.SessionID.String(), runID.String())
		}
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

// TestSQLiteEdgeWakeQueuesATerminalGroupedRun pins the immutable-Run rule: a
// user.message after a terminal head creates a NEW pending Run (the old done/
// failed row is never revived in place). Placement admission is deferred to
// the claim transaction, so the commit allocates no placement queue key.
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
			if n := sqliteRunCount(t, f, scope); n != 2 {
				t.Fatalf("runs after input = %d, want 2 (terminal row + new pending Run)", n)
			}
			status, seq, pending := sqliteWakeRunState(t, f, scope)
			if status != RunStatusPending || !pending || seq.Valid {
				t.Fatalf("head after input = %q pending=%v seq=%v, want pending with NULL queue_seq",
					status, pending, seq)
			}
			// The old terminal row is untouched.
			var oldStatus string
			if err := f.st.TenantRead(ctx, scope.TenantID, func(q store.TenantQuerier) error {
				return q.QueryRow(ctx,
					`SELECT status FROM runs
					  WHERE tenant_id = ?1 AND session_id = ?2 AND status IN ('done','failed')`,
					scope.TenantID.String(), scope.SessionID.String()).Scan(&oldStatus)
			}); err != nil || oldStatus != terminal {
				t.Fatalf("old terminal row = %q err=%v, want %q", oldStatus, err, terminal)
			}
			if _, ok := sqlitePlacementSequence(t, f, scope.TenantID); ok {
				t.Fatal("commit allocated a placement queue key before claim admission")
			}
			// A repeated input queues behind the new pending head (one immutable
			// Run per accepted input).
			if _, err := k.Commit(ctx, CommitRequest{
				Scope: scope, Kind: KindUserMessage, RequestID: "terminal-" + terminal + "-again",
				Payload: sqliteUserPayload(t, "still waiting"),
			}); err != nil {
				t.Fatalf("second commit: %v", err)
			}
			if n := sqliteRunCount(t, f, scope); n != 3 {
				t.Fatalf("runs after repeated input = %d, want 3", n)
			}
			status, seq, pending = sqliteWakeRunState(t, f, scope)
			if status != RunStatusPending || !pending || seq.Valid {
				t.Fatalf("head after repeated input = %q pending=%v seq=%v, want pending", status, pending, seq)
			}
		})
	}
}

// TestSQLiteEdgeWakeUngroupedTerminalStaysPending verifies the ungrouped
// terminal case follows the same immutable-Run rule: a new pending Run, old
// terminal row preserved, no placement queue key before claim admission.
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
			if n := sqliteRunCount(t, f, scope); n != 2 {
				t.Fatalf("runs = %d, want terminal row + new Run", n)
			}
			if _, ok := sqlitePlacementSequence(t, f, scope.TenantID); ok {
				t.Fatal("ungrouped wake allocated a placement queue key")
			}
		})
	}
}
