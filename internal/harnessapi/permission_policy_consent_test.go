package harnessapi

// Policy loosening consent and audit (change keel-bash-host-exec, #621; S3 task
// 3.1): the durable operator approval flow over the real SQLite store, real
// access bridge, real decision broker and the real policy handlers. Covers open
// refusal + refusal audit, human approval + replay, deny refusal, self-minted
// handles, machine-key answer refusal, delete loosening approval, and tenant
// isolation of the approval routes.

import (
	"context"
	"io"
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
	"github.com/jixoai/keel/internal/hostcmd"
	"github.com/jixoai/keel/internal/policyconsent"
	"github.com/jixoai/keel/internal/store"
)

func TestPermissionPolicyLooseningConsentApprovalFlow(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "node"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := newPolicyEnv(t, []string{root})
	tenantSubject := map[string]any{"kind": "tenant", "id": env.tenant.String()}
	// Seed a tightening policy: default deny + allow node (a whitelist).
	status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": tenantSubject, "kind": "shell.host_exec", "default": "deny",
		"rules": []map[string]any{{"mode": "allow", "name": "node"}}, "reason": "whitelist",
	})
	if status != http.StatusCreated {
		t.Fatalf("seed = %d %v", status, body)
	}
	loosenBody := map[string]any{
		"subject": tenantSubject, "kind": "shell.host_exec", "default": "allow",
		"rules": []map[string]any{}, "reason": "open up", "requestId": "open-1",
	}
	// First loosening request: opens a durable question and refuses typed.
	status, body = env.do(http.MethodPut, "/v1/permission-policies", loosenBody)
	if status != http.StatusForbidden || body["code"] != "policy_not_approved" {
		t.Fatalf("loosening without handle = %d %v", status, body)
	}
	decisionID, _ := body["decisionId"].(string)
	if decisionID == "" {
		t.Fatalf("refusal did not carry a decisionId: %v", body)
	}
	if consent, _ := body["consentRequired"].(bool); !consent {
		t.Fatalf("refusal did not carry consentRequired: %v", body)
	}
	answerURL, _ := body["answerUrl"].(string)
	if answerURL != "/v1/policy-approvals/"+decisionID {
		t.Fatalf("answerUrl = %q", answerURL)
	}
	decision, _ := body["decision"].(map[string]any)
	if decision == nil || decision["kind"] != policyconsent.Kind || decision["status"] != "open" {
		t.Fatalf("opened decision = %v", decision)
	}
	if len(decision["options"].([]any)) != 2 {
		t.Fatalf("decision options = %v", decision["options"])
	}
	if prompt, _ := decision["prompt"].(string); !strings.Contains(prompt, "policy default moves from deny to allow") {
		t.Fatalf("prompt does not name the widening reason: %q", prompt)
	}

	// Repeating the same request re-addresses the same question.
	status, again := env.do(http.MethodPut, "/v1/permission-policies", loosenBody)
	if status != http.StatusForbidden || again["decisionId"] != decisionID {
		t.Fatalf("repeat ask = %d %v, want same decision %s", status, again, decisionID)
	}

	// A self-minted handle (random UUID) is refused.
	minted := uuid.NewString()
	status, body = env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": tenantSubject, "kind": "shell.host_exec", "default": "allow",
		"rules": []map[string]any{}, "reason": "self minted", "requestId": "open-1", "decisionId": minted,
	})
	if status != http.StatusForbidden || body["code"] != "policy_consent_invalid" {
		t.Fatalf("self-minted handle = %d %v, want policy_consent_invalid", status, body)
	}

	// A replay with the open decision while unanswered is still refused.
	status, body = env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": tenantSubject, "kind": "shell.host_exec", "default": "allow",
		"rules": []map[string]any{}, "reason": "open up", "requestId": "open-1", "decisionId": decisionID,
	})
	if status != http.StatusForbidden || body["code"] != "policy_not_approved" {
		t.Fatalf("open decision replay = %d %v", status, body)
	}

	// The approval route reads the question and only a human answers it.
	status, got := env.do(http.MethodGet, "/v1/policy-approvals/"+decisionID, nil)
	if status != http.StatusOK || got["decision"] == nil {
		t.Fatalf("get approval = %d %v", status, got)
	}
	status, answered := env.do(http.MethodPost, "/v1/policy-approvals/"+decisionID, map[string]any{"optionId": "allow"})
	if status != http.StatusOK {
		t.Fatalf("answer approve = %d %v", status, answered)
	}
	dec, _ := answered["decision"].(map[string]any)
	if dec["status"] != "answered" {
		t.Fatalf("answered decision = %v", dec)
	}

	// Replay with the same requestId + decisionId applies the approved change.
	status, body = env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": tenantSubject, "kind": "shell.host_exec", "default": "allow",
		"rules": []map[string]any{}, "reason": "open up", "requestId": "open-1", "decisionId": decisionID,
	})
	if status != http.StatusOK {
		t.Fatalf("approved replay = %d %v", status, body)
	}
	policy, _ := body["policy"].(map[string]any)
	if policy["default"] != "allow" || policy["revision"].(float64) != 2 {
		t.Fatalf("approved policy = %v", policy)
	}
	// The same decision cannot be consumed by another loosening change: seed a
	// bot-scope deny row and try to delete it with the tenant approval handle.
	botSubject := map[string]any{"kind": "bot", "id": "bot-reuse"}
	if status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": botSubject, "kind": "shell.host_exec", "default": "allow",
		"rules": []map[string]any{{"mode": "deny", "name": "node"}},
	}); status != http.StatusCreated {
		t.Fatalf("seed bot deny = %d %v", status, body)
	}
	status, body = env.do(http.MethodDelete, "/v1/permission-policies/"+bodyPolicyID(t, env, botSubject)+"?requestId=open-2&decisionId="+decisionID, nil)
	if status != http.StatusForbidden || (body["code"] != "policy_consent_invalid" && body["code"] != "policy_consent_denied") {
		t.Fatalf("reused decision for another change = %d %v", status, body)
	}

	// Audit rows: the two tightening writes (seed + approved replay? seed create
	// and approved update) plus the refusals; the approved update carries the
	// operator attribution and the refused rows carry result refused.
	events, err := env.st.ListAuthEvents(context.Background(), env.tenant,
		store.AuthEventFilter{Kind: store.AuthEventPermissionPolicyWrite}, 0)
	if err != nil {
		t.Fatal(err)
	}
	approvedAudit, refusedAudit := false, 0
	for _, event := range events {
		if event.Result == store.AuthResultRefused {
			refusedAudit++
			if event.Detail["decision_id"] == "" || event.Detail["reasons"] == nil {
				t.Fatalf("refusal audit missing facts: %+v", event.Detail)
			}
			continue
		}
		if event.Result == store.AuthResultOK && event.Detail["consent_decision_id"] == decisionID &&
			event.Detail["approved_by"] == envAccountID(env).String() {
			approvedAudit = true
		}
	}
	if !approvedAudit {
		t.Fatalf("approved loosening audit missing consent attribution: %+v", events)
	}
	if refusedAudit < 5 {
		t.Fatalf("refusal audit rows = %d, want at least 5: %+v", refusedAudit, events)
	}
}

// newAuthPolicyServer builds a second server over an existing policyEnv's
// store/broker with the same authenticated human principal, for tests that need
// a generic session route alongside the policy surface.
func newAuthPolicyServer(t *testing.T, env *policyEnv) *httptest.Server {
	t.Helper()
	ctx := context.Background()
	bridge, err := accesswire.NewBridge(env.st, testLogger())
	if err != nil {
		t.Fatal(err)
	}
	accounts, err := env.st.ListAccounts(ctx, env.tenant, 10)
	if err != nil || len(accounts) == 0 {
		t.Fatalf("list accounts: %v", err)
	}
	_ = bridge
	api := New(Config{
		Identity: env.st, Access: bridge, Decisions: env.broker,
		PermissionPolicies: env.st, SessionStore: env.st, Logger: testLogger(),
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := auth.WithPrincipal(r.Context(), auth.Principal{
			Kind: auth.PrincipalHuman, TenantID: env.tenant, AccountID: accounts[0].ID, IsSuperAdmin: true,
		})
		api.ServeHTTP(w, r.WithContext(ctx))
	}))
	t.Cleanup(server.Close)
	return server
}

func envAccountID(env *policyEnv) uuid.UUID {
	// policyEnv seeds one super admin account; read it from the audit detail of
	// the seed write is not needed: the handler principal is that account.
	accounts, err := env.st.ListAccounts(context.Background(), env.tenant, 10)
	if err != nil || len(accounts) == 0 {
		return uuid.Nil
	}
	return accounts[0].ID
}

func TestPermissionPolicyLooseningDenialAndMachineAnswer(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "vite"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := newPolicyEnv(t, []string{root})
	subject := map[string]any{"kind": "tenant", "id": env.tenant.String()}
	if status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": subject, "kind": "shell.host_exec", "default": "allow",
		"rules": []map[string]any{{"mode": "deny", "name": "vite"}},
	}); status != http.StatusCreated {
		t.Fatalf("seed deny = %d %v", status, body)
	}
	// Delete loosening opens a question (same requestId as the replay); answering
	// deny refuses with the terminal denied code and audits.
	status, body := env.do(http.MethodDelete, "/v1/permission-policies/"+bodyPolicyID(t, env, subject)+"?requestId=del-1", nil)
	if status != http.StatusForbidden || body["code"] != "policy_not_approved" {
		t.Fatalf("delete loosening without handle = %d %v", status, body)
	}
	decisionID, _ := body["decisionId"].(string)
	if decisionID == "" {
		t.Fatalf("delete refusal missing decisionId: %v", body)
	}
	status, _ = env.do(http.MethodPost, "/v1/policy-approvals/"+decisionID, map[string]any{"optionId": "deny"})
	if status != http.StatusOK {
		t.Fatalf("answer deny = %d", status)
	}
	status, body = env.do(http.MethodDelete, "/v1/permission-policies/"+bodyPolicyID(t, env, subject)+"?requestId=del-1&decisionId="+decisionID, map[string]any{
		"requestId": "del-1", "decisionId": decisionID, "reason": "remove deny",
	})
	if status != http.StatusForbidden || body["code"] != "policy_consent_denied" {
		t.Fatalf("denied replay = %d %v, want policy_consent_denied", status, body)
	}
	if consent, _ := body["consentRequired"].(bool); consent {
		t.Fatalf("denied replay still marked consentRequired: %v", body)
	}
	if status, got := env.do(http.MethodGet, "/v1/permission-policies?subjectKind=tenant&subjectId="+env.tenant.String(), nil); status != http.StatusOK || len(got["policies"].([]any)) != 1 {
		t.Fatalf("denied delete changed the policy: %d %v", status, got)
	}

	// A machine key cannot answer a policy approval even with a fake access
	// seam that allows the key: use a human-open decision + bot principal server.
	machine := New(Config{
		Identity:           env.st,
		Access:             &permittingAccess{},
		Decisions:          env.broker,
		PermissionPolicies: env.st,
		Logger:             testLogger(),
	})
	machineServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := auth.WithPrincipal(r.Context(), auth.Principal{
			Kind: auth.PrincipalBot, TenantID: env.tenant, AccountID: envAccountID(env), BotID: "bot-x",
		})
		machine.ServeHTTP(w, r.WithContext(ctx))
	}))
	t.Cleanup(machineServer.Close)
	// Open a fresh question through the human server and answer it via machine.
	status, body = env.do(http.MethodDelete, "/v1/permission-policies/"+bodyPolicyID(t, env, subject)+"?requestId=del-2", nil)
	if status != http.StatusForbidden {
		t.Fatalf("second delete ask = %d %v", status, body)
	}
	machineDecision := body["decisionId"].(string)
	code := doJSON(t, machineServer.Client(), http.MethodPost,
		machineServer.URL+"/v1/policy-approvals/"+machineDecision, env.tenant,
		map[string]any{"optionId": "allow"}, nil)
	if code != http.StatusForbidden {
		t.Fatalf("machine answer = %d, want 403", code)
	}
	if current, found := env.broker.Get(context.Background(), env.tenant, policyconsent.Session(env.tenant), uuid.MustParse(machineDecision)); !found || current.Status != harnessext.DecisionOpen {
		t.Fatalf("machine answer changed the decision: %+v found=%v", current, found)
	}
}

func bodyPolicyID(t *testing.T, env *policyEnv, subject map[string]any) string {
	t.Helper()
	status, body := env.do(http.MethodGet, "/v1/permission-policies?subjectKind="+subject["kind"].(string)+"&subjectId="+subject["id"].(string), nil)
	if status != http.StatusOK {
		t.Fatalf("list policies = %d %v", status, body)
	}
	policies, _ := body["policies"].([]any)
	if len(policies) == 0 {
		t.Fatal("no policy to delete")
	}
	return policies[0].(map[string]any)["id"].(string)
}

// permittingAccess allows every key and resolves a human principal; used with a
// machine edge principal to prove the handler's human-only answer rule, not the
// key gate, refuses a bot.
type permittingAccess struct{ fakeAccess }

func (a *permittingAccess) Principal(_ context.Context, tenantID uuid.UUID) (access.Principal, error) {
	return access.Principal{TenantID: tenantID, AccountID: uuid.New()}, nil
}

func (a *permittingAccess) Authorize(_ context.Context, _ access.Principal, key string, _ access.Resource) (access.Decision, error) {
	return access.Decision{Allow: true, Reason: access.ReasonAllow, Key: key, Scope: access.ScopeTenant}, nil
}

// TestPolicyDecisionNamespaceIsReservedOnGenericRoutes pins that the generic
// session decision surface cannot mint, answer or adjust a server-owned policy
// approval question: only the policy handlers open it and only
// /v1/policy-approvals/{decisionId} answers it.
func TestPolicyDecisionNamespaceIsReservedOnGenericRoutes(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "vite"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := newPolicyEnv(t, []string{root})
	genericSession := uuid.New()
	if err := env.st.CreateSession(context.Background(), env.tenant, genericSession); err != nil {
		t.Fatalf("create generic session: %v", err)
	}
	// The generic decision routes are exercised through a second server over the
	// same store/broker and authenticated super-admin principal.
	api := newAuthPolicyServer(t, env)
	// Generic open of a policy.* kind is refused 400 before a row exists.
	req, err := http.NewRequest(http.MethodPost, api.URL+"/v1/sessions/"+genericSession.String()+"/decisions",
		strings.NewReader(`{"kind":"policy.shell_host_exec","prompt":"minted","options":[{"id":"allow","label":"Allow"},{"id":"deny","label":"Deny"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Tenant-ID", env.tenant.String())
	req.Header.Set("Content-Type", "application/json")
	res, err := api.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest || !strings.Contains(string(raw), "reserved for server-owned policy approvals") {
		t.Fatalf("generic policy open = %d %s", res.StatusCode, raw)
	}

	// Open a real policy approval through the policy handler (delete loosening).
	seed := map[string]any{"kind": "tenant", "id": env.tenant.String()}
	if status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": seed, "kind": "shell.host_exec", "default": "allow",
		"rules": []map[string]any{{"mode": "deny", "name": "vite"}},
	}); status != http.StatusCreated {
		t.Fatalf("seed = %d %v", status, body)
	}
	status, refusal := env.do(http.MethodDelete, "/v1/permission-policies/"+bodyPolicyID(t, env, seed), nil)
	if status != http.StatusForbidden {
		t.Fatalf("delete loosening = %d %v", status, refusal)
	}
	decisionID := refusal["decisionId"].(string)
	// The approval lives in the tenant-derived approval session, not an ordinary
	// session: the generic route cannot answer or read it under a random id.
	answerReq, _ := http.NewRequest(http.MethodPost,
		api.URL+"/v1/sessions/"+genericSession.String()+"/decisions/"+decisionID,
		strings.NewReader(`{"optionId":"allow"}`))
	answerReq.Header.Set("X-Tenant-ID", env.tenant.String())
	answerReq.Header.Set("Content-Type", "application/json")
	answerRes, err := api.Client().Do(answerReq)
	if err != nil {
		t.Fatal(err)
	}
	answerRes.Body.Close()
	if answerRes.StatusCode == http.StatusOK {
		t.Fatalf("generic session answer reached a policy approval: %d", answerRes.StatusCode)
	}
	status, body := env.do(http.MethodGet, "/v1/sessions/"+genericSession.String()+"/decisions/"+decisionID, nil)
	if status != http.StatusNotFound {
		t.Fatalf("generic get policy decision = %d %v, want 404", status, body)
	}
}

// TestPermissionPolicyExecutableRemapRequiresConsent pins review A2 end-to-end:
// a whitelist rule remapped to a different executable is a loosening even when
// mode/name are unchanged; the approval prompt renders the candidate rules.
func TestPermissionPolicyExecutableRemapRequiresConsent(t *testing.T) {
	// Executable selectors are validated through the shared hostcmd resolver;
	// on Windows/js host commands are typed-unsupported (400 unsupported), so
	// the HTTP remap flow only exists where hostcmd.Supported() is true. The
	// platform-independent remap classification and prompt rendering are
	// covered by TestDescribeLooseningExecutableRemapIsLoosening and
	// internal/policyconsent/policyconsent_test.go on every platform.
	if !hostcmd.Supported() {
		t.Skip("host commands are unsupported on this platform; executable remap requires hostcmd.Supported()")
	}
	root := t.TempDir()
	gitPath := filepath.Join(root, "git")
	if err := os.WriteFile(gitPath, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	otherPath := filepath.Join(root, "other-git")
	if err := os.WriteFile(otherPath, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := newPolicyEnv(t, []string{root})
	subject := map[string]any{"kind": "tenant", "id": env.tenant.String()}
	// Seed whitelist default deny + allow git (tightening from all-open).
	if status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": subject, "kind": "shell.host_exec", "default": "deny",
		"rules": []map[string]any{{"mode": "allow", "name": "git"}},
	}); status != http.StatusCreated {
		t.Fatalf("seed whitelist = %d %v", status, body)
	}
	candidate := map[string]any{
		"subject": subject, "kind": "shell.host_exec", "default": "deny",
		"rules":  []map[string]any{{"mode": "allow", "name": "git", "executable": otherPath}},
		"reason": "remap git", "requestId": "remap-1",
	}
	status, refusal := env.do(http.MethodPut, "/v1/permission-policies", candidate)
	if status != http.StatusForbidden || refusal["code"] != "policy_not_approved" {
		t.Fatalf("remap without consent = %d %v, want 403 pending", status, refusal)
	}
	reasons, _ := refusal["reasons"].([]any)
	if len(reasons) == 0 || !strings.Contains(strings.Join(redStates(reasons), " "), "launch target") {
		t.Fatalf("remap refusal reasons = %v", reasons)
	}
	decisionID, _ := refusal["decisionId"].(string)
	decision, _ := refusal["decision"].(map[string]any)
	prompt, _ := decision["prompt"].(string)
	if !strings.Contains(prompt, "allow name=git executable="+otherPath) {
		t.Fatalf("prompt does not render the mapped rule: %q", prompt)
	}
	if status, body := env.do(http.MethodPost, "/v1/policy-approvals/"+decisionID, map[string]any{"optionId": "allow"}); status != http.StatusOK {
		t.Fatalf("approve remap = %d %v", status, body)
	}
	status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": subject, "kind": "shell.host_exec", "default": "deny",
		"rules":  []map[string]any{{"mode": "allow", "name": "git", "executable": otherPath}},
		"reason": "remap git", "requestId": "remap-1", "decisionId": decisionID,
	})
	if status != http.StatusOK || body["policy"].(map[string]any)["revision"].(float64) != 2 {
		t.Fatalf("approved remap replay = %d %v", status, body)
	}
}

func redStates(values []any) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if text, ok := v.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

// TestPermissionPolicyCreateLooseningConsentRetryAndReplay pins review A4/B-P1-1:
// a create (no row) binds PolicyID zero in the consent digest, so repeating
// the same request re-addresses the same decision and an approved replay lands.
// It uses an alias addition against a tenant whitelist, not an executable
// selector, so the whole create-consent flow runs on every platform.
func TestPermissionPolicyCreateLooseningConsentRetryAndReplay(t *testing.T) {
	env := newPolicyEnv(t, nil)
	tenantSubject := map[string]any{"kind": "tenant", "id": env.tenant.String()}
	if status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": tenantSubject, "kind": "shell.host_exec", "default": "deny",
		"rules": []map[string]any{{"mode": "allow", "name": "node"}},
	}); status != http.StatusCreated {
		t.Fatalf("seed tenant whitelist = %d %v", status, body)
	}
	// A create on an absent account scope adds alias nx -> node: nx was denied
	// by the tenant whitelist before, allowed after, so this create loosens and
	// must bind PolicyID zero in the consent digest.
	accountSubject := map[string]any{"kind": "account", "id": uuid.NewString()}
	createBody := map[string]any{
		"subject": accountSubject, "kind": "shell.host_exec", "default": "allow",
		"rules":  []map[string]any{{"mode": "allow", "name": "node", "alias": "nx"}},
		"reason": "alias nx", "requestId": "bot-create-1",
	}
	status, refusal := env.do(http.MethodPut, "/v1/permission-policies", createBody)
	if status != http.StatusForbidden || refusal["code"] != "policy_not_approved" {
		t.Fatalf("create loosening = %d %v", status, refusal)
	}
	decisionID, _ := refusal["decisionId"].(string)
	if decisionID == "" {
		t.Fatalf("create loosening missing decisionId: %v", refusal)
	}
	status, again := env.do(http.MethodPut, "/v1/permission-policies", createBody)
	if status != http.StatusForbidden || again["decisionId"] != decisionID {
		t.Fatalf("create retry decision = %d %v, want same %s", status, again, decisionID)
	}
	if status, body := env.do(http.MethodPost, "/v1/policy-approvals/"+decisionID, map[string]any{"optionId": "allow"}); status != http.StatusOK {
		t.Fatalf("approve create = %d %v", status, body)
	}
	replayBody := map[string]any{
		"subject": accountSubject, "kind": "shell.host_exec", "default": "allow",
		"rules":  []map[string]any{{"mode": "allow", "name": "node", "alias": "nx"}},
		"reason": "alias nx", "requestId": "bot-create-1", "decisionId": decisionID,
	}
	status, body := env.do(http.MethodPut, "/v1/permission-policies", replayBody)
	if status != http.StatusCreated || body["created"] != true || body["policy"].(map[string]any)["revision"].(float64) != 1 {
		t.Fatalf("approved create replay = %d %v", status, body)
	}
	// Replaying the applied change again is a no-op (same revision, replayed).
	status, body = env.do(http.MethodPut, "/v1/permission-policies", replayBody)
	if status != http.StatusOK || body["policy"].(map[string]any)["revision"].(float64) != 1 {
		t.Fatalf("second approved replay = %d %v", status, body)
	}
	status, body = env.do(http.MethodPut, "/v1/permission-policies", createBody)
	if status != http.StatusOK || body["policy"].(map[string]any)["revision"].(float64) != 1 {
		t.Fatalf("no-handle requestId replay = %d %v", status, body)
	}
}

// TestPolicyApprovalIgnoresActorHeader pins review A6: X-Keel-Actor is advisory
// display text; the recorded approver is the authenticated account.
func TestPolicyApprovalIgnoresActorHeader(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "vite"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := newPolicyEnv(t, []string{root})
	subject := map[string]any{"kind": "tenant", "id": env.tenant.String()}
	if status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": subject, "kind": "shell.host_exec", "default": "allow",
		"rules": []map[string]any{{"mode": "deny", "name": "vite"}},
	}); status != http.StatusCreated {
		t.Fatalf("seed deny = %d %v", status, body)
	}
	decisionID := ""
	{
		status, body := env.do(http.MethodDelete, "/v1/permission-policies/"+bodyPolicyID(t, env, subject)+"?requestId=spoof-1", nil)
		if status != http.StatusForbidden {
			t.Fatalf("delete ask = %d %v", status, body)
		}
		decisionID = body["decisionId"].(string)
	}
	req, err := http.NewRequest(http.MethodPost, env.server.URL+"/v1/policy-approvals/"+decisionID,
		strings.NewReader(`{"optionId":"allow"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Tenant-ID", env.tenant.String())
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Keel-Actor", "somebody-else")
	res, err := env.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("answer with actor header = %d", res.StatusCode)
	}
	decision, found := env.broker.Get(context.Background(), env.tenant, policyconsent.Session(env.tenant), uuid.MustParse(decisionID))
	if !found || decision.Answer == nil || decision.Answer.AnsweredBy != envAccountID(env).String() {
		t.Fatalf("approver attribution = %+v found=%v, want authenticated account", decision.Answer, found)
	}
	replay := map[string]any{"requestId": "spoof-1", "decisionId": decisionID, "reason": "remove deny"}
	status, body := env.do(http.MethodDelete, "/v1/permission-policies/"+bodyPolicyID(t, env, subject), replay)
	if status != http.StatusOK {
		t.Fatalf("approved delete = %d %v", status, body)
	}
	events, err := env.st.ListAuthEvents(context.Background(), env.tenant,
		store.AuthEventFilter{Kind: store.AuthEventPermissionPolicyWrite}, 0)
	if err != nil {
		t.Fatal(err)
	}
	foundApproved := false
	for _, event := range events {
		if event.Result == store.AuthResultOK && event.Detail["consent_decision_id"] == decisionID {
			foundApproved = true
			if event.Detail["approved_by"] != envAccountID(env).String() {
				t.Fatalf("approved_by = %v, want authenticated account", event.Detail["approved_by"])
			}
		}
	}
	if !foundApproved {
		t.Fatalf("approved audit missing: %+v", events)
	}
}

// TestPermissionPolicyReplayIsIdempotent pins review B-P1-5: an approved
// replay applied once stays at the same revision on repeated replay, with or
// without the handle.
func TestPermissionPolicyReplayIsIdempotent(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "node"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := newPolicyEnv(t, []string{root})
	subject := map[string]any{"kind": "tenant", "id": env.tenant.String()}
	if status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": subject, "kind": "shell.host_exec", "default": "deny",
		"rules": []map[string]any{{"mode": "allow", "name": "node"}},
	}); status != http.StatusCreated {
		t.Fatalf("seed = %d %v", status, body)
	}
	loosen := map[string]any{
		"subject": subject, "kind": "shell.host_exec", "default": "allow",
		"rules": []map[string]any{}, "reason": "open", "requestId": "replay-once",
	}
	status, refusal := env.do(http.MethodPut, "/v1/permission-policies", loosen)
	if status != http.StatusForbidden {
		t.Fatalf("ask = %d %v", status, refusal)
	}
	decisionID := refusal["decisionId"].(string)
	if status, body := env.do(http.MethodPost, "/v1/policy-approvals/"+decisionID, map[string]any{"optionId": "allow"}); status != http.StatusOK {
		t.Fatalf("approve = %d %v", status, body)
	}
	replay := map[string]any{
		"subject": subject, "kind": "shell.host_exec", "default": "allow",
		"rules": []map[string]any{}, "reason": "open", "requestId": "replay-once", "decisionId": decisionID,
	}
	status, body := env.do(http.MethodPut, "/v1/permission-policies", replay)
	if status != http.StatusOK || body["policy"].(map[string]any)["revision"].(float64) != 2 {
		t.Fatalf("first replay = %d %v", status, body)
	}
	for i := 0; i < 2; i++ {
		status, body = env.do(http.MethodPut, "/v1/permission-policies", replay)
		if status != http.StatusOK || body["policy"].(map[string]any)["revision"].(float64) != 2 {
			t.Fatalf("repeat handle replay %d = %d %v", i, status, body)
		}
		status, body = env.do(http.MethodPut, "/v1/permission-policies", loosen)
		if status != http.StatusOK || body["policy"].(map[string]any)["revision"].(float64) != 2 {
			t.Fatalf("repeat no-handle replay %d = %d %v", i, status, body)
		}
	}
}

// TestPolicyApprovalTerminalRefusalsAndUnwired pins review B-P1-6/B-P3:
// terminal consent refusals carry distinct codes and no consentRequired; an
// unwired decision broker answers a typed 503; a malformed decisionId is never
// echoed into the refusal body or audit.
func TestPolicyApprovalTerminalRefusalsAndUnwired(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "vite"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := newPolicyEnv(t, []string{root})
	subject := map[string]any{"kind": "tenant", "id": env.tenant.String()}
	if status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": subject, "kind": "shell.host_exec", "default": "allow",
		"rules": []map[string]any{{"mode": "deny", "name": "vite"}},
	}); status != http.StatusCreated {
		t.Fatalf("seed deny = %d %v", status, body)
	}
	// Malformed / non-UUID handle: 403 policy_consent_invalid, not echoed.
	policyID := bodyPolicyID(t, env, subject)
	status, body := env.do(http.MethodDelete, "/v1/permission-policies/"+policyID+"?decisionId=not-a-uuid", nil)
	if status != http.StatusForbidden || body["code"] != "policy_consent_invalid" || body["consentRequired"] == true {
		t.Fatalf("malformed handle = %d %v", status, body)
	}
	if _, echoed := body["decisionId"]; echoed {
		t.Fatalf("malformed decisionId echoed: %v", body)
	}
	// Expired decision: terminal expired code, no consentRequired.
	requestID := "expired-1"
	status, refusal := env.do(http.MethodDelete, "/v1/permission-policies/"+policyID+"?requestId="+requestID, nil)
	if status != http.StatusForbidden || refusal["code"] != "policy_not_approved" {
		t.Fatalf("delete ask = %d %v", status, refusal)
	}
	decisionID := refusal["decisionId"].(string)
	decisionUUID := uuid.MustParse(decisionID)
	// Expire it by cancelling through the broker (same namespace).
	if !env.broker.CancelDecision(context.Background(), env.tenant, policyconsent.Session(env.tenant), decisionUUID, "test expired") {
		t.Fatal("cancel decision returned false")
	}
	status, body = env.do(http.MethodDelete, "/v1/permission-policies/"+policyID+"?requestId="+requestID+"&decisionId="+decisionID, nil)
	if status != http.StatusForbidden || body["code"] != "policy_consent_expired" || body["consentRequired"] == true {
		t.Fatalf("expired replay = %d %v, want policy_consent_expired", status, body)
	}
	if hint, _ := body["hint"].(string); !strings.Contains(hint, "different requestId") {
		t.Fatalf("expired hint does not suggest a new requestId: %v", body)
	}
	// After a terminal decision, a new requestId opens a fresh question.
	status, fresh := env.do(http.MethodDelete, "/v1/permission-policies/"+policyID+"?requestId=expired-2", nil)
	if status != http.StatusForbidden || fresh["code"] != "policy_not_approved" || fresh["decisionId"] == decisionID {
		t.Fatalf("fresh request after terminal = %d %v", status, fresh)
	}

	// Unwired decision broker: typed 503 policy_consent_unavailable, never a
	// pending 403 that would send the CLI into an exit-3 dead end.
	noDecisions := New(Config{
		Identity: env.st, Access: &permittingAccess{}, Decisions: nil,
		PermissionPolicies: env.st, PolicyExecutableRoots: []string{root}, Logger: testLogger(),
	})
	noDecisionsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := auth.WithPrincipal(r.Context(), auth.Principal{
			Kind: auth.PrincipalHuman, TenantID: env.tenant, AccountID: envAccountID(env), IsSuperAdmin: true,
		})
		noDecisions.ServeHTTP(w, r.WithContext(ctx))
	}))
	t.Cleanup(noDecisionsServer.Close)
	req, err := http.NewRequest(http.MethodDelete, noDecisionsServer.URL+"/v1/permission-policies/"+policyID, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Tenant-ID", env.tenant.String())
	res, err := noDecisionsServer.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusServiceUnavailable || !strings.Contains(string(raw), "policy_consent_unavailable") {
		t.Fatalf("unwired broker = %d %s, want 503 policy_consent_unavailable", res.StatusCode, raw)
	}
}
