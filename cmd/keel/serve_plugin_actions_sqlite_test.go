//go:build sqlite

package main

// End-to-end static process plugin path through the real `keel serve` assembly
// on SQLite: keel.toml → registry/supervisor/handshake → GET /v1/plugins →
// POST action → dispatcher → result → restart. The pluginaction package also
// covers the crash/unknown/resolve window directly.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/pluginhost"
)

const servePluginHelperEnv = "KEEL_SERVE_PLUGIN_HELPER"

// TestServePluginHelperProcess is the re-executed process plugin.
func TestServePluginHelperProcess(t *testing.T) {
	if os.Getenv(servePluginHelperEnv) != "1" {
		t.Skip("serve plugin helper process only")
	}
	handler := pluginhost.HandlerFunc(func(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
		switch method {
		case "echo":
			return params, nil
		default:
			return nil, fmt.Errorf("unknown method %q", method)
		}
	})
	if err := pluginhost.Serve(context.Background(), pluginhost.ServerOptions{
		Handler:             handler,
		Idempotency:         pluginhost.NewMemoryIdempotencyStore(),
		AllowEphemeralStore: true,
	}); err != nil {
		t.Fatalf("serve helper plugin: %v", err)
	}
}

func staticPluginTOML(t *testing.T) string {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("test executable: %v", err)
	}
	return fmt.Sprintf(`
[[plugins]]
id = "test.serve-echo"
version = "1.0.0"
executable = %s
capabilities = ["echo"]
args = ["-test.run=^TestServePluginHelperProcess$"]
data_namespace = "test.serve-echo"
env = { %s = "1" }
`, strconv.Quote(executable), servePluginHelperEnv)
}

func TestLiteServeStaticPluginActionE2E(t *testing.T) {
	dir := t.TempDir()
	project := newLiteProjectWithModules(t, dir, staticPluginTOML(t))
	project.opts.PluginsStateDir = filepath.Join(dir, "plugin-state")
	client := liteClient(t)

	first := startLiteServe(t, project.opts)
	base := "http://" + first.addr
	waitLiteReady(t, first)
	features := liteCapabilities(t, client, base)
	if !features["plugins.static"] || !features["plugins.actions"] {
		t.Fatalf("capabilities = %v, want static+actions", features)
	}

	status, body := liteDo(t, client, http.MethodGet, base+"/v1/plugins", nil, "")
	if status != http.StatusOK {
		t.Fatalf("inventory = %d %s", status, body)
	}
	var inventory struct {
		Static []struct {
			ID           string   `json:"id"`
			State        string   `json:"state"`
			Ready        bool     `json:"ready"`
			PID          int      `json:"pid"`
			Capabilities []string `json:"capabilities"`
		} `json:"static"`
	}
	if err := json.Unmarshal(body, &inventory); err != nil {
		t.Fatalf("inventory body: %v: %s", err, body)
	}
	if len(inventory.Static) != 1 || inventory.Static[0].ID != "test.serve-echo" ||
		!inventory.Static[0].Ready || inventory.Static[0].PID <= 0 ||
		inventory.Static[0].State != "ready" {
		t.Fatalf("static inventory = %+v (%s)", inventory.Static, body)
	}
	firstPID := inventory.Static[0].PID

	csrf := liteCSRF(t, client, base)
	status, body = liteDo(t, client, http.MethodPost, base+"/v1/plugins/test.serve-echo/actions",
		nil, csrf)
	if status != http.StatusBadRequest {
		// An empty body is accepted as an empty request and then fails on the
		// missing method; the important part is that the route is mounted.
		t.Fatalf("empty action = %d %s", status, body)
	}
	status, body = liteDo(t, client, http.MethodPost, base+"/v1/plugins/test.serve-echo/actions",
		jsonBody(t, map[string]any{
			"method": "echo", "capability": "echo",
			"payload": map[string]any{"message": "hello"}, "idempotencyKey": "serve-1",
		}), csrf)
	if status != http.StatusAccepted {
		t.Fatalf("enqueue = %d %s", status, body)
	}
	var task struct {
		ID    string `json:"id"`
		State string `json:"state"`
	}
	if err := json.Unmarshal(body, &task); err != nil || task.ID == "" {
		t.Fatalf("task body: %v: %s", err, body)
	}
	deadline := time.Now().Add(10 * time.Second)
	var settled struct {
		State  string          `json:"state"`
		Result json.RawMessage `json:"result"`
	}
	for {
		status, body = liteDo(t, client, http.MethodGet, base+"/v1/plugin-actions/"+task.ID, nil, "")
		if status != http.StatusOK {
			t.Fatalf("task status = %d %s", status, body)
		}
		if err := json.Unmarshal(body, &settled); err != nil {
			t.Fatalf("task body: %v: %s", err, body)
		}
		if settled.State == "succeeded" {
			break
		}
		if settled.State == "failed" || settled.State == "unknown" {
			t.Fatalf("task settled %s: %s", settled.State, body)
		}
		if time.Now().After(deadline) {
			t.Fatalf("task did not settle: %s", body)
		}
		time.Sleep(25 * time.Millisecond)
	}
	if string(settled.Result) != `{"message":"hello"}` {
		t.Fatalf("result = %s", settled.Result)
	}

	// A replay returns the settled task (200, same id).
	status, body = liteDo(t, client, http.MethodPost, base+"/v1/plugins/test.serve-echo/actions",
		jsonBody(t, map[string]any{
			"method": "echo", "capability": "echo",
			"payload": map[string]any{"message": "hello"}, "idempotencyKey": "serve-1",
		}), csrf)
	if status != http.StatusOK {
		t.Fatalf("replay = %d %s", status, body)
	}
	var replay struct {
		ID    string `json:"id"`
		State string `json:"state"`
	}
	if err := json.Unmarshal(body, &replay); err != nil || replay.ID != task.ID || replay.State != "succeeded" {
		t.Fatalf("replay body: %v: %s", err, body)
	}

	// Restart: the daemon stop drains and stops the child; the next serve
	// starts it again and the durable task rows survive.
	first.stop(t)
	second := startLiteServe(t, project.opts)
	defer second.stop(t)
	base = "http://" + second.addr
	waitLiteReady(t, second)
	// The local-only/off profile mints an ephemeral signing key per process, so
	// the first process's cookie/CSRF pair does not authenticate the second.
	client = liteClient(t)
	csrf = liteCSRF(t, client, base)
	status, body = liteDo(t, client, http.MethodGet, base+"/v1/plugins", nil, "")
	if status != http.StatusOK {
		t.Fatalf("inventory after restart = %d %s", status, body)
	}
	var restarted struct {
		Static []struct {
			ID    string `json:"id"`
			Ready bool   `json:"ready"`
			PID   int    `json:"pid"`
		} `json:"static"`
	}
	if err := json.Unmarshal(body, &restarted); err != nil {
		t.Fatalf("inventory after restart: %v: %s", err, body)
	}
	if len(restarted.Static) != 1 || !restarted.Static[0].Ready || restarted.Static[0].PID <= 0 ||
		restarted.Static[0].PID == firstPID {
		// The first child was explicitly stopped, so the restarted daemon
		// launches a fresh process; a live child would be adopted instead.
		t.Fatalf("restarted static inventory = %+v", restarted.Static)
	}
	status, body = liteDo(t, client, http.MethodPost, base+"/v1/plugins/test.serve-echo/actions",
		jsonBody(t, map[string]any{
			"method": "echo", "payload": map[string]any{"message": "after-restart"},
			"idempotencyKey": "serve-2",
		}), csrf)
	if status != http.StatusAccepted {
		t.Fatalf("enqueue after restart = %d %s", status, body)
	}
	var afterRestart struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &afterRestart); err != nil || afterRestart.ID == "" {
		t.Fatalf("task after restart: %v: %s", err, body)
	}
	deadline = time.Now().Add(10 * time.Second)
	for {
		status, body = liteDo(t, client, http.MethodGet, base+"/v1/plugin-actions/"+afterRestart.ID, nil, "")
		if status != http.StatusOK {
			t.Fatalf("status after restart = %d %s", status, body)
		}
		var state struct {
			State string `json:"state"`
		}
		if err := json.Unmarshal(body, &state); err != nil {
			t.Fatalf("body: %v: %s", err, body)
		}
		if state.State == "succeeded" {
			break
		}
		if state.State == "failed" || state.State == "unknown" {
			t.Fatalf("task after restart settled %s: %s", state.State, body)
		}
		if time.Now().After(deadline) {
			t.Fatalf("task after restart did not settle: %s", body)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func jsonBody(t *testing.T, value any) *bytes.Reader {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(raw)
}
