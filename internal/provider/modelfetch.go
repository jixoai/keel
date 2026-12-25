// Copied from github.com/smallnest/pigo@891d1f3 (MIT License).
// Upstream: internal/provider/modelfetch.go
// Modified for keel: module import paths rewritten; structured capability
// fields (issue #76); see docs/UPSTREAM.md.

// This file implements online model discovery (issue #566, ported from dsh's
// "Fetch available models"): asking an endpoint which models it serves, so the
// /models catalog and /model switching can follow a provider's real lineup
// instead of only the static preset catalog.
//
// Both wire formats pigo speaks expose a plain GET for it:
//
//   - OpenAI-compatible (and Responses) gateways: GET {base}/models
//   - Anthropic Messages: GET {base}/v1/models
//
// and both answer {"data":[{"id": ...}]}. The parser below additionally reads
// the capability fields mainstream gateways attach to those entries, so one
// request answers both "which models" and (when the upstream publishes them)
// "how large / what can they do":
//
//   - OpenAI-compatible extensions: context_window / max_output_tokens /
//     context_length (OpenRouter's catalog spelling) / capabilities /
//     supports_reasoning / tool_call and their common spellings;
//   - Anthropic's official model fields: max_input_tokens / max_tokens /
//     capabilities{image_input,pdf_input,thinking,structured_outputs,effort,
//     batch,citations,code_execution,context_management,server_tools}. The
//     official capability set carries NO client-tool key (there is no
//     `tool_use`: client tool support is not published on /v1/models), so this
//     parser leaves tool support unpublished for an official Anthropic answer
//     and the merge layer fills it from the catalog or the conservative
//     default. `tool_use` is still read as a third-party gateway alias;
//   - Ollama's richer catalog shape: data or models entries carrying details /
//     model_info (for example `llama.context_length`).
//
// A field this parser does not recognize is ignored: discovery never fails
// because an upstream invented a key. Absent facts stay absent (nothing is
// fabricated here); the server falls back to its catalog and conservative
// defaults, marking each model's source.
//
// Auth follows each protocol's request convention (Bearer for OpenAI-
// compatible, x-api-key + anthropic-version for Anthropic). A local endpoint
// that needs no key is fine: the key is sent only when non-empty.
package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// remoteModelListTimeout bounds one catalog fetch. Slash actions run
// synchronously on the REPL goroutine, so an explicit /models fetch must
// return promptly even when the endpoint hangs; callers may pass their own
// deadline via ctx.
const remoteModelListTimeout = 10 * time.Second

// RemoteModelProperties is the capability slice a model-list entry may carry.
// Every field is optional: zero/nil means the upstream published no such fact,
// never "the model cannot do it".
type RemoteModelProperties struct {
	// ContextWindow is the declared input/context limit in tokens.
	ContextWindow int
	// MaxOutputTokens is the declared per-response output limit in tokens.
	MaxOutputTokens int
	// InputModalities is the normalized input-modality set the upstream named
	// (text, image, video, audio, pdf). Nil means "not published".
	InputModalities []string
	// SupportsTools is the declared tool/function-calling support; nil is
	// "not published".
	SupportsTools *bool
	// SupportsReasoning is the declared reasoning/thinking support; nil is
	// "not published".
	SupportsReasoning *bool
	// ReasoningLevels is the raw published level vocabulary (for example
	// "low", "medium", "high"). modelcfg maps it onto the runtime's levels;
	// nil means "not published".
	ReasoningLevels []string
}

// RemoteModel is one entry of an upstream model catalog: the wire id plus the
// optional capability facts the entry published.
type RemoteModel struct {
	// ID is the wire model id /model accepts.
	ID string
	// DisplayName is the human label the entry carried, when it differs from
	// ID.
	DisplayName string
	// Properties is nil when the entry published no recognized capability
	// field.
	Properties *RemoteModelProperties
}

// FetchRemoteModels queries baseURL (with protocol selecting the URL shape and
// auth header convention) for its model catalog and returns the entries sorted
// by id and deduplicated. The second result reports the upstream's `has_more`:
// false means this is the complete catalog; true means the answer is one page
// and a caller that needs a complete lineup MUST NOT report an unseen id as
// "not served". protocol may be empty, a canonical value ("openai",
// "openai/resp_api", "anthropic"), or a raw alias — it is normalized first, and
// the Responses protocol shares the Chat Completions /models path. An empty
// apiKey sends no auth header (local gateways like Ollama need none).
func FetchRemoteModels(ctx context.Context, baseURL, protocol, apiKey string) ([]RemoteModel, bool, error) {
	if strings.TrimSpace(baseURL) == "" {
		return nil, false, fmt.Errorf("no base URL configured for model discovery")
	}
	canonical, err := NormalizeProtocol(protocol)
	if err != nil {
		return nil, false, err
	}
	base := strings.TrimRight(baseURL, "/")
	path, auth := "/models", func(req *http.Request, key string) {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	switch canonical {
	case ProtocolAnthropic:
		path = "/v1/models"
		auth = func(req *http.Request, key string) {
			req.Header.Set("x-api-key", key)
			req.Header.Set("anthropic-version", anthropicAPIVersion)
		}
	}

	ctx, cancel := context.WithTimeout(ctx, remoteModelListTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("Accept", "application/json")
	if apiKey != "" {
		auth(req, apiKey)
	}

	resp, err := (&http.Client{Timeout: remoteModelListTimeout}).Do(req)
	if err != nil {
		return nil, false, fmt.Errorf("model discovery request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, false, fmt.Errorf("model discovery read failed: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("model discovery: %s %s returned %d", req.Method, path, resp.StatusCode)
	}
	models, hasMore, err := parseRemoteModels(body)
	if err != nil {
		return nil, false, fmt.Errorf("model discovery: %w", err)
	}
	sort.Slice(models, func(i, j int) bool { return models[i].ID < models[j].ID })
	return models, hasMore, nil
}

// parseRemoteModels decodes one model-list body. The two document shapes in
// circulation are `{"data":[...]}` (OpenAI-compatible and Anthropic) and
// `{"models":[...]}` (Ollama's /api/tags). Each entry is decoded as a generic
// object so non-standard capability keys can be read without a schema per
// vendor; an unrecognized shape is an error (discovery must not report an empty
// success), while unrecognized per-entry fields are ignored. The second result
// is the envelope's `has_more`: true means the entries are one page, not the
// whole catalog.
func parseRemoteModels(body []byte) ([]RemoteModel, bool, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var envelope map[string]any
	if err := dec.Decode(&envelope); err != nil {
		return nil, false, fmt.Errorf("unexpected response shape: %w", err)
	}
	hasMore, _ := boolOf(envelope["has_more"])
	entries, ok := jsonList(envelope["data"])
	if !ok {
		entries, ok = jsonList(envelope["models"])
	}
	if !ok {
		return nil, false, fmt.Errorf("unexpected response shape: no data or models array")
	}
	seen := make(map[string]struct{}, len(entries))
	out := make([]RemoteModel, 0, len(entries))
	for _, raw := range entries {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		id := firstText(entry, "id", "model", "name")
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		model := RemoteModel{ID: id}
		if name := firstText(entry, "display_name", "name"); name != "" && name != id {
			model.DisplayName = name
		}
		model.Properties = remoteModelPropertiesOf(entry)
		out = append(out, model)
	}
	return out, hasMore, nil
}

// ResolveRemoteModel maps a model reference onto one discovered entry and
// reports how it matched: "id" or "display_name".
//
// The wire identity is the id: a selection, a document modelIds entry and the
// request body all carry the id /models answered. `display_name` is a human
// label the gateway publishes beside it (a real gateway serves the id
// `group/free` with the label `free`, issue #82), and `name` is only another
// spelling of the id at parse time (parseRemoteModels reads it as an id
// fallback, never as a separate label). A caller that holds only the label — an
// operator reading the upstream's own docs, a test harness configured with
// KEEL_AITEST_MODEL=free — resolves it here and MUST use the returned ID
// downstream.
//
// The order is exact id, case-insensitive id, then exact and case-insensitive
// display name. A reference that matches two entries of the same kind (several
// ids can share one label: 82 label groups repeat across the real 365-model
// catalog) is ErrRemoteModelAmbiguous rather than a guess.
func ResolveRemoteModel(models []RemoteModel, query string) (RemoteModel, string, error) {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return RemoteModel{}, "", ErrRemoteModelNotFound
	}
	idMatchers := []func(RemoteModel) bool{
		func(model RemoteModel) bool { return model.ID == trimmed },
		func(model RemoteModel) bool { return strings.EqualFold(model.ID, trimmed) },
	}
	for _, accept := range idMatchers {
		model, count := matchingRemoteModel(models, accept)
		switch count {
		case 1:
			return model, "id", nil
		case 0:
		default:
			return RemoteModel{}, "", fmt.Errorf("%w: %q names %d models by id", ErrRemoteModelAmbiguous, trimmed, count)
		}
	}
	nameMatchers := []func(RemoteModel) bool{
		func(model RemoteModel) bool { return model.DisplayName != "" && model.DisplayName == trimmed },
		func(model RemoteModel) bool {
			return model.DisplayName != "" && strings.EqualFold(model.DisplayName, trimmed)
		},
	}
	for _, accept := range nameMatchers {
		model, count := matchingRemoteModel(models, accept)
		switch count {
		case 1:
			return model, "display_name", nil
		case 0:
		default:
			return RemoteModel{}, "", fmt.Errorf("%w: %q names %d models by display name", ErrRemoteModelAmbiguous, trimmed, count)
		}
	}
	return RemoteModel{}, "", ErrRemoteModelNotFound
}

// ErrRemoteModelNotFound reports a reference the upstream catalog does not
// serve (neither by id nor by label).
var ErrRemoteModelNotFound = errors.New("no discovered model matches")

// ErrRemoteModelAmbiguous reports a reference that names more than one entry;
// the caller must ask for the id.
var ErrRemoteModelAmbiguous = errors.New("model reference is ambiguous")

// matchingRemoteModel counts the entries a predicate accepts, stopping at two
// (the caller only needs "zero, one, or many").
func matchingRemoteModel(models []RemoteModel, accept func(RemoteModel) bool) (RemoteModel, int) {
	var found RemoteModel
	count := 0
	for _, model := range models {
		if !accept(model) {
			continue
		}
		count++
		if count > 1 {
			return RemoteModel{}, count
		}
		found = model
	}
	return found, count
}

// remoteModelPropertiesOf reads the recognized capability fields out of one
// entry. Scope objects are the common containers gateways nest facts in;
// unknown keys and wrong value types are skipped so a vendor-specific addition
// can never fail discovery.
func remoteModelPropertiesOf(entry map[string]any) *RemoteModelProperties {
	scopes := capabilityScopes(entry)
	var props RemoteModelProperties
	props.ContextWindow = firstInt(scopes, "context_window", "contextWindow", "max_context_window",
		"max_context_tokens", "max_input_tokens", "maxInputTokens", "input_tokens")
	if props.ContextWindow == 0 {
		// OpenRouter's catalog shape names the window `context_length` on the
		// entry, with a provider-scoped twin at `top_provider.context_length`.
		// Both scopes are scanned, but only as a fallback: an explicit window
		// key above wins wherever it appears (a payload that publishes both must
		// not lose the narrower declaration to the catalog-wide one).
		props.ContextWindow = firstInt(scopes, "context_length")
	}
	props.MaxOutputTokens = firstInt(scopes, "max_output_tokens", "maxOutputTokens", "max_tokens",
		"maxTokens", "max_completion_tokens", "output_tokens")
	if ollama := ollamaContextLength(entry); ollama > props.ContextWindow {
		props.ContextWindow = ollama
	}

	props.InputModalities, _ = modalitiesOf(scopes)
	imageSupport, hasImage := firstBool(scopes, "supports_image", "supports_image_input", "supports_vision",
		"vision", "image_input", "images")
	if !hasImage {
		if v, nested := nestedSupported(scopes, "image_input", "vision", "images", "image"); nested {
			imageSupport, hasImage = v, true
		}
	}
	if hasImage {
		// A published boolean about images is also a published modality set: a
		// chat entry that does not list modalities still accepts text, so the
		// set starts from text and the boolean decides image.
		if props.InputModalities == nil {
			props.InputModalities = []string{"text"}
		}
		if imageSupport {
			props.InputModalities = appendModality(props.InputModalities, "image")
		} else {
			props.InputModalities = removeModality(props.InputModalities, "image")
		}
	}
	// The official Anthropic capability set names PDF input explicitly
	// (`capabilities.pdf_input`, the same {supported: bool} object as
	// image_input), so it joins the modality set exactly like the image
	// boolean: a published boolean is a published modality decision.
	pdfSupport, hasPDF := firstBool(scopes, "supports_pdf", "pdf_input", "pdfs")
	if !hasPDF {
		if v, nested := nestedSupported(scopes, "pdf_input", "pdfs"); nested {
			pdfSupport, hasPDF = v, true
		}
	}
	if hasPDF {
		if props.InputModalities == nil {
			props.InputModalities = []string{"text"}
		}
		if pdfSupport {
			props.InputModalities = appendModality(props.InputModalities, "pdf")
		} else {
			props.InputModalities = removeModality(props.InputModalities, "pdf")
		}
	}
	// Tool support is published under several spellings, from the narrow
	// `supports_tool_calling` (a client-tool declaration) down to the broad
	// `tool_call` / `tools` names. Precedence is by spelling across EVERY
	// capability scope, not by scope: a container's narrower claim MUST beat
	// the entry's broader one (issue #82 review P2-3). The tiers are:
	// supports_* first, the common `tool_calling`/`tool_use` aliases second,
	// and `tool_call`/`tools` last.
	//
	// `tool_use` is NOT an official Anthropic capability key: the official
	// ModelCapabilities set is batch, citations, code_execution,
	// context_management, effort, image_input, pdf_input, server_tools,
	// structured_outputs and thinking, and client tool support is not published
	// on /v1/models at all. The key stays here only as a third-party gateway
	// alias; an official Anthropic answer therefore leaves SupportsTools nil and
	// the catalog/heuristic layers supply the fact.
	if v, ok := firstToolSupport(scopes); ok {
		props.SupportsTools = &v
	} else if v, ok := supportedParameter(scopes, "tools", "tool_choice", "function_calling"); ok {
		props.SupportsTools = &v
	}
	reasoningBool, hasReasoning := firstBool(scopes, "supports_reasoning", "supports_thinking",
		"reasoning", "thinking", "reasoning_supported")
	if !hasReasoning {
		if v, nested := nestedSupported(scopes, "reasoning", "thinking"); nested {
			reasoningBool, hasReasoning = v, true
		}
	}
	if !hasReasoning {
		if v, ok := supportedParameter(scopes, "reasoning", "reasoning_effort", "thinking"); ok {
			reasoningBool, hasReasoning = v, true
		}
	}
	levels := firstStrings(scopes, "reasoning_levels", "reasoningLevels", "reasoning_efforts",
		"reasoning_effort_levels", "efforts", "levels")
	if len(levels) == 0 {
		levels = nestedLevels(scopes)
	}
	if len(levels) > 0 {
		props.ReasoningLevels = levels
		reasoningBool, hasReasoning = true, true
	}
	if hasReasoning {
		props.SupportsReasoning = &reasoningBool
	}
	if props.ContextWindow == 0 && props.MaxOutputTokens == 0 && len(props.InputModalities) == 0 &&
		props.SupportsTools == nil && props.SupportsReasoning == nil && len(props.ReasoningLevels) == 0 {
		return nil
	}
	return &props
}

// capabilityScopes returns the objects a capability field may live on, in a
// deterministic order (the entry itself first, then its known containers). The
// same field name in a container overrides the entry-level spelling only when
// the entry does not carry it, because first-wins lookups scan this order.
func capabilityScopes(entry map[string]any) []map[string]any {
	out := []map[string]any{entry}
	for _, key := range []string{"capabilities", "limits", "properties", "details", "model_info",
		"architecture", "top_provider", "meta", "metadata"} {
		if scope, ok := entry[key].(map[string]any); ok {
			out = append(out, scope)
		}
	}
	return out
}

// ollamaContextLength reads Ollama's architecture-scoped context length
// (`llama.context_length`). When several architectures are listed, the one the
// entry's details.family names wins; otherwise the lexicographically first key
// is used so the answer is deterministic.
func ollamaContextLength(entry map[string]any) int {
	if details, ok := entry["details"].(map[string]any); ok {
		if value, ok := intOf(details["context_length"]); ok && value > 0 {
			return value
		}
	}
	info, ok := entry["model_info"].(map[string]any)
	if !ok {
		return 0
	}
	keys := make([]string, 0, len(info))
	for key := range info {
		if key == "context_length" || strings.HasSuffix(key, ".context_length") {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return 0
	}
	sort.Strings(keys)
	if family := firstTextIn(entry, "details", "family"); family != "" {
		for _, key := range keys {
			if key == family+".context_length" {
				if value, ok := intOf(info[key]); ok && value > 0 {
					return value
				}
			}
		}
	}
	for _, key := range keys {
		if value, ok := intOf(info[key]); ok && value > 0 {
			return value
		}
	}
	return 0
}

// modalitiesOf collects a declared input-modality list. Two wire shapes are in
// circulation (issue #82): a flat array (`modalities: ["text","image"]`,
// `input_modalities: [...]`) and the gateway object
// `modalities: {input: [...], output: [...]}`. Both are read; only the input
// key of the object form is a fact this parser records (output modalities are
// not a probe field today), and an unknown key inside the object is ignored.
func modalitiesOf(scopes []map[string]any) ([]string, bool) {
	var out []string
	declared := false
	for _, scope := range scopes {
		for _, key := range []string{"input_modalities", "modalities", "supported_modalities"} {
			if list, ok := jsonList(scope[key]); ok {
				declared = true
				out = appendModalityList(out, list)
				continue
			}
			nested, ok := scope[key].(map[string]any)
			if !ok {
				continue
			}
			for _, nestedKey := range []string{"input", "input_modalities"} {
				if list, ok := jsonList(nested[nestedKey]); ok {
					declared = true
					out = appendModalityList(out, list)
				}
			}
		}
	}
	return out, declared
}

// appendModalityList normalizes and merges one declared string list.
func appendModalityList(out []string, list []any) []string {
	for _, raw := range list {
		text, ok := raw.(string)
		if !ok {
			continue
		}
		out = appendModality(out, normalizeModality(text))
	}
	return out
}

// nestedLevels reads a level list from a nested reasoning/thinking object
// (`reasoning: {levels: [...]}`, `thinking: {efforts: [...]}`).
func nestedLevels(scopes []map[string]any) []string {
	for _, scope := range scopes {
		for _, key := range []string{"reasoning", "thinking"} {
			nested, ok := scope[key].(map[string]any)
			if !ok {
				continue
			}
			if levels := firstStrings([]map[string]any{nested}, "levels", "efforts", "reasoning_levels"); len(levels) > 0 {
				return levels
			}
		}
	}
	return nil
}

func firstText(entry map[string]any, keys ...string) string {
	for _, key := range keys {
		if text, ok := entry[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	return ""
}

func firstTextIn(entry map[string]any, scopeKey, key string) string {
	scope, ok := entry[scopeKey].(map[string]any)
	if !ok {
		return ""
	}
	return firstText(scope, key)
}

func firstInt(scopes []map[string]any, keys ...string) int {
	for _, scope := range scopes {
		for _, key := range keys {
			if value, ok := intOf(scope[key]); ok && value > 0 {
				return value
			}
		}
	}
	return 0
}

func firstBool(scopes []map[string]any, keys ...string) (bool, bool) {
	for _, scope := range scopes {
		for _, key := range keys {
			if value, ok := boolOf(scope[key]); ok {
				return value, true
			}
		}
	}
	return false, false
}

// firstToolSupport resolves tool support by spelling tier, across every
// capability scope: supports_tools/supports_tool_calling/supports_tool_use,
// then tool_calling/tool_use/function_calling, then tool_call/tools. Each key
// accepts a boolean or a {supported: bool} object. Scanning a tier across all
// scopes before the next tier is what makes a narrow container claim
// (capabilities.supports_tool_calling:false) beat a broad entry claim
// (tool_call:true); scanning scope by scope would let the entry's broad key win
// first.
func firstToolSupport(scopes []map[string]any) (bool, bool) {
	tiers := [][]string{
		{"supports_tools", "supports_tool_calling", "supports_tool_use"},
		{"tool_calling", "tool_use", "function_calling"},
		{"tool_call", "tools"},
	}
	for _, keys := range tiers {
		for _, scope := range scopes {
			for _, key := range keys {
				if value, ok := boolOf(scope[key]); ok {
					return value, true
				}
				if nested, ok := scope[key].(map[string]any); ok {
					if value, ok := boolOf(nested["supported"]); ok {
						return value, true
					}
				}
			}
		}
	}
	return false, false
}

func firstStrings(scopes []map[string]any, keys ...string) []string {
	for _, scope := range scopes {
		for _, key := range keys {
			list, ok := jsonList(scope[key])
			if !ok {
				continue
			}
			values := make([]string, 0, len(list))
			for _, raw := range list {
				if text, ok := raw.(string); ok && strings.TrimSpace(text) != "" {
					values = append(values, strings.TrimSpace(text))
				}
			}
			if len(values) > 0 {
				return values
			}
		}
	}
	return nil
}

// nestedSupported reads a capability object that states support explicitly
// (`image_input: {supported: true}`, `tools: {supported: false}`).
func nestedSupported(scopes []map[string]any, keys ...string) (bool, bool) {
	for _, scope := range scopes {
		for _, key := range keys {
			nested, ok := scope[key].(map[string]any)
			if !ok {
				continue
			}
			if value, ok := boolOf(nested["supported"]); ok {
				return value, true
			}
		}
	}
	return false, false
}

// supportedParameter reads a declared supported-parameter list (OpenRouter's
// `supported_parameters`), where the presence of one of the names means the
// capability is supported. An empty list is a declaration of no support.
func supportedParameter(scopes []map[string]any, names ...string) (bool, bool) {
	for _, scope := range scopes {
		list, ok := jsonList(scope["supported_parameters"])
		if !ok {
			continue
		}
		for _, raw := range list {
			text, ok := raw.(string)
			if !ok {
				continue
			}
			for _, name := range names {
				if strings.EqualFold(strings.TrimSpace(text), name) {
					return true, true
				}
			}
		}
		return false, true
	}
	return false, false
}

// jsonList accepts an array value (and a one-element capability set expressed
// as an array of strings, which the same helper cannot distinguish).
func jsonList(value any) ([]any, bool) {
	list, ok := value.([]any)
	return list, ok
}

func intOf(value any) (int, bool) {
	switch v := value.(type) {
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return int(i), true
		}
		if f, err := v.Float64(); err == nil && f == float64(int(f)) {
			return int(f), true
		}
	case float64:
		if v == float64(int(v)) {
			return int(v), true
		}
	case int:
		return v, true
	case int64:
		return int(v), true
	case string:
		number := json.Number(strings.TrimSpace(v))
		if i, err := number.Int64(); err == nil {
			return int(i), true
		}
	}
	return 0, false
}

func boolOf(value any) (bool, bool) {
	switch v := value.(type) {
	case bool:
		return v, true
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "true", "yes", "1":
			return true, true
		case "false", "no", "0":
			return false, true
		}
	case json.Number:
		if v.String() == "1" {
			return true, true
		}
		if v.String() == "0" {
			return false, true
		}
	}
	return false, false
}

// normalizeModality maps vendor spellings onto the modelcfg InputModalities
// vocabulary; an unrecognized token is returned unchanged so it is simply not
// treated as one of the known modalities.
func normalizeModality(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "text", "input_text":
		return "text"
	case "image", "images", "vision", "image_url":
		return "image"
	case "audio", "input_audio":
		return "audio"
	case "video":
		return "video"
	case "pdf", "file", "files", "document", "documents":
		return "pdf"
	default:
		return ""
	}
}

func appendModality(values []string, value string) []string {
	if value == "" {
		return values
	}
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	order := []string{"text", "image", "audio", "video", "pdf"}
	out := append(append([]string{}, values...), value)
	sort.Slice(out, func(i, j int) bool { return modalityRank(out[i], order) < modalityRank(out[j], order) })
	return out
}

func removeModality(values []string, drop string) []string {
	out := values[:0]
	for _, value := range values {
		if value != drop {
			out = append(out, value)
		}
	}
	return out
}

func modalityRank(value string, order []string) int {
	for i, candidate := range order {
		if candidate == value {
			return i
		}
	}
	return len(order)
}
