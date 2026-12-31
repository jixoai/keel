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
// models that always search.
func nativeWebSearchOptionsChat() map[string]any {
	return map[string]any{"search_context_size": "medium"}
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
	return block
}

// webSearchFromResponses merges streamed search call items and citations into
// one durable block for a partial message.
func webSearchFromResponses(calls []agentcore.WebSearchContent, citations []agentcore.TextCitation) agentcore.WebSearchContent {
	block := agentcore.WebSearchContent{Type: agentcore.ContentTypeWebSearch, Provider: "openai"}
	for _, call := range calls {
		block.Queries = append(block.Queries, call.Queries...)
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
// from the Responses usage extra fields (server_tool_use_details or a
// top-level web_search_requests counter).
func responsesWebSearchRequests(usage responses.ResponseUsage) int {
	if field, ok := usage.JSON.ExtraFields["web_search_requests"]; ok {
		if value := intField(field.Raw()); value > 0 {
			return value
		}
	}
	field, ok := usage.JSON.ExtraFields["server_tool_use_details"]
	if !ok {
		return 0
	}
	var details struct {
		WebSearchRequests int `json:"web_search_requests"`
	}
	if err := json.Unmarshal([]byte(field.Raw()), &details); err == nil {
		return details.WebSearchRequests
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
// this provider can carry the native search construct for model. OpenRouter
// carries its server tool on any model; first-party OpenAI Chat Completions
// accepts web_search_options only on dedicated search models (gpt-4o-search,
// gpt-4o-mini-search, gpt-5-search-api); any other gateway is OpenAI-compatible
// and takes web_search_options as its extension. The driver fails closed for
// the first-party non-search case instead of sending a parameter the API
// rejects with a 400.
func openAIChatNativeSearchSupported(providerID, model string) bool {
	if isOpenRouterProvider(providerID) {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(providerID), "openai") {
		return strings.Contains(strings.ToLower(model), "search")
	}
	return true
}

// replayAnthropicWebSearch returns the verbatim Anthropic blocks recorded on a
// webSearch content block. Each entry is a raw content-block JSON object.
func replayAnthropicWebSearch(block agentcore.WebSearchContent) []map[string]any {
	out := make([]map[string]any, 0, len(block.Replay))
	for _, raw := range block.Replay {
		var object map[string]any
		if err := json.Unmarshal(raw, &object); err != nil {
			continue
		}
		if _, ok := object["type"]; !ok {
			continue
		}
		out = append(out, object)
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
