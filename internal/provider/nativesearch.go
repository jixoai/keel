package provider

// Provider-native web search (issue #761).
//
// When StreamConfig.NativeWebSearch is true, each text wire sends its native
// search construct and its decoder surfaces the results/citations/usage as
// durable agentcore content:
//
//   - Chat Completions: web_search_options; url_citation annotations
//   - OpenAI Responses: tools [{type:"web_search"}]; web_search_call items,
//     url_citation annotations, server_tool_use_details.web_search_requests
//   - Anthropic Messages: tools [{type:"web_search_20250305",
//     name:"web_search"}]; server_tool_use + web_search_tool_result blocks,
//     web_search_result_location citations, usage.server_tool_use
//
// A driver whose wire has no native search encoding rejects the request early
// (typed ErrNativeWebSearchUnsupported) instead of silently dropping the flag.

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/openai/openai-go/responses"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/nativesearch"
)

// ErrNativeWebSearchUnsupported is the early "cannot build the stream" error
// returned when native web search is requested on a wire or model that has no
// encoding for it.
var ErrNativeWebSearchUnsupported = errors.New("provider: native web search is not supported by this wire")

// NativeWebSearchUnsupportedError names the driver/model pair in the refusal
// without ever carrying a credential.
type NativeWebSearchUnsupportedError struct {
	Provider string
	Model    string
	Reason   string
}

func (e *NativeWebSearchUnsupportedError) Error() string {
	identity := strings.TrimSpace(e.Model)
	if e.Provider != "" {
		identity = e.Provider + "/" + identity
	}
	reason := strings.TrimSpace(e.Reason)
	if reason == "" {
		reason = "this wire has no provider-native web search encoding"
	}
	return fmt.Sprintf("native web search unsupported for %s: %s", identity, reason)
}

// Unwrap makes errors.Is(err, ErrNativeWebSearchUnsupported) work.
func (e *NativeWebSearchUnsupportedError) Unwrap() error { return ErrNativeWebSearchUnsupported }

func unsupportedNativeWebSearch(providerName, model, reason string) error {
	return &NativeWebSearchUnsupportedError{Provider: providerName, Model: model, Reason: reason}
}

// providerIdentity picks the configured provider id for a driver-side native
// search capability check, falling back to the driver's own name when the
// config carries none (the flat legacy path).
func providerIdentity(configured, driverName string) string {
	if strings.TrimSpace(configured) != "" {
		return strings.TrimSpace(configured)
	}
	return strings.TrimSpace(driverName)
}

// providerBaseURL keeps the configured endpoint identity, falling back to the
// driver's endpoint when the flat legacy path did not stamp one.
func providerBaseURL(configured, driverBaseURL string) string {
	if strings.TrimSpace(configured) != "" {
		return strings.TrimSpace(configured)
	}
	return strings.TrimSpace(driverBaseURL)
}

// nativeWebSearchToolAnthropic is the Anthropic server tool definition sent
// when native search is enabled. The basic 20250305 version works on every
// active Claude model (dynamic filtering 20260209 is opt-in and model-bound);
// max_uses bounds the provider-side search count per turn.
func nativeWebSearchToolAnthropic() map[string]any {
	return map[string]any{
		"type":     "web_search_20250305",
		"name":     "web_search",
		"max_uses": 8,
	}
}

// appendAnthropicWebSearchTool appends the Anthropic web search server tool to
// the encoded function-tool list.
func appendAnthropicWebSearchTool(existing any) []map[string]any {
	tool := nativeWebSearchToolAnthropic()
	switch tools := existing.(type) {
	case []map[string]any:
		out := make([]map[string]any, 0, len(tools)+1)
		out = append(out, tools...)
		return append(out, tool)
	default:
		return []map[string]any{tool}
	}
}

// nativeWebSearchOptionsChat is the Chat Completions web_search_options body.
// medium is the API default context size; the field is an empty object on
// models that always search. A resolved request patch may tune
// search_context_size (low|medium|high); an invalid value falls back to medium
// and no other key is forwarded.
func nativeWebSearchOptionsChat(extra map[string]any) map[string]any {
	options := map[string]any{"search_context_size": "medium"}
	// The request patch may tune search_context_size (low|medium|high); the
	// managed key still cannot be removed or rewritten to a non-object, and
	// the default medium applies when the patch names no valid value.
	if patch, ok := extra["web_search_options"].(map[string]any); ok {
		if value, ok := patch["search_context_size"].(string); ok {
			switch value {
			case "low", "medium", "high":
				options["search_context_size"] = value
			}
		}
	}
	return options
}

// nativeWebSearchToolResponses is the Responses API web_search tool body. The
// current web_search type supports filters/external access and is the
// recommended form for new integrations.
func nativeWebSearchToolResponses() map[string]any {
	return map[string]any{"type": "web_search"}
}

// anthropicWebSearchResults decodes the content of a web_search_tool_result
// block and builds the durable webSearch content block.
func anthropicWebSearchResultBlock(index int, raw json.RawMessage) agentcore.WebSearchContent {
	block := agentcore.WebSearchContent{Type: agentcore.ContentTypeWebSearch, Provider: "anthropic"}
	// Anthropic's wire shape uses snake_case fields: page_age, encrypted_content.
	var results []struct {
		URL              string `json:"url"`
		Title            string `json:"title"`
		PageAge          string `json:"page_age"`
		EncryptedContent string `json:"encrypted_content"`
	}
	if err := json.Unmarshal(raw, &results); err == nil {
		for _, result := range results {
			block.Results = append(block.Results, agentcore.WebSearchResult{
				URL:              result.URL,
				Title:            result.Title,
				PageAge:          result.PageAge,
				EncryptedContent: result.EncryptedContent,
			})
		}
	}
	var errorBlock struct {
		Type      string `json:"type"`
		ErrorCode string `json:"error_code"`
	}
	if err := json.Unmarshal(raw, &errorBlock); err == nil && errorBlock.Type == "web_search_tool_result_error" {
		block.Error = errorBlock.ErrorCode
		if block.Error == "" {
			block.Error = "web_search_tool_result_error"
		}
	}
	_ = index
	return block
}

// responsesSearchQuery reads the query of a completed web_search_call item.
func responsesSearchQuery(item responses.ResponseFunctionWebSearch) string {
	if action := item.Action; action.Type != "" {
		if search := action.AsSearch(); search.Type == "search" && search.Query != "" {
			return search.Query
		}
	}
	return ""
}

// searchCallFromItem records one streaming web_search_call item.
func searchCallFromItem(item responses.ResponseFunctionWebSearch) agentcore.WebSearchContent {
	block := agentcore.WebSearchContent{Type: agentcore.ContentTypeWebSearch, Provider: "openai"}
	if query := responsesSearchQuery(item); query != "" {
		block.Queries = []string{query}
	}
	if raw := item.RawJSON(); raw != "" && raw != "null" {
		block.Replay = []json.RawMessage{json.RawMessage(raw)}
	}
	return block
}

// webSearchFromResponses merges streamed search call items and citations into
// one durable block for a partial message.
func webSearchFromResponses(calls []agentcore.WebSearchContent, citations []agentcore.TextCitation) agentcore.WebSearchContent {
	block := agentcore.WebSearchContent{Type: agentcore.ContentTypeWebSearch, Provider: "openai"}
	for _, call := range calls {
		block.Queries = append(block.Queries, call.Queries...)
		block.Replay = append(block.Replay, call.Replay...)
	}
	if len(citations) > 0 {
		block.Results = citationsToResults(citations)
	}
	return block
}

// responsesTextAndCitations collects the message output text and its
// url_citation annotations. The annotations keep their URL/Title and optional
// character indexes.
func responsesTextAndCitations(resp *responses.Response) (string, []agentcore.TextCitation) {
	var text strings.Builder
	var citations []agentcore.TextCitation
	for _, item := range resp.Output {
		message := item.AsMessage()
		if message.Type != "message" {
			continue
		}
		for _, content := range message.Content {
			part := content.AsOutputText()
			if part.Type != "output_text" {
				continue
			}
			text.WriteString(part.Text)
			for _, annotation := range part.Annotations {
				if annotation.Type != "url_citation" {
					continue
				}
				citation := annotation.AsURLCitation()
				if citation.URL == "" {
					continue
				}
				citations = append(citations, agentcore.TextCitation{
					Type:       "url_citation",
					URL:        citation.URL,
					Title:      citation.Title,
					StartIndex: int(citation.StartIndex),
					EndIndex:   int(citation.EndIndex),
				})
			}
		}
	}
	return text.String(), dedupeCitations(citations)
}

// responsesWebSearchRequests reads the provider-reported web search call count
// from the Responses usage extra fields. Shapes seen upstream:
//
//   - top-level usage.web_search_requests (gateways)
//   - usage.server_tool_use_details.web_search_requests (OpenRouter)
//   - usage.tool_usage.web_search.num_requests (first-party OpenAI Responses;
//     the pinned openai-go v1.12.0 ResponseUsage has no typed field for it, so
//     it arrives in the JSON extra-field bag)
func responsesWebSearchRequests(usage responses.ResponseUsage) int {
	if field, ok := usage.JSON.ExtraFields["web_search_requests"]; ok {
		if value := intField(field.Raw()); value > 0 {
			return value
		}
	}
	if field, ok := usage.JSON.ExtraFields["server_tool_use_details"]; ok {
		var details struct {
			WebSearchRequests int `json:"web_search_requests"`
		}
		if err := json.Unmarshal([]byte(field.Raw()), &details); err == nil && details.WebSearchRequests > 0 {
			return details.WebSearchRequests
		}
	}
	if field, ok := usage.JSON.ExtraFields["tool_usage"]; ok {
		var usageTool struct {
			WebSearchRequests int `json:"web_search_requests"`
			WebSearch         struct {
				NumRequests int `json:"num_requests"`
			} `json:"web_search"`
		}
		if err := json.Unmarshal([]byte(field.Raw()), &usageTool); err == nil {
			if usageTool.WebSearch.NumRequests > 0 {
				return usageTool.WebSearch.NumRequests
			}
			if usageTool.WebSearchRequests > 0 {
				return usageTool.WebSearchRequests
			}
		}
	}
	return 0
}

// intField parses a JSON number or numeric string.
func intField(raw string) int {
	var n int
	if err := json.Unmarshal([]byte(raw), &n); err == nil {
		return n
	}
	var s string
	if err := json.Unmarshal([]byte(raw), &s); err == nil {
		var parsed int
		if _, err := fmt.Sscanf(s, "%d", &parsed); err == nil {
			return parsed
		}
	}
	return 0
}

// appendNativeSearchContent appends one provider-native search block if the
// message does not already carry the same result set (dedupe on URL sequence).
func appendNativeSearchContent(content agentcore.ContentList, block agentcore.WebSearchContent) agentcore.ContentList {
	if len(block.Results) == 0 && block.Error == "" && len(block.Queries) == 0 {
		return content
	}
	for _, existing := range content {
		if prior, ok := existing.(agentcore.WebSearchContent); ok && prior.Provider == block.Provider && sameSearchResults(prior.Results, block.Results) {
			return content
		}
	}
	return append(content, block)
}

func sameSearchResults(a, b []agentcore.WebSearchResult) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].URL != b[i].URL || a[i].Title != b[i].Title {
			return false
		}
	}
	return true
}

// openaiAnnotationCitation maps one Chat Completions url_citation annotation.
func openaiAnnotationCitation(annotation openaiAnnotation) (agentcore.TextCitation, bool) {
	url := annotation.URLCitation.URL
	title := annotation.URLCitation.Title
	start := annotation.URLCitation.StartIndex
	end := annotation.URLCitation.EndIndex
	if annotation.Type != "" && annotation.Type != "url_citation" {
		return agentcore.TextCitation{}, false
	}
	if url == "" {
		url, title, start, end = annotation.URL, annotation.Title, annotation.StartIndex, annotation.EndIndex
	}
	if url == "" {
		return agentcore.TextCitation{}, false
	}
	return agentcore.TextCitation{
		Type: "url_citation", URL: url, Title: title, StartIndex: start, EndIndex: end,
	}, true
}

// dedupeCitations collapses consecutive duplicate URL citations keeping the
// first occurrence (streaming deltas may repeat the same annotation).
func dedupeCitations(citations []agentcore.TextCitation) []agentcore.TextCitation {
	if len(citations) == 0 {
		return nil
	}
	out := make([]agentcore.TextCitation, 0, len(citations))
	seen := make(map[string]struct{}, len(citations))
	for _, c := range citations {
		key := c.URL + "\x00" + c.Title + "\x00" + c.EncryptedIndex
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, c)
	}
	return out
}

// citationsToResults projects inline citations into the results list carried
// by the durable webSearch block (Chat Completions has no separate result
// list; the annotated URLs are the sources).
func citationsToResults(citations []agentcore.TextCitation) []agentcore.WebSearchResult {
	out := make([]agentcore.WebSearchResult, 0, len(citations))
	for _, c := range citations {
		if c.URL == "" {
			continue
		}
		out = append(out, agentcore.WebSearchResult{URL: c.URL, Title: c.Title})
	}
	return out
}

// openAIChatNativeSearchSupported reports whether the Chat Completions wire of
// this provider can carry the native search construct for model. The whitelist
// is deliberately narrow and shared with the modelcfg inference rules (the same
// NativeWebSearchEvidenceForID evidence): a capability is authorized only where
// the wire can encode it.
//
//   - OpenRouter (by provider id or openrouter.ai endpoint) carries its
//     openrouter:web_search server tool for the web-search model families only
//     (OpenAI Responses/Chat search, Claude, Perplexity sonar); an arbitrary
//     model is refused, matching the inference rule.
//   - OpenAI Chat Completions accepts web_search_options only on dedicated
//     *-search-* models (gpt-4o-search-preview, gpt-5-search-api).
//   - Every other provider is refused unless the model is one of those
//     dedicated search models; a Perplexity sonar model additionally requires
//     the Perplexity provider/endpoint (intrinsic search). A CSV row whose
//     webSearch=true describes the vendor's own API (Google grounding, xAI live
//     search, Moonshot/Meta search) does not make web_search_options encodable
//     on this wire; the driver fails closed with a typed error instead of
//     sending a parameter the endpoint rejects with a 400.
func openAIChatNativeSearchSupported(providerID, baseURL, model string) bool {
	if nativesearch.OpenRouter(providerID, baseURL) {
		// OpenRouter is consistent with the inference layer: only models the
		// family evidence recognizes are allowed; an arbitrary model on
		// OpenRouter is refused (a manual true fails closed with the typed
		// error instead of sending an unsupported server tool).
		return nativesearch.OpenRouterSearchModel(model)
	}
	return nativesearch.OpenAIChatSearchModel(model) ||
		(nativesearch.PerplexityProvider(providerID, baseURL) && nativesearch.PerplexitySearchModel(model))
}

// responsesNativeSearchSupported reports whether the Responses wire can carry
// the web_search tool for model. It mirrors the modelcfg openai-responses
// evidence rule: OpenAI GPT/o-series chat families only (gpt-oss, dedicated
// *-search-* Chat models and audio/image/realtime variants are excluded). A
// manual capability override on any other model fails closed in the driver.
func responsesNativeSearchSupported(_ string, model string) bool {
	return nativesearch.OpenAIResponsesSearchModel(model)
}

// anthropicNativeSearchSupported reports whether the Anthropic Messages wire
// can carry the web_search_20250305 server tool for model: claude-* models
// only (the same rule as the modelcfg protocol.anthropic.claude evidence).
func anthropicNativeSearchSupported(_ string, model string) bool {
	return nativesearch.ClaudeModel(model)
}

// replayAnthropicWebSearch returns the verbatim Anthropic blocks recorded on a
// webSearch content block. Only blocks recorded by the Anthropic wire are
// replayed (Provider=="anthropic") and only the two server-tool block types the
// Messages API accepts as history: server_tool_use and web_search_tool_result.
// A block recorded by another wire (for example a Responses web_search_call
// after an in-session model switch) is never emitted into an Anthropic request.
func replayAnthropicWebSearch(block agentcore.WebSearchContent) []map[string]any {
	if block.Provider != "anthropic" {
		return nil
	}
	out := make([]map[string]any, 0, len(block.Replay))
	for _, raw := range block.Replay {
		var object map[string]any
		if err := json.Unmarshal(raw, &object); err != nil {
			continue
		}
		switch object["type"] {
		case "server_tool_use", "web_search_tool_result":
			out = append(out, object)
		}
	}
	return out
}

// anthropicCitationsParam maps stored text citations back to Anthropic's
// citation shape for replay. Only citations that carry an encrypted_index can
// be replayed by the API; plain url-only citations are display facts.
func anthropicCitationsParam(citations []agentcore.TextCitation) []map[string]any {
	out := make([]map[string]any, 0, len(citations))
	for _, c := range citations {
		if c.EncryptedIndex == "" {
			continue
		}
		entry := map[string]any{
			"type":            "web_search_result_location",
			"url":             c.URL,
			"encrypted_index": c.EncryptedIndex,
		}
		if c.Title != "" {
			entry["title"] = c.Title
		}
		if c.CitedText != "" {
			entry["cited_text"] = c.CitedText
		}
		out = append(out, entry)
	}
	return out
}
