package main

// Host-side integration tests for keel-browser-port task 1.6: the BrowserPort
// URL/per-process-secret pair is injected into the one sidecar whose manifest
// declares both names in entry.env, and it is available before manager.Boot
// activates that sidecar. The fixture uses the production constructor
// (newPluginSurface), the real sidecar loader/transport/process supervision and
// a real sidecar process (this test binary re-executed as the trusted-context
// callback helper, whose `env` tool returns its environment).
//
// The tests cover the review P2 ordering explicitly: TestBrowserPortEnvIsInjected-
// BeforeBoot never enables the plugin after construction, so a successful `env`
// call proves Boot read the values from HostEnv at the first activation.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/browserport"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/pluginpkg"
	"github.com/jixoai/keel/internal/store"
)

const browserPortTestListenAddr = "127.0.0.1:13750"

// syncBuffer is a slog sink safe to read after the operations under test while
// background supervision goroutines may still write.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(data)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type browserPortSurfaceFixture struct {
	surface *pluginSurface
	logs    *syncBuffer
}

func newBrowserPortSurfaceFixture(t *testing.T, tenantID uuid.UUID, root string, persistence harnessext.PluginPersistence) *browserPortSurfaceFixture {
	t.Helper()
	return newBrowserPortSurfaceFixtureAt(t, tenantID, root, persistence, browserPortTestListenAddr)
}

func newBrowserPortSurfaceFixtureAt(t *testing.T, tenantID uuid.UUID, root string, persistence harnessext.PluginPersistence, listenAddr string) *browserPortSurfaceFixture {
	t.Helper()
	fixture, err := buildBrowserPortSurface(t, tenantID, root, persistence, listenAddr)
	if err != nil {
		t.Fatalf("newPluginSurface: %v", err)
	}
	return fixture
}

// buildBrowserPortSurface runs the production constructor and returns its error
// instead of failing the test, so a boot-time refusal (a non-loopback listener
// with a declaring manifest) can be asserted. On failure the constructor closes
// the callback/sidecar resources itself; the runtime is cleaned up by the test.
func buildBrowserPortSurface(t *testing.T, tenantID uuid.UUID, root string, persistence harnessext.PluginPersistence, listenAddr string) (*browserPortSurfaceFixture, error) {
	t.Helper()
	rt := pluginPromptTestRuntime(t)
	hooks := harnessext.NewHookBus(harnessext.HookBusOptions{Logger: discardLogger()})
	decisions := harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{Logger: discardLogger()})
	triggers := harnessext.NewTriggerEngine(harnessext.TriggerEngineOptions{Hooks: hooks, Logger: discardLogger()})
	partials := harnessext.NewPartialHub()
	subagents := harnessext.NewSubagentRunner(harnessext.SubagentOptions{Hooks: hooks, Logger: discardLogger()})
	t.Cleanup(func() {
		triggers.Close()
		decisions.Close()
		hooks.Close()
	})
	logs := &syncBuffer{}
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	auditor, err := browserport.NewAuditor(browserport.NewMemoryAudit())
	if err != nil {
		t.Fatalf("auditor: %v", err)
	}
	surface, err := newPluginSurface(context.Background(), rt, persistence, serveOptions{
		TenantID:         tenantID,
		PluginsRoot:      root,
		SecretKey:        []byte("0123456789abcdef0123456789abcdef"),
		Addr:             listenAddr,
		BrowserPortAudit: auditor,
	}, callbackAccessBridge{}, hooks, triggers, decisions, nil, nil, subagents, partials, nil, nil, logger)
	if err != nil {
		return &browserPortSurfaceFixture{logs: logs}, err
	}
	t.Cleanup(func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		// Mirror the product order: supervised sidecars stop before the callback
		// listener they may call while draining.
		surface.runtime.Close(closeCtx)
		if surface.callback != nil {
			surface.callback.Close(closeCtx)
		}
		if surface.stopBrowserPortSweep != nil {
			surface.stopBrowserPortSweep()
		}
	})
	return &browserPortSurfaceFixture{surface: surface, logs: logs}, nil
}

// writeBrowserPortSidecarPackage writes a sidecar package that re-executes the
// trusted-context helper. Its `env` tool reports os.Environ(), so the test can
// assert exactly what the process received. declared names are appended to the
// helper's own environment names.
func writeBrowserPortSidecarPackage(t *testing.T, root, id string, declared ...string) string {
	t.Helper()
	return writeBrowserPortPackage(t, root, id, pluginpkg.KindSidecar, declared...)
}

// writeBrowserPortWebviewBackendPackage writes a webview package whose optional
// backend is loaded by the same sidecar loader. It declares provides.ui so the
// manifest is valid webview, not a sidecar in disguise.
func writeBrowserPortWebviewBackendPackage(t *testing.T, root, id string, declared ...string) string {
	t.Helper()
	return writeBrowserPortPackage(t, root, id, pluginpkg.KindWebview, declared...)
}

func writeBrowserPortPackage(t *testing.T, root, id string, kind pluginpkg.Kind, declared ...string) string {
	t.Helper()
	dir := filepath.Join(root, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	names := append([]string{"KEEL_TEST_CONTEXT_SIDECAR", "KEEL_TEST_CONTEXT_MODE"}, declared...)
	var env strings.Builder
	for _, name := range names {
		env.WriteString("    - " + name + "\n")
	}
	ui := ""
	if kind == pluginpkg.KindWebview {
		ui = "  ui:\n    entry: index.html\n"
	}
	manifest := fmt.Sprintf(`id: %s
version: 1.0.0
kind: %s
description: "browser port env fixture"
engines:
  keel: ">=0.1.0 <1.0.0"
provides:
  tools: [whoami, env]
%spermissions:
  tools: [whoami, env]
trusted_context:
  tools: [whoami]
entry:
  command: [%s, -test.run=^TestPluginContextCallbackSidecarHelper$]
  env:
%s`, id, kind, ui, callbackTestBinary(t), env.String())
	if err := os.WriteFile(filepath.Join(dir, "plugin.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if kind == pluginpkg.KindWebview {
		if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html><title>fixture</title>"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func seedBrowserPortPlugin(t *testing.T, persistence *callbackPersistence, tenantID uuid.UUID, id, dir, state string) {
	t.Helper()
	if err := persistence.UpsertPlugin(context.Background(), store.PluginRecord{
		TenantID: tenantID,
		ID:       id,
		Version:  "1.0.0",
		Kind:     string(pluginpkg.KindSidecar),
		State:    state,
		Path:     dir,
	}); err != nil {
		t.Fatalf("seed plugin row: %v", err)
	}
}

func invokeBrowserPortEnvTool(t *testing.T, surface *pluginSurface, id string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	raw, err := surface.manager.InvokePluginTool(ctx, id, "env", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("invoke env: %v", err)
	}
	var document struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatalf("decode env result: %v (%s)", err, raw)
	}
	var text strings.Builder
	for _, block := range document.Content {
		text.WriteString(block.Text)
	}
	return text.String()
}

func browserPortPluginView(t *testing.T, surface *pluginSurface, id string) harnessext.PluginView {
	t.Helper()
	for _, view := range surface.manager.Snapshot().Plugins {
		if view.ID == id {
			return view
		}
	}
	t.Fatalf("plugin %s is missing from the inventory", id)
	return harnessext.PluginView{}
}

func TestBrowserPortURLIsLoopbackWire(t *testing.T) {
	cases := []struct {
		addr    string
		want    string
		wantErr bool
	}{
		{addr: "127.0.0.1:13750", want: "http://127.0.0.1:13750" + browserPortPath},
		{addr: "0.0.0.0:13750", want: "http://127.0.0.1:13750" + browserPortPath},
		{addr: "[::]:13750", want: "http://127.0.0.1:13750" + browserPortPath},
		{addr: "[::1]:13750", want: "http://[::1]:13750" + browserPortPath},
		{addr: "localhost:13750", want: "http://127.0.0.1:13750" + browserPortPath},
		{addr: "", wantErr: true},
		{addr: "not-an-address", wantErr: true},
		{addr: "192.0.2.10:13750", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.addr, func(t *testing.T) {
			got, err := browserPortURL(tc.addr)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("browserPortURL(%q) = %q, want an error", tc.addr, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("browserPortURL(%q): %v", tc.addr, err)
			}
			if got != tc.want {
				t.Fatalf("browserPortURL(%q) = %q, want %q", tc.addr, got, tc.want)
			}
		})
	}
}

// TestBrowserPortEnvIsInjectedBeforeBoot is the ordering proof for the 1.3
// review P2: the sidecar is persisted as enabled, manager.Boot activates it,
// and the test never calls Enable afterwards. The `env` tool therefore proves
// the URL and secret were in HostEnv before Boot read them at activation.
func TestBrowserPortEnvIsInjectedBeforeBoot(t *testing.T) {
	const id = "demo.browserport"
	t.Setenv("KEEL_TEST_CONTEXT_SIDECAR", "1")
	t.Setenv("KEEL_TEST_CONTEXT_MODE", "ok")
	tenantID := uuid.MustParse(callbackTestTenant)
	root := t.TempDir()
	dir := writeBrowserPortSidecarPackage(t, root, id, browserPortEnvURL, browserPortEnvSecret)
	persistence := newCallbackPersistence()
	seedBrowserPortPlugin(t, persistence, tenantID, id, dir, store.PluginStateEnabled)

	fixture := newBrowserPortSurfaceFixture(t, tenantID, root, persistence)
	surface := fixture.surface
	if surface.browserPort == nil {
		t.Fatal("the route was not armed for the declaring sidecar")
	}
	wantURL := "http://" + browserPortTestListenAddr + browserPortPath
	text := invokeBrowserPortEnvTool(t, surface, id)
	if !strings.Contains(text, browserPortEnvURL+"="+wantURL) {
		t.Fatalf("the sidecar did not receive the loopback wire URL %q:\n%s", wantURL, text)
	}
	if !strings.Contains(text, browserPortEnvSecret+"="+surface.browserPort.secret) {
		t.Fatal("the sidecar's secret is not the one the wire handler uses")
	}
	if strings.Contains(fixture.logs.String(), surface.browserPort.secret) {
		t.Fatal("the BrowserPort secret was written to the host log")
	}
}

// TestBrowserPortEnvSurvivesLaterActivation covers the same HostEnv path for an
// activation after Boot (the reconnect/restart path): the package is installed
// but disabled at construction, and Enable materializes it later with the same
// process secret the route uses.
func TestBrowserPortEnvSurvivesLaterActivation(t *testing.T) {
	const id = "demo.browserport.late"
	t.Setenv("KEEL_TEST_CONTEXT_SIDECAR", "1")
	t.Setenv("KEEL_TEST_CONTEXT_MODE", "ok")
	tenantID := uuid.MustParse(callbackTestTenant)
	root := t.TempDir()
	dir := writeBrowserPortSidecarPackage(t, root, id, browserPortEnvURL, browserPortEnvSecret)
	persistence := newCallbackPersistence()
	seedBrowserPortPlugin(t, persistence, tenantID, id, dir, store.PluginStateInstalled)

	fixture := newBrowserPortSurfaceFixture(t, tenantID, root, persistence)
	surface := fixture.surface
	if surface.browserPort == nil {
		t.Fatal("the route was not armed from the installed sidecar manifest")
	}
	secret := surface.browserPort.secret
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := surface.manager.Enable(ctx, id, harnessext.AuditContext{Actor: "test"}); err != nil {
		t.Fatalf("enable sidecar: %v", err)
	}
	text := invokeBrowserPortEnvTool(t, surface, id)
	if !strings.Contains(text, browserPortEnvURL+"=http://"+browserPortTestListenAddr+browserPortPath) {
		t.Fatalf("a later activation did not receive the wire URL:\n%s", text)
	}
	if !strings.Contains(text, browserPortEnvSecret+"="+secret) {
		t.Fatal("a later activation did not receive the route's secret")
	}
}

// TestBrowserPortPartialEnvFailsActivation pins the all-or-nothing rule: a
// manifest that declares only one of the pair fails activation with the missing
// name in its diagnostics, gets no values, and does not arm the route.
func TestBrowserPortPartialEnvFailsActivation(t *testing.T) {
	for _, tc := range []struct {
		name        string
		declared    string
		wantMissing string
	}{
		{name: "url only", declared: browserPortEnvURL, wantMissing: browserPortEnvSecret},
		{name: "secret only", declared: browserPortEnvSecret, wantMissing: browserPortEnvURL},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := "demo.browserport.partial"
			t.Setenv("KEEL_TEST_CONTEXT_SIDECAR", "1")
			t.Setenv("KEEL_TEST_CONTEXT_MODE", "ok")
			tenantID := uuid.MustParse(callbackTestTenant)
			root := t.TempDir()
			dir := writeBrowserPortSidecarPackage(t, root, id, tc.declared)
			persistence := newCallbackPersistence()
			seedBrowserPortPlugin(t, persistence, tenantID, id, dir, store.PluginStateEnabled)

			fixture := newBrowserPortSurfaceFixture(t, tenantID, root, persistence)
			surface := fixture.surface
			if surface.browserPort != nil {
				t.Fatal("the route was armed for a partial BrowserPort declaration")
			}
			view := browserPortPluginView(t, surface, id)
			if string(view.State) != store.PluginStateFailed {
				t.Fatalf("plugin state = %q, want failed (diagnostics: %v)", view.State, view.Diagnostics)
			}
			diagnostics := strings.Join(view.Diagnostics, "\n")
			if !strings.Contains(diagnostics, tc.wantMissing) {
				t.Fatalf("the failed activation does not name the missing %s:\n%s", tc.wantMissing, diagnostics)
			}
			if strings.Contains(diagnostics, browserPortEnvSecret+"=") || strings.Contains(diagnostics, browserPortEnvURL+"=http") {
				t.Fatal("the failed activation diagnostics leaked a host-generated value")
			}
			// The failed activation must land in the durable plugin audit trail,
			// naming the missing declaration and never the host value.
			var failedAudit *store.PluginAuditEntry
			rows := persistence.auditSnapshot()
			for i := range rows {
				if rows[i].PluginID == id && rows[i].Action == store.PluginActionEnable && rows[i].Result == store.PluginResultFailed {
					failedAudit = &rows[i]
					break
				}
			}
			if failedAudit == nil {
				t.Fatalf("the failed activation has no enable/failed audit row: %+v", rows)
			}
			detail := string(failedAudit.Detail)
			if !strings.Contains(detail, tc.wantMissing) {
				t.Fatalf("the audit detail does not name the missing %s: %s", tc.wantMissing, detail)
			}
			if strings.Contains(detail, browserPortEnvSecret+"=") || strings.Contains(detail, browserPortEnvURL+"=http") {
				t.Fatalf("the audit detail leaked a host-generated value: %s", detail)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if _, err := surface.manager.InvokePluginTool(ctx, id, "env", json.RawMessage(`{}`)); err == nil {
				t.Fatal("a partially declared sidecar was reachable")
			}
		})
	}
}

// TestBrowserPortEnvConsumerRejectsLaterDeclaringSidecar covers the frozen
// audience: a sidecar installed after Boot that also declares both names is not
// the consumer derived at startup, so its activation fails instead of silently
// acquiring the process secret. The audience sidecar still holds the same value
// after the refresh.
func TestBrowserPortEnvConsumerRejectsLaterDeclaringSidecar(t *testing.T) {
	const firstID = "demo.browserport.first"
	const lateID = "demo.browserport.late"
	t.Setenv("KEEL_TEST_CONTEXT_SIDECAR", "1")
	t.Setenv("KEEL_TEST_CONTEXT_MODE", "ok")
	tenantID := uuid.MustParse(callbackTestTenant)
	root := t.TempDir()
	firstDir := writeBrowserPortSidecarPackage(t, root, firstID, browserPortEnvURL, browserPortEnvSecret)
	persistence := newCallbackPersistence()
	seedBrowserPortPlugin(t, persistence, tenantID, firstID, firstDir, store.PluginStateEnabled)

	fixture := newBrowserPortSurfaceFixture(t, tenantID, root, persistence)
	surface := fixture.surface
	if surface.browserPort == nil {
		t.Fatal("the route was not armed for the boot-time audience")
	}
	secret := surface.browserPort.secret
	// Install a second declaring sidecar after the audience decision.
	writeBrowserPortSidecarPackage(t, root, lateID, browserPortEnvURL, browserPortEnvSecret)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := surface.manager.Refresh(ctx); err != nil {
		t.Fatalf("refresh after the late install: %v", err)
	}
	if _, err := surface.manager.Enable(ctx, lateID, harnessext.AuditContext{Actor: "test"}); err == nil {
		t.Fatal("a later declaring sidecar activated and could acquire the secret")
	}
	view := browserPortPluginView(t, surface, lateID)
	if string(view.State) != store.PluginStateFailed {
		t.Fatalf("late sidecar state = %q, want failed", view.State)
	}
	if !strings.Contains(strings.Join(view.Diagnostics, "\n"), "not its consumer") {
		t.Fatalf("the failure does not explain the frozen audience: %v", view.Diagnostics)
	}
	// The boot-time audience keeps working with the same secret.
	text := invokeBrowserPortEnvTool(t, surface, firstID)
	if !strings.Contains(text, browserPortEnvSecret+"="+secret) {
		t.Fatal("the audience sidecar lost its secret after the refresh")
	}
}

// TestBrowserPortNonLoopbackListenerWithoutDeclaration keeps an unrelated
// deployment booting: a non-loopback API bind cannot serve the loopback wire,
// but nothing fails until a manifest actually declares the port.
func TestBrowserPortNonLoopbackListenerWithoutDeclaration(t *testing.T) {
	tenantID := uuid.MustParse(callbackTestTenant)
	fixture := newBrowserPortSurfaceFixtureAt(t, tenantID, t.TempDir(), newCallbackPersistence(), "192.0.2.10:13750")
	if fixture.surface.browserPort != nil {
		t.Fatal("a non-loopback listener armed the BrowserPort route")
	}
}

// TestBrowserPortEnvNotInjectedWhenUndeclared covers the no-declaration case:
// neither value reaches the sidecar, a same-named process variable is stripped,
// and the route stays unarmed.
func TestBrowserPortEnvNotInjectedWhenUndeclared(t *testing.T) {
	const id = "demo.browserport.none"
	t.Setenv("KEEL_TEST_CONTEXT_SIDECAR", "1")
	t.Setenv("KEEL_TEST_CONTEXT_MODE", "ok")
	// A deployment-owned process variable must not leak into a sidecar that did
	// not declare the name; the host value reserves the name even when unused.
	t.Setenv(browserPortEnvURL, "http://leak.invalid/")
	t.Setenv(browserPortEnvSecret, "deployment-secret-must-not-leak")
	tenantID := uuid.MustParse(callbackTestTenant)
	root := t.TempDir()
	dir := writeBrowserPortSidecarPackage(t, root, id)
	persistence := newCallbackPersistence()
	seedBrowserPortPlugin(t, persistence, tenantID, id, dir, store.PluginStateEnabled)

	fixture := newBrowserPortSurfaceFixture(t, tenantID, root, persistence)
	surface := fixture.surface
	if surface.browserPort != nil {
		t.Fatal("the route was armed without a sidecar declaring both env names")
	}
	text := invokeBrowserPortEnvTool(t, surface, id)
	for _, forbidden := range []string{
		browserPortEnvURL + "=",
		browserPortEnvSecret + "=",
		"deployment-secret-must-not-leak",
		"leak.invalid",
	} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("an undeclared BrowserPort value reached the sidecar (%q):\n%s", forbidden, text)
		}
	}
}

// TestBrowserPortWebviewBackendNeverReceivesSecret closes the review P2: a
// webview package may carry a sidecar backend (the same loader spawns it), but
// it is never the audience. Its full BrowserPort declaration is refused at
// activation, so no second process holds the live wire secret. With an audience
// sidecar present the route still arms for that sidecar only; without one the
// route stays unarmed.
func TestBrowserPortWebviewBackendNeverReceivesSecret(t *testing.T) {
	t.Setenv("KEEL_TEST_CONTEXT_SIDECAR", "1")
	t.Setenv("KEEL_TEST_CONTEXT_MODE", "ok")
	for _, tc := range []struct {
		name         string
		withAudience bool
	}{
		{name: "with audience", withAudience: true},
		{name: "without audience", withAudience: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const audienceID = "demo.browserport.audience"
			const webviewID = "demo.browserport.webview"
			tenantID := uuid.MustParse(callbackTestTenant)
			root := t.TempDir()
			persistence := newCallbackPersistence()
			if tc.withAudience {
				audienceDir := writeBrowserPortSidecarPackage(t, root, audienceID, browserPortEnvURL, browserPortEnvSecret)
				seedBrowserPortPlugin(t, persistence, tenantID, audienceID, audienceDir, store.PluginStateEnabled)
			}
			webviewDir := writeBrowserPortWebviewBackendPackage(t, root, webviewID, browserPortEnvURL, browserPortEnvSecret)
			seedBrowserPortPlugin(t, persistence, tenantID, webviewID, webviewDir, store.PluginStateEnabled)

			fixture := newBrowserPortSurfaceFixture(t, tenantID, root, persistence)
			surface := fixture.surface
			if tc.withAudience {
				if surface.browserPort == nil {
					t.Fatal("the audience sidecar did not arm the route")
				}
			} else if surface.browserPort != nil {
				t.Fatal("a webview backend alone armed the BrowserPort route")
			}
			view := browserPortPluginView(t, surface, webviewID)
			if string(view.State) != store.PluginStateFailed {
				t.Fatalf("webview backend state = %q, want failed (diagnostics: %v)", view.State, view.Diagnostics)
			}
			if diagnostics := strings.Join(view.Diagnostics, "\n"); !strings.Contains(diagnostics, "not its consumer") {
				t.Fatalf("the webview refusal does not explain the audience: %v", view.Diagnostics)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if _, err := surface.manager.InvokePluginTool(ctx, webviewID, "env", json.RawMessage(`{}`)); err == nil {
				t.Fatal("a webview backend with a refused declaration was reachable")
			}
			if tc.withAudience {
				secret := surface.browserPort.secret
				text := invokeBrowserPortEnvTool(t, surface, audienceID)
				if !strings.Contains(text, browserPortEnvSecret+"="+secret) {
					t.Fatal("the audience sidecar lost its secret")
				}
			}
		})
	}
}

// TestBrowserPortNonLoopbackListenerWithDeclarationFailsStartup covers the
// configured fatal path: a declaring manifest on a non-loopback listener fails
// the server with the URL error. The sidecar itself is refused before spawn
// because the host carries no generated values, and both the persisted state
// and the audit row say so.
func TestBrowserPortNonLoopbackListenerWithDeclarationFailsStartup(t *testing.T) {
	const id = "demo.browserport.nonloopback"
	t.Setenv("KEEL_TEST_CONTEXT_SIDECAR", "1")
	t.Setenv("KEEL_TEST_CONTEXT_MODE", "ok")
	tenantID := uuid.MustParse(callbackTestTenant)
	root := t.TempDir()
	dir := writeBrowserPortSidecarPackage(t, root, id, browserPortEnvURL, browserPortEnvSecret)
	persistence := newCallbackPersistence()
	seedBrowserPortPlugin(t, persistence, tenantID, id, dir, store.PluginStateEnabled)

	fixture, err := buildBrowserPortSurface(t, tenantID, root, persistence, "192.0.2.10:13750")
	if err == nil {
		t.Fatal("a non-loopback listener with a declaring manifest started")
	}
	if fixture.surface != nil {
		t.Fatal("a failed construction returned a surface")
	}
	if !strings.Contains(err.Error(), "not reachable over loopback") {
		t.Fatalf("startup error = %v, want the listener refusal", err)
	}
	record, ok, getErr := persistence.GetPlugin(context.Background(), tenantID, id)
	if getErr != nil || !ok {
		t.Fatalf("plugin record missing after the failed boot: ok=%v err=%v", ok, getErr)
	}
	if record.State != store.PluginStateFailed {
		t.Fatalf("declaring sidecar state = %q, want failed", record.State)
	}
	diagnostics := strings.Join(record.Diagnostics, "\n")
	if !strings.Contains(diagnostics, browserPortEnvURL) || !strings.Contains(diagnostics, "host provides no value") {
		t.Fatalf("failed activation diagnostics do not explain the absent host values:\n%s", diagnostics)
	}
	var failedAudit *store.PluginAuditEntry
	rows := persistence.auditSnapshot()
	for i := range rows {
		if rows[i].PluginID == id && rows[i].Action == store.PluginActionEnable && rows[i].Result == store.PluginResultFailed {
			failedAudit = &rows[i]
			break
		}
	}
	if failedAudit == nil {
		t.Fatalf("the refused activation has no enable/failed audit row: %+v", rows)
	}
	if detail := string(failedAudit.Detail); !strings.Contains(detail, "host provides no value") {
		t.Fatalf("audit detail does not record the absent host values: %s", detail)
	}
}

// TestBrowserPortEnvConsumerRejectsLateDeclarerWhenUnarmed covers the frozen
// empty audience: a boot with no declaring sidecar decides "" and a sidecar
// installed later cannot acquire the process secret. The host carries both
// values, so the refusal is the consumer gate, not a missing value.
func TestBrowserPortEnvConsumerRejectsLateDeclarerWhenUnarmed(t *testing.T) {
	const id = "demo.browserport.late.unarmed"
	t.Setenv("KEEL_TEST_CONTEXT_SIDECAR", "1")
	t.Setenv("KEEL_TEST_CONTEXT_MODE", "ok")
	tenantID := uuid.MustParse(callbackTestTenant)
	root := t.TempDir()
	persistence := newCallbackPersistence()
	fixture := newBrowserPortSurfaceFixture(t, tenantID, root, persistence)
	surface := fixture.surface
	if surface.browserPort != nil {
		t.Fatal("the route was armed without a declaring sidecar")
	}
	writeBrowserPortSidecarPackage(t, root, id, browserPortEnvURL, browserPortEnvSecret)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := surface.manager.Refresh(ctx); err != nil {
		t.Fatalf("refresh after the late install: %v", err)
	}
	if _, err := surface.manager.Enable(ctx, id, harnessext.AuditContext{Actor: "test"}); err == nil {
		t.Fatal("a late declaring sidecar activated on an unarmed route")
	}
	view := browserPortPluginView(t, surface, id)
	if string(view.State) != store.PluginStateFailed {
		t.Fatalf("late sidecar state = %q, want failed", view.State)
	}
	if !strings.Contains(strings.Join(view.Diagnostics, "\n"), "not its consumer") {
		t.Fatalf("the failure does not explain the frozen audience: %v", view.Diagnostics)
	}
	if _, err := surface.manager.InvokePluginTool(ctx, id, "env", json.RawMessage(`{}`)); err == nil {
		t.Fatal("the refused late sidecar was reachable")
	}
}
