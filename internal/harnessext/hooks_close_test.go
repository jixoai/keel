package harnessext

// HookBus close budget tests (issue #108 item 8): Close used to cancel the
// dispatch context and then wait on workers.Wait() without a deadline, so a
// handler that ignored cancellation made the desktop teardown unbounded.

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestHookBusCloseBoundsBlockedHandler(t *testing.T) {
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseHandler := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseHandler()

	started := make(chan struct{})
	finished := make(chan struct{})
	bus := NewHookBus(HookBusOptions{
		Logger:    testLogger(),
		Queue:     4,
		Workers:   1,
		CloseWait: 50 * time.Millisecond,
	})
	if _, err := bus.Subscribe("stuck", HookOptions{
		Event:   HookTurnStarted,
		Timeout: time.Hour,
		Handler: func(context.Context, HookPayload) error {
			close(started)
			<-release // deliberately ignores the cancelled context
			close(finished)
			return nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	if !bus.Emit(HookPayload{Event: HookTurnStarted, TenantID: "t", SessionID: "s"}) {
		t.Fatal("emit was dropped")
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("handler never started")
	}

	start := time.Now()
	closed := make(chan struct{})
	go func() {
		bus.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		releaseHandler()
		<-closed
		t.Fatal("Close did not return within its budget")
	}
	elapsed := time.Since(start)
	if elapsed < 40*time.Millisecond {
		t.Fatalf("close returned after %s, want it to spend the 50ms budget", elapsed)
	}
	if elapsed > time.Second {
		t.Fatalf("close took %s, want a bounded wait", elapsed)
	}
	if got := bus.AbandonedWorkers(); got != 1 {
		t.Fatalf("abandoned workers = %d, want 1", got)
	}

	releaseHandler()
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		t.Fatal("released handler did not finish")
	}
	waitFor(t, 3*time.Second, func() bool { return bus.active.Load() == 0 }, "handler accounting")
	if got := bus.AbandonedWorkers(); got != 1 {
		t.Fatalf("abandoned workers after the handler finished = %d, want 1", got)
	}
	// A second close is idempotent and returns promptly.
	second := make(chan struct{})
	go func() {
		bus.Close()
		close(second)
	}()
	select {
	case <-second:
	case <-time.After(time.Second):
		t.Fatal("second close blocked")
	}
}

func TestHookBusCloseJoinsHandlerInsideBudget(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})
	finished := make(chan struct{})
	bus := NewHookBus(HookBusOptions{
		Logger:    testLogger(),
		Queue:     4,
		Workers:   1,
		CloseWait: 2 * time.Second,
	})
	if _, err := bus.Subscribe("slow", HookOptions{
		Event:   HookTurnStarted,
		Timeout: time.Hour,
		Handler: func(context.Context, HookPayload) error {
			close(started)
			<-release
			close(finished)
			return nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	bus.Emit(HookPayload{Event: HookTurnStarted, TenantID: "t", SessionID: "s"})
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("handler never started")
	}

	closed := make(chan struct{})
	go func() {
		bus.Close()
		close(closed)
	}()
	select {
	case <-closed:
		t.Fatal("close returned before the handler finished")
	case <-finished:
		t.Fatal("finished before release")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("close did not join the handler inside its budget")
	}
	<-finished
	if got := bus.AbandonedWorkers(); got != 0 {
		t.Fatalf("abandoned workers = %d, want 0 when the handler finished in budget", got)
	}
}

func TestHookBusCloseCancelledContextWithoutHandlersDoesNotAbandon(t *testing.T) {
	bus := NewHookBus(HookBusOptions{Logger: testLogger(), Queue: 4, Workers: 2})
	// Simulate a phantom worker entry with no active handler. The cancelled ctx
	// must not turn that into an abandonment record.
	bus.workers.Add(1)
	defer bus.workers.Done()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	bus.CloseContext(ctx)
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("close took %s with no handlers, want an immediate stop", elapsed)
	}
	if got := bus.AbandonedWorkers(); got != 0 {
		t.Fatalf("abandoned workers with no active handler = %d, want 0", got)
	}
}
