package agent

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/store"
)

// sqliteTestRun wires the real Runner over an embedded SQLite store and runs
// one attempt for text "echo hi" (one tool round trip, then the final answer).
// It returns the committed events.
func sqliteTestRun(t *testing.T, text string) []store.Event {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "timestamps.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant, session := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "timestamps"); err != nil {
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
	if _, err := k.Commit(ctx, kernel.CommitRequest{
		Scope: scope, Kind: kernel.KindUserMessage, RequestID: "r1",
		// The edge stamps the commit clock on user.message (covered by the
		// httpapi input and harnessext TurnStarter tests); this raw kernel
		// commit stands in for that edge commit so the runner test observes a
		// stamped input alongside its own assistant/tool stamps.
		Payload: mustJSON(map[string]any{
			"text": text, "requestId": "r1", "timestamp": time.Now().UnixMilli(),
		}),
	}); err != nil {
		t.Fatalf("commit input: %v", err)
	}
	if err := st.EnqueueRun(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	lease, err := k.ClaimScope(ctx, scope, "timestamps-test", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	runner := NewRunner(k, k, FakeStream(), "fake", "fake", "", discardLog())
	registerTestkitTools(t, runner)
	if _, err := runner.RunAttempt(ctx, lease); err != nil {
		t.Fatalf("run: %v", err)
	}
	return eventsOf(t, st, tenant, session)
}

func assertNearNow(t *testing.T, label string, got int64, slack time.Duration) {
	t.Helper()
	if got <= 0 {
		t.Fatalf("%s timestamp = %d, want a real millisecond epoch", label, got)
	}
	now := time.Now().UnixMilli()
	delta := now - got
	if delta < 0 {
		delta = -delta
	}
	if delta > slack.Milliseconds() {
		t.Fatalf("%s timestamp = %d, off by %dms from now (%d)", label, got, delta, now)
	}
}

// TestRunnerStampsAssistantAndToolTimestamps pins issue #601 at the durable
// ledger: every committed assistant.message and tool.result carries the commit
// wall clock (never 0), and the tool result carries the same durationMs the
// run summary reports.
func TestRunnerStampsAssistantAndToolTimestamps(t *testing.T) {
	events := sqliteTestRun(t, "echo hi")
	var userMessages, assistantCount, toolResultCount int
	var assistantTs, toolTs int64
	var toolDurationMs *int64
	for _, ev := range events {
		switch ev.Kind {
		case store.EventUserMessage:
			var p struct {
				Timestamp int64 `json:"timestamp"`
			}
			if err := json.Unmarshal(ev.Payload, &p); err != nil {
				t.Fatalf("decode user.message: %v", err)
			}
			assertNearNow(t, "user.message", p.Timestamp, 2*time.Minute)
			userMessages++
		case store.EventAssistantMessage:
			var msg agentcore.AssistantMessage
			if err := json.Unmarshal(ev.Payload, &msg); err != nil {
				t.Fatalf("decode assistant.message: %v", err)
			}
			assistantCount++
			if msg.Timestamp == 0 {
				t.Fatalf("assistant.message[%d] payload carries timestamp 0: %s", assistantCount, ev.Payload)
			}
			if assistantTs == 0 || msg.Timestamp < assistantTs {
				assistantTs = msg.Timestamp
			}
		case store.EventToolResult:
			var msg agentcore.ToolResultMessage
			if err := json.Unmarshal(ev.Payload, &msg); err != nil {
				t.Fatalf("decode tool.result: %v", err)
			}
			toolResultCount++
			toolTs = msg.Timestamp
			toolDurationMs = msg.DurationMs
		case store.EventRunFinished:
			var summary struct {
				DurationMs  int64 `json:"durationMs"`
				ToolTimings []struct {
					Tool       string `json:"tool"`
					DurationMs int64  `json:"durationMs"`
				} `json:"toolTimings"`
			}
			if err := json.Unmarshal(ev.Payload, &summary); err != nil {
				t.Fatalf("decode run.finished: %v", err)
			}
			if len(summary.ToolTimings) != 1 {
				t.Fatalf("run.finished toolTimings = %+v, want one entry", summary.ToolTimings)
			}
			if toolDurationMs == nil || *toolDurationMs != summary.ToolTimings[0].DurationMs {
				t.Fatalf("tool.result durationMs = %v, run.finished timing = %d", toolDurationMs, summary.ToolTimings[0].DurationMs)
			}
		}
	}
	// Echo round trip: one input, tool-call assistant + final answer, one tool
	// result.
	if userMessages != 1 {
		t.Fatalf("user messages = %d, want 1", userMessages)
	}
	if assistantCount != 2 {
		t.Fatalf("assistant messages = %d, want 2", assistantCount)
	}
	if toolResultCount != 1 {
		t.Fatalf("tool results = %d, want 1", toolResultCount)
	}
	assertNearNow(t, "assistant.message", assistantTs, 2*time.Minute)
	assertNearNow(t, "tool.result", toolTs, 2*time.Minute)
	if toolDurationMs == nil {
		t.Fatal("tool.result durationMs is nil")
	}
	if *toolDurationMs < 0 {
		t.Fatalf("tool.result durationMs = %d, want non-negative", *toolDurationMs)
	}
	// The result is timed after the call it answers.
	if toolTs < assistantTs {
		t.Fatalf("tool.result timestamp %d precedes assistant timestamp %d", toolTs, assistantTs)
	}
}
