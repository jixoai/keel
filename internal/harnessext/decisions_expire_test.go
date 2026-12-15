package harnessext

// Deterministic decision expiry. The sandbox guardian's own deadline can fire
// before the broker's in-process timer under load; Expire lets the caller settle
// the durable row itself so a run never reports a timeout while the decision is
// still open (and therefore answerable).

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestDecisionExpireMarksOpenTimedOut(t *testing.T) {
	broker := NewDecisionBroker(DecisionBrokerOptions{Store: NewMemoryDecisionStore(), Logger: testLogger()})
	defer broker.Close()
	ctx := context.Background()
	tenant, session := uuid.New(), uuid.New()
	opened, _, err := broker.Open(ctx, OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "expire-open", Prompt: "Approve?",
		Options: []DecisionOption{{ID: "allow"}, {ID: "deny"}}, Timeout: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	decisionID := uuid.MustParse(opened.DecisionID)

	expired, changed, err := broker.Expire(ctx, tenant, session, decisionID, "guardian deadline passed")
	if err != nil || !changed {
		t.Fatalf("expire: changed=%v err=%v", changed, err)
	}
	if expired.Status != DecisionTimedOut {
		t.Fatalf("status = %q, want timed_out", expired.Status)
	}
	if len(expired.Events) < 2 {
		t.Fatalf("events = %+v, want the opened and timed_out entries", expired.Events)
	}
	last := expired.Events[len(expired.Events)-1]
	if last.Type != DecisionEventTimedOut || last.Detail != "guardian deadline passed" {
		t.Fatalf("last event = %+v, want the timed_out detail", last)
	}
	// Expire is idempotent for a terminal row.
	again, changed, err := broker.Expire(ctx, tenant, session, decisionID, "second call")
	if err != nil || changed || again.Status != DecisionTimedOut {
		t.Fatalf("second expire: changed=%v status=%q err=%v", changed, again.Status, err)
	}
	// The answer is refused after the deterministic expiry.
	if _, _, err := broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, OptionID: "allow",
	}); !errors.Is(err, ErrDecisionClosed) {
		t.Fatalf("answer after expire = %v, want ErrDecisionClosed", err)
	}
}

func TestDecisionExpireOverridesPause(t *testing.T) {
	broker := NewDecisionBroker(DecisionBrokerOptions{Store: NewMemoryDecisionStore(), Logger: testLogger()})
	defer broker.Close()
	ctx := context.Background()
	tenant, session := uuid.New(), uuid.New()
	opened, _, err := broker.Open(ctx, OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "expire-paused", Prompt: "Approve?",
		Options: []DecisionOption{{ID: "allow"}, {ID: "deny"}}, Timeout: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	decisionID := uuid.MustParse(opened.DecisionID)
	paused, duplicate, err := broker.AdjustDecisionDeadline(ctx, AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, Mode: DecisionDeadlinePause,
	})
	if err != nil || duplicate || !paused.Paused {
		t.Fatalf("pause: duplicate=%v paused=%v err=%v", duplicate, paused.Paused, err)
	}
	expired, changed, err := broker.Expire(ctx, tenant, session, decisionID, "guardian deadline passed")
	if err != nil || !changed || expired.Status != DecisionTimedOut || expired.Paused {
		t.Fatalf("expire paused: changed=%v status=%q paused=%v err=%v", changed, expired.Status, expired.Paused, err)
	}
}

// TestDecisionAnswerAfterCallerDeadlineIsClosed pins the atomic answer/expiry
// rule: the caller's deadline is enforced under the decision's keyed lock, so an
// answer that arrives too late expires the row and is refused instead of being
// recorded after a timeout.
func TestDecisionAnswerAfterCallerDeadlineIsClosed(t *testing.T) {
	broker := NewDecisionBroker(DecisionBrokerOptions{Store: NewMemoryDecisionStore(), Logger: testLogger()})
	defer broker.Close()
	ctx := context.Background()
	tenant, session := uuid.New(), uuid.New()
	opened, _, err := broker.Open(ctx, OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "answer-late", Prompt: "Approve?",
		Options: []DecisionOption{{ID: "allow"}, {ID: "deny"}}, Timeout: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	decisionID := uuid.MustParse(opened.DecisionID)
	if _, _, err := broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID,
		OptionID: "allow", Deadline: time.Now().Add(-time.Millisecond),
	}); !errors.Is(err, ErrDecisionClosed) {
		t.Fatalf("post-deadline answer = %v, want ErrDecisionClosed", err)
	}
	row, err := broker.store.Get(ctx, tenant, session, decisionID)
	if err != nil {
		t.Fatal(err)
	}
	if row.Status != DecisionTimedOut || row.Answer != nil {
		t.Fatalf("post-deadline answer row = %+v, want timed_out with no answer", row)
	}
	if len(row.Events) < 2 || row.Events[len(row.Events)-1].Type != DecisionEventTimedOut {
		t.Fatalf("events = %+v, want a timed_out entry", row.Events)
	}
}
