//go:build sqlite

package store

// Per-tenant write coordination in front of SQLite's writer lock.
//
// SQLite has exactly one writer per database file. The adapter's busy_timeout
// makes a competing caller wait inside SQLite and eventually return
// ErrTransient; with enough callers that is a scheduler-visible failure mode,
// not backpressure. Because the database is embedded in this process, the
// ordering can be made explicit instead: the coordinated tenant write entry
// points (TenantScoped, BeginTenantTransaction/TenantTransaction and
// appendEvent) take a FIFO slot in a Go queue before BEGIN IMMEDIATE, and
// release it after Commit/Rollback/Close. Other single-statement Store writes
// still use SQLite's bounded busy_timeout until they are audited and routed.
//
// The queue is per tenant database file, so two tenants never contend. It is
// not a database feature and does not change SQLite's single-writer rule or
// durability: it only moves the wait from SQLite's busy handler (where the
// waiter cannot observe context cancellation and the wait is bounded by
// busy_timeout) to a context-aware Go queue (where it can). A second process
// attached to the same files is outside the supported profile; the slot does
// not replace SQLite's cross-process writer lock, it precedes it.
//
// Waiters are granted in arrival order. A canceled waiter is removed (or, if
// it was granted concurrently, hands the slot to the next waiter), so a
// canceled caller never opens a transaction and never leaks the slot. A panic
// inside TenantScoped releases the slot through the deferred release;
// TenantTransaction releases it from Commit/Rollback/Close. Closing the backend
// wakes every waiter with a typed error so shutdown cannot strand callers.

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
var errTenantWriteQueueClosed = errors.New("store: SQLite tenant write queue is closed")

// tenantWriteCoordinator hands out exactly one writer slot per tenant.
type tenantWriteCoordinator struct {
	mu     sync.Mutex
	queues map[uuid.UUID]*tenantWriteQueue
	closed bool
}

// tenantWriteQueue is one tenant's FIFO. held is true from the moment a caller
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
	return &tenantWriteCoordinator{queues: make(map[uuid.UUID]*tenantWriteQueue)}
}

// acquire takes the tenant's writer slot. The returned release is idempotent
// and must be called after the transaction ends (commit, rollback or close).
// While queued it waits on ctx; cancellation returns ctx.Err without starting a
// transaction and without leaving the caller in the queue.
func (c *tenantWriteCoordinator) acquire(ctx context.Context, tenantID uuid.UUID) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, errTenantWriteQueueClosed
	}
	q := c.queues[tenantID]
	if q == nil {
		q = &tenantWriteQueue{}
		c.queues[tenantID] = q
	}
	if !q.held {
		q.held = true
		c.mu.Unlock()
		return c.releaseFunc(tenantID), nil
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
			// Hand the slot to the next waiter instead of opening a transaction
			// on a canceled context.
			c.release(tenantID)
			return nil, err
		}
		return c.releaseFunc(tenantID), nil
	case <-ctx.Done():
		c.mu.Lock()
		if w.granted {
			// The grant and the cancellation raced; the slot is ours, so pass
			// it on rather than stranding it.
			c.mu.Unlock()
			c.release(tenantID)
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
// A release for an unknown/closed tenant is a no-op: the backend may close
// while a transaction is still being finalized.
func (c *tenantWriteCoordinator) release(tenantID uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	q := c.queues[tenantID]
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

func (c *tenantWriteCoordinator) releaseFunc(tenantID uuid.UUID) func() {
	var once sync.Once
	return func() {
		once.Do(func() { c.release(tenantID) })
	}
}

// close wakes every queued caller with errTenantWriteQueueClosed and forgets
// the queues. Held transactions are unaffected; their later release is a
// no-op. acquire after close fails closed.
func (c *tenantWriteCoordinator) close() {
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
	c.queues = make(map[uuid.UUID]*tenantWriteQueue)
}

// waiters reports the tenant's queue depth (test/evidence seam).
func (c *tenantWriteCoordinator) waiters(tenantID uuid.UUID) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if q := c.queues[tenantID]; q != nil {
		return q.waiters.Len()
	}
	return 0
}

// held reports whether the tenant's slot is currently taken (test/evidence
// seam; it does not distinguish an active transaction from a granted waiter
// that has not yet started its transaction).
func (c *tenantWriteCoordinator) held(tenantID uuid.UUID) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if q := c.queues[tenantID]; q != nil {
		return q.held
	}
	return false
}
