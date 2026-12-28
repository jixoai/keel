package main

// `keel permission policy` CLI end-to-end (change keel-bash-host-exec, #621;
// Slice S3, task 3.2): the real harnessapi policy handlers, the real SQLite
// policy store, the real decision broker and the actual command tree. Covers
// the human table/JSON output, forbidden without the key, the pending-consent
// exit 3 and the approved replay after a human answers the approval route.

import (
	"context"
	"encoding/json"
	"errors"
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
	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/harnessapi"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/hostcmd"
	"github.com/jixoai/keel/internal/modulecli"
	"github.com/jixoai/keel/internal/store"
)

type permissionCLIFixture struct {
	st        *store.Store
	tenant    uuid.UUID
	accountID uuid.UUID
	broker    *harnessext.DecisionBroker
	roots     []string
}

func newPermissionCLIFixture(t *testing.T) *permissionCLIFixture {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "permission-cli.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "perm-"+tenant.String()[:8]); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	account, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "owner-" + tenant.String()[:8],
		DisplayName: "Owner", Kind: "human", IsSuperAdmin: true,
	})
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "vite"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	t.Cleanup(broker.Close)
	setAccountEnv(t, "owner", "correct horse")
	return &permissionCLIFixture{st: st, tenant: tenant, accountID: account.ID, broker: broker, roots: []string{root}}
}

// allowAllPolicyAccess allows every key and resolves the human principal. A
// test that needs a denied key wraps it.
type allowAllPolicyAccess struct{ fixture *permissionCLIFixture }

func (a allowAllPolicyAccess) Principal(context.Context, uuid.UUID) (access.Principal, error) {
	return access.Principal{TenantID: a.fixture.tenant, AccountID: a.fixture.accountID, IsSuperAdmin: true}, nil
}
func (a allowAllPolicyAccess) Authorize(_ context.Context, _ access.Principal, key string, _ access.Resource) (access.Decision, error) {
	return access.Decision{Allow: true, Reason: access.ReasonAllow, Key: key, Scope: access.ScopeTenant}, nil
}
func (a allowAllPolicyAccess) Visible(_ context.Context, _ access.Principal, key, _ string, ids []string) (access.VisibleResult, error) {
	return access.VisibleResult{
		IDs: ids, Scope: access.ScopeTenant,
		Decision: access.Decision{Allow: true, Reason: access.ReasonAllow, Key: key, Scope: access.ScopeTenant},
	}, nil
}
func (a allowAllPolicyAccess) Effective(context.Context, access.Principal) (access.Grants, error) {
	return access.Grants{}, nil
}
func (a allowAllPolicyAccess) CanGrant(context.Context, access.Principal, []access.Grant) error {
	return nil
}
func (a allowAllPolicyAccess) BotOwnerAccount(context.Context, uuid.UUID, string) (uuid.UUID, bool, error) {
	return a.fixture.accountID, false, nil
}
func (a allowAllPolicyAccess) AuditGrant(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, string, string, string, string, string, map[string]any) error {
	return nil
}
func (a allowAllPolicyAccess) AuditRelation(context.Context, uuid.UUID, uuid.UUID, string, string, string, string, string, string) error {
	return nil
}
func (a allowAllPolicyAccess) AuditSuperAdmin(context.Context, access.Principal, string, map[string]any) error {
	return nil
}
func (a allowAllPolicyAccess) AuditInvoke(context.Context, uuid.UUID, access.Principal, string, uuid.UUID, string) error {
	return nil
}
func (a allowAllPolicyAccess) AuditBotKey(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, string, string, string, string, string) error {
	return nil
}
func (a allowAllPolicyAccess) Denied(context.Context, access.Principal, access.Decision, access.Resource) {
}

func (f *permissionCLIFixture) server(t *testing.T, accessSeam harnessapi.Access) *httptest.Server {
	t.Helper()
	api := harnessapi.New(harnessapi.Config{
		Identity:              f.st,
		Access:                accessSeam,
		Decisions:             f.broker,
		PermissionPolicies:    f.st,
		PolicyExecutableRoots: f.roots,
		Logger:                slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/auth/session", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"authenticated":false,"bootstrapRequired":false}`))
	})
	mux.HandleFunc("POST /v1/auth/login", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"token":"keel_sess_permission"}`))
	})
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-Tenant-ID", f.tenant.String())
		ctx := auth.WithPrincipal(r.Context(), auth.Principal{
			Kind: auth.PrincipalHuman, TenantID: f.tenant, AccountID: f.accountID,
		})
		api.ServeHTTP(w, r.WithContext(ctx))
	}))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func TestPermissionPolicyCLICRUDAndLooseningConsent(t *testing.T) {
	f := newPermissionCLIFixture(t)
	server := f.server(t, allowAllPolicyAccess{fixture: f})

	// Create a tightening policy (default deny + allow node via rule grammar).
	code, stdout, stderr := runCLI(t, "permission", "policy", "set",
		"--server", server.URL, "--subject-kind", "tenant", "--subject-id", f.tenant.String(),
		"--default", "deny", "--rule", "allow,name=node,alias=n", "--reason", "whitelist", "--json")
	if code != 0 {
		t.Fatalf("set tightening exit=%d stderr=%s", code, stderr)
	}
	var created struct {
		Policy struct {
			ID       string `json:"id"`
			Revision int64  `json:"revision"`
			Default  string `json:"default"`
		} `json:"policy"`
		Created bool `json:"created"`
	}
	if err := json.Unmarshal([]byte(stdout), &created); err != nil || !created.Created || created.Policy.Revision != 1 || created.Policy.Default != "deny" {
		t.Fatalf("set json = %s err=%v", stdout, err)
	}
	policyID := created.Policy.ID

	// Human show and list.
	code, stdout, stderr = runCLI(t, "permission", "policy", "show", policyID, "--server", server.URL)
	if code != 0 || !strings.Contains(stdout, "default:  deny") || !strings.Contains(stdout, "name=node") {
		t.Fatalf("show = %d %q stderr=%s", code, stdout, stderr)
	}
	code, stdout, stderr = runCLI(t, "permission", "policy", "list", "--server", server.URL)
	if code != 0 || !strings.Contains(stdout, "SUBJECT") || !strings.Contains(stdout, policyID) {
		t.Fatalf("human list = %d %q stderr=%s", code, stdout, stderr)
	}
	code, stdout, stderr = runCLI(t, "permission", "policy", "list", "--server", server.URL, "--ids")
	if code != 0 || strings.TrimSpace(stdout) != policyID {
		t.Fatalf("list --ids = %d %q stderr=%s", code, stdout, stderr)
	}

	// Loosening set without consent: exit 3 in --json with decision id and
	// consentRequired:true, stdout empty.
	code, stdout, stderr = runCLI(t, "permission", "policy", "set",
		"--server", server.URL, "--subject-kind", "tenant", "--subject-id", f.tenant.String(),
		"--default", "allow", "--reason", "open", "--request-id", "req-open-1", "--json")
	if code != 3 {
		t.Fatalf("loosening set exit=%d, want 3; stderr=%s", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("loosening set wrote stdout: %q", stdout)
	}
	var pending struct {
		Error struct {
			Code            string   `json:"code"`
			DecisionID      string   `json:"decisionId"`
			ConsentRequired bool     `json:"consentRequired"`
			Reasons         []string `json:"reasons"`
			Hint            string   `json:"hint"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &pending); err != nil {
		t.Fatalf("pending stderr = %q: %v", stderr, err)
	}
	if pending.Error.Code != "policy_not_approved" || pending.Error.DecisionID == "" || !pending.Error.ConsentRequired {
		t.Fatalf("pending error = %+v", pending.Error)
	}
	if len(pending.Error.Reasons) == 0 || pending.Error.Hint == "" {
		t.Fatalf("pending error missing reasons/hint: %+v", pending.Error)
	}
	decisionID := pending.Error.DecisionID

	// The approved replay before the operator answers is still exit 3.
	code, _, stderr = runCLI(t, "permission", "policy", "set",
		"--server", server.URL, "--subject-kind", "tenant", "--subject-id", f.tenant.String(),
		"--default", "allow", "--reason", "open", "--request-id", "req-open-1",
		"--consent", decisionID, "--json")
	if code != 3 {
		t.Fatalf("unapproved replay exit=%d, want 3; stderr=%s", code, stderr)
	}

	// A human operator answers /v1/policy-approvals/{decisionId} allow; the
	// command then applies the change exactly once with --consent + --request-id.
	req, _ := http.NewRequest(http.MethodPost, server.URL+"/v1/policy-approvals/"+decisionID,
		strings.NewReader(`{"optionId":"allow"}`))
	req.Header.Set("Content-Type", "application/json")
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("answer approval = %d, want 200", res.StatusCode)
	}
	code, stdout, stderr = runCLI(t, "permission", "policy", "set",
		"--server", server.URL, "--subject-kind", "tenant", "--subject-id", f.tenant.String(),
		"--default", "allow", "--reason", "open", "--request-id", "req-open-1",
		"--consent", decisionID, "--json")
	if code != 0 {
		t.Fatalf("approved replay exit=%d stderr=%s", code, stderr)
	}
	var applied struct {
		Policy struct {
			Revision int64  `json:"revision"`
			Default  string `json:"default"`
		} `json:"policy"`
	}
	if err := json.Unmarshal([]byte(stdout), &applied); err != nil || applied.Policy.Revision != 2 || applied.Policy.Default != "allow" {
		t.Fatalf("applied = %s err=%v", stdout, err)
	}

	// Delete of a widening row is also exit 3 pending consent; the approval
	// route answer allow then the delete applies.
	code, stdout, stderr = runCLI(t, "permission", "policy", "set",
		"--server", server.URL, "--subject-kind", "bot", "--subject-id", "bot-del",
		"--default", "allow", "--rule", "deny,name=vite", "--reason", "deny row", "--json")
	if code != 0 {
		t.Fatalf("seed bot deny exit=%d stderr=%s", code, stderr)
	}
	var botCreated struct {
		Policy struct {
			ID string `json:"id"`
		} `json:"policy"`
	}
	if err := json.Unmarshal([]byte(stdout), &botCreated); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr = runCLI(t, "permission", "policy", "delete", botCreated.Policy.ID,
		"--server", server.URL, "--reason", "remove deny", "--request-id", "req-del-1", "--json")
	if code != 3 {
		t.Fatalf("delete loosening exit=%d, want 3; stderr=%s", code, stderr)
	}
	var deletePending struct {
		Error struct {
			DecisionID string `json:"decisionId"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &deletePending); err != nil || deletePending.Error.DecisionID == "" {
		t.Fatalf("delete pending = %q err=%v", stderr, err)
	}
	req, _ = http.NewRequest(http.MethodPost, server.URL+"/v1/policy-approvals/"+deletePending.Error.DecisionID,
		strings.NewReader(`{"optionId":"allow"}`))
	req.Header.Set("Content-Type", "application/json")
	res, err = server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("answer delete approval = %d, want 200", res.StatusCode)
	}
	code, stdout, stderr = runCLI(t, "permission", "policy", "delete", botCreated.Policy.ID,
		"--server", server.URL, "--reason", "remove deny", "--request-id", "req-del-1", "--consent", deletePending.Error.DecisionID)
	if code != 0 || !strings.Contains(stdout, "deleted policy "+botCreated.Policy.ID) {
		t.Fatalf("approved delete = %d %q stderr=%s", code, stdout, stderr)
	}
}

func TestPermissionPolicyCLIForbiddenWithoutKey(t *testing.T) {
	f := newPermissionCLIFixture(t)
	denied := denyingPolicyAccess{allowAllPolicyAccess: allowAllPolicyAccess{fixture: f}}
	server := f.server(t, denied)
	code, stdout, stderr := runCLI(t, "permission", "policy", "list", "--server", server.URL, "--json")
	if code != 1 {
		t.Fatalf("forbidden list exit=%d, want 1; stderr=%s", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("forbidden list wrote stdout: %q", stdout)
	}
	var envelope struct {
		Error struct {
			Code        string `json:"code"`
			RequiredKey string `json:"requiredKey"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &envelope); err != nil {
		t.Fatalf("stderr = %q: %v", stderr, err)
	}
	if envelope.Error.Code != "forbidden" || envelope.Error.RequiredKey != access.KeyShellExecPolicy {
		t.Fatalf("forbidden envelope = %+v", envelope.Error)
	}
	// Human mode names the required key on stderr.
	code, _, stderr = runCLI(t, "permission", "policy", "show", uuid.NewString(), "--server", server.URL)
	if code != 1 || !strings.Contains(stderr, "required permission: shell.exec.policy") {
		t.Fatalf("human forbidden show = %d stderr=%s", code, stderr)
	}
}

type denyingPolicyAccess struct{ allowAllPolicyAccess }

func (a denyingPolicyAccess) Authorize(_ context.Context, _ access.Principal, key string, _ access.Resource) (access.Decision, error) {
	if key == access.KeyShellExecPolicy {
		return access.Decision{
			Allow: false, Key: key, Reason: access.ReasonMissingGrant, Scope: access.ScopeTenant,
		}, nil
	}
	return access.Decision{Allow: true, Reason: access.ReasonAllow, Key: key, Scope: access.ScopeTenant}, nil
}

func TestPermissionPolicyCLISessionSubjectSetDeleteAndReinherit(t *testing.T) {
	f := newPermissionCLIFixture(t)
	ctx := context.Background()
	// Seed a session owned by a Bot/account so the CLI session subject resolves
	// to a real session row.
	account := store.AccountRecord{
		TenantID: f.tenant, ID: f.accountID, Username: "owner", DisplayName: "Owner", Kind: "human",
	}
	// The fixture already seeded the super-admin account; reuse it.
	accounts, err := f.st.ListAccounts(ctx, f.tenant, 10)
	if err != nil || len(accounts) == 0 {
		t.Fatalf("list accounts: %v", err)
	}
	account = accounts[0]
	role, err := f.st.CreateRole(ctx, store.RoleRecord{TenantID: f.tenant, ID: uuid.New(), Name: "Worker"})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := f.st.CreateProfile(ctx, store.ProfileRecord{TenantID: f.tenant, ID: uuid.New(), AccountID: account.ID, RoleID: role.ID})
	if err != nil {
		t.Fatal(err)
	}
	botID := "bot-cli-session"
	if _, err := f.st.CreateBotWithOwner(ctx, store.BotRecord{
		TenantID: f.tenant, ID: botID, Name: "Worker", ProfileID: profile.ID,
		ModelKind:    "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness:      json.RawMessage(`{}`),
	}, account.ID, account.ID); err != nil {
		t.Fatal(err)
	}
	session := uuid.New()
	if err := f.st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: f.tenant, SessionID: session, BotID: botID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatal(err)
	}
	server := f.server(t, allowAllPolicyAccess{fixture: f})

	// Tightening session override via the CLI session subject.
	code, stdout, stderr := runCLI(t, "permission", "policy", "set",
		"--server", server.URL, "--subject-kind", "session", "--subject-id", session.String(),
		"--default", "deny", "--rule", "allow,name=node", "--reason", "narrow child session", "--json")
	if code != 0 {
		t.Fatalf("session set tightening exit=%d stderr=%s", code, stderr)
	}
	var created struct {
		Policy struct {
			ID            string `json:"id"`
			Revision      int64  `json:"revision"`
			Subject       struct{ Kind, ID string }
			Default       string `json:"default"`
			UpdatedReason string `json:"updatedReason"`
		} `json:"policy"`
		Created bool `json:"created"`
	}
	if err := json.Unmarshal([]byte(stdout), &created); err != nil || !created.Created ||
		created.Policy.Revision != 1 || created.Policy.Subject.Kind != "session" ||
		created.Policy.Subject.ID != session.String() || created.Policy.Default != "deny" {
		t.Fatalf("session set json = %s err=%v", stdout, err)
	}
	policyID := created.Policy.ID

	// List filtered by subjectKind=session returns the row.
	code, stdout, stderr = runCLI(t, "permission", "policy", "list", "--server", server.URL,
		"--subject-kind", "session", "--subject-id", session.String(), "--ids")
	if code != 0 || strings.TrimSpace(stdout) != policyID {
		t.Fatalf("session list --ids = %d %q stderr=%s", code, stdout, stderr)
	}
	// Show names the session subject.
	code, stdout, stderr = runCLI(t, "permission", "policy", "show", policyID, "--server", server.URL)
	if code != 0 || !strings.Contains(stdout, "session "+session.String()) || !strings.Contains(stdout, "default:  deny") {
		t.Fatalf("session show = %d %q stderr=%s", code, stdout, stderr)
	}

	// Loosening delete (removing the narrowing session row re-inherits the
	// all-open tenant default) exits 3 with consentRequired and a decision id.
	code, stdout, stderr = runCLI(t, "permission", "policy", "delete", policyID,
		"--server", server.URL, "--reason", "re-inherit", "--request-id", "session-reinherit-cli", "--json")
	if code != 3 || stdout != "" {
		t.Fatalf("session delete loosening = exit %d stdout=%q stderr=%s, want exit 3", code, stdout, stderr)
	}
	var pending struct {
		Error struct {
			Code            string   `json:"code"`
			DecisionID      string   `json:"decisionId"`
			ConsentRequired bool     `json:"consentRequired"`
			Reasons         []string `json:"reasons"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &pending); err != nil {
		t.Fatalf("session delete pending stderr = %q: %v", stderr, err)
	}
	if pending.Error.Code != "policy_not_approved" || pending.Error.DecisionID == "" ||
		!pending.Error.ConsentRequired || len(pending.Error.Reasons) == 0 {
		t.Fatalf("session delete pending = %+v", pending.Error)
	}
	// A replay before the operator answers is still exit 3.
	code, _, stderr = runCLI(t, "permission", "policy", "delete", policyID,
		"--server", server.URL, "--reason", "re-inherit", "--request-id", "session-reinherit-cli",
		"--consent", pending.Error.DecisionID, "--json")
	if code != 3 {
		t.Fatalf("unanswered replay exit=%d, want 3; stderr=%s", code, stderr)
	}
	// Operator answers allow; the same delete with --consent + request-id applies.
	req, _ := http.NewRequest(http.MethodPost, server.URL+"/v1/policy-approvals/"+pending.Error.DecisionID,
		strings.NewReader(`{"optionId":"allow"}`))
	req.Header.Set("Content-Type", "application/json")
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("answer session delete approval = %d, want 200", res.StatusCode)
	}
	code, stdout, stderr = runCLI(t, "permission", "policy", "delete", policyID,
		"--server", server.URL, "--reason", "re-inherit", "--request-id", "session-reinherit-cli",
		"--consent", pending.Error.DecisionID, "--json")
	if code != 0 {
		t.Fatalf("approved session delete exit=%d stderr=%s", code, stderr)
	}
	var deleted struct {
		Deleted  bool   `json:"deleted"`
		PolicyID string `json:"policyId"`
	}
	if err := json.Unmarshal([]byte(stdout), &deleted); err != nil || !deleted.Deleted || deleted.PolicyID != policyID {
		t.Fatalf("approved session delete json = %s err=%v", stdout, err)
	}
	// No session row remains: the session re-inherits.
	code, stdout, stderr = runCLI(t, "permission", "policy", "list", "--server", server.URL,
		"--subject-kind", "session", "--subject-id", session.String(), "--json")
	if code != 0 {
		t.Fatalf("list after delete exit=%d stderr=%s", code, stderr)
	}
	var listed struct {
		Policies []map[string]any `json:"policies"`
	}
	if err := json.Unmarshal([]byte(stdout), &listed); err != nil || len(listed.Policies) != 0 {
		t.Fatalf("session list after delete = %s err=%v", stdout, err)
	}
}

// TestPermissionPolicyCLIDeniedAndHelp pins review B-P1-6/B-P2-1/B-P2-2: a
// denied approval is a terminal exit-1 refusal with policy_consent_denied (not
// exit 3 pending); --no-wait is accepted and behaves as the default immediate
// pending exit 3; help switches exit 0; --kind is documented and passed.
func TestPermissionPolicyCLIDeniedAndHelp(t *testing.T) {
	f := newPermissionCLIFixture(t)
	server := f.server(t, allowAllPolicyAccess{fixture: f})

	// Seed a whitelist then ask for a loosening.
	code, stdout, stderr := runCLI(t, "permission", "policy", "set",
		"--server", server.URL, "--subject-kind", "tenant", "--subject-id", f.tenant.String(),
		"--default", "deny", "--rule", "allow,name=node", "--json")
	if code != 0 {
		t.Fatalf("seed exit=%d stderr=%s", code, stderr)
	}
	code, stdout, stderr = runCLI(t, "permission", "policy", "set",
		"--server", server.URL, "--subject-kind", "tenant", "--subject-id", f.tenant.String(),
		"--default", "allow", "--reason", "open", "--request-id", "deny-cli-1", "--no-wait", "--json")
	if code != 3 || stdout != "" {
		t.Fatalf("no-wait loosening exit=%d stdout=%q stderr=%s, want 3", code, stdout, stderr)
	}
	var pending struct {
		Error struct {
			Code            string `json:"code"`
			DecisionID      string `json:"decisionId"`
			ConsentRequired bool   `json:"consentRequired"`
			AnswerURL       string `json:"answerUrl"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &pending); err != nil {
		t.Fatalf("pending stderr = %q: %v", stderr, err)
	}
	if pending.Error.Code != "policy_not_approved" || pending.Error.DecisionID == "" ||
		!pending.Error.ConsentRequired || pending.Error.AnswerURL != "/v1/policy-approvals/"+pending.Error.DecisionID {
		t.Fatalf("pending envelope = %+v", pending.Error)
	}
	// Operator denies.
	req, _ := http.NewRequest(http.MethodPost, server.URL+"/v1/policy-approvals/"+pending.Error.DecisionID,
		strings.NewReader(`{"optionId":"deny"}`))
	req.Header.Set("Content-Type", "application/json")
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("deny answer = %d", res.StatusCode)
	}
	// Replay is terminal exit 1 with policy_consent_denied and no consentRequired.
	code, stdout, stderr = runCLI(t, "permission", "policy", "set",
		"--server", server.URL, "--subject-kind", "tenant", "--subject-id", f.tenant.String(),
		"--default", "allow", "--reason", "open", "--request-id", "deny-cli-1",
		"--consent", pending.Error.DecisionID, "--json")
	if code != 1 || stdout != "" {
		t.Fatalf("denied replay exit=%d stdout=%q stderr=%s, want 1", code, stdout, stderr)
	}
	var denied struct {
		Error struct {
			Code            string `json:"code"`
			ConsentRequired bool   `json:"consentRequired"`
			Hint            string `json:"hint"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &denied); err != nil {
		t.Fatalf("denied stderr = %q: %v", stderr, err)
	}
	if denied.Error.Code != "policy_consent_denied" || denied.Error.ConsentRequired {
		t.Fatalf("denied envelope = %+v", denied.Error)
	}
	// A fresh requestId after the terminal denial opens a new question (exit 3).
	code, _, stderr = runCLI(t, "permission", "policy", "set",
		"--server", server.URL, "--subject-kind", "tenant", "--subject-id", f.tenant.String(),
		"--default", "allow", "--reason", "open", "--request-id", "deny-cli-2", "--json")
	if code != 3 {
		t.Fatalf("fresh request after denied exit=%d stderr=%s, want 3", code, stderr)
	}

	// Help switches exit 0 with usage on stdout (and no request).
	for _, args := range [][]string{
		{"permission", "--help"},
		{"permission", "help"},
		{"permission", "policy", "--help"},
		{"permission", "policy", "help"},
		{"permission", "policy", "set", "--help"},
	} {
		code, stdout, stderr := runCLI(t, args...)
		if code != 0 || (!strings.Contains(stdout, "Usage:") && !strings.Contains(stdout, "usage:")) || stderr != "" {
			t.Fatalf("%v = exit %d stdout=%q stderr=%q, want exit 0 usage on stdout", args, code, stdout, stderr)
		}
	}
}

// TestPermissionPolicyCLIShowJSONToSetRulesJSONRoundTrip pins issue #688
// finding 1 at the CLI: `permission policy show --json` prints the policy with
// executable projected to a basename, and that document's rules can be fed
// straight back to `permission policy set --rules-json` without the server
// refusing `executable "node" is not absolute`.
func TestPermissionPolicyCLIShowJSONToSetRulesJSONRoundTrip(t *testing.T) {
	if !hostcmd.Supported() {
		t.Skip("host commands are unsupported on this platform")
	}
	f := newPermissionCLIFixture(t)
	root := f.roots[0]
	if canonical, err := filepath.EvalSymlinks(root); err == nil {
		root = canonical
	}
	nodePath := filepath.Join(root, "node")
	if err := os.WriteFile(nodePath, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	server := f.server(t, allowAllPolicyAccess{fixture: f})

	// Seed a whitelist that pins node to its absolute canonical path.
	code, stdout, stderr := runCLI(t, "permission", "policy", "set",
		"--server", server.URL, "--subject-kind", "tenant", "--subject-id", f.tenant.String(),
		"--default", "deny", "--rule", "allow,name=node,executable="+nodePath, "--reason", "pin node", "--json")
	if code != 0 {
		t.Fatalf("seed set exit=%d stderr=%s", code, stderr)
	}
	var created struct {
		Policy struct {
			ID string `json:"id"`
		} `json:"policy"`
	}
	if err := json.Unmarshal([]byte(stdout), &created); err != nil || created.Policy.ID == "" {
		t.Fatalf("seed set stdout=%s err=%v", stdout, err)
	}
	if strings.Contains(stdout, root) {
		t.Fatalf("set stdout leaked the absolute host path: %s", stdout)
	}

	// show --json projects executable to the basename and carries no path.
	code, shown, stderr := runCLI(t, "permission", "policy", "show", created.Policy.ID, "--server", server.URL, "--json")
	if code != 0 {
		t.Fatalf("show exit=%d stderr=%s", code, stderr)
	}
	if strings.Contains(shown, root) {
		t.Fatalf("show --json leaked the absolute host path: %s", shown)
	}
	if !strings.Contains(shown, `"executable": "node"`) {
		t.Fatalf("show --json did not project the executable basename: %s", shown)
	}

	// Extract the rules document and feed it to set --rules-json unchanged.
	var shownDoc struct {
		Policy struct {
			Subject struct {
				Kind string `json:"kind"`
				ID   string `json:"id"`
			} `json:"subject"`
			Kind    string `json:"kind"`
			Default string `json:"default"`
			Rules   []any  `json:"rules"`
		} `json:"policy"`
	}
	if err := json.Unmarshal([]byte(shown), &shownDoc); err != nil {
		t.Fatalf("decode shown: %v", err)
	}
	rulesJSON, err := json.Marshal(shownDoc.Policy.Rules)
	if err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr = runCLI(t, "permission", "policy", "set",
		"--server", server.URL,
		"--subject-kind", shownDoc.Policy.Subject.Kind, "--subject-id", shownDoc.Policy.Subject.ID,
		"--default", shownDoc.Policy.Default,
		"--rules-json", string(rulesJSON), "--reason", "round-trip via show --json", "--json")
	if code != 0 {
		t.Fatalf("set --rules-json round-trip exit=%d stdout=%q stderr=%s", code, stdout, stderr)
	}
	if strings.Contains(stdout, root) {
		t.Fatalf("set round-trip stdout leaked the absolute host path: %s", stdout)
	}
	var applied struct {
		Policy struct {
			Revision int64 `json:"revision"`
			Rules    []struct {
				Executable string `json:"executable"`
			} `json:"rules"`
		} `json:"policy"`
	}
	if err := json.Unmarshal([]byte(stdout), &applied); err != nil || applied.Policy.Revision != 2 ||
		len(applied.Policy.Rules) != 1 || applied.Policy.Rules[0].Executable != "node" {
		t.Fatalf("applied round-trip = %s err=%v", stdout, err)
	}
	// The stored row still carries the canonical absolute path.
	record, found, err := f.st.GetPermissionPolicy(context.Background(), f.tenant,
		store.PermissionPolicyKindShellHostExec, "tenant", f.tenant.String())
	if err != nil || !found || len(record.Policy.Rules) != 1 || record.Policy.Rules[0].Executable != nodePath {
		t.Fatalf("stored canonical executable = %+v found=%v err=%v", record.Policy, found, err)
	}
}

// TestPermissionPolicyCLIErrorReaderRedactsReasons pins the CLI's defensive
// reason projection (issue #688 finding 3): a refusal body from an older server
// that still echoes an absolute host path in its reasons is printed redacted.
func TestPermissionPolicyCLIErrorReaderRedactsReasons(t *testing.T) {
	body := `{"error":"refused","code":"policy_not_approved","consentRequired":true,"decisionId":"d-1",` +
		`"reasons":["command node launch target changes from \"node\" to \"/private/host/roots/bin/node\""]}`
	response := &http.Response{
		StatusCode: http.StatusForbidden,
		Body:       io.NopCloser(strings.NewReader(body)),
	}
	err := readAPIError(response)
	refusal, ok := err.(*apiError)
	if !ok {
		t.Fatalf("readAPIError = %T %v, want *apiError", err, err)
	}
	if len(refusal.Reasons) != 1 || strings.Contains(refusal.Reasons[0], "/private/host/roots/bin/node") || !strings.Contains(refusal.Reasons[0], `"node"`) {
		t.Fatalf("CLI reason redaction = %q, want the basename only", refusal.Reasons)
	}
	// The policy CLI transport also redacts Reasons it maps to the module
	// envelope (both the pending approval and the terminal refusal paths).
	mapped := policyCLIError(&apiError{
		Status: http.StatusForbidden, Code: "policy_not_approved", Message: "refused",
		ConsentRequired: false, DecisionID: "d-1",
		Reasons: []string{`to "/private/host/roots/bin/node"`},
	})
	var refusalDoc *modulecli.Error
	if !errors.As(mapped, &refusalDoc) {
		t.Fatalf("policyCLIError = %T %v, want *modulecli.Error", mapped, mapped)
	}
	if len(refusalDoc.Reasons) != 1 || strings.Contains(refusalDoc.Reasons[0], "/private/host/roots/bin/node") {
		t.Fatalf("policyCLIError reasons not redacted: %q", refusalDoc.Reasons)
	}
}
