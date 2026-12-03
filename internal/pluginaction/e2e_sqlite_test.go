//go:build sqlite

package pluginaction_test

// End-to-end action path (change keel-plugin-runtime, task 3.4): static
// configuration → process plugin handshake → durable enqueue → dispatcher
// execution → kernel-crash window → resolve → restart. It runs on the SQLite
// tenant file, so no external database is required. The PostgreSQL parity of
// the store is covered by internal/store's KEEL_TEST_DSN test.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/pluginaction"
	"github.com/jixoai/keel/internal/pluginaction/storeadapter"
	"github.com/jixoai/keel/internal/pluginassembly"
	"github.com/jixoai/keel/internal/pluginhost"
	"github.com/jixoai/keel/internal/store"
)

const (
	e2eHelperEnv     = "KEEL_ACTION_E2E_HELPER"
	e2eHelperStore   = "KEEL_ACTION_E2E_STORE"
	e2ePluginID      = "test.e2e"
	e2ePluginVersion = "1.0.0"
)

func TestActionE2EPluginProcess(t *testing.T) {
	if os.Getenv(e2eHelperEnv) != "1" {
		t.Skip("action e2e plugin helper only")
	}
	var idempotency pluginhost.IdempotencyStore = pluginhost.NewMemoryIdempotencyStore()
	durable := false
	if path := os.Getenv(e2eHelperStore); path != "" {
		fileStore, err := pluginhost.NewFileIdempotencyStore(path, 0)
		if err != nil {
			t.Fatalf("open idempotency store: %v", err)
		}
		idempotency = fileStore
		durable = true
	}
	handler := pluginhost.HandlerFunc(func(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
		switch method {
		case "echo":
			return params, nil
		case "fail":
			return nil, errors.New("deterministic failure")
		default:
			return nil, fmt.Errorf("unknown method %q", method)
		}
	})
	if err := pluginhost.Serve(context.Background(), pluginhost.ServerOptions{
		Handler: handler, Idempotency: idempotency, AllowEphemeralStore: !durable,
	}); err != nil {
		t.Fatalf("serve e2e plugin: %v", err)
	}
}

func e2eAssembly(t *testing.T, stateDir string) *pluginassembly.Assembly {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("test executable: %v", err)
	}
	assembly, err := pluginassembly.New(pluginassembly.Options{
		StateDir: stateDir,
		Specs: []pluginassembly.Spec{{
			ID: e2ePluginID, Version: e2ePluginVersion, Executable: executable,
			Args:         []string{"-test.run=^TestActionE2EPluginProcess$"},
			Capabilities: []string{"echo"},
			Enabled:      true,
			Env: map[string]string{
				e2eHelperEnv:   "1",
				e2eHelperStore: filepath.Join(stateDir, "idempotency.json"),
			},
		}},
		HandshakeTimeout: 5 * time.Second,
		StopTimeout:      5 * time.Second,
		CallTimeout:      10 * time.Second,
	})
	if err != nil {
		t.Fatalf("new assembly: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := assembly.Start(ctx); err != nil {
		t.Fatalf("start assembly: %v", err)
	}
	if !assembly.Ready(e2ePluginID) {
		t.Fatalf("plugin is not ready: %+v", assembly.Statuses())
	}
	return assembly
}

func TestDurablePluginActionEndToEndSQLite(t *testing.T) {
	ctx := context.Background()
	stateDir := t.TempDir()
	if err := os.Chmod(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(t.TempDir(), "control.db")
	core, err := store.Open(ctx, store.Config{Backend: store.BackendSQLite, DSN: "sqlite:" + dbPath})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	tenant, session := uuid.New(), uuid.New()
	if created, err := core.CreateTenantReport(ctx, tenant, "plugin-action-e2e"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if err := core.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}

	assembly := e2eAssembly(t, stateDir)
	stopCtx, stopCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer stopCancel()
	defer func() {
		if err := assembly.Stop(stopCtx); err != nil {
			t.Errorf("stop assembly: %v", err)
		}
	}()
	adapter := storeadapter.New(core)
	service, err := pluginaction.NewService(pluginaction.ServiceOptions{
		TenantID: tenant, Store: adapter, Plugins: assembly,
		Registry: assembly.Registry(), Ready: assembly.Ready,
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	dispatcher, err := pluginaction.NewDispatcher(pluginaction.DispatcherOptions{
		TenantID: tenant, Store: adapter, Plugins: assembly, Owner: "e2e-worker",
		Lease: 30 * time.Second, CallTimeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatalf("new dispatcher: %v", err)
	}

	// Enqueue → execute.
	first, created, err := service.Enqueue(ctx, pluginaction.EnqueueRequest{
		PluginID: e2ePluginID, Method: "echo", Capability: "echo",
		Payload: json.RawMessage(`{"message":"hello"}`), IdempotencyKey: "e2e-1",
	})
	if err != nil || !created {
		t.Fatalf("enqueue: created=%v err=%v", created, err)
	}
	if worked, err := dispatcher.DispatchOnce(ctx); err != nil || !worked {
		t.Fatalf("dispatch: worked=%v err=%v", worked, err)
	}
	settled, err := service.Status(ctx, first.ID)
	if err != nil || settled.State != pluginaction.StateSucceeded {
		t.Fatalf("settled = %+v err=%v", settled, err)
	}
	if string(settled.Result) != `{"message":"hello"}` {
		t.Fatalf("result = %s", settled.Result)
	}

	// Crash window: the plugin executed but the kernel died before settling.
	// Recovery must consult the plugin's stored record, not call it again.
	second, _, err := service.Enqueue(ctx, pluginaction.EnqueueRequest{
		PluginID: e2ePluginID, Method: "echo", Capability: "echo",
		Payload: json.RawMessage(`{"message":"crash"}`), IdempotencyKey: "e2e-2",
		RetrySafe: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	claimed, ok, err := adapter.Claim(ctx, tenant, "crashed-kernel", 20*time.Millisecond)
	if err != nil || !ok {
		t.Fatalf("claim: ok=%v err=%v", ok, err)
	}
	if _, err := assembly.Call(ctx, e2ePluginID, "echo", json.RawMessage(`{"message":"crash"}`), claimed.ID.String()); err != nil {
		t.Fatalf("direct plugin call: %v", err)
	}
	if ok, err := adapter.MarkUnknown(ctx, tenant, claimed.ID, "crashed-kernel", "kernel exited"); err != nil || !ok {
		t.Fatalf("mark unknown: ok=%v err=%v", ok, err)
	}
	time.Sleep(40 * time.Millisecond)
	reclaimer := &pluginaction.Reclaimer{
		TenantID: tenant, Store: adapter, Service: service, MaxAttempts: 5,
		Now: time.Now,
	}
	report, err := reclaimer.Reclaim(ctx)
	if err != nil {
		t.Fatalf("reclaim: %v", err)
	}
	if report.Resolved != 1 {
		t.Fatalf("reclaim report = %+v, want one resolved stored outcome", report)
	}
	recovered, err := service.Status(ctx, second.ID)
	if err != nil || recovered.State != pluginaction.StateSucceeded {
		t.Fatalf("recovered = %+v err=%v", recovered, err)
	}

	// Restart: stop the daemon-owned plugin, reopen the store and a new
	// assembly with the same state directory, then run a new action. The task
	// rows are untouched by the restart.
	if err := assembly.Stop(stopCtx); err != nil {
		t.Fatalf("stop assembly before restart: %v", err)
	}
	core.Close()
	core, err = store.Open(ctx, store.Config{Backend: store.BackendSQLite, DSN: "sqlite:" + dbPath})
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer core.Close()
	restartedAssembly := e2eAssembly(t, stateDir)
	defer func() {
		if err := restartedAssembly.Stop(stopCtx); err != nil {
			t.Errorf("stop restarted assembly: %v", err)
		}
	}()
	adapter = storeadapter.New(core)
	service, err = pluginaction.NewService(pluginaction.ServiceOptions{
		TenantID: tenant, Store: adapter, Plugins: restartedAssembly,
		Registry: restartedAssembly.Registry(), Ready: restartedAssembly.Ready,
	})
	if err != nil {
		t.Fatalf("service after restart: %v", err)
	}
	restarted, _, err := service.Enqueue(ctx, pluginaction.EnqueueRequest{
		PluginID: e2ePluginID, Method: "echo", Capability: "echo",
		Payload: json.RawMessage(`{"message":"restart"}`), IdempotencyKey: "e2e-3",
	})
	if err != nil {
		t.Fatal(err)
	}
	persisted, err := service.Status(ctx, restarted.ID)
	if err != nil || persisted.State != pluginaction.StatePending {
		t.Fatalf("persisted task = %+v err=%v", persisted, err)
	}
	old, err := service.Status(ctx, first.ID)
	if err != nil || old.State != pluginaction.StateSucceeded || string(old.Result) != `{"message":"hello"}` {
		t.Fatalf("old task after restart = %+v err=%v", old, err)
	}
}
