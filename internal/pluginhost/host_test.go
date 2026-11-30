package pluginhost_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/pluginhost"
	"github.com/jixoai/keel/internal/pluginregistry"
)

func testManifest(t *testing.T) pluginregistry.Manifest {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("resolve test executable: %v", err)
	}
	return pluginregistry.Manifest{
		ID:           "test.echo",
		Version:      "1.2.3",
		Runtime:      pluginregistry.RuntimeProcess,
		Capabilities: []string{"echo", "tasks"},
		Executable:   executable,
		Args:         []string{"-test.run=^TestHelperPluginProcess$"},
	}
}

func testOptions(t *testing.T, mutate func(*pluginhost.Options)) pluginhost.Options {
	t.Helper()
	opts := pluginhost.Options{
		Manifest:         testManifest(t),
		StateDir:         t.TempDir(),
		Env:              []string{helperEnv + "=1"},
		Restart:          pluginhost.RestartNever,
		RestartBackoff:   20 * time.Millisecond,
		MaxRestarts:      3,
		HandshakeTimeout: 3 * time.Second,
		StopTimeout:      3 * time.Second,
		CallTimeout:      3 * time.Second,
	}
	if mutate != nil {
		mutate(&opts)
	}
	return opts
}

func startSupervisor(t *testing.T, opts pluginhost.Options) *pluginhost.Supervisor {
	t.Helper()
	supervisor, err := pluginhost.New(opts)
	if err != nil {
		t.Fatalf("new supervisor: %v", err)
	}
	t.Cleanup(func() {
		_ = supervisor.Stop(context.Background())
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := supervisor.Start(ctx); err != nil {
		t.Fatalf("start supervisor: %v", err)
	}
	return supervisor
}

func callContext(t *testing.T) (context.Context, context.CancelFunc) {
	t.Helper()
	return context.WithTimeout(context.Background(), 10*time.Second)
}

func waitFor(t *testing.T, timeout time.Duration, description string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if condition() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", description)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func decodePID(t *testing.T, result pluginhost.Result) int {
	t.Helper()
	var payload struct {
		PID int `json:"pid"`
	}
	if err := json.Unmarshal(result.Data, &payload); err != nil {
		t.Fatalf("decode pid result %s: %v", result.Data, err)
	}
	return payload.PID
}

func TestStartHandshakeHealthAndCall(t *testing.T) {
	opts := testOptions(t, nil)
	supervisor := startSupervisor(t, opts)
	handshake := supervisor.Handshake()
	if handshake.ID != opts.Manifest.ID || handshake.Version != opts.Manifest.Version {
		t.Fatalf("handshake = %+v", handshake)
	}
	if handshake.PID <= 0 || handshake.PID != supervisor.PID() {
		t.Fatalf("handshake pid %d, supervisor pid %d", handshake.PID, supervisor.PID())
	}
	ctx, cancel := callContext(t)
	defer cancel()
	if err := supervisor.Health(ctx); err != nil {
		t.Fatalf("health: %v", err)
	}
	result, err := supervisor.Call(ctx, "echo", map[string]string{"hello": "world"}, pluginhost.CallOptions{Key: "echo-1"})
	if err != nil {
		t.Fatalf("echo: %v", err)
	}
	if result.Key != "echo-1" || result.RequestID == "" || result.Duplicate {
		t.Fatalf("result = %+v", result)
	}
	if string(result.Data) != `{"hello":"world"}` {
		t.Fatalf("echo data = %s", result.Data)
	}
	pid := decodePID(t, mustCall(t, supervisor, "pid", "pid-1"))
	if pid != supervisor.PID() {
		t.Fatalf("plugin pid %d, supervisor pid %d", pid, supervisor.PID())
	}
	if err := supervisor.Stop(ctx); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if status := supervisor.Status(); status.State != pluginhost.StateStopped {
		t.Fatalf("status after stop = %+v", status)
	}
	if err := supervisor.Stop(ctx); err != nil {
		t.Fatalf("second stop: %v", err)
	}
}

func mustCall(t *testing.T, supervisor *pluginhost.Supervisor, method, key string) pluginhost.Result {
	t.Helper()
	ctx, cancel := callContext(t)
	defer cancel()
	result, err := supervisor.Call(ctx, method, nil, pluginhost.CallOptions{Key: key})
	if err != nil {
		t.Fatalf("call %s: %v", method, err)
	}
	return result
}

func TestHandshakeComparesCapabilitiesAsASet(t *testing.T) {
	opts := testOptions(t, func(opts *pluginhost.Options) {
		opts.Env = append(opts.Env, "KEEL_PLUGIN_TEST_ADVERTISE_CAPABILITIES=tasks,echo")
	})
	supervisor := startSupervisor(t, opts)
	handshake := supervisor.Handshake()
	if len(handshake.Capabilities) != 2 {
		t.Fatalf("capabilities = %v", handshake.Capabilities)
	}
	ctx, cancel := callContext(t)
	defer cancel()
	if err := supervisor.Health(ctx); err != nil {
		t.Fatalf("health: %v", err)
	}
}

func TestStartRefusesHandshakeMismatch(t *testing.T) {
	cases := []struct {
		name  string
		env   string
		field string
	}{
		{name: "id", env: "KEEL_PLUGIN_TEST_ADVERTISE_ID=other.plugin", field: "id"},
		{name: "version", env: "KEEL_PLUGIN_TEST_ADVERTISE_VERSION=9.9.9", field: "version"},
		{name: "capabilities", env: "KEEL_PLUGIN_TEST_ADVERTISE_CAPABILITIES=echo", field: "capabilities"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			opts := testOptions(t, func(opts *pluginhost.Options) {
				opts.Env = append(opts.Env, test.env)
			})
			supervisor, err := pluginhost.New(opts)
			if err != nil {
				t.Fatalf("new supervisor: %v", err)
			}
			t.Cleanup(func() {
				_ = supervisor.Stop(context.Background())
			})
			ctx, cancel := callContext(t)
			defer cancel()
			err = supervisor.Start(ctx)
			if !errors.Is(err, pluginhost.ErrHandshake) {
				t.Fatalf("start = %v, want ErrHandshake", err)
			}
			var handshakeErr *pluginhost.HandshakeError
			if !errors.As(err, &handshakeErr) || handshakeErr.Field != test.field {
				t.Fatalf("handshake error = %#v, want field %s", err, test.field)
			}
			if status := supervisor.Status(); status.State != pluginhost.StateFailed {
				t.Fatalf("status = %+v", status)
			}
		})
	}
}

func TestStartRefusesSecondLiveProcess(t *testing.T) {
	opts := testOptions(t, nil)
	first := startSupervisor(t, opts)
	pid := first.PID()

	second, err := pluginhost.New(opts)
	if err != nil {
		t.Fatalf("new second supervisor: %v", err)
	}
	t.Cleanup(func() {
		_ = second.Stop(context.Background())
	})
	ctx, cancel := callContext(t)
	defer cancel()
	if err := second.Start(ctx); !errors.Is(err, pluginhost.ErrAlreadyRunning) {
		t.Fatalf("second start = %v, want ErrAlreadyRunning", err)
	}
	if first.PID() != pid {
		t.Fatalf("first pid changed from %d to %d", pid, first.PID())
	}
	if err := first.Health(ctx); err != nil {
		t.Fatalf("first supervisor health after refusal: %v", err)
	}
	decodePID(t, mustCall(t, first, "pid", "still-first"))
}

func TestStartRefusesToDuplicateAMismatchedProcess(t *testing.T) {
	opts := testOptions(t, nil)
	first := startSupervisor(t, opts)
	pid := first.PID()

	mismatched := opts
	mismatched.Manifest.Version = "9.9.9"
	second, err := pluginhost.New(mismatched)
	if err != nil {
		t.Fatalf("new second supervisor: %v", err)
	}
	t.Cleanup(func() {
		_ = second.Stop(context.Background())
	})
	ctx, cancel := callContext(t)
	defer cancel()
	if err := second.Start(ctx); !errors.Is(err, pluginhost.ErrExistingProcess) {
		t.Fatalf("second start = %v, want ErrExistingProcess", err)
	}
	if first.PID() != pid {
		t.Fatalf("first pid changed from %d to %d", pid, first.PID())
	}
	if err := first.Health(ctx); err != nil {
		t.Fatalf("first supervisor health: %v", err)
	}
}

func TestReconnectAndAttachKeepTheSameProcess(t *testing.T) {
	opts := testOptions(t, nil)
	supervisor := startSupervisor(t, opts)
	pid := supervisor.PID()
	ctx, cancel := callContext(t)
	defer cancel()

	if err := supervisor.Reconnect(ctx); err != nil {
		t.Fatalf("reconnect: %v", err)
	}
	if supervisor.PID() != pid {
		t.Fatalf("reconnect changed pid from %d to %d", pid, supervisor.PID())
	}
	if got := decodePID(t, mustCall(t, supervisor, "pid", "pid-after-reconnect")); got != pid {
		t.Fatalf("plugin pid after reconnect = %d, want %d", got, pid)
	}

	attached, err := pluginhost.Attach(ctx, opts)
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	t.Cleanup(func() {
		_ = attached.Stop(context.Background())
	})
	if attached.PID() != pid {
		t.Fatalf("attach adopted pid %d, want %d", attached.PID(), pid)
	}
	if !attached.Status().Attached {
		t.Fatal("attached supervisor is not marked attached")
	}
	if err := attached.Health(ctx); err != nil {
		t.Fatalf("attached health: %v", err)
	}
	if got := decodePID(t, mustCall(t, attached, "pid", "pid-from-attached")); got != pid {
		t.Fatalf("attached plugin pid = %d, want %d", got, pid)
	}
	if err := attached.Stop(ctx); err != nil {
		t.Fatalf("attached stop: %v", err)
	}
	if status := attached.Status(); status.State != pluginhost.StateStopped {
		t.Fatalf("attached status = %+v", status)
	}
}

func TestInterruptedCallIsUnknownAndResolvable(t *testing.T) {
	opts := testOptions(t, nil)
	supervisor := startSupervisor(t, opts)
	ctx, cancel := callContext(t)
	defer cancel()

	result, err := supervisor.Call(ctx, "drop", nil, pluginhost.CallOptions{Key: "drop-key"})
	if !errors.Is(err, pluginhost.ErrOutcomeUnknown) {
		t.Fatalf("drop = %v, want ErrOutcomeUnknown", err)
	}
	var unknown *pluginhost.UnknownOutcomeError
	if !errors.As(err, &unknown) {
		t.Fatalf("drop error type = %T", err)
	}
	if unknown.RequestID == "" || unknown.Key != "drop-key" {
		t.Fatalf("unknown outcome identity = %+v", unknown)
	}
	if result.Key != "drop-key" || result.RequestID == "" {
		t.Fatalf("result identity = %+v", result)
	}

	resolved, found, err := supervisor.Resolve(ctx, "drop-key")
	if err != nil {
		t.Fatalf("resolve dropped key: %v", err)
	}
	if found {
		t.Fatalf("dropped call was recorded as completed: %+v", resolved)
	}

	first, err := supervisor.Call(ctx, "increment", nil, pluginhost.CallOptions{Key: "drop-key"})
	if err != nil {
		t.Fatalf("retry increment: %v", err)
	}
	second, err := supervisor.Call(ctx, "increment", nil, pluginhost.CallOptions{Key: "drop-key"})
	if err != nil {
		t.Fatalf("duplicate increment: %v", err)
	}
	if !second.Duplicate {
		t.Fatalf("second reply was not marked duplicate: %+v", second)
	}
	if string(first.Data) != string(second.Data) {
		t.Fatalf("duplicate result %s, want %s", second.Data, first.Data)
	}
	resolved, found, err = supervisor.Resolve(ctx, "drop-key")
	if err != nil || !found {
		t.Fatalf("resolve completed key = %+v, %v, %v", resolved, found, err)
	}
	if string(resolved.Data) != string(first.Data) {
		t.Fatalf("resolved result %s, want %s", resolved.Data, first.Data)
	}
	calls := mustCall(t, supervisor, "calls", "calls-key")
	if string(calls.Data) != `{"count":1}` {
		t.Fatalf("handler executions = %s, want one", calls.Data)
	}
}

func TestKnownFailureIsRecordedAndReplayed(t *testing.T) {
	opts := testOptions(t, nil)
	supervisor := startSupervisor(t, opts)
	ctx, cancel := callContext(t)
	defer cancel()

	_, err := supervisor.Call(ctx, "fail", nil, pluginhost.CallOptions{Key: "fail-key"})
	var pluginErr *pluginhost.PluginError
	if !errors.As(err, &pluginErr) {
		t.Fatalf("fail call = %v, want *PluginError", err)
	}
	if errors.Is(err, pluginhost.ErrOutcomeUnknown) {
		t.Fatalf("known failure classified as unknown: %v", err)
	}
	second, err := supervisor.Call(ctx, "fail", nil, pluginhost.CallOptions{Key: "fail-key"})
	if !errors.As(err, &pluginErr) {
		t.Fatalf("duplicate fail call = %v, want *PluginError", err)
	}
	if !second.Duplicate {
		t.Fatalf("duplicate known failure was not marked duplicate: %+v", second)
	}
	resolved, found, err := supervisor.Resolve(ctx, "fail-key")
	if !found {
		t.Fatalf("known failure was not found: %+v, %v", resolved, err)
	}
	if !errors.As(err, &pluginErr) {
		t.Fatalf("resolve known failure = %v, want *PluginError", err)
	}
}

func TestProcessExitIsUnknownThenRestarts(t *testing.T) {
	opts := testOptions(t, func(opts *pluginhost.Options) {
		opts.Restart = pluginhost.RestartOnFailure
		opts.RestartBackoff = 20 * time.Millisecond
		opts.MaxRestarts = 3
	})
	supervisor := startSupervisor(t, opts)
	oldPID := supervisor.PID()
	ctx, cancel := callContext(t)
	defer cancel()

	if _, err := supervisor.Call(ctx, "exit", nil, pluginhost.CallOptions{Key: "exit-key"}); !errors.Is(err, pluginhost.ErrOutcomeUnknown) {
		t.Fatalf("exit call = %v, want ErrOutcomeUnknown", err)
	}
	waitFor(t, 5*time.Second, "plugin restart", func() bool {
		status := supervisor.Status()
		return status.State == pluginhost.StateReady && status.Restarts >= 1 && status.PID != 0 && status.PID != oldPID
	})
	if err := supervisor.Health(ctx); err != nil {
		t.Fatalf("health after restart: %v", err)
	}
	if _, found, err := supervisor.Resolve(ctx, "exit-key"); err != nil {
		t.Fatalf("resolve after restart: %v", err)
	} else if found {
		t.Fatal("a new process reported the old process's interrupted call as completed")
	}
	pid := decodePID(t, mustCall(t, supervisor, "pid", "pid-after-restart"))
	if pid != supervisor.PID() {
		t.Fatalf("plugin pid %d, supervisor pid %d", pid, supervisor.PID())
	}
	if pid == oldPID {
		t.Fatalf("plugin pid did not change after restart: %d", pid)
	}
}

func TestRestartPolicy(t *testing.T) {
	cases := []struct {
		name        string
		policy      pluginhost.RestartPolicy
		exitCode    string
		wantRestart bool
	}{
		{name: "on-failure restarts a crash", policy: pluginhost.RestartOnFailure, exitCode: "7", wantRestart: true},
		{name: "on-failure keeps a clean exit failed", policy: pluginhost.RestartOnFailure, exitCode: "0", wantRestart: false},
		{name: "always restarts a clean exit", policy: pluginhost.RestartAlways, exitCode: "0", wantRestart: true},
		{name: "never keeps a crash failed", policy: pluginhost.RestartNever, exitCode: "7", wantRestart: false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			opts := testOptions(t, func(opts *pluginhost.Options) {
				opts.Restart = test.policy
				opts.RestartBackoff = 20 * time.Millisecond
				opts.MaxRestarts = 1
				opts.Env = append(opts.Env, "KEEL_PLUGIN_TEST_EXIT_CODE="+test.exitCode)
			})
			supervisor := startSupervisor(t, opts)
			oldPID := supervisor.PID()
			ctx, cancel := callContext(t)
			defer cancel()
			if _, err := supervisor.Call(ctx, "exit", nil, pluginhost.CallOptions{Key: "policy-exit"}); !errors.Is(err, pluginhost.ErrOutcomeUnknown) {
				t.Fatalf("exit call = %v, want ErrOutcomeUnknown", err)
			}
			if test.wantRestart {
				waitFor(t, 5*time.Second, "restart", func() bool {
					status := supervisor.Status()
					return status.State == pluginhost.StateReady && status.PID != 0 && status.PID != oldPID && status.Restarts == 1
				})
				if err := supervisor.Health(ctx); err != nil {
					t.Fatalf("health after restart: %v", err)
				}
				return
			}
			waitFor(t, 5*time.Second, "failed state", func() bool {
				return supervisor.Status().State == pluginhost.StateFailed
			})
			if status := supervisor.Status(); status.PID != 0 || status.Restarts != 0 {
				t.Fatalf("status after permanent exit = %+v", status)
			}
			if _, err := supervisor.Call(ctx, "echo", nil, pluginhost.CallOptions{Key: "after-exit"}); !errors.Is(err, pluginhost.ErrUnavailable) {
				t.Fatalf("call after permanent exit = %v, want ErrUnavailable", err)
			}
		})
	}
}

func TestStopRemovesStateAndRefusesAttach(t *testing.T) {
	opts := testOptions(t, nil)
	supervisor := startSupervisor(t, opts)
	stateDir := filepath.Join(opts.StateDir, opts.Manifest.ID)
	rendezvous := filepath.Join(stateDir, "plugin.json")
	token := filepath.Join(stateDir, "token")
	for _, path := range []string{rendezvous, token} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("state file %s: %v", path, err)
		}
	}
	ctx, cancel := callContext(t)
	defer cancel()
	if err := supervisor.Stop(ctx); err != nil {
		t.Fatalf("stop: %v", err)
	}
	for _, path := range []string{rendezvous, token} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("state file %s survived stop: %v", path, err)
		}
	}
	if _, err := pluginhost.Attach(ctx, opts); err == nil {
		t.Fatal("attach succeeded after stop")
	}
}

func TestAttachRejectsWrongToken(t *testing.T) {
	opts := testOptions(t, nil)
	supervisor := startSupervisor(t, opts)
	tokenPath := filepath.Join(opts.StateDir, opts.Manifest.ID, "token")
	if err := os.WriteFile(tokenPath, []byte(strings.Repeat("0", 64)+"\n"), 0o600); err != nil {
		t.Fatalf("replace token: %v", err)
	}
	ctx, cancel := callContext(t)
	defer cancel()
	if _, err := pluginhost.Attach(ctx, opts); !errors.Is(err, pluginhost.ErrHandshake) {
		t.Fatalf("attach with wrong token = %v, want ErrHandshake", err)
	}
	if err := supervisor.Health(ctx); err != nil {
		t.Fatalf("original supervisor health after wrong-token attach: %v", err)
	}
}

func TestConcurrentCallsSerializeOnOneClient(t *testing.T) {
	opts := testOptions(t, nil)
	supervisor := startSupervisor(t, opts)
	ctx, cancel := callContext(t)
	defer cancel()

	var wait sync.WaitGroup
	failures := make(chan error, 12)
	for index := 0; index < 12; index++ {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			key := fmt.Sprintf("concurrent-%d", index)
			result, err := supervisor.Call(ctx, "echo", map[string]int{"n": index}, pluginhost.CallOptions{Key: key})
			if err != nil {
				failures <- err
				return
			}
			if string(result.Data) != fmt.Sprintf(`{"n":%d}`, index) {
				failures <- fmt.Errorf("call %d data = %s", index, result.Data)
			}
		}(index)
	}
	wait.Wait()
	close(failures)
	for err := range failures {
		t.Fatal(err)
	}
}
