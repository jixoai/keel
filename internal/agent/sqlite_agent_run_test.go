package agent

// SQLite integration coverage for the desktop-local run path. The unit tests in
// internal/store prove the fork fact and checkpoint policy individually; this
// test wires both seams into the real Runner/Worker over the embedded SQLite
// backend and asserts a completed run. Before #70 the first read returned the
// fail-closed SQLite 501 and the run failed with turns:0 before any provider
// call.

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/provider"
	"github.com/jixoai/keel/internal/sessionfork"
	"github.com/jixoai/keel/internal/sessionpolicy"
	"github.com/jixoai/keel/internal/store"
)

func TestSQLiteAgentRunUsesForkPrefixAndCheckpointPolicy(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "agent-run.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)

	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "sqlite-agent-run"); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	parent, child := uuid.New(), uuid.New()
	for _, session := range []uuid.UUID{parent, child} {
		if err := st.CreateSession(ctx, tenant, session); err != nil {
			t.Fatalf("create session %s: %v", session, err)
		}
	}

	sqliteKernel, err := kernel.NewSQLite(st)
	if err != nil {
		t.Fatalf("open sqlite kernel: %v", err)
	}
	k := kernel.New(sqliteKernel, kernel.Options{})

	// The parent prefix is read at run time, never copied into the child.
	parentScope := kernel.Scope{TenantID: tenant, SessionID: parent}
	receipt, err := k.Commit(ctx, kernel.CommitRequest{
		Scope: parentScope, Kind: kernel.KindUserMessage, RequestID: "parent-1",
		Payload: mustJSON(map[string]any{"text": "parent context"}),
	})
	if err != nil {
		t.Fatalf("commit parent input: %v", err)
	}
	if err := st.RecordSessionFork(ctx, tenant, child, sessionfork.Fact{
		ParentSessionID: parent, OriginSeq: receipt.Seq,
	}); err != nil {
		t.Fatalf("record fork: %v", err)
	}
	if _, err := st.SetSessionCheckpointPolicy(ctx, tenant, child, json.RawMessage(`{ "maxCheckpoints" : 2 }`)); err != nil {
		t.Fatalf("set checkpoint policy: %v", err)
	}
	policies := sessionpolicy.New(st, nil)
	policy, err := policies.CheckpointPolicy(ctx, tenant, child)
	if err != nil {
		t.Fatalf("read checkpoint policy: %v", err)
	}
	if policy.MaxCheckpoints != 2 {
		t.Fatalf("effective maxCheckpoints = %d, want 2", policy.MaxCheckpoints)
	}

	// Queue the child's run only after its input exists, so the worker never
	// claims an empty run.
	childScope := kernel.Scope{TenantID: tenant, SessionID: child}
	commitInput(t, k, childScope, "child-1", "hello sqlite agent", "", nil)
	if err := st.EnqueueRun(ctx, tenant, child); err != nil {
		t.Fatalf("enqueue run: %v", err)
	}

	base := FakeStream()
	var sawParentPrefix atomic.Bool
	stream := func(ctx context.Context, model string, llm provider.LlmContext, cfg provider.StreamConfig) (*provider.AssistantMessageEventStream, error) {
		for _, message := range llm.Messages {
			user, ok := message.(agentcore.UserMessage)
			if ok && ContentText(user.Content) == "parent context" {
				sawParentPrefix.Store(true)
			}
		}
		return base(ctx, model, llm, cfg)
	}

	runner := NewRunner(k, k, stream, "fake", "fake", "", discardLog())
	runner.ForkPrefixes = st
	runner.CheckpointPolicies = policies
	worker := NewWorker(k, st, runner, "sqlite-agent-run-test", 1, discardLog())
	worker.Committer = k
	worker.Poll = 5 * time.Millisecond
	worker.Lease = time.Minute

	workerCtx, cancel := context.WithCancel(ctx)
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		worker.Run(workerCtx)
	}()
	t.Cleanup(func() {
		cancel()
		<-workerDone
	})

	deadline := time.Now().Add(10 * time.Second)
	var (
		events       []store.Event
		assistantOK  bool
		finishedOK   bool
		finishedSeen bool
	)
	for {
		events, err = st.LoadEvents(ctx, tenant, child, 0, 500)
		if err != nil {
			t.Fatalf("load events: %v", err)
		}
		for _, event := range events {
			switch event.Kind {
			case store.EventAssistantMessage:
				assistantOK = true
			case store.EventRunFinished:
				finishedSeen = true
				var summary struct {
					Status string `json:"status"`
				}
				if err := json.Unmarshal(event.Payload, &summary); err != nil {
					t.Fatalf("decode run.finished: %v", err)
				}
				finishedOK = summary.Status == kernel.RunSummaryDone
			}
		}
		if finishedSeen {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("run did not finish within 10s; events=%+v", events)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !assistantOK {
		t.Fatalf("no assistant.message; events=%+v", events)
	}
	if !finishedOK {
		t.Fatalf("run.finished did not report %q; events=%+v", kernel.RunSummaryDone, events)
	}
	if !sawParentPrefix.Load() {
		t.Fatal("the provider never received the parent fork prefix")
	}
}
