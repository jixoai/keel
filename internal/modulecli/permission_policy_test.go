package modulecli

// Permission policy CLI tests (change keel-bash-host-exec, #621; S3 task 3.2):
// the closed subcommand grammar, golden JSON/human output, the pending-consent
// exit 3 contract, the --consent + --request-id replay and the forbidden key's
// preserved accessgate vocabulary.

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type fakePermissionPolicyWriter struct {
	rows       []PermissionPolicyRow
	row        PermissionPolicyRow
	created    bool
	listReq    []PermissionPolicyListRequest
	showIDs    []string
	setReqs    []PermissionPolicyWriteRequest
	deleteReqs []PermissionPolicyWriteRequest
	answers    []string
	listErr    error
	showErr    error
	setErr     error
	deleteErr  error
	answerErr  error
}

func (f *fakePermissionPolicyWriter) ListPermissionPolicies(_ context.Context, request PermissionPolicyListRequest) ([]PermissionPolicyRow, error) {
	f.listReq = append(f.listReq, request)
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.rows, nil
}

func (f *fakePermissionPolicyWriter) ShowPermissionPolicy(_ context.Context, id string) (PermissionPolicyRow, error) {
	f.showIDs = append(f.showIDs, id)
	if f.showErr != nil {
		return PermissionPolicyRow{}, f.showErr
	}
	return f.row, nil
}

func (f *fakePermissionPolicyWriter) SetPermissionPolicy(_ context.Context, request PermissionPolicyWriteRequest) (PermissionPolicyRow, bool, error) {
	f.setReqs = append(f.setReqs, request)
	if f.setErr != nil {
		return PermissionPolicyRow{}, false, f.setErr
	}
	return f.row, f.created, nil
}

func (f *fakePermissionPolicyWriter) DeletePermissionPolicy(_ context.Context, request PermissionPolicyWriteRequest) error {
	f.deleteReqs = append(f.deleteReqs, request)
	return f.deleteErr
}

func (f *fakePermissionPolicyWriter) AnswerPermissionPolicyApproval(_ context.Context, decisionID, option, reason string) error {
	f.answers = append(f.answers, decisionID+":"+option+":"+reason)
	return f.answerErr
}

func policyEnvWith(writer *fakePermissionPolicyWriter) Env {
	return Env{
		DefaultServer: "127.0.0.1:13750",
		NewPermissionPolicy: func(string) (PermissionPolicyWriter, error) {
			return writer, nil
		},
	}
}

func policyDispatch(t *testing.T, writer *fakePermissionPolicyWriter, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	registry := New(ReadOnlyCommands()...)
	code := registry.Dispatch(context.Background(), "permission", args, policyEnvWith(writer), IO{Stdout: &stdout, Stderr: &stderr})
	return code, stdout.String(), stderr.String()
}

func TestPermissionPolicyListFlagsAndGolden(t *testing.T) {
	writer := &fakePermissionPolicyWriter{rows: []PermissionPolicyRow{
		{
			ID: "0b6f6f3e-0b1f-4c2f-9d43-6a1b1e9a0001", Kind: "shell.host_exec",
			Subject:  PermissionPolicySubject{Kind: "tenant", ID: "0b6f6f3e-0b1f-4c2f-9d43-6a1b1e9a0000"},
			Default:  "allow",
			Rules:    []PermissionPolicyRule{{Mode: "deny", Name: "vite"}, {Mode: "deny", Pattern: "vite*"}},
			Revision: 1, CreatedAt: "2026-12-15T09:00:00Z", UpdatedAt: "2026-12-15T09:00:00Z",
		},
		{
			ID: "0b6f6f3e-0b1f-4c2f-9d43-6a1b1e9a0002", Kind: "shell.host_exec",
			Subject:  PermissionPolicySubject{Kind: "bot", ID: "bot-1"},
			Default:  "deny",
			Rules:    []PermissionPolicyRule{{Mode: "allow", Name: "node", Alias: "n"}},
			Revision: 3, CreatedAt: "2026-12-15T09:01:00Z", UpdatedAt: "2026-12-15T09:02:00Z",
		},
	}}
	code, stdout, stderr := policyDispatch(t, writer, "policy", "list", "--json")
	requireExit(t, code, ExitOK, stderr)
	compareGolden(t, "permission_policy_list.json", stdout)
	code, stdout, stderr = policyDispatch(t, writer, "policy", "list")
	requireExit(t, code, ExitOK, stderr)
	compareGolden(t, "permission_policy_list.txt", stdout)
	code, stdout, stderr = policyDispatch(t, writer, "policy", "list", "--ids")
	requireExit(t, code, ExitOK, stderr)
	if stdout != "0b6f6f3e-0b1f-4c2f-9d43-6a1b1e9a0001\n0b6f6f3e-0b1f-4c2f-9d43-6a1b1e9a0002\n" {
		t.Fatalf("--ids = %q", stdout)
	}
	// Filters reach the transport unchanged (server-side).
	code, _, stderr = policyDispatch(t, writer, "policy", "list", "--subject-kind", "bot", "--subject-id", "bot-1")
	requireExit(t, code, ExitOK, stderr)
	if got := writer.listReq[len(writer.listReq)-1]; got.Kind != "shell.host_exec" || got.SubjectKind != "bot" || got.SubjectID != "bot-1" {
		t.Fatalf("list request = %+v", got)
	}
	// Empty list is an empty document, not null.
	code, stdout, stderr = policyDispatch(t, &fakePermissionPolicyWriter{}, "policy", "list", "--json")
	requireExit(t, code, ExitOK, stderr)
	if stdout != "{\n  \"policies\": []\n}\n" {
		t.Fatalf("empty list json = %q", stdout)
	}
	code, stdout, _ = policyDispatch(t, &fakePermissionPolicyWriter{}, "policy", "list")
	if code != ExitOK || stdout != "no permission policies\n" {
		t.Fatalf("empty human list = %d %q", code, stdout)
	}
}

func TestPermissionPolicyShowAndDelete(t *testing.T) {
	writer := &fakePermissionPolicyWriter{row: PermissionPolicyRow{
		ID: "p-1", Kind: "shell.host_exec", Subject: PermissionPolicySubject{Kind: "bot", ID: "bot-1"},
		Default: "deny", Rules: []PermissionPolicyRule{{Mode: "allow", Name: "node", Alias: "n"}}, Revision: 2,
	}}
	code, stdout, stderr := policyDispatch(t, writer, "policy", "show", "p-1", "--json")
	requireExit(t, code, ExitOK, stderr)
	var shown struct {
		Policy PermissionPolicyRow `json:"policy"`
	}
	if err := json.Unmarshal([]byte(stdout), &shown); err != nil || shown.Policy.ID != "p-1" || shown.Policy.Revision != 2 {
		t.Fatalf("show json = %q err=%v", stdout, err)
	}
	code, stdout, stderr = policyDispatch(t, writer, "policy", "show", "p-1")
	requireExit(t, code, ExitOK, stderr)
	for _, want := range []string{"id:       p-1", "subject:  bot bot-1", "default:  deny", "revision: 2", "name=node", "alias=n"} {
		if !bytes.Contains([]byte(stdout), []byte(want)) {
			t.Fatalf("human show missing %q:\n%s", want, stdout)
		}
	}
	code, _, stderr = policyDispatch(t, writer, "policy", "delete", "p-1", "--reason", "cleanup", "--request-id", "req-1", "--consent", "dec-1", "--json")
	requireExit(t, code, ExitOK, stderr)
	req := writer.deleteReqs[0]
	if req.PolicyID != "p-1" || req.Reason != "cleanup" || req.RequestID != "req-1" || req.Consent != "dec-1" {
		t.Fatalf("delete request = %+v", req)
	}
}

func TestPermissionPolicySetLooseningExit3AndConsentReplay(t *testing.T) {
	writer := &fakePermissionPolicyWriter{
		row: PermissionPolicyRow{ID: "p-1", Kind: "shell.host_exec", Subject: PermissionPolicySubject{Kind: "tenant", ID: "t-1"}, Default: "allow", Revision: 2},
	}
	// A pending consent error maps to exit 3 in JSON and human modes.
	writer.setErr = &PermissionPolicyApproval{
		DecisionID: "d-1", ConsentRequired: true, Reasons: []string{"policy default moves from deny to allow"},
		Code: "policy_not_approved", Message: "the policy write loosens the effective executable view and requires operator approval",
	}
	code, stdout, stderr := policyDispatch(t, writer, "policy", "set",
		"--subject-kind", "tenant", "--subject-id", "t-1", "--default", "allow",
		"--reason", "open", "--request-id", "req-1", "--json")
	requireExit(t, code, ExitPending, stderr)
	if stdout != "" {
		t.Fatalf("pending failure wrote stdout: %q", stdout)
	}
	var envelope struct {
		Error Error `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &envelope); err != nil {
		t.Fatalf("pending stderr = %q: %v", stderr, err)
	}
	if envelope.Error.Code != "policy_not_approved" || envelope.Error.Hint == "" {
		t.Fatalf("pending error document = %+v", envelope.Error)
	}
	// The request carried every flag to the writer.
	req := writer.setReqs[0]
	if req.Subject == nil || req.Subject.Kind != "tenant" || req.Subject.ID != "t-1" || req.Default != "allow" ||
		req.Reason != "open" || req.RequestID != "req-1" || req.Consent != "" || len(req.Rules) != 0 {
		t.Fatalf("set request = %+v", req)
	}
	// Human mode also exits 3.
	code, _, stderr = policyDispatch(t, writer, "policy", "set",
		"--subject-kind", "tenant", "--subject-id", "t-1", "--default", "allow", "--request-id", "req-1")
	requireExit(t, code, ExitPending, stderr)
	// The approved replay with --consent + the same --request-id succeeds once.
	writer.setErr = nil
	code, stdout, stderr = policyDispatch(t, writer, "policy", "set",
		"--subject-kind", "tenant", "--subject-id", "t-1", "--default", "allow",
		"--rule", "deny,name=vite", "--rule", `{"mode":"deny","pattern":"vite*"}`,
		"--request-id", "req-1", "--consent", "d-1", "--json")
	requireExit(t, code, ExitOK, stderr)
	req = writer.setReqs[len(writer.setReqs)-1]
	if req.Consent != "d-1" || req.RequestID != "req-1" || len(req.Rules) != 2 ||
		req.Rules[0].Mode != "deny" || req.Rules[0].Name != "vite" ||
		req.Rules[1].Pattern != "vite*" {
		t.Fatalf("approved replay request = %+v", req)
	}
	var answer struct {
		Policy  PermissionPolicyRow `json:"policy"`
		Created bool                `json:"created"`
	}
	if err := json.Unmarshal([]byte(stdout), &answer); err != nil || answer.Policy.ID != "p-1" || answer.Created {
		t.Fatalf("set json = %q err=%v", stdout, err)
	}
	// Delete pending consent is also exit 3.
	writer.deleteErr = &PermissionPolicyApproval{DecisionID: "d-2", ConsentRequired: true, Code: "policy_not_approved"}
	code, stdout, stderr = policyDispatch(t, writer, "policy", "delete", "p-1", "--json")
	requireExit(t, code, ExitPending, stderr)
	if stdout != "" {
		t.Fatalf("pending delete wrote stdout: %q", stdout)
	}
}

func TestPermissionPolicyForbiddenAndUsage(t *testing.T) {
	// Forbidden without the key: the modulecli preserves the accessgate code and
	// requiredKey from the transport error.
	writer := &fakePermissionPolicyWriter{listErr: &Error{
		Code: "forbidden", Message: "forbidden", RequiredKey: "shell.exec.policy",
		Reason: "missing-key", Scope: "tenant",
	}}
	code, stdout, stderr := policyDispatch(t, writer, "policy", "list", "--json")
	requireExit(t, code, ExitFailure, stderr)
	if stdout != "" {
		t.Fatalf("forbidden wrote stdout: %q", stdout)
	}
	var envelope struct {
		Error Error `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &envelope); err != nil {
		t.Fatalf("forbidden stderr = %q", stderr)
	}
	if envelope.Error.Code != "forbidden" || envelope.Error.RequiredKey != "shell.exec.policy" {
		t.Fatalf("forbidden envelope = %+v", envelope.Error)
	}
	// Usage errors are exit 2 before any request.
	for _, args := range [][]string{
		{"policy"},
		{"policy", "bogus"},
		{"policy", "show"},
		{"policy", "set", "--subject-kind", "tenant", "--default", "allow"},
		{"policy", "set", "--subject-kind", "bogus", "--subject-id", "x", "--default", "allow"},
		{"policy", "set", "--subject-kind", "tenant", "--subject-id", "t", "--default", "maybe"},
		{"policy", "set", "--subject-kind", "tenant", "--subject-id", "t", "--default", "allow", "--rule", "bogus"},
		{"policy", "delete"},
		{"policy", "list", "--json", "--ids"},
	} {
		beforeList, beforeShow := len(writer.listReq), len(writer.showIDs)
		code, stdout, stderr := policyDispatch(t, writer, args...)
		if code != ExitUsage || stdout != "" {
			t.Fatalf("%v = %d stdout=%q stderr=%s, want exit 2", args, code, stdout, stderr)
		}
		if len(writer.listReq) != beforeList || len(writer.showIDs) != beforeShow {
			t.Fatalf("%v reached the transport", args)
		}
	}
}

// TestPermissionPolicyAuthorizeHookPerSubcommand pins the per-subcommand
// shell.exec.policy check: when the host supplies Env.Authorize, a denied key
// returns exit 1 before any transport request for every verb (list/show/set/
// delete), and an allowed key proceeds.
func TestPermissionPolicyAuthorizeHookPerSubcommand(t *testing.T) {
	writer := &fakePermissionPolicyWriter{
		rows: []PermissionPolicyRow{{ID: "p-1", Kind: "shell.host_exec", Subject: PermissionPolicySubject{Kind: "tenant", ID: "t-1"}}},
		row:  PermissionPolicyRow{ID: "p-1", Kind: "shell.host_exec", Subject: PermissionPolicySubject{Kind: "tenant", ID: "t-1"}, Default: "allow"},
	}
	var checkedKeys []string
	deny := func(_ context.Context, key string) *Failure {
		checkedKeys = append(checkedKeys, key)
		return RefusedFailure(Error{Code: "forbidden", Message: "forbidden", RequiredKey: key, Reason: "missing-key"})
	}
	env := policyEnvWith(writer)
	env.Authorize = deny
	run := func(args ...string) (int, string, string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		registry := New(ReadOnlyCommands()...)
		code := registry.Dispatch(context.Background(), "permission", args, env, IO{Stdout: &stdout, Stderr: &stderr})
		return code, stdout.String(), stderr.String()
	}
	probes := [][]string{
		{"policy", "list", "--json"},
		{"policy", "show", "p-1", "--json"},
		{"policy", "set", "--subject-kind", "tenant", "--subject-id", "t-1", "--default", "allow", "--json"},
		{"policy", "delete", "p-1", "--json"},
	}
	for _, args := range probes {
		code, stdout, stderr := run(args...)
		if code != ExitFailure || stdout != "" || !strings.Contains(stderr, "shell.exec.policy") {
			t.Fatalf("%v = exit %d stdout=%q stderr=%s, want exit 1 forbidden naming shell.exec.policy", args, code, stdout, stderr)
		}
	}
	if len(checkedKeys) != len(probes) {
		t.Fatalf("permission check calls = %d (%v), want %d", len(checkedKeys), checkedKeys, len(probes))
	}
	for _, key := range checkedKeys {
		if key != "shell.exec.policy" {
			t.Fatalf("checked key = %q, want shell.exec.policy", key)
		}
	}
	if len(writer.listReq) != 0 || len(writer.showIDs) != 0 || len(writer.setReqs) != 0 || len(writer.deleteReqs) != 0 {
		t.Fatalf("denied verbs still reached the transport: list=%d show=%d set=%d delete=%d",
			len(writer.listReq), len(writer.showIDs), len(writer.setReqs), len(writer.deleteReqs))
	}

	// Without the hook (operator CLI host) the transport is still called; the
	// HTTP route gate owns the refusal there.
	env.Authorize = nil
	code, _, stderr := run("policy", "list", "--json")
	requireExit(t, code, ExitOK, stderr)
	if len(writer.listReq) != 1 {
		t.Fatalf("operator host list requests = %d, want 1", len(writer.listReq))
	}
}

// TestPermissionPolicyNoWaitAndHelp pins B-P2-1/P2-2 at the dispatcher: --no-wait
// is accepted on set/delete and behaves as the default immediate pending exit 3,
// and help switches exit 0 without touching the transport.
func TestPermissionPolicyNoWaitAndHelp(t *testing.T) {
	writer := &fakePermissionPolicyWriter{
		setErr: &PermissionPolicyApproval{DecisionID: "d-nw", ConsentRequired: true, Code: "policy_not_approved",
			Reasons: []string{"widens"}, AnswerURL: "/v1/policy-approvals/d-nw"},
	}
	code, stdout, stderr := policyDispatch(t, writer, "policy", "set",
		"--subject-kind", "tenant", "--subject-id", "t-1", "--default", "allow",
		"--request-id", "nw-1", "--no-wait", "--json")
	requireExit(t, code, ExitPending, stderr)
	if stdout != "" {
		t.Fatalf("no-wait set wrote stdout: %q", stdout)
	}
	var envelope struct {
		Error Error `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &envelope); err != nil {
		t.Fatalf("no-wait stderr = %q: %v", stderr, err)
	}
	if envelope.Error.DecisionID != "d-nw" || !envelope.Error.ConsentRequired || envelope.Error.AnswerURL == "" {
		t.Fatalf("no-wait envelope = %+v", envelope.Error)
	}
	writer.deleteErr = &PermissionPolicyApproval{DecisionID: "d-nw2", ConsentRequired: true, Code: "policy_not_approved"}
	code, _, stderr = policyDispatch(t, writer, "policy", "delete", "p-1", "--no-wait", "--json")
	requireExit(t, code, ExitPending, stderr)

	before := len(writer.listReq)
	for _, args := range [][]string{
		{"policy", "--help"},
		{"policy", "help"},
		{"policy", "set", "--help"},
	} {
		code, stdout, stderr := policyDispatch(t, writer, args...)
		if code != ExitOK || !strings.Contains(stdout, "Usage:") || stderr != "" {
			t.Fatalf("%v = exit %d stdout=%q stderr=%q", args, code, stdout, stderr)
		}
	}
	if len(writer.listReq) != before {
		t.Fatalf("help reached the transport")
	}
}

// TestPermissionPolicyHelpFlagValuesPerformWrite pins NEW-5: help is only a
// leading switch; `--reason help` and `--subject-id help` are ordinary flag
// values and must reach the transport as writes instead of exiting 0 usage.
func TestPermissionPolicyHelpFlagValuesPerformWrite(t *testing.T) {
	writer := &fakePermissionPolicyWriter{
		row: PermissionPolicyRow{
			ID: "p-1", Kind: "shell.host_exec", Subject: PermissionPolicySubject{Kind: "tenant", ID: "help"},
			Default: "allow", Revision: 1,
		},
	}
	code, stdout, stderr := policyDispatch(t, writer, "policy", "set",
		"--subject-kind", "tenant", "--subject-id", "help", "--default", "allow",
		"--reason", "help", "--request-id", "help-req", "--json")
	requireExit(t, code, ExitOK, stderr)
	if len(writer.setReqs) != 1 {
		t.Fatalf("set requests = %d, want 1 (help scanned a flag value)", len(writer.setReqs))
	}
	req := writer.setReqs[0]
	if req.Subject == nil || req.Subject.ID != "help" || req.Reason != "help" || req.RequestID != "help-req" {
		t.Fatalf("set request = %+v", req)
	}
	if !strings.Contains(stdout, `"id": "p-1"`) {
		t.Fatalf("set stdout = %q", stdout)
	}
	code, _, stderr = policyDispatch(t, writer, "policy", "delete", "p-1", "--reason", "help", "--json")
	requireExit(t, code, ExitOK, stderr)
	if len(writer.deleteReqs) != 1 || writer.deleteReqs[0].Reason != "help" {
		t.Fatalf("delete requests = %+v", writer.deleteReqs)
	}
	// A leading --help switch is still handled as usage help.
	code, stdout, stderr = policyDispatch(t, writer, "policy", "set", "--help")
	if code != ExitOK || !strings.Contains(stdout, "Usage:") || stderr != "" {
		t.Fatalf("leading --help = exit %d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if len(writer.setReqs) != 1 {
		t.Fatalf("leading --help reached transport")
	}
}

// TestPermissionPolicyProjectionStripsHostPaths pins issue #688 finding 3: the
// CLI's own defensive projection (projectPermissionPolicyRow) keeps absolute
// host paths out of both the JSON and the human rows even when the transport
// returns a raw path (an older server or a fake server).
func TestPermissionPolicyProjectionStripsHostPaths(t *testing.T) {
	const hostRoot = "/private/host/bin"
	rawRow := PermissionPolicyRow{
		ID: "p-1", Kind: "shell.host_exec", Subject: PermissionPolicySubject{Kind: "bot", ID: "bot-1"},
		Default: "deny", Revision: 1,
		Rules: []PermissionPolicyRule{{Mode: "allow", Name: "node", Executable: hostRoot + "/node"}},
	}
	writer := &fakePermissionPolicyWriter{
		rows: []PermissionPolicyRow{rawRow},
		row:  rawRow,
	}
	// List JSON.
	code, stdout, stderr := policyDispatch(t, writer, "policy", "list", "--json")
	requireExit(t, code, ExitOK, stderr)
	if strings.Contains(stdout, hostRoot) || strings.Contains(stdout, "/node") {
		t.Fatalf("list --json leaked the absolute host path: %s", stdout)
	}
	if !strings.Contains(stdout, `"executable": "node"`) {
		t.Fatalf("list --json did not keep the basename: %s", stdout)
	}
	// Show JSON.
	code, stdout, stderr = policyDispatch(t, writer, "policy", "show", "p-1", "--json")
	requireExit(t, code, ExitOK, stderr)
	if strings.Contains(stdout, hostRoot) {
		t.Fatalf("show --json leaked the absolute host path: %s", stdout)
	}
	// Show human.
	code, stdout, stderr = policyDispatch(t, writer, "policy", "show", "p-1")
	requireExit(t, code, ExitOK, stderr)
	if strings.Contains(stdout, hostRoot) || !strings.Contains(stdout, "executable=node") {
		t.Fatalf("show human leaked the absolute host path or missed the basename: %s", stdout)
	}
	// Set JSON result view.
	writer.setReqs = nil
	code, stdout, stderr = policyDispatch(t, writer, "policy", "set",
		"--subject-kind", "bot", "--subject-id", "bot-1", "--default", "deny",
		"--rule", "allow,name=node,executable=node", "--json")
	requireExit(t, code, ExitOK, stderr)
	if strings.Contains(stdout, hostRoot) || !strings.Contains(stdout, `"executable": "node"`) {
		t.Fatalf("set --json leaked the absolute host path or missed the basename: %s", stdout)
	}

	// A server that already projects a root-relative nested selector ("sub/tool")
	// keeps it through the CLI projection (the write surface accepts it), while
	// an absolute nested path projects to the basename only.
	nestedRow := PermissionPolicyRow{
		ID: "p-2", Kind: "shell.host_exec", Subject: PermissionPolicySubject{Kind: "bot", ID: "bot-2"},
		Default: "deny", Revision: 1,
		Rules: []PermissionPolicyRule{{Mode: "allow", Name: "tool", Executable: "sub/tool"}},
	}
	writer.rows = []PermissionPolicyRow{nestedRow}
	writer.row = nestedRow
	code, stdout, stderr = policyDispatch(t, writer, "policy", "show", "p-2", "--json")
	requireExit(t, code, ExitOK, stderr)
	if !strings.Contains(stdout, `"executable": "sub/tool"`) || strings.Contains(stdout, hostRoot) {
		t.Fatalf("show --json nested selector = %s, want sub/tool preserved", stdout)
	}
	// An absolute path returned by an older server (nested included) projects to
	// the basename; parent traversal is refused to the empty selector.
	for _, raw := range []struct{ in, want string }{
		{hostRoot + "/sub/tool", "tool"},
		{"sub/../tool", ""},
		{"sub/tool", "sub/tool"},
	} {
		projected := projectPermissionPolicyRow(PermissionPolicyRow{
			ID: "p-3", Rules: []PermissionPolicyRule{{Mode: "allow", Name: "tool", Executable: raw.in}},
		})
		if got := projected.Rules[0].Executable; got != raw.want {
			t.Fatalf("projection %q = %q, want %q", raw.in, got, raw.want)
		}
	}
}
