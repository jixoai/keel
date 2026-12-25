package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// TestCallToolWithMetaSendsMeta pins the `_meta` member on tools/call: the
// host attaches it, the provider receives it verbatim, and CallTool (the
// model-facing path) never emits the member.
func TestCallToolWithMetaSendsMeta(t *testing.T) {
	group := newToolFixture(t)
	var seen map[string]json.RawMessage
	group.provider.setHandler(MethodToolsCall, func(params json.RawMessage) (any, *ErrorObject) {
		if err := json.Unmarshal(params, &seen); err != nil {
			return nil, &ErrorObject{Code: CodeInvalidParams, Message: err.Error()}
		}
		return map[string]any{"content": []any{map[string]any{"type": "text", "text": "ok"}}}, nil
	})
	meta := json.RawMessage(`{"keel.invocation":{"v":1,"tenantId":"t"}}`)
	if _, err := group.tool.CallToolWithMeta(context.Background(), "echo", json.RawMessage(`{"text":"hi"}`), meta); err != nil {
		t.Fatalf("CallToolWithMeta: %v", err)
	}
	if got := string(seen["_meta"]); got != string(meta) {
		t.Fatalf("_meta = %s, want %s", got, meta)
	}
	if got := string(seen["arguments"]); got != `{"text":"hi"}` {
		t.Fatalf("arguments = %s", got)
	}

	seen = nil
	if _, err := group.tool.CallTool(context.Background(), "echo", nil); err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if _, exists := seen["_meta"]; exists {
		t.Fatal("CallTool emitted a _meta member")
	}
}

func TestCallToolWithMetaRejectsNonObject(t *testing.T) {
	group := newToolFixture(t)
	for _, meta := range []json.RawMessage{
		json.RawMessage(`[]`),
		json.RawMessage(`"string"`),
		json.RawMessage(`null`),
		json.RawMessage(`{"broken":`),
	} {
		if _, err := group.tool.CallToolWithMeta(context.Background(), "echo", nil, meta); err == nil {
			t.Fatalf("meta %s was accepted", meta)
		}
	}
}

func TestHandshakeNegotiatesTrustedContext(t *testing.T) {
	group := newFixture(t, ConnOptions{}, providerDecl{
		kind:           ProviderTypeToolProvider,
		name:           "trusted-tools",
		trustedContext: &ServerTrustedContextCapability{Verify: true},
	})
	if !group.handshake.SupportsTrustedContext() {
		t.Fatal("the negotiated handshake does not report trusted_context")
	}
	capability := group.handshake.TrustedContext()
	if capability.EnvelopeKey() != DefaultTrustedContextEnvelope || !capability.Verify {
		t.Fatalf("capability = %+v", capability)
	}
	if group.handshake.ProtocolVersion != ProtocolVersion {
		t.Fatalf("protocol version = %q, want %q", group.handshake.ProtocolVersion, ProtocolVersion)
	}
}

func TestHandshakeAbsentTrustedContextIsLegacy(t *testing.T) {
	group := newToolFixture(t)
	if group.handshake.SupportsTrustedContext() {
		t.Fatal("a legacy provider reported trusted_context")
	}
	if capability := group.handshake.TrustedContext(); capability != (ServerTrustedContextCapability{}) {
		t.Fatalf("capability = %+v, want zero", capability)
	}
}

func TestHandshakeRejectsTrustedContextOnAgentBackend(t *testing.T) {
	transport, provider := startFakeProvider(t, StdioTransportOptions{})
	provider.declare(providerDecl{
		kind:           ProviderTypeAgentBackend,
		name:           "bad-agent",
		trustedContext: &ServerTrustedContextCapability{},
	})
	conn := NewConn(ConnOptions{AcceptProviders: []ProviderType{ProviderTypeAgentBackend}})
	_, err := conn.Connect(context.Background(), transport)
	if err == nil {
		t.Fatal("an agent backend declaring trusted_context was accepted")
	}
	var handshakeErr *HandshakeError
	if !strings.Contains(err.Error(), "trusted_context") {
		t.Fatalf("error = %v, want it to name trusted_context", err)
	}
	if !errors.As(err, &handshakeErr) || handshakeErr.Code != HandshakeInvalidCapability {
		t.Fatalf("error = %v, want a HandshakeError with code %q", err, HandshakeInvalidCapability)
	}
}

func TestHandshakeRejectsUnknownEnvelopeName(t *testing.T) {
	transport, provider := startFakeProvider(t, StdioTransportOptions{})
	provider.declare(providerDecl{
		kind:           ProviderTypeToolProvider,
		name:           "bad-envelope",
		trustedContext: &ServerTrustedContextCapability{Envelope: "keel.other"},
	})
	conn := NewConn(ConnOptions{AcceptProviders: []ProviderType{ProviderTypeToolProvider}})
	if _, err := conn.Connect(context.Background(), transport); err == nil {
		t.Fatal("an unknown envelope name was accepted")
	} else if !strings.Contains(err.Error(), "keel.other") {
		t.Fatalf("error = %v, want it to name the envelope", err)
	}
}

// TestLegacyProtocolVersionStillActivates pins the compatibility half: a
// sidecar built against the previous revision activates for legacy tools, and
// the capability (not the version) is what trusted tools require.
func TestLegacyProtocolVersionStillActivates(t *testing.T) {
	group := newFixture(t, ConnOptions{}, providerDecl{
		kind:    ProviderTypeToolProvider,
		name:    "legacy-tools",
		version: ProtocolVersionLegacyTools,
	})
	if group.handshake.ProtocolVersion != ProtocolVersionLegacyTools {
		t.Fatalf("version = %q", group.handshake.ProtocolVersion)
	}
	if group.handshake.SupportsTrustedContext() {
		t.Fatal("a legacy sidecar reported trusted_context")
	}
}
