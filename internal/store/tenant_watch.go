package store

// Cross-process session-event wakeups for the embedded SQLite profile.
//
// A commit made by another process (an overlapping upgrade, the CLI, an
// external writer) never reaches this process's in-memory session bus, so an
// open SSE stream would wait for its 30s fallback scan. SQLite's
// PRAGMA data_version is the portable signal that some other connection
// committed a change to the file; sqliteadapter.WatchDataVersion turns it into
// a coalescing channel.
//
// The probes are reference-counted per tenant, not per session: one probe per
// open tenant file is enough, because a data_version change names no session.
// The first SubscribeSessionEvents starts it, later subscribers share it, and
// the last cancel stops it and releases the tenant handle the probe held. That
// reference keeps the file out of the tenant LRU's eviction target set for as
// long as an SSE stream depends on it. A tenant whose probe cannot start (for
// example, its file cannot be opened) falls back to the SSE handler's 30s
// safety scan; the subscription itself is unaffected.

import (
	"context"
	"log/slog"
	"sync"

	"github.com/google/uuid"
)

// tenantEventWatch is one running cross-process probe and the number of live
// session subscribers depending on it. stop is nil when the probe could not be
// started; the entry still counts subscribers so a failed start is logged once
// per subscription generation instead of once per subscriber.
type tenantEventWatch struct {
	refs int
	stop func()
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
	defer s.watchMu.Unlock()
	if s.watchTenants == nil {
		s.watchTenants = make(map[uuid.UUID]*tenantEventWatch)
	}
	if w := s.watchTenants[tenantID]; w != nil {
		w.refs++
		return
	}
	w := &tenantEventWatch{refs: 1}
	ctx, cancel := context.WithCancel(context.Background())
	stop, err := s.sqlite.watchTenantEvents(ctx, tenantID, func() {
		s.PublishTenantEvent(tenantID)
	})
	if err != nil {
		cancel()
		// One line per failed start, not per subscriber: delivery continues
		// through the SSE handler's 30s fallback scan.
		slog.Default().Warn("session event cross-process watcher unavailable; SSE keeps the 30s fallback scan",
			"tenant_id", tenantID, "err", err)
		s.watchTenants[tenantID] = w
		return
	}
	w.stop = func() {
		cancel()
		stop()
	}
	s.watchTenants[tenantID] = w
}

// releaseTenantWatch drops one subscriber reference. The last one stops the
// probe and releases the tenant handle it held.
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
	s.watchMu.Unlock()
	if w.stop != nil {
		w.stop()
	}
}

// stopTenantWatches stops every probe this Store started. Close calls it before
// the backend closes its pools; a probe's connection pool and tenant-handle
// reference are released here, not by the backend close.
func (s *Store) stopTenantWatches() {
	if s == nil {
		return
	}
	s.watchMu.Lock()
	watches := s.watchTenants
	s.watchTenants = nil
	s.watchMu.Unlock()
	for _, w := range watches {
		if w.stop != nil {
			w.stop()
		}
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
func (b *sqliteBackend) watchTenantEvents(ctx context.Context, tenantID uuid.UUID, signal func()) (func(), error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	watchCtx, cancel := context.WithCancel(ctx)
	wake, stopWatch, err := db.WatchDataVersion(watchCtx)
	if err != nil {
		cancel()
		release()
		return nil, err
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
	return stop, nil
}

// activeWatches is the test/evidence seam for the probe goroutines.
func (b *sqliteBackend) activeWatches() int32 { return b.watchActive.Load() }
