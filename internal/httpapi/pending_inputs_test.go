package httpapi

// The pending-input card API on the wire (change keel-message-cards, 1.3):
// GET the session's card stack, PATCH one card (idempotent, attachments/
// delivery preserved), DELETE one card, and the stable refusal codes.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/stream"
)

// newPendingInputServer builds a SQLite-backed edge with the real kernel seam:
// the same commit path production uses, without requiring KEEL_TEST_DSN.
func newPendingInputServer(t *testing.T) (*httptest.Server, *store.Store, *kernel.Kernel, uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "control.db"),
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	klog, err := kernel.NewSQLite(st)
	if err != nil {
		t.Fatalf("sqlite kernel: %v", err)
	}
	kern := kernel.New(klog, kernel.Options{})
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	hub := NewHub(st, log)
	hubCtx, cancel := context.WithCancel(ctx)
	go hub.Run(hubCtx)
	t.Cleanup(cancel)
	tenant, session := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "pending-input-cards"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	srv := New(Config{
		Store:     st,
		Hub:       hub,
		Edge:      kern,
		Events:    kern,
		Scheduler: stream.NewScheduler(64),
		Admitter:  stream.NewAdmitter(1000, 2000),
		Metrics:   &stream.Metrics{},
		Logger:    log,
		MaxBody:   1 << 20,
	})
	hs := httptest.NewServer(srv)
	t.Cleanup(hs.Close)
	return hs, st, kern, tenant, session
}

// TestPendingInputsAndApprovalsSurviveFreeze pins the retention contract: a
// freeze does not delete, consume or expire the card stack, and unfreeze
// restores the same cards without replay.
func TestPendingInputsAndApprovalsSurviveFreeze(t *testing.T) {
	hs, st, _, tenant, session := newPendingInputServer(t)
	ctx := context.Background()
	for _, payload := range []map[string]any{
		{"requestId": "a", "text": "one", "delivery": "queue"},
		{"requestId": "b", "text": "two", "delivery": "queue"},
	} {
		if _, err := st.AppendEvent(ctx, tenant, session, store.EventUserMessage, payload); err != nil {
			t.Fatal(err)
		}
	}
	before, err := st.PendingInputs(ctx, tenant, session)
	if err != nil || len(before.PendingInputs) != 2 {
		t.Fatalf("pending before freeze = %+v err=%v", before, err)
	}
	actor := uuid.New()
	if _, _, err := st.SetSessionFrozen(ctx, tenant, session, store.SessionFreezeOptions{
		Freeze: true, ActorAccountID: actor, Scope: "own", Reason: "retention", Now: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	during, err := st.PendingInputs(ctx, tenant, session)
	if err != nil {
		t.Fatal(err)
	}
	if len(during.PendingInputs) != 2 || len(during.FrozenRequestIDs) != 0 {
		t.Fatalf("pending during freeze = %+v", during)
	}

	// The session read stays 200 and names the lock while carrying the cards.
	status, body := doTenant(t, hs.Client(), http.MethodGet,
		hs.URL+"/v1/sessions/"+session.String(), tenant.String(), nil)
	if status != http.StatusOK {
		t.Fatalf("session read while frozen = %d body=%v", status, body)
	}
	if body["frozen"] != true || body["freezeReason"] != "retention" {
		t.Fatalf("session read freeze projection = %v", body)
	}
	cards, _ := body["pendingInputs"].([]any)
	if len(cards) != 2 {
		t.Fatalf("pending cards on the wire = %v", body["pendingInputs"])
	}

	// The event ledger gained exactly the freeze control fact; nothing was
	// consumed or withdrawn.
	events, err := st.LoadEvents(ctx, tenant, session, 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 || events[2].Kind != store.EventSessionFrozen {
		t.Fatalf("events while frozen = %+v", events)
	}

	// An edit/withdraw while frozen is refused; the cards are unchanged.
	patch := []byte(`{"text":"edited"}`)
	status, _ = doTenant(t, hs.Client(), http.MethodPatch,
		hs.URL+"/v1/sessions/"+session.String()+"/inputs/a", tenant.String(), patch)
	if status != http.StatusConflict {
		t.Fatalf("edit while frozen = %d, want 409", status)
	}
	status, _ = doTenant(t, hs.Client(), http.MethodDelete,
		hs.URL+"/v1/sessions/"+session.String()+"/inputs/b", tenant.String(), nil)
	if status != http.StatusConflict {
		t.Fatalf("withdraw while frozen = %d, want 409", status)
	}
	unchanged, _ := st.PendingInputs(ctx, tenant, session)
	if len(unchanged.PendingInputs) != 2 || unchanged.PendingInputs[0].Text != "one" {
		t.Fatalf("cards changed after refused mutations: %+v", unchanged)
	}

	// Unfreeze restores actionability without replay: the edit now succeeds.
	if _, _, err := st.SetSessionFrozen(ctx, tenant, session, store.SessionFreezeOptions{
		Freeze: false, ActorAccountID: actor, Scope: "own", Reason: "resume", Now: time.Now().UTC(),
		AuthorizeUnfreeze: func(string) error { return nil },
	}); err != nil {
		t.Fatal(err)
	}
	status, _ = doTenant(t, hs.Client(), http.MethodPatch,
		hs.URL+"/v1/sessions/"+session.String()+"/inputs/a", tenant.String(), patch)
	if status != http.StatusOK {
		t.Fatalf("edit after unfreeze = %d, want 200", status)
	}
}

func doTenant(t *testing.T, hc *http.Client, method, url, tenant string, body []byte) (int, map[string]any) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, url, rd)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Tenant-ID", tenant)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	raw, _ := io.ReadAll(res.Body)
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return res.StatusCode, out
}

// claimLiveRun gives the session a live attempt so the delivery downgrade rule
// keeps a "guide" input a guide (a guide only exists while a run is executing).
func claimLiveRun(t *testing.T, st *store.Store, kern *kernel.Kernel, tenant, session uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	// A claim needs a runnable row: enqueue it first (the input path enqueues
	// per commit, but the test claims before any input exists).
	if err := st.EnqueueRun(ctx, tenant, session); err != nil {
		t.Fatalf("enqueue run: %v", err)
	}
	intent := kernel.Scope{TenantID: tenant, SessionID: session}
	lease, err := kern.ClaimScope(ctx, intent, "pending-input-test", 40_000_000_000)
	if err != nil {
		t.Fatalf("claim for live run: %v", err)
	}
	t.Cleanup(func() {
		if err := kern.Release(context.Background(), lease); err != nil {
			t.Logf("release: %v", err)
		}
	})
}

func postInput(t *testing.T, hc *http.Client, base, tenant, session, requestID, text string, extra map[string]any) {
	t.Helper()
	body := map[string]any{"text": text, "requestId": requestID}
	for k, v := range extra {
		body[k] = v
	}
	raw, _ := json.Marshal(body)
	code, out := doTenant(t, hc, "POST", base+"/v1/sessions/"+session+"/input", tenant, raw)
	if code != 201 && code != 200 {
		t.Fatalf("input %q: %d %v", requestID, code, out)
	}
}

func cardByRequestID(t *testing.T, body map[string]any, requestID string) map[string]any {
	t.Helper()
	rawCards, _ := body["pendingInputs"].([]any)
	for _, raw := range rawCards {
		card, _ := raw.(map[string]any)
		if card["requestId"] == requestID {
			return card
		}
	}
	return nil
}

// TestSessionViewExposesPendingInputs covers the read half: GET the session
// carries the card stack in submission order with the frozen set.
func TestSessionViewExposesPendingInputs(t *testing.T) {
	hs, st, kern, tenant, session := newPendingInputServer(t)
	_ = st
	_ = kern
	hc := hs.Client()
	claimLiveRun(t, st, kern, tenant, session)
	postInput(t, hc, hs.URL, tenant.String(), session.String(), "card-a", "first", nil)
	postInput(t, hc, hs.URL, tenant.String(), session.String(), "card-b", "second", map[string]any{
		"delivery": "guide",
		// Display-only attachment metadata (no fileId) is accepted and must
		// survive the read: the ledger stores what the commit accepted.
		"attachments": []map[string]any{{"name": "a.png", "mime": "image/png", "size": 12}},
	})

	code, body := doTenant(t, hc, "GET", hs.URL+"/v1/sessions/"+session.String(), tenant.String(), nil)
	if code != 200 {
		t.Fatalf("GET session: %d %v", code, body)
	}
	cards, _ := body["pendingInputs"].([]any)
	if len(cards) != 2 {
		t.Fatalf("pendingInputs = %d, want 2: %v", len(cards), body)
	}
	a := cardByRequestID(t, body, "card-a")
	b := cardByRequestID(t, body, "card-b")
	if a == nil || b == nil {
		t.Fatalf("cards missing: %v", body)
	}
	if a["text"] != "first" || b["text"] != "second" {
		t.Fatalf("card texts = %v / %v", a["text"], b["text"])
	}
	if b["delivery"] != "guide" {
		t.Fatalf("card-b delivery = %v, want guide", b["delivery"])
	}
	if _, ok := b["attachments"]; !ok {
		t.Fatalf("card-b lost its attachments: %v", b)
	}
	frozen, _ := body["frozenRequestIds"].([]any)
	if len(frozen) != 0 {
		t.Fatalf("frozen = %v, want none", frozen)
	}
}

// TestPatchPendingInputIsIdempotentAndKeepsOmittedFields covers the write half
// plus the two preservation rules: the same PATCH twice answers the same card,
// and a text-only patch keeps the stored delivery and attachments.
func TestPatchPendingInputIsIdempotentAndKeepsOmittedFields(t *testing.T) {
	hs, st, kern, tenant, session := newPendingInputServer(t)
	_ = st
	hc := hs.Client()
	claimLiveRun(t, st, kern, tenant, session)
	postInput(t, hc, hs.URL, tenant.String(), session.String(), "card-1", "原始", map[string]any{
		"delivery":    "guide",
		"attachments": []map[string]any{{"name": "pic.png"}},
	})
	url := hs.URL + "/v1/sessions/" + session.String() + "/inputs/card-1"

	patch := []byte(`{"text":"改后"}`)
	code, body := doTenant(t, hc, "PATCH", url, tenant.String(), patch)
	if code != 200 {
		t.Fatalf("PATCH: %d %v", code, body)
	}
	card, _ := body["pendingInput"].(map[string]any)
	if card == nil || card["text"] != "改后" {
		t.Fatalf("patched card = %v", body)
	}
	if card["delivery"] != "guide" {
		t.Fatalf("text-only patch reset delivery: %v", card["delivery"])
	}
	if _, ok := card["attachments"]; !ok {
		t.Fatalf("text-only patch dropped attachments: %v", card)
	}

	// Same patch again: same card, no second event.
	code2, body2 := doTenant(t, hc, "PATCH", url, tenant.String(), patch)
	if code2 != 200 {
		t.Fatalf("second PATCH: %d %v", code2, body2)
	}
	card2, _ := body2["pendingInput"].(map[string]any)
	if card2["seq"] != card["seq"] || card2["text"] != card["text"] {
		t.Fatalf("replayed PATCH changed the card: %v vs %v", card2, card)
	}
}

// TestPatchAndDeleteRefuseConsumedInput covers 409 input_consumed and
// 404 input_not_found on the wire.
func TestPatchAndDeleteRefuseConsumedInput(t *testing.T) {
	hs, st, kern, tenant, session := newPendingInputServer(t)
	_ = kern
	hc := hs.Client()
	postInput(t, hc, hs.URL, tenant.String(), session.String(), "card-done", "asked", nil)
	// Consume it: an assistant message listing its seq is the consumption fact.
	ctx := context.Background()
	var seq int64
	if events, err := st.LoadEvents(ctx, tenant, session, 0, 10); err == nil && len(events) > 0 {
		seq = events[0].Seq
	}
	if seq == 0 {
		t.Fatal("no input seq")
	}
	if _, err := st.AppendEvent(ctx, tenant, session, store.EventAssistantMessage, map[string]any{
		"content":    []map[string]string{{"type": "text", "text": "ok"}},
		"stopReason": "end_turn",
		"inputSeqs":  []int64{seq},
	}); err != nil {
		t.Fatal(err)
	}

	url := hs.URL + "/v1/sessions/" + session.String() + "/inputs/card-done"
	code, body := doTenant(t, hc, "PATCH", url, tenant.String(), []byte(`{"text":"late"}`))
	if code != 409 || body["code"] != codeInputConsumed {
		t.Fatalf("PATCH consumed = %d %v, want 409 %s", code, body, codeInputConsumed)
	}
	code, body = doTenant(t, hc, "DELETE", url, tenant.String(), nil)
	if code != 409 || body["code"] != codeInputConsumed {
		t.Fatalf("DELETE consumed = %d %v, want 409 %s", code, body, codeInputConsumed)
	}

	code, body = doTenant(t, hc, "PATCH", hs.URL+"/v1/sessions/"+session.String()+"/inputs/unknown",
		tenant.String(), []byte(`{"text":"x"}`))
	if code != 404 || body["code"] != codeInputNotFound {
		t.Fatalf("PATCH unknown = %d %v, want 404 %s", code, body, codeInputNotFound)
	}
}

// TestWithdrawRemovesFromProjection covers the delete half: the card leaves the
// projection for every reader and the response carries the remaining stack.
func TestWithdrawRemovesFromProjection(t *testing.T) {
	hs, st, kern, tenant, session := newPendingInputServer(t)
	_ = st
	_ = kern
	hc := hs.Client()
	postInput(t, hc, hs.URL, tenant.String(), session.String(), "keep", "keep me", nil)
	postInput(t, hc, hs.URL, tenant.String(), session.String(), "drop", "drop me", nil)

	code, body := doTenant(t, hc, "DELETE", hs.URL+"/v1/sessions/"+session.String()+"/inputs/drop", tenant.String(), nil)
	if code != 200 {
		t.Fatalf("DELETE: %d %v", code, body)
	}
	if cardByRequestID(t, body, "drop") != nil {
		t.Fatalf("withdrawn card still in the response stack: %v", body)
	}
	if cardByRequestID(t, body, "keep") == nil {
		t.Fatalf("surviving card missing from the response stack: %v", body)
	}

	code, body = doTenant(t, hc, "GET", hs.URL+"/v1/sessions/"+session.String(), tenant.String(), nil)
	if code != 200 {
		t.Fatalf("GET after withdraw: %d %v", code, body)
	}
	if cardByRequestID(t, body, "drop") != nil {
		t.Fatalf("withdrawn card still projected: %v", body)
	}
	// Idempotent: the second DELETE succeeds.
	if code, body := doTenant(t, hc, "DELETE", hs.URL+"/v1/sessions/"+session.String()+"/inputs/drop", tenant.String(), nil); code != 200 {
		t.Fatalf("second DELETE = %d %v", code, body)
	}
}

// TestEditMarkedEditingFreezesTheStack covers the frozen wire fact: marking a
// card editing freezes it and everything after it in the projection.
func TestEditMarkedEditingFreezesTheStack(t *testing.T) {
	hs, st, kern, tenant, session := newPendingInputServer(t)
	_ = st
	_ = kern
	hc := hs.Client()
	for _, id := range []string{"a", "b", "c"} {
		postInput(t, hc, hs.URL, tenant.String(), session.String(), id, id, nil)
	}
	code, body := doTenant(t, hc, "PATCH",
		hs.URL+"/v1/sessions/"+session.String()+"/inputs/b", tenant.String(), []byte(`{"editing":true}`))
	if code != 200 {
		t.Fatalf("PATCH editing: %d %v", code, body)
	}
	code, body = doTenant(t, hc, "GET", hs.URL+"/v1/sessions/"+session.String(), tenant.String(), nil)
	if code != 200 {
		t.Fatalf("GET: %d %v", code, body)
	}
	frozen, _ := body["frozenRequestIds"].([]any)
	if len(frozen) != 2 || frozen[0] != "b" || frozen[1] != "c" {
		t.Fatalf("frozenRequestIds = %v, want [b c]", frozen)
	}
	if card := cardByRequestID(t, body, "a"); card["frozen"] != false {
		t.Fatalf("card a frozen flag = %v, want false", card["frozen"])
	}
	if card := cardByRequestID(t, body, "b"); card["frozen"] != true || card["editing"] != true {
		t.Fatalf("card b = %v, want frozen+editing", card)
	}
}
