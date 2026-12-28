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
	if facts.ContextWindow != 400000 || facts.MaxOutputTokens != 128000 {
		t.Fatalf("catalog facts = %+v, want the CSV 400K/128K", facts)
	}
	if facts.Reasoning == nil || !facts.Reasoning.Supported {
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
	if row.MaxOutputTokens != 128000 {
		t.Fatalf("maxOutputTokens = %d, want the CSV catalog's 128K gap filler", row.MaxOutputTokens)
	}
	if !row.SupportsTools {
		t.Fatal("the catalog gap filler must keep tool support")
	}
	if got := strings.Join(row.ReasoningLevels, ","); got != "minimal,low,medium,high" {
		t.Fatalf("reasoning levels = %q, want the CSV effort vocabulary", got)
	}
}

func TestBuildProbeModelsCatalogRowWithoutUpstreamFacts(t *testing.T) {
	rows := BuildProbeModels("openai", APITypeOpenAIResponses, []ProbeModelInput{{ModelID: "gpt-5"}})
	row := rows[0]
	if row.Source != ProbeSourceCatalog {
		t.Fatalf("source = %q, want catalog", row.Source)
	}
	if row.ContextWindow != 400000 || row.MaxOutputTokens != 128000 {
		t.Fatalf("contextWindow/maxOutput = %d/%d, want the CSV 400K/128K", row.ContextWindow, row.MaxOutputTokens)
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

func TestExactModelDeclarationIgnoresGlobSiteRules(t *testing.T) {
	// A wildcard site rule names a family at a site, exactly like a wildcard
	// modelRules entry names a family globally: it executes, but it is not an
	// exact declaration about this model.
	document := exactDeclarationDocument(t, map[string]any{
		"siteRules": []any{map[string]any{
			"match":   "m*",
			"baseUrl": "https://gw.example/v1",
			"config": map[string]any{"properties": map[string]any{
				"contextWindow":    32000,
				"supportsToolCall": false,
			}},
		}},
	})
	declaration := ExactModelDeclaration(document, "gw", APITypeOpenAIChatCompletions, "https://gw.example/v1", "m1")
	if declaration.Capability() {
		t.Fatalf("a glob site rule is a family rule, not an exact declaration: %+v", declaration)
	}
}

func TestExactModelDeclarationReportsClearedGroups(t *testing.T) {
	// The global rule states two groups; the provider rule clears one. A clear
	// is not a declaration (the group must keep falling through), but it is an
	// instruction the probe must carry: once the row is user-sourced by the
	// surviving group, the cleared group executes as its zero value.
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
			"config":     map[string]any{"properties": map[string]any{"contextWindow": nil}},
		}},
	})
	declaration := ExactModelDeclaration(document, "gw", APITypeOpenAIChatCompletions, "https://gw.example/v1", "m1")
	if declaration.ContextWindow {
		t.Fatalf("a cleared group is not declared: %+v", declaration)
	}
	if !declaration.Cleared.ContextWindow || declaration.Cleared.Tools || declaration.Cleared.Image ||
		declaration.Cleared.Reasoning || declaration.Cleared.MaxOutputTokens {
		t.Fatalf("cleared set = %+v, want only contextWindow", declaration.Cleared)
	}
	if !declaration.Tools || declaration.Capability() != declaration.Tools {
		t.Fatalf("the surviving global group must still be declared: %+v", declaration)
	}

	// A later exact rule restores the group: it is declared, not cleared.
	restored := exactDeclarationDocument(t, map[string]any{
		"providerModelRules": []any{
			map[string]any{"providerId": "gw", "modelId": "m1", "config": map[string]any{
				"properties": map[string]any{"contextWindow": nil},
			}},
			map[string]any{"providerId": "gw", "modelId": "m1", "config": map[string]any{
				"properties": map[string]any{"contextWindow": 64000},
			}},
		},
	})
	if got := ExactModelDeclaration(restored, "gw", APITypeOpenAIChatCompletions, "https://gw.example/v1", "m1"); !got.ContextWindow || got.Cleared.ContextWindow {
		t.Fatalf("a restored group is declared, not cleared: %+v", got)
	}

	// A clear-only rule declares nothing but still reports the clear, which is
	// what makes the row fall through entirely instead of claiming the group.
	onlyClear := exactDeclarationDocument(t, map[string]any{
		"providerModelRules": []any{map[string]any{
			"providerId": "gw",
			"modelId":    "m1",
			"config":     map[string]any{"properties": map[string]any{"contextWindow": nil}},
		}},
	})
	cleared := ExactModelDeclaration(onlyClear, "gw", APITypeOpenAIChatCompletions, "https://gw.example/v1", "m1")
	if cleared.Capability() {
		t.Fatalf("a clearing-only rule declares nothing: %+v", cleared)
	}
	if !cleared.Cleared.ContextWindow {
		t.Fatalf("a clearing-only rule still reports the cleared group: %+v", cleared)
	}
}

// TestExactModelDeclarationAgreesWithResolvedExecution checks the declaration
// against the real resolver (catalog baseline + tenant overlay), not against a
// second copy of the merge logic. Every group the declaration claims must equal
// what resolution.Find says executes; every cleared group must be the zero
// value the view resolves to.
func TestExactModelDeclarationAgreesWithResolvedExecution(t *testing.T) {
	document := exactDeclarationDocument(t, map[string]any{
		"modelRules": []any{
			// m1: declared by every non-glob layer below.
			map[string]any{"match": "m1", "config": map[string]any{"properties": map[string]any{
				"contextWindow": 32000,
			}}},
			// m2: a family glob only; it must stay baseline-derived.
			map[string]any{"match": "m2*", "config": map[string]any{"properties": map[string]any{
				"contextWindow": 32000,
			}}},
			// m4: the later provider rule clears its context window.
			map[string]any{"match": "m4", "config": map[string]any{"properties": map[string]any{
				"contextWindow":    64000,
				"supportsToolCall": true,
			}}},
			// m5: an exact rule states the window and tools; a later family site
			// rule clears the window. The declaration must classify the window
			// as cleared (executed 0), not as declared at the exact rule's
			// 32000, and the surviving tools keep the row user-sourced.
			map[string]any{"match": "m5", "config": map[string]any{"properties": map[string]any{
				"contextWindow":    32000,
				"supportsToolCall": true,
			}}},
		},
		"modelApiRules": []any{map[string]any{
			"match":   "m1",
			"apiType": APITypeOpenAIChatCompletions,
			"config": map[string]any{"options": map[string]any{
				"reasoningLevel": map[string]any{"values": anyStrings("off", "high")},
			}},
		}},
		"siteRules": []any{
			map[string]any{
				"match":   "m1",
				"baseUrl": "https://gw.example/v1",
				"config": map[string]any{"properties": map[string]any{
					"inputFormat": map[string]any{"image": true},
				}},
			},
			map[string]any{
				"match":   "m5*",
				"baseUrl": "https://gw.example/v1",
				"config": map[string]any{"properties": map[string]any{
					"contextWindow": nil,
				}},
			},
		},
		"providerModelRules": []any{
			map[string]any{"providerId": "gw", "modelId": "m1", "config": map[string]any{
				"options": map[string]any{"maxOutputTokens": map[string]any{"max": 2048}},
			}},
			// m3: a clearing-only document; the model itself is introduced by
			// the rule that names it.
			map[string]any{"providerId": "gw", "modelId": "m3", "config": map[string]any{
				"properties": map[string]any{"contextWindow": nil},
			}},
			// m4: contextWindow is cleared after the global rule states it.
			map[string]any{"providerId": "gw", "modelId": "m4", "config": map[string]any{
				"properties": map[string]any{"contextWindow": nil},
			}},
			// m5: introduced by a pricing-only exact rule; the family site rule
			// above is the later statement about its context window.
			map[string]any{"providerId": "gw", "modelId": "m5", "config": map[string]any{
				"pricing": map[string]any{"currency": "USD", "input": 0.1},
			}},
		},
	})
	decoded, err := decodeJSONObject(document)
	if err != nil {
		t.Fatalf("decode document: %v", err)
	}
	cat := loadTestCatalog(t, testCatalogDoc([]any{}))
	resolution := resolveFrom(t, cat, mustOverlay(t, decoded, LegacyAgent{}))
	provider := ProviderConfig{
		ID:  "gw",
		API: API{Type: APITypeOpenAIChatCompletions, BaseURL: "https://gw.example/v1"},
	}

	cases := []struct {
		modelID      string
		wantBaseline bool
		wantUser     bool
	}{
		{"m1", false, true},  // every layer is exact
		{"m2", true, false},  // family glob only
		{"m3", false, false}, // clearing only: no declared group
		{"m4", false, true},  // declared sibling group + cleared window
		{"m5", false, true},  // exact window cleared by a later family site rule
	}
	for _, test := range cases {
		view := mustFindModel(t, resolution, "gw", test.modelID)
		if view.Baseline != test.wantBaseline {
			t.Fatalf("%s baseline = %v, want %v", test.modelID, view.Baseline, test.wantBaseline)
		}
		if test.modelID == "m5" && view.Properties.ContextWindow != 0 {
			t.Fatalf("m5 contextWindow = %d, want the later family site rule's clear (0)", view.Properties.ContextWindow)
		}
		declaration := ExactModelDeclaration(document, "gw", provider.API.Type, provider.API.BaseURL, test.modelID)
		if got := declaration.Capability(); got != test.wantUser {
			t.Fatalf("%s declaration = %+v, capability = %v, want %v", test.modelID, declaration, got, test.wantUser)
		}
		facts := ProbeModelFacts{
			ContextWindow:   view.Properties.ContextWindow,
			MaxOutputTokens: view.Options.MaxOutputTokens.Max,
			Reasoning: &ReasoningFacts{
				Supported: len(view.Options.ReasoningLevel.Values) > 0,
				Levels:    append([]string{}, view.Options.ReasoningLevel.Values...),
			},
			SupportsTools: &view.Properties.SupportsToolCall,
		}
		if view.Properties.InputFormat.Image {
			facts.InputModalities = []string{"image"}
		}
		row := BuildProbeModels("gw", provider.API.Type, []ProbeModelInput{{
			ModelID:     test.modelID,
			Declared:    &facts,
			Declaration: declaration,
		}})[0]
		if test.wantUser && row.Source != ProbeSourceUser {
			t.Fatalf("%s source = %q, want user (the declaration is what executes)", test.modelID, row.Source)
		}
		if !test.wantUser && row.Source == ProbeSourceUser {
			t.Fatalf("%s source = %q; a document without a declared group must not claim user", test.modelID, row.Source)
		}
		// Declared groups: the probe reports exactly the resolved value.
		if declaration.ContextWindow && row.ContextWindow != view.Properties.ContextWindow {
			t.Fatalf("%s contextWindow = %d, resolved = %d", test.modelID, row.ContextWindow, view.Properties.ContextWindow)
		}
		if declaration.MaxOutputTokens && row.MaxOutputTokens != view.Options.MaxOutputTokens.Max {
			t.Fatalf("%s maxOutputTokens = %d, resolved = %d", test.modelID, row.MaxOutputTokens, view.Options.MaxOutputTokens.Max)
		}
		if declaration.Reasoning {
			if row.SupportsReasoning != (len(view.Options.ReasoningLevel.Values) > 0) ||
				strings.Join(row.ReasoningLevels, ",") != strings.Join(view.Options.ReasoningLevel.Values, ",") {
				t.Fatalf("%s reasoning = %v %v, resolved = %v", test.modelID, row.SupportsReasoning, row.ReasoningLevels, view.Options.ReasoningLevel.Values)
			}
		}
		if declaration.Image && row.SupportsImage != view.Properties.InputFormat.Image {
			t.Fatalf("%s supportsImage = %v, resolved = %v", test.modelID, row.SupportsImage, view.Properties.InputFormat.Image)
		}
		if declaration.Tools && row.SupportsTools != view.Properties.SupportsToolCall {
			t.Fatalf("%s supportsTools = %v, resolved = %v", test.modelID, row.SupportsTools, view.Properties.SupportsToolCall)
		}
		// Cleared groups: the resolved view executes the zero value. A cleared
		// group is reported as zero on the row too once the row is user-sourced;
		// a clear-only document declares nothing, so its row falls through
		// entirely (the documented boundary of the fix).
		if declaration.Cleared.ContextWindow {
			if view.Properties.ContextWindow != 0 {
				t.Fatalf("%s cleared contextWindow resolved to %d, want 0", test.modelID, view.Properties.ContextWindow)
			}
			if declaration.Capability() && row.ContextWindow != 0 {
				t.Fatalf("%s cleared contextWindow = %d, want the executed 0", test.modelID, row.ContextWindow)
			}
		}
		if declaration.Cleared.MaxOutputTokens && view.Options.MaxOutputTokens.Max != 0 {
			t.Fatalf("%s cleared maxOutputTokens resolved to %d, want 0", test.modelID, view.Options.MaxOutputTokens.Max)
		}
		if declaration.Cleared.Reasoning && len(view.Options.ReasoningLevel.Values) != 0 {
			t.Fatalf("%s cleared reasoning resolved to %v, want none", test.modelID, view.Options.ReasoningLevel.Values)
		}
		if declaration.Cleared.Image && view.Properties.InputFormat.Image {
			t.Fatalf("%s cleared image resolved to true", test.modelID)
		}
		if declaration.Cleared.Tools && view.Properties.SupportsToolCall {
			t.Fatalf("%s cleared tools resolved to true", test.modelID)
		}
		if declaration.Capability() {
			if declaration.Cleared.Reasoning && (row.SupportsReasoning || len(row.ReasoningLevels) != 0) {
				t.Fatalf("%s cleared reasoning row = %v %v, want none", test.modelID, row.SupportsReasoning, row.ReasoningLevels)
			}
			if declaration.Cleared.Image && row.SupportsImage {
				t.Fatalf("%s cleared image reported as supported", test.modelID)
			}
			if declaration.Cleared.Tools && row.SupportsTools {
				t.Fatalf("%s cleared tools reported as supported", test.modelID)
			}
		}
	}
}

// ---- declared zero and nested null clear (issue #106) -----------------------
//
// A group is "stated" only when its operative key carries a value: an output
// limit container without `max`, or a level container without `values`, states
// nothing. And a user-layer group the claim accepted must report its fact even
// when the fact is zero: an explicit 0 is an executed value, not a gap for the
// catalog to fill.

// TestExactModelDeclarationNestedMaxNullIsAClear: the editor's clear path writes
// `options.maxOutputTokens = {max: null}` (a merge-patch clear of the number
// inside the container). The group must be reported cleared, not declared.
func TestExactModelDeclarationNestedMaxNullIsAClear(t *testing.T) {
	document := exactDeclarationDocument(t, map[string]any{
		"providerModelRules": []any{map[string]any{
			"providerId": "gw",
			"modelId":    "m1",
			"config": map[string]any{"options": map[string]any{
				// The editor clears the cap while declaring the window, exactly
				// like web/src/data/probe-capabilities.ts capabilityPatch.
				"maxOutputTokens": map[string]any{"max": nil},
			}, "properties": map[string]any{
				"contextWindow": 64000,
			}},
		}},
	})
	declaration := ExactModelDeclaration(document, "gw", APITypeOpenAIChatCompletions, "https://gw.example/v1", "m1")
	if declaration.MaxOutputTokens {
		t.Fatalf("maxOutputTokens = {max:null} states no limit, yet it was declared: %+v", declaration)
	}
	if !declaration.Cleared.MaxOutputTokens {
		t.Fatalf("cleared set = %+v, want maxOutputTokens (a nested null is a clear)", declaration.Cleared)
	}
	if !declaration.ContextWindow || !declaration.Capability() {
		t.Fatalf("the surviving declared group must keep the row user: %+v", declaration)
	}
	// The captured value must not be the catalog's cap: the declaration states
	// no output limit, so the row falls through that group.
	if declaration.Cleared.Reasoning || declaration.Cleared.ContextWindow ||
		declaration.Cleared.Tools || declaration.Cleared.Image {
		t.Fatalf("cleared set = %+v, want only maxOutputTokens", declaration.Cleared)
	}
}

// TestExactModelDeclarationReasoningValuesStatesTheGroup: `values: null` is a
// clear; `values: []` is a stated "this model exposes no level vocabulary".
func TestExactModelDeclarationReasoningValuesStatesTheGroup(t *testing.T) {
	nullValues := exactDeclarationDocument(t, map[string]any{
		"providerModelRules": []any{map[string]any{
			"providerId": "gw",
			"modelId":    "m1",
			"config": map[string]any{"options": map[string]any{
				"reasoningLevel": map[string]any{"values": nil},
			}, "properties": map[string]any{
				"contextWindow": 64000,
			}},
		}},
	})
	declaration := ExactModelDeclaration(nullValues, "gw", APITypeOpenAIChatCompletions, "https://gw.example/v1", "m1")
	if declaration.Reasoning {
		t.Fatalf("values:null states no level vocabulary, yet reasoning was declared: %+v", declaration)
	}
	if !declaration.Cleared.Reasoning {
		t.Fatalf("cleared set = %+v, want reasoning (values:null is a clear)", declaration.Cleared)
	}
	if !declaration.ContextWindow || !declaration.Capability() {
		t.Fatalf("the surviving declared group must keep the row user: %+v", declaration)
	}

	// An empty array is still a declaration: the document says the model has no
	// level vocabulary, which is a fact, not a gap.
	emptyValues := exactDeclarationDocument(t, map[string]any{
		"providerModelRules": []any{map[string]any{
			"providerId": "gw",
			"modelId":    "m1",
			"config": map[string]any{"options": map[string]any{
				"reasoningLevel": map[string]any{"values": []any{}},
			}},
		}},
	})
	if got := ExactModelDeclaration(emptyValues, "gw", APITypeOpenAIChatCompletions, "https://gw.example/v1", "m1"); !got.Reasoning || got.Cleared.Reasoning {
		t.Fatalf("values:[] is a stated group, not a clear: %+v", got)
	}
}

// TestDeclaredGroupsReadsTheOperativeKey: a container that carries only its
// request-patch map (or only the level map) states no fact for the group AND
// clears nothing — it is addressed through the same operative key, so a
// patch-only rule must fall through rather than be classified as a clear.
func TestDeclaredGroupsReadsTheOperativeKey(t *testing.T) {
	config := map[string]any{
		"options": map[string]any{
			// A limit's fact is `max`; the patch map alone says nothing about
			// the number.
			"maxOutputTokens": map[string]any{"map": map[string]any{"": map[string]any{}}},
			// A level set's fact is `values`; the patch map is how it is sent.
			"reasoningLevel": map[string]any{"map": map[string]any{
				"off":  map[string]any{},
				"high": map[string]any{"reasoning_effort": "high"},
			}},
		},
	}
	groups := declaredGroups(config)
	if groups.MaxOutputTokens || groups.Reasoning {
		t.Fatalf("declaredGroups = %+v; a container without its operative key states nothing", groups)
	}
	// The same shape must not be counted as addressed: a patch-only rule is
	// neither a declaration nor a clear, so the group falls through.
	if addressed := addressedGroups(config); addressed.MaxOutputTokens || addressed.Reasoning {
		t.Fatalf("addressedGroups = %+v; a patch-only container addresses no group", addressed)
	}

	// The stated shapes: a number (including 0) and a present array (including
	// an empty one).
	config["options"] = map[string]any{
		"maxOutputTokens": map[string]any{"max": 0},
		"reasoningLevel":  map[string]any{"values": []any{}},
	}
	groups = declaredGroups(config)
	if !groups.MaxOutputTokens || !groups.Reasoning {
		t.Fatalf("declaredGroups = %+v, want both groups stated", groups)
	}
	if addressed := addressedGroups(config); !addressed.MaxOutputTokens || !addressed.Reasoning {
		t.Fatalf("addressedGroups = %+v, want both groups addressed", addressed)
	}

	// An explicitly null fact key is addressed (that is a clear) while a stated
	// container is addressed through its key too.
	nullKey := map[string]any{"options": map[string]any{
		"maxOutputTokens": map[string]any{"max": nil},
		"reasoningLevel":  map[string]any{"values": nil},
	}}
	if addressed := addressedGroups(nullKey); !addressed.MaxOutputTokens || !addressed.Reasoning {
		t.Fatalf("addressedGroups = %+v; an explicit null operative key is addressed", addressed)
	}
	if groups := declaredGroups(nullKey); groups.MaxOutputTokens || groups.Reasoning {
		t.Fatalf("declaredGroups = %+v; an explicit null states nothing", groups)
	}
}

// TestExactModelDeclarationPatchOnlyContainerIsNotAClear: the review's P1. A
// tenant rule that only rewrites the limit's request patch (`maxOutputTokens:
// {map: …}`) must leave the output group to the catalog: the declaration claims
// nothing for it and clears nothing, because the resolved execution still sends
// the catalog's 8192 with that patch. Before the fix the group was classified as
// cleared, so a user row reported 0 while the view executed 8192.
func TestExactModelDeclarationPatchOnlyContainerIsNotAClear(t *testing.T) {
	const baseURL = "https://gw.example/v1"
	document := map[string]any{
		"schemaVersion": 1,
		"providers": []any{
			testProvider("openai", APITypeOpenAIResponses, baseURL, "OPENAI_KEY", "gpt-5"),
		},
		"providerModelRules": []any{map[string]any{
			"providerId": "openai",
			"modelId":    "gpt-5",
			"config": map[string]any{
				"properties": map[string]any{"contextWindow": 64000},
				"options": map[string]any{"maxOutputTokens": map[string]any{
					"map": map[string]any{"": map[string]any{}, "long": map[string]any{"max_tokens": 2048}},
				}},
			},
		}},
	}
	raw, err := json.Marshal(document)
	if err != nil {
		t.Fatalf("marshal document: %v", err)
	}
	declaration := ExactModelDeclaration(raw, "openai", APITypeOpenAIResponses, baseURL, "gpt-5")
	if declaration.MaxOutputTokens {
		t.Fatalf("a patch-only container states no output limit: %+v", declaration)
	}
	if declaration.Cleared.MaxOutputTokens {
		t.Fatalf("a patch-only container clears nothing: %+v", declaration.Cleared)
	}
	if !declaration.ContextWindow || !declaration.Capability() {
		t.Fatalf("the declared window keeps the row user-sourced: %+v", declaration)
	}

	// The execution view keeps the catalog's limit and its patch map.
	decoded, err := decodeJSONObject(raw)
	if err != nil {
		t.Fatalf("decode document: %v", err)
	}
	// The embedded CSV catalog names openai/gpt-5 (400K context / 128K max):
	// the exact catalog layer supplies the max the rule does not state.
	cat := loadTestCatalog(t, testCatalogDoc([]any{
		testProvider("openai", APITypeOpenAIResponses, baseURL, "OPENAI_KEY", "gpt-5"),
	}))
	resolution := resolveFrom(t, cat, mustOverlay(t, decoded, LegacyAgent{}))
	view := mustFindModel(t, resolution, "openai", "gpt-5")
	if view.Options.MaxOutputTokens.Max != 128000 {
		t.Fatalf("executed max = %d, want the CSV catalog's 128000", view.Options.MaxOutputTokens.Max)
	}

	// The probe row reports that executed number, not a cleared 0.
	row := BuildProbeModels("openai", APITypeOpenAIResponses, []ProbeModelInput{{
		ModelID: "gpt-5",
		Declared: &ProbeModelFacts{
			ContextWindow:   view.Properties.ContextWindow,
			MaxOutputTokens: view.Options.MaxOutputTokens.Max,
			Reasoning: &ReasoningFacts{
				Supported: len(view.Options.ReasoningLevel.Values) > 0,
				Levels:    append([]string{}, view.Options.ReasoningLevel.Values...),
			},
			SupportsTools: &view.Properties.SupportsToolCall,
		},
		Declaration: declaration,
	}})[0]
	if row.MaxOutputTokens != view.Options.MaxOutputTokens.Max {
		t.Fatalf("row max = %d, executed = %d; a patch-only group must fall through", row.MaxOutputTokens, view.Options.MaxOutputTokens.Max)
	}
	// The reasoning vocabulary was never addressed either: it comes from the
	// catalog, so the row keeps its levels.
	if !row.SupportsReasoning || len(row.ReasoningLevels) == 0 {
		t.Fatalf("row reasoning = %v %v, want the catalog vocabulary", row.SupportsReasoning, row.ReasoningLevels)
	}
	if row.ContextWindow != 64000 {
		t.Fatalf("contextWindow = %d, want the declared 64000", row.ContextWindow)
	}
}

// TestBuildProbeModelsReportsDeclaredZeroOverCatalog: a declaration that states
// a zero limit is what would execute, so a user-sourced row reports 0 instead
// of borrowing the catalog's number. The row-assignment order guards ("> 0")
// keep 0 rather than turning it into a gap.
func TestBuildProbeModelsReportsDeclaredZeroOverCatalog(t *testing.T) {
	zero := ProbeModelFacts{ContextWindow: 0, MaxOutputTokens: 0}
	rows := BuildProbeModels("openai", APITypeOpenAIResponses, []ProbeModelInput{{
		ModelID:     "gpt-5",
		Declared:    &zero,
		Declaration: ModelDeclaration{DeclarationGroups: DeclarationGroups{ContextWindow: true, MaxOutputTokens: true}},
	}})
	row := rows[0]
	if row.Source != ProbeSourceUser {
		t.Fatalf("source = %q, want user (the declaration is what executes)", row.Source)
	}
	if row.ContextWindow != 0 || row.MaxOutputTokens != 0 {
		t.Fatalf("declared zeros must not be replaced by the catalog: %+v", row)
	}
}

// TestBuildProbeModelsReportsReasoningValuesEmptyAsStated: `values: []` is a
// declared no-level-vocabulary fact, so the user row reports no reasoning and
// does not inherit the catalog's levels.
func TestBuildProbeModelsReportsReasoningValuesEmptyAsStated(t *testing.T) {
	declared := &ProbeModelFacts{
		ContextWindow: 64000,
		Reasoning:     &ReasoningFacts{Supported: false, Levels: []string{}},
	}
	rows := BuildProbeModels("openai", APITypeOpenAIResponses, []ProbeModelInput{{
		ModelID:     "gpt-5",
		Declared:    declared,
		Declaration: ModelDeclaration{DeclarationGroups: DeclarationGroups{ContextWindow: true, Reasoning: true}},
	}})
	row := rows[0]
	if row.Source != ProbeSourceUser {
		t.Fatalf("source = %q, want user", row.Source)
	}
	if row.SupportsReasoning || len(row.ReasoningLevels) != 0 {
		t.Fatalf("values:[] is a stated empty vocabulary, not a catalog gap: %+v", row)
	}
}

// TestBuildProbeModelsClearOnlyNestedMaxFallsBack: the #100 boundary stays. A
// document whose only statement for the model is a nested max clear declares
// nothing, so the whole row falls through the chain and the catalog's cap
// applies to the report (the executed value is still 0).
func TestBuildProbeModelsClearOnlyNestedMaxFallsBack(t *testing.T) {
	document := exactDeclarationDocument(t, map[string]any{
		"providerModelRules": []any{map[string]any{
			"providerId": "gw",
			"modelId":    "m1",
			"config": map[string]any{"options": map[string]any{
				"maxOutputTokens": map[string]any{"max": nil},
			}},
		}},
	})
	declaration := ExactModelDeclaration(document, "gw", APITypeOpenAIChatCompletions, "https://gw.example/v1", "m1")
	if declaration.Capability() {
		t.Fatalf("a clear-only nested max declares nothing: %+v", declaration)
	}
	if !declaration.Cleared.MaxOutputTokens {
		t.Fatalf("cleared set = %+v, want maxOutputTokens", declaration.Cleared)
	}
	// BuildProbeModels with the resolved facts of a document that declares
	// nothing (the caller passes Declaration{} for a non-capability document,
	// which is what servicehost does for a clear-only rule).
	rows := BuildProbeModels("gw", APITypeOpenAIChatCompletions, []ProbeModelInput{{
		ModelID:     "m1",
		Declared:    &ProbeModelFacts{ContextWindow: 128000, MaxOutputTokens: 0},
		Declaration: ModelDeclaration{},
	}})
	row := rows[0]
	if row.Source != ProbeSourceHeuristic {
		t.Fatalf("source = %q; a clear-only document must not label the row", row.Source)
	}
	if row.MaxOutputTokens != HeuristicMaxOutputTokens {
		t.Fatalf("maxOutputTokens = %d, want the conservative fallback", row.MaxOutputTokens)
	}
}

// TestBuildProbeModelsClaimedGroupWithoutItsFactFallsThrough: the claimed set
// and the facts slice come from different producers (the declaration view and
// the resolved view), so a claim can arrive without a fact for a pointer- or
// slice-shaped group. Only the value-shaped groups (context window, output
// limit) carry their fact in the number and are answerable at zero; a claimed
// group with no fact must keep falling through, or the zero fact would blank a
// capability the model does have.
func TestBuildProbeModelsClaimedGroupWithoutItsFactFallsThrough(t *testing.T) {
	rows := BuildProbeModels("openai", APITypeOpenAIResponses, []ProbeModelInput{{
		ModelID:     "gpt-5",
		Declared:    &ProbeModelFacts{ContextWindow: 64000},
		Declaration: ModelDeclaration{DeclarationGroups: DeclarationGroups{ContextWindow: true, Reasoning: true}},
	}})
	row := rows[0]
	if row.Source != ProbeSourceUser {
		t.Fatalf("source = %q, want user (the window is declared)", row.Source)
	}
	if row.ContextWindow != 64000 {
		t.Fatalf("contextWindow = %d", row.ContextWindow)
	}
	// The claimed-but-absent group falls through to the catalog's vocabulary
	// instead of being blanked by the user layer's zero fact.
	if !row.SupportsReasoning || len(row.ReasoningLevels) != 4 {
		t.Fatalf("claimed group without a fact = %+v, want the catalog vocabulary", row)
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
