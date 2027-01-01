// Copied from github.com/smallnest/pigo@891d1f3 (MIT License).
// Upstream: internal/provider/anthropic.go
// Modified for keel: module import paths rewritten; see docs/UPSTREAM.md.

// This file implements the Anthropic Messages API streaming decoder (US-008).
// It is a stateful Decoder (see transport.go) that translates Anthropic SSE
// event payloads into the provider-agnostic AssistantMessageEvent set,
// accumulating a partial AssistantMessage as deltas arrive.
//
// Anthropic streams a fixed event sequence:
//
//	message_start        → seeds id/model and initial usage (input tokens)
//	content_block_start  → opens a text / thinking / tool_use block at an index
//	content_block_delta  → text_delta / thinking_delta / signature_delta /
//	                       input_json_delta append to the open block
//	content_block_stop   → closes the block (tool_use JSON is parsed here)
//	message_delta        → carries the final stop_reason and output-token usage
//	message_stop         → terminal; the accumulated message is emitted as done
//	error                → a runtime error payload → terminal error event
//
// Per the dual failure model (FR-13) the decoder never panics: malformed
// payloads and Anthropic `error` events are surfaced as a returned error (which
// the transport turns into a terminal StreamErrorEvent) rather than crashing.
package provider

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/jixoai/keel/internal/agentcore"
)

// anthropicBlock accumulates one content block's streaming state, keyed by its
// Anthropic content-block index. text/thinking append their deltas; tool_use
// accumulates a partial JSON string parsed lazily when the block is realized.
type anthropicBlock struct {
	kind        string // "text" | "thinking" | "tool_use" | "redacted_thinking" | "server_tool_use" | "web_search_tool_result"
	text        strings.Builder
	thinking    strings.Builder
	thinkingSig string
	textSig     string
	toolID      string
	toolName    string
	toolJSON    strings.Builder
	redacted    bool
	// Native web search (issue #761).
	citations  []agentcore.TextCitation
	searchRaw  json.RawMessage // web_search_tool_result content (results array or error object)
	searchID   string          // web_search_tool_result tool_use_id (or server_tool_use id)
	searchName string          // server_tool_use name
}

// AnthropicDecoder is the stateful SSE decoder for the Anthropic Messages API.
// It implements the transport Decoder interface. It is not safe for concurrent
// use — the transport drives it from a single goroutine.
type AnthropicDecoder struct {
	blocks map[int]*anthropicBlock
	order  []int // content-block indices in first-seen order

	responseID       string
	responseModel    string
	inputTokens      int
	outputTokens     int
	cacheReadTokens  int
	cacheWriteTokens int
	stopReason       string // mapped pigo stop reason (empty until message_delta)
	done             bool   // message_stop / done already emitted
	// Native web search (issue #761): provider-reported search call count.
	// Gateways may omit this usage counter (issue #777), so partial() falls
	// back to counting the search blocks when it is zero.
	webSearchRequests int
}

// NewAnthropicDecoder builds a fresh decoder for one streamed response.
func NewAnthropicDecoder() *AnthropicDecoder {
	return &AnthropicDecoder{blocks: make(map[int]*anthropicBlock)}
}

// anthropicEvent is the discriminated envelope shared by every Anthropic SSE
// data payload; fields are populated selectively by event type.
type anthropicEvent struct {
	Type  string `json:"type"`
	Index int    `json:"index"`

	Message *struct {
		ID    string          `json:"id"`
		Model string          `json:"model"`
		Usage *anthropicUsage `json:"usage"`
	} `json:"message"`

	ContentBlock *struct {
		Type string `json:"type"`
		// text
		Text string `json:"text"`
		// thinking
		Thinking string `json:"thinking"`
		// tool_use / server_tool_use
		ID        string `json:"id"`
		Name      string `json:"name"`
		ToolUseID string `json:"tool_use_id"`
		// web_search_tool_result: the content is either a result array or an
		// error object; RawMessage keeps both shapes for parsing at block stop.
		Content json.RawMessage `json:"content"`
		// citations may already ride on a text block start.
		Citations []anthropicCitation `json:"citations"`
	} `json:"content_block"`

	Delta *struct {
		Type string `json:"type"`
		// text_delta
		Text string `json:"text"`
		// thinking_delta
		Thinking string `json:"thinking"`
		// signature_delta
		Signature string `json:"signature"`
		// input_json_delta
		PartialJSON string `json:"partial_json"`
		// message_delta
		StopReason string `json:"stop_reason"`
		// web_search_tool_result delta content (gateway variant).
		Content json.RawMessage `json:"content"`
		// citations_delta: one web_search_result_location citation.
		Citation *anthropicCitation `json:"citation"`
	} `json:"delta"`

	Usage *anthropicUsage `json:"usage"`

	Error *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

type anthropicUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
	// CacheReadInputTokens is input served from the prompt cache;
	// CacheCreationInputTokens is input written into it. Anthropic reports these
	// separately from InputTokens (which is the uncached remainder), so they map
	// 1:1 without normalization.
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	// ServerToolUse counts provider-executed tools (web search, web fetch).
	ServerToolUse *struct {
		WebSearchRequests int `json:"web_search_requests"`
		WebFetchRequests  int `json:"web_fetch_requests"`
	} `json:"server_tool_use"`
}

// anthropicCitation is one web_search_result_location citation.
type anthropicCitation struct {
	Type           string `json:"type"`
	URL            string `json:"url"`
	Title          string `json:"title"`
	CitedText      string `json:"cited_text"`
	EncryptedIndex string `json:"encrypted_index"`
}

// Decode turns one Anthropic SSE data payload into zero or more StreamEvents.
func (d *AnthropicDecoder) Decode(payload []byte) ([]StreamEvent, error) {
	var ev anthropicEvent
	if err := json.Unmarshal(payload, &ev); err != nil {
		return nil, fmt.Errorf("anthropic: parse event: %w", err)
	}

	switch ev.Type {
	case "message_start":
		return d.onMessageStart(ev), nil
	case "content_block_start":
		return d.onBlockStart(ev), nil
	case "content_block_delta":
		return d.onBlockDelta(ev), nil
	case "content_block_stop":
		// Nothing to emit on stop; the block is already reflected in the partial.
		return nil, nil
	case "message_delta":
		return d.onMessageDelta(ev), nil
	case "message_stop":
		return d.finishDone(), nil
	case "ping":
		return nil, nil
	case "error":
		msg := "anthropic stream error"
		if ev.Error != nil {
			if ev.Error.Type != "" {
				msg = "anthropic " + ev.Error.Type
			}
			if ev.Error.Message != "" {
				msg += ": " + ev.Error.Message
			}
		}
		return nil, fmt.Errorf("%s", msg)
	default:
		// Unknown event types are ignored (forward-compatible).
		return nil, nil
	}
}

// Finish flushes a terminal done event if the stream ended without an explicit
// message_stop (e.g. a clean EOF mid-stream), so a partial response is still
// delivered rather than lost.
func (d *AnthropicDecoder) Finish() ([]StreamEvent, error) {
	if d.done {
		return nil, nil
	}
	return d.finishDone(), nil
}

func (d *AnthropicDecoder) onMessageStart(ev anthropicEvent) []StreamEvent {
	if ev.Message != nil {
		d.responseID = ev.Message.ID
		d.responseModel = ev.Message.Model
		if ev.Message.Usage != nil {
			d.inputTokens = ev.Message.Usage.InputTokens
			d.outputTokens = ev.Message.Usage.OutputTokens
			d.cacheReadTokens = ev.Message.Usage.CacheReadInputTokens
			d.cacheWriteTokens = ev.Message.Usage.CacheCreationInputTokens
			if ev.Message.Usage.ServerToolUse != nil && ev.Message.Usage.ServerToolUse.WebSearchRequests > 0 {
				d.webSearchRequests = ev.Message.Usage.ServerToolUse.WebSearchRequests
			}
		}
	}
	return []StreamEvent{StreamStartEvent{Partial: d.partial()}}
}

func (d *AnthropicDecoder) onBlockStart(ev anthropicEvent) []StreamEvent {
	if ev.ContentBlock == nil {
		return nil
	}
	b := &anthropicBlock{kind: ev.ContentBlock.Type}
	switch ev.ContentBlock.Type {
	case "text":
		b.text.WriteString(ev.ContentBlock.Text)
	case "thinking":
		b.thinking.WriteString(ev.ContentBlock.Thinking)
	case "redacted_thinking":
		b.redacted = true
	case "tool_use":
		b.toolID = ev.ContentBlock.ID
		b.toolName = ev.ContentBlock.Name
	case "server_tool_use":
		b.toolID = ev.ContentBlock.ID
		b.toolName = ev.ContentBlock.Name
		b.searchID = ev.ContentBlock.ID
		b.searchName = ev.ContentBlock.Name
	case "web_search_tool_result":
		b.toolID = ev.ContentBlock.ToolUseID
		b.searchRaw = ev.ContentBlock.Content
		b.searchID = ev.ContentBlock.ToolUseID
	}
	if len(ev.ContentBlock.Citations) > 0 {
		b.citations = append(b.citations, toAgentCitations(ev.ContentBlock.Citations)...)
	}
	d.putBlock(ev.Index, b)

	switch ev.ContentBlock.Type {
	case "thinking", "redacted_thinking":
		return []StreamEvent{StreamThinkingEvent{Partial: d.partial()}}
	case "tool_use", "server_tool_use":
		return []StreamEvent{StreamToolCallEvent{Partial: d.partial()}}
	case "web_search_tool_result":
		return []StreamEvent{StreamToolCallEvent{Partial: d.partial()}}
	default:
		return []StreamEvent{StreamTextEvent{Partial: d.partial()}}
	}
}

func (d *AnthropicDecoder) onBlockDelta(ev anthropicEvent) []StreamEvent {
	if ev.Delta == nil {
		return nil
	}
	b := d.blocks[ev.Index]
	if b == nil {
		// A delta for an unseen index: open a bare block so we don't drop data.
		b = &anthropicBlock{}
		d.putBlock(ev.Index, b)
	}
	switch ev.Delta.Type {
	case "text_delta":
		b.text.WriteString(ev.Delta.Text)
		return []StreamEvent{StreamTextEvent{Partial: d.partial()}}
	case "thinking_delta":
		b.thinking.WriteString(ev.Delta.Thinking)
		return []StreamEvent{StreamThinkingEvent{Partial: d.partial()}}
	case "signature_delta":
		// Signature belongs to the thinking block it rides on.
		b.thinkingSig += ev.Delta.Signature
		return []StreamEvent{StreamThinkingEvent{Partial: d.partial()}}
	case "input_json_delta":
		b.toolJSON.WriteString(ev.Delta.PartialJSON)
		return []StreamEvent{StreamToolCallEvent{Partial: d.partial()}}
	case "citations_delta":
		if ev.Delta.Citation != nil {
			b.citations = append(b.citations, toAgentCitation(*ev.Delta.Citation))
			return []StreamEvent{StreamTextEvent{Partial: d.partial()}}
		}
		return nil
	case "web_search_tool_result":
		// Some gateways stream the result as a delta instead of at block start.
		if b.kind == "web_search_tool_result" {
			b.searchRaw = ev.Delta.Content
			return []StreamEvent{StreamToolCallEvent{Partial: d.partial()}}
		}
		return nil
	default:
		return nil
	}
}

func (d *AnthropicDecoder) onMessageDelta(ev anthropicEvent) []StreamEvent {
	if ev.Delta != nil && ev.Delta.StopReason != "" {
		d.stopReason = mapAnthropicStopReason(ev.Delta.StopReason)
	}
	if ev.Usage != nil {
		// message_delta reports cumulative output tokens (and sometimes input
		// and cache counters).
		if ev.Usage.OutputTokens != 0 {
			d.outputTokens = ev.Usage.OutputTokens
		}
		if ev.Usage.InputTokens != 0 {
			d.inputTokens = ev.Usage.InputTokens
		}
		if ev.Usage.CacheReadInputTokens != 0 {
			d.cacheReadTokens = ev.Usage.CacheReadInputTokens
		}
		if ev.Usage.CacheCreationInputTokens != 0 {
			d.cacheWriteTokens = ev.Usage.CacheCreationInputTokens
		}
		if ev.Usage.ServerToolUse != nil && ev.Usage.ServerToolUse.WebSearchRequests > 0 {
			d.webSearchRequests = ev.Usage.ServerToolUse.WebSearchRequests
		}
	}
	// No standalone event kind for usage/stop-reason accumulation; the values
	// surface in the terminal done message.
	return nil
}

// finishDone builds the terminal assistant message and marks the decoder done.
func (d *AnthropicDecoder) finishDone() []StreamEvent {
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

// putBlock records a block at index, tracking first-seen order.
func (d *AnthropicDecoder) putBlock(index int, b *anthropicBlock) {
	if _, seen := d.blocks[index]; !seen {
		d.order = append(d.order, index)
	}
	d.blocks[index] = b
}

// partial materializes the accumulated state into an AssistantMessage. Content
// blocks are emitted in content-block index order. Tool-use JSON that has not
// yet parsed cleanly is passed through as-is (raw partial), which is valid for
// a still-streaming partial and finalized once the block completes.
func (d *AnthropicDecoder) partial() agentcore.AssistantMessage {
	msg := agentcore.AssistantMessage{
		RoleField:     agentcore.RoleAssistant,
		API:           "anthropic",
		Provider:      "anthropic",
		StopReason:    d.stopReason,
		ResponseID:    d.responseID,
		ResponseModel: d.responseModel,
	}
	searchRequests := d.webSearchRequestCount()
	if d.inputTokens != 0 || d.outputTokens != 0 || d.cacheReadTokens != 0 || d.cacheWriteTokens != 0 || searchRequests != 0 {
		msg.Usage = &agentcore.Usage{
			InputTokens:       d.inputTokens,
			OutputTokens:      d.outputTokens,
			CacheReadTokens:   d.cacheReadTokens,
			CacheWriteTokens:  d.cacheWriteTokens,
			WebSearchRequests: searchRequests,
		}
	}

	idx := make([]int, len(d.order))
	copy(idx, d.order)
	sort.Ints(idx)

	for _, i := range idx {
		b := d.blocks[i]
		if b == nil {
			continue
		}
		switch b.kind {
		case "thinking", "redacted_thinking":
			tc := agentcore.NewThinkingContent(b.thinking.String())
			tc.ThinkingSignature = b.thinkingSig
			tc.Redacted = b.redacted
			msg.Content = append(msg.Content, tc)
		case "tool_use":
			args := json.RawMessage(strings.TrimSpace(b.toolJSON.String()))
			if len(args) == 0 {
				args = json.RawMessage("{}")
			}
			msg.Content = append(msg.Content, agentcore.NewToolCallContent(b.toolID, b.toolName, args))
		case "server_tool_use", "web_search_tool_result":
			// Native web search blocks are recorded on the webSearch content
			// block below, never as client tool calls.
			continue
		default: // text
			tc := agentcore.NewTextContent(b.text.String())
			tc.TextSignature = b.textSig
			tc.Citations = dedupeCitations(b.citations)
			msg.Content = append(msg.Content, tc)
		}
	}
	if block, ok := d.nativeWebSearchBlock(); ok {
		msg.Content = appendNativeSearchContent(msg.Content, block)
	}
	return msg
}

// webSearchRequestCount returns the turn's native web search call count: the
// provider-reported usage counter when present, otherwise the count of search
// blocks (issue #777).
//
// A gateway (observed on a Claude Haiku gateway) omits
// usage.server_tool_use.web_search_requests and only carries the
// server_tool_use / web_search_tool_result blocks; without this fallback the
// ledger would record 0 searches for a turn that searched. The two sources are
// never summed: usage wins when reported, and the block kinds are counted with
// server_tool_use preferred over web_search_tool_result (one search emits one
// server_tool_use AND one web_search_tool_result, so summing the two block
// kinds would count every search twice). A search whose result is an error
// still counts — the provider executed the call — and a truncated stream that
// has only a server_tool_use (or only a result) still reports 1.
func (d *AnthropicDecoder) webSearchRequestCount() int {
	if d.webSearchRequests > 0 {
		return d.webSearchRequests
	}
	uses, results := 0, 0
	for _, i := range d.order {
		b := d.blocks[i]
		if b == nil {
			continue
		}
		switch b.kind {
		case "server_tool_use":
			// onBlockStart sets searchName alongside toolName for a server tool
			// block, so one field is the whole predicate.
			if b.searchName == "web_search" {
				uses++
			}
		case "web_search_tool_result":
			results++
		}
	}
	if uses > 0 {
		return uses
	}
	return results
}

// nativeWebSearchBlock builds the durable webSearch block from the server tool
// blocks of this turn (issue #761): queries from server_tool_use, results or
// error from web_search_tool_result, and the verbatim replay blocks.
func (d *AnthropicDecoder) nativeWebSearchBlock() (agentcore.WebSearchContent, bool) {
	block := agentcore.WebSearchContent{Type: agentcore.ContentTypeWebSearch, Provider: "anthropic"}
	idx := make([]int, len(d.order))
	copy(idx, d.order)
	sort.Ints(idx)
	sawSearch := false
	for _, i := range idx {
		b := d.blocks[i]
		if b == nil {
			continue
		}
		switch b.kind {
		case "server_tool_use":
			if b.toolName != "web_search" {
				continue
			}
			sawSearch = true
			query := anthropicToolUseQuery(b.toolJSON.String())
			if query != "" {
				block.Queries = append(block.Queries, query)
			}
			replay, err := json.Marshal(map[string]any{
				"type":  "server_tool_use",
				"id":    b.searchID,
				"name":  b.searchName,
				"input": anthropicToolUseInput(b.toolJSON.String()),
			})
			if err == nil {
				block.Replay = append(block.Replay, replay)
			}
		case "web_search_tool_result":
			sawSearch = true
			result := anthropicWebSearchResultBlock(i, b.searchRaw)
			block.Results = append(block.Results, result.Results...)
			if result.Error != "" {
				block.Error = result.Error
			}
			replay, err := json.Marshal(map[string]any{
				"type":        "web_search_tool_result",
				"tool_use_id": b.searchID,
				"content":     b.searchRaw,
			})
			if err == nil && len(b.searchRaw) > 0 {
				block.Replay = append(block.Replay, replay)
			}
		}
	}
	if !sawSearch {
		return agentcore.WebSearchContent{}, false
	}
	return block, true
}

// anthropicToolUseQuery extracts the query from a server_tool_use block's input.
func anthropicToolUseQuery(inputJSON string) string {
	var input struct {
		Query string `json:"query"`
	}
	trimmed := strings.TrimSpace(inputJSON)
	if trimmed == "" {
		return ""
	}
	if err := json.Unmarshal([]byte(trimmed), &input); err != nil {
		return ""
	}
	return input.Query
}

func toAgentCitation(citation anthropicCitation) agentcore.TextCitation {
	return agentcore.TextCitation{
		Type:           citation.Type,
		URL:            citation.URL,
		Title:          citation.Title,
		CitedText:      citation.CitedText,
		EncryptedIndex: citation.EncryptedIndex,
	}
}

func toAgentCitations(citations []anthropicCitation) []agentcore.TextCitation {
	out := make([]agentcore.TextCitation, 0, len(citations))
	for _, citation := range citations {
		out = append(out, toAgentCitation(citation))
	}
	return out
}

// anthropicToolUseInput parses the accumulated server_tool_use input JSON.
func anthropicToolUseInput(inputJSON string) map[string]any {
	trimmed := strings.TrimSpace(inputJSON)
	if trimmed == "" {
		return map[string]any{}
	}
	var input map[string]any
	if err := json.Unmarshal([]byte(trimmed), &input); err != nil || input == nil {
		return map[string]any{}
	}
	return input
}

// mapAnthropicStopReason maps an Anthropic stop_reason to the pigo StopReason
// set. Unknown reasons default to end_turn (a natural, non-error stop).
func mapAnthropicStopReason(reason string) string {
	switch reason {
	case "max_tokens":
		return agentcore.StopReasonLength
	case "tool_use":
		return agentcore.StopReasonToolUse
	case "end_turn", "stop_sequence":
		return agentcore.StopReasonEndTurn
	default:
		return agentcore.StopReasonEndTurn
	}
}
