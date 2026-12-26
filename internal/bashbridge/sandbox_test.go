package bashbridge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	gbfs "github.com/ewhauser/gbash/fs"
)

// memoryWorkspace is a virtual workspace with no host backing. The default
// TempDirWorkspace uses gbash's read-write host backend, which is a stub on
// Windows; a test that only needs a shell (no device) uses this so it can run
// on every platform instead of skipping.
type memoryWorkspace struct{}

func (memoryWorkspace) Mount(context.Context) (Mount, error) {
	return Mount{Point: DefaultMountPoint, FS: gbfs.Memory()}, nil
}

// requireHostDevices skips a test that needs a real host-backed device on a
// platform where gbash's HostFS is a stub (Windows/js). The skip asserts the
// typed unsupported answer first, so a regression that turned "unsupported" into
// an unexplained "invalid" would still fail here instead of skipping silently.
func requireHostDevices(t *testing.T) {
	t.Helper()
	if HostDevicesSupported() {
		return
	}
	if _, err := HostMount("/host", t.TempDir(), 0); !errors.Is(err, ErrHostUnsupported) {
		t.Fatalf("HostMount on an unsupported platform = %v, want ErrHostUnsupported", err)
	}
	t.Skip("host-backed devices are unsupported on this platform (typed unsupported)")
}

// recorderPolicy is a test policy that records denials and optionally denies.
type recorderPolicy struct {
	mu       sync.Mutex
	commands []string
	builtins []string
	paths    []string
	denyPath string
}

func (p *recorderPolicy) AllowCommand(_ context.Context, name string, _ []string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.commands = append(p.commands, name)
	return nil
}

func (p *recorderPolicy) AllowBuiltin(_ context.Context, name string, _ []string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.builtins = append(p.builtins, name)
	return nil
}

func (p *recorderPolicy) AllowPath(_ context.Context, action PathAction, target string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.paths = append(p.paths, string(action)+" "+target)
	if p.denyPath != "" && target == p.denyPath {
		return errors.New("denied by test rule")
	}
	return nil
}

func (p *recorderPolicy) snapshot() (commands, paths []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.commands...), append([]string(nil), p.paths...)
}

func runSandboxSession(t *testing.T, bridge *Bridge, opts SessionOptions, script string) (Result, string, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	session, err := bridge.NewSessionWithOptions(ctx, opts)
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	defer session.Close()
	var stdout, stderr bytes.Buffer
	result, err := session.Run(ctx, RunSpec{Command: script, Stdout: &stdout, Stderr: &stderr})
	if err != nil {
		t.Fatalf("run %q: %v", script, err)
	}
	return result, stdout.String(), stderr.String()
}

// TestHostMountIsAReadOnlyVirtualView pins the host-device seam: a host
// directory is visible through the virtual shell, writes are refused by the
// read-only backend, and the host path itself is unreachable.
func TestHostMountIsAReadOnlyVirtualView(t *testing.T) {
	requireHostDevices(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.txt"), []byte("host-content"), 0o644); err != nil {
		t.Fatal(err)
	}
	host, err := HostMount("/host", dir, 0)
	if err != nil {
		t.Fatalf("host mount: %v", err)
	}
	bridge := New(Config{})
	result, stdout, stderr := runSandboxSession(t, bridge, SessionOptions{
		ExtraMounts:     []ExtraMount{host},
		AllowedCommands: []string{"ls", "cat", "rm"},
		WorkDir:         "/host",
	}, "cat /host/x.txt; echo; ls /host; rm /host/x.txt")
	if result.ExitCode == 0 {
		t.Fatalf("rm on a read-only host mount exited 0 (stdout=%q stderr=%q)", stdout, stderr)
	}
	if !strings.Contains(stdout, "host-content") || !strings.Contains(stdout, "x.txt") {
		t.Fatalf("host mount content not readable: stdout=%q stderr=%q", stdout, stderr)
	}
	// The file must still exist: the write was refused, not redirected.
	if _, err := os.Stat(filepath.Join(dir, "x.txt")); err != nil {
		t.Fatalf("host file was removed: %v", err)
	}
	// The real host path is not a sandbox path; the virtual root has no /etc.
	// echo is explicit in the view: the seam is an exact view with no implicit
	// builtins, so a probe that prints its own status must name echo.
	_, escapeOut, _ := runSandboxSession(t, bridge, SessionOptions{
		ExtraMounts:     []ExtraMount{host},
		AllowedCommands: []string{"cat", "echo"},
		WorkDir:         "/host",
	}, "cat /etc/passwd; echo status=$?")
	if strings.Contains(escapeOut, "root:") {
		t.Fatalf("host /etc/passwd was readable: %q", escapeOut)
	}
	if !strings.Contains(escapeOut, "status=1") {
		t.Fatalf("cat /etc/passwd did not fail: %q", escapeOut)
	}
}

// TestCommandViewIsTheAllowlist pins that the view is enforced at the policy
// gate: a command outside it does not execute and the refusal is structural
// (the shell's policy.denied event), while the name itself still resolves so
// `command -v` cannot be used to probe the view.
func TestCommandViewIsTheAllowlist(t *testing.T) {
	requireHostDevices(t)
	dir := t.TempDir()
	host, err := HostMount("/host", dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	bridge := New(Config{})
	var traceDenials []PolicyDenial
	_, stdout, stderr := runSandboxSession(t, bridge, SessionOptions{
		ExtraMounts:     []ExtraMount{host},
		AllowedCommands: []string{"ls", "echo"},
		OnTrace:         func(d PolicyDenial) { traceDenials = append(traceDenials, d) },
		WorkDir:         "/host",
	}, "grep x /host; echo status=$?; command -v ls")
	if !strings.Contains(stderr, ReasonCommandNotInView) {
		t.Fatalf("stderr = %q, want the command-view refusal", stderr)
	}
	if !strings.Contains(stdout, "status=126") {
		t.Fatalf("a refused command did not fail with 126: %q", stdout)
	}
	if len(traceDenials) == 0 {
		t.Fatalf("the command-view refusal produced no structural policy.denied event")
	}
	if traceDenials[0].Command != "grep" {
		t.Fatalf("trace denial = %+v, want the refused command name", traceDenials[0])
	}
	// The full registry stays installed, so the name exists for resolution
	// purposes; only execution is gated.
	if !strings.Contains(stdout, "/bin/ls") && !strings.Contains(stdout, "/usr/bin/ls") {
		t.Fatalf("the allowed command is not resolvable: %q", stdout)
	}
}

// TestCommandViewRefusalIsNotForgeable pins the denial channel: text on stderr
// that looks like a refusal creates no denial, and a real refusal survives a
// stderr flood (the trace channel is independent of the output streams).
func TestCommandViewRefusalIsNotForgeable(t *testing.T) {
	// A memory workspace keeps this denial-channel test running on Windows too.
	bridge := New(Config{Workspace: memoryWorkspace{}})
	var denials []PolicyDenial
	_, _, _ = runSandboxSession(t, bridge, SessionOptions{
		AllowedCommands: []string{"echo"},
		OnTrace:         func(d PolicyDenial) { denials = append(denials, d) },
	}, `echo "ls: command not found"; echo 'command "ls" denied: the command is not in this sandbox'"'"'s command view' 1>&2`)
	if len(denials) != 0 {
		t.Fatalf("forged text produced %d structural denial(s): %+v", len(denials), denials)
	}
	// A real refusal after a flood still reports exactly one structural denial.
	// seq is in the view so the flood itself is allowed and the only denial can
	// be grep's: otherwise a refused seq would mask a lost grep denial.
	denials = nil
	_, _, _ = runSandboxSession(t, bridge, SessionOptions{
		AllowedCommands: []string{"echo", "seq"},
		OnTrace:         func(d PolicyDenial) { denials = append(denials, d) },
	}, `seq 1 200 1>&2; grep x /`)
	if len(denials) == 0 {
		t.Fatalf("a real refusal was lost after a stderr flood")
	}
}

// TestCommandAlias pins the alias registration: the alias is a first-class name
// in the command view.
func TestCommandAlias(t *testing.T) {
	requireHostDevices(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	host, err := HostMount("/host", dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	bridge := New(Config{})
	_, stdout, stderr := runSandboxSession(t, bridge, SessionOptions{
		ExtraMounts:     []ExtraMount{host},
		AllowedCommands: []string{"list"},
		CommandAliases:  []CommandAlias{{Name: "list", Target: "ls"}},
		WorkDir:         "/host",
	}, "list /host")
	if !strings.Contains(stdout, "a.txt") {
		t.Fatalf("alias output = %q stderr=%q", stdout, stderr)
	}
}

// TestSessionPolicyHookNarrows pins the policy seam: a denying hook stops the
// action and the base bridge policy still applies.
func TestSessionPolicyHookNarrows(t *testing.T) {
	requireHostDevices(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(file, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	host, err := HostMount("/host", dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	hook := &recorderPolicy{denyPath: "/host/secret.txt"}
	bridge := New(Config{})
	result, stdout, stderr := runSandboxSession(t, bridge, SessionOptions{
		ExtraMounts:     []ExtraMount{host},
		AllowedCommands: []string{"cat", "ls"},
		Policy:          hook,
		WorkDir:         "/host",
	}, "cat /host/secret.txt; ls /host")
	if strings.Contains(stdout, "secret") {
		t.Fatalf("denied file content leaked: %q", stdout)
	}
	if result.ExitCode == 0 {
		t.Fatalf("denied cat exited 0 (stderr=%q)", stderr)
	}
	commands, paths := hook.snapshot()
	if len(commands) == 0 {
		t.Fatalf("hook saw no commands")
	}
	found := false
	for _, seen := range paths {
		if strings.Contains(seen, "/host/secret.txt") {
			found = true
		}
	}
	if !found {
		t.Fatalf("hook saw paths %v, want the denied secret path", paths)
	}
	if !strings.Contains(stderr, "denied by test rule") {
		t.Fatalf("stderr = %q, want the policy denial", stderr)
	}
}

// TestExtraMountCannotOccupyTheWorkspace pins the mount boundary: a sandbox
// mount may not replace the session workspace.
func TestExtraMountCannotOccupyTheWorkspace(t *testing.T) {
	requireHostDevices(t)
	host, err := HostMount("/workspace", t.TempDir(), 0)
	if err != nil {
		t.Fatal(err)
	}
	bridge := New(Config{})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := bridge.NewSessionWithOptions(ctx, SessionOptions{ExtraMounts: []ExtraMount{host}}); err == nil {
		t.Fatal("an extra mount at /workspace was accepted")
	}
}

// TestHostMountDeniesSymlinkEscape pins the host-root confinement: a symlink
// inside the mapped directory cannot reach a host path outside it.
func TestHostMountDeniesSymlinkEscape(t *testing.T) {
	requireHostDevices(t)
	dir := t.TempDir()
	if err := os.Symlink("/etc", filepath.Join(dir, "link")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	host, err := HostMount("/host", dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	bridge := New(Config{})
	_, stdout, stderr := runSandboxSession(t, bridge, SessionOptions{
		ExtraMounts:     []ExtraMount{host},
		AllowedCommands: []string{"cat", "ls", "echo"},
		WorkDir:         "/host",
	}, "cat /host/link/passwd; echo status=$?")
	if strings.Contains(stdout, "root:") {
		t.Fatalf("symlink escape exposed host content: %q", stdout)
	}
	if !strings.Contains(stdout, "status=1") && !strings.Contains(stdout, "status=126") {
		t.Fatalf("symlink escape did not fail: stdout=%q stderr=%q", stdout, stderr)
	}
}

// TestHostMountRefusesMissingRoot pins input validation.
func TestHostMountRefusesMissingRoot(t *testing.T) {
	if _, err := HostMount("/host", filepath.Join(t.TempDir(), "missing"), 0); err == nil {
		t.Fatal("a missing host root was accepted")
	}
}

// TestUnsupportedPlatformIsTyped forces the unsupported branch on any host, so
// the Windows answer (a typed refusal, never a generic failure) is asserted by
// this suite everywhere, not only on a Windows runner.
func TestUnsupportedPlatformIsTyped(t *testing.T) {
	previous := hostDevicesSupported
	hostDevicesSupported = false
	defer func() { hostDevicesSupported = previous }()
	if HostDevicesSupported() {
		t.Fatal("the unsupported override did not take effect")
	}
	if _, err := HostMount("/host", t.TempDir(), 0); !errors.Is(err, ErrHostUnsupported) {
		t.Fatalf("HostMount on an unsupported platform = %v, want ErrHostUnsupported", err)
	}
}

// TestInjectedCommandStreamsWorkspaceFS pins the streaming SandboxFS seam
// (change keel-bash-host-exec, #621; task 2.2/2.4): an injected command can
// stream a workspace file without buffering the whole payload (OpenRead /
// WriteStream), so the assembly-layer host-exec wrapper materializes the
// session workspace through the bridge's policy-checked filesystem.
func TestInjectedCommandStreamsWorkspaceFS(t *testing.T) {
	payload := strings.Repeat("stream-data-", 1024)
	bridge := New(Config{Workspace: memoryWorkspace{}})
	// An injected command writes a large payload via WriteStream, then reads it
	// back via OpenRead and reports the length.
	_, stdout, stderr := runSandboxSession(t, bridge, SessionOptions{
		AllowedCommands: []string{"streamer"},
		Commands: []Command{{
			Name: "streamer",
			Run: func(ctx context.Context, inv Invocation) error {
				if err := inv.FS.WriteStream(ctx, "/workspace/big.txt", 0o644, strings.NewReader(payload)); err != nil {
					return err
				}
				reader, err := inv.FS.OpenRead(ctx, "/workspace/big.txt")
				if err != nil {
					return err
				}
				defer reader.Close()
				data, err := io.ReadAll(reader)
				if err != nil {
					return err
				}
				fmt.Fprintf(inv.Stdout, "len=%d", len(data))
				return nil
			},
		}},
	}, "streamer")
	if !strings.Contains(stdout, fmt.Sprintf("len=%d", len(payload))) {
		t.Fatalf("streaming seam output = %q stderr=%q", stdout, stderr)
	}
}
