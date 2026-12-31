package store

// Cross-process identity invalidation for the embedded SQLite profile.
//
// Identity rows (accounts, roles, profiles, Bots, TeamBots, permission groups,
// grants, sessions, projects, sandboxes) live in the tenant's database file,
// not in the control file. The HTTP handlers publish an in-process invalidation
// fact after a successful write, but a commit made by another process never
// reaches this process's hub, so GET /v1/identity/events stays silent until the
// page is reloaded.
//
// The identity stream therefore runs its own liustack cdc/queue Follow watcher
// over the tenant file's identity tables (identityCDCTables, cdc_watch.go):
// cdc.Watch installs AFTER INSERT/UPDATE/DELETE triggers in the same
// transaction as each row write, queue.Follow delivers every committed change
// to every process (same-process commits wake through the driver's per-file
// signal, other processes within the driver's ~0.1s poller). The change names
// the table (`cdc:<table>`), not a row the client should render: the stream
// emits the coarse `all` invalidation fact and the client re-reads the
// projections it already loaded. A rolled-back write leaves no trigger message
// and no wake.
//
// The watch set is the 24 projection tables the client re-reads on `all`
// (identityCDCTables). It is NOT the whole tenant file: the old PRAGMA
// data_version probe was a whole-file signal, while tables such as devices,
// model_settings, notification_devices, plugin_state/config, mcp_app_contexts,
// auth_events and blobs are outside the set (their UI reads are not on the
// identity stream; design.md §3.1 of keel-liustack-sqlite-only).
//
// The watcher is reference-counted per tenant: the first identity subscriber
// starts it, the last cancel stops it. It holds a tenant-pool reference while
// it runs so the LRU cannot evict the file, and Store.Close stops every watcher
// before closing the backend. The lifecycle mirrors the session cdc watcher
// (cdc_watch.go): a failed start retries with bounded backoff, a dead watcher
// is replaced for the live subscribers, and the start/recovery emits one
// coarse wake covering the startup baseline window and any outage.
//
// The old PRAGMA data_version probe (tenant_watch.go's predecessor,
// sqliteadapter.WatchDataVersion) is removed: cdc/queue is the single change
// notification channel and the probe is no longer a documented exception.

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/liustack/sqlite/queue"
)

// tenantIdentityWatch is one per-tenant identity cdc/queue watcher and its live
// subscriber count. refs keep one watcher per tenant; a failed start retries
// with bounded backoff; an abandoned start is stopped without waking a newer
// subscriber; dead marks an entry whose watcher exited (a Follow error, closed
// handle) and is removed so no later subscriber shares it.
type tenantIdentityWatch struct {
	refs     int
	stop     func()
	stopped  bool
	dead     bool
	retry    bool
	attempts int
	startGen int
}

// maxIdentityWatchAttempts bounds the identity watcher's startup retry chain.
const maxIdentityWatchAttempts = 5

// identityWatchRetryDelay is the bounded backoff before a failed start is
// re-attempted: 100ms, 200ms, 400ms, 800ms.
func identityWatchRetryDelay(attempt int) time.Duration {
	return 100 * time.Millisecond * time.Duration(1<<uint(attempt-1))
}

// identityWatchRetrySleep is the test/evidence seam for the retry backoff.
func (s *Store) identityWatchRetrySleep(attempt int) {
	s.watchMu.Lock()
	hook := s.retrySleep
	s.watchMu.Unlock()
	if hook != nil {
		hook(attempt)
		return
	}
	time.Sleep(identityWatchRetryDelay(attempt))
}

// retainTenantWatch adds one identity subscriber reference to the tenant's cdc
// watcher, starting it on the first reference. It runs outside watchMu when
// the start may cold-open the tenant file.
func (s *Store) retainTenantWatch(tenantID uuid.UUID) {
	if s == nil || s.sqlite == nil || tenantID == uuid.Nil {
		return
	}
	s.watchMu.Lock()
	if s.watchTenants == nil {
		s.watchTenants = make(map[uuid.UUID]*tenantIdentityWatch)
	}
	if w := s.watchTenants[tenantID]; w != nil && !w.dead {
		w.refs++
		s.watchMu.Unlock()
		return
	}
	w := &tenantIdentityWatch{refs: 1}
	s.watchTenants[tenantID] = w
	s.watchMu.Unlock()
	s.startIdentityWatch(tenantID, w)
}

// startIdentityWatch runs one identity watcher start attempt. Starting can
// cold-open the tenant file (migration + bounded busy retries); it must not
// hold watchMu, so other tenants' subscribe/cancel and Store.Close stay
// responsive.
func (s *Store) startIdentityWatch(tenantID uuid.UUID, w *tenantIdentityWatch) {
	ctx, cancel := context.WithCancel(context.Background())
	stop, done, err := s.sqlite.watchTenantIdentityCDC(ctx, tenantID, func() {
		s.PublishTenantIdentityEvent(tenantID)
	})
	if err == nil {
		err = s.consumeIdentityWatchFailure(tenantID)
		if err != nil {
			cancel()
			if stop != nil {
				stop()
			}
			stop, done = nil, nil
		}
	}
	if err != nil {
		cancel()
		closed := errors.Is(err, errTenantPoolClosed)
		if closed {
			slog.Default().Debug("identity event cdc watcher not started: store closed", "tenant_id", tenantID)
		} else {
			slog.Default().Warn("identity event cdc watcher unavailable; retrying with backoff",
				"tenant_id", tenantID, "err", err)
		}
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
			go s.retryIdentityWatch(tenantID, w, attempt, gen)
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
	if w.retry {
		w.retry = false
	}
	s.watchMu.Unlock()
	if abandoned {
		// Nobody is waiting on this watcher: the last subscriber canceled (or
		// the Store closed) while the start was in flight. Stopping it must not
		// publish an extra `all` beyond the newer subscriber's own start.
		stopWatch()
		return
	}
	// The watcher started at the position queue.Last gave after cdc.Watch. A
	// commit made between the subscriber's own read and that baseline produces
	// no Follow message, so the start publishes one coarse identity wake: every
	// loaded projection re-reads. A recovered watcher also needs this wake to
	// cover writes made while no watcher ran.
	s.PublishTenantIdentityEvent(tenantID)
	if done == nil {
		return
	}
	go func() {
		<-done
		s.identityWatchExited(tenantID, w)
	}()
}

// consumeIdentityWatchFailure is the test seam for a failed start: a queued
// error is returned once (production leaves failWatch nil).
func (s *Store) consumeIdentityWatchFailure(tenantID uuid.UUID) error {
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

// retryIdentityWatch re-attempts a failed watcher start after bounded backoff.
func (s *Store) retryIdentityWatch(tenantID uuid.UUID, w *tenantIdentityWatch, attempt, gen int) {
	s.identityWatchRetrySleep(attempt)
	s.watchMu.Lock()
	current := s.watchTenants[tenantID]
	if current != w || w.stopped || w.startGen != gen || w.stop != nil {
		s.watchMu.Unlock()
		return
	}
	if attempt >= maxIdentityWatchAttempts {
		w.dead = true
		delete(s.watchTenants, tenantID)
		s.watchMu.Unlock()
		slog.Default().Warn("identity event cdc watcher gave up after bounded retries; a later subscription restarts it",
			"tenant_id", tenantID, "attempts", attempt)
		return
	}
	s.watchMu.Unlock()
	s.startIdentityWatch(tenantID, w)
}

// identityWatchExited removes a watcher entry after its Follow goroutine
// exited. While subscribers remain, a replacement watcher starts for them so
// their existing wake channels recover without a reconnect.
func (s *Store) identityWatchExited(tenantID uuid.UUID, w *tenantIdentityWatch) {
	s.watchMu.Lock()
	if s.watchTenants[tenantID] != w {
		s.watchMu.Unlock()
		return
	}
	refs := w.refs
	w.dead = true
	delete(s.watchTenants, tenantID)
	var next *tenantIdentityWatch
	if refs > 0 && !w.stopped {
		next = &tenantIdentityWatch{refs: refs}
		s.watchTenants[tenantID] = next
	}
	s.watchMu.Unlock()
	if next != nil {
		s.startIdentityWatch(tenantID, next)
	}
}

// releaseTenantWatch drops one identity subscriber reference. The last one
// stops the watcher and releases the tenant handle it held.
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

// stopTenantWatches stops every identity watcher this Store started. Close
// calls it before the backend closes its pools.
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

// watchTenantCount is the test/evidence seam for the identity watcher entries.
func (s *Store) watchTenantCount() int {
	s.watchMu.Lock()
	defer s.watchMu.Unlock()
	return len(s.watchTenants)
}

// watchTenantIdentityCDC starts one per-tenant identity cdc/queue watcher over
// identityCDCTables. onWakes is the coarse identity signal for a change, a gap,
// changes lost or a recovery.
func (b *sqliteBackend) watchTenantIdentityCDC(ctx context.Context, tenantID uuid.UUID, onWakes func()) (func(), <-chan struct{}, error) {
	return b.watchTenantCDC(ctx, tenantID, identityCDCTables, &b.identityCDCActive, b.beforeIdentityCDCLast,
		func(*queue.Message) {
			// Every identity table write is a coarse invalidation: the client
			// re-reads the projections it already loaded through their
			// ordinary authorized routes (one coalesced `all` frame per second
			// per connection at the edge).
			onWakes()
		},
		onWakes)
}

// identityCDCActiveWatches is the test/evidence seam for the identity watcher
// goroutines.
func (b *sqliteBackend) identityCDCActiveWatches() int32 { return b.identityCDCActive.Load() }
