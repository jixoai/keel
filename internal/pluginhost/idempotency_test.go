package pluginhost_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/pluginhost"
)

func TestFileIdempotencyStorePersistsAndExpires(t *testing.T) {
	path := filepath.Join(t.TempDir(), "idempotency.json")
	store, err := pluginhost.NewFileIdempotencyStore(path, 250*time.Millisecond)
	if err != nil {
		t.Fatalf("new file store: %v", err)
	}
	record := pluginhost.StoredResult{
		Method:      "echo",
		Fingerprint: "sha256:test",
		Status:      pluginhost.StoredOK,
		Result:      []byte(`{"ok":true}`),
	}
	if err := store.Save(context.Background(), "key", record); err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded, found, err := store.Lookup(context.Background(), "key")
	if err != nil || !found {
		t.Fatalf("lookup = %+v, %v, %v", loaded, found, err)
	}
	if string(loaded.Result) != `{"ok":true}` {
		t.Fatalf("loaded result = %s", loaded.Result)
	}

	reopened, err := pluginhost.NewFileIdempotencyStore(path, 0)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	if _, found, err := reopened.Lookup(context.Background(), "key"); err != nil || !found {
		t.Fatalf("durable lookup = %v, %v", found, err)
	}

	time.Sleep(300 * time.Millisecond)
	if _, found, err := store.Lookup(context.Background(), "key"); err != nil || found {
		t.Fatalf("expired lookup = found=%v err=%v", found, err)
	}
	if err := store.Save(context.Background(), "key", record); err != nil {
		t.Fatalf("save after expiry: %v", err)
	}
	if _, found, err := store.Lookup(context.Background(), "key"); err != nil || !found {
		t.Fatalf("re-saved lookup = found=%v err=%v", found, err)
	}
}

func TestFileIdempotencyStoreRejectsMalformedRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "idempotency.json")
	store, err := pluginhost.NewFileIdempotencyStore(path, 0)
	if err != nil {
		t.Fatalf("new file store: %v", err)
	}
	cases := []pluginhost.StoredResult{
		{Status: pluginhost.StoredOK},
		{Method: "echo", Status: pluginhost.StoredOK},
		{Method: "echo", Fingerprint: "sha256:test", Status: "bogus"},
		{Method: "echo", Fingerprint: "sha256:test", Status: pluginhost.StoredOK, Result: []byte(`not-json`)},
	}
	for _, record := range cases {
		if err := store.Save(context.Background(), "key", record); err == nil {
			t.Fatalf("malformed record was saved: %+v", record)
		}
	}
	if _, found, err := store.Lookup(context.Background(), "key"); err != nil || found {
		t.Fatalf("malformed save left a record: found=%v err=%v", found, err)
	}
}

func TestDurableStoreReplaysAcrossProcessRestart(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "idempotency.json")
	opts := testOptions(t, func(opts *pluginhost.Options) {
		opts.Env = append(opts.Env, helperStoreEnv+"="+storePath)
	})
	first := startSupervisor(t, opts)
	ctx, cancel := callContext(t)
	defer cancel()
	result, err := first.Call(ctx, "echo", map[string]any{"durable": true}, pluginhost.CallOptions{Key: "durable-key"})
	if err != nil {
		t.Fatalf("first durable call: %v", err)
	}
	if result.Duplicate {
		t.Fatal("first durable call was already a duplicate")
	}
	if err := first.Stop(ctx); err != nil {
		t.Fatalf("stop first process: %v", err)
	}

	second := startSupervisor(t, opts)
	replayed, err := second.Call(ctx, "echo", map[string]any{"durable": true}, pluginhost.CallOptions{Key: "durable-key"})
	if err != nil {
		t.Fatalf("replayed durable call: %v", err)
	}
	if !replayed.Duplicate {
		t.Fatalf("durable restart did not replay the stored outcome: %+v", replayed)
	}
	if string(replayed.Data) != string(result.Data) {
		t.Fatalf("replayed data %s, want %s", replayed.Data, result.Data)
	}
	resolved, found, err := second.Resolve(ctx, "echo", "durable-key")
	if err != nil || !found {
		t.Fatalf("resolve durable key = %+v, %v, %v", resolved, found, err)
	}
	if string(resolved.Data) != string(result.Data) {
		t.Fatalf("resolved durable data %s, want %s", resolved.Data, result.Data)
	}
}

func TestFileIdempotencyStoreKeepsFirstOutcome(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "idempotency.json")
	store, err := pluginhost.NewFileIdempotencyStore(storePath, 0)
	if err != nil {
		t.Fatalf("new file store: %v", err)
	}
	if err := store.Save(context.Background(), "key", pluginhost.StoredResult{
		Method: "first", Fingerprint: "sha256:one", Status: pluginhost.StoredOK, Result: []byte(`{}`),
	}); err != nil {
		t.Fatalf("save first: %v", err)
	}
	if err := store.Save(context.Background(), "key", pluginhost.StoredResult{
		Method: "second", Fingerprint: "sha256:two", Status: pluginhost.StoredOK, Result: []byte(`{}`),
	}); err != nil {
		t.Fatalf("save second: %v", err)
	}
	stored, found, err := store.Lookup(context.Background(), "key")
	if err != nil || !found {
		t.Fatalf("lookup = %+v, %v, %v", stored, found, err)
	}
	if stored.Method != "first" {
		t.Fatalf("store overwrote the first durable outcome: %+v", stored)
	}
}

func TestDurableStoreReplaysAfterCrash(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "idempotency.json")
	opts := testOptions(t, func(opts *pluginhost.Options) {
		opts.Env = append(opts.Env, helperStoreEnv+"="+storePath)
		opts.Restart = pluginhost.RestartOnFailure
		opts.RestartBackoff = 20 * time.Millisecond
		opts.MaxRestarts = 2
	})
	supervisor := startSupervisor(t, opts)
	oldPID := supervisor.PID()
	ctx, cancel := callContext(t)
	defer cancel()

	result, err := supervisor.Call(ctx, "echo", map[string]any{"crash": true}, pluginhost.CallOptions{Key: "crash-key"})
	if err != nil || result.Duplicate {
		t.Fatalf("first crash-replay call = %+v, %v", result, err)
	}
	if _, err := supervisor.Call(ctx, "exit", nil, pluginhost.CallOptions{Key: "crash-exit"}); !errors.Is(err, pluginhost.ErrOutcomeUnknown) {
		t.Fatalf("crash call = %v, want ErrOutcomeUnknown", err)
	}
	waitFor(t, 5*time.Second, "crash restart", func() bool {
		status := supervisor.Status()
		return status.State == pluginhost.StateReady && status.PID != 0 && status.PID != oldPID
	})
	replayed, err := supervisor.Call(ctx, "echo", map[string]any{"crash": true}, pluginhost.CallOptions{Key: "crash-key"})
	if err != nil {
		t.Fatalf("replayed after crash: %v", err)
	}
	if !replayed.Duplicate {
		t.Fatalf("crash restart did not replay the durable outcome: %+v", replayed)
	}
	if string(replayed.Data) != string(result.Data) {
		t.Fatalf("replayed after crash data %s, want %s", replayed.Data, result.Data)
	}
	resolved, found, err := supervisor.Resolve(ctx, "echo", "crash-key")
	if err != nil || !found {
		t.Fatalf("resolve after crash = %+v, %v, %v", resolved, found, err)
	}
	if string(resolved.Data) != string(result.Data) {
		t.Fatalf("resolved after crash data %s, want %s", resolved.Data, result.Data)
	}
}
