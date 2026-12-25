package mcphost

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/mcp"
)

// shutdownFakeTransport records the close/unblock that must happen before the
// dispatcher joins a blocked debounced refresh.
type shutdownFakeTransport struct {
	once      sync.Once
	unblocked chan struct{}
}

func (t *shutdownFakeTransport) Start(context.Context) error             { return nil }
func (t *shutdownFakeTransport) Send(context.Context, mcp.Message) error { return nil }
func (t *shutdownFakeTransport) Receive(ctx context.Context) (mcp.Message, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
func (t *shutdownFakeTransport) Close() error { t.Unblock(); return nil }
func (t *shutdownFakeTransport) Unblock() {
	t.once.Do(func() { close(t.unblocked) })
}

// blockingRefreshFleet blocks a debounced refresh until the transport is
// unblocked (closeBeforeJoin=false uses a manual release instead).
type blockingRefreshFleet struct {
	*eventFleet
	entered   chan struct{}
	release   chan struct{}
	closeGate bool
	unblocked <-chan struct{}
	once      sync.Once
}

func (f *blockingRefreshFleet) RefreshServer(ctx context.Context, name string) (mcp.ToolDiff, error) {
	f.once.Do(func() { close(f.entered) })
	if f.closeGate {
		select {
		case <-f.release:
			return mcp.ToolDiff{}, errors.New("released")
		case <-f.unblocked:
			return mcp.ToolDiff{}, errors.New("transport unblocked")
		}
	}
	<-f.release
	return mcp.ToolDiff{}, errors.New("released")
}

func newBlockingEvents(t *testing.T, fleet *blockingRefreshFleet, debounce chan time.Time) *Events {
	t.Helper()
	events := NewEvents(EventsOptions{
		Fleet:  fleet,
		Logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
		After:  func(time.Duration) <-chan time.Time { return debounce },
	})
	t.Cleanup(func() { events.Stop(context.Background()) })
	return events
}

// TestEventsStopUnblocksTransportsBeforeJoining pins close-before-join: a
// debounced refresh blocked on the transport must finish because Stop
// unblocks the transport before waiting for the producer.
func TestEventsStopUnblocksTransportsBeforeJoining(t *testing.T) {
	transport := &shutdownFakeTransport{unblocked: make(chan struct{})}
	server := &mcp.Server{
		Entry:     mcp.ServerEntry{Name: "fixture"},
		Transport: transport,
		Tools:     []mcp.Tool{{Name: "old"}},
	}
	fleet := &blockingRefreshFleet{
		eventFleet: &eventFleet{
			servers: []*mcp.Server{server}, refreshErr: map[string]error{}, replacement: map[string][]mcp.Tool{},
		},
		entered:   make(chan struct{}),
		closeGate: true,
		unblocked: transport.unblocked,
	}
	timers := make(chan time.Time, 1)
	events := newBlockingEvents(t, fleet, timers)

	events.MarkDirty("fixture", "tools")
	timers <- time.Now()
	select {
	case <-fleet.entered:
	case <-time.After(time.Second):
		t.Fatal("debounced refresh never entered RefreshServer")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	start := time.Now()
	events.Stop(ctx)
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("Events.Stop took %s, want fast unblock-before-join", elapsed)
	}
	if got := events.AbandonedJoins(); got != 0 {
		t.Fatalf("AbandonedJoins = %d, want 0 when the transport unblocked the producer", got)
	}
}

// TestEventsStopBoundsAndRecordsAbandonedProducer pins the deadline bound and
// abandonment record when a debounced producer ignores cancellation.
func TestEventsStopBoundsAndRecordsAbandonedProducer(t *testing.T) {
	fleet := &blockingRefreshFleet{
		eventFleet: &eventFleet{
			servers:    []*mcp.Server{{Entry: mcp.ServerEntry{Name: "fixture"}, Tools: []mcp.Tool{{Name: "old"}}}},
			refreshErr: map[string]error{}, replacement: map[string][]mcp.Tool{},
		},
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	timers := make(chan time.Time, 1)
	var logs bytes.Buffer
	events := NewEvents(EventsOptions{
		Fleet:  fleet,
		Logger: slog.New(slog.NewTextHandler(&logs, nil)),
		After:  func(time.Duration) <-chan time.Time { return timers },
	})
	events.MarkDirty("fixture", "tools")
	timers <- time.Now()
	select {
	case <-fleet.entered:
	case <-time.After(time.Second):
		t.Fatal("debounced refresh never entered RefreshServer")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	start := time.Now()
	events.Stop(ctx)
	elapsed := time.Since(start)
	if elapsed > 500*time.Millisecond {
		t.Fatalf("Events.Stop blocked for %s past the 60ms deadline", elapsed)
	}
	if got := events.AbandonedJoins(); got != 1 {
		t.Fatalf("AbandonedJoins = %d, want 1", got)
	}
	if !strings.Contains(logs.String(), "mcp event producers abandoned") {
		t.Fatalf("abandonment warning missing; logs:\n%s", logs.String())
	}
	close(fleet.release)
	events.Stop(context.Background())
}
