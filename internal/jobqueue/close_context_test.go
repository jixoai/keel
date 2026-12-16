package jobqueue

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

const testDeadline = 25 * time.Millisecond
const testDeadlineSlack = 300 * time.Millisecond

func TestCloseContextHonorsDeadline(t *testing.T) {
	manager := &Manager{
		live: map[uuid.UUID]*liveJob{},
		stop: make(chan struct{}),
	}
	manager.live[uuid.New()] = &liveJob{
		done:   make(chan struct{}),
		cancel: func() {},
	}
	ctx, cancel := context.WithTimeout(context.Background(), testDeadline)
	defer cancel()
	bound := testDeadline + testDeadlineSlack

	start := time.Now()
	done := make(chan struct{})
	go func() {
		manager.CloseContext(ctx)
		close(done)
	}()
	select {
	case <-done:
		if elapsed := time.Since(start); elapsed > bound {
			t.Fatalf("CloseContext returned after %s, want within %s of the %s deadline", elapsed, bound, testDeadline)
		}
	case <-time.After(bound):
		t.Fatal("CloseContext blocked past the caller's deadline")
	}
	if !manager.closed {
		t.Fatal("CloseContext did not mark the manager closed")
	}
	select {
	case <-manager.stop:
	default:
		t.Fatal("CloseContext did not stop the sweeper")
	}
}

func TestCloseContextJoinsWithinDeadlineWithStuckGoroutine(t *testing.T) {
	var logs bytes.Buffer
	manager := &Manager{
		live:   map[uuid.UUID]*liveJob{},
		stop:   make(chan struct{}),
		logger: slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})),
	}
	manager.addGoroutine()
	defer manager.doneGoroutine()
	manager.live[uuid.New()] = &liveJob{
		done:   make(chan struct{}),
		cancel: func() {},
	}
	ctx, cancel := context.WithTimeout(context.Background(), testDeadline)
	defer cancel()
	bound := testDeadline + testDeadlineSlack

	start := time.Now()
	done := make(chan struct{})
	go func() {
		manager.CloseContext(ctx)
		close(done)
	}()
	select {
	case <-done:
		if elapsed := time.Since(start); elapsed > bound {
			t.Fatalf("CloseContext returned after %s, want within %s of the %s deadline", elapsed, bound, testDeadline)
		}
	case <-time.After(bound):
		t.Fatal("CloseContext blocked on wg.Wait past the caller's deadline")
	}
	if got := manager.AbandonedJoins(); got != 1 {
		t.Fatalf("AbandonedJoins() = %d, want 1", got)
	}
	if !strings.Contains(logs.String(), "bash job goroutines abandoned after the teardown budget") {
		t.Fatalf("warning log missing the abandoned-goroutine record; log:\n%s", logs.String())
	}
	select {
	case <-manager.flushStopContext().Done():
	default:
		t.Fatal("CloseContext returned without cancelling the job flush contexts")
	}
}

// TestCloseContextDoesNotRecordAbandonedWhenAllGoroutinesJoined pins the
// precedence when the caller deadline is already spent and the manager has no
// goroutines left: the join completed, so no abandonment is recorded or logged.
func TestCloseContextDoesNotRecordAbandonedWhenAllGoroutinesJoined(t *testing.T) {
	var logs bytes.Buffer
	manager := &Manager{
		live:   map[uuid.UUID]*liveJob{},
		stop:   make(chan struct{}),
		logger: slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})),
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	manager.CloseContext(ctx)
	if got := manager.AbandonedJoins(); got != 0 {
		t.Fatalf("AbandonedJoins() = %d, want 0 when all goroutines joined", got)
	}
	if logs.Len() != 0 {
		t.Fatalf("joined teardown logged abandonment: %s", logs.String())
	}
}
