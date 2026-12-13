package store

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/google/uuid"
)

// pendingInputsTestStore opens the backend under test: the PostgreSQL DSN when
// KEEL_TEST_DSN is set (the same gate the other store tests use), otherwise a
// fresh SQLite tenant file. Both backends run the same assertions, which is
// what proves the projection is backend-independent.
func pendingInputsTestStore(t *testing.T) (context.Context, *Store, uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	cfg := Config{}
	if dsn := os.Getenv("KEEL_TEST_DSN"); dsn != "" {
		cfg.DSN = dsn
	} else {
		cfg.Backend = BackendSQLite
		cfg.DSN = "sqlite:" + filepath.Join(t.TempDir(), "control.db")
	}
	st, err := Open(ctx, cfg)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant, session := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "pending-inputs"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	return ctx, st, tenant, session
}

func appendPendingInput(t *testing.T, ctx context.Context, st *Store, tenant, session uuid.UUID, payload map[string]any) {
	t.Helper()
	if _, err := st.AppendEvent(ctx, tenant, session, EventUserMessage, payload); err != nil {
		t.Fatalf("append user message: %v", err)
	}
}

func appendConsumption(t *testing.T, ctx context.Context, st *Store, tenant, session uuid.UUID, seqs []int64) {
	t.Helper()
	if _, err := st.AppendEvent(ctx, tenant, session, EventAssistantMessage, map[string]any{
		"content":    []map[string]string{{"type": "text", "text": "ok"}},
		"stopReason": "end_turn",
		"inputSeqs":  seqs,
	}); err != nil {
		t.Fatalf("append assistant message: %v", err)
	}
}

func pendingRequestIDs(view PendingInputsView) []string {
	out := make([]string, 0, len(view.PendingInputs))
	for _, in := range view.PendingInputs {
		out = append(out, in.RequestID)
	}
	return out
}

// TestPendingInputsProjectionFollowsConsumptionAndWithdraw pins the projection:
// an input is pending until an assistant message consumes it (inputSeqs) or a
// withdraw fact names it, and the ordering is the submission order by seq.
func TestPendingInputsProjectionFollowsConsumptionAndWithdraw(t *testing.T) {
	ctx, st, tenant, session := pendingInputsTestStore(t)
	appendPendingInput(t, ctx, st, tenant, session, map[string]any{"requestId": "a", "text": "one"})
	appendPendingInput(t, ctx, st, tenant, session, map[string]any{"requestId": "b", "text": "two"})
	appendPendingInput(t, ctx, st, tenant, session, map[string]any{"requestId": "c", "text": "three"})

	view, err := st.PendingInputs(ctx, tenant, session)
	if err != nil {
		t.Fatal(err)
	}
	if got := pendingRequestIDs(view); len(got) != 3 || got[0] != "a" || got[1] != "b" || got[2] != "c" {
		t.Fatalf("pending ids = %v, want [a b c]", got)
	}
	if len(view.FrozenRequestIDs) != 0 {
		t.Fatalf("nothing is editing, frozen = %v", view.FrozenRequestIDs)
	}

	// Consuming "a" (via inputSeqs) removes it and only it.
	var aSeq int64
	for _, ev := range mustLoadEvents(t, ctx, st, tenant, session) {
		if ev.Kind == EventUserMessage {
			var p struct {
				RequestID string `json:"requestId"`
			}
			_ = json.Unmarshal(ev.Payload, &p)
			if p.RequestID == "a" {
				aSeq = ev.Seq
			}
		}
	}
	if aSeq == 0 {
		t.Fatal("no seq for request a")
	}
	appendConsumption(t, ctx, st, tenant, session, []int64{aSeq})
	view, err = st.PendingInputs(ctx, tenant, session)
	if err != nil {
		t.Fatal(err)
	}
	if got := pendingRequestIDs(view); len(got) != 2 || got[0] != "b" || got[1] != "c" {
		t.Fatalf("after consumption pending ids = %v, want [b c]", got)
	}

	// Withdrawing "b" removes it from every reader; the fact is durable.
	if _, err := st.WithdrawPendingInput(ctx, tenant, session, "b"); err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	view, err = st.PendingInputs(ctx, tenant, session)
	if err != nil {
		t.Fatal(err)
	}
	if got := pendingRequestIDs(view); len(got) != 1 || got[0] != "c" {
		t.Fatalf("after withdraw pending ids = %v, want [c]", got)
	}
	// Withdraw is idempotent: a second call appends nothing and still succeeds.
	if _, err := st.WithdrawPendingInput(ctx, tenant, session, "b"); err != nil {
		t.Fatalf("second withdraw: %v", err)
	}
	events := mustLoadEvents(t, ctx, st, tenant, session)
	withdrawals := 0
	for _, ev := range events {
		if ev.Kind == EventInputWithdraw {
			withdrawals++
		}
	}
	if withdrawals != 1 {
		t.Fatalf("withdraw events = %d, want 1 (the replay must not append)", withdrawals)
	}
}

func mustLoadEvents(t *testing.T, ctx context.Context, st *Store, tenant, session uuid.UUID) []Event {
	t.Helper()
	events, err := st.LoadEvents(ctx, tenant, session, 0, 1000)
	if err != nil {
		t.Fatalf("load events: %v", err)
	}
	return events
}

// TestEditPendingInputIsIdempotentAndPreservesOmittedFields covers the two
// contract facts of PATCH: repeating it stores the input identically (no second
// event), and an patch that omits attachments/delivery leaves them untouched.
func TestEditPendingInputIsIdempotentAndPreservesOmittedFields(t *testing.T) {
	ctx, st, tenant, session := pendingInputsTestStore(t)
	appendPendingInput(t, ctx, st, tenant, session, map[string]any{
		"requestId":   "r1",
		"text":        "原始",
		"delivery":    "guide",
		"attachments": []map[string]any{{"fileId": "f-1", "name": "a.png"}},
	})
	text := "改后"
	first, err := st.EditPendingInput(ctx, tenant, session, "r1", PendingInputPatch{Text: &text})
	if err != nil {
		t.Fatalf("edit: %v", err)
	}
	if first.Text != text {
		t.Fatalf("edited text = %q, want %q", first.Text, text)
	}
	if first.Delivery != "guide" {
		t.Fatalf("delivery was dropped by a text-only patch: %q", first.Delivery)
	}
	if len(first.Attachments) == 0 {
		t.Fatal("attachments were dropped by a text-only patch")
	}

	// The same patch again: no new event, same answer.
	second, err := st.EditPendingInput(ctx, tenant, session, "r1", PendingInputPatch{Text: &text})
	if err != nil {
		t.Fatalf("second edit: %v", err)
	}
	if !pendingInputEqual(second, first) {
		t.Fatalf("second edit changed the input: %+v != %+v", second, first)
	}
	edits := 0
	for _, ev := range mustLoadEvents(t, ctx, st, tenant, session) {
		if ev.Kind == EventInputEdit {
			edits++
		}
	}
	if edits != 1 {
		t.Fatalf("input.edit events = %d, want 1 (idempotent PATCH must not append)", edits)
	}

	// Clearing attachments explicitly is a real change; an omitted delivery
	// still keeps the stored one.
	if _, err := st.EditPendingInput(ctx, tenant, session, "r1", PendingInputPatch{
		Attachments: json.RawMessage(`[]`),
	}); err != nil {
		t.Fatalf("clear attachments: %v", err)
	}
	view, err := st.PendingInputs(ctx, tenant, session)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.PendingInputs) != 1 {
		t.Fatalf("pending = %d", len(view.PendingInputs))
	}
	in := view.PendingInputs[0]
	if in.Text != text || in.Delivery != "guide" || len(in.Attachments) == 0 {
		t.Fatalf("explicit [] did not clear attachments in place: %+v", in)
	}
	if string(in.Attachments) != "[]" {
		t.Fatalf("attachments = %s, want []", in.Attachments)
	}
}

// TestEditAndWithdrawRefuseConsumedInputs pins 409 input_consumed: once a run
// consumed the input, neither mutation may touch the ledger.
func TestEditAndWithdrawRefuseConsumedInputs(t *testing.T) {
	ctx, st, tenant, session := pendingInputsTestStore(t)
	appendPendingInput(t, ctx, st, tenant, session, map[string]any{"requestId": "done", "text": "asked"})
	var seq int64
	for _, ev := range mustLoadEvents(t, ctx, st, tenant, session) {
		if ev.Kind == EventUserMessage {
			seq = ev.Seq
		}
	}
	appendConsumption(t, ctx, st, tenant, session, []int64{seq})

	text := "too late"
	if _, err := st.EditPendingInput(ctx, tenant, session, "done", PendingInputPatch{Text: &text}); !errors.Is(err, ErrInputConsumed) {
		t.Fatalf("edit of a consumed input = %v, want ErrInputConsumed", err)
	}
	if _, err := st.WithdrawPendingInput(ctx, tenant, session, "done"); !errors.Is(err, ErrInputConsumed) {
		t.Fatalf("withdraw of a consumed input = %v, want ErrInputConsumed", err)
	}
	// The ledger is unchanged: exactly the input plus its answer.
	if n := len(mustLoadEvents(t, ctx, st, tenant, session)); n != 2 {
		t.Fatalf("events = %d, want 2 (a refused mutation wrote nothing)", n)
	}
	// An unknown requestId is the other stable code.
	if _, err := st.EditPendingInput(ctx, tenant, session, "nope", PendingInputPatch{Text: &text}); !errors.Is(err, ErrInputNotFound) {
		t.Fatalf("unknown requestId edit = %v, want ErrInputNotFound", err)
	}
}

// TestPendingInputsFreezeDerivationOrder pins the seq-order freeze rule: the
// first editing input freezes itself and every later pending input, and only:
// an earlier pending input stays sendable.
func TestPendingInputsFreezeDerivationOrder(t *testing.T) {
	ctx, st, tenant, session := pendingInputsTestStore(t)
	for _, id := range []string{"a", "b", "c"} {
		appendPendingInput(t, ctx, st, tenant, session, map[string]any{"requestId": id, "text": id})
	}
	editing := true
	if _, err := st.EditPendingInput(ctx, tenant, session, "b", PendingInputPatch{Editing: &editing}); err != nil {
		t.Fatalf("mark editing: %v", err)
	}
	view, err := st.PendingInputs(ctx, tenant, session)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.FrozenRequestIDs) != 2 || view.FrozenRequestIDs[0] != "b" || view.FrozenRequestIDs[1] != "c" {
		t.Fatalf("frozen = %v, want [b c]", view.FrozenRequestIDs)
	}
	if view.PendingInputs[0].Frozen {
		t.Fatal("the input before the editing card was frozen")
	}
	if !view.PendingInputs[1].Frozen || !view.PendingInputs[2].Frozen {
		t.Fatalf("editing card and its successor must be frozen: %+v", view.PendingInputs)
	}

	// Cancelling the edit (editing=false) unfreezes everything, texts intact.
	editing = false
	if _, err := st.EditPendingInput(ctx, tenant, session, "b", PendingInputPatch{Editing: &editing}); err != nil {
		t.Fatalf("cancel editing: %v", err)
	}
	view, err = st.PendingInputs(ctx, tenant, session)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.FrozenRequestIDs) != 0 {
		t.Fatalf("frozen after cancel = %v, want none", view.FrozenRequestIDs)
	}
	for i, want := range []string{"a", "b", "c"} {
		if view.PendingInputs[i].Text != want {
			t.Fatalf("card %d text = %q, want %q (cancel must not lose text)", i, view.PendingInputs[i].Text, want)
		}
	}
}

// TestPendingInputsSurviveReopen pins replay: the projection is a pure function
// of the ledger, so closing and reopening the store (a restart) reproduces the
// same pending set and the same frozen derivation.
func TestPendingInputsSurviveReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "control.db")
	st, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + path})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	tenant, session := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "reopen"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b"} {
		appendPendingInput(t, ctx, st, tenant, session, map[string]any{
			"requestId": id, "text": id, "delivery": "queue",
			"attachments": []map[string]any{{"fileId": "f-" + id}},
		})
	}
	text := "a edited"
	if _, err := st.EditPendingInput(ctx, tenant, session, "a", PendingInputPatch{Text: &text}); err != nil {
		t.Fatal(err)
	}
	editing := true
	if _, err := st.EditPendingInput(ctx, tenant, session, "a", PendingInputPatch{Editing: &editing}); err != nil {
		t.Fatal(err)
	}
	before, err := st.PendingInputs(ctx, tenant, session)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()

	reopened, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + path})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(reopened.Close)
	after, err := reopened.PendingInputs(ctx, tenant, session)
	if err != nil {
		t.Fatal(err)
	}
	if len(after.PendingInputs) != len(before.PendingInputs) {
		t.Fatalf("pending set size %d != %d across a restart", len(after.PendingInputs), len(before.PendingInputs))
	}
	for i := range after.PendingInputs {
		if !pendingInputEqual(after.PendingInputs[i], before.PendingInputs[i]) {
			t.Fatalf("row %d changed across a restart:\n before %+v\n after  %+v", i, before.PendingInputs[i], after.PendingInputs[i])
		}
	}
	if len(after.FrozenRequestIDs) != len(before.FrozenRequestIDs) {
		t.Fatalf("frozen set changed across a restart: %v vs %v", after.FrozenRequestIDs, before.FrozenRequestIDs)
	}
}

// pendingInputEqual compares two rows including their raw attachment fragment.
func pendingInputEqual(a, b PendingInput) bool {
	if a.Seq != b.Seq || a.RequestID != b.RequestID || a.Text != b.Text ||
		a.Delivery != b.Delivery || a.Immediate != b.Immediate || a.Editing != b.Editing ||
		a.Frozen != b.Frozen || a.CreatedAt != b.CreatedAt {
		return false
	}
	// Attachments compare as JSON values, not bytes: Postgres stores them in
	// jsonb, which is normalized (whitespace dropped, keys reordered) on the
	// way back, while SQLite returns the text that was written. A byte
	// comparison therefore fails on PG for an identical value.
	return jsonEqual(a.Attachments, b.Attachments)
}

// jsonEqual reports whether two JSON documents mean the same value, tolerating
// the formatting differences a jsonb round-trip introduces.
func jsonEqual(a, b json.RawMessage) bool {
	var av, bv any
	if err := json.Unmarshal(a, &av); err != nil {
		return string(a) == string(b)
	}
	if err := json.Unmarshal(b, &bv); err != nil {
		return string(a) == string(b)
	}
	return reflect.DeepEqual(av, bv)
}
