package modelkind

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"sort"
	"strings"
)

// SchemaVersion is the only model-document version this package accepts. The v1
// document (providers[].modelIds + modelRules) is a different shape with no
// explicit kind; it is refused rather than up-converted. Alpha zero-compat: a
// deployment rebuilds its configuration, there is no migration shim.
const SchemaVersion = 2

// Document is the v2 model document: provider wire/auth facts and model
// kind/capability facts, separated so one provider can serve several kinds.
type Document struct {
	SchemaVersion int        `json:"schemaVersion"`
	Providers     []Provider `json:"providers"`
	Models        []Model    `json:"models"`
}

// Provider is one provider entry. It answers how to reach each kind (wire) and
// how to authenticate (access); it deliberately carries no model capabilities.
type Provider struct {
	ID           string               `json:"id"`
	Name         string               `json:"name,omitempty"`
	Access       Access               `json:"access"`
	Wire         map[Kind]Wire        `json:"wire"`
	Capabilities ProviderCapabilities `json:"capabilities,omitempty"`
}

// Model is one model entry. Its kind decides which capability structure and
// which session surface apply; its parameters are the provider-specific request
// knobs, never a second credential store.
type Model struct {
	ID           string         `json:"id"`
	ProviderID   string         `json:"providerId"`
	Name         string         `json:"name,omitempty"`
	Kind         Kind           `json:"kind"`
	Enabled      *bool          `json:"enabled,omitempty"`
	Capabilities Capabilities   `json:"capabilities"`
	Parameters   map[string]any `json:"parameters,omitempty"`
}

// Validate checks one provider's own fields.
func (p Provider) Validate() error {
	if err := validateIdentifier(p.ID, "id"); err != nil {
		return err
	}
	if p.Name != "" && strings.ContainsAny(p.Name, "\r\n") {
		return errors.New("name must not contain line breaks")
	}
	if err := validateAccess(p.Access); err != nil {
		return err
	}
	if len(p.Wire) == 0 {
		return errors.New("wire must declare at least one kind")
	}
	keys := make([]string, 0, len(p.Wire))
	for kind := range p.Wire {
		keys = append(keys, string(kind))
	}
	sort.Strings(keys)
	for _, raw := range keys {
		kind := Kind(raw)
		if !kind.Valid() {
			return fmt.Errorf("wire key %q is not a model kind (want %s)", raw, strings.Join(KindTokens(), "|"))
		}
		if err := validateWire(kind, p.Wire[kind]); err != nil {
			return fmt.Errorf("wire.%s: %w", raw, err)
		}
	}
	if p.Capabilities.Decision != nil {
		if _, ok := p.Wire[KindDecision]; !ok {
			return errors.New("capabilities.decision requires a decision wire")
		}
		adapter := strings.TrimSpace(p.Capabilities.Decision.Adapter)
		if adapter != "" && !tokenPattern.MatchString(adapter) {
			return fmt.Errorf("capabilities.decision.adapter %q must be a lowercase token", adapter)
		}
		if version := strings.TrimSpace(p.Capabilities.Decision.ProtocolVersion); version != "" && strings.ContainsAny(version, " \t\r\n") {
			return errors.New("capabilities.decision.protocolVersion must not contain whitespace")
		}
	}
	return nil
}

// Validate checks one model's own fields (provider coherence is checked by
// Document.Validate, which can see the provider set).
func (m Model) Validate() error {
	if err := validateIdentifier(m.ID, "id"); err != nil {
		return err
	}
	if err := validateIdentifier(m.ProviderID, "providerId"); err != nil {
		return err
	}
	if !m.Kind.Valid() {
		return fmt.Errorf("kind %q is not a model kind (want %s)", m.Kind, strings.Join(KindTokens(), "|"))
	}
	// The schema's kind enum matches the token exactly; accepting " text "
	// here would let the server take a document the editor refuses.
	if string(m.Kind) != strings.TrimSpace(string(m.Kind)) {
		return fmt.Errorf("kind %q must not have surrounding whitespace", m.Kind)
	}
	if m.Capabilities == nil {
		return errors.New("capabilities is required")
	}
	if m.Capabilities.Kind() != m.Kind {
		return fmt.Errorf("capabilities are for kind %q but the model declares %q", m.Capabilities.Kind(), m.Kind)
	}
	if err := m.Capabilities.Validate(); err != nil {
		return err
	}
	return validateParameters(m.Parameters)
}

// Validate checks the whole document: the schema version and required
// top-level arrays, each provider and model, then every model's provider/wire
// reference and identity uniqueness.
//
// The version check is here, not only in LoadDocument, because Document is an
// exported type: a caller that builds one by hand must not be able to hand a
// v1-shaped or empty document to a consumer that trusts Validate.
func (d Document) Validate() error {
	if d.SchemaVersion != SchemaVersion {
		return fmt.Errorf("schemaVersion %d is not supported (want %d)", d.SchemaVersion, SchemaVersion)
	}
	if d.Providers == nil {
		return errors.New("providers is required (write [] for an empty provider set)")
	}
	if d.Models == nil {
		return errors.New("models is required (write [] for an empty model set)")
	}
	if len(d.Providers) > maxProviderEntries {
		return fmt.Errorf("providers has %d entries (at most %d)", len(d.Providers), maxProviderEntries)
	}
	if len(d.Models) > maxModelEntries {
		return fmt.Errorf("models has %d entries (at most %d)", len(d.Models), maxModelEntries)
	}
	providers := make(map[string]Provider, len(d.Providers))
	for i, provider := range d.Providers {
		if err := provider.Validate(); err != nil {
			return fmt.Errorf("providers[%d]: %w", i, err)
		}
		if _, duplicate := providers[provider.ID]; duplicate {
			return fmt.Errorf("providers[%d].id %q is duplicated", i, provider.ID)
		}
		providers[provider.ID] = provider
	}
	models := make(map[string]struct{}, len(d.Models))
	for i, model := range d.Models {
		if err := model.Validate(); err != nil {
			return fmt.Errorf("models[%d]: %w", i, err)
		}
		provider, ok := providers[model.ProviderID]
		if !ok {
			return fmt.Errorf("models[%d].providerId %q does not match any provider", i, model.ProviderID)
		}
		if _, ok := provider.Wire[model.Kind]; !ok {
			return fmt.Errorf("models[%d].kind %q has no wire on provider %q", i, model.Kind, model.ProviderID)
		}
		key := model.ProviderID + "\x00" + model.ID
		if _, duplicate := models[key]; duplicate {
			return fmt.Errorf("models[%d] providerId %q modelId %q is duplicated", i, model.ProviderID, model.ID)
		}
		models[key] = struct{}{}
	}
	return nil
}

// documentWire is the strict top-level envelope. Providers and models stay raw
// so each entry can be decoded against its own kind; both are pointers so
// "absent" is distinguishable from an explicitly empty array (the published
// schema requires both keys).
type documentWire struct {
	SchemaVersion *int               `json:"schemaVersion"`
	Providers     *[]json.RawMessage `json:"providers"`
	Models        *[]json.RawMessage `json:"models"`
}

type providerWire struct {
	ID           string               `json:"id"`
	Name         string               `json:"name,omitempty"`
	Access       Access               `json:"access"`
	Wire         map[Kind]Wire        `json:"wire"`
	Capabilities ProviderCapabilities `json:"capabilities,omitempty"`
}

type modelWire struct {
	ID           string          `json:"id"`
	ProviderID   string          `json:"providerId"`
	Name         string          `json:"name,omitempty"`
	Kind         string          `json:"kind"`
	Enabled      *bool           `json:"enabled,omitempty"`
	Capabilities json.RawMessage `json:"capabilities"`
	Parameters   map[string]any  `json:"parameters,omitempty"`
}

// maxProviderEntries and maxModelEntries mirror the published schema's
// maxItems, so the decoder refuses a document the schema would refuse.
const (
	maxProviderEntries = 4096
	maxModelEntries    = 8192
)

// v1TopLevelKeys are the top-level keys of the schemaVersion 1 document. Their
// presence marks a v1 document even when schemaVersion is absent, so the
// operator always sees the rebuild instruction rather than a generic
// "schemaVersion is required".
var v1TopLevelKeys = []string{"modelRules", "modelApiRules", "siteRules", "providerModelRules", "selection"}

// LoadDocument parses and validates a v2 model document. A v1 document is
// rejected with a readable rebuild instruction; there is no compatibility path.
//
// The version is read before the strict envelope decode: a real v1 document
// (providers[].modelIds + modelRules) would otherwise fail strict decoding with
// `unknown field "modelRules"`, and the version-specific rebuild instruction
// would be unreachable.
func LoadDocument(raw []byte) (*Document, error) {
	normalized, err := normalizeJSONForms(raw)
	if err != nil {
		return nil, fmt.Errorf("model document: %w", err)
	}
	version, v1Shape, err := probeSchemaVersion(normalized)
	if err != nil {
		return nil, fmt.Errorf("model document: %w", err)
	}
	switch {
	case v1Shape:
		return nil, errSchemaVersionOne
	case version == nil:
		return nil, errors.New("model document: schemaVersion is required (want 2)")
	case *version == SchemaVersion:
	case *version == 1:
		return nil, errSchemaVersionOne
	default:
		return nil, fmt.Errorf("model document: schemaVersion %d is not supported (want 2)", *version)
	}

	var envelope documentWire
	if err := decodeStrict(normalized, &envelope); err != nil {
		return nil, fmt.Errorf("model document: %w", err)
	}
	if envelope.Providers == nil {
		return nil, errors.New("model document: providers is required (write [] for an empty provider set)")
	}
	if envelope.Models == nil {
		return nil, errors.New("model document: models is required (write [] for an empty model set)")
	}

	doc := &Document{
		SchemaVersion: SchemaVersion,
		Providers:     make([]Provider, 0, len(*envelope.Providers)),
		Models:        make([]Model, 0, len(*envelope.Models)),
	}
	for i, rawProvider := range *envelope.Providers {
		var wire providerWire
		if err := decodeStrict(rawProvider, &wire); err != nil {
			return nil, fmt.Errorf("providers[%d]: %w", i, err)
		}
		provider := Provider{
			ID:           wire.ID,
			Name:         strings.TrimSpace(wire.Name),
			Access:       wire.Access,
			Wire:         wire.Wire,
			Capabilities: wire.Capabilities,
		}
		doc.Providers = append(doc.Providers, provider)
	}
	for i, rawModel := range *envelope.Models {
		var wire modelWire
		if err := decodeStrict(rawModel, &wire); err != nil {
			return nil, fmt.Errorf("models[%d]: %w", i, err)
		}
		// The schema's kind enum matches the token exactly, so a padded kind
		// must be refused here too. ParseKind trims by design (a hand-built
		// Kind is compared trimmed), so the raw wire value is checked first.
		if trimmed := strings.TrimSpace(wire.Kind); wire.Kind != trimmed {
			return nil, fmt.Errorf("models[%d]: kind %q must not have surrounding whitespace", i, wire.Kind)
		}
		kind, err := ParseKind(wire.Kind)
		if err != nil {
			return nil, fmt.Errorf("models[%d]: %w", i, err)
		}
		caps, err := decodeCapabilities(kind, wire.Capabilities)
		if err != nil {
			return nil, fmt.Errorf("models[%d].capabilities: %w", i, err)
		}
		doc.Models = append(doc.Models, Model{
			ID:           wire.ID,
			ProviderID:   wire.ProviderID,
			Name:         strings.TrimSpace(wire.Name),
			Kind:         kind,
			Enabled:      wire.Enabled,
			Capabilities: caps,
			Parameters:   wire.Parameters,
		})
	}
	if err := doc.Validate(); err != nil {
		return nil, fmt.Errorf("model document: %w", err)
	}
	return doc, nil
}

// errSchemaVersionOne is the one rebuild instruction a v1 document gets. It is
// a single value so both the version probe and the strict switch return the
// same text.
var errSchemaVersionOne = errors.New("model document: schemaVersion 1 is not supported: rebuild the configuration in the schemaVersion 2 model document (providers[].wire + models[].kind/capabilities); no migration shim")

// probeSchemaVersion reads schemaVersion permissively, before the strict
// envelope decode. It reports the parsed version (nil when absent) and whether
// the document carries v1 top-level keys, which decide the rebuild instruction
// even for a v1 document that forgot schemaVersion.
func probeSchemaVersion(raw []byte) (*int, bool, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, false, errors.New("must not be empty")
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return nil, false, err
	}
	if top == nil {
		return nil, false, errors.New("must be a JSON object, not null")
	}
	var version *int
	if rawVersion, ok := top["schemaVersion"]; ok {
		var parsed int
		if err := json.Unmarshal(rawVersion, &parsed); err != nil {
			return nil, false, fmt.Errorf("schemaVersion must be the integer %d: %w", SchemaVersion, err)
		}
		version = &parsed
	}
	if version != nil {
		return version, false, nil
	}
	// No explicit version: if any top-level key belongs to the v1 document the
	// answer is the rebuild instruction, otherwise the generic required message.
	for _, key := range v1TopLevelKeys {
		if _, ok := top[key]; ok {
			return nil, true, nil
		}
	}
	return nil, false, nil
}

// decodeStrict decodes one JSON value with unknown fields refused and trailing
// content rejected. Error text names the offending field.
func decodeStrict(raw []byte, dst any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return errors.New("must not be empty")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return errors.New("unexpected trailing JSON value")
		}
		return err
	}
	return nil
}

// normalizeJSONForms rewrites the two numeric spellings the published schema
// accepts (an integral float and an exponent form: 2.0, 2e0, 1e6) into the
// integer literal the Go decoder requires. encoding/json cannot unmarshal
// "4.0" into an int, so without this pass the schema would accept a document
// whose integer fields the decoder refuses — the exact inverse of the
// "editor saves what the server accepts" contract.
//
// Only numbers are touched, and only when they are mathematically integral:
// 4.0/1e6 become integers, while 2.5 and 1e-3 keep their spelling and therefore
// still fail the decoder (the schema rejects them as non-integers too). The
// rewrite is byte-preserving for everything else, so error messages and field
// paths are unchanged.
func normalizeJSONForms(raw []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var document any
	if err := dec.Decode(&document); err != nil {
		return nil, err
	}
	if _, ok := document.(map[string]any); !ok {
		return nil, errors.New("must be a JSON object, not null")
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return nil, errors.New("unexpected trailing JSON value")
		}
		return nil, err
	}
	return marshalCanonicalJSON(document)
}

// marshalCanonicalJSON re-encodes a decoded JSON value, replacing integral
// json.Number spellings with integer literals and refusing explicit nulls
// outside the opaque parameters subtree. Object keys keep their order because
// encoding/json sorts map keys, which is irrelevant to both halves of the
// contract (neither depends on key order).
//
// parameters is passed through untouched: it is opaque per-model data, so a
// null inside it is legal value content, not a missing member. The schema
// likewise only constrains its property names.
func marshalCanonicalJSON(value any) ([]byte, error) {
	return marshalCanonicalValue(value, false)
}

func marshalCanonicalValue(value any, opaque bool) ([]byte, error) {
	switch typed := value.(type) {
	case map[string]any:
		var out bytes.Buffer
		out.WriteByte('{')
		first := true
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if !first {
				out.WriteByte(',')
			}
			first = false
			encodedKey, err := json.Marshal(key)
			if err != nil {
				return nil, err
			}
			out.Write(encodedKey)
			out.WriteByte(':')
			childOpaque := opaque
			if key == "parameters" {
				// parameters is opaque *inside*: its members are free-form
				// model knobs. The field itself is still a declared member the
				// schema types as an object, so a null parameters is refused
				// like any other null; a null nested under it is value content.
				if typed[key] == nil {
					return nil, errors.New("parameters is required to be an object, not null")
				}
				childOpaque = true
			}
			encodedValue, err := marshalCanonicalValue(typed[key], childOpaque)
			if err != nil {
				return nil, err
			}
			out.Write(encodedValue)
		}
		out.WriteByte('}')
		return out.Bytes(), nil
	case []any:
		var out bytes.Buffer
		out.WriteByte('[')
		for i, item := range typed {
			if i > 0 {
				out.WriteByte(',')
			}
			encoded, err := marshalCanonicalValue(item, opaque)
			if err != nil {
				return nil, err
			}
			out.Write(encoded)
		}
		out.WriteByte(']')
		return out.Bytes(), nil
	case nil:
		if opaque {
			return []byte("null"), nil
		}
		// The published schema types every declared member, so an explicit
		// null is schema-invalid wherever it can appear outside parameters.
		// Refusing it here too keeps the two halves in step instead of letting
		// the server accept a document the editor refuses.
		return nil, errors.New("explicit null is not allowed: omit the field or write a value")
	case json.Number:
		if opaque {
			// parameters is opaque value content: the schema only constrains
			// its property names, and the decoder stores the numbers it was
			// given. Rewriting 1.0 to 1 here would reinterpret data the
			// document declared opaque, so the spelling is preserved.
			return []byte(typed.String()), nil
		}
		if integer, ok := integralLiteral(typed); ok {
			return []byte(integer), nil
		}
		return []byte(typed.String()), nil
	default:
		return json.Marshal(typed)
	}
}

// integralLiteral reports whether a JSON number literal is mathematically an
// integer and returns its canonical decimal spelling. big.Rat parses the
// literal exactly, so 2.0 and 2e0 are integral while 2.5 and 1e-3 are not.
func integralLiteral(number json.Number) (string, bool) {
	rational, ok := new(big.Rat).SetString(number.String())
	if !ok || !rational.IsInt() {
		return "", false
	}
	return rational.Num().String(), true
}

// credentialParameterKeys are parameter names that would smuggle a credential
// into the model document. They are refused regardless of letter case, and
// they mirror the published schema's parameters name pattern one-for-one.
var credentialParameterKeys = map[string]struct{}{
	"apikey": {}, "api_key": {}, "api-key": {}, "credential": {}, "credentials": {},
	"authorization": {}, "x-api-key": {}, "x-goog-api-key": {},
}

func validateParameters(parameters map[string]any) error {
	for key := range parameters {
		if _, forbidden := credentialParameterKeys[strings.ToLower(key)]; forbidden {
			return fmt.Errorf("parameters[%q] must not carry a credential; use provider access", key)
		}
	}
	return nil
}
