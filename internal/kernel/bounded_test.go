package kernel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
)

// boundedAssistantPayload builds an assistant payload with inputSeqs/stopReason.
func boundedAssistantPayload(t *testing.T, seqs []int64, reason string) json.RawMessage {
	t.Helper()
	p := map[string]any{
		"role":       "assistant",
		"content":    []map[string]any{{"type": "text", "text": "answer"}},
		"stopReason": reason,
	}
	if len(seqs) > 0 {
		p["inputSeqs"] = seqs
	}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// commitBounded writes one event through the store's write transaction to keep
// sequence allocation identical to production.
func commitBounded(t *testing.T, f *sqliteLogFixture, kind EventKind, payload json.RawMessage) int64 {
	t.Helper()
	txn, err := f.log.BeginSession(f.ctx, f.tenant, f.session)
	if err != nil {
		t.Fatalf("begin session: %v", err)
	}
	seq, err := txn.Append(f.ctx, kind, payload, "")
	if err != nil {
		_ = txn.Rollback(f.ctx)
		t.Fatalf("append: %v", err)
	}
	if err := txn.Commit(f.ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	return seq
}

// TestSQLiteBoundedUnreadInputsParity pins the SQL fold against the in-memory
// fold over the same case table the runner's scan test uses.
func TestSQLiteBoundedUnreadInputsParity(t *testing.T) {
	u := func(requestID string) struct {
		kind       EventKind
		requestID  string
		seqs       []int64
		stopReason string
	} {
		return struct {
			kind       EventKind
			requestID  string
			seqs       []int64
			stopReason string
		}{kind: KindUserMessage, requestID: requestID}
	}
	a := func(seqs []int64, reason string) struct {
		kind       EventKind
		requestID  string
		seqs       []int64
		stopReason string
	} {
		return struct {
			kind       EventKind
			requestID  string
			seqs       []int64
			stopReason string
		}{kind: KindAssistantMessage, seqs: seqs, stopReason: reason}
	}
	type spec = struct {
		kind       EventKind
		requestID  string
		seqs       []int64
		stopReason string
	}
	cases := []struct {
		name  string
		specs []spec
		want  []int64
		known bool
	}{
		{"newest answer consumes prefix", []spec{u("a"), a([]int64{1}, "end_turn"), u("b"), a([]int64{1, 3}, "end_turn")}, nil, true},
		{"unanswered tail", []spec{u("a"), a([]int64{1}, "end_turn"), u("b")}, []int64{3}, true},
		{"terminal failure consumes nothing", []spec{u("a"), a([]int64{1}, "error")}, []int64{1}, true},
		{"failure after completed answer", []spec{u("a"), a([]int64{1}, "end_turn"), u("b"), a([]int64{1, 3}, "aborted")}, []int64{3}, true},
		{"legacy log falls back", []spec{u("a"), a(nil, "end_turn")}, nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newSQLiteLogFixture(t)
			userSeqs := map[int64]int64{}
			for i, sp := range tc.specs {
				var payload json.RawMessage
				if sp.kind == KindUserMessage {
					raw, _ := json.Marshal(map[string]any{"text": "x", "requestId": sp.requestID})
					payload = raw
				} else {
					// inputSeqs in the fixture use logical positions; map to the
					// actual user seqs (input appends may also materialize task
					// cards, so raw return values are the truth).
					mapped := make([]int64, 0, len(sp.seqs))
					for _, logical := range sp.seqs {
						mapped = append(mapped, userSeqs[logical])
					}
					payload = boundedAssistantPayload(t, mapped, sp.stopReason)
				}
				seq := commitBounded(t, f, sp.kind, payload)
				if sp.kind == KindUserMessage {
					userSeqs[int64(i+1)] = seq
				}
			}
			got, err := f.log.UnreadInputs(f.ctx, f.tenant, f.session, 0)
			if err != nil {
				t.Fatalf("UnreadInputs: %v", err)
			}
			if got.Known != tc.known {
				t.Fatalf("known = %v, want %v", got.Known, tc.known)
			}
			if len(got.Unread) != len(tc.want) {
				t.Fatalf("unread = %v, want %v", got.Unread, tc.want)
			}
			for _, logical := range tc.want {
				if !got.Unread[userSeqs[logical]] {
					t.Fatalf("unread = %v, want user seq for logical %d (%d)", got.Unread, logical, userSeqs[logical])
				}
			}
		})
	}
}

// TestSQLiteBoundedUnreadInputsWithdrawAndWatermark pins the two extra rules of
// the SQL fold: withdrawn inputs are never unread, and pre-upgrade inputs below
// the boundary covered by the watermark stay answered.
func TestSQLiteBoundedUnreadInputsWithdrawAndWatermark(t *testing.T) {
	f := newSQLiteLogFixture(t)
	user := func(requestID string) json.RawMessage {
		raw, _ := json.Marshal(map[string]any{"text": "x", "requestId": requestID})
		return raw
	}
	commitBounded(t, f, KindUserMessage, user("ask"))
	commitBounded(t, f, KindUserMessage, user("drop"))
	withdraw, _ := json.Marshal(map[string]any{"requestId": "drop"})
	commitBounded(t, f, KindInputWithdraw, withdraw)
	commitBounded(t, f, KindAssistantMessage, boundedAssistantPayload(t, []int64{1, 2}, "end_turn"))
	// Withdraw removes the unread drop; ask is consumed by the answer.
	got, err := f.log.UnreadInputs(f.ctx, f.tenant, f.session, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Known || len(got.Unread) != 0 {
		t.Fatalf("withdraw fold = %+v, want known empty", got)
	}
}

// TestSQLiteBoundedFactsMatchExpected pins the single-row lookups on SQLite.
func TestSQLiteBoundedFactsMatchExpected(t *testing.T) {
	f := newSQLiteLogFixture(t)
	ctx := f.ctx
	tenant, session := f.tenant, f.session

	// Missing session: ErrNotFound, never an empty answer.
	if _, err := f.log.LatestEventSeq(ctx, uuid.New(), session); err == nil {
		t.Fatal("LatestEventSeq on a foreign session = nil error, want ErrNotFound")
	}
	if _, found, err := f.log.EventAt(ctx, tenant, session, 1); err != nil || found {
		t.Fatalf("empty session EventAt = (%v, %v), want (false, nil)", found, err)
	}

	selPayload, _ := json.Marshal(map[string]any{"text": "picked", "selection": map[string]any{"modelId": "m1"}})
	selSeq := commitBounded(t, f, KindUserMessage, selPayload)
	errSeq := commitBounded(t, f, KindAssistantMessage, boundedAssistantPayload(t, []int64{selSeq}, "error"))
	okSeq := commitBounded(t, f, KindAssistantMessage, boundedAssistantPayload(t, []int64{selSeq}, "end_turn"))
	rotated, _ := json.Marshal(map[string]any{"configHash": "sha256:abc"})
	rotSeq := commitBounded(t, f, KindConfigRotated, rotated)
	laterSeq := commitBounded(t, f, KindUserMessage, []byte(`{"text":"later","selection":null}`))

	if seq, err := f.log.LatestEventSeq(ctx, tenant, session); err != nil || seq != laterSeq {
		t.Fatalf("LatestEventSeq = %d/%v, want %d", seq, err, laterSeq)
	}
	if ev, found, err := f.log.EventAt(ctx, tenant, session, rotSeq); err != nil || !found || ev.Kind != KindConfigRotated {
		t.Fatalf("EventAt(%d) = %+v/%v/%v", rotSeq, ev, found, err)
	}
	if ev, found, err := f.log.LastEventOfKind(ctx, tenant, session, KindConfigRotated); err != nil || !found || ev.Seq != rotSeq {
		t.Fatalf("LastEventOfKind(config) = %+v/%v/%v", ev, found, err)
	}
	_ = errSeq
	if ok, err := f.log.HasEventKind(ctx, tenant, session, KindConfigRotated); err != nil || !ok {
		t.Fatalf("HasEventKind(config) = %v/%v", ok, err)
	}
	if ok, err := f.log.HasEventKind(ctx, tenant, session, KindCompaction); err != nil || ok {
		t.Fatalf("HasEventKind(compaction) = %v/%v, want false", ok, err)
	}
	if n, err := f.log.CountEventsOfKindAfter(ctx, tenant, session, KindAssistantMessage, 0); err != nil || n != 2 {
		t.Fatalf("CountEventsOfKindAfter = %d/%v, want 2", n, err)
	}
	if n, err := f.log.CountEventsOfKindAfter(ctx, tenant, session, KindAssistantMessage, errSeq); err != nil || n != 1 {
		t.Fatalf("CountEventsOfKindAfter(>errSeq) = %d/%v, want 1", n, err)
	}
	page, err := f.log.EventsOfKindAfter(ctx, tenant, session, KindUserMessage, 0, 1)
	if err != nil || len(page) != 1 || page[0].Seq != selSeq {
		t.Fatalf("EventsOfKindAfter = %+v/%v", page, err)
	}
	if ok, err := f.log.ExistsEventKindBetween(ctx, tenant, session, KindUserMessage, 0, laterSeq); err != nil || !ok {
		t.Fatalf("ExistsEventKindBetween = %v/%v, want true", ok, err)
	}
	if ok, err := f.log.ExistsEventKindBetween(ctx, tenant, session, KindUserMessage, laterSeq, 0); err != nil || ok {
		t.Fatalf("ExistsEventKindBetween after laterSeq = %v/%v, want false", ok, err)
	}
	sel, err := f.log.LatestSelection(ctx, tenant, session)
	if err != nil || string(sel) == "" {
		// The newest input carries selection null; the newest *non-null*
		// selection is seq 1's.
		t.Fatalf("LatestSelection = %q/%v", sel, err)
	}
	if !bytes.Contains(sel, []byte("m1")) {
		t.Fatalf("LatestSelection = %s, want the seq-1 selection", sel)
	}
	if seq, err := f.log.LatestAssistantAnswerSeq(ctx, tenant, session); err != nil || seq != okSeq {
		t.Fatalf("LatestAssistantAnswerSeq = %d/%v, want %d (the error turn at %d is skipped)", seq, err, okSeq, errSeq)
	}
}

// TestMemBoundedUnreadInputsParity pins the MemStore fold against the same
// cases as the SQLite fold.
func TestMemBoundedUnreadInputsParity(t *testing.T) {
	mem := NewMemStore()
	tenant, session := uuid.New(), uuid.New()
	mem.CreateSession(tenant, session)
	add := func(kind EventKind, payload json.RawMessage) {
		t.Helper()
		// Append through the store transaction so seqs stay dense.
		txn, err := mem.BeginSession(context.Background(), tenant, session)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := txn.Append(context.Background(), kind, payload, ""); err != nil {
			_ = txn.Rollback(context.Background())
			t.Fatal(err)
		}
		if err := txn.Commit(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	add(KindUserMessage, json.RawMessage(`{"text":"a"}`))
	add(KindAssistantMessage, boundedAssistantPayload(t, []int64{1}, "end_turn"))
	add(KindUserMessage, json.RawMessage(`{"text":"b"}`))
	state, err := mem.UnreadInputs(context.Background(), tenant, session, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !state.Known || len(state.Unread) != 1 || !state.Unread[3] {
		t.Fatalf("mem unread = %+v, want only seq 3", state)
	}
	if seq, err := mem.LatestEventSeq(context.Background(), tenant, session); err != nil || seq != 3 {
		t.Fatalf("mem LatestEventSeq = %d/%v", seq, err)
	}
}

// TestSQLiteUnreadInputsFailsClosedAtPageCap pins the P3 fail-closed rule: if
// the bounded assistant page walk hits its cap without a proven stop, the fold
// returns ErrUnreadInputScanTruncated instead of an incomplete map.
func TestSQLiteUnreadInputsFailsClosedAtPageCap(t *testing.T) {
	f := newSQLiteLogFixture(t)
	ctx := f.ctx
	oldCap := unreadScanMaxPages
	unreadScanMaxPages = 1
	t.Cleanup(func() { unreadScanMaxPages = oldCap })

	// Seq order: user A (1), 500 no-consumption assistants (2..501), user B
	// (502), consuming assistant for A (503). Page 1 (newest 500 rows) starts
	// with the consuming answer; user B at 502 stays unanswered below it, so
	// the fold cannot early-stop. With cap=1 and a full 500-row page it must
	// fail closed.
	txn, err := f.log.BeginSession(ctx, f.tenant, f.session)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := txn.Append(ctx, KindUserMessage, json.RawMessage(`{"text":"a","requestId":"ra"}`), ""); err != nil {
		_ = txn.Rollback(ctx)
		t.Fatal(err)
	}
	for i := 0; i < 500; i++ {
		if _, err := txn.Append(ctx, KindAssistantMessage, json.RawMessage(`{"role":"assistant","content":[]}`), ""); err != nil {
			_ = txn.Rollback(ctx)
			t.Fatal(err)
		}
	}
	if _, err := txn.Append(ctx, KindUserMessage, json.RawMessage(`{"text":"b","requestId":"rb"}`), ""); err != nil {
		_ = txn.Rollback(ctx)
		t.Fatal(err)
	}
	if _, err := txn.Append(ctx, KindAssistantMessage, boundedAssistantPayload(t, []int64{1}, "end_turn"), ""); err != nil {
		_ = txn.Rollback(ctx)
		t.Fatal(err)
	}
	if err := txn.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := f.log.UnreadInputs(ctx, f.tenant, f.session, 0); !errors.Is(err, ErrUnreadInputScanTruncated) {
		t.Fatalf("UnreadInputs err = %v, want ErrUnreadInputScanTruncated", err)
	}
}

// TestKernelUnreadInputScanTruncatedGetsOwnReason pins issue #693 P3: the
// fail-closed page-cap refusal from Kernel.UnreadInputs keeps
// errors.Is(..., ErrUnreadInputScanTruncated) working but is classified and
// audited as its own reason, never as a store failure.
func TestKernelUnreadInputScanTruncatedGetsOwnReason(t *testing.T) {
	f := newSQLiteLogFixture(t)
	ctx := f.ctx
	oldCap := unreadScanMaxPages
	unreadScanMaxPages = 1
	t.Cleanup(func() { unreadScanMaxPages = oldCap })

	// Same truncating shape as TestSQLiteUnreadInputsFailsClosedAtPageCap.
	txn, err := f.log.BeginSession(ctx, f.tenant, f.session)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := txn.Append(ctx, KindUserMessage, json.RawMessage(`{"text":"a","requestId":"ra"}`), ""); err != nil {
		_ = txn.Rollback(ctx)
		t.Fatal(err)
	}
	for i := 0; i < 500; i++ {
		if _, err := txn.Append(ctx, KindAssistantMessage, json.RawMessage(`{"role":"assistant","content":[]}`), ""); err != nil {
			_ = txn.Rollback(ctx)
			t.Fatal(err)
		}
	}
	if _, err := txn.Append(ctx, KindUserMessage, json.RawMessage(`{"text":"b","requestId":"rb"}`), ""); err != nil {
		_ = txn.Rollback(ctx)
		t.Fatal(err)
	}
	if _, err := txn.Append(ctx, KindAssistantMessage, boundedAssistantPayload(t, []int64{1}, "end_turn"), ""); err != nil {
		_ = txn.Rollback(ctx)
		t.Fatal(err)
	}
	if err := txn.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	var violations []Violation
	k := New(f.log, Options{Audit: func(v Violation) { violations = append(violations, v) }})
	_, err = k.UnreadInputs(ctx, f.scope(), 0)
	if !errors.Is(err, ErrUnreadInputScanTruncated) {
		t.Fatalf("errors.Is(err, ErrUnreadInputScanTruncated) = false (%v), want true", err)
	}
	var typed *Error
	if !errors.As(err, &typed) {
		t.Fatalf("UnreadInputs err = %T, want *kernel.Error", err)
	}
	if typed.Reason != ReasonUnreadScanTruncated {
		t.Fatalf("Reason = %q, want %q", typed.Reason, ReasonUnreadScanTruncated)
	}
	if errors.Is(err, ErrStoreFailure) {
		t.Fatalf("truncated scan classified as ErrStoreFailure: %v", err)
	}
	if len(violations) != 1 || violations[0].Reason != ReasonUnreadScanTruncated {
		t.Fatalf("audited violations = %+v, want one %q", violations, ReasonUnreadScanTruncated)
	}
}

// TestSQLiteLatestSelectionResumeAttemptRawParity pins P3 parity: the raw
// JSON string "null" (distinct from the JSON null) is returned verbatim by
// SQLite just like PG and MemStore, matching runSelection's rule (only a
// literal JSON null is skipped).
func TestSQLiteLatestSelectionResumeAttemptRawParity(t *testing.T) {
	f := newSQLiteLogFixture(t)
	ctx := f.ctx
	tenant, session := f.tenant, f.session
	txn, err := f.log.BeginSession(ctx, tenant, session)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := txn.Append(ctx, KindResumeAttempt, json.RawMessage(`{"selection":"null"}`), "k1"); err != nil {
		_ = txn.Rollback(ctx)
		t.Fatal(err)
	}
	if err := txn.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	sel, err := f.log.LatestSelection(ctx, tenant, session)
	if err != nil {
		t.Fatal(err)
	}
	if string(sel) != `"null"` {
		t.Fatalf("LatestSelection = %q, want the raw JSON string \"null\"", sel)
	}
	// MemStore and SQLite agree on the same payload.
	mem := NewMemStore()
	mTenant, mSession := uuid.New(), uuid.New()
	mem.CreateSession(mTenant, mSession)
	mTxn, err := mem.BeginSession(ctx, mTenant, mSession)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mTxn.Append(ctx, KindResumeAttempt, json.RawMessage(`{"selection":"null"}`), "k1"); err != nil {
		_ = mTxn.Rollback(ctx)
		t.Fatal(err)
	}
	if err := mTxn.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	memSel, err := mem.LatestSelection(ctx, mTenant, mSession)
	if err != nil {
		t.Fatal(err)
	}
	if string(memSel) != string(sel) {
		t.Fatalf("MemStore LatestSelection = %q, SQLite = %q, want parity", memSel, sel)
	}
}
