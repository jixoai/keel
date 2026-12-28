package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/store"
)

// tomlQuote renders a filesystem path as a TOML basic string. Tests on Windows
// otherwise embed backslashes that TOML reads as escape introducers.
func tomlQuote(value string) string {
	return strconv.Quote(value)
}

// tomlPath is the mount-path form of tomlQuote: slash-separated first, so a
// Windows path carries no backslash TOML could read as an escape, then quoted.
// The loader cleans the slash form back to the platform separator.
func tomlPath(value string) string {
	return tomlQuote(filepath.ToSlash(value))
}

type runnerFunc func(context.Context, daemonProject) error

func (f runnerFunc) Run(ctx context.Context, project daemonProject) error {
	return f(ctx, project)
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func loadGlobal(t *testing.T, path string) *deploymentconfig.Global {
	t.Helper()
	global, err := deploymentconfig.LoadGlobal(path, deploymentconfig.WithEnv(os.LookupEnv))
	if err != nil {
		t.Fatalf("LoadGlobal: %v", err)
	}
	return global
}

func waitFor(t *testing.T, description string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", description)
}

func statusFor(t *testing.T, statuses []daemonProjectStatus, name string) daemonProjectStatus {
	t.Helper()
	for _, status := range statuses {
		if status.Name == name {
			return status
		}
	}
	t.Fatalf("no status for project %q in %+v", name, statuses)
	return daemonProjectStatus{}
}

func TestDaemonProjectRunnerLifecycleAndFailureIsolation(t *testing.T) {
	dir := t.TempDir()
	healthyRoot := filepath.Join(dir, "healthy")
	failingRoot := filepath.Join(dir, "failing")
	writeFile(t, filepath.Join(healthyRoot, "keel.toml"), "version = 1\n[project]\nname = \"healthy\"\n[server]\naddr = \"127.0.0.1:19001\"\nauth = \"local-only\"\n")
	writeFile(t, filepath.Join(failingRoot, "keel.toml"), "version = 1\n[project]\nname = \"failing\"\n[server]\naddr = \"127.0.0.1:19002\"\nauth = \"local-only\"\n")
	globalPath := filepath.Join(dir, "config.toml")
	writeFile(t, globalPath, "version = 1\n[daemon]\nrestart = \"never\"\n"+
		"[[projects]]\nroot = "+tomlQuote(healthyRoot)+"\n"+
		"[[projects]]\nroot = "+tomlQuote(failingRoot)+"\n")

	global := loadGlobal(t, globalPath)
	var healthyStarted atomic.Bool
	var healthyFinished atomic.Bool
	d, err := newDaemon(daemonOptions{
		Global:  global,
		Backoff: time.Millisecond,
		RunnerFor: func(project daemonProject) ProjectRunner {
			switch project.Name {
			case "healthy":
				return runnerFunc(func(ctx context.Context, project daemonProject) error {
					healthyStarted.Store(true)
					if project.Ready != nil {
						project.Ready()
					}
					<-ctx.Done()
					healthyFinished.Store(true)
					return ctx.Err()
				})
			case "failing":
				return runnerFunc(func(context.Context, daemonProject) error {
					return errors.New("boom")
				})
			}
			t.Fatalf("unexpected project %+v", project)
			return nil
		},
	})
	if err != nil {
		t.Fatalf("newDaemon: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()

	waitFor(t, "the healthy project to start", healthyStarted.Load)
	waitFor(t, "the failing project to fail", func() bool {
		status := statusFor(t, d.Statuses(), "failing")
		return status.Failed && strings.Contains(status.LastError, "boom")
	})
	healthy := statusFor(t, d.Statuses(), "healthy")
	if !healthy.Running {
		t.Fatalf("healthy project is not running: %+v", healthy)
	}
	if healthy.Failed {
		t.Fatalf("healthy project was marked failed by another project: %+v", healthy)
	}
	select {
	case err := <-done:
		t.Fatalf("daemon stopped when one project failed: %v", err)
	default:
	}
	failing := statusFor(t, d.Statuses(), "failing")
	if failing.Restarts != 0 {
		t.Fatalf("restart=never project restarted %d times", failing.Restarts)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("daemon Run: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("daemon did not stop after cancellation")
	}
	if !healthyFinished.Load() {
		t.Fatal("healthy runner did not observe cancellation")
	}
	if status := statusFor(t, d.Statuses(), "healthy"); status.Running {
		t.Fatalf("healthy project still reported running after shutdown: %+v", status)
	}
}

func TestDaemonRestartsFailedProjectPerPolicy(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "flaky")
	writeFile(t, filepath.Join(root, "keel.toml"), "version = 1\n[project]\nname = \"flaky\"\n[server]\naddr = \"127.0.0.1:19003\"\nauth = \"local-only\"\n")
	globalPath := filepath.Join(dir, "config.toml")
	writeFile(t, globalPath, "version = 1\n[daemon]\nrestart = \"on-failure\"\n"+
		"[[projects]]\nroot = "+tomlQuote(root)+"\n")
	global := loadGlobal(t, globalPath)

	var calls atomic.Int32
	d, err := newDaemon(daemonOptions{
		Global:  global,
		Backoff: time.Millisecond,
		RunnerFor: func(daemonProject) ProjectRunner {
			return runnerFunc(func(ctx context.Context, project daemonProject) error {
				if calls.Add(1) <= 2 {
					return errors.New("transient")
				}
				if project.Ready != nil {
					project.Ready()
				}
				<-ctx.Done()
				return ctx.Err()
			})
		},
	})
	if err != nil {
		t.Fatalf("newDaemon: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()

	waitFor(t, "two restarts and a running third attempt", func() bool {
		status := statusFor(t, d.Statuses(), "flaky")
		return calls.Load() >= 3 && status.Running && status.Restarts == 2
	})
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("daemon Run: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("daemon did not stop after cancellation")
	}
}

func TestDaemonProjectConfigFailureIsIsolated(t *testing.T) {
	dir := t.TempDir()
	healthyRoot := filepath.Join(dir, "healthy")
	brokenRoot := filepath.Join(dir, "broken")
	writeFile(t, filepath.Join(healthyRoot, "keel.toml"), "version = 1\n[project]\nname = \"healthy\"\n[server]\naddr = \"127.0.0.1:19004\"\nauth = \"local-only\"\n")
	writeFile(t, filepath.Join(brokenRoot, "keel.toml"), "version = 1\nnot_a_field = true\n")
	globalPath := filepath.Join(dir, "config.toml")
	writeFile(t, globalPath, "version = 1\n[daemon]\nrestart = \"never\"\n"+
		"[[projects]]\nroot = "+tomlQuote(healthyRoot)+"\n"+
		"[[projects]]\nroot = "+tomlQuote(brokenRoot)+"\n")
	global := loadGlobal(t, globalPath)

	var started atomic.Bool
	d, err := newDaemon(daemonOptions{
		Global: global,
		RunnerFor: func(project daemonProject) ProjectRunner {
			return runnerFunc(func(ctx context.Context, project daemonProject) error {
				started.Store(true)
				if project.Ready != nil {
					project.Ready()
				}
				<-ctx.Done()
				return ctx.Err()
			})
		},
	})
	if err != nil {
		t.Fatalf("newDaemon: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	waitFor(t, "the healthy project to start", started.Load)
	waitFor(t, "the broken project to be reported failed", func() bool {
		status := statusFor(t, d.Statuses(), "broken")
		return status.Failed && strings.Contains(status.LastError, "not_a_field")
	})
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("daemon did not stop after cancellation")
	}
}

func TestDaemonDefaultRunnerSelection(t *testing.T) {
	d := &daemon{global: &deploymentconfig.Global{}, base: serveOptions{}}
	if _, ok := d.defaultRunner(daemonProject{}).(*inProcessProjectRunner); !ok {
		t.Fatal("default runner is not the in-process runtime")
	}
	if _, ok := d.defaultRunner(daemonProject{Isolate: true}).(*childProjectRunner); !ok {
		t.Fatal("isolate=true did not select the child runtime")
	}
	args := childServeArgs("/etc/keel/config.toml", "/srv/billing")
	want := []string{"serve", "--project", "/srv/billing", "--config", "/etc/keel/config.toml"}
	if strings.Join(args, " ") != strings.Join(want, " ") {
		t.Fatalf("child args = %v, want %v", args, want)
	}
}

func TestDaemonRequiresExplicitProjects(t *testing.T) {
	globalPath := filepath.Join(t.TempDir(), "config.toml")
	writeFile(t, globalPath, "version = 1\n")
	global := loadGlobal(t, globalPath)
	if _, err := newDaemon(daemonOptions{Global: global}); err == nil || !strings.Contains(err.Error(), "no [[projects]]") {
		t.Fatalf("newDaemon without projects = %v", err)
	}
}

func TestDaemonCmdRejectsLegacyTopologyFlags(t *testing.T) {
	for _, flag := range []string{"--dsn", "--tenant", "--auth", "--store", "--config-file"} {
		var stdout, stderr strings.Builder
		if code := runDaemonCmd([]string{flag, "value"}, &stdout, &stderr); code != 2 {
			t.Fatalf("daemon %s exit = %d; want 2", flag, code)
		}
		if !strings.Contains(stderr.String(), "flag provided but not defined") {
			t.Fatalf("daemon %s stderr = %q", flag, stderr.String())
		}
	}
}

func TestApplyProjectConfigUsesLayeredDocument(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "app")
	tenant := uuid.NewString()
	writeFile(t, filepath.Join(root, "keel.toml"), `
version = 1

[project]
roots = [".", "../shared-skills"]
product = "lens"
product_root = "../shared-product"
data_backend = "layerfs"
data_root = "../shared-product"

[server]
addr = "127.0.0.1:19001"
auth = "local-only"
tenant = "`+tenant+`"

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = `+tomlPath(filepath.Join(dir, "data", "keel.db"))+`
tenants = `+tomlPath(filepath.Join(dir, "data", "tenants"))+`

[[storage.mounts]]
name = "team-pg"
engine = "postgres"
dsn_env = "KEEL_TEST_APPLY_DSN"

[assembly]
file = "./assembly.toml"

[mcp]
config = "./mcp.json"
`)
	globalPath := filepath.Join(dir, "missing-config.toml")
	project, err := deploymentconfig.LoadProject(root,
		deploymentconfig.WithGlobalPath(globalPath),
		deploymentconfig.WithEnv(func(name string) (string, bool) {
			if name == "KEEL_TEST_APPLY_DSN" {
				return "postgres://layered.example/keel", true
			}
			return "", false
		}),
	)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	opts, err := applyProjectConfig(serveOptions{}, project)
	if err != nil {
		t.Fatalf("applyProjectConfig: %v", err)
	}
	if opts.Addr != "127.0.0.1:19001" || opts.AuthMode != authModeLocalOnly {
		t.Fatalf("server mapping = %+v", opts)
	}
	if opts.Insecure {
		t.Fatal("insecure unexpectedly set")
	}
	if opts.TenantID.String() != tenant {
		t.Fatalf("tenant = %s, want %s", opts.TenantID, tenant)
	}
	if opts.Backend != store.BackendSQLite || !strings.HasPrefix(opts.DSN, "sqlite:") {
		t.Fatalf("storage mapping = backend %q dsn %q, want SQLite core", opts.Backend, opts.DSN)
	}
	if got, ok := opts.Secrets.DSNFor("team-pg"); !ok || got != "postgres://layered.example/keel" {
		t.Fatalf("external team-pg secret = %q ok=%v", got, ok)
	}
	if opts.ConfigFile != filepath.Join(root, "assembly.toml") {
		t.Fatalf("assembly file = %q", opts.ConfigFile)
	}
	if opts.MCPConfig != filepath.Join(root, "mcp.json") {
		t.Fatalf("mcp config = %q", opts.MCPConfig)
	}
	wantRoots := []string{root, filepath.Join(dir, "shared-skills")}
	if len(opts.ProjectRoots) != len(wantRoots) ||
		opts.ProjectRoots[0] != wantRoots[0] || opts.ProjectRoots[1] != wantRoots[1] {
		t.Fatalf("project roots = %v, want %v", opts.ProjectRoots, wantRoots)
	}
	if opts.ProjectProduct != "lens" || opts.ProjectProductRoot != filepath.Join(dir, "shared-product") {
		t.Fatalf("project product = %q root=%q", opts.ProjectProduct, opts.ProjectProductRoot)
	}
	if opts.ProjectDataBackend != "layerfs" || opts.ProjectDataRoot != filepath.Join(dir, "shared-product") {
		t.Fatalf("project data backend = %q root=%q", opts.ProjectDataBackend, opts.ProjectDataRoot)
	}
}

func TestDedupeReadRoots(t *testing.T) {
	got := dedupeReadRoots([]string{" /srv/app ", "", "/srv/shared"}, []string{"/srv/shared", "/srv/extra"})
	want := []string{"/srv/app", "/srv/shared", "/srv/extra"}
	if len(got) != len(want) {
		t.Fatalf("roots = %v, want %v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("roots = %v, want %v", got, want)
		}
	}
}

// TestApplyProjectConfigCarriesModuleSecrets pins the plumbing both module
// mappers depend on: the resolved board DSN and superagent token travel in
// serveOptions.Secrets, never in the document.
func TestApplyProjectConfigCarriesModuleSecrets(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "app")
	writeFile(t, filepath.Join(root, "keel.toml"), `
version = 1

[server]
addr = "127.0.0.1:19002"
auth = "local-only"

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = `+tomlPath(filepath.Join(dir, "data", "keel.db"))+`
tenants = `+tomlPath(filepath.Join(dir, "data", "tenants"))+`

[[storage.mounts]]
name = "core-pg"
engine = "postgres"
dsn_env = "KEEL_TEST_CORE_DSN"

[modules.board]
enabled = true

[modules.superagent]
enabled = true
source = "github"
repo = "acme/repo"
token_env = "KEEL_TEST_SUPERAGENT_TOKEN"
orchestrator_bot = "o"
worker_bot = "w"
interval = "1s"
`)
	project, err := deploymentconfig.LoadProject(root,
		deploymentconfig.WithGlobalPath(filepath.Join(dir, "missing.toml")),
		deploymentconfig.WithEnv(func(name string) (string, bool) {
			switch name {
			case "KEEL_TEST_CORE_DSN":
				return "postgres://core", true
			case "KEEL_TEST_SUPERAGENT_TOKEN":
				return "token-value", true
			default:
				return "", false
			}
		}),
	)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	opts, err := applyProjectConfig(serveOptions{}, project)
	if err != nil {
		t.Fatalf("applyProjectConfig: %v", err)
	}
	// Board storage is a binding now, so only the super-agent token is a
	// module-level secret.
	if opts.Secrets.SuperagentToken != "token-value" {
		t.Fatalf("module secrets = %+v", opts.Secrets)
	}
	if dsn, ok := opts.Secrets.DSNFor("core-pg"); !ok || dsn != "postgres://core" {
		t.Fatalf("core mount secret = %+v", opts.Secrets.MountDSNs)
	}
	if opts.ProjectHome != root {
		t.Fatalf("project home = %q, want %q", opts.ProjectHome, root)
	}
	// The mount list reaches serve as a Manager config.
	if opts.Storage.CoreMount != "local" || len(opts.Storage.Mounts) != 2 {
		t.Fatalf("storage config = %+v", opts.Storage)
	}
}

func TestDaemonRejectsDuplicateAddress(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first")
	second := filepath.Join(dir, "second")
	writeFile(t, filepath.Join(first, "keel.toml"), "version = 1\n[project]\nname = \"first\"\n[server]\naddr = \"127.0.0.1:19101\"\nauth = \"local-only\"\n")
	writeFile(t, filepath.Join(second, "keel.toml"), "version = 1\n[project]\nname = \"second\"\n[server]\naddr = \"0.0.0.0:19101\"\nauth = \"local-only\"\n")
	globalPath := filepath.Join(dir, "config.toml")
	writeFile(t, globalPath, "version = 1\n[[projects]]\nroot = "+tomlQuote(first)+"\n[[projects]]\nroot = "+tomlQuote(second)+"\n")
	global := loadGlobal(t, globalPath)
	if _, err := newDaemon(daemonOptions{Global: global}); !errors.Is(err, ErrDuplicateProjectTopology) {
		t.Fatalf("duplicate addr error = %v, want ErrDuplicateProjectTopology", err)
	}
}

func TestDaemonRejectsDuplicateStorageIdentity(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first")
	second := filepath.Join(dir, "second")
	writeFile(t, filepath.Join(first, "keel.toml"), "version = 1\n[project]\nname = \"first\"\n[server]\naddr = \"127.0.0.1:19102\"\nauth = \"local-only\"\n")
	// The second project declares its own mount list, but it points at the
	// same shared control database: two projects must not share one core.
	writeFile(t, filepath.Join(second, "keel.toml"), fmt.Sprintf(`version = 1
[project]
name = "second"
[server]
addr = "127.0.0.1:19103"
auth = "local-only"

[storage]
core_mount = "second-local"

[[storage.mounts]]
name = "second-local"
engine = "sqlite"
path = %q
tenants = %q
`, filepath.Join(dir, "shared", "control.db"), filepath.Join(dir, "shared", "tenants")))
	control := filepath.Join(dir, "shared", "control.db")
	tenants := filepath.Join(dir, "shared", "tenants")
	globalPath := filepath.Join(dir, "config.toml")
	writeFile(t, globalPath, fmt.Sprintf(`
version = 1

[storage]
core_mount = "shared-local"

[[storage.mounts]]
name = "shared-local"
engine = "sqlite"
path = %q
tenants = %q

[[projects]]
root = %q

[[projects]]
root = %q
`, control, tenants, first, second))
	global := loadGlobal(t, globalPath)
	if _, err := newDaemon(daemonOptions{Global: global}); !errors.Is(err, ErrDuplicateProjectTopology) {
		t.Fatalf("duplicate storage error = %v, want ErrDuplicateProjectTopology", err)
	}
}

func TestDaemonReadyOnlyAfterRunnerSignal(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "app")
	writeFile(t, filepath.Join(root, "keel.toml"), "version = 1\n[project]\nname = \"app\"\n[server]\naddr = \"127.0.0.1:19104\"\nauth = \"local-only\"\n")
	globalPath := filepath.Join(dir, "config.toml")
	writeFile(t, globalPath, "version = 1\n[[projects]]\nroot = "+tomlQuote(root)+"\n")
	global := loadGlobal(t, globalPath)
	started := make(chan struct{})
	d, err := newDaemon(daemonOptions{
		Global: global,
		RunnerFor: func(daemonProject) ProjectRunner {
			return runnerFunc(func(ctx context.Context, _ daemonProject) error {
				close(started)
				<-ctx.Done()
				return ctx.Err()
			})
		},
	})
	if err != nil {
		t.Fatalf("newDaemon: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	<-started
	waitFor(t, "the project to be starting", func() bool {
		return statusFor(t, d.Statuses(), "app").Starting
	})
	if status := statusFor(t, d.Statuses(), "app"); status.Running {
		t.Fatalf("project was reported Running before the ready signal: %+v", status)
	}
	cancel()
	<-done
}

func TestDaemonDeterministicErrorIsNotRestarted(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "app")
	writeFile(t, filepath.Join(root, "keel.toml"), "version = 1\n[project]\nname = \"app\"\n[server]\naddr = \"127.0.0.1:19105\"\nauth = \"local-only\"\n")
	globalPath := filepath.Join(dir, "config.toml")
	writeFile(t, globalPath, "version = 1\n[daemon]\nrestart = \"on-failure\"\n[[projects]]\nroot = "+tomlQuote(root)+"\n")
	global := loadGlobal(t, globalPath)
	var calls atomic.Int32
	d, err := newDaemon(daemonOptions{
		Global:  global,
		Backoff: time.Millisecond,
		RunnerFor: func(daemonProject) ProjectRunner {
			return runnerFunc(func(context.Context, daemonProject) error {
				calls.Add(1)
				return fmt.Errorf("%w: bad config", errDeterministicProject)
			})
		},
	})
	if err != nil {
		t.Fatalf("newDaemon: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	waitFor(t, "the deterministic failure to settle", func() bool {
		status := statusFor(t, d.Statuses(), "app")
		return status.Failed && status.Restarts == 0
	})
	if calls.Load() != 1 {
		t.Fatalf("deterministic error restarted %d times", calls.Load()-1)
	}
	cancel()
	<-done
}

func waitForLogFile(path, contains string) error {
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(data), contains) {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	data, _ := os.ReadFile(path)
	return fmt.Errorf("log %s never contained %q: %q", path, contains, string(data))
}

func TestChildProjectRunnerGracefulStop(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell trap test is Unix-only")
	}
	logDir := t.TempDir()
	logPath := filepath.Join(logDir, "graceful.log")
	ready := make(chan struct{})
	runner := &childProjectRunner{
		logDir:     logDir,
		executable: func() (string, error) { return "/bin/sh", nil },
		command: func(ctx context.Context, path string, _ daemonProject) *exec.Cmd {
			return exec.CommandContext(ctx, path, "-c", `echo ready; trap 'echo drained; exit 0' TERM; while :; do sleep 0.05; done`)
		},
		readiness: func(context.Context, daemonProject, *childWait) error {
			return waitForLogFile(logPath, "ready")
		},
	}
	project := daemonProject{Name: "graceful", Root: t.TempDir(), Ready: func() { close(ready) }}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- runner.Run(ctx, project) }()
	select {
	case <-ready:
	case <-time.After(3 * time.Second):
		t.Fatal("child did not become ready")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("child stop = %v, want context.Canceled", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("child did not drain after SIGTERM")
	}
	logData, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read child log: %v", err)
	}
	if !strings.Contains(string(logData), "drained") {
		t.Fatalf("child was killed instead of drained; log = %q", string(logData))
	}
}

func TestChildProjectRunnerRestartAndLog(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell child test is Unix-only")
	}
	dir := t.TempDir()
	logDir := filepath.Join(dir, "logs")
	root := filepath.Join(dir, "app")
	writeFile(t, filepath.Join(root, "keel.toml"), "version = 1\n[project]\nname = \"app\"\n[server]\naddr = \"127.0.0.1:19106\"\nauth = \"local-only\"\n")
	globalPath := filepath.Join(dir, "config.toml")
	writeFile(t, globalPath, fmt.Sprintf("version = 1\n[daemon]\nlog_dir = %q\nrestart = \"on-failure\"\n[[projects]]\nroot = %q\n", logDir, root))
	global := loadGlobal(t, globalPath)
	logPath := filepath.Join(logDir, "app.log")
	var attempts atomic.Int32
	d, err := newDaemon(daemonOptions{
		Global:  global,
		Backoff: 5 * time.Millisecond,
		RunnerFor: func(daemonProject) ProjectRunner {
			return &childProjectRunner{
				globalPath: globalPath,
				logDir:     logDir,
				executable: func() (string, error) { return "/bin/sh", nil },
				command: func(ctx context.Context, path string, _ daemonProject) *exec.Cmd {
					n := attempts.Add(1)
					script := fmt.Sprintf(`if [ %d -eq 1 ]; then echo attempt-%d; exit 7; fi; trap 'exit 0' TERM; echo attempt-%d; while :; do sleep 0.05; done`, n, n, n)
					return exec.CommandContext(ctx, path, "-c", script)
				},
				readiness: func(context.Context, daemonProject, *childWait) error {
					return waitForLogFile(logPath, fmt.Sprintf("attempt-%d", attempts.Load()))
				},
			}
		},
	})
	if err != nil {
		t.Fatalf("newDaemon: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	waitFor(t, "the child to restart and become ready", func() bool {
		status := statusFor(t, d.Statuses(), "app")
		return status.Restarts >= 1 && status.Running
	})
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("daemon did not stop")
	}
	logData, err := os.ReadFile(filepath.Join(logDir, "app.log"))
	if err != nil {
		t.Fatalf("read child log: %v", err)
	}
	if !strings.Contains(string(logData), "attempt-1") || !strings.Contains(string(logData), "attempt-2") {
		t.Fatalf("child log does not record both attempts: %q", string(logData))
	}
}

func TestServeRejectsUnwiredPlugins(t *testing.T) {
	cases := map[string]serveOptions{
		"plugin": {Plugins: []deploymentconfig.PluginConfig{{ID: "keel.board", Enabled: true}}},
	}
	for name, opts := range cases {
		t.Run(name, func(t *testing.T) {
			err := rejectUnimplementedServeConfig(opts)
			if !errors.Is(err, ErrNotImplementedInBuild) {
				t.Fatalf("error = %v, want ErrNotImplementedInBuild", err)
			}
		})
	}
	// Core modules (identity, placement) and the module graph assembled from the
	// project document (board, superagent) are honored by the serve wiring, not
	// rejected here.
	for _, opts := range []serveOptions{
		{},
		{Modules: deploymentconfig.ModulesConfig{Identity: true, Placement: true}},
		{Modules: deploymentconfig.ModulesConfig{Identity: false, Placement: false}},
		{Modules: deploymentconfig.ModulesConfig{Board: deploymentconfig.BoardModuleConfig{Enabled: true}}},
		{Modules: deploymentconfig.ModulesConfig{Superagent: deploymentconfig.SuperagentModuleConfig{Enabled: true}}},
		{ProjectRoots: []string{"/srv/app"}},
	} {
		if err := rejectUnimplementedServeConfig(opts); err != nil {
			t.Fatalf("supported module config rejected: %v", err)
		}
	}
}

func TestLegacyModuleEnvRejectedWithoutValues(t *testing.T) {
	if err := rejectLegacyModuleEnv([]string{
		"PATH=/usr/bin",
		"KEEL_BOARD_ENABLED=",
		"KEEL_BOARD_TEST_DSN=postgres://test-only",
		"KEEL_SUPERAGENT_GITHUB_TOKEN=",
	}); err != nil {
		t.Fatalf("empty/test legacy vars were rejected: %v", err)
	}
	err := rejectLegacyModuleEnv([]string{
		"PATH=/usr/bin",
		"KEEL_BOARD_ENABLED=1",
		"KEEL_SUPERAGENT_GITHUB_TOKEN=super-secret-token",
	})
	if !errors.Is(err, ErrNotImplementedInBuild) {
		t.Fatalf("error = %v, want ErrNotImplementedInBuild", err)
	}
	for _, name := range []string{"KEEL_BOARD_ENABLED", "KEEL_SUPERAGENT_GITHUB_TOKEN"} {
		if !strings.Contains(err.Error(), name) {
			t.Fatalf("error %q does not name %s", err, name)
		}
	}
	if !strings.Contains(err.Error(), "not implemented in this build") {
		t.Fatalf("error %q does not state the build limitation", err)
	}
	if strings.Contains(err.Error(), "super-secret-token") || strings.Contains(err.Error(), "postgres://test-only") {
		t.Fatalf("legacy env error echoed a value: %v", err)
	}
}

func envLookup(values map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		value, ok := values[name]
		return value, ok
	}
}

func runDaemonUntil(t *testing.T, d *daemon, condition func() bool) context.CancelFunc {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	waitFor(t, "daemon condition", condition)
	stop := func() {
		cancel()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("daemon did not stop")
		}
	}
	return stop
}

func TestDaemonInvalidAssemblyFailsWithoutRestart(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "app")
	writeFile(t, filepath.Join(root, "keel.toml"), `
version = 1

[server]
addr = "127.0.0.1:19110"
auth = "local-only"

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = `+tomlPath(filepath.Join(dir, "data", "keel.db"))+`
tenants = `+tomlPath(filepath.Join(dir, "data", "tenants"))+`

[assembly]
file = "./bad-assembly.toml"
`)
	writeFile(t, filepath.Join(root, "bad-assembly.toml"), "this is not a config\n")
	globalPath := filepath.Join(dir, "config.toml")
	writeFile(t, globalPath, "version = 1\n[daemon]\nrestart = \"on-failure\"\n[[projects]]\nroot = "+tomlQuote(root)+"\n")
	global := loadGlobal(t, globalPath)
	d, err := newDaemon(daemonOptions{
		Global:    global,
		LookupEnv: envLookup(map[string]string{"PREFLIGHT_DSN": "postgres://ignored"}),
		Backoff:   time.Millisecond,
	})
	if err != nil {
		t.Fatalf("newDaemon: %v", err)
	}
	stop := runDaemonUntil(t, d, func() bool {
		status := statusFor(t, d.Statuses(), "app")
		return status.Failed
	})
	defer stop()
	status := statusFor(t, d.Statuses(), "app")
	if status.Restarts != 0 {
		t.Fatalf("invalid assembly restarted %d times", status.Restarts)
	}
	if !strings.Contains(status.LastError, "assembly document") {
		t.Fatalf("LastError = %q, want an assembly error", status.LastError)
	}
}

func TestDaemonRejectsPostgresCoreWithoutRestart(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "app")
	writeFile(t, filepath.Join(root, "keel.toml"), `
version = 1

[server]
addr = "127.0.0.1:19111"
auth = "local-only"

[storage]
core_mount = "core-pg"

[[storage.mounts]]
name = "core-pg"
engine = "postgres"
dsn_env = "PREFLIGHT_DSN"
`)
	globalPath := filepath.Join(dir, "config.toml")
	writeFile(t, globalPath, "version = 1\n[daemon]\nrestart = \"on-failure\"\n[[projects]]\nroot = "+tomlQuote(root)+"\n")
	global := loadGlobal(t, globalPath)
	d, err := newDaemon(daemonOptions{
		Global:    global,
		LookupEnv: envLookup(map[string]string{"PREFLIGHT_DSN": "postgres://user:%zz@host/db"}),
		Backoff:   time.Millisecond,
	})
	if err != nil {
		t.Fatalf("newDaemon: %v", err)
	}
	stop := runDaemonUntil(t, d, func() bool {
		status := statusFor(t, d.Statuses(), "app")
		return status.Failed
	})
	defer stop()
	status := statusFor(t, d.Statuses(), "app")
	if status.Restarts != 0 {
		t.Fatalf("postgres core restarted %d times", status.Restarts)
	}
	if !strings.Contains(status.LastError, "postgres cannot be the core mount") {
		t.Fatalf("LastError = %q, want the postgres core rejection", status.LastError)
	}
	if strings.Contains(status.LastError, "%zz") || strings.Contains(status.LastError, "postgres://") {
		t.Fatalf("LastError leaked the DSN: %q", status.LastError)
	}
}

func TestDaemonIsolateMissingSecretFailsWithoutSpawn(t *testing.T) {
	t.Setenv("KEEL_SECRET_KEY", "")
	dir := t.TempDir()
	root := filepath.Join(dir, "app")
	tenant := uuid.NewString()
	writeFile(t, filepath.Join(root, "keel.toml"), fmt.Sprintf(`
version = 1

[server]
addr = "127.0.0.1:19112"
auth = "required"
tenant = %q

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = `+tomlPath(filepath.Join(dir, "data", "keel.db"))+`
tenants = `+tomlPath(filepath.Join(dir, "data", "tenants"))+`
`, tenant))
	globalPath := filepath.Join(dir, "config.toml")
	writeFile(t, globalPath, "version = 1\n[daemon]\nrestart = \"on-failure\"\n[[projects]]\nroot = "+tomlQuote(root)+"\nisolate = true\n")
	global := loadGlobal(t, globalPath)
	d, err := newDaemon(daemonOptions{
		Global:    global,
		LookupEnv: envLookup(map[string]string{"PREFLIGHT_DSN": "postgres://ignored"}),
		Backoff:   time.Millisecond,
	})
	if err != nil {
		t.Fatalf("newDaemon: %v", err)
	}
	stop := runDaemonUntil(t, d, func() bool {
		status := statusFor(t, d.Statuses(), "app")
		return status.Failed
	})
	defer stop()
	status := statusFor(t, d.Statuses(), "app")
	if status.Restarts != 0 {
		t.Fatalf("missing isolate secret restarted %d times", status.Restarts)
	}
	if !strings.Contains(status.LastError, "KEEL_SECRET_KEY") {
		t.Fatalf("LastError = %q, want the missing secret", status.LastError)
	}
}

func TestChildDeterministicExitIsNotRestarted(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell child test is Unix-only")
	}
	dir := t.TempDir()
	root := filepath.Join(dir, "app")
	writeFile(t, filepath.Join(root, "keel.toml"), "version = 1\n[project]\nname = \"app\"\n[server]\naddr = \"127.0.0.1:19113\"\nauth = \"local-only\"\n")
	globalPath := filepath.Join(dir, "config.toml")
	writeFile(t, globalPath, "version = 1\n[daemon]\nrestart = \"on-failure\"\n[[projects]]\nroot = "+tomlQuote(root)+"\n")
	global := loadGlobal(t, globalPath)
	var calls atomic.Int32
	d, err := newDaemon(daemonOptions{
		Global:  global,
		Backoff: time.Millisecond,
		RunnerFor: func(daemonProject) ProjectRunner {
			return &childProjectRunner{
				globalPath: globalPath,
				executable: func() (string, error) { return "/bin/sh", nil },
				command: func(ctx context.Context, path string, _ daemonProject) *exec.Cmd {
					calls.Add(1)
					return exec.CommandContext(ctx, path, "-c", "exit 78")
				},
			}
		},
	})
	if err != nil {
		t.Fatalf("newDaemon: %v", err)
	}
	start := time.Now()
	stop := runDaemonUntil(t, d, func() bool {
		status := statusFor(t, d.Statuses(), "app")
		return status.Failed
	})
	defer stop()
	status := statusFor(t, d.Statuses(), "app")
	if status.Restarts != 0 || calls.Load() != 1 {
		t.Fatalf("deterministic child exit restarted: %+v calls=%d", status, calls.Load())
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("readiness did not observe the child exit promptly: %s", time.Since(start))
	}
}

func TestEnsureBuiltinGroupsSerialized(t *testing.T) {
	original := ensureBuiltinGroupsFn
	defer func() { ensureBuiltinGroupsFn = original }()
	var active, peak int32
	ensureBuiltinGroupsFn = func(context.Context, *store.Store, uuid.UUID) error {
		current := atomic.AddInt32(&active, 1)
		for {
			observed := atomic.LoadInt32(&peak)
			if current <= observed || atomic.CompareAndSwapInt32(&peak, observed, current) {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
		atomic.AddInt32(&active, -1)
		return nil
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := ensureBuiltinGroupsSerialized(context.Background(), nil, uuid.Nil); err != nil {
				t.Errorf("seed: %v", err)
			}
		}()
	}
	wg.Wait()
	if peak != 1 {
		t.Fatalf("built-in group seeding ran %d times concurrently", peak)
	}
}

func TestRunServeBindConflictReturnsPromptly(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	before := runtime.NumGoroutine()
	start := time.Now()
	err = runServe(context.Background(), serveOptions{
		DSN:      "sqlite:" + filepath.Join(t.TempDir(), "bind-conflict.db"),
		Addr:     ln.Addr().String(),
		AuthMode: authModeOff,
		Insecure: true,
		NoSignal: true,
	})
	elapsed := time.Since(start)
	if err == nil || !strings.Contains(err.Error(), "listen") {
		t.Fatalf("bind conflict error = %v, want a listen error", err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("bind conflict took %s; cleanup did not cancel first", elapsed)
	}
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > before+2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if after := runtime.NumGoroutine(); after > before+2 {
		t.Fatalf("goroutine leak after bind conflict: before=%d after=%d", before, after)
	}
}

// TestDaemonModuleFailuresAreDeterministic pins the review fix: module
// assembly/config failures are deterministic (no restart loop), and the
// preflight runs both mappers before a runtime starts.
func TestDaemonModuleFailuresAreDeterministic(t *testing.T) {
	for name, err := range map[string]error{
		"storage":    fmt.Errorf("%w: board adapter", ErrModuleStorage),
		"board":      fmt.Errorf("%w: bad schema", ErrBoardModuleConfig),
		"superagent": fmt.Errorf("%w: bad source", ErrSuperagentModuleConfig),
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			root := filepath.Join(dir, "app")
			writeFile(t, filepath.Join(root, "keel.toml"), "version = 1\n[project]\nname = \"app\"\n[server]\naddr = \"127.0.0.1:19106\"\nauth = \"local-only\"\n")
			globalPath := filepath.Join(dir, "config.toml")
			writeFile(t, globalPath, "version = 1\n[daemon]\nrestart = \"on-failure\"\n[[projects]]\nroot = "+tomlQuote(root)+"\n")
			global := loadGlobal(t, globalPath)
			var calls atomic.Int32
			d, err := newDaemon(daemonOptions{
				Global:  global,
				Backoff: time.Millisecond,
				RunnerFor: func(daemonProject) ProjectRunner {
					return runnerFunc(func(context.Context, daemonProject) error {
						calls.Add(1)
						return err
					})
				},
			})
			if err != nil {
				t.Fatalf("newDaemon: %v", err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan error, 1)
			go func() { done <- d.Run(ctx) }()
			waitFor(t, "the module failure to settle", func() bool {
				status := statusFor(t, d.Statuses(), "app")
				return status.Failed && status.Restarts == 0
			})
			if calls.Load() != 1 {
				t.Fatalf("module error restarted %d times", calls.Load()-1)
			}
			cancel()
			<-done
		})
	}
}

// TestDaemonPreflightRejectsBadModuleConfig proves a reserved board schema is
// caught during daemon preflight, before any runner starts.
func TestDaemonPreflightRejectsBadModuleConfig(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "app")
	writeFile(t, filepath.Join(root, "keel.toml"), `
version = 1
[server]
addr = "127.0.0.1:19107"
auth = "local-only"
[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = `+tomlPath(filepath.Join(dir, "data", "keel.db"))+`
tenants = `+tomlPath(filepath.Join(dir, "data", "tenants"))+`

[[storage.mounts]]
name = "core-pg"
engine = "postgres"
dsn_env = "CORE_DSN"
[modules.board]
enabled = true
backend = "postgres"
dsn_env = "BOARD_DSN"
schema = "public"
`)
	globalPath := filepath.Join(dir, "config.toml")
	writeFile(t, globalPath, "version = 1\n[[projects]]\nroot = "+tomlQuote(root)+"\n")
	global := loadGlobal(t, globalPath)
	d, err := newDaemon(daemonOptions{
		Global: global,
		LookupEnv: func(name string) (string, bool) {
			switch name {
			case "CORE_DSN":
				return "postgres://core", true
			case "BOARD_DSN":
				return "postgres://board", true
			default:
				return "", false
			}
		},
	})
	if err != nil {
		t.Fatalf("newDaemon: %v", err)
	}
	if len(d.projects) != 1 || d.projects[0].loadErr == nil {
		t.Fatalf("projects = %+v, want a preflight load error", d.projects)
	}
	if !isDeterministicProjectError(d.projects[0].loadErr) {
		t.Fatalf("loadErr = %v, want a deterministic project error", d.projects[0].loadErr)
	}
}
