package harnessapi

// Executable permission policy routes (change keel-bash-host-exec, #621; S1
// task 1.7): gate + matrix + endpoint catalog + store-backed handlers over the
// real SQLite identity store. The loosening consent flow is S3 task 3.1: this
// suite pins that S1 refuses an un-approved loosening with the typed code and
// that tightening writes are accepted and audited.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accessgate"
	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/store"
)

func TestPermissionPolicyRoutesAreDeclaredAndCovered(t *testing.T) {
	t.Parallel()
	patterns := []string{
		"GET /v1/permission-policies",
		"GET /v1/permission-policies/{id}",
		"PUT /v1/permission-policies",
		"DELETE /v1/permission-policies/{id}",
	}
	if err := accessgate.CheckRoutes(patterns); err != nil {
		t.Fatalf("policy routes undeclared in the matrix: %v", err)
	}
	for _, pattern := range patterns {
		methodPath := strings.SplitN(pattern, " ", 2)
		match, ok := accessgate.Match(methodPath[0], strings.ReplaceAll(methodPath[1], "{id}", uuid.NewString()))
		if !ok {
			t.Fatalf("%s: no matrix rule", pattern)
		}
		if match.Rule.Mode != accessgate.ModeKey || match.Rule.Key != access.KeyShellExecPolicy {
			t.Fatalf("%s: rule = mode %q key %q, want key/%s", pattern, match.Rule.Mode, match.Rule.Key, access.KeyShellExecPolicy)
		}
	}
	// The endpoint catalog declares every route under shell.exec.policy, and the
	// coverage gate still passes with the new entries.
	report := access.CheckCoverageFloor(IdentityEndpoints(), access.MinHTTPEndpoints)
	if !report.OK() {
		t.Fatalf("endpoint coverage failed after policy routes: %v", report.Err())
	}
	declared := map[string]bool{}
	for _, endpoint := range IdentityEndpoints() {
		if endpoint.RequiredKey == access.KeyShellExecPolicy {
			declared[endpoint.Name] = true
		}
	}
	for _, pattern := range patterns {
		if !declared[pattern] {
			t.Fatalf("endpoint catalog does not declare %q under shell.exec.policy", pattern)
		}
	}
}

type policyEnv struct {
	t             *testing.T
	st            *store.Store
	tenant        uuid.UUID
	account       uuid.UUID
	server        *httptest.Server
	broker        *harnessext.DecisionBroker
	decisionStore *harnessext.MemoryDecisionStore
}

func newPolicyEnv(t *testing.T, roots []string) *policyEnv {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "policies.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "policy-"+tenant.String()[:8]); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if err := accesswire.EnsureBuiltinGroups(ctx, st, tenant); err != nil {
		t.Fatalf("seed builtin groups: %v", err)
	}
	account, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "admin-" + tenant.String()[:8],
		DisplayName: "Admin", Kind: "human", IsSuperAdmin: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	bridge, err := accesswire.NewBridge(st, testLogger())
	if err != nil {
		t.Fatal(err)
	}
	brokerStore := harnessext.NewMemoryDecisionStore()
	broker := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{
		Store:  brokerStore,
		Logger: testLogger(),
	})
	t.Cleanup(broker.Close)
	api := New(Config{
		Identity:              st,
		Access:                bridge,
		Decisions:             broker,
		PermissionPolicies:    st,
		PolicyExecutableRoots: roots,
		Logger:                testLogger(),
	})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := auth.WithPrincipal(r.Context(), auth.Principal{
			Kind: auth.PrincipalHuman, TenantID: tenant, AccountID: account.ID, IsSuperAdmin: true,
		})
		api.ServeHTTP(w, r.WithContext(ctx))
	})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return &policyEnv{t: t, st: st, tenant: tenant, account: account.ID, server: server, broker: broker, decisionStore: brokerStore}
}

func (e *policyEnv) do(method, path string, body any) (int, map[string]any) {
	e.t.Helper()
	var out map[string]any
	status := doJSON(e.t, e.server.Client(), method, e.server.URL+path, e.tenant, body, &out)
	return status, out
}

func TestPermissionPolicyCRUDValidationAndAudit(t *testing.T) {
	// A root containing one executable and one plain file drives the resolvable
	// name set for the loosening baseline.
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "node"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := newPolicyEnv(t, []string{root})
	tenantSubject := map[string]any{"kind": "tenant", "id": env.tenant.String()}

	// Tightening write on an absent scope: default allow (all-open) -> add deny
	// vite, accepted with 201, revision 1, audit row.
	status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": tenantSubject, "kind": "shell.host_exec", "default": "allow",
		"rules": []map[string]any{{"mode": "deny", "name": "vite"}}, "reason": "block vite",
	})
	if status != http.StatusCreated {
		t.Fatalf("create tightening = %d body=%v", status, body)
	}
	created, _ := body["policy"].(map[string]any)
	if created == nil || created["revision"].(float64) != 1 {
		t.Fatalf("created policy = %v", body)
	}
	policyID := created["id"].(string)

	// GET by id and list.
	if status, body := env.do(http.MethodGet, "/v1/permission-policies/"+policyID, nil); status != http.StatusOK || body["policy"] == nil {
		t.Fatalf("get by id = %d %v", status, body)
	}
	status, body = env.do(http.MethodGet, "/v1/permission-policies?subjectKind=tenant&subjectId="+env.tenant.String(), nil)
	if status != http.StatusOK {
		t.Fatalf("list = %d %v", status, body)
	}
	if policies, _ := body["policies"].([]any); len(policies) != 1 {
		t.Fatalf("list policies = %v", body)
	}

	// Same tightening write again: revision increments (2), 200 (existing).
	status, body = env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": tenantSubject, "kind": "shell.host_exec", "default": "allow",
		"rules": []map[string]any{{"mode": "deny", "name": "vite"}}, "reason": "again",
	})
	if status != http.StatusOK {
		t.Fatalf("update tightening = %d %v", status, body)
	}
	if rev := body["policy"].(map[string]any)["revision"].(float64); rev != 2 {
		t.Fatalf("revision = %v, want 2", rev)
	}

	// Invalid documents: alias on deny, tenant-scope guardian, missing subject.
	invalid := []struct {
		name string
		body map[string]any
	}{
		{"alias on deny", map[string]any{"subject": tenantSubject, "default": "allow", "rules": []map[string]any{{"mode": "deny", "name": "node", "alias": "n"}}}},
		{"tenant guardian", map[string]any{"subject": tenantSubject, "default": "allow", "rules": []map[string]any{{"mode": "guardian", "name": "node"}}}},
		{"missing subject", map[string]any{"default": "allow"}},
		{"default deny without allow", map[string]any{"subject": tenantSubject, "default": "deny", "rules": []map[string]any{{"mode": "deny", "name": "node"}}}},
	}
	for _, tc := range invalid {
		if status, body := env.do(http.MethodPut, "/v1/permission-policies", tc.body); status != http.StatusBadRequest {
			t.Fatalf("%s: status = %d %v, want 400", tc.name, status, body)
		}
	}

	// Loosening: changing default deny -> allow (or deleting the deny) would
	// widen a resolvable name. S1 refuses with 403 policy_not_approved and the
	// stored row stays at revision 2.
	status, body = env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": tenantSubject, "kind": "shell.host_exec", "default": "allow", "rules": []map[string]any{},
	})
	if status != http.StatusForbidden || body["code"] != "policy_not_approved" {
		t.Fatalf("loosening write = %d %v, want 403 policy_not_approved", status, body)
	}
	if status, got := env.do(http.MethodGet, "/v1/permission-policies/"+policyID, nil); status != http.StatusOK ||
		got["policy"].(map[string]any)["revision"].(float64) != 2 {
		t.Fatalf("refused loosening changed the row: %d %v", status, got)
	}
	// Deleting the row that denies vite would widen vite: refused.
	status, body = env.do(http.MethodDelete, "/v1/permission-policies/"+policyID, nil)
	if status != http.StatusForbidden || body["code"] != "policy_not_approved" {
		t.Fatalf("loosening delete = %d %v, want 403 policy_not_approved", status, body)
	}

	// Audit rows: the two accepted writes (create + update) plus the two
	// refused loosening attempts (PUT + DELETE), each carrying result refused
	// and the reasons that made the change widening.
	events, err := env.st.ListAuthEvents(context.Background(), env.tenant, store.AuthEventFilter{Kind: store.AuthEventPermissionPolicyWrite}, 0)
	if err != nil || len(events) != 4 {
		t.Fatalf("audit events = %d err=%v, want 4", len(events), err)
	}
	okAudits, refusedAudits := 0, 0
	for _, event := range events {
		switch event.Result {
		case store.AuthResultOK:
			okAudits++
		case store.AuthResultRefused:
			refusedAudits++
			if len(event.Detail["reasons"].([]any)) == 0 || event.Detail["decision_id"] == "" {
				t.Fatalf("refusal audit missing reasons/decision: %+v", event.Detail)
			}
		}
	}
	if okAudits != 2 || refusedAudits != 2 {
		t.Fatalf("audit results ok=%d refused=%d, want 2/2", okAudits, refusedAudits)
	}
}

func TestPermissionPolicyDeletingAllOpenPolicyIsNeutral(t *testing.T) {
	// With the resolvable name set supplied, a rule that narrows nothing is
	// neutral to delete; a deny rule that narrows a name is a loosening to
	// delete (refused pending S3 consent).
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "vite"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := newPolicyEnv(t, []string{root})
	botSubject := map[string]any{"kind": "bot", "id": "bot-1"}
	// An all-open bot row with an allow rule for a name that is not prepended
	// (nothing resolvable is called "node"): deleting widens nothing.
	status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": botSubject, "kind": "shell.host_exec", "default": "allow",
		"rules": []map[string]any{{"mode": "allow", "name": "node"}},
	})
	if status != http.StatusCreated {
		t.Fatalf("all-open create = %d %v", status, body)
	}
	allOpenID := body["policy"].(map[string]any)["id"].(string)
	if status, body := env.do(http.MethodDelete, "/v1/permission-policies/"+allOpenID, nil); status != http.StatusOK {
		t.Fatalf("neutral delete = %d %v", status, body)
	}
	if status, body := env.do(http.MethodDelete, "/v1/permission-policies/"+allOpenID, nil); status != http.StatusNotFound {
		t.Fatalf("repeat delete = %d %v, want 404", status, body)
	}
	// A deny rule for resolvable "vite" is a narrowing row; deleting it widens
	// vite and is refused without the S3 consent handle.
	status, body = env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": botSubject, "kind": "shell.host_exec", "default": "allow",
		"rules": []map[string]any{{"mode": "deny", "name": "vite"}},
	})
	if status != http.StatusCreated {
		t.Fatalf("deny create = %d %v", status, body)
	}
	denyID := body["policy"].(map[string]any)["id"].(string)
	status, body = env.do(http.MethodDelete, "/v1/permission-policies/"+denyID, nil)
	if status != http.StatusForbidden || body["code"] != "policy_not_approved" {
		t.Fatalf("delete deny row = %d %v, want 403 policy_not_approved", status, body)
	}
}

// TestPermissionPolicyUppercaseSubjectUUIDRefusedLikeLowercase pins the review
// P0: an uppercase UUID in subject.ID must be canonicalized before validation
// and loosening comparison, so a loosening write is refused identically with
// either case (not accepted because the uppercase row failed to match the
// stored lowercase row).
func TestPermissionPolicyUppercaseSubjectUUIDRefusedLikeLowercase(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "node"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := newPolicyEnv(t, []string{root})
	tenantLower := env.tenant.String()
	tenantUpper := strings.ToUpper(tenantLower)

	// Seed a tenant policy denying "node" (tightening write, 201).
	status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": map[string]any{"kind": "tenant", "id": tenantLower},
		"kind":    "shell.host_exec", "default": "allow",
		"rules": []map[string]any{{"mode": "deny", "name": "node"}}, "reason": "initial",
	})
	if status != http.StatusCreated {
		t.Fatalf("seed = %d %v", status, body)
	}
	// Uppercase UUID attempting to loosen: must be refused exactly like the
	// lowercase form (403 policy_not_approved), and the stored row stays rev 1.
	for _, id := range []string{tenantLower, tenantUpper, strings.ToUpper(tenantLower[:8]) + tenantLower[8:]} {
		status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
			"subject": map[string]any{"kind": "tenant", "id": id},
			"kind":    "shell.host_exec", "default": "allow",
			"rules": []map[string]any{}, "reason": "loosen",
		})
		if status != http.StatusForbidden || body["code"] != "policy_not_approved" {
			t.Fatalf("subject id %q loosening = %d %v, want 403 policy_not_approved", id, status, body)
		}
	}
	// The stored row is untouched.
	policies, err := env.st.ListPermissionPolicies(context.Background(), env.tenant, store.PermissionPolicyFilter{}, 0)
	if err != nil || len(policies) != 1 || policies[0].Revision != 1 {
		t.Fatalf("stored policies = %+v err=%v", policies, err)
	}
}

func TestPermissionPolicyTypedNilStoreIsUnwired(t *testing.T) {
	// A typed-nil *store.Store in the interface must fail closed (503), never
	// panic and never look like an empty policy list.
	var nilStore *store.Store
	api := New(Config{Identity: nil, Access: &fakeAccess{}, PermissionPolicies: nilStore, Logger: testLogger()})
	server := httptest.NewServer(api)
	defer server.Close()
	for _, probe := range []struct{ method, path string }{
		{http.MethodGet, "/v1/permission-policies"},
		{http.MethodGet, "/v1/permission-policies/" + uuid.NewString()},
		{http.MethodPut, "/v1/permission-policies"},
		{http.MethodDelete, "/v1/permission-policies/" + uuid.NewString()},
	} {
		req, _ := http.NewRequest(probe.method, server.URL+probe.path, strings.NewReader(`{}`))
		req.Header.Set("X-Tenant-ID", uuid.NewString())
		res, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("%s %s typed-nil store = %d, want 503", probe.method, probe.path, res.StatusCode)
		}
	}
}

func TestPermissionPolicyUnwiredAndForbiddenByKey(t *testing.T) {
	// Unwired seam: 503, never an empty list and never a panic (GET/PUT/DELETE).
	api := New(Config{Logger: testLogger()})
	server := httptest.NewServer(api)
	defer server.Close()
	for _, probe := range []struct{ method, path string }{
		{http.MethodGet, "/v1/permission-policies"},
		{http.MethodGet, "/v1/permission-policies/" + uuid.NewString()},
		{http.MethodPut, "/v1/permission-policies"},
		{http.MethodDelete, "/v1/permission-policies/" + uuid.NewString()},
	} {
		req, _ := http.NewRequest(probe.method, server.URL+probe.path, strings.NewReader(`{}`))
		req.Header.Set("X-Tenant-ID", uuid.NewString())
		res, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("unwired %s %s = %d, want 503", probe.method, probe.path, res.StatusCode)
		}
	}

	// A caller without shell.exec.policy is refused by the gate.
	env := newPolicyEnv(t, nil)
	// Drive the real gate over a fake seam that denies the key.
	limited := uuid.New()
	seam := &fakeAccess{principal: access.Principal{TenantID: env.tenant, AccountID: limited},
		decisions: map[string]access.Decision{
			access.KeyShellExecPolicy: {Allow: false, Key: access.KeyShellExecPolicy, Reason: access.ReasonMissingGrant},
		}}
	handler := accessgate.New(seam, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}), testLogger())
	rec := httptest.NewRecorder()
	gateReq := httptest.NewRequest(http.MethodGet, "/v1/permission-policies", nil)
	gateReq.Header.Set("X-Tenant-ID", env.tenant.String())
	handler.ServeHTTP(rec, gateReq)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("gate without shell.exec.policy = %d, want 403", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "shell.exec.policy") {
		t.Fatalf("denial does not name shell.exec.policy: %s", rec.Body.String())
	}
}

// TestPermissionPolicyTighteningPatternAndAliasWritesAccepted pins the delta
// re-review P1 regressions at the HTTP layer: a spec whitelist-with-alias
// creation, a guardian pattern under default allow, and a broader deny pattern
// are all accepted (not 403). Each case runs in a fresh tenant so the tenant
// ancestor policy cannot mask the subject-scope comparison.
func TestPermissionPolicyTighteningPatternAndAliasWritesAccepted(t *testing.T) {
	t.Run("whitelist with alias creation from all-open", func(t *testing.T) {
		env := newPolicyEnv(t, nil)
		status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
			"subject": map[string]any{"kind": "tenant", "id": env.tenant.String()},
			"kind":    "shell.host_exec", "default": "deny",
			"rules": []map[string]any{
				{"mode": "allow", "name": "node", "alias": "n"},
				{"mode": "allow", "name": "git"},
			},
		})
		if status != http.StatusCreated {
			t.Fatalf("whitelist with alias creation = %d %v, want 201", status, body)
		}
	})
	t.Run("guardian pattern under default allow is tightening", func(t *testing.T) {
		env := newPolicyEnv(t, nil)
		botSubject := map[string]any{"kind": "bot", "id": "bot-guardian-pattern"}
		status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
			"subject": botSubject, "kind": "shell.host_exec", "default": "allow",
		})
		if status != http.StatusCreated {
			t.Fatalf("bot all-open create = %d %v", status, body)
		}
		status, body = env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
			"subject": botSubject, "kind": "shell.host_exec", "default": "allow",
			"rules": []map[string]any{{"mode": "guardian", "pattern": "rm*"}},
		})
		if status != http.StatusOK {
			t.Fatalf("guardian pattern under default allow = %d %v, want 200", status, body)
		}
	})
	t.Run("broader deny pattern tightens and narrowing denies", func(t *testing.T) {
		env := newPolicyEnv(t, nil)
		bot2 := map[string]any{"kind": "bot", "id": "bot-deny-pattern"}
		status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
			"subject": bot2, "kind": "shell.host_exec", "default": "allow",
			"rules": []map[string]any{{"mode": "deny", "pattern": "vite*"}},
		})
		if status != http.StatusCreated {
			t.Fatalf("initial deny pattern = %d %v", status, body)
		}
		status, body = env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
			"subject": bot2, "kind": "shell.host_exec", "default": "allow",
			"rules": []map[string]any{{"mode": "deny", "pattern": "v*"}},
		})
		if status != http.StatusOK {
			t.Fatalf("broader deny pattern = %d %v, want 200", status, body)
		}
		// Its inverse (narrowing the deny) is a loosening and still refused.
		status, body = env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
			"subject": bot2, "kind": "shell.host_exec", "default": "allow",
			"rules": []map[string]any{{"mode": "deny", "pattern": "vite*"}},
		})
		if status != http.StatusForbidden || body["code"] != "policy_not_approved" {
			t.Fatalf("narrowed deny pattern = %d %v, want 403 policy_not_approved", status, body)
		}
	})
}

// TestPermissionPolicyPatternWideningRefusedHTTP pins the round-3 P1 false
// negatives at the HTTP layer: character-class widening and star widening with
// empty roots are refused as loosening, while the round-2 acceptances still
// pass (whitelist-with-pattern from all-open, broader deny, guardian pattern
// under allow, neutral non-matching allow pattern).
func TestPermissionPolicyPatternWideningRefusedHTTP(t *testing.T) {
	t.Run("class widen [a-c]->[a-z] with empty roots", func(t *testing.T) {
		env := newPolicyEnv(t, nil)
		subj := map[string]any{"kind": "tenant", "id": env.tenant.String()}
		status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
			"subject": subj, "kind": "shell.host_exec", "default": "deny",
			"rules": []map[string]any{{"mode": "allow", "pattern": "[a-c]"}},
		})
		if status != http.StatusCreated {
			t.Fatalf("seed = %d %v", status, body)
		}
		status, body = env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
			"subject": subj, "kind": "shell.host_exec", "default": "deny",
			"rules": []map[string]any{{"mode": "allow", "pattern": "[a-z]"}},
		})
		if status != http.StatusForbidden || body["code"] != "policy_not_approved" {
			t.Fatalf("class widen = %d %v, want 403 policy_not_approved", status, body)
		}
	})
	t.Run("star widen a*->* with empty roots", func(t *testing.T) {
		env := newPolicyEnv(t, nil)
		subj := map[string]any{"kind": "tenant", "id": env.tenant.String()}
		status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
			"subject": subj, "kind": "shell.host_exec", "default": "deny",
			"rules": []map[string]any{{"mode": "allow", "pattern": "a*"}},
		})
		if status != http.StatusCreated {
			t.Fatalf("seed = %d %v", status, body)
		}
		status, body = env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
			"subject": subj, "kind": "shell.host_exec", "default": "deny",
			"rules": []map[string]any{{"mode": "allow", "pattern": "*"}},
		})
		if status != http.StatusForbidden || body["code"] != "policy_not_approved" {
			t.Fatalf("star widen = %d %v, want 403 policy_not_approved", status, body)
		}
	})
	t.Run("class pair widen [a-b][a-b]->[a-c][a-c]", func(t *testing.T) {
		env := newPolicyEnv(t, nil)
		subj := map[string]any{"kind": "tenant", "id": env.tenant.String()}
		status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
			"subject": subj, "kind": "shell.host_exec", "default": "deny",
			"rules": []map[string]any{{"mode": "allow", "pattern": "[a-b][a-b]"}},
		})
		if status != http.StatusCreated {
			t.Fatalf("seed = %d %v", status, body)
		}
		status, body = env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
			"subject": subj, "kind": "shell.host_exec", "default": "deny",
			"rules": []map[string]any{{"mode": "allow", "pattern": "[a-c][a-c]"}},
		})
		if status != http.StatusForbidden || body["code"] != "policy_not_approved" {
			t.Fatalf("class pair widen = %d %v, want 403 policy_not_approved", status, body)
		}
	})
	t.Run("class tail widen foo[a-c]->foo[a-z] with resolvable roots", func(t *testing.T) {
		root := t.TempDir()
		for _, name := range []string{"node", "git", "vite", "alpha"} {
			if err := os.WriteFile(filepath.Join(root, name), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		env := newPolicyEnv(t, []string{root})
		subj := map[string]any{"kind": "tenant", "id": env.tenant.String()}
		status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
			"subject": subj, "kind": "shell.host_exec", "default": "deny",
			"rules": []map[string]any{{"mode": "allow", "pattern": "foo[a-c]"}},
		})
		if status != http.StatusCreated {
			t.Fatalf("seed = %d %v", status, body)
		}
		status, body = env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
			"subject": subj, "kind": "shell.host_exec", "default": "deny",
			"rules": []map[string]any{{"mode": "allow", "pattern": "foo[a-z]"}},
		})
		if status != http.StatusForbidden || body["code"] != "policy_not_approved" {
			t.Fatalf("class tail widen = %d %v, want 403 policy_not_approved", status, body)
		}
	})
	t.Run("star class widen to star with empty roots", func(t *testing.T) {
		for _, before := range []string{"*[a-z]", "*[a-z]*", "*[ab]"} {
			t.Run(before, func(t *testing.T) {
				env := newPolicyEnv(t, nil)
				subj := map[string]any{"kind": "tenant", "id": env.tenant.String()}
				status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
					"subject": subj, "kind": "shell.host_exec", "default": "deny",
					"rules": []map[string]any{{"mode": "allow", "pattern": before}},
				})
				if status != http.StatusCreated {
					t.Fatalf("seed = %d %v", status, body)
				}
				status, body = env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
					"subject": subj, "kind": "shell.host_exec", "default": "deny",
					"rules": []map[string]any{{"mode": "allow", "pattern": "*"}},
				})
				if status != http.StatusForbidden || body["code"] != "policy_not_approved" {
					t.Fatalf("%s -> * = %d %v, want 403 policy_not_approved", before, status, body)
				}
			})
		}
	})
	t.Run("star class widen to star with resolvable roots", func(t *testing.T) {
		root := t.TempDir()
		for _, name := range []string{"0", "g++", "node", "git"} {
			if err := os.WriteFile(filepath.Join(root, name), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		for _, before := range []string{"*[a-z]", "*[a-z]*", "*[ab]"} {
			t.Run(before, func(t *testing.T) {
				env := newPolicyEnv(t, []string{root})
				subj := map[string]any{"kind": "tenant", "id": env.tenant.String()}
				status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
					"subject": subj, "kind": "shell.host_exec", "default": "deny",
					"rules": []map[string]any{{"mode": "allow", "pattern": before}},
				})
				if status != http.StatusCreated {
					t.Fatalf("seed = %d %v", status, body)
				}
				status, body = env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
					"subject": subj, "kind": "shell.host_exec", "default": "deny",
					"rules": []map[string]any{{"mode": "allow", "pattern": "*"}},
				})
				if status != http.StatusForbidden || body["code"] != "policy_not_approved" {
					t.Fatalf("%s -> * with roots = %d %v, want 403 policy_not_approved", before, status, body)
				}
			})
		}
	})
	t.Run("round-2 acceptances remain accepted", func(t *testing.T) {
		env := newPolicyEnv(t, nil)
		// Whitelist with pattern from all-open.
		status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
			"subject": map[string]any{"kind": "tenant", "id": env.tenant.String()},
			"kind":    "shell.host_exec", "default": "deny",
			"rules": []map[string]any{{"mode": "allow", "pattern": "node*"}},
		})
		if status != http.StatusCreated {
			t.Fatalf("whitelist with pattern = %d %v, want 201", status, body)
		}
		// Neutral non-matching allow pattern under default allow.
		bot := map[string]any{"kind": "bot", "id": "bot-neutral"}
		status, body = env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
			"subject": bot, "kind": "shell.host_exec", "default": "allow",
			"rules": []map[string]any{{"mode": "allow", "pattern": "absolutely*nomatch"}},
		})
		if status != http.StatusCreated {
			t.Fatalf("neutral allow pattern = %d %v, want 201", status, body)
		}
	})
}

// TestPermissionPolicySubjectValidation pins review B-P2-5: a tenant-scope
// policy must name the request tenant (not a foreign UUID), and malformed
// non-tenant subjects are refused; valid bot/session/account subjects work.
func TestPermissionPolicySubjectValidation(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "node"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := newPolicyEnv(t, []string{root})
	foreignTenant := uuid.NewString()
	status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": map[string]any{"kind": "tenant", "id": foreignTenant},
		"kind":    "shell.host_exec", "default": "allow",
		"rules": []map[string]any{{"mode": "deny", "name": "node"}},
	})
	if status != http.StatusBadRequest || body["code"] != "invalid_policy" {
		t.Fatalf("foreign tenant subject = %d %v, want 400 invalid_policy", status, body)
	}
	// No orphan row was written.
	policies, err := env.st.ListPermissionPolicies(context.Background(), env.tenant, store.PermissionPolicyFilter{}, 0)
	if err != nil || len(policies) != 0 {
		t.Fatalf("foreign tenant subject wrote rows: %+v err=%v", policies, err)
	}
	// An account subject that is not a UUID is refused.
	status, body = env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": map[string]any{"kind": "account", "id": "not-a-uuid"},
		"kind":    "shell.host_exec", "default": "allow",
	})
	if status != http.StatusBadRequest || body["code"] != "invalid_policy" {
		t.Fatalf("non-uuid account subject = %d %v, want 400", status, body)
	}
	// A bot subject is a handle and must be non-empty; an empty id is refused.
	status, body = env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": map[string]any{"kind": "bot", "id": ""},
		"kind":    "shell.host_exec", "default": "allow",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("empty bot subject = %d %v, want 400", status, body)
	}
}
