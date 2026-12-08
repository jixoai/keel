package store

import (
	"strings"
	"sync"

	"github.com/google/uuid"
)

// In-process session event wakeups. SQLite is embedded in this process (not a
// database service), so a committed append can publish directly to the HTTP
// layer instead of relying on polling. A commit made by another process never
// takes this path; tenant_watch.go's PRAGMA data_version probes wake the same
// bus through PublishTenantEvent. The bus carries no state and is not a
// durability mechanism: a missed wakeup only delays delivery until the SSE
// handler's safety scan.
type sessionEventBus struct {
	mu   sync.Mutex
	subs map[string]map[*sessionEventSub]struct{}
}

type sessionEventSub struct {
	ch chan struct{}
}

func sessionEventKey(tenantID, sessionID uuid.UUID) string {
	return tenantID.String() + ":" + sessionID.String()
}

// SubscribeSessionEvents returns a coalescing wakeup channel for one session.
// The channel has capacity 1: subscribers only need to know that more events
// may be available.
//
// On the embedded SQLite profile the first subscriber for a tenant also starts
// the tenant file's cross-process data_version probe (tenant_watch.go); the
// last cancel stops it. The probe is started after the subscription is
// registered and the bus lock is released, so a probe that fires immediately
// can publish without deadlocking on the subscriber map.
func (s *Store) SubscribeSessionEvents(tenantID, sessionID uuid.UUID) (<-chan struct{}, func()) {
	bus := s.sessionEvents()
	sub := &sessionEventSub{ch: make(chan struct{}, 1)}
	key := sessionEventKey(tenantID, sessionID)
	bus.mu.Lock()
	if bus.subs[key] == nil {
		bus.subs[key] = make(map[*sessionEventSub]struct{})
	}
	bus.subs[key][sub] = struct{}{}
	bus.mu.Unlock()
	s.retainTenantWatch(tenantID)
	var once sync.Once
	cancel := func() {
		once.Do(func() {
			bus.mu.Lock()
			delete(bus.subs[key], sub)
			if len(bus.subs[key]) == 0 {
				delete(bus.subs, key)
			}
			bus.mu.Unlock()
			s.releaseTenantWatch(tenantID)
		})
	}
	return sub.ch, cancel
}

// PublishSessionEvent wakes every subscriber of one session after its append
// commits. It must be non-blocking and is safe to call from the committing
// goroutine.
func (s *Store) PublishSessionEvent(tenantID, sessionID uuid.UUID, _ int64) {
	bus := s.sessionEvents()
	key := sessionEventKey(tenantID, sessionID)
	bus.mu.Lock()
	for sub := range bus.subs[key] {
		select {
		case sub.ch <- struct{}{}:
		default:
		}
	}
	bus.mu.Unlock()
}

// PublishTenantEvent wakes every session subscriber under one tenant. It is
// the fanout for a commit this process did not make: PRAGMA data_version only
// says "this file changed", never which session, so each subscriber re-reads
// its own keyset after its cursor. A spurious wakeup costs one read and the
// capacity-1 channels coalesce bursts, matching PublishSessionEvent.
func (s *Store) PublishTenantEvent(tenantID uuid.UUID) {
	bus := s.sessionEvents()
	prefix := tenantID.String() + ":"
	bus.mu.Lock()
	for key, subs := range bus.subs {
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
	bus.mu.Unlock()
}

func (s *Store) sessionEvents() *sessionEventBus {
	s.eventInit.Do(func() {
		s.events = &sessionEventBus{subs: make(map[string]map[*sessionEventSub]struct{})}
	})
	return s.events
}
