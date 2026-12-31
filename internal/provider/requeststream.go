package provider

// Streaming request-body encoding (issue #680, T0 architecture requirement).
//
// A decades-long transcript can be many megabytes; marshalling the whole
// request body into a []byte on every model call doubles the resident memory
// (the transcript plus its serialized copy) and makes heap scale with total
// conversation size. The functions below encode the JSON body incrementally
// into an io.Writer (an io.Pipe in production → chunked HTTP request body):
// the envelope fields are written one by one and each transcript message is
// marshalled individually, so resident memory stays one message plus a small
// buffer regardless of transcript length.
//
// Byte-for-byte parity with the slice encoders (json.Marshal over the same
// map) is pinned by tests: map keys are emitted in sorted order and every key
// and value goes through encoding/json's marshal, exactly like json.Marshal.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/nativesearch"
)

// openAIRequestMeta builds the OpenAI body fields other than "messages". It is
// the single source of the envelope shared by the slice and streaming
// encoders.
func openAIRequestMeta(req CompletionRequest) map[string]any {
	body := map[string]any{
		"model":          req.Model,
		"stream":         true,
		"stream_options": map[string]any{"include_usage": true},
	}
	// Reasoning effort: when a thinking level is requested, forward it as the
	// OpenAI `reasoning_effort` field. Reasoning models (o-series, DeepSeek-R1,
	// GLM-thinking, …) read this to open their reasoning channel; omitting it
	// leaves them at their default and effectively disables extended reasoning.
	if effort := openAIReasoningEffort(req.Config.ThinkingLevel); effort != "" {
		body["reasoning_effort"] = effort
	}
	if tools := encodeOpenAITools(req.Context.Tools); len(tools) > 0 {
		body["tools"] = tools
	}
	applyOpenAINativeWebSearch(body, req)
	// The caller's overlay (a resolved model's request patch) joins the same
	// body after the envelope is complete.
	applyRequestExtra(body, req.Config.Extra, openAIChatManagedKeys...)
	return body
}

// applyOpenAINativeWebSearch adds the Chat Completions native search construct
// when the request enables it (issue #761). The body shape depends on the
// provider: OpenAI's own Chat Completions takes web_search_options on its
// dedicated search models; OpenRouter takes its server tool
// openrouter:web_search on any model (the current mechanism, replacing the
// deprecated web plugin). web_search_options is the managed key the overlay
// cannot rewrite.
func applyOpenAINativeWebSearch(body map[string]any, req CompletionRequest) {
	if !req.Config.NativeWebSearch {
		return
	}
	if !openAIChatNativeSearchSupported(req.Config.ProviderID, req.Config.ProviderBaseURL, req.Model) {
		// The driver gate refuses this combination before encoding; a direct
		// encoder caller (tests, small helpers) gets no construct rather than
		// an invalid one.
		return
	}
	if nativesearch.OpenRouter(req.Config.ProviderID, req.Config.ProviderBaseURL) {
		body["tools"] = appendOpenRouterWebSearchTool(body["tools"])
		return
	}
	body["web_search_options"] = nativeWebSearchOptionsChat(req.Config.Extra)
}

// appendOpenRouterWebSearchTool appends the OpenRouter web search server tool
// to an existing tools array (creating one when absent).
func appendOpenRouterWebSearchTool(existing any) []map[string]any {
	tool := map[string]any{"type": "openrouter:web_search"}
	switch tools := existing.(type) {
	case []map[string]any:
		out := make([]map[string]any, 0, len(tools)+1)
		out = append(out, tools...)
		return append(out, tool)
	case []any:
		out := make([]map[string]any, 0, len(tools)+1)
		for _, item := range tools {
			if m, ok := item.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return append(out, tool)
	default:
		return []map[string]any{tool}
	}
}

// anthropicRequestMeta builds the Anthropic body fields other than "messages".
func anthropicRequestMeta(req CompletionRequest, models []Model) map[string]any {
	body := map[string]any{
		"model":  req.Model,
		"stream": true,
	}
	if sp := req.Context.SystemPrompt; sp != "" {
		body["system"] = sp
	}
	if tools := encodeAnthropicTools(req.Context.Tools); len(tools) > 0 {
		body["tools"] = tools
	}
	// The prompt-cache breakpoint belongs at the end of the system/tool prefix,
	// before any transcript message (the stable boundary documented in
	// internal/promptcache). Anthropic accepts cache_control on the last tool
	// definition, so the system prompt can stay a plain string; a request with
	// no tools falls back to a system content block. It is placed before the
	// server-side web_search tool is appended (that tool is not a cacheable
	// client tool definition).
	if req.Config.PromptCache {
		applyAnthropicPromptCacheBoundary(body, req.Context.SystemPrompt)
	}
	if req.Config.NativeWebSearch && anthropicNativeSearchSupported(req.Config.ProviderID, req.Model) {
		body["tools"] = appendAnthropicWebSearchTool(body["tools"])
	}
	applyRequestExtra(body, req.Config.Extra, anthropicManagedKeys...)

	// max_tokens: the resolved value is the cap. Anthropic requires the field,
	// so a request without a usable one falls back to the model catalog's
	// declared cap, then to a coding-friendly default.
	maxTok, declared := jsonInt(body["max_tokens"])
	if !declared || maxTok <= 0 {
		maxTok = anthropicDefaultMaxTokens(req.Model, models)
		declared = false
	}
	body["max_tokens"] = maxTok

	// thinking: the resolved overlay when it carries the key (even when it asks
	// for {"type":"disabled"}), else the level table. A shape the driver cannot
	// interpret is never forwarded.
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

// writeJSONField writes one already-encoded JSON key and value into w.
func writeJSONKey(w io.Writer, key string) error {
	encoded, err := json.Marshal(key)
	if err != nil {
		return err
	}
	if _, err := w.Write(encoded); err != nil {
		return err
	}
	_, err = w.Write([]byte{':'})
	return err
}

// writeJSONValue marshals one value and writes it to w. The value is expected
// to be one field (small) or a bounded array; message lists are streamed by
// the caller instead of passing through here.
func writeJSONValue(w io.Writer, value any) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = w.Write(encoded)
	return err
}

// writeJSONObjectStream writes a JSON object whose keys are emitted in sorted
// order (the same order json.Marshal uses for map[string]any). The field named
// arrayKey is produced by writeArray, which must write the complete JSON array
// (typically streaming each element itself).
func writeJSONObjectStream(w io.Writer, body map[string]any, arrayKey string, writeArray func(io.Writer) error) error {
	keys := make([]string, 0, len(body)+1)
	hasArray := false
	for k := range body {
		keys = append(keys, k)
		if k == arrayKey {
			hasArray = true
		}
	}
	if !hasArray {
		keys = append(keys, arrayKey)
	}
	sort.Strings(keys)
	if _, err := w.Write([]byte{'{'}); err != nil {
		return err
	}
	for i, k := range keys {
		if i > 0 {
			if _, err := w.Write([]byte{','}); err != nil {
				return err
			}
		}
		if err := writeJSONKey(w, k); err != nil {
			return err
		}
		if k == arrayKey {
			if err := writeArray(w); err != nil {
				return err
			}
			continue
		}
		if err := writeJSONValue(w, body[k]); err != nil {
			return err
		}
	}
	_, err := w.Write([]byte{'}'})
	return err
}

// writeMessageArray streams a JSON array of encoded message maps, marshalling
// each message itself so only one message is resident at a time.
func writeMessageArray(w io.Writer, messages []map[string]any) error {
	if _, err := w.Write([]byte{'['}); err != nil {
		return err
	}
	first := true
	for _, m := range messages {
		if !first {
			if _, err := w.Write([]byte{','}); err != nil {
				return err
			}
		}
		first = false
		if err := writeJSONValue(w, m); err != nil {
			return err
		}
	}
	_, err := w.Write([]byte{']'})
	return err
}

// writeOpenAIMessages streams the Chat Completions "messages" array: the
// optional system message first, then each transcript message (one or more
// wire entries per agentcore.Message).
func writeOpenAIMessages(w io.Writer, req CompletionRequest) error {
	if _, err := w.Write([]byte{'['}); err != nil {
		return err
	}
	first := true
	emit := func(entries []map[string]any) error {
		for _, entry := range entries {
			if !first {
				if _, err := w.Write([]byte{','}); err != nil {
					return err
				}
			}
			first = false
			if err := writeJSONValue(w, entry); err != nil {
				return err
			}
		}
		return nil
	}
	if sp := req.Context.SystemPrompt; sp != "" {
		if err := emit([]map[string]any{{"role": "system", "content": sp}}); err != nil {
			return err
		}
	}
	for _, m := range req.Context.Messages {
		if err := emit(encodeOpenAIMessage(m)); err != nil {
			return err
		}
	}
	_, err := w.Write([]byte{']'})
	return err
}

// writeAnthropicMessages streams the Anthropic Messages "messages" array.
func writeAnthropicMessages(w io.Writer, req CompletionRequest) error {
	if _, err := w.Write([]byte{'['}); err != nil {
		return err
	}
	nativeSearch := req.Config.NativeWebSearch && anthropicNativeSearchSupported(req.Config.ProviderID, req.Model)
	first := true
	for _, m := range req.Context.Messages {
		enc := encodeAnthropicMessage(m, nativeSearch)
		if enc == nil {
			continue
		}
		if !first {
			if _, err := w.Write([]byte{','}); err != nil {
				return err
			}
		}
		first = false
		if err := writeJSONValue(w, enc); err != nil {
			return err
		}
	}
	_, err := w.Write([]byte{']'})
	return err
}

// streamOpenAIRequest writes the Chat Completions request body incrementally.
func streamOpenAIRequest(w io.Writer, req CompletionRequest) error {
	return writeJSONObjectStream(w, openAIRequestMeta(req), "messages", func(w io.Writer) error {
		return writeOpenAIMessages(w, req)
	})
}

// streamAnthropicRequest writes the Anthropic Messages request body
// incrementally.
func streamAnthropicRequest(w io.Writer, req CompletionRequest, models []Model) error {
	return writeJSONObjectStream(w, anthropicRequestMeta(req, models), "messages", func(w io.Writer) error {
		return writeAnthropicMessages(w, req)
	})
}

// encodeOpenAIRequestViaStream is the buffering encoder over the streaming
// writer; kept for tests and small requests.
func encodeOpenAIRequestViaStream(req CompletionRequest) ([]byte, error) {
	var buf bytes.Buffer
	if err := streamOpenAIRequest(&buf, req); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// encodeAnthropicRequestViaStream is the buffering encoder over the streaming
// writer.
func encodeAnthropicRequestViaStream(req CompletionRequest, models []Model) ([]byte, error) {
	var buf bytes.Buffer
	if err := streamAnthropicRequest(&buf, req, models); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// requestBodyStream returns a streaming request body for one HTTP attempt: an
// io.Pipe whose writer goroutine encodes the body incrementally. Each call
// creates a fresh pipe (request bodies are one-shot; connect retries call
// NewRequest again).
//
// The writer goroutine exits on encode error (closing the pipe with that error)
// or when the HTTP client closes the body (io.ErrClosedPipe), so a failed or
// cancelled request never leaks a goroutine.
func requestBodyStream(encode func(io.Writer) error) (io.ReadCloser, error) {
	if encode == nil {
		return nil, errors.New("provider: request body encoder is required")
	}
	pr, pw := io.Pipe()
	go func() {
		err := encode(pw)
		_ = pw.CloseWithError(err)
	}()
	return pr, nil
}

// requestBodyStreamFor validates the model id requirement early (empty model ids
// are rejected before any request is built) and returns the pipe body.
func openAIRequestBody(req CompletionRequest) (io.ReadCloser, error) {
	if req.Model == "" {
		// Keep the historical early failure semantics of the encode path: an
		// empty model id is an invalid request, not a wire error.
		return nil, fmt.Errorf("openai request: empty model id")
	}
	return requestBodyStream(func(w io.Writer) error { return streamOpenAIRequest(w, req) })
}

func anthropicRequestBody(req CompletionRequest, models []Model) (io.ReadCloser, error) {
	return requestBodyStream(func(w io.Writer) error { return streamAnthropicRequest(w, req, models) })
}

// rawMessages exposes the message list for tests that assert the streaming
// writer's per-message parity.
var _ = agentcore.RoleUser
