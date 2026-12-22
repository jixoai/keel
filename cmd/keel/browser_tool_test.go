package main

// S3 tests for the model-facing browser tool backend (change
// keel-model-browser-tool): surface/contract, denial, default binding and
// lease, adapter-unavailable fail-closed, outcomes/evidence/journal, host
// heartbeat renewal and audit rows.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/agenttool"
	"github.com/jixoai/keel/internal/browserport"
	"github.com/jixoai/keel/internal/browserport/browserporttest"
	"github.com/jixoai/keel/internal/toolsurface"
)

// --- test seams ---

type browserTestAccess struct {
	mu        sync.Mutex
	principal access.Principal
	err       error
	// track every principal lookup (missing run scope / principal refusals
	// must not consult it for invalid args).
	calls int
}

func (a *browserTestAccess) SessionPrincipal(context.Context, uuid.UUID, uuid.UUID) (access.Principal, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls++
	if a.err != nil {
		return access.Principal{}, a.err
	}
	return a.principal, nil
}

type browserTestFixture struct {
	backend   *browserToolBackend
	tool      agentcore.AgentTool
	mock      *browserport.Mock
	clock     *browserport.Clock
	runtime   *browserPortRuntime
	audit     *browserport.MemoryAudit
	journal   *browserport.Journal
	access    *browserTestAccess
	tenantID  uuid.UUID
	sessionID uuid.UUID
	accountID uuid.UUID
}

func newBrowserTestFixture(t *testing.T, mock bool, humanInterval time.Duration, ttl, maxLifetime time.Duration) *browserTestFixture {
	t.Helper()
	return newBrowserTestFixtureWith(t, mock, humanInterval, ttl, maxLifetime, nil)
}

// newBrowserTestFixtureWith is newBrowserTestFixture with an optional journal
// builder (nil journal, failing store) for the fail-closed withholding tests.
func newBrowserTestFixtureWith(t *testing.T, mock bool, humanInterval time.Duration, ttl, maxLifetime time.Duration, journalFn func(*browserport.Auditor) (*browserport.Journal, error)) *browserTestFixture {
	t.Helper()
	tenantID := uuid.MustParse(callbackTestTenant)
	sessionID := uuid.MustParse(callbackTestSession)
	accountID := uuid.MustParse(callbackTestAccount)
	clock := browserport.NewClock(browserport.DefaultMockTime)
	cfg := browserport.DefaultMockConfig()
	cfg.Clock = clock
	if ttl > 0 {
		cfg.TTL = ttl
	}
	if maxLifetime > 0 {
		cfg.MaxLifetime = maxLifetime
	}
	// The canonical default binding derives refs from the trusted principal;
	// the mock's default fixture uses static refs, so bind the canonical refs.
	cfg.Bindings = []browserport.Binding{{
		TenantID:   tenantID.String(),
		AccountID:  accountID.String(),
		AccountRef: browserport.AccountRef("keel-account:" + accountID.String()),
		ProfileRef: browserport.ProfileRef("keel-profile:" + accountID.String() + ":default"),
	}}
	var adapter browserport.Port = browserport.NewMock(cfg)
	adapterName := "mock"
	mockAdapter := adapter.(*browserport.Mock)
	if !mock {
		adapter = browserPortUnavailable{}
		adapterName = "unavailable"
		mockAdapter = nil
	}
	auditStore := browserport.NewMemoryAudit()
	auditor, err := browserport.NewAuditor(auditStore)
	if err != nil {
		t.Fatalf("auditor: %v", err)
	}
	journal := newMemoryJournalForTest(t, auditor)
	if journalFn != nil {
		journal, err = journalFn(auditor)
		if err != nil {
			t.Fatalf("journal: %v", err)
		}
	}
	runtime, err := newBrowserPortRuntime(browserPortRuntimeOptions{
		Port:                 adapter,
		Audit:                auditor,
		Journal:              journal,
		Adapter:              adapterName,
		HumanRenewalInterval: humanInterval,
		Now:                  clock.Now,
	})
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	t.Cleanup(runtime.Close)
	access := &browserTestAccess{principal: access.Principal{
		TenantID:  tenantID,
		AccountID: accountID,
		BotID:     callbackTestBot,
	}}
	backend := newBrowserToolBackend(browserRuntimeProviderFunc(func() *browserPortRuntime { return runtime }), access, discardLogger())
	fixture := &browserTestFixture{
		backend:   backend,
		tool:      toolsurface.NewBrowserTool(backend),
		mock:      mockAdapter,
		clock:     clock,
		runtime:   runtime,
		audit:     auditStore,
		journal:   journal,
		access:    access,
		tenantID:  tenantID,
		sessionID: sessionID,
		accountID: accountID,
	}
	return fixture
}

func (f *browserTestFixture) context(callID string) context.Context {
	ctx := context.Background()
	ctx = agentcore.WithToolRunScope(ctx, agentcore.ToolRunScope{
		TenantID:  f.tenantID.String(),
		SessionID: f.sessionID.String(),
	})
	if callID != "" {
		ctx = agentcore.WithToolCallID(ctx, callID)
	}
	return ctx
}

func (f *browserTestFixture) call(t *testing.T, callID, args string) agentcore.AgentToolResult {
	t.Helper()
	result, err := f.tool.Execute(f.context(callID), callID, json.RawMessage(args), nil)
	if err != nil {
		t.Fatalf("browser execute %s: %v", args, err)
	}
	return result
}

func browserResultDocument(t *testing.T, result agentcore.AgentToolResult) map[string]any {
	t.Helper()
	document, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("structured content = %#v, want map", result.StructuredContent)
	}
	return document
}

func browserErrorDoc(t *testing.T, result agentcore.AgentToolResult) map[string]any {
	t.Helper()
	document := browserResultDocument(t, result)
	problem, ok := document["error"].(map[string]any)
	if !ok {
		t.Fatalf("structured content = %#v, want an error document", document)
	}
	return problem
}

func TestBrowserToolBackendHappyPathAndProjection(t *testing.T) {
	fixture := newBrowserTestFixture(t, true, time.Hour, 0, 0)
	// open -> leaseId; result carries the fixed tuple and no refs/identity.
	opened := fixture.call(t, "call-open", `{"action":"open","url":"https://mock.example/dashboard"}`)
	if opened.IsError != nil && *opened.IsError {
		t.Fatalf("open failed: %s", agentcore.ContentToText(opened.Content))
	}
	document := browserResultDocument(t, opened)
	if document["outcome"] != "ok" {
		t.Fatalf("open outcome = %v", document["outcome"])
	}
	leaseID, ok := document["leaseId"].(string)
	if !ok || leaseID == "" {
		t.Fatalf("open leaseId = %#v", document["leaseId"])
	}
	if document["url"] != "https://mock.example/dashboard" || document["title"] != "Mock Dashboard" {
		t.Fatalf("open page identity = %v / %v", document["url"], document["title"])
	}
	if _, ok := document["evidence"].(map[string]any); !ok {
		t.Fatalf("open evidence = %#v", document["evidence"])
	}
	// Model projection must never echo identity/refs (top-level or nested).
	assertNoIdentityFields(t, document)

	// Every non-open action requires a lease.
	missing := fixture.call(t, "call-read-missing", `{"action":"read"}`)
	problem := browserErrorDoc(t, missing)
	if problem["code"] != toolsurface.CodeInvalidArguments {
		t.Fatalf("missing lease code = %v", problem["code"])
	}

	// read/snapshot/getState work against the lease; the lease is projected
	// to {leaseId,state,expiresAt} only.
	for _, args := range []string{
		`{"action":"read","leaseId":"` + leaseID + `"}`,
		`{"action":"read","leaseId":"` + leaseID + `","format":"html"}`,
		`{"action":"snapshot","leaseId":"` + leaseID + `"}`,
		`{"action":"getState","leaseId":"` + leaseID + `"}`,
	} {
		result := fixture.call(t, "call-other", args)
		if result.IsError != nil && *result.IsError {
			t.Fatalf("%s failed: %s", args, agentcore.ContentToText(result.Content))
		}
		doc := browserResultDocument(t, result)
		if doc["outcome"] != "ok" {
			t.Fatalf("%s outcome = %v", args, doc["outcome"])
		}
		assertNoIdentityFields(t, doc)
	}
	// getState carries the bounded lease state with no identity.
	stateResult := fixture.call(t, "call-state", `{"action":"getState","leaseId":"`+leaseID+`"}`)
	stateDoc := browserResultDocument(t, stateResult)
	state, _ := stateDoc["state"].(map[string]any)
	lease, _ := state["lease"].(map[string]any)
	for _, forbidden := range []string{"accountRef", "profileRef", "tenantId", "botId", "accountId", "sessionId", "pluginId"} {
		if _, found := lease[forbidden]; found {
			t.Fatalf("state.lease echoes %q: %#v", forbidden, lease)
		}
	}
	if lease["leaseId"] != leaseID || lease["state"] != "active" {
		t.Fatalf("state.lease = %#v", lease)
	}
	if _, ok := lease["expiresAt"]; !ok {
		t.Fatalf("state.lease expiresAt missing: %#v", lease)
	}
	// release closes it.
	released := fixture.call(t, "call-release", `{"action":"release","leaseId":"`+leaseID+`"}`)
	if released.IsError != nil && *released.IsError {
		t.Fatalf("release failed: %s", agentcore.ContentToText(released.Content))
	}
}

func assertNoIdentityFields(t *testing.T, document map[string]any) {
	t.Helper()
	var walk func(any, string)
	walk = func(value any, path string) {
		switch typed := value.(type) {
		case map[string]any:
			for key, child := range typed {
				switch key {
				case "accountRef", "profileRef", "tenantId", "botId", "accountId", "sessionId", "pluginId":
					t.Fatalf("model projection exposes forbidden identity field %q at %s", key, path)
				}
				walk(child, path+"."+key)
			}
		case []any:
			for _, child := range typed {
				walk(child, path+"[]")
			}
		}
	}
	walk(document, "$")
}

// TestBrowserToolInvalidArgumentsRefusedBeforeDispatch pins S3.2: model-supplied
// identity/ref keys and out-of-matrix fields are typed invalid_arguments with no
// principal lookup, no adapter call and no audit row.
func TestBrowserToolInvalidArgumentsRefusedBeforeDispatch(t *testing.T) {
	fixture := newBrowserTestFixture(t, true, time.Hour, 0, 0)
	cases := []string{
		`{"action":"open","url":"https://mock.example/dashboard","accountRef":"keel-account:` + fixture.accountID.String() + `"}`,
		`{"action":"open","url":"https://mock.example/dashboard","profileRef":"keel-profile:` + fixture.accountID.String() + `:default"}`,
		`{"action":"open","url":"https://mock.example/dashboard","tenantId":"` + fixture.tenantID.String() + `"}`,
		`{"action":"open","url":"https://mock.example/dashboard","botId":"bot-1"}`,
		`{"action":"open","url":"https://mock.example/dashboard","accountId":"` + fixture.accountID.String() + `"}`,
		`{"action":"open","url":"https://mock.example/dashboard","sessionId":"` + fixture.sessionID.String() + `"}`,
		`{"action":"open","url":"https://mock.example/dashboard","toolCallId":"call-1"}`,
		`{"action":"open","url":"https://mock.example/dashboard","pluginId":"p"}`,
		`{"action":"open","url":"https://mock.example/dashboard","requestId":"req-1"}`,
		`{"action":"open","url":"https://mock.example/dashboard","authMethod":"password"}`,
		`{"action":"read","url":"https://mock.example/dashboard","leaseId":"lease-1"}`,
	}
	for _, args := range cases {
		fixture.access.calls = 0
		fixture.audit.Reset()
		result := fixture.call(t, "call-bad", args)
		problem := browserErrorDoc(t, result)
		if problem["code"] != toolsurface.CodeInvalidArguments {
			t.Fatalf("%s code = %v, want invalid_arguments", args, problem["code"])
		}
		if result.IsError == nil || !*result.IsError {
			t.Fatalf("%s was not an error result", args)
		}
		if fixture.access.calls != 0 {
			t.Fatalf("%s consulted the principal (%d calls) before argument validation", args, fixture.access.calls)
		}
		if events := fixture.audit.Events(); len(events) != 0 {
			t.Fatalf("%s wrote %d audit rows before dispatch", args, len(events))
		}
	}
	// A path-shaped fileRef is refused before dispatch and never reads a host
	// file.
	fixture.audit.Reset()
	result := fixture.call(t, "call-upload", `{"action":"upload","selector":"#export","fileRef":"/etc/passwd"}`)
	if browserErrorDoc(t, result)["code"] != toolsurface.CodeInvalidArguments {
		t.Fatalf("host-path fileRef not refused: %v", result.StructuredContent)
	}
	if events := fixture.audit.Events(); len(events) != 0 {
		t.Fatalf("host-path upload wrote %d audit rows", len(events))
	}
}

// TestBrowserToolMissingExecutionContextFailsClosed pins the trusted context
// refusals: missing run scope, invalid ids, missing principal, non-Bot principal.
func TestBrowserToolMissingExecutionContextFailsClosed(t *testing.T) {
	fixture := newBrowserTestFixture(t, true, time.Hour, 0, 0)
	// Missing run scope -> run_scope_missing.
	result, err := fixture.tool.Execute(context.Background(), "call-1", json.RawMessage(`{"action":"open","url":"https://mock.example/dashboard"}`), nil)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if browserErrorDoc(t, result)["code"] != toolsurface.CodeRunScopeMissing {
		t.Fatalf("missing run scope = %v", result.StructuredContent)
	}
	// Invalid tenant/session id in the scope.
	badScope := agentcore.WithToolRunScope(context.Background(), agentcore.ToolRunScope{TenantID: "not-a-uuid", SessionID: fixture.sessionID.String()})
	result, _ = fixture.tool.Execute(badScope, "call-1", json.RawMessage(`{"action":"open","url":"https://mock.example/dashboard"}`), nil)
	if browserErrorDoc(t, result)["code"] != toolsurface.CodeRunScopeMissing {
		t.Fatalf("bad tenant scope = %v", result.StructuredContent)
	}
	// Missing principal -> permission_denied, no adapter call.
	fixture.access.err = accesswire.ErrNoPrincipal
	result = fixture.call(t, "call-1", `{"action":"open","url":"https://mock.example/dashboard"}`)
	if browserErrorDoc(t, result)["code"] != toolsurface.CodePermissionDenied {
		t.Fatalf("missing principal = %v", result.StructuredContent)
	}
	// Non-Bot principal -> permission_denied (no browser profile binding).
	fixture.access.err = nil
	fixture.access.principal = access.Principal{TenantID: fixture.tenantID, AccountID: fixture.accountID}
	result = fixture.call(t, "call-1", `{"action":"open","url":"https://mock.example/dashboard"}`)
	if browserErrorDoc(t, result)["code"] != toolsurface.CodePermissionDenied {
		t.Fatalf("non-Bot principal = %v", result.StructuredContent)
	}
	// Non-Bot refusal must not have produced any adapter audit row.
	events := fixture.audit.Events()
	for _, event := range events {
		if event.Kind == browserport.AuditKindCommand {
			t.Fatalf("non-Bot refusal wrote command audit row: %+v", event)
		}
	}
	// The error is not a Go error: it is a typed result the model reads.
	if events := fixture.audit.Events(); len(events) != 0 {
		t.Fatalf("scope/principal refusals wrote audit rows: %+v", events)
	}
}

// TestBrowserToolNotWiredWhenRuntimeAbsent pins S2.5/S2.6 fail-closed: a nil
// runtime (ExtraTools assembled before newPluginSurface) answers not_wired.
func TestBrowserToolNotWiredWhenRuntimeAbsent(t *testing.T) {
	access := &browserTestAccess{principal: access.Principal{
		TenantID: uuid.MustParse(callbackTestTenant), AccountID: uuid.MustParse(callbackTestAccount), BotID: callbackTestBot,
	}}
	holder := &browserRuntimeHolder{}
	backend := newBrowserToolBackend(holder, access, discardLogger())
	tool := toolsurface.NewBrowserTool(backend)
	ctx := agentcore.WithToolRunScope(context.Background(), agentcore.ToolRunScope{
		TenantID: callbackTestTenant, SessionID: callbackTestSession,
	})
	result, err := tool.Execute(ctx, "call-1", json.RawMessage(`{"action":"open","url":"https://mock.example/dashboard"}`), nil)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if browserErrorDoc(t, result)["code"] != toolsurface.CodeNotWired {
		t.Fatalf("nil runtime = %v, want not_wired", result.StructuredContent)
	}
	// A nil runtime provider too.
	nilBackend := newBrowserToolBackend(nil, access, discardLogger())
	tool = toolsurface.NewBrowserTool(nilBackend)
	result, _ = tool.Execute(agentcore.WithToolRunScope(agentcore.WithToolCallID(ctx, "x"), agentcore.ToolRunScope{
		TenantID: callbackTestTenant, SessionID: callbackTestSession,
	}), "call-1", json.RawMessage(`{"action":"open","url":"https://mock.example/dashboard"}`), nil)
	if browserErrorDoc(t, result)["code"] != toolsurface.CodeNotWired {
		t.Fatalf("nil provider = %v, want not_wired", result.StructuredContent)
	}
	// A nil backend on the tool itself also answers not_wired.
	result, _ = toolsurface.NewBrowserTool(nil).Execute(ctx, "call-1", json.RawMessage(`{"action":"open","url":"https://mock.example/dashboard"}`), nil)
	if browserErrorDoc(t, result)["code"] != toolsurface.CodeNotWired {
		t.Fatalf("nil tool backend = %v, want not_wired", result.StructuredContent)
	}
}

// TestBrowserToolDefaultBindingAndLeaseLifecycle pins S3.3: the invocation carries
// tenant/Bot/account/session/tool-call from trusted context, the default refs are
// exactly keel-account:<accountId> / keel-profile:<accountId>:default, a second
// open is profile_busy with retryAfterMs, foreign/stale leases are refused, and a
// model-supplied requestId is refused while the derived requestId is the tool
// call id or browser-req-<32 hex> and identical in audit and journal.
func TestBrowserToolDefaultBindingAndLeaseLifecycle(t *testing.T) {
	fixture := newBrowserTestFixture(t, true, time.Hour, 0, 0)
	opened := fixture.call(t, "call_abc", `{"action":"open","url":"https://mock.example/dashboard"}`)
	if opened.IsError != nil && *opened.IsError {
		t.Fatalf("open failed: %s", agentcore.ContentToText(opened.Content))
	}
	openDoc := browserResultDocument(t, opened)
	leaseID := openDoc["leaseId"].(string)

	// Audit row: trusted identity, canonical refs, command, requestId = call id.
	row := findCommandAuditRow(fixture.audit.Events(), browserport.CommandOpen)
	if row == nil {
		t.Fatal("no open command audit row")
	}
	accountRef := browserport.AccountRef("keel-account:" + fixture.accountID.String())
	profileRef := browserport.ProfileRef("keel-profile:" + fixture.accountID.String() + ":default")
	if row.TenantID != fixture.tenantID.String() || row.BotID != callbackTestBot ||
		row.AccountID != fixture.accountID.String() || row.SessionID != fixture.sessionID.String() ||
		row.ToolCallID != "call_abc" || row.RequestID != "call_abc" {
		t.Fatalf("audit identity/correlation = %+v", row)
	}
	if row.AccountRef != accountRef || row.ProfileRef != profileRef {
		t.Fatalf("audit refs = %q / %q, want canonical default refs", row.AccountRef, row.ProfileRef)
	}
	if row.PluginID != "" {
		t.Fatalf("model-path audit pluginId = %q, want empty", row.PluginID)
	}

	// Second open on the same default profile while a lease is active is
	// profile_busy with a bounded retryAfterMs, mapped to conflict.
	fixture.access.principal = access.Principal{
		TenantID: fixture.tenantID, AccountID: fixture.accountID, BotID: callbackTestBot,
	}
	busy := fixture.call(t, "call_busy", `{"action":"open","url":"https://mock.example/dashboard"}`)
	problem := browserErrorDoc(t, busy)
	if problem["code"] != toolsurface.CodeConflict {
		t.Fatalf("second open code = %v, want conflict", problem["code"])
	}
	if problem["browserCode"] != string(browserport.CodeProfileBusy) {
		t.Fatalf("second open browserCode = %v, want profile_busy", problem["browserCode"])
	}
	retryAfter, ok := problem["retryAfterMs"].(int64)
	if !ok || retryAfter <= 0 || retryAfter > 30000 {
		t.Fatalf("retryAfterMs = %#v, want bounded (1..30000)", problem["retryAfterMs"])
	}
	if problem["outcome"] != string(browserport.OutcomeFailed) && problem["outcome"] != string(browserport.OutcomeOK) {
		t.Fatalf("profile_busy outcome = %v", problem["outcome"])
	}
	if busy.IsError == nil || !*busy.IsError {
		t.Fatal("profile_busy was not an error result")
	}

	// Model-supplied requestId is refused.
	badRequest := fixture.call(t, "call_bad", `{"action":"getState","leaseId":"`+leaseID+`","requestId":"model-chosen"}`)
	if browserErrorDoc(t, badRequest)["code"] != toolsurface.CodeInvalidArguments {
		t.Fatalf("requestId refusal = %v", badRequest.StructuredContent)
	}

	// A lease id that never belonged to this binding is exactly lease_lost
	// (mapped to conflict), before any page command touches the adapter.
	foreign := fixture.call(t, "call_foreign", `{"action":"getState","leaseId":"lease-foreign"}`)
	foreignProblem := browserErrorDoc(t, foreign)
	if foreignProblem["code"] != toolsurface.CodeConflict {
		t.Fatalf("foreign lease code = %v, want conflict", foreignProblem["code"])
	}
	if foreignBrowser := foreignProblem["browserCode"]; foreignBrowser != string(browserport.CodeLeaseLost) {
		t.Fatalf("foreign lease browserCode = %v, want lease_lost", foreignBrowser)
	}

	// requestId fallback: no tool call id -> browser-req-<32 hex>, same in audit.
	fixture.audit.Reset()
	noCallID := fixture.call(t, "", `{"action":"release","leaseId":"`+leaseID+`"}`)
	if noCallID.IsError != nil && *noCallID.IsError {
		t.Fatalf("release without call id failed: %s", agentcore.ContentToText(noCallID.Content))
	}
	releaseRow := findCommandAuditRow(fixture.audit.Events(), browserport.CommandRelease)
	if releaseRow == nil {
		t.Fatal("no release command audit row")
	}
	if !strings.HasPrefix(releaseRow.RequestID, "browser-req-") || len(releaseRow.RequestID) != len("browser-req-")+32 {
		t.Fatalf("fallback requestId = %q, want browser-req-<32 hex>", releaseRow.RequestID)
	}
	if releaseRow.RequestID != releaseRow.ToolCallID {
		t.Fatalf("release toolCallId = %q, want it to match requestId %q", releaseRow.ToolCallID, releaseRow.RequestID)
	}
	for _, r := range releaseRow.RequestID[len("browser-req-"):] {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			t.Fatalf("fallback requestId %q is not lowercase hex", releaseRow.RequestID)
		}
	}

	// Releasing the fired lease leaves it inactive: a later getState is lease_lost.
	stale := fixture.call(t, "call_stale", `{"action":"getState","leaseId":"`+leaseID+`"}`)
	if browserErrorDoc(t, stale)["code"] != toolsurface.CodeConflict {
		t.Fatalf("stale lease = %v, want conflict", stale.StructuredContent)
	}
}

// TestBrowserToolTwoAccountsDeriveDistinctBindings pins the per-account default
// binding: two accounts in one tenant bind to distinct refs and do not share a
// lease.
func TestBrowserToolTwoAccountsDeriveDistinctBindings(t *testing.T) {
	tenantID := uuid.MustParse(callbackTestTenant)
	accountA := uuid.MustParse(callbackTestAccount)
	accountB := uuid.MustParse("33333333-3333-4333-8333-333333333333")
	clock := browserport.NewClock(browserport.DefaultMockTime)
	cfg := browserport.DefaultMockConfig()
	cfg.Clock = clock
	cfg.Bindings = []browserport.Binding{
		{TenantID: tenantID.String(), AccountID: accountA.String(),
			AccountRef: browserport.AccountRef("keel-account:" + accountA.String()),
			ProfileRef: browserport.ProfileRef("keel-profile:" + accountA.String() + ":default")},
		{TenantID: tenantID.String(), AccountID: accountB.String(),
			AccountRef: browserport.AccountRef("keel-account:" + accountB.String()),
			ProfileRef: browserport.ProfileRef("keel-profile:" + accountB.String() + ":default")},
	}
	mock := browserport.NewMock(cfg)
	auditStore := browserport.NewMemoryAudit()
	auditor, err := browserport.NewAuditor(auditStore)
	if err != nil {
		t.Fatal(err)
	}
	journal := newMemoryJournalForTest(t, auditor)
	runtime, err := newBrowserPortRuntime(browserPortRuntimeOptions{
		Port: mock, Audit: auditor, Journal: journal, Adapter: "mock", Now: clock.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runtime.Close)

	// Account A opens; account B opens its own default profile without
	// profile_busy.
	accessA := &browserTestAccess{principal: access.Principal{TenantID: tenantID, AccountID: accountA, BotID: "bot-a"}}
	accessB := &browserTestAccess{principal: access.Principal{TenantID: tenantID, AccountID: accountB, BotID: "bot-b"}}
	backendA := newBrowserToolBackend(browserRuntimeProviderFunc(func() *browserPortRuntime { return runtime }), accessA, discardLogger())
	backendB := newBrowserToolBackend(browserRuntimeProviderFunc(func() *browserPortRuntime { return runtime }), accessB, discardLogger())
	toolA := toolsurface.NewBrowserTool(backendA)
	toolB := toolsurface.NewBrowserTool(backendB)
	ctx := agentcore.WithToolRunScope(agentcore.WithToolCallID(context.Background(), "call-a"), agentcore.ToolRunScope{
		TenantID: tenantID.String(), SessionID: callbackTestSession,
	})
	openA, err := toolA.Execute(ctx, "call-a", json.RawMessage(`{"action":"open","url":"https://mock.example/dashboard"}`), nil)
	if err != nil || (openA.IsError != nil && *openA.IsError) {
		t.Fatalf("account A open: %v %v", err, openA.StructuredContent)
	}
	leaseA := browserResultDocument(t, openA)["leaseId"].(string)
	openB, err := toolB.Execute(ctx, "call-b", json.RawMessage(`{"action":"open","url":"https://mock.example/dashboard"}`), nil)
	if err != nil || (openB.IsError != nil && *openB.IsError) {
		t.Fatalf("account B open: %v %v", err, openB.StructuredContent)
	}
	leaseB := browserResultDocument(t, openB)["leaseId"].(string)
	if leaseA == leaseB {
		t.Fatalf("two accounts shared one lease: %s", leaseA)
	}
	// Audit rows carry distinct canonical refs.
	events := auditStore.Events()
	var refs []string
	for _, event := range events {
		if event.Kind == browserport.AuditKindCommand && event.Command == browserport.CommandOpen {
			refs = append(refs, string(event.AccountRef)+"|"+string(event.ProfileRef))
		}
	}
	if len(refs) != 2 {
		t.Fatalf("open audit rows = %v", refs)
	}
	if refs[0] == refs[1] {
		t.Fatalf("two accounts used one binding: %v", refs)
	}
	// A lease of account A presented by account B is refused (not replayed).
	cross, err := toolB.Execute(agentcore.WithToolRunScope(agentcore.WithToolCallID(context.Background(), "call-cross"), agentcore.ToolRunScope{
		TenantID: tenantID.String(), SessionID: callbackTestSession,
	}), "call-cross", json.RawMessage(`{"action":"getState","leaseId":"`+leaseA+`"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	problem := browserErrorDoc(t, cross)
	if problem["code"] != toolsurface.CodePermissionDenied {
		t.Fatalf("cross-account lease code = %v, want permission_denied", problem["code"])
	}
	if problem["browserCode"] != string(browserport.CodePolicyDenied) {
		t.Fatalf("cross-account lease browserCode = %v, want policy_denied", problem["browserCode"])
	}
}

// TestBrowserToolAdapterUnavailableFailsClosed pins S3.4: with the production
// fail-closed adapter every action returns adapter_unavailable, non-retryable,
// no evidence/lease, and writes a failed command audit row.
func TestBrowserToolAdapterUnavailableFailsClosed(t *testing.T) {
	fixture := newBrowserTestFixture(t, false, time.Hour, 0, 0)
	if fixture.mock != nil {
		t.Fatal("adapter-unavailable fixture bound a mock")
	}
	for _, action := range toolsurface.BrowserActions() {
		args := browserArgsForAction(action, "lease-1")
		result := fixture.call(t, "call-"+action, args)
		if result.IsError == nil || !*result.IsError {
			t.Fatalf("%s: not an error result", action)
		}
		problem := browserErrorDoc(t, result)
		if problem["browserCode"] != string(browserport.CodeAdapterUnavailable) {
			t.Fatalf("%s browserCode = %v", action, problem["browserCode"])
		}
		if problem["code"] != toolsurface.CodeBackendFailed {
			t.Fatalf("%s envelope code = %v, want backend_error", action, problem["code"])
		}
		if problem["retryable"] != false {
			t.Fatalf("%s retryable = %v", action, problem["retryable"])
		}
		if problem["outcome"] != string(browserport.OutcomeFailed) {
			t.Fatalf("%s outcome = %v", action, problem["outcome"])
		}
		if problem["evidence"] != nil || problem["leaseId"] != nil {
			t.Fatalf("%s carried evidence/lease: %v", action, problem)
		}
		if _, hasJournal := problem["journalId"]; hasJournal {
			t.Fatalf("%s carried journalId: %v", action, problem)
		}
		row := findCommandAuditRow(fixture.audit.Events(), browserport.Command(action))
		if row == nil || row.Outcome != browserport.OutcomeFailed ||
			row.ErrorCode != browserport.CodeAdapterUnavailable || row.Adapter != "unavailable" ||
			row.RequestID != "call-"+action {
			t.Fatalf("%s audit row = %+v", action, row)
		}
		if row.AccountRef == "" || row.ProfileRef == "" {
			t.Fatalf("%s audit refs = %+v", action, row)
		}
	}
}

func browserArgsForAction(action, leaseID string) string {
	base := map[string]any{"action": action}
	if action != string(browserport.CommandOpen) {
		base["leaseId"] = leaseID
	}
	switch action {
	case string(browserport.CommandOpen):
		base["url"] = "https://mock.example/dashboard"
	case string(browserport.CommandClick), string(browserport.CommandDownload):
		base["selector"] = "#submit"
	case string(browserport.CommandFill):
		base["selector"] = "#email"
		base["value"] = "user@example.test"
	case string(browserport.CommandPress):
		base["key"] = "Enter"
	case string(browserport.CommandWaitFor):
		base["text"] = "Dashboard"
	case string(browserport.CommandUpload):
		base["selector"] = "#export"
		base["fileRef"] = "keel-file-token-abc"
	}
	encoded, _ := json.Marshal(base)
	return string(encoded)
}

// TestBrowserToolNeedsHumanResumeAndProjection pins S3.5 needs_human: non-error
// result with the human object, hint and next_action resume; resume while
// pending stays needs_human; resume after the human resolves lands on ok; no
// credentials are returned.
func TestBrowserToolNeedsHumanResumeAndProjection(t *testing.T) {
	fixture := newBrowserTestFixture(t, true, 5*time.Millisecond, 0, 0)
	opened := fixture.call(t, "call-open", `{"action":"open","url":"https://mock.example/login"}`)
	if opened.IsError != nil && *opened.IsError {
		t.Fatalf("needs_human open returned an error: %s", agentcore.ContentToText(opened.Content))
	}
	document := browserResultDocument(t, opened)
	if document["outcome"] != string(browserport.OutcomeNeedsHuman) {
		t.Fatalf("open outcome = %v, want needs_human", document["outcome"])
	}
	leaseID, _ := document["leaseId"].(string)
	if leaseID == "" {
		t.Fatalf("needs_human leaseId missing: %v", document)
	}
	human, ok := document["human"].(map[string]any)
	if !ok {
		t.Fatalf("needs_human missing human object: %v", document)
	}
	if human["reason"] != string(browserport.HumanLogin) || human["windowVisible"] != true {
		t.Fatalf("human = %#v", human)
	}
	if _, ok := human["instructions"].(string); !ok {
		t.Fatalf("human instructions missing: %#v", human)
	}
	if _, ok := human["expiresAt"]; !ok {
		t.Fatalf("human expiresAt missing: %#v", human)
	}
	hint, _ := document["hint"].(string)
	if !strings.Contains(hint, "resume") || !strings.Contains(hint, `leaseId:"`+leaseID+`"`) {
		t.Fatalf("needs_human hint = %q", hint)
	}
	if !strings.Contains(hint, "do not type credentials") {
		t.Fatalf("needs_human hint omits credential warning: %q", hint)
	}
	// next_action is the typed feedback struct in StructuredContent; check the
	// serialized model view too.
	var serialized map[string]any
	if err := json.Unmarshal([]byte(agentcore.ContentToText(opened.Content)), &serialized); err != nil {
		t.Fatalf("needs_human content JSON: %v", err)
	}
	next, ok := serialized["next_action"].(map[string]any)
	if !ok || next["tool"] != toolsurface.Browser || next["action"] != toolsurface.BrowserActionResume {
		t.Fatalf("needs_human next_action = %#v", serialized["next_action"])
	}
	example, _ := next["example"].(map[string]any)
	if example["leaseId"] != leaseID {
		t.Fatalf("next_action example = %#v", next["example"])
	}
	assertNoIdentityFields(t, document)
	if raw, _ := json.Marshal(document); strings.Contains(string(raw), "hunter2") || strings.Contains(string(raw), "session-abc123") {
		t.Fatalf("needs_human result leaked a credential shape: %s", raw)
	}

	// resume while pending stays needs_human.
	pending := fixture.call(t, "call-resume", `{"action":"resume","leaseId":"`+leaseID+`"}`)
	if pending.IsError != nil && *pending.IsError {
		t.Fatalf("pending resume should not be an error: %s", agentcore.ContentToText(pending.Content))
	}
	if browserResultDocument(t, pending)["outcome"] != string(browserport.OutcomeNeedsHuman) {
		t.Fatalf("pending resume = %v", pending.StructuredContent)
	}
	// Resolve the human and resume: lands on ok and renewal stops.
	if err := fixture.mock.AdvanceHuman(browserport.ProfileRef("keel-profile:" + fixture.accountID.String() + ":default")); err != nil {
		t.Fatalf("advance human: %v", err)
	}
	resumed := fixture.call(t, "call-resume", `{"action":"resume","leaseId":"`+leaseID+`"}`)
	if resumed.IsError != nil && *resumed.IsError {
		t.Fatalf("resolved resume failed: %s", agentcore.ContentToText(resumed.Content))
	}
	resumedDoc := browserResultDocument(t, resumed)
	if resumedDoc["outcome"] != string(browserport.OutcomeOK) {
		t.Fatalf("resolved resume outcome = %v", resumedDoc["outcome"])
	}
	if resumedDoc["url"] != "https://mock.example/dashboard" {
		t.Fatalf("resolved resume url = %v", resumedDoc["url"])
	}
}

// TestBrowserToolUnknownOutcomeJournalledAndTerminal pins S3.5/S3.6: a click that
// becomes unknown_outcome is journalled once with the host journalId, carries
// no page body/form value/cookie, is non-retryable, and the requestId is identical
// in the audit row and journal row. url+query carries a credential shape.
func TestBrowserToolUnknownOutcomeJournalledAndTerminal(t *testing.T) {
	fixture := newBrowserTestFixture(t, true, time.Hour, 0, 0)
	opened := fixture.call(t, "call-open", `{"action":"open","url":"https://mock.example/pay"}`)
	if opened.IsError != nil && *opened.IsError {
		t.Fatalf("open pay: %s", agentcore.ContentToText(opened.Content))
	}
	leaseID := browserResultDocument(t, opened)["leaseId"].(string)
	clicked := fixture.call(t, "call-pay", `{"action":"click","leaseId":"`+leaseID+`","selector":"#pay"}`)
	if clicked.IsError == nil || !*clicked.IsError {
		t.Fatal("unknown_outcome was not an error result")
	}
	problem := browserErrorDoc(t, clicked)
	if problem["outcome"] != string(browserport.OutcomeUnknownOutcome) {
		t.Fatalf("outcome = %v, want unknown_outcome", problem["outcome"])
	}
	journalID, _ := problem["journalId"].(string)
	if journalID == "" {
		t.Fatalf("unknown_outcome missing journalId: %v", problem)
	}
	if problem["attempted"] != true {
		t.Fatalf("unknown_outcome attempted = %v, want true", problem["attempted"])
	}
	if problem["browserCode"] != string(browserport.CodeUnknownOutcome) {
		t.Fatalf("browserCode = %v", problem["browserCode"])
	}
	if problem["retryable"] != false {
		t.Fatalf("unknown_outcome retryable = %v, want false", problem["retryable"])
	}
	hint, _ := problem["hint"].(string)
	if !strings.Contains(hint, "Do not retry") || !strings.Contains(hint, "getState") {
		t.Fatalf("unknown_outcome hint = %q", hint)
	}
	// No page body/form value/cookie in the model result or journal store.
	raw, _ := json.Marshal(problem)
	journal, err := fixture.journal.ForCaller(context.Background(), browserport.Invocation{
		TenantID: fixture.tenantID.String(), BotID: callbackTestBot,
		AccountID: fixture.accountID.String(), SessionID: fixture.sessionID.String(),
		ToolCallID: "call-pay",
	}, journalID)
	if err != nil {
		t.Fatalf("journal ForCaller: %v", err)
	}
	if journal.JournalID != journalID || journal.TenantID != fixture.tenantID.String() {
		t.Fatalf("journal = %+v", journal)
	}
	if journal.RequestID != "call-pay" {
		t.Fatalf("journal requestId = %q, want call-pay", journal.RequestID)
	}
	if journal.Outcome != browserport.OutcomeUnknownOutcome {
		t.Fatalf("journal outcome = %v", journal.Outcome)
	}
	// Audit row shares the same requestId and journalId.
	row := findCommandAuditRow(fixture.audit.Events(), browserport.CommandClick)
	if row == nil || row.RequestID != "call-pay" || row.JournalID != journalID ||
		row.Outcome != browserport.OutcomeUnknownOutcome || row.ErrorCode != browserport.CodeUnknownOutcome ||
		row.Attempted != true {
		t.Fatalf("unknown_outcome audit row = %+v", row)
	}
	for _, forbidden := range []string{"hunter2", "csrf-abc123", "sessionid=", "Bearer "} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("unknown_outcome result leaked %q", forbidden)
		}
	}
	// A new call with the same args is a NEW call (different tool call id ->
	// different requestId); the model has no automatic retry path.
	second := fixture.call(t, "call-pay-2", `{"action":"click","leaseId":"`+leaseID+`","selector":"#pay"}`)
	secondProblem := browserErrorDoc(t, second)
	if secondProblem["outcome"] != string(browserport.OutcomeUnknownOutcome) {
		t.Fatalf("second unknown_outcome outcome = %v", secondProblem["outcome"])
	}
	if secondProblem["journalId"] == journalID {
		t.Fatalf("second call reused journalId %q", journalID)
	}
}

// TestBrowserToolWithholdsResultOnAuditAndJournalFailure pins S3.5/S3.6: an audit
// failure or a missing journal withholds the result as non-retryable
// adapter_unavailable, with no success/evidence.
func TestBrowserToolWithholdsResultOnAuditFailure(t *testing.T) {
	fixture := newBrowserTestFixture(t, true, time.Hour, 0, 0)
	fixture.audit.SetFailure(errors.New("audit ledger down"))
	opened := fixture.call(t, "call-open", `{"action":"open","url":"https://mock.example/dashboard"}`)
	if opened.IsError == nil || !*opened.IsError {
		t.Fatal("audit failure did not produce an error envelope")
	}
	problem := browserErrorDoc(t, opened)
	if problem["browserCode"] != string(browserport.CodeAdapterUnavailable) {
		t.Fatalf("withheld browserCode = %v, want adapter_unavailable", problem["browserCode"])
	}
	if problem["retryable"] != false {
		t.Fatalf("withheld retryable = %v, want false", problem["retryable"])
	}
	if problem["code"] != toolsurface.CodeBackendFailed {
		t.Fatalf("withheld envelope code = %v, want backend_error", problem["code"])
	}
	if problem["evidence"] != nil || problem["leaseId"] != nil {
		t.Fatalf("withheld result carried success fields: %v", problem)
	}
}

// failingJournalStore fails every journal write (Record) while keeping the
// Journal constructor valid, for the unknown_outcome withhold test.
type failingJournalStore struct {
	browserport.JournalStore
	err error
}

func (s failingJournalStore) Record(context.Context, browserport.JournalEntry) error {
	return s.err
}

// TestBrowserToolWithholdsUnknownOutcomeWhenJournalCannotPersist pins S3.5:
// an unknown_outcome with no journal or a journal write failure is withheld as
// non-retryable adapter_unavailable with no success/evidence; the command
// audit row still records the failure.
func TestBrowserToolWithholdsUnknownOutcomeWhenJournalCannotPersist(t *testing.T) {
	args := `{"action":"click","leaseId":"lease-1","selector":"#pay"}`
	for _, tc := range []struct {
		name    string
		journal func(*browserport.Auditor) (*browserport.Journal, error)
	}{
		{name: "nil journal", journal: func(*browserport.Auditor) (*browserport.Journal, error) { return nil, nil }},
		{name: "journal write failure", journal: func(auditor *browserport.Auditor) (*browserport.Journal, error) {
			j, err := browserport.NewJournal(failingJournalStore{JournalStore: &memoryJournalStore{entries: map[string]browserport.JournalEntry{}}, err: errors.New("journal store down")}, 0)
			if err != nil {
				return nil, err
			}
			j.SetAuditor(auditor)
			return j, nil
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newBrowserTestFixtureWith(t, true, time.Hour, 0, 0, tc.journal)
			opened := fixture.call(t, "call-open", `{"action":"open","url":"https://mock.example/pay"}`)
			if opened.IsError != nil && *opened.IsError {
				t.Fatalf("open pay: %s", agentcore.ContentToText(opened.Content))
			}
			leaseID := browserResultDocument(t, opened)["leaseId"].(string)
			withArgs := strings.Replace(args, "lease-1", leaseID, 1)
			clicked := fixture.call(t, "call-pay", withArgs)
			if clicked.IsError == nil || !*clicked.IsError {
				t.Fatal("unknown_outcome was not withheld as an error result")
			}
			problem := browserErrorDoc(t, clicked)
			if problem["browserCode"] != string(browserport.CodeAdapterUnavailable) {
				t.Fatalf("withheld browserCode = %v, want adapter_unavailable", problem["browserCode"])
			}
			if problem["code"] != toolsurface.CodeBackendFailed {
				t.Fatalf("withheld envelope code = %v, want backend_error", problem["code"])
			}
			if problem["retryable"] != false {
				t.Fatalf("withheld retryable = %v, want false", problem["retryable"])
			}
			if problem["evidence"] != nil {
				t.Fatalf("withheld result carried evidence: %v", problem)
			}
			if problem["outcome"] != string(browserport.OutcomeFailed) {
				t.Fatalf("withheld outcome = %v, want failed", problem["outcome"])
			}
			if _, hasJournal := problem["journalId"]; hasJournal {
				t.Fatalf("withheld result carried journalId: %v", problem)
			}
			// The executor still writes the terminal command row for the real
			// result; what matters is the withheld model result and the row's
			// correlation, not a fabricated success.
			row := findCommandAuditRow(fixture.audit.Events(), browserport.CommandClick)
			if row == nil || row.RequestID != "call-pay" || row.Outcome == browserport.OutcomeOK ||
				row.ErrorCode == "" {
				t.Fatalf("withheld command audit row = %+v", row)
			}
		})
	}
}

// TestBrowserToolUnsafeToolCallIDFallsBackToGeneratedRequestID pins that a
// control-character or overlong tool call id is not a valid request/audit
// token: the backend generates browser-req-<32 hex> before dispatch and the
// adapter/audit receive that value as both toolCallId and requestId.
func TestBrowserToolUnsafeToolCallIDFallsBackToGeneratedRequestID(t *testing.T) {
	for _, tc := range []struct {
		name   string
		callID string
	}{
		{name: "control character", callID: "call\x01bad"},
		{name: "overlong", callID: strings.Repeat("a", 129)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newBrowserTestFixture(t, true, time.Hour, 0, 0)
			opened := fixture.call(t, tc.callID, `{"action":"open","url":"https://mock.example/dashboard"}`)
			if opened.IsError != nil && *opened.IsError {
				t.Fatalf("open with unsafe call id: %s", agentcore.ContentToText(opened.Content))
			}
			row := findCommandAuditRow(fixture.audit.Events(), browserport.CommandOpen)
			if row == nil {
				t.Fatal("no open audit row")
			}
			if !strings.HasPrefix(row.RequestID, "browser-req-") || len(row.RequestID) != len("browser-req-")+32 {
				t.Fatalf("fallback requestId = %q, want browser-req-<32 hex>", row.RequestID)
			}
			if row.ToolCallID != row.RequestID {
				t.Fatalf("fallback toolCallId = %q, want it to match requestId %q", row.ToolCallID, row.RequestID)
			}
			for _, r := range row.RequestID[len("browser-req-"):] {
				if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
					t.Fatalf("fallback requestId %q is not lowercase hex", row.RequestID)
				}
			}
		})
	}
}

// TestBrowserToolEvidenceRedactionAndBounds pins S3.5: credential-shaped page
// content is redacted, fill value is not echoed, screenshot/download bytes are
// never inlined and only metadata/refs travel.
func TestBrowserToolEvidenceRedactionAndBounds(t *testing.T) {
	fixture := newBrowserTestFixture(t, true, time.Hour, 0, 0)
	// Credential page: open + read html; no password/cookie/bearer values.
	openCred := fixture.call(t, "call-open", `{"action":"open","url":"https://mock.example/callback?token=supers3cret&next=%2Fhome"}`)
	if openCred.IsError != nil && *openCred.IsError {
		t.Fatalf("open credential page: %s", agentcore.ContentToText(openCred.Content))
	}
	leaseID := browserResultDocument(t, openCred)["leaseId"].(string)
	readCred := fixture.call(t, "call-read", `{"action":"read","leaseId":"`+leaseID+`","format":"html"}`)
	readRaw, _ := json.Marshal(browserResultDocument(t, readCred))
	for _, secret := range []string{"supers3cret", "session-abc123", "tok-live-abc123", "dXNlcjpwYXNz"} {
		if strings.Contains(string(readRaw), secret) {
			t.Fatalf("read leaked credential shape %q: %s", secret, readRaw)
		}
	}
	doc := browserResultDocument(t, readCred)
	evidence, _ := doc["evidence"].(map[string]any)
	if evidence["htmlSha256"] == "" || evidence["htmlRef"] == "" {
		t.Fatalf("read evidence missing hash/ref: %v", evidence)
	}
	if !strings.HasPrefix(evidence["htmlRef"].(string), browserport.RefPrefix) {
		t.Fatalf("htmlRef = %v, want %s prefix", evidence["htmlRef"], browserport.RefPrefix)
	}
	fixture.call(t, "call-release", `{"action":"release","leaseId":"`+leaseID+`"}`)

	// Fill value is never echoed.
	openForm := fixture.call(t, "call-open2", `{"action":"open","url":"https://mock.example/form"}`)
	formLease := browserResultDocument(t, openForm)["leaseId"].(string)
	filled := fixture.call(t, "call-fill", `{"action":"fill","leaseId":"`+formLease+`","selector":"#email","value":"fillvalue-12345"}`)
	if filled.IsError != nil && *filled.IsError {
		t.Fatalf("fill failed: %s", agentcore.ContentToText(filled.Content))
	}
	fillRaw, _ := json.Marshal(filled)
	if strings.Contains(string(fillRaw), "fillvalue-12345") {
		t.Fatalf("fill result echoed the value: %s", fillRaw)
	}
	readForm := fixture.call(t, "call-read-form", `{"action":"read","leaseId":"`+formLease+`","format":"html"}`)
	formRaw, _ := json.Marshal(browserResultDocument(t, readForm))
	if strings.Contains(string(formRaw), "fillvalue-12345") || strings.Contains(string(formRaw), "hunter2") || strings.Contains(string(formRaw), "csrf-abc123") {
		t.Fatalf("read after fill leaked a value: %s", formRaw)
	}
	fixture.call(t, "call-release2", `{"action":"release","leaseId":"`+formLease+`"}`)

	// Screenshot: metadata only, no inline bytes.
	openDl := fixture.call(t, "call-open3", `{"action":"open","url":"https://mock.example/report"}`)
	dlLease := browserResultDocument(t, openDl)["leaseId"].(string)
	shot := fixture.call(t, "call-shot", `{"action":"screenshot","leaseId":"`+dlLease+`","fullPage":true}`)
	if shot.IsError != nil && *shot.IsError {
		t.Fatalf("screenshot failed: %s", agentcore.ContentToText(shot.Content))
	}
	shotDoc := browserResultDocument(t, shot)
	shotEv := shotDoc["evidence"].(map[string]any)
	if shotEv["screenshotSha256"] == "" || shotEv["screenshotRef"] == "" {
		t.Fatalf("screenshot evidence missing hash/ref: %v", shotEv)
	}
	if _, ok := shotEv["screenshotBytes"]; ok {
		t.Fatal("screenshot inlined bytes")
	}
	if shotEv["screenshotWidth"] == nil || shotEv["screenshotHeight"] == nil {
		t.Fatalf("screenshot dimensions missing: %v", shotEv)
	}
	download := fixture.call(t, "call-dl", `{"action":"download","leaseId":"`+dlLease+`","selector":"#export"}`)
	if download.IsError != nil && *download.IsError {
		t.Fatalf("download failed: %s", agentcore.ContentToText(download.Content))
	}
	dlDoc := browserResultDocument(t, download)
	dlEv := dlDoc["evidence"].(map[string]any)
	if dlEv["downloadSha256"] == "" || dlEv["downloadRef"] == "" || dlEv["downloadFilename"] != "report.csv" {
		t.Fatalf("download evidence = %v", dlEv)
	}
	if _, ok := dlEv["downloadBytes"]; ok {
		if _, ok := dlEv["downloadBytes"].(int64); !ok {
			t.Fatalf("downloadBytes = %T, want size metadata only", dlEv["downloadBytes"])
		}
	}
	dlRaw, _ := json.Marshal(dlDoc)
	if strings.Contains(string(dlRaw), "id,amount") {
		t.Fatalf("download inlined file bytes: %s", dlRaw)
	}
	// upload with a safe fileRef and selector works; no ref allowed.
	up := fixture.call(t, "call-up", `{"action":"upload","leaseId":"`+dlLease+`","selector":"#export","fileRef":"keel-file-token-abc"}`)
	if up.IsError != nil && *up.IsError {
		t.Fatalf("upload failed: %s", agentcore.ContentToText(up.Content))
	}
	upRef := fixture.call(t, "call-up-ref", `{"action":"upload","leaseId":"`+dlLease+`","selector":"#export","fileRef":"keel-file-token-abc","ref":"snap-1"}`)
	if browserErrorDoc(t, upRef)["code"] != toolsurface.CodeInvalidArguments {
		t.Fatalf("upload with ref = %v, want invalid_arguments", upRef.StructuredContent)
	}
}

// TestBrowserToolTimeoutAndCancelledMapToEnvelope pins S3.5/S3.6 timeout
// phase/attempted and cancelled outcomes as error envelopes with hints.
func TestBrowserToolTimeoutAndCancelledMapToEnvelope(t *testing.T) {
	fixture := newBrowserTestFixture(t, true, time.Hour, 0, 0)
	opened := fixture.call(t, "call-open", `{"action":"open","url":"https://mock.example/slow"}`)
	if opened.IsError != nil && *opened.IsError {
		t.Fatalf("open slow: %s", agentcore.ContentToText(opened.Content))
	}
	leaseID := browserResultDocument(t, opened)["leaseId"].(string)
	waited := fixture.call(t, "call-wait", `{"action":"waitFor","leaseId":"`+leaseID+`","selector":"#never"}`)
	if waited.IsError == nil || !*waited.IsError {
		t.Fatal("timeout was not an error result")
	}
	problem := browserErrorDoc(t, waited)
	if problem["outcome"] != string(browserport.OutcomeTimeout) || problem["browserCode"] != string(browserport.CodeTimeout) {
		t.Fatalf("timeout = %v", problem)
	}
	timeout, ok := problem["timeout"].(map[string]any)
	if !ok || timeout["phase"] != string(browserport.TimeoutObserve) || timeout["attempted"] != false {
		t.Fatalf("timeout detail = %#v", problem["timeout"])
	}
	if problem["code"] != toolsurface.CodeBackendFailed {
		t.Fatalf("timeout envelope code = %v, want backend_error", problem["code"])
	}
	if hint, _ := problem["hint"].(string); !strings.Contains(hint, "did not complete") {
		t.Fatalf("timeout hint = %q", hint)
	}

	// Cancelled: a cancelled request context returns cancelled outcome, and the
	// command still audits (the executor keeps the result, the backend maps it).
	ctx, cancel := context.WithCancel(fixture.context("call-cancel"))
	cancel()
	result, err := fixture.tool.Execute(ctx, "call-cancel", json.RawMessage(`{"action":"getState","leaseId":"`+leaseID+`"}`), nil)
	if err != nil {
		t.Fatalf("cancelled execute: %v", err)
	}
	problem = browserErrorDoc(t, result)
	if problem["browserCode"] != string(browserport.CodeCancelled) {
		t.Fatalf("cancelled browserCode = %v", problem["browserCode"])
	}
	if problem["outcome"] != string(browserport.OutcomeCancelled) {
		t.Fatalf("cancelled outcome = %v", problem["outcome"])
	}
}

// TestBrowserToolAuditRowsAreIdentifierOnly pins S3.6: one command row per call
// with all five identity fields, refs, command, outcome, error code,
// phase/attempted, requestId and the five digests; lease acquire/release/close
// rows; no page body/HTML/text/form value/blob ref/cookie/credential.
func TestBrowserToolAuditRowsAreIdentifierOnly(t *testing.T) {
	fixture := newBrowserTestFixture(t, true, time.Hour, 0, 0)
	opened := fixture.call(t, "call-open", `{"action":"open","url":"https://mock.example/form"}`)
	if opened.IsError != nil && *opened.IsError {
		t.Fatalf("open: %s", agentcore.ContentToText(opened.Content))
	}
	leaseID := browserResultDocument(t, opened)["leaseId"].(string)
	filled := fixture.call(t, "call-fill", `{"action":"fill","leaseId":"`+leaseID+`","selector":"#email","value":"secretfill-999"}`)
	if filled.IsError != nil && *filled.IsError {
		t.Fatalf("fill: %s", agentcore.ContentToText(filled.Content))
	}
	fixture.call(t, "call-close", `{"action":"close","leaseId":"`+leaseID+`"}`)
	events := fixture.audit.Events()

	var commandRows, acquireRows, closeRows []browserport.AuditEvent
	for _, event := range events {
		switch {
		case event.Kind == browserport.AuditKindCommand:
			commandRows = append(commandRows, event)
		case event.Kind == browserport.AuditKindLease && event.Operation == browserport.AuditOperationAcquire:
			acquireRows = append(acquireRows, event)
		case event.Kind == browserport.AuditKindLease && event.Operation == browserport.AuditOperationClose:
			closeRows = append(closeRows, event)
		}
	}
	if len(commandRows) != 3 {
		t.Fatalf("command audit rows = %d, want 3 (open, fill, close): %+v", len(commandRows), commandRows)
	}
	if len(acquireRows) != 1 {
		t.Fatalf("lease acquire rows = %d, want 1", len(acquireRows))
	}
	if len(closeRows) != 1 {
		t.Fatalf("lease close rows = %d, want 1", len(closeRows))
	}
	for _, row := range commandRows {
		if row.TenantID != fixture.tenantID.String() || row.BotID != callbackTestBot ||
			row.AccountID != fixture.accountID.String() || row.SessionID != fixture.sessionID.String() ||
			row.ToolCallID == "" || row.AccountRef == "" || row.ProfileRef == "" ||
			row.RequestID == "" || row.Adapter != "mock" {
			t.Fatalf("command row identity/correlation = %+v", row)
		}
		if row.Outcome != browserport.OutcomeOK && row.ErrorCode == "" {
			t.Fatalf("failed command row without an error code: %+v", row)
		}
	}
	// The five evidence digests are present in the fill/open row and the raw
	// audit row carries no page body/form value/blob ref/cookie.
	openRow := findCommandAuditRow(events, browserport.CommandOpen)
	if openRow == nil || openRow.HTMLSHA256 == "" || openRow.TextSHA256 == "" {
		t.Fatalf("open row digests missing: %+v", openRow)
	}
	raw, _ := json.Marshal(events)
	for _, forbidden := range []string{"secretfill-999", "hunter2", "csrf-abc123", "blob:sha256:", "<html>", "Dashboard Go"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("audit rows contain forbidden content %q: %s", forbidden, raw)
		}
	}
	// Every command row has the fixed non-empty requestId (tool call id).
	for _, row := range commandRows {
		if !strings.HasPrefix(row.RequestID, "call-") {
			t.Fatalf("command row requestId = %q, want the trusted tool call id", row.RequestID)
		}
	}
}

// TestBrowserToolNeedsHumanHeartbeatRenewalAndIdleExpiry pins S3.5: a pending
// needs_human lease receives host heartbeats (no lease_lost from relying on the
// mock page-command Touch), renewal stops on resume/release/close, and an
// abandoned ordinary open is not heartbeated and expires at the idle TTL.
func TestBrowserToolNeedsHumanHeartbeatRenewalAndIdleExpiry(t *testing.T) {
	// Use a tiny TTL (the lease registry clamps to >= 5s) and short renewal
	// interval; advance the virtual clock in sub-TTL steps after each beat.
	const (
		ttl     = 5 * time.Second
		step    = 2 * time.Second
		maxLife = 10 * time.Second
	)
	fixture := newBrowserTestFixture(t, true, 5*time.Millisecond, ttl, maxLife)
	opened := fixture.call(t, "call-open", `{"action":"open","url":"https://mock.example/login"}`)
	if opened.IsError != nil && *opened.IsError {
		t.Fatalf("needs_human open returned an error: %s", agentcore.ContentToText(opened.Content))
	}
	leaseID := browserResultDocument(t, opened)["leaseId"].(string)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && countHeartbeatRows(fixture.audit.Events()) == 0 {
		time.Sleep(2 * time.Millisecond)
	}
	if countHeartbeatRows(fixture.audit.Events()) == 0 {
		t.Fatal("pending needs_human did not trigger a host heartbeat")
	}
	// Advance past the idle TTL in sub-TTL steps, waiting for a new heartbeat
	// after each step. Without renewal the lease would expire.
	for i := 0; i < 4; i++ {
		before := countHeartbeatRows(fixture.audit.Events())
		fixture.clock.Advance(step)
		deadline = time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) && countHeartbeatRows(fixture.audit.Events()) == before {
			time.Sleep(2 * time.Millisecond)
		}
		if countHeartbeatRows(fixture.audit.Events()) == before {
			t.Fatalf("no heartbeat after clock step %d (lease likely expired)", i+1)
		}
	}
	// The human resolves and resume succeeds: the lease survived the long step.
	if err := fixture.mock.AdvanceHuman(browserport.ProfileRef("keel-profile:" + fixture.accountID.String() + ":default")); err != nil {
		t.Fatalf("advance human: %v", err)
	}
	resumed := fixture.call(t, "call-resume", `{"action":"resume","leaseId":"`+leaseID+`"}`)
	if resumed.IsError != nil && *resumed.IsError {
		t.Fatalf("resume after long human step: %s", agentcore.ContentToText(resumed.Content))
	}
	if browserResultDocument(t, resumed)["outcome"] != string(browserport.OutcomeOK) {
		t.Fatalf("resume outcome = %v", browserResultDocument(t, resumed)["outcome"])
	}
	// Renewal stopped after resume.
	before := countHeartbeatRows(fixture.audit.Events())
	time.Sleep(30 * time.Millisecond)
	if got := countHeartbeatRows(fixture.audit.Events()); got != before {
		t.Fatalf("heartbeats continued after resume: %d -> %d", before, got)
	}
	// Heartbeat audit row carries the trusted identity and leaseId.
	heartbeatRows := 0
	for _, event := range fixture.audit.Events() {
		if event.Kind == browserport.AuditKindLease && event.Operation == browserport.AuditOperationHeartbeat {
			heartbeatRows++
			if event.TenantID != fixture.tenantID.String() || event.BotID != callbackTestBot ||
				event.LeaseID != leaseID || event.RequestID == "" || event.AccountRef == "" {
				t.Fatalf("heartbeat audit row = %+v", event)
			}
		}
	}
	if heartbeatRows == 0 {
		t.Fatal("no heartbeat audit rows")
	}

	// Abandoned ordinary open: no heartbeat, expires at the idle TTL, and the
	// profile is freed (a new open succeeds).
	other := newBrowserTestFixture(t, true, 5*time.Millisecond, ttl, maxLife)
	abandoned := other.call(t, "call-open-idle", `{"action":"open","url":"https://mock.example/dashboard"}`)
	if abandoned.IsError != nil && *abandoned.IsError {
		t.Fatalf("idle open: %s", agentcore.ContentToText(abandoned.Content))
	}
	time.Sleep(30 * time.Millisecond)
	if got := countHeartbeatRows(other.audit.Events()); got != 0 {
		t.Fatalf("ordinary open produced %d heartbeats", got)
	}
	other.clock.Advance(ttl + time.Second)
	reopened := other.call(t, "call-open-idle2", `{"action":"open","url":"https://mock.example/dashboard"}`)
	if reopened.IsError != nil && *reopened.IsError {
		t.Fatalf("reopen after idle expiry: %s", agentcore.ContentToText(opened.Content))
	}
}

// TestBrowserToolNeedsHumanRenewalStopsOnReleaseAndClose pins the stop paths for
// the pending human renewal (release/close), with the host-leaked-goroutine check
// covered by the S1 executor tests.
func TestBrowserToolNeedsHumanRenewalStopsOnReleaseAndClose(t *testing.T) {
	for _, stopAction := range []string{"release", "close"} {
		t.Run(stopAction, func(t *testing.T) {
			fixture := newBrowserTestFixture(t, true, 5*time.Millisecond, 0, 0)
			opened := fixture.call(t, "call-open", `{"action":"open","url":"https://mock.example/login"}`)
			if opened.IsError != nil && *opened.IsError {
				t.Fatalf("%s open returned an error: %s", stopAction, agentcore.ContentToText(opened.Content))
			}
			leaseID := browserResultDocument(t, opened)["leaseId"].(string)
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) && countHeartbeatRows(fixture.audit.Events()) == 0 {
				time.Sleep(2 * time.Millisecond)
			}
			if countHeartbeatRows(fixture.audit.Events()) == 0 {
				t.Fatal("pending needs_human did not trigger a host heartbeat")
			}
			stopped := fixture.call(t, "call-stop", `{"action":"`+stopAction+`","leaseId":"`+leaseID+`"}`)
			if stopped.IsError != nil && *stopped.IsError {
				t.Fatalf("%s failed: %s", stopAction, agentcore.ContentToText(stopped.Content))
			}
			before := countHeartbeatRows(fixture.audit.Events())
			time.Sleep(30 * time.Millisecond)
			if got := countHeartbeatRows(fixture.audit.Events()); got != before {
				t.Fatalf("heartbeats continued after %s: %d -> %d", stopAction, before, got)
			}
			if fixture.runtime.executor.RenewalCount() != 0 {
				t.Fatalf("pending renewals after %s = %d", stopAction, fixture.runtime.executor.RenewalCount())
			}
		})
	}
}

// TestBrowserToolNeedsHumanRenewalStopsOnSessionTermination pins the run/session
// termination stop path through the production runtime's StopSessionRenewals.
func TestBrowserToolNeedsHumanRenewalStopsOnSessionTermination(t *testing.T) {
	fixture := newBrowserTestFixture(t, true, 5*time.Millisecond, 0, 0)
	opened := fixture.call(t, "call-open", `{"action":"open","url":"https://mock.example/login"}`)
	if opened.IsError != nil && *opened.IsError {
		t.Fatalf("open: %s", agentcore.ContentToText(opened.Content))
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && countHeartbeatRows(fixture.audit.Events()) == 0 {
		time.Sleep(2 * time.Millisecond)
	}
	if countHeartbeatRows(fixture.audit.Events()) == 0 {
		t.Fatal("pending needs_human did not trigger a host heartbeat")
	}
	fixture.runtime.StopSessionRenewals(fixture.tenantID.String(), fixture.sessionID.String())
	if fixture.runtime.executor.RenewalCount() != 0 {
		t.Fatalf("pending renewals after session termination = %d", fixture.runtime.executor.RenewalCount())
	}
	before := countHeartbeatRows(fixture.audit.Events())
	time.Sleep(30 * time.Millisecond)
	if got := countHeartbeatRows(fixture.audit.Events()); got != before {
		t.Fatalf("heartbeats continued after session termination: %d -> %d", before, got)
	}
}

// TestBrowserToolExtraRegistrationRejectsPluginBrowserTool pins S2.6: an
// in-process plugin publishing a tool named `browser` collides with the product
// extra at assembly (duplicate name in the host registry) instead of shadowing
// it. The host registry's duplicate check is the fail-closed boundary.
func TestBrowserToolExtraRegistrationRejectsPluginBrowserTool(t *testing.T) {
	if err := toolsurface.ValidatePermissionCatalog(); err != nil {
		t.Fatalf("permission catalog: %v", err)
	}
	if got := len(toolsurface.BuiltinNames()); got != 11 {
		t.Fatalf("BuiltinNames = %d, want 11", got)
	}
	for _, name := range toolsurface.BuiltinNames() {
		if name == toolsurface.Browser {
			t.Fatal("browser became a builtin tool name")
		}
	}
	// A plugin-published tool named `browser` alongside the product extra is a
	// duplicate registration error at assembly.
	registry := agenttool.NewToolRegistry()
	if err := registry.Register(toolsurface.NewBrowserTool(nil)); err != nil {
		t.Fatalf("register product browser extra: %v", err)
	}
	if err := registry.Register(browserNamedPluginTool{}); err == nil {
		t.Fatal("a plugin tool named browser registered alongside the product extra")
	} else if !strings.Contains(err.Error(), "already registered") {
		t.Fatalf("duplicate error = %v", err)
	}
	// The builtin manifest hash is unaffected by adding the product extra: the
	// builtin set alone hashes to the same digest before and after registering
	// the extra in the same registry, and adding the extra to the builtin list
	// is what changes the model-visible manifest.
	builtinHashBefore, err := toolsurface.ManifestHash(toolsurface.BuiltinTools(nil, toolsurface.Backends{}))
	if err != nil {
		t.Fatalf("builtin manifest hash: %v", err)
	}
	if err := registry.Register(toolsurface.NewBrowserTool(nil)); err == nil {
		t.Fatal("duplicate registration of the product extra succeeded")
	}
	if got := len(toolsurface.BuiltinNames()); got != 11 {
		t.Fatalf("BuiltinNames after registration = %d, want 11", got)
	}
	builtinHashAfter, err := toolsurface.ManifestHash(toolsurface.BuiltinTools(nil, toolsurface.Backends{}))
	if err != nil {
		t.Fatalf("builtin manifest hash after: %v", err)
	}
	if builtinHashBefore != builtinHashAfter {
		t.Fatalf("builtin manifest hash changed: %s -> %s", builtinHashBefore, builtinHashAfter)
	}
	withExtra, err := toolsurface.ManifestHash(append(toolsurface.BuiltinTools(nil, toolsurface.Backends{}), toolsurface.NewBrowserTool(nil)))
	if err != nil {
		t.Fatalf("builtin+extra manifest hash: %v", err)
	}
	if withExtra == builtinHashBefore {
		t.Fatalf("adding browser to the manifest did not change the hash: %s", withExtra)
	}
}

type browserNamedPluginTool struct{}

func (browserNamedPluginTool) Name() string            { return toolsurface.Browser }
func (browserNamedPluginTool) Description() string     { return "plugin tool named browser" }
func (browserNamedPluginTool) Schema() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (browserNamedPluginTool) ExecutionMode() agentcore.ToolExecutionMode {
	return agentcore.ToolExecutionParallel
}
func (browserNamedPluginTool) Execute(context.Context, string, json.RawMessage, agentcore.ToolUpdateFunc) (agentcore.AgentToolResult, error) {
	return agentcore.AgentToolResult{}, nil
}

// browserToolTestNoop keeps the errors import meaningful for future assertions.
var _ = errors.Is

// TestBrowserToolAllFifteenActionsHappyPath walks the closed 15-action set
// through the backend: every action except heartbeat succeeds on the canonical
// mock fixture, and none of the model results expose identity/refs.
func TestBrowserToolAllFifteenActionsHappyPath(t *testing.T) {
	fixture := newBrowserTestFixture(t, true, time.Hour, 0, 0)
	mustOK := func(callID, args string) map[string]any {
		t.Helper()
		result := fixture.call(t, callID, args)
		if result.IsError != nil && *result.IsError {
			t.Fatalf("%s failed: %s", args, agentcore.ContentToText(result.Content))
		}
		document := browserResultDocument(t, result)
		assertNoIdentityFields(t, document)
		return document
	}

	// open, scroll, press, waitFor, read, snapshot, getState on the dashboard.
	openDoc := mustOK("call-open", `{"action":"open","url":"https://mock.example/dashboard"}`)
	leaseID := openDoc["leaseId"].(string)
	mustOK("call-scroll", `{"action":"scroll","leaseId":"`+leaseID+`","dx":0,"dy":120}`)
	mustOK("call-press", `{"action":"press","leaseId":"`+leaseID+`","key":"Tab"}`)
	mustOK("call-wait", `{"action":"waitFor","leaseId":"`+leaseID+`","text":"Dashboard"}`)
	mustOK("call-read", `{"action":"read","leaseId":"`+leaseID+`"}`)
	snapDoc := mustOK("call-snap", `{"action":"snapshot","leaseId":"`+leaseID+`"}`)
	refs, ok := snapDoc["snapshotRefs"].([]browserport.SnapshotRef)
	if !ok || len(refs) == 0 {
		t.Fatalf("snapshot refs = %#v", snapDoc["snapshotRefs"])
	}
	mustOK("call-state", `{"action":"getState","leaseId":"`+leaseID+`"}`)

	// click #submit navigates to the form page; fill #email, then click again
	// to the download page; download + upload #export; screenshot.
	clicked := mustOK("call-click", `{"action":"click","leaseId":"`+leaseID+`","selector":"#submit"}`)
	if clicked["url"] != "https://mock.example/form" {
		t.Fatalf("click url = %v", clicked["url"])
	}
	mustOK("call-fill", `{"action":"fill","leaseId":"`+leaseID+`","selector":"#email","value":"user@example.test"}`)
	mustOK("call-click2", `{"action":"click","leaseId":"`+leaseID+`","selector":"#submit"}`)
	mustOK("call-download", `{"action":"download","leaseId":"`+leaseID+`","selector":"#export"}`)
	mustOK("call-upload", `{"action":"upload","leaseId":"`+leaseID+`","selector":"#export","fileRef":"keel-file-token-1"}`)
	mustOK("call-screenshot", `{"action":"screenshot","leaseId":"`+leaseID+`","fullPage":true}`)
	mustOK("call-release", `{"action":"release","leaseId":"`+leaseID+`"}`)
	// close is idempotent after release on the control operations.
	mustOK("call-close", `{"action":"close","leaseId":"`+leaseID+`"}`)

	// resume requires a pending human challenge; open the login page first.
	humanOpen := mustOK("call-open-human", `{"action":"open","url":"https://mock.example/login"}`)
	if humanOpen["outcome"] != string(browserport.OutcomeNeedsHuman) {
		t.Fatalf("login open outcome = %v", humanOpen["outcome"])
	}
	humanLease := humanOpen["leaseId"].(string)
	if err := fixture.mock.AdvanceHuman(browserport.ProfileRef("keel-profile:" + fixture.accountID.String() + ":default")); err != nil {
		t.Fatalf("advance human: %v", err)
	}
	resumed := mustOK("call-resume", `{"action":"resume","leaseId":"`+humanLease+`"}`)
	if resumed["outcome"] != string(browserport.OutcomeOK) {
		t.Fatalf("resume outcome = %v", resumed["outcome"])
	}
	mustOK("call-release-human", `{"action":"release","leaseId":"`+humanLease+`"}`)
}

// TestBrowserToolConformanceViaBackend runs the exported browserporttest
// conformance suite against the canonical-binding mock the backend is wired to,
// proving the adapter the model path targets satisfies the same public contract
// every production adapter must pass.
func TestBrowserToolConformanceViaBackend(t *testing.T) {
	browserporttest.Run(t, browserporttest.FactoryFunc(func(t *testing.T) (browserport.Port, browserport.ConformanceFixture) {
		clock := browserport.NewClock(browserport.DefaultMockTime)
		cfg := browserport.DefaultMockConfig()
		cfg.Clock = clock
		// The suite requires at least two bindings under one tenant and one
		// under another; use canonical keel-account/keel-profile refs.
		cfg.Bindings = []browserport.Binding{
			{TenantID: callbackTestTenant, AccountID: callbackTestAccount,
				AccountRef: browserport.AccountRef("keel-account:" + callbackTestAccount),
				ProfileRef: browserport.ProfileRef("keel-profile:" + callbackTestAccount + ":default")},
			{TenantID: callbackTestTenant, AccountID: "33333333-3333-4333-8333-333333333333",
				AccountRef: browserport.AccountRef("keel-account:33333333-3333-4333-8333-333333333333"),
				ProfileRef: browserport.ProfileRef("keel-profile:33333333-3333-4333-8333-333333333333:default")},
			{TenantID: "44444444-4444-4444-8444-444444444444", AccountID: "55555555-5555-4555-8555-555555555555",
				AccountRef: browserport.AccountRef("keel-account:55555555-5555-4555-8555-555555555555"),
				ProfileRef: browserport.ProfileRef("keel-profile:55555555-5555-4555-8555-555555555555:default")},
		}
		mock := browserport.NewMock(cfg)
		return mock, mock.Fixture()
	}))
}
