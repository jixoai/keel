package modelcfg

// Capability discovery merge tests (change keel-provider-probe-capabilities,
// issue #76). They pin the precedence chain — user declaration > upstream
// fields > built-in catalog > conservative default — the source each row
// reports, and the fact that nothing is fabricated for a model nobody
// described.

import (
	"encoding/json"
	"strings"
	"testing"
)

func boolPtr(value bool) *bool { return &value }

func TestCatalogModelFactsNamesCatalogModels(t *testing.T) {
	facts, named := CatalogModelFacts("openai", APITypeOpenAIResponses, "gpt-5")
	if !named {
		t.Fatal("the embedded catalog declares openai/gpt-5")
	}
	if facts.ContextWindow != 128000 || facts.MaxOutputTokens != 8192 {
		t.Fatalf("catalog facts = %+v, want the baseline 128K/8K", facts)
	}
	if facts.Reasoning == nil || len(facts.Reasoning.Levels) != 4 {
		t.Fatalf("catalog reasoning = %+v", facts.Reasoning)
	}
	if facts.SupportsTools == nil || !*facts.SupportsTools {
		t.Fatalf("catalog tools = %+v", facts.SupportsTools)
	}
}

func TestCatalogModelFactsMatchesByIdOrProtocol(t *testing.T) {
	// A tenant gateway the catalog does not know still finds a catalog provider
	// of the same protocol serving the same model.
	facts, named := CatalogModelFacts("tenant-gw", APITypeAnthropicMessages, "claude-sonnet-4-5")
	if !named || facts.ContextWindow != 128000 {
		t.Fatalf("protocol match = %+v named=%v", facts, named)
	}
	// The same id under a different protocol is not a catalog fact: the id
	// alone never routes a model.
	if _, named := CatalogModelFacts("tenant-gw", APITypeOpenAIChatCompletions, "claude-sonnet-4-5"); named {
		t.Fatal("a model id must only match a catalog provider of the same protocol")
	}
	if _, named := CatalogModelFacts("tenant-gw", APITypeOpenAIChatCompletions, "brand-new-model"); named {
		t.Fatal("an unknown model must not match the catalog")
	}
}

func TestBuildProbeModelsHeuristicRowIsConservative(t *testing.T) {
	rows := BuildProbeModels("tenant-gw", APITypeOpenAIChatCompletions, []ProbeModelInput{{
		ModelID: "mystery-model",
	}})
	if len(rows) != 1 {
		t.Fatalf("rows = %+v", rows)
	}
	row := rows[0]
	if row.Source != ProbeSourceHeuristic {
		t.Fatalf("source = %q, want heuristic", row.Source)
	}
	if row.ContextWindow != HeuristicContextWindow || row.MaxOutputTokens != HeuristicMaxOutputTokens {
		t.Fatalf("heuristic limits = %d/%d", row.ContextWindow, row.MaxOutputTokens)
	}
	if row.SupportsReasoning || len(row.ReasoningLevels) != 0 {
		t.Fatalf("an unknown model must not promise reasoning: %+v", row)
	}
	if row.SupportsImage || row.SupportsTools {
		t.Fatalf("an unknown model must not promise image/tools: %+v", row)
	}
}

func TestBuildProbeModelsUpstreamBeatsCatalog(t *testing.T) {
	rows := BuildProbeModels("openai", APITypeOpenAIResponses, []ProbeModelInput{{
		ModelID: "gpt-5",
		Upstream: &ProbeModelFacts{
			ContextWindow:   400000,
			MaxOutputTokens: 32000,
			Reasoning:       &ReasoningFacts{Supported: true, Levels: []string{"high", "low"}},
			InputModalities: []string{"text", "image"},
			SupportsTools:   boolPtr(true),
		},
	}})
	row := rows[0]
	if row.Source != ProbeSourceUpstream {
		t.Fatalf("source = %q, want upstream", row.Source)
	}
	if row.ContextWindow != 400000 || row.MaxOutputTokens != 32000 {
		t.Fatalf("upstream limits must win over the catalog: %+v", row)
	}
	if !row.SupportsReasoning || strings.Join(row.ReasoningLevels, ",") != "low,high" {
		t.Fatalf("levels must be the runtime's ascending set: %+v", row)
	}
	if !row.SupportsImage || !row.SupportsTools {
		t.Fatalf("upstream flags = %+v", row)
	}
}

func TestBuildProbeModelsCatalogFillsUpstreamGaps(t *testing.T) {
	rows := BuildProbeModels("openai", APITypeOpenAIResponses, []ProbeModelInput{{
		ModelID: "gpt-5",
		// The upstream published only the context window: everything else falls
		// back to the catalog. The label stays the strongest contributor.
		Upstream: &ProbeModelFacts{ContextWindow: 400000},
	}})
	row := rows[0]
	if row.Source != ProbeSourceUpstream {
		t.Fatalf("source = %q, want upstream (the strongest contributor)", row.Source)
	}
	if row.ContextWindow != 400000 {
		t.Fatalf("contextWindow = %d, want the upstream value", row.ContextWindow)
	}
	if row.MaxOutputTokens != 8192 {
		t.Fatalf("maxOutputTokens = %d, want the catalog's 8K gap filler", row.MaxOutputTokens)
	}
	if !row.SupportsTools {
		t.Fatal("the catalog gap filler must keep tool support")
	}
	if got := strings.Join(row.ReasoningLevels, ","); got != "off,low,medium,high" {
		t.Fatalf("reasoning levels = %q, want the catalog vocabulary", got)
	}
}

func TestBuildProbeModelsCatalogRowWithoutUpstreamFacts(t *testing.T) {
	rows := BuildProbeModels("openai", APITypeOpenAIResponses, []ProbeModelInput{{ModelID: "gpt-5"}})
	row := rows[0]
	if row.Source != ProbeSourceCatalog {
		t.Fatalf("source = %q, want catalog", row.Source)
	}
	if row.ContextWindow != 128000 {
		t.Fatalf("contextWindow = %d", row.ContextWindow)
	}
}

func TestBuildProbeModelsUserDeclarationWinsEveryGroup(t *testing.T) {
	// A resolved document view plus the declaration groups it states: the
	// document's numbers win over both upstream and catalog.
	declared := &ProbeModelFacts{
		ContextWindow:   64000,
		MaxOutputTokens: 2048,
		Reasoning:       &ReasoningFacts{Supported: false},
		InputModalities: []string{"text"},
		SupportsTools:   boolPtr(false),
	}
	rows := BuildProbeModels("openai", APITypeOpenAIResponses, []ProbeModelInput{{
		ModelID: "gpt-5",
		Upstream: &ProbeModelFacts{
			ContextWindow:   400000,
			MaxOutputTokens: 32000,
			Reasoning:       &ReasoningFacts{Supported: true, Levels: []string{"high"}},
			InputModalities: []string{"text", "image"},
			SupportsTools:   boolPtr(true),
		},
		Declared: declared,
		Declaration: ModelDeclaration{
			ContextWindow:   true,
			MaxOutputTokens: true,
			Reasoning:       true,
			Image:           true,
			Tools:           true,
		},
	}})
	row := rows[0]
	if row.Source != ProbeSourceUser {
		t.Fatalf("source = %q, want user", row.Source)
	}
	if row.ContextWindow != 64000 || row.MaxOutputTokens != 2048 {
		t.Fatalf("a declared limit must win: %+v", row)
	}
	if row.SupportsReasoning || len(row.ReasoningLevels) != 0 {
		t.Fatalf("declared no-reasoning must win: %+v", row)
	}
	if row.SupportsImage || row.SupportsTools {
		t.Fatalf("declared flags must win: %+v", row)
	}
}

func TestBuildProbeModelsPartialDeclarationLeavesOtherGroups(t *testing.T) {
	// The document declares only the context window; the upstream's other facts
	// must survive, and the label is the strongest contributor (user).
	rows := BuildProbeModels("tenant-gw", APITypeOpenAIChatCompletions, []ProbeModelInput{{
		ModelID: "mystery-model",
		Upstream: &ProbeModelFacts{
			MaxOutputTokens: 16000,
			Reasoning:       &ReasoningFacts{Supported: true, Levels: []string{"medium"}},
			SupportsTools:   boolPtr(true),
		},
		Declared:    &ProbeModelFacts{ContextWindow: 32000},
		Declaration: ModelDeclaration{ContextWindow: true},
	}})
	row := rows[0]
	if row.Source != ProbeSourceUser {
		t.Fatalf("source = %q, want user", row.Source)
	}
	if row.ContextWindow != 32000 {
		t.Fatalf("declared contextWindow = %d", row.ContextWindow)
	}
	if row.MaxOutputTokens != 16000 || !row.SupportsReasoning || !row.SupportsTools {
		t.Fatalf("undeclared groups must fall through to the upstream: %+v", row)
	}
}

func TestBuildProbeModelsIgnoresDeclaredWithoutGroups(t *testing.T) {
	// A resolved view with no exact capability rule (a pricing-only rule, or a
	// baseline model) must not be credited with its merged facts.
	rows := BuildProbeModels("tenant-gw", APITypeOpenAIChatCompletions, []ProbeModelInput{{
		ModelID:     "mystery-model",
		Declared:    &ProbeModelFacts{ContextWindow: 128000, MaxOutputTokens: 8192},
		Declaration: ModelDeclaration{},
	}})
	if rows[0].Source != ProbeSourceHeuristic {
		t.Fatalf("source = %q; a rule that declares no capability must not label the row", rows[0].Source)
	}
}

func TestExactModelDeclarationReadsTheDocument(t *testing.T) {
	document := json.RawMessage(`{"providers":[{"id":"gw","api":{"type":"openai-chat-completions","baseUrl":"https://gw.example/v1"},
		"access":{"type":"api-key","env":"GW_KEY"},"modelIds":["m1","m2"]}],
		"providerModelRules":[
			{"providerId":"gw","modelId":"m1","config":{"properties":{"contextWindow":65536,"inputFormat":{"image":true}},
			 "options":{"maxOutputTokens":{"max":4096},"reasoningLevel":{"values":["off","high"],"map":{"off":{},"high":{}}}}}},
			{"providerId":"gw","modelId":"m2","config":{"pricing":{"currency":"USD","input":0.1}}}]}`)
	m1 := ExactModelDeclaration(document, "gw", APITypeOpenAIChatCompletions, "https://gw.example/v1", "m1")
	if !m1.Capability() || !m1.ContextWindow || !m1.MaxOutputTokens || !m1.Reasoning || !m1.Image {
		t.Fatalf("m1 declaration = %+v", m1)
	}
	// The rule states no supportsToolCall, so tools is not a declaration.
	if m1.Tools {
		t.Fatalf("m1.tools = true; a rule without supportsToolCall must not claim it")
	}
	m2 := ExactModelDeclaration(document, "gw", APITypeOpenAIChatCompletions, "https://gw.example/v1", "m2")
	if m2.Capability() {
		t.Fatalf("a pricing-only rule declares no capability: %+v", m2)
	}
	if unknown := ExactModelDeclaration(document, "gw", APITypeOpenAIChatCompletions, "https://gw.example/v1", "nope"); unknown.Capability() {
		t.Fatalf("an unnamed model declares nothing: %+v", unknown)
	}
	if nilDoc := ExactModelDeclaration(nil, "gw", APITypeOpenAIChatCompletions, "https://gw.example/v1", "m1"); nilDoc.Capability() {
		t.Fatalf("a nil document declares nothing: %+v", nilDoc)
	}
}

// exactDeclarationDocument builds a tenant models document with one provider
// and the supplied rule layers. The provider's base URL is the one the site
// rule tests match against.
func exactDeclarationDocument(t *testing.T, rules map[string]any) []byte {
	t.Helper()
	doc := map[string]any{
		"schemaVersion": 1,
		"providers": []any{
			testProvider("gw", APITypeOpenAIChatCompletions, "https://gw.example/v1", "GW_KEY", "m1", "m2"),
		},
	}
	for key, value := range rules {
		doc[key] = value
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal document: %v", err)
	}
	return raw
}

// declaredGroupsOf is the test's independent reading of the execution config:
// which groups the merged rule map states. It deliberately does not call the
// production helper, so a regression in the production helper cannot hide
// behind the same logic.
func declaredGroupsOf(config map[string]any) ModelDeclaration {
	var groups ModelDeclaration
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
		if value, ok := options["maxOutputTokens"]; ok && value != nil {
			groups.MaxOutputTokens = true
		}
		if value, ok := options["reasoningLevel"]; ok && value != nil {
			groups.Reasoning = true
		}
	}
	return groups
}

func TestExactModelDeclarationReadsGlobalModelRules(t *testing.T) {
	document := exactDeclarationDocument(t, map[string]any{
		"modelRules": []any{map[string]any{
			"match": "m1",
			"config": map[string]any{"properties": map[string]any{
				"contextWindow":    32000,
				"supportsToolCall": false,
			}},
		}},
	})
	declaration := ExactModelDeclaration(document, "gw", APITypeOpenAIChatCompletions, "https://gw.example/v1", "m1")
	if !declaration.ContextWindow || !declaration.Tools {
		t.Fatalf("global modelRules declaration = %+v, want contextWindow+tools", declaration)
	}
	if declaration.MaxOutputTokens || declaration.Reasoning || declaration.Image {
		t.Fatalf("groups the rule does not state must not be declared: %+v", declaration)
	}
	// The rule is model-specific: the sibling model is not declared.
	if sibling := ExactModelDeclaration(document, "gw", APITypeOpenAIChatCompletions, "https://gw.example/v1", "m2"); sibling.Capability() {
		t.Fatalf("a rule for m1 must not declare m2: %+v", sibling)
	}
}

func TestExactModelDeclarationIgnoresGlobModelRules(t *testing.T) {
	// A wildcard names a family, not this model: it is a baseline, not an
	// exact declaration, even though it would execute.
	document := exactDeclarationDocument(t, map[string]any{
		"modelRules": []any{map[string]any{
			"match": "m*",
			"config": map[string]any{"properties": map[string]any{
				"contextWindow":    32000,
				"supportsToolCall": false,
			}},
		}},
	})
	declaration := ExactModelDeclaration(document, "gw", APITypeOpenAIChatCompletions, "https://gw.example/v1", "m1")
	if declaration.Capability() {
		t.Fatalf("a glob rule is not an exact declaration: %+v", declaration)
	}
}

func TestExactModelDeclarationMatchesModelAPIRules(t *testing.T) {
	document := exactDeclarationDocument(t, map[string]any{
		"modelApiRules": []any{map[string]any{
			"match":   "m1",
			"apiType": APITypeOpenAIChatCompletions,
			"config": map[string]any{"options": map[string]any{
				"maxOutputTokens": map[string]any{"max": 2048},
			}},
		}},
	})
	declaration := ExactModelDeclaration(document, "gw", APITypeOpenAIChatCompletions, "https://gw.example/v1", "m1")
	if !declaration.MaxOutputTokens || declaration.Capability() != declaration.MaxOutputTokens {
		t.Fatalf("matching modelApiRules declaration = %+v", declaration)
	}
	// The same rule must not declare the model under a different protocol.
	if other := ExactModelDeclaration(document, "gw", APITypeAnthropicMessages, "https://gw.example/v1", "m1"); other.Capability() {
		t.Fatalf("a modelApiRules rule does not match another apiType: %+v", other)
	}
}

func TestExactModelDeclarationMatchesSiteRules(t *testing.T) {
	document := exactDeclarationDocument(t, map[string]any{
		"siteRules": []any{map[string]any{
			"match":   "m1",
			"baseUrl": "HTTPS://GW.Example/v1/",
			"config": map[string]any{"properties": map[string]any{
				"inputFormat": map[string]any{"image": true},
			}},
		}},
	})
	// The rule's base URL is normalized (scheme/host case, trailing slash).
	declaration := ExactModelDeclaration(document, "gw", APITypeOpenAIChatCompletions, "https://gw.example/v1", "m1")
	if !declaration.Image || declaration.Capability() != declaration.Image {
		t.Fatalf("matching siteRules declaration = %+v", declaration)
	}
	// A different base URL is a different site and must not match.
	if other := ExactModelDeclaration(document, "gw", APITypeOpenAIChatCompletions, "https://gw.example/v2", "m1"); other.Capability() {
		t.Fatalf("a siteRules rule must not match another base URL: %+v", other)
	}
}

func TestExactModelDeclarationProviderRuleOverridesGlobal(t *testing.T) {
	document := exactDeclarationDocument(t, map[string]any{
		"modelRules": []any{map[string]any{
			"match": "m1",
			"config": map[string]any{"properties": map[string]any{
				"contextWindow":    32000,
				"supportsToolCall": true,
			}},
		}},
		"providerModelRules": []any{map[string]any{
			"providerId": "gw",
			"modelId":    "m1",
			"config": map[string]any{"properties": map[string]any{
				"contextWindow": 64000,
			}},
		}},
	})
	declaration := ExactModelDeclaration(document, "gw", APITypeOpenAIChatCompletions, "https://gw.example/v1", "m1")
	if !declaration.ContextWindow || !declaration.Tools {
		t.Fatalf("provider rule must merge over the global rule: %+v", declaration)
	}

	// The precedence is the executor's: the provider rule's value wins while
	// the global rule's other group survives.
	doc, err := decodeJSONObject(document)
	if err != nil {
		t.Fatalf("decode document: %v", err)
	}
	decoded, err := decodeDocument(doc)
	if err != nil {
		t.Fatalf("decode rules: %v", err)
	}
	config, _ := evaluateModelConfig(ProviderConfig{
		ID:  "gw",
		API: API{Type: APITypeOpenAIChatCompletions, BaseURL: "https://gw.example/v1"},
	}, "m1", decoded)
	executed, err := decodeModelConfig(config)
	if err != nil {
		t.Fatalf("decode executed config: %v", err)
	}
	if executed.Properties.ContextWindow != 64000 {
		t.Fatalf("executed contextWindow = %d, want the provider rule's 64000", executed.Properties.ContextWindow)
	}
	if !executed.Properties.SupportsToolCall {
		t.Fatal("executed supportsToolCall = false, want the global rule's true")
	}
}

func TestExactModelDeclarationNullClearIsNotADeclaration(t *testing.T) {
	// The global rule states two groups; the provider rule clears the context
	// window. Clearing is an instruction, not a declaration: the group must not
	// be credited to the user layer, while the surviving group still is.
	document := exactDeclarationDocument(t, map[string]any{
		"modelRules": []any{map[string]any{
			"match": "m1",
			"config": map[string]any{"properties": map[string]any{
				"contextWindow":    32000,
				"supportsToolCall": false,
			}},
		}},
		"providerModelRules": []any{map[string]any{
			"providerId": "gw",
			"modelId":    "m1",
			"config": map[string]any{"properties": map[string]any{
				"contextWindow": nil,
			}},
		}},
	})
	declaration := ExactModelDeclaration(document, "gw", APITypeOpenAIChatCompletions, "https://gw.example/v1", "m1")
	if declaration.ContextWindow {
		t.Fatalf("a null clear must not be declared as a context window: %+v", declaration)
	}
	if !declaration.Tools || declaration.Capability() != declaration.Tools {
		t.Fatalf("the surviving global group must still be declared: %+v", declaration)
	}

	// A document whose only rule clears a group declares no capability at all.
	onlyClear := exactDeclarationDocument(t, map[string]any{
		"providerModelRules": []any{map[string]any{
			"providerId": "gw",
			"modelId":    "m1",
			"config":     map[string]any{"properties": map[string]any{"contextWindow": nil}},
		}},
	})
	if cleared := ExactModelDeclaration(onlyClear, "gw", APITypeOpenAIChatCompletions, "https://gw.example/v1", "m1"); cleared.Capability() {
		t.Fatalf("a clearing-only rule declares nothing: %+v", cleared)
	}
}

func TestExactModelDeclarationAgreesWithTheExecutedConfig(t *testing.T) {
	// Every layer contributes to m1 with an exact rule; the declaration's group
	// set must equal the group set of the config the resolver would decode.
	// m2 has one global group only.
	document := exactDeclarationDocument(t, map[string]any{
		"modelRules": []any{
			map[string]any{"match": "m1", "config": map[string]any{"properties": map[string]any{
				"contextWindow": 32000,
			}}},
			map[string]any{"match": "m2", "config": map[string]any{"properties": map[string]any{
				"supportsToolCall": false,
			}}},
		},
		"modelApiRules": []any{map[string]any{
			"match":   "m1",
			"apiType": APITypeOpenAIChatCompletions,
			"config": map[string]any{"options": map[string]any{
				"reasoningLevel": map[string]any{"values": anyStrings("off", "high")},
			}},
		}},
		"siteRules": []any{map[string]any{
			"match":   "m1",
			"baseUrl": "https://gw.example/v1",
			"config": map[string]any{"properties": map[string]any{
				"inputFormat": map[string]any{"image": true},
			}},
		}},
		"providerModelRules": []any{map[string]any{
			"providerId": "gw",
			"modelId":    "m1",
			"config": map[string]any{"options": map[string]any{
				"maxOutputTokens": map[string]any{"max": 2048},
			}},
		}},
	})
	doc, err := decodeJSONObject(document)
	if err != nil {
		t.Fatalf("decode document: %v", err)
	}
	decoded, err := decodeDocument(doc)
	if err != nil {
		t.Fatalf("decode rules: %v", err)
	}
	provider := ProviderConfig{
		ID:  "gw",
		API: API{Type: APITypeOpenAIChatCompletions, BaseURL: "https://gw.example/v1"},
	}
	for _, modelID := range []string{"m1", "m2"} {
		config, _ := evaluateModelConfig(provider, modelID, decoded)
		want := declaredGroupsOf(config)
		got := ExactModelDeclaration(document, "gw", provider.API.Type, provider.API.BaseURL, modelID)
		if got != want {
			t.Fatalf("%s declaration = %+v, executed config groups = %+v (config %#v)", modelID, got, want, config)
		}
	}
}

func TestBuildProbeModelsSkipsEmptyIDs(t *testing.T) {
	rows := BuildProbeModels("gw", APITypeOpenAIChatCompletions, []ProbeModelInput{
		{ModelID: "  "},
		{ModelID: "keep-me"},
	})
	if len(rows) != 1 || rows[0].ModelID != "keep-me" {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestProbeSourcesAreDistinctTokens(t *testing.T) {
	values := []string{ProbeSourceUser, ProbeSourceUpstream, ProbeSourceCatalog, ProbeSourceHeuristic}
	seen := map[string]struct{}{}
	for _, value := range values {
		if value == "" {
			t.Fatal("a source token must not be empty")
		}
		if _, duplicate := seen[value]; duplicate {
			t.Fatalf("duplicate source token %q", value)
		}
		seen[value] = struct{}{}
		if strings.TrimSpace(value) != value || strings.ToLower(value) != value {
			t.Fatalf("source token %q must be a lowercase token", value)
		}
	}
}
