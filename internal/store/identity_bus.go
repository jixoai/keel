package store

// Cross-process identity invalidation for the embedded SQLite profile.
//
// Identity rows (accounts, roles, profiles, Bots, TeamBots, permission groups)
// live in the tenant's database file (tenant schema v11), not in the control
// file. The HTTP handlers publish an in-process invalidation fact after a
// successful write, but a commit made by another process never reaches this
// process's hub, so GET /v1/identity/events stays silent until the page is
// reloaded.
//
// The identity stream therefore also follows the tenant file's liustack cdc
// queue for the identity tables (tenant_watch.go), reference-counted per tenant
// and decoupled from session SSE (which watches `events`): the first identity
// subscriber starts the watcher, the last cancel stops it (unwatching the
// triggers and draining the queue rows). A cdc message on any identity table
// names the wakeup only coarsely, so the stream emits the `all` fact and the
// client re-reads the projections it already loaded.

import (
	"sync"

	"github.com/google/uuid"
)

// identityEventBus fans a tenant-file change out to the identity streams of one
// tenant. It carries no state: a wakeup only says "re-read what you already
// loaded".
type identityEventBus struct {
	mu   sync.Mutex
	subs map[uuid.UUID]map[*sessionEventSub]struct{}
}

// SubscribeIdentityEvents returns a coalescing wakeup channel for one tenant's
// identity projections. The first subscriber starts the tenant file's identity
// cdc watcher; the last cancel stops it. A nil Store or tenant id
// returns an inert subscription so callers need no branch.
func (s *Store) SubscribeIdentityEvents(tenantID uuid.UUID) (<-chan struct{}, func()) {
	sub := &sessionEventSub{ch: make(chan struct{}, 1)}
	if s == nil || tenantID == uuid.Nil {
		return sub.ch, func() {}
	}
	bus := s.identityEventBus()
	bus.mu.Lock()
	if bus.subs[tenantID] == nil {
		bus.subs[tenantID] = make(map[*sessionEventSub]struct{})
	}
	bus.subs[tenantID][sub] = struct{}{}
	bus.mu.Unlock()
	// The subscription is registered before the watcher starts: a watcher that
	// fires immediately can publish without racing an unregistered subscriber.
	s.retainTenantWatch(tenantID)
	var once sync.Once
	cancel := func() {
		once.Do(func() {
			bus.mu.Lock()
			delete(bus.subs[tenantID], sub)
			if len(bus.subs[tenantID]) == 0 {
				delete(bus.subs, tenantID)
			}
			bus.mu.Unlock()
			s.releaseTenantWatch(tenantID)
		})
	}
	return sub.ch, cancel
}

// PublishTenantIdentityEvent wakes every identity subscriber under one tenant.
// It is the fanout for a commit this process did not make (including the cdc
// watcher's own wake); the wake names no row, so each stream re-reads its own
// projections.
func (s *Store) PublishTenantIdentityEvent(tenantID uuid.UUID) {
	if s == nil || tenantID == uuid.Nil {
		return
	}
	bus := s.identityEventBus()
	bus.mu.Lock()
	for sub := range bus.subs[tenantID] {
		select {
		case sub.ch <- struct{}{}:
		default:
		}
	}
	bus.mu.Unlock()
}

func (s *Store) identityEventBus() *identityEventBus {
	s.identityEventInit.Do(func() {
		s.identityEvents = &identityEventBus{subs: make(map[uuid.UUID]map[*sessionEventSub]struct{})}
	})
	return s.identityEvents
}
