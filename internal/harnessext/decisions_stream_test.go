package harnessext

// Decision stream and countdown control (change keel-decision-events). The
// tests drive the real broker: every frame asserted here is emitted by the same
// path that persists the transition (Open/Answer/CancelSession/expireIfDue/
// AdjustDecisionDeadline), not by a fake publisher.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func newStreamBroker(t *testing.T) *DecisionBroker {
	t.Helper()
	broker := NewDecisionBroker(DecisionBrokerOptions{Store: NewMemoryDecisionStore(), Logger: testLogger()})
	t.Cleanup(broker.Close)
	return broker
}

func nextDecisionEvent(t *testing.T, sub *DecisionStreamSubscription, timeout time.Duration) DecisionStreamEvent {
	t.Helper()
	select {
	case event, ok := <-sub.Events():
		if !ok {
			t.Fatal("decision stream closed before an event arrived")
		}
		return event
	case <-time.After(timeout):
		t.Fatal("timed out waiting for a decision stream event")
	}
	return DecisionStreamEvent{}
}

func TestDecisionStreamSnapshotThenOpenedAndAnswered(t *testing.T) {
	broker := newStreamBroker(t)
	tenant, session := uuid.New(), uuid.New()
	first, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "first", Prompt: "Ship it?",
		Options: []DecisionOption{{ID: "yes"}, {ID: "no"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	sub, err := broker.SubscribeDecisionStream(context.Background(), tenant, session, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	if !sub.HasSnapshot() {
		t.Fatal("a fresh connection must receive a snapshot")
	}
	snapshot := sub.Snapshot()
	if len(snapshot) != 1 || snapshot[0].DecisionID != first.DecisionID || snapshot[0].Status != DecisionOpen {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	if sub.Epoch() == "" {
		t.Fatal("snapshot subscription has no epoch")
	}

	second, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "second", Prompt: "Second?",
		Options: []DecisionOption{{ID: "yes"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	opened := nextDecisionEvent(t, sub, 2*time.Second)
	if opened.Type != DecisionEventOpened || opened.Seq != 1 || opened.Decision.DecisionID != second.DecisionID {
		t.Fatalf("opened event = %+v", opened)
	}

	if _, _, err := broker.Answer(context.Background(), AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(second.DecisionID), OptionID: "yes",
	}); err != nil {
		t.Fatal(err)
	}
	answered := nextDecisionEvent(t, sub, 2*time.Second)
	if answered.Type != DecisionEventAnswered || answered.Seq != 2 || answered.Decision.Status != DecisionAnswered {
		t.Fatalf("answered event = %+v", answered)
	}
	if answered.Decision.Answer == nil || answered.Decision.Answer.OptionID != "yes" || answered.Decision.AnsweredAt == nil {
		t.Fatalf("answered event lost the answer: %+v", answered.Decision)
	}

	// A duplicate answer appends no journal entry and therefore no frame.
	if _, duplicate, err := broker.Answer(context.Background(), AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(second.DecisionID), OptionID: "yes",
	}); err != nil || !duplicate {
		t.Fatalf("duplicate answer: %v duplicate=%v", err, duplicate)
	}
	select {
	case event := <-sub.Events():
		t.Fatalf("a duplicate answer must not emit: %+v", event)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestDecisionStreamTimeoutAndCancelAreServerEmitted(t *testing.T) {
	broker := newStreamBroker(t)
	tenant, session := uuid.New(), uuid.New()

	short, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "timeout", Prompt: "Quick?", Timeout: 25 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := broker.SubscribeDecisionStream(context.Background(), tenant, session, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	if !sub.HasSnapshot() || len(sub.Snapshot()) != 1 {
		t.Fatalf("snapshot = %+v", sub.Snapshot())
	}
	// The snapshot read re-arms the deadline; the timer path then emits.
	timedOut := nextDecisionEvent(t, sub, 3*time.Second)
	if timedOut.Type != DecisionEventTimedOut || timedOut.Decision.DecisionID != short.DecisionID {
		t.Fatalf("timeout event = %+v", timedOut)
	}
	if timedOut.Decision.Status != DecisionTimedOut {
		t.Fatalf("timeout status = %s", timedOut.Decision.Status)
	}

	for i := 0; i < 2; i++ {
		if _, _, err := broker.Open(context.Background(), OpenDecisionRequest{
			TenantID: tenant, SessionID: session, RequestID: "cancel-" + string(rune('a'+i)), Prompt: "?",
		}); err != nil {
			t.Fatal(err)
		}
	}
	// Drain the two opened frames, then cancel the session through the real
	// product path (the session cancel endpoint calls this).
	for i := 0; i < 2; i++ {
		if event := nextDecisionEvent(t, sub, 2*time.Second); event.Type != DecisionEventOpened {
			t.Fatalf("event %d = %+v", i, event)
		}
	}
	if changed := broker.CancelSession(context.Background(), tenant, session, "session cancelled"); changed != 2 {
		t.Fatalf("CancelSession changed %d, want 2", changed)
	}
	cancelled := map[string]bool{}
	for i := 0; i < 2; i++ {
		event := nextDecisionEvent(t, sub, 2*time.Second)
		if event.Type != DecisionEventCancelled || event.Decision.Status != DecisionCancelled {
			t.Fatalf("cancel event = %+v", event)
		}
		cancelled[event.Decision.DecisionID] = true
	}
	if len(cancelled) != 2 {
		t.Fatalf("cancelled ids = %v", cancelled)
	}
}

func TestDecisionStreamReconnectReplaysWithoutLossOrDuplicate(t *testing.T) {
	broker := newStreamBroker(t)
	tenant, session := uuid.New(), uuid.New()

	first, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "a", Prompt: "A?",
		Options: []DecisionOption{{ID: "yes"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := broker.SubscribeDecisionStream(context.Background(), tenant, session, nil)
	if err != nil {
		t.Fatal(err)
	}
	// A second reader keeps the session stream (and its replay ring) alive while
	// the first one disconnects: the ring is reclaimed with the last subscriber.
	keeper, err := broker.SubscribeDecisionStream(context.Background(), tenant, session, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer keeper.Close()
	// The open happened before the subscription, so it is in the snapshot and
	// only the answer is live.
	if !sub.HasSnapshot() || len(sub.Snapshot()) != 1 {
		t.Fatalf("snapshot = %+v", sub.Snapshot())
	}
	if _, _, err := broker.Answer(context.Background(), AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(first.DecisionID), OptionID: "yes",
	}); err != nil {
		t.Fatal(err)
	}
	if event := nextDecisionEvent(t, sub, 2*time.Second); event.Type != DecisionEventAnswered || event.Seq != 1 {
		t.Fatalf("answered = %+v", event)
	}
	cursor := &DecisionStreamCursor{Epoch: sub.Epoch(), Seq: 1}
	sub.Close()

	// While disconnected, one decision opens (seq 2). The reconnect must replay
	// exactly that transition and nothing already delivered.
	second, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "b", Prompt: "B?",
		Options: []DecisionOption{{ID: "yes"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	resumed, err := broker.SubscribeDecisionStream(context.Background(), tenant, session, cursor)
	if err != nil {
		t.Fatal(err)
	}
	defer resumed.Close()
	if resumed.HasSnapshot() {
		t.Fatal("a current-epoch cursor must replay, not snapshot")
	}
	replay := resumed.Replay()
	if len(replay) != 1 || replay[0].Seq != 2 || replay[0].Decision.DecisionID != second.DecisionID {
		t.Fatalf("replay = %+v", replay)
	}
	// A live transition continues after the replay.
	if _, _, err := broker.Answer(context.Background(), AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(second.DecisionID), OptionID: "yes",
	}); err != nil {
		t.Fatal(err)
	}
	live := nextDecisionEvent(t, resumed, 2*time.Second)
	if live.Type != DecisionEventAnswered || live.Seq != 3 {
		t.Fatalf("live = %+v", live)
	}

	// A cursor at the head resumes live-only: no snapshot, no replay.
	head, err := broker.SubscribeDecisionStream(context.Background(), tenant, session, &DecisionStreamCursor{Epoch: sub.Epoch(), Seq: 3})
	if err != nil {
		t.Fatal(err)
	}
	defer head.Close()
	if head.HasSnapshot() || len(head.Replay()) != 0 {
		t.Fatalf("head resume snapshot=%v replay=%+v", head.HasSnapshot(), head.Replay())
	}
}

func TestDecisionStreamEpochMismatchGivesSnapshot(t *testing.T) {
	st := NewMemoryDecisionStore()
	tenant, session := uuid.New(), uuid.New()

	first := NewDecisionBroker(DecisionBrokerOptions{Store: st, Logger: testLogger()})
	defer first.Close()
	decision, _, err := first.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "a", Prompt: "A?",
	})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := first.SubscribeDecisionStream(context.Background(), tenant, session, nil)
	if err != nil {
		t.Fatal(err)
	}
	epoch := sub.Epoch()
	sub.Close()
	first.Close()

	// A restarted broker has a new epoch; the old cursor cannot be replayed
	// because the sequence restarted, so it gets replacement state.
	restarted := NewDecisionBroker(DecisionBrokerOptions{Store: st, Logger: testLogger()})
	defer restarted.Close()
	resumed, err := restarted.SubscribeDecisionStream(context.Background(), tenant, session, &DecisionStreamCursor{Epoch: epoch, Seq: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer resumed.Close()
	if !resumed.HasSnapshot() {
		t.Fatal("a foreign epoch must fall back to a snapshot")
	}
	snapshot := resumed.Snapshot()
	if len(snapshot) != 1 || snapshot[0].DecisionID != decision.DecisionID {
		t.Fatalf("snapshot after restart = %+v", snapshot)
	}
}

func TestDecisionStreamSlowSubscriberIsResynchronized(t *testing.T) {
	broker := newStreamBroker(t)
	tenant, session := uuid.New(), uuid.New()
	sub, err := broker.SubscribeDecisionStream(context.Background(), tenant, session, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	// Never read: the live queue overflows and the broker closes the channel so
	// the reader must take a fresh snapshot.
	for i := 0; i < decisionStreamSubscriberBuffer+8; i++ {
		if _, _, err := broker.Open(context.Background(), OpenDecisionRequest{
			TenantID: tenant, SessionID: session, RequestID: "slow-" + uuid.NewString(), Prompt: "?",
		}); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case _, ok := <-sub.Events():
			if !ok {
				return // overflow observed
			}
		case <-deadline:
			t.Fatal("the slow subscriber channel never closed")
		}
	}
}

func TestDecisionPauseFreezesTimeoutAndSurvivesRestart(t *testing.T) {
	st := NewMemoryDecisionStore()
	tenant, session := uuid.New(), uuid.New()
	first := NewDecisionBroker(DecisionBrokerOptions{Store: st, Logger: testLogger()})
	decision, _, err := first.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "pause", Prompt: "Approve?",
		Options: []DecisionOption{{ID: "yes"}}, Timeout: 60 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	decisionID := uuid.MustParse(decision.DecisionID)
	paused, duplicate, err := first.AdjustDecisionDeadline(context.Background(), AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, Mode: DecisionDeadlinePause,
	})
	if err != nil || duplicate {
		t.Fatalf("pause: %v duplicate=%v", err, duplicate)
	}
	if !paused.Paused || paused.PausedAt == nil || paused.Status != DecisionOpen {
		t.Fatalf("paused decision = %+v", paused)
	}
	originalDeadline := paused.Deadline
	// A second pause is a no-op.
	if again, duplicate, err := first.AdjustDecisionDeadline(context.Background(), AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, Mode: DecisionDeadlinePause,
	}); err != nil || !duplicate || !again.Deadline.Equal(originalDeadline) {
		t.Fatalf("repeat pause: %v duplicate=%v deadline=%s", err, duplicate, again.Deadline)
	}
	// The original deadline passes while paused: the timer must not fire.
	time.Sleep(90 * time.Millisecond)
	if got, found := first.Get(context.Background(), tenant, session, decisionID); !found || got.Status != DecisionOpen || !got.Paused {
		t.Fatalf("paused decision expired: %+v found=%v", got, found)
	}
	first.Close()

	// Restart: the frozen state comes from the same durable store, not memory.
	restarted := NewDecisionBroker(DecisionBrokerOptions{Store: st, Logger: testLogger()})
	defer restarted.Close()
	reloaded, found := restarted.Get(context.Background(), tenant, session, decisionID)
	if !found || !reloaded.Paused || reloaded.Status != DecisionOpen {
		t.Fatalf("restarted paused state = %+v found=%v", reloaded, found)
	}
	if !reloaded.Deadline.Equal(originalDeadline) || reloaded.PausedAt == nil {
		t.Fatalf("restart lost the frozen deadline: %+v", reloaded)
	}

	sub, err := restarted.SubscribeDecisionStream(context.Background(), tenant, session, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	if !sub.HasSnapshot() || len(sub.Snapshot()) != 1 || !sub.Snapshot()[0].Paused {
		t.Fatalf("snapshot after restart = %+v", sub.Snapshot())
	}
	resumed, duplicate, err := restarted.AdjustDecisionDeadline(context.Background(), AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, Mode: DecisionDeadlineResume,
	})
	if err != nil || duplicate || resumed.Paused || resumed.PausedAt != nil {
		t.Fatalf("resume: %v duplicate=%v decision=%+v", err, duplicate, resumed)
	}
	if !resumed.Deadline.After(time.Now()) {
		t.Fatalf("resumed deadline is not in the future: %s", resumed.Deadline)
	}
	event := nextDecisionEvent(t, sub, 2*time.Second)
	if event.Type != DecisionEventResumed || event.Decision.Paused {
		t.Fatalf("resumed event = %+v", event)
	}
	// The resumed timer fires and is emitted on the same stream.
	timedOut := nextDecisionEvent(t, sub, 3*time.Second)
	if timedOut.Type != DecisionEventTimedOut || timedOut.Decision.Status != DecisionTimedOut {
		t.Fatalf("resumed timeout = %+v", timedOut)
	}
}

func TestDecisionAdjustmentRequestIDIsBounded(t *testing.T) {
	broker := newStreamBroker(t)
	tenant, session := uuid.New(), uuid.New()
	decision, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "bounded-id", Prompt: "Approve?",
		Options: []DecisionOption{{ID: "yes"}}, Timeout: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	decisionID := uuid.MustParse(decision.DecisionID)
	overLimit := strings.Repeat("x", maxDecisionRequestIDLen+1)
	for _, mode := range []string{DecisionDeadlinePause, DecisionDeadlineResume, DecisionDeadlineExtend} {
		_, _, err := broker.AdjustDecisionDeadline(context.Background(), AdjustDecisionDeadlineRequest{
			TenantID: tenant, SessionID: session, DecisionID: decisionID,
			Mode: mode, Seconds: 1, RequestID: overLimit,
		})
		if !errors.Is(err, ErrInvalidDecision) {
			t.Fatalf("%s with an over-long requestId: %v, want ErrInvalidDecision", mode, err)
		}
	}
	// A rejected request is not a fact: nothing was journaled.
	got, found := broker.Get(context.Background(), tenant, session, decisionID)
	if !found || got.Seq != decision.Seq || len(got.Events) != len(decision.Events) {
		t.Fatalf("an over-long requestId changed the decision: seq=%d events=%d", got.Seq, len(got.Events))
	}
	// The boundary itself is accepted, and its retry is one fact.
	atLimit := strings.Repeat("y", maxDecisionRequestIDLen)
	extended, duplicate, err := broker.AdjustDecisionDeadline(context.Background(), AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID,
		Mode: DecisionDeadlineExtend, Seconds: 1, RequestID: atLimit,
	})
	if err != nil || duplicate {
		t.Fatalf("extend at the requestId limit: %v duplicate=%v", err, duplicate)
	}
	retry, duplicate, err := broker.AdjustDecisionDeadline(context.Background(), AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID,
		Mode: DecisionDeadlineExtend, Seconds: 1, RequestID: atLimit,
	})
	if err != nil || !duplicate || !retry.Deadline.Equal(extended.Deadline) {
		t.Fatalf("retry at the requestId limit: %v duplicate=%v deadline=%s", err, duplicate, retry.Deadline)
	}
}

func TestDecisionExtendIsIdempotentAndTerminalRefusesControl(t *testing.T) {
	broker := newStreamBroker(t)
	tenant, session := uuid.New(), uuid.New()
	decision, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "extend", Prompt: "Approve?",
		Options: []DecisionOption{{ID: "yes"}}, Timeout: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	decisionID := uuid.MustParse(decision.DecisionID)

	extended, duplicate, err := broker.AdjustDecisionDeadline(context.Background(), AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, Mode: DecisionDeadlineExtend,
		Seconds: 1, RequestID: "extend-1",
	})
	if err != nil || duplicate {
		t.Fatalf("extend: %v duplicate=%v", err, duplicate)
	}
	extendedDeadline := extended.Deadline
	if !extendedDeadline.After(decision.Deadline) {
		t.Fatalf("extend did not move the deadline: %s -> %s", decision.Deadline, extendedDeadline)
	}
	retry, duplicate, err := broker.AdjustDecisionDeadline(context.Background(), AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, Mode: DecisionDeadlineExtend,
		Seconds: 1, RequestID: "extend-1",
	})
	if err != nil || !duplicate || !retry.Deadline.Equal(extendedDeadline) {
		t.Fatalf("extend retry: %v duplicate=%v deadline=%s", err, duplicate, retry.Deadline)
	}
	// The original 50ms deadline has passed; the extended one has not.
	time.Sleep(80 * time.Millisecond)
	if got, _ := broker.Get(context.Background(), tenant, session, decisionID); got.Status != DecisionOpen {
		t.Fatalf("extended decision expired early: %+v", got)
	}

	if _, _, err := broker.AdjustDecisionDeadline(context.Background(), AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, Mode: DecisionDeadlineExtend,
		Seconds: 0,
	}); !errors.Is(err, ErrInvalidDecision) {
		t.Fatalf("zero seconds: %v", err)
	}
	if _, _, err := broker.AdjustDecisionDeadline(context.Background(), AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, Mode: "nonsense",
	}); !errors.Is(err, ErrInvalidDecision) {
		t.Fatalf("unknown mode: %v", err)
	}

	if _, _, err := broker.Answer(context.Background(), AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, OptionID: "yes",
	}); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{DecisionDeadlinePause, DecisionDeadlineResume, DecisionDeadlineExtend} {
		if _, _, err := broker.AdjustDecisionDeadline(context.Background(), AdjustDecisionDeadlineRequest{
			TenantID: tenant, SessionID: session, DecisionID: decisionID, Mode: mode, Seconds: 1,
		}); !errors.Is(err, ErrDecisionClosed) {
			t.Fatalf("%s on terminal: %v", mode, err)
		}
	}

	other, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "late", Prompt: "?",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := broker.AdjustDecisionDeadline(context.Background(), AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(other.DecisionID),
		Mode: DecisionDeadlinePause,
	}); err != nil {
		t.Fatalf("pause fresh decision: %v", err)
	}
}

func TestDecisionDeadlineBoundaryIsTerminal(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	broker := NewDecisionBroker(DecisionBrokerOptions{
		Store:  NewMemoryDecisionStore(),
		Logger: testLogger(),
		Now:    func() time.Time { return now },
	})
	defer broker.Close()
	tenant, session := uuid.New(), uuid.New()
	decision, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "boundary", Prompt: "?", Timeout: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Exactly at the deadline is terminal: "reached", not "strictly past". A
	// pause must not be able to freeze a countdown whose deadline already won.
	now = decision.Deadline
	got, found := broker.Get(context.Background(), tenant, session, uuid.MustParse(decision.DecisionID))
	if !found || got.Status != DecisionTimedOut {
		t.Fatalf("deadline boundary = %+v found=%v", got, found)
	}
	if _, _, err := broker.AdjustDecisionDeadline(context.Background(), AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(decision.DecisionID),
		Mode: DecisionDeadlinePause,
	}); !errors.Is(err, ErrDecisionClosed) {
		t.Fatalf("pause at the deadline boundary: %v", err)
	}
}

func TestDecisionPauseOnOverdueDecisionExpiresIt(t *testing.T) {
	broker := newStreamBroker(t)
	tenant, session := uuid.New(), uuid.New()
	decision, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "overdue", Prompt: "?", Timeout: 10 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := broker.SubscribeDecisionStream(context.Background(), tenant, session, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	time.Sleep(30 * time.Millisecond)
	if _, _, err := broker.AdjustDecisionDeadline(context.Background(), AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(decision.DecisionID),
		Mode: DecisionDeadlinePause,
	}); !errors.Is(err, ErrDecisionClosed) {
		t.Fatalf("pause of an overdue decision: %v", err)
	}
	// The lazy expiry is a real transition and is emitted.
	deadline := time.After(2 * time.Second)
	for {
		select {
		case event, ok := <-sub.Events():
			if !ok {
				t.Fatal("stream closed")
			}
			if event.Type == DecisionEventTimedOut && event.Decision.DecisionID == decision.DecisionID {
				return
			}
		case <-deadline:
			t.Fatal("no timed_out event for the overdue decision")
		}
	}
}

// TestDecisionAdjustmentJournalIsBounded is the 4000-extend pressure gate: the
// journal and every stream frame stay small, and further adjustments are
// refused instead of growing the row without bound.
func TestDecisionAdjustmentJournalIsBounded(t *testing.T) {
	broker := newStreamBroker(t)
	tenant, session := uuid.New(), uuid.New()
	decision, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "bounded", Prompt: "Approve?",
		Options: []DecisionOption{{ID: "yes"}}, Timeout: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := broker.SubscribeDecisionStream(context.Background(), tenant, session, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()

	successes, rejected := 0, 0
	for i := 0; i < 4000; i++ {
		_, _, err := broker.AdjustDecisionDeadline(context.Background(), AdjustDecisionDeadlineRequest{
			TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(decision.DecisionID),
			Mode: DecisionDeadlineExtend, Seconds: 1, RequestID: fmt.Sprintf("ext-%d", i),
		})
		switch {
		case err == nil:
			successes++
		case errors.Is(err, ErrDecisionAdjustmentLimit):
			rejected++
		default:
			t.Fatalf("extend %d: %v", i, err)
		}
	}
	if successes != maxDecisionAdjustments {
		t.Fatalf("successful adjustments = %d, want %d", successes, maxDecisionAdjustments)
	}
	if rejected == 0 {
		t.Fatal("the 4000-extend loop never hit the adjustment limit")
	}
	got, found := broker.Get(context.Background(), tenant, session, uuid.MustParse(decision.DecisionID))
	if !found {
		t.Fatal("decision disappeared")
	}
	if count := decisionAdjustmentCount(got.Events); count != maxDecisionAdjustments {
		t.Fatalf("journal adjustment entries = %d, want %d", count, maxDecisionAdjustments)
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > 64*1024 {
		t.Fatalf("bounded decision JSON = %d bytes, want <= 64KiB", len(raw))
	}
	// Every emitted frame carries render fields only.
	for i := 0; i < successes; i++ {
		event := nextDecisionEvent(t, sub, 2*time.Second)
		if event.Type != DecisionEventExtended {
			t.Fatalf("event %d = %+v", i, event)
		}
		if event.Decision.Events != nil {
			t.Fatalf("stream event %d carries the journal", i)
		}
		frame, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		if len(frame) > 8*1024 {
			t.Fatalf("stream event %d = %d bytes, want <= 8KiB", i, len(frame))
		}
	}
	// The decision is still answerable after the cap.
	if answered, _, err := broker.Answer(context.Background(), AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(decision.DecisionID), OptionID: "yes",
	}); err != nil || answered.Status != DecisionAnswered {
		t.Fatalf("answer after the cap: %v %+v", err, answered)
	}
}

func TestDecisionStreamReclaimsIdleSessions(t *testing.T) {
	broker := newStreamBroker(t)
	tenant, session := uuid.New(), uuid.New()
	if _, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "idle", Prompt: "?",
	}); err != nil {
		t.Fatal(err)
	}
	if count := broker.streamCount(); count != 0 {
		t.Fatalf("a decision with no reader created %d streams", count)
	}
	sub, err := broker.SubscribeDecisionStream(context.Background(), tenant, session, nil)
	if err != nil {
		t.Fatal(err)
	}
	if count := broker.streamCount(); count != 1 {
		t.Fatalf("streams with one reader = %d", count)
	}
	sub.Close()
	if count := broker.streamCount(); count != 0 {
		t.Fatalf("idle stream was not reclaimed: %d", count)
	}
}

// streamCount is a test-only view of the broker's live session streams.
func (b *DecisionBroker) streamCount() int {
	b.streamMu.Lock()
	defer b.streamMu.Unlock()
	return len(b.streams)
}

// TestDecisionResumeAtAdjustmentCap: the cap must never trap a decision in the
// paused state; the resume that re-arms the timer is the one over-cap entry.
func TestDecisionResumeAtAdjustmentCap(t *testing.T) {
	broker := newStreamBroker(t)
	tenant, session := uuid.New(), uuid.New()
	decision, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "cap-resume", Prompt: "?", Timeout: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	decisionID := uuid.MustParse(decision.DecisionID)
	for i := 0; i < maxDecisionAdjustments-1; i++ {
		if _, _, err := broker.AdjustDecisionDeadline(context.Background(), AdjustDecisionDeadlineRequest{
			TenantID: tenant, SessionID: session, DecisionID: decisionID,
			Mode: DecisionDeadlineExtend, Seconds: 1, RequestID: fmt.Sprintf("cap-%d", i),
		}); err != nil {
			t.Fatalf("extend %d: %v", i, err)
		}
	}
	// The 64th entry pauses.
	if _, _, err := broker.AdjustDecisionDeadline(context.Background(), AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, Mode: DecisionDeadlinePause,
	}); err != nil {
		t.Fatalf("pause at the cap: %v", err)
	}
	resumed, duplicate, err := broker.AdjustDecisionDeadline(context.Background(), AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, Mode: DecisionDeadlineResume,
	})
	if err != nil || duplicate || resumed.Paused {
		t.Fatalf("resume at the cap: %v duplicate=%v decision=%+v", err, duplicate, resumed)
	}
	if count := decisionAdjustmentCount(resumed.Events); count != maxDecisionAdjustments+1 {
		t.Fatalf("adjustment entries = %d, want cap+1", count)
	}
	if _, _, err := broker.AdjustDecisionDeadline(context.Background(), AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, Mode: DecisionDeadlineExtend, Seconds: 1,
	}); !errors.Is(err, ErrDecisionAdjustmentLimit) {
		t.Fatalf("extend after the over-cap resume: %v", err)
	}
}

func TestDecisionStreamBrokerCloseWakesReaders(t *testing.T) {
	broker := newStreamBroker(t)
	tenant, session := uuid.New(), uuid.New()
	sub, err := broker.SubscribeDecisionStream(context.Background(), tenant, session, nil)
	if err != nil {
		t.Fatal(err)
	}
	broker.Close()
	select {
	case _, ok := <-sub.Events():
		if ok {
			t.Fatal("broker close must close the subscriber channel")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("broker close did not wake the reader")
	}
	if _, err := broker.SubscribeDecisionStream(context.Background(), tenant, session, nil); !errors.Is(err, ErrDecisionBrokerClosed) {
		t.Fatalf("subscribe after close = %v", err)
	}
}

func TestDecisionStreamSubscriberLimit(t *testing.T) {
	broker := newStreamBroker(t)
	tenant, session := uuid.New(), uuid.New()
	subs := make([]*DecisionStreamSubscription, 0, maxDecisionStreamSubscribers)
	for i := 0; i < maxDecisionStreamSubscribers; i++ {
		sub, err := broker.SubscribeDecisionStream(context.Background(), tenant, session, nil)
		if err != nil {
			t.Fatalf("subscriber %d: %v", i, err)
		}
		subs = append(subs, sub)
	}
	if _, err := broker.SubscribeDecisionStream(context.Background(), tenant, session, nil); !errors.Is(err, ErrDecisionStreamSaturated) {
		t.Fatalf("over-budget subscription = %v, want ErrDecisionStreamSaturated", err)
	}
	subs[0].Close()
	extra, err := broker.SubscribeDecisionStream(context.Background(), tenant, session, nil)
	if err != nil {
		t.Fatalf("a freed slot must be reusable: %v", err)
	}
	extra.Close()
	for _, sub := range subs[1:] {
		sub.Close()
	}
}

func TestDecisionStreamForeignSessionCursorSnapshots(t *testing.T) {
	broker := newStreamBroker(t)
	tenant, sessionA, sessionB := uuid.New(), uuid.New(), uuid.New()
	subA, err := broker.SubscribeDecisionStream(context.Background(), tenant, sessionA, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer subA.Close()
	if _, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: sessionA, RequestID: "a", Prompt: "A?",
	}); err != nil {
		t.Fatal(err)
	}
	if event := nextDecisionEvent(t, subA, 2*time.Second); event.Seq != 1 {
		t.Fatalf("session A event = %+v", event)
	}
	subB, err := broker.SubscribeDecisionStream(context.Background(), tenant, sessionB,
		&DecisionStreamCursor{Epoch: subA.Epoch(), Seq: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer subB.Close()
	if !subB.HasSnapshot() {
		t.Fatal("a cursor from another session must fall back to a snapshot")
	}
}

// TestDecisionStreamRecreatedInstanceRejectsOldCursor: reclaiming a stream
// starts a new instance with a new epoch, so a cursor from the old instance
// cannot replay into the new sequence and skip its snapshot.
func TestDecisionStreamRecreatedInstanceRejectsOldCursor(t *testing.T) {
	broker := newStreamBroker(t)
	tenant, session := uuid.New(), uuid.New()
	oldSub, err := broker.SubscribeDecisionStream(context.Background(), tenant, session, nil)
	if err != nil {
		t.Fatal(err)
	}
	oldEpoch := oldSub.Epoch()
	if _, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "old", Prompt: "?",
	}); err != nil {
		t.Fatal(err)
	}
	if event := nextDecisionEvent(t, oldSub, 2*time.Second); event.Seq != 1 {
		t.Fatalf("old instance event = %+v", event)
	}
	oldSub.Close() // last subscriber: the stream instance is reclaimed

	newSub, err := broker.SubscribeDecisionStream(context.Background(), tenant, session, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer newSub.Close()
	if !newSub.HasSnapshot() {
		t.Fatal("a recreated stream must start from a snapshot")
	}
	if newSub.Epoch() == oldEpoch {
		t.Fatal("a recreated stream reused the old epoch")
	}
	if _, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "new", Prompt: "?",
	}); err != nil {
		t.Fatal(err)
	}
	if event := nextDecisionEvent(t, newSub, 2*time.Second); event.Seq != 1 {
		t.Fatalf("new instance event = %+v", event)
	}
	oldCursor, err := broker.SubscribeDecisionStream(context.Background(), tenant, session,
		&DecisionStreamCursor{Epoch: oldEpoch, Seq: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer oldCursor.Close()
	if !oldCursor.HasSnapshot() {
		t.Fatal("a cursor from a reclaimed stream instance must snapshot")
	}
}

// decisionStreamDrainWait bounds one transition's delivery to the test's live
// reader. The read is synchronous (one event per Open), so this is a hang
// guard, not a latency SLA.
const decisionStreamDrainWait = 30 * time.Second

func TestDecisionStreamRingEvictionSnapshots(t *testing.T) {
	broker := newStreamBroker(t)
	tenant, session := uuid.New(), uuid.New()
	// Keep one live reader for the whole fill. Closing the last subscriber
	// releases the session's stream (and its ring), so a later resubscribe
	// would form a new stream epoch and snapshot for the wrong reason. Each
	// transition is drained in this goroutine right after the Open that
	// published it: a concurrent drainer can be starved on a loaded runner,
	// overflow the subscriber buffer, and make the broker evict the reader —
	// which releases the stream (this is its only subscriber) and its ring,
	// turning the eviction assertion into a false negative.
	sub, err := broker.SubscribeDecisionStream(context.Background(), tenant, session, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	for i := 0; i < decisionStreamRing+2; i++ {
		if _, _, err := broker.Open(context.Background(), OpenDecisionRequest{
			TenantID: tenant, SessionID: session, RequestID: fmt.Sprintf("ring-%d", i), Prompt: "?",
		}); err != nil {
			t.Fatal(err)
		}
		select {
		case <-sub.Events():
		case <-time.After(decisionStreamDrainWait):
			t.Fatalf("ring-%d transition was not delivered within %s", i, decisionStreamDrainWait)
		}
	}
	broker.streamMu.Lock()
	stream := broker.streams[sessionStreamKey(tenant, session)]
	oldest := int64(0)
	if stream != nil && len(stream.ring) > 0 {
		oldest = stream.ring[0].Seq
	}
	broker.streamMu.Unlock()
	if oldest <= 2 {
		t.Fatalf("ring oldest seq = %d, want the cursor evicted", oldest)
	}
	// The cursor is older than the retained ring but still belongs to the
	// live stream instance: only the eviction fallback can answer it. An
	// epoch mismatch or a recreated stream would make this pass vacuously.
	cursor := &DecisionStreamCursor{Epoch: sub.Epoch(), Seq: 1}
	resumed, err := broker.SubscribeDecisionStream(context.Background(), tenant, session, cursor)
	if err != nil {
		t.Fatal(err)
	}
	defer resumed.Close()
	if !resumed.HasSnapshot() {
		t.Fatal("an evicted cursor must fall back to a snapshot")
	}
	if resumed.Epoch() != sub.Epoch() {
		t.Fatalf("eviction fallback changed the stream epoch: %q -> %q", sub.Epoch(), resumed.Epoch())
	}
	if len(resumed.Replay()) != 0 {
		t.Fatalf("an evicted cursor must not replay: %+v", resumed.Replay())
	}

	// Negative control: a cursor just inside the retained window replays the
	// tail instead of snapshotting, so the branch above is the eviction rule
	// and not the only behavior the ring has.
	inside, err := broker.SubscribeDecisionStream(context.Background(), tenant, session,
		&DecisionStreamCursor{Epoch: sub.Epoch(), Seq: oldest - 1})
	if err != nil {
		t.Fatal(err)
	}
	defer inside.Close()
	if inside.HasSnapshot() {
		t.Fatal("a cursor inside the retained ring must replay, not snapshot")
	}
	replay := inside.Replay()
	if len(replay) != decisionStreamRing || replay[0].Seq != oldest {
		t.Fatalf("replay = %d events starting at %d, want %d starting at %d",
			len(replay), replay[0].Seq, decisionStreamRing, oldest)
	}
}

func TestDecisionStreamRearmsTimeoutAfterRestart(t *testing.T) {
	st := NewMemoryDecisionStore()
	tenant, session := uuid.New(), uuid.New()
	first := NewDecisionBroker(DecisionBrokerOptions{Store: st, Logger: testLogger()})
	decision, _, err := first.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "rearm", Prompt: "?", Timeout: 250 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	first.Close()

	restarted := NewDecisionBroker(DecisionBrokerOptions{Store: st, Logger: testLogger()})
	defer restarted.Close()
	sub, err := restarted.SubscribeDecisionStream(context.Background(), tenant, session, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	if event := nextDecisionEvent(t, sub, 3*time.Second); event.Type != DecisionEventTimedOut || event.Decision.DecisionID != decision.DecisionID {
		t.Fatalf("restart re-arm event = %+v", event)
	}
}

func TestDecisionLazyListExpiryEmits(t *testing.T) {
	now := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	broker := NewDecisionBroker(DecisionBrokerOptions{
		Store: NewMemoryDecisionStore(), Logger: testLogger(),
		Now: func() time.Time { return now },
	})
	defer broker.Close()
	tenant, session := uuid.New(), uuid.New()
	decision, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "lazy", Prompt: "?", Timeout: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := broker.SubscribeDecisionStream(context.Background(), tenant, session, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	now = now.Add(2 * time.Minute)
	decisions, err := broker.List(context.Background(), tenant, session)
	if err != nil {
		t.Fatal(err)
	}
	if len(decisions) != 1 || decisions[0].Status != DecisionTimedOut {
		t.Fatalf("lazy list = %+v", decisions)
	}
	if event := nextDecisionEvent(t, sub, 2*time.Second); event.Type != DecisionEventTimedOut || event.Decision.DecisionID != decision.DecisionID {
		t.Fatalf("lazy expiry event = %+v", event)
	}
}

// TestDecisionListExpiresWhenDeadlinePassesBetweenClockReads pins the
// fresh-clock loop: List reads before the deadline, ensureTimeout then reads at
// it. The row must expire, not be left open without a timer.
func TestDecisionListExpiresWhenDeadlinePassesBetweenClockReads(t *testing.T) {
	t0 := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	now := t0
	broker := NewDecisionBroker(DecisionBrokerOptions{
		Store: NewMemoryDecisionStore(), Logger: testLogger(),
		Now: func() time.Time { return now },
	})
	defer broker.Close()
	tenant, session := uuid.New(), uuid.New()
	decision, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "gap", Prompt: "?", Timeout: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	broker.now = func() time.Time {
		calls++
		if calls == 1 {
			return t0 // List's per-row read: still before the deadline
		}
		return decision.Deadline // ensureTimeout and expireRow: at the deadline
	}
	decisions, err := broker.List(context.Background(), tenant, session)
	if err != nil {
		t.Fatal(err)
	}
	if len(decisions) != 1 || decisions[0].Status != DecisionTimedOut {
		t.Fatalf("gap list = %+v", decisions)
	}
	if calls < 3 {
		t.Fatalf("clock reads = %d, want List + ensureTimeout + expire", calls)
	}
}

func TestDecisionTerminalClearsPausedState(t *testing.T) {
	broker := newStreamBroker(t)
	tenant, session := uuid.New(), uuid.New()
	decision, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "clear", Prompt: "?",
		Options: []DecisionOption{{ID: "yes"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := broker.AdjustDecisionDeadline(context.Background(), AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(decision.DecisionID),
		Mode: DecisionDeadlinePause,
	}); err != nil {
		t.Fatal(err)
	}
	answered, _, err := broker.Answer(context.Background(), AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(decision.DecisionID), OptionID: "yes",
	})
	if err != nil {
		t.Fatal(err)
	}
	if answered.Status != DecisionAnswered || answered.Paused || answered.PausedAt != nil {
		t.Fatalf("answered paused state = %+v", answered)
	}

	second, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "clear-cancel", Prompt: "?",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := broker.AdjustDecisionDeadline(context.Background(), AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(second.DecisionID),
		Mode: DecisionDeadlinePause,
	}); err != nil {
		t.Fatal(err)
	}
	if changed := broker.CancelSession(context.Background(), tenant, session, "session cancelled"); changed != 1 {
		t.Fatalf("CancelSession changed %d", changed)
	}
	cancelled, found := broker.Get(context.Background(), tenant, session, uuid.MustParse(second.DecisionID))
	if !found || cancelled.Status != DecisionCancelled || cancelled.Paused || cancelled.PausedAt != nil {
		t.Fatalf("cancelled paused state = %+v", cancelled)
	}
}

func TestDecisionExtendCapsAt24Hours(t *testing.T) {
	t0 := time.Date(2026, 4, 5, 6, 7, 8, 0, time.UTC)
	broker := NewDecisionBroker(DecisionBrokerOptions{
		Store: NewMemoryDecisionStore(), Logger: testLogger(),
		Now: func() time.Time { return t0 },
	})
	defer broker.Close()
	tenant, session := uuid.New(), uuid.New()
	decision, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "cap", Prompt: "?", Timeout: 5 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	extended, _, err := broker.AdjustDecisionDeadline(context.Background(), AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(decision.DecisionID),
		Mode: DecisionDeadlineExtend, Seconds: 1 << 40,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !extended.Deadline.Equal(t0.Add(maxDecisionTimeout)) {
		t.Fatalf("capped deadline = %s, want %s", extended.Deadline, t0.Add(maxDecisionTimeout))
	}
}

func TestDecisionAdjustmentRecordsActor(t *testing.T) {
	broker := newStreamBroker(t)
	tenant, session := uuid.New(), uuid.New()
	decision, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "actor", Prompt: "?",
	})
	if err != nil {
		t.Fatal(err)
	}
	paused, _, err := broker.AdjustDecisionDeadline(context.Background(), AdjustDecisionDeadlineRequest{
		TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(decision.DecisionID),
		Mode: DecisionDeadlinePause, Actor: "alice", ActorKind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	last := paused.Events[len(paused.Events)-1]
	if last.Type != DecisionEventPaused || last.Actor != "alice" || last.ActorKind != "human" {
		t.Fatalf("paused journal entry = %+v", last)
	}
}
