package modelcfg

import (
	"encoding/json"
	"testing"
)

func nsBoolPtr(v bool) *bool { return &v }

// TestNativeWebSearchEvidenceRules pins each inference rule in isolation.
func TestNativeWebSearchEvidenceRules(t *testing.T) {
	tests := []struct {
		name       string
		providerID string
		modelID    string
		apiType    string
		model      CSVModel
		hasCSV     bool
		want       bool
		wantRule   NativeWebSearchRule
	}{
		{
			name:       "csv webSearch cell true",
			providerID: "openai",
			modelID:    "gpt-5",
			apiType:    APITypeOpenAIResponses,
			model:      CSVModel{Provider: "openai", ID: "gpt-5", Kind: ProviderKindLLM, Capabilities: CSVCapabilities{WebSearch: nsBoolPtr(true)}},
			hasCSV:     true,
			want:       true,
			wantRule:   NativeWebSearchRuleCSVCell,
		},
		{
			name:       "csv webSearch cell false is authoritative",
			providerID: "anthropic",
			modelID:    "claude-sonnet-4-5",
			apiType:    APITypeAnthropicMessages,
			model:      CSVModel{Provider: "anthropic", ID: "claude-sonnet-4-5", Kind: ProviderKindLLM, Capabilities: CSVCapabilities{WebSearch: nsBoolPtr(false)}},
			hasCSV:     true,
			want:       false,
		},
		{
			name:       "csv supportedParameters web_search_options",
			providerID: "openrouter",
			modelID:    "openai/gpt-4o",
			apiType:    APITypeOpenAIChatCompletions,
			model:      CSVModel{Provider: "openrouter", ID: "openai/gpt-4o", Kind: ProviderKindLLM, Capabilities: CSVCapabilities{SupportedParameters: []string{"web_search_options"}}},
			hasCSV:     true,
			want:       true,
			wantRule:   NativeWebSearchRuleCSVParameters,
		},
		{
			name:       "csv openrouter web_search price on a web-search family model",
			providerID: "openrouter",
			modelID:    "openai/gpt-4o",
			apiType:    APITypeOpenAIChatCompletions,
			model:      CSVModel{Provider: "openai", ID: "gpt-4o", Kind: ProviderKindLLM, Pricing: CSVPricing{Raw: map[string]any{"openrouter": map[string]any{"web_search": "0.01"}}}},
			hasCSV:     true,
			want:       true,
			wantRule:   NativeWebSearchRuleCSVOpenRouterPrice,
		},
		{
			name:       "openrouter arbitrary model is not claimed despite csv evidence",
			providerID: "openrouter",
			modelID:    "vendor/arbitrary-chat",
			apiType:    APITypeOpenAIChatCompletions,
			model:      CSVModel{Provider: "vendor", ID: "arbitrary-chat", Kind: ProviderKindLLM, Capabilities: CSVCapabilities{WebSearch: nsBoolPtr(true)}},
			hasCSV:     true,
			want:       false,
		},
		{
			name:       "perplexity sonar name on a non-perplexity gateway is not claimed",
			providerID: "mygw",
			modelID:    "sonar-pro",
			apiType:    APITypeOpenAIChatCompletions,
			want:       false,
		},
		{
			name:       "anthropic family on anthropic-messages",
			providerID: "anthropic",
			modelID:    "claude-sonnet-4-5",
			apiType:    APITypeAnthropicMessages,
			want:       true,
			wantRule:   NativeWebSearchRuleAnthropicFamily,
		},
		{
			name:       "anthropic family through a gateway provider",
			providerID: "magpie",
			modelID:    "claude-sonnet-4-5",
			apiType:    APITypeAnthropicMessages,
			want:       true,
			wantRule:   NativeWebSearchRuleAnthropicFamily,
		},
		{
			name:       "claude on chat completions is not claimed",
			providerID: "mygw",
			modelID:    "claude-sonnet-4-5",
			apiType:    APITypeOpenAIChatCompletions,
			want:       false,
		},
		{
			name:       "openai responses family",
			providerID: "openai",
			modelID:    "gpt-5.2",
			apiType:    APITypeOpenAIResponses,
			want:       true,
			wantRule:   NativeWebSearchRuleOpenAIResponsesFamily,
		},
		{
			name:       "openai gpt-oss is not search capable",
			providerID: "openai",
			modelID:    "gpt-oss-120b",
			apiType:    APITypeOpenAIResponses,
			want:       false,
		},
		{
			name:       "openai chat dedicated search model",
			providerID: "openai",
			modelID:    "gpt-5-search-api",
			apiType:    APITypeOpenAIChatCompletions,
			want:       true,
			wantRule:   NativeWebSearchRuleOpenAIChatSearch,
		},
		{
			name:       "first-party openai chat non-search model is not claimed",
			providerID: "openai",
			modelID:    "gpt-4o",
			apiType:    APITypeOpenAIChatCompletions,
			want:       false,
		},
		{
			name:       "openrouter chat carries its server tool on a web-search family model",
			providerID: "openrouter",
			modelID:    "openai/gpt-4o",
			apiType:    APITypeOpenAIChatCompletions,
			model:      CSVModel{Provider: "openai", ID: "gpt-4o", Kind: ProviderKindLLM, Capabilities: CSVCapabilities{WebSearch: nsBoolPtr(true)}},
			hasCSV:     true,
			want:       true,
			wantRule:   NativeWebSearchRuleCSVCell,
		},
		{
			name:       "openrouter chat family with empty csv cell",
			providerID: "openrouter",
			modelID:    "openai/gpt-4o",
			apiType:    APITypeOpenAIChatCompletions,
			model:      CSVModel{Provider: "openai", ID: "gpt-4o", Kind: ProviderKindLLM},
			hasCSV:     true,
			want:       true,
			wantRule:   NativeWebSearchRuleOpenRouterFamily,
		},
		{
			name:       "perplexity sonar",
			providerID: "perplexity",
			modelID:    "sonar-pro",
			apiType:    APITypeOpenAIChatCompletions,
			want:       true,
			wantRule:   NativeWebSearchRulePerplexityFamily,
		},
		{
			name:       "google row on chat completions is not claimed despite csv cell",
			providerID: "google",
			modelID:    "gemini-3.1-pro-preview",
			apiType:    APITypeOpenAIChatCompletions,
			model:      CSVModel{Provider: "google", ID: "gemini-3.1-pro-preview", Kind: ProviderKindLLM, Capabilities: CSVCapabilities{WebSearch: nsBoolPtr(true)}},
			hasCSV:     true,
			want:       false,
		},
		{
			name:       "x-ai row on chat completions is not claimed despite csv cell",
			providerID: "x-ai",
			modelID:    "grok-4.20",
			apiType:    APITypeOpenAIChatCompletions,
			model:      CSVModel{Provider: "x-ai", ID: "grok-4.20", Kind: ProviderKindLLM, Capabilities: CSVCapabilities{WebSearch: nsBoolPtr(true)}},
			hasCSV:     true,
			want:       false,
		},
		{
			name:       "moonshot row on chat completions is not claimed despite csv cell",
			providerID: "moonshotai",
			modelID:    "kimi-k3.2-flash",
			apiType:    APITypeOpenAIChatCompletions,
			model:      CSVModel{Provider: "moonshotai", ID: "kimi-k3.2-flash", Kind: ProviderKindLLM, Capabilities: CSVCapabilities{WebSearch: nsBoolPtr(true)}},
			hasCSV:     true,
			want:       false,
		},
		{
			name:       "meta row on chat completions is not claimed despite csv cell",
			providerID: "meta",
			modelID:    "muse-spark-1.1",
			apiType:    APITypeOpenAIChatCompletions,
			model:      CSVModel{Provider: "meta", ID: "muse-spark-1.1", Kind: ProviderKindLLM, Capabilities: CSVCapabilities{WebSearch: nsBoolPtr(true)}},
			hasCSV:     true,
			want:       false,
		},
		{
			name:       "anthropic claude row on chat completions is not claimed despite csv cell",
			providerID: "anthropic",
			modelID:    "claude-sonnet-4-5",
			apiType:    APITypeOpenAIChatCompletions,
			model:      CSVModel{Provider: "anthropic", ID: "claude-sonnet-4-5", Kind: ProviderKindLLM, Capabilities: CSVCapabilities{WebSearch: nsBoolPtr(true)}},
			hasCSV:     true,
			want:       false,
		},
		{
			name:       "google gemini on openai-responses is not claimed",
			providerID: "google",
			modelID:    "gemini-3.1-pro-preview",
			apiType:    APITypeOpenAIResponses,
			model:      CSVModel{Provider: "google", ID: "gemini-3.1-pro-preview", Kind: ProviderKindLLM, Capabilities: CSVCapabilities{WebSearch: nsBoolPtr(true)}},
			hasCSV:     true,
			want:       false,
		},
		{
			name:       "google gemini on anthropic-messages is not claimed",
			providerID: "google",
			modelID:    "gemini-3.1-pro-preview",
			apiType:    APITypeAnthropicMessages,
			model:      CSVModel{Provider: "google", ID: "gemini-3.1-pro-preview", Kind: ProviderKindLLM, Capabilities: CSVCapabilities{WebSearch: nsBoolPtr(true)}},
			hasCSV:     true,
			want:       false,
		},
		{
			name:       "non-llm kind never claims search",
			providerID: "openai",
			modelID:    "gpt-5",
			apiType:    APITypeOpenAIResponses,
			model:      CSVModel{Provider: "openai", ID: "gpt-5", Kind: ProviderKindImage, Capabilities: CSVCapabilities{WebSearch: nsBoolPtr(true)}},
			hasCSV:     true,
			want:       false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			supported, _ := NativeWebSearchSupportForID(tc.providerID, tc.modelID, tc.apiType, tc.model, tc.hasCSV)
			if supported != tc.want {
				t.Fatalf("supported = %v, want %v", supported, tc.want)
			}
			if tc.wantRule != "" {
				evidence := NativeWebSearchEvidenceForID(tc.providerID, tc.modelID, tc.apiType, tc.model, tc.hasCSV)
				if !evidence.Rule(tc.wantRule) {
					t.Fatalf("evidence rules = %v, want %q", evidence.Rules, tc.wantRule)
				}
			}
		})
	}
}

// TestNativeWebSearchCatalogReport pins the evidence counts over the embedded
// snapshot: every rule matched by the pinned CSV is reported and the total
// covers the webSearch=true rows plus the family fills.
func TestNativeWebSearchCatalogReport(t *testing.T) {
	report := NativeWebSearchCatalogReport()
	if report.Models == 0 || report.Supported == 0 {
		t.Fatalf("report = %+v, want a non-empty catalog", report)
	}
	if report.Counts[NativeWebSearchRuleCSVCell] == 0 {
		t.Fatal("csv webSearch cell rule matched nothing over the snapshot")
	}
	if report.Counts[NativeWebSearchRuleAnthropicFamily] == 0 {
		t.Fatal("anthropic family rule matched nothing over the snapshot")
	}
	if report.Counts[NativeWebSearchRuleOpenAIResponsesFamily] == 0 {
		t.Fatal("openai responses family rule matched nothing over the snapshot")
	}
	if report.Counts[NativeWebSearchRulePerplexityFamily] == 0 {
		t.Fatal("perplexity family rule matched nothing over the snapshot")
	}
	// The report's csv.webSearch preview counts every published cell; the
	// supported union is wire-whitelisted, so a cell describing a vendor API
	// Keel cannot encode (Google grounding, xAI, Moonshot, Meta) is not counted.
	if report.Supported == 0 || report.Supported > report.Models {
		t.Fatalf("supported %d is not a valid subset of %d models", report.Supported, report.Models)
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("native web search catalog report: %s", encoded)
}

// TestNativeWebSearchResolutionAppliesInferenceAndOverride pins the resolver:
// the catalog inference fills a snapshot model without the cell, the exact
// user rule wins, and a model outside the snapshot gets the family evidence.
func TestNativeWebSearchResolutionAppliesInferenceAndOverride(t *testing.T) {
	const document = `{
	  "providers": [
	    {"id": "anthropic", "api": {"type": "anthropic-messages", "baseUrl": "https://api.anthropic.com"}, "access": {"type": "api-key", "env": "ANTHROPIC_API_KEY"}, "modelIds": ["claude-sonnet-4-5", "claude-opus-4.7-fast", "claude-opus-4.8-fast"]},
	    {"id": "mygw", "api": {"type": "openai-chat-completions", "baseUrl": "https://gw.example/v1"}, "access": {"type": "api-key", "env": "GW_KEY"}, "modelIds": ["deepseek-v4.1-flash"]}
	  ],
	  "providerModelRules": [
	    {"providerId": "anthropic", "modelId": "claude-opus-4.8-fast", "config": {"properties": {"supportsNativeWebSearch": false}}}
	  ]
	}`
	resolve := func(t *testing.T, providerID, modelID string) ModelView {
		t.Helper()
		overlay, err := OverlayFromDocument([]byte(document), LegacyAgent{})
		if err != nil {
			t.Fatalf("OverlayFromDocument: %v", err)
		}
		resolver, err := NewResolver(EmbeddedBuiltin(), overlay)
		if err != nil {
			t.Fatalf("NewResolver: %v", err)
		}
		resolved := resolver.Resolve()
		view, ok := resolved.Find(providerID, modelID)
		if !ok {
			t.Fatalf("model %s/%s missing", providerID, modelID)
		}
		return view
	}
	// claude-sonnet-4-5 is outside the CSV snapshot: the family evidence fills
	// it at the baseline layer.
	sonnet := resolve(t, "anthropic", "claude-sonnet-4-5")
	if !sonnet.Properties.SupportsNativeWebSearch {
		t.Fatal("claude-sonnet-4-5 supportsNativeWebSearch = false, want true via anthropic family evidence")
	}
	// claude-opus-4.7-fast is in the snapshot with an empty webSearch cell: the
	// family evidence fills it at the catalog layer (not baseline).
	opusFast := resolve(t, "anthropic", "claude-opus-4.7-fast")
	if !opusFast.Properties.SupportsNativeWebSearch {
		t.Fatal("claude-opus-4.7-fast supportsNativeWebSearch = false, want true via anthropic family evidence")
	}
	if opusFast.Baseline {
		t.Fatal("claude-opus-4.7-fast marked baseline; the inference must sit at the catalog layer")
	}
	// The exact user rule wins over the inference.
	opusFastOverride := resolve(t, "anthropic", "claude-opus-4.8-fast")
	if opusFastOverride.Properties.SupportsNativeWebSearch {
		t.Fatal("user override supportsNativeWebSearch=false did not win")
	}
	deepseek := resolve(t, "mygw", "deepseek-v4.1-flash")
	if deepseek.Properties.SupportsNativeWebSearch {
		t.Fatal("deepseek on a chat-completions gateway must stay false")
	}
}

// TestSelectionToMapKeepsNativeWebSearch pins the legacy normalization: a
// document selection's nativeWebSearch switch survives selectionToMap (issue
// #761 review P2-5), so the effective tenant selection carries the switch.
func TestSelectionToMapKeepsNativeWebSearch(t *testing.T) {
	for _, value := range []bool{true, false} {
		selection := Selection{ProviderID: "anthropic", ModelID: "claude-sonnet-4-5", NativeWebSearch: nsBoolPtr(value)}
		mapped := selectionToMap(selection)
		got, ok := mapped["nativeWebSearch"].(bool)
		if !ok || got != value {
			t.Fatalf("selectionToMap(nativeWebSearch=%v) = %#v, want the switch preserved", value, mapped)
		}
	}
	if mapped := selectionToMap(Selection{ModelID: "m"}); mapped["nativeWebSearch"] != nil {
		t.Fatalf("absent switch must stay absent: %#v", mapped)
	}
}

// TestOverlayFromDocumentKeepsLegacySelectionNativeWebSearch pins the
// incremental-adoption path: a flat legacy agent plus a document selection
// switch keeps the switch while filling the model identity.
func TestOverlayFromDocumentKeepsLegacySelectionNativeWebSearch(t *testing.T) {
	overlay, err := OverlayFromDocument([]byte(`{"selection":{"nativeWebSearch":false}}`), LegacyAgent{
		Provider: "anthropic", Model: "claude-sonnet-4-5",
	})
	if err != nil {
		t.Fatalf("OverlayFromDocument: %v", err)
	}
	selection := overlay.Selection()
	if selection.ModelID != "claude-sonnet-4-5" || selection.ProviderID != "anthropic" {
		t.Fatalf("selection identity = %#v", selection)
	}
	if selection.NativeWebSearch == nil || *selection.NativeWebSearch {
		t.Fatalf("selection nativeWebSearch = %v, want explicit false preserved", selection.NativeWebSearch)
	}
}

// TestNativeWebSearchEndpointAndGatewayPolicy pins the base-URL OpenRouter
// recognition and the first-party default-on policy helpers.
func TestNativeWebSearchEndpointAndGatewayPolicy(t *testing.T) {
	evidence := NativeWebSearchEvidenceForEndpoint("custom-or", "https://openrouter.ai/api/v1", "openai/gpt-4o", APITypeOpenAIChatCompletions, CSVModel{}, false)
	if !evidence.Supported || !evidence.Rule(NativeWebSearchRuleOpenRouterFamily) {
		t.Fatalf("openrouter.ai endpoint not recognized: %+v", evidence)
	}
	if evidence := NativeWebSearchEvidenceForEndpoint("custom-or", "https://openrouter.ai/api/v1", "vendor/arbitrary", APITypeOpenAIChatCompletions, CSVModel{}, false); evidence.Supported {
		t.Fatalf("arbitrary model on openrouter endpoint claimed: %+v", evidence)
	}
	if supported, provided := NativeWebSearchSupportForEndpoint("mygw", "https://gw.example/v1", "claude-sonnet-4-5", APITypeAnthropicMessages, CSVModel{}, false); !supported || !provided {
		t.Fatal("claude on an anthropic-messages gateway should be capable")
	}
}
