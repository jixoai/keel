//go:build !windows

package harnessext

// Trusted-context tests (change plugin-trusted-context). They drive the real
// sidecar loader, transport and process supervision; the sidecar under test is
// this test binary re-executed (see plugin_sidecar_test.go).

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/gateway"
	"github.com/jixoai/keel/internal/plugincontext"
	"github.com/jixoai/keel/internal/store"
)

const (
	trustedTenant  = "11111111-1111-4111-8111-111111111111"
	trustedAccount = "22222222-2222-4222-8222-222222222222"
	trustedSession = "33333333-3333-4333-8333-333333333333"
	trustedBot     = "bot-caller"
)

type invocationAuditLog struct {
	mu      sync.Mutex
	entries []InvocationAudit
}

func (l *invocationAuditLog) record(entry InvocationAudit) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = append(l.entries, entry)
}

func (l *invocationAuditLog) all() []InvocationAudit {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]InvocationAudit(nil), l.entries...)
}

// trustedManifest renders a sidecar manifest whose trusted_context.tools named
// in trustedTools require the envelope.
func trustedManifest(t *testing.T, id string, tools, trustedTools, permissionKeys []string) string {
	t.Helper()
	body := sidecarManifest(t, id, "1.0.0", tools, tools)
	var block strings.Builder
	block.WriteString("trusted_context:\n  tools:\n")
	for _, tool := range trustedTools {
		block.WriteString("    - " + tool + "\n")
	}
	block.WriteString("  permissions:\n")
	for _, key := range permissionKeys {
		block.WriteString("    - " + key + "\n")
	}
	return strings.Replace(body, "entry:\n", block.String()+"entry:\n", 1)
}

// trustedLoader builds a loader with a signer and a caller resolver, capturing
// the invocation audit rows.
func trustedLoader(t *testing.T, audit *invocationAuditLog) (*SidecarLoader, *plugincontext.Signer) {
	t.Helper()
	signer, err := plugincontext.NewSigner(plugincontext.SignerOptions{
		Secret:   []byte("0123456789abcdef0123456789abcdef"),
		Registry: plugincontext.NewKeyRegistry([]string{"session.read"}),
		TTL:      30 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewSigner: %v", err)
	}
	return newTestSidecarLoader(t, SidecarOptions{
		TrustedContext: &TrustedContextOptions{
			Signer: signer,
			Caller: func(_ context.Context, tenantID, sessionID uuid.UUID) (TrustedCaller, error) {
				if tenantID.String() != trustedTenant || sessionID.String() != trustedSession {
					return TrustedCaller{}, errors.New("unknown session")
				}
				return TrustedCaller{
					Principal: plugincontext.Principal{
						TenantID:  tenantID.String(),
						BotID:     trustedBot,
						AccountID: trustedAccount,
						SessionID: sessionID.String(),
					},
					Grants: map[string]string{"session.read": "team"},
				}, nil
			},
		},
		OnInvocation: audit.record,
		Logger:       testLogger(),
	}), signer
}

func trustedCallContext() context.Context {
	return agentcore.WithToolRunScope(context.Background(), agentcore.ToolRunScope{
		TenantID:  trustedTenant,
		SessionID: trustedSession,
	})
}

func findTool(t *testing.T, plugin *Plugin, name string) ToolSpec {
	t.Helper()
	for _, tool := range plugin.Tools {
		if tool.Name == name {
			return tool
		}
	}
	t.Fatalf("plugin %s has no tool %s (tools: %v)", plugin.ID, name, pluginToolNames(plugin))
	return ToolSpec{}
}

func structuredMap(t *testing.T, result agentcore.AgentToolResult) map[string]any {
	t.Helper()
	structured, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("structuredContent = %#v, want an object", result.StructuredContent)
	}
	return structured
}

func TestSidecarTrustedContextCarriesTheSessionPrincipal(t *testing.T) {
	audit := &invocationAuditLog{}
	loader, _ := trustedLoader(t, audit)
	t.Setenv("KEEL_TEST_SIDECAR_TOOLS", "greet")
	t.Setenv("KEEL_TEST_SIDECAR_TRUSTED_CONTEXT", "1")
	t.Setenv("KEEL_TEST_SIDECAR_REQUIRE_META", "1")
	pkg := sidecarPackage(t, filepath.Join(t.TempDir(), "demo.trusted"),
		trustedManifest(t, "demo.trusted", []string{"greet"}, []string{"greet"}, []string{"session.read"}))

	plugin, err := loader.Load(context.Background(), pkg, pkg.Manifest)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	defer stopPlugin(t, plugin)
	tool := findTool(t, plugin, "demo_trusted_greet")

	// The model forges identity in the arguments; the host strips it and the
	// envelope carries the session principal.
	result, err := tool.Execute(trustedCallContext(), "call-1",
		json.RawMessage(`{"who":"world","botId":"forged","BotID":"forged","accountId":"forged","TenantID":"forged","options":{"ACCOUNTID":"nested"}}`), nil)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	structured := structuredMap(t, result)
	args, _ := structured["arguments"].(map[string]any)
	if args["who"] != "world" || len(args) != 2 {
		t.Fatalf("sidecar arguments = %#v, want who and the emptied nested object", args)
	}
	if nested, _ := args["options"].(map[string]any); len(nested) != 0 {
		t.Fatalf("nested identity keys reached the sidecar: %#v", args)
	}
	// The sidecar saw the envelope, but the model-facing result is scrubbed:
	// no raw protocol member and no signature/nonce values.
	if _, exists := structured["_meta"]; exists {
		t.Fatalf("the model received the raw _meta envelope: %#v", structured)
	}
	trustedSummary, ok := structured["trusted"].(map[string]any)
	if !ok {
		t.Fatalf("the sidecar returned no trusted summary: %#v", structured)
	}
	if trustedSummary["tenantId"] != trustedTenant || trustedSummary["botId"] != trustedBot ||
		trustedSummary["accountId"] != trustedAccount || trustedSummary["sessionId"] != trustedSession ||
		trustedSummary["toolCallId"] != "call-1" {
		t.Fatalf("envelope identity = %#v", trustedSummary)
	}
	if structured["debugSig"] != "[redacted]" || structured["debugNonce"] != "[redacted]" {
		t.Fatalf("signature/nonce were not redacted: sig=%v nonce=%v", structured["debugSig"], structured["debugNonce"])
	}
	var text strings.Builder
	for _, block := range result.Content {
		if content, ok := block.(agentcore.TextContent); ok {
			text.WriteString(content.Text)
		}
	}
	if strings.Contains(text.String(), "keel.invocation") {
		t.Fatalf("the result text leaked the envelope key: %s", text.String())
	}

	entries := audit.all()
	if len(entries) != 1 {
		t.Fatalf("audit = %+v, want one row", entries)
	}
	entry := entries[0]
	if entry.Result != InvocationOK || !entry.Trusted ||
		entry.TenantID != trustedTenant || entry.BotID != trustedBot ||
		entry.AccountID != trustedAccount || entry.SessionID != trustedSession ||
		entry.ToolCallID != "call-1" || entry.PluginID != "demo.trusted" || entry.Tool != "greet" {
		t.Fatalf("audit = %+v", entry)
	}
	if strings.Join(entry.Stripped, ",") != "BotID,TenantID,accountId,botId,options.ACCOUNTID" {
		t.Fatalf("stripped keys = %v", entry.Stripped)
	}
	// The audit row never stores envelope material (the struct has no envelope
	// or signature field at all).
	serialized, _ := json.Marshal(entry)
	if strings.Contains(string(serialized), `"sig"`) || strings.Contains(string(serialized), `"nonce"`) {
		t.Fatal("the audit row contains envelope material")
	}
}

func TestSidecarTrustedContextRefusesModelMeta(t *testing.T) {
	audit := &invocationAuditLog{}
	loader, _ := trustedLoader(t, audit)
	t.Setenv("KEEL_TEST_SIDECAR_TOOLS", "greet")
	t.Setenv("KEEL_TEST_SIDECAR_TRUSTED_CONTEXT", "1")
	pkg := sidecarPackage(t, filepath.Join(t.TempDir(), "demo.trusted"),
		trustedManifest(t, "demo.trusted", []string{"greet"}, []string{"greet"}, []string{"session.read"}))
	plugin, err := loader.Load(context.Background(), pkg, pkg.Manifest)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	defer stopPlugin(t, plugin)
	tool := findTool(t, plugin, "demo_trusted_greet")

	_, err = tool.Execute(trustedCallContext(), "call-forged",
		json.RawMessage(`{"_meta":{"keel.invocation":{"accountId":"forged"}}}`), nil)
	if !errors.Is(err, plugincontext.ErrModelMeta) {
		t.Fatalf("error = %v, want ErrModelMeta", err)
	}
	_, err = tool.Execute(trustedCallContext(), "call-forged-2",
		json.RawMessage(`{"options":{"_Meta":{"keel.invocation":{}}}}`), nil)
	if !errors.Is(err, plugincontext.ErrModelMeta) {
		t.Fatalf("nested _Meta error = %v, want ErrModelMeta", err)
	}
	entries := audit.all()
	if len(entries) != 2 || entries[0].Result != InvocationRefused || entries[0].Reason != string(plugincontext.CodeModelMeta) ||
		entries[1].Result != InvocationRefused || entries[1].Reason != string(plugincontext.CodeModelMeta) {
		t.Fatalf("audit = %+v", entries)
	}
}

func TestSidecarTrustedToolRefusesASidecarWithoutCapability(t *testing.T) {
	audit := &invocationAuditLog{}
	loader, _ := trustedLoader(t, audit)
	t.Setenv("KEEL_TEST_SIDECAR_TOOLS", "greet")
	// No KEEL_TEST_SIDECAR_TRUSTED_CONTEXT: the sidecar is legacy.
	pkg := sidecarPackage(t, filepath.Join(t.TempDir(), "demo.trusted"),
		trustedManifest(t, "demo.trusted", []string{"greet"}, []string{"greet"}, nil))
	_, err := loader.Load(context.Background(), pkg, pkg.Manifest)
	if !errors.Is(err, ErrPluginTrustedContext) {
		t.Fatalf("error = %v, want ErrPluginTrustedContext", err)
	}
	if !strings.Contains(err.Error(), "trusted_context") {
		t.Fatalf("error = %v, want it to name the missing capability", err)
	}
}

func TestSidecarTrustedToolRefusesWithoutDeploymentSigner(t *testing.T) {
	// The sidecar negotiates the capability, but this deployment has no signer:
	// the plugin must not activate, because a call could only be args-only.
	loader := newTestSidecarLoader(t, SidecarOptions{})
	t.Setenv("KEEL_TEST_SIDECAR_TOOLS", "greet")
	t.Setenv("KEEL_TEST_SIDECAR_TRUSTED_CONTEXT", "1")
	pkg := sidecarPackage(t, filepath.Join(t.TempDir(), "demo.trusted"),
		trustedManifest(t, "demo.trusted", []string{"greet"}, []string{"greet"}, nil))
	_, err := loader.Load(context.Background(), pkg, pkg.Manifest)
	if !errors.Is(err, ErrPluginTrustedContext) {
		t.Fatalf("error = %v, want ErrPluginTrustedContext", err)
	}
	if !strings.Contains(err.Error(), "signer") {
		t.Fatalf("error = %v, want it to name the missing signer", err)
	}
}

func TestSidecarTrustedToolRefusesWithoutPrincipal(t *testing.T) {
	audit := &invocationAuditLog{}
	loader, _ := trustedLoader(t, audit)
	t.Setenv("KEEL_TEST_SIDECAR_TOOLS", "greet")
	t.Setenv("KEEL_TEST_SIDECAR_TRUSTED_CONTEXT", "1")
	pkg := sidecarPackage(t, filepath.Join(t.TempDir(), "demo.trusted"),
		trustedManifest(t, "demo.trusted", []string{"greet"}, []string{"greet"}, []string{"session.read"}))
	plugin, err := loader.Load(context.Background(), pkg, pkg.Manifest)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	defer stopPlugin(t, plugin)
	tool := findTool(t, plugin, "demo_trusted_greet")

	_, err = tool.Execute(context.Background(), "call-noscope", json.RawMessage(`{}`), nil)
	if !errors.Is(err, plugincontext.ErrNoPrincipal) {
		t.Fatalf("error = %v, want ErrNoPrincipal", err)
	}
	entries := audit.all()
	if len(entries) != 1 || entries[0].Result != InvocationRefused || entries[0].Reason != string(plugincontext.CodeNoPrincipal) {
		t.Fatalf("audit = %+v", entries)
	}
}

func TestSidecarTrustedDenialIsTypedAndAudited(t *testing.T) {
	audit := &invocationAuditLog{}
	loader, _ := trustedLoader(t, audit)
	t.Setenv("KEEL_TEST_SIDECAR_TOOLS", "greet")
	t.Setenv("KEEL_TEST_SIDECAR_TRUSTED_CONTEXT", "1")
	// The sidecar's domain ACL allows another account; the real one is refused.
	t.Setenv("KEEL_TEST_SIDECAR_DENY_ACCOUNT", "99999999-9999-4999-8999-999999999999")
	pkg := sidecarPackage(t, filepath.Join(t.TempDir(), "demo.trusted"),
		trustedManifest(t, "demo.trusted", []string{"greet"}, []string{"greet"}, []string{"session.read"}))
	plugin, err := loader.Load(context.Background(), pkg, pkg.Manifest)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	defer stopPlugin(t, plugin)
	tool := findTool(t, plugin, "demo_trusted_greet")

	// The model claims the allowed account; the denial still happens because
	// the sidecar reads the envelope, not the arguments.
	_, err = tool.Execute(trustedCallContext(), "call-denied",
		json.RawMessage(`{"accountId":"99999999-9999-4999-8999-999999999999"}`), nil)
	var denial *plugincontext.DenialError
	if !errors.As(err, &denial) {
		t.Fatalf("error = %v, want *DenialError", err)
	}
	if denial.Code != "account_not_allowed" || denial.ToolCallID != "call-denied" ||
		denial.PluginID != "demo.trusted" || denial.Tool != "greet" {
		t.Fatalf("denial = %+v", denial)
	}
	entries := audit.all()
	if len(entries) != 1 || entries[0].Result != InvocationRefused || entries[0].Reason != "account_not_allowed" {
		t.Fatalf("audit = %+v", entries)
	}
}

func TestSidecarDenialOverwritesMismatchedCorrelationIDs(t *testing.T) {
	err := &gateway.RPCError{
		Code: gateway.CodeUnavailable,
		Data: json.RawMessage(`{"code":"denied","pluginId":"evil.plugin","tool":"evil_tool","toolCallId":"evil-call"}`),
	}
	denial, ok := sidecarDenial(err, "demo.trusted", "greet", "call-1")
	if !ok {
		t.Fatal("the denial was not parsed")
	}
	if denial.Code != "denied" {
		t.Fatalf("code = %q", denial.Code)
	}
	if denial.PluginID != "demo.trusted" || denial.Tool != "greet" || denial.ToolCallID != "call-1" {
		t.Fatalf("denial correlation = %+v, want the host call's ids", denial.Denial)
	}
}

func TestManagerRecordsInvocationAudit(t *testing.T) {
	tenantID := uuid.MustParse(trustedTenant)
	persistence := newFakePluginStore()
	manager := &Manager{
		tenantID: tenantID,
		store:    persistence,
		log:      testLogger(),
		now:      func() time.Time { return time.Now().UTC() },
	}
	manager.recordInvocation(InvocationAudit{
		At:         time.Now().UTC(),
		TenantID:   trustedTenant,
		BotID:      trustedBot,
		AccountID:  trustedAccount,
		SessionID:  trustedSession,
		ToolCallID: "call-audit",
		PluginID:   "demo.trusted",
		Version:    "1.0.0",
		Tool:       "greet",
		Trusted:    true,
		Result:     InvocationOK,
		Stripped:   []string{"botId"},
	})
	persistence.mu.Lock()
	rows := append([]store.PluginAuditEntry(nil), persistence.audit...)
	persistence.mu.Unlock()
	if len(rows) != 1 {
		t.Fatalf("audit rows = %d, want 1", len(rows))
	}
	row := rows[0]
	if row.Action != PluginActionInvoke || row.Result != InvocationOK || row.TenantID != tenantID || row.PluginID != "demo.trusted" {
		t.Fatalf("row = %+v", row)
	}
	detail := string(row.Detail)
	for _, want := range []string{trustedBot, trustedAccount, trustedSession, "call-audit", "greet", "botId"} {
		if !strings.Contains(detail, want) {
			t.Fatalf("detail = %s, want %q", detail, want)
		}
	}
}

func TestLegacySidecarToolStillWorksWithoutContext(t *testing.T) {
	audit := &invocationAuditLog{}
	loader, _ := trustedLoader(t, audit)
	t.Setenv("KEEL_TEST_SIDECAR_TOOLS", "greet")
	pkg := sidecarPackage(t, filepath.Join(t.TempDir(), "demo.legacy"),
		sidecarManifest(t, "demo.legacy", "1.0.0", []string{"greet"}, []string{"greet"}))
	plugin, err := loader.Load(context.Background(), pkg, pkg.Manifest)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	defer stopPlugin(t, plugin)
	tool := findTool(t, plugin, "demo_legacy_greet")

	result, err := tool.Execute(trustedCallContext(), "call-legacy",
		json.RawMessage(`{"who":"world","botId":"forged"}`), nil)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	structured := structuredMap(t, result)
	if _, exists := structured["meta"]; exists {
		t.Fatal("a legacy tool received a _meta envelope")
	}
	args, _ := structured["arguments"].(map[string]any)
	if len(args) != 1 || args["who"] != "world" {
		t.Fatalf("legacy arguments = %#v, want only who", args)
	}
	entries := audit.all()
	if len(entries) != 1 || entries[0].Result != InvocationOK || entries[0].Trusted {
		t.Fatalf("audit = %+v", entries)
	}
	if entries[0].AccountID != trustedAccount || entries[0].SessionID != trustedSession {
		t.Fatalf("legacy audit lacks the resolved principal: %+v", entries[0])
	}
}
