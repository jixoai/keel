//go:build sqlite

package main

// Serve-level acceptance for the tenant tables added to SQLite by this slice:
// the stored models override, encrypted tenant secrets, and the plugin
// inventory/audit lifecycle. Each test drives the real lite `keel serve` graph
// over one SQLite project and restarts the process on the same files.

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/demo"
	"github.com/jixoai/keel/internal/mcp"
	"github.com/jixoai/keel/internal/mcp/oauth"
	"github.com/jixoai/keel/internal/store"
)

func liteClient(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Timeout: 5 * time.Second, Jar: jar}
}

// TestLiteServeModelSettingsSQLiteE2E writes the stored override through
// PUT /v1/settings/models, reads it back, restarts the process and proves the
// boot override is the stored document, then resets it.
func TestLiteServeModelSettingsSQLiteE2E(t *testing.T) {
	dir := t.TempDir()
	project := newLiteProject(t, dir)
	t.Setenv(demo.Env, "1")
	modelsDoc := `{"schemaVersion":1,"selection":{"providerId":"` + demo.ProviderID + `","modelId":"` + demo.ModelLLM + `"}}`
	modelsPath := filepath.Join(dir, "models.json")
	if err := os.WriteFile(modelsPath, []byte(modelsDoc), 0o644); err != nil {
		t.Fatal(err)
	}
	project.opts.ModelsConfig = modelsPath
	client := liteClient(t)

	first := startLiteServe(t, project.opts)
	base := "http://" + first.addr
	waitLiteReady(t, first)
	csrf := liteCSRF(t, client, base)

	if features := liteCapabilities(t, client, base); !features["settings.models"] {
		t.Fatalf("settings.models = false on SQLite: %v", features)
	}
	status, body := liteDo(t, client, http.MethodGet, base+"/v1/settings/models", nil, "")
	if status != http.StatusOK {
		t.Fatalf("get settings = %d %s", status, body)
	}
	var before struct {
		Revision int64           `json:"revision"`
		Source   string          `json:"source"`
		Document json.RawMessage `json:"document"`
	}
	if err := json.Unmarshal(body, &before); err != nil {
		t.Fatalf("get body: %v: %s", err, body)
	}
	if before.Revision != 0 || before.Source != "deployment" {
		t.Fatalf("initial settings = revision %d source %q, want 0/deployment", before.Revision, before.Source)
	}

	// Write the deployment document as the tenant override.
	status, body = liteDo(t, client, http.MethodPut, base+"/v1/settings/models", strings.NewReader(modelsDoc), csrf)
	if status != http.StatusOK {
		t.Fatalf("put settings = %d %s", status, body)
	}
	var written struct {
		Revision int64  `json:"revision"`
		Source   string `json:"source"`
	}
	if err := json.Unmarshal(body, &written); err != nil || written.Revision != 1 || written.Source != "stored" {
		t.Fatalf("put body = %s (err %v), want revision 1 source stored", body, err)
	}
	status, body = liteDo(t, client, http.MethodGet, base+"/v1/settings/models", nil, "")
	if err := json.Unmarshal(body, &before); err != nil || status != http.StatusOK {
		t.Fatalf("get stored = %d %s", status, body)
	}
	if before.Revision != 1 || before.Source != "stored" {
		t.Fatalf("stored settings = revision %d source %q, want 1/stored", before.Revision, before.Source)
	}

	// A restart reads the override from the SQLite tenant file at boot.
	first.stop(t)
	second := startLiteServe(t, project.opts)
	defer second.stop(t)
	base = "http://" + second.addr
	waitLiteReady(t, second)
	csrf = liteCSRF(t, client, base)
	status, body = liteDo(t, client, http.MethodGet, base+"/v1/settings/models", nil, "")
	if err := json.Unmarshal(body, &before); err != nil || status != http.StatusOK {
		t.Fatalf("get after restart = %d %s", status, body)
	}
	if before.Revision != 1 || before.Source != "stored" {
		t.Fatalf("settings after restart = revision %d source %q, want 1/stored", before.Revision, before.Source)
	}

	// The reset advances the revision and returns to the deployment document.
	status, body = liteDo(t, client, http.MethodDelete, base+"/v1/settings/models?expectedRevision=1", nil, csrf)
	if status != http.StatusOK {
		t.Fatalf("delete settings = %d %s", status, body)
	}
	var reset struct {
		Revision int64  `json:"revision"`
		Source   string `json:"source"`
	}
	if err := json.Unmarshal(body, &reset); err != nil || reset.Revision != 2 || reset.Source != "deployment" {
		t.Fatalf("reset body = %s (err %v), want revision 2 source deployment", body, err)
	}
	status, body = liteDo(t, client, http.MethodGet, base+"/v1/settings/models", nil, "")
	if err := json.Unmarshal(body, &before); err != nil || status != http.StatusOK {
		t.Fatalf("get after reset = %d %s", status, body)
	}
	if before.Revision != 2 || before.Source != "deployment" {
		t.Fatalf("after reset = revision %d source %q, want 2/deployment", before.Revision, before.Source)
	}
}

// TestLiteServeTenantSecretsSQLiteE2E exercises the settings secret routes with
// the real KEEL_SECRET_KEY cipher, proving the list never returns the value and
// the row survives a restart.
func TestLiteServeTenantSecretsSQLiteE2E(t *testing.T) {
	dir := t.TempDir()
	project := newLiteProject(t, dir)
	// 32 bytes, base64: the auth/secret key formats the store accepts.
	key := "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
	t.Setenv("KEEL_SECRET_KEY", key)
	client := liteClient(t)

	first := startLiteServe(t, project.opts)
	base := "http://" + first.addr
	waitLiteReady(t, first)
	csrf := liteCSRF(t, client, base)

	if features := liteCapabilities(t, client, base); !features["settings.secrets"] {
		t.Fatalf("settings.secrets = false with KEEL_SECRET_KEY set: %v", features)
	}
	status, body := liteDo(t, client, http.MethodGet, base+"/v1/settings/secrets", nil, "")
	if status != http.StatusOK || !strings.Contains(string(body), `"available":true`) {
		t.Fatalf("list secrets = %d %s", status, body)
	}
	const value = "sk-live-abcdefghijklmnop"
	status, body = liteDo(t, client, http.MethodPut, base+"/v1/settings/secrets/OPENAI_API_KEY",
		strings.NewReader(`{"value":"`+value+`"}`), csrf)
	if status != http.StatusOK {
		t.Fatalf("put secret = %d %s", status, body)
	}
	if strings.Contains(string(body), value) {
		t.Fatalf("put response echoed the secret value: %s", body)
	}
	status, body = liteDo(t, client, http.MethodGet, base+"/v1/settings/secrets", nil, "")
	if status != http.StatusOK || !strings.Contains(string(body), "OPENAI_API_KEY") {
		t.Fatalf("list after put = %d %s", status, body)
	}
	if strings.Contains(string(body), value) {
		t.Fatalf("list response leaked the secret value: %s", body)
	}

	first.stop(t)
	second := startLiteServe(t, project.opts)
	defer second.stop(t)
	base = "http://" + second.addr
	waitLiteReady(t, second)
	csrf = liteCSRF(t, client, base)
	status, body = liteDo(t, client, http.MethodGet, base+"/v1/settings/secrets", nil, "")
	if status != http.StatusOK || !strings.Contains(string(body), "OPENAI_API_KEY") {
		t.Fatalf("secrets after restart = %d %s", status, body)
	}
	status, body = liteDo(t, client, http.MethodDelete, base+"/v1/settings/secrets/OPENAI_API_KEY", nil, csrf)
	if status != http.StatusOK || !strings.Contains(string(body), `"deleted":true`) {
		t.Fatalf("delete secret = %d %s", status, body)
	}
	status, body = liteDo(t, client, http.MethodGet, base+"/v1/settings/secrets", nil, "")
	if status != http.StatusOK || strings.Contains(string(body), "OPENAI_API_KEY") {
		t.Fatalf("list after delete = %d %s", status, body)
	}
}

// TestLiteServePluginLifecycleSQLiteE2E disables a bundled plugin through the
// product API, reads the durable audit row, restarts the process and proves the
// disabled state survived. The plugin inventory is control-schema v4; the audit
// rows are the same store on both dialects.
func TestLiteServePluginLifecycleSQLiteE2E(t *testing.T) {
	dir := t.TempDir()
	project := newLiteProject(t, dir)
	client := liteClient(t)

	first := startLiteServe(t, project.opts)
	base := "http://" + first.addr
	waitLiteReady(t, first)
	csrf := liteCSRF(t, client, base)

	features := liteCapabilities(t, client, base)
	if !features["plugins.manage"] || !features["plugins.audit"] {
		t.Fatalf("plugin capabilities = %v, want manage+audit on SQLite", features)
	}
	status, body := liteDo(t, client, http.MethodGet, base+"/v1/plugins", nil, "")
	if status != http.StatusOK {
		t.Fatalf("list plugins = %d %s", status, body)
	}
	var inventory struct {
		Plugins []struct {
			ID    string `json:"id"`
			State string `json:"state"`
		} `json:"plugins"`
	}
	if err := json.Unmarshal(body, &inventory); err != nil {
		t.Fatalf("inventory body: %v: %s", err, body)
	}
	target := ""
	for _, plugin := range inventory.Plugins {
		if plugin.State == "enabled" && plugin.ID != "keel.telemetry" && plugin.ID != "keel.testkit" {
			target = plugin.ID
			break
		}
	}
	if target == "" {
		t.Fatalf("no enabled bundled plugin to disable: %s", body)
	}
	status, body = liteDo(t, client, http.MethodPost, base+"/v1/plugins/"+target+"/disable", strings.NewReader(`{}`), csrf)
	if status != http.StatusOK {
		t.Fatalf("disable %s = %d %s", target, status, body)
	}
	status, body = liteDo(t, client, http.MethodGet, base+"/v1/plugins/audit?plugin="+target, nil, "")
	if status != http.StatusOK || !strings.Contains(string(body), `"action":"disable"`) || !strings.Contains(string(body), `"result":"ok"`) {
		t.Fatalf("audit after disable = %d %s", status, body)
	}

	first.stop(t)
	second := startLiteServe(t, project.opts)
	defer second.stop(t)
	base = "http://" + second.addr
	waitLiteReady(t, second)
	status, body = liteDo(t, client, http.MethodGet, base+"/v1/plugins", nil, "")
	if status != http.StatusOK {
		t.Fatalf("list after restart = %d %s", status, body)
	}
	if err := json.Unmarshal(body, &inventory); err != nil {
		t.Fatalf("inventory after restart: %v: %s", err, body)
	}
	state := ""
	for _, plugin := range inventory.Plugins {
		if plugin.ID == target {
			state = plugin.State
		}
	}
	if state != "disabled" {
		t.Fatalf("plugin %s state after restart = %q, want disabled", target, state)
	}
	// The audit trail is durable too.
	status, body = liteDo(t, client, http.MethodGet, base+"/v1/plugins/audit?plugin="+target, nil, "")
	if status != http.StatusOK || !strings.Contains(string(body), `"action":"disable"`) {
		t.Fatalf("audit after restart = %d %s", status, body)
	}
}

// TestServeMCPOAuthWiringSQLite pins the truthful startup gate: no secret key,
// no callback URL or no admin key leaves the shared routes at their 503; a fully
// configured deployment gets a store that persists on the SQLite tenant file.
func TestServeMCPOAuthWiringSQLite(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "control.db"),
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	tenant := uuid.New()
	if _, err := st.CreateTenantReport(ctx, tenant, "oauth-serve"); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	box, err := store.NewSecretBox([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	entries := []mcp.ServerEntry{{
		Name:   "srv",
		Config: map[string]any{"url": "https://mcp.example/rpc", "oauth": map[string]any{}},
	}}
	reconnect := func(context.Context, string) error { return nil }

	for _, env := range []struct {
		name, value string
	}{
		{"KEEL_MCP_OAUTH_CALLBACK_URL", ""},
		{"KEEL_ADMIN_KEY", ""},
	} {
		t.Setenv(env.name, env.value)
	}
	if cfg := serveMCPOAuth(st, tenant, entries, nil, reconnect, log); cfg != nil {
		t.Fatal("serveMCPOAuth without a secret key must stay nil")
	}
	if cfg := serveMCPOAuth(st, tenant, entries, box, reconnect, log); cfg != nil {
		t.Fatal("serveMCPOAuth without callback/admin configuration must stay nil")
	}
	t.Setenv("KEEL_MCP_OAUTH_CALLBACK_URL", "https://app.example/v1/mcp/callback")
	t.Setenv("KEEL_ADMIN_KEY", "admin-secret")
	cfg := serveMCPOAuth(st, tenant, entries, box, reconnect, log)
	if cfg == nil {
		t.Fatal("serveMCPOAuth stayed nil with key+callback+admin configured")
	}
	if _, err := cfg.Servers(uuid.New(), "srv"); err == nil {
		t.Fatal("a foreign tenant must not resolve an OAuth server")
	}
	if _, err := cfg.Servers(tenant, "missing"); err == nil {
		t.Fatal("an unknown server must not resolve")
	}
	server, err := cfg.Servers(tenant, "srv")
	if err != nil || server.URL != "https://mcp.example/rpc" {
		t.Fatalf("server = %+v err=%v", server, err)
	}
	stateStore := cfg.NewStore(tenant, "srv")
	if stateStore == nil {
		t.Fatal("NewStore returned nil")
	}
	if err := stateStore.Save(ctx, &oauth.OAuthState{ServerURL: server.URL, OAuthState: "state"}); err != nil {
		t.Fatalf("save OAuth state: %v", err)
	}
	loaded, err := stateStore.Load(ctx)
	if err != nil || loaded == nil || loaded.OAuthState != "state" {
		t.Fatalf("loaded = %+v err=%v", loaded, err)
	}
}
