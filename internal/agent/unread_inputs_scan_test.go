package agent

import (
	"encoding/json"
	"testing"

	"github.com/jixoai/keel/internal/store"
)

func unreadTestEvents(t *testing.T, specs []struct {
	kind string
	// user: requestId; assistant: seqs + stopReason
	requestID  string
	seqs       []int64
	stopReason string
}) []store.Event {
	t.Helper()
	var out []store.Event
	seq := int64(0)
	for _, sp := range specs {
		seq++
		var payload any
		switch sp.kind {
		case store.EventUserMessage:
			payload = map[string]any{"text": "x", "requestId": sp.requestID}
		case store.EventAssistantMessage:
			p := map[string]any{
				"role":       "assistant",
				"content":    []map[string]any{{"type": "text", "text": "answer"}},
				"stopReason": sp.stopReason,
			}
			if len(sp.seqs) > 0 {
				p["inputSeqs"] = sp.seqs
			}
			payload = p
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, store.Event{Seq: seq, Kind: sp.kind, Payload: raw})
	}
	return out
}

// TestUnreadInputsReverseScanMatchesLinearFold pins the early-exit fold against
// the cases the reverse walk must preserve: the newest answer covers the whole
// prefix (one parse), a terminal failure consumes nothing, and an unanswered
// tail is still reported.
func TestUnreadInputsReverseScanMatchesLinearFold(t *testing.T) {
	type spec = struct {
		kind       string
		requestID  string
		seqs       []int64
		stopReason string
	}
	u := func(rid string) spec { return spec{kind: store.EventUserMessage, requestID: rid} }
	a := func(seqs []int64, reason string) spec {
		return spec{kind: store.EventAssistantMessage, seqs: seqs, stopReason: reason}
	}

	cases := []struct {
		name  string
		specs []spec
		want  []int64
		known bool
	}{
		{
			name:  "newest answer consumes the whole prefix",
			specs: []spec{u("a"), a([]int64{1}, "end_turn"), u("b"), a([]int64{1, 3}, "end_turn")},
			want:  nil,
			known: true,
		},
		{
			name:  "unanswered tail after the newest answer",
			specs: []spec{u("a"), a([]int64{1}, "end_turn"), u("b")},
			want:  []int64{3},
			known: true,
		},
		{
			name:  "terminal failure consumes nothing",
			specs: []spec{u("a"), a([]int64{1}, "error")},
			want:  []int64{1},
			known: true,
		},
		{
			name:  "failure after a completed answer leaves only the new input owed",
			specs: []spec{u("a"), a([]int64{1}, "end_turn"), u("b"), a([]int64{1, 3}, "aborted")},
			want:  []int64{3},
			known: true,
		},
		{
			name:  "legacy log without inputSeqs falls back",
			specs: []spec{u("a"), a(nil, "end_turn")},
			want:  nil,
			known: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			evs := unreadTestEvents(t, tc.specs)
			got, known := unreadInputs(evs, 0)
			if known != tc.known {
				t.Fatalf("known = %v, want %v", known, tc.known)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("unread = %v, want %v", got, tc.want)
			}
			for _, seq := range tc.want {
				if !got[seq] {
					t.Fatalf("unread = %v, want %v", got, tc.want)
				}
			}
		})
	}
}
