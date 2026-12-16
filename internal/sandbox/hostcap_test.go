package sandbox

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/bashbridge"
)

func requireHostCommands(t *testing.T) {
	t.Helper()
	if hostCommandsSupported() {
		return
	}
	t.Skip("host commands are unsupported on this platform")
}

func writeMappedExecutable(t *testing.T, dir, name, body string) string {
	t.Helper()
	target := filepath.Join(dir, name)
	script := "#!/bin/sh\n" + body
	if err := os.WriteFile(target, []byte(script), 0o755); err != nil {
		t.Fatalf("write executable %s: %v", name, err)
	}
	return target
}

func newHostCommandService(t *testing.T, hostRoot, execRoot string, commandNames []string, guardian Guardian) (*Service, *recordingLogger) {
	t.Helper()
	requireHostCommands(t)
	catalog, err := NewCatalogWithHost([]string{hostRoot}, nil, []string{execRoot}, commandNames, bashbridge.DefaultCommandNames())
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	rec := &recordingLogger{}
	service, err := NewService(ServiceOptions{
		Catalog:  catalog,
		Guardian: guardian,
		Logger:   slog.New(recordingHandler{rec: rec}),
	})
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	return service, rec
}

func hostCommandSandbox(tenant uuid.UUID, hostRoot string, rules ...CommandRule) Definition {
	return Definition{
		Name:     "tools",
		Kind:     KindHost,
		Owner:    Owner{TenantID: tenant, BotID: "bot-owner"},
		Mounts:   []Mount{{Point: "/host", HostPath: hostRoot, ReadOnly: true}},
		Commands: CommandPolicy{Default: ModeDeny, Rules: rules},
	}
}

func TestHostCommandRunsAndCapturesOutputExitAndAudit(t *testing.T) {
	hostRoot := t.TempDir()
	execRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(hostRoot, "data.txt"), []byte("host-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	executable := writeMappedExecutable(t, execRoot, "emit", `printf 'out:%s\n' "$1"
printf 'err-line\n' >&2
exit 7
`)
	service, rec := newHostCommandService(t, hostRoot, execRoot, nil, nil)
	caller := testCaller(uuid.New())
	def := hostCommandSandbox(caller.TenantID, hostRoot,
		CommandRule{Mode: ModeAllow, Name: "emit", Executable: executable})
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	result, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "emit /host/data.txt"})
	if err != nil {
		t.Fatalf("run: %v (result=%+v)", err, result)
	}
	if result.ExitCode != 7 {
		t.Fatalf("exit = %d, want 7 (stdout=%q stderr=%q)", result.ExitCode, result.Stdout, result.Stderr)
	}
	if !strings.Contains(result.Stdout, "out:") || !strings.Contains(result.Stdout, "data.txt") {
		t.Fatalf("stdout = %q, want translated host path argument", result.Stdout)
	}
	if strings.Contains(result.Stdout, "/host/data.txt") {
		t.Fatalf("stdout did not translate the sandbox path: %q", result.Stdout)
	}
	if !strings.Contains(result.Stderr, "err-line") {
		t.Fatalf("stderr = %q", result.Stderr)
	}
	if len(result.Denials) != 0 {
		t.Fatalf("denials = %+v, want none", result.Denials)
	}
	foundRun, foundHost := false, false
	for _, record := range rec.records {
		switch record.Event {
		case "sandbox.run":
			foundRun = true
		case "sandbox.host_command":
			foundHost = true
			if record.Extra["command"] != "emit" || fmt.Sprint(record.Extra["exit_code"]) != "7" {
				t.Fatalf("host_command audit = %+v", record.Extra)
			}
		}
	}
	if !foundRun || !foundHost {
		t.Fatalf("audit events missing: run=%v host=%v", foundRun, foundHost)
	}
}

func TestHostCommandEnvIsSanitizedAndCwdIsMapped(t *testing.T) {
	hostRoot := t.TempDir()
	execRoot := t.TempDir()
	realHostRoot, err := filepath.EvalSymlinks(hostRoot)
	if err != nil {
		t.Fatal(err)
	}
	executable := writeMappedExecutable(t, execRoot, "envprobe", `printf 'pwd=%s\n' "$PWD"
printf 'home=%s\n' "$HOME"
printf 'path=%s\n' "$PATH"
printf 'secret=%s\n' "$KEEL_HOST_SECRET"
`)
	service, _ := newHostCommandService(t, hostRoot, execRoot, nil, nil)
	caller := testCaller(uuid.New())
	def := hostCommandSandbox(caller.TenantID, hostRoot,
		CommandRule{Mode: ModeAllow, Name: "envprobe", Executable: executable})
	def.Env = map[string]string{"LANG": "C.UTF-8"}
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Setenv("KEEL_HOST_SECRET", "top-secret-from-parent")
	result, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "envprobe"})
	if err != nil {
		t.Fatalf("run: %v (result=%+v)", err, result)
	}
	if result.ExitCode != 0 {
		t.Fatalf("exit = %d stderr=%q", result.ExitCode, result.Stderr)
	}
	if !strings.Contains(result.Stdout, "pwd="+realHostRoot) {
		t.Fatalf("stdout = %q, want mapped host cwd %q", result.Stdout, realHostRoot)
	}
	if strings.Contains(result.Stdout, "top-secret-from-parent") {
		t.Fatalf("parent secret leaked into host command env: %q", result.Stdout)
	}
	if !strings.Contains(result.Stdout, "secret=\n") {
		t.Fatalf("secret variable was not stripped: %q", result.Stdout)
	}
	execResolved, err := filepath.EvalSymlinks(execRoot)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Stdout, "path="+execResolved) {
		t.Fatalf("PATH = %q, want executable root %q", result.Stdout, execResolved)
	}
	if strings.Contains(result.Stdout, "home="+os.Getenv("HOME")) {
		t.Fatalf("child inherited parent HOME: %q", result.Stdout)
	}
}

func TestHostCommandRulesGuardianAndAlias(t *testing.T) {
	hostRoot := t.TempDir()
	execRoot := t.TempDir()
	for _, name := range []string{"secret.txt", "guard.txt", "open.txt"} {
		if err := os.WriteFile(filepath.Join(hostRoot, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	executable := writeMappedExecutable(t, execRoot, "emit", "printf 'arg=%s\\n' \"$1\"\n")

	guardian := GuardianFunc(func(_ context.Context, request GuardianRequest) (GuardianDecision, error) {
		if request.Kind == "command" {
			return GuardianDecision{Allowed: true, DecidedBy: "bot-owner"}, nil
		}
		if request.Subject == "/host/guard.txt" {
			return GuardianDecision{Allowed: true, DecidedBy: "bot-owner"}, nil
		}
		return GuardianDecision{Allowed: false, Reason: "no"}, nil
	})
	service, _ := newHostCommandService(t, hostRoot, execRoot, nil, guardian)
	caller := testCaller(uuid.New())
	def := hostCommandSandbox(caller.TenantID, hostRoot,
		CommandRule{Mode: ModeAllow, Name: "emit", Executable: executable, Alias: "say"})
	def.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeDeny, Path: "/host/secret.txt"},
		{Mode: ModeGuardian, Path: "/host/guard.txt"},
	}}
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// Denied file rule: the host process does not start.
	result, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "emit /host/secret.txt"})
	if CodeOf(err) != CodeDenied || !containsDenial(result.Denials, DenialFileRule) {
		t.Fatalf("denied path: err=%v result=%+v", err, result)
	}
	if strings.Contains(result.Stdout, "arg=") {
		t.Fatalf("denied path still ran the host process: %q", result.Stdout)
	}
	// Absolute host path: outside every device, refused before exec.
	result, err = service.Run(context.Background(), caller, created.Name, RunRequest{Command: "emit /etc/passwd"})
	if CodeOf(err) != CodeDenied || !containsDenial(result.Denials, DenialOutsideMounts) {
		t.Fatalf("outside path: err=%v result=%+v", err, result)
	}
	// Guardian file rule: an allow decision lets the host command run.
	result, err = service.Run(context.Background(), caller, created.Name, RunRequest{Command: "emit /host/guard.txt"})
	if err != nil {
		t.Fatalf("guardian allow: %v result=%+v", err, result)
	}
	if !strings.Contains(result.Stdout, "arg=") || !strings.Contains(result.Stdout, "guard.txt") {
		t.Fatalf("guardian allow stdout = %q", result.Stdout)
	}
	// Alias maps to the same host command identity.
	result, err = service.Run(context.Background(), caller, created.Name, RunRequest{Command: "say /host/open.txt"})
	if err != nil {
		t.Fatalf("alias run: %v result=%+v", err, result)
	}
	if !strings.Contains(result.Stdout, "open.txt") {
		t.Fatalf("alias stdout = %q", result.Stdout)
	}
}

func TestRootSandboxDerivesMappingsAndRefusesIncompleteDeployment(t *testing.T) {
	hostRoot := t.TempDir()
	execRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(hostRoot, "data.txt"), []byte("host-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeMappedExecutable(t, execRoot, "emit", "printf 'ok:%s\\n' \"$1\"\n")
	service, _ := newHostCommandService(t, hostRoot, execRoot, []string{"emit"}, nil)
	caller := testCaller(uuid.New())
	created, err := service.Create(context.Background(), caller, Definition{Name: "root", Kind: KindRoot})
	if err != nil {
		t.Fatalf("create root: %v", err)
	}
	if len(created.Mounts) != 1 || created.Mounts[0].Point != "/host" || !created.Mounts[0].ReadOnly {
		t.Fatalf("root mounts = %+v", created.Mounts)
	}
	if created.Files.Default != ModeAllow || created.Commands.Default != ModeDeny || len(created.Commands.Rules) != 1 {
		t.Fatalf("root policy = files %+v commands %+v", created.Files, created.Commands)
	}
	if created.Commands.Rules[0].Name != "emit" || created.Commands.Rules[0].Executable == "" {
		t.Fatalf("root command rule = %+v", created.Commands.Rules[0])
	}
	result, err := service.Run(context.Background(), caller, "root", RunRequest{Command: "emit /host/data.txt"})
	if err != nil || !strings.Contains(result.Stdout, "ok:") {
		t.Fatalf("root run: err=%v result=%+v", err, result)
	}

	// A deployment with no host roots cannot create a root sandbox.
	noHosts, _ := newHostCommandService(t, hostRoot, execRoot, []string{"emit"}, nil)
	noHosts.catalog.HostRoots = nil
	if _, err := noHosts.Create(context.Background(), caller, Definition{Name: "root", Kind: KindRoot}); CodeOf(err) != CodeHostRootDenied {
		t.Fatalf("root without host roots = %v, want %v", err, CodeHostRootDenied)
	}
	// A deployment with no host commands cannot create a root sandbox.
	noCommands, _ := newHostCommandService(t, hostRoot, execRoot, nil, nil)
	if _, err := noCommands.Create(context.Background(), caller, Definition{Name: "root", Kind: KindRoot}); CodeOf(err) != CodeHostCommandDenied {
		t.Fatalf("root without host commands = %v, want %v", err, CodeHostCommandDenied)
	}
	// Caller-supplied mounts/rules on a root sandbox are refused.
	def := Definition{Name: "root", Kind: KindRoot, Mounts: []Mount{{Point: "/host", HostPath: hostRoot, ReadOnly: true}}}
	if _, err := service.Create(context.Background(), caller, def); CodeOf(err) != CodeInvalid {
		t.Fatalf("root with supplied mounts = %v, want invalid", err)
	}
}
