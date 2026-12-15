package main

// CLI coverage for the slice-1a read verbs (change keel-bash-modules, task
// B.4/B.5): the human table, the show projection, the --json envelope, the
// escaped address path and the read-only caller's 404.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/store"
)

func TestSandboxCLIListShowReads(t *testing.T) {
	f := newSandboxCLIFixture(t)
	f.rootSandbox(t, "local")
	f.createSandbox(t, "local", "sandbox://local/support", "device://local", "read")

	// JSON list keeps the server's row shape.
	code, stdout, stderr := f.run(t, "sandbox", "list", "--json")
	if code != 0 {
		t.Fatalf("sandbox list --json exit=%d stderr=%s", code, stderr)
	}
	var list sandboxCLIListAnswer
	if err := json.Unmarshal([]byte(stdout), &list); err != nil {
		t.Fatalf("list json: %v\n%s", err, stdout)
	}
	if len(list.Sandboxes) != 2 {
		t.Fatalf("list = %+v, want 2 rows", list.Sandboxes)
	}

	// The parent filter is a server query, and --addresses is pipe-friendly.
	code, stdout, stderr = f.run(t, "sandbox", "list", "--parent", "device://local", "--addresses")
	if code != 0 {
		t.Fatalf("sandbox list --parent exit=%d stderr=%s", code, stderr)
	}
	if stdout != "sandbox://local/support\n" {
		t.Fatalf("parent addresses = %q", stdout)
	}

	// Human table: ADDRESS DEVICE PARENT OWNER ACCESS.
	code, stdout, stderr = f.run(t, "sandbox", "list")
	if code != 0 {
		t.Fatalf("sandbox list exit=%d stderr=%s", code, stderr)
	}
	for _, want := range []string{"ADDRESS", "DEVICE", "PARENT", "OWNER", "ACCESS", "sandbox://local/support"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("human list missing %q:\n%s", want, stdout)
		}
	}

	// Show JSON: the address row, a null profile (no binding in this slice),
	// every grant group and the caller's effective access.
	code, stdout, stderr = f.run(t, "sandbox", "show", "sandbox://local/support", "--json")
	if code != 0 {
		t.Fatalf("sandbox show --json exit=%d stderr=%s", code, stderr)
	}
	var shown struct {
		Sandbox struct {
			SandboxID     string          `json:"sandboxId"`
			DeviceID      string          `json:"deviceId"`
			ParentAddress string          `json:"parentAddress"`
			Access        string          `json:"access"`
			Profile       json.RawMessage `json:"profile"`
			Grants        struct {
				Projects []any `json:"projects"`
				Bots     []any `json:"bots"`
				Sessions []any `json:"sessions"`
			} `json:"grants"`
			EffectiveAccess string `json:"effectiveAccess"`
		} `json:"sandbox"`
	}
	if err := json.Unmarshal([]byte(stdout), &shown); err != nil {
		t.Fatalf("show json: %v\n%s", err, stdout)
	}
	if shown.Sandbox.SandboxID != "sandbox://local/support" ||
		shown.Sandbox.DeviceID != "local" || shown.Sandbox.ParentAddress != "device://local" ||
		shown.Sandbox.Access != "read" {
		t.Fatalf("show row = %+v", shown.Sandbox)
	}
	if string(shown.Sandbox.Profile) != "null" {
		t.Fatalf("profile = %s, want null", shown.Sandbox.Profile)
	}
	if len(shown.Sandbox.Grants.Projects) != 0 || len(shown.Sandbox.Grants.Bots) != 0 ||
		len(shown.Sandbox.Grants.Sessions) != 0 {
		t.Fatalf("grants = %+v, want empty groups", shown.Sandbox.Grants)
	}
	if shown.Sandbox.EffectiveAccess != "" {
		t.Fatalf("effectiveAccess = %q, want empty for an account caller", shown.Sandbox.EffectiveAccess)
	}

	// Flag order is free: the flag before the positional parses the same.
	code, stdout, stderr = f.run(t, "sandbox", "show", "--json", "platform://nope")
	if code != 1 {
		t.Fatalf("show unknown address exit=%d, want 1; stderr=%s", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("failed --json show wrote stdout: %q", stdout)
	}

	// Human show is key/value lines.
	code, stdout, stderr = f.run(t, "sandbox", "show", "device://local")
	if code != 0 {
		t.Fatalf("sandbox show exit=%d stderr=%s", code, stderr)
	}
	for _, want := range []string{"address", "device://local", "parent", "profile", "unbound", "effective access"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("human show missing %q:\n%s", want, stdout)
		}
	}
}

func TestSandboxCLIShowInvisibleAndReadOnly(t *testing.T) {
	f := newSandboxCLIFixture(t)
	f.rootSandbox(t, "local")
	f.createSandbox(t, "local", "sandbox://local/support", "device://local", "read")

	// A caller with sandbox.read only and no Bot principal sees no rows and
	// cannot confirm that the address exists.
	readOnlyEdge := deviceCLIAccess{
		tenant: f.tenant, accountID: f.accountID, botID: "stranger",
		grants: access.Grants{access.KeySandboxRead: access.ScopeTenant},
	}
	readOnly := cliHTTPTestServer(t, f.st, f.tenant, readOnlyEdge)

	code, stdout, stderr := runCLI(t, "sandbox", "list", "--server", readOnly.URL, "--json")
	if code != 0 {
		t.Fatalf("read-only list exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, `"sandboxes": []`) {
		t.Fatalf("read-only list leaked rows:\n%s", stdout)
	}

	code, stdout, stderr = runCLI(t, "sandbox", "show", "sandbox://local/support", "--server", readOnly.URL, "--json")
	if code != 1 {
		t.Fatalf("invisible show exit=%d, want 1; stderr=%s", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("invisible show wrote stdout: %q", stdout)
	}
	var envelope struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &envelope); err != nil {
		t.Fatalf("stderr is not one JSON document: %v\n%s", err, stderr)
	}
	if envelope.Error.Code != "sandbox_not_found" || envelope.Error.Message != "sandbox not found" {
		t.Fatalf("error document = %+v", envelope.Error)
	}

	// Human mode names the code and stays on stderr.
	code, stdout, stderr = runCLI(t, "sandbox", "show", "sandbox://local/support", "--server", readOnly.URL)
	if code != 1 || stdout != "" {
		t.Fatalf("human invisible show = %d stdout=%q", code, stdout)
	}
	if !strings.Contains(stderr, "sandbox_not_found") {
		t.Fatalf("human refusal did not name the code:\n%s", stderr)
	}
}

func TestSandboxCLIUsageAndUnknownVerb(t *testing.T) {
	f := newSandboxCLIFixture(t)
	cases := [][]string{
		{"sandbox", "bogus"},
		{"sandbox"},
		{"sandbox", "list", "--json", "--addresses"},
		{"sandbox", "list", "--addresses", "--ids"},
		{"sandbox", "show"},
		{"sandbox", "show", "a", "b"},
	}
	for _, args := range cases {
		code, stdout, stderr := f.run(t, args...)
		if code != 2 {
			t.Fatalf("%v exit=%d, want 2; stderr=%s", args, code, stderr)
		}
		if stdout != "" {
			t.Fatalf("%v wrote stdout: %q", args, stdout)
		}
	}

	// An unknown verb with --json is a usage failure like any other: one error
	// document on stderr, empty stdout.
	code, stdout, stderr := f.run(t, "sandbox", "bogus", "--json")
	if code != 2 || stdout != "" {
		t.Fatalf("unknown verb --json = %d stdout=%q", code, stdout)
	}
	var envelope struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &envelope); err != nil {
		t.Fatalf("unknown verb --json stderr is not one document: %v\n%s", err, stderr)
	}
	if envelope.Error.Code != "usage_error" || !strings.Contains(envelope.Error.Message, "unknown verb") {
		t.Fatalf("unknown verb document = %+v", envelope.Error)
	}
}

func TestSessionSandboxListCLI(t *testing.T) {
	f := newSandboxCLIFixture(t)
	f.rootSandbox(t, "local")
	f.createSandbox(t, "local", "sandbox://local/support", "device://local", "read")
	sessionID := uuid.New()
	if err := f.st.CreateOwnedSession(context.Background(), store.SessionOwnership{
		TenantID: f.tenant, SessionID: sessionID, BotID: f.botID,
		AccountID: f.accountID, CreatedByAccountID: f.accountID,
	}); err != nil {
		t.Fatalf("create session: %v", err)
	}
	f.bindSessionSandbox(t, sessionID, "sandbox://local/support")

	code, stdout, stderr := f.run(t, "session", "sandbox", "list", sessionID.String(), "--json")
	if code != 0 {
		t.Fatalf("session sandbox list exit=%d stderr=%s", code, stderr)
	}
	var answer sessionSandboxCLIList
	if err := json.Unmarshal([]byte(stdout), &answer); err != nil {
		t.Fatalf("session sandbox json: %v\n%s", err, stdout)
	}
	if len(answer.Sandboxes) != 1 {
		t.Fatalf("session sandboxes = %+v, want 1", answer.Sandboxes)
	}
	row := answer.Sandboxes[0]
	if row.SandboxID != "sandbox://local/support" || row.DeviceID != "local" ||
		row.ParentAddress != "device://local" || row.Access != "read,write,delete" {
		t.Fatalf("session row = %+v", row)
	}
	if len(row.Sources) != 1 || row.Sources[0] != store.SandboxSourceOwnerBot {
		t.Fatalf("session row sources = %+v, want owner_bot", row.Sources)
	}

	code, stdout, stderr = f.run(t, "session", "sandbox", "list", sessionID.String())
	if code != 0 {
		t.Fatalf("session sandbox list human exit=%d stderr=%s", code, stderr)
	}
	for _, want := range []string{"ADDRESS", "SOURCES", "sandbox://local/support", "owner_bot"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("human session list missing %q:\n%s", want, stdout)
		}
	}

	// An existing session with no selection is an empty list, not an error.
	emptySession := uuid.New()
	if err := f.st.CreateOwnedSession(context.Background(), store.SessionOwnership{
		TenantID: f.tenant, SessionID: emptySession, BotID: f.botID,
		AccountID: f.accountID, CreatedByAccountID: f.accountID,
	}); err != nil {
		t.Fatalf("create empty session: %v", err)
	}
	code, stdout, stderr = f.run(t, "session", "sandbox", "list", emptySession.String(), "--json")
	if code != 0 || !strings.Contains(stdout, `"sandboxes": []`) {
		t.Fatalf("empty session list = %d stdout=%s stderr=%s", code, stdout, stderr)
	}

	// A malformed invocation is a usage error before any request.
	for _, args := range [][]string{
		{"session", "sandbox"},
		{"session", "sandbox", "bogus"},
		{"session", "sandbox", "list"},
	} {
		code, _, _ = f.run(t, args...)
		if code != 2 {
			t.Fatalf("%v exit=%d, want 2", args, code)
		}
	}
}

// TestSandboxCLIReadOnlyHTTPAccessIsNotManage proves the admin shortcut needs
// sandbox.manage: sandbox.read alone never turns into a tenant-wide list.
func TestSandboxCLIReadOnlyHTTPAccessIsNotManage(t *testing.T) {
	f := newSandboxCLIFixture(t)
	f.rootSandbox(t, "local")
	edge := deviceCLIAccess{
		tenant: f.tenant, accountID: f.accountID,
		grants: access.Grants{access.KeySandboxRead: access.ScopeTenant},
	}
	server := cliHTTPTestServer(t, f.st, f.tenant, edge)
	code, stdout, stderr := runCLI(t, "sandbox", "list", "--server", server.URL, "--json")
	if code != 0 || !strings.Contains(stdout, `"sandboxes": []`) {
		t.Fatalf("sandbox.read-only list = %d stdout=%s stderr=%s", code, stdout, stderr)
	}
}
