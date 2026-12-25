package pendinginputs

import (
	"encoding/json"
	"fmt"
	"testing"
)

// projectionFacts builds a session log that grows the way the G5 soak does:
// every assistant answer consumes the full transcript prefix so far.
func projectionFacts(n int) []Fact {
	facts := make([]Fact, 0, 2*n)
	for i := 1; i <= n; i++ {
		user, _ := json.Marshal(map[string]any{
			"text":      fmt.Sprintf("chaos %d please reply", i),
			"requestId": fmt.Sprintf("req-%d", i),
		})
		facts = append(facts, Fact{Seq: int64(2*i - 1), Kind: KindUserMessage, Payload: user})
		seqs := make([]int64, 0, i)
		for j := 1; j <= i; j++ {
			seqs = append(seqs, int64(2*j-1))
		}
		assistant, _ := json.Marshal(map[string]any{
			"content":    []map[string]any{{"type": "text", "text": "answer"}},
			"stopReason": "end_turn",
			"inputSeqs":  seqs,
		})
		facts = append(facts, Fact{Seq: int64(2 * i), Kind: KindAssistantMsg, Payload: assistant})
	}
	return facts
}

// TestProjectConsumesEveryInputExactly proves a growing transcript's prefix
// consumption marks every earlier input consumed, including the repeated
// consumption of seq 1 by every answer after the first.
func TestProjectConsumesEveryInputExactly(t *testing.T) {
	facts := projectionFacts(50)
	out := Project(facts)
	if len(out) != 50 {
		t.Fatalf("projected %d inputs, want 50", len(out))
	}
	for _, in := range out {
		if !in.Consumed {
			t.Fatalf("input %s (seq %d) not consumed by its answer", in.RequestID, in.Seq)
		}
	}
	if got := Pending(out); len(got) != 0 {
		t.Fatalf("pending inputs = %d, want 0", len(got))
	}
}

// TestProjectTerminalFailureDoesNotConsume proves the error/aborted branch is
// unchanged: a failed answer leaves its inputs pending.
func TestProjectTerminalFailureDoesNotConsume(t *testing.T) {
	user, _ := json.Marshal(map[string]any{"text": "asked", "requestId": "req-1"})
	failed, _ := json.Marshal(map[string]any{
		"content":    []map[string]any{{"type": "text", "text": "partial"}},
		"stopReason": "error",
		"inputSeqs":  []int64{1},
	})
	out := Project([]Fact{
		{Seq: 1, Kind: KindUserMessage, Payload: user},
		{Seq: 2, Kind: KindAssistantMsg, Payload: failed},
	})
	if len(out) != 1 || out[0].Consumed {
		t.Fatalf("failed answer consumed its input: %+v", out)
	}
	if got := Pending(out); len(got) != 1 || got[0].RequestID != "req-1" {
		t.Fatalf("pending = %+v, want req-1", got)
	}
}
