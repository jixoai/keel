package pluginhost_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/pluginhost"
)

const (
	// helperEnv marks the re-executed test binary as a plugin process.
	helperEnv = "KEEL_PLUGIN_TEST_HELPER"
	// kernelHelperEnv marks a separate "kernel" process that starts a plugin,
	// detaches and exits without stopping it.
	kernelHelperEnv         = "KEEL_KERNEL_HELPER"
	kernelHelperStateEnv    = "KEEL_KERNEL_HELPER_STATE"
	kernelHelperPIDEnv      = "KEEL_KERNEL_HELPER_PID_FILE"
	kernelHelperNoDetachEnv = "KEEL_KERNEL_HELPER_NO_DETACH"
	helperStoreEnv          = "KEEL_PLUGIN_TEST_STORE"
)

// TestHelperPluginProcess is not a normal unit test: the supervisor re-executes
// this test binary with -test.run=^TestHelperPluginProcess$ and helperEnv=1.
// The process then serves the plugin protocol until the supervisor asks it to
// stop or kills it.
func TestHelperPluginProcess(t *testing.T) {
	if os.Getenv(helperEnv) != "1" {
		t.Skip("plugin helper process only")
	}

	var calls atomic.Int64
	var unstableOnce atomic.Bool
	var store pluginhost.IdempotencyStore = pluginhost.NewMemoryIdempotencyStore()
	durable := false
	if path := os.Getenv(helperStoreEnv); path != "" {
		fileStore, err := pluginhost.NewFileIdempotencyStore(path, 0)
		if err != nil {
			t.Fatalf("open durable idempotency store: %v", err)
		}
		store = fileStore
		durable = true
	}
	handler := pluginhost.HandlerFunc(func(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
		switch method {
		case "echo":
			return params, nil
		case "pid":
			return json.Marshal(map[string]int{"pid": os.Getpid()})
		case "increment":
			count := calls.Add(1)
			return json.Marshal(map[string]int64{"count": count})
		case "calls":
			return json.Marshal(map[string]int64{"count": calls.Load()})
		case "unstable":
			if !unstableOnce.Swap(true) {
				return nil, pluginhost.ErrAbort
			}
			count := calls.Add(1)
			return json.Marshal(map[string]int64{"count": count})
		case "fail":
			return nil, fmt.Errorf("deterministic failure")
		case "log":
			fmt.Fprintln(os.Stdout, "plugin stdout")
			fmt.Fprintln(os.Stderr, "plugin stderr")
			return json.RawMessage(`{"logged":true}`), nil
		case "getenv":
			var name string
			if err := json.Unmarshal(params, &name); err != nil {
				return nil, err
			}
			return json.Marshal(os.Getenv(name))
		case "hang":
			time.Sleep(time.Hour)
			return nil, nil
		case "sleep_short":
			time.Sleep(150 * time.Millisecond)
			return json.RawMessage(`{"slept":true}`), nil
		case "huge":
			payload, err := json.Marshal(strings.Repeat("x", pluginhost.MaxFrameBytes))
			if err != nil {
				return nil, err
			}
			return payload, nil
		case "lock_inherited":
			var lockPath string
			if err := json.Unmarshal(params, &lockPath); err != nil {
				return nil, err
			}
			return json.Marshal(inheritedLockFD(lockPath))
		case "exit":
			code := 7
			if raw := os.Getenv("KEEL_PLUGIN_TEST_EXIT_CODE"); raw != "" {
				if parsed, err := strconv.Atoi(raw); err == nil {
					code = parsed
				}
			}
			os.Exit(code)
			return nil, nil
		default:
			return nil, fmt.Errorf("unknown method %q", method)
		}
	})
	opts := pluginhost.ServerOptions{Handler: handler, Idempotency: store, AllowEphemeralStore: !durable}
	if value := os.Getenv("KEEL_PLUGIN_TEST_ADVERTISE_ID"); value != "" {
		opts.ID = value
	}
	if value := os.Getenv("KEEL_PLUGIN_TEST_ADVERTISE_VERSION"); value != "" {
		opts.Version = value
	}
	if value := os.Getenv("KEEL_PLUGIN_TEST_ADVERTISE_CAPABILITIES"); value != "" {
		opts.Capabilities = strings.Split(value, ",")
	}
	if err := pluginhost.Serve(context.Background(), opts); err != nil {
		t.Fatalf("serve helper plugin: %v", err)
	}
}
