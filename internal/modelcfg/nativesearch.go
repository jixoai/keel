package modelcfg

import (
	"strconv"
	"strings"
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
// An empty apiType (catalog lookup without a configured provider) reasons from
// the model row alone: CSV evidence plus the protocol-independent model family
// evidence (Claude, Perplexity sonar). A concrete apiType restricts the
// protocol rules to the wire that will actually execute.
func NativeWebSearchEvidenceForID(providerID, modelID, apiType string, csvModel CSVModel, hasCSV bool) NativeWebSearchEvidence {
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
	isLLM := true
	if hasCSV {
		if csvModel.Kind != "" && csvModel.Kind != ProviderKindLLM {
			isLLM = false
		}
		if csvModel.Capabilities.WebSearch != nil && *csvModel.Capabilities.WebSearch {
			add(NativeWebSearchRuleCSVCell)
		}
		if apiType == "" || apiType == APITypeOpenAIChatCompletions {
			if hasNativeSearchParameter(csvModel.Capabilities.SupportedParameters) {
				add(NativeWebSearchRuleCSVParameters)
			}
			if openRouterWebSearchPrice(csvModel.Pricing.Raw) > 0 {
				add(NativeWebSearchRuleCSVOpenRouterPrice)
			}
		}
	}
	if !isLLM {
		// A non-text model never claims provider-native web search: the rules
		// are a text-wire capability, and a stray CSV cell cannot make an image
		// or audio model searchable.
		return NativeWebSearchEvidence{}
	}
	// Protocol family rules fill a missing CSV cell. They are gated on the wire
	// that will execute so a capability is never claimed where the driver has no
	// encoding: for example gpt-4o on a first-party Chat Completions provider
	// accepts neither web_search_options nor a hosted tool.
	claude := hasIDPrefix(id, "claude-")
	openAIResponses := openAIResponsesSearchModel(id)
	openAIChatSearch := isOpenAIChatSearchModel(id)
	sonar := perplexitySearchModel(id)
	openRouter := isOpenRouterProviderID(provider)
	switch apiType {
	case "":
		if claude {
			add(NativeWebSearchRuleAnthropicFamily)
		} else if openAIResponses {
			add(NativeWebSearchRuleOpenAIResponsesFamily)
		} else if openAIChatSearch {
			add(NativeWebSearchRuleOpenAIChatSearch)
		}
		if sonar {
			add(NativeWebSearchRulePerplexityFamily)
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
			if openAIResponsesSearchModel(id) || openAIChatSearch || sonar || claude {
				add(NativeWebSearchRuleOpenRouterFamily)
			}
		case provider == "openai":
			if openAIChatSearch {
				add(NativeWebSearchRuleOpenAIChatSearch)
			} else {
				// First-party Chat Completions rejects web_search_options on
				// non-search models; the CSV cell cannot override that wire fact.
				return NativeWebSearchEvidence{}
			}
		default:
			if openAIChatSearch || sonar {
				add(NativeWebSearchRuleOpenAIChatSearch)
			}
			if sonar {
				add(NativeWebSearchRulePerplexityFamily)
			}
		}
	}
	return evidence
}

// NativeWebSearchSupportForID returns the inferred capability and whether the
// inference produced an answer. A CSV cell present is authoritative; otherwise
// the evidence rules decide. The exact user rule is applied after this by the
// resolver and always wins.
func NativeWebSearchSupportForID(providerID, modelID, apiType string, csvModel CSVModel, hasCSV bool) (supported bool, provided bool) {
	if hasCSV && csvModel.Kind != "" && csvModel.Kind != ProviderKindLLM {
		// Native search is a text-wire capability; a stray cell on an image or
		// audio model must not claim it.
		return false, true
	}
	if hasCSV {
		if apiType == APITypeOpenAIChatCompletions && strings.EqualFold(strings.TrimSpace(providerID), "openai") &&
			!isOpenAIChatSearchModel(strings.ToLower(strings.TrimSpace(modelID))) {
			return false, true
		}
		if csvModel.Capabilities.WebSearch != nil {
			// A published false is the provider's explicit answer; a published
			// true is capability evidence, but a wire that cannot encode native
			// search still cannot claim it (checked below through the evidence
			// rules for family-free rows).
			if !*csvModel.Capabilities.WebSearch {
				return false, true
			}
		}
	}
	evidence := NativeWebSearchEvidenceForID(providerID, modelID, apiType, csvModel, hasCSV)
	return evidence.Supported, evidence.Supported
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

// openAIResponsesSearchModel matches OpenAI chat/reasoning families that the
// Responses API serves with the web_search tool. Open-weights gpt-oss and
// audio/image/realtime/embedding variants are excluded.
func openAIResponsesSearchModel(id string) bool {
	if strings.HasPrefix(id, "gpt-oss") {
		return false
	}
	for _, prefix := range []string{
		"gpt-4o", "gpt-4.1", "gpt-5", "gpt-6", "gpt-chat", "o1", "o3", "o4",
	} {
		if hasIDPrefix(id, prefix) {
			return true
		}
	}
	return false
}

// hasIDPrefix reports whether id starts with prefix on a version boundary: the
// next character is a separator or a version digit. Audio/realtime/search
// variants are excluded from the chat families.
func hasIDPrefix(id, prefix string) bool {
	if !strings.HasPrefix(id, prefix) {
		return false
	}
	rest := id[len(prefix):]
	if rest == "" {
		return true
	}
	// A prefix ending in a separator already marks the boundary (claude-).
	if last := prefix[len(prefix)-1]; last == '-' || last == '.' || last == '_' {
		return true
	}
	switch {
	case rest[0] == '-' || rest[0] == '.' || rest[0] == '_':
	case rest[0] >= '0' && rest[0] <= '9':
	default:
		return false
	}
	for _, excluded := range []string{"-audio", "-realtime", "-transcribe", "-tts", "-image", "-live", "-embedding"} {
		if strings.HasPrefix(rest, excluded) {
			return false
		}
	}
	return true
}

// isOpenAIChatSearchModel matches the dedicated OpenAI search models served by
// Chat Completions with web_search_options (gpt-4o-search-preview,
// gpt-4o-mini-search-preview, gpt-5-search-api).
func isOpenAIChatSearchModel(id string) bool {
	return strings.Contains(id, "search") && hasIDPrefix(id, "gpt-")
}

func perplexitySearchModel(id string) bool {
	return strings.Contains(id, "sonar") || strings.Contains(id, "online")
}

func isOpenRouterProviderID(providerID string) bool {
	return strings.EqualFold(strings.TrimSpace(providerID), "openrouter")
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
