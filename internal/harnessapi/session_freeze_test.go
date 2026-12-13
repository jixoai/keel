package harnessapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/store"
)

func newFreezeAPI(t *testing.T, freezeScope access.Scope) (*Server, *store.Store, uuid.UUID, uuid.UUID, uuid.UUID, *fakeAccess) {
	t.Helper()
	ctx := context.Background()
	st := openGuardTestStore(t)
	tenant, owner, other := uuid.New(), uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "freeze-api"); err != nil {
		t.Fatal(err)
	}
	for _, account := range []struct {
		id   uuid.UUID
		name string
	}{{owner, "owner"}, {other, "other"}} {
		if _, err := st.CreateAccount(ctx, store.AccountRecord{
			TenantID: tenant, ID: account.id, Username: account.name, DisplayName: account.name, Kind: "human",
		}); err != nil {
			t.Fatal(err)
		}
	}
	session := uuid.New()
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	if _, err := st.PutResourceRelation(ctx, store.ResourceRelation{
		TenantID: tenant, ResourceType: "session", ResourceID: session.String(),
		Relation: store.RelationOwner, SubjectType: store.RelationSubjectAccount,
		SubjectID: owner.String(), CreatedBy: owner,
	}); err != nil {
		t.Fatal(err)
	}
	accessFake := &fakeAccess{
		principal: access.Principal{TenantID: tenant, AccountID: owner},
		decisions: map[string]access.Decision{
			access.KeySessionFreeze: {Allow: true, Key: access.KeySessionFreeze, Scope: freezeScope},
		},
	}
	api := New(Config{Identity: st, SessionStore: st, Access: accessFake, Logger: testLogger()})
	return api, st, tenant, session, owner, accessFake
}

func sendFreezeRequest(t *testing.T, api *Server, tenant, session uuid.UUID, action, reason string) *httptest.ResponseRecorder {
	t.Helper()
	body := `{"reason":` + strconvQuote(reason) + `}`
	req := httptest.NewRequest(http.MethodPost, "/v1/sessions/"+session.String()+"/"+action, strings.NewReader(body))
	req.Header.Set("X-Tenant-ID", tenant.String())
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	return rec
}

func strconvQuote(value string) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func decodeFreezeBody(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode %d body %q: %v", rec.Code, rec.Body.String(), err)
	}
	return body
}

func TestFreezeUnfreezeDurableEventAndAudit(t *testing.T) {
	api, st, tenant, session, owner, _ := newFreezeAPI(t, access.ScopeOwn)
	rec := sendFreezeRequest(t, api, tenant, session, "freeze", "handoff to another project")
	if rec.Code != http.StatusOK {
		t.Fatalf("freeze = %d %s", rec.Code, rec.Body.String())
	}
	body := decodeFreezeBody(t, rec)
	if body["frozen"] != true || body["frozenByAccountId"] != owner.String() ||
		body["frozenByDisplayName"] != "owner" || body["freezeReason"] != "handoff to another project" {
		t.Fatalf("freeze body = %v", body)
	}
	events, _ := st.LoadEvents(context.Background(), tenant, session, 0, 10)
	if len(events) != 1 || events[0].Kind != store.EventSessionFrozen {
		t.Fatalf("events = %+v", events)
	}
	audit, err := st.ListAuthEvents(context.Background(), tenant, store.AuthEventFilter{Kind: store.AuthEventSessionFrozen}, 10)
	if err != nil || len(audit) != 1 {
		t.Fatalf("audit = %+v err=%v", audit, err)
	}
	if audit[0].Detail["reason"] != "handoff to another project" || audit[0].ActorAccountID == nil || *audit[0].ActorAccountID != owner {
		t.Fatalf("audit row = %+v", audit[0])
	}

	// Idempotent repeat: no second event.
	rec = sendFreezeRequest(t, api, tenant, session, "freeze", "different reason")
	if rec.Code != http.StatusOK {
		t.Fatalf("repeat freeze = %d %s", rec.Code, rec.Body.String())
	}
	body = decodeFreezeBody(t, rec)
	if body["changed"] != false || body["freezeReason"] != "handoff to another project" {
		t.Fatalf("repeat freeze body = %v", body)
	}
	if events, _ := st.LoadEvents(context.Background(), tenant, session, 0, 10); len(events) != 1 {
		t.Fatalf("repeat freeze appended an event: %d", len(events))
	}

	rec = sendFreezeRequest(t, api, tenant, session, "unfreeze", "review complete")
	if rec.Code != http.StatusOK {
		t.Fatalf("unfreeze = %d %s", rec.Code, rec.Body.String())
	}
	body = decodeFreezeBody(t, rec)
	if body["frozen"] != false {
		t.Fatalf("unfreeze body = %v", body)
	}
	events, _ = st.LoadEvents(context.Background(), tenant, session, 0, 10)
	if len(events) != 2 || events[1].Kind != store.EventSessionUnfrozen {
		t.Fatalf("events after unfreeze = %+v", events)
	}
}

func TestFreezeAuditQueryableThroughAPI(t *testing.T) {
	api, _, tenant, session, _, _ := newFreezeAPI(t, access.ScopeOwn)
	if rec := sendFreezeRequest(t, api, tenant, session, "freeze", "audit-visible"); rec.Code != http.StatusOK {
		t.Fatalf("freeze = %d %s", rec.Code, rec.Body.String())
	}
	// The DEFAULT read (no ?to=) must include the row just written. On Windows
	// the clock is coarse enough that the row's timestamp can equal the read's
	// upper bound, and the store's predicate is `created_at < to`; the handler
	// therefore makes the default bound strictly-later than `now` by one tick.
	// The deterministic boundary test lives in audit_boundary_default_test.go.
	req := httptest.NewRequest(http.MethodGet, "/v1/audit/events?limit=10", nil)
	req.Header.Set("X-Tenant-ID", tenant.String())
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("audit list = %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Events []struct {
			Kind   string         `json:"kind"`
			Action string         `json:"action"`
			Detail map[string]any `json:"detail"`
		} `json:"events"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode audit list: %v", err)
	}
	if len(body.Events) != 1 || body.Events[0].Kind != "session" || body.Events[0].Action != store.AuthEventSessionFrozen {
		t.Fatalf("audit events = %+v", body.Events)
	}
	if body.Events[0].Detail["reason"] != "audit-visible" {
		t.Fatalf("audit detail = %+v", body.Events[0].Detail)
	}
}

func TestFreezePublishesSessionsIdentityEvent(t *testing.T) {
	api, _, tenant, session, _, _ := newFreezeAPI(t, access.ScopeOwn)
	sub, err := api.identityEvents.Subscribe(tenant)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()

	if rec := sendFreezeRequest(t, api, tenant, session, "freeze", "realtime"); rec.Code != http.StatusOK {
		t.Fatalf("freeze = %d %s", rec.Code, rec.Body.String())
	}
	select {
	case event := <-sub.Events():
		if event.Kind != IdentityEventSessions {
			t.Fatalf("identity event = %q, want %q", event.Kind, IdentityEventSessions)
		}
	case <-time.After(time.Second):
		t.Fatal("freeze did not publish a sessions identity event")
	}

	if rec := sendFreezeRequest(t, api, tenant, session, "unfreeze", "realtime"); rec.Code != http.StatusOK {
		t.Fatalf("unfreeze = %d %s", rec.Code, rec.Body.String())
	}
	select {
	case event := <-sub.Events():
		if event.Kind != IdentityEventSessions {
			t.Fatalf("unfreeze identity event = %q, want %q", event.Kind, IdentityEventSessions)
		}
	case <-time.After(time.Second):
		t.Fatal("unfreeze did not publish a sessions identity event")
	}
}

func TestFreezeRequiresOwnerRelation(t *testing.T) {
	api, st, tenant, session, _, accessFake := newFreezeAPI(t, access.ScopeAll)
	accessFake.principal.AccountID = uuid.New() // tenant-scoped key, but no owner tuple
	rec := sendFreezeRequest(t, api, tenant, session, "freeze", "not my session")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-owner freeze = %d %s", rec.Code, rec.Body.String())
	}
	if body := decodeFreezeBody(t, rec); body["code"] != "freeze_authority_insufficient" {
		t.Fatalf("non-owner body = %v", body)
	}
	state, _ := st.ReadSessionWriteState(context.Background(), tenant, session)
	if state.Frozen() {
		t.Fatal("non-owner freeze changed the session")
	}
	if events, _ := st.LoadEvents(context.Background(), tenant, session, 0, 10); len(events) != 0 {
		t.Fatalf("non-owner freeze wrote events: %d", len(events))
	}
}

func TestSessionWriteDoesNotImplyFreeze(t *testing.T) {
	api, _, tenant, session, _, accessFake := newFreezeAPI(t, access.ScopeOwn)
	accessFake.decisions = map[string]access.Decision{
		access.KeySessionWrite:  {Allow: true, Key: access.KeySessionWrite, Scope: access.ScopeAll},
		access.KeySessionFreeze: {Allow: false, Key: access.KeySessionFreeze, Reason: access.ReasonMissingGrant},
	}
	rec := sendFreezeRequest(t, api, tenant, session, "freeze", "write-only caller")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("session.write-only freeze = %d %s", rec.Code, rec.Body.String())
	}
}

func TestUnfreezeRequiresEqualOrWiderScope(t *testing.T) {
	api, st, tenant, session, _, accessFake := newFreezeAPI(t, access.ScopeAll)
	if rec := sendFreezeRequest(t, api, tenant, session, "freeze", "admin lock"); rec.Code != http.StatusOK {
		t.Fatalf("freeze = %d %s", rec.Code, rec.Body.String())
	}
	accessFake.decisions[access.KeySessionFreeze] = access.Decision{
		Allow: true, Key: access.KeySessionFreeze, Scope: access.ScopeOwn,
	}
	rec := sendFreezeRequest(t, api, tenant, session, "unfreeze", "lower scope")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("lower-scope unfreeze = %d %s", rec.Code, rec.Body.String())
	}
	if body := decodeFreezeBody(t, rec); body["code"] != "freeze_authority_insufficient" {
		t.Fatalf("lower-scope body = %v", body)
	}
	state, _ := st.ReadSessionWriteState(context.Background(), tenant, session)
	if !state.Frozen() {
		t.Fatal("lower-scope unfreeze cleared the lock")
	}
	events, _ := st.LoadEvents(context.Background(), tenant, session, 0, 10)
	if len(events) != 1 {
		t.Fatalf("lower-scope unfreeze wrote an event: %d", len(events))
	}

	// Same scope is allowed, and another owner-relation principal at the same
	// scope can recover the session.
	accessFake.decisions[access.KeySessionFreeze] = access.Decision{
		Allow: true, Key: access.KeySessionFreeze, Scope: access.ScopeAll,
	}
	if rec := sendFreezeRequest(t, api, tenant, session, "unfreeze", "same scope"); rec.Code != http.StatusOK {
		t.Fatalf("same-scope unfreeze = %d %s", rec.Code, rec.Body.String())
	}
}

func TestFreezeReasonRequired(t *testing.T) {
	api, st, tenant, session, _, _ := newFreezeAPI(t, access.ScopeOwn)
	rec := sendFreezeRequest(t, api, tenant, session, "freeze", "   ")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("blank reason = %d %s", rec.Code, rec.Body.String())
	}
	if events, _ := st.LoadEvents(context.Background(), tenant, session, 0, 10); len(events) != 0 {
		t.Fatalf("blank reason wrote events: %d", len(events))
	}
}

func TestFreezeArchivedSessionAllowed(t *testing.T) {
	api, st, tenant, session, _, _ := newFreezeAPI(t, access.ScopeOwn)
	if found, err := st.ArchiveSession(context.Background(), tenant, session); err != nil || !found {
		t.Fatalf("archive: found=%v err=%v", found, err)
	}
	if rec := sendFreezeRequest(t, api, tenant, session, "freeze", "archive then freeze"); rec.Code != http.StatusOK {
		t.Fatalf("freeze archived = %d %s", rec.Code, rec.Body.String())
	}
	state, _ := st.ReadSessionWriteState(context.Background(), tenant, session)
	if !state.Archived || !state.Frozen() {
		t.Fatalf("archived+frozen state = %+v", state)
	}
	// Freeze does not clear the archive, and archive's write denial still wins.
	rec := sendFreezeRequest(t, api, tenant, session, "unfreeze", "unfreeze archived")
	if rec.Code != http.StatusOK {
		t.Fatalf("unfreeze archived = %d %s", rec.Code, rec.Body.String())
	}
	state, _ = st.ReadSessionWriteState(context.Background(), tenant, session)
	if !state.Archived || state.Frozen() {
		t.Fatalf("state after unfreeze = %+v", state)
	}
}

// TestFreezeDoesNotCancelPendingWork pins 5.2: freeze leaves the open approval
// and pending input untouched (no timeout/cancel path fires), and an answer is
// refused by the same guard rather than cancelling the question.
func TestFreezeDoesNotCancelPendingWork(t *testing.T) {
	api, st, tenant, session, _, _ := newFreezeAPI(t, access.ScopeOwn)
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{Logger: testLogger()})
	api.cfg.Decisions = broker
	if _, err := st.AppendEvent(context.Background(), tenant, session, store.EventUserMessage,
		map[string]any{"requestId": "pending", "text": "queued work"}); err != nil {
		t.Fatal(err)
	}
	opened, created, err := broker.Open(context.Background(), harnessext.OpenDecisionRequest{
		TenantID: tenant, SessionID: session, RequestID: "approval",
		Kind: "approve", Prompt: "continue?",
		Options: []harnessext.DecisionOption{{ID: "yes", Label: "继续"}, {ID: "no", Label: "取消"}},
		Timeout: time.Hour,
	})
	if err != nil || !created {
		t.Fatalf("open decision: created=%v err=%v", created, err)
	}
	if rec := sendFreezeRequest(t, api, tenant, session, "freeze", "retain work"); rec.Code != http.StatusOK {
		t.Fatalf("freeze = %d %s", rec.Code, rec.Body.String())
	}
	// The decision is still open (freeze fired no timeout/cancel path).
	pending, found := broker.Get(context.Background(), tenant, session, uuid.MustParse(opened.DecisionID))
	if !found || pending.Status != harnessext.DecisionOpen {
		t.Fatalf("decision after freeze = %+v found=%v", pending, found)
	}
	// Answering it is refused by the guard, and the decision stays open.
	req := httptest.NewRequest(http.MethodPost,
		"/v1/sessions/"+session.String()+"/decisions/"+opened.DecisionID, strings.NewReader(`{"optionId":"yes"}`))
	req.Header.Set("X-Tenant-ID", tenant.String())
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict || decodeFreezeBody(t, rec)["code"] != codeSessionFrozen {
		t.Fatalf("answer while frozen = %d %s", rec.Code, rec.Body.String())
	}
	after, _ := broker.Get(context.Background(), tenant, session, uuid.MustParse(opened.DecisionID))
	if after.Status != harnessext.DecisionOpen {
		t.Fatalf("refused answer changed the decision: %+v", after)
	}
	// The pending input is still in the server projection.
	view, err := st.PendingInputs(context.Background(), tenant, session)
	if err != nil || len(view.PendingInputs) != 1 || view.PendingInputs[0].RequestID != "pending" {
		t.Fatalf("pending inputs after freeze = %+v err=%v", view, err)
	}
}
