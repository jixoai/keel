package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/store"
)

// TestToolStartedIsCommittedBeforeToolResult pins jixoai/keel#524 at the real
// runner: one model tool call commits exactly one tool.started before its
// tool.result, carries the toolCallId correlation key, a digest instead of the
// arguments, and the durable attempt id. It also proves the bookkeeping event
// never enters the model context.
func TestToolStartedIsCommittedBeforeToolResult(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "tool-started.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant, session := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "tool-started"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	sqliteKernel, err := kernel.NewSQLite(st)
	if err != nil {
		t.Fatal(err)
	}
	k := kernel.New(sqliteKernel, kernel.Options{})
	scope := kernel.Scope{TenantID: tenant, SessionID: session}

	commitInput(t, k, scope, "r1", "echo hi", "", nil)
	if err := st.EnqueueRun(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	lease, err := k.ClaimScope(ctx, scope, "tool-started-test", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	runner := NewRunner(k, k, FakeStream(), "fake", "fake", "", discardLog())
	registerTestkitTools(t, runner)

	// The worker stamps the durable attempt id on the run context; the runner
	// must attribute the start fact to it.
	runCtx := agentcore.WithRunAttempt(ctx, "run_test_524")
	res, err := runner.RunAttempt(runCtx, lease)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if res.Summary.Status != kernel.RunSummaryDone {
		t.Fatalf("status = %q", res.Summary.Status)
	}

	events := eventsOf(t, st, tenant, session)
	assistant := indexOfKind(events, store.EventAssistantMessage)
	started := indexOfKind(events, store.EventToolStarted)
	result := indexOfKind(events, store.EventToolResult)
	if assistant < 0 || started < 0 || result < 0 {
		t.Fatalf("events = %+v, want assistant.message, tool.started and tool.result", events)
	}
	if assistant >= started {
		t.Fatalf("tool.started seq %d is not after the assistant call seq %d", events[started].Seq, events[assistant].Seq)
	}
	if started >= result {
		t.Fatalf("tool.started seq %d is not before tool.result seq %d", events[started].Seq, events[result].Seq)
	}
	var payload struct {
		ToolCallID string `json:"toolCallId"`
		ToolName   string `json:"toolName"`
		AttemptID  string `json:"attemptId"`
		ArgsSHA256 string `json:"argsSha256"`
	}
	if err := json.Unmarshal(events[started].Payload, &payload); err != nil {
		t.Fatalf("decode tool.started: %v", err)
	}
	if payload.ToolCallID == "" || payload.ToolName != "echo" {
		t.Fatalf("tool.started payload = %+v", payload)
	}
	if payload.AttemptID != "run_test_524" {
		t.Fatalf("attemptId = %q, want the worker's run id", payload.AttemptID)
	}
	if payload.ArgsSHA256 == "" {
		t.Fatal("argsSha256 is empty; the digest is the only argument evidence")
	}
	var resultPayload struct {
		ToolCallID string `json:"toolCallId"`
	}
	if err := json.Unmarshal(events[result].Payload, &resultPayload); err != nil {
		t.Fatal(err)
	}
	if resultPayload.ToolCallID != payload.ToolCallID {
		t.Fatalf("result toolCallId %q does not correlate with start %q", resultPayload.ToolCallID, payload.ToolCallID)
	}
	// Negative control: the payload carries no raw arguments, only the digest.
	var rawDoc map[string]json.RawMessage
	if err := json.Unmarshal(events[started].Payload, &rawDoc); err != nil {
		t.Fatal(err)
	}
	if _, present := rawDoc["arguments"]; present {
		t.Fatalf("tool.started copies raw arguments: %s", events[started].Payload)
	}
	wantDigest := sha256.Sum256([]byte(`{"x":"echo hi"}`))
	if payload.ArgsSHA256 != hex.EncodeToString(wantDigest[:]) {
		t.Fatalf("argsSha256 = %q, want the digest of the call arguments", payload.ArgsSHA256)
	}

	// The transcript rebuild (the only model-context projection) ignores it:
	// one message per decodable message event, never one for tool.started.
	msgs := MessagesFromEvents(events, nil)
	decodable := 0
	for _, event := range events {
		switch event.Kind {
		case store.EventUserMessage, store.EventAssistantMessage, store.EventToolResult, store.EventCompaction:
			decodable++
		}
	}
	if len(msgs) != decodable {
		t.Fatalf("model context has %d messages for %d message events; tool.started leaked in", len(msgs), decodable)
	}
}

// TestToolStartedRecoveryReplayDedupes pins the crash-recovery half of #524:
// a successor attempt that re-executes an unresolved tool call after a kill
// must not commit a second tool.started with its own attempt identity. The
// kernel keys tool.started by toolCallId; a same-key/different-content replay
// is a key-conflict that aborts the recovered call (issue #712 G2c).
func TestToolStartedRecoveryReplayDedupes(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "tool-started-recovery.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant, session := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "tool-started-recovery"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	sqliteKernel, err := kernel.NewSQLite(st)
	if err != nil {
		t.Fatal(err)
	}
	k := kernel.New(sqliteKernel, kernel.Options{})
	scope := kernel.Scope{TenantID: tenant, SessionID: session}

	commitInput(t, k, scope, "r1", "echo hi", "", nil)
	if err := st.EnqueueRun(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	lease, err := k.ClaimScope(ctx, scope, "tool-started-recovery-a", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	// The crashed attempt committed its assistant tool call and the start fact,
	// then died before the result.
	toolCall := mustJSON(map[string]any{
		"role": "assistant",
		"content": []map[string]any{{
			"type": "toolCall", "id": "call-recovery", "name": "echo",
			"arguments": map[string]string{"x": "echo hi"},
		}},
		"stopReason": "tool_use",
		"inputSeqs":  []int64{1},
	})
	if _, err := k.Commit(ctx, kernel.CommitRequest{Scope: scope, Kind: kernel.KindAssistantMessage,
		Token: lease.Token, GenerationID: "u1-a0", Payload: toolCall}); err != nil {
		t.Fatalf("commit tool call: %v", err)
	}
	startPayload := mustJSON(map[string]any{
		"toolCallId": "call-recovery", "toolName": "echo", "attemptId": "run_original",
		"startedAt": 1700000000000,
	})
	if _, err := k.Commit(ctx, kernel.CommitRequest{Scope: scope, Kind: kernel.KindToolStarted,
		Token: lease.Token, ToolStartedID: "call-recovery", Payload: startPayload}); err != nil {
		t.Fatalf("commit original tool.started: %v", err)
	}
	if err := k.Release(ctx, lease); err != nil {
		t.Fatalf("release: %v", err)
	}

	// The successor adopts the run and replays the unresolved call.
	lease2, err := k.ClaimScope(ctx, scope, "tool-started-recovery-b", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	runner := NewRunner(k, k, FakeStream(), "fake", "fake", "", discardLog())
	registerTestkitTools(t, runner)
	runCtx := agentcore.WithRunAttempt(ctx, "run_successor")
	res, err := runner.RunAttempt(runCtx, lease2)
	if err != nil {
		t.Fatalf("successor run: %v", err)
	}
	if res.Summary.Status != kernel.RunSummaryDone {
		t.Fatalf("successor status = %q", res.Summary.Status)
	}
	events := eventsOf(t, st, tenant, session)
	starts := 0
	for _, event := range events {
		if event.Kind == store.EventToolStarted {
			starts++
		}
	}
	if starts != 1 {
		t.Fatalf("tool.started events = %d, want exactly the crashed attempt's one", starts)
	}
	if got := countKind(events, store.EventToolResult); got != 1 {
		t.Fatalf("tool.result events = %d, want exactly 1", got)
	}
	// The recovered call must execute for real: without the dedupe the replay
	// commits tool.started under the same key with different content, the
	// kernel rejects it as key-conflict, and the tool.result is the executor's
	// "aborted before execution" error. A result count alone would miss that.
	var recovered agentcore.ToolResultMessage
	for _, event := range events {
		if event.Kind != store.EventToolResult {
			continue
		}
		if err := json.Unmarshal(event.Payload, &recovered); err != nil {
			t.Fatalf("decode tool.result: %v", err)
		}
	}
	if recovered.IsError {
		t.Fatalf("recovered tool.result isError=true: %q", ContentText(recovered.Content))
	}
	if text := ContentText(recovered.Content); text != "echo hi" {
		t.Fatalf("recovered tool.result content = %q, want the echo of the arguments", text)
	}
	for _, event := range events {
		if strings.Contains(string(event.Payload), "key-conflict") {
			t.Fatalf("event seq %d (%s) carries key-conflict: %s", event.Seq, event.Kind, event.Payload)
		}
	}
	if indexOfKind(events, store.EventAssistantMessage) < 0 {
		t.Fatalf("events = %+v, want the successor's answer", events)
	}
}

// TestToolStartRecorderRejectsStaleLeaseBeforeDedupe pins the fence half of the
// Lookup fast path: when the start fact is already committed (dedupe) but the
// claim has been superseded or expired, the recorder must fail with the typed
// fence error instead of returning nil and letting the executor run the tool.
func TestToolStartRecorderRejectsStaleLeaseBeforeDedupe(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "tool-started-stale.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant, session := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "tool-started-stale"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	sqliteKernel, err := kernel.NewSQLite(st)
	if err != nil {
		t.Fatal(err)
	}
	k := kernel.New(sqliteKernel, kernel.Options{})
	scope := kernel.Scope{TenantID: tenant, SessionID: session}
	if err := st.EnqueueRun(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	lease, err := k.ClaimScope(ctx, scope, "tool-started-stale-a", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	startPayload := mustJSON(map[string]any{
		"toolCallId": "call-stale", "toolName": "echo", "attemptId": "run_original",
		"startedAt": 1700000000000,
	})
	if _, err := k.Commit(ctx, kernel.CommitRequest{Scope: scope, Kind: kernel.KindToolStarted,
		Token: lease.Token, ToolStartedID: "call-stale", Payload: startPayload}); err != nil {
		t.Fatalf("commit original tool.started: %v", err)
	}
	// A new claim supersedes the first token (the first is now stale).
	if err := k.Release(ctx, lease); err != nil {
		t.Fatalf("release: %v", err)
	}
	if _, err := k.ClaimScope(ctx, scope, "tool-started-stale-b", time.Minute); err != nil {
		t.Fatalf("second claim: %v", err)
	}
	runner := NewRunner(k, k, FakeStream(), "fake", "fake", "", discardLog())
	record := runner.toolStartRecorder(lease)
	err = record(ctx, agentcore.AgentToolCall{ID: "call-stale", Name: "echo", Arguments: []byte(`{"x":"echo hi"}`)})
	if !errors.Is(err, kernel.ErrStaleEpoch) && !errors.Is(err, kernel.ErrLeaseLost) && !errors.Is(err, kernel.ErrLeaseExpired) {
		t.Fatalf("stale lease dedupe error = %v, want a typed fence error", err)
	}
}

func indexOfKind(events []store.Event, kind string) int {
	for i, event := range events {
		if event.Kind == kind {
			return i
		}
	}
	return -1
}
