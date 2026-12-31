// Package nativesearch holds the provider-native web search model-family
// predicates shared by the model configuration inference (internal/modelcfg)
// and the provider wire drivers (internal/provider). It is a leaf package: it
// imports nothing from keel, so both layers can agree on which models a wire
// can carry without an import cycle.
package nativesearch

import (
	"net/url"
	"strings"
)

// ProviderID is the configured provider identity that owns the OpenRouter
// server-tool wire shape.
const ProviderIDOpenRouter = "openrouter"

// API type tokens shared by modelcfg and the provider drivers.
const (
	APITypeOpenAIChatCompletions = "openai-chat-completions"
	APITypeOpenAIResponses       = "openai-responses"
	APITypeAnthropicMessages     = "anthropic-messages"
)

// NormalizeModelID lowercases a model id and strips a leading "provider/"
// prefix.
func NormalizeModelID(modelID string) string {
	id := strings.ToLower(strings.TrimSpace(modelID))
	if i := strings.LastIndex(id, "/"); i >= 0 {
		id = id[i+1:]
	}
	return id
}

// HasIDPrefix reports whether id starts with prefix on a version boundary: the
// next character is a separator or a version digit. Audio/image/realtime/
// embedding variants are excluded from the chat families. A prefix that
// already ends in a separator (claude-) marks the boundary itself, but the
// excluded variant check still applies to the remainder.
func HasIDPrefix(id, prefix string) bool {
	if !strings.HasPrefix(id, prefix) {
		return false
	}
	rest := id[len(prefix):]
	if rest == "" {
		return true
	}
	last := prefix[len(prefix)-1]
	if last != '-' && last != '.' && last != '_' {
		switch {
		case rest[0] == '-' || rest[0] == '.' || rest[0] == '_':
		case rest[0] >= '0' && rest[0] <= '9':
		default:
			return false
		}
	}
	// Variant suffixes are excluded from the chat families: the separator may
	// already sit at the end of prefix (gpt-4o-mini-tts has rest="-mini-tts"),
	// so inspect the rest with its leading separator normalized.
	normalized := strings.TrimLeft(rest, "-._")
	for _, token := range strings.FieldsFunc(normalized, func(r rune) bool { return r == '-' || r == '.' || r == '_' }) {
		switch token {
		case "audio", "realtime", "transcribe", "tts", "image", "live", "embedding":
			return false
		}
	}
	return true
}

// ClaudeModel reports whether the model is an Anthropic Claude family model.
func ClaudeModel(id string) bool {
	return HasIDPrefix(NormalizeModelID(id), "claude-")
}

// OpenAIChatSearchModel reports whether the model is a dedicated OpenAI search
// model served by Chat Completions with web_search_options
// (gpt-4o-search-preview, gpt-4o-mini-search-preview, gpt-5-search-api).
func OpenAIChatSearchModel(id string) bool {
	normalized := NormalizeModelID(id)
	return strings.Contains(normalized, "search") && HasIDPrefix(normalized, "gpt-")
}

// OpenAIResponsesSearchModel reports whether the model is an OpenAI chat or
// reasoning family that the Responses API serves with the web_search tool.
// Open-weights gpt-oss, dedicated Chat *-search-* models and
// audio/image/realtime/embedding variants are excluded.
func OpenAIResponsesSearchModel(id string) bool {
	normalized := NormalizeModelID(id)
	if strings.HasPrefix(normalized, "gpt-oss") || OpenAIChatSearchModel(normalized) {
		return false
	}
	for _, prefix := range []string{
		"gpt-4o", "gpt-4.1", "gpt-4.5", "gpt-5", "gpt-6", "gpt-chat", "o1", "o3", "o4",
	} {
		if HasIDPrefix(normalized, prefix) {
			return true
		}
	}
	switch {
	case strings.HasPrefix(normalized, "chatgpt-4o"):
		return true
	case strings.HasPrefix(normalized, "codex-mini"):
		return true
	}
	return false
}

// PerplexitySearchModel reports whether the model is a Perplexity sonar/online
// model (search is intrinsic to the model). The check is model-family anchored
// rather than any substring: a non-Perplexity model that merely contains
// "online" or "sonar" in its name is not granted Perplexity's search behavior.
// The provider gate is separate (WireNativeSearchSupported): only a Perplexity
// provider (id or endpoint) may claim the intrinsic-search family on a generic
// Chat Completions gateway.
func PerplexitySearchModel(id string) bool {
	normalized := NormalizeModelID(id)
	// pplx-decider* and pplx-embed* are Perplexity's decision/embedding models,
	// not sonar search models: only the sonar family and the online variants
	// claim intrinsic search.
	switch {
	case strings.HasPrefix(normalized, "sonar"):
		return true
	case HasIDPrefix(normalized, "llama-3-sonar"), HasIDPrefix(normalized, "llama-3.1-sonar"):
		return true
	case strings.Contains(normalized, "-online"):
		return HasIDPrefix(normalized, "llama-3-sonar") || HasIDPrefix(normalized, "llama-3.1-sonar")
	default:
		return false
	}
}

// PerplexityProvider reports whether the provider id or endpoint is Perplexity.
func PerplexityProvider(providerID, baseURL string) bool {
	if strings.EqualFold(strings.TrimSpace(providerID), "perplexity") {
		return true
	}
	return strings.Contains(strings.ToLower(strings.TrimSpace(baseURL)), "perplexity.ai")
}

// OpenRouterProvider reports whether the provider id is OpenRouter.
func OpenRouterProvider(providerID string) bool {
	return strings.EqualFold(strings.TrimSpace(providerID), ProviderIDOpenRouter)
}

// OpenRouter reports whether the provider identity is OpenRouter, by its
// configured id OR its endpoint host. A gateway configured with another id
// pointed at openrouter.ai still speaks the OpenRouter wire shape.
func OpenRouter(providerID, baseURL string) bool {
	if OpenRouterProvider(providerID) {
		return true
	}
	lower := strings.ToLower(strings.TrimSpace(baseURL))
	return strings.Contains(lower, "openrouter.ai")
}

// OpenRouterSearchModel reports whether OpenRouter can carry its
// openrouter:web_search server tool for the model. The server tool is the
// OpenRouter wire; capability inference only authorizes it for models with
// web-search family evidence (OpenAI Responses/Chat search, Claude, Perplexity
// sonar), matching internal/modelcfg's provider.openrouter rule. The driver
// applies the same whitelist so a manual override on an unrecognized model
// fails closed with the typed error instead of sending a tool upstream rejects.
func OpenRouterSearchModel(id string) bool {
	return OpenAIChatSearchModel(id) || OpenAIResponsesSearchModel(id) || ClaudeModel(id) || PerplexitySearchModel(id)
}

// WireNativeSearchSupported reports whether the execution wire can carry a
// provider-native web search construct for the model. It is the single
// decision the drivers apply and the resolver consults when validating a
// manual capability override.
func WireNativeSearchSupported(apiType, providerID, baseURL, modelID string) bool {
	switch apiType {
	case APITypeAnthropicMessages:
		return ClaudeModel(modelID)
	case APITypeOpenAIResponses:
		return OpenAIResponsesSearchModel(modelID)
	case APITypeOpenAIChatCompletions:
		if OpenRouter(providerID, baseURL) {
			return OpenRouterSearchModel(modelID)
		}
		if OpenAIChatSearchModel(modelID) {
			return true
		}
		return PerplexityProvider(providerID, baseURL) && PerplexitySearchModel(modelID)
	default:
		return false
	}
}

// FirstPartyEndpoint reports whether the provider endpoint is a first-party
// vendor endpoint (api.anthropic.com, api.openai.com, api.perplexity.ai).
// Gateways (OpenRouter, proxies, local gateways) default native search off:
// they require an explicit tenant opt-in or a per-selection switch true, so a
// gateway is never billed for searches a tenant did not ask for.
func FirstPartyEndpoint(apiType, baseURL string) bool {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Host == "" {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	switch apiType {
	case APITypeAnthropicMessages:
		return host == "api.anthropic.com"
	case APITypeOpenAIResponses:
		return host == "api.openai.com"
	case APITypeOpenAIChatCompletions:
		switch host {
		case "api.openai.com", "api.perplexity.ai":
			return true
		}
		return false
	default:
		return false
	}
}
