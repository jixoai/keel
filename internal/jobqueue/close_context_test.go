package jobqueue

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestCloseContextHonorsDeadline pins the teardown seam issue #98 needs: a live
// job whose cancellation does not settle must not hold CloseContext past the
// caller's shutdown deadline. The manager still joins its own goroutines (a
// zero WaitGroup here), so the store close that follows cannot race a job
// writer.
func TestCloseContextHonorsDeadline(t *testing.T) {
	manager := &Manager{
		live: map[uuid.UUID]*liveJob{},
		stop: make(chan struct{}),
	}
	manager.live[uuid.New()] = &liveJob{
		done:   make(chan struct{}), // never settles
		cancel: func() {},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()

	done := make(chan struct{})
	go func() {
		manager.CloseContext(ctx)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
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

// TestCloseContextJoinsWithinDeadlineWithStuckGoroutine pins the join bound the
// exit budget depends on: even a job whose goroutine never settles must not
// hold CloseContext past the caller's deadline. The manager logs and returns;
// the desktop host's grace then ends the process instead of hanging inside
// wg.Wait forever.
func TestCloseContextJoinsWithinDeadlineWithStuckGoroutine(t *testing.T) {
	manager := &Manager{
		live: map[uuid.UUID]*liveJob{},
		stop: make(chan struct{}),
	}
	// A wg-counted goroutine that never releases until the test ends:
	// cancellation cannot make it settle, so only a bounded wait can return.
	manager.wg.Add(1)
	defer manager.wg.Done()
	manager.live[uuid.New()] = &liveJob{
		done:   make(chan struct{}), // never settles
		cancel: func() {},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()

	done := make(chan struct{})
	go func() {
		manager.CloseContext(ctx)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("CloseContext blocked on wg.Wait past the caller's deadline")
	}
	// The manager must have cancelled the job flush contexts before returning:
	// a real blocked upload/capture observes this cancellation.
	select {
	case <-manager.flushStopContext().Done():
	default:
		t.Fatal("CloseContext returned without cancelling the job flush contexts")
	}
}
