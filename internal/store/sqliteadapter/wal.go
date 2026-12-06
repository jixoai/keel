package sqliteadapter

// WAL governance. SQLite has one writer per file, so a long-lived tenant file
// can grow its WAL without bound if nothing checkpoints it. The governor runs
// after a write slot is released. It first probes the -wal file size with a
// stat (a cheap, local-filesystem syscall); only when that size is above the
// configured limit does it start a background check that runs a PASSIVE
// measurement and, if the active log is really above the limit, a RESTART
// checkpoint with a 100ms reader budget. It never holds the write slot and
// never reorders commits; it only checkpoints frames that are already durable.
//
// The stat probe is sound because the WAL file is append-only between resets.
// A file with n frames is 32 + n*(pageSize+24) bytes, while PASSIVE reports at
// most n*pageSize active bytes, so a file at or below the limit cannot hold an
// active log above it. RESTART resets the log without shrinking the file (the
// next commit truncates it to the new high-water mark; only TRUNCATE zeroes it
// at close), so a small file never hides a large log either. A missing -wal
// file or any stat error is reported as unknown and falls back to the PASSIVE
// path, so an unreadable or absent size is never mistaken for "under limit"
// or for "over limit". Like WAL mode itself, this assumes the database files
// live on a local filesystem whose stat size reflects the writes SQLite just
// made; a second process on the same files is already outside the supported
// profile.
//
// The -wal path is derived from the resolved database path: SQLite may put the
// sidecar files next to a symlink's target, and a stale <path>-wal left beside
// the link would otherwise read as a small WAL while the live one grows.
// Resolution is best effort and happens once, at governor construction.
//
// Two consequences are deliberate. First, a below-limit WAL no longer updates
// the sqlite_wal_bytes gauge: the gauge keeps its exact meaning ("last PASSIVE
// measurement") instead of becoming a file-size estimate, and a file that
// never crosses the limit reports no sample. Second, after a successful
// RESTART the next commit truncates the file, so the following release takes
// the stat fast path: it is the steady state, not an exception.
//
// Expensive checks are throttled per file (walCheckInterval) only while the
// WAL stays over the limit: a busy reader that makes RESTART fail, or a retry
// threshold that has not been reached yet. A first crossing of the limit is
// never delayed, because the interval gate is applied only after a check that
// ended over the limit. Without this gate the quarter-limit byte backoff alone
// would still let every release issue a PASSIVE and a 100ms reader wait in the
// busy-reader case.
//
// The checkpoint runs on a dedicated one-connection pool so it does not consume
// one of the tenant's 1-2 main connections. A failed/busy attempt backs off
// until the WAL has grown by another quarter of the limit, so a slow reader
// cannot turn the governor into a busy loop.

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/jixoai/keel/internal/store/storage"
)

const (
	// DefaultWALLimit is the default WAL size that triggers a RESTART
	// checkpoint. 0 disables the size-triggered path.
	DefaultWALLimit int64 = 64 << 20
	// walCheckpointBudget bounds the reader wait for a RESTART checkpoint.
	walCheckpointBudget = 100 * time.Millisecond
	// walMeasureBudget bounds the PASSIVE measurement query.
	walMeasureBudget = 2 * time.Second
	// walMeasureBackoff is the minimum delay after a failed measurement. A
	// byte-growth threshold cannot gate a measurement that never produced a
	// byte count, so this failure uses a short time backoff.
	walMeasureBackoff = time.Second
	// walTruncateBudget bounds the shutdown TRUNCATE checkpoint.
	walTruncateBudget = 5 * time.Second
	// walCheckInterval is the minimum interval between two expensive checks
	// (PASSIVE measurement and RESTART) for one file. The stat fast path is
	// not throttled; this gate only bounds how often a file at or above the
	// limit can start a query and a goroutine. 250ms bounds the delay of an
	// over-limit RESTART while keeping a busy multi-tenant host from running
	// one checkpoint loop per released write.
	walCheckInterval = 250 * time.Millisecond
)

// walGovernor owns the WAL checks for one database file.
type walGovernor struct {
	owner    *DB
	db       *sql.DB
	path     string
	kind     string
	limit    int64
	pageSize int64
	observer storage.SQLiteObserver

	// measureFn is the PASSIVE measurement seam (tests replace it to count
	// calls). The default is measure.
	measureFn      func() (int64, error)
	measureBackoff time.Duration
	// checkInterval is the minimum interval between expensive checks. Tests
	// shrink it; production uses walCheckInterval.
	checkInterval time.Duration
	// statFn is the -wal size probe seam. The default stats the file.
	statFn func() (size int64, ok bool)

	mu       sync.Mutex
	checking bool
	closed   bool
	// overLimit is true when the last completed check ended with the WAL still
	// above the limit (a failed/busy RESTART or an unreached retry threshold).
	// Only then does the interval gate delay the next check.
	overLimit    bool
	lastCheck    time.Time
	retryAtBytes int64
	retryAfter   time.Time
	wg           sync.WaitGroup
	closeOnce    sync.Once
}

func newWALGovernor(owner *DB, db *sql.DB, path, kind string, limit int64, observer storage.SQLiteObserver) *walGovernor {
	g := &walGovernor{
		owner:          owner,
		db:             db,
		path:           walSidecarPath(path),
		kind:           kind,
		limit:          limit,
		pageSize:       4096,
		observer:       observer,
		measureBackoff: walMeasureBackoff,
		checkInterval:  walCheckInterval,
	}
	g.measureFn = g.measure
	g.statFn = g.statWAL
	if db != nil {
		ctx, cancel := context.WithTimeout(context.Background(), walMeasureBudget)
		defer cancel()
		var pageSize int64
		if err := db.QueryRowContext(ctx, "PRAGMA page_size").Scan(&pageSize); err == nil && pageSize > 0 {
			g.pageSize = pageSize
		}
	}
	return g
}

// maybeCheckpoint is the per-write-release entry point. It is non-blocking:
// the size probe runs inline (one stat), and only an over-limit probe can
// start the background check. A running check makes later calls no-ops, the
// per-file interval gate bounds how often a file can start a check, the
// retryAfter/backoff gate is checked first, and a disabled limit returns
// before the stat.
func (g *walGovernor) maybeCheckpoint() {
	if g == nil || g.limit <= 0 || g.db == nil {
		return
	}
	size, ok := g.statFn()
	if ok && size <= g.limit {
		// Fast path: a file with fewer frame bytes than the limit cannot
		// hold a larger active log. No lock, no goroutine, no PASSIVE query.
		return
	}
	g.mu.Lock()
	if g.closed || g.checking || time.Now().Before(g.retryAfter) {
		g.mu.Unlock()
		return
	}
	if g.overLimit && !g.lastCheck.IsZero() && time.Since(g.lastCheck) < g.checkInterval {
		g.mu.Unlock()
		return
	}
	g.checking = true
	g.wg.Add(1)
	g.mu.Unlock()

	go func() {
		defer g.wg.Done()
		over := g.run()
		defer func() {
			g.mu.Lock()
			g.checking = false
			g.overLimit = over
			g.lastCheck = time.Now()
			g.mu.Unlock()
		}()
	}()
}

// run performs one check and reports whether the WAL is still above the limit
// afterwards, which arms the interval gate for the next release. A measurement
// error also arms it: the time backoff already bounds the retry, and the file
// is in an unknown state, not a known-small one.
func (g *walGovernor) run() bool {
	if g.inMeasureBackoff() {
		return true
	}
	bytes, err := g.measureFn()
	if err != nil {
		g.report("error")
		g.fail(err, 0)
		g.setRetryAfter(time.Now().Add(g.measureBackoff))
		return true
	}
	g.clearRetryAfter()
	g.reportBytes(bytes)
	if bytes <= g.limit {
		g.setRetryAt(0)
		return false
	}
	if retryAt := g.retryAt(); retryAt > 0 && bytes < retryAt {
		return true
	}

	result, after, err := g.restart()
	g.report(result)
	if err != nil {
		g.fail(err, bytes)
		return true
	}
	if result == "ok" {
		g.setRetryAt(0)
		g.reportBytes(after)
		return false
	}
	g.setRetryAt(bytes + g.backoff())
	return true
}

// statWAL is the cheap size probe. A missing or unreadable -wal file is
// unknown (ok=false), so the caller runs the PASSIVE path: treating it as a
// real zero would silently disable the governor whenever the sidecar cannot be
// observed.
func (g *walGovernor) statWAL() (int64, bool) {
	if g.path == "" {
		return 0, false
	}
	info, err := os.Stat(g.path + "-wal")
	if err != nil {
		return 0, false
	}
	return info.Size(), true
}

// walSidecarPath returns the path prefix SQLite uses for -wal/-shm: the
// database path with symlinks resolved, because SQLite may place the sidecars
// next to the target. Resolution is best effort; an error keeps the original
// path, which is the common non-symlink case.
func walSidecarPath(path string) string {
	if path == "" {
		return ""
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path
	}
	return resolved
}

// fail routes a checkpoint-path I/O error into the file's sync-failure latch
// and sets a quarter-limit backoff even when the error is not sync-class. A
// persistent error therefore never turns every write release into a retry.
func (g *walGovernor) fail(err error, measured int64) {
	if g.owner != nil {
		g.owner.noteSyncFailure(err)
	}
	base := measured
	if base <= 0 {
		base = g.limit
	}
	g.setRetryAt(base + g.backoff())
}

func (g *walGovernor) measure() (int64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), walMeasureBudget)
	defer cancel()
	_, logFrames, _, err := walCheckpoint(ctx, g.db, "PASSIVE")
	if err != nil {
		return 0, err
	}
	return logFrames * g.pageSize, nil
}

// restart runs one RESTART checkpoint with a bounded reader wait. It returns
// the metric result, the post-checkpoint WAL size when known, and the error
// that must feed the durability latch.
func (g *walGovernor) restart() (string, int64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), walCheckpointBudget)
	defer cancel()
	busy, logFrames, _, err := walCheckpoint(ctx, g.db, "RESTART")
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return "timeout", 0, err
		}
		return "error", 0, err
	}
	if busy != 0 {
		return "busy", logFrames * g.pageSize, nil
	}
	return "ok", logFrames * g.pageSize, nil
}

// walCheckpoint runs one PRAGMA wal_checkpoint and consumes the whole result
// set. QueryRow is not enough: the checkpoint completes only when the
// statement is stepped to SQLITE_DONE.
func walCheckpoint(ctx context.Context, db *sql.DB, mode string) (busy, logFrames, checkpointed int64, err error) {
	rows, err := db.QueryContext(ctx, "PRAGMA wal_checkpoint("+mode+")")
	if err != nil {
		return 0, 0, 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, 0, 0, rows.Err()
	}
	if err := rows.Scan(&busy, &logFrames, &checkpointed); err != nil {
		return 0, 0, 0, err
	}
	for rows.Next() {
		// A checkpoint pragma returns one row; consume anything else so the
		// statement is fully stepped.
	}
	return busy, logFrames, checkpointed, rows.Err()
}

func (g *walGovernor) backoff() int64 {
	if g.limit <= 0 {
		return 1
	}
	quarter := g.limit / 4
	if quarter < 1 {
		quarter = 1
	}
	return quarter
}

func (g *walGovernor) retryAt() int64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.retryAtBytes
}

func (g *walGovernor) setRetryAt(bytes int64) {
	g.mu.Lock()
	g.retryAtBytes = bytes
	g.mu.Unlock()
}

func (g *walGovernor) inMeasureBackoff() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return !g.retryAfter.IsZero() && time.Now().Before(g.retryAfter)
}

func (g *walGovernor) setRetryAfter(at time.Time) {
	g.mu.Lock()
	g.retryAfter = at
	g.mu.Unlock()
}

func (g *walGovernor) clearRetryAfter() {
	g.mu.Lock()
	g.retryAfter = time.Time{}
	g.mu.Unlock()
}

func (g *walGovernor) report(result string) {
	if g.observer != nil {
		g.observer.Checkpoint(g.kind, result)
	}
}

func (g *walGovernor) reportBytes(bytes int64) {
	if g.observer != nil {
		g.observer.WALBytes(g.kind, bytes)
	}
}

// stop prevents new checks and waits for an in-flight one. It does not close
// the checkpoint connection; close does.
func (g *walGovernor) stop() {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.closed = true
	g.mu.Unlock()
	g.wg.Wait()
}

// truncate runs the shutdown TRUNCATE checkpoint on db and reports the result.
// It must be called after stop. A shutdown checkpoint runs on the main pool:
// the dedicated checkpoint connection may still carry a read mark from its
// measurement, and TRUNCATE must not wait for that mark.
func (g *walGovernor) truncate(ctx context.Context, db *sql.DB) (busy, logFrames, checkpointed int64, err error) {
	if g == nil || db == nil {
		return 0, 0, 0, nil
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, walTruncateBudget)
		defer cancel()
	}
	busy, logFrames, checkpointed, err = walCheckpoint(ctx, db, "TRUNCATE")
	if err == nil {
		g.reportBytes(logFrames * g.pageSize)
		if busy != 0 {
			g.report("busy")
		} else {
			g.report("ok")
		}
	} else {
		g.report("error")
	}
	return busy, logFrames, checkpointed, err
}

// close stops checks and closes the dedicated checkpoint connection. The
// pointer stays non-nil so a concurrent maybeCheckpoint reads an immutable
// field; the closed flag is the lifecycle gate.
func (g *walGovernor) close() {
	if g == nil {
		return
	}
	g.closeOnce.Do(func() {
		g.stop()
		if g.db != nil {
			_ = g.db.Close()
		}
	})
}
