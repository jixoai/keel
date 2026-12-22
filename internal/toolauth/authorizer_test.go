package toolauth

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/agent"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/toolsurface"
)

type authorizeCall struct {
	Principal access.Principal
	Key       string
	Resource  access.Resource
}

type invokeAudit struct {
	BotID    string
	Session  uuid.UUID
	Result   string
	Caller   uuid.UUID
	TenantID uuid.UUID
}

type deniedCall struct {
	Principal access.Principal
	Decision  access.Decision
	Resource  access.Resource
}

// fakeAccess is the policy test double: it answers a scripted principal and
// decision set while recording every decision the authorizer asks for.
type fakeAccess struct {
	principal    access.Principal
	principalErr error
	botIDs       map[uuid.UUID]string
	botErr       error
	decisions    map[string]access.Decision
	auditErr     error

	authorized []authorizeCall
	audits     []invokeAudit
	denied     []deniedCall
}

func (f *fakeAccess) SessionPrincipal(context.Context, uuid.UUID, uuid.UUID) (access.Principal, error) {
	if f.principalErr != nil {
		return access.Principal{}, f.principalErr
	}
	return f.principal, nil
}

func (f *fakeAccess) SessionBotID(_ context.Context, _ uuid.UUID, sessionID uuid.UUID) (string, error) {
	if f.botErr != nil {
		return "", f.botErr
	}
	if bot, ok := f.botIDs[sessionID]; ok {
		return bot, nil
	}
	return "", accesswire.ErrNoPrincipal
}

func (f *fakeAccess) Authorize(_ context.Context, principal access.Principal, key string, resource access.Resource) (access.Decision, error) {
	f.authorized = append(f.authorized, authorizeCall{Principal: principal, Key: key, Resource: resource})
	if decision, ok := f.decisions[key+"/"+resource.ID]; ok {
		return decision, nil
	}
	return access.Decision{Allow: true, Reason: access.ReasonAllow, Key: key, Scope: access.ScopeOwn}, nil
}

func (f *fakeAccess) AuditInvoke(_ context.Context, tenantID uuid.UUID, caller access.Principal, botID string, sessionID uuid.UUID, result string) error {
	if f.auditErr != nil {
		return f.auditErr
	}
	f.audits = append(f.audits, invokeAudit{TenantID: tenantID, Caller: caller.AccountID, BotID: botID, Session: sessionID, Result: result})
	return nil
}

func (f *fakeAccess) Denied(_ context.Context, principal access.Principal, decision access.Decision, resource access.Resource) {
	f.denied = append(f.denied, deniedCall{Principal: principal, Decision: decision, Resource: resource})
}

var (
	testTenant  = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	testSession = uuid.MustParse("22222222-2222-2222-2222-222222222222")
	testAccount = uuid.MustParse("33333333-3333-3333-3333-333333333333")
	testScope   = kernel.Scope{TenantID: testTenant, SessionID: testSession}
)

func newTestAuthorizer(t *testing.T, fake *fakeAccess) *Authorizer {
	t.Helper()
	auth, err := New(fake, nil)
	if err != nil {
		t.Fatal(err)
	}
	return auth
}

func call(name, args string) agentcore.AgentToolCall {
	return agentcore.AgentToolCall{ID: "call-1", Name: name, Arguments: json.RawMessage(args)}
}

func wantAccessError(t *testing.T, err error, code string) *agent.ToolAccessError {
	t.Helper()
	if err == nil {
		t.Fatal("authorization allowed, want a refusal")
	}
	var refusal *agent.ToolAccessError
	if !errors.As(err, &refusal) {
		t.Fatalf("error = %T %v, want *agent.ToolAccessError", err, err)
	}
	if refusal.Code != code {
		t.Fatalf("code = %q, want %q (%v)", refusal.Code, code, err)
	}
	return refusal
}

func TestAuthorizeRequiresAPrincipal(t *testing.T) {
	fake := &fakeAccess{principalErr: accesswire.ErrNoPrincipal}
	auth := newTestAuthorizer(t, fake)
	refusal := wantAccessError(t, auth.AuthorizeToolCall(context.Background(), testScope, call("read", `{"path":"a"}`)), agent.ToolAccessNoPrincipal)
	if !strings.Contains(refusal.Reason, "principal") {
		t.Fatalf("reason = %q", refusal.Reason)
	}
}

func TestAuthorizeKeysUseThePermissionRegistry(t *testing.T) {
	cases := []struct {
		name     string
		call     agentcore.AgentToolCall
		wantKey  string
		wantType string
		wantID   string
	}{
		{"bash", call("bash", `{"action":"run","command":"pwd"}`), access.KeyShellExec, "session", testSession.String()},
		{"read", call("read", `{"path":"a.txt"}`), access.KeyFileRead, "session", testSession.String()},
		{"edit", call("edit", `{"path":"a.txt"}`), access.KeyFileWrite, "session", testSession.String()},
		{"mcp", call("mcp", `{"action":"call","server":"s","tool":"t"}`), access.KeyMCPUse, "session", testSession.String()},
		{"skills-read", call("skills", `{"action":"ls"}`), access.KeySkillRead, "session", testSession.String()},
		{"skills-manage", call("skills", `{"action":"manage","op":"delete"}`), access.KeySkillManage, "session", testSession.String()},
		{"tasks-write", call("tasks", `{"action":"create","title":"x"}`), access.KeyTaskWrite, "session", testSession.String()},
		{"tasks-read", call("tasks", `{"action":"show","taskId":"t"}`), access.KeyTaskRead, "session", testSession.String()},
		{"approve", call("approve", `{"action":"confirm","prompt":"ok?"}`), access.KeyApprovalWrite, "session", testSession.String()},
		{"notify", call("notify", `{"action":"push","text":"x"}`), access.KeyNotificationWrite, "session", testSession.String()},
		{"creation", call("creation", `{"action":"catalog"}`), access.KeyPluginInvoke, "session", testSession.String()},
		{"creation-install", call("creation", `{"action":"install","id":"demo.panel"}`), access.KeyPluginLifecycleInstall, "session", testSession.String()},
		{"media", call("image_generate", `{"prompt":"x"}`), access.KeyMediaInvoke, "session", testSession.String()},
		{"decision", call("decision_ask", `{}`), access.KeyDecisionAsk, "session", testSession.String()},
		{"vision", call("vision_ground", `{}`), access.KeyVisionGround, "session", testSession.String()},
		{"plugin-tool", call("vendor_tool", `{}`), access.KeyPluginInvoke, "session", testSession.String()},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			fake := &fakeAccess{principal: access.Principal{TenantID: testTenant, AccountID: testAccount}}
			auth := newTestAuthorizer(t, fake)
			if err := auth.AuthorizeToolCall(context.Background(), testScope, test.call); err != nil {
				t.Fatalf("authorize: %v", err)
			}
			if len(fake.authorized) != 1 {
				t.Fatalf("authorize calls = %d, want 1", len(fake.authorized))
			}
			got := fake.authorized[0]
			if got.Key != test.wantKey {
				t.Fatalf("key = %q, want %q", got.Key, test.wantKey)
			}
			if got.Resource.Type != test.wantType || got.Resource.ID != test.wantID {
				t.Fatalf("resource = %+v, want %s/%s", got.Resource, test.wantType, test.wantID)
			}
			if got.Principal.AccountID != testAccount || got.Principal.TenantID != testTenant {
				t.Fatalf("principal = %+v", got.Principal)
			}
		})
	}
}

func TestCreationInstallNeedsLifecycleKey(t *testing.T) {
	denied := access.KeyPluginLifecycleInstall + "/" + testSession.String()
	fake := &fakeAccess{
		principal: access.Principal{TenantID: testTenant, AccountID: testAccount},
		decisions: map[string]access.Decision{
			denied: {Allow: false, Key: access.KeyPluginLifecycleInstall, Reason: access.ReasonMissingKey,
				Detail: "harness holds plugin.invoke but not plugin.lifecycle.install"},
		},
	}
	auth := newTestAuthorizer(t, fake)
	if err := auth.AuthorizeToolCall(context.Background(), testScope,
		call("creation", `{"action":"catalog"}`)); err != nil {
		t.Fatalf("catalog with plugin.invoke: %v", err)
	}
	refusal := wantAccessError(t, auth.AuthorizeToolCall(context.Background(), testScope,
		call("creation", `{"action":"install","id":"demo.panel"}`)), agent.ToolAccessPermissionDenied)
	if refusal.Key != access.KeyPluginLifecycleInstall || refusal.Reason != "missing_key" {
		t.Fatalf("install refusal = %+v", refusal)
	}
}

// vision_ground reads a screen frame and spends a vision provider credential,
// so it requires vision.ground (task 4.2a).
func TestVisionGroundRequiresTheVisionGroundPermission(t *testing.T) {
	denied := access.KeyVisionGround + "/" + testSession.String()
	fake := &fakeAccess{
		principal: access.Principal{TenantID: testTenant, AccountID: testAccount},
		decisions: map[string]access.Decision{
			denied: {
				Allow: false, Key: access.KeyVisionGround, Reason: access.ReasonMissingKey,
				Detail: "harness holds no vision.ground",
			},
		},
	}
	auth := newTestAuthorizer(t, fake)
	refusal := wantAccessError(t, auth.AuthorizeToolCall(context.Background(), testScope,
		call("vision_ground", `{}`)), agent.ToolAccessPermissionDenied)
	if refusal.Key != access.KeyVisionGround || refusal.Reason != "missing_key" {
		t.Fatalf("vision refusal = %+v", refusal)
	}

	fake.decisions = nil
	if err := auth.AuthorizeToolCall(context.Background(), testScope, call("vision_ground", `{}`)); err != nil {
		t.Fatalf("vision.ground grant refused: %v", err)
	}
	if len(fake.authorized) != 2 || fake.authorized[1].Key != access.KeyVisionGround {
		t.Fatalf("authorize calls = %+v", fake.authorized)
	}
}

// decision_ask spends the decision-model credential, so the authorizer must
// require decision.ask. A caller without it is a typed permission refusal (the
// tool never runs); holding it lets the same call proceed (task 4.1).
func TestDecisionAskRequiresTheDecisionAskPermission(t *testing.T) {
	denied := access.KeyDecisionAsk + "/" + testSession.String()
	fake := &fakeAccess{
		principal: access.Principal{TenantID: testTenant, AccountID: testAccount},
		decisions: map[string]access.Decision{
			denied: {
				Allow: false, Key: access.KeyDecisionAsk, Reason: access.ReasonMissingKey,
				Detail: "harness holds no decision.ask",
			},
		},
	}
	auth := newTestAuthorizer(t, fake)
	refusal := wantAccessError(t, auth.AuthorizeToolCall(context.Background(), testScope,
		call("decision_ask", `{}`)), agent.ToolAccessPermissionDenied)
	if refusal.Key != access.KeyDecisionAsk || refusal.Reason != "missing_key" {
		t.Fatalf("decision refusal = %+v", refusal)
	}

	// The same call with the key granted reaches the provider seam.
	fake.decisions = nil
	if err := auth.AuthorizeToolCall(context.Background(), testScope, call("decision_ask", `{}`)); err != nil {
		t.Fatalf("decision.ask grant refused: %v", err)
	}
	if len(fake.authorized) != 2 || fake.authorized[1].Key != access.KeyDecisionAsk {
		t.Fatalf("authorize calls = %+v", fake.authorized)
	}
}

func TestNamedSessionIsTheResource(t *testing.T) {
	other := uuid.MustParse("44444444-4444-4444-4444-444444444444")
	fake := &fakeAccess{principal: access.Principal{TenantID: testTenant, AccountID: testAccount}}
	auth := newTestAuthorizer(t, fake)
	if err := auth.AuthorizeToolCall(context.Background(), testScope,
		call("tasks", `{"action":"list","sessionId":"`+other.String()+`"}`)); err != nil {
		t.Fatal(err)
	}
	if len(fake.authorized) != 1 || fake.authorized[0].Resource.ID != other.String() || fake.authorized[0].Key != access.KeyTaskRead {
		t.Fatalf("authorize = %+v", fake.authorized)
	}
}

func TestNotifyListCrossSessionAlsoNeedsSessionRead(t *testing.T) {
	other := uuid.MustParse("44444444-4444-4444-4444-444444444444")
	fake := &fakeAccess{principal: access.Principal{TenantID: testTenant, AccountID: testAccount}}
	auth := newTestAuthorizer(t, fake)
	if err := auth.AuthorizeToolCall(context.Background(), testScope,
		call("notify", `{"action":"list","sessionId":"`+other.String()+`"}`)); err != nil {
		t.Fatal(err)
	}
	if len(fake.authorized) != 2 {
		t.Fatalf("authorize calls = %d, want 2: %+v", len(fake.authorized), fake.authorized)
	}
	if fake.authorized[0].Key != access.KeyNotificationRead || fake.authorized[0].Resource.ID != testSession.String() {
		t.Fatalf("first decision = %+v", fake.authorized[0])
	}
	if fake.authorized[1].Key != access.KeySessionRead || fake.authorized[1].Resource.ID != other.String() {
		t.Fatalf("second decision = %+v", fake.authorized[1])
	}
}

func TestReadCrossSessionAlsoNeedsSessionRead(t *testing.T) {
	other := uuid.MustParse("44444444-4444-4444-4444-444444444444")
	fake := &fakeAccess{principal: access.Principal{TenantID: testTenant, AccountID: testAccount}}
	auth := newTestAuthorizer(t, fake)
	if err := auth.AuthorizeToolCall(context.Background(), testScope,
		call("read", `{"path":"artifacts/a.html","sessionId":"`+other.String()+`"}`)); err != nil {
		t.Fatal(err)
	}
	if len(fake.authorized) != 2 {
		t.Fatalf("authorize calls = %d, want 2: %+v", len(fake.authorized), fake.authorized)
	}
	// file.read still applies to the ambient session: a coarse tenant-level
	// grant is not turned into an unauthenticated cross-session byte read.
	if fake.authorized[0].Key != access.KeyFileRead || fake.authorized[0].Resource.ID != testSession.String() {
		t.Fatalf("first decision = %+v", fake.authorized[0])
	}
	// The named session additionally needs session.read on THAT session.
	if fake.authorized[1].Key != access.KeySessionRead || fake.authorized[1].Resource.ID != other.String() {
		t.Fatalf("second decision = %+v", fake.authorized[1])
	}
}

func TestReadWithoutNamedSessionStaysAmbient(t *testing.T) {
	for _, args := range []string{
		`{"path":"a.html"}`,
		// A sessionId equal to the ambient session is not a cross-session read.
		`{"path":"a.html","sessionId":"` + testSession.String() + `"}`,
	} {
		fake := &fakeAccess{principal: access.Principal{TenantID: testTenant, AccountID: testAccount}}
		auth := newTestAuthorizer(t, fake)
		if err := auth.AuthorizeToolCall(context.Background(), testScope, call("read", args)); err != nil {
			t.Fatal(err)
		}
		if len(fake.authorized) != 1 {
			t.Fatalf("args %s: authorize calls = %+v, want one ambient requirement", args, fake.authorized)
		}
		if fake.authorized[0].Key != access.KeyFileRead || fake.authorized[0].Resource.ID != testSession.String() {
			t.Fatalf("args %s: decision = %+v", args, fake.authorized[0])
		}
	}
}

func TestReadCrossSessionDeniedWithoutTargetSessionRead(t *testing.T) {
	other := uuid.MustParse("44444444-4444-4444-4444-444444444444")
	fake := &fakeAccess{
		principal: access.Principal{TenantID: testTenant, AccountID: testAccount},
		decisions: map[string]access.Decision{
			access.KeySessionRead + "/" + other.String(): {
				Allow: false, Key: access.KeySessionRead, Reason: access.ReasonMissingRelation,
				Detail: "no relation satisfies session.read",
			},
		},
	}
	auth := newTestAuthorizer(t, fake)
	refusal := wantAccessError(t, auth.AuthorizeToolCall(context.Background(), testScope,
		call("read", `{"path":"a.html","sessionId":"`+other.String()+`"}`)), agent.ToolAccessPermissionDenied)
	if refusal.Key != access.KeySessionRead || refusal.Reason != string(access.ReasonMissingRelation) {
		t.Fatalf("refusal = %+v", refusal)
	}
	// No byte read happens after the session.read denial: the authorizer stops
	// at the first denied requirement, and the target is named only in the
	// decision it made.
	if len(fake.authorized) != 2 || fake.authorized[1].Resource.ID != other.String() {
		t.Fatalf("authorize = %+v", fake.authorized)
	}
}

// read's new sessionId argument must not change any other tool's decision
// shape: unknown arguments are ignored by the resource resolver.
func TestReadSessionIDDoesNotLeakIntoOtherTools(t *testing.T) {
	other := uuid.MustParse("44444444-4444-4444-4444-444444444444")
	fake := &fakeAccess{principal: access.Principal{TenantID: testTenant, AccountID: testAccount}}
	auth := newTestAuthorizer(t, fake)
	if err := auth.AuthorizeToolCall(context.Background(), testScope,
		call("write", `{"path":"a.html","sessionId":"`+other.String()+`"}`)); err != nil {
		t.Fatal(err)
	}
	if len(fake.authorized) != 1 {
		t.Fatalf("write with a sessionId got %d requirements: %+v", len(fake.authorized), fake.authorized)
	}
	if fake.authorized[0].Key != access.KeyFileWrite || fake.authorized[0].Resource.ID != testSession.String() {
		t.Fatalf("decision = %+v, want ambient file.write", fake.authorized[0])
	}
}

func TestEngineDenialKeepsItsReason(t *testing.T) {
	fake := &fakeAccess{
		principal: access.Principal{TenantID: testTenant, AccountID: testAccount},
		decisions: map[string]access.Decision{
			access.KeyShellExec + "/" + testSession.String(): {
				Allow: false, Key: access.KeyShellExec, Reason: access.ReasonMissingKey, Detail: "harness does not include shell.exec",
			},
		},
	}
	auth := newTestAuthorizer(t, fake)
	refusal := wantAccessError(t, auth.AuthorizeToolCall(context.Background(), testScope, call("bash", `{"action":"run"}`)), agent.ToolAccessPermissionDenied)
	if refusal.Key != access.KeyShellExec || refusal.Reason != "missing_key" {
		t.Fatalf("refusal = %+v", refusal)
	}
	if len(fake.audits) != 0 {
		t.Fatalf("a denied call was audited as accepted: %+v", fake.audits)
	}
}

func TestAgentSpawnTargetsTheNamedOrOwnBot(t *testing.T) {
	t.Run("explicit target", func(t *testing.T) {
		fake := &fakeAccess{principal: access.Principal{TenantID: testTenant, AccountID: testAccount, BotID: "captain-1"}}
		auth := newTestAuthorizer(t, fake)
		if err := auth.AuthorizeToolCall(context.Background(), testScope,
			call("agent", `{"action":"spawn","task":"x","botId":"member-1"}`)); err != nil {
			t.Fatal(err)
		}
		if len(fake.authorized) != 1 || fake.authorized[0].Key != access.KeyBotInvoke ||
			fake.authorized[0].Resource.Type != "bot" || fake.authorized[0].Resource.ID != "member-1" {
			t.Fatalf("authorize = %+v", fake.authorized)
		}
		if len(fake.audits) != 1 || fake.audits[0].BotID != "member-1" || fake.audits[0].Result != "authorized" {
			t.Fatalf("audits = %+v", fake.audits)
		}
	})
	t.Run("own bot", func(t *testing.T) {
		fake := &fakeAccess{principal: access.Principal{TenantID: testTenant, AccountID: testAccount, BotID: "captain-1"}}
		auth := newTestAuthorizer(t, fake)
		if err := auth.AuthorizeToolCall(context.Background(), testScope, call("agent", `{"action":"spawn","task":"x"}`)); err != nil {
			t.Fatal(err)
		}
		if len(fake.authorized) != 1 || fake.authorized[0].Resource.ID != "captain-1" {
			t.Fatalf("authorize = %+v", fake.authorized)
		}
		if len(fake.audits) != 1 || fake.audits[0].BotID != "captain-1" {
			t.Fatalf("audits = %+v", fake.audits)
		}
	})
	t.Run("no bot identity", func(t *testing.T) {
		fake := &fakeAccess{principal: access.Principal{TenantID: testTenant, AccountID: testAccount}}
		auth := newTestAuthorizer(t, fake)
		refusal := wantAccessError(t, auth.AuthorizeToolCall(context.Background(), testScope,
			call("agent", `{"action":"spawn","task":"x"}`)), agent.ToolAccessPermissionDenied)
		if refusal.Key != access.KeyBotInvoke || refusal.Reason != string(access.ReasonMissingRelation) {
			t.Fatalf("refusal = %+v", refusal)
		}
		if len(fake.authorized) != 0 {
			t.Fatalf("an unresolved target reached the engine: %+v", fake.authorized)
		}
		if len(fake.denied) != 1 || fake.denied[0].Decision.Reason != access.ReasonMissingRelation {
			t.Fatalf("audit = %+v", fake.denied)
		}
	})
}

// TestAgentSelectionAgentIDIsATarget pins the P1-1 fix: the backend prefers a
// non-empty selection fact over the top-level agentId, so selection.agentId is
// a bot.invoke target (and is audited), not just the top-level field.
func TestAgentSelectionAgentIDIsATarget(t *testing.T) {
	child := uuid.MustParse("55555555-5555-5555-5555-555555555555")
	cases := []struct {
		name       string
		call       agentcore.AgentToolCall
		wantBots   []string
		wantAudits []string
	}{
		{
			name:       "spawn selection",
			call:       call("agent", `{"action":"spawn","task":"x","selection":{"botId":"member-1"}}`),
			wantBots:   []string{"member-1"},
			wantAudits: []string{"member-1"},
		},
		{
			name:       "fork selection",
			call:       call("agent", `{"action":"fork","eventSeq":1,"task":"x","selection":{"botId":"member-1"}}`),
			wantBots:   []string{"member-1"},
			wantAudits: []string{"member-1"},
		},
		{
			name:       "resume selection plus child owner",
			call:       call("agent", `{"action":"resume","sessionId":"`+child.String()+`","selection":{"botId":"member-1"}}`),
			wantBots:   []string{"member-1", "captain-1"},
			wantAudits: []string{"member-1", "captain-1"},
		},
		{
			name:       "top level and selection union",
			call:       call("agent", `{"action":"spawn","task":"x","botId":"other-1","selection":{"botId":"member-1"}}`),
			wantBots:   []string{"other-1", "member-1"},
			wantAudits: []string{"other-1", "member-1"},
		},
		{
			name:       "team selection decides its own captain",
			call:       call("agent", `{"action":"spawn","task":"x","selection":{"teamBotId":"team-1","botId":"member-1"}}`),
			wantBots:   []string{"captain-1"},
			wantAudits: []string{"captain-1"},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			fake := &fakeAccess{
				principal: access.Principal{TenantID: testTenant, AccountID: testAccount, BotID: "captain-1"},
				botIDs:    map[uuid.UUID]string{child: "captain-1"},
			}
			auth := newTestAuthorizer(t, fake)
			if err := auth.AuthorizeToolCall(context.Background(), testScope, test.call); err != nil {
				t.Fatalf("authorize: %v", err)
			}
			if len(fake.authorized) != len(test.wantBots) {
				t.Fatalf("authorize calls = %+v, want bots %v", fake.authorized, test.wantBots)
			}
			for i, want := range test.wantBots {
				if fake.authorized[i].Key != access.KeyBotInvoke || fake.authorized[i].Resource.Type != "bot" || fake.authorized[i].Resource.ID != want {
					t.Fatalf("decision[%d] = %+v, want bot/%s", i, fake.authorized[i], want)
				}
			}
			if len(fake.audits) != len(test.wantAudits) {
				t.Fatalf("audits = %+v, want %v", fake.audits, test.wantAudits)
			}
			for i, want := range test.wantAudits {
				if fake.audits[i].BotID != want || fake.audits[i].Result != "authorized" {
					t.Fatalf("audit[%d] = %+v, want %s authorized", i, fake.audits[i], want)
				}
			}
		})
	}
}

// TestAgentSelectionTargetDenialStopsBeforeAudit is the negative half: a denied
// selection target never produces an accepted invocation audit.
func TestAgentSelectionTargetDenialStopsBeforeAudit(t *testing.T) {
	fake := &fakeAccess{
		principal: access.Principal{TenantID: testTenant, AccountID: testAccount, BotID: "captain-1"},
		decisions: map[string]access.Decision{
			access.KeyBotInvoke + "/member-1": {
				Allow: false, Key: access.KeyBotInvoke, Reason: access.ReasonMissingRelation,
			},
		},
	}
	auth := newTestAuthorizer(t, fake)
	refusal := wantAccessError(t, auth.AuthorizeToolCall(context.Background(), testScope,
		call("agent", `{"action":"fork","eventSeq":1,"task":"x","selection":{"botId":"member-1"}}`)), agent.ToolAccessPermissionDenied)
	if refusal.Key != access.KeyBotInvoke || refusal.Reason != string(access.ReasonMissingRelation) {
		t.Fatalf("refusal = %+v", refusal)
	}
	if len(fake.audits) != 0 {
		t.Fatalf("denied selection target was audited as accepted: %+v", fake.audits)
	}
}

func TestAgentChildSessionResolvesItsOwner(t *testing.T) {
	child := uuid.MustParse("55555555-5555-5555-5555-555555555555")
	fake := &fakeAccess{
		principal: access.Principal{TenantID: testTenant, AccountID: testAccount, BotID: "captain-1"},
		botIDs:    map[uuid.UUID]string{child: "member-1"},
	}
	auth := newTestAuthorizer(t, fake)
	if err := auth.AuthorizeToolCall(context.Background(), testScope,
		call("agent", `{"action":"resume","sessionId":"`+child.String()+`"}`)); err != nil {
		t.Fatal(err)
	}
	if len(fake.authorized) != 1 || fake.authorized[0].Resource.ID != "member-1" || fake.authorized[0].Key != access.KeyBotInvoke {
		t.Fatalf("authorize = %+v", fake.authorized)
	}
}

func TestAgentUnknownChildDeniesWithoutExistenceLeak(t *testing.T) {
	child := uuid.MustParse("55555555-5555-5555-5555-555555555555")
	fake := &fakeAccess{
		principal: access.Principal{TenantID: testTenant, AccountID: testAccount, BotID: "captain-1"},
		botIDs:    map[uuid.UUID]string{},
	}
	auth := newTestAuthorizer(t, fake)
	refusal := wantAccessError(t, auth.AuthorizeToolCall(context.Background(), testScope,
		call("agent", `{"action":"status","sessionId":"`+child.String()+`"}`)), agent.ToolAccessPermissionDenied)
	if refusal.Reason != string(access.ReasonMissingRelation) {
		t.Fatalf("reason = %q, want missing_relation", refusal.Reason)
	}
	if strings.Contains(strings.ToLower(refusal.Error()), "not found") {
		t.Fatalf("the refusal leaks existence: %v", refusal)
	}
	if len(fake.authorized) != 0 {
		t.Fatalf("an unknown child reached the engine: %+v", fake.authorized)
	}
	if len(fake.denied) != 1 {
		t.Fatalf("policy denial was not audited: %+v", fake.denied)
	}
}

func TestAgentSpawnEngineDenialStopsBeforeAudit(t *testing.T) {
	fake := &fakeAccess{
		principal: access.Principal{TenantID: testTenant, AccountID: testAccount, BotID: "captain-1"},
		decisions: map[string]access.Decision{
			access.KeyBotInvoke + "/member-1": {
				Allow: false, Key: access.KeyBotInvoke, Reason: access.ReasonMissingRelation,
			},
		},
	}
	auth := newTestAuthorizer(t, fake)
	refusal := wantAccessError(t, auth.AuthorizeToolCall(context.Background(), testScope,
		call("agent", `{"action":"spawn","task":"x","botId":"member-1"}`)), agent.ToolAccessPermissionDenied)
	if refusal.Key != access.KeyBotInvoke || refusal.Reason != string(access.ReasonMissingRelation) {
		t.Fatalf("refusal = %+v", refusal)
	}
	if len(fake.audits) != 0 {
		t.Fatalf("denied invocation was audited as accepted: %+v", fake.audits)
	}
}

func TestInvokeAuditFailureFailsClosed(t *testing.T) {
	fake := &fakeAccess{
		principal: access.Principal{TenantID: testTenant, AccountID: testAccount, BotID: "captain-1"},
		auditErr:  errors.New("audit stream down"),
	}
	auth := newTestAuthorizer(t, fake)
	refusal := wantAccessError(t, auth.AuthorizeToolCall(context.Background(), testScope,
		call("agent", `{"action":"spawn","task":"x","botId":"member-1"}`)), agent.ToolAccessUnavailable)
	if refusal.Reason != "invoke_audit_failed" {
		t.Fatalf("reason = %q", refusal.Reason)
	}
}

func TestUnknownAgentActionStillChecksItsTarget(t *testing.T) {
	fake := &fakeAccess{principal: access.Principal{TenantID: testTenant, AccountID: testAccount, BotID: "captain-1"}}
	auth := newTestAuthorizer(t, fake)
	if err := auth.AuthorizeToolCall(context.Background(), testScope,
		call("agent", `{"action":"bogus","botId":"member-1"}`)); err != nil {
		t.Fatal(err)
	}
	if len(fake.authorized) != 1 || fake.authorized[0].Key != access.KeyBotInvoke || fake.authorized[0].Resource.ID != "member-1" {
		t.Fatalf("authorize = %+v", fake.authorized)
	}
}

// TestSuperagentWorkerToolsNeedTaskWrite pins the two product extra tools to
// the same worker boundary as the HTTP report/ask routes: task.write on the
// ambient session. A denial must not be audited as accepted.
func TestSuperagentWorkerToolsNeedTaskWrite(t *testing.T) {
	for _, tool := range []string{toolsurface.Report, toolsurface.Ask} {
		t.Run(tool, func(t *testing.T) {
			fake := &fakeAccess{
				principal: access.Principal{TenantID: testTenant, AccountID: testAccount, BotID: "worker-1"},
				decisions: map[string]access.Decision{
					access.KeyTaskWrite + "/" + testSession.String(): {
						Allow: false, Key: access.KeyTaskWrite, Reason: access.ReasonMissingKey,
						Detail: "the worker harness does not include task.write",
					},
				},
			}
			auth := newTestAuthorizer(t, fake)
			refusal := wantAccessError(t,
				auth.AuthorizeToolCall(context.Background(), testScope, call(tool, `{"prompt":"q","state":"progress"}`)),
				agent.ToolAccessPermissionDenied)
			if refusal.Key != access.KeyTaskWrite {
				t.Fatalf("%s refusal key = %q, want %q", tool, refusal.Key, access.KeyTaskWrite)
			}
			if len(fake.authorized) != 1 || fake.authorized[0].Resource.Type != "session" || fake.authorized[0].Resource.ID != testSession.String() {
				t.Fatalf("%s authorization resource = %+v", tool, fake.authorized)
			}
			if len(fake.audits) != 0 {
				t.Fatalf("%s denial was audited as accepted: %+v", tool, fake.audits)
			}
		})
	}
}

// TestEveryDeclaredToolAuthorizes is the surface-level completeness check: a
// call for every declared tool/action reaches the engine with a key from the
// access registry. It catches a tool that was added to the surface but left
// outside the runtime authorization path.
func TestEveryDeclaredToolAuthorizes(t *testing.T) {
	for _, entry := range toolsurface.ToolPermissionManifest() {
		t.Run(entry.Tool+"."+entry.Action, func(t *testing.T) {
			fake := &fakeAccess{principal: access.Principal{TenantID: testTenant, AccountID: testAccount, BotID: "captain-1"}}
			auth := newTestAuthorizer(t, fake)
			args := map[string]any{}
			if entry.Action != "" {
				args["action"] = entry.Action
			}
			// The agent tool resolves a target; give its spawn/fork actions the
			// run's own Bot so the test exercises the target path too.
			if entry.Tool == toolsurface.Agent && (entry.Action == toolsurface.ActionSpawn || entry.Action == toolsurface.ActionFork) {
				args["task"] = "x"
			}
			raw, err := json.Marshal(args)
			if err != nil {
				t.Fatal(err)
			}
			if err := auth.AuthorizeToolCall(context.Background(), testScope,
				agentcore.AgentToolCall{ID: "c", Name: entry.Tool, Arguments: raw}); err != nil {
				t.Fatalf("authorize %s.%s: %v", entry.Tool, entry.Action, err)
			}
			if len(fake.authorized) == 0 {
				t.Fatalf("%s.%s reached no authorization decision", entry.Tool, entry.Action)
			}
			if fake.authorized[0].Key != entry.Key {
				t.Fatalf("%s.%s key = %q, want %q", entry.Tool, entry.Action, fake.authorized[0].Key, entry.Key)
			}
		})
	}
}

// TestOwnerUpdateBotWithPermissionsNeedsGrantKey pins the args-aware
// requirement: the registry gate for update_bot is bot.manage, and a call that
// carries a permissions field must also hold account.permission.grant. The
// handler checks it too; requiring it at the seam closes a direct-call bypass.
func TestOwnerUpdateBotWithPermissionsNeedsGrantKey(t *testing.T) {
	t.Run("without permissions", func(t *testing.T) {
		fake := &fakeAccess{principal: access.Principal{TenantID: testTenant, AccountID: testAccount}}
		auth := newTestAuthorizer(t, fake)
		if err := auth.AuthorizeToolCall(context.Background(), testScope,
			call(toolsurface.Owner, `{"action":"update_bot","botId":"b1","name":"renamed"}`)); err != nil {
			t.Fatal(err)
		}
		if len(fake.authorized) != 1 {
			t.Fatalf("authorize calls = %+v, want one", fake.authorized)
		}
		if fake.authorized[0].Key != access.KeyBotManage {
			t.Fatalf("key = %q, want %q", fake.authorized[0].Key, access.KeyBotManage)
		}
	})
	t.Run("with permissions", func(t *testing.T) {
		fake := &fakeAccess{principal: access.Principal{TenantID: testTenant, AccountID: testAccount}}
		auth := newTestAuthorizer(t, fake)
		if err := auth.AuthorizeToolCall(context.Background(), testScope,
			call(toolsurface.Owner, `{"action":"update_bot","botId":"b1","permissions":["file.read"]}`)); err != nil {
			t.Fatal(err)
		}
		if len(fake.authorized) != 2 {
			t.Fatalf("authorize calls = %+v, want bot.manage + account.permission.grant", fake.authorized)
		}
		if fake.authorized[0].Key != access.KeyBotManage || fake.authorized[1].Key != access.KeyAccountPermissionGrant {
			t.Fatalf("keys = [%q %q], want [%q %q]", fake.authorized[0].Key, fake.authorized[1].Key,
				access.KeyBotManage, access.KeyAccountPermissionGrant)
		}
	})
	t.Run("denied grant key", func(t *testing.T) {
		// Negative control: bot.manage alone is not enough; the second
		// requirement must be able to stop the call by itself.
		fake := &fakeAccess{
			principal: access.Principal{TenantID: testTenant, AccountID: testAccount},
			decisions: map[string]access.Decision{
				access.KeyAccountPermissionGrant + "/" + testSession.String(): {
					Allow: false, Key: access.KeyAccountPermissionGrant, Reason: access.ReasonMissingKey,
					Detail: "the caller may manage bots but not grant account permissions",
				},
			},
		}
		auth := newTestAuthorizer(t, fake)
		refusal := wantAccessError(t, auth.AuthorizeToolCall(context.Background(), testScope,
			call(toolsurface.Owner, `{"action":"update_bot","botId":"b1","permissions":["file.read"]}`)),
			agent.ToolAccessPermissionDenied)
		if refusal.Key != access.KeyAccountPermissionGrant || refusal.Reason != string(access.ReasonMissingKey) {
			t.Fatalf("refusal = %+v, want the grant key denial", refusal)
		}
		if len(fake.authorized) != 2 {
			t.Fatalf("authorize calls = %+v, want both requirements attempted", fake.authorized)
		}
	})
}

// TestBrowserToolRequiresBrowserUse pins S3.2 at the authorization seam: every
// closed browser action requires browser.use, and a denial stops before the
// backend could dispatch (the authorizer never calls the tool). A Harness
// narrowing that drops browser.use is the same missing-key denial.
func TestBrowserToolRequiresBrowserUse(t *testing.T) {
	for _, action := range toolsurface.BrowserActions() {
		t.Run(action, func(t *testing.T) {
			fake := &fakeAccess{principal: access.Principal{TenantID: testTenant, AccountID: testAccount, BotID: "bot-1"}}
			auth := newTestAuthorizer(t, fake)
			args := `{"action":"` + action + `"}`
			if err := auth.AuthorizeToolCall(context.Background(), testScope, call("browser", args)); err != nil {
				t.Fatalf("browser.%s grant refused: %v", action, err)
			}
			if len(fake.authorized) != 1 || fake.authorized[0].Key != access.KeyBrowserUse {
				t.Fatalf("authorize calls = %+v, want one browser.use decision", fake.authorized)
			}
			if fake.authorized[0].Resource.Type != "session" || fake.authorized[0].Resource.ID != testSession.String() {
				t.Fatalf("resource = %+v, want ambient session", fake.authorized[0].Resource)
			}
		})
	}

	// Missing browser.use (or Harness narrowing) denies before the backend runs.
	args := `{"action":"open","url":"https://example.test/"}`
	fake := &fakeAccess{
		principal: access.Principal{TenantID: testTenant, AccountID: testAccount, BotID: "bot-1"},
		decisions: map[string]access.Decision{
			access.KeyBrowserUse + "/" + testSession.String(): {
				Allow: false, Key: access.KeyBrowserUse, Reason: access.ReasonMissingKey,
				Detail: "harness holds no browser.use",
			},
		},
	}
	auth := newTestAuthorizer(t, fake)
	refusal := wantAccessError(t, auth.AuthorizeToolCall(context.Background(), testScope, call("browser", args)),
		agent.ToolAccessPermissionDenied)
	if refusal.Key != access.KeyBrowserUse || refusal.Reason != "missing_key" {
		t.Fatalf("refusal = %+v", refusal)
	}
	if len(fake.audits) != 0 {
		t.Fatalf("a denied browser call was audited as accepted: %+v", fake.audits)
	}

	// An unknown/omitted action on the known browser tool still needs the
	// fail-closed base key browser.use; it cannot probe for free.
	for _, raw := range []string{`{"action":"bogus"}`, `{}`} {
		probe := &fakeAccess{principal: access.Principal{TenantID: testTenant, AccountID: testAccount, BotID: "bot-1"}}
		probeAuth := newTestAuthorizer(t, probe)
		if err := probeAuth.AuthorizeToolCall(context.Background(), testScope, call("browser", raw)); err != nil {
			t.Fatalf("browser probe %s refused: %v", raw, err)
		}
		if len(probe.authorized) != 1 || probe.authorized[0].Key != access.KeyBrowserUse {
			t.Fatalf("browser probe %s = %+v, want browser.use", raw, probe.authorized)
		}
	}
}
