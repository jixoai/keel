package plugincontext

import (
	"bytes"
	"encoding/json"
	"sort"
)

// Model-supplied metadata. The model may not put protocol metadata in tool
// arguments at all: `_meta` belongs to the host, and accepting it would let a
// prompt inject a second (forged) envelope that a sloppy sidecar might read.
var protocolMetaKeys = map[string]bool{
	"_meta":           true,
	"keel.invocation": true,
	"keelInvocation":  true,
	"keel_invocation": true,
}

// Caller-identity keys. They are stripped from tool arguments before dispatch:
// the sidecar's identity comes only from the envelope, never from a model-chosen
// argument. Domain code that needs another session/account passes a differently
// named target (`targetSessionId`, ...) and authorizes it in its own ACL.
var callerIdentityKeys = map[string]bool{
	"tenantId": true, "tenant_id": true,
	"botId": true, "bot_id": true,
	"accountId": true, "account_id": true,
	"sessionId": true, "session_id": true,
	"principalId": true, "principal_id": true,
	"runId": true, "run_id": true,
	"toolCallId": true, "tool_call_id": true,
	"requestId": true, "request_id": true,
}

// MaxArgumentDepth bounds the recursive protocol-key scan. Deeper structures
// are not scanned (a tool schema that nests 8 levels of objects is not a
// plausible identity channel), and the top-level strip still applies.
const MaxArgumentDepth = 8

// SanitizeArguments removes caller identity from model tool arguments and
// refuses protocol metadata. It returns the arguments to send to the sidecar,
// the identity keys it stripped (sorted, for audit) and a typed error when the
// model tried to supply `_meta`/`keel.invocation` at any depth.
//
// When nothing is stripped the original bytes are returned unchanged, so an
// untouched call keeps its exact wire representation.
func SanitizeArguments(args json.RawMessage) (json.RawMessage, []string, error) {
	if len(args) == 0 {
		return args, nil, nil
	}
	trimmed := bytes.TrimSpace(args)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return args, nil, nil
	}
	if trimmed[0] != '{' {
		return nil, nil, fail(CodeMalformed, ErrMalformed, "tool arguments must be a JSON object")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &fields); err != nil {
		return nil, nil, fail(CodeMalformed, ErrMalformed, "tool arguments are not valid JSON: %v", err)
	}
	if fields == nil {
		fields = map[string]json.RawMessage{}
	}
	for name, value := range fields {
		if protocolMetaKeys[name] {
			return nil, nil, fail(CodeModelMeta, ErrModelMeta,
				"tool arguments must not carry protocol metadata (%q)", name)
		}
		if hasProtocolKey(value, 1) {
			return nil, nil, fail(CodeModelMeta, ErrModelMeta,
				"tool arguments must not carry protocol metadata nested under %q", name)
		}
	}
	stripped := make([]string, 0, 4)
	for name := range fields {
		if callerIdentityKeys[name] {
			delete(fields, name)
			stripped = append(stripped, name)
		}
	}
	if len(stripped) == 0 {
		return args, nil, nil
	}
	sort.Strings(stripped)
	clean, err := json.Marshal(fields)
	if err != nil {
		return nil, nil, fail(CodeMalformed, ErrMalformed, "encode sanitized arguments: %v", err)
	}
	return clean, stripped, nil
}

// hasProtocolKey scans an arbitrary JSON value for a protocol metadata key at
// any object depth.
func hasProtocolKey(raw json.RawMessage, depth int) bool {
	if depth > MaxArgumentDepth {
		return false
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return false
	}
	switch trimmed[0] {
	case '{':
		var object map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &object); err != nil {
			return false
		}
		for name, value := range object {
			if protocolMetaKeys[name] {
				return true
			}
			if hasProtocolKey(value, depth+1) {
				return true
			}
		}
	case '[':
		var array []json.RawMessage
		if err := json.Unmarshal(trimmed, &array); err != nil {
			return false
		}
		for _, value := range array {
			if hasProtocolKey(value, depth+1) {
				return true
			}
		}
	}
	return false
}
