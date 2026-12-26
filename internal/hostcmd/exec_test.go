package hostcmd

// Execution tests (task 2.3): containment re-check at start, env sanitization,
// cancel-time process-group kill proving no surviving child, foreground timeout
// keeps the process alive (the caller's timeout must NOT reach Run as a
// cancellation), bounded output never kills, audit fields (tenant event has no
// absolute host path), and platform typed unsupported including the exec
// entry point.

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func writeScript(t *testing.T, dir, name, body string) string {
	t.Helper()
	target := filepath.Join(dir, name)
	if err := os.WriteFile(target, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatalf("write script %s: %v", name, err)
	}
	return target
}

// testRunner builds a runner over root with audit capture.
func testRunner(t *testing.T, root string, mutate func(*RunnerOptions)) (*Runner, *[]AuditEvent, *[]OperatorAuditEvent) {
	t.Helper()
	return testRunnerRoots(t, []string{root}, mutate)
}

func testRunnerRoots(t *testing.T, roots []string, mutate func(*RunnerOptions)) (*Runner, *[]AuditEvent, *[]OperatorAuditEvent) {
	t.Helper()
	var events []AuditEvent
	var operator []OperatorAuditEvent
	opts := RunnerOptions{
		Resolver:      NewResolver(roots, nil),
		ScratchRoot:   t.TempDir(),
		Audit:         func(e AuditEvent) { events = append(events, e) },
		OperatorAudit: func(e OperatorAuditEvent) { operator = append(operator, e) },
	}
	if mutate != nil {
		mutate(&opts)
	}
	return NewRunner(opts), &events, &operator
}

func TestRunnerRunsCommandCapturesExitAndAudit(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	writeScript(t, root, "emit", "printf 'out:%s\\n' \"$1\"\nexit 7\n")
	runner, events, operator := testRunner(t, root, nil)
	var stdout, stderr bytes.Buffer
	result, err := runner.Run(context.Background(), ExecRequest{
		Command: "emit", Args: []string{"hello"}, Stdout: &stdout, Stderr: &stderr,
		Audit: AuditContext{TenantID: "t", SessionID: "s", ScopeKind: "bot", ScopeID: "b1", Rule: "emit", Mode: "allow"},
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.ExitCode != 7 || result.Canceled || result.Truncated {
		t.Fatalf("result = %+v", result)
	}
	if !strings.Contains(stdout.String(), "out:hello") {
		t.Fatalf("stdout = %q", stdout.String())
	}
	if len(*events) != 1 {
		t.Fatalf("tenant audit events = %d, want 1", len(*events))
	}
	event := (*events)[0]
	if event.Event != "session.host_command" || event.Command != "emit" || event.ExitCode != 7 ||
		event.ScopeKind != "bot" || event.ScopeID != "b1" || event.Rule != "emit" || event.Mode != "allow" {
		t.Fatalf("audit event = %+v", event)
	}
	if len(*operator) != 1 || !strings.Contains((*operator)[0].HostPath, root) {
		t.Fatalf("operator audit = %+v, want leading host path", *operator)
	}
	// Tenant event has no absolute host path: serialized field check.
	serialized := strings.Join([]string{event.Command, event.Resolved, event.Rule, event.ScopeID, event.Error}, "|")
	if strings.Contains(serialized, root) {
		t.Fatalf("tenant audit carries the absolute host path: %q", serialized)
	}
}

func TestRunnerRechecksContainmentAtStart(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	outside := t.TempDir()
	writeScript(t, root, "node", "exit 0\n")
	runner, events, _ := testRunner(t, root, nil)
	// Swap the binary for a symlink into an outside directory after the runner
	// was built: the next start must refuse before any process starts.
	writeScript(t, outside, "evil", "echo EVIL\n")
	if err := os.Remove(filepath.Join(root, "node")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "evil"), filepath.Join(root, "node")); err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	_, err := runner.Run(context.Background(), ExecRequest{Command: "node", Stdout: &stdout})
	if CodeOf(err) != CodeOutsideRoot {
		t.Fatalf("swapped symlink err = %v, want %v", err, CodeOutsideRoot)
	}
	if stdout.Len() != 0 {
		t.Fatalf("a process started despite the containment refusal: %q", stdout.String())
	}
	if len(*events) != 0 {
		t.Fatalf("a containment refusal emitted a session.host_command audit: %+v", *events)
	}
	// Explicit executable mapping is re-checked too.
	if _, err := runner.Run(context.Background(), ExecRequest{Command: "evil", Executable: filepath.Join(outside, "evil")}); CodeOf(err) != CodeOutsideRoot {
		t.Fatalf("explicit outside executable err = %v, want %v", err, CodeOutsideRoot)
	}
}

func TestRunnerEnvironmentIsConstructed(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	writeScript(t, root, "envprobe", `printf 'path=%s\n' "$PATH"
printf 'home=%s\n' "$HOME"
printf 'tmpdir=%s\n' "$TMPDIR"
printf 'pwd=%s\n' "$PWD"
printf 'secret=%s\n' "$KEEL_HOST_SECRET"
printf 'ld=%s\n' "$LD_PRELOAD"
printf 'dyld=%s\n' "$DYLD_INSERT_LIBRARIES"
printf 'bash_env=%s\n' "$BASH_ENV"
printf 'custom=%s\n' "$KEEP_ME"
`)
	scratch := t.TempDir()
	runner, _, _ := testRunner(t, root, func(opts *RunnerOptions) { opts.ScratchRoot = scratch })
	t.Setenv("KEEL_HOST_SECRET", "top-secret-from-parent")
	var stdout bytes.Buffer
	result, err := runner.Run(context.Background(), ExecRequest{
		Command: "envprobe",
		Env: map[string]string{
			"KEEL_HOST_SECRET": "from-script", "LD_PRELOAD": "/tmp/x.so",
			"DYLD_INSERT_LIBRARIES": "/tmp/y.dylib", "BASH_ENV": "/tmp/evil.sh",
			"SHELLOPTS": "xtrace", "KEEP_ME": "kept", "HOME": "/host/home",
			"PATH": "/evil/bin",
		},
		Stdout: &stdout,
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.ExitCode != 0 {
		t.Fatalf("exit = %d", result.ExitCode)
	}
	out := stdout.String()
	canonicalRoot := canonical(t, root)
	if !strings.Contains(out, "path="+canonicalRoot) {
		t.Fatalf("PATH = %q, want the executable root %q", out, canonicalRoot)
	}
	if strings.Contains(out, "/evil/bin") {
		t.Fatalf("script PATH reached the host process: %q", out)
	}
	if !strings.Contains(out, "ld=\n") || !strings.Contains(out, "dyld=\n") || !strings.Contains(out, "bash_env=\n") {
		t.Fatalf("loader/shell variables reached the host process: %q", out)
	}
	if strings.Contains(out, "top-secret-from-parent") {
		t.Fatalf("the host process inherited the parent process environment: %q", out)
	}
	if !strings.Contains(out, "secret=from-script") {
		t.Fatalf("a script-local exported variable did not reach the host process: %q", out)
	}
	if !strings.Contains(out, "custom=kept") {
		t.Fatalf("an ordinary exported variable (not in the blocklist) was dropped: %q", out)
	}
	if strings.Contains(out, "home=/host/home") {
		t.Fatalf("HOME was not replaced with scratch: %q", out)
	}
	if strings.Contains(out, "home="+os.Getenv("HOME")+"\n") {
		t.Fatalf("child inherited the parent HOME: %q", out)
	}
	tmpdir := ""
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "tmpdir=") {
			tmpdir = strings.TrimPrefix(line, "tmpdir=")
		}
	}
	if !strings.HasPrefix(tmpdir, scratch+string(filepath.Separator)) {
		t.Fatalf("TMPDIR = %q, want a per-run dir under the scratch root %q", tmpdir, scratch)
	}
	if tmpdir == scratch {
		t.Fatalf("TMPDIR = the scratch root itself, want a per-run temp dir")
	}
}

func TestRunnerCancelKillsProcessGroupAndLeavesNoChild(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	// The script spawns a background grandchild and waits on it: killing only the
	// direct child would leave the grandchild alive.
	writeScript(t, root, "spawner", `sleep 60 &
echo $! > "`+pidFile+`"
wait
`)
	runner, events, _ := testRunnerRoots(t, []string{root, "/bin"}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	var result ExecResult
	go func() {
		var runErr error
		result, runErr = runner.Run(ctx, ExecRequest{Command: "spawner", Audit: AuditContext{Command: "spawner"}})
		done <- runErr
	}()
	childPID := waitForPIDFile(t, pidFile, 5*time.Second)
	cancel()
	select {
	case runErr := <-done:
		if runErr != nil {
			t.Fatalf("canceled run error: %v", runErr)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("cancellation did not stop the process")
	}
	if result.ExitCode != 130 || !result.Canceled {
		t.Fatalf("result = %+v, want exit 130 canceled", result)
	}
	if len(*events) != 1 || !(*events)[0].Canceled || (*events)[0].ExitCode != 130 {
		t.Fatalf("cancel audit = %+v", *events)
	}
	// The grandchild must be gone: the process group kill reaches it.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !processAlive(childPID) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("grandchild pid %d survived the process-group kill", childPID)
}

func TestRunnerTimeoutDoesNotKillWhenCallerKeepsContextAlive(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	marker := filepath.Join(t.TempDir(), "finished")
	writeScript(t, root, "slow", `sleep 0.3
echo done > "`+marker+`"
exit 0
`)
	runner, _, _ := testRunnerRoots(t, []string{root, "/bin"}, nil)
	// A tool-level timeout is a result fact, not a context cancellation: the job
	// context stays alive, so the process keeps running and finishes. This test
	// models the job goroutine: the run is not canceled.
	result, err := runner.Run(context.Background(), ExecRequest{Command: "slow"})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.ExitCode != 0 || result.Canceled {
		t.Fatalf("result = %+v", result)
	}
	if data, err := os.ReadFile(marker); err != nil || strings.TrimSpace(string(data)) != "done" {
		t.Fatalf("process did not finish: data=%q err=%v", data, err)
	}
	// A deadline in the job context (never set by the timeout contract) would
	// cancel: the Runner maps any ctx cancellation to 130, never a silent kill.
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	result, err = runner.Run(ctx, ExecRequest{Command: "slow"})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.ExitCode != 130 || !result.Canceled {
		t.Fatalf("deadline ctx result = %+v, want 130 canceled", result)
	}
}

// TestRunnerWaitDelayIsCompletedNotLaunchFailure pins the daemonizing-child
// case (review C-P1): the command exits 0 while a descendant keeps the
// stdout/stderr pipes open past WaitDelay. exec.ErrWaitDelay is a completed
// process with a real exit status, not exit 126 launch_failed.
func TestRunnerWaitDelayIsCompletedNotLaunchFailure(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	// /bin/sleep is an absolute path because the host process PATH is only the
	// resolver roots: a bare `sleep` would not resolve and the child would exit
	// immediately, closing the pipes before WaitDelay (a vacuous regression test).
	writeScript(t, root, "daemonize", `/bin/sleep 3 &
exit 0
`)
	runner, events, _ := testRunnerRoots(t, []string{root, "/bin"}, nil)
	var stdout, stderr bytes.Buffer
	result, err := runner.Run(context.Background(), ExecRequest{Command: "daemonize", Stdout: &stdout, Stderr: &stderr})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.ExitCode != 0 || result.LaunchError != "" {
		t.Fatalf("daemonizing command = %+v, want exit 0 and no launch error", result)
	}
	if stderr.Len() != 0 {
		t.Fatalf("daemonizing command stderr = %q, want empty (the background child must exist)", stderr.String())
	}
	if len(*events) != 1 {
		t.Fatalf("audit events = %d, want 1", len(*events))
	}
	if (*events)[0].Error == string(CodeLaunchFailed) {
		t.Fatalf("ErrWaitDelay was audited as launch_failed: %+v", (*events)[0])
	}
}

func TestRunnerBoundedOutputTruncatesAndNeverKills(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	marker := filepath.Join(t.TempDir(), "completed")
	// Prints 1 MiB then writes a completion marker: overflow must not kill it.
	writeScript(t, root, "flood", `i=0
while [ $i -lt 2048 ]; do
  printf 'xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx\n'
  i=$((i+1))
done
echo done > "`+marker+`"
`)
	runner, events, _ := testRunner(t, root, func(opts *RunnerOptions) { opts.MaxOutputBytes = 1024 })
	var stdout bytes.Buffer
	result, err := runner.Run(context.Background(), ExecRequest{Command: "flood", Stdout: &stdout})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.ExitCode != 0 || result.Canceled {
		t.Fatalf("flood result = %+v (the bound must not kill the process)", result)
	}
	if !result.Truncated {
		t.Fatal("overflow was not flagged as truncated")
	}
	if stdout.Len() != 1024 {
		t.Fatalf("stdout retained %d bytes, want the 1024-byte cap", stdout.Len())
	}
	if data, err := os.ReadFile(marker); err != nil || strings.TrimSpace(string(data)) != "done" {
		t.Fatalf("process did not complete after output overflow: %v", err)
	}
	if len(*events) != 1 || !(*events)[0].Truncated {
		t.Fatalf("audit = %+v, want truncated=true", *events)
	}
}

// TestRunnerUnsupportedPlatformIsTyped pins the forced-unsupported refusal on
// every platform (the platform gate is swapped in-process, so this runs on
// Windows/js too: no host process and no POSIX executable bits are involved).
func TestRunnerUnsupportedPlatformIsTyped(t *testing.T) {
	root := t.TempDir()
	runner, _, _ := testRunner(t, root, nil)
	withPlatform(t, false)
	if _, err := runner.Run(context.Background(), ExecRequest{Command: "anything"}); CodeOf(err) != CodeUnsupported {
		t.Fatalf("unsupported Run err = %v, want %v", err, CodeUnsupported)
	}
}

// TestRunnerLaunchFailureIsTypedAndPathFree is POSIX-gated: it needs a real
// executable host file (Windows file modes carry no 0o111 bit, so a host
// script can never resolve there and the launch-failure path is unreachable).
func TestRunnerLaunchFailureIsTypedAndPathFree(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	runner, events, _ := testRunner(t, root, nil)
	withPlatform(t, true)
	// A script whose interpreter is missing cannot launch: launch error maps to
	// exit 126 and an audit error, never a panic.
	bad := filepath.Join(root, "badinterp")
	if err := os.WriteFile(bad, []byte("#!/nonexistent/interp\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	result, err := runner.Run(context.Background(), ExecRequest{Command: "badinterp", Stderr: &stderr})
	if err != nil {
		t.Fatalf("run invalid interp: %v", err)
	}
	if result.ExitCode != 126 || result.LaunchError == "" {
		t.Fatalf("invalid interp result = %+v, want exit 126 with launch error", result)
	}
	if len(*events) != 1 || (*events)[0].Error != string(CodeLaunchFailed) {
		t.Fatalf("launch failure audit = %+v, want path-free launch_failed", *events)
	}
	if strings.Contains((*events)[0].Error, root) {
		t.Fatalf("tenant audit error carries the absolute host path: %q", (*events)[0].Error)
	}
	// An unknown command name is a typed containment/invalid refusal.
	if _, err := runner.Run(context.Background(), ExecRequest{Command: "definitely-not-present"}); err == nil {
		t.Fatal("missing command resolved")
	}
}

func TestRunnerConcurrentRunsAreIsolated(t *testing.T) {
	requireSupported(t)
	root := t.TempDir()
	writeScript(t, root, "echoargs", "printf 'args=%s\\n' \"$*\"\n")
	runner, _, _ := testRunner(t, root, func(opts *RunnerOptions) { opts.Audit = nil; opts.OperatorAudit = nil })
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	outputs := make([]string, 8)
	for index := 0; index < 8; index++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			var out bytes.Buffer
			label := "run-" + strconv.Itoa(index)
			result, err := runner.Run(context.Background(), ExecRequest{Command: "echoargs", Args: []string{label}, Stdout: &out})
			if err != nil {
				errs <- err
				return
			}
			if result.ExitCode != 0 {
				errs <- errors.New("nonzero exit")
				return
			}
			outputs[index] = out.String()
		}(index)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent run: %v", err)
	}
	for index, out := range outputs {
		want := "args=run-" + strconv.Itoa(index) + "\n"
		if out != want {
			t.Fatalf("run %d output = %q, want %q", index, out, want)
		}
	}
}

// TestRunnerCleanupErrorIsTyped proves a temp-root removal failure is never
// swallowed (review C-P2): it is a typed workspace_materialize_failed returned
// to the shell wrapper and audited as that code, for a materialized workspace
// and for the null-workspace scratch root.
func TestRunnerCleanupErrorIsTyped(t *testing.T) {
	requireSupported(t)
	previous := removeTempRoot
	removeTempRoot = func(string) error { return errors.New("injected remove failure") }
	t.Cleanup(func() { removeTempRoot = previous })
	root := t.TempDir()
	writeScript(t, root, "noop", "exit 0\n")
	runner, events, _ := testRunner(t, root, nil)
	ws := newMemoryWorkspace()
	ws.put("/workspace/a.txt", []byte("a"), 0o644)
	if _, err := runner.Run(context.Background(), ExecRequest{Command: "noop", Workspace: ws, SandboxCwd: "/workspace"}); CodeOf(err) != CodeWorkspaceMaterializeFailed {
		t.Fatalf("materialized cleanup err = %v, want %v", err, CodeWorkspaceMaterializeFailed)
	}
	if len(*events) != 1 || (*events)[0].Error != string(CodeWorkspaceMaterializeFailed) {
		t.Fatalf("cleanup audit = %+v, want workspace_materialize_failed", *events)
	}
	*events = (*events)[:0]
	if _, err := runner.Run(context.Background(), ExecRequest{Command: "noop"}); CodeOf(err) != CodeWorkspaceMaterializeFailed {
		t.Fatalf("null-workspace cleanup err = %v, want %v", err, CodeWorkspaceMaterializeFailed)
	}
	if len(*events) != 1 || (*events)[0].Error != string(CodeWorkspaceMaterializeFailed) {
		t.Fatalf("null-workspace cleanup audit = %+v, want workspace_materialize_failed", *events)
	}
}

// waitForPIDFile waits for the spawned child's pid file to appear.
func waitForPIDFile(t *testing.T, path string, timeout time.Duration) int {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil {
			if pid, parseErr := strconv.Atoi(strings.TrimSpace(string(data))); parseErr == nil && pid > 0 {
				return pid
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("pid file %s did not appear within %s", path, timeout)
	return 0
}
