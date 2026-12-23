package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/provider"
	"github.com/jixoai/keel/internal/supervisor"
)

// scriptedToolStream returns a provider stream that issues one identical tool
// call for each entry of the script and then answers with a final text reply.
// The provider records every request's message list so the test can assert
// what the model saw.
type scriptedToolStream struct {
	calls    int
	requests []provider.LlmContext
}

func (s *scriptedToolStream) stream(toolName string, args json.RawMessage) provider.StreamFn {
	return func(ctx context.Context, model string, llm provider.LlmContext, cfg provider.StreamConfig) (*provider.AssistantMessageEventStream, error) {
		snapshot := provider.LlmContext{
			SystemPrompt: llm.SystemPrompt,
			Messages:     append(agentcore.MessageList(nil), llm.Messages...),
			Tools:        llm.Tools,
		}
		s.requests = append(s.requests, snapshot)
		index := len(s.requests) - 1
		msg := agentcore.AssistantMessage{RoleField: agentcore.RoleAssistant}
		if index < s.calls {
			msg.Content = agentcore.ContentList{
				agentcore.NewToolCallContent(fmt.Sprintf("call-%d", index+1), toolName, args),
			}
			msg.StopReason = agentcore.StopReasonToolUse
		} else {
			msg.Content = agentcore.ContentList{agentcore.NewTextContent("done")}
			msg.StopReason = agentcore.StopReasonEndTurn
		}
		stream := provider.NewAssistantMessageEventStream(4)
		go func() {
			defer stream.Close()
			_ = stream.Emit(ctx, provider.StreamStartEvent{Partial: msg})
			_ = stream.Emit(ctx, provider.StreamTextEvent{Partial: msg})
			_ = stream.Emit(ctx, provider.StreamDoneEvent{Message: msg})
		}()
		return stream, nil
	}
}

// runTurnLimitAttempt drives one in-memory run with the given scripted tool
// calls and runner knobs. It returns the attempt summary, the resulting events
// and the stream so assertions can inspect provider requests.
func runTurnLimitAttempt(t *testing.T, calls int, mutate func(*Runner)) (RunResult, []kernel.Event, *scriptedToolStream) {
	t.Helper()
	ctx := context.Background()
	mem := kernel.NewMemStore()
	kern := kernel.New(mem, kernel.Options{})
	tenant, session := uuid.New(), uuid.New()
	mem.CreateSession(tenant, session)
	mem.EnqueueRun(tenant, session)
	scope := kernel.Scope{TenantID: tenant, SessionID: session}
	if _, err := kern.Commit(ctx, kernel.CommitRequest{
		Scope: scope, Kind: kernel.KindUserMessage, RequestID: "r1",
		Payload: mustJSON(map[string]string{"text": "run tool"}),
	}); err != nil {
		t.Fatalf("commit input: %v", err)
	}
	scripted := &scriptedToolStream{calls: calls}
	runner := NewRunner(kern, kern, scripted.stream("echo", json.RawMessage(`{"x":"same"}`)), "fake", "fake", "", discardLog())
	runner.Tools.Register(fakeAgentTool{name: "echo"})
	runner.ToolAccess = AllowAllToolAccess{}
	runner.Guardrails = func() (supervisor.GuardrailPolicy, error) {
		return supervisor.GuardrailPolicy{}, nil
	}
	if mutate != nil {
		mutate(runner)
	}
	lease, err := kern.ClaimScope(ctx, scope, "turn-limit-test", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	res, err := runner.RunAttempt(ctx, lease)
	if err != nil {
		t.Fatalf("RunAttempt: %v", err)
	}
	if err := kern.Finish(ctx, kernel.FinishRequest{Lease: lease, Cursor: res.Cursor, ReadThrough: res.ReadThrough, MaxAttempts: 3}); err != nil {
		t.Fatalf("finish: %v", err)
	}
	events, err := kern.LoadEvents(ctx, scope, 0, 500)
	if err != nil {
		t.Fatalf("load events: %v", err)
	}
	return res, events, scripted
}

// TestDefaultMaxTurnsIsUnlimited proves issue #600 part A: the production
// default runs more than 8 turns without a max_turns stop, and MaxTurns=0 does
// not fall back to the old 8-turn cap.
func TestDefaultMaxTurnsIsUnlimited(t *testing.T) {
	t.Run("default runner completes 12 turns", func(t *testing.T) {
		res, events, scripted := runTurnLimitAttempt(t, 12, nil)
		if res.Summary.Turns != 13 {
			t.Fatalf("turns = %d, want 13 (12 tool turns + final answer)", res.Summary.Turns)
		}
		if res.Summary.StopReason != agentcore.StopReasonEndTurn {
			t.Fatalf("stopReason = %q, want %q (default must not cap at 8)", res.Summary.StopReason, agentcore.StopReasonEndTurn)
		}
		if len(scripted.requests) != 13 {
			t.Fatalf("provider requests = %d, want 13", len(scripted.requests))
		}
		if maxTurnsHit := countKindInKernel(events, string(kernel.KindGuardrailTripped)); maxTurnsHit != 0 {
			t.Fatalf("guardrail facts = %d, want 0 with guardrails off", maxTurnsHit)
		}
	})
	t.Run("explicit zero is unlimited", func(t *testing.T) {
		res, _, scripted := runTurnLimitAttempt(t, 10, func(r *Runner) { r.MaxTurns = 0 })
		if res.Summary.StopReason != agentcore.StopReasonEndTurn || len(scripted.requests) != 11 {
			t.Fatalf("stopReason=%q requests=%d, want end_turn with 11 requests (0 = unlimited)", res.Summary.StopReason, len(scripted.requests))
		}
	})
	t.Run("explicit positive cap stops at the cap", func(t *testing.T) {
		res, _, scripted := runTurnLimitAttempt(t, 10, func(r *Runner) { r.MaxTurns = 3 })
		if res.Summary.Turns != 3 {
			t.Fatalf("turns = %d, want 3", res.Summary.Turns)
		}
		if res.Summary.StopReason != StopReasonMaxTurns {
			t.Fatalf("stopReason = %q, want %q", res.Summary.StopReason, StopReasonMaxTurns)
		}
		if len(scripted.requests) != 3 {
			t.Fatalf("provider requests = %d, want 3", len(scripted.requests))
		}
	})
}

func countKindInKernel(events []kernel.Event, kind string) int {
	n := 0
	for _, ev := range events {
		if string(ev.Kind) == kind {
			n++
		}
	}
	return n
}

// TestNewRunnerDefaults pins the constructor defaults: unlimited turns and the
// environment-driven guardrail source.
func TestNewRunnerDefaults(t *testing.T) {
	runner := NewRunner(nil, nil, nil, "p", "m", "", discardLog())
	if runner.MaxTurns != 0 {
		t.Fatalf("NewRunner MaxTurns = %d, want 0 (unlimited)", runner.MaxTurns)
	}
}

// TestRepeatToolReminderIsAdvisoryInTheLoop proves the dsh semantics end to
// end with the real loop and in-memory kernel: with default guardrails (hard
// duplicate block off), 10 identical tool calls are NOT blocked, reminders
// appear in the model transcript at 3 (gentle), 5 and 8 (detailed), no reminder
// appears at other counts, the run continues past 8 and ends naturally, and
// three advisory guardrail.tripped facts are durable.
func TestRepeatToolReminderIsAdvisoryInTheLoop(t *testing.T) {
	ctx := context.Background()
	mem := kernel.NewMemStore()
	kern := kernel.New(mem, kernel.Options{})
	tenant, session := uuid.New(), uuid.New()
	mem.CreateSession(tenant, session)
	mem.EnqueueRun(tenant, session)
	scope := kernel.Scope{TenantID: tenant, SessionID: session}
	if _, err := kern.Commit(ctx, kernel.CommitRequest{
		Scope: scope, Kind: kernel.KindUserMessage, RequestID: "r1",
		Payload: mustJSON(map[string]string{"text": "loop please"}),
	}); err != nil {
		t.Fatalf("commit input: %v", err)
	}
	scripted := &scriptedToolStream{calls: 10}
	runner := NewRunner(kern, kern, scripted.stream("echo", json.RawMessage(`{"b":2,"a":1}`)), "fake", "fake", "", discardLog())
	runner.Tools.Register(fakeAgentTool{name: "echo"})
	runner.ToolAccess = AllowAllToolAccess{}
	runner.Guardrails = func() (supervisor.GuardrailPolicy, error) {
		return supervisor.DefaultGuardrails(), nil
	}
	lease, err := kern.ClaimScope(ctx, scope, "repeat-loop-test", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	res, err := runner.RunAttempt(ctx, lease)
	if err != nil {
		t.Fatalf("RunAttempt: %v (the advisory reminder must not fail the run)", err)
	}
	if err := kern.Finish(ctx, kernel.FinishRequest{Lease: lease, Cursor: res.Cursor, ReadThrough: res.ReadThrough, MaxAttempts: 3}); err != nil {
		t.Fatalf("finish: %v", err)
	}
	if res.Summary.StopReason != agentcore.StopReasonEndTurn {
		t.Fatalf("stopReason = %q, want end_turn (the run must continue past 8 duplicate calls)", res.Summary.StopReason)
	}
	if len(scripted.requests) != 11 {
		t.Fatalf("provider requests = %d, want 11", len(scripted.requests))
	}
	// Reminder delivery: reminders are retained history once injected, so the
	// request after call N carries every reminder generated up to N. The first
	// two requests carry none; after call 3 one gentle reminder; after call 5
	// two (gentle + detailed 5); after call 8 three (gentle + detailed 5/8);
	// and no new reminder appears at other counts.
	wantCountsByRequest := map[int]int{0: 0, 1: 0, 2: 0, 3: 1, 4: 1, 5: 2, 6: 2, 7: 2, 8: 3, 9: 3, 10: 3}
	for requestIndex, request := range scripted.requests {
		texts := reminderTexts(request.Messages)
		if want := wantCountsByRequest[requestIndex]; len(texts) != want {
			t.Fatalf("request %d (after %d calls) reminders = %d, want %d: %v",
				requestIndex, requestIndex, len(texts), want, texts)
		}
	}
	// The first reminder (after call 3) is gentle: no tool naming.
	third := reminderTexts(scripted.requests[3].Messages)
	if len(third) != 1 || third[0] != repeatToolGentleReminder {
		t.Fatalf("3rd-call reminder = %v, want the gentle template", third)
	}
	// The 5th-call detailed reminder names tool, count and canonical arguments.
	fifth := reminderTexts(scripted.requests[5].Messages)
	if len(fifth) != 2 || !strings.Contains(fifth[1], "- tool: echo\n") ||
		!strings.Contains(fifth[1], "- consecutive_calls: 5\n") ||
		!strings.Contains(fifth[1], `- arguments: {"a":1,"b":2}`) {
		t.Fatalf("5th-call reminder = %v", fifth)
	}
	// The 8th-call reminder is detailed with count 8.
	eighth := reminderTexts(scripted.requests[8].Messages)
	if len(eighth) != 3 || !strings.Contains(eighth[2], "- consecutive_calls: 8\n") {
		t.Fatalf("8th-call reminder = %v", eighth)
	}
	// Tool results stay intact: one tool.result per call, and the reminder never
	// replaces a result.
	events, err := kern.LoadEvents(ctx, scope, 0, 500)
	if err != nil {
		t.Fatalf("load events: %v", err)
	}
	toolResults := 0
	for _, ev := range events {
		if ev.Kind == kernel.KindToolResult {
			toolResults++
		}
	}
	if toolResults != 10 {
		t.Fatalf("tool.result events = %d, want 10", toolResults)
	}
	// Durable audit: three advisory guardrail facts with the source attribution.
	var facts []map[string]any
	for _, ev := range events {
		if ev.Kind != kernel.KindGuardrailTripped {
			continue
		}
		var payload map[string]any
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			t.Fatalf("decode guardrail payload: %v", err)
		}
		facts = append(facts, payload)
	}
	if len(facts) != 3 {
		t.Fatalf("guardrail facts = %d, want 3 (at 3, 5 and 8)", len(facts))
	}
	wantCounts := []float64{3, 5, 8}
	wantTiers := []string{"gentle", "detailed", "detailed"}
	for i, fact := range facts {
		if fact["trigger"] != GuardrailRepeatToolCall || fact["outcome"] != "advisory" ||
			fact["source"] != repeatToolSource || fact["tool"] != "echo" ||
			fact["count"] != wantCounts[i] || fact["tier"] != wantTiers[i] {
			t.Fatalf("fact[%d] = %+v", i, fact)
		}
		if fact["argumentsSha256"] == "" || fact["argumentsPreview"] != `{"a":1,"b":2}` {
			t.Fatalf("fact[%d] argument fields = %+v", i, fact)
		}
	}
}

// reminderTexts returns the synthetic user-role reminder texts of a request
// transcript (identified by the dsh reminder templates).
func reminderTexts(messages agentcore.MessageList) []string {
	var out []string
	for _, m := range messages {
		user, ok := m.(agentcore.UserMessage)
		if !ok {
			continue
		}
		text := ContentText(user.Content)
		if strings.HasPrefix(text, repeatToolGentleReminder) || strings.HasPrefix(text, "Repeated tool call detected:") {
			out = append(out, text)
		}
	}
	return out
}

// TestRepeatToolPolicyErrorFailsAttemptLoud proves the fail-loud contract: an
// invalid repeat-tool policy (empty thresholds here) fails the attempt before
// any provider request instead of silently falling back to defaults.
func TestRepeatToolPolicyErrorFailsAttemptLoud(t *testing.T) {
	ctx := context.Background()
	mem := kernel.NewMemStore()
	kern := kernel.New(mem, kernel.Options{})
	tenant, session := uuid.New(), uuid.New()
	mem.CreateSession(tenant, session)
	mem.EnqueueRun(tenant, session)
	scope := kernel.Scope{TenantID: tenant, SessionID: session}
	if _, err := kern.Commit(ctx, kernel.CommitRequest{
		Scope: scope, Kind: kernel.KindUserMessage, RequestID: "r1",
		Payload: mustJSON(map[string]string{"text": "hello"}),
	}); err != nil {
		t.Fatal(err)
	}
	requests := 0
	runner := NewRunner(kern, kern, func(ctx context.Context, model string, llm provider.LlmContext, cfg provider.StreamConfig) (*provider.AssistantMessageEventStream, error) {
		requests++
		return FakeStream()(ctx, model, llm, cfg)
	}, "fake", "fake", "", discardLog())
	runner.ToolAccess = AllowAllToolAccess{}
	runner.Guardrails = func() (supervisor.GuardrailPolicy, error) {
		return supervisor.GuardrailPolicy{
			RepeatToolReminder:   true,
			RepeatToolThresholds: []int{},
		}, nil
	}
	lease, err := kern.ClaimScope(ctx, scope, "invalid-policy-test", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runner.RunAttempt(ctx, lease); err == nil || !strings.Contains(err.Error(), "repeatToolThresholds") {
		t.Fatalf("RunAttempt error = %v, want a repeatToolThresholds validation failure", err)
	}
	if requests != 0 {
		t.Fatalf("provider requests = %d, want 0 (fail before model work)", requests)
	}
}
