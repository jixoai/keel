package harnessapi

// Follow-up coverage for PR #668 (#621 S3) review findings (issue #688):
//
//   - the tenant-facing policy view projects `executable` to a basename, so the
//     write surface accepts that basename/relative selector and resolves it
//     inside the configured host executable roots: unique match accepted,
//     ambiguous match refused with a typed executable_ambiguous validation
//     error, no roots refused typed, absolute path still accepted, and the
//     GET -> PUT round-trip succeeds;
//   - a seeded legacy decision row whose stored prompt carries an absolute host
//     path is projected on the refusal body when re-addressed (PUT and DELETE);
//   - the tenant-facing 400 validation body and the audit projection of a
//     legacy row never carry an absolute host path (negative assertions pinning
//     the redaction guards).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/execpolicy"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/hostcmd"
	"github.com/jixoai/keel/internal/policyconsent"
	"github.com/jixoai/keel/internal/store"
)

func writePolicyTestExecutable(t *testing.T, root, name string) string {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func canonicalPolicyTestRoot(t *testing.T, root string) string {
	t.Helper()
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		return resolved
	}
	return root
}

// TestPermissionPolicyViewRoundTripAndBasenameSelector pins finding 1 at the
// HTTP layer: a stored absolute executable path is published as a basename,
// and that basename can be written back (unique match in the deployment roots)
// to produce the same stored canonical path.
func TestPermissionPolicyViewRoundTripAndBasenameSelector(t *testing.T) {
	if !hostcmd.Supported() {
		t.Skip("host commands are unsupported on this platform")
	}
	root := canonicalPolicyTestRoot(t, t.TempDir())
	nodePath := writePolicyTestExecutable(t, root, "node")
	env := newPolicyEnv(t, []string{root})
	subject := map[string]any{"kind": "tenant", "id": env.tenant.String()}

	// Seed a tightening whitelist that pins node to the absolute canonical path.
	status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": subject, "kind": "shell.host_exec", "default": "deny",
		"rules": []map[string]any{{"mode": "allow", "name": "node", "executable": nodePath}},
	})
	if status != http.StatusCreated {
		t.Fatalf("seed whitelist pin = %d %v, want 201", status, body)
	}
	policyID := body["policy"].(map[string]any)["id"].(string)

	// GET projects the executable to the basename and carries no absolute path.
	status, got := env.do(http.MethodGet, "/v1/permission-policies/"+policyID, nil)
	if status != http.StatusOK {
		t.Fatalf("get = %d %v", status, got)
	}
	rawGet, _ := json.Marshal(got)
	if strings.Contains(string(rawGet), root) || strings.Contains(string(rawGet), nodePath) {
		t.Fatalf("GET policy view leaked the absolute host path: %s", rawGet)
	}
	view := got["policy"].(map[string]any)
	rules, _ := view["rules"].([]any)
	if len(rules) != 1 || rules[0].(map[string]any)["executable"] != "node" {
		t.Fatalf("GET rules executable = %v, want basename node", view["rules"])
	}

	// The GET document's own rules, written back verbatim, succeed (no 400
	// "executable node is not absolute") and keep the canonical stored path.
	status, updated := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": view["subject"], "kind": view["kind"], "default": view["default"],
		"rules": view["rules"], "reason": "round-trip via GET document",
	})
	if status != http.StatusOK {
		t.Fatalf("GET -> PUT round-trip = %d %v, want 200", status, updated)
	}
	if rev := updated["policy"].(map[string]any)["revision"].(float64); rev != 2 {
		t.Fatalf("round-trip revision = %v, want 2", rev)
	}
	rawUpdated, _ := json.Marshal(updated)
	if strings.Contains(string(rawUpdated), root) || strings.Contains(string(rawUpdated), nodePath) {
		t.Fatalf("PUT policy view leaked the absolute host path: %s", rawUpdated)
	}
	record, found, err := env.st.GetPermissionPolicy(context.Background(), env.tenant,
		store.PermissionPolicyKindShellHostExec, "tenant", env.tenant.String())
	if err != nil || !found || len(record.Policy.Rules) != 1 || record.Policy.Rules[0].Executable != nodePath {
		t.Fatalf("stored canonical executable after basename round-trip = %+v found=%v err=%v", record, found, err)
	}
}

// TestPermissionPolicyBasenameSelectorResolution pins the deterministic selector
// rules: a unique basename resolves, an ambiguous basename across two roots is
// refused with the typed executable_ambiguous reason, a missing basename is
// refused, and absolute paths still work.
func TestPermissionPolicyBasenameSelectorResolution(t *testing.T) {
	if !hostcmd.Supported() {
		t.Skip("host commands are unsupported on this platform")
	}
	uniqueRoot := t.TempDir()
	writePolicyTestExecutable(t, uniqueRoot, "node")
	writePolicyTestExecutable(t, uniqueRoot, "git")

	// Unique basename across two roots: node exists only in uniqueRoot, git in
	// the second root as well? Both roots hold distinct files: node only in the
	// first, git in both (same name, different canonical path -> ambiguous).
	secondRoot := t.TempDir()
	writePolicyTestExecutable(t, secondRoot, "git")
	env := newPolicyEnv(t, []string{uniqueRoot, secondRoot})
	subject := map[string]any{"kind": "tenant", "id": env.tenant.String()}

	status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": subject, "kind": "shell.host_exec", "default": "deny",
		"rules": []map[string]any{{"mode": "allow", "name": "node", "executable": "node"}},
	})
	if status != http.StatusCreated {
		t.Fatalf("unique basename node = %d %v, want 201", status, body)
	}
	if got := body["policy"].(map[string]any)["rules"].([]any)[0].(map[string]any)["executable"]; got != "node" {
		t.Fatalf("unique basename view executable = %v, want node", got)
	}

	// Ambiguous basename: git exists in two roots with different canonical paths.
	status, body = env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": subject, "kind": "shell.host_exec", "default": "deny",
		"rules": []map[string]any{{"mode": "allow", "name": "git", "executable": "git"}},
	})
	if status != http.StatusBadRequest || body["code"] != "invalid_policy" || body["reason"] != "executable_ambiguous" {
		t.Fatalf("ambiguous basename = %d %v, want 400 invalid_policy reason executable_ambiguous", status, body)
	}
	rawAmbiguous, _ := json.Marshal(body)
	if strings.Contains(string(rawAmbiguous), uniqueRoot) || strings.Contains(string(rawAmbiguous), secondRoot) {
		t.Fatalf("ambiguous validation body leaked host paths: %s", rawAmbiguous)
	}

	// Missing basename is refused too (invalid_policy, no path).
	status, body = env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": subject, "kind": "shell.host_exec", "default": "deny",
		"rules": []map[string]any{{"mode": "allow", "name": "ghost", "executable": "ghost"}},
	})
	if status != http.StatusBadRequest || body["code"] != "invalid_policy" {
		t.Fatalf("missing basename = %d %v, want 400 invalid_policy", status, body)
	}

	// An absolute path disambiguates the same-name binary and is still accepted
	// (a fresh bot subject: a whitelist from all-open is a tightening).
	status, body = env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": map[string]any{"kind": "bot", "id": "bot-abs-pin"}, "kind": "shell.host_exec", "default": "deny",
		"rules": []map[string]any{{"mode": "allow", "name": "git", "executable": filepath.Join(secondRoot, "git")}},
	})
	if status != http.StatusCreated {
		t.Fatalf("absolute git path = %d %v, want 201", status, body)
	}
	if got := body["policy"].(map[string]any)["rules"].([]any)[0].(map[string]any)["executable"]; got != "git" {
		t.Fatalf("absolute pin view executable = %v, want basename git", got)
	}
}

// TestPermissionPolicyCheckerWithoutRootsIsTyped pins the no-roots refusal: a
// basename selector cannot be resolved when the deployment configured no host
// executable roots and answers the typed executable_no_roots validation reason.
func TestPermissionPolicyCheckerWithoutRootsIsTyped(t *testing.T) {
	if !hostcmd.Supported() {
		t.Skip("host commands are unsupported on this platform")
	}
	env := newPolicyEnv(t, nil)
	status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": map[string]any{"kind": "tenant", "id": env.tenant.String()},
		"kind":    "shell.host_exec", "default": "deny",
		"rules": []map[string]any{{"mode": "allow", "name": "node", "executable": "node"}},
	})
	if status != http.StatusBadRequest || body["code"] != "invalid_policy" || body["reason"] != "executable_no_roots" {
		t.Fatalf("no-roots basename = %d %v, want 400 invalid_policy reason executable_no_roots", status, body)
	}
}

// TestPermissionPolicyValidationErrorRedactsHostPath pins finding 3: a 400
// validation body for an executable path outside the roots never echoes the
// absolute deployment path (the basename is shown instead).
func TestPermissionPolicyValidationErrorRedactsHostPath(t *testing.T) {
	if !hostcmd.Supported() {
		t.Skip("host commands are unsupported on this platform")
	}
	root := t.TempDir()
	outsideRoot := canonicalPolicyTestRoot(t, t.TempDir())
	outsidePath := writePolicyTestExecutable(t, outsideRoot, "outside-node")
	env := newPolicyEnv(t, []string{root})
	status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": map[string]any{"kind": "tenant", "id": env.tenant.String()},
		"kind":    "shell.host_exec", "default": "deny",
		"rules": []map[string]any{{"mode": "allow", "name": "outside-node", "executable": outsidePath}},
	})
	if status != http.StatusBadRequest || body["code"] != "invalid_policy" {
		t.Fatalf("outside executable = %d %v, want 400 invalid_policy", status, body)
	}
	raw, _ := json.Marshal(body)
	if strings.Contains(string(raw), outsideRoot) || strings.Contains(string(raw), outsidePath) || strings.Contains(string(raw), root) {
		t.Fatalf("400 validation body leaked an absolute host path: %s", raw)
	}
	if message, _ := body["error"].(string); !strings.Contains(message, "outside-node") {
		t.Fatalf("400 validation body should name the basename: %v", body)
	}
}

// seedLegacyPolicyDecision inserts a legacy durable decision row (stored prompt
// containing an absolute host path) for the loosening change req derives, so a
// retry re-addresses that exact row.
func seedLegacyPolicyDecision(t *testing.T, env *policyEnv, req policyconsent.Request, rawPath string) (string, uuid.UUID) {
	t.Helper()
	derived, err := policyconsent.DeriveRequestID(req)
	if err != nil {
		t.Fatal(err)
	}
	session := policyconsent.Session(env.tenant)
	decisionID := harnessext.DecisionIDFor(env.tenant, session, derived)
	row := harnessext.DecisionRow{
		TenantID: env.tenant, SessionID: session, DecisionID: decisionID, RequestID: derived,
		Kind:      policyconsent.Kind,
		Prompt:    "Approve widening? legacy prompt with executable=" + rawPath,
		Options:   []harnessext.DecisionOption{{ID: policyconsent.AllowOption, Label: "Allow"}, {ID: policyconsent.DenyOption, Label: "Deny"}},
		Status:    harnessext.DecisionOpen,
		CreatedAt: time.Now().UTC(), Deadline: time.Now().UTC().Add(5 * time.Minute),
	}
	if err := env.decisionStore.Create(context.Background(), row); err != nil {
		t.Fatalf("seed legacy decision: %v", err)
	}
	return decisionID.String(), decisionID
}

// TestPermissionPolicyRefusalProjectsLegacyDecisionPrompt pins finding 2: a
// legacy pending row whose stored prompt carries an absolute host path is
// projected on the 403 refusal body when the same loosening request re-addresses
// it (PUT and DELETE paths).
func TestPermissionPolicyRefusalProjectsLegacyDecisionPrompt(t *testing.T) {
	if !hostcmd.Supported() {
		t.Skip("host commands are unsupported on this platform")
	}
	root := canonicalPolicyTestRoot(t, t.TempDir())
	nodePath := writePolicyTestExecutable(t, root, "node")
	// A second resolvable name so deleting the whitelist widens a denied name.
	writePolicyTestExecutable(t, root, "vite")
	env := newPolicyEnv(t, []string{root})
	subject := map[string]any{"kind": "tenant", "id": env.tenant.String()}

	// Seed a narrowing row (default deny + allow node pinned): deleting it is a
	// loosening (vite moves deny -> allow); changing default to allow is a
	// loosening too (node moves deny -> allow, vite stays denied).
	status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": subject, "kind": "shell.host_exec", "default": "deny",
		"rules": []map[string]any{{"mode": "allow", "name": "node", "executable": nodePath}},
	})
	if status != http.StatusCreated {
		t.Fatalf("seed = %d %v", status, body)
	}
	record, found, err := env.st.GetPermissionPolicy(context.Background(), env.tenant,
		store.PermissionPolicyKindShellHostExec, "tenant", env.tenant.String())
	if err != nil || !found {
		t.Fatalf("read seeded row: found=%v err=%v", found, err)
	}

	// PUT loosening re-addresses the seeded legacy decision row.
	putCandidate := access.PermissionPolicy{
		Default: execpolicy.ModeAllow,
		Rules:   []execpolicy.Rule{},
	}
	putReq := policyconsent.Request{
		TenantID: env.tenant, Action: policyconsent.ActionSet,
		CallerAccountID: env.account, Kind: store.PermissionPolicyKindShellHostExec,
		Subject:   access.PolicySubject{Kind: "tenant", ID: env.tenant.String()},
		Candidate: &putCandidate, PolicyID: record.ID, BeforeRevision: record.Revision,
		RequestID: "legacy-put-1",
	}
	putDecisionID, _ := seedLegacyPolicyDecision(t, env, putReq, nodePath)
	status, body = env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": subject, "kind": "shell.host_exec", "default": "allow",
		"rules": []map[string]any{}, "requestId": "legacy-put-1",
	})
	if status != http.StatusForbidden || body["code"] != "policy_not_approved" {
		t.Fatalf("legacy PUT refusal = %d %v, want 403 pending", status, body)
	}
	if body["decisionId"] != putDecisionID {
		t.Fatalf("legacy PUT decisionId = %v, want %s", body["decisionId"], putDecisionID)
	}
	rawPut, _ := json.Marshal(body)
	if strings.Contains(string(rawPut), root) || strings.Contains(string(rawPut), nodePath) {
		t.Fatalf("legacy PUT refusal leaked the absolute host path: %s", rawPut)
	}
	decision, _ := body["decision"].(map[string]any)
	if prompt, _ := decision["prompt"].(string); !strings.Contains(prompt, "executable=node") {
		t.Fatalf("legacy PUT refusal did not project the prompt to the basename: %q", prompt)
	}

	// DELETE loosening re-addresses the seeded legacy decision row.
	deleteReq := policyconsent.Request{
		TenantID: env.tenant, Action: policyconsent.ActionDelete,
		CallerAccountID: env.account, Kind: store.PermissionPolicyKindShellHostExec,
		Subject:   access.PolicySubject{Kind: "tenant", ID: env.tenant.String()},
		Candidate: nil, PolicyID: record.ID, BeforeRevision: record.Revision,
		RequestID: "legacy-delete-1",
	}
	deleteDecisionID, _ := seedLegacyPolicyDecision(t, env, deleteReq, nodePath)
	status, body = env.do(http.MethodDelete, "/v1/permission-policies/"+record.ID.String()+"?requestId=legacy-delete-1", nil)
	if status != http.StatusForbidden || body["code"] != "policy_not_approved" {
		t.Fatalf("legacy DELETE refusal = %d %v, want 403 pending", status, body)
	}
	if body["decisionId"] != deleteDecisionID {
		t.Fatalf("legacy DELETE decisionId = %v, want %s", body["decisionId"], deleteDecisionID)
	}
	rawDelete, _ := json.Marshal(body)
	if strings.Contains(string(rawDelete), root) || strings.Contains(string(rawDelete), nodePath) {
		t.Fatalf("legacy DELETE refusal leaked the absolute host path: %s", rawDelete)
	}
	decision, _ = body["decision"].(map[string]any)
	if prompt, _ := decision["prompt"].(string); !strings.Contains(prompt, "executable=node") {
		t.Fatalf("legacy DELETE refusal did not project the prompt to the basename: %q", prompt)
	}
}

// TestAuditPolicyRowProjectsLegacyHostPath pins finding 3: an audit row written
// by an older build whose detail embeds an absolute host path is projected to
// basenames through GET /v1/audit/events (and the single-event route).
func TestAuditPolicyRowProjectsLegacyHostPath(t *testing.T) {
	root := canonicalPolicyTestRoot(t, t.TempDir())
	nodePath := writePolicyTestExecutable(t, root, "node")
	env := newPolicyEnv(t, []string{root})
	// Write one legacy permission_policy.write audit row straight to the store
	// (bypassing the redacted write path) with absolute paths in every shape the
	// projection must cover: plain text, nested map and a list of strings.
	if _, err := env.st.RecordAuthEvent(context.Background(), store.AuthEvent{
		TenantID: env.tenant, Kind: store.AuthEventPermissionPolicyWrite, Result: store.AuthResultRefused,
		Detail: map[string]any{
			"reason":  "command git launch target changes from \"git\" to \"" + nodePath + "\"",
			"nested":  map[string]any{"path": nodePath, "message": "failed at " + root + "/git"},
			"list":    []any{nodePath, "plain"},
			"strings": []string{root},
		},
	}); err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodGet, env.server.URL+"/v1/audit/events?kind=permission_policy.write&limit=10", nil)
	req.Header.Set("X-Tenant-ID", env.tenant.String())
	res, err := env.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("audit read = %d %s", res.StatusCode, raw)
	}
	if strings.Contains(string(raw), root) || strings.Contains(string(raw), nodePath) {
		t.Fatalf("/v1/audit/events leaked the absolute host path from a legacy row: %s", raw)
	}
	if !strings.Contains(string(raw), "node") {
		t.Fatalf("/v1/audit/events should keep the basename projection: %s", raw)
	}

	// The single-event route runs the same projection.
	events, err := env.st.ListAuthEvents(context.Background(), env.tenant,
		store.AuthEventFilter{Kind: store.AuthEventPermissionPolicyWrite}, 1)
	if err != nil || len(events) == 0 {
		t.Fatalf("list audit events: %v %+v", err, events)
	}
	singleURL := env.server.URL + "/v1/audit/events/" + strconv.FormatInt(events[0].EventID, 10)
	singleReq, _ := http.NewRequest(http.MethodGet, singleURL, nil)
	singleReq.Header.Set("X-Tenant-ID", env.tenant.String())
	singleRes, err := env.server.Client().Do(singleReq)
	if err != nil {
		t.Fatal(err)
	}
	defer singleRes.Body.Close()
	singleRaw, _ := io.ReadAll(singleRes.Body)
	if singleRes.StatusCode != http.StatusOK {
		t.Fatalf("single audit read = %d %s", singleRes.StatusCode, singleRaw)
	}
	if strings.Contains(string(singleRaw), root) || strings.Contains(string(singleRaw), nodePath) {
		t.Fatalf("/v1/audit/events/{id} leaked the absolute host path from a legacy row: %s", singleRaw)
	}
}

// TestWritePermissionPolicyValidationErrorRedactsEveryBranch pins the 400
// validation writer directly: every branch (typed selector, execpolicy
// validation detail, invalid-grant error and generic error) projects absolute
// host paths to basenames before they reach the tenant-facing body.
func TestWritePermissionPolicyValidationErrorRedactsEveryBranch(t *testing.T) {
	const root = "/private/host/roots"
	const node = "/private/host/roots/bin/node"
	cases := []struct {
		name string
		err  error
	}{
		{"generic error", errors.New("resolve failed at " + node)},
		{"validation detail", &execpolicy.ValidationError{
			Code: execpolicy.ExecutableRefused, Index: 0,
			Detail: `hostcmd: invalid: executable "` + node + `" is outside every root`,
		}},
		{"invalid grant", fmt.Errorf("%w: tenant subject path %s", access.ErrInvalidGrant, node)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			writePermissionPolicyValidationError(recorder, tc.err)
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", recorder.Code)
			}
			raw := recorder.Body.String()
			if strings.Contains(raw, root) || strings.Contains(raw, node) {
				t.Fatalf("400 body leaked the absolute host path: %s", raw)
			}
			var body map[string]any
			if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode: %v body=%s", err, raw)
			}
			if body["code"] != "invalid_policy" {
				t.Fatalf("code = %v, want invalid_policy", body["code"])
			}
		})
	}
}

// TestPolicyApprovalLegacyRowProjectedOnReadRoute pins the GET route projection
// for the same legacy row: reading the approval never carries the absolute host
// path stored in an older build's prompt.
func TestPolicyApprovalLegacyRowProjectedOnReadRoute(t *testing.T) {
	root := canonicalPolicyTestRoot(t, t.TempDir())
	nodePath := writePolicyTestExecutable(t, root, "node")
	env := newPolicyEnv(t, []string{root})
	// Seed a legacy row in the derived policy approval namespace.
	session := policyconsent.Session(env.tenant)
	req := policyconsent.Request{
		TenantID: env.tenant, Action: policyconsent.ActionSet,
		CallerAccountID: env.account, Kind: store.PermissionPolicyKindShellHostExec,
		Subject: access.PolicySubject{Kind: "tenant", ID: env.tenant.String()},
		Candidate: &access.PermissionPolicy{Default: execpolicy.ModeAllow,
			Rules: []execpolicy.Rule{}},
		RequestID: "legacy-get-1",
	}
	validated, err := access.ValidatePermissionPolicy(access.PermissionPolicy{
		ID: uuid.New(), TenantID: env.tenant, Kind: store.PermissionPolicyKindShellHostExec,
		Subject: access.PolicySubject{Kind: "tenant", ID: env.tenant.String()},
		Default: execpolicy.ModeAllow, Rules: []execpolicy.Rule{},
	}, access.PolicyValidationOptions{})
	if err != nil {
		t.Fatalf("validate candidate: %v", err)
	}
	req.Candidate = &validated
	derived, err := policyconsent.DeriveRequestID(req)
	if err != nil {
		t.Fatal(err)
	}
	id := harnessext.DecisionIDFor(env.tenant, session, derived)
	if err := env.decisionStore.Create(context.Background(), harnessext.DecisionRow{
		TenantID: env.tenant, SessionID: session, DecisionID: id, RequestID: derived,
		Kind:      policyconsent.Kind,
		Prompt:    "Approve widening? legacy prompt with executable=" + nodePath,
		Options:   []harnessext.DecisionOption{{ID: policyconsent.AllowOption, Label: "Allow"}, {ID: policyconsent.DenyOption, Label: "Deny"}},
		Status:    harnessext.DecisionOpen,
		CreatedAt: time.Now().UTC(), Deadline: time.Now().UTC().Add(5 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	res, err := http.NewRequest(http.MethodGet, env.server.URL+"/v1/policy-approvals/"+id.String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	res.Header.Set("X-Tenant-ID", env.tenant.String())
	response, err := env.server.Client().Do(res)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("GET approval = %d %s", response.StatusCode, raw)
	}
	if strings.Contains(string(raw), root) || strings.Contains(string(raw), nodePath) {
		t.Fatalf("GET /v1/policy-approvals leaked the absolute host path: %s", raw)
	}
	if !strings.Contains(string(raw), "executable=node") {
		t.Fatalf("GET /v1/policy-approvals did not project the prompt: %s", raw)
	}
}

// TestPermissionPolicyNestedExecutableRoundTrip pins the root-relative display
// selector design for a nested binary: the view publishes "sub/tool" (never an
// absolute path or root name), and that selector resolves back to the stored
// canonical path on write.
func TestPermissionPolicyNestedExecutableRoundTrip(t *testing.T) {
	if !hostcmd.Supported() {
		t.Skip("host commands are unsupported on this platform")
	}
	root := canonicalPolicyTestRoot(t, t.TempDir())
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	toolPath := writePolicyTestExecutable(t, sub, "tool")
	env := newPolicyEnv(t, []string{root})
	// Seed the row directly (a stored canonical path, as an older build wrote):
	// the HTTP PUT would treat the non-PATH-resolvable nested target as a
	// loosening needing consent, which is not what this round-trip test pins.
	account := envAccountID(env)
	seeded, _, err := env.st.UpsertPermissionPolicy(context.Background(), store.PermissionPolicyRecord{
		TenantID: env.tenant, SubjectKind: "tenant", SubjectID: env.tenant.String(),
		Kind: store.PermissionPolicyKindShellHostExec,
		Policy: execpolicy.Policy{Default: execpolicy.ModeDeny, Rules: []execpolicy.Rule{
			{Mode: execpolicy.ModeAllow, Name: "tool", Executable: toolPath},
		}},
		CreatedBy: account, UpdatedBy: account,
	})
	if err != nil {
		t.Fatalf("seed nested row: %v", err)
	}
	policyID := seeded.ID.String()
	_, got := env.do(http.MethodGet, "/v1/permission-policies/"+policyID, nil)
	rawGet, _ := json.Marshal(got)
	if strings.Contains(string(rawGet), root) {
		t.Fatalf("nested GET view leaked the absolute root path: %s", rawGet)
	}
	view := got["policy"].(map[string]any)
	rules, _ := view["rules"].([]any)
	if len(rules) != 1 || rules[0].(map[string]any)["executable"] != "sub/tool" {
		t.Fatalf("nested GET rules executable = %v, want sub/tool", view["rules"])
	}
	// Writing the projected "sub/tool" selector back succeeds and stores the
	// canonical absolute path again.
	status, updated := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": view["subject"], "kind": view["kind"], "default": view["default"],
		"rules": view["rules"], "reason": "nested round-trip",
	})
	if status != http.StatusOK {
		t.Fatalf("nested GET -> PUT round-trip = %d %v, want 200", status, updated)
	}
	record, found, err := env.st.GetPermissionPolicy(context.Background(), env.tenant,
		store.PermissionPolicyKindShellHostExec, "tenant", env.tenant.String())
	if err != nil || !found || len(record.Policy.Rules) != 1 || record.Policy.Rules[0].Executable != toolPath {
		t.Fatalf("stored canonical nested executable = %+v found=%v err=%v", record, found, err)
	}
}

// TestPermissionPolicyCrossRootAmbiguousViewRoundTrip pins the documented
// round-trip limit: when the same relative selector exists in two configured
// roots, the view still publishes only the root-relative name (no root name),
// and writing it back is refused typed executable_ambiguous; an absolute path
// is required.
func TestPermissionPolicyCrossRootAmbiguousViewRoundTrip(t *testing.T) {
	if !hostcmd.Supported() {
		t.Skip("host commands are unsupported on this platform")
	}
	first := canonicalPolicyTestRoot(t, t.TempDir())
	second := canonicalPolicyTestRoot(t, t.TempDir())
	firstNode := writePolicyTestExecutable(t, first, "node")
	writePolicyTestExecutable(t, second, "node")
	env := newPolicyEnv(t, []string{first, second})
	subject := map[string]any{"kind": "tenant", "id": env.tenant.String()}
	status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": subject, "kind": "shell.host_exec", "default": "deny",
		"rules": []map[string]any{{"mode": "allow", "name": "node", "executable": firstNode}},
	})
	if status != http.StatusCreated {
		t.Fatalf("seed cross-root pin = %d %v, want 201", status, body)
	}
	policyID := body["policy"].(map[string]any)["id"].(string)
	_, got := env.do(http.MethodGet, "/v1/permission-policies/"+policyID, nil)
	rawGet, _ := json.Marshal(got)
	if strings.Contains(string(rawGet), first) || strings.Contains(string(rawGet), second) {
		t.Fatalf("cross-root GET view leaked a root path: %s", rawGet)
	}
	view := got["policy"].(map[string]any)
	rules, _ := view["rules"].([]any)
	if len(rules) != 1 || rules[0].(map[string]any)["executable"] != "node" {
		t.Fatalf("cross-root GET rules executable = %v, want node", view["rules"])
	}
	status, refused := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": view["subject"], "kind": view["kind"], "default": view["default"],
		"rules": view["rules"], "reason": "cross-root round-trip",
	})
	if status != http.StatusBadRequest || refused["code"] != "invalid_policy" || refused["reason"] != "executable_ambiguous" {
		t.Fatalf("cross-root ambiguous write-back = %d %v, want 400 invalid_policy reason executable_ambiguous", status, refused)
	}
	rawRefused, _ := json.Marshal(refused)
	if strings.Contains(string(rawRefused), first) || strings.Contains(string(rawRefused), second) {
		t.Fatalf("cross-root refusal leaked a root path: %s", rawRefused)
	}
	// The absolute path disambiguates and is accepted.
	status, body = env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": subject, "kind": "shell.host_exec", "default": "deny",
		"rules":  []map[string]any{{"mode": "allow", "name": "node", "executable": firstNode}},
		"reason": "absolute disambiguation",
	})
	if status != http.StatusOK {
		t.Fatalf("absolute disambiguation write = %d %v, want 200", status, body)
	}
}

// TestPermissionPolicyCheckerWithoutRootsAbsoluteIsTyped pins the no-roots
// wording for an absolute selector too: no configured roots refuses ANY
// executable selector with the typed executable_no_roots reason.
func TestPermissionPolicyCheckerWithoutRootsAbsoluteIsTyped(t *testing.T) {
	if !hostcmd.Supported() {
		t.Skip("host commands are unsupported on this platform")
	}
	env := newPolicyEnv(t, nil)
	status, body := env.do(http.MethodPut, "/v1/permission-policies", map[string]any{
		"subject": map[string]any{"kind": "tenant", "id": env.tenant.String()},
		"kind":    "shell.host_exec", "default": "deny",
		"rules": []map[string]any{{"mode": "allow", "name": "node", "executable": "/usr/bin/node"}},
	})
	if status != http.StatusBadRequest || body["code"] != "invalid_policy" || body["reason"] != "executable_no_roots" {
		t.Fatalf("no-roots absolute = %d %v, want 400 invalid_policy reason executable_no_roots", status, body)
	}
}

// TestDecisionViewProjectsLegacyQuestionPrompt pins DecisionView on a legacy
// decision row whose questions[] entry carries an absolute host path in its
// prompt: the projected decision (GET route and refusal bodies) carries only
// the basename projection in every question prompt.
func TestDecisionViewProjectsLegacyQuestionPrompt(t *testing.T) {
	const root = "/private/host/roots"
	const nodePath = root + "/bin/node"
	decision := harnessext.Decision{
		DecisionID: uuid.NewString(),
		Prompt:     "Approve widening? legacy prompt with executable=" + nodePath,
		Questions: []harnessext.DecisionQuestion{{
			QuestionID: "q1",
			Prompt:     "Allow node at " + nodePath + "?",
			Options:    []harnessext.DecisionOption{{ID: "allow"}, {ID: "deny"}},
		}},
		Status: harnessext.DecisionOpen,
	}
	view := policyconsent.DecisionView(decision)
	if strings.Contains(view.Prompt, root) || !strings.Contains(view.Prompt, "executable=node") {
		t.Fatalf("decision prompt projection = %q", view.Prompt)
	}
	if len(view.Questions) != 1 {
		t.Fatalf("projected questions = %+v", view.Questions)
	}
	if strings.Contains(view.Questions[0].Prompt, root) || strings.Contains(view.Questions[0].Prompt, nodePath) {
		t.Fatalf("projected question prompt leaked the absolute host path: %q", view.Questions[0].Prompt)
	}
	if !strings.Contains(view.Questions[0].Prompt, "Allow node at node?") {
		t.Fatalf("projected question prompt missing the basename projection: %q", view.Questions[0].Prompt)
	}
	// The original decision is not mutated (the projection copies the slice).
	if !strings.Contains(decision.Questions[0].Prompt, nodePath) {
		t.Fatalf("DecisionView mutated the input decision: %q", decision.Questions[0].Prompt)
	}
}

// TestPolicyApprovalRouteProjectsLegacyQuestionPrompt pins the HTTP route for a
// legacy row whose questions[].prompt carries an absolute host path: the GET
// decision document projects every question prompt too.
func TestPolicyApprovalRouteProjectsLegacyQuestionPrompt(t *testing.T) {
	root := canonicalPolicyTestRoot(t, t.TempDir())
	nodePath := writePolicyTestExecutable(t, root, "node")
	env := newPolicyEnv(t, []string{root})
	session := policyconsent.Session(env.tenant)
	decisionID := harnessext.DecisionIDFor(env.tenant, session, "legacy-questions-1")
	if err := env.decisionStore.Create(context.Background(), harnessext.DecisionRow{
		TenantID: env.tenant, SessionID: session, DecisionID: decisionID, RequestID: "legacy-questions-1",
		Kind:   policyconsent.Kind,
		Prompt: "Approve widening? legacy prompt with executable=" + nodePath,
		Questions: []harnessext.DecisionQuestion{{
			QuestionID: "q1", Prompt: "Allow node at " + nodePath + "?",
			Options: []harnessext.DecisionOption{{ID: policyconsent.AllowOption, Label: "Allow"}, {ID: policyconsent.DenyOption, Label: "Deny"}},
		}},
		Status:    harnessext.DecisionOpen,
		CreatedAt: time.Now().UTC(), Deadline: time.Now().UTC().Add(5 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodGet, env.server.URL+"/v1/policy-approvals/"+decisionID.String(), nil)
	req.Header.Set("X-Tenant-ID", env.tenant.String())
	res, err := env.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET approval = %d %s", res.StatusCode, raw)
	}
	if strings.Contains(string(raw), root) || strings.Contains(string(raw), nodePath) {
		t.Fatalf("GET /v1/policy-approvals leaked the absolute host path from questions: %s", raw)
	}
	if !strings.Contains(string(raw), "Allow node at node?") {
		t.Fatalf("GET /v1/policy-approvals did not project the question prompt: %s", raw)
	}
}
