package harnessext_test

// PostgreSQL parity for the decision stream and countdown control (change
// keel-decision-events). It skips without KEEL_TEST_DSN, like the other
// database-backed suites. The point is the durable column round-trip: a paused
// row must survive a broker restart on the real store, and the resumed timer
// must still emit on the stream.

import (
	"context"
	"errors"
	"strings"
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

// TestPGDecisionAdjustmentRequestIDCap: the requestId bound is enforced before
// the durable write, so an over-long key leaves the PostgreSQL row untouched;
// the boundary key is persisted and survives a restart.
func TestPGDecisionAdjustmentRequestIDCap(t *testing.T) {
	st := openTestStore(t)
	tenant, session := uuid.New(), uuid.New()
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewTasksDecisionStore(st), Logger: testLogger(),
	})
	decision, _, err := broker.Open(context.Background(), harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "pg-cap", Prompt: "Approve?",
		Options: []harnessext.DecisionOption{{ID: "yes"}}, Timeout: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	decisionID := uuid.MustParse(decision.DecisionID)
	overLimit := strings.Repeat("x", decisionRequestIDLimit+1)
	if _, _, err := broker.AdjustDecisionDeadline(context.Background(), harnessext.AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID,
		Mode: harnessext.DecisionDeadlineExtend, Seconds: 1, RequestID: overLimit,
	}); !errors.Is(err, harnessext.ErrInvalidDecision) {
		t.Fatalf("over-long requestId on PostgreSQL: %v, want ErrInvalidDecision", err)
	}
	unchanged, found := broker.Get(context.Background(), tenant, session, decisionID)
	if !found || unchanged.Seq != decision.Seq {
		t.Fatalf("an over-long requestId changed the PostgreSQL row: %+v found=%v", unchanged, found)
	}
	atLimit := strings.Repeat("y", decisionRequestIDLimit)
	extended, duplicate, err := broker.AdjustDecisionDeadline(context.Background(), harnessext.AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID,
		Mode: harnessext.DecisionDeadlineExtend, Seconds: 1, RequestID: atLimit,
	})
	if err != nil || duplicate {
		t.Fatalf("extend at the requestId limit on PostgreSQL: %v duplicate=%v", err, duplicate)
	}
	broker.Close()

	restarted := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewTasksDecisionStore(st), Logger: testLogger(),
	})
	defer restarted.Close()
	reloaded, found := restarted.Get(context.Background(), tenant, session, decisionID)
	if !found || len(reloaded.Events) == 0 {
		t.Fatalf("restart lost the extended row: %+v found=%v", reloaded, found)
	}
	last := reloaded.Events[len(reloaded.Events)-1]
	if last.Type != harnessext.DecisionEventExtended || last.RequestID != atLimit || reloaded.Seq != extended.Seq {
		t.Fatalf("restart lost the at-limit adjustment: %+v", last)
	}
}

// TestPGDecisionBatchSurvivesRestart: PostgreSQL parity for the multi-question
// decision state (change keel-decision-batch-skip). A partial lock (including a
// skipped answer) must survive a broker restart and the remaining question must
// settle the batch; the final answer set must survive a second restart.
func TestPGDecisionBatchSurvivesRestart(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	tenant, session := uuid.New(), uuid.New()
	questions := []harnessext.DecisionQuestion{
		{
			QuestionID: "q1", Prompt: "First?",
			Options: []harnessext.DecisionOption{{ID: "a"}, {ID: "b"}}, SkipAllowed: true,
		},
		{
			QuestionID: "q2", Prompt: "Second?",
			Options: []harnessext.DecisionOption{{ID: "a"}, {ID: "b"}}, SkipAllowed: true,
		},
	}
	first := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewTasksDecisionStore(st), Logger: testLogger(),
	})
	decision, created, err := first.Open(ctx, harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "pg-batch",
		Kind: "clarify", Questions: questions, Timeout: time.Hour,
	})
	if err != nil || !created {
		t.Fatalf("open batch on PostgreSQL: err=%v created=%v", err, created)
	}
	decisionID := uuid.MustParse(decision.DecisionID)
	partial, duplicate, err := first.Answer(ctx, harnessext.AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, QuestionID: "q1", Skip: true,
	})
	if err != nil || duplicate || partial.Status != harnessext.DecisionOpen || partial.Remaining != 1 ||
		!partial.Answers["q1"].Skipped {
		t.Fatalf("partial skip on PostgreSQL: err=%v duplicate=%v decision=%+v", err, duplicate, partial)
	}
	first.Close()

	restarted := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewTasksDecisionStore(st), Logger: testLogger(),
	})
	reloaded, found := restarted.Get(ctx, tenant, session, decisionID)
	if !found || reloaded.Status != harnessext.DecisionOpen || reloaded.Remaining != 1 ||
		len(reloaded.Answers) != 1 || !reloaded.Answers["q1"].Skipped {
		t.Fatalf("PostgreSQL restart lost the partial batch: %+v found=%v", reloaded, found)
	}
	if _, duplicate, err := restarted.Answer(ctx, harnessext.AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, QuestionID: "q1", Skip: true,
	}); err != nil || !duplicate {
		t.Fatalf("duplicate skip after PostgreSQL restart: err=%v duplicate=%v", err, duplicate)
	}
	settled, duplicate, err := restarted.Answer(ctx, harnessext.AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, QuestionID: "q2", OptionID: "a",
	})
	if err != nil || duplicate || settled.Status != harnessext.DecisionAnswered || settled.Remaining != 0 ||
		!settled.Answers["q1"].Skipped || settled.Answers["q2"].OptionID != "a" {
		t.Fatalf("settling batch after PostgreSQL restart: err=%v duplicate=%v decision=%+v", err, duplicate, settled)
	}
	restarted.Close()

	final := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store: harnessext.NewTasksDecisionStore(st), Logger: testLogger(),
	})
	defer final.Close()
	confirmed, found := final.Get(ctx, tenant, session, decisionID)
	if !found || confirmed.Status != harnessext.DecisionAnswered || len(confirmed.Answers) != 2 ||
		!confirmed.Answers["q1"].Skipped || confirmed.Answers["q2"].OptionID != "a" {
		t.Fatalf("PostgreSQL restart lost the final answer set: %+v found=%v", confirmed, found)
	}
}
