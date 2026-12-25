package sqliteadapter

// Cross-process change detection for SQLite.
//
// SQLite has no LISTEN/NOTIFY, but it does expose a portable change signal:
// PRAGMA data_version is connection-local and changes when another connection
// (in this process or another one) commits a change to the file. A watcher
// holds one dedicated connection and re-reads the pragma on a short interval;
// a changed value is coalesced into a capacity-1 channel. The reader still
// re-reads the durable rows, so the probe is only a wakeup, never state.
//
// The probe runs on its own one-connection pool, exactly like the WAL
// governor's checkpoint connection. A tenant handle's main pool is clamped to
// two connections (store/sqlite_tenant_pool.go), so a long-lived probe must
// not consume one of them. The separate pool also means closing the main DB
// does not reach the probe: Close stops the probes this handle registered, and
// a caller that owns a probe's lifetime stops it explicitly.

import (
	"context"
	"errors"
	"sync"
	"time"
)

// dataVersionPollInterval is how often a watcher re-reads PRAGMA data_version.
// It bounds cross-process delivery latency without adding per-write cost: the
// probe is a read-only integer comparison, not a query over user tables.
const dataVersionPollInterval = 200 * time.Millisecond

// WatchDataVersion starts a cross-process change probe on this database. The
// returned channel has capacity 1 and receives a value whenever PRAGMA
// data_version changed since the previous read, i.e. when another connection
// committed a change. Repeated changes coalesce; the channel is closed when the
// watcher stops (ctx cancellation, stop, a query failure, or DB.Close).
//
// The probe uses a dedicated, single-connection pool over the same DSN and
// authorizer mode as the main handle, so it neither consumes a main-pool
// connection nor bypasses the tenant guard. stop is idempotent and safe to
// call from any goroutine.
func (d *DB) WatchDataVersion(ctx context.Context) (<-chan struct{}, func(), error) {
	return d.watchDataVersion(ctx, nil)
}

// WatchDataVersionWithSeam is WatchDataVersion with a startup seam for the
// store's tests: beforeBaseline runs after the dedicated connection is open and
// before the baseline PRAGMA is read, so a test can commit a write in the exact
// window the probe cannot observe. Production uses WatchDataVersion.
func (d *DB) WatchDataVersionWithSeam(ctx context.Context, beforeBaseline func()) (<-chan struct{}, func(), error) {
	return d.watchDataVersion(ctx, beforeBaseline)
}

// watchDataVersion is the body of WatchDataVersion (and its seam variant).
func (d *DB) watchDataVersion(ctx context.Context, beforeBaseline func()) (<-chan struct{}, func(), error) {
	if d == nil || d.db == nil {
		return nil, nil, errors.New("sqliteadapter: watch requires an open database")
	}
	if err := d.failure(); err != nil {
		return nil, nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	mode := poolAttachDeny
	if d.spec.tenantGuard {
		mode = poolTenantGuard
	}
	// The DSN carries every per-connection pragma (busy timeout, WAL, foreign
	// keys), so the probe connection behaves like a pooled one.
	pool, err := openPool(d.dsn, mode, 1)
	if err != nil {
		return nil, nil, err
	}
	conn, err := pool.Conn(ctx)
	if err != nil {
		_ = pool.Close()
		return nil, nil, d.classify(err)
	}
	if beforeBaseline != nil {
		beforeBaseline()
	}
	var version int64
	if err := conn.QueryRowContext(ctx, "PRAGMA data_version").Scan(&version); err != nil {
		_ = conn.Close()
		_ = pool.Close()
		return nil, nil, d.classify(err)
	}

	wake := make(chan struct{}, 1)
	watchCtx, cancel := context.WithCancel(ctx)
	var stopOnce sync.Once
	stop := func() {
		stopOnce.Do(func() {
			// Cancel first: an in-flight pragma read must not make this stop
			// wait out the busy timeout.
			cancel()
			_ = conn.Close()
			_ = pool.Close()
		})
	}
	probe := d.trackWatch(stop)

	go func() {
		defer close(wake)
		defer d.untrackWatch(probe)
		ticker := time.NewTicker(dataVersionPollInterval)
		defer ticker.Stop()
		current := version
		for {
			select {
			case <-watchCtx.Done():
				stop()
				return
			case <-ticker.C:
				var next int64
				if err := conn.QueryRowContext(watchCtx, "PRAGMA data_version").Scan(&next); err != nil {
					// A closed pool, a canceled context or a fail-closed file all
					// end the probe; the caller's safety scan takes over.
					stop()
					return
				}
				if next == current {
					continue
				}
				current = next
				select {
				case wake <- struct{}{}:
				default:
				}
			}
		}
	}()
	return wake, func() {
		stop()
		d.untrackWatch(probe)
	}, nil
}

// watchProbe identifies one registered probe so its owner can untrack exactly
// its own handle.
type watchProbe struct {
	stop func()
}

func (d *DB) trackWatch(stop func()) *watchProbe {
	p := &watchProbe{stop: stop}
	d.watchMu.Lock()
	if d.watchStops == nil {
		d.watchStops = make(map[*watchProbe]struct{})
	}
	d.watchStops[p] = struct{}{}
	d.watchMu.Unlock()
	return p
}

func (d *DB) untrackWatch(p *watchProbe) {
	if p == nil {
		return
	}
	d.watchMu.Lock()
	delete(d.watchStops, p)
	d.watchMu.Unlock()
}

// stopWatches stops every probe this handle registered. The probes own
// separate pools, so the main pool's Close cannot reach them; Close calls this
// first. A caller that already stopped its probe is unaffected (stop is
// idempotent).
func (d *DB) stopWatches() {
	d.watchMu.Lock()
	stops := make([]func(), 0, len(d.watchStops))
	for p := range d.watchStops {
		stops = append(stops, p.stop)
	}
	d.watchStops = nil
	d.watchMu.Unlock()
	for _, stop := range stops {
		stop()
	}
}

// watchCount is the test/evidence seam for the registered probes.
func (d *DB) watchCount() int {
	d.watchMu.Lock()
	defer d.watchMu.Unlock()
	return len(d.watchStops)
}
