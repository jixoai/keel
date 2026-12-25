package main

// Production-ish trusted-context callback test (change plugin-trusted-context).
//
// The fixture uses the real loopback listener (startPluginContextCallback), the
// real sidecar loader/transport/process supervision and a real sidecar process
// (this test binary re-executed). The sidecar verifies the envelope token
// through the callback and returns the principal it received; the test asserts
// the principal, the callback audit rows, and the replay/expiry/foreign-plugin
// refusals.
//
// TestPluginContextCallbackAuditPersistsToRealStore (KEEL_TEST_DSN) proves the
// same sink writes the real plugin_audit table; the non-DSN tests prove the
// callback behavior and audit decision without requiring PostgreSQL.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/gateway"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/plugincontext"
	"github.com/jixoai/keel/internal/pluginpkg"
	"github.com/jixoai/keel/internal/store"
)

const (
	callbackTestTenant  = "11111111-1111-4111-8111-111111111111"
	callbackTestAccount = "22222222-2222-4222-8222-222222222222"
	callbackTestSession = "33333333-3333-4333-8333-333333333333"
	callbackTestBot     = "bot-callback"
)

// --- the sidecar helper process -------------------------------------------

// TestPluginContextCallbackSidecarHelper is the re-executed sidecar. It is not a
// normal test.
func TestPluginContextCallbackSidecarHelper(t *testing.T) {
	if os.Getenv("KEEL_TEST_CONTEXT_SIDECAR") == "" {
		t.Skip("not a callback sidecar helper invocation")
	}
	serveCallbackSidecar()
	os.Exit(0)
}

func serveCallbackSidecar() {
	reader := gateway.NewFrameReader(os.Stdin, gateway.DefaultMaxFrameBytes)
	writer := gateway.NewFrameWriter(os.Stdout, gateway.DefaultMaxFrameBytes)
	write := func(message gateway.Message) bool {
		raw, err := json.Marshal(message)
		if err != nil {
			return false
		}
		return writer.WriteFrame(raw) == nil
	}
	for {
		data, err := reader.ReadFrame()
		if err != nil {
			return
		}
		message, parseErr := gateway.ParseMessage(data)
		if parseErr != nil {
			continue
		}
		switch typed := message.(type) {
		case *gateway.Notification:
			if typed.Method == gateway.MethodClose {
				return
			}
		case *gateway.Request:
			result, failure := callbackSidecarHandle(typed)
			if failure != nil {
				if !write(&gateway.ErrorResponse{JSONRPC: gateway.JSONRPCVersion, ID: typed.ID, Error: *failure}) {
					return
				}
				continue
			}
			raw, err := json.Marshal(result)
			if err != nil {
				continue
			}
			if !write(&gateway.SuccessResponse{JSONRPC: gateway.JSONRPCVersion, ID: typed.ID, Result: raw}) {
				return
			}
		}
	}
}

func callbackSidecarHandle(request *gateway.Request) (any, *gateway.ErrorObject) {
	switch request.Method {
	case gateway.MethodInitialize:
		return map[string]any{
			"protocolVersion": gateway.ProtocolVersion,
			"capabilities": map[string]any{
				"tools":           map[string]any{"listChanged": false},
				"trusted_context": map[string]any{"envelope": plugincontext.EnvelopeKey, "verify": true},
			},
			"serverInfo": map[string]any{"name": "callback-sidecar", "version": "1.0.0"},
			"provider":   map[string]any{"type": "tool_provider"},
		}, nil
	case gateway.MethodToolsList:
		return map[string]any{"tools": []any{
			map[string]any{
				"name":        "whoami",
				"description": "verifies the invocation token through the host callback",
				"inputSchema": map[string]any{"type": "object", "additionalProperties": true},
			},
			map[string]any{
				"name":        "env",
				"description": "returns the sidecar environment",
				"inputSchema": map[string]any{"type": "object", "additionalProperties": true},
			},
		}}, nil
	case gateway.MethodToolsCall:
		return callbackSidecarCall(request.Params)
	default:
		return nil, &gateway.ErrorObject{Code: gateway.CodeMethodNotFound, Message: "no such method: " + request.Method}
	}
}

func callbackSidecarCall(params json.RawMessage) (any, *gateway.ErrorObject) {
	var call struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
		Meta      json.RawMessage `json:"_meta"`
	}
	if err := json.Unmarshal(params, &call); err != nil {
		return nil, &gateway.ErrorObject{Code: gateway.CodeInvalidParams, Message: err.Error()}
	}
	if call.Name != "whoami" && call.Name != "env" {
		return nil, &gateway.ErrorObject{Code: gateway.CodeMethodNotFound, Message: "no such tool: " + call.Name}
	}
	if call.Name == "env" {
		return map[string]any{
			"content": []any{map[string]any{"type": "text", "text": strings.Join(os.Environ(), "\n")}},
		}, nil
	}
	envelope, err := plugincontext.DecodeMeta(call.Meta)
	if err != nil {
		return nil, callbackDenial("", "", "missing_envelope")
	}
	token, err := plugincontext.Token(envelope)
	if err != nil {
		return nil, callbackDenial(envelope.PluginID, envelope.ToolCallID, "encode_token")
	}
	mode := os.Getenv("KEEL_TEST_CONTEXT_MODE")
	if mode == "" {
		mode = "ok"
	}
	pluginID := envelope.PluginID
	tool := envelope.Tool
	callID := envelope.ToolCallID
	switch mode {
	case "replay":
		status, _ := callbackVerify(token, pluginID, tool, callID)
		if status != http.StatusOK {
			return nil, callbackDenial(pluginID, callID, fmt.Sprintf("first_verify_status_%d", status))
		}
		status, _ = callbackVerify(token, pluginID, tool, callID)
		if status != http.StatusConflict {
			return nil, callbackDenial(pluginID, callID, fmt.Sprintf("replay_status_%d", status))
		}
		return nil, callbackDenial(pluginID, callID, "replay_refused")
	case "expired":
		if sleep := os.Getenv("KEEL_TEST_CONTEXT_SLEEP_MS"); sleep != "" {
			if milliseconds, err := time.ParseDuration(sleep + "ms"); err == nil {
				time.Sleep(milliseconds)
			}
		}
		status, _ := callbackVerify(token, pluginID, tool, callID)
		if status != http.StatusUnauthorized {
			return nil, callbackDenial(pluginID, callID, fmt.Sprintf("expired_status_%d", status))
		}
		return nil, callbackDenial(pluginID, callID, "expired_refused")
	case "foreign":
		status, _ := callbackVerify(token, "other.plugin", tool, callID)
		if status != http.StatusForbidden {
			return nil, callbackDenial(pluginID, callID, fmt.Sprintf("foreign_status_%d", status))
		}
		return nil, callbackDenial(pluginID, callID, "foreign_refused")
	default:
		status, body := callbackVerify(token, pluginID, tool, callID)
		if status != http.StatusOK {
			return nil, callbackDenial(pluginID, callID, fmt.Sprintf("verify_status_%d", status))
		}
		principal, _ := body["principal"].(map[string]any)
		return map[string]any{
			"content": []any{map[string]any{"type": "text", "text": "callback verified"}},
			"structuredContent": map[string]any{
				"principal":  principal,
				"pluginId":   body["pluginId"],
				"tool":       body["tool"],
				"toolCallId": body["toolCallId"],
			},
		}, nil
	}
}

func callbackDenial(pluginID, callID, code string) *gateway.ErrorObject {
	return &gateway.ErrorObject{
		Code:    gateway.CodeUnavailable,
		Message: "callback verification refused",
		Data: mustCallbackJSON(map[string]any{
			"code": code, "pluginId": pluginID, "tool": "whoami", "toolCallId": callID,
		}),
	}
}

func callbackVerify(token, pluginID, tool, callID string) (int, map[string]any) {
	base := strings.TrimSpace(os.Getenv(plugincontext.EnvCallbackURL))
	secret := strings.TrimSpace(os.Getenv(plugincontext.EnvServiceSecret))
	if base == "" || secret == "" {
		return 0, nil
	}
	payload, _ := json.Marshal(map[string]any{
		"token": token, "pluginId": pluginID, "tool": tool, "toolCallId": callID,
	})
	request, err := http.NewRequest(http.MethodPost, base, bytes.NewReader(payload))
	if err != nil {
		return 0, nil
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+secret)
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil}}
	response, err := client.Do(request)
	if err != nil {
		return 0, nil
	}
	defer response.Body.Close()
	body := make(map[string]any)
	_ = json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&body)
	return response.StatusCode, body
}

func mustCallbackJSON(value any) json.RawMessage {
	raw, err := json.Marshal(value)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return raw
}

// --- fixtures --------------------------------------------------------------

type callbackAuditLog struct {
	mu   sync.Mutex
	rows []store.PluginAuditEntry
}

func (l *callbackAuditLog) AppendPluginAudit(_ context.Context, entry store.PluginAuditEntry) (store.PluginAuditEntry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry.AuditID = int64(len(l.rows) + 1)
	l.rows = append(l.rows, entry)
	return entry, nil
}

func (l *callbackAuditLog) snapshot() []store.PluginAuditEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]store.PluginAuditEntry(nil), l.rows...)
}

func callbackTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// callbackFixture is one real callback listener + sidecar loader.
type callbackFixture struct {
	loader *harnessext.SidecarLoader
	plugin *harnessext.Plugin
	audit  *callbackAuditLog
	close  func()
}

func newCallbackFixture(t *testing.T, mode string, ttl time.Duration) *callbackFixture {
	t.Helper()
	t.Setenv("KEEL_TEST_CONTEXT_SIDECAR", "1")
	t.Setenv("KEEL_TEST_CONTEXT_MODE", mode)
	tenantID := uuid.MustParse(callbackTestTenant)
	secret := []byte("0123456789abcdef0123456789abcdef")
	registry := plugincontext.NewKeyRegistry([]string{"session.read"})
	signer, err := plugincontext.NewSigner(plugincontext.SignerOptions{
		Secret:   secret,
		Registry: registry,
		TTL:      ttl,
	})
	if err != nil {
		t.Fatalf("NewSigner: %v", err)
	}
	audit := &callbackAuditLog{}
	callback, err := startPluginContextCallback(signer, secret, registry, tenantID, audit, callbackTestLogger())
	if err != nil {
		t.Fatalf("startPluginContextCallback: %v", err)
	}
	directory := t.TempDir()
	manifest := fmt.Sprintf(`id: demo.trusted
version: 1.0.0
kind: sidecar
description: "callback trusted sidecar"
engines:
  keel: ">=0.1.0 <1.0.0"
provides:
  tools: [whoami]
permissions:
  tools: [whoami]
trusted_context:
  tools: [whoami]
  permissions: [session.read]
entry:
  command: [%s, -test.run=^TestPluginContextCallbackSidecarHelper$]
  env:
    - KEEL_TEST_CONTEXT_SIDECAR
    - KEEL_TEST_CONTEXT_MODE
    - KEEL_TEST_CONTEXT_SLEEP_MS
    - %s
    - %s
`, callbackTestBinary(t), plugincontext.EnvCallbackURL, plugincontext.EnvServiceSecret)
	if err := os.WriteFile(filepath.Join(directory, "plugin.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	pkg := pluginpkg.LoadDir(directory, pluginpkg.Environment{KeelVersion: "0.1.0"})
	if !pkg.Usable() {
		t.Fatalf("fixture package is invalid: %+v", pkg.Problem)
	}
	loader := harnessext.NewSidecarLoader(harnessext.SidecarOptions{
		KeelVersion:    "0.1.0-test",
		Logger:         callbackTestLogger(),
		ConnectTimeout: 10 * time.Second,
		RequestTimeout: 10 * time.Second,
		TrustedContext: &harnessext.TrustedContextOptions{
			Signer: signer,
			Caller: func(_ context.Context, tenant, session uuid.UUID) (harnessext.TrustedCaller, error) {
				if tenant.String() != callbackTestTenant || session.String() != callbackTestSession {
					return harnessext.TrustedCaller{}, errors.New("unknown session")
				}
				return harnessext.TrustedCaller{
					Principal: plugincontext.Principal{
						TenantID:  tenant.String(),
						BotID:     callbackTestBot,
						AccountID: callbackTestAccount,
						SessionID: session.String(),
					},
					Grants: map[string]string{"session.read": "team"},
				}, nil
			},
		},
		HostEnv: map[string]string{
			plugincontext.EnvCallbackURL:   callback.URL(),
			plugincontext.EnvServiceSecret: callback.Secret(),
		},
	})
	plugin, err := loader.Load(context.Background(), pkg, pkg.Manifest)
	if err != nil {
		loader.Close()
		callback.Close(context.Background())
		t.Fatalf("Load: %v", err)
	}
	fixture := &callbackFixture{loader: loader, plugin: plugin, audit: audit}
	fixture.close = func() {
		for i := len(plugin.Effects) - 1; i >= 0; i-- {
			_ = plugin.Effects[i].Stop(context.Background())
		}
		loader.Close()
		callback.Close(context.Background())
	}
	t.Cleanup(fixture.close)
	return fixture
}

func callbackTestBinary(t *testing.T) string {
	t.Helper()
	path, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(path, " \t") {
		t.Skipf("the test binary path contains whitespace: %q", path)
	}
	return path
}

func callbackTool(t *testing.T, fixture *callbackFixture) *harnessext.ToolSpec {
	t.Helper()
	for i := range fixture.plugin.Tools {
		if fixture.plugin.Tools[i].Name == "demo_trusted_whoami" {
			return &fixture.plugin.Tools[i]
		}
	}
	t.Fatalf("tools = %v", fixture.plugin.Tools)
	return nil
}

func callbackCallContext() context.Context {
	return agentcore.WithToolRunScope(context.Background(), agentcore.ToolRunScope{
		TenantID: callbackTestTenant, SessionID: callbackTestSession,
	})
}

func TestPluginContextCallbackCloseStopsListener(t *testing.T) {
	tenantID := uuid.MustParse(callbackTestTenant)
	secret := []byte("0123456789abcdef0123456789abcdef")
	registry := plugincontext.NewKeyRegistry([]string{"session.read"})
	signer, err := plugincontext.NewSigner(plugincontext.SignerOptions{Secret: secret, Registry: registry})
	if err != nil {
		t.Fatal(err)
	}
	callback, err := startPluginContextCallback(signer, secret, registry, tenantID, &callbackAuditLog{}, callbackTestLogger())
	if err != nil {
		t.Fatalf("startPluginContextCallback: %v", err)
	}
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}}
	if response, err := client.Get(callback.URL()); err == nil {
		_ = response.Body.Close()
		if response.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("GET status = %d, want 405", response.StatusCode)
		}
	}
	callback.Close(context.Background())
	if _, err := client.Get(callback.URL()); err == nil {
		t.Fatal("the callback listener still answers after Close")
	}
}

func TestPluginContextCallbackSidecarReceivesPrincipal(t *testing.T) {
	fixture := newCallbackFixture(t, "ok", 30*time.Second)
	tool := callbackTool(t, fixture)
	result, err := tool.Execute(callbackCallContext(), "call-callback-ok", json.RawMessage(`{"who":"world"}`), nil)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	structured, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("structuredContent = %#v", result.StructuredContent)
	}
	principal, ok := structured["principal"].(map[string]any)
	if !ok {
		t.Fatalf("the sidecar returned no principal: %#v", structured)
	}
	if principal["tenantId"] != callbackTestTenant || principal["botId"] != callbackTestBot ||
		principal["accountId"] != callbackTestAccount || principal["sessionId"] != callbackTestSession ||
		principal["toolCallId"] != "call-callback-ok" {
		t.Fatalf("principal = %#v", principal)
	}
	rows := fixture.audit.snapshot()
	if len(rows) != 1 {
		t.Fatalf("callback audit rows = %d, want 1", len(rows))
	}
	row := rows[0]
	if row.Action != PluginContextAuditAction || row.Result != store.PluginResultOK ||
		row.PluginID != "demo.trusted" || row.TenantID.String() != callbackTestTenant {
		t.Fatalf("callback audit row = %+v", row)
	}
	detail := string(row.Detail)
	for _, want := range []string{callbackTestAccount, callbackTestSession, "call-callback-ok", "whoami", "tokenId"} {
		if !strings.Contains(detail, want) {
			t.Fatalf("audit detail = %s, want %q", detail, want)
		}
	}
}

func TestPluginContextCallbackRefusesReplayExpiryAndForeignPlugin(t *testing.T) {
	cases := []struct {
		name   string
		mode   string
		ttl    time.Duration
		sleep  string
		reason plugincontext.ErrorCode
	}{
		{name: "replay", mode: "replay", ttl: 30 * time.Second, reason: plugincontext.CodeReplay},
		{name: "expired", mode: "expired", ttl: 25 * time.Millisecond, sleep: "120", reason: plugincontext.CodeExpired},
		{name: "foreign", mode: "foreign", ttl: 30 * time.Second, reason: plugincontext.CodeAudienceMismatch},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv("KEEL_TEST_CONTEXT_SLEEP_MS", testCase.sleep)
			fixture := newCallbackFixture(t, testCase.mode, testCase.ttl)
			tool := callbackTool(t, fixture)
			_, err := tool.Execute(callbackCallContext(), "call-callback-refusal", json.RawMessage(`{}`), nil)
			var denial *plugincontext.DenialError
			if !errors.As(err, &denial) {
				t.Fatalf("error = %v, want a typed denial", err)
			}
			if denial.ToolCallID != "call-callback-refusal" {
				t.Fatalf("denial = %+v", denial)
			}
			rows := fixture.audit.snapshot()
			if len(rows) == 0 {
				t.Fatal("no callback audit rows")
			}
			last := rows[len(rows)-1]
			if last.Result != store.PluginResultRefused {
				t.Fatalf("last callback row = %+v, want refused", last)
			}
			if !strings.Contains(string(last.Detail), string(testCase.reason)) {
				t.Fatalf("audit detail = %s, want reason %q", last.Detail, testCase.reason)
			}
		})
	}
}

// TestPluginContextCallbackAuditPersistsToRealStore proves the callback sink
// writes the real plugin_audit table (the same one GET /v1/plugins/audit reads).
// Requires KEEL_TEST_DSN, like every store-backed test in this package.
func TestPluginContextCallbackAuditPersistsToRealStore(t *testing.T) {
	dsn := os.Getenv("KEEL_TEST_DSN")
	if dsn == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	st, err := store.Open(ctx, store.Config{DSN: dsn, MaxConns: 4, MinConns: 1})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	tenantID := uuid.New()
	secret := []byte("0123456789abcdef0123456789abcdef")
	registry := plugincontext.NewKeyRegistry([]string{"session.read"})
	signer, err := plugincontext.NewSigner(plugincontext.SignerOptions{Secret: secret, Registry: registry})
	if err != nil {
		t.Fatal(err)
	}
	callback, err := startPluginContextCallback(signer, secret, registry, tenantID, st, callbackTestLogger())
	if err != nil {
		t.Fatalf("startPluginContextCallback: %v", err)
	}
	defer callback.Close(context.Background())

	envelope, err := signer.Sign(ctx, plugincontext.Principal{
		TenantID:    callbackTestTenant,
		AccountID:   callbackTestAccount,
		SessionID:   callbackTestSession,
		ToolCallID:  "call-real-store",
		Permissions: []string{"session.read"},
		Scopes:      map[string]string{"session.read": "team"},
	}, plugincontext.Audience{PluginID: "demo.trusted", Tool: "whoami", ToolCallID: "call-real-store"})
	if err != nil {
		t.Fatal(err)
	}
	token, err := plugincontext.Token(envelope)
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(plugincontext.VerifyRequest{
		Token: token, PluginID: "demo.trusted", Tool: "whoami", ToolCallID: "call-real-store",
	})
	request, _ := http.NewRequestWithContext(ctx, http.MethodPost, callback.URL(), bytes.NewReader(payload))
	request.Header.Set("Authorization", "Bearer "+callback.Secret())
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("callback: %v", err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("callback status = %d", response.StatusCode)
	}
	rows, err := st.ListPluginAudit(ctx, tenantID, "demo.trusted", 0, 10)
	if err != nil {
		t.Fatalf("ListPluginAudit: %v", err)
	}
	if len(rows) != 1 || rows[0].Action != PluginContextAuditAction || rows[0].Result != store.PluginResultOK {
		t.Fatalf("plugin_audit rows = %+v", rows)
	}
	if strings.Contains(string(rows[0].Detail), token) {
		t.Fatal("the plugin_audit row stores the callback token")
	}

	// Pre-auth and malformed-body refusals must also reach the real table under
	// the reserved subject; the store rejects an empty plugin id, so this is the
	// regression the review found.
	wrongSecret, _ := http.NewRequestWithContext(ctx, http.MethodPost, callback.URL(), strings.NewReader(`{}`))
	wrongSecret.Header.Set("Authorization", "Bearer wrong-secret")
	wrongResponse, err := http.DefaultClient.Do(wrongSecret)
	if err != nil {
		t.Fatalf("wrong-secret callback: %v", err)
	}
	_ = wrongResponse.Body.Close()
	if wrongResponse.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong-secret status = %d, want 401", wrongResponse.StatusCode)
	}
	malformed, _ := http.NewRequestWithContext(ctx, http.MethodPost, callback.URL(), strings.NewReader(`{"broken":`))
	malformed.Header.Set("Authorization", "Bearer "+callback.Secret())
	malformedResponse, err := http.DefaultClient.Do(malformed)
	if err != nil {
		t.Fatalf("malformed callback: %v", err)
	}
	_ = malformedResponse.Body.Close()
	if malformedResponse.StatusCode != http.StatusBadRequest {
		t.Fatalf("malformed status = %d, want 400", malformedResponse.StatusCode)
	}
	refusedRows, err := st.ListPluginAudit(ctx, tenantID, PluginContextAuditPluginID, 0, 10)
	if err != nil {
		t.Fatalf("ListPluginAudit refused: %v", err)
	}
	if len(refusedRows) != 2 {
		t.Fatalf("reserved-plugin rows = %d, want 2: %+v", len(refusedRows), refusedRows)
	}
	for _, row := range refusedRows {
		if row.Action != PluginContextAuditAction || row.Result != store.PluginResultRefused {
			t.Fatalf("refused row = %+v", row)
		}
	}
}

// callbackAccessBridge is the production principal/grants seam with a fixed
// identity, so the production wiring test does not need PostgreSQL.
type callbackAccessBridge struct{}

func (callbackAccessBridge) SessionPrincipal(_ context.Context, tenantID, sessionID uuid.UUID) (access.Principal, error) {
	return access.Principal{
		TenantID:  tenantID,
		AccountID: uuid.MustParse(callbackTestAccount),
		BotID:     callbackTestBot,
	}, nil
}

func (callbackAccessBridge) Effective(context.Context, access.Principal) (access.Grants, error) {
	return access.Grants{"session.read": access.ScopeTeam}, nil
}

// callbackPersistence is the in-memory PluginPersistence used by the wiring
// test; the real-store cases use *store.Store.
type callbackPersistence struct {
	mu    sync.Mutex
	rows  map[string]store.PluginRecord
	audit []store.PluginAuditEntry
}

func newCallbackPersistence() *callbackPersistence {
	return &callbackPersistence{rows: make(map[string]store.PluginRecord)}
}

func (p *callbackPersistence) UpsertPlugin(_ context.Context, record store.PluginRecord) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.rows[record.TenantID.String()+"/"+record.ID] = record
	return nil
}

func (p *callbackPersistence) GetPlugin(_ context.Context, tenantID uuid.UUID, id string) (store.PluginRecord, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	record, ok := p.rows[tenantID.String()+"/"+id]
	return record, ok, nil
}

func (p *callbackPersistence) ListPlugins(_ context.Context, tenantID uuid.UUID) ([]store.PluginRecord, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]store.PluginRecord, 0)
	for key, record := range p.rows {
		if strings.HasPrefix(key, tenantID.String()+"/") {
			out = append(out, record)
		}
	}
	return out, nil
}

func (p *callbackPersistence) DeletePlugin(_ context.Context, tenantID uuid.UUID, id string) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	key := tenantID.String() + "/" + id
	_, ok := p.rows[key]
	delete(p.rows, key)
	return ok, nil
}

func (p *callbackPersistence) AppendPluginAudit(_ context.Context, entry store.PluginAuditEntry) (store.PluginAuditEntry, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	entry.AuditID = int64(len(p.audit) + 1)
	p.audit = append(p.audit, entry)
	return entry, nil
}

func (p *callbackPersistence) ListPluginAudit(_ context.Context, tenantID uuid.UUID, pluginID string, after int64, limit int) ([]store.PluginAuditEntry, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]store.PluginAuditEntry, 0)
	for _, entry := range p.audit {
		if entry.AuditID <= after || entry.TenantID != tenantID {
			continue
		}
		if pluginID != "" && entry.PluginID != pluginID {
			continue
		}
		out = append(out, entry)
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

func (p *callbackPersistence) auditSnapshot() []store.PluginAuditEntry {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]store.PluginAuditEntry(nil), p.audit...)
}

// TestNewPluginSurfaceArmsMountsInjectsAndClosesCallback drives the production
// constructor: the callback listener is armed before plugin Boot, its URL and
// secret are injected into a trusted sidecar's declared environment, its audit
// sink reaches the manager's persistence, and Close stops it. The sidecar is the
// real re-executed helper; no real model or PostgreSQL is involved.
func TestNewPluginSurfaceArmsMountsInjectsAndClosesCallback(t *testing.T) {
	t.Setenv("KEEL_TEST_CONTEXT_SIDECAR", "1")
	t.Setenv("KEEL_TEST_CONTEXT_MODE", "ok")
	tenantID := uuid.MustParse(callbackTestTenant)
	root := t.TempDir()
	packageDir := filepath.Join(root, "demo.trusted")
	if err := os.MkdirAll(packageDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := fmt.Sprintf(`id: demo.trusted
version: 1.0.0
kind: sidecar
description: "production callback wiring sidecar"
engines:
  keel: ">=0.1.0 <1.0.0"
provides:
  tools: [whoami, env]
permissions:
  tools: [whoami, env]
trusted_context:
  tools: [whoami]
  permissions: [session.read]
entry:
  command: [%s, -test.run=^TestPluginContextCallbackSidecarHelper$]
  env:
    - KEEL_TEST_CONTEXT_SIDECAR
    - KEEL_TEST_CONTEXT_MODE
    - %s
    - %s
`, callbackTestBinary(t), plugincontext.EnvCallbackURL, plugincontext.EnvServiceSecret)
	if err := os.WriteFile(filepath.Join(packageDir, "plugin.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	persistence := newCallbackPersistence()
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
	surface, err := newPluginSurface(context.Background(), rt, persistence, serveOptions{
		TenantID:    tenantID,
		PluginsRoot: root,
		SecretKey:   []byte("0123456789abcdef0123456789abcdef"),
	}, callbackAccessBridge{}, hooks, triggers, decisions, nil, nil, subagents, partials, nil, nil, discardLogger())
	if err != nil {
		t.Fatalf("newPluginSurface: %v", err)
	}
	if surface.callback == nil {
		t.Fatal("newPluginSurface did not arm the callback listener")
	}
	if !strings.HasPrefix(surface.callback.URL(), "http://127.0.0.1:") {
		t.Fatalf("callback URL = %q, want a loopback listener", surface.callback.URL())
	}
	// Cleanup mirrors the product order: plugins stop before the callback.
	t.Cleanup(func() { surface.callback.Close(context.Background()) })
	t.Cleanup(func() { surface.runtime.Close(context.Background()) })

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := surface.manager.Enable(ctx, "demo.trusted", harnessext.AuditContext{Actor: "test"}); err != nil {
		t.Fatalf("enable sidecar: %v", err)
	}
	raw, err := surface.manager.InvokePluginTool(ctx, "demo.trusted", "env", json.RawMessage(`{}`))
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
		t.Fatalf("decode env result: %v", err)
	}
	var text strings.Builder
	for _, block := range document.Content {
		text.WriteString(block.Text)
	}
	if !strings.Contains(text.String(), plugincontext.EnvCallbackURL+"="+surface.callback.URL()) {
		t.Fatalf("the sidecar did not receive the callback URL:\n%s", text.String())
	}
	if !strings.Contains(text.String(), plugincontext.EnvServiceSecret+"="+surface.callback.Secret()) {
		t.Fatalf("the sidecar did not receive the callback secret:\n%s", text.String())
	}

	// The mounted listener writes its refusal through the manager's real
	// persistence (the reserved subject for a pre-auth refusal).
	response, err := http.Post(surface.callback.URL(), "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("callback post: %v", err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated callback status = %d, want 401", response.StatusCode)
	}
	var refused *store.PluginAuditEntry
	for index := range persistence.auditSnapshot() {
		row := persistence.auditSnapshot()[index]
		if row.Action == PluginContextAuditAction && row.Result == store.PluginResultRefused {
			refused = &row
		}
	}
	if refused == nil {
		t.Fatal("the pre-auth callback refusal was not persisted")
	}
	if refused.PluginID != PluginContextAuditPluginID {
		t.Fatalf("refusal plugin id = %q, want the reserved %q", refused.PluginID, PluginContextAuditPluginID)
	}

	// Close stops the mounted listener.
	surface.callback.Close(context.Background())
	client := &http.Client{Timeout: time.Second, Transport: &http.Transport{Proxy: nil}}
	if _, err := client.Get(surface.callback.URL()); err == nil {
		t.Fatal("the callback listener still answers after Close")
	}
}
