// Package nativesearch holds the provider-native web search model-family
// predicates shared by the model configuration inference (internal/modelcfg)
// and the provider wire drivers (internal/provider). It is a leaf package: it
// imports nothing from keel, so both layers can agree on which models a wire
// can carry without an import cycle.
package nativesearch

import "strings"

// ProviderID is the configured provider identity that owns the OpenRouter
// server-tool wire shape.
const ProviderIDOpenRouter = "openrouter"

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
// next character is a separator or a version digit. Audio/realtime/search
// variants are excluded from the chat families.
func HasIDPrefix(id, prefix string) bool {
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
		"gpt-4o", "gpt-4.1", "gpt-5", "gpt-6", "gpt-chat", "o1", "o3", "o4",
	} {
		if HasIDPrefix(normalized, prefix) {
			return true
		}
	}
	return false
}

// PerplexitySearchModel reports whether the model is a Perplexity sonar/online
// model (search is intrinsic to the model).
func PerplexitySearchModel(id string) bool {
	normalized := NormalizeModelID(id)
	return strings.Contains(normalized, "sonar") || strings.Contains(normalized, "online")
}

// OpenRouterProvider reports whether the provider id is OpenRouter.
func OpenRouterProvider(providerID string) bool {
	return strings.EqualFold(strings.TrimSpace(providerID), ProviderIDOpenRouter)
}
