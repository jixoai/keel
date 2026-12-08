package modelcfg

import (
	"bytes"
	"strings"
	"sync"
)

// Provider discovery capability contract (change
// keel-provider-probe-capabilities, issue #76).
//
// The probe seam answers two things at once: which models a provider serves
// (the live lineup) and, as far as anything can be established without
// guessing, what each model can do. This file owns the vocabulary of the second
// answer, plus the fallback chain that produces it:
//
//	user declaration (the exact rules that would execute: a modelRules or
//	  modelApiRules entry without a glob, a matching siteRules entry, or a
//	  providerModelRules entry)                        strongest
//	  ↓ fills only the groups the rule states
//	upstream published fields (the /models entry)
//	  ↓ fills the gaps
//	built-in catalog facts for a model the catalog names
//	  ↓ fills the remaining gaps
//	conservative default (128K context, 4K output, text-only)
//	  ↓
//	heuristic — the row is labeled as unrecognized/unedited
//
// The source label names the strongest layer that contributed a fact; it is
// never a claim that every number on the row came from that layer. Nothing is
// fabricated: a row nobody described is the conservative default AND says
// `heuristic`, which is what the settings surface renders as "未识别，可编辑".

// ProviderProbe is the result of one health probe of a configured provider.
//
// It is the wire-independent answer of the hosting process's probe seam: the
// HTTP layer (POST /v1/providers/{id}/test) and `keel model provider test`
// render it, and the `--refresh` mode of `keel model catalog` reads its model
// list. The probe is a real but minimal request through the server's own
// credential resolution — it never carries a credential value and never
// mutates configuration, so it is safe to repeat.
//
// Status uses the health vocabulary of the provider registry (internal/
// modelprovider): ready|needs_auth|unreachable|invalid_config. OK is the one
// fact a caller acts on; Error/Issues explain a false one.
type ProviderProbe struct {
	// ProviderID is the resolved provider identity the probe ran against.
	ProviderID string `json:"providerId"`
	// ProviderType is the provider family (llm, image, tts, ...).
	ProviderType string `json:"providerType"`
	// APIType is the wire protocol the provider declares.
	APIType string `json:"apiType,omitempty"`
	// Endpoint is the resolved upstream base URL (empty for demo).
	Endpoint string `json:"endpoint,omitempty"`
	// OK reports that the probe reached the provider and authenticated.
	OK bool `json:"ok"`
	// Status is the measured health state (ready|needs_auth|unreachable|
	// invalid_config).
	Status string `json:"status"`
	// LatencyMS is the rounded round-trip time of the upstream request; zero
	// when no request was sent.
	LatencyMS int64 `json:"latencyMs"`
	// ModelCount is the number of models the upstream catalog answered with.
	ModelCount int `json:"modelCount,omitempty"`
	// Models is the upstream catalog (sorted ids), present on success. It is
	// the live lineup, not the configured member list.
	Models []string `json:"models,omitempty"`
	// ModelDetails is the per-model capability discovery that accompanies
	// Models: one entry per id, carrying the facts this probe could establish
	// and the source each row's facts came from. Models stays a plain id list
	// so existing callers keep working; a caller that needs parameters reads
	// this field.
	ModelDetails []ProbeModel `json:"modelDetails,omitempty"`
	// Error names why OK is false, without a credential value.
	Error string `json:"error,omitempty"`
	// Issues are the field-path diagnostics the settings view uses.
	Issues []Issue `json:"issues,omitempty"`
}

// ProbeModel is one discovered model's capability facts and their provenance.
// A zero value is not "nothing works": every row the probe answers carries the
// merged facts (at minimum the conservative default) and a Source.
type ProbeModel struct {
	// ModelID is the upstream wire id (the id a selection or a document uses).
	ModelID string `json:"modelId"`
	// DisplayName is the upstream's human label when it differs from ModelID.
	DisplayName string `json:"displayName,omitempty"`
	// ContextWindow is the model's input/context limit in tokens.
	ContextWindow int `json:"contextWindow"`
	// MaxOutputTokens is the model's per-response output limit in tokens.
	MaxOutputTokens int `json:"maxOutputTokens"`
	// SupportsReasoning reports a reasoning/thinking channel.
	SupportsReasoning bool `json:"supportsReasoning"`
	// ReasoningLevels is the runtime's thinking-level vocabulary the model
	// accepts, ascending. Empty means the row names no levels (a model may
	// support reasoning without a level vocabulary).
	ReasoningLevels []string `json:"reasoningLevels"`
	// SupportsImage reports image input.
	SupportsImage bool `json:"supportsImage"`
	// SupportsTools reports tool/function calling.
	SupportsTools bool `json:"supportsTools"`
	// Source is one of the ProbeSource* constants and names the strongest
	// layer that contributed a fact to this row.
	Source string `json:"source"`
}

// Probe source values: where a model's reported facts came from, strongest first.
const (
	// ProbeSourceUser: the models document declares an exact capability rule
	// for this model, so the reported facts are what would execute today.
	ProbeSourceUser = "user"
	// ProbeSourceUpstream: the upstream model-list entry published at least one
	// recognized capability field (and no user declaration did).
	ProbeSourceUpstream = "upstream"
	// ProbeSourceCatalog: the built-in catalog names this model, so its
	// resolved catalog facts apply (and nothing stronger did).
	ProbeSourceCatalog = "catalog"
	// ProbeSourceHeuristic: nobody described this model; the conservative
	// default applies and the surface MUST mark it as unrecognized/editable.
	ProbeSourceHeuristic = "heuristic"
)

// Conservative defaults for a model nobody described. They are deliberately
// smaller than the catalog's wildcard baseline (128K/8K with tools): a probe
// must not promise a capability for an unknown model, so the output budget is
// 4K, tools and image are false and no reasoning levels are offered. The
// context window stays 128K because every executable model needs a positive
// window and 128K is the smallest value mainstream gateways serve.
const (
	// HeuristicContextWindow is the conservative context window (tokens).
	HeuristicContextWindow = 128000
	// HeuristicMaxOutputTokens is the conservative output cap (tokens).
	HeuristicMaxOutputTokens = 4096
)

// ReasoningFacts is one layer's reasoning declaration. Supported without levels
// is a real fact (a model may think without exposing effort levels).
type ReasoningFacts struct {
	Supported bool
	// Levels is the layer's level vocabulary; runtimeLevels filters it.
	Levels []string
}

// ProbeModelFacts is one layer's capability declaration. A nil group means the
// layer publishes no fact for it (never "the model cannot").
type ProbeModelFacts struct {
	ContextWindow   int
	MaxOutputTokens int
	Reasoning       *ReasoningFacts
	// InputModalities is the declared modality set (text, image, video, audio,
	// pdf). Nil means "not published"; an empty non-nil slice means "published
	// and empty" (text-only by declaration).
	InputModalities []string
	// SupportsTools is the declared tool-calling support; nil is "not published".
	SupportsTools *bool
}

// HeuristicProbeFacts is the conservative default row: text-only, no reasoning,
// no tools.
func HeuristicProbeFacts() ProbeModelFacts {
	noTools := false
	return ProbeModelFacts{
		ContextWindow:   HeuristicContextWindow,
		MaxOutputTokens: HeuristicMaxOutputTokens,
		Reasoning:       &ReasoningFacts{Supported: false},
		InputModalities: []string{"text"},
		SupportsTools:   &noTools,
	}
}

// ProbeModelInput is one model the service is about to report: the upstream id
// and every layer's facts the service could gather for it.
type ProbeModelInput struct {
	// ModelID is the upstream wire id.
	ModelID string
	// DisplayName is the upstream label (empty when it equals ModelID).
	DisplayName string
	// Upstream is the model-list entry's published facts (nil when the entry
	// published none).
	Upstream *ProbeModelFacts
	// Declared is the document-resolved facts of the groups Declaration marks.
	// It is nil for a model the document does not resolve (for example one the
	// upstream just introduced).
	Declared *ProbeModelFacts
	// Declaration says which capability groups the document states exactly for
	// this model.
	Declaration ModelDeclaration
}

// BuildProbeModels merges each model's layers into the reported rows, applying
// the precedence user > upstream > catalog > heuristic group by group, and
// labeling each row with the strongest layer that contributed.
func BuildProbeModels(providerID, apiType string, inputs []ProbeModelInput) []ProbeModel {
	if len(inputs) == 0 {
		return []ProbeModel{}
	}
	out := make([]ProbeModel, 0, len(inputs))
	for _, input := range inputs {
		if strings.TrimSpace(input.ModelID) == "" {
			continue
		}
		catalogFacts, catalogNamed := CatalogModelFacts(providerID, apiType, input.ModelID)
		out = append(out, mergeProbeModel(input, catalogFacts, catalogNamed))
	}
	return out
}

// mergeProbeModel is BuildProbeModels for one input.
func mergeProbeModel(input ProbeModelInput, catalogFacts ProbeModelFacts, catalogNamed bool) ProbeModel {
	id := strings.TrimSpace(input.ModelID)
	declared := ProbeModelFacts{}
	if input.Declaration.Capability() && input.Declared != nil {
		declared = *input.Declared
	}
	catalog := ProbeModelFacts{}
	if catalogNamed {
		catalog = catalogFacts
	}
	layers := []probeLayer{
		{
			facts:  declared,
			source: ProbeSourceUser,
			accept: func(_ ProbeModelFacts, field probeField) bool { return input.Declaration.claims(field) },
		},
		{facts: factsOrZero(input.Upstream), source: ProbeSourceUpstream},
		{facts: catalog, source: ProbeSourceCatalog},
		{facts: HeuristicProbeFacts(), source: ProbeSourceHeuristic},
	}

	source := ProbeSourceHeuristic
	pick := func(field probeField) ProbeModelFacts {
		for _, layer := range layers {
			if layer.accept != nil && !layer.accept(layer.facts, field) {
				continue
			}
			if hasProbeFact(layer.facts, field) {
				if rankOf(layer.source) < rankOf(source) {
					source = layer.source
				}
				return layer.facts
			}
		}
		return ProbeModelFacts{}
	}

	row := ProbeModel{ModelID: id}
	if input.DisplayName != id {
		row.DisplayName = strings.TrimSpace(input.DisplayName)
	}
	if facts := pick(probeFieldContext); facts.ContextWindow > 0 {
		row.ContextWindow = facts.ContextWindow
	}
	if facts := pick(probeFieldMaxOutput); facts.MaxOutputTokens > 0 {
		row.MaxOutputTokens = facts.MaxOutputTokens
	}
	if facts := pick(probeFieldReasoning); facts.Reasoning != nil {
		row.SupportsReasoning = facts.Reasoning.Supported
		row.ReasoningLevels = runtimeLevels(facts.Reasoning.Levels)
	}
	if row.ReasoningLevels == nil {
		// The row always carries an array (empty = no level vocabulary), never a
		// JSON null: a client must not have to treat two shapes as one fact.
		row.ReasoningLevels = []string{}
	}
	if facts := pick(probeFieldModalities); facts.InputModalities != nil {
		row.SupportsImage = containsModality(facts.InputModalities, "image")
	}
	if facts := pick(probeFieldTools); facts.SupportsTools != nil {
		row.SupportsTools = *facts.SupportsTools
	}
	row.Source = source
	return row
}

// probeField names the capability group a layer either publishes or not.
type probeField int

const (
	probeFieldContext probeField = iota
	probeFieldMaxOutput
	probeFieldReasoning
	probeFieldModalities
	probeFieldTools
)

// claims reports whether an exact document declaration states this group.
func (d ModelDeclaration) claims(field probeField) bool {
	switch field {
	case probeFieldContext:
		return d.ContextWindow
	case probeFieldMaxOutput:
		return d.MaxOutputTokens
	case probeFieldReasoning:
		return d.Reasoning
	case probeFieldModalities:
		return d.Image
	case probeFieldTools:
		return d.Tools
	default:
		return false
	}
}

// hasProbeFact reports whether the layer publishes the group at all.
func hasProbeFact(facts ProbeModelFacts, field probeField) bool {
	switch field {
	case probeFieldContext:
		return facts.ContextWindow > 0
	case probeFieldMaxOutput:
		return facts.MaxOutputTokens > 0
	case probeFieldReasoning:
		return facts.Reasoning != nil
	case probeFieldModalities:
		return facts.InputModalities != nil
	case probeFieldTools:
		return facts.SupportsTools != nil
	default:
		return false
	}
}

type probeLayer struct {
	facts ProbeModelFacts
	// source is the label this layer contributes.
	source string
	// accept filters the groups this layer may supply. Nil accepts every group
	// the layer publishes.
	accept func(facts ProbeModelFacts, field probeField) bool
}

func factsOrZero(facts *ProbeModelFacts) ProbeModelFacts {
	if facts == nil {
		return ProbeModelFacts{}
	}
	return *facts
}

// rankOf orders the sources strongest first so the reported label is the
// strongest contributor. An unknown label ranks last.
func rankOf(source string) int {
	switch source {
	case ProbeSourceUser:
		return 0
	case ProbeSourceUpstream:
		return 1
	case ProbeSourceCatalog:
		return 2
	case ProbeSourceHeuristic:
		return 3
	default:
		return 4
	}
}

func containsModality(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

// ModelDeclaration records which capability groups a tenant document declares
// exactly for one (providerId, modelId). A declaration is not the same as "the
// document mentions the model": a pricing-only rule declares no capability,
// so it must not be credited with the facts a lower layer supplied.
type ModelDeclaration struct {
	// ContextWindow reports properties.contextWindow is declared.
	ContextWindow bool
	// MaxOutputTokens reports options.maxOutputTokens is declared.
	MaxOutputTokens bool
	// Reasoning reports options.reasoningLevel is declared.
	Reasoning bool
	// Image reports properties.inputFormat.image is declared.
	Image bool
	// Tools reports properties.supportsToolCall is declared.
	Tools bool
}

// Capability reports whether the declaration states any capability fact.
func (d ModelDeclaration) Capability() bool {
	return d.ContextWindow || d.MaxOutputTokens || d.Reasoning || d.Image || d.Tools
}

// ExactModelDeclaration reads a tenant models document (nil/empty is legal and
// declares nothing) and reports which capability groups the exact rules for
// (providerID, apiType, baseURL, modelID) state. It merges the layers in the
// resolver's order through mergeModelRules — global modelRules without a glob,
// modelApiRules matching apiType, siteRules matching baseURL, and
// providerModelRules — so the answer is never a second, drifting scan of a
// single rule list. A null value is a clear instruction, not a declaration of
// a fact: the merge removes it, so a cleared group does not count.
func ExactModelDeclaration(document []byte, providerID, apiType, baseURL, modelID string) ModelDeclaration {
	trimmed := bytes.TrimSpace(document)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return ModelDeclaration{}
	}
	doc, err := decodeJSONObject(trimmed)
	if err != nil {
		// A malformed document is not this probe's business: the settings write
		// path refuses it, and the probe still answers the measured upstream.
		return ModelDeclaration{}
	}
	decoded, err := decodeDocument(doc)
	if err != nil {
		return ModelDeclaration{}
	}
	config, _ := mergeModelRules(providerID, apiType, baseURL, modelID, decoded, true)
	return declarationOfConfig(config)
}

// declarationOfConfig reports the capability groups the merged rule config
// states. JSON Merge Patch has already removed cleared (null) keys, so an
// absent group is either never declared or explicitly cleared; neither is a
// declaration.
func declarationOfConfig(config map[string]any) ModelDeclaration {
	var declaration ModelDeclaration
	if properties, ok := config["properties"].(map[string]any); ok {
		if value, ok := properties["contextWindow"]; ok && value != nil {
			declaration.ContextWindow = true
		}
		if value, ok := properties["supportsToolCall"]; ok && value != nil {
			declaration.Tools = true
		}
		if formats, ok := properties["inputFormat"].(map[string]any); ok {
			if value, ok := formats["image"]; ok && value != nil {
				declaration.Image = true
			}
		}
	}
	if options, ok := config["options"].(map[string]any); ok {
		if value, ok := options["maxOutputTokens"]; ok && value != nil {
			declaration.MaxOutputTokens = true
		}
		if value, ok := options["reasoningLevel"]; ok && value != nil {
			declaration.Reasoning = true
		}
	}
	return declaration
}

// catalogDocOnce decodes the embedded catalog document once. The embedded
// catalog is validated at load time (EmbeddedBuiltin panics on a defect), so
// the decoded copy cannot fail here; it is cached because a probe may ask for
// dozens of models.
var (
	catalogDocOnce sync.Once
	catalogDoc     document
)

// CatalogModelFacts returns the built-in catalog's facts for one model identity.
// named is false when the catalog does not declare this model for this
// provider (or for a provider of the same wire protocol), in which case the
// caller falls back to the conservative default.
//
// The match is by provider id first; a provider the catalog does not know (a
// tenant's own gateway) still matches a catalog provider of the same API type
// that serves the same model id, so the fact that "the shipped lineup knows
// this model" is not lost just because the provider id differs. The wildcard
// baseline counts here: catalog membership means the shipped lineup names this
// model, and the baseline facts are the catalog's own claim about it.
func CatalogModelFacts(providerID, apiType, modelID string) (facts ProbeModelFacts, named bool) {
	id := strings.TrimSpace(modelID)
	if id == "" {
		return ProbeModelFacts{}, false
	}
	catalogDocOnce.Do(func() {
		decoded, err := decodeDocument(EmbeddedBuiltin().doc)
		if err != nil {
			// Unreachable: LoadCatalog validated the same document.
			panic("modelcfg: decode embedded catalog: " + err.Error())
		}
		catalogDoc = decoded
	})
	provider, ok := catalogProviderFor(catalogDoc.providers, providerID, apiType, id)
	if !ok {
		return ProbeModelFacts{}, false
	}
	return catalogFactsFor(provider, id, catalogDoc)
}

// catalogProviderFor is the deterministic match: the provider's own catalog
// entry, else the first catalog provider of the same API type serving the model.
func catalogProviderFor(providers []ProviderConfig, providerID, apiType, modelID string) (ProviderConfig, bool) {
	for _, provider := range providers {
		if provider.ID == providerID {
			return provider, true
		}
	}
	for _, provider := range providers {
		if apiType != "" && provider.API.Type != apiType {
			continue
		}
		for _, id := range provider.ModelIDs {
			if id == modelID {
				return provider, true
			}
		}
	}
	return ProviderConfig{}, false
}

// catalogFactsFor resolves the catalog facts of one model. named reports
// whether the catalog declares the identity at all (a modelIds member or an
// exact rule naming the model); a provider that does not list the model
// contributes nothing even when its wildcard rules would have matched.
func catalogFactsFor(provider ProviderConfig, modelID string, doc document) (ProbeModelFacts, bool) {
	named := false
	for _, id := range provider.ModelIDs {
		if id == modelID {
			named = true
			break
		}
	}
	for _, rule := range doc.providerModelRules {
		if rule.providerID == provider.ID && rule.modelID == modelID {
			named = true
			break
		}
	}
	if !named {
		return ProbeModelFacts{}, false
	}
	config, _ := evaluateModelConfig(provider, modelID, doc)
	decoded, err := decodeModelConfig(config)
	if err != nil || decoded.Properties == nil || decoded.Options == nil {
		return ProbeModelFacts{}, false
	}
	properties := *decoded.Properties
	options := *decoded.Options
	tools := properties.SupportsToolCall
	formats := []string{}
	for _, modality := range []string{"text", "image", "audio", "video", "pdf"} {
		if modalityEnabled(properties.InputFormat, modality) {
			formats = append(formats, modality)
		}
	}
	return ProbeModelFacts{
		ContextWindow:   properties.ContextWindow,
		MaxOutputTokens: options.MaxOutputTokens.Max,
		Reasoning: &ReasoningFacts{
			Supported: len(options.ReasoningLevel.Values) > 0,
			Levels:    options.ReasoningLevel.Values,
		},
		InputModalities: formats,
		SupportsTools:   &tools,
	}, true
}

// modalityEnabled reads one input-modality flag off the model config's media set.
func modalityEnabled(format MediaIn, modality string) bool {
	switch modality {
	case "text":
		return format.Text
	case "image":
		return format.Image
	case "audio":
		return format.Audio
	case "video":
		return format.Video
	case "pdf":
		return format.PDF
	default:
		return false
	}
}

// runtimeLevels keeps only the levels the runtime understands, in ascending
// order: a catalog or upstream vocabulary outside the closed set cannot be
// executed, so reporting it would promise a level a request cannot honor.
func runtimeLevels(values []string) []string {
	wanted := make(map[string]struct{}, len(values))
	for _, value := range values {
		for _, level := range reasoningLevels {
			if value == level {
				wanted[level] = struct{}{}
				break
			}
		}
	}
	out := make([]string, 0, len(wanted))
	for _, level := range reasoningLevels {
		if _, ok := wanted[level]; ok {
			out = append(out, level)
		}
	}
	return out
}

// Provider probe statuses. They are the provider registry's health
// vocabulary, kept as plain strings here so this package stays the shared
// data vocabulary of both the API and the runtime.
const (
	// ProbeStatusReady: the provider answered and authenticated.
	ProbeStatusReady = "ready"
	// ProbeStatusNeedsAuth: no credential could be resolved; nothing was sent.
	ProbeStatusNeedsAuth = "needs_auth"
	// ProbeStatusUnreachable: a request was sent and failed (transport or a
	// non-200 answer).
	ProbeStatusUnreachable = "unreachable"
	// ProbeStatusInvalidConfig: the provider is incomplete on paper, so no
	// request was sent.
	ProbeStatusInvalidConfig = "invalid_config"
)
