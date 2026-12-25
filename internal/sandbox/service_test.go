package sandbox

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/bashbridge"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newTestService(t *testing.T, hostRoot string, guardian Guardian) *Service {
	t.Helper()
	catalog, err := NewCatalog([]string{hostRoot}, nil, bashbridge.DefaultCommandNames())
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	service, err := NewService(ServiceOptions{
		Catalog:  catalog,
		Guardian: guardian,
		Logger:   discardLogger(),
	})
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	return service
}

func testCaller(tenant uuid.UUID) Caller {
	return Caller{TenantID: tenant, AccountID: uuid.New(), BotID: "bot-owner"}
}

func hostSandbox(tenant uuid.UUID, hostRoot string, commands ...string) Definition {
	rules := make([]CommandRule, 0, len(commands))
	for _, name := range commands {
		rules = append(rules, CommandRule{Mode: ModeAllow, Name: name})
	}
	return Definition{
		Name: "host-files",
		Kind: KindHost,
		Owner: Owner{
			TenantID: tenant,
		},
		Mounts: []Mount{{Point: "/host", HostPath: hostRoot, ReadOnly: true}},
		Commands: CommandPolicy{
			Default: ModeDeny,
			Rules:   rules,
		},
	}
}

func createHostSandbox(t *testing.T, service *Service, caller Caller, hostRoot string, commands ...string) Definition {
	t.Helper()
	created, err := service.Create(context.Background(), caller, hostSandbox(caller.TenantID, hostRoot, commands...))
	if err != nil {
		t.Fatalf("create sandbox: %v", err)
	}
	return created
}

// TestReadOnlyHostSandboxRunsCat is the acceptance test: a read-only sandbox
// mapping a temp host dir with ls/cat allowed returns file content.
func TestReadOnlyHostSandboxRunsCat(t *testing.T) {
	requireHostDevices(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.txt"), []byte("sandbox-content"), 0o644); err != nil {
		t.Fatal(err)
	}
	service := newTestService(t, dir, nil)
	caller := testCaller(uuid.New())
	def := createHostSandbox(t, service, caller, dir, "ls", "cat")

	result, err := service.Run(context.Background(), caller, def.Name, RunRequest{Command: "cat /host/x.txt"})
	if err != nil {
		t.Fatalf("run: %v (result=%+v)", err, result)
	}
	if result.ExitCode != 0 {
		t.Fatalf("exit = %d, stderr=%q", result.ExitCode, result.Stderr)
	}
	if !strings.Contains(result.Stdout, "sandbox-content") {
		t.Fatalf("stdout = %q, want the host file content", result.Stdout)
	}
	if len(result.Denials) != 0 {
		t.Fatalf("denials = %+v, want none", result.Denials)
	}
}

// TestReadOnlySandboxDeniesRemove: an allowlisted rm still cannot write the
// read-only device; the denial is typed and the host file is unchanged.
func TestReadOnlySandboxDeniesRemove(t *testing.T) {
	requireHostDevices(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "x.txt")
	if err := os.WriteFile(target, []byte("keep-me"), 0o644); err != nil {
		t.Fatal(err)
	}
	service := newTestService(t, dir, nil)
	caller := testCaller(uuid.New())
	def := createHostSandbox(t, service, caller, dir, "ls", "cat", "rm")

	result, err := service.Run(context.Background(), caller, def.Name, RunRequest{Command: "rm /host/x.txt"})
	if err == nil {
		t.Fatalf("rm on a read-only device succeeded (result=%+v)", result)
	}
	if code := CodeOf(err); code != CodeDenied {
		t.Fatalf("code = %q, want %q (err=%v)", code, CodeDenied, err)
	}
	if !containsDenial(result.Denials, DenialReadOnlyMount) && !containsDenial(result.Denials, DenialFileRule) {
		t.Fatalf("denials = %+v, want a read-only/file denial", result.Denials)
	}
	if _, statErr := os.Stat(target); statErr != nil {
		t.Fatalf("host file was removed: %v", statErr)
	}
}

// TestSandboxRunDoesNotMountTheWorkspace pins the boundary: /workspace inside a
// sandbox run is a throwaway scratch, never the Bot workspace.
func TestSandboxRunDoesNotMountTheWorkspace(t *testing.T) {
	requireHostDevices(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.txt"), []byte("host-content"), 0o644); err != nil {
		t.Fatal(err)
	}
	service := newTestService(t, dir, nil)
	caller := testCaller(uuid.New())
	def := hostSandbox(caller.TenantID, dir, "cat")
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	// A run reads /workspace as an empty scratch: nothing is mounted there.
	result, runErr := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "cat /host/x.txt > /workspace/scratch.txt"})
	if runErr != nil {
		t.Fatalf("scratch write: %v (result=%+v)", runErr, result)
	}
	// A later run starts from a fresh scratch: the write did not survive.
	second, runErr := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "cat /workspace/scratch.txt"})
	if runErr != nil {
		t.Fatalf("second run: %v (result=%+v)", runErr, second)
	}
	if second.ExitCode == 0 {
		t.Fatalf("the scratch survived a run: %q", second.Stdout)
	}
	if strings.Contains(second.Stdout, "host-content") {
		t.Fatalf("workspace content leaked across runs: %q", second.Stdout)
	}
}

// TestCommandOutsideAllowlistDenied: the command view is the allowlist.
func TestCommandOutsideAllowlistDenied(t *testing.T) {
	requireHostDevices(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	service := newTestService(t, dir, nil)
	caller := testCaller(uuid.New())
	def := createHostSandbox(t, service, caller, dir, "cat")

	// grep is outside the view and must not run, even when the script continues.
	result, err := service.Run(context.Background(), caller, def.Name, RunRequest{Command: "grep x /host/x.txt; echo done"})
	if err == nil {
		t.Fatalf("a command outside the allowlist was accepted (result=%+v)", result)
	}
	if code := CodeOf(err); code != CodeDenied {
		t.Fatalf("code = %q, want %q (err=%v)", code, CodeDenied, err)
	}
	if !containsDenial(result.Denials, DenialCommandNotInView) {
		t.Fatalf("denials = %+v, want command_not_in_view", result.Denials)
	}
	if strings.Contains(result.Stdout, "x") && strings.Contains(result.Stdout, "grep") {
		t.Fatalf("grep output leaked: %q", result.Stdout)
	}
}

// TestPathOutsideTheMountDenied: /etc/passwd is not part of any device.
func TestPathOutsideTheMountDenied(t *testing.T) {
	requireHostDevices(t)
	dir := t.TempDir()
	service := newTestService(t, dir, nil)
	caller := testCaller(uuid.New())
	def := createHostSandbox(t, service, caller, dir, "cat")

	result, err := service.Run(context.Background(), caller, def.Name, RunRequest{Command: "cat /etc/passwd"})
	if err == nil {
		t.Fatalf("a path outside the mount was accepted (result=%+v)", result)
	}
	if code := CodeOf(err); code != CodeDenied {
		t.Fatalf("code = %q, want %q (err=%v)", code, CodeDenied, err)
	}
	if !containsDenial(result.Denials, DenialOutsideMounts) {
		t.Fatalf("denials = %+v, want outside_sandbox_mounts", result.Denials)
	}
	if strings.Contains(result.Stdout, "root:") {
		t.Fatalf("host content leaked: %q", result.Stdout)
	}
}

// TestGuardianTimeoutDenies: an intercepted command that receives no decision
// is denied at the deadline and does not execute.
func TestGuardianTimeoutDenies(t *testing.T) {
	requireHostDevices(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.txt"), []byte("guarded"), 0o644); err != nil {
		t.Fatal(err)
	}
	guardian := GuardianFunc(func(ctx context.Context, _ GuardianRequest) (GuardianDecision, error) {
		<-ctx.Done()
		return GuardianDecision{}, ctx.Err()
	})
	service := newTestService(t, dir, guardian)
	caller := testCaller(uuid.New())
	def := hostSandbox(caller.TenantID, dir)
	def.GuardianTimeoutMS = 100
	def.Commands.Rules = []CommandRule{{Mode: ModeGuardian, Name: "cat"}}
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	result, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "cat /host/x.txt"})
	if err == nil {
		t.Fatalf("guardian timeout was accepted (result=%+v)", result)
	}
	if !containsDenial(result.Denials, DenialGuardianTimeout) {
		t.Fatalf("denials = %+v, want guardian_timeout", result.Denials)
	}
	if strings.Contains(result.Stdout, "guarded") {
		t.Fatalf("guarded content leaked: %q", result.Stdout)
	}
}

// TestGuardianJustInTimeAllowIsNotDiscardedAsTimeout: the runner must honor a
// guardian answer that returns with a nil error even when its own deadline
// context has just fired. The transport may have consumed an answer that won
// the broker key before Expire; mapping that answer to guardian_timeout solely
// from ctx.Err() would contradict the durable row.
func TestGuardianJustInTimeAllowIsNotDiscardedAsTimeout(t *testing.T) {
	requireHostDevices(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.txt"), []byte("guarded"), 0o644); err != nil {
		t.Fatal(err)
	}
	guardian := GuardianFunc(func(ctx context.Context, _ GuardianRequest) (GuardianDecision, error) {
		<-ctx.Done()
		return GuardianDecision{Allowed: true, DecidedBy: "owner"}, nil
	})
	service := newTestService(t, dir, guardian)
	caller := testCaller(uuid.New())
	def := hostSandbox(caller.TenantID, dir)
	def.GuardianTimeoutMS = 50
	def.Commands.Rules = []CommandRule{{Mode: ModeGuardian, Name: "cat"}}
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	result, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "cat /host/x.txt"})
	if err != nil {
		t.Fatalf("just-in-time answer was denied: %v (result=%+v)", err, result)
	}
	if !strings.Contains(result.Stdout, "guarded") {
		t.Fatalf("stdout = %q, want the guarded content", result.Stdout)
	}
	if len(result.Denials) != 0 {
		t.Fatalf("denials = %+v, want none", result.Denials)
	}
}

// TestGuardianUnavailableDenies: no transport wired is a denial, not a bypass.
func TestGuardianUnavailableDenies(t *testing.T) {
	requireHostDevices(t)
	dir := t.TempDir()
	service := newTestService(t, dir, nil)
	caller := testCaller(uuid.New())
	def := hostSandbox(caller.TenantID, dir)
	def.Commands.Rules = []CommandRule{{Mode: ModeGuardian, Name: "ls"}}
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	result, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "ls /host"})
	if err == nil {
		t.Fatalf("an unwired guardian was accepted (result=%+v)", result)
	}
	if !containsDenial(result.Denials, DenialGuardianUnavailable) {
		t.Fatalf("denials = %+v, want guardian_unavailable", result.Denials)
	}
}

// TestQuotaCommandBytes refuses an oversized script before execution.
func TestQuotaCommandBytes(t *testing.T) {
	dir := t.TempDir()
	service := newTestService(t, dir, nil)
	caller := testCaller(uuid.New())
	def := hostSandbox(caller.TenantID, dir, "cat")
	def.Quota.MaxCommandBytes = 8
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	_, err = service.Run(context.Background(), caller, created.Name, RunRequest{Command: "cat /host/averylongname.txt"})
	if code := CodeOf(err); code != CodeQuotaExceeded {
		t.Fatalf("code = %q, want %q (err=%v)", code, CodeQuotaExceeded, err)
	}
}

// TestQuotaConcurrency refuses a second run while the first holds the only slot.
func TestQuotaConcurrency(t *testing.T) {
	requireHostDevices(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.txt"), []byte("content"), 0o644); err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	guardian := GuardianFunc(func(ctx context.Context, _ GuardianRequest) (GuardianDecision, error) {
		select {
		case entered <- struct{}{}:
		default:
		}
		select {
		case <-release:
			return GuardianDecision{Allowed: true}, nil
		case <-ctx.Done():
			return GuardianDecision{}, ctx.Err()
		}
	})
	service := newTestService(t, dir, guardian)
	caller := testCaller(uuid.New())
	def := hostSandbox(caller.TenantID, dir)
	def.GuardianTimeoutMS = 10000
	def.Commands.Rules = []CommandRule{{Mode: ModeGuardian, Name: "cat"}}
	def.Quota.MaxConcurrency = 1
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		_, runErr := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "cat /host/x.txt"})
		done <- runErr
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the first run never reached the guardian")
	}
	_, err = service.Run(context.Background(), caller, created.Name, RunRequest{Command: "cat /host/x.txt"})
	if code := CodeOf(err); code != CodeQuotaExceeded {
		t.Fatalf("second run code = %q, want %q (err=%v)", code, CodeQuotaExceeded, err)
	}
	close(release)
	select {
	case runErr := <-done:
		if runErr != nil {
			t.Fatalf("first run failed: %v", runErr)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the first run did not finish")
	}
}

// TestCreateRefusesUnsafeDefinitions pins the boundary validation.
func TestCreateRefusesUnsafeDefinitions(t *testing.T) {
	allowedRoot := t.TempDir()
	otherRoot := t.TempDir()
	service := newTestService(t, allowedRoot, nil)
	caller := testCaller(uuid.New())

	cases := map[string]Definition{
		"host root": func() Definition {
			def := hostSandbox(caller.TenantID, "/")
			return def
		}(),
		"outside allowlist": hostSandbox(caller.TenantID, otherRoot),
		"workspace mount": func() Definition {
			def := hostSandbox(caller.TenantID, allowedRoot)
			def.Mounts = []Mount{{Point: "/workspace", HostPath: allowedRoot, ReadOnly: true}}
			return def
		}(),
		"reserved root name": func() Definition {
			def := hostSandbox(caller.TenantID, allowedRoot)
			def.Name = "root"
			return def
		}(),
		"writable device": func() Definition {
			def := hostSandbox(caller.TenantID, allowedRoot)
			def.Mounts = []Mount{{Point: "/host", HostPath: allowedRoot}}
			return def
		}(),
		"virtual with mounts": func() Definition {
			def := hostSandbox(caller.TenantID, allowedRoot)
			def.Kind = KindVirtual
			return def
		}(),
		"unknown command": func() Definition {
			def := hostSandbox(caller.TenantID, allowedRoot)
			def.Commands.Rules = []CommandRule{{Mode: ModeAllow, Name: "definitely-not-a-command"}}
			return def
		}(),
		"alias bypassing deny": func() Definition {
			def := hostSandbox(caller.TenantID, allowedRoot)
			def.Files.Rules = []FileRule{
				{Mode: ModeAllow, Path: "/host/docs", Alias: "/docs"},
				{Mode: ModeDeny, Path: "/host/docs/secret"},
			}
			return def
		}(),
		"reserved env": func() Definition {
			def := hostSandbox(caller.TenantID, allowedRoot)
			def.Env = map[string]string{"PATH": "/host/bin"}
			return def
		}(),
	}
	for name, def := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := service.Create(context.Background(), caller, def); err == nil {
				t.Fatalf("unsafe definition was accepted: %+v", def)
			}
		})
	}
}

// TestOwnerEnforced: another Bot in the tenant cannot run or mutate the sandbox.
func TestOwnerEnforced(t *testing.T) {
	dir := t.TempDir()
	service := newTestService(t, dir, nil)
	owner := testCaller(uuid.New())
	created := createHostSandbox(t, service, owner, dir, "ls")
	other := Caller{TenantID: owner.TenantID, AccountID: uuid.New(), BotID: "bot-other"}
	if _, err := service.Run(context.Background(), other, created.Name, RunRequest{Command: "ls /host"}); CodeOf(err) != CodeNotOwner {
		t.Fatalf("run by another bot = %v, want not_owner", err)
	}
	def := hostSandbox(owner.TenantID, dir, "ls")
	if _, err := service.Update(context.Background(), other, created.Name, UpdateRequest{Definition: def}); CodeOf(err) != CodeNotOwner {
		t.Fatalf("update by another bot = %v, want not_owner", err)
	}
	if err := service.Delete(context.Background(), other, created.Name); CodeOf(err) != CodeNotOwner {
		t.Fatalf("delete by another bot = %v, want not_owner", err)
	}
	// A foreign tenant sees not_found, not not_owner.
	foreign := Caller{TenantID: uuid.New(), AccountID: uuid.New(), BotID: "bot-foreign"}
	if _, err := service.Run(context.Background(), foreign, created.Name, RunRequest{Command: "ls /host"}); CodeOf(err) != CodeNotFound {
		t.Fatalf("foreign tenant run = %v, want not_found", err)
	}
}

// TestListHidesEnvValues: the list projection carries ENV names, never values.
func TestListHidesEnvValues(t *testing.T) {
	dir := t.TempDir()
	service := newTestService(t, dir, nil)
	caller := testCaller(uuid.New())
	def := hostSandbox(caller.TenantID, dir, "ls")
	def.Env = map[string]string{"LANG": "C.UTF-8"}
	if _, err := service.Create(context.Background(), caller, def); err != nil {
		t.Fatalf("create: %v", err)
	}
	summaries, err := service.List(context.Background(), caller.TenantID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(summaries) != 1 || len(summaries[0].EnvKeys) != 1 || summaries[0].EnvKeys[0] != "LANG" {
		t.Fatalf("summaries = %+v", summaries)
	}
	if summaries[0].Owner.BotID != caller.BotID {
		t.Fatalf("owner = %+v", summaries[0].Owner)
	}
}

// TestFileAlias: an allow rule's alias is a readable second mount.
func TestFileAlias(t *testing.T) {
	requireHostDevices(t)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "readme.md"), []byte("alias-content"), 0o644); err != nil {
		t.Fatal(err)
	}
	service := newTestService(t, dir, nil)
	caller := testCaller(uuid.New())
	def := hostSandbox(caller.TenantID, dir, "cat")
	def.Files.Rules = []FileRule{{Mode: ModeAllow, Path: "/host/docs", Alias: "/docs"}}
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	result, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "cat /docs/readme.md"})
	if err != nil {
		t.Fatalf("alias run: %v (result=%+v)", err, result)
	}
	if !strings.Contains(result.Stdout, "alias-content") {
		t.Fatalf("alias stdout = %q", result.Stdout)
	}
}

// TestFileAliasWithDenyDefault is the run-path regression: the policy used to
// receive the alias-expanded mount set, so aliasSourceFor treated the alias
// mount as declared and skipped alias→source translation. A valid
// files.default=deny + allow-alias rule then denied the read. The evaluator
// must translate through the alias and apply the source allow rule.
func TestFileAliasWithDenyDefault(t *testing.T) {
	requireHostDevices(t)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "readme.md"), []byte("alias-content"), 0o644); err != nil {
		t.Fatal(err)
	}
	service := newTestService(t, dir, nil)
	caller := testCaller(uuid.New())
	def := hostSandbox(caller.TenantID, dir, "cat")
	def.Files = FilePolicy{Default: ModeDeny, Rules: []FileRule{
		{Mode: ModeAllow, Path: "/host/docs", Alias: "/docs"},
	}}
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	result, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "cat /docs/readme.md"})
	if err != nil {
		t.Fatalf("alias run with files.default=deny: %v (result=%+v)", err, result)
	}
	if !strings.Contains(result.Stdout, "alias-content") {
		t.Fatalf("alias stdout = %q", result.Stdout)
	}
	if len(result.Denials) != 0 {
		t.Fatalf("denials = %+v, want none", result.Denials)
	}
}

func containsDenial(denials []Denial, code string) bool {
	for _, denial := range denials {
		if denial.Code == code {
			return true
		}
	}
	return false
}

var _ = errors.Is
