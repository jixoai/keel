package nativesearch

import "testing"

// TestFamilyPredicates pins the model-family whitelist shared by inference and
// the wire drivers.
func TestFamilyPredicates(t *testing.T) {
	claude := []string{"claude-sonnet-4-5", "anthropic/claude-opus-4.8-fast", "CLAUDE-3-OPUS"}
	for _, id := range claude {
		if !ClaudeModel(id) {
			t.Fatalf("ClaudeModel(%q) = false", id)
		}
	}
	for _, id := range []string{"gpt-5", "gemini-3.1-pro-preview", "deepseek-v4.1-flash"} {
		if ClaudeModel(id) {
			t.Fatalf("ClaudeModel(%q) = true", id)
		}
	}

	responses := []string{
		"gpt-4o", "gpt-4.1-mini", "gpt-4.5-preview", "gpt-5", "gpt-6.3-astra",
		"gpt-chat-latest", "chatgpt-4o-latest", "codex-mini-latest", "o1", "o3-mini", "o4",
	}
	for _, id := range responses {
		if !OpenAIResponsesSearchModel(id) {
			t.Fatalf("OpenAIResponsesSearchModel(%q) = false", id)
		}
	}
	for _, id := range []string{"gpt-oss-120b", "gpt-5-search-api", "gpt-4o-audio-preview", "gpt-4o-realtime", "gpt-4o-mini-tts", "gpt-image-1", "gemini-3.1-pro-preview"} {
		if OpenAIResponsesSearchModel(id) {
			t.Fatalf("OpenAIResponsesSearchModel(%q) = true", id)
		}
	}

	chatSearch := []string{"gpt-4o-search-preview", "gpt-4o-mini-search-preview", "gpt-5-search-api"}
	for _, id := range chatSearch {
		if !OpenAIChatSearchModel(id) {
			t.Fatalf("OpenAIChatSearchModel(%q) = false", id)
		}
	}
	if OpenAIChatSearchModel("gpt-4o") {
		t.Fatal("OpenAIChatSearchModel(gpt-4o) = true")
	}

	perplexity := []string{"sonar", "sonar-pro", "sonar-deep-research", "sonar-reasoning", "sonar-pro-search", "llama-3.1-sonar-large-128k-online", "llama-3-sonar-small-32k-chat"}
	for _, id := range perplexity {
		if !PerplexitySearchModel(id) {
			t.Fatalf("PerplexitySearchModel(%q) = false", id)
		}
	}
	// Substring-only models are not Perplexity search models.
	for _, id := range []string{"online-chat-model", "my-sonar-wrapper", "gpt-4o", "deep-research-preview-04-2026", "pplx-decider-v1.2", "pplx-embed-v1-0.6b"} {
		if PerplexitySearchModel(id) {
			t.Fatalf("PerplexitySearchModel(%q) = true (substring overmatch)", id)
		}
	}
	// The intrinsic family needs the Perplexity provider/endpoint.
	if WireNativeSearchSupported(APITypeOpenAIChatCompletions, "mygw", "https://gw.example/v1", "sonar-pro") {
		t.Fatal("sonar on a non-Perplexity gateway authorized")
	}
	if !WireNativeSearchSupported(APITypeOpenAIChatCompletions, "perplexity", "", "sonar-pro") {
		t.Fatal("sonar on perplexity provider refused")
	}
	if !WireNativeSearchSupported(APITypeOpenAIChatCompletions, "perplexity-gw", "https://api.perplexity.ai/v1", "sonar") {
		t.Fatal("sonar on perplexity endpoint refused")
	}
}

// TestWireAndEndpointPredicates pins the shared wire/endpoint policy.
func TestWireAndEndpointPredicates(t *testing.T) {
	if !WireNativeSearchSupported(APITypeOpenAIResponses, "openai", "https://api.openai.com/v1", "gpt-5") {
		t.Fatal("gpt-5 on Responses refused")
	}
	if WireNativeSearchSupported(APITypeOpenAIResponses, "google", "", "gemini-3.1-pro-preview") {
		t.Fatal("gemini on Responses authorized")
	}
	if !WireNativeSearchSupported(APITypeAnthropicMessages, "anthropic", "", "claude-sonnet-4-5") {
		t.Fatal("claude on Anthropic refused")
	}
	if WireNativeSearchSupported(APITypeAnthropicMessages, "anthropic", "", "deepseek-v4.1-flash") {
		t.Fatal("non-claude on Anthropic authorized")
	}
	if !WireNativeSearchSupported(APITypeOpenAIChatCompletions, "openrouter", "", "openai/gpt-4o") {
		t.Fatal("openrouter gpt-4o refused")
	}
	if WireNativeSearchSupported(APITypeOpenAIChatCompletions, "openrouter", "", "vendor/arbitrary") {
		t.Fatal("openrouter arbitrary model authorized")
	}
	if !OpenRouter("custom-or", "https://openrouter.ai/api/v1") {
		t.Fatal("openrouter.ai endpoint not recognized")
	}
	if OpenRouter("custom", "https://example.com/v1") {
		t.Fatal("plain gateway recognized as OpenRouter")
	}
	firstParty := []struct{ apiType, baseURL string }{
		{APITypeAnthropicMessages, "https://api.anthropic.com"},
		{APITypeOpenAIResponses, "https://api.openai.com/v1"},
		{APITypeOpenAIChatCompletions, "https://api.openai.com/v1"},
		{APITypeOpenAIChatCompletions, "https://api.perplexity.ai"},
	}
	for _, tc := range firstParty {
		if !FirstPartyEndpoint(tc.apiType, tc.baseURL) {
			t.Fatalf("FirstPartyEndpoint(%s, %s) = false", tc.apiType, tc.baseURL)
		}
	}
	for _, tc := range []struct{ apiType, baseURL string }{
		{APITypeAnthropicMessages, "https://magpie.aiweb.xin"},
		{APITypeOpenAIResponses, "https://gw.example/v1"},
		{APITypeOpenAIChatCompletions, "http://127.0.0.1:11434/v1"},
		{APITypeOpenAIResponses, ""},
		{APITypeOpenAIChatCompletions, "https://openrouter.ai/api/v1"},
	} {
		if FirstPartyEndpoint(tc.apiType, tc.baseURL) {
			t.Fatalf("FirstPartyEndpoint(%s, %s) = true, want gateway default-off", tc.apiType, tc.baseURL)
		}
	}
}
