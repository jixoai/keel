//go:build sqlite

package store

// In-process write coordination in front of SQLite's writer lock.
//
// SQLite has exactly one writer per database file. The adapter's busy_timeout
// makes a competing caller wait inside SQLite and eventually return
// ErrTransient; with enough callers that is a scheduler-visible failure mode,
// not backpressure. Because the database is embedded in this process, the
// ordering can be made explicit instead: every Store write takes a FIFO slot in
// a Go queue keyed to the file it will write, holds it across the statements or
// transaction, and releases it on every return path (including panic). Reads
// do not take a slot: they stay WAL reads that never enter SQLite's writer
// lock.
//
// Each tenant database file has its own queue, so two tenants never contend.
// The control database is a file too, so it has its own single queue keyed by
// the control file, not by a tenant: creating tenants, the first-open
// initialized/catalog update, control migrations and any Store.ControlDB()
// Exec/Begin write all serialize on it. Control work never waits on a tenant
// queue, and an already-open tenant write never waits on the control queue.
// The one exception is the first open of a tenant file: that tenant slot holder
// briefly queues for the control slot to mark the catalog row initialized. A
// stuck control transaction therefore blocks first use of a new tenant, never
// an already-open tenant. This is the only nesting, always tenant then control.
//
// The queue is not a database feature and does not change SQLite's
// single-writer rule or durability: it only moves the wait from SQLite's busy
// handler (where the waiter cannot observe context cancellation and the wait
// is bounded by busy_timeout) to a context-aware Go queue (where it can). A
// second process attached to the same files is outside the supported profile;
// the slot does not replace SQLite's cross-process writer lock, it precedes it.
//
// Waiters are granted in arrival order. A canceled waiter is removed (or, if
// it was granted concurrently, hands the slot to the next waiter), so a
// canceled caller never opens a transaction and never leaks the slot. A panic
// inside a coordinated write releases the slot through the deferred release.
// Closing the backend wakes every waiter with a typed error so shutdown cannot
// strand callers.

import (
	"container/list"
	"context"
	"errors"
	"sync"

	"github.com/google/uuid"
)

// errTenantWriteQueueClosed reports a write queued against a closed SQLite
// backend. It is only observed during shutdown (a waiter that had not been
// granted a slot yet); held transactions finish or fail on their own.
var errTenantWriteQueueClosed = errors.New("store: SQLite write queue is closed")

// writeCoordinator hands out exactly one writer slot per key. Tenant files use
// their tenant id as the key; the control file uses a single fixed key.
type writeCoordinator[K comparable] struct {
	mu     sync.Mutex
	queues map[K]*tenantWriteQueue
	closed bool
}

// tenantWriteCoordinator keys the queue by tenant database file.
type tenantWriteCoordinator = writeCoordinator[uuid.UUID]

// controlWriteCoordinator is the single queue for the control database file.
type controlWriteCoordinator = writeCoordinator[struct{}]

// tenantWriteQueue is one file's FIFO. held is true from the moment a caller
// receives a slot until it releases it; waiters are ordered front to back.
type tenantWriteQueue struct {
	held    bool
	waiters list.List
}

// tenantWriteWaiter is one queued caller. ready is closed exactly once, either
// when the slot is granted (err == nil) or when the backend closes (err != nil).
type tenantWriteWaiter struct {
	ready   chan struct{}
	elem    *list.Element
	granted bool
	err     error
}

func newTenantWriteCoordinator() *tenantWriteCoordinator {
	return &writeCoordinator[uuid.UUID]{queues: make(map[uuid.UUID]*tenantWriteQueue)}
}

func newControlWriteCoordinator() *controlWriteCoordinator {
	return &writeCoordinator[struct{}]{queues: make(map[struct{}]*tenantWriteQueue)}
}

// acquire takes the key's writer slot. The returned release is idempotent and
// must be called after the statements or transaction end (commit, rollback or
// close). While queued it waits on ctx; cancellation returns ctx.Err without
// writing and without leaving the caller in the queue.
func (c *writeCoordinator[K]) acquire(ctx context.Context, key K) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, errTenantWriteQueueClosed
	}
	q := c.queues[key]
	if q == nil {
		q = &tenantWriteQueue{}
		c.queues[key] = q
	}
	if !q.held {
		q.held = true
		c.mu.Unlock()
		return c.releaseFunc(key), nil
	}
	w := &tenantWriteWaiter{ready: make(chan struct{})}
	w.elem = q.waiters.PushBack(w)
	c.mu.Unlock()

	select {
	case <-w.ready:
		// The channel close happens-before this receive, so err and granted are
		// visible without the mutex.
		if w.err != nil {
			return nil, w.err
		}
		if err := ctx.Err(); err != nil {
			// Cancellation lost the race with the grant (select chose ready).
			// Hand the slot to the next waiter instead of writing on a canceled
			// context.
			c.release(key)
			return nil, err
		}
		return c.releaseFunc(key), nil
	case <-ctx.Done():
		c.mu.Lock()
		if w.granted {
			// The grant and the cancellation raced; the slot is ours, so pass
			// it on rather than stranding it.
			c.mu.Unlock()
			c.release(key)
			return nil, ctx.Err()
		}
		if w.elem != nil {
			q.waiters.Remove(w.elem)
			w.elem = nil
		}
		c.mu.Unlock()
		return nil, ctx.Err()
	}
}

// release grants the slot to the oldest waiter (if any) or frees the queue.
// A release for an unknown/closed key is a no-op: the backend may close while
// a transaction is still being finalized.
func (c *writeCoordinator[K]) release(key K) {
	c.mu.Lock()
	defer c.mu.Unlock()
	q := c.queues[key]
	if q == nil || !q.held {
		return
	}
	e := q.waiters.Front()
	if e == nil {
		q.held = false
		return
	}
	q.waiters.Remove(e)
	w := e.Value.(*tenantWriteWaiter)
	w.elem = nil
	w.granted = true
	close(w.ready)
	// q.held stays true: the granted waiter now owns the slot.
}

func (c *writeCoordinator[K]) releaseFunc(key K) func() {
	var once sync.Once
	return func() {
		once.Do(func() { c.release(key) })
	}
}

// close wakes every queued caller with errTenantWriteQueueClosed and forgets
// the queues. Held transactions are unaffected; their later release is a
// no-op. acquire after close fails closed.
func (c *writeCoordinator[K]) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.closed = true
	for _, q := range c.queues {
		for e := q.waiters.Front(); e != nil; e = e.Next() {
			w := e.Value.(*tenantWriteWaiter)
			w.err = errTenantWriteQueueClosed
			w.elem = nil
			close(w.ready)
		}
		q.waiters.Init()
	}
	c.queues = make(map[K]*tenantWriteQueue)
}

// waiters reports the key's queue depth (test/evidence seam).
func (c *writeCoordinator[K]) waiters(key K) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if q := c.queues[key]; q != nil {
		return q.waiters.Len()
	}
	return 0
}

// held reports whether the key's slot is currently taken (test/evidence seam;
// it does not distinguish an active transaction from a granted waiter that has
// not yet started its transaction).
func (c *writeCoordinator[K]) held(key K) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if q := c.queues[key]; q != nil {
		return q.held
	}
	return false
}
