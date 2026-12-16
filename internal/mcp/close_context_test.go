package mcp

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestStopHealthMonitorBoundsAndRecordsAbandonedWork pins the deadline bound
// and abandonment record when the health monitor ignores cancellation.
func TestStopHealthMonitorBoundsAndRecordsAbandonedWork(t *testing.T) {
	var logs bytes.Buffer
	manager := &Manager{logger: slog.New(slog.NewTextHandler(&logs, nil))}
	manager.healthCancel = func() {}
	done := make(chan struct{})
	manager.healthDone = done
	manager.healthActive.Store(1)
	release := make(chan struct{})
	go func() {
		<-release
		manager.healthActive.Add(-1)
		close(done)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	manager.stopHealthMonitor(ctx)
	elapsed := time.Since(start)
	if elapsed > 500*time.Millisecond {
		t.Fatalf("stopHealthMonitor blocked for %s past the 50ms deadline", elapsed)
	}
	if got := manager.AbandonedJoins(); got != 1 {
		t.Fatalf("AbandonedJoins = %d, want 1", got)
	}
	if !strings.Contains(logs.String(), "mcp health monitor abandoned") {
		t.Fatalf("abandonment warning missing; logs:\n%s", logs.String())
	}
	close(release)
}

// TestUnblockTransportsReleasesBlockedSendBeforeClose pins the manager's
// close/unblock step: a transport Unblock wakes a blocked Send without waiting
// for child termination, and Close still runs afterwards.
func TestUnblockTransportsReleasesBlockedSendBeforeClose(t *testing.T) {
	transport := &unblockTestTransport{
		started:   make(chan struct{}),
		unblocked: make(chan struct{}),
		closedCh:  make(chan struct{}),
	}
	manager := &Manager{servers: []*Server{{
		Entry:     ServerEntry{Name: "fixture"},
		Transport: transport,
	}}}
	sendDone := make(chan error, 1)
	go func() {
		sendDone <- transport.Send(context.Background(), &Notification{JSONRPC: JSONRPCVersion, Method: "notifications/x"})
	}()
	select {
	case <-transport.started:
	case <-time.After(time.Second):
		t.Fatal("blocked Send never started")
	}
	start := time.Now()
	manager.UnblockTransports()
	select {
	case err := <-sendDone:
		if err == nil {
			t.Fatal("blocked Send returned nil after Unblock")
		}
		if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
			t.Fatalf("UnblockTransports took %s, want immediate", elapsed)
		}
	case <-time.After(time.Second):
		t.Fatal("UnblockTransports did not wake the blocked Send")
	}
	if err := manager.CloseContext(context.Background()); err != nil {
		t.Fatalf("CloseContext: %v", err)
	}
}

// unblockTestTransport blocks Send until Unblock/Close is called.
type unblockTestTransport struct {
	started   chan struct{}
	unblocked chan struct{}
	closedCh  chan struct{}
	startOnce sync.Once
	once      sync.Once
	closeOnce sync.Once
}

func (t *unblockTestTransport) Start(context.Context) error { return nil }
func (t *unblockTestTransport) Send(ctx context.Context, _ Message) error {
	t.startOnce.Do(func() { close(t.started) })
	select {
	case <-t.unblocked:
		return &ConnectionClosedError{Message: "unblocked"}
	case <-t.closedCh:
		return &ConnectionClosedError{}
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (t *unblockTestTransport) Receive(ctx context.Context) (Message, error) {
	select {
	case <-t.closedCh:
		return nil, &ConnectionClosedError{}
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func (t *unblockTestTransport) Close() error {
	t.closeOnce.Do(func() { close(t.closedCh) })
	return nil
}
func (t *unblockTestTransport) Unblock() {
	t.once.Do(func() { close(t.unblocked) })
}
