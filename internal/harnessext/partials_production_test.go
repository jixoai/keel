// The production resume snapshot's lifecycle, end to end through the real
// runner: the stream decorator publishes the deltas, the runner commits the
// assistant.message (the boundary the snapshot is bound to), and only the
// runner's settled hook clears the preview (issue #123 review P1).
//
// The test exists because the hub/SSE tests call CommitMessage manually: they
// would keep passing even if the production wiring never reached the hub. Here
// the assertion runs inside MessageCommitted itself, so it fails when the
// stream decorator clears the snapshot before the runner commits.
package harnessext

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/agent"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/provider"
	"github.com/jixoai/keel/internal/store"
)

// startPartialRunFixture builds a real SQLite kernel, a session with one owed
// input and a claimed lease, so runner.Run executes the loop exactly as the
// worker does (minus the worker's settle).
func startPartialRunFixture(t *testing.T) (context.Context, *kernel.Kernel, kernel.Lease, uuid.UUID, uuid.UUID, *PartialHub) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "control.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant, session := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "partials-runner"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	klog, err := kernel.NewSQLite(st)
	if err != nil {
		t.Fatalf("sqlite kernel: %v", err)
	}
	kern := kernel.New(klog, kernel.Options{})
	payload := []byte(`{"text":"go","requestId":"go"}`)
	if _, err := kern.Commit(ctx, kernel.CommitRequest{
		Scope:     kernel.Scope{TenantID: tenant, SessionID: session},
		Kind:      kernel.KindUserMessage,
		RequestID: "go",
		Payload:   payload,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.EnqueueRun(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	lease, err := kern.ClaimScope(ctx, kernel.Scope{TenantID: tenant, SessionID: session}, "runtime-partials-runner", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return ctx, kern, lease, tenant, session, NewPartialHub()
}

func assistantText(value string) agentcore.AssistantMessage {
	return agentcore.AssistantMessage{
		RoleField: agentcore.RoleAssistant,
		Content:   agentcore.ContentList{agentcore.NewTextContent(value)},
	}
}

// TestRunCommitSeesTheLiveDraftAndSettledClearsIt is the P1 integration:
// with the real StreamTee + runner, the live draft must be resumable up to the
// moment MessageCommitted observes it, and CommitMessage must then drop it so
// the committed body is never replayed as a preview (issue #759). The settled
// hook leaves no state behind.
func TestRunCommitSeesTheLiveSnapshotAndSettledClearsIt(t *testing.T) {
	ctx, kern, lease, tenant, session, hub := startPartialRunFixture(t)
	const body = "Hello 世界"
	base := func(ctx context.Context, _ string, _ provider.LlmContext, _ provider.StreamConfig) (*provider.AssistantMessageEventStream, error) {
		stream := provider.NewAssistantMessageEventStream(4)
		go func() {
			defer stream.Close()
			message := assistantText(body)
			_ = stream.Emit(ctx, provider.StreamStartEvent{Partial: message})
			_ = stream.Emit(ctx, provider.StreamTextEvent{Partial: message})
			_ = stream.Emit(ctx, provider.StreamDoneEvent{Message: message})
		}()
		return stream, nil
	}
	runner := agent.NewRunner(kern, kern, StreamTee(base, hub), "fake", "fake", "", slog.New(slog.NewTextHandler(io.Discard, nil)))
	runner.ToolAccess = agent.AllowAllToolAccess{}

	commitCheck := make(chan string, 2)
	var committed atomic.Bool
	runner.MessageCommitted = func(scope kernel.Scope, seq int64, text string) {
		committed.Store(true)
		// Before the commit the live draft resumes (the tee published it and
		// nothing cleared it early: with the old decorator clear this saw no
		// frame).
		ch, cancel := hub.SubscribeResumeAt(scope.TenantID, scope.SessionID, seq, hub.Epoch(scope.TenantID, scope.SessionID))
		select {
		case frame, ok := <-ch:
			if !ok {
				cancel()
				commitCheck <- "subscriber channel closed before the draft"
				return
			}
			cancel()
			commitCheck <- frame.Delta
		case <-time.After(2 * time.Second):
			cancel()
			commitCheck <- "no resume frame"
			return
		}
		// The commit drops the draft: the committed event owns the body, so a
		// new subscription gets no preview frame.
		hub.CommitMessage(scope.TenantID, scope.SessionID, seq, text)
		after, cancelAfter := hub.SubscribeResumeAt(scope.TenantID, scope.SessionID, seq, hub.Epoch(scope.TenantID, scope.SessionID))
		defer cancelAfter()
		select {
		case frame := <-after:
			commitCheck <- "committed text replayed as preview: " + frame.Delta
		case <-time.After(50 * time.Millisecond):
		}
	}
	var settled atomic.Bool
	runner.StreamSettled = func(scope kernel.Scope) {
		settled.Store(true)
		hub.ClearSnapshot(scope.TenantID, scope.SessionID)
	}

	runCtx := WithRunScope(ctx, RunScope{TenantID: tenant, SessionID: session, RunID: "run-partials"})
	if _, err := runner.Run(runCtx, lease); err != nil {
		t.Fatalf("run: %v", err)
	}
	if !committed.Load() {
		t.Fatal("the runner never committed an assistant.message")
	}
	select {
	case text := <-commitCheck:
		if text != body {
			t.Fatalf("resume inside MessageCommitted = %q, want the live draft %q (the decorator cleared it before the commit)", text, body)
		}
	default:
		t.Fatal("MessageCommitted did not observe the draft")
	}
	select {
	case extra := <-commitCheck:
		t.Fatal(extra)
	default:
	}
	if !settled.Load() {
		t.Fatal("the runner never called StreamSettled")
	}
	if texts, generations := hub.sessionEntries(); texts != 0 || generations != 0 {
		t.Fatalf("entries after the settled run = %d texts / %d generations, want none", texts, generations)
	}
}

// TestRunSettledClearsAnUncommittedDraft pins the other half: a run that ends
// without an assistant.message commit (here: cancelled mid-stream) still
// clears the draft when it settles, so the next run never inherits it.
func TestRunSettledClearsAnUncommittedDraft(t *testing.T) {
	ctx, kern, lease, tenant, session, hub := startPartialRunFixture(t)
	release := make(chan struct{})
	defer close(release)
	base := func(ctx context.Context, _ string, _ provider.LlmContext, _ provider.StreamConfig) (*provider.AssistantMessageEventStream, error) {
		stream := provider.NewAssistantMessageEventStream(4)
		go func() {
			defer stream.Close()
			message := assistantText("partial draft")
			_ = stream.Emit(ctx, provider.StreamStartEvent{Partial: message})
			_ = stream.Emit(ctx, provider.StreamTextEvent{Partial: message})
			// No StreamDone: the run is cancelled while the draft is live.
			select {
			case <-ctx.Done():
			case <-release:
			}
		}()
		return stream, nil
	}
	runner := agent.NewRunner(kern, kern, StreamTee(base, hub), "fake", "fake", "", slog.New(slog.NewTextHandler(io.Discard, nil)))
	runner.ToolAccess = agent.AllowAllToolAccess{}
	var settled atomic.Bool
	runner.StreamSettled = func(scope kernel.Scope) {
		settled.Store(true)
		hub.ClearSnapshot(scope.TenantID, scope.SessionID)
	}
	runner.MessageCommitted = func(scope kernel.Scope, seq int64, text string) {
		hub.CommitMessage(scope.TenantID, scope.SessionID, seq, text)
	}

	runCtx, cancel := context.WithCancel(WithRunScope(ctx, RunScope{TenantID: tenant, SessionID: session, RunID: "run-partials-cancel"}))
	done := make(chan error, 1)
	go func() {
		_, err := runner.Run(runCtx, lease)
		done <- err
	}()
	// Wait until the draft exists (the tee published it), then cancel.
	deadline := time.Now().Add(5 * time.Second)
	for {
		if text, ok := hub.Snapshot(tenant, session); ok && text != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the tee never published the draft")
		}
		time.Sleep(2 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the cancelled run did not return")
	}
	if !settled.Load() {
		t.Fatal("the settled hook did not run for the cancelled attempt")
	}
	if texts, generations := hub.sessionEntries(); texts != 0 || generations != 0 {
		t.Fatalf("entries after the cancelled run = %d texts / %d generations, want none", texts, generations)
	}
}
