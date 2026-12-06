//go:build sqlite

package storagemount

// Event stream tests: a probe publishes a mount fact and a committed rebind a
// bindings fact, a slow reader keeps the newest fact, and Close wakes every
// reader so an SSE handler cannot leak.

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/storageregistry"
)

// subscribe opens one reader and registers its cleanup.
func subscribe(t *testing.T, manager *Manager) *EventSubscription {
	t.Helper()
	subscription, err := manager.Subscribe()
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	t.Cleanup(subscription.Close)
	return subscription
}

// nextEvent waits for one fact, failing the test after a short bound.
func nextEvent(t *testing.T, subscription *EventSubscription) Event {
	t.Helper()
	select {
	case event := <-subscription.Events():
		return event
	case <-time.After(2 * time.Second):
		t.Fatal("no storage event arrived")
		return Event{}
	}
}

// TestManagerPublishesProbeAndBindingEvents proves the two facts and that a
// failed comparison publishes nothing.
func TestManagerPublishesProbeAndBindingEvents(t *testing.T) {
	dir := t.TempDir()
	core := sqliteCore("local", filepath.Join(dir, "keel.db"))
	extra := sqliteCore("archive", filepath.Join(dir, "archive.db"))
	cfg, deps := testConfig(t, core, extra)
	manager := openManager(t, cfg, deps)
	subscription := subscribe(t, manager)

	status, err := manager.Probe(context.Background(), "archive")
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	probeEvent := nextEvent(t, subscription)
	if probeEvent.Type != EventMount || probeEvent.Mount != "archive" || probeEvent.Health != status.Health {
		t.Fatalf("probe event = %+v", probeEvent)
	}
	if probeEvent.Revision != 0 {
		t.Fatalf("a mount event carries a revision: %+v", probeEvent)
	}
	if probeEvent.At.IsZero() {
		t.Fatalf("event has no timestamp: %+v", probeEvent)
	}

	revision, err := manager.PutBindings(context.Background(),
		map[string]string{storageregistry.ScopeBoard: "archive"}, manager.Bindings().Revision, "test")
	if err != nil {
		t.Fatalf("PutBindings: %v", err)
	}
	bindingEvent := nextEvent(t, subscription)
	if bindingEvent.Type != EventBindings || bindingEvent.Revision != revision {
		t.Fatalf("binding event = %+v, want revision %d", bindingEvent, revision)
	}
	if len(bindingEvent.Scopes) != 1 || bindingEvent.Scopes[0] != storageregistry.ScopeBoard {
		t.Fatalf("binding event scopes = %+v", bindingEvent.Scopes)
	}
	if bindingEvent.Mount != "" {
		t.Fatalf("a binding event names a mount: %+v", bindingEvent)
	}

	// A stale revision changes nothing and publishes nothing.
	if _, err := manager.PutBindings(context.Background(),
		map[string]string{storageregistry.ScopeBoard: "local"}, revision-1, "test"); !errors.Is(err, storageregistry.ErrRevisionConflict) {
		t.Fatalf("stale write = %v, want ErrRevisionConflict", err)
	}
	if event, ok := drainEvent(subscription); ok {
		t.Fatalf("a refused write published %+v", event)
	}
}

// TestManagerEventStreamKeepsTheNewestFact proves a reader that never drains
// keeps its channel bounded and receives the newest fact, not the oldest.
func TestManagerEventStreamKeepsTheNewestFact(t *testing.T) {
	dir := t.TempDir()
	core := sqliteCore("local", filepath.Join(dir, "keel.db"))
	cfg, deps := testConfig(t, core)
	manager := openManager(t, cfg, deps)
	subscription := subscribe(t, manager)

	// Far more probes than the subscriber buffer; the reader never drains.
	for i := 0; i < eventSubscriberBuffer*4; i++ {
		if _, err := manager.Probe(context.Background(), "local"); err != nil {
			t.Fatalf("Probe: %v", err)
		}
	}
	// The channel holds at most its capacity and the last element is the newest.
	if len(subscription.Events()) > eventSubscriberBuffer {
		t.Fatalf("subscriber backlog = %d, want <= %d", len(subscription.Events()), eventSubscriberBuffer)
	}
	var last Event
	for len(subscription.Events()) > 0 {
		last = <-subscription.Events()
	}
	if last.Type != EventMount || last.Mount != "local" {
		t.Fatalf("the surviving fact is not the newest: %+v", last)
	}
}

// TestManagerCloseWakesSubscribers proves Close closes Done for every reader.
func TestManagerCloseWakesSubscribers(t *testing.T) {
	dir := t.TempDir()
	core := sqliteCore("local", filepath.Join(dir, "keel.db"))
	cfg, deps := testConfig(t, core)
	manager, err := Open(context.Background(), cfg, deps)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	subscription := subscribe(t, manager)
	if manager.Subscribers() != 1 {
		t.Fatalf("subscribers = %d, want 1", manager.Subscribers())
	}
	if err := manager.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	select {
	case <-subscription.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not wake the subscriber")
	}
	if manager.Subscribers() != 0 {
		t.Fatalf("subscribers after close = %d", manager.Subscribers())
	}
	// A new subscription on a closed manager is a typed refusal.
	if _, err := manager.Subscribe(); !errors.Is(err, ErrClosed) {
		t.Fatalf("Subscribe on a closed manager = %v, want ErrClosed", err)
	}
	// Close is idempotent; the subscriber's own Close must not panic on a done
	// channel already closed by the manager.
	if err := manager.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	subscription.Close()
}

// TestManagerEventStreamBudget proves the per-process subscriber budget.
func TestManagerEventStreamBudget(t *testing.T) {
	dir := t.TempDir()
	core := sqliteCore("local", filepath.Join(dir, "keel.db"))
	cfg, deps := testConfig(t, core)
	manager := openManager(t, cfg, deps)
	var subscriptions []*EventSubscription
	for i := 0; i < maxEventSubscribers; i++ {
		subscription, err := manager.Subscribe()
		if err != nil {
			t.Fatalf("Subscribe %d: %v", i, err)
		}
		subscriptions = append(subscriptions, subscription)
	}
	if _, err := manager.Subscribe(); !errors.Is(err, ErrEventStreamFull) {
		t.Fatalf("over-budget Subscribe = %v, want ErrEventStreamFull", err)
	}
	for _, subscription := range subscriptions {
		subscription.Close()
	}
}

// drainEvent reports whether one fact is queued without waiting.
func drainEvent(subscription *EventSubscription) (Event, bool) {
	select {
	case event := <-subscription.Events():
		return event, true
	default:
		return Event{}, false
	}
}
