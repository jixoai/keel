package pluginpkg

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// ProductMetadata is opaque product-owned display metadata carried by a
// plugin manifest. The key is a product namespace (`<reverse-domain>/<name>`);
// the value is an arbitrary JSON-compatible document. Keel never interprets
// the inner shape: it only validates the namespace, size and JSON compatibility
// so the value can be returned verbatim by the plugin API.
type ProductMetadata map[string]json.RawMessage

// Limits for one metadata map. They are deliberately conservative: metadata is
// returned by list endpoints and is never used for scheduling or execution.
const (
	MaxProductNamespaces       = 128
	MaxProductNamespaceBytes   = 128
	MaxProductMetadataValue    = 16 * 1024
	MaxProductMetadataTotal    = 64 * 1024
	MaxProductMetadataDepth    = 8
	maxProductMetadataPairSize = 2 * 1024 * 1024 // parser guard before limits run
)

// productNamespacePattern is `<reverse-domain>/<name>`: lowercase ASCII domain
// labels separated by dots (at least one dot, no leading/trailing hyphen), and
// a lowercase name using letters/digits/dot/underscore/hyphen.
var productNamespacePattern = regexp.MustCompile(
	`^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)+/[a-z0-9][a-z0-9._-]*$`)

// UnmarshalYAML converts the YAML mapping to canonical JSON values. It rejects
// YAML-only scalar types (timestamps, binary, custom tags), aliases and
// duplicate keys: those either have no JSON representation or would make the
// same document mean different things to different readers.
func (m *ProductMetadata) UnmarshalYAML(node *yaml.Node) error {
	if node != nil && node.Kind == yaml.ScalarNode && node.Tag == "!!null" {
		*m = nil
		return nil
	}
	if node == nil || node.Kind != yaml.MappingNode {
		return fmt.Errorf("metadata must be a mapping of product namespace to JSON value")
	}
	out := make(ProductMetadata, len(node.Content)/2)
	seen := make(map[string]struct{}, len(node.Content)/2)
	for i := 0; i+1 < len(node.Content); i += 2 {
		keyNode := node.Content[i]
		valueNode := node.Content[i+1]
		if keyNode.Kind != yaml.ScalarNode || keyNode.Tag != "!!str" {
			return fmt.Errorf("metadata: namespace keys must be strings")
		}
		key := keyNode.Value
		if _, exists := seen[key]; exists {
			return fmt.Errorf("%s: duplicate namespace", MetadataFieldName(key))
		}
		seen[key] = struct{}{}
		value, err := yamlToJSONValue(valueNode, 1)
		if err != nil {
			return fmt.Errorf("%s: %w", MetadataFieldName(key), err)
		}
		canonical, err := canonicalJSON(value)
		if err != nil {
			return fmt.Errorf("%s: %w", MetadataFieldName(key), err)
		}
		out[key] = canonical
	}
	*m = out
	return nil
}

// MarshalJSON emits the namespaces as a JSON object with the stored raw
// values. encoding/json sorts object keys, so the rendered object is stable.
func (m ProductMetadata) MarshalJSON() ([]byte, error) {
	if m == nil {
		return []byte("null"), nil
	}
	return json.Marshal(map[string]json.RawMessage(m))
}

// Clone returns a deep copy; callers may render or mutate their copy without
// changing the manager's manifest.
func (m ProductMetadata) Clone() ProductMetadata {
	if m == nil {
		return nil
	}
	out := make(ProductMetadata, len(m))
	for key, value := range m {
		out[key] = append(json.RawMessage(nil), value...)
	}
	return out
}

// yamlToJSONValue converts one YAML node to a value encoding/json can render.
// depth bounds the tree; the caller validates the same bound on raw JSON coming
// from a programmatically constructed ProductMetadata.
func yamlToJSONValue(node *yaml.Node, depth int) (any, error) {
	if node == nil {
		return nil, fmt.Errorf("empty YAML node")
	}
	if depth > MaxProductMetadataDepth {
		return nil, fmt.Errorf("metadata nesting exceeds %d", MaxProductMetadataDepth)
	}
	switch node.Kind {
	case yaml.AliasNode:
		return nil, fmt.Errorf("YAML aliases are not JSON-compatible")
	case yaml.MappingNode:
		out := make(map[string]any, len(node.Content)/2)
		seen := make(map[string]struct{}, len(node.Content)/2)
		for i := 0; i+1 < len(node.Content); i += 2 {
			keyNode := node.Content[i]
			valueNode := node.Content[i+1]
			if keyNode.Kind != yaml.ScalarNode || keyNode.Tag != "!!str" {
				return nil, fmt.Errorf("mapping keys must be strings")
			}
			key := keyNode.Value
			if _, exists := seen[key]; exists {
				return nil, fmt.Errorf("duplicate key %q", key)
			}
			seen[key] = struct{}{}
			value, err := yamlToJSONValue(valueNode, depth+1)
			if err != nil {
				return nil, err
			}
			out[key] = value
		}
		return out, nil
	case yaml.SequenceNode:
		out := make([]any, 0, len(node.Content))
		for _, item := range node.Content {
			value, err := yamlToJSONValue(item, depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, value)
		}
		return out, nil
	case yaml.ScalarNode:
		switch node.Tag {
		case "!!str":
			return node.Value, nil
		case "!!null":
			return nil, nil
		case "!!bool":
			var value bool
			if err := node.Decode(&value); err != nil {
				return nil, err
			}
			return value, nil
		case "!!int":
			var value any
			if err := node.Decode(&value); err != nil {
				return nil, err
			}
			switch value.(type) {
			case int, int64, uint64:
				return value, nil
			default:
				return nil, fmt.Errorf("integer %q is not representable as JSON", node.Value)
			}
		case "!!float":
			var value float64
			if err := node.Decode(&value); err != nil {
				return nil, err
			}
			return value, nil
		default:
			return nil, fmt.Errorf("YAML tag %q is not JSON-compatible", node.Tag)
		}
	default:
		return nil, fmt.Errorf("YAML node kind %d is not JSON-compatible", node.Kind)
	}
}

func canonicalJSON(value any) (json.RawMessage, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	raw := bytes.TrimSuffix(buffer.Bytes(), []byte("\n"))
	if !json.Valid(raw) {
		return nil, fmt.Errorf("value is not valid JSON")
	}
	return json.RawMessage(append([]byte(nil), raw...)), nil
}

// Validate enforces the namespace grammar and the metadata size/depth limits.
// Inner product schemas are deliberately not validated.
func (m ProductMetadata) Validate(errs *fieldSet) {
	if len(m) == 0 {
		return
	}
	if len(m) > MaxProductNamespaces {
		errs.add("metadata", "metadata declares %d namespaces; at most %d are allowed", len(m), MaxProductNamespaces)
	}
	keys := make([]string, 0, len(m))
	total := 0
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		field := fmt.Sprintf("metadata[%q]", key)
		if len(key) > MaxProductNamespaceBytes {
			errs.add(field, "namespace is %d bytes; at most %d are allowed", len(key), MaxProductNamespaceBytes)
		} else if !productNamespacePattern.MatchString(key) {
			errs.add(field, "namespace %q must match <reverse-domain>/<name> using lowercase ASCII labels", key)
		}
		raw := m[key]
		if len(raw) == 0 || !json.Valid(raw) {
			errs.add(field, "value must be a JSON-compatible document")
			continue
		}
		if len(raw) > MaxProductMetadataValue {
			errs.add(field, "value is %d bytes; at most %d are allowed", len(raw), MaxProductMetadataValue)
		}
		if len(raw) > maxProductMetadataPairSize {
			continue
		}
		if depth, err := jsonDepth(raw); err != nil {
			errs.add(field, "%v", err)
		} else if depth > MaxProductMetadataDepth {
			errs.add(field, "value nesting depth %d exceeds %d", depth, MaxProductMetadataDepth)
		}
		total += len(key) + len(raw)
	}
	if total > MaxProductMetadataTotal {
		errs.add("metadata", "metadata is %d bytes; at most %d are allowed", total, MaxProductMetadataTotal)
	}
}

// jsonDepth returns the maximum container nesting depth of a JSON value. A
// scalar has depth 1; each enclosing object/array adds one.
func jsonDepth(raw []byte) (int, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return 0, fmt.Errorf("value is not valid JSON: %v", err)
	}
	if decoder.More() {
		return 0, fmt.Errorf("value carries trailing JSON")
	}
	var extra any
	if err := decoder.Decode(&extra); err == nil {
		return 0, fmt.Errorf("value carries more than one JSON document")
	}
	return valueDepth(value), nil
}

func valueDepth(value any) int {
	switch typed := value.(type) {
	case map[string]any:
		max := 0
		for _, child := range typed {
			if depth := valueDepth(child); depth > max {
				max = depth
			}
		}
		return max + 1
	case []any:
		max := 0
		for _, child := range typed {
			if depth := valueDepth(child); depth > max {
				max = depth
			}
		}
		return max + 1
	default:
		return 1
	}
}

// MetadataFieldNames is the deterministic field label used by API errors. It
// exists so tests and clients can refer to one namespace without constructing
// the quoted form themselves.
func MetadataFieldName(namespace string) string {
	namespace = strings.TrimSpace(namespace)
	return fmt.Sprintf("metadata[%q]", namespace)
}
