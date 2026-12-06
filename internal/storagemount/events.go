package storagemount

// Change events for the mount/binding topology.
//
// The storage page must reflect a probe result or a committed rebind without
// polling. Manager owns the single source of truth (the registry rows and the
// last probe per mount), so it publishes a coarse, non-secret fact after a
// successful write: which projection moved and at which revision. A subscriber
// re-reads the ordinary projections (List/Bindings) through its own authorized
// route; the event never carries a DSN, a path beyond what MountStatus already
// redacts, or a row.
//
// Delivery is best effort by design: every subscriber has a bounded channel and
// a slow reader loses the oldest fact, not the newest. A dropped fact is
// recoverable (the next event, or the reader's own action, re-reads), while
// unbounded memory is not.

import (
	"errors"
	"fmt"
	syncpkg "sync"
	"time"
)

// EventType is the closed vocabulary of storage change facts.
type EventType string

const (
	// EventBindings reports a committed binding write. Revision is the new
	// global revision.
	EventBindings EventType = "bindings"
	// EventMount reports a completed mount probe. Mount and Health name the
	// projection that moved.
	EventMount EventType = "mount"
)

// Event is one change fact. It carries nothing a MountStatus does not already
// expose: a mount name, an engine health value, the binding revision, the
// changed scope names and a timestamp.
type Event struct {
	Type     EventType `json:"type"`
	Revision int64     `json:"revision,omitempty"`
	Mount    string    `json:"mount,omitempty"`
	Health   string    `json:"health,omitempty"`
	// Scopes names the scopes a binding write touched. It is a scope name, not a
	// row: a reader still re-reads the matrix through GET /v1/storage/bindings.
	Scopes []string  `json:"scopes,omitempty"`
	At     time.Time `json:"at"`
}

// Errors of the event stream.
var (
	// ErrEventStreamFull reports the per-manager subscriber budget. The SSE
	// route maps it to 503 rather than silently not streaming.
	ErrEventStreamFull = errors.New("storagemount: event subscriber limit reached")
)

const (
	// maxEventSubscribers bounds one process. Each subscriber is one small
	// buffered channel; a deployment is one process, so this is the browser
	// fleet on the storage page, not a tenant count.
	maxEventSubscribers = 64
	// eventSubscriberBuffer bounds a slow reader's backlog. When full the
	// oldest fact is dropped so the newest always fits.
	eventSubscriberBuffer = 32
)

// EventSubscription is one live subscriber. Close is idempotent and safe to
// call concurrently with Manager.Close.
type EventSubscription struct {
	manager *Manager
	id      uint64
	events  chan Event
	done    chan struct{}
	once    syncpkg.Once
}

// Events is the bounded change queue. It is never closed: a reader stops on
// Done().
func (s *EventSubscription) Events() <-chan Event {
	if s == nil {
		return nil
	}
	return s.events
}

// Done is closed when the subscription is removed (by Close or Manager.Close).
func (s *EventSubscription) Done() <-chan struct{} {
	if s == nil {
		return nil
	}
	return s.done
}

// Close removes the subscription and wakes a reader waiting on Done.
func (s *EventSubscription) Close() {
	if s == nil || s.manager == nil {
		return
	}
	s.once.Do(func() {
		s.manager.mu.Lock()
		delete(s.manager.subscriptions, s.id)
		close(s.done)
		s.manager.mu.Unlock()
	})
}

// Subscribe registers one change reader. A closed manager refuses with
// ErrClosed; the deployment budget is maxEventSubscribers.
func (m *Manager) Subscribe() (*EventSubscription, error) {
	if m == nil {
		return nil, ErrClosed
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, ErrClosed
	}
	if len(m.subscriptions) >= maxEventSubscribers {
		return nil, fmt.Errorf("%w: %d subscribers", ErrEventStreamFull, len(m.subscriptions))
	}
	m.nextSubscriber++
	subscription := &EventSubscription{
		manager: m,
		id:      m.nextSubscriber,
		events:  make(chan Event, eventSubscriberBuffer),
		done:    make(chan struct{}),
	}
	if m.subscriptions == nil {
		m.subscriptions = map[uint64]*EventSubscription{}
	}
	m.subscriptions[subscription.id] = subscription
	return subscription, nil
}

// publish delivers one fact to every subscriber without blocking. A full
// subscriber channel drops its oldest fact and keeps the newest.
func (m *Manager) publish(event Event) {
	if m == nil {
		return
	}
	if event.At.IsZero() {
		event.At = m.now().UTC()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return
	}
	for _, subscription := range m.subscriptions {
		select {
		case subscription.events <- event:
		default:
			select {
			case <-subscription.events:
			default:
			}
			select {
			case subscription.events <- event:
			default:
			}
		}
	}
}

// Subscribers reports the live subscription count (tests and diagnostics).
func (m *Manager) Subscribers() int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.subscriptions)
}

// closeSubscriptions wakes every reader and clears the set. The caller holds
// m.mu.
func (m *Manager) closeSubscriptions() {
	for id, subscription := range m.subscriptions {
		subscription.once.Do(func() {
			delete(m.subscriptions, id)
			close(subscription.done)
		})
	}
}
