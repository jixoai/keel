package modelcfg

import "strings"

// Mapping from one validated CSV catalog model to Keel's model-config sparse
// patch and probe facts. These are the exact-catalog projections: resolution
// applies them beneath exact user rules and above wildcard/baseline rules, and
// the probe uses them for exact (provider, id) catalog matches only.

// csvModelConfig renders one CSV model as Keel's model-config sparse patch.
// An absent CSV webSearch cell falls through to the native search evidence
// rules (issue #761): the snapshot's own cell wins when present, and a
// protocol-independent family match fills the gap so the catalog layer carries
// the capability instead of a wildcard false.
func csvModelConfig(model CSVModel) map[string]any {
	return csvModelConfigFor(model, "", "")
}

// csvModelConfigFor is csvModelConfig for one execution protocol. apiType and
// providerID narrow the evidence rules to the wire the model will actually
// execute on (an empty apiType keeps the protocol-independent family rules).
func csvModelConfigFor(model CSVModel, providerID, apiType string) map[string]any {
	return csvModelConfigForEndpoint(model, providerID, "", apiType)
}

// csvModelConfigForEndpoint is csvModelConfigFor with the provider endpoint, so
// base-URL-recognized gateways (OpenRouter under another id) match the driver.
func csvModelConfigForEndpoint(model CSVModel, providerID, baseURL, apiType string) map[string]any {
	family := csvModelFamily(model)
	caps := model.Capabilities
	inputFormat := map[string]any{"text": false, "image": false, "video": false, "audio": false, "pdf": false}
	for _, modality := range caps.InputModalities {
		if _, ok := inputFormat[modality]; ok {
			inputFormat[modality] = true
		}
	}
	outputFormat := map[string]any{"text": false, "image": false, "video": false, "audio": false}
	for _, modality := range caps.OutputModalities {
		if _, ok := outputFormat[modality]; ok {
			outputFormat[modality] = true
		}
	}
	contextWindow := 0
	if caps.ContextWindow != nil {
		contextWindow = *caps.ContextWindow
	}
	maxOutput := 0
	if caps.MaxOutput != nil {
		maxOutput = *caps.MaxOutput
	}
	properties := map[string]any{
		"inputFormat":  inputFormat,
		"outputFormat": outputFormat,
	}
	// Absent CSV values stay absent so the wildcard/baseline rules keep their
	// defaults instead of being overwritten with a fabricated zero.
	if caps.ContextWindow != nil {
		properties["contextWindow"] = contextWindow
	}
	if caps.ToolCall != nil {
		properties["supportsToolCall"] = csvBool(caps.ToolCall)
	}
	if caps.StructuredOutput != nil {
		properties["supportsJsonSchemaOutput"] = csvBool(caps.StructuredOutput)
	}
	// supportsNativeWebSearch: the CSV webSearch cell is the primary evidence, a
	// missing cell falls through to the protocol/family evidence rules (issue
	// #761), and a wire that cannot carry a native search construct (first-party
	// OpenAI Chat Completions on a non-search model) stays false.
	rowProvider := strings.TrimSpace(providerID)
	if rowProvider == "" {
		rowProvider = model.Provider
	}
	if supported, provided := NativeWebSearchSupportForEndpoint(rowProvider, baseURL, model.ID, apiType, model, true); provided {
		properties["supportsNativeWebSearch"] = supported
	}
	options := map[string]any{}
	if caps.MaxOutput != nil {
		options["maxOutputTokens"] = map[string]any{"max": maxOutput}
	}
	if levels, patches := csvReasoningLevelSpec(caps); len(levels) > 0 {
		options["reasoningLevel"] = map[string]any{"values": stringSliceAny(levels), "map": patches}
	}
	config := map[string]any{
		"providerType": family,
		"properties":   properties,
		"pricing":      csvPricingConfig(model.Pricing),
		"taxonomy": map[string]any{
			"kind":          string(model.Kind),
			"subcategories": stringSliceAny(subcategoriesToStrings(model.Subcategories)),
		},
	}
	if len(options) > 0 {
		config["options"] = options
	}
	return config
}

// CSVModelConfig renders the ready-to-save providerModelRules config for one
// exact catalog match. It is the lookup endpoint's `config` value and the UI's
// apply-defaults payload: a sparse model config that the models document can
// store as one providerModelRules entry. It never carries a credential or an
// endpoint.
func (c *CSVCatalog) CSVModelConfig(model CSVModel) map[string]any {
	return csvModelConfig(model)
}

// csvReasoningLevelSpec maps the CSV reasoning effort values onto Keel's
// unified reasoning vocabulary. "none" becomes "off"; every other published
// effort value is already in the vocabulary (minimal|low|medium|high|xhigh|max).
// When the CSV publishes no effort vocabulary (toggle/budget_tokens only) or
// reasoning is false, no level spec is emitted: the baseline/protocol rules
// keep their existing vocabulary rather than inventing levels upstream never
// published. The per-level patches stay empty and merge with the protocol map
// rules (which supply the wire patches per API type).
func csvReasoningLevelSpec(caps CSVCapabilities) ([]string, map[string]any) {
	if caps.ReasoningEffort == nil || len(caps.ReasoningEffort.Values) == 0 {
		return nil, nil
	}
	if caps.Reasoning != nil && !*caps.Reasoning {
		return nil, nil
	}
	seen := map[string]struct{}{}
	for _, raw := range caps.ReasoningEffort.Values {
		level := raw
		if raw == "none" {
			level = "off"
		}
		if !validReasoningLevel(level) {
			continue
		}
		seen[level] = struct{}{}
	}
	levels := make([]string, 0, len(seen))
	for _, level := range reasoningLevels {
		if _, ok := seen[level]; ok {
			levels = append(levels, level)
		}
	}
	patches := make(map[string]any, len(levels))
	for _, level := range levels {
		patches[level] = map[string]any{}
	}
	return levels, patches
}

func csvModelFamily(model CSVModel) string {
	hasSub := func(want Subcategory) bool {
		for _, sub := range model.Subcategories {
			if sub == want {
				return true
			}
		}
		return false
	}
	switch model.Kind {
	case ProviderKindLLM:
		return ProviderTypeLLM
	case ProviderKindRealtime:
		return ProviderTypeRealtime
	case ProviderKindImage:
		return ProviderTypeImage
	case ProviderKindVideo:
		return ProviderTypeVideo
	case ProviderKindEmbedding:
		return "embedding"
	case ProviderKindAudio:
		switch {
		case hasSub(SubcategoryTTS):
			return ProviderTypeTTS
		case hasSub(SubcategoryASR):
			return ProviderTypeSTT
		default:
			return "audio"
		}
	case ProviderKindSystemOne:
		if hasSub(SubcategoryRerank) {
			return "rerank"
		}
		return ProviderTypeDecision
	default:
		return ""
	}
}

func csvBool(value *bool) bool {
	return value != nil && *value
}

func csvPricingConfig(pricing CSVPricing) map[string]any {
	out := map[string]any{
		"currency": pricing.Currency,
		"unit":     pricing.Unit,
	}
	if pricing.Baseline != nil {
		out["baseline"] = csvPriceLineMap(*pricing.Baseline)
	}
	if len(pricing.Tiers) > 0 {
		tiers := make([]any, 0, len(pricing.Tiers))
		for _, tier := range pricing.Tiers {
			tiers = append(tiers, map[string]any{
				"minContextTokens": tier.MinContextTokens,
				"baseline":         csvPriceLineMap(tier.Baseline),
				"source":           tier.Source,
			})
		}
		out["tiers"] = tiers
	}
	if pricing.Source != "" {
		out["source"] = pricing.Source
	}
	if len(pricing.Raw) > 0 {
		out["raw"] = cloneJSONMap(pricing.Raw)
	}
	return out
}

func csvPriceLineMap(line PriceLine) map[string]any {
	out := map[string]any{}
	set := func(key string, value *float64) {
		if value != nil {
			out[key] = *value
		}
	}
	set("input", line.Input)
	set("output", line.Output)
	set("cacheRead", line.CacheRead)
	set("cacheWrite", line.CacheWrite)
	set("reasoning", line.Reasoning)
	set("inputAudio", line.InputAudio)
	set("outputAudio", line.OutputAudio)
	return out
}

func subcategoriesToStrings(values []Subcategory) []string {
	out := make([]string, len(values))
	for i, value := range values {
		out[i] = string(value)
	}
	return out
}

func stringSliceAny(values []string) []any {
	out := make([]any, len(values))
	for i, value := range values {
		out[i] = value
	}
	return out
}

// csvProbeFacts maps one CSV model onto the probe capability vocabulary.
// Absent upstream cells stay nil so the probe merge can tell "not published"
// from a published false.
func csvProbeFacts(model CSVModel) ProbeModelFacts {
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
	if caps.ReasoningEffort != nil && len(caps.ReasoningEffort.Values) > 0 {
		levels, _ := csvReasoningLevelSpec(caps)
		if len(levels) > 0 {
			if facts.Reasoning == nil {
				facts.Reasoning = &ReasoningFacts{Supported: true}
			}
			facts.Reasoning.Levels = levels
		}
	}
	if len(caps.InputModalities) > 0 {
		facts.InputModalities = append([]string(nil), caps.InputModalities...)
	}
	if caps.ToolCall != nil {
		value := *caps.ToolCall
		facts.SupportsTools = &value
	}
	return facts
}
