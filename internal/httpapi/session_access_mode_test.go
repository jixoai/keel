package httpapi

// Session access-mode HTTP tests (change keel-composer-model-context-access,
// #745): GET exposes the default, PATCH persists + audits, invalid values are
// a 400 invalid_access_mode, idempotent writes answer changed:false with no
// second audit row, and a frozen session keeps its policy (metadata action).

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

func TestSessionAccessModeViewAndPatch(t *testing.T) {
	hs, st, _, tenant, session := newPendingInputServer(t)
	hc := hs.Client()
	ctx := context.Background()

	// Default read through GET /v1/sessions/{id}: a pre-column session is `ask`.
	code, body := doTenant(t, hc, http.MethodGet, hs.URL+"/v1/sessions/"+session.String(), tenant.String(), nil)
	if code != http.StatusOK {
		t.Fatalf("GET session: %d %v", code, body)
	}
	if body["accessMode"] != store.AccessModeAsk {
		t.Fatalf("default accessMode = %v, want ask", body["accessMode"])
	}

	// PATCH ask -> full persists and reports changed.
	code, body = doTenant(t, hc, http.MethodPatch, hs.URL+"/v1/sessions/"+session.String()+"/access-mode",
		tenant.String(), []byte(`{"accessMode":"full"}`))
	if code != http.StatusOK {
		t.Fatalf("PATCH access-mode: %d %v", code, body)
	}
	if body["accessMode"] != store.AccessModeFull || body["changed"] != true {
		t.Fatalf("PATCH answer = %v, want full/changed", body)
	}
	mode, err := st.GetSessionAccessMode(ctx, tenant, session)
	if err != nil || mode != store.AccessModeFull {
		t.Fatalf("stored mode = %q/%v, want full", mode, err)
	}
	// The GET read reflects the persisted value.
	code, body = doTenant(t, hc, http.MethodGet, hs.URL+"/v1/sessions/"+session.String(), tenant.String(), nil)
	if code != http.StatusOK || body["accessMode"] != store.AccessModeFull {
		t.Fatalf("GET after PATCH = %d %v, want full", code, body)
	}

	// Idempotent repeat reports changed:false and adds no audit row.
	events, err := st.ListAuthEvents(ctx, tenant, store.AuthEventFilter{Kind: "session.access_mode"}, 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("audit rows after first change = %d/%v, want 1", len(events), err)
	}
	before := events[0]
	code, body = doTenant(t, hc, http.MethodPatch, hs.URL+"/v1/sessions/"+session.String()+"/access-mode",
		tenant.String(), []byte(`{"accessMode":"full"}`))
	if code != http.StatusOK || body["changed"] != false {
		t.Fatalf("repeat PATCH = %d %v, want 200 changed:false", code, body)
	}
	events, err = st.ListAuthEvents(ctx, tenant, store.AuthEventFilter{Kind: "session.access_mode"}, 10)
	if err != nil || len(events) != 1 || events[0].EventID != before.EventID {
		t.Fatalf("audit rows after repeat = %d/%v, want still 1", len(events), err)
	}
	if events[0].Detail["before"] != store.AccessModeAsk || events[0].Detail["after"] != store.AccessModeFull {
		t.Fatalf("audit detail = %v, want ask -> full", events[0].Detail)
	}
}

func TestSessionAccessModeRefusesInvalidAndMissing(t *testing.T) {
	hs, st, _, tenant, session := newPendingInputServer(t)
	hc := hs.Client()

	for _, payload := range []string{`{"accessMode":"bogus"}`, `{}`, `{"accessMode":""}`} {
		code, body := doTenant(t, hc, http.MethodPatch, hs.URL+"/v1/sessions/"+session.String()+"/access-mode",
			tenant.String(), []byte(payload))
		if code != http.StatusBadRequest || body["code"] != codeAccessModeInvalid {
			t.Fatalf("PATCH %s = %d %v, want 400 invalid_access_mode", payload, code, body)
		}
	}
	mode, err := st.GetSessionAccessMode(context.Background(), tenant, session)
	if err != nil || mode != store.AccessModeAsk {
		t.Fatalf("mode after refused writes = %q/%v, want ask", mode, err)
	}

	other := "11111111-1111-4111-8111-111111111111"
	code, body := doTenant(t, hc, http.MethodPatch, hs.URL+"/v1/sessions/"+other+"/access-mode",
		tenant.String(), []byte(`{"accessMode":"auto"}`))
	if code != http.StatusNotFound {
		t.Fatalf("PATCH missing session = %d %v, want 404", code, body)
	}
}

func TestSessionAccessModeFrozenSessionKeepsPolicy(t *testing.T) {
	hs, st, _, tenant, session := newPendingInputServer(t)
	hc := hs.Client()
	ctx := context.Background()
	actor := uuid.New()
	if _, changed, err := st.SetSessionFrozen(ctx, tenant, session, store.SessionFreezeOptions{
		Freeze: true, ActorAccountID: actor, Scope: "own", Reason: "test",
	}); err != nil || !changed {
		t.Fatalf("freeze: changed=%v err=%v", changed, err)
	}
	// A frozen session is a content lock, not a metadata lock: the access-mode
	// write still succeeds (same class as freeze/unfreeze).
	code, body := doTenant(t, hc, http.MethodPatch, hs.URL+"/v1/sessions/"+session.String()+"/access-mode",
		tenant.String(), []byte(`{"accessMode":"auto"}`))
	if code != http.StatusOK || body["accessMode"] != store.AccessModeAuto {
		t.Fatalf("PATCH on frozen session = %d %v, want 200 auto", code, body)
	}
}
