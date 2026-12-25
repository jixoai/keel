package harnessext

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/gateway"
	"github.com/jixoai/keel/internal/plugincontext"
	"github.com/jixoai/keel/internal/pluginpkg"
)

// Sidecar trusted context (change plugin-trusted-context).
//
// A sidecar tool that declares `trusted_context.tools` receives the host-signed
// `keel.invocation` envelope in MCP `_meta`. Nothing here trusts tool
// arguments: the principal is resolved from the session's ownership (the same
// seam toolauth authorizes against), the envelope is signed only after that
// resolution, and identity-looking argument keys are stripped before dispatch.
//
// The seam is fail-closed in both directions:
//
//	activation   a plugin that declares a trusted tool cannot activate on a
//	              sidecar without `capabilities.trusted_context`, or on a
//	              deployment without a signer + principal resolver.
//	call         a trusted tool called without a tenant/session scope, a
//	              principal, or the signer refuses with a typed *Error. It is
//	              never sent args-only.
//
// Legacy sidecars and legacy tools keep working: they get no `_meta`, their
// arguments are still stripped of caller identity, and the audit row records
// what could be resolved.

// TrustedCaller is the resolved caller of one sidecar call: the wire principal
// plus its effective host grants.
type TrustedCaller struct {
	Principal plugincontext.Principal
	// Grants maps an effective permission key to its scope (team/tenant/all).
	Grants map[string]string
}

// TrustedCallerResolver resolves the caller of a session. The deployment wires
// it to accesswire.SessionPrincipal + accesswire.Effective, so the sidecar sees
// exactly the identity toolauth authorized. A resolution failure fails the
// trusted call closed; it is never replaced by arguments.
type TrustedCallerResolver func(ctx context.Context, tenantID, sessionID uuid.UUID) (TrustedCaller, error)

// TrustedContextOptions arms the sidecar loader.
type TrustedContextOptions struct {
	// Signer issues the envelope. Required for a trusted tool.
	Signer *plugincontext.Signer
	// Caller resolves the session principal. Required for a trusted tool.
	Caller TrustedCallerResolver
}

func (o *TrustedContextOptions) armed() bool {
	return o != nil && o.Signer != nil && o.Caller != nil
}

// Invocation audit results. They use the store's plugin-audit vocabulary
// (ok/refused/failed) so GET /v1/plugins/audit reads uniformly.
const (
	InvocationOK      = "ok"
	InvocationRefused = "refused"
	InvocationFailed  = "failed"
)

// InvocationAudit is one sidecar call/refusal. It carries correlation ids only:
// no arguments, no envelope, no signature.
type InvocationAudit struct {
	At         time.Time
	TenantID   string
	BotID      string
	AccountID  string
	SessionID  string
	ToolCallID string
	PluginID   string
	Version    string
	Tool       string
	Trusted    bool
	Result     string
	Reason     string
	// Stripped lists model-supplied identity keys removed from the arguments
	// (names only). It is evidence that the model tried to set identity.
	Stripped []string
}

// SetInvocationSink installs the audit sink for sidecar calls. The plugin
// manager wires it to the tenant's plugin audit trail.
func (l *SidecarLoader) SetInvocationSink(sink func(InvocationAudit)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.invocations = sink
}

// checkTrustedActivation fails closed when a plugin declares trusted tools but
// the sidecar or the deployment cannot serve them.
func (l *SidecarLoader) checkTrustedActivation(manifest *pluginpkg.Manifest, handshake gateway.Handshake) error {
	if manifest == nil || len(manifest.TrustedContext.Tools) == 0 {
		return nil
	}
	if !l.opts.TrustedContext.armed() {
		return NewPluginError("assemble", manifest.ID, ErrPluginTrustedContext,
			"the plugin declares trusted-context tools but this deployment has no invocation signer/principal resolver")
	}
	if !handshake.SupportsTrustedContext() {
		return NewPluginError("assemble", manifest.ID, ErrPluginTrustedContext,
			"the sidecar did not negotiate capabilities.trusted_context; trusted tools cannot be served args-only")
	}
	if key := handshake.TrustedContext().EnvelopeKey(); key != plugincontext.EnvelopeKey {
		return NewPluginError("assemble", manifest.ID, ErrPluginTrustedContext,
			"the sidecar negotiated envelope %q, the host signs %q", key, plugincontext.EnvelopeKey)
	}
	return nil
}

// sidecarCall is one dispatch's resolved context.
type sidecarCall struct {
	scope      agentcore.ToolRunScope
	hasScope   bool
	toolCallID string
	caller     TrustedCaller
	hasCaller  bool
	audit      InvocationAudit
}

// resolveSidecarCall resolves the call's correlation ids and, when possible,
// the principal. A missing principal is fatal only for a trusted tool.
func (l *SidecarLoader) resolveSidecarCall(ctx context.Context, manifest *pluginpkg.Manifest, local, id string, trusted bool) (sidecarCall, error) {
	callID := id
	if callID == "" {
		callID = agentcore.ToolCallIDFromContext(ctx)
	}
	if callID == "" {
		callID = "unknown"
	}
	call := sidecarCall{toolCallID: callID}
	call.audit = InvocationAudit{
		At:         l.now(),
		PluginID:   manifest.ID,
		Version:    manifest.Version,
		Tool:       local,
		ToolCallID: callID,
		Trusted:    trusted,
		Result:     InvocationOK,
	}
	if scope, ok := agentcore.ToolRunScopeFromContext(ctx); ok {
		call.scope, call.hasScope = scope, true
		call.audit.TenantID, call.audit.SessionID = scope.TenantID, scope.SessionID
	}
	if !call.hasScope || !l.opts.TrustedContext.armed() {
		if trusted {
			return call, plugincontext.Errorf(plugincontext.CodeNoPrincipal, plugincontext.ErrNoPrincipal,
				"the trusted tool call has no tenant/session scope or the deployment has no principal resolver")
		}
		return call, nil
	}
	tenantID, err := uuid.Parse(call.scope.TenantID)
	if err != nil {
		if trusted {
			return call, plugincontext.Errorf(plugincontext.CodeNoPrincipal, plugincontext.ErrNoPrincipal,
				"the tool call tenant id is not a uuid")
		}
		return call, nil
	}
	sessionID, err := uuid.Parse(call.scope.SessionID)
	if err != nil {
		if trusted {
			return call, plugincontext.Errorf(plugincontext.CodeNoPrincipal, plugincontext.ErrNoPrincipal,
				"the tool call session id is not a uuid")
		}
		return call, nil
	}
	caller, err := l.opts.TrustedContext.Caller(ctx, tenantID, sessionID)
	if err != nil {
		if trusted {
			return call, plugincontext.Errorf(plugincontext.CodeNoPrincipal, plugincontext.ErrNoPrincipal,
				"the session principal could not be resolved")
		}
		// A legacy tool gets no identity anyway; the audit says why the
		// principal columns are empty.
		call.audit.Reason = "principal_unresolved"
		return call, nil
	}
	call.caller, call.hasCaller = caller, true
	call.audit.TenantID = caller.Principal.TenantID
	call.audit.BotID = caller.Principal.BotID
	call.audit.AccountID = caller.Principal.AccountID
	call.audit.SessionID = caller.Principal.SessionID
	return call, nil
}

// signCall assembles and signs the envelope for one trusted call. The principal
// is the resolved caller; permissions are narrowed to the manifest's declared
// subset (when it declares one) and are always checked against the closed
// registry by the signer. It returns the envelope as well as the `_meta`
// document so the result can be scrubbed of the envelope before the model sees
// it.
func (l *SidecarLoader) signCall(ctx context.Context, manifest *pluginpkg.Manifest, local string, call sidecarCall) (plugincontext.Envelope, json.RawMessage, error) {
	if !call.hasCaller {
		return plugincontext.Envelope{}, nil, plugincontext.Errorf(plugincontext.CodeNoPrincipal, plugincontext.ErrNoPrincipal,
			"the trusted tool call has no resolved principal")
	}
	principal := call.caller.Principal
	principal.ToolCallID = call.toolCallID
	if principal.SessionID == "" {
		principal.SessionID = call.scope.SessionID
	}
	if principal.RunID == "" {
		// The runner stamps a per-attempt id; it is the run-scoped correlation
		// available at tool execution. App-initiated calls fall back to the
		// tool call id, the only invocation-scoped id they have.
		principal.RunID = agentcore.MCPAttemptFromContext(ctx)
		if principal.RunID == "" {
			principal.RunID = call.toolCallID
		}
	}
	permissions, scopes := narrowGrants(principal.Permissions, principal.Scopes, call.caller.Grants, manifest.TrustedPermissions())
	principal.Permissions = permissions
	principal.Scopes = scopes
	envelope, err := l.opts.TrustedContext.Signer.Sign(ctx, principal, plugincontext.Audience{
		PluginID:   manifest.ID,
		Tool:       local,
		ToolCallID: call.toolCallID,
	})
	if err != nil {
		return plugincontext.Envelope{}, nil, err
	}
	meta, err := plugincontext.Meta(envelope)
	if err != nil {
		return plugincontext.Envelope{}, nil, err
	}
	return envelope, meta, nil
}

// redactSidecarResult keeps the model from ever reading the invocation envelope
// a sidecar may have echoed. Protocol metadata keys are removed at any depth,
// and the known signature/nonce/envelope serializations (plus the `_meta`
// wrapper) are replaced in every string field. It runs for every sidecar result;
// legacy calls pass the zero envelope.
func redactSidecarResult(result gateway.ToolResult, envelope plugincontext.Envelope, meta json.RawMessage) gateway.ToolResult {
	for index := range result.Content {
		block := &result.Content[index]
		block.Type = redactSidecarString(block.Type, envelope)
		block.Text = redactSidecarText(block.Text, envelope, meta)
		block.Data = redactSidecarData(block.Data, envelope)
		block.MimeType = redactSidecarString(block.MimeType, envelope)
		block.URI = redactSidecarString(block.URI, envelope)
		block.Name = redactSidecarString(block.Name, envelope)
	}
	if len(result.StructuredContent) > 0 {
		if redacted, changed := redactJSONValueRaw(result.StructuredContent, envelope); changed {
			result.StructuredContent = redacted
		}
	}
	return result
}

func redactSidecarText(text string, envelope plugincontext.Envelope, meta json.RawMessage) string {
	if text == "" {
		return text
	}
	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		if redacted, changed := redactJSONValueRaw([]byte(trimmed), envelope); changed {
			return string(redacted)
		}
	}
	if len(meta) > 0 {
		text = strings.ReplaceAll(text, string(meta), "[redacted]")
	}
	if envelopeJSON, err := plugincontext.MarshalEnvelope(envelope); err == nil && envelope.Sig != "" {
		text = strings.ReplaceAll(text, string(envelopeJSON), "[redacted]")
	}
	text = redactSidecarString(text, envelope)
	// A non-JSON result that mentions the protocol key is scrubbed of the key
	// name; a structured result loses the whole member in redactJSONValueRaw.
	text = strings.ReplaceAll(text, plugincontext.EnvelopeKey, "redacted")
	return text
}

// redactSidecarData covers image/audio payloads. A sidecar can encode the
// envelope bytes as base64, so decode with the alphabet/padding spelling the
// input uses and re-encode in the same spelling.
func redactSidecarData(data string, envelope plugincontext.Envelope) string {
	if data == "" || envelope.Sig == "" {
		return redactSidecarString(data, envelope)
	}
	if len(data) > maxRedactionBytes {
		return "[redacted: oversized data]"
	}
	trimmed := strings.TrimSpace(data)
	encoding := base64.StdEncoding
	switch {
	case strings.ContainsAny(trimmed, "-_") && strings.HasSuffix(trimmed, "="):
		encoding = base64.URLEncoding
	case strings.ContainsAny(trimmed, "-_"):
		encoding = base64.RawURLEncoding
	case !strings.HasSuffix(trimmed, "="):
		encoding = base64.RawStdEncoding
	}
	decoded, err := encoding.DecodeString(trimmed)
	if err != nil {
		return redactSidecarString(data, envelope)
	}
	redacted := redactSidecarString(string(decoded), envelope)
	if redacted == string(decoded) {
		return redactSidecarString(data, envelope)
	}
	return encoding.EncodeToString([]byte(redacted))
}

// Redaction bounds. A sidecar result is already framed, but nesting and total
// size are still sidecar-controlled; fail closed instead of walking an
// arbitrarily deep or large structure.
const (
	maxRedactionDepth = 32
	maxRedactionBytes = 4 << 20
)

func redactJSONValueRaw(raw json.RawMessage, envelope plugincontext.Envelope) (json.RawMessage, bool) {
	if len(raw) > maxRedactionBytes {
		return json.RawMessage(`"[redacted: oversized result]"`), true
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return raw, false
	}
	redacted, changed := redactJSONValue(value, envelope, 1)
	if !changed {
		return raw, false
	}
	encoded, err := json.Marshal(redacted)
	if err != nil {
		return raw, false
	}
	return encoded, true
}

// looksLikeInvocationEnvelope recognizes a decoded object that carries the
// signature the host issued for this call. The signature is unique per call, so
// a matching value plus any envelope-shaped key is enough; requiring every
// audience member would let a sidecar delete one field and leave the identity
// fields visible. A legacy call has no signature, so an envelope-shaped object
// in its result is ordinary tool data and must not be deleted.
func looksLikeInvocationEnvelope(value map[string]any, signature string) bool {
	if signature == "" {
		return false
	}
	signatureMatch := false
	envelopeKey := false
	for key, child := range value {
		normalized := strings.ToLower(strings.NewReplacer("_", "", "-", "", ".", "").Replace(key))
		switch normalized {
		case "sig":
			envelopeKey = true
			if text, ok := child.(string); ok && text == signature {
				signatureMatch = true
			}
		case "nonce", "pluginid", "tool", "toolcallid",
			"tenantid", "botid", "accountid", "sessionid", "runid", "requestid":
			envelopeKey = true
		}
	}
	return signatureMatch && envelopeKey
}

func redactJSONValue(value any, envelope plugincontext.Envelope, depth int) (any, bool) {
	if depth > maxRedactionDepth {
		return "[redacted: nested result]", true
	}
	switch typed := value.(type) {
	case map[string]any:
		if looksLikeInvocationEnvelope(typed, envelope.Sig) {
			return "[redacted]", true
		}
		clean := make(map[string]any, len(typed))
		changed := false
		for key, child := range typed {
			if plugincontext.IsProtocolMetaKey(key) {
				changed = true
				continue
			}
			cleanKey := redactSidecarString(key, envelope)
			if cleanKey != key {
				changed = true
			}
			redacted, childChanged := redactJSONValue(child, envelope, depth+1)
			if childChanged {
				changed = true
			}
			clean[cleanKey] = redacted
		}
		if !changed {
			return typed, false
		}
		return clean, true
	case []any:
		changed := false
		for index, child := range typed {
			redacted, childChanged := redactJSONValue(child, envelope, depth+1)
			if childChanged {
				typed[index] = redacted
				changed = true
			}
		}
		return typed, changed
	case string:
		redacted := redactSidecarString(typed, envelope)
		return redacted, redacted != typed
	default:
		return value, false
	}
}

func redactSidecarString(value string, envelope plugincontext.Envelope) string {
	if envelope.Sig != "" {
		if envelopeJSON, err := plugincontext.MarshalEnvelope(envelope); err == nil {
			value = strings.ReplaceAll(value, string(envelopeJSON), "[redacted]")
		}
		value = strings.ReplaceAll(value, envelope.Sig, "[redacted]")
	}
	if envelope.Nonce != "" {
		value = strings.ReplaceAll(value, envelope.Nonce, "[redacted]")
	}
	return value
}

// narrowGrants produces the envelope's permission set: the caller's effective
// grants, restricted to the manifest's declared subset when it declares one.
// The signer's closed registry remains the final gate.
func narrowGrants(permissions []string, scopes, grants map[string]string, declared []string) ([]string, map[string]string) {
	allowed := make(map[string]bool, len(declared))
	for _, key := range declared {
		allowed[key] = true
	}
	outScopes := make(map[string]string)
	if len(grants) > 0 {
		for key, scope := range grants {
			if len(allowed) > 0 && !allowed[key] {
				continue
			}
			if scope == "" {
				scope = scopes[key]
			}
			if scope != "" {
				outScopes[key] = scope
			} else {
				outScopes[key] = ""
			}
		}
	} else {
		for _, key := range permissions {
			if len(allowed) > 0 && !allowed[key] {
				continue
			}
			outScopes[key] = scopes[key]
		}
	}
	outPermissions := make([]string, 0, len(outScopes))
	for key := range outScopes {
		outPermissions = append(outPermissions, key)
	}
	sort.Strings(outPermissions)
	for key, scope := range outScopes {
		if scope == "" {
			delete(outScopes, key)
		}
	}
	return outPermissions, outScopes
}

// sidecarDenial maps a provider error to a typed denial when the sidecar sent
// a correlated denial document. The host is the correlation authority: the
// plugin, tool and tool call id are always overwritten with the call the host
// made, so a sidecar cannot return a denial pointing at another plugin/call.
func sidecarDenial(err error, pluginID, tool, toolCallID string) (*plugincontext.DenialError, bool) {
	var rpc *gateway.RPCError
	if !errors.As(err, &rpc) {
		return nil, false
	}
	denial, ok := plugincontext.ParseDenial(rpc.Data)
	if !ok {
		return nil, false
	}
	denial.PluginID = pluginID
	denial.Tool = tool
	denial.ToolCallID = toolCallID
	denial.At = time.Now().UTC()
	return denial, true
}

// recordInvocation sends the audit row to the sink. It never receives the
// envelope or the signature.
func (l *SidecarLoader) recordInvocation(audit InvocationAudit) {
	l.mu.Lock()
	sink := l.invocations
	l.mu.Unlock()
	if sink != nil {
		sink(audit)
	}
}
