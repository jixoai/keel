package harnessext

// Decision stream and countdown control (change keel-decision-events). The
// tests drive the real broker: every frame asserted here is emitted by the same
// path that persists the transition (Open/Answer/CancelSession/expireIfDue/
// AdjustDecisionDeadline), not by a fake publisher.

import (
	"context"
	"errors"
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
	if sub.Epoch() == "" || sub.HeadSeq() != 1 {
		t.Fatalf("epoch=%q head=%d, want a named epoch and head 1", sub.Epoch(), sub.HeadSeq())
	}

	second, _, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "second", Prompt: "Second?",
		Options: []DecisionOption{{ID: "yes"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	opened := nextDecisionEvent(t, sub, 2*time.Second)
	if opened.Type != DecisionEventOpened || opened.Seq != 2 || opened.Decision.DecisionID != second.DecisionID {
		t.Fatalf("opened event = %+v", opened)
	}

	if _, _, err := broker.Answer(context.Background(), AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(second.DecisionID), OptionID: "yes",
	}); err != nil {
		t.Fatal(err)
	}
	answered := nextDecisionEvent(t, sub, 2*time.Second)
	if answered.Type != DecisionEventAnswered || answered.Seq != 3 || answered.Decision.Status != DecisionAnswered {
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
	if event := nextDecisionEvent(t, sub, 2*time.Second); event.Type != DecisionEventAnswered || event.Seq != 2 {
		t.Fatalf("answered = %+v", event)
	}
	cursor := &DecisionStreamCursor{Epoch: sub.Epoch(), Seq: 2}
	sub.Close()

	// While disconnected, one decision opens (seq 3). The reconnect must replay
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
	if len(replay) != 1 || replay[0].Seq != 3 || replay[0].Decision.DecisionID != second.DecisionID {
		t.Fatalf("replay = %+v", replay)
	}
	// A live transition continues after the replay.
	if _, _, err := broker.Answer(context.Background(), AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(second.DecisionID), OptionID: "yes",
	}); err != nil {
		t.Fatal(err)
	}
	live := nextDecisionEvent(t, resumed, 2*time.Second)
	if live.Type != DecisionEventAnswered || live.Seq != 4 {
		t.Fatalf("live = %+v", live)
	}

	// A cursor at the head resumes live-only: no snapshot, no replay.
	head, err := broker.SubscribeDecisionStream(context.Background(), tenant, session, &DecisionStreamCursor{Epoch: sub.Epoch(), Seq: 4})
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
