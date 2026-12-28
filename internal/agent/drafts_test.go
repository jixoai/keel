package agent

// Durable streaming draft tests (issue #680).

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/provider"
	"github.com/jixoai/keel/internal/store"
)

func memDraftScope(t *testing.T) (*kernel.MemStore, *kernel.Kernel, kernel.Scope) {
	t.Helper()
	mem := kernel.NewMemStore()
	k := kernel.New(mem, kernel.Options{})
	tenant, session := uuid.New(), uuid.New()
	mem.CreateSession(tenant, session)
	return mem, k, kernel.Scope{TenantID: tenant, SessionID: session}
}

type fakeDraftLease struct{ lease kernel.Lease }

func TestDraftWriterPersistsDeltasInBoundedChunksAndClearsOnCommit(t *testing.T) {
	_, k, scope := memDraftScope(t)
	ctx := context.Background()
	lease := kernel.Lease{Scope: scope, Token: kernel.OwnerToken{Owner: "a", Epoch: 1}}
	d := &draftWriter{
		store: k, scope: scope, attemptID: attemptDraftID(lease), maxBytes: 1 << 20,
		last: map[string]string{},
	}
	// Simulate streamed cumulative partials: only the suffix is stored.
	d.observe(ctx, agentcore.MessageUpdateEvent{Message: agentcore.AssistantMessage{
		RoleField: agentcore.RoleAssistant,
		Content:   agentcore.ContentList{agentcore.NewTextContent("Hello")},
	}})
	d.observe(ctx, agentcore.MessageUpdateEvent{Message: agentcore.AssistantMessage{
		RoleField: agentcore.RoleAssistant,
		Content:   agentcore.ContentList{agentcore.NewTextContent("Hello world")},
	}})
	d.observe(ctx, agentcore.ToolExecutionUpdateEvent{ToolCallID: "c1", PartialResult: agentcore.AgentToolResult{
		Content: agentcore.ContentList{agentcore.NewTextContent("tool output")},
	}})
	chunks, err := k.ListDraft(ctx, scope, attemptDraftID(lease), 10)
	if err != nil || len(chunks) != 3 {
		t.Fatalf("drafts mid-stream = %+v/%v, want 3 chunks", chunks, err)
	}
	if chunks[0].Kind != "text" || chunks[0].Payload != "Hello" || chunks[1].Payload != " world" || chunks[2].Kind != "tool" {
		t.Fatalf("draft chunks = %+v", chunks)
	}
	// A chunk larger than the 64 KiB bound is split.
	big := make([]byte, draftChunkBytes+100)
	for i := range big {
		big[i] = 'z'
	}
	d.observe(ctx, agentcore.MessageUpdateEvent{Message: agentcore.AssistantMessage{
		RoleField: agentcore.RoleAssistant,
		Content:   agentcore.ContentList{agentcore.NewTextContent(string(big))},
	}})
	chunks, _ = k.ListDraft(ctx, scope, attemptDraftID(lease), 10)
	for _, c := range chunks {
		if len(c.Payload) > draftChunkBytes {
			t.Fatalf("chunk payload %d bytes exceeds bound %d", len(c.Payload), draftChunkBytes)
		}
	}
	// Commit clears the attempt's drafts.
	d.finalizeCommitted(ctx)
	left, err := k.ListDraft(ctx, scope, attemptDraftID(lease), 10)
	if err != nil || len(left) != 0 {
		t.Fatalf("drafts after commit = %+v/%v, want none", left, err)
	}
}

// TestDraftWriterDiscardsStaleAttemptsOnBegin pins crash recovery: drafts from
// an older attempt (a process killed mid-stream) are discarded when a new
// attempt starts, so no partial text can ever be resumed as visible content.
func TestDraftWriterDiscardsStaleAttemptsOnBegin(t *testing.T) {
	_, k, scope := memDraftScope(t)
	ctx := context.Background()
	staleChunk := kernel.DraftChunk{AttemptID: "crashed-attempt", Seq: 1, Kind: "text", Payload: "half a reply"}
	if err := k.AppendDraft(ctx, scope, staleChunk); err != nil {
		t.Fatal(err)
	}
	lease := kernel.Lease{Scope: scope, Token: kernel.OwnerToken{Owner: "b", Epoch: 2}, AttemptID: uuid.New()}
	d := &draftWriter{store: k, scope: scope, attemptID: attemptDraftID(lease), maxBytes: 1 << 20, last: map[string]string{}}
	d.begin(ctx)
	if left, _ := k.ListDraft(ctx, scope, "crashed-attempt", 10); len(left) != 0 {
		t.Fatalf("stale draft survived begin: %+v", left)
	}
}

// TestDraftFailureNeverFailsTheRun pins the best-effort contract: a broken
// draft store logs once and disables drafting; the model stream continues.
func TestDraftFailureNeverFailsTheRun(t *testing.T) {
	_, k, scope := memDraftScope(t)
	ctx := context.Background()
	lease := kernel.Lease{Scope: scope, Token: kernel.OwnerToken{Owner: "a", Epoch: 1}}
	d := &draftWriter{store: failingDrafts{inner: k}, scope: scope, attemptID: attemptDraftID(lease), maxBytes: 1 << 20, last: map[string]string{}}
	d.observe(ctx, agentcore.MessageUpdateEvent{Message: agentcore.AssistantMessage{
		RoleField: agentcore.RoleAssistant,
		Content:   agentcore.ContentList{agentcore.NewTextContent("streamed")},
	}})
	if !d.disabled {
		t.Fatal("a failed draft write did not disable drafting")
	}
	// Subsequent writes are skipped (no retries storming the store).
	d.observe(ctx, agentcore.MessageUpdateEvent{Message: agentcore.AssistantMessage{
		RoleField: agentcore.RoleAssistant,
		Content:   agentcore.ContentList{agentcore.NewTextContent("streamed more")},
	}})
	// begin/end also tolerate the failure without panicking.
	d.begin(ctx)
	d.end()
}

type failingDrafts struct{ inner kernel.DraftStore }

func (f failingDrafts) AppendDraft(context.Context, kernel.Scope, kernel.DraftChunk) error {
	return errors.New("draft store down")
}
func (f failingDrafts) DeleteDraftAttempt(context.Context, kernel.Scope, string) (int64, error) {
	return 0, errors.New("draft store down")
}
func (f failingDrafts) DeleteDraftAttemptsExcept(context.Context, kernel.Scope, string) (int64, error) {
	return 0, errors.New("draft store down")
}
func (f failingDrafts) ListDraft(context.Context, kernel.Scope, string, int) ([]kernel.DraftChunk, error) {
	return nil, errors.New("draft store down")
}
func (f failingDrafts) PruneDrafts(context.Context, kernel.Scope, int64) (int64, error) {
	return 0, errors.New("draft store down")
}

// TestStreamingRunPersistsDraftThenCommitsCleanly drives a real SQLite runner
// with a streaming provider that emits partial updates; after the attempt the
// draft table must be empty and the committed assistant message present, and
// the transcript/replay must not contain any draft rows.
func TestStreamingRunPersistsDraftThenCommitsCleanly(t *testing.T) {
	st, k, scope := sqliteAgentFixture(t)
	ctx := context.Background()
	if err := st.UpsertTaskCardRow(ctx, store.TaskCardRow{
		TenantID: scope.TenantID, SessionID: scope.SessionID, TaskID: uuid.New(),
		Title: "Session", Status: "open", Origin: "session",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Commit(ctx, kernel.CommitRequest{
		Scope: scope, Kind: kernel.KindUserMessage, RequestID: "r1",
		Payload: mustJSON(map[string]any{"text": "hello", "requestId": "r1"}),
	}); err != nil {
		t.Fatal(err)
	}
	streaming := func(ctx context.Context, model string, llm provider.LlmContext, cfg provider.StreamConfig) (*provider.AssistantMessageEventStream, error) {
		s := provider.NewAssistantMessageEventStream(4)
		go func() {
			defer s.Close()
			text := "streamed answer"
			_ = s.Emit(ctx, provider.StreamStartEvent{Partial: agentcore.AssistantMessage{RoleField: agentcore.RoleAssistant}})
			_ = s.Emit(ctx, provider.StreamTextEvent{Partial: agentcore.AssistantMessage{
				RoleField: agentcore.RoleAssistant,
				Content:   agentcore.ContentList{agentcore.NewTextContent("streamed")},
			}})
			_ = s.Emit(ctx, provider.StreamTextEvent{Partial: agentcore.AssistantMessage{
				RoleField: agentcore.RoleAssistant,
				Content:   agentcore.ContentList{agentcore.NewTextContent(text)},
			}})
			_ = s.Emit(ctx, provider.StreamDoneEvent{Message: agentcore.AssistantMessage{
				RoleField:  agentcore.RoleAssistant,
				Content:    agentcore.ContentList{agentcore.NewTextContent(text)},
				StopReason: agentcore.StopReasonEndTurn,
			}})
		}()
		return s, nil
	}
	runner := NewRunner(k, k, streaming, "fake", "fake", "", discardLog())
	registerTestkitTools(t, runner)
	if runner.Drafts == nil {
		t.Fatal("NewRunner did not derive the DraftStore seam from the kernel")
	}
	lease, err := k.ClaimScope(ctx, scope, "draft-run", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runner.RunAttempt(ctx, lease); err != nil {
		t.Fatalf("run attempt: %v", err)
	}
	if err := k.Finish(ctx, kernel.FinishRequest{Lease: lease, Cursor: 10, MaxAttempts: 3}); err != nil {
		t.Fatal(err)
	}
	// The attempt drained the draft table (commit cleared it).
	chunks, err := k.ListDraft(ctx, scope, attemptDraftID(lease), 50)
	if err != nil || len(chunks) != 0 {
		t.Fatalf("draft rows after settled attempt = %+v/%v, want none", chunks, err)
	}
	// The committed message is the only visible transcript fact.
	events := eventsOf(t, st, scope.TenantID, scope.SessionID)
	assistants := assistantEvents(events)
	if len(assistants) != 1 {
		t.Fatalf("assistant messages = %d, want 1", len(assistants))
	}
	msgs, _ := DecodeMessages(events, nil)
	for _, m := range msgs {
		if a, ok := m.(agentcore.AssistantMessage); ok && ContentText(a.Content) != "streamed answer" {
			t.Fatalf("transcript assistant text = %q, want the committed full answer", ContentText(a.Content))
		}
	}
}
