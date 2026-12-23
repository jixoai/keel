package kernel

import (
	"encoding/json"
	"testing"
)

// TestIdempotentReplayIgnoresCommitTimestamp pins issue #601's replay rule:
// every commit stamps its own top-level timestamp, so a retried commit arrives
// with a newer clock and must still dedupe against the first fact; a real
// content difference still conflicts. Both kernel implementations are checked.
func TestIdempotentReplayIgnoresCommitTimestamp(t *testing.T) {
	for _, im := range implementations(t) {
		im := im
		t.Run(im.name, func(t *testing.T) {
			h := im.build(t)
			first := h.mustCommit(CommitRequest{Kind: KindUserMessage, RequestID: "req-ts",
				Payload: json.RawMessage(`{"text":"hi","requestId":"req-ts","timestamp":1000}`)})
			// Same content, later commit clock: still the same request.
			same := h.mustCommit(CommitRequest{Kind: KindUserMessage, RequestID: "req-ts",
				Payload: json.RawMessage(`{"text":"hi","requestId":"req-ts","timestamp":2000}`)})
			if !same.Deduped || same.Seq != first.Seq {
				t.Fatalf("timestamp-only replay = %+v, want deduped at seq %d", same, first.Seq)
			}
			if n := h.eventCount(h.scope); n != 1 {
				t.Fatalf("event count = %d, want 1 (timestamp replay appended a second fact)", n)
			}
			// A real content difference under the same key still conflicts,
			// whatever the timestamp.
			err := h.commitErr(CommitRequest{Kind: KindUserMessage, RequestID: "req-ts",
				Payload: json.RawMessage(`{"text":"different","requestId":"req-ts","timestamp":3000}`)})
			if !iso(err, ErrKeyConflict) {
				t.Fatalf("content conflict = %v, want key-conflict", err)
			}
			// A nested timestamp is content, not commit metadata: an object
			// field inside a payload must still participate in the comparison.
			n1 := h.mustCommit(CommitRequest{Kind: KindUserMessage, RequestID: "req-nested",
				Payload: json.RawMessage(`{"text":"x","requestId":"req-nested","extra":{"timestamp":1}}`)})
			err = h.commitErr(CommitRequest{Kind: KindUserMessage, RequestID: "req-nested",
				Payload: json.RawMessage(`{"text":"x","requestId":"req-nested","extra":{"timestamp":2}}`)})
			if !iso(err, ErrKeyConflict) {
				t.Fatalf("nested timestamp change = %v, want key-conflict (only top-level is metadata)", err)
			}
			if n1.Seq == 0 || h.eventCount(h.scope) != 2 {
				t.Fatalf("nested-payload event count = %d, want 2", h.eventCount(h.scope))
			}
		})
	}
}
