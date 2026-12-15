package harnessext

// Skip primitive, multi-question decisions and per-question locks (change
// keel-decision-batch-skip). The tests drive the real broker and its real
// stream: every event asserted here is produced by the same path that persists
// the transition.

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

func multiQuestions() []DecisionQuestion {
	return []DecisionQuestion{
		{
			QuestionID: "q1", Prompt: "Which environment?",
			Options:     []DecisionOption{{ID: "prod", Label: "Prod"}, {ID: "stage", Label: "Stage"}},
			SkipAllowed: true,
		},
		{
			QuestionID: "q2", Prompt: "Which region?",
			Options:     []DecisionOption{{ID: "eu", Label: "EU"}, {ID: "us", Label: "US"}},
			SkipAllowed: true,
		},
	}
}

func openBatch(t *testing.T, broker *DecisionBroker, tenant, session uuid.UUID, questions []DecisionQuestion) Decision {
	t.Helper()
	decision, created, err := broker.Open(context.Background(), OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "batch-" + uuid.NewString(),
		Kind: "clarify", Prompt: "A few questions", Questions: questions, Timeout: time.Minute,
	})
	if err != nil || !created {
		t.Fatalf("open batch: err=%v created=%v", err, created)
	}
	return decision
}

func TestDecisionBatchValidation(t *testing.T) {
	broker := NewDecisionBroker(DecisionBrokerOptions{Store: NewMemoryDecisionStore(), Logger: testLogger()})
	defer broker.Close()
	ctx := context.Background()
	tenant, session := uuid.New(), uuid.New()
	base := OpenDecisionRequest{TenantID: tenant, SessionID: session, RequestID: "bad", Kind: "clarify", Timeout: time.Minute}

	cases := []struct {
		name string
		mod  func(*OpenDecisionRequest)
	}{
		{"empty questionId", func(r *OpenDecisionRequest) {
			r.Questions = []DecisionQuestion{{QuestionID: "", Prompt: "?"}}
		}},
		{"duplicate questionId", func(r *OpenDecisionRequest) {
			r.Questions = []DecisionQuestion{{QuestionID: "q", Prompt: "a", Options: []DecisionOption{{ID: "a"}}}, {QuestionID: "q", Prompt: "b", Options: []DecisionOption{{ID: "b"}}}}
		}},
		{"duplicate option id", func(r *OpenDecisionRequest) {
			r.Questions = []DecisionQuestion{{QuestionID: "q", Prompt: "a", Options: []DecisionOption{{ID: "x"}, {ID: "x"}}}}
		}},
		{"question without prompt or options", func(r *OpenDecisionRequest) {
			r.Questions = []DecisionQuestion{{QuestionID: "q1", Prompt: "a", Options: []DecisionOption{{ID: "x"}}}, {QuestionID: "q2"}}
		}},
		{"multi approval", func(r *OpenDecisionRequest) {
			r.Kind = "approval.confirm"
			r.Questions = multiQuestions()
		}},
		{"top-level options on batch", func(r *OpenDecisionRequest) {
			r.Options = []DecisionOption{{ID: "x"}}
			r.Questions = multiQuestions()
		}},
	}
	for _, tc := range cases {
		req := base
		tc.mod(&req)
		if _, _, err := broker.Open(ctx, req); !errors.Is(err, ErrInvalidDecision) {
			t.Fatalf("%s: err=%v, want ErrInvalidDecision", tc.name, err)
		}
	}
	// Nothing was created by any rejected open.
	if decisions, err := broker.List(ctx, tenant, session); err != nil || len(decisions) != 0 {
		t.Fatalf("rejected opens created rows: %v err=%v", decisions, err)
	}
}

func TestDecisionBatchPartialLockAndFinalSettlement(t *testing.T) {
	broker := newStreamBroker(t)
	tenant, session := uuid.New(), uuid.New()
	ctx := context.Background()
	decision := openBatch(t, broker, tenant, session, multiQuestions())
	decisionID := uuid.MustParse(decision.DecisionID)

	if decision.Status != DecisionOpen || decision.Remaining != 2 || len(decision.Answers) != 0 || !decision.SkipAllowed {
		t.Fatalf("opened batch = %+v", decision)
	}

	sub, err := broker.SubscribeDecisionStream(ctx, tenant, session, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	// The subscribe returned a snapshot; this stream is for live events below.
	if got := sub.Snapshot(); len(got) != 1 || got[0].Remaining != 2 || len(got[0].Questions) != 2 {
		t.Fatalf("batch snapshot = %+v", got)
	}

	// Start a waiter before any answer: partial locks must not wake it.
	waited := make(chan Decision, 1)
	waitErr := make(chan error, 1)
	go func() {
		result, err := broker.Wait(context.Background(), tenant, session, decisionID)
		if err != nil {
			waitErr <- err
			return
		}
		waited <- result
	}()

	// First answer: stays open, locks q1, emits question_answered.
	partial, duplicate, err := broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, QuestionID: "q1", OptionID: "prod",
	})
	if err != nil || duplicate {
		t.Fatalf("partial answer: err=%v duplicate=%v", err, duplicate)
	}
	if partial.Status != DecisionOpen || partial.Remaining != 1 || len(partial.Answers) != 1 {
		t.Fatalf("partial decision = %+v", partial)
	}
	if got := partial.Answers["q1"]; got.OptionID != "prod" || got.QuestionID != "q1" || got.Skipped {
		t.Fatalf("q1 answer = %+v", got)
	}
	if partial.Answer != nil {
		t.Fatalf("batch partial must not set Answer: %+v", partial.Answer)
	}
	if last := partial.Events[len(partial.Events)-1]; last.Type != DecisionEventQuestionAnswered || last.Answer == nil || last.Answer.QuestionID != "q1" {
		t.Fatalf("partial journal = %+v", last)
	}
	if event := nextDecisionEvent(t, sub, 2*time.Second); event.Type != DecisionEventQuestionAnswered || event.Decision.Status != DecisionOpen || event.Decision.Remaining != 1 {
		t.Fatalf("partial stream event = %+v", event)
	}
	select {
	case result := <-waited:
		t.Fatalf("waiter woke after a partial answer: %+v", result)
	case err := <-waitErr:
		t.Fatalf("waiter errored: %v", err)
	case <-time.After(50 * time.Millisecond):
	}

	// Same answer replay: idempotent, no new journal/hook/stream.
	replay, duplicate, err := broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, QuestionID: "q1", OptionID: "prod",
	})
	if err != nil || !duplicate || len(replay.Events) != len(partial.Events) {
		t.Fatalf("duplicate partial: err=%v duplicate=%v events=%d", err, duplicate, len(replay.Events))
	}
	select {
	case event := <-sub.Events():
		t.Fatalf("a duplicate partial answer emitted: %+v", event)
	case <-time.After(50 * time.Millisecond):
	}

	// A locked question cannot change; the other question remains answerable.
	if _, _, err := broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, QuestionID: "q1", OptionID: "stage",
	}); !errors.Is(err, ErrDecisionConflict) {
		t.Fatalf("conflict on locked q1 = %v, want ErrDecisionConflict", err)
	}
	unknown, duplicate, err := broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, QuestionID: "q2", OptionID: "eu",
	})
	if err != nil || duplicate {
		t.Fatalf("q2 answer: err=%v duplicate=%v", err, duplicate)
	}
	if unknown.Status != DecisionAnswered || unknown.Remaining != 0 || len(unknown.Answers) != 2 {
		t.Fatalf("settled decision = %+v", unknown)
	}
	if got := unknown.Answers["q2"]; got.OptionID != "eu" || got.QuestionID != "q2" {
		t.Fatalf("q2 answer = %+v", got)
	}
	if unknown.AnsweredAt == nil {
		t.Fatal("settled batch has no AnsweredAt")
	}
	if last := unknown.Events[len(unknown.Events)-1]; last.Type != DecisionEventAnswered || last.Answer == nil || last.Answer.QuestionID != "q2" {
		t.Fatalf("final journal = %+v", last)
	}
	if event := nextDecisionEvent(t, sub, 2*time.Second); event.Type != DecisionEventAnswered || event.Decision.Status != DecisionAnswered || event.Decision.Remaining != 0 {
		t.Fatalf("final stream event = %+v", event)
	}
	select {
	case result := <-waited:
		if result.Status != DecisionAnswered || len(result.Answers) != 2 {
			t.Fatalf("waiter result = %+v", result)
		}
	case err := <-waitErr:
		t.Fatalf("waiter errored: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("waiter did not wake on the final answer")
	}
	// Replaying the final answer is idempotent.
	again, duplicate, err := broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, QuestionID: "q2", OptionID: "eu",
	})
	if err != nil || !duplicate || len(again.Events) != len(unknown.Events) {
		t.Fatalf("duplicate final: err=%v duplicate=%v", err, duplicate)
	}
	if _, _, err := broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, QuestionID: "q2", OptionID: "us",
	}); !errors.Is(err, ErrDecisionConflict) {
		t.Fatalf("conflicting final answer = %v, want conflict", err)
	}
}

func TestDecisionSkipAndApprovalRefusal(t *testing.T) {
	broker := NewDecisionBroker(DecisionBrokerOptions{Store: NewMemoryDecisionStore(), Logger: testLogger()})
	defer broker.Close()
	ctx := context.Background()
	tenant, session := uuid.New(), uuid.New()

	// A legacy single-question clarify decision can be skipped with an empty answer.
	opened, _, err := broker.Open(ctx, OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "skip-single", Kind: "clarify", Prompt: "Optional note?",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !opened.SkipAllowed {
		t.Fatalf("clarify single skipAllowed = false: %+v", opened)
	}
	skipped, duplicate, err := broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(opened.DecisionID), Skip: true,
	})
	if err != nil || duplicate {
		t.Fatalf("skip single: err=%v duplicate=%v", err, duplicate)
	}
	if skipped.Status != DecisionAnswered || skipped.Answer == nil || !skipped.Answer.Skipped ||
		skipped.Answer.OptionID != "" || skipped.Answer.Text != "" || skipped.Remaining != 0 {
		t.Fatalf("skipped decision = %+v", skipped)
	}
	if again, duplicate, err := broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(opened.DecisionID), Skip: true,
	}); err != nil || !duplicate || len(again.Events) != len(skipped.Events) {
		t.Fatalf("duplicate skip: err=%v duplicate=%v", err, duplicate)
	}

	// Approval kinds refuse skip; the decision stays open and unchanged.
	for _, kind := range []string{"approval", "approval.confirm", "sandbox.guardian"} {
		approvalDecision, _, err := broker.Open(ctx, OpenDecisionRequest{
			TenantID: tenant, SessionID: session, RequestID: "skip-" + kind, Kind: kind, Prompt: "Approve?",
			Options: []DecisionOption{{ID: "allow"}, {ID: "deny"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if approvalDecision.SkipAllowed {
			t.Fatalf("%s advertised skip: %+v", kind, approvalDecision)
		}
		_, _, err = broker.Answer(ctx, AnswerDecisionRequest{
			TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(approvalDecision.DecisionID), Skip: true,
		})
		if !errors.Is(err, ErrDecisionSkipNotAllowed) || !errors.Is(err, ErrInvalidDecision) {
			t.Fatalf("%s skip = %v, want ErrDecisionSkipNotAllowed/ErrInvalidDecision", kind, err)
		}
		unchanged, found := broker.Get(ctx, tenant, session, uuid.MustParse(approvalDecision.DecisionID))
		if !found || unchanged.Status != DecisionOpen || len(unchanged.Answers) != 0 || unchanged.Answer != nil {
			t.Fatalf("%s skip changed decision: %+v", kind, unchanged)
		}
	}

	// Skip cannot carry an answer value.
	open2, _, err := broker.Open(ctx, OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "skip-combo", Kind: "clarify", Prompt: "?",
		Options: []DecisionOption{{ID: "a"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(open2.DecisionID), Skip: true, Text: "x",
	}); !errors.Is(err, ErrInvalidDecision) {
		t.Fatalf("skip+text = %v", err)
	}
}

func TestDecisionBatchAllSkipAndSkipAllowed(t *testing.T) {
	broker := newStreamBroker(t)
	ctx := context.Background()
	tenant, session := uuid.New(), uuid.New()
	questions := []DecisionQuestion{
		{QuestionID: "q1", Prompt: "First?", Options: []DecisionOption{{ID: "a"}, {ID: "b"}}, SkipAllowed: true},
		{QuestionID: "q2", Prompt: "Second?", Options: []DecisionOption{{ID: "a"}, {ID: "b"}}, SkipAllowed: false},
	}
	decision := openBatch(t, broker, tenant, session, questions)
	decisionID := uuid.MustParse(decision.DecisionID)

	if _, _, err := broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, QuestionID: "q2", Skip: true,
	}); !errors.Is(err, ErrDecisionSkipNotAllowed) {
		t.Fatalf("skipAllowed=false skip = %v, want ErrDecisionSkipNotAllowed", err)
	}

	partial, duplicate, err := broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, QuestionID: "q1", Skip: true,
	})
	if err != nil || duplicate {
		t.Fatalf("skip q1: err=%v duplicate=%v", err, duplicate)
	}
	if partial.Status != DecisionOpen || partial.Remaining != 1 || !partial.Answers["q1"].Skipped || partial.Answers["q1"].QuestionID != "q1" {
		t.Fatalf("skipped q1 partial = %+v", partial)
	}
	settled, _, err := broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, QuestionID: "q2", OptionID: "a",
	})
	if err != nil {
		t.Fatal(err)
	}
	if settled.Status != DecisionAnswered || settled.Remaining != 0 || !settled.Answers["q1"].Skipped || settled.Answers["q2"].OptionID != "a" {
		t.Fatalf("settled = %+v", settled)
	}

	// All questions skipped on a decision that permits skip everywhere.
	allSkip := []DecisionQuestion{
		{QuestionID: "q1", Prompt: "A?", Options: []DecisionOption{{ID: "x"}}, SkipAllowed: true},
		{QuestionID: "q2", Prompt: "B?", Options: []DecisionOption{{ID: "y"}}, SkipAllowed: true},
	}
	second := openBatch(t, broker, tenant, session, allSkip)
	secondID := uuid.MustParse(second.DecisionID)
	for _, questionID := range []string{"q1", "q2"} {
		got, _, err := broker.Answer(ctx, AnswerDecisionRequest{
			TenantID: tenant, SessionID: session, DecisionID: secondID, QuestionID: questionID, Skip: true,
		})
		if err != nil {
			t.Fatalf("all-skip %s: %v", questionID, err)
		}
		if questionID == "q1" && got.Status != DecisionOpen {
			t.Fatalf("all-skip q1 settled early: %+v", got)
		}
		if questionID == "q2" && (got.Status != DecisionAnswered || got.Remaining != 0 || !got.Answers["q1"].Skipped || !got.Answers["q2"].Skipped) {
			t.Fatalf("all-skip final = %+v", got)
		}
	}
}

func TestDecisionSingleQuestionCompatibilityAndNormalization(t *testing.T) {
	broker := NewDecisionBroker(DecisionBrokerOptions{Store: NewMemoryDecisionStore(), Logger: testLogger()})
	defer broker.Close()
	ctx := context.Background()
	tenant, session := uuid.New(), uuid.New()

	opened, created, err := broker.Open(ctx, OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "one-q", Kind: "clarify",
		Questions: []DecisionQuestion{{
			QuestionID: "only", Prompt: "Pick one",
			Options: []DecisionOption{{ID: "a", Label: "A"}, {ID: "b", Label: "B"}}, SkipAllowed: true,
		}},
	})
	if err != nil || !created {
		t.Fatalf("open one question: err=%v created=%v", err, created)
	}
	if opened.Prompt != "Pick one" || len(opened.Options) != 2 || len(opened.Questions) != 1 || opened.Remaining != 1 || !opened.SkipAllowed {
		t.Fatalf("normalized single = %+v", opened)
	}
	// Legacy answer without questionId settles immediately.
	answered, duplicate, err := broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(opened.DecisionID), OptionID: "a",
	})
	if err != nil || duplicate || answered.Status != DecisionAnswered || answered.Remaining != 0 {
		t.Fatalf("legacy answer to one-question decision: err=%v duplicate=%v decision=%+v", err, duplicate, answered)
	}
	if answered.Answer == nil || answered.Answer.OptionID != "a" {
		t.Fatalf("single answer = %+v", answered.Answer)
	}
	// Wrong question id is an invalid request, not a silently ignored field.
	second, _, err := broker.Open(ctx, OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "one-q-id", Kind: "clarify",
		Questions: []DecisionQuestion{{QuestionID: "only", Prompt: "Pick one", Options: []DecisionOption{{ID: "a"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(second.DecisionID), QuestionID: "other", OptionID: "a",
	}); !errors.Is(err, ErrInvalidDecision) {
		t.Fatalf("unknown questionId on single = %v", err)
	}
	// Matching questionId works on a one-question decision.
	if got, _, err := broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(second.DecisionID), QuestionID: "only", OptionID: "a",
	}); err != nil || got.Answer == nil || got.Answer.QuestionID != "only" {
		t.Fatalf("questionId answer on one-question decision: err=%v decision=%+v", err, got)
	}
	// Legacy decision (no questions list) refuses a questionId.
	legacy, _, err := broker.Open(ctx, OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "legacy-q", Kind: "clarify", Prompt: "?",
		Options: []DecisionOption{{ID: "a"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(legacy.DecisionID), QuestionID: "q", OptionID: "a",
	}); !errors.Is(err, ErrInvalidDecision) {
		t.Fatalf("questionId on legacy decision = %v", err)
	}
}

func TestDecisionBatchWaitAndCrossSessionIsolation(t *testing.T) {
	broker := NewDecisionBroker(DecisionBrokerOptions{Store: NewMemoryDecisionStore(), Logger: testLogger()})
	defer broker.Close()
	ctx := context.Background()
	tenant, sessionA, sessionB := uuid.New(), uuid.New(), uuid.New()
	decision, created, err := broker.Open(ctx, OpenDecisionRequest{
		TenantID: tenant, SessionID: sessionA, RequestID: "same-request", Kind: "clarify",
		Questions: multiQuestions(), Timeout: time.Minute,
	})
	if err != nil || !created {
		t.Fatalf("open A: err=%v created=%v", err, created)
	}
	other, created, err := broker.Open(ctx, OpenDecisionRequest{
		TenantID: tenant, SessionID: sessionB, RequestID: "same-request", Kind: "clarify",
		Questions: multiQuestions(), Timeout: time.Minute,
	})
	if err != nil || !created || other.DecisionID == decision.DecisionID {
		t.Fatalf("same requestId in another session must be a distinct decision: %v %v %+v", err, created, other)
	}
	decisionID := uuid.MustParse(decision.DecisionID)
	if _, _, err := broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: sessionA, DecisionID: decisionID, QuestionID: "q1", OptionID: "prod",
	}); err != nil {
		t.Fatal(err)
	}
	// Session B cannot address session A's decision id.
	if _, _, err := broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: sessionB, DecisionID: decisionID, QuestionID: "q2", OptionID: "eu",
	}); !errors.Is(err, ErrDecisionNotFound) {
		t.Fatalf("cross-session answer = %v, want ErrDecisionNotFound", err)
	}
	if _, found := broker.Get(ctx, tenant, sessionB, decisionID); found {
		t.Fatal("decision leaked to another session")
	}
	if got, found := broker.Get(ctx, tenant, sessionA, decisionID); !found || got.Status != DecisionOpen || got.Remaining != 1 {
		t.Fatalf("session A decision changed: %+v found=%v", got, found)
	}
	// The other session's own decision is unaffected and settles independently.
	if got, _, err := broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: sessionB, DecisionID: uuid.MustParse(other.DecisionID), QuestionID: "q1", OptionID: "stage",
	}); err != nil || got.Status != DecisionOpen {
		t.Fatalf("session B own decision: err=%v decision=%+v", err, got)
	}
}

func TestDecisionSkipValidationMessage(t *testing.T) {
	broker := NewDecisionBroker(DecisionBrokerOptions{Store: NewMemoryDecisionStore(), Logger: testLogger()})
	defer broker.Close()
	ctx := context.Background()
	tenant, session := uuid.New(), uuid.New()
	opened, _, err := broker.Open(ctx, OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "approval-msg", Kind: "approval.confirm",
		Prompt: "Delete?", Options: []DecisionOption{{ID: "allow"}, {ID: "deny"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: uuid.MustParse(opened.DecisionID), Skip: true,
	})
	if !errors.Is(err, ErrDecisionSkipNotAllowed) || !strings.Contains(err.Error(), "deny") {
		t.Fatalf("approval skip error = %v, want skip sentinel mentioning deny", err)
	}
}

func TestDecisionBatchHookOnlyOnSettlement(t *testing.T) {
	bus := NewHookBus(HookBusOptions{Logger: testLogger(), Queue: 16, Workers: 1})
	defer bus.Close()
	var answered atomic.Int64
	if _, err := bus.Subscribe("batch-probe", HookOptions{Event: HookDecisionAnswered, Handler: func(context.Context, HookPayload) error {
		answered.Add(1)
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	broker := NewDecisionBroker(DecisionBrokerOptions{Store: NewMemoryDecisionStore(), Hooks: bus, Logger: testLogger()})
	defer broker.Close()
	ctx := context.Background()
	tenant, session := uuid.New(), uuid.New()
	decision := openBatch(t, broker, tenant, session, multiQuestions())
	decisionID := uuid.MustParse(decision.DecisionID)

	if _, _, err := broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, QuestionID: "q1", OptionID: "prod",
	}); err != nil {
		t.Fatal(err)
	}
	// A duplicate partial answer and a conflicting replay must not fire the hook.
	if _, duplicate, err := broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, QuestionID: "q1", OptionID: "prod",
	}); err != nil || !duplicate {
		t.Fatalf("duplicate partial: err=%v duplicate=%v", err, duplicate)
	}
	if _, _, err := broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, QuestionID: "q1", OptionID: "stage",
	}); !errors.Is(err, ErrDecisionConflict) {
		t.Fatalf("conflict partial = %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	if got := answered.Load(); got != 0 {
		t.Fatalf("partial answer emitted decision.answered hook %d times", got)
	}
	if _, _, err := broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, QuestionID: "q2", OptionID: "eu",
	}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 2*time.Second, func() bool { return answered.Load() == 1 }, "decision.answered hook after final answer")
	// Replaying the final answer is idempotent and must not emit a second hook.
	if _, duplicate, err := broker.Answer(ctx, AnswerDecisionRequest{
		TenantID: tenant, SessionID: session, DecisionID: decisionID, QuestionID: "q2", OptionID: "eu",
	}); err != nil || !duplicate {
		t.Fatalf("duplicate final: err=%v duplicate=%v", err, duplicate)
	}
	time.Sleep(50 * time.Millisecond)
	if got := answered.Load(); got != 1 {
		t.Fatalf("duplicate final emitted decision.answered hook %d times", got)
	}
}
