package store

// Session-event wakeups via liustack/sqlite cdc + queue.Follow.
//
// Every append to a tenant file's `events` table fires a cdc trigger installed
// by cdc.Watch(ctx, db, "events"), which writes one queue message in the same
// transaction as the row. A rolled-back transaction leaves no change message;
// a committed write always does. Each process follows the queue with
// queue.Follow (NOT queue.Consume): Consume fans a change out to exactly one
// subscriber/process, while SSE requires every serve process to receive every
// change so it can push to its own browsers. Follow reads every retained message
// in commit order; same-process commits wake it through the driver's per-file
// write signal, and another process's commits arrive through the driver's
// ~0.1s cross-process poller.
//
// The cdc/queue SQL needs DDL and a connection without the tenant guard
// authorizer, so each per-tenant watcher opens its own dedicated handle via
// sqliteadapter.OpenCDC (never handed to Store callbacks). The watcher keeps a
// reference on the tenant LRU handle so the file cannot be evicted or closed
// underneath the Follow goroutine, and Store.Close stops every watcher before
// closing the backend.
//
// Routing: cdc changes carry the events primary key (tenant_id, session_id,
// seq). Each message wakes only the subscribers of that session (capacity-1
// coalescing channels). cdc.ErrChangesLost (triggers were dropped and rebuilt,
// e.g. after a migration) and queue.ErrGap (reader fell behind Retain or the
// file was restored) wake every subscriber of the tenant, a coarse signal that
// makes each handler re-read the durable event ledger. The same coarse wake
// covers the startup window (a commit between subscriber registration and
// queue.Last) and every watcher recovery.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/liustack/sqlite/cdc"
	"github.com/liustack/sqlite/queue"

	"github.com/jixoai/keel/internal/store/sqliteadapter"
)

type sessionEventSub struct {
	ch chan struct{}
}

func sessionEventKey(tenantID, sessionID uuid.UUID) string {
	return tenantID.String() + ":" + sessionID.String()
}

// SubscribeSessionEvents returns a coalescing wakeup channel for one session.
// The channel has capacity 1: subscribers only need to know that more events
// may be available. The first subscriber for a tenant starts the tenant file's
// cdc/queue watcher; the last cancel stops it.
func (s *Store) SubscribeSessionEvents(tenantID, sessionID uuid.UUID) (<-chan struct{}, func()) {
	sub := &sessionEventSub{ch: make(chan struct{}, 1)}
	if s == nil || s.sqlite == nil || tenantID == uuid.Nil || sessionID == uuid.Nil {
		return sub.ch, func() {}
	}
	key := sessionEventKey(tenantID, sessionID)
	s.sessionMu.Lock()
	if s.sessionSubs == nil {
		s.sessionSubs = make(map[string]map[*sessionEventSub]struct{})
	}
	if s.sessionSubs[key] == nil {
		s.sessionSubs[key] = make(map[*sessionEventSub]struct{})
	}
	s.sessionSubs[key][sub] = struct{}{}
	s.sessionMu.Unlock()
	// Register before starting the watcher: the startup coarse wake may fire
	// immediately and must reach this subscriber.
	s.retainSessionCDCWatch(tenantID)
	var once sync.Once
	cancel := func() {
		once.Do(func() {
			s.sessionMu.Lock()
			delete(s.sessionSubs[key], sub)
			if len(s.sessionSubs[key]) == 0 {
				delete(s.sessionSubs, key)
			}
			s.sessionMu.Unlock()
			s.releaseSessionCDCWatch(tenantID)
		})
	}
	return sub.ch, cancel
}

// wakeSessionSubscribers wakes the subscribers of the listed sessions under
// one tenant. Non-blocking; safe from the Follow callback goroutine.
func (s *Store) wakeSessionSubscribers(tenantID uuid.UUID, sessions []uuid.UUID) {
	if s == nil || tenantID == uuid.Nil || len(sessions) == 0 {
		return
	}
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	prefix := tenantID.String() + ":"
	for _, sessionID := range sessions {
		for sub := range s.sessionSubs[prefix+sessionID.String()] {
			select {
			case sub.ch <- struct{}{}:
			default:
			}
		}
	}
}

// wakeTenantSessionSubscribers wakes every session subscriber under one tenant
// with the coarse "re-read the log" signal.
func (s *Store) wakeTenantSessionSubscribers(tenantID uuid.UUID) {
	if s == nil || tenantID == uuid.Nil {
		return
	}
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	prefix := tenantID.String() + ":"
	for key, subs := range s.sessionSubs {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		for sub := range subs {
			select {
			case sub.ch <- struct{}{}:
			default:
			}
		}
	}
}

// tenantSessionCDCWatch is one per-tenant cdc/queue watcher and its live
// subscriber count. Its lifecycle mirrors the identity probe's: refs keep one
// watcher per tenant, a failed start retries with bounded backoff, and an
// abandoned start is stopped without waking a newer subscriber.
type tenantSessionCDCWatch struct {
	refs     int
	stop     func()
	stopped  bool
	dead     bool
	retry    bool
	attempts int
	startGen int
}

const maxCDCWatchAttempts = 5

func cdcWatchRetryDelay(attempt int) time.Duration {
	return 100 * time.Millisecond * time.Duration(1<<uint(attempt-1))
}

func (s *Store) cdcWatchRetrySleep(attempt int) {
	s.cdcMu.Lock()
	hook := s.cdcRetrySleep
	s.cdcMu.Unlock()
	if hook != nil {
		hook(attempt)
		return
	}
	time.Sleep(cdcWatchRetryDelay(attempt))
}

// retainSessionCDCWatch adds one subscriber reference to the tenant's cdc
// watcher, starting it on the first reference. It runs outside cdcMu when the
// start may cold-open the tenant file.
func (s *Store) retainSessionCDCWatch(tenantID uuid.UUID) {
	if s == nil || s.sqlite == nil || tenantID == uuid.Nil {
		return
	}
	s.cdcMu.Lock()
	if s.cdcWatches == nil {
		s.cdcWatches = make(map[uuid.UUID]*tenantSessionCDCWatch)
	}
	if w := s.cdcWatches[tenantID]; w != nil && !w.dead {
		w.refs++
		s.cdcMu.Unlock()
		return
	}
	w := &tenantSessionCDCWatch{refs: 1}
	s.cdcWatches[tenantID] = w
	s.cdcMu.Unlock()
	s.startCDCTenantWatch(tenantID, w)
}

// startCDCTenantWatch runs one watcher start attempt. Starting can cold-open
// the tenant file (migration + bounded busy retries); it must not hold cdcMu,
// so other tenants' subscribe/cancel and Store.Close stay responsive.
func (s *Store) startCDCTenantWatch(tenantID uuid.UUID, w *tenantSessionCDCWatch) {
	ctx, cancel := context.WithCancel(context.Background())
	onWake := func(all bool, sessions []uuid.UUID) {
		if all {
			s.wakeTenantSessionSubscribers(tenantID)
			return
		}
		s.wakeSessionSubscribers(tenantID, sessions)
	}
	stop, done, err := s.sqlite.watchTenantSessionCDC(ctx, tenantID, onWake)
	if err == nil {
		err = s.consumeCDCFailure(tenantID)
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
			slog.Default().Debug("session event cdc watcher not started: store closed", "tenant_id", tenantID)
		} else {
			slog.Default().Warn("session event cdc watcher unavailable; retrying with backoff",
				"tenant_id", tenantID, "err", err)
		}
		if !closed {
			s.cdcMu.Lock()
			if s.cdcWatches[tenantID] != w {
				s.cdcMu.Unlock()
				return
			}
			w.retry = true
			w.attempts++
			attempt := w.attempts
			gen := w.startGen + 1
			w.startGen = gen
			stopped := w.stopped
			s.cdcMu.Unlock()
			if stopped {
				return
			}
			go s.retryCDCTenantWatch(tenantID, w, attempt, gen)
		}
		return
	}
	stopWatch := func() {
		cancel()
		if stop != nil {
			stop()
		}
	}
	s.cdcMu.Lock()
	w.stop = stopWatch
	abandoned := w.stopped
	if w.retry {
		w.retry = false
	}
	s.cdcMu.Unlock()
	if abandoned {
		stopWatch()
		return
	}
	// The watcher started at the position q.Last gave after cdc.Watch. A commit
	// made between the subscriber's own read and that baseline produces no
	// Follow message, so the start publishes one coarse wake: every handler
	// re-reads its durable rows. A recovered watcher also needs this wake to
	// cover writes made while no watcher ran.
	s.wakeTenantSessionSubscribers(tenantID)
	if done == nil {
		return
	}
	go func() {
		<-done
		s.cdcWatchExited(tenantID, w)
	}()
}

func (s *Store) consumeCDCFailure(tenantID uuid.UUID) error {
	s.cdcMu.Lock()
	defer s.cdcMu.Unlock()
	if s.cdcFail == nil {
		return nil
	}
	err, ok := s.cdcFail[tenantID]
	if !ok {
		return nil
	}
	delete(s.cdcFail, tenantID)
	return err
}

func (s *Store) retryCDCTenantWatch(tenantID uuid.UUID, w *tenantSessionCDCWatch, attempt, gen int) {
	s.cdcWatchRetrySleep(attempt)
	s.cdcMu.Lock()
	current := s.cdcWatches[tenantID]
	if current != w || w.stopped || w.startGen != gen || w.stop != nil {
		s.cdcMu.Unlock()
		return
	}
	if attempt >= maxCDCWatchAttempts {
		w.dead = true
		delete(s.cdcWatches, tenantID)
		s.cdcMu.Unlock()
		slog.Default().Warn("session event cdc watcher gave up after bounded retries; a later subscription restarts it",
			"tenant_id", tenantID, "attempts", attempt)
		return
	}
	s.cdcMu.Unlock()
	s.startCDCTenantWatch(tenantID, w)
}

func (s *Store) cdcWatchExited(tenantID uuid.UUID, w *tenantSessionCDCWatch) {
	s.cdcMu.Lock()
	if s.cdcWatches[tenantID] != w {
		s.cdcMu.Unlock()
		return
	}
	refs := w.refs
	w.dead = true
	delete(s.cdcWatches, tenantID)
	var next *tenantSessionCDCWatch
	if refs > 0 && !w.stopped {
		next = &tenantSessionCDCWatch{refs: refs}
		s.cdcWatches[tenantID] = next
	}
	s.cdcMu.Unlock()
	if next != nil {
		s.startCDCTenantWatch(tenantID, next)
	}
}

func (s *Store) releaseSessionCDCWatch(tenantID uuid.UUID) {
	if s == nil || s.sqlite == nil || tenantID == uuid.Nil {
		return
	}
	s.cdcMu.Lock()
	w := s.cdcWatches[tenantID]
	if w == nil {
		s.cdcMu.Unlock()
		return
	}
	w.refs--
	if w.refs > 0 {
		s.cdcMu.Unlock()
		return
	}
	delete(s.cdcWatches, tenantID)
	w.stopped = true
	stop := w.stop
	s.cdcMu.Unlock()
	if stop != nil {
		stop()
	}
}

func (s *Store) stopSessionCDCWatches() {
	if s == nil {
		return
	}
	s.cdcMu.Lock()
	watches := s.cdcWatches
	s.cdcWatches = nil
	stops := make([]func(), 0, len(watches))
	for _, w := range watches {
		w.stopped = true
		if w.stop != nil {
			stops = append(stops, w.stop)
		}
	}
	s.cdcMu.Unlock()
	for _, stop := range stops {
		stop()
	}
}

func (s *Store) sessionCDCWatchCount() int {
	s.cdcMu.Lock()
	defer s.cdcMu.Unlock()
	return len(s.cdcWatches)
}

// sessionCDCTables is the session SSE cdc watch set: the events table only.
// The triggers carry only the primary key columns (no options); every process
// must pass the same options for a table, because the last cdc.Watch wins.
var sessionCDCTables = []cdcTableSpec{{table: "events"}}

// identityCDCTables is the identity SSE cdc watch set: every tenant-file table
// whose write invalidates one of the identity projections (accounts,
// permissions, bots, teams, sessions). Each table's cdc triggers write one
// queue message per committed row change in the same transaction; every
// message wakes the tenant's identity subscribers with the coarse `all` fact
// (the queue name `cdc:<table>` is not routed to a per-projection kind here:
// the client re-reads every loaded projection on `all`). The sessions table is
// the hottest writer: every event append updates the session row
// (next_seq/updated_at) in the same transaction, so a cross-process event
// append wakes the session-list projection exactly as the old file probe did.
// The set is intentionally limited to these projection tables: devices,
// sandboxes, model_settings, notification_devices, plugin_state/config/
// dependency, mcp_app_contexts, groups, blobs/resource_blobs and auth_events
// are not watched across processes (their UI reads refresh in-process or on
// open; see design.md §3.1).
// events is watched by sessionCDCTables (the per-session SSE watcher); the
// identity watcher watches only the identity tables, so its Unwatch on the last
// identity subscriber never drops the events triggers the session watcher
// needs (and vice versa).
var identityCDCTables = []cdcTableSpec{
	{table: "accounts"},
	{table: "account_api_keys"},
	{table: "auth_sessions"},
	{table: "roles"},
	{table: "profiles"},
	{table: "permission_groups"},
	{table: "permission_group_members"},
	{table: "permission_group_grants"},
	{table: "permission_grants"},
	{table: "permission_policies"},
	{table: "bots"},
	{table: "bot_api_keys"},
	{table: "bot_sandboxes"},
	{table: "team_bots"},
	{table: "resource_relations"},
	{table: "sessions"},
	{table: "session_checkpoint_policies"},
	{table: "projects"},
	{table: "project_members"},
	{table: "project_sessions"},
	{table: "session_pins"},
	{table: "pin_sort_state"},
	{table: "project_sandboxes"},
	{table: "session_sandboxes"},
}

// routeCDCMessage decodes one cdc change and wakes the matching session (or
// all sessions of the tenant for anything ambiguous/lost).
func routeCDCMessage(m *queue.Message, tenantID uuid.UUID, onWake func(all bool, sessions []uuid.UUID)) {
	change, err := cdc.Decode(m)
	if err != nil {
		onWake(true, nil)
		return
	}
	row := change.New
	if len(row) == 0 {
		row = change.Old
	}
	if len(row) == 0 {
		onWake(true, nil)
		return
	}
	var key struct {
		TenantID  string `json:"tenant_id"`
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(row, &key); err != nil {
		onWake(true, nil)
		return
	}
	if key.TenantID != "" && !strings.EqualFold(key.TenantID, tenantID.String()) {
		onWake(true, nil)
		return
	}
	sessionID, err := uuid.Parse(key.SessionID)
	if err != nil {
		onWake(true, nil)
		return
	}
	onWake(false, []uuid.UUID{sessionID})
}

// cdcTableSpec is one watched table and the cdc options its triggers carry.
// Every process must pass the same options for a table (the last cdc.Watch
// wins and rewrites the triggers in place).
type cdcTableSpec struct {
	table string
	opts  []cdc.Option
}

// watchTenantCDC starts one per-tenant watcher over tables: it acquires a
// tenant-pool reference (so the LRU cannot evict the file while subscribers
// depend on it), holds the shared cdc lock, opens a dedicated no-authorizer
// CDC handle, runs cdc.Watch for every table + queue.Last, then follows all
// their queues with queue.Follow. onMessage sees every change message (in
// commit order); onWakes is the coarse "re-read durable rows" signal for
// ErrGap, ErrChangesLost, a lost/renamed table, a closed handle and recovery.
// The returned stop cancels Follow and waits for cleanup; done closes when the
// goroutine exits. The goroutine recovers internally with bounded backoff.
func (b *sqliteBackend) watchTenantCDC(ctx context.Context, tenantID uuid.UUID, tables []cdcTableSpec, counter *atomic.Int32, beforeLast func(), onMessage func(*queue.Message), onWakes func()) (func(), <-chan struct{}, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return nil, nil, err
	}
	// Hold a shared lock on the tenant's cdc sidecar for the watcher's
	// lifetime. Store.Open's orphan cleanup tries an exclusive lock, so it can
	// tell this live watcher from a dead process's leftover triggers.
	lockPath, lockErr := b.tenantCDCLockPath(ctx, tenantID)
	if lockErr != nil {
		release()
		return nil, nil, lockErr
	}
	watchLock, lockErr := acquireCDCTenantWatchLock(ctx, lockPath)
	if lockErr != nil {
		release()
		return nil, nil, lockErr
	}
	cdcDB, err := db.OpenCDC(ctx)
	if err != nil {
		watchLock.release()
		release()
		return nil, nil, err
	}
	openQueues := func(handle *sql.DB) ([]*queue.Queue, queue.Pos, error) {
		queues := make([]*queue.Queue, 0, len(tables))
		for _, spec := range tables {
			q, watchErr := cdc.Watch(ctx, handle, spec.table, spec.opts...)
			if watchErr != nil {
				unwatchTenantCDC(ctx, db, handle, tables)
				return nil, queue.Pos{}, watchErr
			}
			queues = append(queues, q)
		}
		if beforeLast != nil {
			beforeLast()
		}
		pos, lastErr := queue.Last(ctx, queues...)
		if lastErr != nil {
			// cdc.Watch installed the triggers; without a live watcher they
			// would keep writing _liustack_queue rows forever, so drop them
			// before returning the failed start.
			unwatchTenantCDC(ctx, db, handle, tables)
			return nil, queue.Pos{}, lastErr
		}
		return queues, pos, nil
	}
	queues, pos, err := openQueues(cdcDB)
	if err != nil {
		_ = cdcDB.Close()
		watchLock.release()
		release()
		return nil, nil, err
	}
	watchCtx, cancel := context.WithCancel(ctx)
	counter.Add(1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer counter.Add(-1)
		defer release()
		currentDB := cdcDB
		currentQueues := queues
		currentPos := pos
		defer func() {
			// The last subscriber left (or the Store is closing): cdc.Watch's
			// triggers would keep appending to _liustack_queue with no reader
			// and no Follow cleanup to trim it. Unwatch drops the triggers and
			// deletes the queue's changes; a fresh subscription (or another
			// process's follower, which recovers from ErrStopped by re-watching)
			// installs them again. Run before closing the handle, and release the
			// shared watch lock only after the Unwatch finished so an open-time
			// cleanup cannot interleave with it.
			//
			// Pass db, not nil: after a terminal Follow error currentDB is nil
			// (the handle was closed before the recovery backoff), so the writer
			// must open a fresh CDC handle to drop the triggers. Without the
			// adapter the cleanup would be a no-op and the triggers would keep
			// writing _liustack_queue rows forever (review P1).
			unwatchTenantCDC(context.Background(), db, currentDB, tables)
			if currentDB != nil {
				_ = currentDB.Close()
			}
			watchLock.release()
		}()
		waitRetry := func(d time.Duration) bool {
			timer := time.NewTimer(d)
			defer timer.Stop()
			select {
			case <-watchCtx.Done():
				return false
			case <-timer.C:
				return true
			}
		}
		for {
			followErr := queue.Follow(watchCtx, currentPos, func(ms []*queue.Message, next queue.Pos) error {
				currentPos = next
				for _, m := range ms {
					onMessage(m)
				}
				return nil
			}, currentQueues...)
			if watchCtx.Err() != nil {
				return
			}
			if errors.Is(followErr, queue.ErrGap) {
				onWakes()
				if nextPos, lastErr := queue.Last(watchCtx, currentQueues...); lastErr == nil {
					currentPos = nextPos
					continue
				}
			}
			// Terminal Follow error: table absent/renamed, queue stopped, handle
			// closed, or a database failure. Wake all subscribers (the durable
			// rows are the truth), then reconnect with bounded backoff.
			onWakes()
			if currentDB != nil {
				_ = currentDB.Close()
				currentDB = nil
			}
			currentQueues = nil
			if hook := b.beforeCDCRecoveryRetry; hook != nil {
				hook()
			}
			attempt := 1
			for watchCtx.Err() == nil && currentQueues == nil {
				if !waitRetry(cdcWatchRetryDelay(attempt)) {
					return
				}
				nextDB, openErr := db.OpenCDC(watchCtx)
				if openErr == nil {
					nextQueues, nextPos, watchErr := openQueues(nextDB)
					if watchErr == nil {
						currentDB, currentQueues, currentPos = nextDB, nextQueues, nextPos
						break
					}
					_ = nextDB.Close()
				}
				if attempt < maxCDCWatchAttempts {
					attempt++
				}
			}
			if watchCtx.Err() != nil {
				return
			}
			// Recovered: cover the outage window for every subscriber.
			onWakes()
		}
	}()
	var once sync.Once
	stop := func() {
		once.Do(func() {
			cancel()
			<-done
		})
	}
	return stop, done, nil
}

// watchTenantSessionCDC starts one per-tenant cdc.Watch + queue.Follow watcher
// on the events table.
func (b *sqliteBackend) watchTenantSessionCDC(ctx context.Context, tenantID uuid.UUID, onWake func(all bool, sessions []uuid.UUID)) (func(), <-chan struct{}, error) {
	return b.watchTenantCDC(ctx, tenantID, sessionCDCTables, &b.cdcActive, b.beforeCDCLast,
		func(m *queue.Message) { routeCDCMessage(m, tenantID, onWake) },
		func() { onWake(true, nil) })
}

// unwatchTenantCDC stops the cdc watches on the tenant file's tables and
// deletes their queue's retained changes. It uses a dedicated no-authorizer CDC
// handle (current when still open, else a fresh one from the adapter) and a
// bounded background context because the caller is stopping the watcher while
// watchCtx is already cancelled. An error is logged, not fatal: the next
// subscription's cdc.Watch finishes any partial Unwatch.
func unwatchTenantCDC(ctx context.Context, db *sqliteadapter.DB, current *sql.DB, tables []cdcTableSpec) {
	if db == nil {
		// A nil adapter is a programming error, never a production state: the
		// watcher's goroutine always holds the tenant's adapter (db from
		// tenantDB). Returning here would silently leak the cdc triggers and
		// leave _liustack_queue growing with no reader (review P1). Keep the
		// guard loud so a future refactor cannot turn this into a no-op again.
		panic("store: unwatchTenantCDC called without the tenant adapter")
	}
	unwatchCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	handle := current
	if handle == nil {
		// No live handle (the terminal Follow error closed it): open a fresh
		// CDC handle from the adapter on the cleanup context, never on the
		// caller's possibly-cancelled ctx.
		opened, err := db.OpenCDC(unwatchCtx)
		if err != nil {
			slog.Default().Error("cdc unwatch skipped: cannot open a CDC handle to drop triggers",
				"tables", len(tables), "err", err)
			return
		}
		defer func() { _ = opened.Close() }()
		handle = opened
	}
	for _, spec := range tables {
		if err := cdc.Unwatch(unwatchCtx, handle, spec.table); err != nil {
			slog.Default().Warn("cdc unwatch failed", "table", spec.table, "err", err)
		}
	}
}

// tenantCDCLockPath resolves the sidecar lock path for a tenant file.
func (b *sqliteBackend) tenantCDCLockPath(ctx context.Context, tenantID uuid.UUID) (string, error) {
	if b == nil || b.tenants == nil {
		return "", errTenantPoolClosed
	}
	file, _, err := b.tenants.catalogFile(ctx, tenantID)
	if err != nil {
		return "", err
	}
	return tenantCDCLockPath(filepath.Join(b.tenants.dir, file)), nil
}

// cdcActiveWatches is the test/evidence seam for the cdc watcher goroutines.
func (b *sqliteBackend) cdcActiveWatches() int32 { return b.cdcActive.Load() }

// cdcWatchCount is the in-package test seam: the number of tenant cdc watcher
// entries currently held.
func (s *Store) cdcWatchCount() int { return s.sessionCDCWatchCount() }

// CDCWatchActiveForTest reports the live cdc/queue watcher goroutine count for
// cross-package tests (internal/kernel can only observe the exported seam). It
// is evidence for lifecycle tests, never production behavior.
func (s *Store) CDCWatchActiveForTest() int32 {
	if s == nil || s.sqlite == nil {
		return 0
	}
	if b, ok := s.sqlite.(*sqliteBackend); ok {
		return b.cdcActiveWatches()
	}
	return 0
}
