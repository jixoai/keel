package modelcfg

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"
)

// The built-in catalog is compiled into the binary. It is the static baseline
// every tenant overlay starts from; it never contains a credential value.
//
//go:embed catalog/builtin.json
var builtinCatalogJSON []byte

// Catalog is a validated configuration document. Its contents are immutable;
// NewResolver clones before applying an overlay.
type Catalog struct {
	doc map[string]any
}

// document is the decoded, typed form of a catalog or tenant document.
type document struct {
	providers          []ProviderConfig
	modelRules         []rule
	modelAPIRules      []rule
	siteRules          []rule
	providerModelRules []rule
	selection          Selection
}

// rule is one ordered model-config rule. Which match fields are meaningful
// depends on the list it came from.
type rule struct {
	match      string
	apiType    string
	baseURL    string
	providerID string
	modelID    string
	config     map[string]any
}

// ruleDoc is the wire shape of a rule before validation.
type ruleDoc struct {
	Match      string         `json:"match,omitempty"`
	APIType    string         `json:"apiType,omitempty"`
	BaseURL    string         `json:"baseUrl,omitempty"`
	ProviderID string         `json:"providerId,omitempty"`
	ModelID    string         `json:"modelId,omitempty"`
	Config     map[string]any `json:"config"`
}

var (
	builtinOnce sync.Once
	builtinCat  *Catalog
	builtinErr  error
)

// EmbeddedBuiltin returns the built-in catalog compiled into the binary. The
// embedded document is validated once; an invalid built-in catalog is a
// programming error and panics rather than silently degrading every
// deployment.
func EmbeddedBuiltin() *Catalog {
	builtinOnce.Do(func() {
		builtinCat, builtinErr = LoadCatalog(builtinCatalogJSON)
	})
	if builtinErr != nil {
		panic("modelcfg: embedded builtin catalog: " + builtinErr.Error())
	}
	return builtinCat
}

// LoadCatalog parses and validates a catalog document. Validation is
// structural: provider identities, protocol names, URL shapes, rule shapes and
// field types. Incomplete providers are legal here and surface as issues at
// resolve time so the settings view can show them.
func LoadCatalog(raw []byte) (*Catalog, error) {
	doc, err := decodeJSONObject(raw)
	if err != nil {
		return nil, fmt.Errorf("catalog: %w", err)
	}
	if err := validateCatalogTopLevel(doc); err != nil {
		return nil, fmt.Errorf("catalog: %w", err)
	}
	if err := requireSchemaVersion(doc); err != nil {
		return nil, fmt.Errorf("catalog: %w", err)
	}
	decoded, err := decodeDocument(doc)
	if err != nil {
		return nil, fmt.Errorf("catalog: %w", err)
	}
	if err := validateCatalogRuleReferences(decoded); err != nil {
		return nil, fmt.Errorf("catalog: %w", err)
	}
	return &Catalog{doc: doc}, nil
}

// decodeJSONObject decodes a JSON object with numbers preserved as
// json.Number, rejecting trailing content.
func decodeJSONObject(raw []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return nil, err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return nil, errors.New("unexpected trailing JSON value")
		}
		return nil, err
	}
	obj, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("document must be a JSON object")
	}
	return obj, nil
}

// decodeDocument decodes and structurally validates the parts of a document
// this package owns. Unknown top-level keys are ignored here; catalog loading
// rejects them separately.
func decodeDocument(doc map[string]any) (document, error) {
	var out document
	if doc == nil {
		return out, nil
	}

	if raw, ok := doc["providers"]; ok && raw != nil {
		items, ok := raw.([]any)
		if !ok {
			return out, errors.New("providers must be an array")
		}
		seen := make(map[string]struct{}, len(items))
		for i, item := range items {
			obj, ok := item.(map[string]any)
			if !ok {
				return out, fmt.Errorf("providers[%d] must be an object", i)
			}
			provider, err := decodeProvider(obj)
			if err != nil {
				return out, fmt.Errorf("providers[%d]: %w", i, err)
			}
			if err := validateProviderConfig(provider); err != nil {
				return out, fmt.Errorf("providers[%d]: %w", i, err)
			}
			if _, duplicate := seen[provider.ID]; duplicate {
				return out, fmt.Errorf("providers[%d].id %q is duplicated", i, provider.ID)
			}
			seen[provider.ID] = struct{}{}
			out.providers = append(out.providers, provider)
		}
	}

	var err error
	if out.modelRules, err = decodeRules(doc, "modelRules", ruleKindModel); err != nil {
		return out, err
	}
	if out.modelAPIRules, err = decodeRules(doc, "modelApiRules", ruleKindModelAPI); err != nil {
		return out, err
	}
	if out.siteRules, err = decodeRules(doc, "siteRules", ruleKindSite); err != nil {
		return out, err
	}
	if out.providerModelRules, err = decodeRules(doc, "providerModelRules", ruleKindProviderModel); err != nil {
		return out, err
	}

	if raw, ok := doc["selection"]; ok && raw != nil {
		selection, err := decodeSelection(raw)
		if err != nil {
			return out, err
		}
		out.selection = selection
	}
	return out, nil
}

func decodeProvider(obj map[string]any) (ProviderConfig, error) {
	raw, err := json.Marshal(obj)
	if err != nil {
		return ProviderConfig{}, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var provider ProviderConfig
	if err := dec.Decode(&provider); err != nil {
		return ProviderConfig{}, err
	}
	return provider, nil
}

type ruleKind int

const (
	ruleKindModel ruleKind = iota
	ruleKindModelAPI
	ruleKindSite
	ruleKindProviderModel
)

func decodeRules(doc map[string]any, key string, kind ruleKind) ([]rule, error) {
	raw, ok := doc[key]
	if !ok || raw == nil {
		return nil, nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("%s must be an array", key)
	}
	out := make([]rule, 0, len(items))
	for i, item := range items {
		obj, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s[%d] must be an object", key, i)
		}
		decoded, err := decodeRule(obj)
		if err != nil {
			return nil, fmt.Errorf("%s[%d]: %w", key, i, err)
		}
		if err := validateRule(decoded, kind); err != nil {
			return nil, fmt.Errorf("%s[%d]: %w", key, i, err)
		}
		if err := validateModelConfigMap(decoded.Config); err != nil {
			return nil, fmt.Errorf("%s[%d].config: %w", key, i, err)
		}
		out = append(out, rule{
			match:      strings.TrimSpace(decoded.Match),
			apiType:    strings.TrimSpace(decoded.APIType),
			baseURL:    strings.TrimSpace(decoded.BaseURL),
			providerID: strings.TrimSpace(decoded.ProviderID),
			modelID:    strings.TrimSpace(decoded.ModelID),
			config:     decoded.Config,
		})
	}
	return out, nil
}

func decodeRule(obj map[string]any) (ruleDoc, error) {
	raw, err := json.Marshal(obj)
	if err != nil {
		return ruleDoc{}, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var decoded ruleDoc
	if err := dec.Decode(&decoded); err != nil {
		return ruleDoc{}, err
	}
	return decoded, nil
}

// ParseSelection decodes a selection fact: the "selection" field of a
// user.message payload, or a tenant document's selection. An empty or null
// payload yields the zero selection, which callers read as "no choice made".
// The fact and the document share one model vocabulary, so the two cannot drift
// apart; the input fact additionally carries the execution binding
// (botId/teamBotId), which is normalized here and never routes a model.
func ParseSelection(raw []byte) (Selection, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return Selection{}, nil
	}
	var value any
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return Selection{}, fmt.Errorf("selection: %w", err)
	}
	return decodeSelection(value)
}

// selectionKeys is the model vocabulary of a selection fact (and of a tenant
// document's selection). The fact is persisted verbatim by the kernel, so this
// vocabulary is the whole contract. providerType and surfaceKind are picker
// hints: resolution never routes on them, but they are accepted so a client can
// record which surface a demo or newly registered provider opens.
var selectionKeys = []string{"providerId", "modelId", "reasoningLevel", "providerType", "surfaceKind", "options", "nativeWebSearch"}

// selectionBindingKeys is the input-fact vocabulary: the model keys plus the
// execution binding. botId/teamBotId say *which configured Bot or TeamBot*
// answers this input; they never name a model, so the resolver reads them for
// the prompt/tool surface and nothing else. A tenant document MUST NOT carry
// them (ValidateDocumentSelectionFact uses selectionKeys alone): the deployment
// default is a model identity, and a document that pinned a Bot would make every
// session of the tenant that Bot without any session saying so.
//
// The retired agentId/teamId spellings are deliberately absent: a stored fact
// carrying them is rejected as an unknown key, never aliased.
var selectionBindingKeys = append(append([]string{}, selectionKeys...), "botId", "teamBotId")

var selectionOptionKeys = []string{"reasoningLevel"}

// SelectionScope names which vocabulary a selection payload is validated
// against. The two scopes exist so the document and the input fact cannot
// silently share a key the other must refuse.
type SelectionScope string

const (
	// SelectionScopeInput is the vocabulary of a user.message selection fact:
	// model identity plus the execution binding (botId/teamBotId).
	SelectionScopeInput SelectionScope = "input"
	// SelectionScopeDocument is the vocabulary of a tenant document's default
	// selection: model identity only.
	SelectionScopeDocument SelectionScope = "document"
)

// keys returns the key vocabulary of the scope. An unknown scope falls back to
// the narrower document vocabulary (fail closed: an unrecognized caller cannot
// widen what a stored fact may carry).
func (s SelectionScope) keys() []string {
	if s == SelectionScopeInput {
		return selectionBindingKeys
	}
	return selectionKeys
}

// ValidateSelectionFact is the strict gate for a client-supplied selection
// fact. Unlike ParseSelection it refuses unknown and duplicate keys, so a
// stored fact can never smuggle a field the resolver does not read (for
// example a baseUrl) into a session's history. The documented
// options.reasoningLevel alias is accepted alongside the flattened spelling.
// The empty and null payloads are the "no choice made" fact.
//
// It is ValidateSelectionFactIn(SelectionScopeInput); the named form keeps the
// historical call sites readable.
func ValidateSelectionFact(raw []byte) error {
	return ValidateSelectionFactIn(raw, SelectionScopeInput)
}

// ValidateSelectionFactIn is the scoped form: the input path accepts the
// execution binding, the document path refuses it (see SelectionScope).
func ValidateSelectionFactIn(raw []byte, scope SelectionScope) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	if err := checkSelectionKeys(trimmed, scope.keys()); err != nil {
		return fmt.Errorf("selection: %w", err)
	}
	_, err := ParseSelection(trimmed)
	return err
}

// checkSelectionKeys walks one JSON object level and refuses keys outside
// allowed, duplicate keys, and (for the nested "options" object, which is the
// only nested object in the vocabulary) anything outside its own vocabulary.
// Value types are left to ParseSelection.
func checkSelectionKeys(raw []byte, allowed []string) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	token, err := dec.Token()
	if err != nil {
		return err
	}
	if delim, ok := token.(json.Delim); !ok || delim != '{' {
		return errors.New("must be a JSON object")
	}
	known := make(map[string]struct{}, len(allowed))
	for _, key := range allowed {
		known[key] = struct{}{}
	}
	seen := make(map[string]struct{})
	for dec.More() {
		keyToken, err := dec.Token()
		if err != nil {
			return err
		}
		key, ok := keyToken.(string)
		if !ok {
			return errors.New("object keys must be strings")
		}
		if _, duplicate := seen[key]; duplicate {
			return fmt.Errorf("duplicate key %q", key)
		}
		seen[key] = struct{}{}
		if _, ok := known[key]; !ok {
			return fmt.Errorf("unknown key %q", key)
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return err
		}
		if key != "options" || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			continue
		}
		if err := checkSelectionKeys(value, selectionOptionKeys); err != nil {
			return fmt.Errorf("options: %w", err)
		}
	}
	_, err = dec.Token()
	return err
}

func decodeSelection(raw any) (Selection, error) {
	obj, ok := raw.(map[string]any)
	if !ok {
		return Selection{}, errors.New("selection must be an object")
	}
	wire, err := json.Marshal(obj)
	if err != nil {
		return Selection{}, err
	}
	var decoded struct {
		ProviderID      string `json:"providerId"`
		ModelID         string `json:"modelId"`
		ReasoningLevel  string `json:"reasoningLevel"`
		ProviderType    string `json:"providerType"`
		SurfaceKind     string `json:"surfaceKind"`
		BotID           string `json:"botId"`
		TeamBotID       string `json:"teamBotId"`
		NativeWebSearch *bool  `json:"nativeWebSearch"`
		Options         *struct {
			ReasoningLevel string `json:"reasoningLevel"`
		} `json:"options"`
	}
	if err := json.Unmarshal(wire, &decoded); err != nil {
		return Selection{}, fmt.Errorf("selection: %w", err)
	}
	providerType, err := normalizeSelectionToken(decoded.ProviderType, "providerType")
	if err != nil {
		return Selection{}, err
	}
	surfaceKind, err := normalizeSelectionToken(decoded.SurfaceKind, "surfaceKind")
	if err != nil {
		return Selection{}, err
	}
	selection := Selection{
		ProviderID:      strings.TrimSpace(decoded.ProviderID),
		ModelID:         strings.TrimSpace(decoded.ModelID),
		ReasoningLevel:  strings.TrimSpace(decoded.ReasoningLevel),
		ProviderType:    providerType,
		SurfaceKind:     surfaceKind,
		BotID:           strings.TrimSpace(decoded.BotID),
		TeamBotID:       strings.TrimSpace(decoded.TeamBotID),
		NativeWebSearch: decoded.NativeWebSearch,
	}
	if selection.ReasoningLevel == "" && decoded.Options != nil {
		selection.ReasoningLevel = strings.TrimSpace(decoded.Options.ReasoningLevel)
	}
	return selection, nil
}

// normalizeSelectionToken validates and normalizes one client-supplied surface
// hint. The hint is not a routing fact, but it is persisted and replayed, so a
// value that is not a token (embedded whitespace, control characters) would be
// a smuggled field rather than a UI label; it is refused instead of stored.
func normalizeSelectionToken(value, field string) (string, error) {
	if value == "" {
		return "", nil
	}
	if strings.TrimSpace(value) != value {
		return "", fmt.Errorf("%s must not have surrounding whitespace", field)
	}
	token := strings.ToLower(value)
	if !providerTypePattern.MatchString(token) {
		return "", fmt.Errorf("%s %q must be a token of letters, digits, '.', '_' or '-'", field, value)
	}
	return token, nil
}

func validateRule(decoded ruleDoc, kind ruleKind) error {
	switch kind {
	case ruleKindModel:
		if decoded.Match == "" {
			return errors.New("match is required")
		}
		if decoded.APIType != "" || decoded.BaseURL != "" || decoded.ProviderID != "" || decoded.ModelID != "" {
			return errors.New("model rule accepts only match and config")
		}
	case ruleKindModelAPI:
		if decoded.Match == "" {
			return errors.New("match is required")
		}
		if !validAPIType(decoded.APIType) {
			return fmt.Errorf("apiType %q is not supported", decoded.APIType)
		}
		if decoded.BaseURL != "" || decoded.ProviderID != "" || decoded.ModelID != "" {
			return errors.New("model API rule accepts only match, apiType and config")
		}
	case ruleKindSite:
		if decoded.Match == "" {
			return errors.New("match is required")
		}
		if decoded.BaseURL == "" {
			return errors.New("baseUrl is required")
		}
		if err := validateBaseURL(decoded.BaseURL); err != nil {
			return fmt.Errorf("baseUrl: %w", err)
		}
		if decoded.APIType != "" || decoded.ProviderID != "" || decoded.ModelID != "" {
			return errors.New("site rule accepts only match, baseUrl and config")
		}
	case ruleKindProviderModel:
		if decoded.ProviderID == "" {
			return errors.New("providerId is required")
		}
		if decoded.ModelID == "" {
			return errors.New("modelId is required")
		}
		if err := validateIdentifier(decoded.ProviderID, "providerId"); err != nil {
			return err
		}
		if err := validateIdentifier(decoded.ModelID, "modelId"); err != nil {
			return err
		}
		if decoded.Match != "" || decoded.APIType != "" || decoded.BaseURL != "" {
			return errors.New("provider model rule accepts only providerId, modelId and config")
		}
	}
	if decoded.Config == nil {
		return errors.New("config is required")
	}
	return nil
}

func validateProviderConfig(provider ProviderConfig) error {
	if err := validateIdentifier(provider.ID, "id"); err != nil {
		return err
	}
	if provider.Name != "" && strings.ContainsAny(provider.Name, "\r\n") {
		return errors.New("name must not contain line breaks")
	}
	if err := validateProviderType(provider.Type); err != nil {
		return fmt.Errorf("type: %w", err)
	}
	if err := validateTaxonomyDeclaration(provider.Taxonomy, "taxonomy"); err != nil {
		return err
	}
	if provider.API.Type != "" && !validAPIType(provider.API.Type) {
		return fmt.Errorf("api.type %q is not supported (want %s|%s|%s|%s)",
			provider.API.Type, APITypeOpenAIChatCompletions, APITypeOpenAIResponses, APITypeAnthropicMessages, APITypeDemo)
	}
	if provider.Access.Type != "" && !validAccessType(provider.Access.Type) {
		return fmt.Errorf("access.type %q is not supported (want %s|%s)",
			provider.Access.Type, AccessTypeAPIKey, AccessTypeNone)
	}
	if provider.API.BaseURL != "" {
		if err := validateBaseURL(provider.API.BaseURL); err != nil {
			return fmt.Errorf("api.baseUrl: %w", err)
		}
	}
	if !validMediaWire(provider.API.Wire) {
		return fmt.Errorf("api.wire %q is not supported (want %q or omitted)",
			provider.API.Wire, MediaWireTaskJob)
	}
	if strings.TrimSpace(provider.API.Wire) != "" && !isMediaFamily(provider.Type) {
		return fmt.Errorf("api.wire %q is only meaningful on an image or video provider; this provider is %q",
			provider.API.Wire, normalizeProviderType(provider.Type))
	}
	if err := validateHeaders(provider.API.Headers); err != nil {
		return err
	}
	if provider.Access.Env != "" && !envNamePattern.MatchString(provider.Access.Env) {
		return fmt.Errorf("access.env %q must be an environment variable name, never a credential", provider.Access.Env)
	}
	if err := validateSecretRef(provider.Access.Ref); err != nil {
		return fmt.Errorf("access.ref: %w", err)
	}
	if provider.Visibility != "" && provider.Visibility != VisibilityVisible && provider.Visibility != VisibilityHidden {
		return fmt.Errorf("visibility %q is not supported (want visible|hidden)", provider.Visibility)
	}
	if err := validateDecisionProviderConfig(provider.Decision); err != nil {
		return err
	}
	seen := make(map[string]struct{}, len(provider.ModelIDs))
	for i, modelID := range provider.ModelIDs {
		if err := validateIdentifier(modelID, fmt.Sprintf("modelIds[%d]", i)); err != nil {
			return err
		}
		if _, duplicate := seen[modelID]; duplicate {
			return fmt.Errorf("modelIds[%d] %q is duplicated", i, modelID)
		}
		seen[modelID] = struct{}{}
	}
	return nil
}

// validateDecisionProviderConfig checks the decision-family slice structurally.
// The adapter vocabulary itself belongs to internal/mediaadapter (this package
// stays a pure configuration contract): it checks the token shape, and the
// media wiring reports an unknown adapter as a provider-scoped issue. The
// binding's state/questions are opaque JSON here; the adapter owns their shape.
func validateDecisionProviderConfig(config *DecisionProviderConfig) error {
	if config == nil {
		return nil
	}
	adapter := strings.TrimSpace(config.Adapter)
	if adapter != "" && !providerTypePattern.MatchString(adapter) {
		return fmt.Errorf("decision.adapter %q must be a lowercase token", config.Adapter)
	}
	if version := strings.TrimSpace(config.ProtocolVersion); version != "" && strings.ContainsAny(version, " \t\r\n") {
		return errors.New("decision.protocolVersion must not contain whitespace")
	}
	binding := config.Binding
	if binding == nil {
		return nil
	}
	if len(binding.State) > 0 && !json.Valid(binding.State) {
		return errors.New("decision.binding.state must be valid JSON")
	}
	if len(binding.Questions) > 0 && !json.Valid(binding.Questions) {
		return errors.New("decision.binding.questions must be valid JSON")
	}
	switch strings.TrimSpace(binding.Mode) {
	case "", "shadow", "enforce":
	default:
		return fmt.Errorf("decision.binding.mode %q is not supported (want shadow|enforce)", binding.Mode)
	}
	switch strings.TrimSpace(binding.FailPolicy) {
	case "", "fail_closed", "fail_open":
	default:
		return fmt.Errorf("decision.binding.failPolicy %q is not supported (want fail_closed|fail_open)", binding.FailPolicy)
	}
	if binding.Threshold != nil && (*binding.Threshold < 0 || *binding.Threshold > 1) {
		return errors.New("decision.binding.threshold must be between 0 and 1")
	}
	return nil
}

func validateCatalogTopLevel(doc map[string]any) error {
	allowed := map[string]struct{}{
		"schemaVersion":      {},
		"providers":          {},
		"modelRules":         {},
		"modelApiRules":      {},
		"siteRules":          {},
		"providerModelRules": {},
		"selection":          {},
	}
	unknown := make([]string, 0)
	for key := range doc {
		if _, ok := allowed[key]; !ok {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return fmt.Errorf("unknown field %q", unknown[0])
	}
	return nil
}

func validateCatalogRuleReferences(doc document) error {
	providers := make(map[string]struct{}, len(doc.providers))
	for _, provider := range doc.providers {
		providers[provider.ID] = struct{}{}
	}
	for i, rule := range doc.providerModelRules {
		if _, ok := providers[rule.providerID]; !ok {
			return fmt.Errorf("providerModelRules[%d].providerId %q does not match any provider", i, rule.providerID)
		}
	}
	return nil
}

func requireSchemaVersion(doc map[string]any) error {
	raw, ok := doc["schemaVersion"]
	if !ok {
		return errors.New("schemaVersion is required")
	}
	version, ok := asInt(raw)
	if !ok || version != 1 {
		return errors.New("schemaVersion must be 1")
	}
	return nil
}

func validAPIType(apiType string) bool {
	switch apiType {
	case APITypeOpenAIChatCompletions, APITypeOpenAIResponses, APITypeAnthropicMessages, APITypeDemo:
		return true
	default:
		return false
	}
}

// validMediaWire reports whether a declared media wire token is one this
// package understands. An absent wire is the existing OpenAI-shaped behaviour
// and is valid; any other token is refused rather than guessed.
func validMediaWire(wire string) bool {
	switch strings.TrimSpace(wire) {
	case "", MediaWireTaskJob:
		return true
	default:
		return false
	}
}

// validAccessType reports whether a declared access mechanism is one this
// package can resolve. An absent type means "not declared" and is reported
// separately; both a credential reference (api-key) and the explicit
// no-credential declaration (none, used by the in-process demo provider) are
// accepted.
func validAccessType(value string) bool {
	switch strings.TrimSpace(value) {
	case AccessTypeAPIKey, AccessTypeNone:
		return true
	default:
		return false
	}
}

var (
	envNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// providerTypePattern is the provider-family token grammar. The vocabulary
	// is open (a plugin may declare "embedding"), so the shape is checked, not
	// membership: an unrecognized family resolves to the generic surface.
	providerTypePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
	// secretRefPattern is the tenant-document secret reference vocabulary of
	// internal/host/config.go, mirrored here so provider access.ref speaks the
	// host's exact language: a credential is always an indirection — ${NAME},
	// env:NAME or secret:NAME — and never a literal value. The two acceptances
	// are pinned together by TestSecretRefVocabularyMatchesHost.
	secretRefPattern = regexp.MustCompile(`^(?:\$\{[A-Za-z_][A-Za-z0-9_]{0,63}\}|(?:env|secret):[A-Za-z_][A-Za-z0-9_]{0,63})$`)
)

func validateIdentifier(value, field string) error {
	if value == "" {
		return fmt.Errorf("%s is required", field)
	}
	if strings.TrimSpace(value) != value {
		return fmt.Errorf("%s %q must not have surrounding whitespace", field, value)
	}
	for _, r := range value {
		if r <= 0x20 || r == 0x7f {
			return fmt.Errorf("%s %q must not contain whitespace or control characters", field, value)
		}
	}
	return nil
}

// validateProviderType checks the shape of a provider family token. The empty
// string is legal and means llm (the legacy default); membership is not
// checked because the family vocabulary is open and an unknown family is a
// generic surface, not a configuration error.
func validateProviderType(value string) error {
	if value == "" {
		return nil
	}
	if strings.TrimSpace(value) != value {
		return errors.New("must not have surrounding whitespace")
	}
	if !providerTypePattern.MatchString(strings.ToLower(value)) {
		return fmt.Errorf("%q must be a token of letters, digits, '.', '_' or '-'", value)
	}
	return nil
}

func validateBaseURL(raw string) error {
	if strings.TrimSpace(raw) != raw {
		return errors.New("must not have surrounding whitespace")
	}
	if strings.ContainsAny(raw, " \t\r\n") {
		return errors.New("must not contain whitespace")
	}
	parsed, err := parseURL(raw)
	if err != nil {
		return err
	}
	if !strings.EqualFold(parsed.scheme, "http") && !strings.EqualFold(parsed.scheme, "https") {
		return errors.New("must use http or https")
	}
	if parsed.host == "" {
		return errors.New("must include a host")
	}
	if parsed.hasUser {
		return errors.New("must not embed credentials; use access")
	}
	return nil
}

// validateSecretRef accepts only the host's reference shapes. A literal
// credential — including an "sk-"-style token, a bare word, or a "Bearer …"
// header value — is rejected, so no credential can be persisted in a provider
// document. The empty string is "no reference declared" and is left to the
// caller's completeness check; a blank-but-present value is an error exactly as
// it is in the host.
func validateSecretRef(ref string) error {
	value := strings.TrimSpace(ref)
	if value == "" {
		if ref == "" {
			return nil
		}
		return errors.New("secret reference is required")
	}
	if !secretRefPattern.MatchString(value) {
		return errors.New("must be a secret reference (${NAME}, env:NAME, or secret:NAME); literal secrets are not allowed")
	}
	return nil
}

// ParseSecretRef splits a secret reference into the variable name it names. ok
// is false for anything that is not a reference shape (including the empty
// string); callers must fail closed on !ok. ${NAME}, env:NAME and secret:NAME
// all name one lookup entry — resolution goes through the caller's lookup
// function, exactly like access.env, so the two cannot drift into different
// credential sources.
func ParseSecretRef(ref string) (string, bool) {
	value := strings.TrimSpace(ref)
	if !secretRefPattern.MatchString(value) {
		return "", false
	}
	switch {
	case strings.HasPrefix(value, "${"):
		return value[2 : len(value)-1], true
	case strings.HasPrefix(value, "env:"):
		return strings.TrimPrefix(value, "env:"), true
	default:
		return strings.TrimPrefix(value, "secret:"), true
	}
}

func validateHeaders(headers map[string]string) error {
	for name, value := range headers {
		if strings.TrimSpace(name) == "" {
			return errors.New("api.headers contains an empty header name")
		}
		if strings.ContainsAny(name, " \t\r\n:") {
			return fmt.Errorf("api.headers name %q is invalid", name)
		}
		if strings.ContainsAny(value, "\r\n") {
			return fmt.Errorf("api.headers[%q] must not contain line breaks", name)
		}
		switch strings.ToLower(name) {
		case "authorization", "proxy-authorization", "x-api-key", "api-key", "x-goog-api-key":
			if strings.TrimSpace(value) != "" {
				return fmt.Errorf("api.headers[%q] must not carry a credential; use access", name)
			}
		}
	}
	return nil
}

// validateModelConfigMap validates the types and value domains of a sparse
// model config. Presence is not required: absent and null fields are legal
// because a rule may only touch a subset of the model config.
func validateModelConfigMap(config map[string]any) error {
	if config == nil {
		return errors.New("config must be an object")
	}
	if err := rejectUnknownKeys(config, "enabled", "providerType", "properties", "options", "pricing", "taxonomy"); err != nil {
		return err
	}
	if value, ok := config["providerType"]; ok && value != nil {
		family, ok := value.(string)
		if !ok {
			return errors.New("providerType must be a string or null")
		}
		if err := validateProviderType(family); err != nil {
			return fmt.Errorf("providerType: %w", err)
		}
	}
	if value, ok := config["taxonomy"]; ok && value != nil {
		declaration, err := decodeTaxonomyDeclarationMap(value)
		if err != nil {
			return fmt.Errorf("taxonomy: %w", err)
		}
		if err := validateTaxonomyDeclaration(declaration, "taxonomy"); err != nil {
			return err
		}
	}
	if value, ok := config["enabled"]; ok && value != nil {
		if _, ok := value.(bool); !ok {
			return errors.New("enabled must be a boolean or null")
		}
	}
	if value, ok := config["properties"]; ok && value != nil {
		properties, ok := value.(map[string]any)
		if !ok {
			return errors.New("properties must be an object or null")
		}
		if err := validatePropertiesMap(properties); err != nil {
			return fmt.Errorf("properties: %w", err)
		}
	}
	if value, ok := config["options"]; ok && value != nil {
		options, ok := value.(map[string]any)
		if !ok {
			return errors.New("options must be an object or null")
		}
		if err := validateOptionsMap(options); err != nil {
			return fmt.Errorf("options: %w", err)
		}
	}
	if value, ok := config["pricing"]; ok && value != nil {
		pricing, ok := value.(map[string]any)
		if !ok {
			return errors.New("pricing must be an object or null")
		}
		if err := validatePricingMap(pricing); err != nil {
			return fmt.Errorf("pricing: %w", err)
		}
	}
	return nil
}

func validatePropertiesMap(properties map[string]any) error {
	if err := rejectUnknownKeys(properties, "contextWindow", "inputFormat", "outputFormat",
		"supportsToolCall", "supportsJsonSchemaOutput", "supportsNativeWebSearch"); err != nil {
		return err
	}
	if value, ok := properties["contextWindow"]; ok && value != nil {
		window, ok := asInt(value)
		if !ok || window < 0 {
			return errors.New("contextWindow must be a non-negative integer")
		}
	}
	for _, key := range []string{"inputFormat", "outputFormat"} {
		value, ok := properties[key]
		if !ok || value == nil {
			continue
		}
		media, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("%s must be an object or null", key)
		}
		if key == "inputFormat" {
			if err := validateBoolFields(media, "text", "image", "video", "audio", "pdf"); err != nil {
				return fmt.Errorf("inputFormat: %w", err)
			}
		} else {
			// Output modalities: text and audio (realtime/tts), image and video
			// (media generation). The set is the MediaOut vocabulary; an unknown
			// key is still refused so a typo cannot silently declare a capability.
			if err := validateBoolFields(media, "text", "image", "video", "audio"); err != nil {
				return fmt.Errorf("outputFormat: %w", err)
			}
		}
	}
	for _, key := range []string{"supportsToolCall", "supportsJsonSchemaOutput", "supportsNativeWebSearch"} {
		value, ok := properties[key]
		if !ok || value == nil {
			continue
		}
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("%s must be a boolean or null", key)
		}
	}
	return nil
}

func validateBoolFields(values map[string]any, allowed ...string) error {
	if err := rejectUnknownKeys(values, allowed...); err != nil {
		return err
	}
	for _, key := range allowed {
		value, ok := values[key]
		if !ok || value == nil {
			continue
		}
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("%s must be a boolean or null", key)
		}
	}
	return nil
}

func validateOptionsMap(options map[string]any) error {
	if err := rejectUnknownKeys(options, "reasoningLevel", "maxOutputTokens"); err != nil {
		return err
	}
	if value, ok := options["reasoningLevel"]; ok && value != nil {
		level, ok := value.(map[string]any)
		if !ok {
			return errors.New("reasoningLevel must be an object or null")
		}
		if err := validateEnumSpec(level); err != nil {
			return fmt.Errorf("reasoningLevel: %w", err)
		}
	}
	if value, ok := options["maxOutputTokens"]; ok && value != nil {
		limit, ok := value.(map[string]any)
		if !ok {
			return errors.New("maxOutputTokens must be an object or null")
		}
		if err := validateLimitSpec(limit); err != nil {
			return fmt.Errorf("maxOutputTokens: %w", err)
		}
	}
	return nil
}

func validateEnumSpec(spec map[string]any) error {
	if err := rejectUnknownKeys(spec, "values", "map"); err != nil {
		return err
	}
	if value, ok := spec["values"]; ok && value != nil {
		items, ok := value.([]any)
		if !ok {
			return errors.New("values must be an array of strings or null")
		}
		seen := make(map[string]struct{}, len(items))
		for i, item := range items {
			level, ok := item.(string)
			if !ok || strings.TrimSpace(level) == "" {
				return fmt.Errorf("values[%d] must be a non-empty string", i)
			}
			if _, duplicate := seen[level]; duplicate {
				return fmt.Errorf("values[%d] %q is duplicated", i, level)
			}
			seen[level] = struct{}{}
		}
	}
	if value, ok := spec["map"]; ok && value != nil {
		patches, ok := value.(map[string]any)
		if !ok {
			return errors.New("map must be an object or null")
		}
		if err := validatePatchMap(patches, false); err != nil {
			return fmt.Errorf("map.%w", err)
		}
	}
	return nil
}

func validateLimitSpec(spec map[string]any) error {
	if err := rejectUnknownKeys(spec, "max", "map"); err != nil {
		return err
	}
	if value, ok := spec["max"]; ok && value != nil {
		max, ok := asInt(value)
		if !ok || max < 0 {
			return errors.New("max must be a non-negative integer")
		}
	}
	if value, ok := spec["map"]; ok && value != nil {
		patches, ok := value.(map[string]any)
		if !ok {
			return errors.New("map must be an object or null")
		}
		if err := validatePatchMap(patches, true); err != nil {
			return fmt.Errorf("map.%w", err)
		}
	}
	return nil
}

func validatePatchMap(patches map[string]any, allowEmptyKey bool) error {
	keys := make([]string, 0, len(patches))
	for key := range patches {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if key == "" && !allowEmptyKey {
			return errors.New("contains an empty key")
		}
		if key != "" && strings.TrimSpace(key) != key {
			return fmt.Errorf("key %q must not have surrounding whitespace", key)
		}
		value := patches[key]
		if value == nil {
			continue
		}
		if _, ok := value.(map[string]any); !ok {
			return fmt.Errorf("%q must be a patch object or null", key)
		}
	}
	return nil
}

// pricingKeys is the closed vocabulary of a model's pricing block. Prices are
// per one million tokens (the unit every vendor sheet publishes), in the block's
// currency. Nothing here is an execution fact: an unknown key is refused so a
// typo (inputPrice, cost) can never silently record a price nobody reads.
var pricingKeys = []string{"currency", "input", "output", "cacheRead", "cacheWrite", "free", "notes", "unit", "baseline", "tiers", "source", "raw"}

// PriceLine vocabulary (models-json shape): token-denominated, per 1M tokens.
var priceLineKeys = []string{"input", "output", "cacheRead", "cacheWrite", "reasoning", "inputAudio", "outputAudio"}

// currencyPattern is the ISO-4217 shape: three upper-case letters. Membership is
// not checked (a currency this build has no symbol for still formats as its
// code).
var currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)

// validatePricingMap checks types and domains of a pricing block. Every field is
// optional: a block that declares only `free: true` is legal, and a price is
// never required for execution. The models-json shape (currency/unit/baseline/
// tiers/source/raw) is accepted beside the legacy flat fields; unknown keys are
// still refused, so a typo can never silently record a price nobody reads.
func validatePricingMap(pricing map[string]any) error {
	if err := rejectUnknownKeys(pricing, pricingKeys...); err != nil {
		return err
	}
	if value, ok := pricing["currency"]; ok && value != nil {
		code, ok := value.(string)
		if !ok || !currencyPattern.MatchString(code) {
			return errors.New("currency must be a three-letter upper-case ISO-4217 code (for example USD)")
		}
	}
	for _, key := range []string{"input", "output", "cacheRead", "cacheWrite"} {
		if err := validateOptionalPrice(pricing, key); err != nil {
			return err
		}
	}
	if value, ok := pricing["unit"]; ok && value != nil {
		unit, ok := value.(string)
		if !ok || unit != "per_1m_tokens" {
			return errors.New("unit must be \"per_1m_tokens\"")
		}
	}
	if value, ok := pricing["baseline"]; ok && value != nil {
		line, ok := value.(map[string]any)
		if !ok {
			return errors.New("baseline must be an object or null")
		}
		if err := validatePriceLineMap(line); err != nil {
			return fmt.Errorf("baseline: %w", err)
		}
	}
	if value, ok := pricing["tiers"]; ok && value != nil {
		items, ok := value.([]any)
		if !ok {
			return errors.New("tiers must be an array")
		}
		previous := -1
		for i, item := range items {
			tier, ok := item.(map[string]any)
			if !ok {
				return fmt.Errorf("tiers[%d] must be an object", i)
			}
			if err := validatePriceTierMap(tier); err != nil {
				return fmt.Errorf("tiers[%d]: %w", i, err)
			}
			threshold, _ := asInt(tier["minContextTokens"])
			if i > 0 && threshold <= previous {
				return fmt.Errorf("tiers[%d].minContextTokens must be strictly ascending", i)
			}
			previous = threshold
		}
	}
	if value, ok := pricing["source"]; ok && value != nil {
		source, ok := value.(string)
		if !ok || strings.TrimSpace(source) == "" {
			return errors.New("source must be a non-empty string or null")
		}
	}
	if value, ok := pricing["raw"]; ok && value != nil {
		if _, ok := value.(map[string]any); !ok {
			return errors.New("raw must be an object or null")
		}
	}
	if value, ok := pricing["free"]; ok && value != nil {
		if _, ok := value.(bool); !ok {
			return errors.New("free must be a boolean or null")
		}
	}
	if value, ok := pricing["notes"]; ok && value != nil {
		text, ok := value.(string)
		if !ok {
			return errors.New("notes must be a string or null")
		}
		if strings.ContainsAny(text, "\r\n") {
			return errors.New("notes must not contain line breaks")
		}
		// The client's input caps at 200; the server enforces the same bound so
		// an API write cannot store a note the settings surface cannot show.
		if utf8.RuneCountInString(text) > 200 {
			return errors.New("notes must be at most 200 characters")
		}
	}
	return nil
}

func validateOptionalPrice(values map[string]any, key string) error {
	value, ok := values[key]
	if !ok || value == nil {
		return nil
	}
	amount, ok := asFloat(value)
	if !ok || amount < 0 {
		return fmt.Errorf("%s must be a non-negative number (per 1M tokens)", key)
	}
	return nil
}

func validatePriceLineMap(line map[string]any) error {
	if len(line) == 0 {
		return errors.New("must declare at least one price field")
	}
	if err := rejectUnknownKeys(line, priceLineKeys...); err != nil {
		return err
	}
	for _, key := range priceLineKeys {
		if err := validateOptionalPrice(line, key); err != nil {
			return err
		}
	}
	return nil
}

func validatePriceTierMap(tier map[string]any) error {
	if err := rejectUnknownKeys(tier, "minContextTokens", "baseline", "source"); err != nil {
		return err
	}
	rawThreshold, ok := tier["minContextTokens"]
	if !ok {
		return errors.New("minContextTokens is required")
	}
	threshold, ok := asInt(rawThreshold)
	if !ok || threshold < 0 {
		return errors.New("minContextTokens must be a non-negative integer")
	}
	rawBaseline, ok := tier["baseline"]
	if !ok || rawBaseline == nil {
		return errors.New("baseline is required")
	}
	baseline, ok := rawBaseline.(map[string]any)
	if !ok {
		return errors.New("baseline must be an object")
	}
	if err := validatePriceLineMap(baseline); err != nil {
		return fmt.Errorf("baseline: %w", err)
	}
	if value, ok := tier["source"]; ok && value != nil {
		source, ok := value.(string)
		if !ok || strings.TrimSpace(source) == "" {
			return errors.New("source must be a non-empty string")
		}
	}
	return nil
}

// rejectUnknownKeys reports the first unknown key (sorted for determinism).
func rejectUnknownKeys(values map[string]any, allowed ...string) error {
	known := make(map[string]struct{}, len(allowed))
	for _, key := range allowed {
		known[key] = struct{}{}
	}
	unknown := make([]string, 0)
	for key := range values {
		if _, ok := known[key]; !ok {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return fmt.Errorf("unknown field %q", unknown[0])
	}
	return nil
}

// parsedURL is the small subset of net/url this package needs for validation.
type parsedURL struct {
	scheme  string
	host    string
	hasUser bool
}

func parseURL(raw string) (parsedURL, error) {
	parsed, err := url.Parse(raw)
	if err != nil {
		return parsedURL{}, err
	}
	return parsedURL{
		scheme:  parsed.Scheme,
		host:    parsed.Host,
		hasUser: parsed.User != nil,
	}, nil
}
