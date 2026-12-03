package pluginaction

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/pluginhost"
	"github.com/jixoai/keel/internal/pluginregistry"
)

func testRegistry(t *testing.T) *pluginregistry.Registry {
	t.Helper()
	registry, err := pluginregistry.New(pluginregistry.Manifest{
		ID: "test.echo", Version: "1.2.3", Runtime: pluginregistry.RuntimeProcess,
		Capabilities: []string{"echo", "tasks"}, Executable: filepath.Join(t.TempDir(), "test-echo"),
	})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	return registry
}

// fakeRuntime is a scripted PluginRuntime.
type fakeRuntime struct {
	call     func(key string) (pluginhost.Result, error)
	callCtx  func(ctx context.Context, key string) (pluginhost.Result, error)
	resolve  func(key string) (pluginhost.Result, bool, error)
	callKeys []string
}

func (f *fakeRuntime) Call(ctx context.Context, pluginID, method string, params any, key string) (pluginhost.Result, error) {
	f.callKeys = append(f.callKeys, key)
	if f.callCtx != nil {
		return f.callCtx(ctx, key)
	}
	if f.call == nil {
		return pluginhost.Result{Key: key}, nil
	}
	return f.call(key)
}

func (f *fakeRuntime) Resolve(_ context.Context, pluginID, method, key string) (pluginhost.Result, bool, error) {
	if f.resolve == nil {
		return pluginhost.Result{}, false, nil
	}
	return f.resolve(key)
}

func newTestService(t *testing.T, store Store, runtime PluginRuntime) *Service {
	t.Helper()
	service, err := NewService(ServiceOptions{
		TenantID: uuid.New(), Store: store, Plugins: runtime, Registry: testRegistry(t),
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	return service
}

func enqueueTest(t *testing.T, service *Service, runtime PluginRuntime) Task {
	t.Helper()
	task, _, err := service.Enqueue(context.Background(), EnqueueRequest{
		PluginID: "test.echo", Method: "echo", Capability: "echo",
		Payload: json.RawMessage(`{"n":1}`), IdempotencyKey: "key-" + uuid.NewString(),
		RetrySafe: true,
	})
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	return task
}

func TestEnqueueValidationAndIdempotency(t *testing.T) {
	runtime := &fakeRuntime{}
	service := newTestService(t, newMemoryStore(nil), runtime)
	ctx := context.Background()

	if _, _, err := service.Enqueue(ctx, EnqueueRequest{PluginID: "missing.plugin", Method: "x"}); !errors.Is(err, ErrUnknownPlugin) {
		t.Fatalf("unknown plugin error = %v", err)
	}
	if _, _, err := service.Enqueue(ctx, EnqueueRequest{
		PluginID: "test.echo", Method: "x", Capability: "not.declared",
	}); !errors.Is(err, ErrCapabilityNotDeclared) {
		t.Fatalf("capability error = %v", err)
	}
	if _, _, err := service.Enqueue(ctx, EnqueueRequest{
		PluginID: "test.echo", Method: "x", Payload: json.RawMessage(`{bad`),
	}); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("invalid JSON error = %v", err)
	}
	if _, _, err := service.Enqueue(ctx, EnqueueRequest{
		PluginID: "test.echo", Method: "x",
		Payload: json.RawMessage(`"` + strings.Repeat("x", MaxPayloadBytes) + `"`),
	}); !errors.Is(err, ErrPayloadTooLarge) {
		t.Fatalf("large payload error = %v", err)
	}
	request := EnqueueRequest{
		PluginID: "test.echo", Method: "echo", Payload: json.RawMessage(`{"n":1}`),
		IdempotencyKey: "same-key",
	}
	first, created, err := service.Enqueue(ctx, request)
	if err != nil || !created {
		t.Fatalf("first enqueue: created=%v err=%v", created, err)
	}
	replay, created, err := service.Enqueue(ctx, request)
	if err != nil || created || replay.ID != first.ID {
		t.Fatalf("replay: created=%v id=%s err=%v", created, replay.ID, err)
	}
	request.Payload = json.RawMessage(`{"n":2}`)
	if _, _, err := service.Enqueue(ctx, request); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("conflict error = %v", err)
	}
	// Re-enqueue never calls the plugin.
	if len(runtime.callKeys) != 0 {
		t.Fatalf("enqueue performed plugin I/O: %v", runtime.callKeys)
	}
}

func TestDeriveKeyIsStableAndPayloadSensitive(t *testing.T) {
	tenant := uuid.New()
	_, first, err := CanonicalPayload(json.RawMessage(`{"b":2,"a":1}`))
	if err != nil {
		t.Fatal(err)
	}
	_, reordered, err := CanonicalPayload(json.RawMessage(`{"a":1,"b":2}`))
	if err != nil {
		t.Fatal(err)
	}
	if first != reordered {
		t.Fatalf("canonical fingerprints differ: %s vs %s", first, reordered)
	}
	if DeriveKey(tenant, "p", "m", first) != DeriveKey(tenant, "p", "m", reordered) {
		t.Fatal("derived key is not deterministic")
	}
	_, other, _ := CanonicalPayload(json.RawMessage(`{"a":2,"b":2}`))
	if DeriveKey(tenant, "p", "m", first) == DeriveKey(tenant, "p", "m", other) {
		t.Fatal("different payloads derived the same key")
	}
}

func TestDispatcherSuccessAndKnownFailure(t *testing.T) {
	store := newMemoryStore(nil)
	runtime := &fakeRuntime{call: func(key string) (pluginhost.Result, error) {
		return pluginhost.Result{Key: key, Data: json.RawMessage(`{"ok":true}`)}, nil
	}}
	service := newTestService(t, store, runtime)
	dispatcher, err := NewDispatcher(DispatcherOptions{
		TenantID: service.TenantID(), Store: store, Plugins: runtime, Owner: "worker-1",
		Lease: time.Minute, CallTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	task := enqueueTest(t, service, runtime)
	if worked, err := dispatcher.DispatchOnce(context.Background()); err != nil || !worked {
		t.Fatalf("dispatch: worked=%v err=%v", worked, err)
	}
	settled, err := store.Get(context.Background(), task.TenantID, task.ID)
	if err != nil || settled.State != StateSucceeded || string(settled.Result) != `{"ok":true}` {
		t.Fatalf("settled = %+v err=%v", settled, err)
	}
	if _, ok, err := store.Claim(context.Background(), task.TenantID, "worker-2", time.Minute); err != nil || ok {
		t.Fatalf("settled task claimable: ok=%v err=%v", ok, err)
	}

	runtime.call = func(key string) (pluginhost.Result, error) {
		return pluginhost.Result{Key: key}, &pluginhost.PluginError{Method: "echo", Message: "boom"}
	}
	second, _, err := service.Enqueue(context.Background(), EnqueueRequest{
		PluginID: "test.echo", Method: "echo", IdempotencyKey: "fail-key",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dispatcher.DispatchOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	failed, err := store.Get(context.Background(), second.TenantID, second.ID)
	if err != nil || failed.State != StateFailed || failed.ErrorCode != "plugin_error" {
		t.Fatalf("failed task = %+v err=%v", failed, err)
	}
}

func TestDispatcherUnknownIsNotRetried(t *testing.T) {
	store := newMemoryStore(nil)
	runtime := &fakeRuntime{call: func(key string) (pluginhost.Result, error) {
		return pluginhost.Result{Key: key}, &pluginhost.UnknownOutcomeError{Method: "echo", Key: key}
	}}
	service := newTestService(t, store, runtime)
	dispatcher, _ := NewDispatcher(DispatcherOptions{
		TenantID: service.TenantID(), Store: store, Plugins: runtime, Owner: "worker-1",
		Lease: time.Minute, CallTimeout: 5 * time.Second,
	})
	task := enqueueTest(t, service, runtime)
	if _, err := dispatcher.DispatchOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	unknown, err := store.Get(context.Background(), task.TenantID, task.ID)
	if err != nil || unknown.State != StateUnknown || unknown.Attempts != 1 {
		t.Fatalf("unknown task = %+v err=%v", unknown, err)
	}
	if worked, err := dispatcher.DispatchOnce(context.Background()); err != nil || worked {
		t.Fatalf("unknown task was dispatched again: worked=%v err=%v", worked, err)
	}

	// Resolve with a stored success settles it without a second call.
	runtime.resolve = func(key string) (pluginhost.Result, bool, error) {
		return pluginhost.Result{Key: key, Data: json.RawMessage(`{"stored":true}`)}, true, nil
	}
	resolved, err := service.Resolve(context.Background(), task.ID)
	if err != nil || resolved.State != StateSucceeded || string(resolved.Result) != `{"stored":true}` {
		t.Fatalf("resolved = %+v err=%v", resolved, err)
	}
	if len(runtime.callKeys) != 1 {
		t.Fatalf("plugin calls = %d, want exactly the first attempt", len(runtime.callKeys))
	}
}

func TestUnknownOutcomeResolveMatrix(t *testing.T) {
	ctx := context.Background()
	base := newMemoryStore(nil)
	runtime := &fakeRuntime{resolve: func(key string) (pluginhost.Result, bool, error) {
		return pluginhost.Result{}, false, nil
	}}
	service := newTestService(t, base, runtime)

	markUnknown := func(task Task) {
		task, ok, err := base.Claim(ctx, task.TenantID, "owner", time.Minute)
		if err != nil || !ok {
			t.Fatalf("claim: ok=%v err=%v", ok, err)
		}
		if ok, err := base.MarkUnknown(ctx, task.TenantID, task.ID, "owner", "test"); err != nil || !ok {
			t.Fatalf("mark unknown: ok=%v err=%v", ok, err)
		}
	}

	// Non-retry-safe, no plugin record → failed/outcome_unknown.
	nonRetry, _, err := service.Enqueue(ctx, EnqueueRequest{
		PluginID: "test.echo", Method: "echo", IdempotencyKey: "non-retry", RetrySafe: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	markUnknown(nonRetry)
	resolved, err := service.Resolve(ctx, nonRetry.ID)
	if err != nil || resolved.State != StateFailed || resolved.ErrorCode != "outcome_unknown" {
		t.Fatalf("non-retry resolve = %+v err=%v", resolved, err)
	}

	// Retry-safe, no record, budget remains → pending (never silently executed
	// by Resolve itself).
	retrySafe, _, err := service.Enqueue(ctx, EnqueueRequest{
		PluginID: "test.echo", Method: "echo", IdempotencyKey: "retry-safe", RetrySafe: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	markUnknown(retrySafe)
	requeued, err := service.Resolve(ctx, retrySafe.ID)
	if err != nil || requeued.State != StatePending {
		t.Fatalf("retry-safe resolve = %+v err=%v", requeued, err)
	}

	// A plugin that cannot answer is "unavailable", not a generic 500: the
	// durable row stays unknown.
	runtime.resolve = func(key string) (pluginhost.Result, bool, error) {
		return pluginhost.Result{}, false, errors.New("dial failed")
	}
	markUnknown(retrySafe)
	if _, err := service.Resolve(ctx, retrySafe.ID); !errors.Is(err, ErrPluginUnavailable) {
		t.Fatalf("transport resolve error = %v, want ErrPluginUnavailable", err)
	}
	stillUnknown, err := service.Status(ctx, retrySafe.ID)
	if err != nil || stillUnknown.State != StateUnknown {
		t.Fatalf("task after transport error = %+v err=%v", stillUnknown, err)
	}
}

func TestRetryBudgetFailsAttemptsExhausted(t *testing.T) {
	store := newMemoryStore(nil)
	runtime := &fakeRuntime{call: func(key string) (pluginhost.Result, error) {
		return pluginhost.Result{Key: key}, errTestDependency
	}}
	service := newTestService(t, store, runtime)
	dispatcher, err := NewDispatcher(DispatcherOptions{
		TenantID: service.TenantID(), Store: store, Plugins: runtime, Owner: "worker-1",
		Lease: time.Minute, CallTimeout: 5 * time.Second, MaxAttempts: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	task := enqueueTest(t, service, runtime)
	if _, err := dispatcher.DispatchOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	failed, err := store.Get(context.Background(), task.TenantID, task.ID)
	if err != nil || failed.State != StateFailed || failed.ErrorCode != "attempts_exhausted" {
		t.Fatalf("failed = %+v err=%v", failed, err)
	}
}

func TestReclaimerExpiresAndSettlesUnknown(t *testing.T) {
	ctx := context.Background()
	clock := time.Now
	store := newMemoryStore(func() time.Time { return clock() })
	runtime := &fakeRuntime{resolve: func(key string) (pluginhost.Result, bool, error) {
		return pluginhost.Result{Key: key, Data: json.RawMessage(`{"stored":true}`)}, true, nil
	}}
	service := newTestService(t, store, runtime)
	reclaimer := &Reclaimer{TenantID: service.TenantID(), Store: store, Service: service, MaxAttempts: 5, Now: func() time.Time { return clock() }}

	stored, _, err := service.Enqueue(ctx, EnqueueRequest{
		PluginID: "test.echo", Method: "echo", IdempotencyKey: "stored-key", RetrySafe: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	claimed, ok, err := store.Claim(ctx, stored.TenantID, "crashed-owner", time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim: ok=%v err=%v", ok, err)
	}
	// The kernel dies: time moves past the lease. The plugin has a stored
	// success, so recovery settles it without re-execution.
	clock = func() time.Time { return time.Now().Add(2 * time.Minute) }
	report, err := reclaimer.Reclaim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if report.Expired != 1 || report.Resolved != 1 {
		t.Fatalf("report = %+v", report)
	}
	settled, err := store.Get(ctx, claimed.TenantID, claimed.ID)
	if err != nil || settled.State != StateSucceeded || settled.PreviousOwner != "crashed-owner" {
		t.Fatalf("settled = %+v err=%v", settled, err)
	}
}

// TestExternalSSEFanOutEnqueuesInsteadOfCallingPlugin pins the boundary from the
// plugin-action-tasks spec: an external service (SSE fan-out, MCP pool) never
// executes a plugin mutation itself. It enqueues; the dispatcher owns the call.
func TestExternalSSEFanOutEnqueuesInsteadOfCallingPlugin(t *testing.T) {
	store := newMemoryStore(nil)
	runtime := &fakeRuntime{call: func(key string) (pluginhost.Result, error) {
		return pluginhost.Result{Key: key, Data: json.RawMessage(`{"ok":true}`)}, nil
	}}
	service := newTestService(t, store, runtime)
	task, _, err := service.Enqueue(context.Background(), EnqueueRequest{
		PluginID: "test.echo", Method: "echo", IdempotencyKey: "sse-event-1",
		Payload: json.RawMessage(`{"event":"board.updated"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(runtime.callKeys) != 0 {
		t.Fatalf("the enqueue path performed %d plugin calls; the dispatcher owns execution", len(runtime.callKeys))
	}
	dispatcher, err := NewDispatcher(DispatcherOptions{
		TenantID: service.TenantID(), Store: store, Plugins: runtime, Owner: "sse-worker",
		Lease: time.Minute, CallTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dispatcher.DispatchOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(runtime.callKeys) != 1 || runtime.callKeys[0] != task.ID.String() {
		t.Fatalf("dispatcher calls = %v, want the task id %s", runtime.callKeys, task.ID)
	}
}

func TestStartupRecoveryRecoversLiveLease(t *testing.T) {
	ctx := context.Background()
	store := newMemoryStore(nil)
	runtime := &fakeRuntime{resolve: func(key string) (pluginhost.Result, bool, error) {
		return pluginhost.Result{Key: key, Data: json.RawMessage(`{"stored":true}`)}, true, nil
	}}
	service := newTestService(t, store, runtime)
	task := enqueueTest(t, service, runtime)
	if _, ok, err := store.Claim(ctx, task.TenantID, "crashed-kernel", 30*time.Second); err != nil || !ok {
		t.Fatalf("claim: ok=%v err=%v", ok, err)
	}
	reclaimer := &Reclaimer{TenantID: service.TenantID(), Store: store, Service: service}
	// A periodic pass must NOT touch a live lease.
	report, err := reclaimer.Reclaim(ctx)
	if err != nil || report.Expired != 0 {
		t.Fatalf("periodic reclaim = %+v err=%v", report, err)
	}
	running, _ := store.Get(ctx, task.TenantID, task.ID)
	if running.State != StateRunning {
		t.Fatalf("periodic reclaim changed a live lease: %+v", running)
	}
	// A kernel-start pass treats the row as unknown even inside the lease.
	report, err = reclaimer.ReclaimStartup(ctx)
	if err != nil || report.Recovered != 1 || report.Resolved != 1 {
		t.Fatalf("startup reclaim = %+v err=%v", report, err)
	}
	settled, err := store.Get(ctx, task.TenantID, task.ID)
	if err != nil || settled.State != StateSucceeded || settled.PreviousOwner != "crashed-kernel" {
		t.Fatalf("settled = %+v err=%v", settled, err)
	}
}

func TestDispatcherDrainWaitsForInflightSettle(t *testing.T) {
	ctx := context.Background()
	store := newMemoryStore(nil)
	started := make(chan struct{})
	runtime := &fakeRuntime{callCtx: func(callCtx context.Context, key string) (pluginhost.Result, error) {
		close(started)
		time.Sleep(100 * time.Millisecond)
		return pluginhost.Result{Key: key, Data: json.RawMessage(`{"ok":true}`)}, nil
	}}
	service := newTestService(t, store, runtime)
	dispatcher, err := NewDispatcher(DispatcherOptions{
		TenantID: service.TenantID(), Store: store, Plugins: runtime, Owner: "drain-worker",
		Lease: time.Minute, CallTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	task := enqueueTest(t, service, runtime)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = dispatcher.DispatchOnce(ctx)
	}()
	<-started
	drainCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := dispatcher.Drain(drainCtx); err != nil {
		t.Fatalf("drain: %v", err)
	}
	<-done
	settled, err := store.Get(ctx, task.TenantID, task.ID)
	if err != nil || settled.State != StateSucceeded {
		t.Fatalf("drained task = %+v err=%v", settled, err)
	}
}

func TestDispatcherDrainCancelsAfterDeadline(t *testing.T) {
	ctx := context.Background()
	store := newMemoryStore(nil)
	started := make(chan struct{})
	canceled := make(chan struct{})
	runtime := &fakeRuntime{callCtx: func(callCtx context.Context, key string) (pluginhost.Result, error) {
		close(started)
		<-callCtx.Done()
		close(canceled)
		return pluginhost.Result{Key: key}, &pluginhost.UnknownOutcomeError{Method: "echo", Key: key}
	}}
	service := newTestService(t, store, runtime)
	dispatcher, err := NewDispatcher(DispatcherOptions{
		TenantID: service.TenantID(), Store: store, Plugins: runtime, Owner: "drain-worker",
		Lease: time.Minute, CallTimeout: 30 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	task := enqueueTest(t, service, runtime)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = dispatcher.DispatchOnce(ctx)
	}()
	<-started
	drainCtx, cancel := context.WithTimeout(context.Background(), 75*time.Millisecond)
	defer cancel()
	err = dispatcher.Drain(drainCtx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("drain error = %v, want DeadlineExceeded", err)
	}
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("the in-flight call was not cancelled after the drain deadline")
	}
	<-done
	taskState, err := store.Get(ctx, task.TenantID, task.ID)
	if err != nil || taskState.State != StateUnknown {
		t.Fatalf("task after deadline drain = %+v err=%v", taskState, err)
	}
}

func TestCanonicalPayloadKeepsLargeIntegersExact(t *testing.T) {
	_, firstHash, err := CanonicalPayload(json.RawMessage(`{"n":9007199254740993}`))
	if err != nil {
		t.Fatal(err)
	}
	canonical, secondHash, err := CanonicalPayload(json.RawMessage(`{"n":9007199254740992}`))
	if err != nil {
		t.Fatal(err)
	}
	if string(canonical) != `{"n":9007199254740992}` {
		t.Fatalf("canonical payload = %s, want the exact integer", canonical)
	}
	if firstHash == secondHash {
		t.Fatal("2^53+1 and 2^53 collapsed to the same fingerprint")
	}
	tenant := uuid.New()
	if DeriveKey(tenant, "p", "m", firstHash) == DeriveKey(tenant, "p", "m", secondHash) {
		t.Fatal("distinct large integers derived the same idempotency key")
	}
	if _, _, err := CanonicalPayload(json.RawMessage(`{"a":1} {"b":2}`)); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("trailing data error = %v, want ErrInvalidTask", err)
	}
}

func TestReclaimerPagesPastOneBatch(t *testing.T) {
	ctx := context.Background()
	store := newMemoryStore(nil)
	runtime := &fakeRuntime{resolve: func(key string) (pluginhost.Result, bool, error) {
		return pluginhost.Result{Key: key, Data: json.RawMessage(`{"ok":true}`)}, true, nil
	}}
	service := newTestService(t, store, runtime)
	for index := 0; index < 250; index++ {
		task, _, err := service.Enqueue(ctx, EnqueueRequest{
			PluginID: "test.echo", Method: "echo",
			IdempotencyKey: "paged-" + strconv.Itoa(index),
		})
		if err != nil {
			t.Fatal(err)
		}
		claimed, ok, err := store.Claim(ctx, task.TenantID, "crashed", time.Minute)
		if err != nil || !ok {
			t.Fatalf("claim %d: ok=%v err=%v", index, ok, err)
		}
		if ok, err := store.MarkUnknown(ctx, task.TenantID, claimed.ID, "crashed", "test"); err != nil || !ok {
			t.Fatalf("mark unknown %d: ok=%v err=%v", index, ok, err)
		}
	}
	reclaimer := &Reclaimer{TenantID: service.TenantID(), Store: store, Service: service}
	report, err := reclaimer.Reclaim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if report.Resolved != 250 {
		t.Fatalf("resolved = %d, want all 250 (page is not a cap)", report.Resolved)
	}
}
