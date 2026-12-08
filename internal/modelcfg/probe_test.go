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
	m1 := ExactModelDeclaration(document, "gw", "m1")
	if !m1.Capability() || !m1.ContextWindow || !m1.MaxOutputTokens || !m1.Reasoning || !m1.Image {
		t.Fatalf("m1 declaration = %+v", m1)
	}
	// The rule states no supportsToolCall, so tools is not a declaration.
	if m1.Tools {
		t.Fatalf("m1.tools = true; a rule without supportsToolCall must not claim it")
	}
	m2 := ExactModelDeclaration(document, "gw", "m2")
	if m2.Capability() {
		t.Fatalf("a pricing-only rule declares no capability: %+v", m2)
	}
	if unknown := ExactModelDeclaration(document, "gw", "nope"); unknown.Capability() {
		t.Fatalf("an unnamed model declares nothing: %+v", unknown)
	}
	if nilDoc := ExactModelDeclaration(nil, "gw", "m1"); nilDoc.Capability() {
		t.Fatalf("a nil document declares nothing: %+v", nilDoc)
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
