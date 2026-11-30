package store

import (
	"sync"

	"github.com/google/uuid"
)

// In-process session event wakeups. SQLite is embedded in this process (not a
// database service), so a committed append can publish directly to the HTTP
// layer instead of relying on polling. The bus carries no state and is not a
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
	return sub.ch, func() {
		bus.mu.Lock()
		delete(bus.subs[key], sub)
		if len(bus.subs[key]) == 0 {
			delete(bus.subs, key)
		}
		bus.mu.Unlock()
	}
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

func (s *Store) sessionEvents() *sessionEventBus {
	s.eventInit.Do(func() {
		s.events = &sessionEventBus{subs: make(map[string]map[*sessionEventSub]struct{})}
	})
	return s.events
}
