package harnessapi

// Session-scope executable permission policy surface and consent (change
// keel-bash-host-exec, #621; Slice S3, task 3.4). These tests drive the real
// HTTP handlers over a real SQLite identity store and real access bridge:
//
//   - manual set/update/delete of a `session` subject narrowing policy;
//   - loosening governed by the operator consent handle, refusal/approval
//     audit rows, denial of caller-minted and machine-answered handles;
//   - the session subject's effective chain resolved through durable ownership
//     (session -> bot -> account -> tenant), not just the subject row;
//   - a child session's principal cannot loosen its own session policy;
//   - tenant isolation at the HTTP layer;
//   - forbidden-without-key and invalid document/unknown field refusals.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/policyconsent"
	"github.com/jixoai/keel/internal/store"
)

type sessionPolicyTenant struct {
	tenant     uuid.UUID
	admin      store.AccountRecord
	viewer     store.AccountRecord
	botID      string
	botAccount store.AccountRecord
	parent     uuid.UUID
	child      uuid.UUID
	sibling    uuid.UUID
}

type sessionPolicyWorld struct {
	t       *testing.T
	st      *store.Store
	broker  *harnessext.DecisionBroker
	server  *httptest.Server
	root    string
	tenants []sessionPolicyTenant
	byID    map[uuid.UUID]*sessionPolicyTenant
}

func sessionPolicyTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newSessionPolicyWorld(t *testing.T, tenantCount int) *sessionPolicyWorld {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "session-policies.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	root := t.TempDir()
	for _, name := range []string{"node", "git", "vite"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{Logger: sessionPolicyTestLogger()})
	t.Cleanup(broker.Close)
	bridge, err := accesswire.NewBridge(st, sessionPolicyTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	world := &sessionPolicyWorld{t: t, st: st, broker: broker, root: root, byID: map[uuid.UUID]*sessionPolicyTenant{}}
	if tenantCount < 1 {
		tenantCount = 1
	}
	for index := 0; index < tenantCount; index++ {
		world.tenants = append(world.tenants, world.seedTenant(index))
	}
	for index := range world.tenants {
		entry := &world.tenants[index]
		world.byID[entry.tenant] = entry
	}
	api := New(Config{
		Identity:              st,
		Access:                bridge,
		Decisions:             broker,
		PermissionPolicies:    st,
		PolicyExecutableRoots: []string{root},
		Logger:                sessionPolicyTestLogger(),
	})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tenantID, err := uuid.Parse(strings.TrimSpace(r.Header.Get("X-Tenant-ID")))
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "X-Tenant-ID is required"})
			return
		}
		entry, ok := world.byID[tenantID]
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unknown test tenant"})
			return
		}
		var edge auth.Principal
		switch strings.TrimSpace(r.Header.Get("X-Test-Role")) {
		case "bot":
			edge = auth.Principal{Kind: auth.PrincipalBot, TenantID: tenantID, AccountID: entry.botAccount.ID, BotID: entry.botID}
		case "viewer":
			edge = auth.Principal{Kind: auth.PrincipalHuman, TenantID: tenantID, AccountID: entry.viewer.ID}
		default:
			edge = auth.Principal{Kind: auth.PrincipalHuman, TenantID: tenantID, AccountID: entry.admin.ID, IsSuperAdmin: true}
		}
		api.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), edge)))
	})
	world.server = httptest.NewServer(handler)
	t.Cleanup(world.server.Close)
	return world
}

func (w *sessionPolicyWorld) seedTenant(index int) sessionPolicyTenant {
	w.t.Helper()
	ctx := context.Background()
	tenant := uuid.New()
	if created, err := w.st.CreateTenantReport(ctx, tenant, "session-policy-"+tenant.String()[:8]); err != nil || !created {
		w.t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if err := accesswire.EnsureBuiltinGroups(ctx, w.st, tenant); err != nil {
		w.t.Fatalf("seed builtin groups: %v", err)
	}
	admin, err := w.st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "admin-" + tenant.String()[:8],
		DisplayName: "Admin", Kind: "human", IsSuperAdmin: true,
	})
	if err != nil {
		w.t.Fatalf("create admin: %v", err)
	}
	viewer, err := w.st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "viewer-" + tenant.String()[:8],
		DisplayName: "Viewer", Kind: "human",
	})
	if err != nil {
		w.t.Fatalf("create viewer: %v", err)
	}
	botAccount, err := w.st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "bot-account-" + tenant.String()[:8],
		DisplayName: "Bot Account", Kind: "bot",
	})
	if err != nil {
		w.t.Fatalf("create bot account: %v", err)
	}
	role, err := w.st.CreateRole(ctx, store.RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "Worker"})
	if err != nil {
		w.t.Fatalf("create role: %v", err)
	}
	profile, err := w.st.CreateProfile(ctx, store.ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: botAccount.ID, RoleID: role.ID,
	})
	if err != nil {
		w.t.Fatalf("create profile: %v", err)
	}
	botID := "bot-" + tenant.String()[:8]
	if _, err := w.st.CreateBotWithOwner(ctx, store.BotRecord{
		TenantID: tenant, ID: botID, Name: "Worker", ProfileID: profile.ID,
		ModelKind:    "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness:      json.RawMessage(`{"tools":["bash"],"context":{"permissions":["shell.exec.policy","shell.exec","session.write"]}}`),
	}, botAccount.ID, admin.ID); err != nil {
		w.t.Fatalf("create bot: %v", err)
	}
	if err := w.st.CreateAccountGrants(ctx, tenant, botAccount.ID, []store.GrantKeyScope{
		{Key: access.KeyShellExecPolicy, Scope: string(access.ScopeTenant)},
		{Key: access.KeyShellExec, Scope: string(access.ScopeTenant)},
		{Key: access.KeySessionWrite, Scope: string(access.ScopeTenant)},
	}, admin.ID); err != nil {
		w.t.Fatalf("grant bot account: %v", err)
	}
	parent, child, sibling := uuid.New(), uuid.New(), uuid.New()
	for _, sessionID := range []uuid.UUID{parent, child, sibling} {
		if err := w.st.CreateOwnedSession(ctx, store.SessionOwnership{
			TenantID: tenant, SessionID: sessionID, BotID: botID,
			AccountID: botAccount.ID, CreatedByAccountID: admin.ID,
		}); err != nil {
			w.t.Fatalf("create owned session %s: %v", sessionID, err)
		}
	}
	if err := w.st.RecordSubagentLink(ctx, store.SubagentLinkRow{
		TenantID: tenant, SessionID: child, ParentSessionID: parent,
		ModeID: "general", Depth: 1, MaxDepth: -1, MaxChildren: 8,
	}); err != nil {
		w.t.Fatalf("record subagent link: %v", err)
	}
	return sessionPolicyTenant{
		tenant: tenant, admin: admin, viewer: viewer, botID: botID, botAccount: botAccount,
		parent: parent, child: child, sibling: sibling,
	}
}

func (w *sessionPolicyWorld) do(tenant uuid.UUID, role, method, path string, body any) (int, map[string]any) {
	w.t.Helper()
	raw, status := w.doRaw(tenant, role, method, path, body)
	var out map[string]any
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			w.t.Fatalf("%s %s: decode body (%d): %v raw=%s", method, path, status, err, raw)
		}
	}
	return status, out
}

func (w *sessionPolicyWorld) doRaw(tenant uuid.UUID, role, method, path string, body any) ([]byte, int) {
	w.t.Helper()
	var reader io.Reader
	switch value := body.(type) {
	case nil:
	case string:
		reader = strings.NewReader(value)
	case []byte:
		reader = bytes.NewReader(value)
	default:
		encoded, err := json.Marshal(body)
		if err != nil {
			w.t.Fatal(err)
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequest(method, w.server.URL+path, reader)
	if err != nil {
		w.t.Fatal(err)
	}
	req.Header.Set("X-Tenant-ID", tenant.String())
	if role != "" {
		req.Header.Set("X-Test-Role", role)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := w.server.Client().Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return raw, res.StatusCode
}

func sessionSubject(sessionID uuid.UUID) map[string]any {
	return map[string]any{"kind": "session", "id": sessionID.String()}
}

func TestPermissionPolicySessionSubjectNarrowsAndLooseningConsent(t *testing.T) {
	world := newSessionPolicyWorld(t, 1)
	a := world.tenants[0]
	sessionSubjectBody := sessionSubject(a.parent)

	// Tightening create on the session scope: default deny + allow node.
	status, body := world.do(a.tenant, "admin", http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": sessionSubjectBody, "kind": "shell.host_exec", "default": "deny",
		"rules": []map[string]any{{"mode": "allow", "name": "node"}}, "reason": "narrow parent session",
	})
	if status != http.StatusCreated || body["created"] != true {
		t.Fatalf("create session narrowing = %d %v", status, body)
	}
	policy, _ := body["policy"].(map[string]any)
	if policy == nil || policy["revision"].(float64) != 1 || policy["subject"].(map[string]any)["kind"] != "session" ||
		policy["subject"].(map[string]any)["id"] != a.parent.String() {
		t.Fatalf("created session policy = %v", body)
	}
	policyID := policy["id"].(string)

	// List filter and show by id.
	status, listed := world.do(a.tenant, "admin", http.MethodGet,
		"/v1/permission-policies?subjectKind=session&subjectId="+a.parent.String(), nil)
	if status != http.StatusOK || len(listed["policies"].([]any)) != 1 || listed["policies"].([]any)[0].(map[string]any)["id"] != policyID {
		t.Fatalf("list session policies = %d %v", status, listed)
	}
	status, shown := world.do(a.tenant, "admin", http.MethodGet, "/v1/permission-policies/"+policyID, nil)
	if status != http.StatusOK || shown["policy"].(map[string]any)["id"] != policyID {
		t.Fatalf("show session policy = %d %v", status, shown)
	}

	// A loosening write without a handle is refused typed and opens a durable
	// operator approval question bound to this session scope.
	openBody := map[string]any{
		"subject": sessionSubjectBody, "kind": "shell.host_exec", "default": "allow",
		"rules": []map[string]any{}, "reason": "widen session", "requestId": "session-open-1",
	}
	status, refusal := world.do(a.tenant, "admin", http.MethodPut, "/v1/permission-policies", openBody)
	if status != http.StatusForbidden || refusal["code"] != "policy_not_approved" || refusal["consentRequired"] != true {
		t.Fatalf("session loosening refusal = %d %v", status, refusal)
	}
	decisionID, _ := refusal["decisionId"].(string)
	if decisionID == "" || refusal["answerUrl"] != "/v1/policy-approvals/"+decisionID {
		t.Fatalf("refusal missing decision facts: %v", refusal)
	}
	if reasons, _ := refusal["reasons"].([]any); len(reasons) == 0 {
		t.Fatalf("refusal missing widening reasons: %v", refusal)
	}
	// A self-minted handle is refused.
	status, minted := world.do(a.tenant, "admin", http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": sessionSubjectBody, "kind": "shell.host_exec", "default": "allow",
		"rules": []map[string]any{}, "reason": "self minted", "requestId": "session-open-1",
		"decisionId": uuid.NewString(),
	})
	if status != http.StatusForbidden || minted["code"] != "policy_consent_invalid" {
		t.Fatalf("self-minted session handle = %d %v, want policy_consent_invalid", status, minted)
	}
	// The stored row is still the narrowing revision 1.
	status, still := world.do(a.tenant, "admin", http.MethodGet, "/v1/permission-policies/"+policyID, nil)
	if status != http.StatusOK || still["policy"].(map[string]any)["revision"].(float64) != 1 ||
		still["policy"].(map[string]any)["default"] != "deny" {
		t.Fatalf("refused loosening changed session row: %d %v", status, still)
	}
	// The approval question is readable and a human answers allow; the replay
	// with the same requestId + decisionId applies once at revision 2.
	status, got := world.do(a.tenant, "admin", http.MethodGet, "/v1/policy-approvals/"+decisionID, nil)
	if status != http.StatusOK || got["decision"].(map[string]any)["status"] != "open" {
		t.Fatalf("get session approval = %d %v", status, got)
	}
	status, answered := world.do(a.tenant, "admin", http.MethodPost, "/v1/policy-approvals/"+decisionID,
		map[string]any{"optionId": "allow"})
	if status != http.StatusOK || answered["decision"].(map[string]any)["status"] != "answered" {
		t.Fatalf("answer session approval = %d %v", status, answered)
	}
	replay := map[string]any{
		"subject": sessionSubjectBody, "kind": "shell.host_exec", "default": "allow",
		"rules": []map[string]any{}, "reason": "widen session", "requestId": "session-open-1",
		"decisionId": decisionID,
	}
	status, applied := world.do(a.tenant, "admin", http.MethodPut, "/v1/permission-policies", replay)
	if status != http.StatusOK || applied["policy"].(map[string]any)["default"] != "allow" ||
		applied["policy"].(map[string]any)["revision"].(float64) != 2 {
		t.Fatalf("approved session replay = %d %v", status, applied)
	}

	// Deleting the all-open row is neutral (no widening) and applies directly.
	status, deleted := world.do(a.tenant, "admin", http.MethodDelete, "/v1/permission-policies/"+policyID, nil)
	if status != http.StatusOK || deleted["deleted"] != true {
		t.Fatalf("neutral session delete = %d %v", status, deleted)
	}

	// A narrowing session row deleted: widening delete needs consent, refusal
	// audits, approval applies, and the row disappears (inherits again).
	status, created := world.do(a.tenant, "admin", http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": sessionSubjectBody, "kind": "shell.host_exec", "default": "deny",
		"rules": []map[string]any{{"mode": "allow", "name": "node"}}, "reason": "narrow again",
	})
	if status != http.StatusCreated {
		t.Fatalf("recreate session narrowing = %d %v", status, created)
	}
	secondID := created["policy"].(map[string]any)["id"].(string)
	status, deleteRefusal := world.do(a.tenant, "admin", http.MethodDelete, "/v1/permission-policies/"+secondID+"?requestId=session-del-1", nil)
	if status != http.StatusForbidden || deleteRefusal["code"] != "policy_not_approved" {
		t.Fatalf("widening session delete = %d %v", status, deleteRefusal)
	}
	deleteDecision, _ := deleteRefusal["decisionId"].(string)
	if deleteDecision == "" {
		t.Fatalf("delete refusal missing decisionId: %v", deleteRefusal)
	}
	// Self-minted decision id in the delete query is refused too.
	status, deletedMinted := world.do(a.tenant, "admin", http.MethodDelete,
		"/v1/permission-policies/"+secondID+"?requestId=session-del-1&decisionId="+uuid.NewString(), nil)
	if status != http.StatusForbidden || deletedMinted["code"] != "policy_consent_invalid" {
		t.Fatalf("self-minted session delete handle = %d %v, want policy_consent_invalid", status, deletedMinted)
	}
	if status, answered := world.do(a.tenant, "admin", http.MethodPost, "/v1/policy-approvals/"+deleteDecision,
		map[string]any{"optionId": "allow"}); status != http.StatusOK {
		t.Fatalf("answer session delete approval = %d %v", status, answered)
	}
	status, deleted = world.do(a.tenant, "admin", http.MethodDelete,
		"/v1/permission-policies/"+secondID+"?requestId=session-del-1&decisionId="+deleteDecision+"&reason=remove+narrowing", nil)
	if status != http.StatusOK || deleted["deleted"] != true {
		t.Fatalf("approved session delete = %d %v", status, deleted)
	}
	status, listed = world.do(a.tenant, "admin", http.MethodGet,
		"/v1/permission-policies?subjectKind=session&subjectId="+a.parent.String(), nil)
	if status != http.StatusOK || len(listed["policies"].([]any)) != 0 {
		t.Fatalf("session row still listed after delete: %d %v", status, listed)
	}

	// Audit trail: the create/update/delete approvals carry the consent
	// attribution; every refusal carries result refused and facts.
	events, err := world.st.ListAuthEvents(context.Background(), a.tenant,
		store.AuthEventFilter{Kind: store.AuthEventPermissionPolicyWrite}, 0)
	if err != nil {
		t.Fatal(err)
	}
	approvedConsent, approvedDelete, refused := false, false, 0
	for _, event := range events {
		if event.Result == store.AuthResultRefused {
			refused++
			if event.Detail["subject_kind"] != "session" || event.Detail["subject_id"] != a.parent.String() ||
				event.Detail["decision_id"] == "" || event.Detail["reasons"] == nil {
				t.Fatalf("session refusal audit missing facts: %+v", event.Detail)
			}
			continue
		}
		if event.Result != store.AuthResultOK {
			continue
		}
		switch event.Detail["consent_decision_id"] {
		case decisionID:
			if event.Detail["approved_by"] == a.admin.ID.String() {
				approvedConsent = true
			}
		case deleteDecision:
			if event.Detail["approved_by"] == a.admin.ID.String() {
				approvedDelete = true
			}
		}
	}
	if !approvedConsent || !approvedDelete {
		t.Fatalf("session consent audit missing approved attribution: consent=%v delete=%v events=%+v",
			approvedConsent, approvedDelete, events)
	}
	if refused < 4 {
		t.Fatalf("session refusal audit rows = %d, want at least 4: %+v", refused, events)
	}
}

// TestPermissionPolicySessionSubjectChainResolvesAncestors pins that a session
// policy write compares the session's whole effective chain (session → bot →
// account → tenant), so a candidate that looks wider than the session row alone
// is neutral/tightening when an ancestor still decides strictly.
func TestPermissionPolicySessionSubjectChainResolvesAncestors(t *testing.T) {
	for _, ancestor := range []struct {
		name    string
		subject func(sessionPolicyTenant) map[string]any
	}{
		{"bot ancestor whitelist", func(a sessionPolicyTenant) map[string]any {
			return map[string]any{"kind": "bot", "id": a.botID}
		}},
		{"account ancestor whitelist", func(a sessionPolicyTenant) map[string]any {
			return map[string]any{"kind": "account", "id": a.botAccount.ID.String()}
		}},
	} {
		t.Run(ancestor.name, func(t *testing.T) {
			world := newSessionPolicyWorld(t, 1)
			a := world.tenants[0]
			status, body := world.do(a.tenant, "admin", http.MethodPut, "/v1/permission-policies", map[string]any{
				"subject": ancestor.subject(a), "kind": "shell.host_exec", "default": "deny",
				"rules": []map[string]any{{"mode": "allow", "name": "node"}}, "reason": "ancestor whitelist",
			})
			if status != http.StatusCreated {
				t.Fatalf("seed ancestor whitelist = %d %v", status, body)
			}
			sessionSubjectBody := sessionSubject(a.child)
			status, body = world.do(a.tenant, "admin", http.MethodPut, "/v1/permission-policies", map[string]any{
				"subject": sessionSubjectBody, "kind": "shell.host_exec", "default": "deny",
				"rules": []map[string]any{{"mode": "allow", "name": "node"}}, "reason": "child session narrowing",
			})
			if status != http.StatusCreated {
				t.Fatalf("seed child session row = %d %v", status, body)
			}
			// Updating the session row to default allow looks wider than the
			// session row alone (deny -> allow), but the ancestor whitelist
			// still denies every name except node in both before and after
			// chains, so this is effective-neutral, not a loosening.
			status, body = world.do(a.tenant, "admin", http.MethodPut, "/v1/permission-policies", map[string]any{
				"subject": sessionSubjectBody, "kind": "shell.host_exec", "default": "allow",
				"rules": []map[string]any{}, "reason": "session row neutral under ancestor",
			})
			if status != http.StatusOK {
				t.Fatalf("ancestor-aware session update = %d %v, want 200 neutral (chain must include ancestor)", status, body)
			}
		})
	}
}

func TestPermissionPolicySessionChildCannotLoosenItself(t *testing.T) {
	world := newSessionPolicyWorld(t, 1)
	a := world.tenants[0]
	ctx := context.Background()
	childSubject := sessionSubject(a.child)
	status, body := world.do(a.tenant, "admin", http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": childSubject, "kind": "shell.host_exec", "default": "deny",
		"rules": []map[string]any{{"mode": "allow", "name": "node"}}, "reason": "tighten delegated child",
	})
	if status != http.StatusCreated {
		t.Fatalf("seed child narrowing = %d %v", status, body)
	}
	policyID := body["policy"].(map[string]any)["id"].(string)

	// The child session's principal (bot edge) holds shell.exec.policy, yet a
	// widening PUT of its own session row is refused pending operator consent.
	status, refusal := world.do(a.tenant, "bot", http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": childSubject, "kind": "shell.host_exec", "default": "allow",
		"rules": []map[string]any{}, "reason": "child self loosen", "requestId": "child-loosen-1",
	})
	if status != http.StatusForbidden || refusal["code"] != "policy_not_approved" || refusal["consentRequired"] != true {
		t.Fatalf("child self-loosen PUT = %d %v, want 403 policy_not_approved", status, refusal)
	}
	decisionID, _ := refusal["decisionId"].(string)
	if decisionID == "" {
		t.Fatalf("child self-loosen refusal missing decisionId: %v", refusal)
	}
	// A self-minted decision id is refused.
	status, minted := world.do(a.tenant, "bot", http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": childSubject, "kind": "shell.host_exec", "default": "allow",
		"rules": []map[string]any{}, "reason": "child self loosen", "requestId": "child-loosen-1",
		"decisionId": uuid.NewString(),
	})
	if status != http.StatusForbidden || minted["code"] != "policy_consent_invalid" {
		t.Fatalf("child self-minted handle = %d %v, want policy_consent_invalid", status, minted)
	}
	// The machine/bot principal cannot answer the policy approval route, even
	// with the policy key.
	status, machine := world.do(a.tenant, "bot", http.MethodPost, "/v1/policy-approvals/"+decisionID,
		map[string]any{"optionId": "allow"})
	if status != http.StatusForbidden {
		t.Fatalf("machine policy approval answer = %d %v, want 403", status, machine)
	}
	decisionUUID := uuid.MustParse(decisionID)
	if current, found := world.broker.Get(ctx, a.tenant, policyconsent.Session(a.tenant), decisionUUID); !found ||
		current.Status != harnessext.DecisionOpen {
		t.Fatalf("machine answer changed child's policy decision: %+v found=%v", current, found)
	}
	// A loosening DELETE of the child's row is also refused pending consent.
	status, deleteRefusal := world.do(a.tenant, "bot", http.MethodDelete,
		"/v1/permission-policies/"+policyID+"?requestId=child-delete-1", nil)
	if status != http.StatusForbidden || deleteRefusal["code"] != "policy_not_approved" {
		t.Fatalf("child self-loosen DELETE = %d %v, want 403 policy_not_approved", status, deleteRefusal)
	}
	// The stored child policy is unchanged.
	status, stored := world.do(a.tenant, "admin", http.MethodGet, "/v1/permission-policies/"+policyID, nil)
	if status != http.StatusOK || stored["policy"].(map[string]any)["revision"].(float64) != 1 ||
		stored["policy"].(map[string]any)["default"] != "deny" {
		t.Fatalf("child refusal changed stored row: %d %v", status, stored)
	}
	// Refusals are audited with the child session subject and bot actor.
	events, err := world.st.ListAuthEvents(ctx, a.tenant,
		store.AuthEventFilter{Kind: store.AuthEventPermissionPolicyWrite}, 0)
	if err != nil {
		t.Fatal(err)
	}
	refusedByChild := 0
	for _, event := range events {
		if event.Result == store.AuthResultRefused && event.Detail["subject_kind"] == "session" &&
			event.Detail["subject_id"] == a.child.String() &&
			event.ActorAccountID != nil && *event.ActorAccountID == a.botAccount.ID {
			refusedByChild++
		}
	}
	if refusedByChild < 3 {
		t.Fatalf("child refusal audit rows = %d, want at least 3: %+v", refusedByChild, events)
	}

	// Only a human operator answer authorizes the loosening; the child's replay
	// with the operator-answered handle applies it once, not before.
	status, answered := world.do(a.tenant, "admin", http.MethodPost, "/v1/policy-approvals/"+decisionID,
		map[string]any{"optionId": "allow"})
	if status != http.StatusOK {
		t.Fatalf("operator answer child approval = %d %v", status, answered)
	}
	status, applied := world.do(a.tenant, "bot", http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": childSubject, "kind": "shell.host_exec", "default": "allow",
		"rules": []map[string]any{}, "reason": "child self loosen", "requestId": "child-loosen-1",
		"decisionId": decisionID,
	})
	if status != http.StatusOK || applied["policy"].(map[string]any)["default"] != "allow" ||
		applied["policy"].(map[string]any)["revision"].(float64) != 2 {
		t.Fatalf("operator-approved child replay = %d %v", status, applied)
	}
}

func TestPermissionPolicySessionTenantIsolation(t *testing.T) {
	world := newSessionPolicyWorld(t, 2)
	a, b := world.tenants[0], world.tenants[1]
	status, body := world.do(a.tenant, "admin", http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": sessionSubject(a.parent), "kind": "shell.host_exec", "default": "deny",
		"rules": []map[string]any{{"mode": "allow", "name": "node"}}, "reason": "tenant a session policy",
	})
	if status != http.StatusCreated {
		t.Fatalf("tenant A create = %d %v", status, body)
	}
	policyID := body["policy"].(map[string]any)["id"].(string)

	// Tenant B cannot read the row by id, see it in a list, or delete it.
	if status, got := world.do(b.tenant, "admin", http.MethodGet, "/v1/permission-policies/"+policyID, nil); status != http.StatusNotFound || got["code"] != "policy_not_found" {
		t.Fatalf("tenant B get A policy = %d %v, want 404 policy_not_found", status, got)
	}
	if status, listed := world.do(b.tenant, "admin", http.MethodGet, "/v1/permission-policies", nil); status != http.StatusOK || len(listed["policies"].([]any)) != 0 {
		t.Fatalf("tenant B list = %d %v, want empty", status, listed)
	}
	if status, deleted := world.do(b.tenant, "admin", http.MethodDelete, "/v1/permission-policies/"+policyID, nil); status != http.StatusNotFound || deleted["code"] != "policy_not_found" {
		t.Fatalf("tenant B delete A policy = %d %v, want 404", status, deleted)
	}
	status, body = world.do(b.tenant, "admin", http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": sessionSubject(b.parent), "kind": "shell.host_exec", "default": "deny",
		"rules": []map[string]any{{"mode": "allow", "name": "node"}}, "reason": "tenant b session policy",
	})
	if status != http.StatusCreated {
		t.Fatalf("tenant B create = %d %v", status, body)
	}
	bPolicyID := body["policy"].(map[string]any)["id"].(string)
	if status, got := world.do(a.tenant, "admin", http.MethodGet, "/v1/permission-policies/"+bPolicyID, nil); status != http.StatusNotFound {
		t.Fatalf("tenant A get B policy = %d %v, want 404", status, got)
	}
	// Each list stays tenant-local and the policy rows exist independently.
	status, listed := world.do(a.tenant, "admin", http.MethodGet, "/v1/permission-policies", nil)
	if status != http.StatusOK || len(listed["policies"].([]any)) != 1 || listed["policies"].([]any)[0].(map[string]any)["id"] != policyID {
		t.Fatalf("tenant A list after B write = %d %v", status, listed)
	}
	status, listed = world.do(b.tenant, "admin", http.MethodGet, "/v1/permission-policies", nil)
	if status != http.StatusOK || len(listed["policies"].([]any)) != 1 || listed["policies"].([]any)[0].(map[string]any)["id"] != bPolicyID {
		t.Fatalf("tenant B list = %d %v", status, listed)
	}
	// Audit rows are tenant-local too: tenant B's audit trail never contains the
	// tenant A session subject.
	events, err := world.st.ListAuthEvents(context.Background(), b.tenant,
		store.AuthEventFilter{Kind: store.AuthEventPermissionPolicyWrite}, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Detail["policy_id"] == policyID || event.Detail["subject_id"] == a.parent.String() {
			t.Fatalf("tenant B audit contains tenant A policy: %+v", event)
		}
	}
}

func TestPermissionPolicySessionSurfaceValidationAndForbiddenKey(t *testing.T) {
	world := newSessionPolicyWorld(t, 1)
	a := world.tenants[0]
	// A principal without shell.exec.policy is refused by the handler key gate
	// on every verb, naming the required key.
	probes := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, "/v1/permission-policies", nil},
		{http.MethodGet, "/v1/permission-policies/" + uuid.NewString(), nil},
		{http.MethodPut, "/v1/permission-policies", map[string]any{"subject": sessionSubject(a.parent), "default": "allow"}},
		{http.MethodDelete, "/v1/permission-policies/" + uuid.NewString(), nil},
	}
	for _, probe := range probes {
		status, body := world.do(a.tenant, "viewer", probe.method, probe.path, probe.body)
		if status != http.StatusForbidden || body["code"] != "forbidden" || body["requiredKey"] != access.KeyShellExecPolicy {
			t.Fatalf("viewer %s %s = %d %v, want 403 forbidden shell.exec.policy", probe.method, probe.path, status, body)
		}
	}

	// Invalid documents and unknown fields are refused before any write.
	invalid := []struct {
		name       string
		method     string
		path       string
		body       any
		wantStatus int
	}{
		{"unknown json field", http.MethodPut, "/v1/permission-policies",
			map[string]any{"subject": sessionSubject(a.parent), "default": "allow", "unknownField": true}, http.StatusBadRequest},
		{"malformed json", http.MethodPut, "/v1/permission-policies", `{"subject":`, http.StatusBadRequest},
		{"unknown policy kind", http.MethodPut, "/v1/permission-policies",
			map[string]any{"subject": sessionSubject(a.parent), "kind": "shell.other", "default": "allow"}, http.StatusBadRequest},
		{"unknown subject kind", http.MethodPut, "/v1/permission-policies",
			map[string]any{"subject": map[string]any{"kind": "global", "id": "x"}, "default": "allow"}, http.StatusBadRequest},
		{"session subject non uuid", http.MethodPut, "/v1/permission-policies",
			map[string]any{"subject": map[string]any{"kind": "session", "id": "not-a-uuid"}, "default": "allow"}, http.StatusBadRequest},
		{"unknown rule mode", http.MethodPut, "/v1/permission-policies",
			map[string]any{"subject": sessionSubject(a.parent), "default": "allow", "rules": []map[string]any{{"mode": "maybe", "name": "node"}}}, http.StatusBadRequest},
		{"tenant guardian on session subject id tenant", http.MethodPut, "/v1/permission-policies",
			map[string]any{"subject": map[string]any{"kind": "tenant", "id": a.tenant.String()}, "default": "allow", "rules": []map[string]any{{"mode": "guardian", "name": "node"}}}, http.StatusBadRequest},
		{"invalid subjectKind filter", http.MethodGet, "/v1/permission-policies?subjectKind=global", nil, http.StatusBadRequest},
		{"invalid policy id path", http.MethodGet, "/v1/permission-policies/not-a-uuid", nil, http.StatusBadRequest},
	}
	for _, tc := range invalid {
		status, body := world.do(a.tenant, "admin", tc.method, tc.path, tc.body)
		if status != tc.wantStatus {
			t.Fatalf("%s: status = %d body=%v, want %d", tc.name, status, body, tc.wantStatus)
		}
		if body["error"] == "" || body["code"] == "" {
			t.Fatalf("%s: response missing code/error: %v", tc.name, body)
		}
	}
	// None of the refused requests wrote a row.
	status, listed := world.do(a.tenant, "admin", http.MethodGet, "/v1/permission-policies", nil)
	if status != http.StatusOK || len(listed["policies"].([]any)) != 0 {
		t.Fatalf("invalid writes stored rows: %d %v", status, listed)
	}
}
