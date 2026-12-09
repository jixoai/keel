package store

// Per-tenant write coordinator tests. The contract pinned here:
//
//   - many concurrent TenantScoped / BeginTenantTransaction writers on one
//     tenant all succeed while a deliberately short busy_timeout is in force
//     (they queue in Go, not in SQLite's busy handler, so no ErrTransient);
//   - waiters are granted in FIFO order and none starves;
//   - a caller canceled while queued returns its context error, runs no
//     callback and leaves no waiter or held slot behind;
//   - different tenant files never contend on the same queue;
//   - the slot is released on Commit, Rollback, Close, panic and unknown-tenant
//     failure, and reopening the store starts with a clean coordinator;
//   - Store.AppendEventDedup queues too (sequence allocation stays serialized);
//   - transaction visibility is unchanged: uncommitted writes are invisible to
//     WAL readers and to a queued writer until Commit;
//   - closing the coordinator wakes queued callers with a typed error.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// openSQLiteTestStoreWithBusy opens a store whose SQLite busy timeout is short
// enough that an unqueued concurrent writer would fail with ErrTransient. A
// passing concurrent test therefore proves the calls queued in Go before BEGIN.
func openSQLiteTestStoreWithBusy(t *testing.T, path string, busy time.Duration) *Store {
	t.Helper()
	st, err := Open(context.Background(), Config{
		Backend:           BackendSQLite,
		DSN:               "sqlite:" + path,
		SQLiteBusyTimeout: busy,
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	return st
}

func waitForCoordinator(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func assertCoordinatorIdle(t *testing.T, b *sqliteBackend, tenantID uuid.UUID) {
	t.Helper()
	if waiting := b.writer.waiters(tenantID); waiting != 0 {
		t.Fatalf("coordinator left %d queued writer(s) after the work finished", waiting)
	}
	if b.writer.held(tenantID) {
		t.Fatal("coordinator left the tenant write slot held after the work finished")
	}
}

// coordinatorTimeoutDiagnostic explains an expired context with the live
// goroutine count and stacks. It returns "" while the context is alive, so
// timeout-sensitive failures can append it unconditionally; on a loaded -race
// runner the stacks show whether the writers were queued or starved.
func coordinatorTimeoutDiagnostic(ctx context.Context) string {
	if ctx.Err() == nil {
		return ""
	}
	var buf bytes.Buffer
	fmt.Fprintf(&buf, " (goroutines=%d)", runtime.NumGoroutine())
	if err := pprof.Lookup("goroutine").WriteTo(&buf, 1); err != nil {
		fmt.Fprintf(&buf, " (stack dump failed: %v)", err)
	}
	return buf.String()
}

// tenantSeqWriter is the shared read-then-write surface of TenantTx and
// *TenantTransaction.
type tenantSeqWriter interface {
	QueryRow(ctx context.Context, sql string, args ...any) storage.Row
	Exec(ctx context.Context, sql string, args ...any) (storage.Result, error)
}

// bumpSessionNextSeq is a read-then-write inside one transaction (SELECT then
// UPDATE). Serialization must preserve every increment; the short pause makes a
// non-queued writer hit busy_timeout instead of merely arriving a bit later.
func bumpSessionNextSeq(ctx context.Context, q tenantSeqWriter, tenantID, sessionID uuid.UUID) error {
	var next int64
	if err := q.QueryRow(ctx,
		`SELECT next_seq FROM sessions WHERE tenant_id = $1 AND session_id = $2`,
		tenantID.String(), sessionID.String()).Scan(&next); err != nil {
		return fmt.Errorf("read next_seq: %w", err)
	}
	time.Sleep(3 * time.Millisecond)
	if _, err := q.Exec(ctx,
		`UPDATE sessions SET next_seq = $3 WHERE tenant_id = $1 AND session_id = $2`,
		tenantID.String(), sessionID.String(), next+1); err != nil {
		return fmt.Errorf("write next_seq: %w", err)
	}
	return nil
}

func TestSQLiteWriteCoordinatorSerializesConcurrentTenantWriters(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	st := openSQLiteTestStoreWithBusy(t, filepath.Join(t.TempDir(), "coord-writers.db"), time.Millisecond)
	tenant, session := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)

	const writers = 16
	start := make(chan struct{})
	errs := make(chan error, writers)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		useHandle := i%2 == 0
		go func(i int) {
			defer wg.Done()
			<-start
			if useHandle {
				txn, err := st.BeginTenantTransaction(ctx, tenant)
				if err != nil {
					errs <- fmt.Errorf("writer %d begin: %w", i, err)
					return
				}
				defer txn.Close()
				if err := bumpSessionNextSeq(ctx, txn, tenant, session); err != nil {
					errs <- fmt.Errorf("writer %d: %w", i, err)
					return
				}
				if err := txn.Commit(ctx); err != nil {
					errs <- fmt.Errorf("writer %d commit: %w", i, err)
				}
				return
			}
			if err := st.TenantScoped(ctx, tenant, func(tx TenantTx) error {
				return bumpSessionNextSeq(ctx, tx, tenant, session)
			}); err != nil {
				errs <- fmt.Errorf("writer %d scoped: %w", i, err)
			}
		}(i)
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if errors.Is(err, ErrTransient) {
			t.Fatalf("concurrent writer surfaced ErrTransient despite the Go queue: %v", err)
		}
		t.Fatalf("concurrent writer failed: %v", err)
	}

	var next int64
	if err := st.TenantRead(ctx, tenant, func(q TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT next_seq FROM sessions WHERE tenant_id = $1 AND session_id = $2`,
			tenant.String(), session.String()).Scan(&next)
	}); err != nil {
		t.Fatalf("read final next_seq: %v", err)
	}
	if want := int64(1 + writers); next != want {
		t.Fatalf("next_seq after %d serialized writers = %d, want %d", writers, next, want)
	}
	assertCoordinatorIdle(t, backend, tenant)
}

func TestSQLiteWriteCoordinatorGrantOrderIsFIFO(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	st := openSQLiteTestStoreWithBusy(t, filepath.Join(t.TempDir(), "coord-fifo.db"), time.Millisecond)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "fifo"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	backend := sqliteBackendOf(t, st)

	holder, err := backend.writer.acquire(ctx, tenant)
	if err != nil {
		t.Fatalf("take holder slot: %v", err)
	}

	const waiters = 8
	var (
		mu    sync.Mutex
		order []int
		done  = make(chan error, waiters)
	)
	for i := 0; i < waiters; i++ {
		go func(i int) {
			release, err := backend.writer.acquire(ctx, tenant)
			if err != nil {
				done <- fmt.Errorf("waiter %d: %w", i, err)
				return
			}
			mu.Lock()
			order = append(order, i)
			mu.Unlock()
			release()
			done <- nil
		}(i)
		// Launch one at a time and wait until it is queued, so the arrival
		// order the test asserts is unambiguous.
		want := i + 1
		waitForCoordinator(t, fmt.Sprintf("%d queued waiter(s)", want), func() bool {
			return backend.writer.waiters(tenant) == want
		})
	}
	holder()
	for i := 0; i < waiters; i++ {
		if err := <-done; err != nil {
			t.Fatalf("waiter failed: %v", err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(order) != waiters {
		t.Fatalf("granted %d writers, want %d", len(order), waiters)
	}
	for i, got := range order {
		if got != i {
			t.Fatalf("grant order = %v, want FIFO 0..%d", order, waiters-1)
		}
	}
	assertCoordinatorIdle(t, backend, tenant)
}

func TestSQLiteWriteCoordinatorCancelWhileQueued(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	st := openSQLiteTestStoreWithBusy(t, filepath.Join(t.TempDir(), "coord-cancel.db"), time.Millisecond)
	tenant, _ := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)

	holder, err := backend.writer.acquire(ctx, tenant)
	if err != nil {
		t.Fatalf("take holder slot: %v", err)
	}
	queuedCtx, cancelQueued := context.WithCancel(context.Background())
	queuedErr := make(chan error, 1)
	go func() {
		_, err := backend.writer.acquire(queuedCtx, tenant)
		queuedErr <- err
	}()
	waitForCoordinator(t, "canceled waiter to queue", func() bool {
		return backend.writer.waiters(tenant) == 1
	})
	cancelQueued()
	if err := <-queuedErr; !errors.Is(err, context.Canceled) {
		t.Fatalf("queued acquire after cancel = %v, want context.Canceled", err)
	}
	if waiting := backend.writer.waiters(tenant); waiting != 0 {
		t.Fatalf("canceled waiter remained queued: %d", waiting)
	}
	if !backend.writer.held(tenant) {
		t.Fatal("canceled waiter stole the holder's slot")
	}
	holder()

	// The public callback path: cancellation while queued must not run fn and
	// must not leave a transaction or slot behind.
	txn, err := st.BeginTenantTransaction(ctx, tenant)
	if err != nil {
		t.Fatalf("begin holder transaction: %v", err)
	}
	scopedCtx, cancelScoped := context.WithCancel(context.Background())
	var ran atomic.Bool
	scopedErr := make(chan error, 1)
	go func() {
		scopedErr <- st.TenantScoped(scopedCtx, tenant, func(TenantTx) error {
			ran.Store(true)
			return nil
		})
	}()
	waitForCoordinator(t, "TenantScoped to queue", func() bool {
		return backend.writer.waiters(tenant) == 1
	})
	cancelScoped()
	if err := <-scopedErr; !errors.Is(err, context.Canceled) {
		t.Fatalf("queued TenantScoped after cancel = %v, want context.Canceled", err)
	}
	if ran.Load() {
		t.Fatal("canceled TenantScoped ran its callback")
	}
	if waiting := backend.writer.waiters(tenant); waiting != 0 {
		t.Fatalf("canceled TenantScoped left %d waiter(s)", waiting)
	}
	if err := txn.Commit(ctx); err != nil {
		t.Fatalf("commit holder: %v", err)
	}
	assertCoordinatorIdle(t, backend, tenant)

	// The handle path: BeginTenantTransaction canceled while queued returns the
	// context error and no handle.
	holderTxn, err := st.BeginTenantTransaction(ctx, tenant)
	if err != nil {
		t.Fatalf("begin second holder: %v", err)
	}
	handleCtx, cancelHandle := context.WithCancel(context.Background())
	handleErr := make(chan error, 1)
	go func() {
		txn, err := st.BeginTenantTransaction(handleCtx, tenant)
		if txn != nil {
			_ = txn.Close()
			err = errors.New("canceled BeginTenantTransaction returned a handle")
		}
		handleErr <- err
	}()
	waitForCoordinator(t, "BeginTenantTransaction to queue", func() bool {
		return backend.writer.waiters(tenant) == 1
	})
	cancelHandle()
	if err := <-handleErr; !errors.Is(err, context.Canceled) {
		t.Fatalf("queued BeginTenantTransaction after cancel = %v, want context.Canceled", err)
	}
	if waiting := backend.writer.waiters(tenant); waiting != 0 {
		t.Fatalf("canceled BeginTenantTransaction left %d waiter(s)", waiting)
	}
	if err := holderTxn.Commit(ctx); err != nil {
		t.Fatalf("commit second holder: %v", err)
	}
	assertCoordinatorIdle(t, backend, tenant)
}

func TestSQLiteWriteCoordinatorTenantsRunConcurrently(t *testing.T) {
	// 60s matches the neighbouring coordinator tests. A fixed 10s deadline
	// flaked twice on heavily loaded Linux -race runners: independent tenants
	// should never queue behind each other, but goroutine scheduling can still
	// starve the cross-entered assertions long enough to trip a tight budget.
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	st := openSQLiteTestStoreWithBusy(t, filepath.Join(t.TempDir(), "coord-tenants.db"), time.Millisecond)
	tenantA, sessionA := mustCreateSQLiteScope(t, st)
	tenantB, sessionB := mustCreateSQLiteScope(t, st)

	enteredA := make(chan struct{})
	enteredB := make(chan struct{})
	errs := make(chan error, 2)

	go func() {
		errs <- st.TenantScoped(ctx, tenantA, func(tx TenantTx) error {
			close(enteredA)
			select {
			case <-enteredB:
			case <-ctx.Done():
				return fmt.Errorf("tenant B never entered while A held its slot: %w", ctx.Err())
			}
			return insertTenantScopedTaskCard(ctx, tx, sessionA, uuid.New(), "tenant-a")
		})
	}()
	go func() {
		txn, err := st.BeginTenantTransaction(ctx, tenantB)
		if err != nil {
			errs <- fmt.Errorf("begin tenant B: %w", err)
			return
		}
		defer txn.Close()
		close(enteredB)
		select {
		case <-enteredA:
		case <-ctx.Done():
			errs <- fmt.Errorf("tenant A never entered while B held its slot: %w", ctx.Err())
			return
		}
		if err := insertTenantScopedTaskCard(ctx, TenantTx{Tx: txn.tx, TenantID: tenantB}, sessionB, uuid.New(), "tenant-b"); err != nil {
			errs <- err
			return
		}
		errs <- txn.Commit(ctx)
	}()
	for i := 0; i < 2; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("independent tenant writer failed: %v%s", err, coordinatorTimeoutDiagnostic(ctx))
		}
	}
}

func TestSQLiteWriteCoordinatorReleasesSlotOnEveryEnd(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	st := openSQLiteTestStoreWithBusy(t, filepath.Join(t.TempDir(), "coord-release.db"), time.Millisecond)
	tenant, session := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)

	insert := func(t *testing.T, write func(tenantSeqWriter) error) {
		t.Helper()
		txn, err := st.BeginTenantTransaction(ctx, tenant)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		if err := write(txn); err != nil {
			t.Fatalf("write: %v", err)
		}
		if err := txn.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}
	}
	assertWritable := func(stage string) {
		t.Helper()
		if err := st.TenantScoped(ctx, tenant, func(tx TenantTx) error {
			_, err := tx.Exec(ctx,
				`UPDATE sessions SET next_seq = next_seq WHERE tenant_id = $1 AND session_id = $2`,
				tenant.String(), session.String())
			return err
		}); err != nil {
			t.Fatalf("%s: next tenant write failed: %v", stage, err)
		}
		assertCoordinatorIdle(t, backend, tenant)
	}
	writeCard := func(id uuid.UUID) func(tenantSeqWriter) error {
		return func(q tenantSeqWriter) error {
			_, err := q.Exec(ctx,
				`INSERT INTO task_cards (tenant_id, session_id, task_id, title, status,
				                         origin, origin_seq, created_seq, updated_seq, closed_seq, created_at, updated_at)
				 VALUES ($1,$2,$3,'release','open','session',0,1,1,0,$4,$4)`,
				tenant.String(), session.String(), id.String(), microsNow())
			return err
		}
	}

	// Commit.
	txn, err := st.BeginTenantTransaction(ctx, tenant)
	if err != nil {
		t.Fatalf("begin commit case: %v", err)
	}
	if err := writeCard(uuid.New())(txn); err != nil {
		t.Fatalf("commit case write: %v", err)
	}
	if err := txn.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	assertWritable("after commit")

	// Rollback.
	insert(t, writeCard(uuid.New())) // Close after write rolls back.
	assertWritable("after rollback")

	// Close (explicit).
	insert(t, writeCard(uuid.New()))
	assertWritable("after close")

	// Panic inside TenantScoped: the deferred release runs during unwind.
	func() {
		defer func() {
			if recovered := recover(); recovered != "coordinator-panic" {
				t.Fatalf("recovered %v, want coordinator-panic", recovered)
			}
		}()
		_ = st.TenantScoped(ctx, tenant, func(tx TenantTx) error {
			if err := writeCard(uuid.New())(tx); err != nil {
				return err
			}
			panic("coordinator-panic")
		})
	}()
	assertWritable("after panic")

	// A failed tenant resolution releases the slot it took before the failure.
	unknown := uuid.New()
	if err := st.TenantScoped(ctx, unknown, func(TenantTx) error {
		t.Fatal("unknown tenant ran its callback")
		return nil
	}); !errors.Is(err, ErrNoTenant) {
		t.Fatalf("unknown tenant = %v, want ErrNoTenant", err)
	}
	if backend.writer.held(unknown) || backend.writer.waiters(unknown) != 0 {
		t.Fatal("failed tenant resolution leaked a slot or waiter")
	}
	assertWritable("after unknown tenant")
}

func TestSQLiteWriteCoordinatorRestartStartsClean(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	path := filepath.Join(t.TempDir(), "coord-restart.db")
	st := openSQLiteTestStoreWithBusy(t, path, time.Millisecond)
	tenant, session := mustCreateSQLiteScope(t, st)

	runWriters := func(t *testing.T, st *Store, rounds int) {
		t.Helper()
		const writers = 8
		start := make(chan struct{})
		errs := make(chan error, writers)
		var wg sync.WaitGroup
		for i := 0; i < writers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				errs <- st.TenantScoped(ctx, tenant, func(tx TenantTx) error {
					return bumpSessionNextSeq(ctx, tx, tenant, session)
				})
			}()
		}
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatalf("restart round %d writer: %v", rounds, err)
			}
		}
	}
	runWriters(t, st, 1)
	st.Close()

	reopened := openSQLiteTestStoreWithBusy(t, path, time.Millisecond)
	runWriters(t, reopened, 2)
	var next int64
	if err := reopened.TenantRead(ctx, tenant, func(q TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT next_seq FROM sessions WHERE tenant_id = $1 AND session_id = $2`,
			tenant.String(), session.String()).Scan(&next)
	}); err != nil {
		t.Fatalf("read after restart: %v", err)
	}
	if want := int64(1 + 8*2); next != want {
		t.Fatalf("next_seq after restart rounds = %d, want %d", next, want)
	}
	assertCoordinatorIdle(t, sqliteBackendOf(t, reopened), tenant)
}

func TestSQLiteWriteCoordinatorAppendEventDedupQueues(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	st := openSQLiteTestStoreWithBusy(t, filepath.Join(t.TempDir(), "coord-append.db"), time.Millisecond)
	tenant, session := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)

	const writers = 24
	start := make(chan struct{})
	type result struct {
		seq      int64
		inserted bool
		err      error
	}
	results := make(chan result, writers)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			seq, inserted, err := st.AppendEventDedup(ctx, tenant, session, "coordinator.test",
				map[string]int{"writer": i}, fmt.Sprintf("key-%d", i))
			results <- result{seq: seq, inserted: inserted, err: err}
		}(i)
	}
	close(start)
	wg.Wait()
	close(results)
	seen := make(map[int64]bool, writers)
	for res := range results {
		if res.err != nil {
			if errors.Is(res.err, ErrTransient) {
				t.Fatalf("AppendEventDedup surfaced ErrTransient despite the queue: %v", res.err)
			}
			t.Fatalf("AppendEventDedup: %v", res.err)
		}
		if !res.inserted {
			t.Fatalf("unique dedupe key reported inserted=false at seq %d", res.seq)
		}
		if seen[res.seq] {
			t.Fatalf("duplicate sequence %d from concurrent appends", res.seq)
		}
		seen[res.seq] = true
	}
	if len(seen) != writers {
		t.Fatalf("distinct sequences = %d, want %d", len(seen), writers)
	}
	if latest, err := st.LatestEventSeq(ctx, tenant, session); err != nil || latest != writers {
		t.Fatalf("latest seq after concurrent appends = %d err=%v, want %d", latest, err, writers)
	}

	// The same dedupe key sent concurrently is still one insert: the queue
	// serializes the check and allocation without changing the contract.
	const duplicates = 12
	dupSeq := make(chan int64, duplicates)
	dupInserted := make(chan bool, duplicates)
	for i := 0; i < duplicates; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			seq, inserted, err := st.AppendEventDedup(ctx, tenant, session, "coordinator.test",
				map[string]string{"dup": "yes"}, "same-key")
			if err != nil {
				t.Errorf("duplicate append: %v", err)
				return
			}
			dupSeq <- seq
			dupInserted <- inserted
		}()
	}
	wg.Wait()
	close(dupSeq)
	close(dupInserted)
	var firstSeq int64
	var insertCount int
	for seq := range dupSeq {
		if firstSeq == 0 {
			firstSeq = seq
		} else if seq != firstSeq {
			t.Fatalf("dedupe hit returned seq %d, first insert seq %d", seq, firstSeq)
		}
	}
	for inserted := range dupInserted {
		if inserted {
			insertCount++
		}
	}
	if insertCount != 1 {
		t.Fatalf("same dedupe key inserted %d times, want 1", insertCount)
	}
	if latest, err := st.LatestEventSeq(ctx, tenant, session); err != nil || latest != writers+1 {
		t.Fatalf("latest seq after dedupe burst = %d err=%v, want %d", latest, err, writers+1)
	}
	assertCoordinatorIdle(t, backend, tenant)
}

func TestSQLiteWriteCoordinatorVisibilityUnchanged(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	st := openSQLiteTestStoreWithBusy(t, filepath.Join(t.TempDir(), "coord-visible.db"), time.Millisecond)
	tenant, session := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)

	countCards := func() int64 {
		t.Helper()
		var count int64
		if err := st.TenantRead(ctx, tenant, func(q TenantQuerier) error {
			return q.QueryRow(ctx,
				`SELECT count(*) FROM task_cards WHERE tenant_id = $1`, tenant.String()).Scan(&count)
		}); err != nil {
			t.Fatalf("count cards: %v", err)
		}
		return count
	}

	txn, err := st.BeginTenantTransaction(ctx, tenant)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := insertTenantScopedTaskCard(ctx, TenantTx{Tx: txn.tx, TenantID: tenant}, session, uuid.New(), "uncommitted"); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if got := countCards(); got != 0 {
		t.Fatalf("uncommitted row visible to a WAL reader: %d", got)
	}

	// A second writer queues behind the open transaction; it still must not see
	// the uncommitted row when it eventually runs.
	queued := make(chan error, 1)
	go func() {
		queued <- st.TenantScoped(ctx, tenant, func(tx TenantTx) error {
			return insertTenantScopedTaskCard(ctx, tx, session, uuid.New(), "after-commit")
		})
	}()
	waitForCoordinator(t, "second writer to queue", func() bool {
		return backend.writer.waiters(tenant) == 1
	})
	if got := countCards(); got != 0 {
		t.Fatalf("uncommitted row visible while another writer queued: %d", got)
	}
	if err := txn.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := <-queued; err != nil {
		t.Fatalf("queued writer: %v", err)
	}
	if got := countCards(); got != 2 {
		t.Fatalf("committed rows = %d, want 2", got)
	}
	assertCoordinatorIdle(t, backend, tenant)
}

func TestSQLiteWriteCoordinatorCloseWakesWaiters(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tenant := uuid.New()
	coord := newTenantWriteCoordinator()
	holder, err := coord.acquire(ctx, tenant)
	if err != nil {
		t.Fatalf("acquire holder: %v", err)
	}
	waiterErr := make(chan error, 1)
	go func() {
		_, err := coord.acquire(ctx, tenant)
		waiterErr <- err
	}()
	waitForCoordinator(t, "waiter to queue", func() bool { return coord.waiters(tenant) == 1 })
	coord.close()
	if err := <-waiterErr; !errors.Is(err, errTenantWriteQueueClosed) {
		t.Fatalf("waiter after close = %v, want errTenantWriteQueueClosed", err)
	}
	if _, err := coord.acquire(ctx, tenant); !errors.Is(err, errTenantWriteQueueClosed) {
		t.Fatalf("acquire after close = %v, want errTenantWriteQueueClosed", err)
	}
	// Closing is idempotent and a held transaction's late release is a no-op.
	coord.close()
	holder()
	holder() // idempotent release function
}
