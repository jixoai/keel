package modulecli

// Slice-1a dispatcher tests (change keel-bash-modules, task A.5): the closed
// grammar table, unknown verb and malformed arguments, the success/failure
// envelopes as golden files, the exit mapping, and selector exclusivity.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeSandboxReader struct {
	rows   []SandboxRow
	detail SandboxDetail

	listErr error
	showErr error

	listRequests  []SandboxListRequest
	showAddresses []string
}

func (f *fakeSandboxReader) ListSandboxes(_ context.Context, request SandboxListRequest) ([]SandboxRow, error) {
	f.listRequests = append(f.listRequests, request)
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.rows, nil
}

func (f *fakeSandboxReader) ShowSandbox(_ context.Context, address string) (SandboxDetail, error) {
	f.showAddresses = append(f.showAddresses, address)
	if f.showErr != nil {
		return SandboxDetail{}, f.showErr
	}
	return f.detail, nil
}

func testEnv(reader *fakeSandboxReader) Env {
	return Env{
		DefaultServer: "127.0.0.1:13750",
		NewSandbox: func(string) (SandboxReader, error) {
			return reader, nil
		},
	}
}

func dispatch(t *testing.T, registry *Registry, env Env, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := registry.Dispatch(context.Background(), "sandbox", args, env, IO{Stdout: &stdout, Stderr: &stderr})
	return code, stdout.String(), stderr.String()
}

func requireExit(t *testing.T, got, want int, stderr string) {
	t.Helper()
	if got != want {
		t.Fatalf("exit = %d, want %d; stderr:\n%s", got, want, stderr)
	}
}

// TestDispatchGrammarIsClosed pins the exact slice-1a table: sandbox list/show
// exist; every other verb and module is a usage error before any request.
func TestDispatchGrammarIsClosed(t *testing.T) {
	reader := &fakeSandboxReader{
		rows:   []SandboxRow{{SandboxID: "device://local", DeviceID: "local"}},
		detail: SandboxDetail{SandboxID: "device://local"},
	}
	registry := New(ReadOnlyCommands()...)
	env := testEnv(reader)

	cases := []struct {
		name string
		args []string
		exit int
	}{
		{"list", []string{"list"}, ExitOK},
		{"show", []string{"show", "device://local"}, ExitOK},
		{"create is not registered", []string{"create"}, ExitUsage},
		{"delete is not registered", []string{"delete", "device://local"}, ExitUsage},
		{"run is not registered", []string{"run", "device://local"}, ExitUsage},
		{"unknown verb", []string{"bogus"}, ExitUsage},
		{"missing verb", nil, ExitUsage},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			code, stdout, stderr := dispatch(t, registry, env, test.args...)
			requireExit(t, code, test.exit, stderr)
			if test.exit == ExitUsage {
				if stdout != "" {
					t.Fatalf("usage error wrote stdout: %q", stdout)
				}
				if !strings.Contains(stderr, "unknown verb") && !strings.Contains(stderr, "a verb is required") {
					t.Fatalf("usage error did not explain the grammar:\n%s", stderr)
				}
			}
		})
	}

	// Every module is registered on this host now, so a verb a slice never
	// wrote is still a closed-table usage error, not "the command ran with no
	// rows". Project and board refuse their later-slice verbs by name.
	for _, test := range []struct{ module, verb string }{
		{"project", "create"},
		{"project", "tasks"},
		{"board", "post"},
		{"board", "batch"},
	} {
		var stdout, stderr bytes.Buffer
		code := registry.Dispatch(context.Background(), test.module, []string{test.verb}, env, IO{Stdout: &stdout, Stderr: &stderr})
		if code != ExitUsage {
			t.Fatalf("%s %s exit = %d, want 2; stderr=%s", test.module, test.verb, code, stderr.String())
		}
		if !strings.Contains(stderr.String(), "unknown verb") {
			t.Fatalf("%s %s refusal did not use the closed-table message:\n%s", test.module, test.verb, stderr.String())
		}
	}
	// A module this host truly does not register still says so.
	var absentOut, absentErr bytes.Buffer
	if code := registry.Dispatch(context.Background(), "workspace", []string{"list"}, env, IO{Stdout: &absentOut, Stderr: &absentErr}); code != ExitUsage {
		t.Fatalf("workspace list exit = %d, want 2", code)
	}
	if !strings.Contains(absentErr.String(), "not registered on this host") {
		t.Fatalf("an absent module did not say so:\n%s", absentErr.String())
	}

	// The unknown-verb message lists only the registered verbs.
	_, _, stderr := dispatch(t, registry, env, "bogus")
	if !strings.Contains(stderr, "available: list, show") {
		t.Fatalf("unknown-verb message did not list the closed table:\n%s", stderr)
	}
	if len(reader.listRequests) != 1 || len(reader.showAddresses) != 1 {
		t.Fatalf("usage errors reached the reader: list=%d show=%d",
			len(reader.listRequests), len(reader.showAddresses))
	}
}

// TestDispatchUnknownVerbJSON checks the one-document-on-stderr rule for a
// usage error, which happens before a command parses its own flags.
func TestDispatchUnknownVerbJSON(t *testing.T) {
	registry := New(ReadOnlyCommands()...)
	code, stdout, stderr := dispatch(t, registry, testEnv(&fakeSandboxReader{}), "bogus", "--json")
	requireExit(t, code, ExitUsage, stderr)
	if stdout != "" {
		t.Fatalf("failure --json wrote stdout: %q", stdout)
	}
	var envelope struct {
		Error Error `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &envelope); err != nil {
		t.Fatalf("stderr is not one JSON document: %v\n%s", err, stderr)
	}
	if envelope.Error.Code != "usage_error" || !strings.Contains(envelope.Error.Message, "unknown verb") {
		t.Fatalf("error document = %+v", envelope.Error)
	}
}

// TestDispatchMalformedArguments pins every argument mistake to exit 2 with no
// reader call, and the selector rules from proposal §2.
func TestDispatchMalformedArguments(t *testing.T) {
	registry := New(ReadOnlyCommands()...)
	cases := []struct {
		name string
		args []string
	}{
		{"list with a positional", []string{"list", "extra"}},
		{"list json and addresses", []string{"list", "--json", "--addresses"}},
		{"list json and ids", []string{"list", "--json", "--ids"}},
		{"list ids and addresses", []string{"list", "--ids", "--addresses"}},
		{"unknown flag", []string{"list", "--bogus"}},
		{"show without an address", []string{"show"}},
		{"show with two addresses", []string{"show", "a", "b"}},
		{"show empty address", []string{"show", "   "}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			reader := &fakeSandboxReader{}
			code, stdout, stderr := dispatch(t, registry, testEnv(reader), test.args...)
			requireExit(t, code, ExitUsage, stderr)
			if stdout != "" {
				t.Fatalf("usage error wrote stdout: %q", stdout)
			}
			if len(reader.listRequests) != 0 || len(reader.showAddresses) != 0 {
				t.Fatalf("malformed arguments reached the reader: %+v / %+v",
					reader.listRequests, reader.showAddresses)
			}
		})
	}
}

// TestExitMapping pins 0/1/2/3 and that no other code can leak from a handler.
func TestExitMapping(t *testing.T) {
	if ExitOK != 0 || ExitFailure != 1 || ExitUsage != 2 || ExitPending != 3 {
		t.Fatalf("exit constants moved: %d/%d/%d/%d", ExitOK, ExitFailure, ExitUsage, ExitPending)
	}
	table := New([]Command{
		{Module: "sandbox", Verb: "refused", Run: func(context.Context, []string, Env, IO) *Failure {
			return RefusedFailure(Error{Code: "sandbox_not_found", Message: "sandbox not found"})
		}},
		{Module: "sandbox", Verb: "pending", Run: func(context.Context, []string, Env, IO) *Failure {
			return PendingFailure(Error{Code: "guardian_pending", Message: "waiting for approval"})
		}},
		{Module: "sandbox", Verb: "leaks", Run: func(context.Context, []string, Env, IO) *Failure {
			return &Failure{Exit: 126, Doc: Error{Code: "sandbox_refused", Message: "refused"}}
		}},
	}...)
	cases := []struct {
		verb string
		exit int
	}{
		{"refused", ExitFailure},
		{"pending", ExitPending},
		{"leaks", ExitFailure}, // 126 is reserved for sandbox run
	}
	for _, test := range cases {
		code, _, stderr := dispatch(t, table, Env{}, test.verb)
		requireExit(t, code, test.exit, stderr)
	}
}

// TestSuccessGoldens compares the exact JSON and human documents.
func TestSuccessGoldens(t *testing.T) {
	reader := &fakeSandboxReader{
		rows: []SandboxRow{
			{
				SandboxID:     "device://local",
				DeviceID:      "local",
				ParentAddress: "",
				OwnerBotID:    "owner",
				Access:        "read,write",
				AllowPaths:    []string{},
				DenyPaths:     []string{},
				AllowCommands: []string{},
				DenyCommands:  []string{},
				CreatedAt:     "2026-12-15T09:00:00Z",
				UpdatedAt:     "2026-12-15T09:00:00Z",
			},
			{
				SandboxID:     "sandbox://local/support",
				DeviceID:      "local",
				ParentAddress: "device://local",
				OwnerBotID:    "owner",
				Access:        "read",
				AllowPaths:    []string{"/srv/support"},
				DenyPaths:     []string{},
				AllowCommands: []string{"ls", "cat"},
				DenyCommands:  []string{},
				CreatedAt:     "2026-12-15T09:05:00Z",
				UpdatedAt:     "2026-12-15T09:06:00Z",
			},
		},
		detail: SandboxDetail{
			SandboxID:     "sandbox://local/support",
			DeviceID:      "local",
			ParentAddress: "device://local",
			OwnerBotID:    "owner",
			Access:        "read",
			Profile:       nil,
			Grants: SandboxGrants{
				Projects: []SandboxProjectGrant{{ProjectID: "0b6f6f3e-0b1f-4c2f-9d43-6a1b1e9a0001", Access: "read"}},
				Bots:     []SandboxBotGrant{{BotID: "bot-runner", Access: "read,write"}},
				Sessions: []SandboxSessionGrant{},
			},
			EffectiveAccess: "read,write",
			CreatedAt:       "2026-12-15T09:05:00Z",
			UpdatedAt:       "2026-12-15T09:06:00Z",
		},
	}
	registry := New(ReadOnlyCommands()...)
	env := testEnv(reader)

	code, stdout, _ := dispatch(t, registry, env, "list", "--json")
	requireExit(t, code, ExitOK, "")
	compareGolden(t, "sandbox_list.json", stdout)

	code, stdout, _ = dispatch(t, registry, env, "show", "sandbox://local/support", "--json")
	requireExit(t, code, ExitOK, "")
	compareGolden(t, "sandbox_show.json", stdout)

	code, stdout, _ = dispatch(t, registry, env, "list")
	requireExit(t, code, ExitOK, "")
	compareGolden(t, "sandbox_list.txt", stdout)

	code, stdout, _ = dispatch(t, registry, env, "show", "sandbox://local/support")
	requireExit(t, code, ExitOK, "")
	compareGolden(t, "sandbox_show.txt", stdout)
}

func compareGolden(t *testing.T, name, got string) {
	t.Helper()
	want, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read golden %s: %v", name, err)
	}
	if got != string(want) {
		t.Fatalf("%s mismatch\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
	}
}

// TestSelectors pins --ids/--addresses: one token per line, no header, no
// JSON; the two selectors are synonymous for an address-keyed module.
func TestSelectors(t *testing.T) {
	reader := &fakeSandboxReader{rows: []SandboxRow{
		{SandboxID: "device://local", DeviceID: "local"},
		{SandboxID: "sandbox://local/support", DeviceID: "local", ParentAddress: "device://local"},
	}}
	registry := New(ReadOnlyCommands()...)
	env := testEnv(reader)

	for _, selector := range []string{"--addresses", "--ids"} {
		code, stdout, stderr := dispatch(t, registry, env, "list", selector)
		requireExit(t, code, ExitOK, stderr)
		want := "device://local\nsandbox://local/support\n"
		if stdout != want {
			t.Fatalf("%s output = %q, want %q", selector, stdout, want)
		}
	}
	empty := New(ReadOnlyCommands()...)
	code, stdout, stderr := dispatch(t, empty, testEnv(&fakeSandboxReader{}), "list", "--addresses")
	requireExit(t, code, ExitOK, stderr)
	if stdout != "" {
		t.Fatalf("empty selector output = %q, want empty", stdout)
	}
}

// TestFiltersReachTheReader proves the flags are translated, not dropped.
func TestFiltersReachTheReader(t *testing.T) {
	reader := &fakeSandboxReader{}
	registry := New(ReadOnlyCommands()...)
	code, _, stderr := dispatch(t, registry, testEnv(reader),
		"list", "--device", "local", "--parent", "device://local")
	requireExit(t, code, ExitOK, stderr)
	if len(reader.listRequests) != 1 {
		t.Fatalf("list requests = %d, want 1", len(reader.listRequests))
	}
	request := reader.listRequests[0]
	if request.DeviceID != "local" || request.ParentAddress != "device://local" {
		t.Fatalf("list request = %+v", request)
	}
}

// TestFailureEnvelopes pins the JSON error document and the human rendering a
// layer's own code survives unchanged.
func TestFailureEnvelopes(t *testing.T) {
	refusal := &Error{
		Code:        "sandbox_not_found",
		Message:     "sandbox not found",
		RequiredKey: "sandbox.read",
		Reason:      "missing-key",
	}
	reader := &fakeSandboxReader{showErr: refusal}
	registry := New(ReadOnlyCommands()...)

	code, stdout, stderr := dispatch(t, registry, testEnv(reader), "show", "sandbox://local/ghost", "--json")
	requireExit(t, code, ExitFailure, stderr)
	if stdout != "" {
		t.Fatalf("failure --json wrote stdout: %q", stdout)
	}
	var envelope struct {
		Error Error `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &envelope); err != nil {
		t.Fatalf("stderr is not one JSON document: %v\n%s", err, stderr)
	}
	if envelope.Error.Code != "sandbox_not_found" || envelope.Error.Message != "sandbox not found" ||
		envelope.Error.RequiredKey != "sandbox.read" || envelope.Error.Reason != "missing-key" {
		t.Fatalf("error document rewrote the server's facts: %+v", envelope.Error)
	}
	// A second document would make the decode above fail with trailing data;
	// json.Unmarshal over the whole stream already rejects that.

	code, stdout, stderr = dispatch(t, registry, testEnv(reader), "show", "sandbox://local/ghost")
	requireExit(t, code, ExitFailure, stderr)
	if stdout != "" {
		t.Fatalf("failure human mode wrote stdout: %q", stdout)
	}
	for _, want := range []string{
		"keel: sandbox_not_found: sandbox not found",
		"required permission: sandbox.read",
		"reason: missing-key",
	} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("human failure missing %q:\n%s", want, stderr)
		}
	}
}

// TestUntypedErrorKeepsAFailureExit shows a transport error is still exit 1
// with a stable code rather than an empty document.
func TestUntypedErrorKeepsAFailureExit(t *testing.T) {
	reader := &fakeSandboxReader{listErr: errors.New("connect 127.0.0.1:13750: connection refused")}
	registry := New(ReadOnlyCommands()...)
	code, stdout, stderr := dispatch(t, registry, testEnv(reader), "list", "--json")
	requireExit(t, code, ExitFailure, stderr)
	if stdout != "" {
		t.Fatalf("failure wrote stdout: %q", stdout)
	}
	var envelope struct {
		Error Error `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &envelope); err != nil {
		t.Fatalf("stderr is not one document: %v\n%s", err, stderr)
	}
	if envelope.Error.Code != "request_failed" || !strings.Contains(envelope.Error.Message, "connection refused") {
		t.Fatalf("error document = %+v", envelope.Error)
	}
}

// TestHelpIsSuccess keeps --help out of the usage-error exit path and off the
// failure document.
func TestHelpIsSuccess(t *testing.T) {
	registry := New(ReadOnlyCommands()...)
	code, stdout, stderr := dispatch(t, registry, testEnv(&fakeSandboxReader{}), "list", "--help")
	requireExit(t, code, ExitOK, stderr)
	if !strings.Contains(stdout, "usage: sandbox list") || !strings.Contains(stdout, "-parent") {
		t.Fatalf("help output:\n%s", stdout)
	}
}

// TestFlagHelpReportsOnlyOneDoc guards the --json help combination: the help
// text goes to stdout, not an error document.
func TestHelpWithJSONWritesNoErrorDocument(t *testing.T) {
	registry := New(ReadOnlyCommands()...)
	code, stdout, stderr := dispatch(t, registry, testEnv(&fakeSandboxReader{}), "show", "--json", "--help")
	requireExit(t, code, ExitOK, stderr)
	if stderr != "" {
		t.Fatalf("help wrote stderr: %q", stderr)
	}
	if !strings.Contains(stdout, "usage: sandbox show") {
		t.Fatalf("help output:\n%s", stdout)
	}
}
