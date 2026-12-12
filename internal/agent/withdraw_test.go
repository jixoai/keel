package agent

import (
	"encoding/json"
	"testing"

	"github.com/jixoai/keel/internal/store"
)

// TestWithdrawnInputIsNeverConsumed pins the client-shell scenario "withdraw an
// unconsumed input … is never consumed by a later run": the withdraw fact closes
// the input's owed work, so a drain cannot re-open the queue for a card the
// reader deleted. The case is a pure fold, so it needs no store.
func TestWithdrawnInputIsNeverConsumed(t *testing.T) {
	const (
		askedSeq   = int64(1)
		droppedSeq = int64(3)
	)
	events := []store.Event{
		{Seq: askedSeq, Kind: store.EventUserMessage, Payload: json.RawMessage(`{"text":"keep this","requestId":"card-asked"}`)},
		{Seq: 2, Kind: store.EventAssistantMessage, Payload: json.RawMessage(
			`{"stopReason":"end_turn","content":[{"type":"text","text":"answer"}],"inputSeqs":[1]}`)},
		{Seq: droppedSeq, Kind: store.EventUserMessage, Payload: json.RawMessage(`{"text":"drop this","requestId":"card-dropped"}`)},
		{Seq: 4, Kind: store.EventInputWithdraw, Payload: json.RawMessage(`{"requestId":"card-dropped"}`)},
	}
	unread, known := unreadInputs(events, askedSeq)
	if !known {
		t.Fatal("the log carries a consumption fact, so the probe must know")
	}
	if len(unread) != 0 {
		t.Fatalf("unread inputs = %v, want none (the only remaining input was withdrawn)", unread)
	}
	if owedTurn(events, askedSeq) {
		t.Fatal("a withdrawn input still made the run owe a turn")
	}

	// Control: without the withdraw fact the same log owes the dropped input,
	// so the case proves the withdraw is what closes it.
	withoutWithdraw := events[:3]
	if unread, known := unreadInputs(withoutWithdraw, askedSeq); !known || !unread[droppedSeq] {
		t.Fatalf("control: unread = %v (known=%v), want seq %d", unread, known, droppedSeq)
	} else if !owedTurn(withoutWithdraw, askedSeq) {
		t.Fatal("control: an unconsumed, unwithdrawn input must owe a turn")
	}
}
