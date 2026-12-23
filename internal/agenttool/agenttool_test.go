// Conformance tests ported from pi's packages/agent/test/agent-loop.test.ts
// describe("runToolCall") (pin 55a5c69, MIT License).

package agenttool

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/agentcore"
)

// echoToolWithOutput mirrors pi's `echo` test tool: it streams one partial
// update and returns structured content.
type echoToolWithOutput struct{}

func (echoToolWithOutput) Name() string        { return "echo" }
func (echoToolWithOutput) Description() string { return "Echo tool" }
func (echoToolWithOutput) Schema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"value":{"type":"string"}},"required":["value"]}`)
}
func (echoToolWithOutput) ExecutionMode() agentcore.ToolExecutionMode {
	return agentcore.ToolExecutionParallel
}
func (echoToolWithOutput) Execute(_ context.Context, _ string, args json.RawMessage, onUpdate agentcore.ToolUpdateFunc) (agentcore.AgentToolResult, error) {
	var in struct {
		Value string `json:"value"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return agentcore.AgentToolResult{}, err
	}
	onUpdate(agentcore.AgentToolResult{Content: text("partial"), Details: map[string]any{}})
	return agentcore.AgentToolResult{
		Content:           text(in.Value),
		Details:           map[string]any{},
		StructuredContent: map[string]any{"value": in.Value},
	}, nil
}

// failingTool returns an error result without throwing.
type failingTool struct{}

func (failingTool) Name() string            { return "failing" }
func (failingTool) Description() string     { return "Returns an error result" }
func (failingTool) Schema() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (failingTool) ExecutionMode() agentcore.ToolExecutionMode {
	return agentcore.ToolExecutionParallel
}
func (failingTool) Execute(context.Context, string, json.RawMessage, agentcore.ToolUpdateFunc) (agentcore.AgentToolResult, error) {
	isError := true
	return agentcore.AgentToolResult{
		Content: text("bad"),
		Details: map[string]any{"partial": true},
		IsError: &isError,
	}, nil
}

func text(s string) agentcore.ContentList {
	return agentcore.ContentList{agentcore.NewTextContent(s)}
}

func toolCall(id, name, args string) agentcore.AgentToolCall {
	return agentcore.AgentToolCall{ID: id, Name: name, Arguments: json.RawMessage(args)}
}

func contentText(c agentcore.ContentList) string {
	return agentcore.ContentToText(c)
}

// PI: it("validates, runs the hooks, and reports failures as error outcomes")
func TestRunToolCallValidatesRunsHooksAndReportsFailures(t *testing.T) {
	var hookCalls []string
	var updates []agentcore.AgentToolResult
	blocked := text("nope")
	options := RunToolCallOptions{
		Tools: []agentcore.AgentTool{echoToolWithOutput{}, failingTool{}},
		BeforeToolCall: func(_ context.Context, call agentcore.AgentToolCall) *agentcore.BeforeToolCallDecision {
			hookCalls = append(hookCalls, "before "+call.ID)
			var in struct {
				Value string `json:"value"`
			}
			if err := json.Unmarshal(call.Arguments, &in); err == nil && in.Value == "blocked" {
				return &agentcore.BeforeToolCallDecision{Block: true, Content: &blocked}
			}
			return nil
		},
		AfterToolCall: func(_ context.Context, call agentcore.AgentToolCall, _ agentcore.AgentToolResult, _ bool) *agentcore.AfterToolCallResult {
			hookCalls = append(hookCalls, "after "+call.ID)
			return nil
		},
		OnUpdate: func(partial agentcore.AgentToolResult) {
			updates = append(updates, partial)
		},
	}
	ctx := context.Background()

	a := RunToolCall(ctx, toolCall("a", "echo", `{"value":"a"}`), options)
	if a.IsError {
		t.Fatalf("a isError = true: %v", contentText(a.Result.Content))
	}
	if sc, ok := a.Result.StructuredContent.(map[string]any); !ok || sc["value"] != "a" {
		t.Fatalf("a structured content = %#v", a.Result.StructuredContent)
	}

	b := RunToolCall(ctx, toolCall("b", "echo", `{"value":{"nested":true}}`), options)
	if !b.IsError {
		t.Fatal("b (invalid args) isError = false, want true")
	}

	c := RunToolCall(ctx, toolCall("c", "echo", `{"value":"blocked"}`), options)
	if !c.IsError || contentText(c.Result.Content) != "nope" {
		t.Fatalf("c = isError:%v content:%q", c.IsError, contentText(c.Result.Content))
	}

	d := RunToolCall(ctx, toolCall("d", "missing", `{}`), options)
	if !d.IsError || contentText(d.Result.Content) != "Tool missing not found" {
		t.Fatalf("d = isError:%v content:%q", d.IsError, contentText(d.Result.Content))
	}

	e := RunToolCall(ctx, toolCall("e", "failing", `{}`), options)
	if !e.IsError {
		t.Fatal("e isError = false, want true")
	}
	details, _ := e.Result.Details.(map[string]any)
	if details["partial"] != true {
		t.Fatalf("e details = %#v, want the error result's details", e.Result.Details)
	}

	if len(updates) != 1 || contentText(updates[0].Content) != "partial" {
		t.Fatalf("updates = %#v", updates)
	}
	// Validation failures and unknown tools never reach the hooks; blocked calls
	// skip afterToolCall.
	wantHooks := []string{"before a", "after a", "before c", "before e", "after e"}
	if !reflect.DeepEqual(hookCalls, wantHooks) {
		t.Fatalf("hook calls = %v, want %v", hookCalls, wantHooks)
	}
}

// PI: it("lets afterToolCall replace structured content and drops it when only
// content is replaced")
func TestRunToolCallAfterToolCallStructuredContent(t *testing.T) {
	redacted := text("redacted")
	note := map[string]any{"note": "kept"}
	results := []*agentcore.AfterToolCallResult{
		{Content: &redacted},
		{StructuredContent: anyPtr(map[string]any{"value": "replaced"})},
		{Content: &redacted, StructuredContent: anyPtr(map[string]any{"value": "both"})},
		{Details: anyPtr(note)},
	}
	var seen []any
	for _, after := range results {
		outcome := RunToolCall(context.Background(), toolCall("x", "echo", `{"value":"original"}`), RunToolCallOptions{
			Tools: []agentcore.AgentTool{echoToolWithOutput{}},
			AfterToolCall: func(context.Context, agentcore.AgentToolCall, agentcore.AgentToolResult, bool) *agentcore.AfterToolCallResult {
				return after
			},
		})
		seen = append(seen, outcome.Result.StructuredContent)
	}
	want := []any{nil, map[string]any{"value": "replaced"}, map[string]any{"value": "both"}, map[string]any{"value": "original"}}
	if !reflect.DeepEqual(seen, want) {
		t.Fatalf("structured content = %#v, want %#v", seen, want)
	}
}

func anyPtr(v any) *any { return &v }

// TestToolRegistrySubset pins the execution-binding surface primitive
// (change keel-agent-team-v1, RUNTIME-PLAN §c.2): the subset re-registers the
// selected tools (schemas recompiled, so argument validation works), skips
// names the registry does not serve, dedupes, and never mutates the source
// registry — a run's tool surface must not change because a later registration
// happened in this process.
func TestToolRegistrySubset(t *testing.T) {
	full := NewToolRegistry()
	for _, tool := range []agentcore.AgentTool{echoToolWithOutput{}, failingTool{}, clockToolForSubset{}} {
		if err := full.Register(tool); err != nil {
			t.Fatal(err)
		}
	}

	subset, err := full.Subset([]string{"echo", "missing-tool", "echo", "failing"})
	if err != nil {
		t.Fatalf("Subset: %v", err)
	}
	if got := subset.Names(); !reflect.DeepEqual(got, []string{"echo", "failing"}) {
		t.Fatalf("subset names = %v, want [echo failing]", got)
	}
	if _, ok := subset.Get("clock"); ok {
		t.Fatal("the subset serves a tool it was not asked for")
	}
	// The schema travelled with the tool: validation still works.
	if errs := subset.Validate("echo", json.RawMessage(`{}`)); len(errs) == 0 {
		t.Fatal("the subset's echo tool lost its schema")
	}
	if errs := subset.Validate("echo", json.RawMessage(`{"value":"hi"}`)); len(errs) != 0 {
		t.Fatalf("valid args refused: %v", errs)
	}

	// The source registry is untouched.
	if got := full.Names(); !reflect.DeepEqual(got, []string{"clock", "echo", "failing"}) {
		t.Fatalf("source names = %v", got)
	}
	// An empty selection is a legal empty surface.
	empty, err := full.Subset(nil)
	if err != nil {
		t.Fatalf("Subset(nil): %v", err)
	}
	if got := empty.Names(); len(got) != 0 {
		t.Fatalf("empty subset names = %v", got)
	}
}

// clockToolForSubset is a distinct third tool for the subset test.
type clockToolForSubset struct{}

func (clockToolForSubset) Name() string            { return "clock" }
func (clockToolForSubset) Description() string     { return "Clock tool" }
func (clockToolForSubset) Schema() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (clockToolForSubset) ExecutionMode() agentcore.ToolExecutionMode {
	return agentcore.ToolExecutionParallel
}
func (clockToolForSubset) Execute(context.Context, string, json.RawMessage, agentcore.ToolUpdateFunc) (agentcore.AgentToolResult, error) {
	return agentcore.AgentToolResult{}, nil
}

// TestObserveToolResultCoversExecutedAndBlockedCallsInSourceOrder proves the
// issue #600 observation seam: ExecuteToolCalls reports every finalized call
// (executed and short-circuited) once, in source order even for parallel
// execution, and the observer cannot alter the result.
func TestObserveToolResultCoversExecutedAndBlockedCallsInSourceOrder(t *testing.T) {
	registry := NewToolRegistry()
	if err := registry.Register(echoToolWithOutput{}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(failingTool{}); err != nil {
		t.Fatal(err)
	}
	type seen struct {
		name    string
		isError bool
	}
	var observed []seen
	cfg := BatchConfig{ToolExecutorConfig: ToolExecutorConfig{
		Registry: registry,
		BeforeToolCall: func(_ context.Context, call agentcore.AgentToolCall) *agentcore.BeforeToolCallDecision {
			if strings.Contains(string(call.Arguments), "blocked") {
				content := text("denied")
				return &agentcore.BeforeToolCallDecision{Block: true, Content: &content}
			}
			return nil
		},
		ObserveToolResult: func(call agentcore.AgentToolCall, isError bool) {
			observed = append(observed, seen{name: call.Name, isError: isError})
		},
	}}
	calls := []agentcore.AgentToolCall{
		toolCall("c1", "echo", `{"value":"a"}`),
		toolCall("c2", "missing", `{}`),
		toolCall("c3", "failing", `{}`),
		toolCall("c4", "echo", `{"value":"blocked"}`),
		toolCall("c5", "echo", `{"value":`), // schema-invalid (malformed args)
	}
	results, _ := ExecuteToolCalls(context.Background(), cfg, calls, nil)
	if len(results) != len(calls) {
		t.Fatalf("results = %d, want %d", len(results), len(calls))
	}
	want := []seen{
		{"echo", false},
		{"missing", true},
		{"failing", true},
		{"echo", true},
		{"echo", true},
	}
	if !reflect.DeepEqual(observed, want) {
		t.Fatalf("observed = %+v, want %+v", observed, want)
	}
	// Results are untouched by the observation: the successful call still has
	// its content and the blocked call its denial message.
	if got := contentText(results[0].Content); got != "a" {
		t.Fatalf("first result content = %q, want a", got)
	}
	if got := contentText(results[3].Content); got != "denied" {
		t.Fatalf("blocked result content = %q, want denied", got)
	}
	if !results[3].IsError || results[0].IsError {
		t.Fatalf("result error flags changed: %+v", results)
	}
}

// TestRunToolCallDoesNotObserveNestedCalls pins that nested calls routed
// through RunToolCall (PTC-style) never reach the model-direct observer.
func TestRunToolCallDoesNotObserveNestedCalls(t *testing.T) {
	// RunToolCallOptions has no ObserveToolResult field; the nested path cannot
	// observe by construction. This test guards the contract if a field is ever
	// added: the batch observer remains the only model-direct observation point.
	registry := NewToolRegistry()
	if err := registry.Register(echoToolWithOutput{}); err != nil {
		t.Fatal(err)
	}
	var observed int
	cfg := ToolExecutorConfig{
		Registry: registry,
		ObserveToolResult: func(agentcore.AgentToolCall, bool) {
			observed++
		},
	}
	// A direct executor call through RunToolCall uses RunToolCallOptions, not
	// ToolExecutorConfig; verify the nested call does not mutate cfg.
	_ = RunToolCall(context.Background(), toolCall("nested", "echo", `{"value":"n"}`), RunToolCallOptions{
		Tools: []agentcore.AgentTool{echoToolWithOutput{}},
	})
	if observed != 0 {
		t.Fatalf("nested call reached the observer %d times", observed)
	}
	// The same config applied to a model-direct batch observes exactly once.
	if _, _ = ExecuteToolCalls(context.Background(), BatchConfig{ToolExecutorConfig: cfg},
		[]agentcore.AgentToolCall{toolCall("direct", "echo", `{"value":"d"}`)}, nil); observed != 1 {
		t.Fatalf("direct batch observed %d, want 1", observed)
	}
}
