package harnessext

// Close-budget edge cases for the DecisionBroker (review P2): abandoned
// callbacks are only counted when one is actually active, a settled timer must
// not leave a phantom WaitGroup entry, and a concurrent second Close joins the
// first instead of returning mid-drain.

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestDecisionBrokerCloseAfterSettledTimerDoesNotWait(t *testing.T) {
	broker := NewDecisionBroker(DecisionBrokerOptions{Store: NewMemoryDecisionStore(), Logger: testLogger()})
	tenant, session := uuid.New(), uuid.New()
	decision, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "settled-timer", Prompt: "Approve?",
		Options: []DecisionOption{{ID: "yes"}}, Timeout: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	decisionID := uuid.MustParse(decision.DecisionID)
	// An extend replaces the armed timer (scheduleTimeout's Stop/Done path) and
	// the answer settles the replacement (cancelTimeout's Stop/Done path).
	if _, _, err := broker.AdjustDecisionDeadline(context.Background(), AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID,
		Mode: DecisionDeadlineExtend, Seconds: 30,
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := broker.Answer(context.Background(), AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, OptionID: "yes",
	}); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	broker.CloseContext(ctx)
	if elapsed := time.Since(start); elapsed > 150*time.Millisecond {
		t.Fatalf("close waited %s for a settled timer, want an immediate drain", elapsed)
	}
	if got := broker.AbandonedCallbacks(); got != 0 {
		t.Fatalf("abandoned callbacks = %d, want 0", got)
	}
}

func TestDecisionBrokerCloseCancelledContextWithoutCallbacksDoesNotAbandon(t *testing.T) {
	broker := NewDecisionBroker(DecisionBrokerOptions{Store: NewMemoryDecisionStore(), Logger: testLogger()})
	// Simulate a phantom WaitGroup entry with no active callback (for example a
	// stopper racing the drain). The cancelled ctx must not turn that into an
	// abandonment record.
	broker.callbacks.Add(1)
	defer broker.callbacks.Done()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	broker.CloseContext(ctx)
	if got := broker.AbandonedCallbacks(); got != 0 {
		t.Fatalf("abandoned callbacks with no active callback = %d, want 0", got)
	}
}

func TestDecisionBrokerSecondCloseJoinsFirst(t *testing.T) {
	gated := newGatedDecisionStore(NewMemoryDecisionStore())
	gated.blockOnGet = 2
	broker := NewDecisionBroker(DecisionBrokerOptions{Store: gated, Logger: testLogger()})
	tenant, session := uuid.New(), uuid.New()
	if _, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "second-close", Prompt: "Approve?",
		Options: []DecisionOption{{ID: "yes"}, {ID: "no"}}, Timeout: 50 * time.Millisecond,
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-gated.getStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout callback never reached the store")
	}

	firstDone := make(chan struct{})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		broker.CloseContext(ctx)
		close(firstDone)
	}()
	time.Sleep(20 * time.Millisecond)

	secondCtx, secondCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer secondCancel()
	start := time.Now()
	broker.CloseContext(secondCtx)
	if elapsed := time.Since(start); elapsed < 100*time.Millisecond {
		t.Fatalf("second close returned after %s, want it to join the first drain", elapsed)
	}
	select {
	case <-firstDone:
	case <-time.After(2 * time.Second):
		t.Fatal("first close did not finish")
	}
	close(gated.getRelease)
	waitFor(t, 3*time.Second, func() bool { return broker.activeCallbacks.Load() == 0 }, "callback exit")
}
