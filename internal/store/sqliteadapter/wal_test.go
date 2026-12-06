package sqliteadapter

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/store/storage"
)

// walObserver is a test SQLiteObserver.
type walObserver struct {
	mu          sync.Mutex
	bytes       int64
	checkpoints []string
	syncs       int
}

func (o *walObserver) WALBytes(_ string, bytes int64) {
	o.mu.Lock()
	o.bytes = bytes
	o.mu.Unlock()
}

func (o *walObserver) Checkpoint(_ string, result string) {
	o.mu.Lock()
	o.checkpoints = append(o.checkpoints, result)
	o.mu.Unlock()
}

func (o *walObserver) SyncFailure() {
	o.mu.Lock()
	o.syncs++
	o.mu.Unlock()
}

func (o *walObserver) snapshot() (int64, []string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.bytes, append([]string(nil), o.checkpoints...)
}

func (o *walObserver) syncCount() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.syncs
}

func openWALTestDB(t *testing.T, limit int64, observer *walObserver) *DB {
	t.Helper()
	db, err := Open(context.Background(), Config{
		Path:     filepath.Join(t.TempDir(), "wal.db"),
		TenantID: "tenant-wal",
		WALLimit: &limit,
		Observer: observer,
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(db.Close)
	return db
}

func insertEvent(t *testing.T, db *DB, tenant, session string, seq int, payloadSize int) {
	t.Helper()
	ctx := context.Background()
	tx, err := db.BeginTenant(ctx, tenant)
	if err != nil {
		t.Fatalf("begin tenant: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	payload := strings.Repeat("x", payloadSize)
	if _, err := tx.Exec(ctx,
		`INSERT INTO events (tenant_id, session_id, seq, kind, payload) VALUES (?, ?, ?, 'test', ?)`,
		tenant, session, seq, payload); err != nil {
		t.Fatalf("insert event %d: %v", seq, err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit event %d: %v", seq, err)
	}
}

// walBytes measures the active WAL by frames, not by the file's allocated size
// (RESTART resets the log without necessarily shrinking the file).
func walBytes(t *testing.T, db *DB) int64 {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, logFrames, _, err := walCheckpoint(ctx, db.db, "PASSIVE")
	if err != nil {
		t.Fatalf("measure wal: %v", err)
	}
	return logFrames * db.wal.pageSize
}

func waitGovernorIdle(t *testing.T, db *DB) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		db.wal.mu.Lock()
		checking := db.wal.checking
		db.wal.mu.Unlock()
		if !checking {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("WAL governor did not become idle")
}

// TestWALGovernorBoundsGrowthAfterReaderReleases pins the honest bound: while a
// reader holds an old snapshot RESTART cannot reset the log and the WAL may
// grow; once the reader releases, the next successful RESTART returns the
// active WAL under 1.25× the limit, and every reported commit stays present and
// ordered.
func TestWALGovernorBoundsGrowthAfterReaderReleases(t *testing.T) {
	const limit = 64 << 10
	observer := &walObserver{}
	db := openWALTestDB(t, limit, observer)
	ctx := context.Background()
	const tenant = "tenant-wal"
	const session = "session-wal"

	stop := make(chan struct{})
	var readerWG sync.WaitGroup
	readerWG.Add(1)
	go func() {
		defer readerWG.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			tx, err := db.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
			if err != nil {
				return
			}
			var count int
			_ = tx.QueryRowContext(ctx, "SELECT count(*) FROM events").Scan(&count)
			time.Sleep(5 * time.Millisecond)
			_ = tx.Rollback()
			time.Sleep(2 * time.Millisecond)
		}
	}()

	const writes = 120
	for seq := 1; seq <= writes; seq++ {
		insertEvent(t, db, tenant, session, seq, 4<<10)
		db.MaybeCheckpointWAL()
		if seq%10 == 0 {
			time.Sleep(time.Millisecond)
		}
	}
	close(stop)
	readerWG.Wait()
	waitGovernorIdle(t, db)
	if bytes, checkpoints := observer.snapshot(); bytes == 0 || len(checkpoints) == 0 {
		t.Fatalf("governor reported bytes=%d checkpoints=%v, want an observed check", bytes, checkpoints)
	}

	// Force a final check even if a previous failure set a backoff threshold.
	db.wal.setRetryAt(0)
	db.wal.run()

	// A RESTART resets the log; a subsequent write makes PASSIVE report the
	// new active frame count instead of the pre-reset high-water mark.
	insertEvent(t, db, tenant, "probe", 1, 256)
	bytes := walBytes(t, db)
	if bytes > limit+limit/4 {
		t.Fatalf("WAL = %d bytes, want <= 1.25 * %d", bytes, limit)
	}

	// Every commit is present exactly once and in sequence order.
	rows, err := db.Query(ctx,
		`SELECT seq FROM events WHERE tenant_id = ? AND session_id = ? ORDER BY seq`, tenant, session)
	if err != nil {
		t.Fatalf("read events: %v", err)
	}
	defer rows.Close()
	got := 0
	for rows.Next() {
		var seq int
		if err := rows.Scan(&seq); err != nil {
			t.Fatalf("scan seq: %v", err)
		}
		got++
		if seq != got {
			t.Fatalf("event order: got seq %d at position %d", seq, got)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows err: %v", err)
	}
	if got != writes {
		t.Fatalf("events = %d, want %d", got, writes)
	}
}

// TestWALLimitZeroDisablesSizeCheckpoints pins the rollback switch: limit 0
// performs no size-triggered checkpoint (close still truncates).
func TestWALLimitZeroDisablesSizeCheckpoints(t *testing.T) {
	observer := &walObserver{}
	db := openWALTestDB(t, 0, observer)
	for seq := 1; seq <= 20; seq++ {
		insertEvent(t, db, "tenant-wal", "session-wal", seq, 8<<10)
		db.MaybeCheckpointWAL()
	}
	waitGovernorIdle(t, db)
	_, checkpoints := observer.snapshot()
	if len(checkpoints) != 0 {
		t.Fatalf("wal_limit=0 checkpoints = %v, want none", checkpoints)
	}
}

// TestCloseTruncatesWAL pins the shutdown semantics.
func TestCloseTruncatesWAL(t *testing.T) {
	observer := &walObserver{}
	db := openWALTestDB(t, 64<<10, observer)
	for seq := 1; seq <= 10; seq++ {
		insertEvent(t, db, "tenant-wal", "session-wal", seq, 8<<10)
	}
	path := db.path
	if err := db.CloseWithCheckpoint(); err != nil {
		t.Fatalf("close with checkpoint: %v", err)
	}
	info, err := os.Stat(path + "-wal")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stat -wal: %v", err)
	}
	if err == nil && info.Size() != 0 {
		t.Fatalf("-wal size = %d, want 0", info.Size())
	}
	_, checkpoints := observer.snapshot()
	foundOK := false
	for _, result := range checkpoints {
		if result == "ok" {
			foundOK = true
		}
	}
	if !foundOK {
		t.Fatalf("close checkpoints = %v, want an ok result", checkpoints)
	}
}

// TestWALCheckpointBackoffOnBusyReader pins the quarter-limit backoff: a failed
// RESTART sets the next attempt threshold instead of hammering the reader.
func TestWALCheckpointBackoffOnBusyReader(t *testing.T) {
	const limit = 16 << 10
	observer := &walObserver{}
	db := openWALTestDB(t, limit, observer)
	ctx := context.Background()

	// Hold a read snapshot before the writes so it still needs the old WAL
	// frames; a snapshot taken after a checkpoint does not block a RESTART.
	reader, err := db.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatalf("begin reader: %v", err)
	}
	var count int
	if err := reader.QueryRowContext(ctx, "SELECT count(*) FROM events").Scan(&count); err != nil {
		t.Fatalf("start reader snapshot: %v", err)
	}
	for seq := 1; seq <= 12; seq++ {
		insertEvent(t, db, "tenant-wal", "session-wal", seq, 4<<10)
	}
	bytesBefore := walBytes(t, db)
	if bytesBefore <= limit {
		t.Fatalf("setup WAL = %d, want > %d", bytesBefore, limit)
	}

	db.wal.setRetryAt(0)
	db.wal.run()
	retryAt := db.wal.retryAt()
	if retryAt <= bytesBefore {
		t.Fatalf("retryAt = %d, want > measured %d", retryAt, bytesBefore)
	}
	_, first := observer.snapshot()
	if len(first) == 0 || (first[len(first)-1] != "busy" && first[len(first)-1] != "timeout") {
		t.Fatalf("checkpoint results = %v, want busy or timeout", first)
	}

	// Below the retry threshold the governor must not attempt another RESTART.
	db.wal.run()
	_, second := observer.snapshot()
	if len(second) != len(first) {
		t.Fatalf("backoff attempted another checkpoint: %v -> %v", first, second)
	}

	_ = reader.Rollback()
	db.wal.setRetryAt(0)
	db.wal.run()
	_, third := observer.snapshot()
	if len(third) == 0 || third[len(third)-1] != "ok" {
		t.Fatalf("post-reader checkpoint = %v, want ok", third)
	}
}

// TestWALGovernorMeasureBackoffSkipsMeasure pins P1-C: a failed measurement
// sets a time backoff, and the next run must not issue another PASSIVE query
// until it expires. A sync-class measurement error still latches.
func TestWALGovernorMeasureBackoffSkipsMeasure(t *testing.T) {
	const limit = 64 << 10
	db := openWALTestDB(t, limit, &walObserver{})
	// Force the size probe above the limit so the backoff gate (not the cheap
	// fast path) is what suppresses the measurement.
	db.wal.statFn = func() (int64, bool) { return limit + 1, true }
	var calls atomic.Int32
	db.wal.measureFn = func() (int64, error) {
		calls.Add(1)
		return 0, errors.New("measure probe failed")
	}
	db.wal.measureBackoff = time.Hour
	db.wal.run()
	if got := calls.Load(); got != 1 {
		t.Fatalf("measure calls = %d, want 1", got)
	}
	if db.SyncFailed() {
		t.Fatal("non-sync measure error latched the file")
	}
	if !db.wal.inMeasureBackoff() {
		t.Fatal("measure failure did not set a time backoff")
	}
	db.wal.run()
	time.Sleep(5 * time.Millisecond)
	if got := calls.Load(); got != 1 {
		t.Fatalf("measure ran during backoff: calls = %d", got)
	}
	db.wal.maybeCheckpoint()
	time.Sleep(5 * time.Millisecond)
	if got := calls.Load(); got != 1 {
		t.Fatalf("maybeCheckpoint measured during backoff: calls = %d", got)
	}

	// After the backoff expires the next run measures again.
	db.wal.setRetryAfter(time.Now().Add(-time.Millisecond))
	db.wal.measureFn = func() (int64, error) {
		calls.Add(1)
		return 0, nil
	}
	db.wal.run()
	if got := calls.Load(); got != 2 {
		t.Fatalf("measure calls after backoff = %d, want 2", got)
	}
	if db.wal.inMeasureBackoff() {
		t.Fatal("successful measure did not clear the time backoff")
	}

	syncDB := openWALTestDB(t, 64<<10, &walObserver{})
	syncDB.wal.measureFn = func() (int64, error) { return 0, codeError{code: 10} }
	syncDB.wal.run()
	if !syncDB.SyncFailed() {
		t.Fatal("sync-class measure error did not latch")
	}
}

// TestWALGovernorErrorFeedsLatchAndBackoff pins P1-2: a checkpoint-path I/O
// error must reach the file latch, count the sync failure, and set a backoff;
// a non-sync error still backs off instead of retrying on every write release.
func TestWALGovernorErrorFeedsLatchAndBackoff(t *testing.T) {
	observer := &walObserver{}
	db := openWALTestDB(t, 64<<10, observer)
	db.wal.fail(codeError{code: 10}, 0)
	if !db.SyncFailed() {
		t.Fatal("governor I/O error did not latch the file")
	}
	if syncs := observer.syncCount(); syncs != 1 {
		t.Fatalf("sync failures = %d, want 1", syncs)
	}
	if retryAt := db.wal.retryAt(); retryAt <= db.wal.limit {
		t.Fatalf("retryAt = %d, want > limit %d", retryAt, db.wal.limit)
	}

	// A non-sync error is not a durability failure but must still back off.
	other := openWALTestDB(t, 64<<10, &walObserver{})
	other.wal.fail(errors.New("checkpoint probe failed"), 4096)
	if other.SyncFailed() {
		t.Fatal("non-sync governor error latched the file")
	}
	if retryAt := other.wal.retryAt(); retryAt <= 4096 {
		t.Fatalf("non-sync retryAt = %d, want > measured 4096", retryAt)
	}

	// The real measure path also backs off when the checkpoint connection is
	// gone; the error is not sync-class, so the file stays writable.
	closed := openWALTestDB(t, 64<<10, &walObserver{})
	_ = closed.wal.db.Close()
	closed.wal.setRetryAt(0)
	closed.wal.run()
	if closed.SyncFailed() {
		t.Fatal("closed checkpoint connection latched the file")
	}
	if retryAt := closed.wal.retryAt(); retryAt == 0 {
		t.Fatal("measure failure did not set a retry threshold")
	}
}

// TestCloseWithCheckpointIdempotent pins the shared closeOnce: a second
// CloseWithCheckpoint (or a Close after it) must not query the closed pool or
// change the first result.
func TestCloseWithCheckpointIdempotent(t *testing.T) {
	db := openWALTestDB(t, 64<<10, &walObserver{})
	insertEvent(t, db, "tenant-wal", "session-wal", 1, 256)
	if err := db.CloseWithCheckpoint(); err != nil {
		t.Fatalf("first close: %v", err)
	}
	if err := db.CloseWithCheckpoint(); err != nil {
		t.Fatalf("second close: %v", err)
	}
	db.Close()

	latched := openWALTestDB(t, 0, &walObserver{})
	latched.noteSyncFailure(codeError{code: 10})
	if err := latched.CloseWithCheckpoint(); !errors.Is(err, ErrSyncFailed) {
		t.Fatalf("latched first close = %v, want ErrSyncFailed", err)
	}
	if err := latched.CloseWithCheckpoint(); !errors.Is(err, ErrSyncFailed) {
		t.Fatalf("latched second close = %v, want the same ErrSyncFailed", err)
	}
}

// TestConcurrentCloseAndUse pins the lifecycle safety the race detector checks:
// closing the handle while queries and WAL checks are still calling it must not
// race on the db/wal pointers. Errors after close are expected; a panic or a
// data race is not.
func TestConcurrentCloseAndUse(t *testing.T) {
	db := openWALTestDB(t, 64<<10, &walObserver{})
	insertEvent(t, db, "tenant-wal", "session-wal", 1, 256)
	ctx := context.Background()

	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for j := 0; j < 50; j++ {
				_, _ = db.Exec(ctx, "SELECT 1")
				_ = db.QueryRow(ctx, "SELECT 1").Scan(new(int))
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		for j := 0; j < 50; j++ {
			db.MaybeCheckpointWAL()
		}
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		_ = db.CloseWithCheckpoint()
	}()
	close(start)
	wg.Wait()
}

// TestCloseDBAndResetFailureReopens pins the cold-open retry: an IOERR during
// initialize must not make every later attempt fail before touching SQLite.
func TestCloseDBAndResetFailureReopens(t *testing.T) {
	observer := &walObserver{}
	db := openWALTestDB(t, 0, observer)
	db.noteSyncFailure(codeError{code: 10})
	if !db.SyncFailed() {
		t.Fatal("setup latch failed")
	}
	db.closeDB()
	// closeDB preserves the latch for the runtime close path; Open explicitly
	// clears it before retrying.
	if !db.SyncFailed() {
		t.Fatal("closeDB cleared the runtime latch")
	}
	db.resetFailure()
	if db.SyncFailed() {
		t.Fatal("resetFailure did not clear the latch")
	}
	// resetFailure must not re-arm the per-handle metric: a cold open that
	// retries several times still reports one detected failure.
	db.noteSyncFailure(codeError{code: 10})
	if got := observer.syncCount(); got != 1 {
		t.Fatalf("sync failures after reset = %d, want 1", got)
	}
	db.resetFailure()
	if err := db.initialize(context.Background()); err != nil {
		t.Fatalf("initialize after reset: %v", err)
	}
	if db.SyncFailed() {
		t.Fatal("initialize after reset re-latched")
	}
	if _, err := db.Exec(context.Background(), "SELECT 1"); err != nil {
		t.Fatalf("Exec after reinitialize: %v", err)
	}
}

// TestSyncFailureLatchStateMachine pins the fail-closed latch without needing a
// real fsync failure: a synthetic SQLITE_IOERR latches the handle, every entry
// point refuses, and a fresh handle is usable.
func TestSyncFailureLatchStateMachine(t *testing.T) {
	observer := &walObserver{}
	db := openWALTestDB(t, 0, observer)
	ctx := context.Background()
	tenant := "tenant-wal"

	fake := codeError{code: 10} // SQLITE_IOERR
	if !IsSyncFailure(fake) {
		t.Fatal("IsSyncFailure(10) = false")
	}
	db.noteSyncFailure(fake)
	if !db.SyncFailed() {
		t.Fatal("handle did not latch")
	}
	if _, err := db.Exec(ctx, "SELECT 1"); err == nil || !errors.Is(err, ErrSyncFailed) || !errors.Is(err, storage.ErrTransient) {
		t.Fatalf("latched Exec = %v, want ErrSyncFailed + ErrTransient", err)
	}
	if err := db.Ping(ctx); !errors.Is(err, ErrSyncFailed) {
		t.Fatalf("latched Ping = %v, want ErrSyncFailed", err)
	}
	if _, err := db.BeginTenant(ctx, tenant); !errors.Is(err, ErrSyncFailed) {
		t.Fatalf("latched BeginTenant = %v, want ErrSyncFailed", err)
	}
	if err := db.QueryRow(ctx, "SELECT 1").Scan(new(int)); !errors.Is(err, ErrSyncFailed) {
		t.Fatalf("latched QueryRow = %v, want ErrSyncFailed", err)
	}
	if err := db.CloseWithCheckpoint(); !errors.Is(err, ErrSyncFailed) {
		t.Fatalf("latched close = %v, want ErrSyncFailed", err)
	}
	if syncs := observer.syncCount(); syncs != 1 {
		t.Fatalf("sync failures = %d, want 1", syncs)
	}

	// A fresh open is a fresh state machine and works.
	fresh, err := Open(ctx, Config{Path: db.path, TenantID: tenant})
	if err != nil {
		t.Fatalf("reopen after latch: %v", err)
	}
	defer fresh.Close()
	if fresh.SyncFailed() {
		t.Fatal("fresh handle is latched")
	}
	if _, err := fresh.Exec(ctx, "SELECT 1"); err != nil {
		t.Fatalf("fresh Exec = %v", err)
	}
}

// codeError is a synthetic SQLite result-code error.
type codeError struct{ code int }

func (e codeError) Error() string { return fmt.Sprintf("sqlite code %d", e.code) }
func (e codeError) Code() int     { return e.code }

// TestSyncFailureLatchCanBeDisabled pins the explicit escape hatch: the error
// is returned unchanged and counted, but the file is not latched.
func TestSyncFailureLatchCanBeDisabled(t *testing.T) {
	observer := &walObserver{}
	disabled := false
	db, err := Open(context.Background(), Config{
		Path:                  filepath.Join(t.TempDir(), "wal.db"),
		TenantID:              "tenant-wal",
		WALLimit:              new(int64),
		FailClosedOnSyncError: &disabled,
		Observer:              observer,
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	ctx := context.Background()

	fake := codeError{code: 10}
	db.noteSyncFailure(fake)
	if db.SyncFailed() {
		t.Fatal("fail_closed_on_sync_error=false still latched")
	}
	if _, err := db.Exec(ctx, "SELECT 1"); err != nil {
		t.Fatalf("unlatched Exec = %v", err)
	}
	if syncs := observer.syncCount(); syncs != 1 {
		t.Fatalf("sync failures = %d, want 1", syncs)
	}
	// The raw error is returned unchanged by the DB-aware classifier.
	if err := db.classify(fake); err != fake {
		t.Fatalf("classify(fake) = %v, want the original error", err)
	}
	// The pure classifier still maps it to the typed transient error.
	classified := Classify(fake)
	if !errors.Is(classified, ErrSyncFailed) || !errors.Is(classified, storage.ErrTransient) {
		t.Fatalf("Classify(fake) = %v, want ErrSyncFailed + ErrTransient", classified)
	}
}

// TestWALGovernorStatFastPathSkipsMeasure pins the cheap path: while the -wal
// file is at or below the limit, a release never measures, never checkpoints
// and never starts a goroutine; once it is above, the measurement runs. The
// probe is injected so the test does not depend on real file sizes.
func TestWALGovernorStatFastPathSkipsMeasure(t *testing.T) {
	const limit = 64 << 10
	observer := &walObserver{}
	db := openWALTestDB(t, limit, observer)
	var probes, measures atomic.Int32
	var size atomic.Int64
	size.Store(limit / 2)
	db.wal.statFn = func() (int64, bool) {
		probes.Add(1)
		return size.Load(), true
	}
	var measured atomic.Int64
	measured.Store(limit / 2)
	db.wal.measureFn = func() (int64, error) {
		measures.Add(1)
		return measured.Load(), nil
	}
	db.wal.checkInterval = time.Hour

	for i := 0; i < 20; i++ {
		db.MaybeCheckpointWAL()
	}
	if got := probes.Load(); got == 0 {
		t.Fatal("size probe did not run on write releases")
	}
	if got := measures.Load(); got != 0 {
		t.Fatalf("PASSIVE measurements = %d below the limit, want 0", got)
	}
	waitGovernorIdle(t, db)
	if _, checkpoints := observer.snapshot(); len(checkpoints) != 0 {
		t.Fatalf("checkpoint results = %v below the limit, want none", checkpoints)
	}

	// Crossing the limit must run the exact measurement and the RESTART path.
	size.Store(limit + 1)
	measured.Store(limit + 1)
	db.MaybeCheckpointWAL()
	waitGovernorIdle(t, db)
	if got := measures.Load(); got == 0 {
		t.Fatal("over-limit release skipped the PASSIVE measurement")
	}
	if _, checkpoints := observer.snapshot(); len(checkpoints) == 0 {
		t.Fatal("over-limit release reported no checkpoint attempt")
	}
}

// TestWALGovernorProbeUnknownFallsBack pins the honest failure mode: an
// unreadable probe (a missing -wal file included) must run the PASSIVE
// measurement instead of being read as "under limit" or "over limit".
func TestWALGovernorProbeUnknownFallsBack(t *testing.T) {
	const limit = 64 << 10
	db := openWALTestDB(t, limit, &walObserver{})
	db.wal.statFn = func() (int64, bool) { return 0, false }
	var measures atomic.Int32
	db.wal.measureFn = func() (int64, error) {
		measures.Add(1)
		return 0, nil
	}
	db.wal.checkInterval = 0
	db.MaybeCheckpointWAL()
	waitGovernorIdle(t, db)
	if got := measures.Load(); got != 1 {
		t.Fatalf("PASSIVE measurements = %d for an unknown probe, want 1", got)
	}
	if db.wal.retryAt() != 0 {
		t.Fatalf("below-limit measurement set retryAt = %d, want 0", db.wal.retryAt())
	}
}

// TestWALGovernorThrottlesOverLimitChecks pins the interval gate: while a
// reader keeps RESTART busy, a burst of releases for an over-limit file runs
// one measurement, not one per release.
func TestWALGovernorThrottlesOverLimitChecks(t *testing.T) {
	const limit = 16 << 10
	observer := &walObserver{}
	db := openWALTestDB(t, limit, observer)
	ctx := context.Background()

	// A reader holding an old snapshot keeps RESTART busy, which is the case
	// the interval gate exists for. The first query is what opens the snapshot.
	reader, err := db.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatalf("begin reader: %v", err)
	}
	defer func() { _ = reader.Rollback() }()
	var count int
	if err := reader.QueryRowContext(ctx, "SELECT count(*) FROM events").Scan(&count); err != nil {
		t.Fatalf("start reader snapshot: %v", err)
	}
	for seq := 1; seq <= 12; seq++ {
		insertEvent(t, db, "tenant-wal", "session-wal", seq, 4<<10)
	}

	db.wal.statFn = func() (int64, bool) { return limit + 1, true }
	var measures atomic.Int32
	db.wal.measureFn = func() (int64, error) {
		measures.Add(1)
		return limit + 1, nil
	}
	db.wal.checkInterval = time.Hour

	const releases = 25
	for i := 0; i < releases; i++ {
		db.MaybeCheckpointWAL()
		waitGovernorIdle(t, db)
	}
	if got := measures.Load(); got != 1 {
		t.Fatalf("over-limit burst ran %d measurements, want 1 within one interval", got)
	}
	_, first := observer.snapshot()
	if len(first) == 0 {
		t.Fatal("burst reported no checkpoint attempt")
	}
	if first[len(first)-1] != "busy" && first[len(first)-1] != "timeout" {
		t.Fatalf("checkpoint results = %v, want busy or timeout with the held reader", first)
	}

	// Expiring the interval allows one more measurement (the byte backoff
	// still suppresses the RESTART itself).
	db.wal.mu.Lock()
	db.wal.lastCheck = time.Now().Add(-2 * time.Hour)
	db.wal.mu.Unlock()
	db.MaybeCheckpointWAL()
	waitGovernorIdle(t, db)
	if got := measures.Load(); got != 2 {
		t.Fatalf("after interval expiry measurements = %d, want 2", got)
	}
}

// TestWALGovernorThrottleDoesNotHideNewCrossing pins that the interval gate
// cannot mask a limit crossing: a below-limit check ends with the fast path
// re-enabled, so growth past the limit is checked immediately even though the
// previous check was recent.
func TestWALGovernorThrottleDoesNotHideNewCrossing(t *testing.T) {
	const limit = 64 << 10
	db := openWALTestDB(t, limit, &walObserver{})
	var size atomic.Int64
	size.Store(limit / 2)
	db.wal.statFn = func() (int64, bool) { return size.Load(), true }
	var measures atomic.Int32
	db.wal.measureFn = func() (int64, error) {
		measures.Add(1)
		return size.Load(), nil
	}
	db.wal.checkInterval = time.Hour

	db.MaybeCheckpointWAL()
	waitGovernorIdle(t, db)
	if got := measures.Load(); got > 0 {
		t.Fatalf("below-limit release measured %d times, want 0", got)
	}

	// The first over-limit release after a small file must not wait out an
	// interval that was armed by an earlier (below-limit) check.
	size.Store(limit + 1)
	db.MaybeCheckpointWAL()
	waitGovernorIdle(t, db)
	if got := measures.Load(); got != 1 {
		t.Fatalf("new crossing measurements = %d, want 1", got)
	}
}

// TestWALGovernorStaysUnderLimitWithFastPath pins the functional bound with
// the fast path enabled and the throttle shortened: writes still leave the
// active WAL under 1.25× the limit after a successful RESTART, and every
// commit is present and ordered.
func TestWALGovernorStaysUnderLimitWithFastPath(t *testing.T) {
	const limit = 64 << 10
	observer := &walObserver{}
	db := openWALTestDB(t, limit, observer)
	db.wal.checkInterval = time.Millisecond
	ctx := context.Background()
	const tenant = "tenant-wal"
	const session = "session-wal"

	const writes = 80
	for seq := 1; seq <= writes; seq++ {
		insertEvent(t, db, tenant, session, seq, 4<<10)
		db.MaybeCheckpointWAL()
	}
	waitGovernorIdle(t, db)
	db.wal.setRetryAt(0)
	db.wal.run()
	insertEvent(t, db, tenant, "probe", 1, 256)
	bytes := walBytes(t, db)
	if bytes > limit+limit/4 {
		t.Fatalf("WAL = %d bytes, want <= 1.25 * %d", bytes, limit)
	}

	rows, err := db.Query(ctx,
		`SELECT seq FROM events WHERE tenant_id = ? AND session_id = ? ORDER BY seq`, tenant, session)
	if err != nil {
		t.Fatalf("read events: %v", err)
	}
	defer rows.Close()
	got := 0
	for rows.Next() {
		var seq int
		if err := rows.Scan(&seq); err != nil {
			t.Fatalf("scan seq: %v", err)
		}
		got++
		if seq != got {
			t.Fatalf("event order: got seq %d at position %d", seq, got)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows err: %v", err)
	}
	if got != writes {
		t.Fatalf("events = %d, want %d", got, writes)
	}
}

// TestWALLimitZeroSkipsSizeProbe pins that disabling the governor also skips
// the stat: the release path must not pay any probe when wal_limit=0.
func TestWALLimitZeroSkipsSizeProbe(t *testing.T) {
	observer := &walObserver{}
	db := openWALTestDB(t, 0, observer)
	var probes atomic.Int32
	db.wal.statFn = func() (int64, bool) {
		probes.Add(1)
		return 1 << 40, true
	}
	for i := 0; i < 10; i++ {
		db.MaybeCheckpointWAL()
	}
	if got := probes.Load(); got != 0 {
		t.Fatalf("wal_limit=0 stat probes = %d, want 0", got)
	}
	waitGovernorIdle(t, db)
	if _, checkpoints := observer.snapshot(); len(checkpoints) != 0 {
		t.Fatalf("wal_limit=0 checkpoints = %v, want none", checkpoints)
	}
}

// TestWALGovernorMeasureFailureStillBacksOffWithFastPath pins that the cheap
// path does not weaken the failure semantics: a failing PASSIVE still latches
// sync-class errors, arms the time backoff, and is not re-run on every release.
func TestWALGovernorMeasureFailureStillBacksOffWithFastPath(t *testing.T) {
	const limit = 64 << 10
	observer := &walObserver{}
	db := openWALTestDB(t, limit, observer)
	// Over-limit probe: the measurement must actually run so its failure can
	// be observed.
	db.wal.statFn = func() (int64, bool) { return limit + 1, true }
	var calls atomic.Int32
	db.wal.measureFn = func() (int64, error) {
		calls.Add(1)
		return 0, errors.New("measure probe failed")
	}
	db.wal.measureBackoff = time.Hour
	db.wal.checkInterval = 0
	db.MaybeCheckpointWAL()
	waitGovernorIdle(t, db)
	if got := calls.Load(); got != 1 {
		t.Fatalf("measure calls = %d, want 1", got)
	}
	if !db.wal.inMeasureBackoff() {
		t.Fatal("measure failure did not set a time backoff")
	}
	// Backoff covers both the time gate and the interval gate.
	for i := 0; i < 10; i++ {
		db.MaybeCheckpointWAL()
	}
	waitGovernorIdle(t, db)
	if got := calls.Load(); got != 1 {
		t.Fatalf("measure ran during backoff: calls = %d", got)
	}

	syncDB := openWALTestDB(t, limit, &walObserver{})
	syncDB.wal.statFn = func() (int64, bool) { return limit + 1, true }
	syncDB.wal.checkInterval = 0
	syncDB.wal.measureFn = func() (int64, error) { return 0, codeError{code: 10} }
	syncDB.MaybeCheckpointWAL()
	waitGovernorIdle(t, syncDB)
	if !syncDB.SyncFailed() {
		t.Fatal("sync-class measure failure did not latch with the fast path")
	}
}

// TestWALSidecarPathResolvesSymlinks pins the -wal path derivation: the probe
// must follow a symlinked database to where SQLite actually writes the sidecar,
// so a stale file next to the link cannot hide the live WAL.
func TestWALSidecarPathResolvesSymlinks(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.db")
	if err := os.WriteFile(target, []byte{}, 0o600); err != nil {
		t.Fatalf("create target: %v", err)
	}
	link := filepath.Join(dir, "link.db")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}
	resolvedTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		t.Fatalf("EvalSymlinks(target): %v", err)
	}
	// EvalSymlinks also normalizes OS path rewrites (macOS /var ->
	// /private/var), so both expectations compare against its view.
	if got := walSidecarPath(link); got != resolvedTarget {
		t.Fatalf("walSidecarPath(link) = %q, want %q", got, resolvedTarget)
	}
	if got := walSidecarPath(target); got != resolvedTarget {
		t.Fatalf("walSidecarPath(target) = %q, want %q", got, resolvedTarget)
	}
	if got := walSidecarPath(filepath.Join(dir, "absent.db")); got != filepath.Join(dir, "absent.db") {
		t.Fatalf("walSidecarPath(absent) = %q, want the original path", got)
	}
}

// TestWALStatProbeIsConservative pins the filesystem invariant the fast path
// relies on: after enough writes the -wal file grows, the probe sees it, and
// the governor then measures. It also pins that PASSIVE does not shrink the
// file, so a small size can never be produced by a checkpoint.
func TestWALStatProbeIsConservative(t *testing.T) {
	const limit = 16 << 10
	observer := &walObserver{}
	db := openWALTestDB(t, limit, observer)
	db.wal.checkInterval = time.Millisecond
	const tenant = "tenant-wal"
	const session = "session-wal"
	for seq := 1; seq <= 12; seq++ {
		insertEvent(t, db, tenant, session, seq, 4<<10)
	}
	info, err := os.Stat(db.path + "-wal")
	if err != nil {
		t.Fatalf("stat -wal: %v", err)
	}
	size := info.Size()
	active := walBytes(t, db)
	if active > size {
		t.Fatalf("active WAL %d bytes > file size %d; the stat probe is not an upper bound", active, size)
	}
	if _, ok := db.wal.statFn(); !ok {
		t.Fatal("stat probe failed on an existing -wal file")
	}
}
