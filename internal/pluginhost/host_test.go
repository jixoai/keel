package pluginhost_test

import (
	"bytes"
	"context"
	"encoding/json"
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
	stateDir := t.TempDir()
	if err := os.Chmod(stateDir, 0o700); err != nil {
		t.Fatalf("secure test state dir: %v", err)
	}
	opts := pluginhost.Options{
		Manifest:         testManifest(t),
		StateDir:         stateDir,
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

func mustSessionCall(t *testing.T, session *pluginhost.Session, method, key string) pluginhost.Result {
	t.Helper()
	ctx, cancel := callContext(t)
	defer cancel()
	result, err := session.Call(ctx, method, nil, pluginhost.CallOptions{Key: key})
	if err != nil {
		t.Fatalf("session call %s: %v", method, err)
	}
	return result
}

func TestStartHandshakeHealthAndCall(t *testing.T) {
	opts := testOptions(t, nil)
	supervisor := startSupervisor(t, opts)
	handshake := supervisor.Handshake()
	if handshake.ID != opts.Manifest.ID || handshake.Version != opts.Manifest.Version {
		t.Fatalf("handshake = %+v", handshake)
	}
	if handshake.RunID == "" || handshake.RunID != supervisor.Status().RunID {
		t.Fatalf("handshake run id %q, status run id %q", handshake.RunID, supervisor.Status().RunID)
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
			if status := supervisor.Status(); status.State != pluginhost.StateFailed || status.Restarts != 0 {
				t.Fatalf("status = %+v", status)
			}
		})
	}
}

func TestStartAndAttachRefuseAConcurrentOwner(t *testing.T) {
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
	if _, err := pluginhost.Attach(ctx, opts); !errors.Is(err, pluginhost.ErrAlreadyRunning) {
		t.Fatalf("attach while owned = %v, want ErrAlreadyRunning", err)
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
	if err := first.Detach(); err != nil {
		t.Fatalf("detach first owner: %v", err)
	}
	t.Cleanup(func() {
		owner, err := pluginhost.Attach(context.Background(), opts)
		if err == nil {
			_ = owner.Stop(context.Background())
		} else if process, findErr := os.FindProcess(pid); findErr == nil {
			_ = process.Kill()
		}
	})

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
	session, err := pluginhost.DialPlugin(ctx, opts.Manifest, opts.StateDir, pluginhost.DialOptions{})
	if err != nil {
		t.Fatalf("dial surviving plugin: %v", err)
	}
	defer session.Close()
	if session.PID() != pid {
		t.Fatalf("surviving pid %d, want %d", session.PID(), pid)
	}
}

func TestReconnectDialAndAttachKeepTheSameProcess(t *testing.T) {
	opts := testOptions(t, nil)
	supervisor := startSupervisor(t, opts)
	pid := supervisor.PID()
	ctx, cancel := callContext(t)
	defer cancel()

	session, err := pluginhost.DialPlugin(ctx, opts.Manifest, opts.StateDir, pluginhost.DialOptions{})
	if err != nil {
		t.Fatalf("dial-only session: %v", err)
	}
	if session.PID() != pid || session.RunID() != supervisor.Status().RunID {
		t.Fatalf("session identity pid=%d run=%s", session.PID(), session.RunID())
	}
	if got := decodePID(t, mustSessionCall(t, session, "pid", "pid-from-dial")); got != pid {
		t.Fatalf("dial-only plugin pid = %d, want %d", got, pid)
	}
	_ = session.Close()

	if err := supervisor.Reconnect(ctx); err != nil {
		t.Fatalf("reconnect: %v", err)
	}
	if supervisor.PID() != pid {
		t.Fatalf("reconnect changed pid from %d to %d", pid, supervisor.PID())
	}

	if err := supervisor.Detach(); err != nil {
		t.Fatalf("detach: %v", err)
	}
	if status := supervisor.Status(); status.State != pluginhost.StateDetached || !status.Detached {
		t.Fatalf("detached status = %+v", status)
	}
	surviving, err := pluginhost.DialPlugin(ctx, opts.Manifest, opts.StateDir, pluginhost.DialOptions{})
	if err != nil {
		t.Fatalf("dial after detach: %v", err)
	}
	if surviving.PID() != pid {
		t.Fatalf("surviving pid = %d, want %d", surviving.PID(), pid)
	}
	_ = surviving.Close()

	attached, err := pluginhost.Attach(ctx, opts)
	if err != nil {
		t.Fatalf("attach after detach: %v", err)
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
}

func TestInterruptedCallIsUnknownAndResolvable(t *testing.T) {
	opts := testOptions(t, nil)
	supervisor := startSupervisor(t, opts)
	ctx, cancel := callContext(t)
	defer cancel()

	result, err := supervisor.Call(ctx, "unstable", nil, pluginhost.CallOptions{Key: "unstable-key"})
	if !errors.Is(err, pluginhost.ErrOutcomeUnknown) {
		t.Fatalf("unstable = %v, want ErrOutcomeUnknown", err)
	}
	var unknown *pluginhost.UnknownOutcomeError
	if !errors.As(err, &unknown) {
		t.Fatalf("unstable error type = %T", err)
	}
	if unknown.RequestID == "" || unknown.Key != "unstable-key" || unknown.Method != "unstable" {
		t.Fatalf("unknown outcome identity = %+v", unknown)
	}
	if result.Key != "unstable-key" || result.RequestID == "" {
		t.Fatalf("result identity = %+v", result)
	}

	resolved, found, err := supervisor.Resolve(ctx, "unstable", "unstable-key")
	if err != nil {
		t.Fatalf("resolve dropped key: %v", err)
	}
	if found {
		t.Fatalf("dropped call was recorded as completed: %+v", resolved)
	}

	first, err := supervisor.Call(ctx, "unstable", nil, pluginhost.CallOptions{Key: "unstable-key"})
	if err != nil {
		t.Fatalf("retry unstable: %v", err)
	}
	second, err := supervisor.Call(ctx, "unstable", nil, pluginhost.CallOptions{Key: "unstable-key"})
	if err != nil {
		t.Fatalf("duplicate unstable: %v", err)
	}
	if !second.Duplicate {
		t.Fatalf("second reply was not marked duplicate: %+v", second)
	}
	if string(first.Data) != string(second.Data) {
		t.Fatalf("duplicate result %s, want %s", second.Data, first.Data)
	}
	resolved, found, err = supervisor.Resolve(ctx, "unstable", "unstable-key")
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

func TestIdempotencyScopeRejectsDifferentMethodAndParams(t *testing.T) {
	opts := testOptions(t, nil)
	supervisor := startSupervisor(t, opts)
	ctx, cancel := callContext(t)
	defer cancel()

	first, err := supervisor.Call(ctx, "echo", map[string]int{"value": 1}, pluginhost.CallOptions{Key: "scope-key"})
	if err != nil {
		t.Fatalf("first scoped call: %v", err)
	}
	if string(first.Data) != `{"value":1}` {
		t.Fatalf("first data = %s", first.Data)
	}

	if _, err := supervisor.Call(ctx, "echo", map[string]int{"value": 2}, pluginhost.CallOptions{Key: "scope-key"}); !errors.Is(err, pluginhost.ErrIdempotencyConflict) {
		t.Fatalf("different params = %v, want ErrIdempotencyConflict", err)
	}
	if _, err := supervisor.Call(ctx, "calls", nil, pluginhost.CallOptions{Key: "scope-key"}); !errors.Is(err, pluginhost.ErrIdempotencyConflict) {
		t.Fatalf("different method = %v, want ErrIdempotencyConflict", err)
	}
	if _, found, err := supervisor.Resolve(ctx, "calls", "scope-key"); !errors.Is(err, pluginhost.ErrIdempotencyConflict) || found {
		t.Fatalf("resolve different method = found=%v err=%v, want conflict", found, err)
	}
	resolved, found, err := supervisor.Resolve(ctx, "echo", "scope-key")
	if err != nil || !found {
		t.Fatalf("resolve correct method = %+v, %v, %v", resolved, found, err)
	}
	if string(resolved.Data) != `{"value":1}` {
		t.Fatalf("resolved data = %s", resolved.Data)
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
	resolved, found, err := supervisor.Resolve(ctx, "fail", "fail-key")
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
	oldToken, err := pluginhost.ReadPluginToken(opts.StateDir, opts.Manifest.ID)
	if err != nil {
		t.Fatalf("read initial token: %v", err)
	}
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
	newToken, err := pluginhost.ReadPluginToken(opts.StateDir, opts.Manifest.ID)
	if err != nil {
		t.Fatalf("read restarted token: %v", err)
	}
	if newToken == oldToken {
		t.Fatal("token did not rotate on restart")
	}
	if _, found, err := supervisor.Resolve(ctx, "exit", "exit-key"); err != nil {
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

func TestDialRejectsWrongToken(t *testing.T) {
	opts := testOptions(t, nil)
	supervisor := startSupervisor(t, opts)
	original, err := pluginhost.ReadPluginToken(opts.StateDir, opts.Manifest.ID)
	if err != nil {
		t.Fatalf("read token: %v", err)
	}
	tokenPath, err := pluginhost.TokenFile(opts.StateDir, opts.Manifest.ID)
	if err != nil {
		t.Fatalf("token path: %v", err)
	}
	if err := os.WriteFile(tokenPath, []byte(strings.Repeat("0", 64)+"\n"), 0o600); err != nil {
		t.Fatalf("replace token: %v", err)
	}
	ctx, cancel := callContext(t)
	defer cancel()
	if _, err := pluginhost.DialPlugin(ctx, opts.Manifest, opts.StateDir, pluginhost.DialOptions{}); !errors.Is(err, pluginhost.ErrHandshake) {
		t.Fatalf("dial with wrong token = %v, want ErrHandshake", err)
	}
	if err := os.WriteFile(tokenPath, []byte(original+"\n"), 0o600); err != nil {
		t.Fatalf("restore token: %v", err)
	}
	if err := supervisor.Health(ctx); err != nil {
		t.Fatalf("original supervisor health after wrong-token dial: %v", err)
	}
}

func TestMissingTokenFailsDialButNotOwner(t *testing.T) {
	opts := testOptions(t, nil)
	supervisor := startSupervisor(t, opts)
	tokenPath, err := pluginhost.TokenFile(opts.StateDir, opts.Manifest.ID)
	if err != nil {
		t.Fatalf("token path: %v", err)
	}
	if err := os.Remove(tokenPath); err != nil {
		t.Fatalf("remove token: %v", err)
	}
	ctx, cancel := callContext(t)
	defer cancel()
	if _, err := pluginhost.DialPlugin(ctx, opts.Manifest, opts.StateDir, pluginhost.DialOptions{}); err == nil {
		t.Fatal("dial succeeded without a token file")
	}
	if err := supervisor.Health(ctx); err != nil {
		t.Fatalf("owner health after token loss: %v", err)
	}
}

func TestMalformedAndOversizedFramesDoNotKillThePlugin(t *testing.T) {
	opts := testOptions(t, nil)
	supervisor := startSupervisor(t, opts)
	endpoint := supervisor.Endpoint()
	if endpoint.IsZero() {
		t.Fatal("supervisor has no endpoint")
	}

	conn, err := net.Dial(endpoint.Network, endpoint.Address)
	if err != nil {
		t.Fatalf("raw dial: %v", err)
	}
	if _, err := conn.Write([]byte("{not-json\n")); err != nil {
		t.Fatalf("write malformed frame: %v", err)
	}
	buffer := make([]byte, 256)
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, _ = conn.Read(buffer) // an error reply is acceptable; the server must not keep serving
	if _, err := conn.Read(buffer); err == nil {
		t.Fatal("server kept a malformed-handshake connection open")
	}
	_ = conn.Close()

	oversized, err := net.Dial(endpoint.Network, endpoint.Address)
	if err != nil {
		t.Fatalf("raw dial oversized: %v", err)
	}
	frame := bytes.Repeat([]byte("x"), pluginhost.MaxFrameBytes+1)
	frame = append(frame, '\n')
	_, _ = oversized.Write(frame) // the server may close mid-write; closure is the assertion
	_ = oversized.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := oversized.Read(buffer); err == nil {
		t.Fatal("server kept an oversized-frame connection open")
	}
	_ = oversized.Close()

	ctx, cancel := callContext(t)
	defer cancel()
	if err := supervisor.Health(ctx); err != nil {
		t.Fatalf("plugin died after malformed/oversized input: %v", err)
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

func TestConcurrentStartOnlyOneOwner(t *testing.T) {
	opts := testOptions(t, nil)
	first, err := pluginhost.New(opts)
	if err != nil {
		t.Fatalf("new first: %v", err)
	}
	second, err := pluginhost.New(opts)
	if err != nil {
		t.Fatalf("new second: %v", err)
	}
	t.Cleanup(func() {
		_ = first.Stop(context.Background())
		_ = second.Stop(context.Background())
	})
	type result struct {
		supervisor *pluginhost.Supervisor
		err        error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	go func() {
		<-start
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		results <- result{supervisor: first, err: first.Start(ctx)}
	}()
	go func() {
		<-start
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		results <- result{supervisor: second, err: second.Start(ctx)}
	}()
	close(start)

	var winner *pluginhost.Supervisor
	var refusals int
	for index := 0; index < 2; index++ {
		outcome := <-results
		switch {
		case outcome.err == nil:
			winner = outcome.supervisor
		case errors.Is(outcome.err, pluginhost.ErrAlreadyRunning):
			refusals++
		default:
			t.Fatalf("concurrent start = %v", outcome.err)
		}
	}
	if winner == nil || refusals != 1 {
		t.Fatalf("winner=%v refusals=%d", winner, refusals)
	}
	ctx, cancel := callContext(t)
	defer cancel()
	if err := winner.Health(ctx); err != nil {
		t.Fatalf("winner health: %v", err)
	}
	if err := winner.Stop(ctx); err != nil {
		t.Fatalf("winner stop: %v", err)
	}
}

func TestStopBoundsAHungHandler(t *testing.T) {
	opts := testOptions(t, func(opts *pluginhost.Options) {
		opts.StopTimeout = 200 * time.Millisecond
		opts.CallTimeout = 10 * time.Second
	})
	supervisor := startSupervisor(t, opts)
	callErr := make(chan error, 1)
	go func() {
		_, err := supervisor.Call(context.Background(), "hang", nil, pluginhost.CallOptions{Key: "hang-key"})
		callErr <- err
	}()
	time.Sleep(100 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	started := time.Now()
	if err := supervisor.Stop(ctx); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("stop took %s with a hung handler", elapsed)
	}
	select {
	case err := <-callErr:
		if err == nil {
			t.Fatal("hung call reported success")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("hung call did not unblock after stop")
	}
	if status := supervisor.Status(); status.State != pluginhost.StateStopped || status.PID != 0 {
		t.Fatalf("status after bounded stop = %+v", status)
	}
}

func TestDurableOutputSurvivesKernelClose(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "plugin.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatalf("open plugin log: %v", err)
	}
	opts := testOptions(t, func(opts *pluginhost.Options) {
		opts.Output = logFile
	})
	supervisor := startSupervisor(t, opts)
	pid := supervisor.PID()
	if err := logFile.Close(); err != nil {
		t.Fatalf("close kernel-side log handle: %v", err)
	}
	ctx, cancel := callContext(t)
	defer cancel()
	if _, err := supervisor.Call(ctx, "log", nil, pluginhost.CallOptions{Key: "log-key"}); err != nil {
		t.Fatalf("plugin log call after kernel-side close: %v", err)
	}
	if got := decodePID(t, mustCall(t, supervisor, "pid", "pid-after-log")); got != pid {
		t.Fatalf("plugin pid after log = %d, want %d", got, pid)
	}
	if err := supervisor.Health(ctx); err != nil {
		t.Fatalf("health after log: %v", err)
	}

	readPipe, writePipe, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	defer readPipe.Close()
	defer writePipe.Close()
	invalid := testOptions(t, func(opts *pluginhost.Options) {
		opts.Output = writePipe
	})
	if _, err := pluginhost.New(invalid); !errors.Is(err, pluginhost.ErrInvalidOutput) {
		t.Fatalf("pipe output = %v, want ErrInvalidOutput", err)
	}
}

func TestMinimalEnvironmentAllowlist(t *testing.T) {
	t.Setenv("KEEL_PLUGIN_TEST_SECRET", "top-secret")
	opts := testOptions(t, nil)
	supervisor := startSupervisor(t, opts)
	ctx, cancel := callContext(t)
	defer cancel()

	result, err := supervisor.Call(ctx, "getenv", "KEEL_PLUGIN_TEST_SECRET", pluginhost.CallOptions{Key: "env-secret"})
	if err != nil {
		t.Fatalf("getenv secret: %v", err)
	}
	if string(result.Data) != `""` {
		t.Fatalf("secret leaked into plugin environment: %s", result.Data)
	}
	result, err = supervisor.Call(ctx, "getenv", helperEnv, pluginhost.CallOptions{Key: "env-helper"})
	if err != nil {
		t.Fatalf("getenv helper marker: %v", err)
	}
	if string(result.Data) != `"1"` {
		t.Fatalf("explicit Options.Env was not passed: %s", result.Data)
	}
}

func TestNewRejectsUnsafeStateDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink/mode checks are Unix-first; Windows ACLs are documented separately")
	}
	base := t.TempDir()
	target := filepath.Join(base, "target")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatalf("mkdir target: %v", err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	opts := testOptions(t, func(opts *pluginhost.Options) {
		opts.StateDir = link
	})
	if _, err := pluginhost.New(opts); !errors.Is(err, pluginhost.ErrUnsafeStateDir) {
		t.Fatalf("symlink state dir = %v, want ErrUnsafeStateDir", err)
	}

	loose := filepath.Join(base, "loose")
	if err := os.Mkdir(loose, 0o755); err != nil {
		t.Fatalf("mkdir loose: %v", err)
	}
	if err := os.Chmod(loose, 0o755); err != nil {
		t.Fatalf("chmod loose: %v", err)
	}
	opts = testOptions(t, func(opts *pluginhost.Options) {
		opts.StateDir = loose
	})
	if _, err := pluginhost.New(opts); !errors.Is(err, pluginhost.ErrUnsafeStateDir) {
		t.Fatalf("loose state dir = %v, want ErrUnsafeStateDir", err)
	}
}

// TestKernelHotRestartHelper is re-executed as a separate kernel process. It
// starts the plugin, detaches (release lock/client without stopping) and exits.
func TestKernelHotRestartHelper(t *testing.T) {
	if os.Getenv(kernelHelperEnv) != "1" {
		t.Skip("separate kernel helper process only")
	}
	stateDir := os.Getenv(kernelHelperStateEnv)
	pidFile := os.Getenv(kernelHelperPIDEnv)
	if stateDir == "" || pidFile == "" {
		t.Fatal("kernel helper state/pid file missing")
	}
	opts := testOptions(t, func(opts *pluginhost.Options) {
		opts.StateDir = stateDir
	})
	supervisor, err := pluginhost.New(opts)
	if err != nil {
		t.Fatalf("new supervisor: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := supervisor.Start(ctx); err != nil {
		t.Fatalf("start supervisor: %v", err)
	}
	if err := os.WriteFile(pidFile, []byte(strconv.Itoa(supervisor.PID())), 0o600); err != nil {
		t.Fatalf("write pid file: %v", err)
	}
	if os.Getenv(kernelHelperNoDetachEnv) == "1" {
		os.Exit(0)
	}
	if err := supervisor.Detach(); err != nil {
		t.Fatalf("detach: %v", err)
	}
	os.Exit(0)
}

func TestSeparateKernelProcessHotRestart(t *testing.T) {
	stateDir := t.TempDir()
	if err := os.Chmod(stateDir, 0o700); err != nil {
		t.Fatalf("secure state dir: %v", err)
	}
	pidFile := filepath.Join(t.TempDir(), "plugin.pid")
	command := exec.Command(os.Args[0], "-test.run=^TestKernelHotRestartHelper$")
	command.Env = append(os.Environ(),
		kernelHelperEnv+"=1",
		kernelHelperStateEnv+"="+stateDir,
		kernelHelperPIDEnv+"="+pidFile,
	)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("kernel helper exited: %v\n%s", err, output)
	}
	pidBytes, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("read plugin pid: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(pidBytes)))
	if err != nil || pid <= 0 {
		t.Fatalf("parse plugin pid %q: %v", pidBytes, err)
	}
	opts := testOptions(t, func(opts *pluginhost.Options) {
		opts.StateDir = stateDir
	})
	ctx, cancel := callContext(t)
	defer cancel()

	var session *pluginhost.Session
	var owner *pluginhost.Supervisor
	stopped := false
	t.Cleanup(func() {
		if session != nil {
			_ = session.Close()
		}
		if owner != nil {
			_ = owner.Stop(context.Background())
		}
		if !stopped {
			if process, findErr := os.FindProcess(pid); findErr == nil {
				_ = process.Kill()
			}
		}
	})

	session, err = pluginhost.DialPlugin(ctx, opts.Manifest, stateDir, pluginhost.DialOptions{})
	if err != nil {
		t.Fatalf("dial surviving plugin: %v", err)
	}
	if session.PID() != pid {
		t.Fatalf("surviving pid = %d, want %d", session.PID(), pid)
	}
	if got := decodePID(t, mustSessionCall(t, session, "pid", "pid-after-kernel-exit")); got != pid {
		t.Fatalf("plugin pid after kernel exit = %d, want %d", got, pid)
	}

	owner, err = pluginhost.Attach(ctx, opts)
	if err != nil {
		t.Fatalf("attach surviving plugin: %v", err)
	}
	if owner.PID() != pid {
		t.Fatalf("attached pid = %d, want %d", owner.PID(), pid)
	}
	if err := owner.Health(ctx); err != nil {
		t.Fatalf("attached health: %v", err)
	}
	if err := owner.Stop(ctx); err != nil {
		t.Fatalf("stop attached plugin: %v", err)
	}
	stopped = true
	if status := owner.Status(); status.State != pluginhost.StateStopped {
		t.Fatalf("owner status = %+v", status)
	}
}

func TestNewRejectsMissingExecutable(t *testing.T) {
	opts := testOptions(t, func(opts *pluginhost.Options) {
		opts.Manifest.Executable = filepath.Join(t.TempDir(), "missing-plugin")
	})
	if _, err := pluginhost.New(opts); !errors.Is(err, pluginhost.ErrInvalidExecutable) {
		t.Fatalf("missing executable = %v, want ErrInvalidExecutable", err)
	}
}

func TestConcurrentSameKeyExecutesOnce(t *testing.T) {
	opts := testOptions(t, nil)
	supervisor := startSupervisor(t, opts)
	ctx, cancel := callContext(t)
	defer cancel()

	var wait sync.WaitGroup
	failures := make(chan error, 8)
	results := make(chan pluginhost.Result, 8)
	for index := 0; index < 8; index++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			result, err := supervisor.Call(ctx, "increment", nil, pluginhost.CallOptions{Key: "same-key"})
			if err != nil {
				failures <- err
				return
			}
			results <- result
		}()
	}
	wait.Wait()
	close(failures)
	close(results)
	for err := range failures {
		t.Fatalf("same-key call: %v", err)
	}
	var data string
	duplicates := 0
	for result := range results {
		if data == "" {
			data = string(result.Data)
		} else if string(result.Data) != data {
			t.Fatalf("same-key result changed: %s vs %s", result.Data, data)
		}
		if result.Duplicate {
			duplicates++
		}
	}
	if duplicates != 7 {
		t.Fatalf("duplicates = %d, want 7", duplicates)
	}
	calls := mustCall(t, supervisor, "calls", "calls-after-same-key")
	if string(calls.Data) != `{"count":1}` {
		t.Fatalf("handler executions = %s, want one", calls.Data)
	}
}

func TestClientRejectsOversizedMethodAndKey(t *testing.T) {
	opts := testOptions(t, nil)
	supervisor := startSupervisor(t, opts)
	ctx, cancel := callContext(t)
	defer cancel()

	tooLongMethod := strings.Repeat("m", pluginhost.MaxMethodBytes+1)
	if _, err := supervisor.Call(ctx, tooLongMethod, nil, pluginhost.CallOptions{Key: "method"}); err == nil {
		t.Fatal("oversized method was accepted")
	}
	tooLongKey := strings.Repeat("k", pluginhost.MaxIdempotencyKeyBytes+1)
	if _, err := supervisor.Call(ctx, "echo", nil, pluginhost.CallOptions{Key: tooLongKey}); err == nil {
		t.Fatal("oversized idempotency key was accepted")
	}
	if err := supervisor.Health(ctx); err != nil {
		t.Fatalf("health after rejected inputs: %v", err)
	}
}

func TestRepeatedSessionsDoNotLeakKernelDescriptors(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("/dev/fd counting is Unix-specific")
	}
	before, err := os.ReadDir("/dev/fd")
	if err != nil {
		t.Skipf("/dev/fd unavailable: %v", err)
	}
	opts := testOptions(t, nil)
	startSupervisor(t, opts)
	ctx, cancel := callContext(t)
	defer cancel()
	for index := 0; index < 20; index++ {
		session, err := pluginhost.DialPlugin(ctx, opts.Manifest, opts.StateDir, pluginhost.DialOptions{})
		if err != nil {
			t.Fatalf("session %d: %v", index, err)
		}
		if err := session.Close(); err != nil {
			t.Fatalf("close session %d: %v", index, err)
		}
	}
	time.Sleep(100 * time.Millisecond)
	runtime.GC()
	after, err := os.ReadDir("/dev/fd")
	if err != nil {
		t.Fatalf("recount descriptors: %v", err)
	}
	if len(after) > len(before)+4 {
		t.Fatalf("descriptor count grew from %d to %d after closed sessions", len(before), len(after))
	}
}

func TestStopAfterDetachReturnsErrDetached(t *testing.T) {
	opts := testOptions(t, nil)
	supervisor := startSupervisor(t, opts)
	pid := supervisor.PID()
	if err := supervisor.Detach(); err != nil {
		t.Fatalf("detach: %v", err)
	}
	t.Cleanup(func() {
		if pluginhost.ProcessAlive(pid) {
			_ = pluginhost.KillProcess(pid)
		}
	})
	ctx, cancel := callContext(t)
	defer cancel()
	if err := supervisor.Stop(ctx); !errors.Is(err, pluginhost.ErrDetached) {
		t.Fatalf("stop after detach = %v, want ErrDetached", err)
	}
	if status := supervisor.Status(); status.State != pluginhost.StateDetached {
		t.Fatalf("status after detached stop = %+v", status)
	}
	if !pluginhost.ProcessAlive(pid) {
		t.Fatal("detached stop killed the process")
	}
}

func TestAttachedStopWaitsForPidDeathAndAllowsNewStart(t *testing.T) {
	opts := testOptions(t, func(opts *pluginhost.Options) {
		opts.StopTimeout = 2 * time.Second
	})
	owner := startSupervisor(t, opts)
	pid := owner.PID()
	if err := owner.Detach(); err != nil {
		t.Fatalf("detach: %v", err)
	}
	ctx, cancel := callContext(t)
	defer cancel()
	attached, err := pluginhost.Attach(ctx, opts)
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	t.Cleanup(func() {
		_ = attached.Stop(context.Background())
		if pluginhost.ProcessAlive(pid) {
			_ = pluginhost.KillProcess(pid)
		}
	})

	callDone := make(chan error, 1)
	go func() {
		_, err := attached.Call(context.Background(), "sleep_short", nil, pluginhost.CallOptions{Key: "short-key"})
		callDone <- err
	}()
	time.Sleep(30 * time.Millisecond)

	stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer stopCancel()
	if err := attached.Stop(stopCtx); err != nil {
		t.Fatalf("attached stop: %v", err)
	}
	if pluginhost.ProcessAlive(pid) {
		t.Fatalf("attached stop returned success while pid %d is alive", pid)
	}
	status := attached.Status()
	if status.State != pluginhost.StateStopped || status.PID != 0 {
		t.Fatalf("status after successful attached stop = %+v", status)
	}
	select {
	case <-callDone:
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight attached call did not settle")
	}

	next, err := pluginhost.New(opts)
	if err != nil {
		t.Fatalf("new after attached stop: %v", err)
	}
	t.Cleanup(func() {
		_ = next.Stop(context.Background())
	})
	startCtx, startCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer startCancel()
	if err := next.Start(startCtx); err != nil {
		t.Fatalf("start after attached stop: %v", err)
	}
	if next.PID() == pid {
		t.Fatalf("new process reused old pid %d", pid)
	}
	if pluginhost.ProcessAlive(pid) {
		t.Fatalf("old pid %d is alive after a new start", pid)
	}
	if err := next.Health(startCtx); err != nil {
		t.Fatalf("new process health: %v", err)
	}
}

func TestAttachedStopReportsProcessAliveWhenHandlerDrains(t *testing.T) {
	opts := testOptions(t, func(opts *pluginhost.Options) {
		opts.StopTimeout = 250 * time.Millisecond
		opts.CallTimeout = 10 * time.Second
	})
	owner := startSupervisor(t, opts)
	pid := owner.PID()
	if err := owner.Detach(); err != nil {
		t.Fatalf("detach: %v", err)
	}
	ctx, cancel := callContext(t)
	defer cancel()
	attached, err := pluginhost.Attach(ctx, opts)
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	t.Cleanup(func() {
		if pluginhost.ProcessAlive(pid) {
			_ = pluginhost.KillProcess(pid)
		}
	})

	session, err := pluginhost.DialPlugin(ctx, opts.Manifest, opts.StateDir, pluginhost.DialOptions{})
	if err != nil {
		t.Fatalf("dial hung session: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	go func() {
		_, _ = session.Call(context.Background(), "hang", nil, pluginhost.CallOptions{Key: "drain-key"})
	}()
	time.Sleep(100 * time.Millisecond)

	stopCtx, stopCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer stopCancel()
	if err := attached.Stop(stopCtx); !errors.Is(err, pluginhost.ErrProcessAlive) {
		t.Fatalf("attached stop with draining handler = %v, want ErrProcessAlive", err)
	}
	status := attached.Status()
	if status.State != pluginhost.StateFailed || status.PID != pid || status.Endpoint.IsZero() {
		t.Fatalf("status after failed attached stop = %+v", status)
	}
	if !pluginhost.ProcessAlive(pid) {
		t.Fatal("failed attached stop reported a dead process")
	}

	// The lock was abandoned: a new Start must get past ownership and refuse
	// with ErrProcessAlive rather than launching a second process.
	second, err := pluginhost.New(opts)
	if err != nil {
		t.Fatalf("new second supervisor: %v", err)
	}
	t.Cleanup(func() { _ = second.Stop(context.Background()) })
	secondCtx, secondCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer secondCancel()
	if err := second.Start(secondCtx); !errors.Is(err, pluginhost.ErrProcessAlive) {
		t.Fatalf("second start = %v, want ErrProcessAlive", err)
	}
	if pluginhost.ProcessAlive(pid) == false {
		t.Fatal("old process disappeared without a kill")
	}

	if err := pluginhost.KillProcess(pid); err != nil {
		t.Fatalf("kill retained pid: %v", err)
	}
	waitFor(t, 5*time.Second, "old pid death", func() bool { return !pluginhost.ProcessAlive(pid) })

	recovered, err := pluginhost.New(opts)
	if err != nil {
		t.Fatalf("new recovered supervisor: %v", err)
	}
	t.Cleanup(func() { _ = recovered.Stop(context.Background()) })
	recoverCtx, recoverCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer recoverCancel()
	if err := recovered.Start(recoverCtx); err != nil {
		t.Fatalf("start after kill: %v", err)
	}
	if recovered.PID() == pid {
		t.Fatalf("recovered start reused old pid %d", pid)
	}
	if err := recovered.Health(recoverCtx); err != nil {
		t.Fatalf("recovered health: %v", err)
	}
}

func TestAttachedStopReportsProcessAliveWhenClientGateIsHeld(t *testing.T) {
	opts := testOptions(t, func(opts *pluginhost.Options) {
		opts.StopTimeout = 250 * time.Millisecond
		opts.CallTimeout = 10 * time.Second
	})
	owner := startSupervisor(t, opts)
	pid := owner.PID()
	if err := owner.Detach(); err != nil {
		t.Fatalf("detach: %v", err)
	}
	ctx, cancel := callContext(t)
	defer cancel()
	attached, err := pluginhost.Attach(ctx, opts)
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	t.Cleanup(func() {
		if pluginhost.ProcessAlive(pid) {
			_ = pluginhost.KillProcess(pid)
		}
	})

	callDone := make(chan error, 1)
	go func() {
		_, err := attached.Call(context.Background(), "hang", nil, pluginhost.CallOptions{Key: "gate-key"})
		callDone <- err
	}()
	time.Sleep(100 * time.Millisecond)

	stopCtx, stopCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer stopCancel()
	if err := attached.Stop(stopCtx); !errors.Is(err, pluginhost.ErrProcessAlive) {
		t.Fatalf("attached stop with held client gate = %v, want ErrProcessAlive", err)
	}
	if !pluginhost.ProcessAlive(pid) {
		t.Fatal("failed attached stop reported a dead process")
	}

	// Endpoint is still listening because shutdown could not be delivered.
	// The abandoned lock lets a new owner Attach to the same PID.
	recovered, err := pluginhost.Attach(ctx, opts)
	if err != nil {
		t.Fatalf("attach after failed attached stop: %v", err)
	}
	t.Cleanup(func() {
		_ = recovered.Stop(context.Background())
	})
	if recovered.PID() != pid {
		t.Fatalf("recovered pid = %d, want %d", recovered.PID(), pid)
	}
	if err := pluginhost.KillProcess(pid); err != nil {
		t.Fatalf("kill retained pid: %v", err)
	}
	waitFor(t, 5*time.Second, "pid death after kill", func() bool { return !pluginhost.ProcessAlive(pid) })
	recoverCtx, recoverCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer recoverCancel()
	if err := recovered.Stop(recoverCtx); err != nil {
		t.Fatalf("stop recovered supervisor after kill: %v", err)
	}
	select {
	case <-callDone:
	case <-time.After(2 * time.Second):
		t.Fatal("held-gate call did not settle")
	}
}

func TestOversizedResultIsUnknownBeforeSave(t *testing.T) {
	opts := testOptions(t, nil)
	supervisor := startSupervisor(t, opts)
	ctx, cancel := callContext(t)
	defer cancel()

	result, err := supervisor.Call(ctx, "huge", nil, pluginhost.CallOptions{Key: "huge-key"})
	if !errors.Is(err, pluginhost.ErrOutcomeUnknown) {
		t.Fatalf("huge call = %v, want ErrOutcomeUnknown", err)
	}
	if result.Key != "huge-key" {
		t.Fatalf("huge result identity = %+v", result)
	}
	resolved, found, err := supervisor.Resolve(ctx, "huge", "huge-key")
	if !found {
		t.Fatalf("oversized outcome was not recorded as unknown: %+v, %v", resolved, err)
	}
	if !errors.Is(err, pluginhost.ErrOutcomeUnknown) {
		t.Fatalf("resolve oversized outcome = %v, want ErrOutcomeUnknown", err)
	}
	if err := supervisor.Health(ctx); err != nil {
		t.Fatalf("plugin health after oversized result: %v", err)
	}
}

func TestTwoConnectionsSameKeyExecuteOnce(t *testing.T) {
	opts := testOptions(t, nil)
	supervisor := startSupervisor(t, opts)
	ctx, cancel := callContext(t)
	defer cancel()

	first, err := pluginhost.DialPlugin(ctx, opts.Manifest, opts.StateDir, pluginhost.DialOptions{})
	if err != nil {
		t.Fatalf("first session: %v", err)
	}
	defer first.Close()
	second, err := pluginhost.DialPlugin(ctx, opts.Manifest, opts.StateDir, pluginhost.DialOptions{})
	if err != nil {
		t.Fatalf("second session: %v", err)
	}
	defer second.Close()

	type response struct {
		result pluginhost.Result
		err    error
	}
	responses := make(chan response, 2)
	for _, session := range []*pluginhost.Session{first, second} {
		go func(session *pluginhost.Session) {
			result, err := session.Call(ctx, "increment", nil, pluginhost.CallOptions{Key: "two-conn-key"})
			responses <- response{result: result, err: err}
		}(session)
	}
	duplicates := 0
	var data string
	for index := 0; index < 2; index++ {
		outcome := <-responses
		if outcome.err != nil {
			t.Fatalf("same-key call: %v", outcome.err)
		}
		if data == "" {
			data = string(outcome.result.Data)
		} else if string(outcome.result.Data) != data {
			t.Fatalf("same-key data changed: %s vs %s", outcome.result.Data, data)
		}
		if outcome.result.Duplicate {
			duplicates++
		}
	}
	if duplicates != 1 {
		t.Fatalf("duplicates = %d, want 1", duplicates)
	}
	calls := mustCall(t, supervisor, "calls", "two-conn-calls")
	if string(calls.Data) != `{"count":1}` {
		t.Fatalf("handler executions = %s, want one", calls.Data)
	}
}

func TestOutputReopensAfterKernelCloseAcrossRestart(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "plugin.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatalf("open plugin log: %v", err)
	}
	opts := testOptions(t, func(opts *pluginhost.Options) {
		opts.Output = logFile
		opts.Restart = pluginhost.RestartOnFailure
		opts.RestartBackoff = 20 * time.Millisecond
		opts.MaxRestarts = 2
	})
	supervisor := startSupervisor(t, opts)
	oldPID := supervisor.PID()
	if err := logFile.Close(); err != nil {
		t.Fatalf("close kernel-side log handle: %v", err)
	}
	ctx, cancel := callContext(t)
	defer cancel()
	if _, err := supervisor.Call(ctx, "log", nil, pluginhost.CallOptions{Key: "log-before-crash"}); err != nil {
		t.Fatalf("log before crash: %v", err)
	}
	if _, err := supervisor.Call(ctx, "exit", nil, pluginhost.CallOptions{Key: "output-exit"}); !errors.Is(err, pluginhost.ErrOutcomeUnknown) {
		t.Fatalf("exit call = %v, want ErrOutcomeUnknown", err)
	}
	waitFor(t, 5*time.Second, "output restart", func() bool {
		status := supervisor.Status()
		return status.State == pluginhost.StateReady && status.PID != 0 && status.PID != oldPID
	})
	if _, err := supervisor.Call(ctx, "log", nil, pluginhost.CallOptions{Key: "log-after-restart"}); err != nil {
		t.Fatalf("log after restart with a reopened output: %v", err)
	}
	if err := supervisor.Health(ctx); err != nil {
		t.Fatalf("health after output restart: %v", err)
	}
}

func TestAttachDoesNotRequireExecutable(t *testing.T) {
	opts := testOptions(t, nil)
	owner := startSupervisor(t, opts)
	pid := owner.PID()
	if err := owner.Detach(); err != nil {
		t.Fatalf("detach: %v", err)
	}
	attachedOpts := opts
	attachedOpts.Manifest.Executable = filepath.Join(t.TempDir(), "missing-plugin-binary")
	pipeRead, pipeWrite, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	defer pipeRead.Close()
	defer pipeWrite.Close()
	attachedOpts.Output = pipeWrite
	ctx, cancel := callContext(t)
	defer cancel()
	attached, err := pluginhost.Attach(ctx, attachedOpts)
	if err != nil {
		t.Fatalf("attach without a local executable: %v", err)
	}
	t.Cleanup(func() {
		_ = attached.Stop(context.Background())
	})
	if attached.PID() != pid {
		t.Fatalf("attached pid = %d, want %d", attached.PID(), pid)
	}
	if err := attached.Health(ctx); err != nil {
		t.Fatalf("attached health: %v", err)
	}
}

func TestExecutableChangeIsRejected(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX executable-mode fixture")
	}
	path := filepath.Join(t.TempDir(), "plugin.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write executable: %v", err)
	}
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatalf("chmod executable: %v", err)
	}
	opts := testOptions(t, func(opts *pluginhost.Options) {
		opts.Manifest.Executable = path
		opts.Manifest.Args = nil
	})
	supervisor, err := pluginhost.New(opts)
	if err != nil {
		t.Fatalf("new supervisor: %v", err)
	}
	t.Cleanup(func() { _ = supervisor.Stop(context.Background()) })
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatalf("replace executable: %v", err)
	}
	ctx, cancel := callContext(t)
	defer cancel()
	if err := supervisor.Start(ctx); !errors.Is(err, pluginhost.ErrExecutableChanged) {
		t.Fatalf("start after executable change = %v, want ErrExecutableChanged", err)
	}
	if status := supervisor.Status(); status.State != pluginhost.StateFailed {
		t.Fatalf("status after executable change = %+v", status)
	}
	if err := supervisor.Stop(ctx); err != nil {
		t.Fatalf("stop after failed start: %v", err)
	}
	if status := supervisor.Status(); status.State != pluginhost.StateStopped {
		t.Fatalf("status after stop of failed start = %+v", status)
	}
}

func TestNewRejectsWritableStateDirParent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX parent-mode check")
	}
	looseParent := filepath.Join(t.TempDir(), "loose-parent")
	if err := os.Mkdir(looseParent, 0o777); err != nil {
		t.Fatalf("mkdir loose parent: %v", err)
	}
	if err := os.Chmod(looseParent, 0o777); err != nil {
		t.Fatalf("chmod loose parent: %v", err)
	}
	stateDir := filepath.Join(looseParent, "state")
	if err := os.Mkdir(stateDir, 0o700); err != nil {
		t.Fatalf("mkdir state: %v", err)
	}
	if err := os.Chmod(stateDir, 0o700); err != nil {
		t.Fatalf("chmod state: %v", err)
	}
	opts := testOptions(t, func(opts *pluginhost.Options) {
		opts.StateDir = stateDir
	})
	if _, err := pluginhost.New(opts); !errors.Is(err, pluginhost.ErrUnsafeStateDir) {
		t.Fatalf("writable parent = %v, want ErrUnsafeStateDir", err)
	}
}

func TestTokenSymlinkIsRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("O_NOFOLLOW fixture")
	}
	opts := testOptions(t, nil)
	supervisor := startSupervisor(t, opts)
	tokenPath, err := pluginhost.TokenFile(opts.StateDir, opts.Manifest.ID)
	if err != nil {
		t.Fatalf("token path: %v", err)
	}
	target := filepath.Join(t.TempDir(), "token-target")
	if err := os.WriteFile(target, []byte("redirected-token\n"), 0o600); err != nil {
		t.Fatalf("write token target: %v", err)
	}
	if err := os.Remove(tokenPath); err != nil {
		t.Fatalf("remove token: %v", err)
	}
	if err := os.Symlink(target, tokenPath); err != nil {
		t.Fatalf("symlink token: %v", err)
	}
	if _, err := pluginhost.ReadPluginToken(opts.StateDir, opts.Manifest.ID); err == nil {
		t.Fatal("ReadPluginToken followed a symlink")
	}
	ctx, cancel := callContext(t)
	defer cancel()
	if _, err := pluginhost.DialPlugin(ctx, opts.Manifest, opts.StateDir, pluginhost.DialOptions{}); err == nil {
		t.Fatal("DialPlugin followed a token symlink")
	}
	if err := supervisor.Health(ctx); err != nil {
		t.Fatalf("owner health after token symlink: %v", err)
	}
}

func TestSeparateKernelProcessCrashWithoutDetach(t *testing.T) {
	stateDir := t.TempDir()
	if err := os.Chmod(stateDir, 0o700); err != nil {
		t.Fatalf("secure state dir: %v", err)
	}
	pidFile := filepath.Join(t.TempDir(), "plugin.pid")
	command := exec.Command(os.Args[0], "-test.run=^TestKernelHotRestartHelper$")
	command.Env = append(os.Environ(),
		kernelHelperEnv+"=1",
		kernelHelperStateEnv+"="+stateDir,
		kernelHelperPIDEnv+"="+pidFile,
		kernelHelperNoDetachEnv+"=1",
	)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("kernel helper exited: %v\n%s", err, output)
	}
	pidBytes, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("read plugin pid: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(pidBytes)))
	if err != nil || pid <= 0 {
		t.Fatalf("parse plugin pid %q: %v", pidBytes, err)
	}
	opts := testOptions(t, func(opts *pluginhost.Options) {
		opts.StateDir = stateDir
	})
	ctx, cancel := callContext(t)
	defer cancel()
	var owner *pluginhost.Supervisor
	stopped := false
	t.Cleanup(func() {
		if owner != nil {
			_ = owner.Stop(context.Background())
		}
		if !stopped && pluginhost.ProcessAlive(pid) {
			_ = pluginhost.KillProcess(pid)
		}
	})

	owner, err = pluginhost.Attach(ctx, opts)
	if err != nil {
		t.Fatalf("attach after kernel crash without detach: %v", err)
	}
	if owner.PID() != pid {
		t.Fatalf("attached pid = %d, want %d", owner.PID(), pid)
	}
	if err := owner.Health(ctx); err != nil {
		t.Fatalf("attached health: %v", err)
	}
	if err := owner.Stop(ctx); err != nil {
		t.Fatalf("stop attached plugin: %v", err)
	}
	stopped = true
}

func TestPluginDoesNotInheritOwnershipLockFD(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix fd inheritance probe")
	}
	opts := testOptions(t, nil)
	supervisor := startSupervisor(t, opts)
	lockPath := filepath.Join(opts.StateDir, opts.Manifest.ID, "plugin.lock")
	ctx, cancel := callContext(t)
	defer cancel()
	result, err := supervisor.Call(ctx, "lock_inherited", lockPath, pluginhost.CallOptions{Key: "lock-fd"})
	if err != nil {
		t.Fatalf("lock inheritance probe: %v", err)
	}
	var inherited bool
	if err := json.Unmarshal(result.Data, &inherited); err != nil {
		t.Fatalf("decode lock inheritance: %v", err)
	}
	if inherited {
		t.Fatal("plugin child inherited the supervisor ownership lock fd")
	}
}
