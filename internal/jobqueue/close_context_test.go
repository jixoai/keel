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
