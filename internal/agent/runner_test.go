package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/agenttool"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/provider"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/telemetry"
	"github.com/jixoai/keel/internal/testkit"
)

func testStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "agent.db"),
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	return st
}

// agentTenantExec runs a test-only statement in one scoped tenant transaction
// on the tenant file (SQLite is the only backend, issue #749).
func agentTenantExec(t *testing.T, st *store.Store, tenant uuid.UUID, sqlText string, args ...any) {
	t.Helper()
	err := st.TenantScoped(context.Background(), tenant, func(tx store.TenantTx) error {
		_, err := tx.Exec(context.Background(), sqlText, args...)
		return err
	})
	if err != nil {
		t.Fatalf("tenant exec %q: %v", sqlText, err)
	}
}

// agentTenantInt reads one integer from the tenant file.
func agentTenantInt(t *testing.T, st *store.Store, tenant uuid.UUID, sqlText string, args ...any) int {
	t.Helper()
	var n int
	err := st.TenantRead(context.Background(), tenant, func(q store.TenantQuerier) error {
		return q.QueryRow(context.Background(), sqlText, args...).Scan(&n)
	})
	if err != nil {
		t.Fatalf("tenant query %q: %v", sqlText, err)
	}
	return n
}

// testKernel builds the contract kernel over the test store: the runner's
// production write and read seam (SQLite is the only backend, issue #749).
func testKernel(t *testing.T, st *store.Store) *kernel.Kernel {
	t.Helper()
	sqliteLog, err := kernel.NewSQLite(st)
	if err != nil {
		t.Fatalf("open kernel sqlite store: %v", err)
	}
	return kernel.New(sqliteLog, kernel.Options{})
}

// brokenKernel is a kernel whose store is closed: every read and write fails
// with a store error (the deterministic stand-in for a transient outage).
func brokenKernel(t *testing.T) *kernel.Kernel {
	t.Helper()
	st, err := store.Open(context.Background(), store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "broken-agent.db"),
	})
	if err != nil {
		t.Fatalf("open broken store: %v", err)
	}
	sqliteLog, err := kernel.NewSQLite(st)
	if err != nil {
		t.Fatalf("open broken kernel: %v", err)
	}
	st.Close()
	return kernel.New(sqliteLog, kernel.Options{})
}

func newSession(t *testing.T, st *store.Store) (uuid.UUID, uuid.UUID) {
	t.Helper()
	tenant := uuid.New()
	session := uuid.New()
	ctx := context.Background()
	if err := st.CreateTenant(ctx, tenant, "agent-test"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	// Seed the session's active card as a fixture fact. These tests pin the
	// runner's event/watermark contract starting from an empty input log; the
	// initial-card task.created ledger materialization has its own coverage in
	// the store/kernel suites, so EnqueueRun must find the card already open
	// instead of appending a bootstrap event that shifts every sequence.
	if err := st.UpsertTaskCardRow(ctx, store.TaskCardRow{
		TenantID: tenant, SessionID: session, TaskID: uuid.New(),
		Title: "Session", Status: "open", Origin: "session",
	}); err != nil {
		t.Fatal(err)
	}
	// Kernel input commits create the Run in the input transaction (design
	// 1.4), so the session starts with no Run row. Tests that write legacy
	// events directly (bypassing the kernel) enqueue one explicitly.
	return tenant, session
}

// enqueueLegacyRun gives a session a pending Run for tests that write events
// through the legacy store.AppendEvent path instead of the kernel Commit that
// creates the Run in the input transaction.
func enqueueLegacyRun(t *testing.T, st *store.Store, tenant, session uuid.UUID) {
	t.Helper()
	if err := st.EnqueueRun(context.Background(), tenant, session); err != nil {
		t.Fatal(err)
	}
}

func eventsOf(t *testing.T, st *store.Store, tenant, session uuid.UUID) []store.Event {
	t.Helper()
	events, err := st.LoadEvents(context.Background(), tenant, session, 0, 500)
	if err != nil {
		t.Fatal(err)
	}
	return events
}

func countKind(evs []store.Event, kind string) int {
	n := 0
	for _, ev := range evs {
		if ev.Kind == kind {
			n++
		}
	}
	return n
}

func discardLog() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newTestRunner(t *testing.T, st *store.Store) (*Runner, *kernel.Kernel) {
	t.Helper()
	k := testKernel(t, st)
	runner := NewRunner(k, k, FakeStream(), "fake", "fake", "", discardLog())
	registerTestkitTools(t, runner)
	return runner, k
}

// claimScope claims the session's run for the test runner.
func claimScope(t *testing.T, k *kernel.Kernel, tenant, session uuid.UUID) kernel.Lease {
	t.Helper()
	lease, err := k.ClaimScope(context.Background(),
		kernel.Scope{TenantID: tenant, SessionID: session}, "runner-test", time.Minute)
	if err != nil {
		t.Fatalf("claim scope: %v", err)
	}
	return lease
}

// execRun claims, executes and settles the session's run the way the worker
// does, and returns the runner's cursor and error.
func execRun(t *testing.T, k *kernel.Kernel, r *Runner, tenant, session uuid.UUID) (int64, error) {
	t.Helper()
	ctx := context.Background()
	lease := claimScope(t, k, tenant, session)
	cursor, runErr := r.Run(ctx, lease)
	if err := k.Finish(ctx, kernel.FinishRequest{Lease: lease, Cursor: cursor, Err: runErr, MaxAttempts: 3}); err != nil {
		t.Fatalf("finish run: %v", err)
	}
	return cursor, runErr
}

// requeue models new work arriving after a settled run (POST /run semantics).
func requeue(t *testing.T, st *store.Store, tenant, session uuid.UUID) {
	t.Helper()
	if err := st.EnqueueRun(context.Background(), tenant, session); err != nil {
		t.Fatal(err)
	}
}

func TestRunnerTextReply(t *testing.T) {
	st := testStore(t)
	tenant, session := newSession(t, st)
	enqueueLegacyRun(t, st, tenant, session)
	ctx := context.Background()
	r, k := newTestRunner(t, st)
	if _, err := st.AppendEvent(ctx, tenant, session, store.EventUserMessage, map[string]string{"text": "hello"}); err != nil {
		t.Fatal(err)
	}
	if _, err := execRun(t, k, r, tenant, session); err != nil {
		t.Fatal(err)
	}
	events := eventsOf(t, st, tenant, session)
	if len(events) != 2 {
		t.Fatalf("want user + assistant, got %d events", len(events))
	}
	if events[1].Kind != store.EventAssistantMessage {
		t.Fatalf("second event = %s", events[1].Kind)
	}
	var msg agentcore.AssistantMessage
	if err := json.Unmarshal(events[1].Payload, &msg); err != nil {
		t.Fatal(err)
	}
	if got := ContentText(msg.Content); got != "fake provider received: hello" {
		t.Fatalf("reply = %q", got)
	}

	// A second run with no new input must be a no-op.
	before := len(events)
	requeue(t, st, tenant, session)
	if _, err := execRun(t, k, r, tenant, session); err != nil {
		t.Fatal(err)
	}
	if after := len(eventsOf(t, st, tenant, session)); after != before {
		t.Fatalf("idle run appended events: %d -> %d", before, after)
	}
}

func TestRunnerToolRoundTrip(t *testing.T) {
	st := testStore(t)
	tenant, session := newSession(t, st)
	enqueueLegacyRun(t, st, tenant, session)
	ctx := context.Background()
	r, k := newTestRunner(t, st)
	if _, err := st.AppendEvent(ctx, tenant, session, store.EventUserMessage, map[string]string{"text": "please echo this"}); err != nil {
		t.Fatal(err)
	}
	if _, err := execRun(t, k, r, tenant, session); err != nil {
		t.Fatal(err)
	}
	events := eventsOf(t, st, tenant, session)
	kinds := make([]string, len(events))
	for i, ev := range events {
		kinds[i] = ev.Kind
	}
	want := []string{store.EventUserMessage, store.EventAssistantMessage, store.EventToolStarted, store.EventToolResult, store.EventAssistantMessage}
	if len(kinds) != len(want) {
		t.Fatalf("events = %v, want %v", kinds, want)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("events = %v, want %v", kinds, want)
		}
	}
	var tr agentcore.ToolResultMessage
	if err := json.Unmarshal(events[3].Payload, &tr); err != nil {
		t.Fatal(err)
	}
	if ContentText(tr.Content) != "please echo this" {
		t.Fatalf("tool result = %q", ContentText(tr.Content))
	}
	var final agentcore.AssistantMessage
	if err := json.Unmarshal(events[4].Payload, &final); err != nil {
		t.Fatal(err)
	}
	if got := ContentText(final.Content); got != "tool echo returned: please echo this" {
		t.Fatalf("final = %q", got)
	}
}

// TestRunnerCommitsThroughKernel proves the write path is the contract kernel:
// the assistant message is deduplicated by its derived generationId, the tool
// result by its toolCallId, and the kernel's pairing projection is empty once
// the turn is complete.
func TestRunnerCommitsThroughKernel(t *testing.T) {
	st := testStore(t)
	tenant, session := newSession(t, st)
	enqueueLegacyRun(t, st, tenant, session)
	ctx := context.Background()
	r, k := newTestRunner(t, st)
	if _, err := st.AppendEvent(ctx, tenant, session, store.EventUserMessage, map[string]string{"text": "echo this"}); err != nil {
		t.Fatal(err)
	}
	if _, err := execRun(t, k, r, tenant, session); err != nil {
		t.Fatal(err)
	}
	scope := kernel.Scope{TenantID: tenant, SessionID: session}

	// The assistant generations carry the derived ids (u<userSeq>-a<ordinal>).
	first, found, err := k.Lookup(ctx, scope, kernel.KeyRef{Kind: kernel.KeyGeneration, Value: "u1-a0"})
	if err != nil || !found {
		t.Fatalf("generation lookup u1-a0 = %+v found=%v err=%v", first, found, err)
	}
	second, found, err := k.Lookup(ctx, scope, kernel.KeyRef{Kind: kernel.KeyGeneration, Value: "u1-a1"})
	if err != nil || !found {
		t.Fatalf("generation lookup u1-a1 = %+v found=%v err=%v", second, found, err)
	}
	if second.Seq <= first.Seq {
		t.Fatalf("generation seqs = %d/%d, want the final answer after the tool call", first.Seq, second.Seq)
	}

	// The tool result is committed under its toolCallId.
	var callID string
	for _, ev := range eventsOf(t, st, tenant, session) {
		if ev.Kind != store.EventAssistantMessage {
			continue
		}
		var m agentcore.AssistantMessage
		if err := json.Unmarshal(ev.Payload, &m); err != nil {
			t.Fatal(err)
		}
		if calls := m.ToolCalls(); len(calls) > 0 {
			callID = calls[0].ID
		}
	}
	if callID == "" {
		t.Fatal("no tool call committed")
	}
	if _, found, err := k.Lookup(ctx, scope, kernel.KeyRef{Kind: kernel.KeyToolCall, Value: callID}); err != nil || !found {
		t.Fatalf("tool result lookup %q found=%v err=%v", callID, found, err)
	}
	unresolved, err := k.UnresolvedToolCalls(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if len(unresolved) != 0 {
		t.Fatalf("unresolved tool calls = %+v, want none", unresolved)
	}
}

// TestRunnerRejectsStaleClaim replays the handoff rejection at the service
// level: after another owner claimed the session, the drained runner's commits
// are refused and the ledger keeps the new owner's truth only.
func TestRunnerRejectsStaleClaim(t *testing.T) {
	st := testStore(t)
	tenant, session := newSession(t, st)
	enqueueLegacyRun(t, st, tenant, session)
	ctx := context.Background()
	r, k := newTestRunner(t, st)
	if _, err := st.AppendEvent(ctx, tenant, session, store.EventUserMessage, map[string]string{"text": "hello"}); err != nil {
		t.Fatal(err)
	}
	scope := kernel.Scope{TenantID: tenant, SessionID: session}

	stale := claimScope(t, k, tenant, session)
	// The session is handed over: release, then the new runtime claims it and
	// bumps the epoch.
	if err := k.Release(ctx, stale); err != nil {
		t.Fatal(err)
	}
	fresh, err := k.ClaimScope(ctx, scope, "runtime-b", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Token.Epoch != stale.Token.Epoch+1 {
		t.Fatalf("handoff epoch = %d, want %d", fresh.Token.Epoch, stale.Token.Epoch+1)
	}

	before := len(eventsOf(t, st, tenant, session))
	if _, err := r.Run(ctx, stale); !errors.Is(err, kernel.ErrStaleEpoch) {
		t.Fatalf("stale run error = %v, want stale-epoch", err)
	}
	if after := len(eventsOf(t, st, tenant, session)); after != before {
		t.Fatalf("stale writer appended events: %d -> %d", before, after)
	}
	// The old owner cannot settle the run either.
	if err := k.Finish(ctx, kernel.FinishRequest{Lease: stale}); !errors.Is(err, kernel.ErrStaleEpoch) {
		t.Fatalf("stale finish error = %v, want stale-epoch", err)
	}
	// The new owner proceeds normally.
	newRunner := NewRunner(k, k, FakeStream(), "fake", "fake", "", discardLog())
	if _, err := newRunner.Run(ctx, fresh); err != nil {
		t.Fatal(err)
	}
	if err := k.Finish(ctx, kernel.FinishRequest{Lease: fresh}); err != nil {
		t.Fatal(err)
	}
	if got := countKind(eventsOf(t, st, tenant, session), store.EventAssistantMessage); got != 1 {
		t.Fatalf("assistant messages = %d, want exactly the new owner's one", got)
	}
}

func TestRunnerResumesUnresolvedToolCall(t *testing.T) {
	st := testStore(t)
	tenant, session := newSession(t, st)
	enqueueLegacyRun(t, st, tenant, session)
	ctx := context.Background()
	r, k := newTestRunner(t, st)
	if _, err := st.AppendEvent(ctx, tenant, session, store.EventUserMessage, map[string]string{"text": "echo after crash"}); err != nil {
		t.Fatal(err)
	}
	// Simulate a process that died after committing the assistant tool call but
	// before committing the tool result.
	call := agentcore.AssistantMessage{
		RoleField: agentcore.RoleAssistant,
		Content: agentcore.ContentList{
			agentcore.NewToolCallContent("call-crash", "echo", json.RawMessage(`{"x":"echo after crash"}`)),
		},
		StopReason: agentcore.StopReasonToolUse,
	}
	if _, err := st.AppendEvent(ctx, tenant, session, store.EventAssistantMessage, call); err != nil {
		t.Fatal(err)
	}
	if _, err := execRun(t, k, r, tenant, session); err != nil {
		t.Fatal(err)
	}
	events := eventsOf(t, st, tenant, session)
	var toolResults int
	var final string
	for _, ev := range events {
		switch ev.Kind {
		case store.EventToolResult:
			toolResults++
		case store.EventAssistantMessage:
			var m agentcore.AssistantMessage
			_ = json.Unmarshal(ev.Payload, &m)
			if m.StopReason == agentcore.StopReasonEndTurn {
				final = ContentText(m.Content)
			}
		}
	}
	if toolResults != 1 {
		t.Fatalf("tool results = %d, want 1", toolResults)
	}
	if final != "tool echo returned: echo after crash" {
		t.Fatalf("final = %q", final)
	}

	// A second execution (lease expiry / duplicate enqueue) must not add a
	// second tool result or a second final answer.
	requeue(t, st, tenant, session)
	if _, err := execRun(t, k, r, tenant, session); err != nil {
		t.Fatal(err)
	}
	again := eventsOf(t, st, tenant, session)
	if got := countKind(again, store.EventToolResult); got != 1 {
		t.Fatalf("tool results after re-run = %d, want 1", got)
	}
	if got := countKind(again, store.EventAssistantMessage); got != 2 {
		t.Fatalf("assistant messages after re-run = %d, want 2 (tool call + final)", got)
	}
}

func TestToolResultDedupeKey(t *testing.T) {
	st := testStore(t)
	tenant, session := newSession(t, st)
	ctx := context.Background()
	msg := agentcore.ToolResultMessage{
		RoleField:  agentcore.RoleToolResult,
		ToolCallID: "call-1",
		ToolName:   "echo",
		Content:    agentcore.ContentList{agentcore.NewTextContent("x")},
	}
	// The legacy store writer shares the "tool:" namespace the kernel uses, so
	// pre-existing logs keep deduplicating unchanged.
	seq1, inserted1, err := st.AppendEventDedup(ctx, tenant, session, store.EventToolResult, msg, "tool:call-1")
	if err != nil {
		t.Fatal(err)
	}
	seq2, inserted2, err := st.AppendEventDedup(ctx, tenant, session, store.EventToolResult, msg, "tool:call-1")
	if err != nil {
		t.Fatal(err)
	}
	if !inserted1 || inserted2 {
		t.Fatalf("inserted flags = %v/%v", inserted1, inserted2)
	}
	if seq1 != seq2 {
		t.Fatalf("seq = %d/%d, want the same", seq1, seq2)
	}
	if events := eventsOf(t, st, tenant, session); len(events) != 1 {
		t.Fatalf("events = %d, want 1", len(events))
	}
}

func TestRunnerSkipsDuplicateFinal(t *testing.T) {
	st := testStore(t)
	tenant, session := newSession(t, st)
	enqueueLegacyRun(t, st, tenant, session)
	ctx := context.Background()
	r, k := newTestRunner(t, st)
	if _, err := st.AppendEvent(ctx, tenant, session, store.EventUserMessage, map[string]string{"text": "one"}); err != nil {
		t.Fatal(err)
	}
	if _, err := execRun(t, k, r, tenant, session); err != nil {
		t.Fatal(err)
	}
	// Concurrent workers can claim the same session after a lease expiry; a
	// second execution must not answer twice.
	requeue(t, st, tenant, session)
	if _, err := execRun(t, k, r, tenant, session); err != nil {
		t.Fatal(err)
	}
	var assistants int
	for _, ev := range eventsOf(t, st, tenant, session) {
		if ev.Kind == store.EventAssistantMessage {
			assistants++
		}
	}
	if assistants != 1 {
		t.Fatalf("assistant messages = %d, want 1", assistants)
	}
}

type staticAssembly struct {
	prompt string
	tools  *agenttool.ToolRegistry
}

func (s staticAssembly) SystemPrompt() string           { return s.prompt }
func (s staticAssembly) Tools() *agenttool.ToolRegistry { return s.tools }

// TestRunnerUsesHostAssembly proves the host seam reaches the kernel: the system
// prompt is the host-assembled string and the tools executed are the host
// registry's, not the runner defaults.
func TestRunnerUsesHostAssembly(t *testing.T) {
	st := testStore(t)
	tenant, session := newSession(t, st)
	enqueueLegacyRun(t, st, tenant, session)
	ctx := context.Background()
	if _, err := st.AppendEvent(ctx, tenant, session, store.EventUserMessage, map[string]string{"text": "echo hello"}); err != nil {
		t.Fatal(err)
	}
	const prompt = "<tenant>\nYou are a test tenant.\n</tenant>"
	var gotSystem string
	base := FakeStream()
	stream := func(ctx context.Context, model string, llm provider.LlmContext, cfg provider.StreamConfig) (*provider.AssistantMessageEventStream, error) {
		gotSystem = llm.SystemPrompt
		return base(ctx, model, llm, cfg)
	}
	reg := agenttool.NewToolRegistry()
	if err := reg.Register(testkit.EchoTool{}); err != nil {
		t.Fatal(err)
	}
	k := testKernel(t, st)
	r := NewRunner(k, k, stream, "fake", "fake", "", discardLog())
	// This test drives the host assembly directly without the identity surface;
	// the explicit allow-all fake is the fail-closed default's opt-out.
	r.ToolAccess = AllowAllToolAccess{}
	r.Tools = nil // only the host registry may execute tools
	r.Assembly = staticAssembly{prompt: prompt, tools: reg}
	if _, err := execRun(t, k, r, tenant, session); err != nil {
		t.Fatal(err)
	}
	if gotSystem != prompt {
		t.Fatalf("provider system prompt = %q, want %q", gotSystem, prompt)
	}
	events := eventsOf(t, st, tenant, session)
	if len(events) < 3 {
		t.Fatalf("want user + assistant tool call + tool result + assistant, got %d events", len(events))
	}
	var last agentcore.AssistantMessage
	if err := json.Unmarshal(events[len(events)-1].Payload, &last); err != nil {
		t.Fatal(err)
	}
	if got := ContentText(last.Content); got != "tool echo returned: echo hello" {
		t.Fatalf("final reply = %q", got)
	}
}

// TestRunnerRecordsTelemetry checks the observability seam: one span per run
// with tenant/session attributes, and the run counter/histogram.
func TestRunnerRecordsTelemetry(t *testing.T) {
	st := testStore(t)
	tenant, session := newSession(t, st)
	enqueueLegacyRun(t, st, tenant, session)
	ctx := context.Background()
	if _, err := st.AppendEvent(ctx, tenant, session, store.EventUserMessage, map[string]string{"text": "hello"}); err != nil {
		t.Fatal(err)
	}
	memory := telemetry.NewMemory()
	r, k := newTestRunner(t, st)
	r.Telemetry = &RunTelemetry{Context: memory, Metrics: memory}
	if _, err := execRun(t, k, r, tenant, session); err != nil {
		t.Fatal(err)
	}
	spans := memory.Spans()
	var runSpan *telemetry.RecordedSpan
	for i := range spans {
		if spans[i].Name == "keel.agent.run" {
			runSpan = &spans[i]
			break
		}
	}
	if runSpan == nil {
		t.Fatalf("spans = %#v, want a keel.agent.run root", spans)
	}
	if got := runSpan.Attributes["tenant"]; got != tenant.String() {
		t.Errorf("span tenant = %v", got)
	}
	if got := runSpan.Attributes["session"]; got != session.String() {
		t.Errorf("span session = %v", got)
	}
	foundRunCounter, foundDuration := false, false
	for _, measurement := range memory.Measurements() {
		switch measurement.Name {
		case "keel.agent.runs":
			foundRunCounter = true
			if measurement.Value != 1 {
				t.Errorf("run counter value = %v", measurement.Value)
			}
		case "keel.agent.run.duration":
			foundDuration = true
		}
	}
	if !foundRunCounter || !foundDuration {
		t.Errorf("measurements = %#v, want the run counter and duration", memory.Measurements())
	}
}
