package main

// Session-scope guardian answer route binding (change keel-bash-host-exec, #621;
// Slice S3, task 3.4). A session-scope guardian policy opens its durable
// decision on the exact bound session; the HTTP session decision route runs the
// shared kind-aware authorizer (hostExecGuardianAnswerGate), so a non-owner
// principal that holds session.write is refused, while the session's owning
// Bot principal at the exact bound session answers and the command runs.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accessgate"
	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/execpolicy"
	"github.com/jixoai/keel/internal/harnessapi"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/hostexec"
	"github.com/jixoai/keel/internal/jobqueue"
	"github.com/jixoai/keel/internal/store"
)

// hostExecSessionAccess is the HTTP edge seam for the answer-route test: it
// resolves a mutable principal and allows session.write and all other keys, so
// the refusals it observes come from the guardian authority gate, not from the
// key gate.
type hostExecSessionAccess struct {
	harnessapi.Access
	mu        sync.Mutex
	principal access.Principal
}

func (a *hostExecSessionAccess) setPrincipal(principal access.Principal) {
	a.mu.Lock()
	a.principal = principal
	a.mu.Unlock()
}

func (a *hostExecSessionAccess) Principal(context.Context, uuid.UUID) (access.Principal, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.principal, nil
}

func (a *hostExecSessionAccess) Authorize(_ context.Context, _ access.Principal, key string, _ access.Resource) (access.Decision, error) {
	return access.Decision{Allow: true, Reason: access.ReasonAllow, Key: key, Scope: access.ScopeTenant}, nil
}

func (a *hostExecSessionAccess) Denied(context.Context, access.Principal, access.Decision, access.Resource) {
}

func hostExecHTTPAnswer(t *testing.T, server *httptest.Server, tenant, session uuid.UUID, decisionID string, body any) (int, map[string]any) {
	t.Helper()
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost,
		server.URL+"/v1/sessions/"+session.String()+"/decisions/"+decisionID, bytes.NewReader(encoded))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Tenant-ID", tenant.String())
	req.Header.Set("Content-Type", "application/json")
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var out map[string]any
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("decode answer (%d): %v raw=%s", res.StatusCode, err, raw)
		}
	}
	return res.StatusCode, out
}

func TestHostExecSessionScopeGuardianAnswerRouteAuthority(t *testing.T) {
	f := newHostExecAssembly(t, "")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// A session-scope guardian row on the parent session: node requires the
	// session's owning principal to answer in this exact session.
	if _, _, err := f.store.UpsertPermissionPolicy(ctx, store.PermissionPolicyRecord{
		TenantID: f.tenant, SubjectKind: store.PermissionPolicySubjectSession, SubjectID: f.session.String(),
		Kind: store.PermissionPolicyKindShellHostExec,
		Policy: execpolicy.Policy{Default: execpolicy.ModeAllow,
			Rules: []execpolicy.Rule{{Mode: execpolicy.ModeGuardian, Name: "node"}}},
		CreatedBy: f.account, UpdatedBy: f.account,
	}); err != nil {
		t.Fatalf("upsert session guardian policy: %v", err)
	}

	seam := &hostExecSessionAccess{}
	seam.setPrincipal(access.Principal{TenantID: f.tenant, AccountID: f.account, BotID: f.botID})
	api := harnessapi.New(harnessapi.Config{
		Identity:        f.store,
		Access:          seam,
		Decisions:       f.broker,
		Approvals:       f.approvals,
		SessionStore:    f.store,
		GuardianAnswers: hostExecGuardianAnswerGate{sandbox: f.sandbox, hostExec: f.guardian},
		Logger:          discardLogger(),
	})
	server := httptest.NewServer(accessgate.New(seam, api, discardLogger()))
	t.Cleanup(server.Close)

	// Run node in the parent session; the guardian blocks until answered.
	type runOutcome struct {
		stdout string
		stderr string
		status string
		err    error
	}
	results := make(chan runOutcome, 1)
	go func() {
		result, err := f.manager.Run(f.sessionCtx("call-session-guardian"), f.tenant, f.session,
			jobqueue.RunRequest{Command: "node --version"})
		results <- runOutcome{stdout: result.Stdout.Head + result.Stdout.Tail,
			stderr: result.Stderr.Head + result.Stderr.Tail, status: result.Status, err: err}
	}()

	// Wait for the durable decision to open on the exact bound session.
	var decision harnessext.Decision
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) && decision.DecisionID == "" {
		rows, err := f.broker.List(ctx, f.tenant, f.session)
		if err != nil {
			t.Fatalf("list decisions: %v", err)
		}
		for _, row := range rows {
			if row.Status == harnessext.DecisionOpen && row.Kind == "bash.host_exec.guardian" {
				decision = row
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	if decision.DecisionID == "" {
		t.Fatal("no open session-scope guardian decision appeared on the bound session")
	}
	decisionID := decision.DecisionID
	decisionUUID := uuid.MustParse(decisionID)

	// Wait until the transport registered the pending request (the gate fails
	// closed with not-found before remember completes).
	ownerCaller := hostexec.Caller{TenantID: f.tenant, AccountID: f.account, BotID: f.botID, SessionID: f.session}
	for time.Now().Before(deadline) {
		if _, err := f.guardian.AuthorizeAnswer(ctx, f.tenant, f.session, decisionUUID, ownerCaller); err == nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	// A non-owner principal with session.write is allowed through the route
	// matrix gate but refused by the guardian authority check; the question
	// stays open.
	seam.setPrincipal(access.Principal{TenantID: f.tenant, AccountID: uuid.New(), BotID: "sibling-bot"})
	if status, body := hostExecHTTPAnswer(t, server, f.tenant, f.session, decisionID,
		map[string]any{"optionId": "allow", "text": "non-owner"}); status != http.StatusForbidden {
		t.Fatalf("non-owner answer = %d %v, want 403", status, body)
	}
	if current, found := f.broker.Get(ctx, f.tenant, f.session, decisionUUID); !found ||
		current.Status != harnessext.DecisionOpen || current.Answer != nil {
		t.Fatalf("non-owner answer changed the decision: %+v found=%v", current, found)
	}

	// A non-owner using the wrong session path (sibling/session mismatch) is
	// also refused even with the owner principal. The sibling is a real owned
	// session so the route reaches the guardian gate instead of the 404 guard.
	sibling := uuid.New()
	if err := f.store.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: f.tenant, SessionID: sibling, BotID: f.botID,
		AccountID: f.account, CreatedByAccountID: f.account,
	}); err != nil {
		t.Fatalf("create sibling session: %v", err)
	}
	seam.setPrincipal(access.Principal{TenantID: f.tenant, AccountID: f.account, BotID: f.botID})
	// The decision is keyed by the bound session, so addressing it under a
	// sibling session path cannot even find it (404, no existence leak).
	if status, body := hostExecHTTPAnswer(t, server, f.tenant, sibling, decisionID,
		map[string]any{"optionId": "allow"}); status != http.StatusNotFound {
		t.Fatalf("wrong-session owner answer = %d %v, want 404", status, body)
	}
	if current, _ := f.broker.Get(ctx, f.tenant, f.session, decisionUUID); current.Status != harnessext.DecisionOpen {
		t.Fatalf("wrong-session answer changed the decision: %+v", current)
	}

	// The owning Bot principal in the exact bound session answers allow; the
	// route records the Bot as the decider and the waiting command runs.
	status, answered := hostExecHTTPAnswer(t, server, f.tenant, f.session, decisionID,
		map[string]any{"optionId": "allow", "text": "owner approved"})
	if status != http.StatusOK {
		t.Fatalf("owner answer = %d %v, want 200", status, answered)
	}
	if statusField, _ := answered["status"].(string); statusField != string(harnessext.DecisionAnswered) {
		t.Fatalf("owner answer status = %q full=%v", statusField, answered)
	}
	dec, _ := answered["decision"].(map[string]any)
	answer, _ := dec["answer"].(map[string]any)
	if answer == nil || answer["optionId"] != "allow" || answer["answeredBy"] != f.botID {
		t.Fatalf("owner answer attribution = %v", answer)
	}

	select {
	case got := <-results:
		if got.err != nil {
			t.Fatalf("run error: %v", got.err)
		}
		if got.status != store.BashJobExited || !strings.Contains(got.stdout, "node-version-1") {
			t.Fatalf("allowed owner did not run node: status=%s stdout=%q stderr=%q", got.status, got.stdout, got.stderr)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("command did not finish after owner HTTP answer")
	}
}

// TestHostExecSessionOverrideViaHTTPPolicySurfaceLiveReinherit drives the
// manual session-scope policy set/delete through the real HTTP policy surface
// and the real session builder: a narrowing session override refuses git while
// node runs; after an operator-approved delete the next run re-inherits the
// tenant default (all-open) and git runs again, with no implicit child rows.
func TestHostExecSessionOverrideViaHTTPPolicySurfaceLiveReinherit(t *testing.T) {
	f := newHostExecAssembly(t, "")
	ctx := context.Background()

	seam := &hostExecSessionAccess{}
	seam.setPrincipal(access.Principal{TenantID: f.tenant, AccountID: f.account, IsSuperAdmin: true})
	api := harnessapi.New(harnessapi.Config{
		Identity:              f.store,
		Access:                seam,
		Decisions:             f.broker,
		Approvals:             f.approvals,
		SessionStore:          f.store,
		PermissionPolicies:    f.store,
		PolicyExecutableRoots: []string{f.execRoot},
		Logger:                discardLogger(),
	})
	gated := accessgate.New(seam, api, discardLogger())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-Tenant-ID", f.tenant.String())
		ctx := auth.WithPrincipal(r.Context(), auth.Principal{
			Kind: auth.PrincipalHuman, TenantID: f.tenant, AccountID: f.account, IsSuperAdmin: true,
		})
		gated.ServeHTTP(w, r.WithContext(ctx))
	}))
	t.Cleanup(server.Close)

	httpJSON := func(method, path string, body any) (int, map[string]any) {
		t.Helper()
		var reader io.Reader
		if body != nil {
			encoded, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			reader = bytes.NewReader(encoded)
		}
		req, err := http.NewRequest(method, server.URL+path, reader)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Tenant-ID", f.tenant.String())
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		var out map[string]any
		if len(bytes.TrimSpace(raw)) > 0 {
			if err := json.Unmarshal(raw, &out); err != nil {
				t.Fatalf("decode %s %s (%d): %v raw=%s", method, path, res.StatusCode, err, raw)
			}
		}
		return res.StatusCode, out
	}

	// Set the session override through the HTTP surface: default deny + allow
	// node narrows this session's chain.
	status, created := httpJSON(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": map[string]any{"kind": "session", "id": f.session.String()},
		"kind":    "shell.host_exec", "default": "deny",
		"rules": []map[string]any{{"mode": "allow", "name": "node"}}, "reason": "tighten this session",
	})
	if status != http.StatusCreated {
		t.Fatalf("session override create = %d %v", status, created)
	}
	policyID := created["policy"].(map[string]any)["id"].(string)

	// Run in the session: git is refused by the session override while node
	// runs, and the denial audit names the session scope.
	first, err := f.manager.Run(f.sessionCtx("call-session-override"), f.tenant, f.session,
		jobqueue.RunRequest{Command: "git --version; echo marker; node --version"})
	if err != nil {
		t.Fatalf("run with session override: %v", err)
	}
	firstStdout := first.Stdout.Head + first.Stdout.Tail
	if strings.Contains(firstStdout, "git version 2.0") || !strings.Contains(firstStdout, "node-version-1") {
		t.Fatalf("session override did not narrow git / allow node: %q stderr=%q", firstStdout, first.Stderr.Head)
	}
	logs := f.logs.String()
	if !strings.Contains(logs, "event=session.host_exec_denied") ||
		!strings.Contains(logs, "scope_kind=session") || !strings.Contains(logs, "scope_id="+f.session.String()) {
		t.Fatalf("session override denial audit missing session scope: %s", logs)
	}

	// Removing the narrowing override is a widening delete: first attempt is
	// refused with 403 policy_not_approved and a decisionId; no write occurs.
	status, refusal := httpJSON(http.MethodDelete, "/v1/permission-policies/"+policyID+"?requestId=session-reinherit-1", nil)
	if status != http.StatusForbidden || refusal["code"] != "policy_not_approved" || refusal["consentRequired"] != true {
		t.Fatalf("delete session override without consent = %d %v", status, refusal)
	}
	decisionID, _ := refusal["decisionId"].(string)
	if decisionID == "" {
		t.Fatalf("delete refusal missing decisionId: %v", refusal)
	}
	if status, _ := httpJSON(http.MethodPost, "/v1/policy-approvals/"+decisionID,
		map[string]any{"optionId": "allow"}); status != http.StatusOK {
		t.Fatalf("approve session override delete = %d", status)
	}
	status, deleted := httpJSON(http.MethodDelete,
		"/v1/permission-policies/"+policyID+"?requestId=session-reinherit-1&decisionId="+decisionID+"&reason=reinherit", nil)
	if status != http.StatusOK || deleted["deleted"] != true {
		t.Fatalf("approved delete session override = %d %v", status, deleted)
	}

	// Rebuild: the session re-inherits the tenant default all-open, so git runs
	// again; no implicit per-session row was created elsewhere.
	second, err := f.manager.Run(f.sessionCtx("call-session-reinherit"), f.tenant, f.session,
		jobqueue.RunRequest{Command: "git --version; node --version"})
	if err != nil {
		t.Fatalf("run after session override removal: %v", err)
	}
	secondStdout := second.Stdout.Head + second.Stdout.Tail
	if !strings.Contains(secondStdout, "git version 2.0") || !strings.Contains(secondStdout, "node-version-1") {
		t.Fatalf("removed session override did not re-inherit all-open: %q stderr=%q", secondStdout, second.Stderr.Head)
	}
	policies, err := f.store.ListPermissionPolicies(ctx, f.tenant, store.PermissionPolicyFilter{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(policies) != 0 {
		t.Fatalf("expected no residual policy rows after deleting the session override, got %+v", policies)
	}
}
