// Package pendinginputs is the ledger-only projection of a session's user
// inputs: which submitted messages are still unconsumed, which one is being
// edited, and which ones are frozen behind an edit.
//
// It is the server-truth half of change keel-message-cards (unconsumed input is
// first-class durable state). The input is the committed event ledger and
// nothing else: there is no new table, and the projection is a pure function of
// (seq, kind, payload), so a replay or a process restart reproduces exactly the
// same pending set.
//
// Freezing is derived in seq order: the first input marked editing freezes
// itself and every later unconsumed input. That is the server's answer to
// "which cards may be sent now"; clients read it and never invent it.
//
// The package is deliberately dependency-free (standard library only) so both
// internal/store (below the kernel) and internal/kernel can fold the same facts
// without a layering edge.
package pendinginputs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Event kinds this projection reads. The strings are the durable contract
// shared with internal/store and internal/kernel (each package pins them in its
// own kind registry); they are repeated here to keep the package free of an
// import cycle.
const (
	KindUserMessage   = "user.message"
	KindAssistantMsg  = "assistant.message"
	KindInputEdit     = "input.edit"
	KindInputWithdraw = "input.withdraw"
)

// Delivery values of a user.message payload (mirrors kernel.Delivery*).
const (
	DeliveryQueue = "queue"
	DeliveryGuide = "guide"
)

// Fact is one committed ledger row as the projection reads it. It is the
// narrowest shape the projection needs, so both the store (its own Event type)
// and the kernel (its own Event type) can feed it without sharing a vocabulary.
type Fact struct {
	Seq     int64
	Kind    string
	Payload json.RawMessage
}

// Input is one submitted user input with the ledger facts that decide its
// state. Consumed and Withdrawn are carried so a caller can tell "never
// existed" from "already used" (the wire answers input_not_found vs
// input_consumed).
type Input struct {
	RequestID string
	// Seq is the user.message's sequence; EditSeq is the sequence of the newest
	// input.edit fact that touched it (0 when never edited).
	Seq      int64
	EditSeq  int64
	Text     string
	Delivery string
	// Attachments is the raw JSON array the commit accepted; nil when the input
	// has none. It travels verbatim so an edit that omits attachments preserves
	// exactly the stored ones.
	Attachments json.RawMessage
	// Immediate is the explicit "send now" reservation the payload carried.
	Immediate bool
	// Editing is the marker the newest input.edit fact set.
	Editing bool
	// CreatedAt is the input's timestamp (epoch ms) when the payload carried one.
	CreatedAt int64
	// Consumed is true once a committed assistant.message lists this seq in
	// inputSeqs without ending in error/aborted.
	Consumed bool
	// Withdrawn is true once an input.withdraw fact names this requestId.
	Withdrawn bool
}

// Pending reports whether the input is still part of the card stack: not
// consumed by a run and not withdrawn.
func (in Input) Pending() bool { return !in.Consumed && !in.Withdrawn }

// Project folds ledger facts into per-request input state. The result is
// ordered by the user.message seq (submission order), never by edit time.
// Unknown or undecodable rows are skipped, exactly like the transcript decoder:
// a foreign payload must not fail a read projection.
func Project(facts []Fact) []Input {
	byRequest := map[string]*Input{}
	// bySeq resolves a consumed input seq in O(1). Without it every assistant
	// message's inputSeqs rescanned the whole order slice, which made the fold
	// cubic in session length: a growing session (every answer consumes the
	// whole transcript prefix) spent seconds under the session row lock and
	// starved lease renewal and input commits (jixoai/keel#538).
	bySeq := map[int64]*Input{}
	var order []string
	for _, fact := range facts {
		switch fact.Kind {
		case KindUserMessage:
			var p struct {
				Text        string          `json:"text"`
				RequestID   string          `json:"requestId"`
				Delivery    string          `json:"delivery"`
				Attachments json.RawMessage `json:"attachments"`
				Immediate   bool            `json:"immediate"`
				Timestamp   int64           `json:"timestamp"`
				CreatedAt   int64           `json:"createdAt"`
			}
			if err := json.Unmarshal(fact.Payload, &p); err != nil {
				continue
			}
			requestID := strings.TrimSpace(p.RequestID)
			if requestID == "" {
				// The chat surface's synthetic identity for an input committed
				// without one: it keeps the card addressable and deterministic
				// across a replay.
				requestID = fmt.Sprintf("req_%d", fact.Seq)
			}
			if _, ok := byRequest[requestID]; ok {
				// One requestId is one card (the kernel dedupes by requestId).
				// A legacy log that repeated it keeps the first submission.
				continue
			}
			in := &Input{
				RequestID:   requestID,
				Seq:         fact.Seq,
				Text:        p.Text,
				Delivery:    normaliseDelivery(p.Delivery),
				Attachments: attachmentsOrNil(p.Attachments),
				Immediate:   p.Immediate,
				CreatedAt:   firstPositive(p.Timestamp, p.CreatedAt),
			}
			byRequest[requestID] = in
			bySeq[fact.Seq] = in
			order = append(order, requestID)
		case KindAssistantMsg:
			var p struct {
				InputSeqs  []int64 `json:"inputSeqs"`
				StopReason string  `json:"stopReason"`
			}
			if err := json.Unmarshal(fact.Payload, &p); err != nil {
				continue
			}
			// A terminal failure is a record of an attempt, not an answer: its
			// inputs stay owed (the runner's own owed-turn rule).
			if p.StopReason == "error" || p.StopReason == "aborted" {
				continue
			}
			for _, seq := range p.InputSeqs {
				if in, ok := bySeq[seq]; ok {
					in.Consumed = true
				}
			}
		case KindInputEdit:
			var p struct {
				RequestID   string          `json:"requestId"`
				Text        *string         `json:"text"`
				Delivery    *string         `json:"delivery"`
				Attachments json.RawMessage `json:"attachments"`
				Editing     *bool           `json:"editing"`
			}
			if err := json.Unmarshal(fact.Payload, &p); err != nil {
				continue
			}
			in, ok := byRequest[p.RequestID]
			if !ok {
				continue
			}
			if p.Text != nil {
				in.Text = *p.Text
			}
			if p.Delivery != nil {
				in.Delivery = normaliseDelivery(*p.Delivery)
			}
			if attachmentsPresent(p.Attachments) {
				in.Attachments = attachmentsOrNil(p.Attachments)
			}
			if p.Editing != nil {
				in.Editing = *p.Editing
			}
			in.EditSeq = fact.Seq
		case KindInputWithdraw:
			var p struct {
				RequestID string `json:"requestId"`
			}
			if err := json.Unmarshal(fact.Payload, &p); err != nil {
				continue
			}
			if in, ok := byRequest[p.RequestID]; ok {
				in.Withdrawn = true
			}
		}
	}
	out := make([]Input, 0, len(order))
	for _, requestID := range order {
		out = append(out, *byRequest[requestID])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out
}

// Pending returns the inputs that are still cards (not consumed, not
// withdrawn), in submission order.
func Pending(inputs []Input) []Input {
	out := make([]Input, 0, len(inputs))
	for _, in := range inputs {
		if in.Pending() {
			out = append(out, in)
		}
	}
	return out
}

// Frozen derives the frozen set in seq order: the first editing input freezes
// itself and every later pending input. Returned requestIds follow submission
// order, so a client renders a stable stack.
//
// The rule is "first editing wins": two cards editing at once is representable
// in the ledger, but only the earliest one governs which sends the server
// refuses, and that must be one deterministic answer for every client.
func Frozen(pending []Input) []string {
	frozen := make([]string, 0, len(pending))
	locked := false
	for _, in := range pending {
		if in.Editing {
			locked = true
		}
		if locked {
			frozen = append(frozen, in.RequestID)
		}
	}
	return frozen
}

// FrozenSet maps the frozen derivation onto a lookup set.
func FrozenSet(pending []Input) map[string]bool {
	frozen := Frozen(pending)
	set := make(map[string]bool, len(frozen))
	for _, requestID := range frozen {
		set[requestID] = true
	}
	return set
}

// ByRequest indexes the projected inputs by requestId.
func ByRequest(inputs []Input) map[string]Input {
	out := make(map[string]Input, len(inputs))
	for _, in := range inputs {
		out[in.RequestID] = in
	}
	return out
}

func normaliseDelivery(raw string) string {
	if raw == DeliveryGuide {
		return DeliveryGuide
	}
	return DeliveryQueue
}

func attachmentsOrNil(raw json.RawMessage) json.RawMessage {
	if !attachmentsPresent(raw) {
		return nil
	}
	return json.RawMessage(bytes.TrimSpace(raw))
}

// attachmentsPresent reports whether a raw JSON fragment carries an array. An
// absent field and an explicit null both mean "the input has no attachments";
// they differ from "the edit did not touch attachments" only in that a null
// clears them.
func attachmentsPresent(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null"))
}

func firstPositive(values ...int64) int64 {
	for _, v := range values {
		if v > 0 {
			return v
		}
	}
	return 0
}
