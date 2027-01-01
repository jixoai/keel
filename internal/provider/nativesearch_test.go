package provider

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/openai/openai-go/responses"

	"github.com/jixoai/keel/internal/agentcore"
)

// --- Chat Completions: request encoding + citation/usage decoding ---

func TestChatCompletionsNativeWebSearchRequest(t *testing.T) {
	req := userPromptRequest("gpt-4o-search-preview", nil)
	req.Config.NativeWebSearch = true
	req.Config.ProviderID = "openai"
	raw, err := encodeOpenAIRequest(req)
	if err != nil {
		t.Fatalf("encodeOpenAIRequest: %v", err)
	}
	body := decodeBody(t, raw)
	options, ok := body["web_search_options"].(map[string]any)
	if !ok || options["search_context_size"] != "medium" {
		t.Fatalf("web_search_options = %#v, want search_context_size medium", body["web_search_options"])
	}
	// Disabled request carries no construct.
	off := userPromptRequest("gpt-4o-search-preview", nil)
	off.Config.ProviderID = "openai"
	rawOff, err := encodeOpenAIRequest(off)
	if err != nil {
		t.Fatal(err)
	}
	if _, present := decodeBody(t, rawOff)["web_search_options"]; present {
		t.Fatal("web_search_options sent with native search disabled")
	}
}

func TestChatCompletionsOpenRouterNativeWebSearchTool(t *testing.T) {
	req := userPromptRequest("openai/gpt-4o", nil)
	req.Config.NativeWebSearch = true
	req.Config.ProviderID = "openrouter"
	raw, err := encodeOpenAIRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	body := decodeBody(t, raw)
	tools, ok := body["tools"].([]any)
	if !ok || len(tools) != 1 {
		t.Fatalf("tools = %#v, want the openrouter:web_search server tool", body["tools"])
	}
	tool, _ := tools[0].(map[string]any)
	if tool["type"] != "openrouter:web_search" {
		t.Fatalf("tool = %#v, want type openrouter:web_search", tool)
	}
	if _, present := body["web_search_options"]; present {
		t.Fatal("OpenRouter sent web_search_options alongside its server tool")
	}
}

func TestChatCompletionsNativeWebSearchFailClosed(t *testing.T) {
	driver := &openAICompatDriver{name: "openai", baseURL: "https://api.openai.com/v1", requiresAuth: true}
	req := userPromptRequest("gpt-4o", nil)
	req.Config.NativeWebSearch = true
	req.Config.ProviderID = "openai"
	req.Config.APIKey = "test-key"
	_, err := driver.StreamCompletion(t.Context(), req)
	if err == nil || !errors.Is(err, ErrNativeWebSearchUnsupported) {
		t.Fatalf("err = %v, want ErrNativeWebSearchUnsupported", err)
	}
	if !strings.Contains(err.Error(), "gpt-4o") {
		t.Fatalf("err = %q, want the model id named", err)
	}
}

func TestOpenAIDecoderNativeWebSearchCitationsAndUsage(t *testing.T) {
	d := NewOpenAIDecoder()
	chunks := []string{
		`{"id":"chatcmpl-search","model":"gpt-5-search-api","choices":[{"delta":{"role":"assistant"}}]}`,
		`{"id":"chatcmpl-search","choices":[{"delta":{"content":"Keel is a runtime. "}}]}`,
		`{"id":"chatcmpl-search","choices":[{"delta":{"annotations":[{"type":"url_citation","url_citation":{"url":"https://example.test/keel","title":"Keel","start_index":0,"end_index":4}}]}}]}`,
		`{"id":"chatcmpl-search","choices":[{"delta":{"content":"Source here."}}]}`,
		`{"id":"chatcmpl-search","choices":[{"delta":{},"finish_reason":"stop"}]}`,
		`{"id":"chatcmpl-search","choices":[],"usage":{"prompt_tokens":25,"completion_tokens":12,"web_search_requests":3}}`,
	}
	for _, chunk := range chunks {
		if _, err := d.Decode([]byte(chunk)); err != nil {
			t.Fatalf("Decode(%s): %v", chunk, err)
		}
	}
	terminal, err := d.Finish()
	if err != nil {
		t.Fatal(err)
	}
	done, ok := terminal[0].(StreamDoneEvent)
	if !ok {
		t.Fatalf("terminal = %#v", terminal[0])
	}
	msg := done.Message
	if msg.Usage == nil || msg.Usage.WebSearchRequests != 3 {
		t.Fatalf("usage = %+v, want webSearchRequests 3", msg.Usage)
	}
	var text *agentcore.TextContent
	var search *agentcore.WebSearchContent
	for _, c := range msg.Content {
		switch block := c.(type) {
		case agentcore.TextContent:
			text = &block
		case agentcore.WebSearchContent:
			search = &block
		}
	}
	if text == nil || text.Text != "Keel is a runtime. Source here." {
		t.Fatalf("text block = %+v", text)
	}
	if len(text.Citations) != 1 || text.Citations[0].URL != "https://example.test/keel" || text.Citations[0].Title != "Keel" {
		t.Fatalf("citations = %+v", text.Citations)
	}
	if search == nil || len(search.Results) != 1 || search.Results[0].URL != "https://example.test/keel" {
		t.Fatalf("webSearch block = %+v", search)
	}
}

// --- Anthropic: request encoding, decode, replay, usage ---

func TestAnthropicNativeWebSearchRequest(t *testing.T) {
	req := anthropicWireRequest(anthropicActiveModel(t, `{"providers": []}`, "off"))
	req.Model = "claude-sonnet-4-5"
	req.Config.ProviderID = "anthropic"
	req.Config.NativeWebSearch = true
	body := anthropicWireBody(t, req)
	tools, ok := body["tools"].([]any)
	if !ok || len(tools) != 1 {
		t.Fatalf("tools = %#v, want the web_search server tool", body["tools"])
	}
	tool, _ := tools[0].(map[string]any)
	if tool["type"] != "web_search_20250305" || tool["name"] != "web_search" {
		t.Fatalf("tool = %#v", tool)
	}
	if maxUses, ok := tool["max_uses"].(float64); !ok || maxUses != 8 {
		t.Fatalf("max_uses = %#v, want 8", tool["max_uses"])
	}
}

func TestAnthropicDecoderNativeWebSearch(t *testing.T) {
	d := NewAnthropicDecoder()
	events := []string{
		`{"type":"message_start","message":{"id":"msg_search","model":"claude-sonnet-4-5","usage":{"input_tokens":50,"output_tokens":1}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"server_tool_use","id":"srvtoolu_1","name":"web_search","input":{}}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"query\":\"keel runtime\"}"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"web_search_tool_result","tool_use_id":"srvtoolu_1","content":[{"type":"web_search_result","url":"https://example.test/keel","title":"Keel Runtime","page_age":"2 days","encrypted_content":"enc-1"}]}}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"content_block_start","index":2,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":2,"delta":{"type":"text_delta","text":"Keel is a stateless runtime."}}`,
		`{"type":"content_block_delta","index":2,"delta":{"type":"citations_delta","citation":{"type":"web_search_result_location","url":"https://example.test/keel","title":"Keel Runtime","cited_text":"stateless runtime","encrypted_index":"eidx-1"}}}`,
		`{"type":"content_block_stop","index":2}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":20,"server_tool_use":{"web_search_requests":2}}}`,
		`{"type":"message_stop"}`,
	}
	var terminal *StreamDoneEvent
	for _, ev := range events {
		decoded, err := d.Decode([]byte(ev))
		if err != nil {
			t.Fatalf("Decode(%s): %v", ev, err)
		}
		for _, event := range decoded {
			if done, ok := event.(StreamDoneEvent); ok {
				copy := done
				terminal = &copy
			}
		}
	}
	if terminal == nil {
		t.Fatal("no terminal done event")
	}
	msg := terminal.Message
	if msg.Usage == nil || msg.Usage.WebSearchRequests != 2 {
		t.Fatalf("usage = %+v, want webSearchRequests 2", msg.Usage)
	}
	var text *agentcore.TextContent
	var search *agentcore.WebSearchContent
	for _, c := range msg.Content {
		switch block := c.(type) {
		case agentcore.TextContent:
			text = &block
		case agentcore.WebSearchContent:
			search = &block
		}
	}
	if text == nil || len(text.Citations) != 1 || text.Citations[0].EncryptedIndex != "eidx-1" || text.Citations[0].URL != "https://example.test/keel" {
		t.Fatalf("text/citations = %+v", text)
	}
	if search == nil {
		t.Fatal("webSearch content block missing")
	}
	if len(search.Queries) != 1 || search.Queries[0] != "keel runtime" {
		t.Fatalf("queries = %v", search.Queries)
	}
	if len(search.Results) != 1 || search.Results[0].URL != "https://example.test/keel" || search.Results[0].EncryptedContent != "enc-1" || search.Results[0].PageAge != "2 days" {
		t.Fatalf("results = %+v", search.Results)
	}
	if len(search.Replay) != 2 {
		t.Fatalf("replay blocks = %d, want server_tool_use + web_search_tool_result: %s", len(search.Replay), search.Replay)
	}
}

func TestAnthropicDecoderNativeWebSearchError(t *testing.T) {
	d := NewAnthropicDecoder()
	events := []string{
		`{"type":"message_start","message":{"id":"msg_err","model":"claude-sonnet-4-5","usage":{"input_tokens":5,"output_tokens":1}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"server_tool_use","id":"srvtoolu_2","name":"web_search","input":{}}}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"web_search_tool_result","tool_use_id":"srvtoolu_2","content":{"type":"web_search_tool_result_error","error_code":"max_uses_exceeded"}}}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3,"server_tool_use":{"web_search_requests":1}}}`,
		`{"type":"message_stop"}`,
	}
	var last *StreamDoneEvent
	for _, ev := range events {
		decoded, err := d.Decode([]byte(ev))
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range decoded {
			if done, ok := event.(StreamDoneEvent); ok {
				copy := done
				last = &copy
			}
		}
	}
	if last == nil {
		t.Fatal("no done event")
	}
	var search *agentcore.WebSearchContent
	for _, c := range last.Message.Content {
		if block, ok := c.(agentcore.WebSearchContent); ok {
			search = &block
		}
	}
	if search == nil || search.Error != "max_uses_exceeded" {
		t.Fatalf("webSearch error = %+v, want max_uses_exceeded", search)
	}
}

// TestAnthropicDecoderNativeWebSearchUsageFallback pins the issue #777 gateway
// behavior: a gateway omits usage.server_tool_use.web_search_requests and only
// emits server_tool_use + web_search_tool_result blocks. The terminal usage must
// report the block count (1 search = one server_tool_use + one
// web_search_tool_result, counted ONCE, not summed to 2).
func TestAnthropicDecoderNativeWebSearchUsageFallback(t *testing.T) {
	d := NewAnthropicDecoder()
	events := []string{
		`{"type":"message_start","message":{"id":"msg_gw","model":"claude-haiku-4-5","usage":{"input_tokens":40,"output_tokens":1}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"server_tool_use","id":"srvtoolu_gw1","name":"web_search","input":{}}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"query\":\"keel runtime\"}"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"web_search_tool_result","tool_use_id":"srvtoolu_gw1","content":[{"type":"web_search_result","url":"https://example.test/keel","title":"Keel Runtime","encrypted_content":"enc-1"}]}}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"content_block_start","index":2,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":2,"delta":{"type":"text_delta","text":"Keel is a runtime."}}`,
		`{"type":"content_block_stop","index":2}`,
		// No server_tool_use usage counter at all (gateway variant).
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":7}}`,
		`{"type":"message_stop"}`,
	}
	msg := decodeAnthropicTerminal(t, d, events)
	if msg.Usage == nil || msg.Usage.WebSearchRequests != 1 {
		t.Fatalf("usage = %+v, want fallback webSearchRequests 1", msg.Usage)
	}
}

// TestAnthropicDecoderNativeWebSearchUsageWinsNoDoubleCount pins the other
// side of the fallback: a reported usage counter wins over the block count and
// the two are never summed (2 reported + 2 server_tool_use blocks => 2).
func TestAnthropicDecoderNativeWebSearchUsageWinsNoDoubleCount(t *testing.T) {
	d := NewAnthropicDecoder()
	events := []string{
		`{"type":"message_start","message":{"id":"msg_dup","model":"claude-sonnet-4-5","usage":{"input_tokens":10,"output_tokens":1}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"server_tool_use","id":"srvtoolu_a","name":"web_search","input":{}}}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"web_search_tool_result","tool_use_id":"srvtoolu_a","content":[]}}`,
		`{"type":"content_block_start","index":2,"content_block":{"type":"server_tool_use","id":"srvtoolu_b","name":"web_search","input":{}}}`,
		`{"type":"content_block_start","index":3,"content_block":{"type":"web_search_tool_result","tool_use_id":"srvtoolu_b","content":[]}}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5,"server_tool_use":{"web_search_requests":2}}}`,
		`{"type":"message_stop"}`,
	}
	msg := decodeAnthropicTerminal(t, d, events)
	if msg.Usage == nil || msg.Usage.WebSearchRequests != 2 {
		t.Fatalf("usage = %+v, want reported webSearchRequests 2 (not 4)", msg.Usage)
	}
}

// TestAnthropicDecoderNativeWebSearchFallbackBlockShapes pins the fallback
// counting rules: an error result still counts (the search was executed), a
// truncated stream with only a server_tool_use still counts 1, and a text-only
// turn with no search blocks keeps the count at 0 (no usage block reported).
func TestAnthropicDecoderNativeWebSearchFallbackBlockShapes(t *testing.T) {
	cases := []struct {
		name   string
		events []string
		want   int
	}{
		{
			name: "error result counts",
			events: []string{
				`{"type":"message_start","message":{"id":"m1","model":"claude-haiku-4-5","usage":{"input_tokens":5,"output_tokens":1}}}`,
				`{"type":"content_block_start","index":0,"content_block":{"type":"server_tool_use","id":"srvtoolu_e","name":"web_search","input":{}}}`,
				`{"type":"content_block_start","index":1,"content_block":{"type":"web_search_tool_result","tool_use_id":"srvtoolu_e","content":{"type":"web_search_tool_result_error","error_code":"max_uses_exceeded"}}}`,
				`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}`,
				`{"type":"message_stop"}`,
			},
			want: 1,
		},
		{
			name: "truncated stream with server_tool_use only",
			events: []string{
				`{"type":"message_start","message":{"id":"m2","model":"claude-haiku-4-5","usage":{"input_tokens":5,"output_tokens":1}}}`,
				`{"type":"content_block_start","index":0,"content_block":{"type":"server_tool_use","id":"srvtoolu_t","name":"web_search","input":{}}}`,
				// Stream ends before the result block: the call still happened.
				`{"type":"message_stop"}`,
			},
			want: 1,
		},
		{
			name: "truncated stream with result block only",
			events: []string{
				`{"type":"message_start","message":{"id":"m3","model":"claude-haiku-4-5","usage":{"input_tokens":5,"output_tokens":1}}}`,
				`{"type":"content_block_start","index":0,"content_block":{"type":"web_search_tool_result","tool_use_id":"srvtoolu_r","content":[]}}`,
				`{"type":"message_stop"}`,
			},
			want: 1,
		},
		{
			name: "no search blocks stays zero",
			events: []string{
				`{"type":"message_start","message":{"id":"m4","model":"claude-haiku-4-5","usage":{"input_tokens":5,"output_tokens":1}}}`,
				`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"hi"}}`,
				`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}`,
				`{"type":"message_stop"}`,
			},
			want: 0,
		},
		{
			name: "server_tool_use with another name is not a search",
			events: []string{
				`{"type":"message_start","message":{"id":"m5","model":"claude-haiku-4-5","usage":{"input_tokens":5,"output_tokens":1}}}`,
				`{"type":"content_block_start","index":0,"content_block":{"type":"server_tool_use","id":"srvtoolu_f","name":"web_fetch","input":{}}}`,
				`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}`,
				`{"type":"message_stop"}`,
			},
			want: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := NewAnthropicDecoder()
			msg := decodeAnthropicTerminal(t, d, tc.events)
			if tc.want == 0 {
				if msg.Usage != nil && msg.Usage.WebSearchRequests != 0 {
					t.Fatalf("usage = %+v, want zero webSearchRequests", msg.Usage)
				}
				return
			}
			if msg.Usage == nil || msg.Usage.WebSearchRequests != tc.want {
				t.Fatalf("usage = %+v, want fallback webSearchRequests %d", msg.Usage, tc.want)
			}
		})
	}
}

// TestAnthropicDecoderNativeWebSearchFallbackUsageWhenTokensZero pins the
// msg.Usage != nil condition in partial(): the fallback count alone must
// materialize a Usage object even when every token counter is zero. Without the
// `|| searchRequests != 0` clause the terminal Usage is nil and the usage
// observer's settle() drops the search count (UsageRecord stays 0, the ledger
// row loses the search), so this stream is the regression lock for that clause.
func TestAnthropicDecoderNativeWebSearchFallbackUsageWhenTokensZero(t *testing.T) {
	d := NewAnthropicDecoder()
	events := []string{
		// message_start usage omitted entirely (and message_delta reports nothing
		// non-zero): every token counter stays 0.
		`{"type":"message_start","message":{"id":"msg_zero","model":"claude-haiku-4-5"}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"server_tool_use","id":"srvtoolu_z","name":"web_search","input":{}}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"query\":\"keel\"}"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"web_search_tool_result","tool_use_id":"srvtoolu_z","content":[]}}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":0}}`,
		`{"type":"message_stop"}`,
	}
	msg := decodeAnthropicTerminal(t, d, events)
	if msg.Usage == nil {
		t.Fatal("Usage = nil; the fallback search count alone must materialize the usage report")
	}
	if msg.Usage.WebSearchRequests != 1 {
		t.Fatalf("usage = %+v, want fallback webSearchRequests 1", msg.Usage)
	}
}

func decodeAnthropicTerminal(t *testing.T, d *AnthropicDecoder, events []string) agentcore.AssistantMessage {
	t.Helper()
	var terminal *StreamDoneEvent
	for _, ev := range events {
		decoded, err := d.Decode([]byte(ev))
		if err != nil {
			t.Fatalf("Decode(%s): %v", ev, err)
		}
		for _, event := range decoded {
			if done, ok := event.(StreamDoneEvent); ok {
				copy := done
				terminal = &copy
			}
		}
	}
	if terminal == nil {
		t.Fatal("no terminal done event")
	}
	return terminal.Message
}

// TestAnthropicReplayEncodesSearchBlocksVerbatim pins the multi-turn replay:
// the assistant message with the webSearch block encodes its server_tool_use
// and web_search_tool_result blocks (with encrypted content) exactly as
// received, and text citations with encrypted_index are replayed.
func TestAnthropicReplayEncodesSearchBlocksVerbatim(t *testing.T) {
	replayTool, _ := json.Marshal(map[string]any{"type": "server_tool_use", "id": "srvtoolu_1", "name": "web_search"})
	replayResult, _ := json.Marshal(map[string]any{
		"type":        "web_search_tool_result",
		"tool_use_id": "srvtoolu_1",
		"content": []any{map[string]any{
			"type": "web_search_result", "url": "https://example.test/a", "title": "A",
			"encrypted_content": "enc-verbatim",
		}},
	})
	text := agentcore.NewTextContent("answer")
	text.Citations = []agentcore.TextCitation{{
		Type: "web_search_result_location", URL: "https://example.test/a", Title: "A",
		CitedText: "cited", EncryptedIndex: "eidx-9",
	}}
	assistant := agentcore.AssistantMessage{
		RoleField: agentcore.RoleAssistant,
		Content: agentcore.ContentList{
			agentcore.WebSearchContent{
				Type: agentcore.ContentTypeWebSearch, Provider: "anthropic",
				Queries: []string{"query"},
				Results: []agentcore.WebSearchResult{{URL: "https://example.test/a", Title: "A", EncryptedContent: "enc-verbatim"}},
				Replay:  []json.RawMessage{replayTool, replayResult},
			},
			text,
		},
		StopReason: agentcore.StopReasonEndTurn,
	}
	req := CompletionRequest{
		Model: "claude-sonnet-4-5",
		Context: LlmContext{
			Messages: agentcore.MessageList{
				agentcore.UserMessage{RoleField: agentcore.RoleUser, Content: agentcore.ContentList{agentcore.NewTextContent("q")}},
				assistant,
				agentcore.UserMessage{RoleField: agentcore.RoleUser, Content: agentcore.ContentList{agentcore.NewTextContent("follow up")}},
			},
		},
		Config: StreamConfig{NativeWebSearch: true, ProviderID: "anthropic"},
	}
	body := anthropicWireBody(t, req)
	messages, ok := body["messages"].([]any)
	if !ok || len(messages) != 3 {
		t.Fatalf("messages = %#v", body["messages"])
	}
	encodedAssistant := messages[1].(map[string]any)
	blocks := encodedAssistant["content"].([]any)
	if len(blocks) != 3 {
		t.Fatalf("assistant blocks = %d, want server_tool_use + web_search_tool_result + text: %s", len(blocks), blocks)
	}
	first := blocks[0].(map[string]any)
	if first["type"] != "server_tool_use" || first["id"] != "srvtoolu_1" || first["name"] != "web_search" {
		t.Fatalf("replayed server_tool_use = %#v", first)
	}
	second := blocks[1].(map[string]any)
	if second["type"] != "web_search_tool_result" || second["tool_use_id"] != "srvtoolu_1" {
		t.Fatalf("replayed web_search_tool_result = %#v", second)
	}
	content := second["content"].([]any)
	result := content[0].(map[string]any)
	if result["encrypted_content"] != "enc-verbatim" || result["url"] != "https://example.test/a" {
		t.Fatalf("replayed result = %#v", result)
	}
	textBlock := blocks[2].(map[string]any)
	citations, ok := textBlock["citations"].([]any)
	if !ok || len(citations) != 1 {
		t.Fatalf("text citations = %#v", textBlock["citations"])
	}
	citation := citations[0].(map[string]any)
	if citation["encrypted_index"] != "eidx-9" || citation["type"] != "web_search_result_location" {
		t.Fatalf("replayed citation = %#v", citation)
	}
}

// --- Responses API: request encoding + decode ---

func TestResponsesNativeWebSearchRequest(t *testing.T) {
	req := userPromptRequest("gpt-5", nil)
	req.Config.NativeWebSearch = true
	params, err := buildResponsesParams(req)
	if err != nil {
		t.Fatalf("buildResponsesParams: %v", err)
	}
	raw, err := params.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	body := decodeBody(t, raw)
	tools, ok := body["tools"].([]any)
	if !ok || len(tools) != 1 {
		t.Fatalf("tools = %#v, want the web_search tool", body["tools"])
	}
	tool := tools[0].(map[string]any)
	if tool["type"] != "web_search" {
		t.Fatalf("tool = %#v, want type web_search", tool)
	}
	// Disabled request carries no web_search tool.
	off, err := buildResponsesParams(userPromptRequest("gpt-5", nil))
	if err != nil {
		t.Fatal(err)
	}
	rawOff, err := off.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	if _, present := decodeBody(t, rawOff)["tools"]; present {
		t.Fatal("tools present with native search disabled")
	}
}

func TestResponsesNativeWebSearchDecode(t *testing.T) {
	driver := &responsesDriver{name: "openai"}
	raw := []byte(`{
	  "id": "resp_search",
	  "model": "gpt-6.3-astra",
	  "output": [
	    {"type": "web_search_call", "id": "ws_1", "status": "completed", "action": {"type": "search", "query": "keel runtime"}},
	    {"type": "message", "id": "msg_1", "role": "assistant", "status": "completed", "content": [
	      {"type": "output_text", "text": "Keel is a runtime.", "annotations": [
	        {"type": "url_citation", "start_index": 0, "end_index": 4, "url": "https://example.test/keel", "title": "Keel Runtime"}
	      ]}
	    ]}
	  ],
	  "usage": {
	    "input_tokens": 100,
	    "output_tokens": 20,
	    "input_tokens_details": {"cached_tokens": 10},
	    "output_tokens_details": {"reasoning_tokens": 5},
	    "server_tool_use_details": {"web_search_requests": 2},
	    "total_tokens": 120
	  }
	}`)
	var resp responses.Response
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	msg := driver.mapResponse(&resp)
	if msg.Usage == nil || msg.Usage.WebSearchRequests != 2 {
		t.Fatalf("usage = %+v, want webSearchRequests 2", msg.Usage)
	}
	var text *agentcore.TextContent
	var search *agentcore.WebSearchContent
	for _, c := range msg.Content {
		switch block := c.(type) {
		case agentcore.TextContent:
			text = &block
		case agentcore.WebSearchContent:
			search = &block
		}
	}
	if text == nil || text.Text != "Keel is a runtime." {
		t.Fatalf("text = %+v", text)
	}
	if len(text.Citations) != 1 || text.Citations[0].URL != "https://example.test/keel" || text.Citations[0].Title != "Keel Runtime" {
		t.Fatalf("citations = %+v", text.Citations)
	}
	if search == nil || len(search.Queries) != 1 || search.Queries[0] != "keel runtime" {
		t.Fatalf("search = %+v", search)
	}
	if len(search.Results) != 1 || search.Results[0].URL != "https://example.test/keel" {
		t.Fatalf("search results = %+v", search.Results)
	}
}

// --- Fixture SSE end-to-end: the real driver, transport, decoder and request
// encoder; the mock server asserts what each wire actually sent and returns a
// recorded SSE stream with native search results/citations/usage. ---

// openAINativeSearchSSE is the recorded chunk stream of a web-search Chat
// Completions turn (gpt-5-search-api): a citation-only chunk, a text delta, a
// finish chunk and a usage chunk carrying web_search_requests.
func openAINativeSearchSSE() string {
	return strings.Join([]string{
		`data: {"id":"chatcmpl-search","model":"gpt-5-search-api","choices":[{"delta":{"role":"assistant"}}]}`,
		``,
		`data: {"id":"chatcmpl-search","choices":[{"delta":{"content":"Keel runs stateless. "}}]}`,
		``,
		`data: {"id":"chatcmpl-search","choices":[{"delta":{"annotations":[{"type":"url_citation","url_citation":{"url":"https://example.test/keel","title":"Keel Runtime","start_index":0,"end_index":4}}]}}]}`,
		``,
		`data: {"id":"chatcmpl-search","choices":[{"delta":{"content":"See the source."}}]}`,
		``,
		`data: {"id":"chatcmpl-search","choices":[{"delta":{},"finish_reason":"stop"}]}`,
		``,
		`data: {"id":"chatcmpl-search","choices":[],"usage":{"prompt_tokens":40,"completion_tokens":12,"web_search_requests":2}}`,
		``,
		`data: [DONE]`,
		``,
	}, "\n")
}

// anthropicNativeSearchSSE is the recorded stream of an Anthropic turn with the
// web_search server tool: server_tool_use, web_search_tool_result, text with a
// citations_delta, and usage.server_tool_use.web_search_requests.
func anthropicNativeSearchSSE() string {
	return strings.Join([]string{
		`event: message_start`,
		`data: {"type":"message_start","message":{"id":"msg_search","model":"claude-sonnet-4-5","usage":{"input_tokens":60,"output_tokens":1}}}`,
		``,
		`event: content_block_start`,
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"server_tool_use","id":"srvtoolu_1","name":"web_search","input":{}}}`,
		``,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"query\":\"keel runtime\"}"}}`,
		``,
		`event: content_block_stop`,
		`data: {"type":"content_block_stop","index":0}`,
		``,
		`event: content_block_start`,
		`data: {"type":"content_block_start","index":1,"content_block":{"type":"web_search_tool_result","tool_use_id":"srvtoolu_1","content":[{"type":"web_search_result","url":"https://example.test/keel","title":"Keel Runtime","page_age":"2 days","encrypted_content":"enc-1"}]}}`,
		``,
		`event: content_block_stop`,
		`data: {"type":"content_block_stop","index":1}`,
		``,
		`event: content_block_start`,
		`data: {"type":"content_block_start","index":2,"content_block":{"type":"text","text":""}}`,
		``,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":2,"delta":{"type":"text_delta","text":"Keel runs stateless."}}`,
		``,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":2,"delta":{"type":"citations_delta","citation":{"type":"web_search_result_location","url":"https://example.test/keel","title":"Keel Runtime","cited_text":"stateless","encrypted_index":"eidx-1"}}}`,
		``,
		`event: content_block_stop`,
		`data: {"type":"content_block_stop","index":2}`,
		``,
		`event: message_delta`,
		`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":18,"server_tool_use":{"web_search_requests":1}}}`,
		``,
		`event: message_stop`,
		`data: {"type":"message_stop"}`,
		``,
	}, "\n")
}

func TestFixtureSSEChatCompletionsNativeWebSearch(t *testing.T) {
	var seen map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &seen)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, openAINativeSearchSSE())
	}))
	defer server.Close()
	driver := &openAICompatDriver{name: "openai", baseURL: server.URL, requiresAuth: true}
	req := userPromptRequest("gpt-5-search-api", nil)
	req.Config.APIKey = "test-key"
	req.Config.ProviderID = "openai"
	req.Config.NativeWebSearch = true
	stream, err := driver.StreamCompletion(context.Background(), req)
	if err != nil {
		t.Fatalf("StreamCompletion: %v", err)
	}
	for range stream.Events() {
	}
	result, err := stream.Result(context.Background())
	if err != nil {
		t.Fatalf("stream result: %v", err)
	}
	if seen == nil {
		t.Fatal("mock server saw no body")
	}
	options, ok := seen["web_search_options"].(map[string]any)
	if !ok {
		t.Fatalf("request body = %v, want web_search_options", seen)
	}
	if options["search_context_size"] != "medium" {
		t.Fatalf("web_search_options = %v", options)
	}
	if result.Usage == nil || result.Usage.WebSearchRequests != 2 {
		t.Fatalf("usage = %+v, want webSearchRequests 2", result.Usage)
	}
	text, search := findSearchContent(result)
	if text == nil || len(text.Citations) != 1 || text.Citations[0].URL != "https://example.test/keel" {
		t.Fatalf("text citations = %+v", text)
	}
	if search == nil || len(search.Results) != 1 || search.Results[0].URL != "https://example.test/keel" {
		t.Fatalf("webSearch block = %+v", search)
	}
}

func TestFixtureSSEAnthropicNativeWebSearch(t *testing.T) {
	var seen map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &seen)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, anthropicNativeSearchSSE())
	}))
	defer server.Close()
	driver := NewAnthropicProvider(server.URL, nil)
	req := userPromptRequest("claude-sonnet-4-5", nil)
	req.Config.APIKey = "test-key"
	req.Config.ProviderID = "anthropic"
	req.Config.NativeWebSearch = true
	stream, err := driver.StreamCompletion(context.Background(), req)
	if err != nil {
		t.Fatalf("StreamCompletion: %v", err)
	}
	for range stream.Events() {
	}
	result, err := stream.Result(context.Background())
	if err != nil {
		t.Fatalf("stream result: %v", err)
	}
	if seen == nil {
		t.Fatal("mock server saw no body")
	}
	tools, ok := seen["tools"].([]any)
	if !ok || len(tools) != 1 {
		t.Fatalf("request tools = %#v, want the web_search server tool", seen["tools"])
	}
	tool := tools[0].(map[string]any)
	if tool["type"] != "web_search_20250305" || tool["name"] != "web_search" {
		t.Fatalf("tool = %#v", tool)
	}
	if result.Usage == nil || result.Usage.WebSearchRequests != 1 {
		t.Fatalf("usage = %+v, want webSearchRequests 1", result.Usage)
	}
	text, search := findSearchContent(result)
	if text == nil || len(text.Citations) != 1 || text.Citations[0].EncryptedIndex != "eidx-1" {
		t.Fatalf("text citations = %+v", text)
	}
	if search == nil || len(search.Results) != 1 || search.Results[0].URL != "https://example.test/keel" || search.Results[0].EncryptedContent != "enc-1" {
		t.Fatalf("webSearch block = %+v", search)
	}
	if len(search.Replay) != 2 {
		t.Fatalf("replay blocks = %d, want 2", len(search.Replay))
	}
}

func findSearchContent(msg agentcore.AssistantMessage) (*agentcore.TextContent, *agentcore.WebSearchContent) {
	var text *agentcore.TextContent
	var search *agentcore.WebSearchContent
	for _, c := range msg.Content {
		switch block := c.(type) {
		case agentcore.TextContent:
			copy := block
			text = &copy
		case agentcore.WebSearchContent:
			copy := block
			search = &copy
		}
	}
	return text, search
}

// responsesNativeSearchSSE is a recorded Responses API stream: one
// web_search_call output item, one message with annotated output_text, and a
// completed response carrying usage.server_tool_use_details.
func responsesNativeSearchSSE() string {
	return strings.Join([]string{
		`event: response.created`,
		`data: {"type":"response.created","sequence_number":0,"response":{"id":"resp_search","object":"response","created_at":0,"status":"in_progress","model":"gpt-6.3-astra","output":[],"parallel_tool_calls":true,"tool_choice":"auto","tools":[],"error":null,"incomplete_details":null,"instructions":null,"metadata":{},"temperature":1,"top_p":1}}`,
		``,
		`event: response.completed`,
		`data: {"type":"response.completed","sequence_number":3,"response":{"id":"resp_search","object":"response","created_at":0,"status":"completed","model":"gpt-6.3-astra","output":[{"id":"ws_1","type":"web_search_call","status":"completed","action":{"type":"search","query":"keel runtime"}},{"id":"msg_1","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"Keel runs stateless.","annotations":[{"type":"url_citation","start_index":0,"end_index":4,"url":"https://example.test/keel","title":"Keel Runtime"}],"logprobs":[]}]}],"parallel_tool_calls":true,"tool_choice":"auto","tools":[],"error":null,"incomplete_details":null,"instructions":null,"metadata":{},"temperature":1,"top_p":1,"usage":{"input_tokens":100,"output_tokens":20,"input_tokens_details":{"cached_tokens":10},"output_tokens_details":{"reasoning_tokens":5},"server_tool_use_details":{"web_search_requests":2},"total_tokens":120}}}`,
		``,
		``,
	}, "\n")
}

func TestFixtureSSEResponsesNativeWebSearch(t *testing.T) {
	var seen map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &seen)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, responsesNativeSearchSSE())
	}))
	defer server.Close()
	driver := NewOpenAIResponsesProvider("openai", server.URL, nil)
	req := userPromptRequest("gpt-6.3-astra", nil)
	req.Config.APIKey = "test-key"
	req.Config.ProviderID = "openai"
	req.Config.NativeWebSearch = true
	stream, err := driver.StreamCompletion(context.Background(), req)
	if err != nil {
		t.Fatalf("StreamCompletion: %v", err)
	}
	for range stream.Events() {
	}
	result, err := stream.Result(context.Background())
	if err != nil {
		t.Fatalf("stream result: %v", err)
	}
	if seen == nil {
		t.Fatal("mock server saw no body")
	}
	tools, ok := seen["tools"].([]any)
	if !ok || len(tools) != 1 {
		t.Fatalf("request tools = %#v, want the web_search tool", seen["tools"])
	}
	tool := tools[0].(map[string]any)
	if tool["type"] != "web_search" {
		t.Fatalf("tool = %#v, want type web_search", tool)
	}
	if result.Usage == nil || result.Usage.WebSearchRequests != 2 {
		t.Fatalf("usage = %+v, want webSearchRequests 2", result.Usage)
	}
	text, search := findSearchContent(result)
	if text == nil || len(text.Citations) != 1 || text.Citations[0].URL != "https://example.test/keel" {
		t.Fatalf("text citations = %+v", text)
	}
	if search == nil || len(search.Queries) != 1 || search.Queries[0] != "keel runtime" {
		t.Fatalf("webSearch block = %+v", search)
	}
}

// --- Review round negative / fail-closed tests (P1-1, P1-2) ---

func TestOpenAIChatNativeSearchSupportedWhitelist(t *testing.T) {
	allowed := []struct{ provider, model string }{
		{"openrouter", "openai/gpt-4o"},
		{"openrouter", "openai/gpt-5-search-api"},
		{"openrouter", "anthropic/claude-sonnet-4-5"},
		{"openai", "gpt-5-search-api"},
		{"openai", "gpt-4o-search-preview"},
		{"perplexity", "sonar-pro"},
		{"perplexity", "sonar"},
		{"some-gateway", "gpt-5-search-api"},
	}
	for _, tc := range allowed {
		if !openAIChatNativeSearchSupported(tc.provider, "", tc.model) {
			t.Fatalf("%s/%s should be supported", tc.provider, tc.model)
		}
	}
	denied := []struct{ provider, model string }{
		{"google", "gemini-3.1-pro-preview"},
		{"x-ai", "grok-4.20"},
		{"moonshotai", "kimi-k3.2-flash"},
		{"meta", "muse-spark-1.1"},
		{"anthropic", "claude-sonnet-4-5"},
		{"mygw", "deepseek-v4.1-flash"},
		{"openai", "gpt-4o"},
		{"openrouter", "vendor/arbitrary-chat-model"},
	}
	for _, tc := range denied {
		if openAIChatNativeSearchSupported(tc.provider, "", tc.model) {
			t.Fatalf("%s/%s must be refused on Chat Completions", tc.provider, tc.model)
		}
	}
}

func TestChatCompletionsNativeWebSearchFailClosedUnknownProviders(t *testing.T) {
	cases := []struct {
		provider string
		model    string
	}{
		{"google", "gemini-3.1-pro-preview"},
		{"x-ai", "grok-4.20"},
		{"moonshotai", "kimi-k3.2-flash"},
		{"meta", "muse-spark-1.1"},
		{"anthropic", "claude-sonnet-4-5"},
		{"unknown-gateway", "gpt-4o"},
		{"", "gpt-4o"},
	}
	for _, tc := range cases {
		driver := &openAICompatDriver{name: tc.provider, baseURL: "https://example.invalid/v1", requiresAuth: true}
		req := userPromptRequest(tc.model, nil)
		req.Config.NativeWebSearch = true
		req.Config.ProviderID = tc.provider
		req.Config.APIKey = "test-key"
		_, err := driver.StreamCompletion(t.Context(), req)
		if err == nil || !errors.Is(err, ErrNativeWebSearchUnsupported) {
			t.Fatalf("%s/%s err = %v, want ErrNativeWebSearchUnsupported", tc.provider, tc.model, err)
		}
		if !strings.Contains(err.Error(), tc.model) {
			t.Fatalf("%s/%s err = %q, want model id named", tc.provider, tc.model, err)
		}
	}
}

func TestResponsesNativeWebSearchFailClosed(t *testing.T) {
	cases := []struct {
		provider string
		model    string
	}{
		{"google", "gemini-3.1-pro-preview"},
		{"openai", "gpt-oss-120b"},
		{"openai", "gpt-5-search-api"},
		{"x-ai", "grok-4.20"},
		{"deepseek", "deepseek-v4.1-flash"},
		{"anthropic", "claude-sonnet-4-5"},
	}
	for _, tc := range cases {
		driver := NewOpenAIResponsesProvider(tc.provider, "https://example.invalid/v1", nil)
		req := userPromptRequest(tc.model, nil)
		req.Config.NativeWebSearch = true
		req.Config.ProviderID = tc.provider
		req.Config.APIKey = "test-key"
		_, err := driver.StreamCompletion(t.Context(), req)
		if err == nil || !errors.Is(err, ErrNativeWebSearchUnsupported) {
			t.Fatalf("%s/%s err = %v, want ErrNativeWebSearchUnsupported", tc.provider, tc.model, err)
		}
	}
	// A supported model builds the request body with the web_search tool.
	req := userPromptRequest("gpt-5", nil)
	req.Config.NativeWebSearch = true
	params, err := buildResponsesParams(req)
	if err != nil {
		t.Fatalf("supported model refused: %v", err)
	}
	raw, err := params.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	tools, _ := decodeBody(t, raw)["tools"].([]any)
	if len(tools) != 1 || tools[0].(map[string]any)["type"] != "web_search" {
		t.Fatalf("tools = %#v, want web_search", tools)
	}
}

func TestAnthropicNativeWebSearchFailClosed(t *testing.T) {
	cases := []struct {
		provider string
		model    string
	}{
		{"anthropic", "deepseek-v4.1-flash"},
		{"google", "gemini-3.1-pro-preview"},
		{"minimax", "minimax-m2"},
		{"anthropic", "gpt-5"},
	}
	for _, tc := range cases {
		driver := NewAnthropicProtocolProvider(tc.provider, "https://example.invalid/v1", AuthBearer, nil)
		req := userPromptRequest(tc.model, nil)
		req.Config.NativeWebSearch = true
		req.Config.ProviderID = tc.provider
		req.Config.APIKey = "test-key"
		_, err := driver.StreamCompletion(t.Context(), req)
		if err == nil || !errors.Is(err, ErrNativeWebSearchUnsupported) {
			t.Fatalf("%s/%s err = %v, want ErrNativeWebSearchUnsupported", tc.provider, tc.model, err)
		}
	}
}

func TestChatCompletionsWebSearchOptionsIsManagedKey(t *testing.T) {
	req := userPromptRequest("gpt-4o-search-preview", map[string]any{
		"web_search_options": map[string]any{"search_context_size": "low"},
	})
	req.Config.NativeWebSearch = true
	req.Config.ProviderID = "openai"
	raw, err := encodeOpenAIRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	body := decodeBody(t, raw)
	options, ok := body["web_search_options"].(map[string]any)
	if !ok || options["search_context_size"] != "low" {
		t.Fatalf("overlay search_context_size tuning lost: %#v", body["web_search_options"])
	}
	// An invalid value never reaches the wire; the default medium applies.
	bad := userPromptRequest("gpt-4o-search-preview", map[string]any{
		"web_search_options": map[string]any{"search_context_size": "huge", "other": "x"},
	})
	bad.Config.NativeWebSearch = true
	bad.Config.ProviderID = "openai"
	rawBad, err := encodeOpenAIRequest(bad)
	if err != nil {
		t.Fatal(err)
	}
	badOptions, _ := decodeBody(t, rawBad)["web_search_options"].(map[string]any)
	if badOptions["search_context_size"] != "medium" || badOptions["other"] != nil {
		t.Fatalf("invalid overlay reached the wire: %#v", badOptions)
	}
	// A non-object patch cannot delete or replace the managed field.
	scalar := userPromptRequest("gpt-4o-search-preview", map[string]any{"web_search_options": "low"})
	scalar.Config.NativeWebSearch = true
	scalar.Config.ProviderID = "openai"
	rawScalar, err := encodeOpenAIRequest(scalar)
	if err != nil {
		t.Fatal(err)
	}
	if scalarOptions, ok := decodeBody(t, rawScalar)["web_search_options"].(map[string]any); !ok || scalarOptions["search_context_size"] != "medium" {
		t.Fatalf("non-object overlay replaced web_search_options: %#v", decodeBody(t, rawScalar)["web_search_options"])
	}
	// Disabled request cannot inject one through the overlay either.
	off := userPromptRequest("gpt-4o", map[string]any{"web_search_options": map[string]any{"search_context_size": "low"}})
	rawOff, err := encodeOpenAIRequest(off)
	if err != nil {
		t.Fatal(err)
	}
	if _, present := decodeBody(t, rawOff)["web_search_options"]; present {
		t.Fatal("web_search_options injected while native search disabled")
	}
}

func TestChatCompletionsUsageServerToolUseDetails(t *testing.T) {
	d := NewOpenAIDecoder()
	chunks := []string{
		`{"id":"chatcmpl-or","model":"gpt-5","choices":[{"delta":{"role":"assistant","content":"hi"}}]}`,
		`{"id":"chatcmpl-or","choices":[{"delta":{},"finish_reason":"stop"}]}`,
		`{"id":"chatcmpl-or","choices":[],"usage":{"prompt_tokens":10,"completion_tokens":5,"server_tool_use_details":{"web_search_requests":4}}}`,
	}
	for _, chunk := range chunks {
		if _, err := d.Decode([]byte(chunk)); err != nil {
			t.Fatalf("Decode(%s): %v", chunk, err)
		}
	}
	terminal, err := d.Finish()
	if err != nil {
		t.Fatal(err)
	}
	done, ok := terminal[0].(StreamDoneEvent)
	if !ok {
		t.Fatalf("terminal = %#v", terminal[0])
	}
	if done.Message.Usage == nil || done.Message.Usage.WebSearchRequests != 4 {
		t.Fatalf("usage = %+v, want webSearchRequests 4", done.Message.Usage)
	}
}

func TestResponsesUsageToolUsageWebSearchRequests(t *testing.T) {
	driver := &responsesDriver{name: "openai"}
	raw := []byte(`{
	  "id": "resp_usage",
	  "model": "gpt-5",
	  "output": [],
	  "usage": {
	    "input_tokens": 10,
	    "output_tokens": 5,
	    "input_tokens_details": {"cached_tokens": 0},
	    "output_tokens_details": {"reasoning_tokens": 0},
	    "tool_usage": {"web_search": {"num_requests": 3}},
	    "total_tokens": 15
	  }
	}`)
	var resp responses.Response
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	msg := driver.mapResponse(&resp)
	if msg.Usage == nil || msg.Usage.WebSearchRequests != 3 {
		t.Fatalf("usage = %+v, want webSearchRequests 3 from tool_usage.web_search.num_requests", msg.Usage)
	}
}

func TestResponsesWebSearchItemsReplayAndPartialFallback(t *testing.T) {
	driver := &responsesDriver{name: "openai"}
	// mapResponse records the web_search_call item verbatim in Replay.
	raw := []byte(`{
	  "id": "resp_replay",
	  "model": "gpt-5",
	  "status": "completed",
	  "output": [
	    {"type": "web_search_call", "id": "ws_1", "status": "completed", "action": {"type": "search", "query": "keel"}},
	    {"type": "message", "id": "msg_1", "role": "assistant", "status": "completed", "content": [{"type": "output_text", "text": "answer", "annotations": []}]}
	  ]
	}`)
	var resp responses.Response
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	msg := driver.mapResponse(&resp)
	_, search := findSearchContent(msg)
	if search == nil || len(search.Replay) != 1 {
		t.Fatalf("replay = %+v, want one web_search_call item", search)
	}
	var item map[string]any
	if err := json.Unmarshal(search.Replay[0], &item); err != nil || item["type"] != "web_search_call" || item["id"] != "ws_1" {
		t.Fatalf("replay item = %s", search.Replay[0])
	}
	// A following turn replays the item verbatim as an input item while native
	// search is enabled (the tool is mounted).
	req := userPromptRequest("gpt-5", nil)
	req.Config.NativeWebSearch = true
	req.Context.Messages = agentcore.MessageList{
		agentcore.UserMessage{RoleField: agentcore.RoleUser, Content: agentcore.ContentList{agentcore.NewTextContent("q")}},
		msg,
		agentcore.UserMessage{RoleField: agentcore.RoleUser, Content: agentcore.ContentList{agentcore.NewTextContent("follow up")}},
	}
	params, err := buildResponsesParams(req)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := params.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	body := decodeBody(t, encoded)
	input, _ := body["input"].([]any)
	found := false
	for _, entry := range input {
		object, _ := entry.(map[string]any)
		if object["type"] == "web_search_call" && object["id"] == "ws_1" {
			found = true
		}
	}
	if !found {
		t.Fatalf("input = %v, want the replayed web_search_call", body["input"])
	}
	// The replayed item precedes the assistant message, matching output order.
	searchIdx, msgIdx := -1, -1
	for i, entry := range input {
		object, _ := entry.(map[string]any)
		if object["type"] == "web_search_call" {
			searchIdx = i
		}
		if object["role"] == "assistant" {
			msgIdx = i
		}
	}
	if searchIdx == -1 || msgIdx == -1 || searchIdx > msgIdx {
		t.Fatalf("input order = search %d, assistant %d; want web_search_call before the message", searchIdx, msgIdx)
	}
}

func TestResponsesIncompleteStopsWithLengthAndKeepsSearch(t *testing.T) {
	driver := &responsesDriver{name: "openai"}
	raw := []byte(`{
	  "id": "resp_incomplete",
	  "model": "gpt-5",
	  "status": "incomplete",
	  "incomplete_details": {"reason": "max_output_tokens"},
	  "output": [
	    {"type": "web_search_call", "id": "ws_inc", "status": "completed", "action": {"type": "search", "query": "keel"}}
	  ]
	}`)
	var resp responses.Response
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	msg := driver.mapResponse(&resp)
	if msg.StopReason != agentcore.StopReasonLength {
		t.Fatalf("stop reason = %q, want length for an incomplete response", msg.StopReason)
	}
	_, search := findSearchContent(msg)
	if search == nil || len(search.Queries) != 1 || search.Queries[0] != "keel" {
		t.Fatalf("search block = %+v, want the search call preserved", search)
	}
}

func TestResponsesFailedEventCarriesPartialSearchContent(t *testing.T) {
	sse := strings.Join([]string{
		`event: response.created`,
		`data: {"type":"response.created","sequence_number":0,"response":{"id":"resp_fail","object":"response","created_at":0,"status":"in_progress","model":"gpt-5","output":[],"parallel_tool_calls":true,"tool_choice":"auto","tools":[],"error":null,"incomplete_details":null,"instructions":null,"metadata":{},"temperature":1,"top_p":1}}`,
		``,
		`event: response.output_item.done`,
		`data: {"type":"response.output_item.done","sequence_number":1,"output_index":0,"item":{"id":"ws_fail","type":"web_search_call","status":"completed","action":{"type":"search","query":"keel"}}}`,
		``,
		`event: response.failed`,
		`data: {"type":"response.failed","sequence_number":2,"response":{"id":"resp_fail","object":"response","created_at":0,"status":"failed","model":"gpt-5","output":[{"id":"ws_fail","type":"web_search_call","status":"completed","action":{"type":"search","query":"keel"}}],"parallel_tool_calls":true,"tool_choice":"auto","tools":[],"error":{"code":"server_error","message":"boom"},"incomplete_details":null,"instructions":null,"metadata":{},"temperature":1,"top_p":1}}`,
		``,
		``,
	}, "\n")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, sse)
	}))
	defer server.Close()
	driver := NewOpenAIResponsesProvider("openai", server.URL, nil)
	req := userPromptRequest("gpt-5", nil)
	req.Config.APIKey = "test-key"
	req.Config.ProviderID = "openai"
	stream, err := driver.StreamCompletion(context.Background(), req)
	if err != nil {
		t.Fatalf("StreamCompletion: %v", err)
	}
	var terminal *agentcore.AssistantMessage
	for ev := range stream.Events() {
		if e, ok := ev.(StreamErrorEvent); ok {
			msg := e.Message
			terminal = &msg
		}
	}
	if terminal == nil {
		t.Fatal("no StreamErrorEvent")
	}
	if terminal.StopReason != agentcore.StopReasonError || !strings.Contains(terminal.ErrorMessage, "boom") {
		t.Fatalf("terminal = %+v, want error with upstream message", terminal)
	}
	_, search := findSearchContent(*terminal)
	if search == nil || len(search.Queries) != 1 || search.Queries[0] != "keel" {
		t.Fatalf("failed event lost search content: %+v", search)
	}
}

// TestAnthropicReplayIgnoresOtherWireBlocks pins P1-A: a WebSearchContent
// recorded by the Responses wire (Provider "openai", web_search_call replay)
// must never be emitted into an Anthropic request, including after an
// in-session model switch.
func TestAnthropicReplayIgnoresOtherWireBlocks(t *testing.T) {
	openAISearch := agentcore.WebSearchContent{
		Type:     agentcore.ContentTypeWebSearch,
		Provider: "openai",
		Queries:  []string{"keel"},
		Replay: []json.RawMessage{
			json.RawMessage(`{"type":"web_search_call","id":"ws_1","status":"completed","action":{"type":"search","query":"keel"}}`),
		},
	}
	text := agentcore.NewTextContent("answer")
	assistant := agentcore.AssistantMessage{
		RoleField:  agentcore.RoleAssistant,
		Content:    agentcore.ContentList{openAISearch, text},
		StopReason: agentcore.StopReasonEndTurn,
	}
	req := CompletionRequest{
		Model: "claude-sonnet-4-5",
		Context: LlmContext{
			Messages: agentcore.MessageList{
				agentcore.UserMessage{RoleField: agentcore.RoleUser, Content: agentcore.ContentList{agentcore.NewTextContent("q")}},
				assistant,
				agentcore.UserMessage{RoleField: agentcore.RoleUser, Content: agentcore.ContentList{agentcore.NewTextContent("follow up")}},
			},
		},
		Config: StreamConfig{NativeWebSearch: true, ProviderID: "anthropic"},
	}
	body := anthropicWireBody(t, req)
	messages := body["messages"].([]any)
	encoded := messages[1].(map[string]any)
	blocks := encoded["content"].([]any)
	for _, block := range blocks {
		object := block.(map[string]any)
		if object["type"] == "web_search_call" {
			t.Fatalf("Responses web_search_call leaked into the Anthropic request: %v", blocks)
		}
	}
	if len(blocks) != 1 {
		t.Fatalf("blocks = %v, want only the answer text", blocks)
	}
	// A mixed replay list from the Anthropic wire keeps only the two server
	// block types (an arbitrary object with a type key is refused).
	replayTool, _ := json.Marshal(map[string]any{"type": "server_tool_use", "id": "srvtoolu_1", "name": "web_search"})
	replayBogus, _ := json.Marshal(map[string]any{"type": "web_search_call", "id": "ws_2"})
	anthropicSearch := agentcore.WebSearchContent{
		Type:     agentcore.ContentTypeWebSearch,
		Provider: "anthropic",
		Replay:   []json.RawMessage{replayTool, replayBogus},
	}
	msg := agentcore.AssistantMessage{
		RoleField: agentcore.RoleAssistant,
		Content:   agentcore.ContentList{anthropicSearch, text},
	}
	req.Context.Messages[1] = msg
	body = anthropicWireBody(t, req)
	blocks = body["messages"].([]any)[1].(map[string]any)["content"].([]any)
	if len(blocks) != 2 {
		t.Fatalf("blocks = %v, want server_tool_use + text only", blocks)
	}
	for _, block := range blocks {
		if block.(map[string]any)["type"] == "web_search_call" {
			t.Fatalf("bogus replay block accepted: %v", blocks)
		}
	}
}

// TestAnthropicDisabledStripsSearchReplayAndCitations pins P1-B: when native
// search is off (tenant switch off, selection false, or unsupported model),
// the request carries neither the server tool nor the replay blocks/citations
// that require it.
func TestAnthropicDisabledStripsSearchReplayAndCitations(t *testing.T) {
	replayTool, _ := json.Marshal(map[string]any{"type": "server_tool_use", "id": "srvtoolu_1", "name": "web_search"})
	replayResult, _ := json.Marshal(map[string]any{"type": "web_search_tool_result", "tool_use_id": "srvtoolu_1", "content": []any{}})
	text := agentcore.NewTextContent("answer")
	text.Citations = []agentcore.TextCitation{{
		Type: "web_search_result_location", URL: "https://example.test/a", EncryptedIndex: "eidx-9",
	}}
	assistant := agentcore.AssistantMessage{
		RoleField: agentcore.RoleAssistant,
		Content: agentcore.ContentList{
			agentcore.WebSearchContent{Type: agentcore.ContentTypeWebSearch, Provider: "anthropic", Replay: []json.RawMessage{replayTool, replayResult}},
			text,
		},
	}
	req := CompletionRequest{
		Model: "claude-sonnet-4-5",
		Context: LlmContext{Messages: agentcore.MessageList{
			agentcore.UserMessage{RoleField: agentcore.RoleUser, Content: agentcore.ContentList{agentcore.NewTextContent("q")}},
			assistant,
			agentcore.UserMessage{RoleField: agentcore.RoleUser, Content: agentcore.ContentList{agentcore.NewTextContent("follow up")}},
		}},
		Config: StreamConfig{NativeWebSearch: false, ProviderID: "anthropic"},
	}
	body := anthropicWireBody(t, req)
	if tools, ok := body["tools"].([]any); ok {
		for _, tool := range tools {
			if tool.(map[string]any)["name"] == "web_search" {
				t.Fatalf("web_search tool present with native search disabled: %v", tools)
			}
		}
	}
	blocks := body["messages"].([]any)[1].(map[string]any)["content"].([]any)
	if len(blocks) != 1 {
		t.Fatalf("blocks = %v, want only the answer text (no replay blocks)", blocks)
	}
	if _, hasCitations := blocks[0].(map[string]any)["citations"]; hasCitations {
		t.Fatalf("citations replayed with native search disabled: %v", blocks[0])
	}
}

// TestResponsesDisabledStripsSearchReplay pins P1-B on the Responses wire: a
// web_search_call item is replayed only while the web_search tool is mounted.
func TestResponsesDisabledStripsSearchReplay(t *testing.T) {
	driver := &responsesDriver{name: "openai"}
	raw := []byte(`{
	  "id": "resp_replay",
	  "model": "gpt-5",
	  "status": "completed",
	  "output": [
	    {"type": "web_search_call", "id": "ws_1", "status": "completed", "action": {"type": "search", "query": "keel"}},
	    {"type": "message", "id": "msg_1", "role": "assistant", "status": "completed", "content": [{"type": "output_text", "text": "answer", "annotations": []}]}
	  ]
	}`)
	var resp responses.Response
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	msg := driver.mapResponse(&resp)
	req := userPromptRequest("gpt-5", nil)
	req.Context.Messages = agentcore.MessageList{
		agentcore.UserMessage{RoleField: agentcore.RoleUser, Content: agentcore.ContentList{agentcore.NewTextContent("q")}},
		msg,
		agentcore.UserMessage{RoleField: agentcore.RoleUser, Content: agentcore.ContentList{agentcore.NewTextContent("follow up")}},
	}
	// Native search disabled (zero value): no web_search tool and no replay item.
	for _, tc := range []struct {
		name string
		cfg  StreamConfig
	}{
		{"disabled", StreamConfig{ProviderID: "openai"}},
		{"unsupported model", StreamConfig{ProviderID: "openai", NativeWebSearch: true}},
	} {
		req.Config = tc.cfg
		if tc.name == "unsupported model" {
			req.Model = "gpt-oss-120b"
		} else {
			req.Model = "gpt-5"
		}
		params, err := buildResponsesParams(req)
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := params.MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}
		body := decodeBody(t, encoded)
		tools, _ := body["tools"].([]any)
		hasWebSearchTool := false
		for _, tool := range tools {
			if tool.(map[string]any)["type"] == "web_search" {
				hasWebSearchTool = true
			}
		}
		if tc.name == "disabled" && hasWebSearchTool {
			t.Fatalf("web_search tool present with native search disabled: %v", tools)
		}
		input, _ := body["input"].([]any)
		for _, entry := range input {
			object, _ := entry.(map[string]any)
			if object["type"] == "web_search_call" {
				t.Fatalf("%s: web_search_call replayed without the web_search tool: %v", tc.name, input)
			}
		}
	}
}

// TestOpenRouterArbitraryModelFailsClosed pins the P2 OpenRouter consistency:
// the driver refuses a model the inference layer does not authorize, including
// when the OpenRouter endpoint is configured under another provider id.
func TestOpenRouterArbitraryModelFailsClosed(t *testing.T) {
	driver := &openAICompatDriver{name: "openrouter", baseURL: "https://openrouter.ai/api/v1", requiresAuth: true}
	for _, providerID := range []string{"openrouter", "custom-openrouter"} {
		req := userPromptRequest("vendor/arbitrary-chat", nil)
		req.Config.NativeWebSearch = true
		req.Config.ProviderID = providerID
		req.Config.ProviderBaseURL = "https://openrouter.ai/api/v1"
		req.Config.APIKey = "test-key"
		_, err := driver.StreamCompletion(t.Context(), req)
		if err == nil || !errors.Is(err, ErrNativeWebSearchUnsupported) {
			t.Fatalf("%s arbitrary model err = %v, want ErrNativeWebSearchUnsupported", providerID, err)
		}
		if !strings.Contains(err.Error(), providerID+"/vendor/arbitrary-chat") {
			t.Fatalf("error identity = %q, want %s/vendor/arbitrary-chat", err, providerID)
		}
	}
	// A family-recognized model is allowed, and the configured provider id is
	// the error identity (not the generic driver name "openai").
	req := userPromptRequest("gpt-4o", nil)
	req.Config.NativeWebSearch = true
	req.Config.ProviderID = "google"
	req.Config.APIKey = "test-key"
	driver2 := &openAICompatDriver{name: "openai", baseURL: "https://example.invalid/v1", requiresAuth: true}
	_, err := driver2.StreamCompletion(t.Context(), req)
	if err == nil || !strings.Contains(err.Error(), "google/gpt-4o") {
		t.Fatalf("err = %v, want the configured provider id in the identity", err)
	}
}

func TestResponsesIncompleteContentFilterStopsWithEndTurn(t *testing.T) {
	driver := &responsesDriver{name: "openai"}
	raw := []byte(`{
	  "id": "resp_filtered",
	  "model": "gpt-5",
	  "status": "incomplete",
	  "incomplete_details": {"reason": "content_filter"},
	  "output": []
	}`)
	var resp responses.Response
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	msg := driver.mapResponse(&resp)
	if msg.StopReason != agentcore.StopReasonEndTurn {
		t.Fatalf("stop reason = %q, want end_turn for content_filter (not length truncation)", msg.StopReason)
	}
}
