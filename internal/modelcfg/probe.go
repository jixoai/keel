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
//	user declaration (the exact rules that would execute: a modelRules,
//	  modelApiRules or siteRules entry without a glob, or a providerModelRules
//	  entry)                                          strongest
//	  ↓ fills only the groups the rule states; a group a rule clears reports
//	    the executed zero value on a user-sourced row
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
	// HasMore reports that the upstream answered `has_more: true`: Models and
	// ModelDetails are one discovered page, not the complete catalog. A caller
	// MUST NOT treat an id absent from this page as "not served".
	HasMore bool `json:"hasMore,omitempty"`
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
	// The user layer exists only when the document resolves the model and
	// states at least one group. A document that only clears groups declares
	// nothing, so the whole row falls through to the lower layers.
	userActive := input.Declaration.Capability() && input.Declared != nil
	declared := ProbeModelFacts{}
	if userActive {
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
			accept: func(_ ProbeModelFacts, field probeField) bool {
				return userActive &&
					(input.Declaration.claims(field) || input.Declaration.Cleared.claims(field))
			},
			// zero names the groups the declaration explicitly cleared: the
			// executed value is the zero value, so a user-sourced row reports it
			// instead of borrowing the catalog's or upstream's guess.
			zero: func(field probeField) bool {
				return userActive && input.Declaration.Cleared.claims(field)
			},
		},
		{facts: factsOrZero(input.Upstream), source: ProbeSourceUpstream},
		{facts: catalog, source: ProbeSourceCatalog},
		{facts: HeuristicProbeFacts(), source: ProbeSourceHeuristic},
	}

	source := ProbeSourceHeuristic
	pick := func(field probeField) ProbeModelFacts {
		for _, layer := range layers {
			if !layer.supplies(field) {
				continue
			}
			if rankOf(layer.source) < rankOf(source) {
				source = layer.source
			}
			if layer.zero != nil && layer.zero(field) {
				return ProbeModelFacts{}
			}
			return layer.facts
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

// claims reports whether a group set contains this group.
func (g DeclarationGroups) claims(field probeField) bool {
	switch field {
	case probeFieldContext:
		return g.ContextWindow
	case probeFieldMaxOutput:
		return g.MaxOutputTokens
	case probeFieldReasoning:
		return g.Reasoning
	case probeFieldModalities:
		return g.Image
	case probeFieldTools:
		return g.Tools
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
	// zero names the groups this layer explicitly cleared. A cleared group is
	// published with the zero value even though the facts carry no value for
	// it: "cleared" is the executed fact. Nil means the layer clears nothing.
	zero func(field probeField) bool
}

// supplies reports whether this layer answers for the group.
//
// A layer with an accept filter answers the groups the filter names: a claimed
// group whose executed value is 0 (a declaration "this model accepts no output")
// is still that layer's fact, and skipping it would let the row borrow the
// catalog's guess (issue #106). What "0" means depends on the group's shape. A
// value-typed group (context window, output limit) carries its fact in the
// number itself, so a stated 0 is answerable. A group of pointer/slice shape
// carries nothing when its fact is absent, and a cleared group answers with the
// zero fact through the layer's zero predicate. The unfiltered layers (upstream,
// catalog, heuristic) have no claim to honor, so they answer only the groups
// they publish.
func (layer probeLayer) supplies(field probeField) bool {
	if layer.accept == nil {
		return hasProbeFact(layer.facts, field)
	}
	if !layer.accept(layer.facts, field) {
		return false
	}
	if field == probeFieldContext || field == probeFieldMaxOutput {
		return true
	}
	return hasProbeFact(layer.facts, field) || (layer.zero != nil && layer.zero(field))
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

// DeclarationGroups is a set of capability groups. It is the vocabulary shared
// by the two questions a declaration answers: which groups an exact rule states
// (ModelDeclaration's embedded set) and which ones it clears (Cleared).
type DeclarationGroups struct {
	// ContextWindow is properties.contextWindow.
	ContextWindow bool
	// MaxOutputTokens is options.maxOutputTokens.
	MaxOutputTokens bool
	// Reasoning is options.reasoningLevel.
	Reasoning bool
	// Image is properties.inputFormat.image.
	Image bool
	// Tools is properties.supportsToolCall.
	Tools bool
}

// union returns the groups named by either set.
func (g DeclarationGroups) union(other DeclarationGroups) DeclarationGroups {
	return DeclarationGroups{
		ContextWindow:   g.ContextWindow || other.ContextWindow,
		MaxOutputTokens: g.MaxOutputTokens || other.MaxOutputTokens,
		Reasoning:       g.Reasoning || other.Reasoning,
		Image:           g.Image || other.Image,
		Tools:           g.Tools || other.Tools,
	}
}

// intersect keeps the groups both sets name.
func (g DeclarationGroups) intersect(other DeclarationGroups) DeclarationGroups {
	return DeclarationGroups{
		ContextWindow:   g.ContextWindow && other.ContextWindow,
		MaxOutputTokens: g.MaxOutputTokens && other.MaxOutputTokens,
		Reasoning:       g.Reasoning && other.Reasoning,
		Image:           g.Image && other.Image,
		Tools:           g.Tools && other.Tools,
	}
}

// without drops every group the other set names. It computes the cleared set: a
// group an exact rule addressed but the merged config does not state.
func (g DeclarationGroups) without(other DeclarationGroups) DeclarationGroups {
	return DeclarationGroups{
		ContextWindow:   g.ContextWindow && !other.ContextWindow,
		MaxOutputTokens: g.MaxOutputTokens && !other.MaxOutputTokens,
		Reasoning:       g.Reasoning && !other.Reasoning,
		Image:           g.Image && !other.Image,
		Tools:           g.Tools && !other.Tools,
	}
}

// ModelDeclaration records which capability groups a tenant document declares
// exactly for one (providerId, modelId), and which groups it explicitly clears.
// A declaration is not the same as "the document mentions the model": a
// pricing-only rule declares no capability, so it must not be credited with the
// facts a lower layer supplied.
type ModelDeclaration struct {
	DeclarationGroups
	// Cleared names the groups a matching exact rule explicitly cleared (JSON
	// Merge Patch null) without a later exact rule restoring a value. A clear is
	// not a declaration of a fact and never makes a row user-sourced on its own;
	// once another group declares the row, the cleared group's executed value
	// (the zero value) is what a user-sourced row reports.
	Cleared DeclarationGroups
}

// Capability reports whether the declaration states any capability fact.
func (d ModelDeclaration) Capability() bool {
	return d.ContextWindow || d.MaxOutputTokens || d.Reasoning || d.Image || d.Tools
}

// ExactModelDeclaration reads a tenant models document (nil/empty is legal and
// declares nothing) and reports which capability groups the exact rules for
// (providerID, apiType, baseURL, modelID) declare, plus the groups they clear.
// It merges the layers in the resolver's order through mergeModelRules — all
// four layers, exactly as resolution does — and then keeps only the groups an
// exact rule addresses: a glob names a family, not this model, so it never
// credits a group on its own, while a declared group carries the effective
// (executed) value even when a later family rule patches over the exact rule.
// A null value is a clear instruction, not a declaration of a fact, so an
// addressed group the merge no longer states is reported as cleared.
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
	merged := mergeModelRules(providerID, apiType, baseURL, modelID, decoded, true)
	stated := declaredGroups(merged.config)
	return ModelDeclaration{
		DeclarationGroups: stated.intersect(merged.addressed),
		Cleared:           merged.addressed.without(stated),
	}
}

// declaredGroups reports the capability groups the merged rule config states.
// JSON Merge Patch has already removed cleared (null) keys, so an absent group
// is either never declared or explicitly cleared; neither is a declaration.
//
// A nested option group states its fact only through its operative key: an
// `options.maxOutputTokens` container that carries just request patches states
// no output limit (`max` is the fact), and an `options.reasoningLevel` container
// without `values` states no level vocabulary (an empty array is a stated "no
// levels", an absent one is not a declaration) — issue #106.
func declaredGroups(config map[string]any) DeclarationGroups {
	var groups DeclarationGroups
	if properties, ok := config["properties"].(map[string]any); ok {
		if value, ok := properties["contextWindow"]; ok && value != nil {
			groups.ContextWindow = true
		}
		if value, ok := properties["supportsToolCall"]; ok && value != nil {
			groups.Tools = true
		}
		if formats, ok := properties["inputFormat"].(map[string]any); ok {
			if value, ok := formats["image"]; ok && value != nil {
				groups.Image = true
			}
		}
	}
	if options, ok := config["options"].(map[string]any); ok {
		if limit, ok := options["maxOutputTokens"].(map[string]any); ok {
			if value, ok := limit["max"]; ok && value != nil {
				groups.MaxOutputTokens = true
			}
		}
		if level, ok := options["reasoningLevel"].(map[string]any); ok {
			if value, ok := level["values"]; ok && value != nil {
				groups.Reasoning = true
			}
		}
	}
	return groups
}

// addressedGroups reports which capability groups one rule config patch
// addresses: a key present with a value or with null. It is the input to the
// cleared-set computation: a group an exact rule addressed but the merged
// config does not state was cleared. Clearing a parent object (properties or
// options) addresses the groups it contains.
//
// A nested option group is addressed through its operative key, the same key
// declaredGroups reads: `max` present (with a number or with null) addresses the
// output limit, `values` present addresses the level set. A container carrying
// only the request-patch map states nothing AND clears nothing: the fact key was
// never touched, so the group falls through to the lower layers. Counting such a
// container as addressed would classify a patch-only rule as a clear and make
// the row report 0 where execution keeps the catalog's limit (issue #106 P1).
func addressedGroups(patch map[string]any) DeclarationGroups {
	var groups DeclarationGroups
	switch properties := patch["properties"].(type) {
	case map[string]any:
		if _, ok := properties["contextWindow"]; ok {
			groups.ContextWindow = true
		}
		if _, ok := properties["supportsToolCall"]; ok {
			groups.Tools = true
		}
		if value, ok := properties["inputFormat"]; ok {
			if value == nil {
				groups.Image = true
			} else if formats, ok := value.(map[string]any); ok {
				if _, ok := formats["image"]; ok {
					groups.Image = true
				}
			}
		}
	case nil:
		if _, present := patch["properties"]; present {
			groups.ContextWindow, groups.Tools, groups.Image = true, true, true
		}
	}
	switch options := patch["options"].(type) {
	case map[string]any:
		if value, ok := options["maxOutputTokens"]; ok {
			if value == nil {
				groups.MaxOutputTokens = true
			} else if limit, ok := value.(map[string]any); ok {
				if _, present := limit["max"]; present {
					groups.MaxOutputTokens = true
				}
			}
		}
		if value, ok := options["reasoningLevel"]; ok {
			if value == nil {
				groups.Reasoning = true
			} else if level, ok := value.(map[string]any); ok {
				if _, present := level["values"]; present {
					groups.Reasoning = true
				}
			}
		}
	case nil:
		if _, present := patch["options"]; present {
			groups.MaxOutputTokens, groups.Reasoning = true, true
		}
	}
	return groups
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
	// The embedded models-json snapshot is a precise catalog layer when it
	// names this exact (provider, model) pair; the curated builtin catalog
	// remains the fallback for entries the snapshot does not carry.
	if model, ok := EmbeddedModelSnapshot().FindModel(providerID, id); ok {
		return snapshotProbeFacts(model), true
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

func snapshotProbeFacts(model SnapshotModel) ProbeModelFacts {
	facts := ProbeModelFacts{}
	caps := model.Capabilities
	if caps.ContextWindow != nil {
		facts.ContextWindow = *caps.ContextWindow
	}
	if caps.MaxOutput != nil {
		facts.MaxOutputTokens = *caps.MaxOutput
	}
	if caps.Reasoning != nil {
		facts.Reasoning = &ReasoningFacts{Supported: *caps.Reasoning}
	}
	if len(caps.Modalities.Input) > 0 {
		facts.InputModalities = append([]string(nil), caps.Modalities.Input...)
	}
	if caps.ToolCall != nil {
		value := *caps.ToolCall
		facts.SupportsTools = &value
	}
	return facts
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
