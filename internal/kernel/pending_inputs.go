package kernel

// Pending-input facts and the consumption-freeze guard (change
// keel-message-cards, task 1.4).
//
// The ledger is the only truth: input.edit marks a submitted input as being
// edited (and carries the saved text/attachments/delivery), input.withdraw
// removes it from every client's stack. Freezing is derived in seq order from
// those markers: the first editing pending input freezes itself and every later
// pending input. A run may not consume a frozen input — the commit that records
// consumption (assistant.message.payload.inputSeqs) is refused with
// input_frozen, inside the same session transaction that appends it.
//
// The projection itself lives in internal/pendinginputs so internal/store can
// fold the same facts without an import edge; this file only adapts the kernel
// vocabulary (Event) to it and applies the refusal.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jixoai/keel/internal/pendinginputs"
)

// PendingInputFact is one ledger row the pending-input projection reads. It is
// the SessionTxn seam's shape so a backend answers it without exposing its own
// Event type.
type PendingInputFact = pendinginputs.Fact

// pendingInputs loads the session's input facts through the session
// transaction, so the freeze decision is consistent with the append it
// authorizes.
func pendingInputs(ctx context.Context, txn SessionTxn) ([]pendinginputs.Input, error) {
	facts, err := txn.InputFacts(ctx)
	if err != nil {
		return nil, err
	}
	return pendinginputs.Project(facts), nil
}

// PendingInputs is the read projection of a session's unconsumed inputs, with
// the server-derived frozen set. A caller that only reads (the product edge) may
// use the store's own projection; this method exists so a kernel consumer (a
// service holding only the Reader seam) can answer the same question.
func (k *Kernel) PendingInputs(ctx context.Context, scope Scope) (PendingInputsView, error) {
	if scope.IsZero() {
		return PendingInputsView{}, k.reject(ReasonInvalidRequest, OpRead, scope, "", OwnerToken{}, "tenant and session are required", ErrInvalidRequest)
	}
	var facts []pendinginputs.Fact
	var after int64
	for {
		events, err := k.log.LoadEvents(ctx, scope.TenantID, scope.SessionID, after, scanChunk)
		if err != nil {
			return PendingInputsView{}, k.classifyStoreError(OpRead, CommitRequest{Scope: scope}, err)
		}
		for _, ev := range events {
			if inputFactKind(ev.Kind) {
				facts = append(facts, pendinginputs.Fact{Seq: ev.Seq, Kind: string(ev.Kind), Payload: ev.Payload})
			}
		}
		if len(events) == 0 {
			break
		}
		after = events[len(events)-1].Seq
		if len(events) < scanChunk {
			break
		}
	}
	return viewFromInputs(pendinginputs.Project(facts)), nil
}

// PendingInputsView is the wire-facing projection: the unconsumed inputs in
// submission order plus the frozen set (same order).
type PendingInputsView struct {
	PendingInputs []pendinginputs.Input
	Frozen        []string
}

func viewFromInputs(inputs []pendinginputs.Input) PendingInputsView {
	pending := pendinginputs.Pending(inputs)
	frozen := pendinginputs.Frozen(pending)
	if frozen == nil {
		frozen = []string{}
	}
	if pending == nil {
		pending = []pendinginputs.Input{}
	}
	return PendingInputsView{PendingInputs: pending, Frozen: frozen}
}

func inputFactKind(kind EventKind) bool {
	switch kind {
	case KindUserMessage, KindAssistantMessage, KindInputEdit, KindInputWithdraw:
		return true
	}
	return false
}

// inputSeqsOf extracts the consumption fact from an assistant payload. A
// payload without the array consumes nothing (a legacy message, or a provider
// failure that recorded no presentation).
func inputSeqsOf(payload json.RawMessage) []int64 {
	var p struct {
		InputSeqs []int64 `json:"inputSeqs"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil
	}
	return p.InputSeqs
}

// refuseFrozenConsumption rejects an assistant message that would consume a
// frozen pending input. The frozen set is derived in seq order by
// internal/pendinginputs; an input listed in inputSeqs is frozen when it is
// still pending (it is: this commit is the consumption) and an earlier or the
// same pending input carries an editing marker that has not been cancelled.
func refuseFrozenConsumption(ctx context.Context, txn SessionTxn, payload json.RawMessage) error {
	seqs := inputSeqsOf(payload)
	if len(seqs) == 0 {
		return nil
	}
	// Freezing is derived from input.edit markers alone: a session with none
	// has no frozen pending input, so the full pending-input fold (every input
	// and every growing inputSeqs payload, under the session lock) is skipped
	// (jixoai/keel#538).
	edited, err := txn.HasInputEdit(ctx)
	if err != nil {
		return err
	}
	if !edited {
		return nil
	}
	inputs, err := pendingInputs(ctx, txn)
	if err != nil {
		return err
	}
	pending := pendinginputs.Pending(inputs)
	if len(pending) == 0 {
		return nil
	}
	frozen := pendinginputs.FrozenSet(pending)
	consumed := make(map[int64]string, len(pending))
	for _, in := range pending {
		consumed[in.Seq] = in.RequestID
	}
	for _, seq := range seqs {
		requestID, ok := consumed[seq]
		if !ok {
			// Known or historical input (below the read watermark): it is not a
			// pending card, so freezing cannot apply to it.
			continue
		}
		if frozen[requestID] {
			return fmt.Errorf("%w: requestId %q (seq %d) is frozen by an in-progress edit", ErrInputFrozen, requestID, seq)
		}
	}
	return nil
}

// validateInputEditPayload pins the input.edit shape: the requestId names the
// card, editing decides the marker, and every other field is optional but typed
// when present (a text that is not a string would poison the projection).
func validateInputEditPayload(raw json.RawMessage) error {
	if len(raw) == 0 {
		return errors.New("input.edit payload is empty")
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(raw, &payload); err != nil || payload == nil {
		return errors.New("input.edit payload must be a JSON object")
	}
	if v, ok := payload["requestId"]; !ok || !isJSONString(v) {
		return errors.New(`input.edit payload requires a string "requestId"`)
	}
	if v, ok := payload["editing"]; !ok || !isJSONBool(v) {
		return errors.New(`input.edit payload requires a boolean "editing"`)
	}
	if v, ok := payload["text"]; ok && !isJSONString(v) {
		return errors.New(`input.edit payload "text" must be a string`)
	}
	if v, ok := payload["delivery"]; ok {
		var delivery string
		if !isJSONString(v) || json.Unmarshal(v, &delivery) != nil {
			return errors.New(`input.edit payload "delivery" must be a string`)
		}
		if delivery != DeliveryQueue && delivery != DeliveryGuide {
			return fmt.Errorf(`input.edit payload "delivery" must be "queue" or "guide", got %q`, delivery)
		}
	}
	if v, ok := payload["attachments"]; ok {
		var list []json.RawMessage
		if err := json.Unmarshal(v, &list); err != nil {
			return errors.New(`input.edit payload "attachments" must be an array`)
		}
	}
	return nil
}

// validateInputWithdrawPayload pins the input.withdraw shape: it names exactly
// one card.
func validateInputWithdrawPayload(raw json.RawMessage) error {
	if len(raw) == 0 {
		return errors.New("input.withdraw payload is empty")
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(raw, &payload); err != nil || payload == nil {
		return errors.New("input.withdraw payload must be a JSON object")
	}
	if v, ok := payload["requestId"]; !ok || !isJSONString(v) {
		return errors.New(`input.withdraw payload requires a string "requestId"`)
	}
	return nil
}

// refuseInputMutation validates that an input.edit/input.withdraw names a
// pending (unconsumed, unwithdrawn) input. A mutation of a consumed input is
// the spec's 409 input_consumed: the ledger must stay untouched. The check
// runs inside the session transaction, so a run cannot consume the input
// between the decision and the append.
func refuseInputMutation(ctx context.Context, txn SessionTxn, kind EventKind, payload json.RawMessage) error {
	var meta struct {
		RequestID string `json:"requestId"`
	}
	if err := json.Unmarshal(payload, &meta); err != nil {
		return errors.New("pending-input payload must carry a requestId")
	}
	if meta.RequestID == "" {
		return errors.New("pending-input payload requestId is empty")
	}
	inputs, err := pendingInputs(ctx, txn)
	if err != nil {
		return err
	}
	for _, in := range inputs {
		if in.RequestID != meta.RequestID {
			continue
		}
		if in.Consumed {
			return fmt.Errorf("%w: requestId %q", ErrInputConsumed, meta.RequestID)
		}
		if in.Withdrawn {
			// Withdrawing a withdrawn card is idempotent success; editing it is
			// not addressable state.
			if kind == KindInputEdit {
				return fmt.Errorf("%w: requestId %q", ErrInputWithdrawn, meta.RequestID)
			}
			return nil
		}
		return nil
	}
	return fmt.Errorf("%w: requestId %q", ErrInputNotFound, meta.RequestID)
}
