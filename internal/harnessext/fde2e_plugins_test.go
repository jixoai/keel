//go:build !windows

package harnessext

// Real-package integration for the official FDE2E BU/CU plugins (change
// keel-fde2e-bu-cu-plugins). The fake Omni server is the only substitute: the
// real plugin package is installed into the managed root, the real sidecar is
// spawned over the gateway's stdio protocol, and the real tool executes.
// Node is a documented runtime dependency of the official sidecar suite; the
// test skips when it is absent instead of failing on a host that cannot run it.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestFDE2EBrowserUsePluginAgainstFakeOmni(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not on PATH; the official sidecar suite requires Node >= 20")
	}
	ctx := context.Background()
	type captured struct {
		Path string
		Body map[string]any
	}
	requests := make(chan captured, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		switch r.URL.Path {
		case "/api/bridge/status":
			_, _ = w.Write([]byte(`{"ok":true,"bound":{"profileId":"omp-test","name":"test"},"executor":{"online":true,"kind":"bu","responsive":true},"totalExecutors":1}`))
		case "/api/cmd":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			requests <- captured{Path: r.URL.Path, Body: body}
			_, _ = w.Write([]byte(`{"ok":true,"action":"open","verified":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	t.Setenv("KEEL_FDE2E_OMNI_URL", server.URL)
	t.Setenv("KEEL_FDE2E_PROFILE_ID", "omp-test")
	t.Setenv("KEEL_FDE2E_INTERNAL_TOKEN", "test-token")
	t.Setenv("KEEL_FDE2E_SESSION_KEY", "session-1")
	t.Setenv("KEEL_FDE2E_TIMEOUT_MS", "5000")

	root := t.TempDir()
	harness := newSidecarHarness(t, root, newTestSidecarLoader(t, SidecarOptions{}))
	source, err := filepath.Abs(filepath.Join("..", "..", "plugins", "keel.browser-use"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := harness.manager.Install(ctx, InstallRequest{Path: source}, AuditContext{Actor: "test"}); err != nil {
		t.Fatalf("install: %v", err)
	}
	view, err := harness.manager.Enable(ctx, "keel.browser-use", AuditContext{Actor: "test"})
	if err != nil {
		t.Fatalf("enable: %v", err)
	}
	if !contains(view.Tools, "keel_browser-use_browser") {
		t.Fatalf("enabled tools = %v, want keel_browser-use_browser", view.Tools)
	}
	if !contains(harness.tools.list(), "keel_browser-use_browser") {
		t.Fatalf("model surface = %v, want the published browser tool", harness.tools.list())
	}

	// bind: the sidecar reads /api/bridge/status with the host headers.
	raw, err := harness.manager.InvokePluginTool(ctx, "keel.browser-use", "keel_browser-use_browser",
		json.RawMessage(`{"action":"bind"}`))
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	var bindDoc struct {
		StructuredContent map[string]any `json:"structuredContent"`
		IsError           bool           `json:"isError"`
	}
	if err := json.Unmarshal(raw, &bindDoc); err != nil {
		t.Fatalf("decode bind: %v (%s)", err, raw)
	}
	if bindDoc.IsError {
		t.Fatalf("bind returned isError: %s", raw)
	}
	bound, _ := bindDoc.StructuredContent["bound"].(map[string]any)
	if bound["profileId"] != "omp-test" {
		t.Fatalf("bound = %v", bindDoc.StructuredContent)
	}

	// run: the command reaches /api/cmd unchanged, with the profile attribution.
	raw, err = harness.manager.InvokePluginTool(ctx, "keel.browser-use", "keel_browser-use_browser",
		json.RawMessage(`{"action":"run","command":{"cmd":"open","url":"https://example.com"},"taskCardId":"card-1"}`))
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	var runDoc struct {
		StructuredContent map[string]any `json:"structuredContent"`
		IsError           bool           `json:"isError"`
	}
	if err := json.Unmarshal(raw, &runDoc); err != nil {
		t.Fatalf("decode run: %v (%s)", err, raw)
	}
	if runDoc.IsError {
		t.Fatalf("run returned isError: %s", raw)
	}
	reply, _ := runDoc.StructuredContent["reply"].(map[string]any)
	if reply["action"] != "open" {
		t.Fatalf("reply = %v", runDoc.StructuredContent)
	}
	select {
	case request := <-requests:
		if request.Path != "/api/cmd" {
			t.Fatalf("path = %q", request.Path)
		}
		if request.Body["profileId"] != "omp-test" || request.Body["taskCardId"] != "card-1" {
			t.Fatalf("dispatch body = %v", request.Body)
		}
		command, _ := request.Body["command"].(map[string]any)
		if command["cmd"] != "open" || command["url"] != "https://example.com" {
			t.Fatalf("command = %v", command)
		}
	default:
		t.Fatal("the sidecar did not call /api/cmd")
	}

	if _, err := harness.manager.Disable(ctx, "keel.browser-use", AuditContext{Actor: "test"}); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if contains(harness.tools.list(), "keel_browser-use_browser") {
		t.Fatalf("the disabled plugin's tool survived: %v", harness.tools.list())
	}
}

func TestFDE2EComputerUsePluginFailsClosedWithoutStopctl(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not on PATH; the official sidecar suite requires Node >= 20")
	}
	ctx := context.Background()
	t.Setenv("KEEL_FDE2E_PROFILE_ID", "")
	t.Setenv("KEEL_FDE2E_INTERNAL_TOKEN", "")
	t.Setenv("KEEL_FDE2E_CU_STOPCTL", "")
	root := t.TempDir()
	harness := newSidecarHarness(t, root, newTestSidecarLoader(t, SidecarOptions{}))
	source, err := filepath.Abs(filepath.Join("..", "..", "plugins", "keel.computer-use"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := harness.manager.Install(ctx, InstallRequest{Path: source}, AuditContext{Actor: "test"}); err != nil {
		t.Fatalf("install: %v", err)
	}
	view, err := harness.manager.Enable(ctx, "keel.computer-use", AuditContext{Actor: "test"})
	if err != nil {
		t.Fatalf("enable: %v", err)
	}
	if !contains(view.Tools, "keel_computer-use_computer") {
		t.Fatalf("enabled tools = %v, want keel_computer-use_computer", view.Tools)
	}
	raw, err := harness.manager.InvokePluginTool(ctx, "keel.computer-use", "keel_computer-use_computer",
		json.RawMessage(`{"action":"stop"}`))
	if err != nil {
		t.Fatalf("stop: %v", err)
	}
	var doc struct {
		StructuredContent map[string]any `json:"structuredContent"`
		IsError           bool           `json:"isError"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("decode: %v (%s)", err, raw)
	}
	if !doc.IsError || doc.StructuredContent["code"] != "E_NOT_CONFIGURED" {
		t.Fatalf("stop without stopctl = %s", raw)
	}
	missing, _ := doc.StructuredContent["missing"].([]any)
	if len(missing) != 1 || missing[0] != "KEEL_FDE2E_CU_STOPCTL" {
		t.Fatalf("missing = %v", doc.StructuredContent["missing"])
	}
	if _, err := harness.manager.Disable(ctx, "keel.computer-use", AuditContext{Actor: "test"}); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if contains(harness.tools.list(), "keel_computer-use_computer") {
		t.Fatalf("the disabled plugin's tool survived: %v", harness.tools.list())
	}
}
