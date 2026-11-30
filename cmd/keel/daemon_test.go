package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/store"
)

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
	writeFile(t, filepath.Join(healthyRoot, "keel.toml"), "version = 1\n[project]\nname = \"healthy\"\n")
	writeFile(t, filepath.Join(failingRoot, "keel.toml"), "version = 1\n[project]\nname = \"failing\"\n")
	globalPath := filepath.Join(dir, "config.toml")
	writeFile(t, globalPath, "version = 1\n[daemon]\nrestart = \"never\"\n"+
		"[[projects]]\nroot = \""+healthyRoot+"\"\n"+
		"[[projects]]\nroot = \""+failingRoot+"\"\n")

	global := loadGlobal(t, globalPath)
	var healthyStarted atomic.Bool
	var healthyFinished atomic.Bool
	d, err := newDaemon(daemonOptions{
		Global:  global,
		Backoff: time.Millisecond,
		RunnerFor: func(project daemonProject) ProjectRunner {
			switch project.Name {
			case "healthy":
				return runnerFunc(func(ctx context.Context, _ daemonProject) error {
					healthyStarted.Store(true)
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
	writeFile(t, filepath.Join(root, "keel.toml"), "version = 1\n[project]\nname = \"flaky\"\n")
	globalPath := filepath.Join(dir, "config.toml")
	writeFile(t, globalPath, "version = 1\n[daemon]\nrestart = \"on-failure\"\n"+
		"[[projects]]\nroot = \""+root+"\"\n")
	global := loadGlobal(t, globalPath)

	var calls atomic.Int32
	d, err := newDaemon(daemonOptions{
		Global:  global,
		Backoff: time.Millisecond,
		RunnerFor: func(daemonProject) ProjectRunner {
			return runnerFunc(func(ctx context.Context, _ daemonProject) error {
				if calls.Add(1) <= 2 {
					return errors.New("transient")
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
	writeFile(t, filepath.Join(healthyRoot, "keel.toml"), "version = 1\n[project]\nname = \"healthy\"\n")
	writeFile(t, filepath.Join(brokenRoot, "keel.toml"), "version = 1\nnot_a_field = true\n")
	globalPath := filepath.Join(dir, "config.toml")
	writeFile(t, globalPath, "version = 1\n[daemon]\nrestart = \"never\"\n"+
		"[[projects]]\nroot = \""+healthyRoot+"\"\n"+
		"[[projects]]\nroot = \""+brokenRoot+"\"\n")
	global := loadGlobal(t, globalPath)

	var started atomic.Bool
	d, err := newDaemon(daemonOptions{
		Global: global,
		RunnerFor: func(project daemonProject) ProjectRunner {
			return runnerFunc(func(ctx context.Context, _ daemonProject) error {
				started.Store(true)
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

[server]
addr = "127.0.0.1:19001"
auth = "local-only"
tenant = "`+tenant+`"

[storage]
backend = "postgres"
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
	if opts.Backend != store.BackendPostgres || opts.DSN != "postgres://layered.example/keel" {
		t.Fatalf("storage mapping = backend %q dsn %q", opts.Backend, opts.DSN)
	}
	if opts.ConfigFile != filepath.Join(root, "assembly.toml") {
		t.Fatalf("assembly file = %q", opts.ConfigFile)
	}
	if opts.MCPConfig != filepath.Join(root, "mcp.json") {
		t.Fatalf("mcp config = %q", opts.MCPConfig)
	}
}
