package harnessext_test

// PostgreSQL parity for the decision stream and countdown control (change
// keel-decision-events). It skips without KEEL_TEST_DSN, like the other
// database-backed suites. The point is the durable column round-trip: a paused
// row must survive a broker restart on the real store, and the resumed timer
// must still emit on the stream.

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/harnessext"
)

func TestPGDecisionPauseSurvivesRestart(t *testing.T) {
	st := openTestStore(t)
	tenant, session := uuid.New(), uuid.New()
	first := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewTasksDecisionStore(st), Logger: testLogger(),
	})
	decision, _, err := first.Open(context.Background(), harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "pg-pause", Prompt: "Approve?",
		Options: []harnessext.DecisionOption{{ID: "yes"}, {ID: "no"}}, Timeout: 120 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	decisionID := uuid.MustParse(decision.DecisionID)
	paused, duplicate, err := first.AdjustDecisionDeadline(context.Background(), harnessext.AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, Mode: harnessext.DecisionDeadlinePause,
	})
	if err != nil || duplicate || !paused.Paused || paused.PausedAt == nil {
		t.Fatalf("pause: %v duplicate=%v decision=%+v", err, duplicate, paused)
	}
	frozenDeadline := paused.Deadline
	time.Sleep(160 * time.Millisecond)
	if got, found := first.Get(context.Background(), tenant, session, decisionID); !found || got.Status != harnessext.DecisionOpen || !got.Paused {
		t.Fatalf("paused row expired on PostgreSQL: %+v found=%v", got, found)
	}
	first.Close()

	restarted := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewTasksDecisionStore(st), Logger: testLogger(),
	})
	defer restarted.Close()
	reloaded, found := restarted.Get(context.Background(), tenant, session, decisionID)
	if !found || !reloaded.Paused || reloaded.Status != harnessext.DecisionOpen {
		t.Fatalf("restart lost the paused state: %+v found=%v", reloaded, found)
	}
	if !reloaded.Deadline.Equal(frozenDeadline) || reloaded.PausedAt == nil {
		t.Fatalf("restart changed the frozen deadline: %+v", reloaded)
	}

	sub, err := restarted.SubscribeDecisionStream(context.Background(), tenant, session, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	if !sub.HasSnapshot() || len(sub.Snapshot()) != 1 || !sub.Snapshot()[0].Paused {
		t.Fatalf("snapshot = %+v", sub.Snapshot())
	}
	resumed, duplicate, err := restarted.AdjustDecisionDeadline(context.Background(), harnessext.AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, Mode: harnessext.DecisionDeadlineResume,
	})
	if err != nil || duplicate || resumed.Paused {
		t.Fatalf("resume: %v duplicate=%v decision=%+v", err, duplicate, resumed)
	}
	select {
	case event := <-sub.Events():
		if event.Type != harnessext.DecisionEventResumed || event.Decision.Paused {
			t.Fatalf("resumed event = %+v", event)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no resumed event")
	}
	select {
	case event := <-sub.Events():
		if event.Type != harnessext.DecisionEventTimedOut || event.Decision.Status != harnessext.DecisionTimedOut {
			t.Fatalf("timeout event = %+v", event)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no timed_out event after resume")
	}
}
