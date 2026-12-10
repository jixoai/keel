package store

// Cross-process tenant-file wakeups for the embedded SQLite profile.
//
// A commit made by another process (an overlapping upgrade, the CLI, an
// external writer) never reaches this process's in-memory buses, so an open SSE
// stream would wait for its fallback scan. SQLite's PRAGMA data_version is the
// portable signal that some other connection committed a change to the file;
// sqliteadapter.WatchDataVersion turns it into a coalescing channel.
//
// The probes are reference-counted per tenant, not per session or subscriber:
// one probe per open tenant file is enough, because a data_version change names
// no row. Session SSE (event_bus.go) and identity SSE (identity_bus.go) share
// it: the first subscriber of either kind starts it, later subscribers share
// it, and the last cancel stops it and releases the tenant handle the probe
// held. That reference keeps the file out of the tenant LRU's eviction target
// set for as long as an SSE stream depends on it. A tenant whose probe cannot
// start (for example, its file cannot be opened) leaves its subscriptions
// working: session SSE keeps the 30s safety scan and identity SSE keeps its
// in-process hub.

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

// tenantEventWatch is one cross-process probe and the number of live session
// subscribers depending on it. The entry is published in the map before the
// probe starts, because starting can cold-open the tenant file (migration,
// bounded busy retries) and that must not hold watchMu. stop is nil until the
// start attempt finishes (or forever, when it failed); stopped marks an entry
// that lost its last subscriber (or the Store closed) while the start was still
// in flight, so the starter must stop the probe it just created. dead marks an
// entry whose probe exited (a failed PRAGMA read, a closed pool); it is removed
// from the map so no later subscriber can share a watcher that will never fire.
// retry marks an entry whose start failed; the entry stays (so its refs are not
// lost) and a bounded backoff re-attempts the start. If every attempt fails the
// entry is dropped, so a later subscriber starts a fresh probe. startGen
// identifies this attempt chain: only the owner of the current chain may start
// the final probe. recovered marks an entry that replaces a dead or failed
// probe.
type tenantEventWatch struct {
	refs      int
	stop      func()
	stopped   bool
	dead      bool
	retry     bool
	attempts  int
	startGen  int
	recovered bool
}

// maxTenantWatchAttempts bounds the startup retry chain. A file that stays
// unopenable must not leave a live entry that later subscribers share: after
// the last attempt the entry is dropped (the same rule as a dead probe), so a
// later subscriber starts a fresh probe of its own.
const maxTenantWatchAttempts = 5

// tenantWatchRetryDelay is the bounded backoff before a failed start is
// re-attempted: 100ms, 200ms, 400ms, 800ms for the four retries after the
// first failure. A transient busy/locked file recovers quickly; the cap keeps
// a permanently broken file from spinning.
func tenantWatchRetryDelay(attempt int) time.Duration {
	return 100 * time.Millisecond * time.Duration(1<<uint(attempt-1))
}

// watchRetrySleep is the test/evidence seam for the retry backoff: a test can
// hold the retry before its re-attempt, commit a write in the outage window,
// then release it, so the recovery wake (not the probe's own poll) must
// announce that write. Production leaves retrySleep nil (the real delay).
func (s *Store) watchRetrySleep(attempt int) {
	s.watchMu.Lock()
	hook := s.retrySleep
	s.watchMu.Unlock()
	if hook != nil {
		hook(attempt)
		return
	}
	time.Sleep(tenantWatchRetryDelay(attempt))
}

// retainTenantWatch adds one subscriber reference to the tenant's probe,
// starting the probe on the first reference. It must be called after the
// subscriber is registered and the bus lock is released: the probe can publish
// its first signal immediately, and a publisher that needs the bus lock while
// this function holds it would deadlock.
func (s *Store) retainTenantWatch(tenantID uuid.UUID) {
	if s == nil || s.sqlite == nil || tenantID == uuid.Nil {
		return
	}
	s.watchMu.Lock()
	if s.watchTenants == nil {
		s.watchTenants = make(map[uuid.UUID]*tenantEventWatch)
	}
	if w := s.watchTenants[tenantID]; w != nil && !w.dead {
		w.refs++
		s.watchMu.Unlock()
		return
	}
	w := &tenantEventWatch{refs: 1}
	s.watchTenants[tenantID] = w
	s.watchMu.Unlock()
	// The probe start may open the tenant file for the first time. It runs
	// outside watchMu: another tenant's subscribe/cancel, Store.Close and
	// release all take that lock and must not wait behind a cold open's
	// migration and busy retries.
	s.startTenantWatch(tenantID, w)
}

// startTenantWatch runs one probe start attempt issued by retainTenantWatch.
// It publishes stop back to the entry under watchMu; if the entry was already
// abandoned (last cancel, Store.Close), no one else will ever see stop, so this
// function stops the probe itself instead of leaking it.
func (s *Store) startTenantWatch(tenantID uuid.UUID, w *tenantEventWatch) {
	ctx, cancel := context.WithCancel(context.Background())
	stop, done, err := s.sqlite.watchTenantEvents(ctx, tenantID, func() {
		// One file, one probe, two surfaces: a tenant commit may be a session
		// event, an identity row, or both. Each bus ignores the signal when it
		// has no subscriber for this tenant.
		s.PublishTenantEvent(tenantID)
		s.PublishTenantIdentityEvent(tenantID)
	})
	if err == nil {
		err = s.consumeWatchFailure(tenantID)
		if err != nil {
			// The probe started, but the test injected a failure in place of the
			// open: stop it exactly as a real failed start would.
			stopWatchEarly := func() {
				cancel()
				if stop != nil {
					stop()
				}
			}
			stopWatchEarly()
			stop, done = nil, nil
		}
	}
	if err != nil {
		cancel()
		// One line per failed start, not per subscriber: delivery continues
		// through the SSE handler's 30s fallback scan. A store that closed
		// under the start is expected at shutdown, not a degraded watcher.
		closed := errors.Is(err, errTenantPoolClosed)
		if closed {
			slog.Default().Debug("session event watcher not started: store closed", "tenant_id", tenantID)
		} else {
			slog.Default().Warn("session event cross-process watcher unavailable; retrying with backoff",
				"tenant_id", tenantID, "err", err)
		}
		// A failed start (not a shutdown) must not leave an entry whose stop
		// will never exist: that would be a probe later subscribers share and
		// wait on forever. Keep the live refs, mark the entry failed, and retry
		// with bounded backoff. A success publishes one wake so the outage
		// cannot silently swallow writes (the new probe baselines at its start).
		if !closed {
			s.watchMu.Lock()
			if s.watchTenants[tenantID] != w {
				s.watchMu.Unlock()
				return
			}
			w.retry = true
			w.attempts++
			attempt := w.attempts
			gen := w.startGen + 1
			w.startGen = gen
			stopped := w.stopped
			s.watchMu.Unlock()
			if stopped {
				return
			}
			go s.retryTenantWatch(tenantID, w, attempt, gen)
		}
		return
	}
	stopWatch := func() {
		cancel()
		if stop != nil {
			stop()
		}
	}
	s.watchMu.Lock()
	w.stop = stopWatch
	abandoned := w.stopped
	recovered := w.attempts > 0 || w.recovered
	if w.retry {
		w.retry = false
	}
	s.watchMu.Unlock()
	if abandoned {
		// Nobody is waiting on this probe: the last subscriber canceled (or the
		// Store closed) while the start was in flight, and a newer subscription
		// has its own entry. Publishing here would hand that newer subscriber an
		// extra `all` beyond its own start wake.
		stopWatch()
	}
	if done == nil {
		return
	}
	if !abandoned {
		// The probe baselines at the data_version it read during startup. A
		// commit made by another process after the subscriber's own read but
		// before that baseline produces no later signal, so the start itself
		// publishes one identity wake: every loaded projection re-reads its
		// durable rows, closing the window for the first subscription as well as
		// a replacement. Scoped to the live attempt: an abandoned start has no
		// subscriber to tell.
		s.PublishTenantIdentityEvent(tenantID)
		if recovered {
			// This probe replaced one that had died or failed to start. A commit
			// made while no probe ran produced no signal of its own, and the
			// session SSE fallback would otherwise wait out its 30s scan; wake it
			// now.
			s.PublishTenantEvent(tenantID)
		}
	}
	// A probe can die without an explicit stop (a failed PRAGMA read, a closed
	// pool). Its entry must not stay in the map: new subscribers would share a
	// watcher that will never fire again. watchTenantExited drops the entry and,
	// while subscribers are still live, starts a fresh probe for them so their
	// existing bus channels recover without a reconnect.
	go func() {
		<-done
		s.watchTenantExited(tenantID, w)
	}()
}

// consumeWatchFailure is the test/evidence seam for a failed probe start: a
// queued error is returned once, so a test can prove the retry chain without
// breaking the tenant file (production leaves failWatch nil).
func (s *Store) consumeWatchFailure(tenantID uuid.UUID) error {
	s.watchMu.Lock()
	defer s.watchMu.Unlock()
	if s.failWatch == nil {
		return nil
	}
	err, ok := s.failWatch[tenantID]
	if !ok {
		return nil
	}
	delete(s.failWatch, tenantID)
	return err
}

// retryTenantWatch re-attempts a failed probe start after the bounded backoff.
// It runs outside watchMu and re-checks the entry: a cancel, Store.Close or a
// concurrent replacement owns the outcome then. The attempt chain is bounded;
// after the last failure the entry is dropped so a later subscriber starts a
// fresh probe (never a dead entry it would share).
func (s *Store) retryTenantWatch(tenantID uuid.UUID, w *tenantEventWatch, attempt, gen int) {
	s.watchRetrySleep(attempt)
	s.watchMu.Lock()
	current := s.watchTenants[tenantID]
	if current != w || w.stopped || w.startGen != gen || w.stop != nil {
		s.watchMu.Unlock()
		return
	}
	if attempt >= maxTenantWatchAttempts {
		w.dead = true
		delete(s.watchTenants, tenantID)
		s.watchMu.Unlock()
		slog.Default().Warn("session event cross-process watcher gave up after bounded retries; a later subscription restarts it",
			"tenant_id", tenantID, "attempts", attempt)
		return
	}
	s.watchMu.Unlock()
	s.startTenantWatch(tenantID, w)
}

// watchTenantExited removes a probe entry after its fanout goroutine exited.
// The delete and the replacement entry are published in one watchMu critical
// section, so a concurrent release either decrements the old entry (before) or
// the replacement (after), never a count that has already moved. When
// subscribers are still registered, their reference count moves to a fresh
// entry and a new probe starts; the subscribers' bus channels are unchanged.
func (s *Store) watchTenantExited(tenantID uuid.UUID, w *tenantEventWatch) {
	s.watchMu.Lock()
	if s.watchTenants[tenantID] != w {
		s.watchMu.Unlock()
		return
	}
	refs := w.refs
	w.dead = true
	delete(s.watchTenants, tenantID)
	var next *tenantEventWatch
	publishExisting := false
	if refs > 0 {
		if existing := s.watchTenants[tenantID]; existing != nil {
			// A concurrent subscriber already started a replacement; it
			// inherits the live references. Force one coarse re-read because a
			// commit may have landed between this probe's exit and that start.
			existing.refs += refs
			publishExisting = true
		} else {
			// A replacement after a death: the start must wake both surfaces.
			next = &tenantEventWatch{refs: refs, recovered: true}
			s.watchTenants[tenantID] = next
		}
	}
	s.watchMu.Unlock()
	if publishExisting {
		s.PublishTenantEvent(tenantID)
		s.PublishTenantIdentityEvent(tenantID)
	}
	if next != nil {
		s.startTenantWatch(tenantID, next)
	}
}

// releaseTenantWatch drops one subscriber reference. The last one stops the
// probe and releases the tenant handle it held. If the probe is still starting
// (stop is nil), the starter observes stopped and stops it.
func (s *Store) releaseTenantWatch(tenantID uuid.UUID) {
	if s == nil || s.sqlite == nil || tenantID == uuid.Nil {
		return
	}
	s.watchMu.Lock()
	w := s.watchTenants[tenantID]
	if w == nil {
		s.watchMu.Unlock()
		return
	}
	w.refs--
	if w.refs > 0 {
		s.watchMu.Unlock()
		return
	}
	delete(s.watchTenants, tenantID)
	w.stopped = true
	stop := w.stop
	s.watchMu.Unlock()
	if stop != nil {
		stop()
	}
}

// stopTenantWatches stops every probe this Store started. Close calls it before
// the backend closes its pools; a probe's connection pool and tenant-handle
// reference are released here (or by the starter, when its open is still in
// flight), not by the backend close.
func (s *Store) stopTenantWatches() {
	if s == nil {
		return
	}
	s.watchMu.Lock()
	watches := s.watchTenants
	s.watchTenants = nil
	stops := make([]func(), 0, len(watches))
	for _, w := range watches {
		w.stopped = true
		if w.stop != nil {
			stops = append(stops, w.stop)
		}
	}
	s.watchMu.Unlock()
	for _, stop := range stops {
		stop()
	}
}

// watchTenantCount is the test/evidence seam for the probe lifecycle.
func (s *Store) watchTenantCount() int {
	s.watchMu.Lock()
	defer s.watchMu.Unlock()
	return len(s.watchTenants)
}

// watchTenantEvents starts one cross-process data_version probe on the tenant's
// file. It acquires a tenant-pool reference (so the LRU cannot evict the file
// while subscribers depend on it) and holds it until stop runs. ctx bounds
// startup only; the returned stop is idempotent and stops the probe and the
// reference together.
func (b *sqliteBackend) watchTenantEvents(ctx context.Context, tenantID uuid.UUID, signal func()) (func(), <-chan struct{}, error) {
	beforeBaseline := b.beforeBaseline
	return b.watchTenantEventsWithBaselineHook(ctx, tenantID, signal, beforeBaseline)
}

// watchTenantEventsWithBaselineHook is the body of watchTenantEvents with the
// startup seam threaded through, so a test can commit a write after the probe's
// connection is open and before its baseline PRAGMA is read.
func (b *sqliteBackend) watchTenantEventsWithBaselineHook(ctx context.Context, tenantID uuid.UUID, signal func(), beforeBaseline func()) (func(), <-chan struct{}, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return nil, nil, err
	}
	watchCtx, cancel := context.WithCancel(ctx)
	wake, stopWatch, err := db.WatchDataVersionWithSeam(watchCtx, beforeBaseline)
	if err != nil {
		cancel()
		release()
		return nil, nil, err
	}
	b.watchActive.Add(1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer b.watchActive.Add(-1)
		// The tenant-pool reference is released exactly when the probe
		// goroutine exits: an explicit stop, a canceled context or a failed
		// query (the 30s fallback then takes over) all land here.
		defer release()
		for {
			select {
			case <-watchCtx.Done():
				return
			case _, ok := <-wake:
				if !ok {
					return
				}
				signal()
			}
		}
	}()
	var once sync.Once
	stop := func() {
		once.Do(func() {
			cancel()
			stopWatch()
			// Wait for the fanout goroutine so a stopped probe cannot publish
			// after the handle is released.
			<-done
		})
	}
	return stop, done, nil
}

// activeWatches is the test/evidence seam for the probe goroutines.
func (b *sqliteBackend) activeWatches() int32 { return b.watchActive.Load() }
