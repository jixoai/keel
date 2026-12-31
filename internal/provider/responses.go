// Copied from github.com/smallnest/pigo@891d1f3 (MIT License).
// Upstream: internal/provider/responses.go
// Modified for keel: module import paths rewritten; see docs/UPSTREAM.md.

// This file implements the OpenAI Responses API driver (US-003, #539), the
// backing for --protocol openai/resp_api. Unlike openAICompatDriver (which
// hand-rolls the Chat Completions wire format), this driver speaks the
// Responses API (POST {base_url}/responses) via the official
// github.com/openai/openai-go SDK.
//
// This milestone covers streaming text: a plain prompt in, assistant text out,
// consumed from the Responses SSE stream and mapped into pigo's AssistantMessage
// the same way OpenAIDecoder does (API/Provider tags, Usage,
// ResponseID/ResponseModel, StopReason=end_turn). Tools (#541) and
// images/reasoning (#542) layer on later.
//
// Failure model (FR-13): only the earliest "cannot build the stream" case
// (missing API key) is a returned error. Every runtime failure — including a
// non-2xx from the endpoint — rides the returned stream as a terminal
// StreamErrorEvent, matching the chat driver's observable behavior.
//
// Base URL + auth: the SDK client is pointed at the resolved base_url and given
// the resolved key via option.WithBaseURL / option.WithAPIKey rather than
// reading the environment, so ResolveBaseURL precedence is preserved. A custom
// *http.Client may be injected (option.WithHTTPClient) for tests.
package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/openai/openai-go"
	"github.com/openai/openai-go/option"
	"github.com/openai/openai-go/packages/param"
	"github.com/openai/openai-go/responses"
	"github.com/openai/openai-go/shared"

	"github.com/jixoai/keel/internal/agentcore"
)

// responsesDriver is the Provider backing --protocol openai/resp_api. It holds
// the provider identity, the resolved endpoint, the model catalog, and whether
// an API key is required, and builds an openai-go client per request.
type responsesDriver struct {
	name    string
	baseURL string
	models  []Model
	// requiresAuth reports whether an API key must be present. Public OpenAI /
	// Azure require it; a local gateway may not.
	requiresAuth bool
	// clientOpts are extra SDK options; tests inject option.WithHTTPClient here
	// to stub the transport.
	clientOpts []option.RequestOption
}

// NewOpenAIResponsesProvider builds a Responses API provider targeting baseURL.
// baseURL must be the fully resolved endpoint (e.g. https://api.openai.com/v1);
// the SDK appends the /responses path.
func NewOpenAIResponsesProvider(name, baseURL string, models []Model) *responsesDriver {
	return &responsesDriver{
		name:         name,
		baseURL:      baseURL,
		models:       models,
		requiresAuth: true,
	}
}

func (d *responsesDriver) Name() string    { return d.name }
func (d *responsesDriver) Models() []Model { return d.models }

// StreamCompletion issues a streaming Responses API call and surfaces the result
// on an AssistantMessageEventStream: a start event, incremental text events as
// deltas arrive, and a terminal done event carrying the aggregated message.
func (d *responsesDriver) StreamCompletion(ctx context.Context, req CompletionRequest) (*AssistantMessageEventStream, error) {
	if d.requiresAuth && strings.TrimSpace(req.Config.APIKey) == "" {
		// Early "cannot build the stream": reference the provider, never a value.
		return nil, fmt.Errorf("%s: missing API key (set %s)", d.name, APIKeyEnvHint(d.name))
	}
	req.Config.ProviderID = providerIdentity(req.Config.ProviderID, d.name)
	req.Config.ProviderBaseURL = providerBaseURL(req.Config.ProviderBaseURL, d.baseURL)
	if req.Config.NativeWebSearch && !responsesNativeSearchSupported(req.Config.ProviderID, req.Model) {
		return nil, unsupportedNativeWebSearch(req.Config.ProviderID, req.Model,
			"OpenAI Responses carries the web_search tool only for OpenAI GPT/o-series chat models")
	}

	opts := make([]option.RequestOption, 0, len(d.clientOpts)+2)
	if d.baseURL != "" {
		opts = append(opts, option.WithBaseURL(d.baseURL))
	}
	if key := strings.TrimSpace(req.Config.APIKey); key != "" {
		opts = append(opts, option.WithAPIKey(key))
	}
	opts = append(opts, d.clientOpts...)
	client := openai.NewClient(opts...)

	params, err := buildResponsesParams(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", d.name, err)
	}

	stream := NewAssistantMessageEventStream(0)
	go d.pump(ctx, stream, &client, params)
	return stream, nil
}

// pump consumes the Responses SSE stream and translates events into pigo stream
// events. It always closes the stream. Every runtime failure (transport error,
// context cancellation, or an upstream error/failed event) becomes a terminal
// StreamErrorEvent (dual failure model), not a returned error.
//
// Incremental text.delta events emit a StreamTextEvent carrying the accumulated
// text so far, so the TUI renders tokens as they arrive. The terminal message is
// built from the authoritative response.completed payload via mapResponse, so
// the final aggregation matches the non-streamed result exactly. If no completed
// event arrives (a truncated stream that still ended cleanly), the accumulated
// delta text is used as a fallback.
func (d *responsesDriver) pump(ctx context.Context, stream *AssistantMessageEventStream, client *openai.Client, params responses.ResponseNewParams) {
	defer stream.Close()

	if err := stream.Emit(ctx, StreamStartEvent{Partial: d.newPartial()}); err != nil {
		return
	}

	sse := client.Responses.NewStreaming(ctx, params)
	defer sse.Close()

	var text strings.Builder
	var thinking strings.Builder
	var toolCalls []agentcore.ToolCallContent
	var searchCalls []agentcore.WebSearchContent
	var completed *responses.Response
	for sse.Next() {
		if ctx.Err() != nil {
			d.emitError(stream, ctx.Err())
			return
		}
		switch variant := sse.Current().AsAny().(type) {
		case responses.ResponseTextDeltaEvent:
			text.WriteString(variant.Delta)
			partial := d.buildPartial(thinking.String(), text.String(), toolCalls)
			if len(searchCalls) > 0 {
				partial.Content = appendNativeSearchContent(partial.Content, webSearchFromResponses(searchCalls, nil))
			}
			if err := stream.Emit(ctx, StreamTextEvent{Partial: partial}); err != nil {
				return
			}
		case responses.ResponseReasoningSummaryTextDeltaEvent:
			// The model's reasoning summary streams as its own text deltas, distinct
			// from the answer text; accumulate it into a thinking block so the TUI
			// renders reasoning the same way the chat driver does.
			thinking.WriteString(variant.Delta)
			partial := d.buildPartial(thinking.String(), text.String(), toolCalls)
			if err := stream.Emit(ctx, StreamThinkingEvent{Partial: partial}); err != nil {
				return
			}
		case responses.ResponseOutputItemDoneEvent:
			// A finalized function_call item carries the model's tool request
			// (name + arguments + call_id). Accumulate it and surface a tool-call
			// partial so the TUI can show the pending call before the run ends.
			if fc := variant.Item.AsFunctionCall(); fc.Type == "function_call" {
				toolCalls = append(toolCalls, toolCallContent(fc))
				partial := d.buildPartial(thinking.String(), text.String(), toolCalls)
				if err := stream.Emit(ctx, StreamToolCallEvent{Partial: partial}); err != nil {
					return
				}
			}
			// A finalized web_search_call item is a provider-executed search: keep
			// it out of the client tool-call list and surface a partial update.
			if ws := variant.Item.AsWebSearchCall(); ws.Type == "web_search_call" {
				searchCalls = append(searchCalls, searchCallFromItem(ws))
				partial := d.buildPartial(thinking.String(), text.String(), toolCalls)
				partial.Content = appendNativeSearchContent(partial.Content, webSearchFromResponses(searchCalls, nil))
				if err := stream.Emit(ctx, StreamToolCallEvent{Partial: partial}); err != nil {
					return
				}
			}
		case responses.ResponseCompletedEvent:
			r := variant.Response
			completed = &r
		case responses.ResponseIncompleteEvent:
			// A response truncated by the provider (max_output_tokens /
			// content_filter) is still a completed terminal payload: map what
			// arrived (including search calls/citations) and report the
			// incomplete reason on the message rather than dropping it.
			r := variant.Response
			completed = &r
		case responses.ResponseFailedEvent:
			// The failed payload carries whatever output/search items arrived
			// before the failure; surface them on the error message so search
			// results are not lost.
			r := variant.Response
			partial := d.buildPartial(thinking.String(), text.String(), toolCalls)
			if len(r.Output) > 0 {
				mapped := d.mapResponse(&r)
				if len(mapped.Content) > 0 {
					partial = mapped
				}
			}
			if len(searchCalls) > 0 {
				partial.Content = appendNativeSearchContent(partial.Content, webSearchFromResponses(searchCalls, nil))
			}
			errMsg := fmt.Errorf("response failed")
			if r.Error.Message != "" {
				errMsg = fmt.Errorf("response failed: %s", r.Error.Message)
			}
			d.emitErrorWithMessage(stream, errMsg, partial)
			return
		case responses.ResponseErrorEvent:
			partial := d.buildPartial(thinking.String(), text.String(), toolCalls)
			if len(searchCalls) > 0 {
				partial.Content = appendNativeSearchContent(partial.Content, webSearchFromResponses(searchCalls, nil))
			}
			d.emitErrorWithMessage(stream, fmt.Errorf("%s", variant.Message), partial)
			return
		}
	}
	if err := sse.Err(); err != nil {
		d.emitError(stream, err)
		return
	}

	var msg agentcore.AssistantMessage
	if completed != nil {
		msg = d.mapResponse(completed)
	} else {
		msg = d.buildPartial(thinking.String(), text.String(), toolCalls)
		if len(searchCalls) > 0 {
			msg.Content = appendNativeSearchContent(msg.Content, webSearchFromResponses(searchCalls, nil))
		}
		msg.StopReason = agentcore.StopReasonEndTurn
		if len(toolCalls) > 0 {
			msg.StopReason = agentcore.StopReasonToolUse
		}
	}
	stream.Emit(ctx, StreamDoneEvent{Message: msg})
}

// buildPartial assembles a cumulative snapshot message for a streaming partial:
// an optional thinking block (reasoning summary so far), the accumulated answer
// text, then any finalized tool calls — in the order the TUI should render them.
// All four emit sites in pump build partials through this one helper so they
// can't diverge.
func (d *responsesDriver) buildPartial(thinking, text string, toolCalls []agentcore.ToolCallContent) agentcore.AssistantMessage {
	msg := d.newPartial()
	if thinking != "" {
		msg.Content = append(msg.Content, agentcore.NewThinkingContent(thinking))
	}
	if text != "" {
		msg.Content = append(msg.Content, agentcore.NewTextContent(text))
	}
	msg.Content = appendToolCalls(msg.Content, toolCalls)
	return msg
}

// emitError emits a terminal StreamErrorEvent tagged for this provider. Uses a
// background context so the emit isn't dropped when ctx is already cancelled.
func (d *responsesDriver) emitError(stream *AssistantMessageEventStream, err error) {
	d.emitErrorWithMessage(stream, err, d.newPartial())
}

// emitErrorWithMessage emits a terminal StreamErrorEvent carrying any partial
// content (search calls/citations) that arrived before the failure.
func (d *responsesDriver) emitErrorWithMessage(stream *AssistantMessageEventStream, err error, partial agentcore.AssistantMessage) {
	if partial.RoleField == "" {
		partial = d.newPartial()
	}
	partial.StopReason = agentcore.StopReasonError
	partial.ErrorMessage = err.Error()
	stream.Emit(context.Background(), StreamErrorEvent{
		Message: partial,
		Err:     fmt.Errorf("%s: %w", d.name, err),
	})
}

// newPartial builds an empty assistant message tagged for this provider, the
// seed for start/text partials (mirrors OpenAIDecoder.partial()'s identity).
func (d *responsesDriver) newPartial() agentcore.AssistantMessage {
	return agentcore.AssistantMessage{
		RoleField: agentcore.RoleAssistant,
		API:       "openai",
		Provider:  d.name,
	}
}

// mapResponse materializes a completed Responses API result into pigo's
// AssistantMessage: a reasoning summary (as a thinking block, when present),
// text content, tool calls, usage (when present), diagnostics, and a stop reason
// (tool_use when the model requested a tool, otherwise end_turn).
func (d *responsesDriver) mapResponse(resp *responses.Response) agentcore.AssistantMessage {
	msg := d.newPartial()
	msg.StopReason = agentcore.StopReasonEndTurn
	msg.ResponseID = resp.ID
	msg.ResponseModel = string(resp.Model)
	if thinking := reasoningText(resp); thinking != "" {
		msg.Content = append(msg.Content, agentcore.NewThinkingContent(thinking))
	}
	// Output text and its url_citation annotations travel per message item
	// (Responses API output_text parts carry annotations). Annotations are the
	// citations of web search results.
	text, citations := responsesTextAndCitations(resp)
	if text != "" {
		block := agentcore.NewTextContent(text)
		block.Citations = citations
		msg.Content = append(msg.Content, block)
	}
	var sawToolCall bool
	var searchItems []responses.ResponseFunctionWebSearch
	for _, item := range resp.Output {
		if fc := item.AsFunctionCall(); fc.Type == "function_call" {
			msg.Content = append(msg.Content, toolCallContent(fc))
			sawToolCall = true
		}
		if ws := item.AsWebSearchCall(); ws.Type == "web_search_call" {
			searchItems = append(searchItems, ws)
		}
	}
	if len(searchItems) > 0 || len(citations) > 0 {
		block := agentcore.WebSearchContent{Type: agentcore.ContentTypeWebSearch, Provider: "openai"}
		for _, ws := range searchItems {
			if query := responsesSearchQuery(ws); query != "" {
				block.Queries = append(block.Queries, query)
			}
			if raw := ws.RawJSON(); raw != "" && raw != "null" {
				block.Replay = append(block.Replay, json.RawMessage(raw))
			}
		}
		block.Results = citationsToResults(citations)
		msg.Content = appendNativeSearchContent(msg.Content, block)
	}
	if sawToolCall {
		msg.StopReason = agentcore.StopReasonToolUse
	}
	if resp.Status == "incomplete" {
		switch resp.IncompleteDetails.Reason {
		case "content_filter":
			msg.StopReason = agentcore.StopReasonEndTurn
		default:
			msg.StopReason = agentcore.StopReasonLength
		}
	}
	cacheRead := int(resp.Usage.InputTokensDetails.CachedTokens)
	cacheWrite := responsesCacheWriteTokens(resp.Usage)
	// input_tokens includes the cached subsets; Usage.input is normalized to the
	// mutually exclusive remainder, matching PI's Responses mapping.
	inputTokens := int(resp.Usage.InputTokens) - cacheRead - cacheWrite
	if inputTokens < 0 {
		inputTokens = 0
	}
	reasoning := int(resp.Usage.OutputTokensDetails.ReasoningTokens)
	webSearchRequests := responsesWebSearchRequests(resp.Usage)
	if resp.Usage.InputTokens != 0 || resp.Usage.OutputTokens != 0 || cacheRead != 0 || cacheWrite != 0 || reasoning != 0 || webSearchRequests != 0 {
		msg.Usage = &agentcore.Usage{
			InputTokens:       inputTokens,
			OutputTokens:      int(resp.Usage.OutputTokens),
			CacheReadTokens:   cacheRead,
			CacheWriteTokens:  cacheWrite,
			ReasoningTokens:   reasoning,
			WebSearchRequests: webSearchRequests,
		}
	}
	return msg
}

// responsesCacheWriteTokens reads cache_write_tokens from the SDK's extra-field
// bag. The pinned SDK exposes cached_tokens on the typed struct but not the
// cache-write counter some gateways return alongside it.
func responsesCacheWriteTokens(usage responses.ResponseUsage) int {
	field, ok := usage.InputTokensDetails.JSON.ExtraFields["cache_write_tokens"]
	if !ok {
		return 0
	}
	value, err := strconv.Atoi(field.Raw())
	if err != nil || value < 0 {
		return 0
	}
	return value
}

// toolCallContent maps a Responses function_call item into a pigo
// ToolCallContent, keyed by the model's call_id so the tool result can be
// backfilled against it on the next turn. Arguments ride verbatim as raw JSON.
func toolCallContent(fc responses.ResponseFunctionToolCall) agentcore.ToolCallContent {
	return agentcore.NewToolCallContent(fc.CallID, fc.Name, json.RawMessage(fc.Arguments))
}

// reasoningText concatenates the summary text of every reasoning item in a
// completed response. The Responses API returns the model's reasoning as one or
// more reasoning items, each carrying summary parts; pigo surfaces the joined
// text as a single thinking block, mirroring how the chat driver renders
// accumulated reasoning_content.
func reasoningText(resp *responses.Response) string {
	var b strings.Builder
	for _, item := range resp.Output {
		if r := item.AsReasoning(); r.Type == "reasoning" {
			for _, s := range r.Summary {
				b.WriteString(s.Text)
			}
		}
	}
	return b.String()
}

// appendToolCalls appends each accumulated tool call to a content list. Kept
// separate so the streaming partial and the terminal message build identical
// content from the same source.
func appendToolCalls(content agentcore.ContentList, calls []agentcore.ToolCallContent) agentcore.ContentList {
	for _, c := range calls {
		content = append(content, c)
	}
	return content
}

// responsesManagedKeys are the body keys the Responses driver owns: model
// identity, instructions (system prompt), input items, the streaming contract
// and the encoded tool list. A caller overlay may add or extend anything else
// (max_output_tokens, reasoning, vendor extensions) but cannot rewrite these.
var responsesManagedKeys = []string{"model", "instructions", "input", "stream", "tools"}

// buildResponsesParams maps a CompletionRequest onto Responses API params and
// applies the caller's request overlay (a resolved model's request patch).
// The SDK params type cannot carry arbitrary keys, so when an overlay or the
// native web search tool is requested the body travels as raw JSON through
// param.Override; the managed envelope keys are still the driver's (see
// responsesManagedKeys).
func buildResponsesParams(req CompletionRequest) (responses.ResponseNewParams, error) {
	params := responsesParams(req)
	if len(req.Config.Extra) == 0 && !req.Config.NativeWebSearch {
		return params, nil
	}
	raw, err := params.MarshalJSON()
	if err != nil {
		return responses.ResponseNewParams{}, fmt.Errorf("encode responses body: %w", err)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return responses.ResponseNewParams{}, fmt.Errorf("encode responses body: %w", err)
	}
	if req.Config.NativeWebSearch && responsesNativeSearchSupported(req.Config.ProviderID, req.Model) {
		body["tools"] = appendResponsesWebSearchTool(body["tools"])
	}
	applyRequestExtra(body, req.Config.Extra, responsesManagedKeys...)
	return param.Override[responses.ResponseNewParams](body), nil
}

// appendResponsesWebSearchTool appends the Responses API web_search tool to
// the encoded function-tool list (issue #761).
func appendResponsesWebSearchTool(existing any) []any {
	tool := nativeWebSearchToolResponses()
	switch tools := existing.(type) {
	case []any:
		out := make([]any, 0, len(tools)+1)
		out = append(out, tools...)
		return append(out, tool)
	case []map[string]any:
		out := make([]any, 0, len(tools)+1)
		for _, item := range tools {
			out = append(out, item)
		}
		return append(out, tool)
	default:
		return []any{tool}
	}
}

// responsesParams maps a CompletionRequest onto Responses API params. The
// system prompt becomes Instructions; the thinking level becomes a reasoning
// effort (with an auto summary so reasoning is returned); pigo tools become
// Responses function tools; and each message is replayed as the matching input
// item(s): assistant tool calls as function_call items, tool results as
// function_call_output items, and text (plus any images) as a role-tagged
// message.
func responsesParams(req CompletionRequest) responses.ResponseNewParams {
	params := responses.ResponseNewParams{
		Model: shared.ResponsesModel(req.Model),
	}
	if sp := strings.TrimSpace(req.Context.SystemPrompt); sp != "" {
		params.Instructions = openai.String(sp)
	}
	if effort := responsesReasoningEffort(req.Config.ThinkingLevel); effort != "" {
		// Requesting a summary makes the API return the model's reasoning so pigo
		// can render it as a thinking block, matching the chat driver.
		params.Reasoning = shared.ReasoningParam{Effort: effort, Summary: shared.ReasoningSummaryAuto}
	}
	if tools := buildResponsesTools(req.Context.Tools); len(tools) > 0 {
		params.Tools = tools
	}

	items := make(responses.ResponseInputParam, 0, len(req.Context.Messages))
	nativeSearch := req.Config.NativeWebSearch && responsesNativeSearchSupported(req.Config.ProviderID, req.Model)
	for _, m := range req.Context.Messages {
		items = appendInputItems(items, m, nativeSearch)
	}
	params.Input = responses.ResponseNewParamsInputUnion{OfInputItemList: items}
	return params
}

// buildResponsesTools converts pigo tools into Responses function tools. Each
// tool's JSON Schema becomes the function parameters; a schema that is empty or
// not a JSON object falls back to an empty object schema so the wire stays
// valid. Strict mode is off: pigo schemas are not authored against the Responses
// strict-function contract (which requires additionalProperties:false etc.).
func buildResponsesTools(tools []agentcore.AgentTool) []responses.ToolUnionParam {
	if len(tools) == 0 {
		return nil
	}
	out := make([]responses.ToolUnionParam, 0, len(tools))
	for _, t := range tools {
		params := map[string]any{}
		if raw := t.Schema(); len(raw) > 0 {
			if err := json.Unmarshal(raw, &params); err != nil {
				params = map[string]any{}
			}
		}
		tool := responses.ToolParamOfFunction(t.Name(), params, false)
		if desc := t.Description(); desc != "" {
			tool.OfFunction.Description = openai.String(desc)
		}
		out = append(out, tool)
	}
	return out
}

// webSearchCallReplayItems extracts the stored web_search_call items of a
// previous assistant turn as Responses input params.
func webSearchCallReplayItems(content agentcore.ContentList) []responses.ResponseInputItemUnionParam {
	var out []responses.ResponseInputItemUnionParam
	for _, c := range content {
		block, ok := c.(agentcore.WebSearchContent)
		if !ok || block.Provider != "openai" {
			continue
		}
		for _, raw := range block.Replay {
			var item struct {
				Type string `json:"type"`
			}
			if err := json.Unmarshal(raw, &item); err != nil || item.Type != "web_search_call" {
				continue
			}
			// The union's Overrides() path carries the raw item JSON verbatim.
			out = append(out, param.Override[responses.ResponseInputItemUnionParam](json.RawMessage(raw)))
		}
	}
	return out
}

// appendInputItems replays one pigo message as its Responses input item(s).
func appendInputItems(items responses.ResponseInputParam, m agentcore.Message, nativeSearch bool) responses.ResponseInputParam {
	switch msg := m.(type) {
	case agentcore.ToolResultMessage:
		// A tool result is backfilled against the model's call_id so the model
		// can pair it with the request it issued the previous turn.
		items = append(items, responses.ResponseInputItemParamOfFunctionCallOutput(
			msg.ToolCallID, contentText(msg.Content)))
	case agentcore.AssistantMessage:
		// Provider-native web search items replay verbatim only while the
		// current request carries the web_search tool; a turn whose search was
		// recorded by another provider is never replayed. They precede the
		// assistant message in the input, matching the Responses output order
		// (web_search_call then message). The Responses API requires the item
		// (id, status, action) echoed back so the model can refer to its own
		// search; the SDK's param type has no action union for arbitrary raw
		// objects, so the raw item JSON travels through param.Override.
		if nativeSearch {
			for _, search := range webSearchCallReplayItems(msg.Content) {
				items = append(items, search)
			}
		}
		if text := contentText(msg.Content); text != "" {
			items = append(items, responses.ResponseInputItemParamOfMessage(
				text, responses.EasyInputMessageRoleAssistant))
		}
		for _, call := range msg.ToolCalls() {
			items = append(items, responses.ResponseInputItemParamOfFunctionCall(
				string(call.Arguments), call.ID, call.Name))
		}
	default:
		// A user (or other non-assistant) message with media is replayed as a
		// content-part list (input_text + input_image/input_file/input_audio); a
		// text-only message stays a plain string.
		if parts, ok := mediaInputParts(m); ok {
			items = append(items, responses.ResponseInputItemParamOfMessage(parts, responsesRole(m.Role())))
		} else if text := messageText(m); text != "" {
			items = append(items, responses.ResponseInputItemParamOfMessage(
				text, responsesRole(m.Role())))
		}
	}
	return items
}

// mediaInputParts builds a Responses content-part list for a message that
// carries at least one media block: leading input_text (the concatenated text,
// if any) followed by one part per media block. Each image uses the form the
// resolver chose — file_id when a provider handle exists, otherwise an image_url
// holding either the absolute URL or the base64 data URI. A document becomes an
// input_file part (file_id, file_url or a data-URL file_data plus filename). An
// audio block becomes an input_text notice: the Responses wire rejects
// input_audio at the upstream today, so claiming the part would fail the whole
// request. It returns ok=false when the message has no media, so the caller
// keeps the plain-text path.
func mediaInputParts(m agentcore.Message) (responses.ResponseInputMessageContentListParam, bool) {
	content := messageContent(m)
	if !contentHasModalPart(content) {
		return nil, false
	}
	parts := make(responses.ResponseInputMessageContentListParam, 0, len(content)+1)
	if text := contentText(content); text != "" {
		parts = append(parts, responses.ResponseInputContentParamOfInputText(text))
	}
	for _, c := range content {
		switch b := c.(type) {
		case agentcore.ImageContent:
			parts = append(parts, responsesImagePart(b))
		case agentcore.FileContent:
			parts = append(parts, responsesFilePart(b))
		case agentcore.AudioContent:
			parts = append(parts, responses.ResponseInputContentParamOfInputText(
				"[audio omitted: the openai-responses wire does not accept input_audio"+audioNameSuffix(b)+"]"))
		}
	}
	return parts, true
}

// responsesFilePart renders one document block as an input_file content part.
// The Responses wire takes file_id, file_url or a data-URL file_data (with a
// filename); a block with no usable source, or a form the wire does not carry,
// becomes an input_text notice so the request still succeeds.
func responsesFilePart(file agentcore.FileContent) responses.ResponseInputContentUnionParam {
	wire, err := splitFile(file)
	if err != nil {
		return responses.ResponseInputContentParamOfInputText("[document omitted: " + err.Error() + "]")
	}
	part := responses.ResponseInputContentUnionParam{OfInputFile: &responses.ResponseInputFileParam{
		// The SDK's input_file variant is built field by field below.
	}}
	part.OfInputFile.Filename = openai.String(wire.filename())
	switch wire.form() {
	case FileFormFileID:
		part.OfInputFile.FileID = openai.String(wire.FileID)
	case FileFormURL:
		part.OfInputFile.FileURL = openai.String(wire.URL)
	default:
		// The upstream requires a data URL with a valid file MIME type, not a
		// bare base64 string.
		part.OfInputFile.FileData = openai.String(wire.dataURI())
	}
	return part
}

// imageInputParts is the image-only form of mediaInputParts, kept as the
// documented seam the image tests assert against: it answers ok=false for a
// message whose only media is a document or audio block.
func imageInputParts(m agentcore.Message) (responses.ResponseInputMessageContentListParam, bool) {
	content := messageContent(m)
	var hasImage bool
	for _, c := range content {
		if _, ok := c.(agentcore.ImageContent); ok {
			hasImage = true
			break
		}
	}
	if !hasImage {
		return nil, false
	}
	return mediaInputParts(m)
}

// responsesImagePart renders one image block as an input_image content part. A
// block with no usable source becomes an input_text notice: the request still
// succeeds and the model is told the image was dropped, which beats a silent
// omission or a failed turn.
func responsesImagePart(img agentcore.ImageContent) responses.ResponseInputContentUnionParam {
	wire, err := splitImage(img)
	if err != nil {
		return responses.ResponseInputContentParamOfInputText("[image omitted: " + err.Error() + "]")
	}
	part := responses.ResponseInputContentParamOfInputImage(responses.ResponseInputImageDetailAuto)
	if wire.form() == ImageFormFileID {
		part.OfInputImage.FileID = openai.String(wire.FileID)
		return part
	}
	target := wire.URL
	if wire.form() == ImageFormBase64 {
		target = wire.dataURI()
	}
	part.OfInputImage.ImageURL = openai.String(target)
	return part
}

// responsesReasoningEffort maps pigo's thinking level to a Responses API
// reasoning effort. The Responses reasoning field supports only low/medium/high,
// so "minimal" collapses to "low" (unlike the chat driver, which forwards
// "minimal" verbatim). off/unset yields "", signalling no reasoning param.
func responsesReasoningEffort(level agentcore.ThinkingLevel) shared.ReasoningEffort {
	switch level {
	case agentcore.ThinkingMinimal, agentcore.ThinkingLow:
		return shared.ReasoningEffortLow
	case agentcore.ThinkingMedium:
		return shared.ReasoningEffortMedium
	case agentcore.ThinkingHigh, agentcore.ThinkingXHigh, agentcore.ThinkingMax:
		return shared.ReasoningEffortHigh
	default:
		return ""
	}
}

// responsesRole maps a pigo message role to the Responses API input role. Tool
// results are surfaced as user turns for this text milestone.
func responsesRole(role string) responses.EasyInputMessageRole {
	switch role {
	case agentcore.RoleAssistant:
		return responses.EasyInputMessageRoleAssistant
	default:
		return responses.EasyInputMessageRoleUser
	}
}

// messageContent returns the content list of a message regardless of its
// concrete role type, so callers can inspect it for images.
func messageContent(m agentcore.Message) agentcore.ContentList {
	switch msg := m.(type) {
	case agentcore.UserMessage:
		return msg.Content
	case agentcore.AssistantMessage:
		return msg.Content
	case agentcore.ToolResultMessage:
		return msg.Content
	}
	return nil
}

// messageText concatenates the text blocks of a message, ignoring non-text
// content (handled in later milestones).
func messageText(m agentcore.Message) string {
	var b strings.Builder
	collectText(&b, messageContent(m))
	return b.String()
}

func collectText(b *strings.Builder, content agentcore.ContentList) {
	for _, c := range content {
		if tc, ok := c.(agentcore.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
}

// contentText concatenates the text blocks of a content list.
func contentText(content agentcore.ContentList) string {
	var b strings.Builder
	collectText(&b, content)
	return b.String()
}
