package sqliteadapter

// WAL governance. SQLite has one writer per file, so a long-lived tenant file
// can grow its WAL without bound if nothing checkpoints it. The governor runs
// after a write slot is released: it measures the WAL with a PASSIVE
// checkpoint, and when the configured limit is exceeded it attempts a RESTART
// checkpoint with a 100ms reader budget. It never holds the write slot and
// never reorders commits; it only checkpoints frames that are already durable.
//
// The checkpoint runs on a dedicated one-connection pool so it does not consume
// one of the tenant's 1-2 main connections. A failed/busy attempt backs off
// until the WAL has grown by another quarter of the limit, so a slow reader
// cannot turn the governor into a busy loop.

import (
	"context"
	"database/sql"
	"errors"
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
)

// walGovernor owns the WAL checks for one database file.
type walGovernor struct {
	owner    *DB
	db       *sql.DB
	kind     string
	limit    int64
	pageSize int64
	observer storage.SQLiteObserver

	// measureFn is the PASSIVE measurement seam (tests replace it to count
	// calls). The default is measure.
	measureFn      func() (int64, error)
	measureBackoff time.Duration

	mu           sync.Mutex
	checking     bool
	closed       bool
	retryAtBytes int64
	retryAfter   time.Time
	wg           sync.WaitGroup
	closeOnce    sync.Once
}

func newWALGovernor(owner *DB, db *sql.DB, kind string, limit int64, observer storage.SQLiteObserver) *walGovernor {
	g := &walGovernor{
		owner:          owner,
		db:             db,
		kind:           kind,
		limit:          limit,
		pageSize:       4096,
		observer:       observer,
		measureBackoff: walMeasureBackoff,
	}
	g.measureFn = g.measure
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

// maybeCheckpoint starts at most one background check for this file. It is
// safe to call after every write release: a running check makes later calls
// no-ops, and a disabled limit returns immediately.
func (g *walGovernor) maybeCheckpoint() {
	if g == nil || g.limit <= 0 || g.db == nil {
		return
	}
	g.mu.Lock()
	if g.closed || g.checking || time.Now().Before(g.retryAfter) {
		g.mu.Unlock()
		return
	}
	g.checking = true
	g.wg.Add(1)
	g.mu.Unlock()

	go func() {
		defer g.wg.Done()
		defer func() {
			g.mu.Lock()
			g.checking = false
			g.mu.Unlock()
		}()
		g.run()
	}()
}

func (g *walGovernor) run() {
	if g.inMeasureBackoff() {
		return
	}
	bytes, err := g.measureFn()
	if err != nil {
		g.report("error")
		g.fail(err, 0)
		g.setRetryAfter(time.Now().Add(g.measureBackoff))
		return
	}
	g.clearRetryAfter()
	g.reportBytes(bytes)
	if bytes <= g.limit {
		g.setRetryAt(0)
		return
	}
	if retryAt := g.retryAt(); retryAt > 0 && bytes < retryAt {
		return
	}

	result, after, err := g.restart()
	g.report(result)
	if err != nil {
		g.fail(err, bytes)
		return
	}
	if result == "ok" {
		g.setRetryAt(0)
		g.reportBytes(after)
		return
	}
	g.setRetryAt(bytes + g.backoff())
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
