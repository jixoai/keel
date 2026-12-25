package pluginassembly_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/pluginassembly"
	"github.com/jixoai/keel/internal/pluginhost"
	"github.com/jixoai/keel/internal/pluginregistry"
)

const (
	helperEnv             = "KEEL_ASSEMBLY_TEST_HELPER"
	helperAdvertiseEnv    = "KEEL_ASSEMBLY_ADVERTISE_VERSION"
	kernelHelperEnv       = "KEEL_ASSEMBLY_KERNEL_HELPER"
	kernelHelperPIDEnv    = "KEEL_ASSEMBLY_KERNEL_PID_FILE"
	kernelHelperStateEnv  = "KEEL_ASSEMBLY_KERNEL_STATE"
	kernelHelperExecEnv   = "KEEL_ASSEMBLY_KERNEL_EXECUTABLE"
	kernelHelperArgsEnv   = "KEEL_ASSEMBLY_KERNEL_ARGS"
	kernelHelperTestID    = "test.echo"
	kernelHelperTestVer   = "1.2.3"
	kernelHelperCapEnv    = "KEEL_ASSEMBLY_KERNEL_CAPABILITIES"
	helperDurableStoreEnv = "KEEL_ASSEMBLY_TEST_STORE"
)

// TestHelperPluginProcess is the re-executed plugin. It is not a normal test.
func TestHelperPluginProcess(t *testing.T) {
	if os.Getenv(helperEnv) != "1" {
		t.Skip("plugin helper process only")
	}
	var store pluginhost.IdempotencyStore = pluginhost.NewMemoryIdempotencyStore()
	durable := false
	if path := os.Getenv(helperDurableStoreEnv); path != "" {
		fileStore, err := pluginhost.NewFileIdempotencyStore(path, 0)
		if err != nil {
			t.Fatalf("open durable idempotency store: %v", err)
		}
		store = fileStore
		durable = true
	}
	handler := pluginhost.HandlerFunc(func(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
		switch method {
		case "echo":
			return params, nil
		case "pid":
			return json.Marshal(map[string]int{"pid": os.Getpid()})
		case "fail":
			return nil, errors.New("deterministic failure")
		case "hang":
			time.Sleep(time.Hour)
			return nil, nil
		default:
			return nil, fmt.Errorf("unknown method %q", method)
		}
	})
	opts := pluginhost.ServerOptions{Handler: handler, Idempotency: store, AllowEphemeralStore: !durable}
	if value := os.Getenv(helperAdvertiseEnv); value != "" {
		opts.Version = value
	}
	if err := pluginhost.Serve(context.Background(), opts); err != nil {
		t.Fatalf("serve helper plugin: %v", err)
	}
}

// TestHelperDetachedKernel starts a plugin through a supervisor, detaches the
// owner and exits, leaving a healthy child behind. The parent test then proves
// a fresh assembly adopts that child by PID.
func TestHelperDetachedKernel(t *testing.T) {
	if os.Getenv(kernelHelperEnv) != "1" {
		t.Skip("detached-kernel helper only")
	}
	stateDir := os.Getenv(kernelHelperStateEnv)
	executable := os.Getenv(kernelHelperExecEnv)
	pidFile := os.Getenv(kernelHelperPIDEnv)
	args := splitEnv(os.Getenv(kernelHelperArgsEnv))
	capabilities := splitEnv(os.Getenv(kernelHelperCapEnv))
	manifest := pluginregistry.Manifest{
		ID:           kernelHelperTestID,
		Version:      kernelHelperTestVer,
		Runtime:      pluginregistry.RuntimeProcess,
		Capabilities: capabilities,
		Executable:   executable,
		Args:         args,
	}
	supervisor, err := pluginhost.New(pluginhost.Options{
		Manifest:         manifest,
		StateDir:         stateDir,
		Env:              []string{helperEnv + "=1"},
		Restart:          pluginhost.RestartNever,
		HandshakeTimeout: 5 * time.Second,
		StopTimeout:      3 * time.Second,
	})
	if err != nil {
		t.Fatalf("new kernel helper supervisor: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := supervisor.Start(ctx); err != nil {
		t.Fatalf("start kernel helper plugin: %v", err)
	}
	pid := supervisor.PID()
	if err := supervisor.Detach(); err != nil {
		t.Fatalf("detach: %v", err)
	}
	if err := os.WriteFile(pidFile, []byte(strconv.Itoa(pid)), 0o600); err != nil {
		t.Fatalf("write pid file: %v", err)
	}
}

func splitEnv(value string) []string {
	if value == "" {
		return nil
	}
	var out []string
	for _, part := range filepath.SplitList(value) {
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func joinEnv(values []string) string { return strings.Join(values, string(os.PathListSeparator)) }

// execHelper re-executes this test binary as the detached-kernel helper.
func execHelper(t *testing.T, env ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(testExecutable(t), "-test.run=^TestHelperDetachedKernel$")
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start detached-kernel helper: %v", err)
	}
	return cmd
}

func testExecutable(t *testing.T) string {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("resolve test executable: %v", err)
	}
	return executable
}

func testSpec(t *testing.T, mutate func(*pluginassembly.Spec)) pluginassembly.Spec {
	t.Helper()
	spec := pluginassembly.Spec{
		ID:           kernelHelperTestID,
		Version:      kernelHelperTestVer,
		Executable:   testExecutable(t),
		Args:         []string{"-test.run=^TestHelperPluginProcess$"},
		Capabilities: []string{"echo", "tasks"},
		Enabled:      true,
		Env:          map[string]string{helperEnv: "1"},
	}
	if mutate != nil {
		mutate(&spec)
	}
	return spec
}

func secureTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatalf("chmod temp dir: %v", err)
	}
	return dir
}

func startAssembly(t *testing.T, opts pluginassembly.Options) *pluginassembly.Assembly {
	t.Helper()
	assembly, err := pluginassembly.New(opts)
	if err != nil {
		t.Fatalf("new assembly: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := assembly.Start(ctx); err != nil {
		t.Fatalf("start assembly: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer stopCancel()
		if err := assembly.Stop(stopCtx); err != nil {
			t.Errorf("stop assembly: %v", err)
		}
	})
	return assembly
}

func TestNewRefusesInvalidDeclarationsBeforeAnyChild(t *testing.T) {
	stateDir := secureTempDir(t)
	cases := []struct {
		name     string
		specs    []pluginassembly.Spec
		stateDir string
		want     error
		wantText string
	}{
		{
			name: "duplicate id",
			specs: []pluginassembly.Spec{
				testSpec(t, nil),
				testSpec(t, nil),
			},
			stateDir: stateDir,
			want:     pluginregistry.ErrDuplicateID,
		},
		{
			name: "duplicate capability provider",
			specs: []pluginassembly.Spec{
				testSpec(t, func(spec *pluginassembly.Spec) { spec.ID = "test.one" }),
				testSpec(t, func(spec *pluginassembly.Spec) { spec.ID = "test.two" }),
			},
			stateDir: stateDir,
			want:     pluginregistry.ErrDuplicateCapability,
		},
		{
			name: "shared library",
			specs: []pluginassembly.Spec{testSpec(t, func(spec *pluginassembly.Spec) {
				spec.Executable = "/opt/keel/plugins/search.so"
			})},
			stateDir: stateDir,
			want:     pluginregistry.ErrRuntimeCodeLoading,
		},
		{
			name: "relative executable",
			specs: []pluginassembly.Spec{testSpec(t, func(spec *pluginassembly.Spec) {
				spec.Executable = "./search"
			})},
			stateDir: stateDir,
			want:     pluginhost.ErrInvalidExecutable,
		},
		{
			name: "missing executable",
			specs: []pluginassembly.Spec{testSpec(t, func(spec *pluginassembly.Spec) {
				spec.Executable = filepath.Join(stateDir, "missing-plugin")
			})},
			stateDir: stateDir,
			want:     pluginhost.ErrInvalidExecutable,
		},
		{
			name: "inproc without executable",
			specs: []pluginassembly.Spec{pluginassembly.Spec{
				ID: "test.inproc", Version: "1.0.0", Enabled: true,
				Capabilities: []string{"x"}, Runtime: pluginregistry.RuntimeInProc,
			}},
			stateDir: stateDir,
			wantText: "compiled-in",
		},
		{
			name: "reserved supervisor env",
			specs: []pluginassembly.Spec{testSpec(t, func(spec *pluginassembly.Spec) {
				spec.Env["KEEL_PLUGIN_TOKEN"] = "spoof"
			})},
			stateDir: stateDir,
			wantText: "reserved",
		},
		{
			name:     "missing state dir",
			specs:    []pluginassembly.Spec{testSpec(t, nil)},
			stateDir: "",
			want:     pluginassembly.ErrSessionDirMissing,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			_, err := pluginassembly.New(pluginassembly.Options{Specs: test.specs, StateDir: test.stateDir})
			if test.want != nil && !errors.Is(err, test.want) {
				t.Fatalf("New error = %v, want %v", err, test.want)
			}
			if test.wantText != "" && (err == nil || !strings.Contains(err.Error(), test.wantText)) {
				t.Fatalf("New error = %v, want it to mention %q", err, test.wantText)
			}
		})
	}
}

func TestStartHandshakeCallAndStop(t *testing.T) {
	assembly := startAssembly(t, pluginassembly.Options{
		Specs:            []pluginassembly.Spec{testSpec(t, nil)},
		StateDir:         secureTempDir(t),
		HandshakeTimeout: 5 * time.Second,
		StopTimeout:      5 * time.Second,
	})
	if !assembly.Ready(kernelHelperTestID) {
		t.Fatalf("plugin is not ready: %+v", assembly.Statuses())
	}
	statuses := assembly.Statuses()
	if len(statuses) != 1 || statuses[0].PID <= 0 || statuses[0].State != "ready" ||
		len(statuses[0].Capabilities) != 2 {
		t.Fatalf("statuses = %+v", statuses)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	health, err := assembly.Call(ctx, kernelHelperTestID, "echo", map[string]string{"hello": "world"}, "call-1")
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if string(health.Data) != `{"hello":"world"}` {
		t.Fatalf("call data = %s", health.Data)
	}
	if err := assembly.Health(ctx, kernelHelperTestID); err != nil {
		t.Fatalf("health: %v", err)
	}
	if err := assembly.Stop(ctx); err != nil {
		t.Fatalf("stop: %v", err)
	}
	statuses = assembly.Statuses()
	if len(statuses) != 1 || statuses[0].Ready || statuses[0].State != "stopped" {
		t.Fatalf("statuses after stop = %+v", statuses)
	}
	if err := assembly.Stop(ctx); err != nil {
		t.Fatalf("second stop: %v", err)
	}
	if _, err := assembly.Call(ctx, kernelHelperTestID, "echo", nil, "after-stop"); !errors.Is(err, pluginassembly.ErrAssemblyClosed) {
		t.Fatalf("call after stop error = %v, want ErrAssemblyClosed", err)
	}
}

func TestHandshakeMismatchIsUnroutable(t *testing.T) {
	spec := testSpec(t, func(spec *pluginassembly.Spec) {
		spec.Env[helperAdvertiseEnv] = "9.9.9"
	})
	assembly := startAssembly(t, pluginassembly.Options{
		Specs:            []pluginassembly.Spec{spec},
		StateDir:         secureTempDir(t),
		HandshakeTimeout: 3 * time.Second,
		StopTimeout:      3 * time.Second,
	})
	if assembly.Ready(kernelHelperTestID) {
		t.Fatal("a version-mismatched plugin was reported ready")
	}
	statuses := assembly.Statuses()
	if len(statuses) != 1 || statuses[0].Ready || statuses[0].LastError == "" {
		t.Fatalf("statuses = %+v", statuses)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := assembly.Call(ctx, kernelHelperTestID, "echo", nil, "mismatch"); !errors.Is(err, pluginassembly.ErrPluginUnavailable) {
		t.Fatalf("call error = %v, want ErrPluginUnavailable", err)
	}
	if _, err := assembly.Call(ctx, "unknown.plugin", "echo", nil, "x"); !errors.Is(err, pluginassembly.ErrUnknownPlugin) {
		t.Fatalf("unknown plugin error = %v, want ErrUnknownPlugin", err)
	}
}

func TestKernelRestartAttachesExistingChild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the detached-owner seam is exercised on Unix; Windows real-machine verification is Owner-owned")
	}
	stateDir := secureTempDir(t)
	pidFile := filepath.Join(t.TempDir(), "plugin.pid")
	executable := testExecutable(t)
	args := []string{"-test.run=^TestHelperPluginProcess$"}
	capabilities := []string{"echo", "tasks"}
	cmd := execHelper(t,
		kernelHelperEnv+"=1",
		kernelHelperStateEnv+"="+stateDir,
		kernelHelperExecEnv+"="+executable,
		kernelHelperPIDEnv+"="+pidFile,
		kernelHelperArgsEnv+"="+joinEnv(args),
		kernelHelperCapEnv+"="+joinEnv(capabilities),
	)
	if err := cmd.Wait(); err != nil {
		t.Fatalf("detached-kernel helper: %v", err)
	}
	pidBytes, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("read pid file: %v", err)
	}
	pid, err := strconv.Atoi(string(pidBytes))
	if err != nil || pid <= 0 {
		t.Fatalf("pid file = %q: %v", pidBytes, err)
	}

	// A fresh assembly (the restarted kernel) adopts the healthy child.
	assembly := startAssembly(t, pluginassembly.Options{
		Specs:            []pluginassembly.Spec{testSpec(t, nil)},
		StateDir:         stateDir,
		HandshakeTimeout: 5 * time.Second,
		StopTimeout:      5 * time.Second,
	})
	statuses := assembly.Statuses()
	if len(statuses) != 1 || !statuses[0].Ready {
		t.Fatalf("attached statuses = %+v", statuses)
	}
	if statuses[0].PID != pid {
		t.Fatalf("attached pid = %d, want the surviving child %d", statuses[0].PID, pid)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := assembly.Call(ctx, kernelHelperTestID, "echo", map[string]int{"n": 1}, "restart-1"); err != nil {
		t.Fatalf("call after attach: %v", err)
	}
}

func TestDisabledInprocDeclarationIsIgnored(t *testing.T) {
	assembly, err := pluginassembly.New(pluginassembly.Options{
		StateDir: secureTempDir(t),
		Specs: []pluginassembly.Spec{
			{ID: "keel.legacy", Runtime: pluginregistry.RuntimeInProc, Enabled: false},
			{ID: "keel.other", Runtime: pluginregistry.RuntimeInProc, Enabled: false, Capabilities: []string{"x"}},
		},
	})
	if err != nil {
		t.Fatalf("disabled inproc declarations blocked the assembly: %v", err)
	}
	if len(assembly.Statuses()) != 0 {
		t.Fatalf("disabled declarations were assembled: %+v", assembly.Statuses())
	}
	// The same declarations next to an enabled process plugin must not fail.
	assembly, err = pluginassembly.New(pluginassembly.Options{
		StateDir: secureTempDir(t),
		Specs: []pluginassembly.Spec{
			testSpec(t, nil),
			{ID: "keel.legacy", Runtime: pluginregistry.RuntimeInProc, Enabled: false},
		},
	})
	if err != nil {
		t.Fatalf("disabled inproc declaration blocked an enabled process plugin: %v", err)
	}
	statuses := assembly.Statuses()
	if len(statuses) != 1 || statuses[0].ID != kernelHelperTestID {
		t.Fatalf("statuses = %+v", statuses)
	}
}
