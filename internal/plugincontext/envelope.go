package plugincontext

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"
)

// Wire vocabulary. These names are the protocol: a sidecar reads the envelope
// at `_meta["keel.invocation"]` and verifies `sig` over the canonical form.
const (
	// EnvelopeKey is the MCP `_meta` member that carries the envelope.
	EnvelopeKey = "keel.invocation"
	// EnvelopeVersion is the envelope revision this package signs and verifies.
	EnvelopeVersion = 1
	// tokenDomain prefixes the canonical form (domain separation).
	tokenDomain = "keel.invocation.v1"
	// MaxTokenBytes bounds a decoded callback token.
	MaxTokenBytes = 16 << 10
)

// Principal is the trusted caller a sidecar receives. Every field is set by the
// host from the session's resolved principal; none of it is accepted from tool
// arguments.
type Principal struct {
	TenantID string `json:"tenantId"`
	// BotID is the Bot handle; empty for an account-owned (legacy) session.
	BotID     string `json:"botId,omitempty"`
	AccountID string `json:"accountId"`
	SessionID string `json:"sessionId"`
	// RunID is the attempt/run correlation id the runner stamped.
	RunID      string `json:"runId,omitempty"`
	ToolCallID string `json:"toolCallId"`
	RequestID  string `json:"requestId,omitempty"`
	// Permissions are the effective host permission keys at issue time.
	Permissions []string `json:"permissions,omitempty"`
	// Scopes maps a permission key to its effective scope (team/tenant/all/...).
	Scopes map[string]string `json:"scopes,omitempty"`
}

// Validate checks the identity fields an envelope depends on. It rejects empty
// or whitespace-carrying values: an envelope is a token, not free text.
func (p Principal) Validate() error {
	required := []struct{ name, value string }{
		{"tenantId", p.TenantID},
		{"accountId", p.AccountID},
		{"sessionId", p.SessionID},
		{"toolCallId", p.ToolCallID},
	}
	for _, field := range required {
		if strings.TrimSpace(field.value) == "" {
			return fail(CodeMalformed, ErrMalformed, "the envelope %s is required", field.name)
		}
		if strings.ContainsAny(field.value, " \t\r\n") {
			return fail(CodeMalformed, ErrMalformed, "the envelope %s must be one token", field.name)
		}
	}
	for name, value := range map[string]string{"botId": p.BotID, "runId": p.RunID, "requestId": p.RequestID} {
		if strings.ContainsAny(value, " \t\r\n") {
			return fail(CodeMalformed, ErrMalformed, "the envelope %s must be one token", name)
		}
	}
	return nil
}

// Audience is what an envelope is signed for: one plugin, one tool, and (when
// known) one tool call. A mismatch is a foreign token, not a degraded call.
type Audience struct {
	PluginID   string
	Tool       string
	ToolCallID string
}

// Validate checks the fields the host always knows at signing time.
func (a Audience) Validate() error {
	if strings.TrimSpace(a.PluginID) == "" || strings.TrimSpace(a.Tool) == "" {
		return fail(CodeAudienceMismatch, ErrAudience, "the audience requires a plugin id and a tool")
	}
	return nil
}

// Envelope is the signed `keel.invocation` object. The JSON field order and the
// canonical form are fixed; do not reorder fields without bumping
// EnvelopeVersion (the canonical form is the contract a sidecar verifier
// implements).
type Envelope struct {
	V          int    `json:"v"`
	TenantID   string `json:"tenantId"`
	BotID      string `json:"botId"`
	AccountID  string `json:"accountId"`
	SessionID  string `json:"sessionId"`
	RunID      string `json:"runId"`
	ToolCallID string `json:"toolCallId"`
	RequestID  string `json:"requestId"`
	PluginID   string `json:"pluginId"`
	Tool       string `json:"tool"`
	// Permissions is sorted and de-duplicated by the signer.
	Permissions []string          `json:"permissions"`
	Scopes      map[string]string `json:"scopes"`
	// IssuedAt and Exp are Unix milliseconds. Exp is bounded by the tool call
	// deadline and the signer's maximum TTL.
	IssuedAt int64  `json:"issuedAt"`
	Exp      int64  `json:"exp"`
	Nonce    string `json:"nonce"`
	// Sig is base64url(raw) HMAC-SHA256 over CanonicalBytes.
	Sig string `json:"sig"`
}

// Principal returns the trusted caller fields of the envelope.
func (e Envelope) Principal() Principal {
	return Principal{
		TenantID:    e.TenantID,
		BotID:       e.BotID,
		AccountID:   e.AccountID,
		SessionID:   e.SessionID,
		RunID:       e.RunID,
		ToolCallID:  e.ToolCallID,
		RequestID:   e.RequestID,
		Permissions: append([]string(nil), e.Permissions...),
		Scopes:      cloneScopes(e.Scopes),
	}
}

// Audience returns the envelope's declared audience.
func (e Envelope) Audience() Audience {
	return Audience{PluginID: e.PluginID, Tool: e.Tool, ToolCallID: e.ToolCallID}
}

// ValidateStructure checks an envelope's shape without verifying its signature.
// Every rejection is a typed *Error with CodeMalformed.
func (e Envelope) ValidateStructure() error {
	if e.V != EnvelopeVersion {
		return fail(CodeMalformed, ErrMalformed, "unsupported envelope version %d", e.V)
	}
	if err := (Principal{TenantID: e.TenantID, BotID: e.BotID, AccountID: e.AccountID,
		SessionID: e.SessionID, RunID: e.RunID, ToolCallID: e.ToolCallID, RequestID: e.RequestID}).Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(e.PluginID) == "" || strings.ContainsAny(e.PluginID, " \t\r\n") {
		return fail(CodeMalformed, ErrMalformed, "the envelope pluginId is required and must be one token")
	}
	if strings.TrimSpace(e.Tool) == "" || strings.ContainsAny(e.Tool, " \t\r\n") {
		return fail(CodeMalformed, ErrMalformed, "the envelope tool is required and must be one token")
	}
	if e.IssuedAt <= 0 || e.Exp <= 0 {
		return fail(CodeMalformed, ErrMalformed, "the envelope issuedAt/exp are required")
	}
	if e.Exp <= e.IssuedAt {
		return fail(CodeMalformed, ErrMalformed, "the envelope exp must be after issuedAt")
	}
	if strings.TrimSpace(e.Nonce) == "" {
		return fail(CodeMalformed, ErrMalformed, "the envelope nonce is required")
	}
	if strings.TrimSpace(e.Sig) == "" {
		return fail(CodeMalformed, ErrMalformed, "the envelope sig is required")
	}
	for _, permission := range e.Permissions {
		if strings.TrimSpace(permission) == "" {
			return fail(CodeMalformed, ErrMalformed, "the envelope carries an empty permission key")
		}
	}
	return nil
}

// CanonicalBytes is the exact byte string HMAC-SHA256 signs. It is a fixed key
// order, compact JSON, sorted permissions and sorted scope keys. Two envelopes
// that differ only in permission order produce the same bytes.
func (e Envelope) CanonicalBytes() []byte {
	var builder strings.Builder
	builder.Grow(512)
	builder.WriteString(tokenDomain)
	builder.WriteByte('\n')
	writer := canonicalWriter{builder: &builder, first: true}
	writer.intField("v", int64(e.V))
	writer.stringField("tenantId", e.TenantID)
	writer.stringField("botId", e.BotID)
	writer.stringField("accountId", e.AccountID)
	writer.stringField("sessionId", e.SessionID)
	writer.stringField("runId", e.RunID)
	writer.stringField("toolCallId", e.ToolCallID)
	writer.stringField("requestId", e.RequestID)
	writer.stringField("pluginId", e.PluginID)
	writer.stringField("tool", e.Tool)
	permissions, _ := json.Marshal(canonicalPermissions(e.Permissions))
	writer.rawField("permissions", permissions)
	scopes, _ := json.Marshal(canonicalScopes(e.Scopes))
	writer.rawField("scopes", scopes)
	writer.intField("issuedAt", e.IssuedAt)
	writer.intField("exp", e.Exp)
	writer.stringField("nonce", e.Nonce)
	writer.closeObject()
	return []byte(builder.String())
}

// canonicalWriter emits one compact JSON object in a fixed key order. The first
// member has no leading comma; the object brackets are part of the writer.
type canonicalWriter struct {
	builder *strings.Builder
	first   bool
	closed  bool
}

func (w *canonicalWriter) name(name string) {
	if w.closed {
		return
	}
	if w.first {
		w.builder.WriteByte('{')
		w.first = false
	} else {
		w.builder.WriteByte(',')
	}
	rawName, _ := json.Marshal(name)
	w.builder.Write(rawName)
	w.builder.WriteByte(':')
}

func (w *canonicalWriter) closeObject() {
	if !w.closed {
		w.builder.WriteByte('}')
		w.closed = true
	}
}

func (w *canonicalWriter) stringField(name, value string) {
	w.name(name)
	rawValue, _ := json.Marshal(value)
	w.builder.Write(rawValue)
}

func (w *canonicalWriter) intField(name string, value int64) {
	w.name(name)
	w.builder.WriteString(strconv.FormatInt(value, 10))
}

func (w *canonicalWriter) rawField(name string, raw []byte) {
	w.name(name)
	w.builder.Write(raw)
}

// sign computes the base64url signature over the canonical form.
func (e Envelope) sign(key []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write(e.CanonicalBytes())
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// signatureMatches compares the envelope's signature in constant time.
func (e Envelope) signatureMatches(key []byte) bool {
	provided, err := base64.RawURLEncoding.DecodeString(e.Sig)
	if err != nil || len(provided) != sha256.Size {
		return false
	}
	mac := hmac.New(sha256.New, key)
	mac.Write(e.CanonicalBytes())
	return hmac.Equal(provided, mac.Sum(nil))
}

// MarshalEnvelope renders the envelope as compact JSON.
func MarshalEnvelope(envelope Envelope) (json.RawMessage, error) {
	raw, err := json.Marshal(envelope)
	if err != nil {
		return nil, fail(CodeMalformed, ErrMalformed, "encode the envelope: %v", err)
	}
	return raw, nil
}

// Meta renders the MCP `_meta` object carrying the envelope:
//
//	{"keel.invocation": {...}}
func Meta(envelope Envelope) (json.RawMessage, error) {
	raw, err := MarshalEnvelope(envelope)
	if err != nil {
		return nil, err
	}
	var builder bytes.Buffer
	builder.WriteString(`{"`)
	builder.WriteString(EnvelopeKey)
	builder.WriteString(`":`)
	builder.Write(raw)
	builder.WriteByte('}')
	return builder.Bytes(), nil
}

// DecodeMeta parses an MCP `_meta` object produced by Meta. An object without
// the envelope member is malformed, never an empty envelope.
func DecodeMeta(raw json.RawMessage) (Envelope, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return Envelope{}, fail(CodeMalformed, ErrMalformed, "the _meta value is not a JSON object")
	}
	member, ok := fields[EnvelopeKey]
	if !ok {
		return Envelope{}, fail(CodeMalformed, ErrMalformed, "the _meta object has no %q member", EnvelopeKey)
	}
	return ParseEnvelope(member)
}

// ParseEnvelope parses the envelope object itself (not the `_meta` wrapper).
// The v1 member set is closed: an unknown member is malformed (a future field
// needs a new envelope version, so a sidecar verifier never signs bytes it does
// not understand).
func ParseEnvelope(raw json.RawMessage) (Envelope, error) {
	if len(raw) == 0 || len(raw) > MaxTokenBytes {
		return Envelope{}, fail(CodeMalformed, ErrMalformed, "the envelope is empty or too large")
	}
	var members map[string]json.RawMessage
	if err := json.Unmarshal(raw, &members); err != nil || members == nil {
		return Envelope{}, fail(CodeMalformed, ErrMalformed, "decode the envelope: not a JSON object")
	}
	for name := range members {
		if !envelopeMembers[name] {
			return Envelope{}, fail(CodeMalformed, ErrMalformed, "the envelope member %q is not part of v1", name)
		}
	}
	var envelope Envelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return Envelope{}, fail(CodeMalformed, ErrMalformed, "decode the envelope: %v", err)
	}
	if err := envelope.ValidateStructure(); err != nil {
		return Envelope{}, err
	}
	return envelope, nil
}

// envelopeMembers is the closed v1 member set.
var envelopeMembers = map[string]bool{
	"v": true, "tenantId": true, "botId": true, "accountId": true,
	"sessionId": true, "runId": true, "toolCallId": true, "requestId": true,
	"pluginId": true, "tool": true, "permissions": true, "scopes": true,
	"issuedAt": true, "exp": true, "nonce": true, "sig": true,
}

// Token encodes the envelope as a base64url callback token. The token is
// single-use: the callback consumes its nonce.
func Token(envelope Envelope) (string, error) {
	raw, err := MarshalEnvelope(envelope)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// ParseToken decodes a callback token.
func ParseToken(token string) (Envelope, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return Envelope{}, fail(CodeMalformed, ErrMalformed, "the token is empty")
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return Envelope{}, fail(CodeMalformed, ErrMalformed, "the token is not base64url")
	}
	return ParseEnvelope(raw)
}

// cloneScopes returns an independent copy of scopes.
func cloneScopes(scopes map[string]string) map[string]string {
	if scopes == nil {
		return nil
	}
	out := make(map[string]string, len(scopes))
	for key, value := range scopes {
		out[key] = value
	}
	return out
}

// canonicalScopes returns a compact, sorted scope map. encoding/json sorts map
// keys, so this is deterministic for signing and verification.
func canonicalScopes(scopes map[string]string) map[string]string {
	if len(scopes) == 0 {
		return map[string]string{}
	}
	return cloneScopes(scopes)
}
