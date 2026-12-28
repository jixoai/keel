package harnessapi

// Dynamic trigger CRUD over HTTP (change keel-trigger-crud): the contract the
// omni-v2 BFF maps its schedule document onto. The cases pin the status codes
// (201/200/204/400/403/404/409), the closed request shapes, tenant isolation,
// the read-only rule for plugin-owned registrations, and that a patched
// trigger fires with its new prompt.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accessgate"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/policyconsent"
)

// crudStarter records every turn request so a test can assert which prompt a
// fire used.
type crudStarter struct {
	mu     sync.Mutex
	starts []harnessext.StartTurnRequest
}

func (s *crudStarter) StartTurn(_ context.Context, req harnessext.StartTurnRequest) (harnessext.StartTurnResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.starts = append(s.starts, req)
	return harnessext.StartTurnResult{
		TenantID: req.TenantID, SessionID: req.SessionID, Seq: int64(len(s.starts)), RequestID: req.RequestID,
	}, nil
}

func (s *crudStarter) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.starts)
}

func (s *crudStarter) lastText() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.starts) == 0 {
		return ""
	}
	return s.starts[len(s.starts)-1].Text
}

// crudEnv is one wired API + engine with the permission-free access seam (the
// gate itself is exercised by internal/accessgate; here the handler's own
// refusals and the engine's typed errors are under test).
type crudEnv struct {
	server  *httptest.Server
	engine  *harnessext.TriggerEngine
	starter *crudStarter
}

func newCRUDEnv(t *testing.T) *crudEnv {
	t.Helper()
	starter := &crudStarter{}
	engine := harnessext.NewTriggerEngine(harnessext.TriggerEngineOptions{
		Starter: starter, Logger: testLogger(),
		Bots: triggerBotFixture{}, Ownership: triggerBotFixture{},
	})
	server := httptest.NewServer(New(Config{
		Triggers: engine, Access: permitAllAccess(), Logger: testLogger(),
	}))
	t.Cleanup(func() {
		server.Close()
		engine.Close()
	})
	return &crudEnv{server: server, engine: engine, starter: starter}
}

type triggerEnvelope struct {
	Trigger harnessext.TriggerStatus `json:"trigger"`
}

// postTrigger issues the create call and decodes the envelope.
func (e *crudEnv) postTrigger(t *testing.T, tenant uuid.UUID, body any) (int, triggerEnvelope) {
	t.Helper()
	var out triggerEnvelope
	code := doJSON(t, e.server.Client(), http.MethodPost, e.server.URL+"/v1/triggers", tenant, body, &out)
	return code, out
}

func TestTriggerCRUDCreateGetPatchDelete(t *testing.T) {
	env := newCRUDEnv(t)
	tenant := uuid.New()

	code, created := env.postTrigger(t, tenant, map[string]any{
		"id": "bff.nightly", "kind": "cron", "schedule": "0 3 * * *",
		"prompt": "summarize yesterday", "botId": "bot-1", "enabled": true,
		// A caller-supplied tenant/owner must be ignored, not honored.
		"tenantId": uuid.New().String(), "owner": "plugin:x",
	})
	if code != http.StatusCreated {
		t.Fatalf("create = %d, want 201", code)
	}
	if created.Trigger.ID != "bff.nightly" || created.Trigger.TenantID != tenant.String() ||
		created.Trigger.Owner != TriggerCRUDOwner || created.Trigger.BotID != "bot-1" {
		t.Fatalf("created trigger = %+v", created.Trigger)
	}

	var fetched triggerEnvelope
	if code := doJSON(t, env.server.Client(), http.MethodGet,
		env.server.URL+"/v1/triggers/bff.nightly", tenant, nil, &fetched); code != http.StatusOK {
		t.Fatalf("get = %d, want 200", code)
	}
	if fetched.Trigger.Prompt != "summarize yesterday" || fetched.Trigger.Schedule != "0 3 * * *" {
		t.Fatalf("fetched trigger = %+v", fetched.Trigger)
	}

	// PATCH: only the named fields move; everything else is preserved.
	var patched triggerEnvelope
	enabledOff, prompt := false, "summarize the week"
	if code := doJSON(t, env.server.Client(), http.MethodPatch,
		env.server.URL+"/v1/triggers/bff.nightly", tenant,
		map[string]any{"enabled": enabledOff, "prompt": prompt, "maxConcurrent": 3}, &patched); code != http.StatusOK {
		t.Fatalf("patch = %d, want 200", code)
	}
	if patched.Trigger.Enabled || patched.Trigger.Prompt != prompt || patched.Trigger.MaxConcurrent != 3 {
		t.Fatalf("patched trigger = %+v", patched.Trigger)
	}
	if patched.Trigger.Schedule != "0 3 * * *" || patched.Trigger.BotID != "bot-1" ||
		patched.Trigger.Owner != TriggerCRUDOwner || patched.Trigger.TenantID != tenant.String() {
		t.Fatalf("patch changed fields the body did not name: %+v", patched.Trigger)
	}

	if code := doJSON(t, env.server.Client(), http.MethodDelete,
		env.server.URL+"/v1/triggers/bff.nightly", tenant, nil, nil); code != http.StatusNoContent {
		t.Fatalf("delete = %d, want 204", code)
	}
	if code := doJSON(t, env.server.Client(), http.MethodGet,
		env.server.URL+"/v1/triggers/bff.nightly", tenant, nil, nil); code != http.StatusNotFound {
		t.Fatalf("get after delete = %d, want 404", code)
	}
	if code := doJSON(t, env.server.Client(), http.MethodDelete,
		env.server.URL+"/v1/triggers/bff.nightly", tenant, nil, nil); code != http.StatusNotFound {
		t.Fatalf("second delete = %d, want 404", code)
	}
}

func TestTriggerCRUDRejectsUnknownAndMissingFields(t *testing.T) {
	env := newCRUDEnv(t)
	tenant := uuid.New()
	if code, _ := env.postTrigger(t, tenant, map[string]any{
		"id": "crud.unknown", "kind": "webhook", "prompt": "p", "botId": "bot-1",
		"bogusField": true,
	}); code != http.StatusBadRequest {
		t.Fatalf("unknown create field = %d, want 400", code)
	}
	// Each required field is required by the engine; the wire layer must not
	// paper over one (the BFF depends on a deterministic 400).
	for _, body := range []map[string]any{
		{"kind": "webhook", "prompt": "p", "botId": "bot-1"},
		{"id": "crud.noKind", "prompt": "p", "botId": "bot-1"},
		{"id": "crud.noPrompt", "kind": "webhook", "botId": "bot-1"},
		{"id": "crud.noBot", "kind": "webhook", "prompt": "p"},
		{"id": "crud.badKind", "kind": "weekly", "prompt": "p", "botId": "bot-1"},
		{"id": "crud.badSchedule", "kind": "cron", "schedule": "every day", "prompt": "p", "botId": "bot-1"},
	} {
		if code, _ := env.postTrigger(t, tenant, body); code != http.StatusBadRequest {
			t.Fatalf("create %v = %d, want 400", body, code)
		}
	}
	// An id that is not a safe path segment is refused (it would otherwise be
	// percent-decoded into a different trigger).
	if code, _ := env.postTrigger(t, tenant, map[string]any{
		"id": "bad id/with slash", "kind": "webhook", "prompt": "p", "botId": "bot-1",
	}); code != http.StatusBadRequest {
		t.Fatalf("unsafe id = %d, want 400", code)
	}

	if code, _ := env.postTrigger(t, tenant, map[string]any{
		"id": "crud.patchbase", "kind": "webhook", "prompt": "p", "botId": "bot-1",
	}); code != http.StatusCreated {
		t.Fatalf("patch fixture create = %d, want 201", code)
	}
	// PATCH: an unknown field, an empty body and a bad value are all 400.
	for _, probe := range []struct {
		name string
		body any
	}{
		{"unknown field", map[string]any{"prompt": "p", "tenantId": tenant.String()}},
		{"empty body", map[string]any{}},
		{"bad schedule", map[string]any{"schedule": "not-a-duration"}},
		{"blank prompt", map[string]any{"prompt": "   "}},
		{"concurrency over cap", map[string]any{"maxConcurrent": 4096}},
		{"negative attempts", map[string]any{"maxAttempts": -1}},
	} {
		code := doJSON(t, env.server.Client(), http.MethodPatch,
			env.server.URL+"/v1/triggers/crud.patchbase", tenant, probe.body, nil)
		if code != http.StatusBadRequest {
			t.Fatalf("patch %s = %d, want 400", probe.name, code)
		}
	}
}

func TestTriggerCRUDDuplicateIsConflict(t *testing.T) {
	env := newCRUDEnv(t)
	tenant := uuid.New()
	body := map[string]any{
		"id": "crud.dup", "kind": "webhook", "prompt": "p", "botId": "bot-1",
	}
	if code, _ := env.postTrigger(t, tenant, body); code != http.StatusCreated {
		t.Fatalf("first create = %d, want 201", code)
	}
	if code, _ := env.postTrigger(t, tenant, body); code != http.StatusConflict {
		t.Fatalf("duplicate create = %d, want 409", code)
	}
	// The original registration survived the refused duplicate.
	var fetched triggerEnvelope
	if code := doJSON(t, env.server.Client(), http.MethodGet,
		env.server.URL+"/v1/triggers/crud.dup", tenant, nil, &fetched); code != http.StatusOK ||
		fetched.Trigger.Owner != TriggerCRUDOwner {
		t.Fatalf("original after conflict = %d %+v", code, fetched.Trigger)
	}
}

func TestTriggerCRUDTenantIsolation(t *testing.T) {
	env := newCRUDEnv(t)
	tenantA, tenantB := uuid.New(), uuid.New()
	if code, _ := env.postTrigger(t, tenantA, map[string]any{
		"id": "tenant.a", "kind": "webhook", "prompt": "a only", "botId": "bot-1",
	}); code != http.StatusCreated {
		t.Fatalf("create in A = %d", code)
	}
	// B cannot read, patch or delete A's trigger; all three are the same 404.
	if code := doJSON(t, env.server.Client(), http.MethodGet,
		env.server.URL+"/v1/triggers/tenant.a", tenantB, nil, nil); code != http.StatusNotFound {
		t.Fatalf("foreign get = %d, want 404", code)
	}
	if code := doJSON(t, env.server.Client(), http.MethodPatch,
		env.server.URL+"/v1/triggers/tenant.a", tenantB, map[string]any{"prompt": "hijack"}, nil); code != http.StatusNotFound {
		t.Fatalf("foreign patch = %d, want 404", code)
	}
	if code := doJSON(t, env.server.Client(), http.MethodDelete,
		env.server.URL+"/v1/triggers/tenant.a", tenantB, nil, nil); code != http.StatusNotFound {
		t.Fatalf("foreign delete = %d, want 404", code)
	}
	// B's own list is empty and A's list still has the trigger with its prompt.
	var listA, listB struct {
		Triggers []harnessext.TriggerStatus `json:"triggers"`
	}
	if code := doJSON(t, env.server.Client(), http.MethodGet, env.server.URL+"/v1/triggers", tenantA, nil, &listA); code != http.StatusOK || len(listA.Triggers) != 1 {
		t.Fatalf("tenant A list = %d %+v", code, listA)
	}
	if code := doJSON(t, env.server.Client(), http.MethodGet, env.server.URL+"/v1/triggers", tenantB, nil, &listB); code != http.StatusOK || len(listB.Triggers) != 0 {
		t.Fatalf("tenant B list = %d %+v", code, listB)
	}
	if listA.Triggers[0].Prompt != "a only" {
		t.Fatalf("tenant A trigger was altered: %+v", listA.Triggers[0])
	}
}

func TestTriggerCRUDPluginOwnedIsReadOnly(t *testing.T) {
	env := newCRUDEnv(t)
	tenant := uuid.New()
	// A plugin activation registers its own trigger directly on the engine.
	if _, err := env.engine.RegisterContext(context.Background(), harnessext.TriggerSpec{
		ID: "keel.plugin.ping", Kind: harnessext.TriggerWebhook, Prompt: "plugin prompt",
		BotID: "bot-1", TenantID: tenant.String(), Enabled: true, Owner: "keel.example",
	}); err != nil {
		t.Fatal(err)
	}
	// It is visible (GET works), but PATCH/DELETE are refused as read-only.
	var fetched triggerEnvelope
	if code := doJSON(t, env.server.Client(), http.MethodGet,
		env.server.URL+"/v1/triggers/keel.plugin.ping", tenant, nil, &fetched); code != http.StatusOK {
		t.Fatalf("plugin trigger get = %d, want 200", code)
	}
	code := doJSON(t, env.server.Client(), http.MethodPatch,
		env.server.URL+"/v1/triggers/keel.plugin.ping", tenant, map[string]any{"prompt": "stolen"}, nil)
	if code != http.StatusForbidden {
		t.Fatalf("plugin patch = %d, want 403", code)
	}
	code = doJSON(t, env.server.Client(), http.MethodDelete,
		env.server.URL+"/v1/triggers/keel.plugin.ping", tenant, nil, nil)
	if code != http.StatusForbidden {
		t.Fatalf("plugin delete = %d, want 403", code)
	}
	if status, found := env.engine.GetForTenant("keel.plugin.ping", tenant); !found || status.Prompt != "plugin prompt" {
		t.Fatalf("refused writes altered the plugin trigger: %+v found=%v", status, found)
	}
}

// gateAccess is the minimal accessgate.Access seam for the permission test:
// the caller holds exactly the grants in `grants`, and Denied is counted.
type gateAccess struct {
	tenant   uuid.UUID
	grants   access.Grants
	denials  []access.Decision
	resource access.Resource
}

func (g *gateAccess) Principal(context.Context, uuid.UUID) (access.Principal, error) {
	return access.Principal{TenantID: g.tenant, AccountID: uuid.New()}, nil
}

func (g *gateAccess) Authorize(_ context.Context, _ access.Principal, key string, resource access.Resource) (access.Decision, error) {
	g.resource = resource
	if scope, held := g.grants.ScopeOf(key); held {
		return access.Decision{Allow: true, Reason: access.ReasonAllow, Key: key, Scope: scope}, nil
	}
	return access.Decision{Allow: false, Reason: access.ReasonMissingGrant, Key: key}, nil
}

func (g *gateAccess) Effective(context.Context, access.Principal) (access.Grants, error) {
	return g.grants, nil
}

func (g *gateAccess) Visible(_ context.Context, _ access.Principal, key, _ string, candidates []string) (access.VisibleResult, error) {
	if scope, held := g.grants.ScopeOf(key); held {
		return access.VisibleResult{
			IDs: candidates, Scope: scope,
			Decision: access.Decision{Allow: true, Reason: access.ReasonAllow, Key: key, Scope: scope},
		}, nil
	}
	return access.VisibleResult{Decision: access.Decision{Allow: false, Reason: access.ReasonMissingGrant, Key: key}}, nil
}

func (g *gateAccess) Denied(_ context.Context, _ access.Principal, decision access.Decision, _ access.Resource) {
	g.denials = append(g.denials, decision)
}

// TestTriggerCRUDWritePermissionDenied runs the real route matrix in front of
// the API: a caller holding only trigger.read can list and read, and every
// write (POST/PATCH/DELETE/fire) is refused by the gate with 403 before the
// handler runs. A caller holding trigger.manage can do both.
func TestTriggerCRUDWritePermissionDenied(t *testing.T) {
	engine := harnessext.NewTriggerEngine(harnessext.TriggerEngineOptions{
		Starter: &crudStarter{}, Logger: testLogger(),
		Bots: triggerBotFixture{}, Ownership: triggerBotFixture{},
	})
	defer engine.Close()
	tenant := uuid.New()
	api := New(Config{Triggers: engine, Access: permitAllAccess(), Logger: testLogger()})

	readerSeam := &gateAccess{tenant: tenant, grants: access.Grants{access.KeyTriggerRead: access.ScopeTenant}}
	writerSeam := &gateAccess{tenant: tenant, grants: access.Grants{
		access.KeyTriggerRead: access.ScopeTenant, access.KeyTriggerManage: access.ScopeTenant,
	}}
	// Seed one registration directly: the reader must be able to read it.
	if _, err := engine.RegisterContext(context.Background(), harnessext.TriggerSpec{
		ID: "gate.seeded", Kind: harnessext.TriggerWebhook, Prompt: "p",
		BotID: "bot-1", TenantID: tenant.String(), Enabled: true, Owner: TriggerCRUDOwner,
	}); err != nil {
		t.Fatal(err)
	}

	for _, probe := range []struct {
		name   string
		seam   *gateAccess
		method string
		path   string
		body   any
		want   int
	}{
		{"reader list", readerSeam, http.MethodGet, "/v1/triggers", nil, http.StatusOK},
		{"reader get", readerSeam, http.MethodGet, "/v1/triggers/gate.seeded", nil, http.StatusOK},
		{"reader create", readerSeam, http.MethodPost, "/v1/triggers",
			map[string]any{"id": "gate.denied", "kind": "webhook", "prompt": "p", "botId": "bot-1"}, http.StatusForbidden},
		{"reader patch", readerSeam, http.MethodPatch, "/v1/triggers/gate.seeded",
			map[string]any{"prompt": "no"}, http.StatusForbidden},
		{"reader delete", readerSeam, http.MethodDelete, "/v1/triggers/gate.seeded", nil, http.StatusForbidden},
		{"reader fire", readerSeam, http.MethodPost, "/v1/triggers/gate.seeded/fire",
			map[string]any{"idempotencyKey": "gated"}, http.StatusForbidden},
	} {
		gate := accessgate.New(probe.seam, api, testLogger())
		server := httptest.NewServer(gate)
		request := httptest.NewRequest(probe.method, probe.path, nil)
		request.Header.Set("X-Tenant-ID", tenant.String())
		if probe.body != nil {
			raw, err := json.Marshal(probe.body)
			if err != nil {
				t.Fatal(err)
			}
			request = httptest.NewRequest(probe.method, probe.path, strings.NewReader(string(raw)))
			request.Header.Set("X-Tenant-ID", tenant.String())
			request.Header.Set("Content-Type", "application/json")
		}
		recorder := httptest.NewRecorder()
		server.Config.Handler.ServeHTTP(recorder, request)
		server.Close()
		if recorder.Code != probe.want {
			t.Fatalf("%s: %d, want %d (body %s)", probe.name, recorder.Code, probe.want, recorder.Body.String())
		}
		if probe.want == http.StatusForbidden && len(probe.seam.denials) == 0 {
			t.Fatalf("%s: gate refused without a Denied audit", probe.name)
		}
	}
	// The refused writes changed nothing; the manage holder can then delete.
	if status, found := engine.GetForTenant("gate.seeded", tenant); !found || status.Prompt != "p" {
		t.Fatalf("refused writes altered the trigger: %+v found=%v", status, found)
	}
	gate := accessgate.New(writerSeam, api, testLogger())
	server := httptest.NewServer(gate)
	request, err := http.NewRequest(http.MethodDelete, server.URL+"/v1/triggers/gate.seeded", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Tenant-ID", tenant.String())
	res, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	server.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("manage holder delete = %d, want 204", res.StatusCode)
	}
	if _, found := engine.GetForTenant("gate.seeded", tenant); found {
		t.Fatal("the authorized delete did not remove the trigger")
	}
}

func TestTriggerFireAfterPatchUsesNewPrompt(t *testing.T) {
	env := newCRUDEnv(t)
	tenant := uuid.New()
	if code, _ := env.postTrigger(t, tenant, map[string]any{
		"id": "bff.fire", "kind": "webhook", "prompt": "first prompt",
		"botId": "bot-1", "enabled": true,
	}); code != http.StatusCreated {
		t.Fatalf("create = %d", code)
	}
	// Disabled until the PATCH, so the first state is observable.
	if code := doJSON(t, env.server.Client(), http.MethodPatch,
		env.server.URL+"/v1/triggers/bff.fire", tenant,
		map[string]any{"prompt": "patched prompt", "enabled": true}, nil); code != http.StatusOK {
		t.Fatalf("patch = %d", code)
	}
	var fired struct {
		Result harnessext.FireResult `json:"result"`
	}
	if code := doJSON(t, env.server.Client(), http.MethodPost,
		env.server.URL+"/v1/triggers/bff.fire/fire", tenant,
		map[string]any{"idempotencyKey": "after-patch"}, &fired); code != http.StatusOK {
		t.Fatalf("fire = %d", code)
	}
	if fired.Result.Status != "fired" {
		t.Fatalf("fire result = %+v", fired.Result)
	}
	if env.starter.lastText() != "patched prompt" {
		t.Fatalf("fire used %q, want the patched prompt", env.starter.lastText())
	}
	// The fire also runs as the Bot the trigger names, exactly like a
	// pre-existing trigger.
	if fired.Result.BotID != "bot-1" {
		t.Fatalf("fire bot = %q, want bot-1", fired.Result.BotID)
	}
}

func TestTriggerCRUDDisabledFireIsConflict(t *testing.T) {
	env := newCRUDEnv(t)
	tenant := uuid.New()
	if code, _ := env.postTrigger(t, tenant, map[string]any{
		"id": "bff.paused", "kind": "webhook", "prompt": "p", "botId": "bot-1",
	}); code != http.StatusCreated {
		t.Fatalf("create = %d", code)
	}
	// Disable it; a manual fire is a 409 (exists but cannot run), not a 404.
	if code := doJSON(t, env.server.Client(), http.MethodPatch,
		env.server.URL+"/v1/triggers/bff.paused", tenant, map[string]any{"enabled": false}, nil); code != http.StatusOK {
		t.Fatalf("pause = %d", code)
	}
	if code := doJSON(t, env.server.Client(), http.MethodPost,
		env.server.URL+"/v1/triggers/bff.paused/fire", tenant,
		map[string]any{"idempotencyKey": "paused"}, nil); code != http.StatusConflict {
		t.Fatalf("fire while disabled = %d, want 409", code)
	}
	// Re-enable through the same surface and the fire works.
	if code := doJSON(t, env.server.Client(), http.MethodPatch,
		env.server.URL+"/v1/triggers/bff.paused", tenant, map[string]any{"enabled": true}, nil); code != http.StatusOK {
		t.Fatalf("resume = %d", code)
	}
	if code := doJSON(t, env.server.Client(), http.MethodPost,
		env.server.URL+"/v1/triggers/bff.paused/fire", tenant,
		map[string]any{"idempotencyKey": "resumed"}, nil); code != http.StatusOK {
		t.Fatalf("fire after resume = %d, want 200", code)
	}
}

func TestTriggerCRUDListStillWorksAndNeverLeaksSecret(t *testing.T) {
	env := newCRUDEnv(t)
	tenant := uuid.New()
	// WebhookSecretEnv is public (the name); the resolved value must never
	// appear in any answer. The engine resolves it from the environment, so a
	// variable that is not set leaves the trigger fail-closed.
	t.Setenv("KEEL_TEST_TRIGGER_SECRET_UNSET", "")
	if code, _ := env.postTrigger(t, tenant, map[string]any{
		"id": "bff.secret", "kind": "webhook", "prompt": "p", "botId": "bot-1",
		"webhookSecretEnv": "KEEL_TEST_TRIGGER_SECRET_UNSET",
	}); code != http.StatusCreated {
		t.Fatalf("create = %d", code)
	}
	raw := getRaw(t, env.server.Client(), env.server.URL+"/v1/triggers", tenant)
	for _, marker := range []string{"webhookSecret\"", "WebhookSecret"} {
		if strings.Contains(raw, marker) {
			t.Fatalf("GET /v1/triggers serialized a secret field (%q): %s", marker, raw)
		}
	}
	var list struct {
		Triggers []harnessext.TriggerStatus `json:"triggers"`
	}
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		t.Fatalf("decode list: %v body=%s", err, raw)
	}
	if len(list.Triggers) != 1 || list.Triggers[0].WebhookConfigured {
		t.Fatalf("list = %+v", list.Triggers)
	}
	if code := doJSON(t, env.server.Client(), http.MethodGet,
		env.server.URL+"/v1/triggers/bff.secret", tenant, nil, nil); code != http.StatusOK {
		t.Fatalf("get = %d", code)
	}
}

// getRaw returns the raw body of a GET so a test can scan for leaked fields.
func getRaw(t *testing.T, client *http.Client, url string, tenant uuid.UUID) string {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Tenant-ID", tenant.String())
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: %d %s", url, res.StatusCode, raw)
	}
	return string(raw)
}

// TestTriggerReservedApprovalSessionsRefused pins A-NEW-2 at the HTTP surface:
// trigger create and fire refuse the derived policy-approval and plugin-approval
// session namespaces (400) before any ownership row or turn is written.
func TestTriggerReservedApprovalSessionsRefused(t *testing.T) {
	env := newCRUDEnv(t)
	tenant := uuid.New()
	for _, tc := range []struct {
		name      string
		sessionID uuid.UUID
	}{
		{"policy approval session", policyconsent.Session(tenant)},
		{"plugin approval session", harnessext.PluginApprovalSessionID(tenant)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, _ := env.postTrigger(t, tenant, map[string]any{
				"id":   "reserved." + strings.ReplaceAll(tc.name, " ", "."),
				"kind": "webhook", "prompt": "p", "botId": "bot-1",
				"sessionId": tc.sessionID.String(),
			})
			if code != http.StatusBadRequest {
				t.Fatalf("create with reserved sessionId = %d, want 400", code)
			}
		})
	}
	// Defense in depth: a registration made directly through the engine before
	// a guard (or by plugin boot code) cannot fire into the reserved namespace.
	if _, err := env.engine.RegisterContext(context.Background(), harnessext.TriggerSpec{
		ID: "reserved.fire.probe", Kind: harnessext.TriggerWebhook, Prompt: "p",
		BotID: "bot-1", TenantID: tenant.String(), Enabled: true,
		SessionID: policyconsent.Session(tenant).String(),
	}); err != nil {
		t.Fatal(err)
	}
	code := doJSON(t, env.server.Client(), http.MethodPost,
		env.server.URL+"/v1/triggers/reserved.fire.probe/fire", tenant,
		map[string]any{"idempotencyKey": "reserved-fire"}, nil)
	if code != http.StatusBadRequest {
		t.Fatalf("fire into reserved session = %d, want 400", code)
	}
	if env.starter.count() != 0 {
		t.Fatalf("refused triggers started %d turn(s), want 0", env.starter.count())
	}
}
