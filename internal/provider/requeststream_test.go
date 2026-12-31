package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"runtime"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/agentcore"
)

// largeTranscriptRequest builds a request with a multi-MB transcript (many
// tool results) to exercise the streaming encoder's bounded heap.
func largeTranscriptRequest(providerModel string, turns int, toolBytes int) CompletionRequest {
	msgs := make(agentcore.MessageList, 0, turns*3+1)
	big := strings.Repeat("z", toolBytes)
	for i := 0; i < turns; i++ {
		msgs = append(msgs,
			agentcore.UserMessage{RoleField: agentcore.RoleUser, Content: agentcore.ContentList{agentcore.NewTextContent("question")}},
			agentcore.AssistantMessage{RoleField: agentcore.RoleAssistant, Content: agentcore.ContentList{
				agentcore.NewToolCallContent(fmt.Sprintf("call-%d", i), "echo", json.RawMessage(`{"x":"y"}`)),
			}, StopReason: agentcore.StopReasonToolUse},
			agentcore.ToolResultMessage{RoleField: agentcore.RoleToolResult, ToolCallID: fmt.Sprintf("call-%d", i),
				ToolName: "echo", Content: agentcore.ContentList{agentcore.NewTextContent(big)}},
		)
	}
	msgs = append(msgs, agentcore.AssistantMessage{RoleField: agentcore.RoleAssistant,
		Content: agentcore.ContentList{agentcore.NewTextContent("final")}, StopReason: agentcore.StopReasonEndTurn})
	return CompletionRequest{
		Model: providerModel,
		Context: LlmContext{
			SystemPrompt: "system prompt",
			Messages:     msgs,
		},
	}
}

// TestStreamingRequestBodiesMatchSliceEncoders pins byte-for-byte parity
// between the streaming writer and the historical whole-body encoders.
func TestStreamingRequestBodiesMatchSliceEncoders(t *testing.T) {
	cases := []struct {
		name  string
		req   CompletionRequest
		model []Model
	}{
		{
			name: "openai-basic",
			req: CompletionRequest{
				Model: "gpt-test",
				Context: LlmContext{
					SystemPrompt: "sys",
					Messages: agentcore.MessageList{
						agentcore.UserMessage{RoleField: agentcore.RoleUser, Content: agentcore.ContentList{agentcore.NewTextContent("hi")}},
						agentcore.AssistantMessage{RoleField: agentcore.RoleAssistant, Content: agentcore.ContentList{
							agentcore.NewTextContent("hello"),
							agentcore.NewToolCallContent("c1", "echo", json.RawMessage(`{"a":1}`)),
						}, StopReason: agentcore.StopReasonToolUse},
						agentcore.ToolResultMessage{RoleField: agentcore.RoleToolResult, ToolCallID: "c1", ToolName: "echo", Content: agentcore.ContentList{agentcore.NewTextContent("ok")}},
					},
					Tools: []agentcore.AgentTool{namedTool{name: "echo"}},
				},
				Config: StreamConfig{ThinkingLevel: agentcore.ThinkingHigh, Extra: map[string]any{"max_tokens": float64(128), "x_flag": true}},
			},
		},
		{
			name: "anthropic-thinking-cache",
			req: CompletionRequest{
				Model: "claude-test",
				Context: LlmContext{
					SystemPrompt: "sys",
					Messages: agentcore.MessageList{
						agentcore.UserMessage{RoleField: agentcore.RoleUser, Content: agentcore.ContentList{agentcore.NewTextContent("hi")}},
						agentcore.CompactionMessage{RoleField: agentcore.RoleCompaction, Summary: "summary"},
						agentcore.AssistantMessage{RoleField: agentcore.RoleAssistant, Content: agentcore.ContentList{
							agentcore.NewThinkingContent("thought"),
							agentcore.NewTextContent("answer"),
						}, StopReason: agentcore.StopReasonEndTurn},
					},
					Tools: []agentcore.AgentTool{namedTool{name: "echo"}},
				},
				Config: StreamConfig{ThinkingLevel: agentcore.ThinkingMedium, PromptCache: true, Extra: map[string]any{"max_tokens": float64(2048)}},
			},
			model: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			openAI := tc.req.Context.SystemPrompt == "sys" && strings.HasPrefix(tc.req.Model, "gpt")
			if openAI {
				want, err := json.Marshal(legacyOpenAIBody(tc.req))
				if err != nil {
					t.Fatal(err)
				}
				var buf bytes.Buffer
				if err := streamOpenAIRequest(&buf, tc.req); err != nil {
					t.Fatalf("streamOpenAIRequest: %v", err)
				}
				if !bytes.Equal(buf.Bytes(), want) {
					t.Fatalf("streamed OpenAI body differs from json.Marshal:\n got=%s\nwant=%s", buf.String(), want)
				}
			} else {
				want, err := json.Marshal(legacyAnthropicBody(tc.req, tc.model))
				if err != nil {
					t.Fatal(err)
				}
				var buf bytes.Buffer
				if err := streamAnthropicRequest(&buf, tc.req, tc.model); err != nil {
					t.Fatalf("streamAnthropicRequest: %v", err)
				}
				if !bytes.Equal(buf.Bytes(), want) {
					t.Fatalf("streamed Anthropic body differs from json.Marshal:\n got=%s\nwant=%s", buf.String(), want)
				}
			}
		})
	}
}

// legacyOpenAIBody mirrors the pre-streaming map assembly for parity checks.
func legacyOpenAIBody(req CompletionRequest) map[string]any {
	msgs := make([]map[string]any, 0, len(req.Context.Messages)+1)
	if sp := req.Context.SystemPrompt; sp != "" {
		msgs = append(msgs, map[string]any{"role": "system", "content": sp})
	}
	for _, m := range req.Context.Messages {
		msgs = append(msgs, encodeOpenAIMessage(m)...)
	}
	body := map[string]any{
		"model":          req.Model,
		"messages":       msgs,
		"stream":         true,
		"stream_options": map[string]any{"include_usage": true},
	}
	if effort := openAIReasoningEffort(req.Config.ThinkingLevel); effort != "" {
		body["reasoning_effort"] = effort
	}
	if tools := encodeOpenAITools(req.Context.Tools); len(tools) > 0 {
		body["tools"] = tools
	}
	applyRequestExtra(body, req.Config.Extra, openAIChatManagedKeys...)
	return body
}

// legacyAnthropicBody mirrors the pre-streaming map assembly for parity checks.
func legacyAnthropicBody(req CompletionRequest, models []Model) map[string]any {
	msgs := make([]map[string]any, 0, len(req.Context.Messages))
	for _, m := range req.Context.Messages {
		if enc := encodeAnthropicMessage(m, false); enc != nil {
			msgs = append(msgs, enc)
		}
	}
	body := map[string]any{"model": req.Model, "messages": msgs, "stream": true}
	if sp := req.Context.SystemPrompt; sp != "" {
		body["system"] = sp
	}
	if tools := encodeAnthropicTools(req.Context.Tools); len(tools) > 0 {
		body["tools"] = tools
	}
	if req.Config.PromptCache {
		applyAnthropicPromptCacheBoundary(body, req.Context.SystemPrompt)
	}
	applyRequestExtra(body, req.Config.Extra, anthropicManagedKeys...)
	maxTok, declared := jsonInt(body["max_tokens"])
	if !declared || maxTok <= 0 {
		maxTok = anthropicDefaultMaxTokens(req.Model, models)
		declared = false
	}
	body["max_tokens"] = maxTok
	thinking, ok := body["thinking"].(map[string]any)
	if !ok {
		if _, carried := body["thinking"]; carried {
			delete(body, "thinking")
		} else if budget := anthropicThinkingBudget(req.Config.ThinkingLevel); budget > 0 {
			thinking = map[string]any{"type": "enabled", "budget_tokens": budget}
		}
	}
	applyAnthropicThinkingFit(body, thinking, maxTok, declared)
	return body
}

type namedTool struct{ name string }

func (n namedTool) Name() string            { return n.name }
func (n namedTool) Description() string     { return "test tool" }
func (n namedTool) Schema() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (n namedTool) ExecutionMode() agentcore.ToolExecutionMode {
	return agentcore.ToolExecutionParallel
}
func (n namedTool) Execute(context.Context, string, json.RawMessage, agentcore.ToolUpdateFunc) (agentcore.AgentToolResult, error) {
	return agentcore.AgentToolResult{}, nil
}

// TestOpenAIRequestBodyStreamsBoundedHeap proves the streaming pipe body does
// not materialise the whole multi-MB request: reading the pipe in chunks keeps
// live heap far below the body size (the pre-streaming path allocated a []byte
// matching the transcript).
func TestOpenAIRequestBodyStreamsBoundedHeap(t *testing.T) {
	req := largeTranscriptRequest("gpt-test", 2200, 4096) // ~9.5 MB transcript
	// Preflight: the buffered encoder's body size tells us the baseline.
	buffered, err := encodeOpenAIRequest(req)
	if err != nil {
		t.Fatalf("encodeOpenAIRequest: %v", err)
	}
	bodySize := len(buffered)
	if bodySize < 8<<20 {
		t.Fatalf("fixture body too small: %d bytes", bodySize)
	}
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)

	body, err := openAIRequestBody(req)
	if err != nil {
		t.Fatalf("openAIRequestBody: %v", err)
	}
	defer body.Close()
	// Read the body through a small buffer while streaming; total bytes must
	// equal the buffered encoder exactly.
	total := 0
	hasher := &countingHash{}
	buf := make([]byte, 32<<10)
	for {
		n, err := body.Read(buf)
		total += n
		if n > 0 {
			hasher.Write(buf[:n])
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("read body: %v", err)
		}
	}
	if total != bodySize {
		t.Fatalf("streamed body size = %d, want %d", total, bodySize)
	}
	runtime.GC()
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	if after.HeapAlloc > before.HeapAlloc+8<<20 {
		t.Fatalf("streaming body retained %.1f MiB for a %.1f MiB body; want bounded",
			float64(after.HeapAlloc-before.HeapAlloc)/(1<<20), float64(bodySize)/(1<<20))
	}
}

type countingHash struct{ n int }

func (c *countingHash) Write(p []byte) (int, error) { c.n += len(p); return len(p), nil }
