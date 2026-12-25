package plugincontext

import (
	"bytes"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
)

// Model-supplied metadata. The model may not put protocol metadata in tool
// arguments at all: `_meta` belongs to the host, and accepting it would let a
// prompt inject a second (forged) envelope that a sloppy sidecar might read.
//
// Only the protocol spellings are reserved. `_meta` is matched case-insensitively
// (Go's JSON decoder matches object members case-insensitively, so `_Meta` must
// not slip past), while the envelope member `keel.invocation` accepts `_`/`-`/`.`
// separators. A bare `meta` is NOT protocol metadata: tool schemas commonly use
// it, and treating it as reserved would reject legitimate inputs and silently
// strip legitimate result fields.
func IsProtocolMetaKey(name string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(name))
	if trimmed == "_meta" {
		return true
	}
	normalized := strings.NewReplacer("_", "", "-", "", ".", "").Replace(trimmed)
	return normalized == "keelinvocation"
}

// Caller-identity keys. They are stripped from tool arguments at every object
// depth before dispatch: the sidecar's identity comes only from the envelope,
// never from a model-chosen argument. Domain code that needs another
// session/account passes a differently named target (`targetSessionId`, ...) and
// authorizes it in its own ACL.
func isCallerIdentityKey(name string) bool {
	normalized := strings.ToLower(strings.TrimSpace(name))
	normalized = strings.NewReplacer("_", "", "-", "", ".", "").Replace(normalized)
	switch normalized {
	case "tenantid", "botid", "accountid", "sessionid", "principalid",
		"runid", "toolcallid", "requestid", "calleraccountid", "callerbotid":
		return true
	default:
		return false
	}
}

// MaxArgumentDepth bounds recursion. A deeper structure fails closed instead of
// being passed through unscanned; 32 levels is far beyond any real tool schema.
const MaxArgumentDepth = 32

// SanitizeArguments removes caller identity from model tool arguments at every
// object depth and refuses protocol metadata. It returns the arguments to send
// to the sidecar, the identity paths it stripped (sorted, for audit) and a typed
// error when the model tried to supply `_meta`/`keel.invocation` at any depth or
// nested a structure deeper than MaxArgumentDepth.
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
	cleanFields, changed, stripped, err := sanitizeObject(fields, 1, "")
	if err != nil {
		sort.Strings(stripped)
		return nil, stripped, err
	}
	if !changed {
		return args, nil, nil
	}
	sort.Strings(stripped)
	clean, marshalErr := json.Marshal(cleanFields)
	if marshalErr != nil {
		return nil, stripped, fail(CodeMalformed, ErrMalformed, "encode sanitized arguments: %v", marshalErr)
	}
	return clean, stripped, nil
}

// sanitizeObject walks one JSON object. path is the dotted location used in the
// stripped-key audit list; depth is the object's nesting level (the top-level
// arguments object is depth 1).
func sanitizeObject(fields map[string]json.RawMessage, depth int, path string) (map[string]json.RawMessage, bool, []string, error) {
	if depth > MaxArgumentDepth {
		return nil, false, nil, fail(CodeMalformed, ErrMalformed,
			"tool arguments exceed the maximum nesting depth (%d)", MaxArgumentDepth)
	}
	changed := false
	stripped := make([]string, 0, 4)
	for name, value := range fields {
		childPath := name
		if path != "" {
			childPath = path + "." + name
		}
		if IsProtocolMetaKey(name) {
			return nil, false, stripped, fail(CodeModelMeta, ErrModelMeta,
				"tool arguments must not carry protocol metadata (%q)", childPath)
		}
		if isCallerIdentityKey(name) {
			delete(fields, name)
			stripped = append(stripped, childPath)
			changed = true
			continue
		}
		clean, childChanged, childStripped, err := sanitizeValue(value, depth+1, childPath)
		if err != nil {
			return nil, false, append(stripped, childStripped...), err
		}
		stripped = append(stripped, childStripped...)
		if childChanged {
			fields[name] = clean
			changed = true
		}
	}
	return fields, changed, stripped, nil
}

// sanitizeValue walks one JSON value. Scalars pass through; objects and arrays
// are scanned (and identity keys removed) recursively.
func sanitizeValue(raw json.RawMessage, depth int, path string) (json.RawMessage, bool, []string, error) {
	if depth > MaxArgumentDepth {
		return nil, false, nil, fail(CodeMalformed, ErrMalformed,
			"tool arguments exceed the maximum nesting depth (%d)", MaxArgumentDepth)
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return raw, false, nil, nil
	}
	switch trimmed[0] {
	case '{':
		var object map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &object); err != nil || object == nil {
			return raw, false, nil, nil
		}
		clean, changed, stripped, err := sanitizeObject(object, depth, path)
		if err != nil {
			return nil, false, stripped, err
		}
		if !changed {
			return raw, false, nil, nil
		}
		encoded, marshalErr := json.Marshal(clean)
		if marshalErr != nil {
			return nil, false, stripped, fail(CodeMalformed, ErrMalformed,
				"encode sanitized arguments at %q: %v", path, marshalErr)
		}
		return encoded, true, stripped, nil
	case '[':
		var array []json.RawMessage
		if err := json.Unmarshal(trimmed, &array); err != nil || array == nil {
			return raw, false, nil, nil
		}
		changed := false
		stripped := make([]string, 0, 2)
		for index, value := range array {
			clean, childChanged, childStripped, err := sanitizeValue(value, depth+1, path+"["+strconv.Itoa(index)+"]")
			if err != nil {
				return nil, false, append(stripped, childStripped...), err
			}
			stripped = append(stripped, childStripped...)
			if childChanged {
				array[index] = clean
				changed = true
			}
		}
		if !changed {
			return raw, false, nil, nil
		}
		encoded, marshalErr := json.Marshal(array)
		if marshalErr != nil {
			return nil, false, stripped, fail(CodeMalformed, ErrMalformed,
				"encode sanitized arguments at %q: %v", path, marshalErr)
		}
		return encoded, true, stripped, nil
	default:
		return raw, false, nil, nil
	}
}
