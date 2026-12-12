package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

// claimForTest claims the harness session and returns the fencing token. It
// fails the test when no lease can be obtained: every consuming commit in these
// tests needs one.
func claimForTest(t *testing.T, h *harness, owner string) OwnerToken {
	t.Helper()
	ctx := context.Background()
	lease, err := h.k.ClaimScope(ctx, h.scope, owner, 40_000_000_000)
	if err == nil {
		return lease.Token
	}
	if !errors.Is(err, ErrNoRunnable) && !errors.Is(err, ErrLeaseHeld) {
		t.Fatalf("claim: %v", err)
	}
	state, stateErr := h.k.LeaseState(ctx, h.scope)
	if stateErr != nil || state.Lease.Token.IsZero() {
		t.Fatalf("claim: %v; no current authority either (%v)", err, stateErr)
	}
	return state.Lease.Token
}

// commitUserForTest commits one user.message with a requestId and returns its
// seq.
func commitUserForTest(t *testing.T, h *harness, requestID, text string) int64 {
	t.Helper()
	payload, err := json.Marshal(map[string]any{"requestId": requestID, "text": text})
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := h.k.Commit(context.Background(), CommitRequest{
		Scope:     h.scope,
		Kind:      KindUserMessage,
		RequestID: requestID,
		Payload:   payload,
	})
	if err != nil {
		t.Fatalf("commit user %q: %v", requestID, err)
	}
	return receipt.Seq
}

// commitInputEditForTest commits one input.edit marker. The system lane is the
// only lane this kind accepts (it is the server's bookkeeping write).
func commitInputEditForTest(t *testing.T, h *harness, key, requestID string, editing bool) Receipt {
	t.Helper()
	payload, err := json.Marshal(map[string]any{"requestId": requestID, "editing": editing})
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := h.k.Commit(context.Background(), CommitRequest{
		Scope:     h.scope,
		Kind:      KindInputEdit,
		RequestID: key,
		Payload:   payload,
		System:    true,
	})
	if err != nil {
		t.Fatalf("commit input.edit %q: %v", requestID, err)
	}
	return receipt
}

// commitAssistantForTest commits an assistant.message consuming the given
// input seqs. An owner token is required; the test claims the session first.
func commitAssistantForTest(t *testing.T, h *harness, generation string, token OwnerToken, inputSeqs []int64) Receipt {
	t.Helper()
	payload, err := json.Marshal(map[string]any{
		"content":    []map[string]string{{"type": "text", "text": "answer"}},
		"stopReason": "end_turn",
		"inputSeqs":  inputSeqs,
	})
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := h.k.Commit(context.Background(), CommitRequest{
		Scope:        h.scope,
		Kind:         KindAssistantMessage,
		Token:        token,
		GenerationID: generation,
		Payload:      payload,
	})
	if err != nil {
		t.Fatalf("commit assistant %q: %v", generation, err)
	}
	return receipt
}

// TestFrozenInputBlocksConsumption proves the agent-execution spec scenario:
// while an earlier pending input is being edited, a later input cannot be
// consumed by a run (409 input_frozen semantics), and cancelling the edit
// unblocks it.
func TestFrozenInputBlocksConsumption(t *testing.T) {
	for _, impl := range implementations(t) {
		t.Run(impl.name, func(t *testing.T) {
			h := impl.build(t)
			ctx := context.Background()

			aSeq := commitUserForTest(t, h, "card-a", "first")
			bSeq := commitUserForTest(t, h, "card-b", "second")

			// Card a enters in-place editing: a and everything after it freeze.
			commitInputEditForTest(t, h, "edit-a", "card-a", true)

			// Claim the session so an assistant.message can be committed.
			token := claimForTest(t, h, "runtime-frozen")

			// The later card is frozen: consuming it is refused.
			payload, _ := json.Marshal(map[string]any{
				"content":    []map[string]string{{"type": "text", "text": "answer"}},
				"stopReason": "end_turn",
				"inputSeqs":  []int64{bSeq},
			})
			_, err := h.k.Commit(ctx, CommitRequest{
				Scope:        h.scope,
				Kind:         KindAssistantMessage,
				Token:        token,
				GenerationID: "gen-frozen",
				Payload:      payload,
			})
			if !errors.Is(err, ErrInputFrozen) {
				t.Fatalf("consuming a frozen input = %v, want ErrInputFrozen", err)
			}

			// Cancel the edit: nothing is frozen any more, so the same commit
			// succeeds.
			commitInputEditForTest(t, h, "edit-a-cancel", "card-a", false)
			receipt, err := h.k.Commit(ctx, CommitRequest{
				Scope:        h.scope,
				Kind:         KindAssistantMessage,
				Token:        token,
				GenerationID: "gen-frozen",
				Payload:      payload,
			})
			if err != nil {
				t.Fatalf("consuming after cancel: %v", err)
			}
			if receipt.Seq <= aSeq {
				t.Fatalf("answer seq %d, want > input seq %d", receipt.Seq, aSeq)
			}

			// The projection now reports b as consumed: the pending set is a
			// fact of the same ledger.
			view, err := h.k.PendingInputs(ctx, h.scope)
			if err != nil {
				t.Fatalf("pending projection: %v", err)
			}
			for _, in := range view.PendingInputs {
				if in.RequestID == "card-b" {
					t.Fatalf("card-b is still pending after its consumption: %+v", in)
				}
			}
		})
	}
}

// TestInputMutationRefusesConsumedInput proves the 409 input_consumed half on
// the kernel side: once a run consumed the input, neither edit nor withdraw
// reaches the ledger.
func TestInputMutationRefusesConsumedInput(t *testing.T) {
	for _, impl := range implementations(t) {
		t.Run(impl.name, func(t *testing.T) {
			h := impl.build(t)
			ctx := context.Background()
			seq := commitUserForTest(t, h, "card-one", "hello")

			token := claimForTest(t, h, "runtime-consumed")
			commitAssistantForTest(t, h, "gen-one", token, []int64{seq})

			payload, _ := json.Marshal(map[string]any{"requestId": "card-one", "editing": true})
			_, err := h.k.Commit(ctx, CommitRequest{
				Scope:     h.scope,
				Kind:      KindInputEdit,
				RequestID: "edit-late",
				Payload:   payload,
				System:    true,
			})
			if !errors.Is(err, ErrInputConsumed) {
				t.Fatalf("edit of a consumed input = %v, want ErrInputConsumed", err)
			}

			payload, _ = json.Marshal(map[string]any{"requestId": "card-one"})
			_, err = h.k.Commit(ctx, CommitRequest{
				Scope:     h.scope,
				Kind:      KindInputWithdraw,
				RequestID: "withdraw-late",
				Payload:   payload,
				System:    true,
			})
			if !errors.Is(err, ErrInputConsumed) {
				t.Fatalf("withdraw of a consumed input = %v, want ErrInputConsumed", err)
			}
		})
	}
}

// TestInputEditValidation pins the payload contract: a mutation without an
// editing marker, an unknown requestId, and a delivery outside the vocabulary
// are all refused before anything is appended.
func TestInputEditValidation(t *testing.T) {
	for _, impl := range implementations(t) {
		t.Run(impl.name, func(t *testing.T) {
			h := impl.build(t)
			ctx := context.Background()
			commitUserForTest(t, h, "card-v", "text")

			cases := []struct {
				name    string
				payload map[string]any
				want    error
			}{
				{"missing editing", map[string]any{"requestId": "card-v"}, ErrInvalidRequest},
				{"missing requestId", map[string]any{"editing": true}, ErrInvalidRequest},
				{"unknown requestId", map[string]any{"requestId": "nope", "editing": true}, ErrInputNotFound},
				{"bad delivery", map[string]any{"requestId": "card-v", "editing": true, "delivery": "later"}, ErrInvalidRequest},
			}
			for i, tc := range cases {
				payload, _ := json.Marshal(tc.payload)
				_, err := h.k.Commit(ctx, CommitRequest{
					Scope:     h.scope,
					Kind:      KindInputEdit,
					RequestID: "edit-bad-" + string(rune('a'+i)),
					Payload:   payload,
					System:    true,
				})
				if !errors.Is(err, tc.want) {
					t.Fatalf("%s: err = %v, want %v", tc.name, err, tc.want)
				}
			}
		})
	}
}
