// Copied from github.com/smallnest/pigo@891d1f3 (MIT License).
// Upstream: internal/provider/openai.go
// Modified for keel: module import paths rewritten; see docs/UPSTREAM.md.

// This file implements the OpenAI-compatible streaming decoder (US-009): a
// stateful Decoder (see transport.go) for the OpenAI Chat Completions SSE
// stream, which is also the wire format spoken by most third-party gateways
// (OpenRouter, Groq, together, local servers, …). Selecting the base URL is a
// transport concern (NewRequest builds the *http.Request), so this decoder is
// base-URL agnostic and reused across every OpenAI-compatible provider.
//
// OpenAI streams a sequence of chat.completion.chunk objects:
//
//	{"choices":[{"delta":{"role":"assistant"}}]}                 → first chunk
//	{"choices":[{"delta":{"content":"Hel"}}]}                    → text delta
//	{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1",
//	    "function":{"name":"f","arguments":"{\"a\":"}}}]}]}       → tool-call delta
//	{"choices":[{"finish_reason":"tool_calls"}]}                 → stop reason
//	{"usage":{"prompt_tokens":10,"completion_tokens":5}}         → final usage
//	[DONE]                                                        → transport-level
//
// Per the dual failure model (FR-13) the decoder never panics: malformed
// payloads surface as a returned error which the transport turns into a
// terminal StreamErrorEvent.
package provider

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/jixoai/keel/internal/agentcore"
)

// openaiToolCall accumulates one streamed tool call, keyed by its delta index.
// id/name arrive once (usually in the first fragment); arguments accumulate.
type openaiToolCall struct {
	id   string
	name string
	args strings.Builder
}

// OpenAIDecoder is the stateful SSE decoder for the OpenAI Chat Completions API
// and compatible gateways. It implements the transport Decoder interface and is
// not safe for concurrent use — the transport drives it from one goroutine.
type OpenAIDecoder struct {
	text      strings.Builder
	thinking  strings.Builder // reasoning_content / reasoning stream (if any)
	toolCalls map[int]*openaiToolCall
	toolOrder []int // tool-call indices in first-seen order

	responseID       string
	responseModel    string
	inputTokens      int
	outputTokens     int
	cacheReadTokens  int
	cacheWriteTokens int
	reasoningTokens  int
	stopReason       string // mapped pigo stop reason (empty until finish_reason)
	done             bool
	// Native web search (issue #761): streamed url_citation annotations and
	// the search request counter reported on the usage chunk.
	citations         []agentcore.TextCitation
	webSearchRequests int
}

// NewOpenAIDecoder builds a fresh decoder for one streamed response.
func NewOpenAIDecoder() *OpenAIDecoder {
	return &OpenAIDecoder{toolCalls: make(map[int]*openaiToolCall)}
}

// openaiChunk is the streamed chat.completion.chunk envelope.
type openaiChunk struct {
	ID      string `json:"id"`
	Model   string `json:"model"`
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
			// Annotations carries url_citation entries on web-search models
			// (OpenAI / OpenRouter). A citation-only chunk may have empty content.
			Annotations []openaiAnnotation `json:"annotations"`
			// ReasoningContent carries the model's reasoning/thinking stream on the
			// OpenAI wire (DeepSeek-R1, Kimi, and other reasoning models put their
			// chain-of-thought here). Some gateways name it "reasoning" instead, so
			// both are accepted; without this field the thinking stream is silently
			// dropped from the response and from history.
			ReasoningContent string            `json:"reasoning_content"`
			Reasoning        string            `json:"reasoning"`
			ToolCalls        []openaiToolDelta `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		// PromptTokensDetails holds the cache breakdown. cached_tokens and
		// cache_write_tokens are subsets of prompt_tokens (some gateways report
		// the latter); Usage.input is normalized to exclude them.
		PromptTokensDetails *struct {
			CachedTokens     int `json:"cached_tokens"`
			CacheWriteTokens int `json:"cache_write_tokens"`
		} `json:"prompt_tokens_details"`
		// CompletionTokensDetails.ReasoningTokens is the reasoning subset of the
		// completion tokens (already included in CompletionTokens).
		CompletionTokensDetails *struct {
			ReasoningTokens int `json:"reasoning_tokens"`
		} `json:"completion_tokens_details"`
		// WebSearchRequests is the provider-reported native search call count
		// (tool_usage / server_tool_use_details / web_search_requests variants
		// seen on gateways and OpenRouter).
		WebSearchRequests    int `json:"web_search_requests"`
		ServerToolUseDetails *struct {
			WebSearchRequests int `json:"web_search_requests"`
		} `json:"server_tool_use_details"`
		ToolUsage *struct {
			WebSearchRequests int `json:"web_search_requests"`
		} `json:"tool_usage"`
	} `json:"usage"`
	// Some gateways surface an error object inline on the stream.
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

// openaiAnnotation is one streamed message annotation: url_citation for web
// search results.
type openaiAnnotation struct {
	Type        string `json:"type"`
	URLCitation struct {
		URL        string `json:"url"`
		Title      string `json:"title"`
		StartIndex int    `json:"start_index"`
		EndIndex   int    `json:"end_index"`
	} `json:"url_citation"`
	// Some gateways expose the fields at the annotation level.
	URL        string `json:"url"`
	Title      string `json:"title"`
	StartIndex int    `json:"start_index"`
	EndIndex   int    `json:"end_index"`
}

type openaiToolDelta struct {
	Index    int    `json:"index"`
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// Decode turns one OpenAI SSE data payload into zero or more StreamEvents.
func (d *OpenAIDecoder) Decode(payload []byte) ([]StreamEvent, error) {
	var chunk openaiChunk
	if err := json.Unmarshal(payload, &chunk); err != nil {
		// A gateway that answers with an HTML error page (some report 200 and a
		// body) reaches this decoder as a non-JSON payload. A bare JSON syntax
		// error tells the operator nothing; a bounded, escaped snippet does.
		return nil, fmt.Errorf("openai: parse chunk: %w (upstream payload: %q)", err, snippet(payload, 120))
	}
	if chunk.Error != nil {
		msg := "openai stream error"
		if chunk.Error.Type != "" {
			msg = "openai " + chunk.Error.Type
		}
		if chunk.Error.Message != "" {
			msg += ": " + chunk.Error.Message
		}
		return nil, fmt.Errorf("%s", msg)
	}

	if chunk.ID != "" {
		d.responseID = chunk.ID
	}
	if chunk.Model != "" {
		d.responseModel = chunk.Model
	}
	if chunk.Usage != nil {
		cacheRead := 0
		cacheWrite := 0
		if details := chunk.Usage.PromptTokensDetails; details != nil {
			cacheRead = details.CachedTokens
			cacheWrite = details.CacheWriteTokens
		}
		d.cacheReadTokens = cacheRead
		d.cacheWriteTokens = cacheWrite
		// OpenAI's prompt_tokens includes cached tokens; PI's Usage.input is the
		// mutually exclusive remainder so input+cacheRead+cacheWrite reconstructs
		// the raw total without double counting in context estimation.
		d.inputTokens = chunk.Usage.PromptTokens - cacheRead - cacheWrite
		if d.inputTokens < 0 {
			d.inputTokens = 0
		}
		d.outputTokens = chunk.Usage.CompletionTokens
		if details := chunk.Usage.CompletionTokensDetails; details != nil {
			d.reasoningTokens = details.ReasoningTokens
		} else {
			d.reasoningTokens = 0
		}
		switch {
		case chunk.Usage.WebSearchRequests > 0:
			d.webSearchRequests = chunk.Usage.WebSearchRequests
		case chunk.Usage.ServerToolUseDetails != nil && chunk.Usage.ServerToolUseDetails.WebSearchRequests > 0:
			d.webSearchRequests = chunk.Usage.ServerToolUseDetails.WebSearchRequests
		case chunk.Usage.ToolUsage != nil && chunk.Usage.ToolUsage.WebSearchRequests > 0:
			d.webSearchRequests = chunk.Usage.ToolUsage.WebSearchRequests
		}
	}

	var events []StreamEvent
	for _, choice := range chunk.Choices {
		// Reasoning stream (DeepSeek-R1 / Kimi / …): reasoning_content is the
		// common field; a few gateways use "reasoning". Accumulate whichever is set.
		if r := choice.Delta.ReasoningContent; r != "" {
			d.thinking.WriteString(r)
			events = append(events, StreamThinkingEvent{Partial: d.partial()})
		} else if r := choice.Delta.Reasoning; r != "" {
			d.thinking.WriteString(r)
			events = append(events, StreamThinkingEvent{Partial: d.partial()})
		}
		if choice.Delta.Content != "" {
			d.text.WriteString(choice.Delta.Content)
			events = append(events, StreamTextEvent{Partial: d.partial()})
		}
		for _, tc := range choice.Delta.ToolCalls {
			d.applyToolDelta(tc)
			events = append(events, StreamToolCallEvent{Partial: d.partial()})
		}
		addedCitation := false
		for _, annotation := range choice.Delta.Annotations {
			citation, ok := openaiAnnotationCitation(annotation)
			if !ok {
				continue
			}
			d.citations = append(d.citations, citation)
			addedCitation = true
		}
		if addedCitation {
			// A citation-only chunk has empty content; still surface the update
			// so the partial carries the citation before the next text delta.
			events = append(events, StreamTextEvent{Partial: d.partial()})
		}
		if choice.FinishReason != "" {
			d.stopReason = mapOpenAIFinishReason(choice.FinishReason)
		}
	}
	return events, nil
}

// Finish flushes a terminal done event if the stream ended without an explicit
// terminator, so a partial response is still delivered rather than lost.
func (d *OpenAIDecoder) Finish() ([]StreamEvent, error) {
	if d.done {
		return nil, nil
	}
	return d.finishDone(), nil
}

// applyToolDelta merges one tool-call fragment into the accumulated state.
func (d *OpenAIDecoder) applyToolDelta(tc openaiToolDelta) {
	call := d.toolCalls[tc.Index]
	if call == nil {
		call = &openaiToolCall{}
		d.toolCalls[tc.Index] = call
		d.toolOrder = append(d.toolOrder, tc.Index)
	}
	if tc.ID != "" {
		call.id = tc.ID
	}
	if tc.Function.Name != "" {
		call.name = tc.Function.Name
	}
	call.args.WriteString(tc.Function.Arguments)
}

// finishDone builds the terminal assistant message and marks the decoder done.
func (d *OpenAIDecoder) finishDone() []StreamEvent {
	if d.done {
		return nil
	}
	d.done = true
	msg := d.partial()
	if msg.StopReason == "" {
		msg.StopReason = agentcore.StopReasonEndTurn
	}
	return []StreamEvent{StreamDoneEvent{Message: msg}}
}

// partial materializes the accumulated state into an AssistantMessage: the text
// block first (if any), then tool-call blocks in first-seen index order.
func (d *OpenAIDecoder) partial() agentcore.AssistantMessage {
	msg := agentcore.AssistantMessage{
		RoleField:     agentcore.RoleAssistant,
		API:           "openai",
		Provider:      "openai",
		StopReason:    d.stopReason,
		ResponseID:    d.responseID,
		ResponseModel: d.responseModel,
	}
	if d.inputTokens != 0 || d.outputTokens != 0 || d.cacheReadTokens != 0 ||
		d.cacheWriteTokens != 0 || d.reasoningTokens != 0 || d.webSearchRequests != 0 {
		msg.Usage = &agentcore.Usage{
			InputTokens:       d.inputTokens,
			OutputTokens:      d.outputTokens,
			CacheReadTokens:   d.cacheReadTokens,
			CacheWriteTokens:  d.cacheWriteTokens,
			ReasoningTokens:   d.reasoningTokens,
			WebSearchRequests: d.webSearchRequests,
		}
	}
	if d.thinking.Len() > 0 {
		msg.Content = append(msg.Content, agentcore.NewThinkingContent(d.thinking.String()))
	}
	if d.text.Len() > 0 {
		text := agentcore.NewTextContent(d.text.String())
		text.Citations = dedupeCitations(d.citations)
		msg.Content = append(msg.Content, text)
	}
	if citations := dedupeCitations(d.citations); len(citations) > 0 {
		block := agentcore.WebSearchContent{Type: agentcore.ContentTypeWebSearch, Provider: "openai"}
		block.Results = citationsToResults(citations)
		msg.Content = appendNativeSearchContent(msg.Content, block)
	}

	idx := make([]int, len(d.toolOrder))
	copy(idx, d.toolOrder)
	sort.Ints(idx)
	for _, i := range idx {
		call := d.toolCalls[i]
		if call == nil {
			continue
		}
		args := json.RawMessage(strings.TrimSpace(call.args.String()))
		if len(args) == 0 {
			args = json.RawMessage("{}")
		}
		msg.Content = append(msg.Content, agentcore.NewToolCallContent(call.id, call.name, args))
	}
	return msg
}

// mapOpenAIFinishReason maps an OpenAI finish_reason to the pigo StopReason set.
// Unknown reasons default to end_turn (a natural, non-error stop).
func mapOpenAIFinishReason(reason string) string {
	switch reason {
	case "length":
		return agentcore.StopReasonLength
	case "tool_calls", "function_call":
		return agentcore.StopReasonToolUse
	case "stop":
		return agentcore.StopReasonEndTurn
	default:
		return agentcore.StopReasonEndTurn
	}
}

// snippet returns at most n bytes of a payload as a printable, single-line
// string so an error can quote what the upstream actually sent.
func snippet(payload []byte, n int) string {
	if len(payload) > n {
		payload = payload[:n]
	}
	text := strings.Join(strings.Fields(string(payload)), " ")
	return text
}
