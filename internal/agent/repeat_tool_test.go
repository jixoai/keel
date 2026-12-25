package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/supervisor"
)

var errTestCommit = errors.New("audit ledger unavailable")

func newDetectorForTest(t *testing.T, policy supervisor.GuardrailPolicy, ledger *recordingCommitter) *repeatToolDetector {
	t.Helper()
	if !policy.RepeatToolReminder {
		policy.RepeatToolReminder = true
	}
	if ledger == nil {
		ledger = &recordingCommitter{}
	}
	lease := kernel.Lease{
		Scope: kernel.Scope{TenantID: uuid.New(), SessionID: uuid.New()},
		Token: kernel.OwnerToken{Owner: "repeat-test", Epoch: 2},
	}
	runner := &Runner{
		Committer:  ledger,
		Logger:     discardLog(),
		Guardrails: func() (supervisor.GuardrailPolicy, error) { return policy, nil },
	}
	guard, err := newRunGuard(runner, lease)
	if err != nil {
		t.Fatalf("newRunGuard: %v", err)
	}
	detector, err := newRepeatToolDetector(guard.policySnapshot(), guard)
	if err != nil {
		t.Fatalf("newRepeatToolDetector: %v", err)
	}
	if detector == nil {
		t.Fatal("detector is nil")
	}
	return detector
}

func toolCall(name, args string) agentcore.AgentToolCall {
	return agentcore.AgentToolCall{ID: "call", Name: name, Arguments: json.RawMessage(args)}
}

func drainTexts(d *repeatToolDetector) []string {
	var out []string
	for _, msg := range d.drain() {
		if user, ok := msg.(agentcore.UserMessage); ok {
			out = append(out, ContentText(user.Content))
		}
	}
	return out
}

func TestRepeatToolCanonicalArguments(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"key order", `{"b":2,"a":1}`, `{"a":1,"b":2}`},
		{"nested key order", `{"x":{"z":1,"y":[{"b":2,"a":1}]}}`, `{"x":{"y":[{"a":1,"b":2}],"z":1}}`},
		{"whitespace", "{\n  \"a\": 1,\n  \"b\": 2\n}", `{"a":1,"b":2}`},
		{"array order preserved", `{"a":[2,1]}`, `{"a":[2,1]}`},
		{"number forms", `{"n":1.0,"z":-0,"big":1e3}`, `{"big":1000,"n":1,"z":0}`},
		{"string escapes", `{"a":"<tag>&"}`, `{"a":"<tag>&"}`},
		{"invalid json falls back to raw", `{"a":`, `{"a":`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := canonicalToolArguments(json.RawMessage(tc.raw)); got != tc.want {
				t.Fatalf("canonicalToolArguments(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestRepeatToolThresholdsAndTiers(t *testing.T) {
	ledger := &recordingCommitter{}
	detector := newDetectorForTest(t, supervisor.GuardrailPolicy{RepeatToolThresholds: []int{3, 5, 8}}, ledger)
	call := toolCall("read", `{"path":"/tmp/a"}`)
	for i := 1; i <= 10; i++ {
		detector.observe(call, false)
		texts := drainTexts(detector)
		switch i {
		case 3:
			if len(texts) != 1 || texts[0] != repeatToolGentleReminder {
				t.Fatalf("count %d reminders = %v, want gentle", i, texts)
			}
		case 5:
			if len(texts) != 1 || !strings.Contains(texts[0], "- consecutive_calls: 5\n") ||
				!strings.Contains(texts[0], "- tool: read\n") || !strings.Contains(texts[0], "- arguments: {\"path\":\"/tmp/a\"}") {
				t.Fatalf("count %d reminders = %v", i, texts)
			}
		case 8:
			if len(texts) != 1 || !strings.Contains(texts[0], "- consecutive_calls: 8\n") {
				t.Fatalf("count %d reminders = %v", i, texts)
			}
		default:
			if len(texts) != 0 {
				t.Fatalf("count %d produced reminders %v, want none (exact thresholds only)", i, texts)
			}
		}
	}
	facts := ledger.ofKind(kernel.KindGuardrailTripped)
	if len(facts) != 3 || !facts[0].System {
		t.Fatalf("guardrail facts = %d, want 3 system facts", len(facts))
	}
	for i, wantCount := range []float64{3, 5, 8} {
		payload := decodeGuardPayload(t, facts[i])
		if payload["trigger"] != GuardrailRepeatToolCall || payload["outcome"] != "advisory" ||
			payload["source"] != repeatToolSource || payload["count"] != wantCount || payload["tool"] != "read" {
			t.Fatalf("fact[%d] = %+v", i, payload)
		}
	}
}

func TestRepeatToolCustomThresholdsSorted(t *testing.T) {
	detector := newDetectorForTest(t, supervisor.GuardrailPolicy{RepeatToolThresholds: []int{4, 2}}, nil)
	call := toolCall("read", `{"path":"a"}`)
	var seen []int
	for i := 1; i <= 4; i++ {
		detector.observe(call, false)
		texts := drainTexts(detector)
		if len(texts) > 0 {
			seen = append(seen, i)
			if i == 2 && texts[0] != repeatToolGentleReminder {
				t.Fatalf("first threshold below sorted order was not gentle: %v", texts)
			}
			if i == 4 && !strings.Contains(texts[0], "consecutive_calls: 4") {
				t.Fatalf("second threshold not detailed: %v", texts)
			}
		}
	}
	if len(seen) != 2 || seen[0] != 2 || seen[1] != 4 {
		t.Fatalf("reminder thresholds = %v, want [2 4]", seen)
	}
}

func TestRepeatToolChainRules(t *testing.T) {
	t.Run("different tracked call resets count to 1", func(t *testing.T) {
		detector := newDetectorForTest(t, supervisor.GuardrailPolicy{RepeatToolThresholds: []int{2}}, nil)
		detector.observe(toolCall("read", `{"path":"a"}`), false)
		detector.observe(toolCall("read", `{"path":"a"}`), false)
		if texts := drainTexts(detector); len(texts) != 1 {
			t.Fatalf("two repeats = %v, want reminder", texts)
		}
		detector.observe(toolCall("read", `{"path":"b"}`), false)
		if texts := drainTexts(detector); len(texts) != 0 {
			t.Fatalf("different args produced reminder: %v", texts)
		}
		detector.observe(toolCall("read", `{"path":"b"}`), false)
		if texts := drainTexts(detector); len(texts) != 1 {
			t.Fatalf("new chain did not count from 1: %v", texts)
		}
	})
	t.Run("exact canonical match only", func(t *testing.T) {
		detector := newDetectorForTest(t, supervisor.GuardrailPolicy{RepeatToolThresholds: []int{2}}, nil)
		detector.observe(toolCall("read", `{"path":"a","x":1}`), false)
		detector.observe(toolCall("read", `{"x":1,"path":"a"}`), false) // same canonical
		if texts := drainTexts(detector); len(texts) != 1 {
			t.Fatalf("canonical-equal calls = %v, want reminder", texts)
		}
		detector.observe(toolCall("read", `{"x":2,"path":"a"}`), false)
		detector.observe(toolCall("read", `{"x":1,"path":"a "}`), false) // whitespace inside value differs
		if texts := drainTexts(detector); len(texts) != 0 {
			t.Fatalf("near-identical variants produced reminder: %v", texts)
		}
	})
	t.Run("exclude is transparent", func(t *testing.T) {
		detector := newDetectorForTest(t, supervisor.GuardrailPolicy{
			RepeatToolThresholds: []int{2},
			RepeatToolExclude:    []string{"tasks"},
		}, nil)
		detector.observe(toolCall("read", `{"path":"a"}`), false)
		detector.observe(toolCall("tasks", `{"action":"update"}`), false) // transparent
		detector.observe(toolCall("read", `{"path":"a"}`), false)
		if texts := drainTexts(detector); len(texts) != 1 {
			t.Fatalf("excluded interleaving laundered the chain: %v", texts)
		}
	})
	t.Run("include limits tracking", func(t *testing.T) {
		detector := newDetectorForTest(t, supervisor.GuardrailPolicy{
			RepeatToolThresholds: []int{2},
			RepeatToolInclude:    []string{"read", "mcp_*"},
		}, nil)
		detector.observe(toolCall("bash", `{"command":"ls"}`), false)
		detector.observe(toolCall("bash", `{"command":"ls"}`), false)
		if texts := drainTexts(detector); len(texts) != 0 {
			t.Fatalf("untracked tool produced reminder: %v", texts)
		}
		detector.observe(toolCall("mcp_read", `{"s":"x"}`), false)
		detector.observe(toolCall("mcp_read", `{"s":"x"}`), false)
		if texts := drainTexts(detector); len(texts) != 1 {
			t.Fatalf("wildcard-included tool did not produce reminder: %v", texts)
		}
	})
	t.Run("wildcard exclude", func(t *testing.T) {
		detector := newDetectorForTest(t, supervisor.GuardrailPolicy{
			RepeatToolThresholds: []int{2},
			RepeatToolExclude:    []string{"mcp_*"},
		}, nil)
		detector.observe(toolCall("mcp_foo", `{}`), false)
		detector.observe(toolCall("mcp_foo", `{}`), false)
		if texts := drainTexts(detector); len(texts) != 0 {
			t.Fatalf("wildcard-excluded tool produced reminder: %v", texts)
		}
	})
	t.Run("restartCountAfter success clears without counting", func(t *testing.T) {
		detector := newDetectorForTest(t, supervisor.GuardrailPolicy{
			RepeatToolThresholds:   []int{2},
			RepeatToolRestartAfter: []string{"wait_agent"},
		}, nil)
		detector.observe(toolCall("read", `{"path":"a"}`), false)
		detector.observe(toolCall("wait_agent", `{}`), false) // success clears
		detector.observe(toolCall("read", `{"path":"a"}`), false)
		if texts := drainTexts(detector); len(texts) != 0 {
			t.Fatalf("successful restart tool did not clear chain: %v", texts)
		}
		detector.observe(toolCall("read", `{"path":"a"}`), false)
		if texts := drainTexts(detector); len(texts) != 1 {
			t.Fatalf("chain after restart did not count from 1: %v", texts)
		}
	})
	t.Run("failed restartCountAfter goes through normal chain", func(t *testing.T) {
		detector := newDetectorForTest(t, supervisor.GuardrailPolicy{
			RepeatToolThresholds:   []int{2},
			RepeatToolRestartAfter: []string{"wait_agent"},
		}, nil)
		detector.observe(toolCall("wait_agent", `{"job":"unknown"}`), true)
		detector.observe(toolCall("wait_agent", `{"job":"unknown"}`), true)
		if texts := drainTexts(detector); len(texts) != 1 {
			t.Fatalf("failed restart calls must count: %v", texts)
		}
	})
	t.Run("restartCountAfter wins over exclude and include", func(t *testing.T) {
		detector := newDetectorForTest(t, supervisor.GuardrailPolicy{
			RepeatToolThresholds:   []int{2},
			RepeatToolInclude:      []string{"read"},
			RepeatToolRestartAfter: []string{"wait_agent"},
		}, nil)
		detector.observe(toolCall("read", `{"path":"a"}`), false)
		detector.observe(toolCall("wait_agent", `{}`), false)
		detector.observe(toolCall("read", `{"path":"a"}`), false)
		if texts := drainTexts(detector); len(texts) != 0 {
			t.Fatalf("restart tool outside include did not clear chain: %v", texts)
		}
	})
	t.Run("denied and failed calls count", func(t *testing.T) {
		detector := newDetectorForTest(t, supervisor.GuardrailPolicy{RepeatToolThresholds: []int{2}}, nil)
		detector.observe(toolCall("bash", `{"command":"false"}`), true)
		detector.observe(toolCall("bash", `{"command":"false"}`), true)
		if texts := drainTexts(detector); len(texts) != 1 {
			t.Fatalf("failed/denied repeats must count: %v", texts)
		}
	})
	t.Run("matching tool with different arguments does not fire", func(t *testing.T) {
		detector := newDetectorForTest(t, supervisor.GuardrailPolicy{RepeatToolThresholds: []int{2}}, nil)
		for i := 0; i < 6; i++ {
			detector.observe(toolCall("read", `{"path":"`+string(rune('a'+i))+`"}`), false)
		}
		if texts := drainTexts(detector); len(texts) != 0 {
			t.Fatalf("varied arguments produced reminders: %v", texts)
		}
	})
	t.Run("user message resets chain", func(t *testing.T) {
		detector := newDetectorForTest(t, supervisor.GuardrailPolicy{RepeatToolThresholds: []int{2}}, nil)
		detector.observe(toolCall("read", `{"path":"a"}`), false)
		detector.reset()
		detector.observe(toolCall("read", `{"path":"a"}`), false)
		if texts := drainTexts(detector); len(texts) != 0 {
			t.Fatalf("chain survived a user reset: %v", texts)
		}
		detector.observe(toolCall("read", `{"path":"a"}`), false)
		if texts := drainTexts(detector); len(texts) != 1 {
			t.Fatalf("chain did not count from 1 after reset: %v", texts)
		}
	})
	t.Run("separate detectors are independent", func(t *testing.T) {
		first := newDetectorForTest(t, supervisor.GuardrailPolicy{RepeatToolThresholds: []int{2}}, nil)
		second := newDetectorForTest(t, supervisor.GuardrailPolicy{RepeatToolThresholds: []int{2}}, nil)
		first.observe(toolCall("read", `{"path":"a"}`), false)
		second.observe(toolCall("read", `{"path":"a"}`), false)
		first.observe(toolCall("read", `{"path":"a"}`), false)
		if texts := drainTexts(first); len(texts) != 1 {
			t.Fatalf("first detector did not fire: %v", texts)
		}
		if texts := drainTexts(second); len(texts) != 0 {
			t.Fatalf("second detector was affected by the first: %v", texts)
		}
	})
	t.Run("preview truncation suffix", func(t *testing.T) {
		preview := 5
		detector := newDetectorForTest(t, supervisor.GuardrailPolicy{
			RepeatToolThresholds:            []int{2, 3},
			RepeatToolArgumentsPreviewChars: &preview,
		}, nil)
		call := toolCall("read", `{"path":"0123456789"}`)
		detector.observe(call, false)
		detector.observe(call, false) // first threshold: gentle
		if gentle := drainTexts(detector); len(gentle) != 1 || gentle[0] != repeatToolGentleReminder {
			t.Fatalf("first threshold reminders = %v, want gentle only", gentle)
		}
		detector.observe(call, false) // second threshold: detailed with preview
		texts := drainTexts(detector)
		if len(texts) != 1 {
			t.Fatalf("second threshold reminders = %v, want 1", texts)
		}
		// canonical is {"path":"0123456789"} (22 chars); first 5 chars are {"pat
		if !strings.Contains(texts[0], `- arguments: {"pat… (+16 more chars)`) {
			t.Fatalf("detailed reminder = %q, want truncated arguments suffix", texts[0])
		}
	})
	t.Run("long preview is not truncated", func(t *testing.T) {
		detector := newDetectorForTest(t, supervisor.GuardrailPolicy{RepeatToolThresholds: []int{2}}, nil)
		call := toolCall("read", `{"path":"a"}`)
		detector.observe(call, false)
		detector.observe(call, false)
		texts := drainTexts(detector)
		if len(texts) != 1 || strings.Contains(texts[0], "more chars") {
			t.Fatalf("short arguments were truncated: %v", texts)
		}
	})
}

func TestRepeatToolAuditCommitFailureStillDelivers(t *testing.T) {
	ledger := &recordingCommitter{err: errTestCommit}
	detector := newDetectorForTest(t, supervisor.GuardrailPolicy{RepeatToolThresholds: []int{2}}, ledger)
	call := toolCall("read", `{"path":"a"}`)
	detector.observe(call, false)
	detector.observe(call, false)
	if texts := drainTexts(detector); len(texts) != 1 {
		t.Fatalf("reminder dropped when the audit commit failed: %v", texts)
	}
}

// TestGuideFeedDeliversRemindersBeforeGuideAndResetsChain proves the steering
// seam: queued reminders are returned by the poll before a real guide input in
// the same poll, and delivering a user guide resets the repeat chain.
func TestGuideFeedDeliversRemindersBeforeGuideAndResetsChain(t *testing.T) {
	ctx := context.Background()
	mem := kernel.NewMemStore()
	kern := kernel.New(mem, kernel.Options{})
	tenant, session := uuid.New(), uuid.New()
	mem.CreateSession(tenant, session)
	scope := kernel.Scope{TenantID: tenant, SessionID: session}
	if _, err := kern.Commit(ctx, kernel.CommitRequest{
		Scope: scope, Kind: kernel.KindUserMessage, RequestID: "g1",
		Payload: mustJSON(map[string]any{"text": "new direction", "requestId": "g1", "delivery": kernel.DeliveryGuide}),
	}); err != nil {
		t.Fatalf("commit guide: %v", err)
	}
	runner := &Runner{Events: kern, Logger: discardLog()}
	lease := kernel.Lease{Scope: scope, Token: kernel.OwnerToken{Owner: "guide-test", Epoch: 1}}
	feed := newGuideFeed(runner, lease, 0)
	detector := newDetectorForTest(t, supervisor.GuardrailPolicy{RepeatToolThresholds: []int{2}}, nil)
	feed.repeat = detector

	call := toolCall("read", `{"path":"a"}`)
	detector.observe(call, false)
	detector.observe(call, false) // queues a gentle reminder and sets chain count=2

	messages := feed.poll(ctx)
	if len(messages) != 2 {
		t.Fatalf("poll returned %d messages, want reminder + guide", len(messages))
	}
	if user, ok := messages[0].(agentcore.UserMessage); !ok || ContentText(user.Content) != repeatToolGentleReminder {
		t.Fatalf("first message = %#v, want the gentle reminder", messages[0])
	}
	if user, ok := messages[1].(agentcore.UserMessage); !ok || ContentText(user.Content) != "new direction" {
		t.Fatalf("second message = %#v, want the guide input", messages[1])
	}
	// The guide reset the chain: one more identical call is count 1, not 3.
	detector.observe(call, false)
	if texts := drainTexts(detector); len(texts) != 0 {
		t.Fatalf("chain did not reset after the guide: %v", texts)
	}
	// The guide was recorded as consumed by the request snapshot.
	feed.beginRequest()
	if seqs := feed.takeRequestSeqs(); len(seqs) != 1 || seqs[0] != 1 {
		t.Fatalf("request input seqs = %v, want [1]", seqs)
	}
}

// TestReminderIsLostOnlyOnCancel pins that a cancelled context suppresses the
// poll (steering must not extend a stopping run), while queued reminders stay
// deliverable on a live context.
func TestReminderIsLostOnlyOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	mem := kernel.NewMemStore()
	kern := kernel.New(mem, kernel.Options{})
	tenant, session := uuid.New(), uuid.New()
	mem.CreateSession(tenant, session)
	runner := &Runner{Events: kern, Logger: discardLog()}
	feed := newGuideFeed(runner, kernel.Lease{Scope: kernel.Scope{TenantID: tenant, SessionID: session}}, 0)
	detector := newDetectorForTest(t, supervisor.GuardrailPolicy{RepeatToolThresholds: []int{2}}, nil)
	feed.repeat = detector
	call := toolCall("read", `{"path":"a"}`)
	detector.observe(call, false)
	detector.observe(call, false)
	if got := feed.poll(ctx); len(got) != 0 {
		t.Fatalf("cancelled poll returned %d messages, want none", len(got))
	}
	if got := feed.poll(context.Background()); len(got) != 1 {
		t.Fatalf("live poll after cancel returned %d messages, want the queued reminder", len(got))
	}
}
