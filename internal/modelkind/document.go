package modelkind

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

// Validate checks the whole document: each provider and model, then every
// model's provider/wire reference and identity uniqueness.
func (d Document) Validate() error {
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
// so each entry can be decoded against its own kind.
type documentWire struct {
	SchemaVersion *int              `json:"schemaVersion"`
	Providers     []json.RawMessage `json:"providers"`
	Models        []json.RawMessage `json:"models"`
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

// LoadDocument parses and validates a v2 model document. A v1 document is
// rejected with a readable rebuild instruction; there is no compatibility path.
func LoadDocument(raw []byte) (*Document, error) {
	var envelope documentWire
	if err := decodeStrict(raw, &envelope); err != nil {
		return nil, fmt.Errorf("model document: %w", err)
	}
	if envelope.SchemaVersion == nil {
		return nil, errors.New("model document: schemaVersion is required (want 2)")
	}
	switch *envelope.SchemaVersion {
	case SchemaVersion:
	case 1:
		return nil, errors.New("model document: schemaVersion 1 is not supported: rebuild the configuration in the schemaVersion 2 model document (providers[].wire + models[].kind/capabilities); no migration shim")
	default:
		return nil, fmt.Errorf("model document: schemaVersion %d is not supported (want 2)", *envelope.SchemaVersion)
	}

	doc := &Document{
		SchemaVersion: SchemaVersion,
		Providers:     make([]Provider, 0, len(envelope.Providers)),
		Models:        make([]Model, 0, len(envelope.Models)),
	}
	for i, rawProvider := range envelope.Providers {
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
	for i, rawModel := range envelope.Models {
		var wire modelWire
		if err := decodeStrict(rawModel, &wire); err != nil {
			return nil, fmt.Errorf("models[%d]: %w", i, err)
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

// credentialParameterKeys are parameter names that would smuggle a credential
// into the model document. They are refused regardless of letter case.
var credentialParameterKeys = map[string]struct{}{
	"apikey": {}, "api_key": {}, "credential": {}, "credentials": {},
	"authorization": {}, "x-api-key": {},
}

func validateParameters(parameters map[string]any) error {
	for key := range parameters {
		if _, forbidden := credentialParameterKeys[strings.ToLower(key)]; forbidden {
			return fmt.Errorf("parameters[%q] must not carry a credential; use provider access", key)
		}
	}
	return nil
}
