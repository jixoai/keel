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

	"github.com/jixoai/keel/internal/pluginhost"
)

// helperEnv marks the re-executed test binary as a plugin process.
const helperEnv = "KEEL_PLUGIN_TEST_HELPER"

// TestHelperPluginProcess is not a normal unit test: the supervisor re-executes
// this test binary with -test.run=^TestHelperPluginProcess$ and helperEnv=1.
// The process then serves the plugin protocol until the supervisor asks it to
// stop or kills it.
func TestHelperPluginProcess(t *testing.T) {
	if os.Getenv(helperEnv) != "1" {
		t.Skip("plugin helper process only")
	}

	var calls atomic.Int64
	store := pluginhost.NewMemoryIdempotencyStore()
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
		case "drop":
			// Simulate a connection that dies after the request was accepted
			// but before the outcome can be reported.
			return nil, pluginhost.ErrAbort
		case "fail":
			return nil, fmt.Errorf("deterministic failure")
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
	opts := pluginhost.ServerOptions{Handler: handler, Idempotency: store}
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
