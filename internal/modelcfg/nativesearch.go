package modelcfg

import (
	"strconv"
	"strings"

	"github.com/jixoai/keel/internal/nativesearch"
)

// Provider-native web search capability inference (issue #761).
//
// The earlier implementation only read the CSV `capabilities.webSearch` cell.
// The pinned models-json snapshot leaves that cell empty for many models whose
// provider protocol offers native search (Anthropic Claude on anthropic-messages,
// OpenAI GPT families on openai-responses, Google Gemini grounding, Perplexity
// sonar), and a model row alone does not say which wire the tenant configured
// for it. The rules below collect evidence from the snapshot row AND the
// execution protocol: a CSV cell is strong evidence, and protocol families fill
// the gap, but a wire that cannot encode a native search construct never claims
// the capability (the provider would otherwise send a parameter the upstream
// rejects). An exact user rule (the settings model editor's "原生联网搜索" flag)
// is applied after the catalog layer and always wins.

// NativeWebSearchRule names one evidence rule.
type NativeWebSearchRule string

const (
	// NativeWebSearchRuleCSVCell: capabilities.webSearch=true in models-json.
	NativeWebSearchRuleCSVCell NativeWebSearchRule = "csv.webSearch"
	// NativeWebSearchRuleCSVParameters: capabilities.supportedParameters lists a
	// web search parameter (web_search_options / web_search / web_search_preview).
	NativeWebSearchRuleCSVParameters NativeWebSearchRule = "csv.supportedParameters"
	// NativeWebSearchRuleCSVOpenRouterPrice: pricing.raw.openrouter.web_search > 0.
	NativeWebSearchRuleCSVOpenRouterPrice NativeWebSearchRule = "csv.pricing.raw.openrouter.web_search"
	// NativeWebSearchRuleAnthropicFamily: Anthropic Claude on anthropic-messages
	// (Messages API server tools).
	NativeWebSearchRuleAnthropicFamily NativeWebSearchRule = "protocol.anthropic.claude"
	// NativeWebSearchRuleOpenAIResponsesFamily: OpenAI GPT/o-series families on
	// openai-responses (the web_search tool).
	NativeWebSearchRuleOpenAIResponsesFamily NativeWebSearchRule = "protocol.openai.responses"
	// NativeWebSearchRuleOpenAIChatSearch: dedicated OpenAI *-search-* models
	// on openai-chat-completions (web_search_options).
	NativeWebSearchRuleOpenAIChatSearch NativeWebSearchRule = "protocol.openai.chat.search"
	// NativeWebSearchRuleOpenRouterFamily: models on an OpenRouter provider
	// whose snapshot evidence includes web search (the openrouter:web_search
	// server tool).
	NativeWebSearchRuleOpenRouterFamily NativeWebSearchRule = "provider.openrouter"
	// NativeWebSearchRulePerplexityFamily: Perplexity sonar/online models (search
	// is intrinsic to the model; no request parameter).
	NativeWebSearchRulePerplexityFamily NativeWebSearchRule = "model.perplexity.search"
)

// NativeWebSearchEvidence is the inference outcome for one model: whether any
// evidence rule matched, and which rules matched (ordered by strength).
type NativeWebSearchEvidence struct {
	Supported bool                  `json:"supported"`
	Rules     []NativeWebSearchRule `json:"rules,omitempty"`
}

// Rule reports whether the named rule matched.
func (e NativeWebSearchEvidence) Rule(rule NativeWebSearchRule) bool {
	for _, r := range e.Rules {
		if r == rule {
			return true
		}
	}
	return false
}

// NativeWebSearchEvidenceForID derives the native search capability of one
// model served on one execution protocol. csvModel is the exact catalog row
// when the snapshot names the model (hasCSV true); family rules work from the
// provider and model ids so a gateway provider (for example an
// anthropic-messages gateway serving claude-sonnet-4-5) is also recognized.
//
// The inference is a WHITELIST per wire: a capability is claimed only when the
// driver can actually encode the native construct for that provider/model:
//
//   - anthropic-messages: claude-* models (the Messages API server tool)
//   - openai-responses: OpenAI gpt/o-series chat families (the web_search tool)
//   - openai-chat-completions: OpenRouter (openrouter:web_search server tool,
//     for the web-search model families only), first-party OpenAI dedicated
//     *-search-* models (web_search_options), and OpenAI *search* / Perplexity
//     sonar/online models on other providers.
//   - apiType == "": the protocol-independent natural-wire whitelist used by
//     catalog lookups (Claude and OpenAI/Perplexity families; no arbitrary CSV
//     cell claim for providers whose wire Keel cannot encode, such as Google
//     grounding or xAI live search).
//
// A published CSV `webSearch=false` is an authoritative negative; a published
// true never overrides the wire whitelist (Google/xAI/Moonshot/Meta rows stay
// false on the Chat Completions wire instead of sending web_search_options the
// endpoint rejects).
func NativeWebSearchEvidenceForID(providerID, modelID, apiType string, csvModel CSVModel, hasCSV bool) NativeWebSearchEvidence {
	return NativeWebSearchEvidenceForEndpoint(providerID, "", modelID, apiType, csvModel, hasCSV)
}

// NativeWebSearchEvidenceForEndpoint is NativeWebSearchEvidenceForID with the
// provider endpoint: an OpenRouter-wire gateway configured under another
// provider id is recognized by its openrouter.ai endpoint, matching the
// provider driver.
func NativeWebSearchEvidenceForEndpoint(providerID, baseURL, modelID, apiType string, csvModel CSVModel, hasCSV bool) NativeWebSearchEvidence {
	evidence := NativeWebSearchEvidence{}
	add := func(rule NativeWebSearchRule) {
		evidence.Supported = true
		for _, existing := range evidence.Rules {
			if existing == rule {
				return
			}
		}
		evidence.Rules = append(evidence.Rules, rule)
	}
	id := strings.ToLower(strings.TrimSpace(modelID))
	if i := strings.LastIndex(id, "/"); i >= 0 {
		id = id[i+1:]
	}
	provider := strings.ToLower(strings.TrimSpace(providerID))
	if provider == "" && hasCSV {
		provider = strings.ToLower(strings.TrimSpace(csvModel.Provider))
	}
	if hasCSV {
		if csvModel.Kind != "" && csvModel.Kind != ProviderKindLLM {
			// A non-text model never claims provider-native web search: the
			// rules are a text-wire capability, and a stray CSV cell cannot
			// make an image or audio model searchable.
			return NativeWebSearchEvidence{}
		}
		if csvModel.Capabilities.WebSearch != nil && !*csvModel.Capabilities.WebSearch {
			// A published false is the provider's explicit answer; it is
			// authoritative over family fills.
			return NativeWebSearchEvidence{}
		}
	}
	csvCell := hasCSV && csvModel.Capabilities.WebSearch != nil && *csvModel.Capabilities.WebSearch
	csvParams := hasCSV && hasNativeSearchParameter(csvModel.Capabilities.SupportedParameters)
	csvPrice := hasCSV && openRouterWebSearchPrice(csvModel.Pricing.Raw) > 0

	claude := nativesearch.ClaudeModel(id)
	openAIChatSearch := nativesearch.OpenAIChatSearchModel(id)
	openAIResponses := nativesearch.OpenAIResponsesSearchModel(id) && !openAIChatSearch
	sonar := nativesearch.PerplexitySearchModel(id)
	openRouter := nativesearch.OpenRouter(provider, baseURL)

	switch apiType {
	case "":
		// No wire configured (catalog lookup): use the natural-wire whitelist.
		switch {
		case claude:
			add(NativeWebSearchRuleAnthropicFamily)
		case openAIChatSearch:
			add(NativeWebSearchRuleOpenAIChatSearch)
		case openAIResponses:
			add(NativeWebSearchRuleOpenAIResponsesFamily)
		case sonar:
			if provider == "" || nativesearch.PerplexityProvider(provider, "") {
				add(NativeWebSearchRulePerplexityFamily)
			}
		}
		if openRouter && nativesearch.OpenRouterSearchModel(id) && (csvCell || csvParams || csvPrice) {
			if csvCell {
				add(NativeWebSearchRuleCSVCell)
			}
			if csvParams {
				add(NativeWebSearchRuleCSVParameters)
			}
			if csvPrice {
				add(NativeWebSearchRuleCSVOpenRouterPrice)
			}
		}
	case APITypeAnthropicMessages:
		if claude {
			add(NativeWebSearchRuleAnthropicFamily)
		}
	case APITypeOpenAIResponses:
		if openAIResponses {
			add(NativeWebSearchRuleOpenAIResponsesFamily)
		}
	case APITypeOpenAIChatCompletions:
		switch {
		case openRouter:
			if nativesearch.OpenRouterSearchModel(id) {
				add(NativeWebSearchRuleOpenRouterFamily)
				if csvCell {
					add(NativeWebSearchRuleCSVCell)
				}
				if csvParams {
					add(NativeWebSearchRuleCSVParameters)
				}
				if csvPrice {
					add(NativeWebSearchRuleCSVOpenRouterPrice)
				}
			}
		case provider == "openai":
			if openAIChatSearch {
				add(NativeWebSearchRuleOpenAIChatSearch)
			}
		default:
			// Unknown/generic providers: Chat Completions can only carry a
			// native search construct for the dedicated search families. The
			// CSV cell of Google/xAI/Moonshot/Meta rows (grounding/live search
			// on their own APIs) never becomes web_search_options here.
			if openAIChatSearch {
				add(NativeWebSearchRuleOpenAIChatSearch)
			}
			if sonar && nativesearch.PerplexityProvider(provider, "") {
				add(NativeWebSearchRulePerplexityFamily)
			}
		}
	}
	if evidence.Supported && csvCell {
		// The model row's own webSearch=true corroborates a wire-supported
		// capability; it is listed after the protocol rule that authorized it.
		add(NativeWebSearchRuleCSVCell)
	}
	return evidence
}

// NativeWebSearchSupportForID returns the inferred capability for one model
// on one wire. A catalog LLM row always answers (provided=true) so a
// non-whitelisted wire is recorded as an explicit false at the catalog layer;
// a non-LLM row answers false. The exact user rule is applied after this by
// the resolver and always wins (and an explicit selection true that reaches a
// driver the wire cannot encode fails closed there with a typed error).
func NativeWebSearchSupportForID(providerID, modelID, apiType string, csvModel CSVModel, hasCSV bool) (supported bool, provided bool) {
	return NativeWebSearchSupportForEndpoint(providerID, "", modelID, apiType, csvModel, hasCSV)
}

// NativeWebSearchSupportForEndpoint is NativeWebSearchSupportForID with the
// provider endpoint (see NativeWebSearchEvidenceForEndpoint).
func NativeWebSearchSupportForEndpoint(providerID, baseURL, modelID, apiType string, csvModel CSVModel, hasCSV bool) (supported bool, provided bool) {
	if hasCSV && csvModel.Kind != "" && csvModel.Kind != ProviderKindLLM {
		return false, true
	}
	evidence := NativeWebSearchEvidenceForEndpoint(providerID, baseURL, modelID, apiType, csvModel, hasCSV)
	return evidence.Supported, evidence.Supported || hasCSV
}

// hasNativeSearchParameter reports whether the models-json supportedParameters
// list names a provider-native web search control.
func hasNativeSearchParameter(parameters []string) bool {
	for _, parameter := range parameters {
		switch strings.ToLower(strings.TrimSpace(parameter)) {
		case "web_search_options", "web_search", "web_search_preview", "web_search_preview_2025_03_11":
			return true
		}
	}
	return false
}

// openRouterWebSearchPrice reads pricing.raw.openrouter.web_search (a string
// or number in the OpenRouter catalog) and returns it as a number. Shape
// variants seen upstream: {"openrouter":{"web_search":"0.01"}} and a flat
// {"web_search":"0.01"}; both are honored.
func openRouterWebSearchPrice(raw map[string]any) float64 {
	if len(raw) == 0 {
		return 0
	}
	value, ok := raw["openrouter"]
	if !ok {
		value = raw
	}
	object, ok := value.(map[string]any)
	if !ok {
		return 0
	}
	return numericPrice(object["web_search"])
}

func numericPrice(value any) float64 {
	switch v := value.(type) {
	case float64:
		if v > 0 {
			return v
		}
	case float32:
		if v > 0 {
			return float64(v)
		}
	case int:
		if v > 0 {
			return float64(v)
		}
	case int64:
		if v > 0 {
			return float64(v)
		}
	case string:
		if parsed, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && parsed > 0 {
			return parsed
		}
	}
	return 0
}

// NativeWebSearchReport is the evidence summary over the active catalog:
// per-rule match counts and the union. It is the evidence artifact for the
// rule set (issue #761).
type NativeWebSearchReport struct {
	Models    int                         `json:"models"`
	Supported int                         `json:"supported"`
	Counts    map[NativeWebSearchRule]int `json:"counts"`
}

// NativeWebSearchCatalogReport computes the evidence report over the active
// CSV catalog. Family rules are evaluated on their natural protocol so the
// report shows the full set of models the rules recognize.
func NativeWebSearchCatalogReport() NativeWebSearchReport {
	catalog := ActiveCSVCatalog()
	models := catalog.Models()
	report := NativeWebSearchReport{
		Models: len(models),
		Counts: make(map[NativeWebSearchRule]int),
	}
	for _, model := range models {
		apiType := ""
		if model.Kind == ProviderKindLLM {
			switch strings.ToLower(strings.TrimSpace(model.Provider)) {
			case "anthropic":
				apiType = APITypeAnthropicMessages
			case "openai":
				// A dedicated search model is a Chat Completions fact; other
				// OpenAI families are Responses facts.
				if strings.Contains(strings.ToLower(model.ID), "search") {
					apiType = APITypeOpenAIChatCompletions
				} else {
					apiType = APITypeOpenAIResponses
				}
			}
		}
		// The raw CSV cell evidence is counted on every row (even non-text
		// kinds) so the report shows what models-json actually published; the
		// support total counts the text models the inference recognizes.
		if model.Capabilities.WebSearch != nil && *model.Capabilities.WebSearch {
			report.Counts[NativeWebSearchRuleCSVCell]++
		}
		evidence := NativeWebSearchEvidenceForID(model.Provider, model.ID, apiType, model, true)
		if evidence.Supported && (model.Kind == "" || model.Kind == ProviderKindLLM) {
			report.Supported++
		}
		for _, rule := range evidence.Rules {
			if rule == NativeWebSearchRuleCSVCell {
				continue
			}
			report.Counts[rule]++
		}
	}
	return report
}
