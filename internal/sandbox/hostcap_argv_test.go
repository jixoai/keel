package sandbox

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/bashbridge"
)

func TestHostCommandRelativeAndAttachedPathBypassesAreDenied(t *testing.T) {
	requireHostCommands(t)
	hostRoot := t.TempDir()
	execRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(hostRoot, "secret.txt"), []byte("SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	reader := writeMappedExecutable(t, execRoot, "reader", `printf 'arg=%s\n' "$1"
`)
	service, _ := newHostCommandService(t, hostRoot, execRoot, nil, nil)
	caller := testCaller(uuid.New())
	def := hostCommandSandbox(caller.TenantID, hostRoot,
		CommandRule{Mode: ModeAllow, Name: "reader", Executable: reader})
	def.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeDeny, Path: "/host/secret.txt"},
	}}
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// Bare relative name: it must be resolved against cwd, checked, and denied.
	result, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "reader secret.txt"})
	if CodeOf(err) != CodeDenied || !containsDenial(result.Denials, DenialFileRule) {
		t.Fatalf("bare relative deny: err=%v result=%+v", err, result)
	}
	if strings.Contains(result.Stdout, "arg=") {
		t.Fatalf("bare relative path reached the host process: %q", result.Stdout)
	}

	// Repeating the path must not let a later occurrence bypass the check for
	// the first one.
	result, err = service.Run(context.Background(), caller, created.Name, RunRequest{Command: "reader secret.txt secret.txt"})
	if CodeOf(err) != CodeDenied || !containsDenial(result.Denials, DenialFileRule) {
		t.Fatalf("repeated relative deny: err=%v result=%+v", err, result)
	}
	if strings.Contains(result.Stdout, "arg=") {
		t.Fatalf("repeated relative path reached the host process: %q", result.Stdout)
	}

	// Attached relative path-like values must be checked even when they do not
	// exist. These are the exact traversal/attachment reproductions.
	for _, command := range []string{
		"reader -fd/../../outside.txt",
		"reader -fzzz/../../../outside.txt",
		"reader -Ietc/passwd",
	} {
		result, err = service.Run(context.Background(), caller, created.Name, RunRequest{Command: command})
		if CodeOf(err) != CodeDenied {
			t.Fatalf("attached relative path %q: err=%v result=%+v", command, err, result)
		}
		if strings.Contains(result.Stdout, "arg=") {
			t.Fatalf("attached relative path reached the host process: %q", result.Stdout)
		}
	}

	// The same path as an attached short-option value and a long flag value.
	for _, command := range []string{"reader -f/etc/passwd", "reader --file=/etc/passwd"} {
		result, err = service.Run(context.Background(), caller, created.Name, RunRequest{Command: command})
		if CodeOf(err) != CodeDenied || !containsDenial(result.Denials, DenialOutsideMounts) {
			t.Fatalf("attached/long option %q: err=%v result=%+v", command, err, result)
		}
		if strings.Contains(result.Stdout, "arg=") {
			t.Fatalf("option path reached the host process: %q", result.Stdout)
		}
	}

	// A traversal outside the mount must be cleaned and refused, not handed to
	// the host process as a relative string.
	custom := defectiveMountSandbox(t, caller.TenantID, hostRoot, reader)
	created, err = service.Create(context.Background(), caller, custom)
	if err != nil {
		t.Fatalf("create traversal sandbox: %v", err)
	}
	result, err = service.Run(context.Background(), caller, created.Name, RunRequest{Command: "reader d/../../../outside.txt"})
	if CodeOf(err) != CodeDenied || !containsDenial(result.Denials, DenialOutsideMounts) {
		t.Fatalf("traversal: err=%v result=%+v", err, result)
	}
	if strings.Contains(result.Stdout, "arg=") {
		t.Fatalf("traversal reached the host process: %q", result.Stdout)
	}
}

func defectiveMountSandbox(t *testing.T, tenant uuid.UUID, hostRoot, reader string) Definition {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(hostRoot, "d"), 0o755); err != nil {
		t.Fatal(err)
	}
	return Definition{
		Name:   "traversal",
		Kind:   KindHost,
		Owner:  Owner{TenantID: tenant, BotID: "bot-owner"},
		Mounts: []Mount{{Point: "/sub", HostPath: hostRoot, ReadOnly: true}},
		Commands: CommandPolicy{Default: ModeDeny, Rules: []CommandRule{
			{Mode: ModeAllow, Name: "reader", Executable: reader},
		}},
	}
}

func TestHostCommandAllowedRelativePathIsTranslated(t *testing.T) {
	requireHostCommands(t)
	hostRoot := t.TempDir()
	execRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(hostRoot, "open.txt"), []byte("OPEN"), 0o644); err != nil {
		t.Fatal(err)
	}
	reader := writeMappedExecutable(t, execRoot, "reader", `printf 'arg=%s\n' "$1"
`)
	service, _ := newHostCommandService(t, hostRoot, execRoot, nil, nil)
	caller := testCaller(uuid.New())
	def := hostCommandSandbox(caller.TenantID, hostRoot,
		CommandRule{Mode: ModeAllow, Name: "reader", Executable: reader})
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	result, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "reader open.txt"})
	if err != nil {
		t.Fatalf("run: %v result=%+v", err, result)
	}
	if !strings.Contains(result.Stdout, "arg=") || !strings.Contains(result.Stdout, "open.txt") {
		t.Fatalf("stdout = %q, want translated host path", result.Stdout)
	}
	if strings.Contains(result.Stdout, "arg=/host/") || strings.Contains(result.Stdout, "arg=open.txt") {
		t.Fatalf("stdout kept the sandbox/relative path: %q", result.Stdout)
	}
}

func TestHostCommandLeavesPureFlagsNumbersAndOptionListsAlone(t *testing.T) {
	requireHostCommands(t)
	hostRoot := t.TempDir()
	execRoot := t.TempDir()
	printer := writeMappedExecutable(t, execRoot, "printer", `printf 'args'; for a in "$@"; do printf '|%s' "$a"; done; printf '\n'
`)
	service, _ := newHostCommandService(t, hostRoot, execRoot, nil, nil)
	caller := testCaller(uuid.New())
	def := hostCommandSandbox(caller.TenantID, hostRoot,
		CommandRule{Mode: ModeAllow, Name: "printer", Executable: printer})
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	result, err := service.Run(context.Background(), caller, created.Name,
		RunRequest{Command: "printer -n 42 --verbose -Wl,-z,now"})
	if err != nil {
		t.Fatalf("run: %v result=%+v", err, result)
	}
	want := "args|-n|42|--verbose|-Wl,-z,now\n"
	if result.Stdout != want {
		t.Fatalf("stdout = %q, want %q", result.Stdout, want)
	}
	// The "--" terminator is preserved, while the operand after it is still
	// resolved through the sandbox view and translated.
	result, err = service.Run(context.Background(), caller, created.Name, RunRequest{Command: "printer -- open.txt"})
	if err != nil {
		t.Fatalf("dashdash run: %v result=%+v", err, result)
	}
	if !strings.Contains(result.Stdout, "|--|") || !strings.Contains(result.Stdout, "open.txt") {
		t.Fatalf("dashdash stdout = %q", result.Stdout)
	}
	if strings.Contains(result.Stdout, "|open.txt") || strings.Contains(result.Stdout, "|/host/") {
		t.Fatalf("dashdash operand was not translated: %q", result.Stdout)
	}
}

func TestHostCommandNumericArgsAreCheckedWhenTheyNameFiles(t *testing.T) {
	requireHostCommands(t)
	hostRoot := t.TempDir()
	execRoot := t.TempDir()
	for _, name := range []string{"123", "1.5", "42"} {
		if err := os.WriteFile(filepath.Join(hostRoot, name), []byte("SECRET"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	reader := writeMappedExecutable(t, execRoot, "reader", `printf 'arg=%s\n' "$1"
`)
	service, _ := newHostCommandService(t, hostRoot, execRoot, nil, nil)
	caller := testCaller(uuid.New())
	def := hostCommandSandbox(caller.TenantID, hostRoot,
		CommandRule{Mode: ModeAllow, Name: "reader", Executable: reader})
	def.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeDeny, Path: "/host/123"},
		{Mode: ModeDeny, Path: "/host/1.5"},
		{Mode: ModeDeny, Path: "/host/42"},
	}}
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// A numeric token is a path when a same-named cwd file exists, including
	// attached and long-option forms and operands after "--".
	for _, command := range []string{
		"reader 123",
		"reader -f123",
		"reader --file=123",
		"reader 1.5",
		"reader 42",
		"reader -- 42",
	} {
		result, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: command})
		if CodeOf(err) != CodeDenied || !containsDenial(result.Denials, DenialFileRule) {
			t.Fatalf("numeric path %q: err=%v result=%+v", command, err, result)
		}
		if strings.Contains(result.Stdout, "arg=") {
			t.Fatalf("numeric path reached the host process: %q", result.Stdout)
		}
	}

	// Without a matching file the same shape stays a plain number argument.
	result, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: "reader 7"})
	if err != nil {
		t.Fatalf("numeric non-path run: %v result=%+v", err, result)
	}
	if !strings.Contains(result.Stdout, "arg=7") {
		t.Fatalf("numeric non-path stdout = %q", result.Stdout)
	}
}

func TestHostCommandCommaAndBundledPathsAreChecked(t *testing.T) {
	requireHostCommands(t)
	hostRoot := t.TempDir()
	execRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(hostRoot, "secret.txt"), []byte("SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	reader := writeMappedExecutable(t, execRoot, "reader", `printf 'arg=%s\n' "$1"
`)
	service, _ := newHostCommandService(t, hostRoot, execRoot, nil, nil)
	caller := testCaller(uuid.New())
	def := hostCommandSandbox(caller.TenantID, hostRoot,
		CommandRule{Mode: ModeAllow, Name: "reader", Executable: reader})
	def.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeDeny, Path: "/host/secret.txt"},
	}}
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// Comma heuristics and bundled short options must not hide a denied path.
	for _, command := range []string{
		"reader -fsecret.txt,extra",
		"reader -xfsecret.txt",
		"reader -f/host/secret.txt,extra",
		"reader --file=/host/secret.txt,extra",
		"reader -Wl,-rpath,/host/secret.txt",
	} {
		result, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: command})
		if CodeOf(err) != CodeDenied || len(result.Denials) == 0 {
			t.Fatalf("comma/bundled path %q: err=%v result=%+v", command, err, result)
		}
		if strings.Contains(result.Stdout, "arg=") {
			t.Fatalf("comma/bundled path reached the host process: %q", result.Stdout)
		}
	}
}

func TestHostCommandCommaFullValueIsChecked(t *testing.T) {
	requireHostCommands(t)
	hostRoot := t.TempDir()
	execRoot := t.TempDir()
	for _, name := range []string{"secret", "secret,foo"} {
		if err := os.WriteFile(filepath.Join(hostRoot, name), []byte("SECRET"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	reader := writeMappedExecutable(t, execRoot, "reader", `printf 'arg=%s\n' "$1"
`)
	service, _ := newHostCommandService(t, hostRoot, execRoot, nil, nil)
	caller := testCaller(uuid.New())
	def := hostCommandSandbox(caller.TenantID, hostRoot,
		CommandRule{Mode: ModeAllow, Name: "reader", Executable: reader})
	def.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeDeny, Path: "/host/secret,foo"},
	}}
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	// The complete comma-bearing value exists but is denied. Segment-only
	// checking would translate `secret` and reconstruct the denied path.
	for _, command := range []string{
		"reader -fsecret,foo",
		"reader --file=secret,foo",
		"reader -f=secret,foo",
	} {
		result, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: command})
		if CodeOf(err) != CodeDenied || !containsDenial(result.Denials, DenialFileRule) {
			t.Fatalf("full comma value %q: err=%v result=%+v", command, err, result)
		}
		if strings.Contains(result.Stdout, "arg=") {
			t.Fatalf("full comma value reached the host process: %q", result.Stdout)
		}
	}
}

func TestHostCommandLeadingDashAttachedPathsAreChecked(t *testing.T) {
	requireHostCommands(t)
	hostRoot := t.TempDir()
	execRoot := t.TempDir()
	for _, name := range []string{"secret", "-secret"} {
		if err := os.WriteFile(filepath.Join(hostRoot, name), []byte("SECRET"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	reader := writeMappedExecutable(t, execRoot, "reader", `printf 'arg=%s\n' "$1"
`)
	service, _ := newHostCommandService(t, hostRoot, execRoot, nil, nil)
	caller := testCaller(uuid.New())
	def := hostCommandSandbox(caller.TenantID, hostRoot,
		CommandRule{Mode: ModeAllow, Name: "reader", Executable: reader})
	def.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeDeny, Path: "/host/secret"},
		{Mode: ModeDeny, Path: "/host/-secret"},
	}}
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	// A leading dash must not turn a denied file into an unchecked option
	// segment or bundled suffix. `-xfsecret` specifically exercises the bundle
	// suffix scan without a path-like first value.
	for _, command := range []string{
		"reader -xfsecret",
		"reader -f-secret,extra",
		"reader -xf-secret",
		"reader -xvf-secret",
		"reader -xf-secret,extra",
		"reader -xfsecret,extra",
	} {
		result, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: command})
		if CodeOf(err) != CodeDenied || len(result.Denials) == 0 {
			t.Fatalf("leading-dash path %q: err=%v result=%+v", command, err, result)
		}
		if strings.Contains(result.Stdout, "arg=") {
			t.Fatalf("leading-dash path reached the host process: %q", result.Stdout)
		}
	}
}

func TestHostCommandCwdWhitespaceIsNormalizedBeforeTranslation(t *testing.T) {
	requireHostCommands(t)
	hostRoot := t.TempDir()
	execRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(hostRoot, "secret.txt"), []byte("SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	// `/host/ ` must be a real virtual directory for gbash's cd to succeed; the
	// host process cwd is then trimmed to /host.
	if err := os.Mkdir(filepath.Join(hostRoot, " "), 0o755); err != nil {
		t.Fatal(err)
	}
	reader := writeMappedExecutable(t, execRoot, "reader", `printf 'arg=%s\n' "$1"
`)
	service, _ := newHostCommandService(t, hostRoot, execRoot, nil, nil)
	caller := testCaller(uuid.New())
	def := hostCommandSandbox(caller.TenantID, hostRoot,
		CommandRule{Mode: ModeAllow, Name: "reader", Executable: reader})
	// Blacklist mode keeps the `cd` builtin available, so the test can drive the
	// whitespace cwd through the shell exactly as the reproduction does.
	def.Commands = CommandPolicy{
		Default: ModeAllow, DefaultAllowAcknowledged: true,
		Rules: []CommandRule{{Mode: ModeAllow, Name: "reader", Executable: reader}},
	}
	def.Files = FilePolicy{Default: ModeAllow, Rules: []FileRule{
		{Mode: ModeDeny, Path: "/host/secret.txt"},
	}}
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	// gbash can carry a cwd with surrounding whitespace. Translation and the
	// actual child cwd must use the same normalized value, or a denied relative
	// path is checked under one path and opened under another.
	for _, command := range []string{
		`cd '/host/ ' && reader secret.txt`,
		`cd '/host/ ' && reader ./secret.txt`,
	} {
		result, err := service.Run(context.Background(), caller, created.Name, RunRequest{Command: command})
		if CodeOf(err) != CodeDenied || !containsDenial(result.Denials, DenialFileRule) {
			t.Fatalf("whitespace cwd %q: err=%v result=%+v", command, err, result)
		}
		if strings.Contains(result.Stdout, "arg=") {
			t.Fatalf("whitespace cwd reached the host process: %q", result.Stdout)
		}
	}
}

func TestHostCommandShellMappingIsExplicitAndBashShaped(t *testing.T) {
	requireHostCommands(t)
	hostRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(hostRoot, "secret.txt"), []byte("SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The default root template does not map a shell. An operator may still do
	// so explicitly with the documented trusted-capability boundary; this test
	// pins that it is permitted, not silently defaulted.
	executable := "/bin/sh"
	if _, err := os.Stat(executable); err != nil {
		t.Skipf("no /bin/sh: %v", err)
	}
	catalog, err := NewCatalogWithHost([]string{hostRoot}, nil, []string{"/bin"}, nil, bashbridge.DefaultCommandNames())
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	service, err := NewService(ServiceOptions{Catalog: catalog, Logger: discardLogger()})
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	caller := testCaller(uuid.New())
	def := hostCommandSandbox(caller.TenantID, hostRoot,
		CommandRule{Mode: ModeAllow, Name: "sh", Executable: executable})
	created, err := service.Create(context.Background(), caller, def)
	if err != nil {
		t.Fatalf("explicit shell create: %v", err)
	}
	result, err := service.Run(context.Background(), caller, created.Name,
		RunRequest{Command: `sh -c 'printf shell-ok'`})
	if err != nil {
		t.Fatalf("explicit shell run: %v result=%+v", err, result)
	}
	if !strings.Contains(result.Stdout, "shell-ok") {
		t.Fatalf("shell stdout = %q", result.Stdout)
	}
}
