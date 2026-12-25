package provider

// Online model discovery tests (issue #76): the capability fields mainstream
// gateways publish on /models must be read when present, and their absence must
// never fail discovery or invent a fact.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// serveModels answers one GET with the given body, and records the path/auth it saw.
func serveModels(t *testing.T, body string) (*httptest.Server, *[]string) {
	t.Helper()
	seen := make([]string, 0, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization")+" "+r.Header.Get("x-api-key"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return server, &seen
}

func TestFetchRemoteModelsReadsOpenAIExtensions(t *testing.T) {
	server, seen := serveModels(t, `{
	  "data": [
	    {"id": "gpt-large", "display_name": "GPT Large",
	     "context_window": 200000, "max_output_tokens": 16384,
	     "capabilities": {"tools": true, "vision": true},
	     "supports_reasoning": true, "reasoning_levels": ["low", "medium", "high"]},
	    {"id": "plain-model"},
	    {"id": "plain-model"},
	    {"id": "odd-vendor-model", "context_window": "not-a-number", "capabilities": "no", "brand_new_field": {"x": 1}}
	  ]
	}`)
	models, _, err := FetchRemoteModels(context.Background(), server.URL+"/v1", ProtocolOpenAI, "sk-test")
	if err != nil {
		t.Fatalf("FetchRemoteModels: %v", err)
	}
	if len(models) != 3 {
		t.Fatalf("models = %d (%+v), want 3 (one duplicate dropped)", len(models), models)
	}
	if *seen != nil && len(*seen) != 1 {
		t.Fatalf("requests = %v, want one", *seen)
	}
	byID := map[string]RemoteModel{}
	for _, model := range models {
		byID[model.ID] = model
	}
	large := byID["gpt-large"]
	if large.DisplayName != "GPT Large" {
		t.Fatalf("displayName = %q", large.DisplayName)
	}
	if large.Properties == nil {
		t.Fatal("an entry with capability fields must carry properties")
	}
	if large.Properties.ContextWindow != 200000 || large.Properties.MaxOutputTokens != 16384 {
		t.Fatalf("limits = %+v", large.Properties)
	}
	if large.Properties.SupportsTools == nil || !*large.Properties.SupportsTools {
		t.Fatalf("tools = %v, want published true", large.Properties.SupportsTools)
	}
	if len(large.Properties.InputModalities) != 2 ||
		large.Properties.InputModalities[0] != "text" || large.Properties.InputModalities[1] != "image" {
		t.Fatalf("modalities = %v", large.Properties.InputModalities)
	}
	if large.Properties.SupportsReasoning == nil || !*large.Properties.SupportsReasoning {
		t.Fatalf("reasoning = %v", large.Properties.SupportsReasoning)
	}
	if got := strings.Join(large.Properties.ReasoningLevels, ","); got != "low,medium,high" {
		t.Fatalf("reasoning levels = %q", got)
	}
	plain := byID["plain-model"]
	if plain.Properties != nil {
		t.Fatalf("an entry with no extension fields must carry no properties, got %+v", plain.Properties)
	}
	odd := byID["odd-vendor-model"]
	if odd.Properties != nil {
		t.Fatalf("unrecognized values must not become facts: %+v", odd.Properties)
	}
}

func TestFetchRemoteModelsReadsAnthropicOfficialFields(t *testing.T) {
	// The real GET /v1/models shape: a ModelInfo with a ModelCapabilities
	// object whose keys are fixed (batch, citations, code_execution,
	// context_management, effort, image_input, pdf_input, server_tools,
	// structured_outputs, thinking — anthropic-sdk-python
	// model_capabilities.py). There is NO `tool_use`: client tool support is
	// not published on this endpoint, so SupportsTools must stay nil here and
	// the merge layer fills it (issue #82 review, P1-2).
	server, _ := serveModels(t, `{
	  "data": [
	    {"type": "model", "id": "claude-sonnet-5", "display_name": "Claude Sonnet 5",
	     "created_at": "2026-01-01T00:00:00Z",
	     "max_input_tokens": 200000, "max_tokens": 64000,
	     "capabilities": {
	       "batch": {"supported": true},
	       "citations": {"supported": true},
	       "code_execution": {"supported": true},
	       "context_management": {"supported": true},
	       "effort": {"supported": true},
	       "image_input": {"supported": true},
	       "pdf_input": {"supported": true},
	       "server_tools": {"supported": true},
	       "structured_outputs": {"supported": true},
	       "thinking": {"supported": true}
	     }},
	    {"type": "model", "id": "claude-text-only", "display_name": "Claude Text Only",
	     "max_input_tokens": 100000, "max_tokens": 8192,
	     "capabilities": {"image_input": {"supported": false},
	                      "pdf_input": {"supported": false},
	                      "thinking": {"supported": false}}}
	  ],
	  "has_more": false, "first_id": "claude-sonnet-5", "last_id": "claude-text-only"
	}`)
	models, _, err := FetchRemoteModels(context.Background(), server.URL, ProtocolAnthropic, "anthropic-key")
	if err != nil {
		t.Fatalf("FetchRemoteModels: %v", err)
	}
	if len(models) != 2 {
		t.Fatalf("models = %+v", models)
	}
	byID := map[string]RemoteModel{}
	for _, model := range models {
		byID[model.ID] = model
	}
	large := byID["claude-sonnet-5"]
	if large.DisplayName != "Claude Sonnet 5" {
		t.Fatalf("displayName = %q", large.DisplayName)
	}
	if large.Properties == nil {
		t.Fatal("anthropic official fields must be read")
	}
	if large.Properties.ContextWindow != 200000 || large.Properties.MaxOutputTokens != 64000 {
		t.Fatalf("limits = %+v", large.Properties)
	}
	if got := strings.Join(large.Properties.InputModalities, ","); got != "text,image,pdf" {
		t.Fatalf("modalities = %q, want text,image,pdf (image_input + pdf_input)", got)
	}
	// The official capability set publishes no client-tool fact.
	if large.Properties.SupportsTools != nil {
		t.Fatalf("an official Anthropic payload must leave tool support unpublished, got %v", *large.Properties.SupportsTools)
	}
	if large.Properties.SupportsReasoning == nil || !*large.Properties.SupportsReasoning {
		t.Fatalf("thinking must map onto supportsReasoning, got %+v", large.Properties.SupportsReasoning)
	}
	small := byID["claude-text-only"]
	if small.Properties == nil {
		t.Fatal("claude-text-only must carry limits")
	}
	if small.Properties.ContextWindow != 100000 || small.Properties.MaxOutputTokens != 8192 {
		t.Fatalf("limits = %+v", small.Properties)
	}
	if got := strings.Join(small.Properties.InputModalities, ","); got != "text" {
		t.Fatalf("explicit image_input:false + pdf_input:false must be text-only, got %q", got)
	}
	if small.Properties.SupportsReasoning == nil || *small.Properties.SupportsReasoning {
		t.Fatalf("thinking:false must be a published false, got %+v", small.Properties.SupportsReasoning)
	}
	if small.Properties.SupportsTools != nil {
		t.Fatalf("tools stay unpublished on the second entry too, got %v", *small.Properties.SupportsTools)
	}
}

// TestFetchRemoteModelsReadsToolUseAsATwoPartyAlias pins the compatibility
// reading: `tool_use` is not an official Anthropic capability key, but
// third-party gateways that mimic the Anthropic shape publish it, so a
// payload that carries it still resolves tool support.
func TestFetchRemoteModelsReadsToolUseAsAThirdPartyAlias(t *testing.T) {
	server, _ := serveModels(t, `{
	  "data": [
	    {"id": "gateway-nested", "capabilities": {"tool_use": {"supported": true}}},
	    {"id": "gateway-boolean", "tool_use": true}
	  ]
	}`)
	models, _, err := FetchRemoteModels(context.Background(), server.URL, ProtocolAnthropic, "k")
	if err != nil {
		t.Fatalf("FetchRemoteModels: %v", err)
	}
	byID := map[string]RemoteModel{}
	for _, model := range models {
		byID[model.ID] = model
	}
	if props := byID["gateway-nested"].Properties; props == nil || props.SupportsTools == nil || !*props.SupportsTools {
		t.Fatalf("nested tool_use alias = %+v", props)
	}
	if props := byID["gateway-boolean"].Properties; props == nil || props.SupportsTools == nil || !*props.SupportsTools {
		t.Fatalf("boolean tool_use alias = %+v", props)
	}
}

func TestFetchRemoteModelsReadsOpenRouterCatalogShape(t *testing.T) {
	// The recorded shape of a real GET /api/v1/models entry (three entries,
	// verbatim from the public catalog): the window is `context_length` (with
	// the provider-scoped `top_provider.context_length`), output is
	// `top_provider.max_completion_tokens`, modalities live under
	// `architecture.input_modalities` (where `file` normalizes to pdf), and tool
	// support is the `supported_parameters` list. Before the fix the window was
	// dropped and a 1M model fell back to 128K.
	body, err := os.ReadFile(filepath.Join("..", "..", "testdata", "provider-fixtures", "models", "openrouter-models.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	server := serveRawModels(t, body)
	models, _, err := FetchRemoteModels(context.Background(), server.URL+"/api/v1", ProtocolOpenAI, "")
	if err != nil {
		t.Fatalf("FetchRemoteModels: %v", err)
	}
	if len(models) != 3 {
		t.Fatalf("models = %+v", models)
	}
	byID := map[string]RemoteModel{}
	for _, model := range models {
		byID[model.ID] = model
	}
	claude := byID["anthropic/claude-fable-5.2"]
	if claude.Properties == nil {
		t.Fatal("an OpenRouter entry publishes capability fields")
	}
	if claude.Properties.ContextWindow != 1000000 {
		t.Fatalf("contextWindow = %d, want the catalog's 1000000 (context_length)", claude.Properties.ContextWindow)
	}
	if claude.Properties.MaxOutputTokens != 128000 {
		t.Fatalf("maxOutputTokens = %d, want top_provider.max_completion_tokens", claude.Properties.MaxOutputTokens)
	}
	if got := strings.Join(claude.Properties.InputModalities, ","); got != "text,image,pdf" {
		t.Fatalf("modalities = %q, want text,image,pdf (architecture.input_modalities, file→pdf)", got)
	}
	if claude.Properties.SupportsTools == nil || !*claude.Properties.SupportsTools {
		t.Fatalf("supported_parameters must declare tools: %+v", claude.Properties.SupportsTools)
	}
	if claude.Properties.SupportsReasoning == nil || !*claude.Properties.SupportsReasoning {
		t.Fatalf("supported_parameters must declare reasoning: %+v", claude.Properties.SupportsReasoning)
	}
	// A 1M-context entry whose modality list carries every input, including the
	// `file` spelling: the full set survives the object/array normalization.
	ember := byID["meta/muse-ember-1.1:free"]
	if ember.Properties == nil || ember.Properties.ContextWindow != 1048576 {
		t.Fatalf("muse-ember limits = %+v", ember.Properties)
	}
	if got := strings.Join(ember.Properties.InputModalities, ","); got != "text,image,audio,video,pdf" {
		t.Fatalf("muse-ember modalities = %q", got)
	}
	if ember.Properties.MaxOutputTokens != 524288 {
		t.Fatalf("muse-ember maxOutputTokens = %d", ember.Properties.MaxOutputTokens)
	}
	// A text+image-output entry still reports its input set and output cap.
	imageOut := byID["google/gemini-nano-banana-3"]
	if imageOut.Properties == nil || imageOut.Properties.ContextWindow != 131072 ||
		imageOut.Properties.MaxOutputTokens != 65536 {
		t.Fatalf("gemini limits = %+v", imageOut.Properties)
	}
	if got := strings.Join(imageOut.Properties.InputModalities, ","); got != "text,image" {
		t.Fatalf("gemini modalities = %q", got)
	}
}

func TestFetchRemoteModelsPrefersExplicitWindowOverContextLength(t *testing.T) {
	server, _ := serveModels(t, `{
	  "data": [
	    {"id": "both-entry-keys", "context_length": 1000000, "context_window": 200000},
	    {"id": "narrow-in-container", "context_length": 1000000, "limits": {"max_input_tokens": 262144}},
	    {"id": "top-provider-only", "top_provider": {"context_length": 65536}}
	  ]
	}`)
	models, _, err := FetchRemoteModels(context.Background(), server.URL+"/v1", ProtocolOpenAI, "")
	if err != nil {
		t.Fatalf("FetchRemoteModels: %v", err)
	}
	byID := map[string]RemoteModel{}
	for _, model := range models {
		byID[model.ID] = model
	}
	if got := byID["both-entry-keys"].Properties.ContextWindow; got != 200000 {
		t.Fatalf("explicit context_window must win over context_length, got %d", got)
	}
	if got := byID["narrow-in-container"].Properties.ContextWindow; got != 262144 {
		t.Fatalf("an explicit max_input_tokens anywhere must win over context_length, got %d", got)
	}
	if got := byID["top-provider-only"].Properties.ContextWindow; got != 65536 {
		t.Fatalf("top_provider.context_length must fill the gap, got %d", got)
	}
}

func TestFetchRemoteModelsReadsOllamaDetails(t *testing.T) {
	server, _ := serveModels(t, `{
	  "data": [
	    {"id": "llama3.2", "details": {"family": "llama", "parameter_size": "3.2B", "context_length": 131072},
	     "model_info": {"general.architecture": "llama", "llama.context_length": 131072}}
	  ]
	}`)
	models, _, err := FetchRemoteModels(context.Background(), server.URL+"/v1", ProtocolOpenAI, "")
	if err != nil {
		t.Fatalf("FetchRemoteModels: %v", err)
	}
	if len(models) != 1 || models[0].ID != "llama3.2" {
		t.Fatalf("models = %+v", models)
	}
	props := models[0].Properties
	if props == nil || props.ContextWindow != 131072 {
		t.Fatalf("ollama context_length = %+v, want 131072", props)
	}
	// Ollama publishes no tools/vision/reasoning fact here: those stay nil.
	if props.SupportsTools != nil || props.SupportsReasoning != nil || props.InputModalities != nil {
		t.Fatalf("absent ollama facts must stay absent: %+v", props)
	}
}

func TestFetchRemoteModelsReadsOllamaModelsArray(t *testing.T) {
	// /api/tags-style body: the entries live under "models".
	server, _ := serveModels(t, `{
	  "models": [
	    {"name": "qwen3:8b", "model": "qwen3:8b",
	     "details": {"family": "qwen3"}, "model_info": {"qwen3.context_length": 32768}}
	  ]
	}`)
	models, _, err := FetchRemoteModels(context.Background(), server.URL+"/v1", ProtocolOpenAI, "")
	if err != nil {
		t.Fatalf("FetchRemoteModels: %v", err)
	}
	if len(models) != 1 || models[0].ID != "qwen3:8b" {
		t.Fatalf("models = %+v", models)
	}
	if models[0].Properties == nil || models[0].Properties.ContextWindow != 32768 {
		t.Fatalf("properties = %+v", models[0].Properties)
	}
}

func TestFetchRemoteModelsIgnoresUnknownEntries(t *testing.T) {
	// The contract: an unrecognized field is ignored, not an error.
	server, _ := serveModels(t, `{
	  "data": [
	    {"id": "plain"},
	    {"no_id": true},
	    "not-an-object"
	  ],
	  "vendor_extension": {"format_version": 2}
	}`)
	models, _, err := FetchRemoteModels(context.Background(), server.URL+"/v1", ProtocolOpenAI, "")
	if err != nil {
		t.Fatalf("unrecognized fields must not fail discovery: %v", err)
	}
	if len(models) != 1 || models[0].ID != "plain" || models[0].Properties != nil {
		t.Fatalf("models = %+v", models)
	}
}

func TestFetchRemoteModelsRejectsUnrecognizedShape(t *testing.T) {
	server, _ := serveModels(t, `{"unexpected": true}`)
	if _, _, err := FetchRemoteModels(context.Background(), server.URL+"/v1", ProtocolOpenAI, ""); err == nil {
		t.Fatal("a body with no model array must be an error, not an empty success")
	}
}

func TestFetchRemoteModelsReadsOpenRouterSupportedParameters(t *testing.T) {
	server, _ := serveModels(t, `{
	  "data": [
	    {"id": "or-model", "supported_parameters": ["tools", "tool_choice", "reasoning"]}
	  ]
	}`)
	models, _, err := FetchRemoteModels(context.Background(), server.URL+"/v1", ProtocolOpenAI, "")
	if err != nil {
		t.Fatalf("FetchRemoteModels: %v", err)
	}
	if len(models) != 1 {
		t.Fatalf("models = %+v", models)
	}
	props := models[0].Properties
	if props == nil || props.SupportsTools == nil || !*props.SupportsTools {
		t.Fatalf("supported_parameters must declare tool support: %+v", props)
	}
	if props.SupportsReasoning == nil || !*props.SupportsReasoning {
		t.Fatalf("supported_parameters must declare reasoning support: %+v", props)
	}
}

// ---- real-payload gaps (issue #82) -----------------------------------------
//
// A real Magpie gateway's GET /v1/models exposed three shapes the issue #76
// parser missed: modalities as an object ({input,output}), the boolean
// `tool_call` key, and a display_name that differs from the id (`group/free`
// answers label `free`). These tests replay the recorded 365-entry fixture
// (testdata/provider-fixtures/models/magpie-models.json) so the real shape is
// pinned without a network or a credential.

// loadMagpieModels decodes the recorded fixture into the envelope the parser
// accepts (the fixture is the upstream body verbatim: entry capability fields
// are exactly what the gateway publishes).
func loadMagpieModels(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("..", "..", "testdata", "provider-fixtures", "models", "magpie-models.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	return body
}

// serveRawModels answers one GET with a recorded body.
func serveRawModels(t *testing.T, body []byte) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	t.Cleanup(server.Close)
	return server
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func TestParseRemoteModelsReadsMagpieFixture(t *testing.T) {
	body := loadMagpieModels(t)
	models, hasMore, err := parseRemoteModels(body)
	if err != nil {
		t.Fatalf("parseRemoteModels: %v", err)
	}
	if hasMore {
		t.Fatal("the recorded Magpie catalog declares no further page (has_more absent/false)")
	}
	if len(models) != 365 {
		t.Fatalf("models = %d, want the 365 recorded entries", len(models))
	}
	byID := make(map[string]RemoteModel, len(models))
	for _, model := range models {
		byID[model.ID] = model
	}

	// group/free is the issue's anchor: id `group/free`, label `free`, an object
	// modalities declaration (text+image in, text out), tool_call true,
	// reasoning true with only the high level.
	free, ok := byID["group/free"]
	if !ok {
		t.Fatalf("group/free missing from %d parsed entries", len(models))
	}
	if free.DisplayName != "free" {
		t.Fatalf("group/free displayName = %q, want free", free.DisplayName)
	}
	props := free.Properties
	if props == nil {
		t.Fatal("group/free must carry properties")
	}
	if props.ContextWindow != 983040 || props.MaxOutputTokens != 65536 {
		t.Fatalf("limits = %d/%d, want 983040/65536", props.ContextWindow, props.MaxOutputTokens)
	}
	if got := strings.Join(props.InputModalities, ","); got != "text,image" {
		t.Fatalf("modalities = %q, want text,image (object form {input:[…]})", got)
	}
	if props.SupportsTools == nil || !*props.SupportsTools {
		t.Fatalf("tool_call:true must declare tool support, got %v", props.SupportsTools)
	}
	if props.SupportsReasoning == nil || !*props.SupportsReasoning {
		t.Fatalf("reasoning:true must declare reasoning support, got %v", props.SupportsReasoning)
	}
	if got := strings.Join(props.ReasoningLevels, ","); got != "high" {
		t.Fatalf("reasoning levels = %q, want high", got)
	}

	// 294 entries declare image input through the object form; before issue #82
	// they all fell back to text-only.
	imageCount := 0
	for _, model := range models {
		if model.Properties != nil && containsString(model.Properties.InputModalities, "image") {
			imageCount++
		}
	}
	if imageCount != 294 {
		t.Fatalf("image-input models = %d, want the fixture's 294", imageCount)
	}

	// 365/365 publish tool_call: true; every one must report tool support.
	toolCount := 0
	for _, model := range models {
		if model.Properties != nil && model.Properties.SupportsTools != nil && *model.Properties.SupportsTools {
			toolCount++
		}
	}
	if toolCount != 365 {
		t.Fatalf("tool-declaring models = %d, want 365", toolCount)
	}

	// Every entry that publishes modalities as an object parsed its input list
	// (177 entries carry only the `input` key; unknown keys are ignored).
	for _, model := range models {
		if model.Properties == nil || model.Properties.InputModalities == nil {
			continue
		}
		if len(model.Properties.InputModalities) == 0 {
			t.Fatalf("%s parsed an object modalities declaration as an empty set", model.ID)
		}
	}
}

func TestFetchRemoteModelsReadsModalityObjectForm(t *testing.T) {
	// The object form and the flat array form are both declarations, and the
	// unknown `output` key (plus any vendor key) is ignored.
	server, _ := serveModels(t, `{
	  "data": [
	    {"id": "object-model", "modalities": {"input": ["text", "image"], "output": ["text"]}},
	    {"id": "array-model", "modalities": ["text", "image", "audio"]},
	    {"id": "input-key-only", "modalities": {"input": ["text", "pdf"]}},
	    {"id": "output-only", "modalities": {"output": ["image"]}}
	  ]
	}`)
	models, _, err := FetchRemoteModels(context.Background(), server.URL+"/v1", ProtocolOpenAI, "")
	if err != nil {
		t.Fatalf("FetchRemoteModels: %v", err)
	}
	byID := map[string]RemoteModel{}
	for _, model := range models {
		byID[model.ID] = model
	}
	object := byID["object-model"].Properties
	if object == nil || strings.Join(object.InputModalities, ",") != "text,image" {
		t.Fatalf("object form = %+v", object)
	}
	// The parser normalizes to the canonical order text,image,audio,…
	array := byID["array-model"].Properties
	if array == nil || strings.Join(array.InputModalities, ",") != "text,image,audio" {
		t.Fatalf("array form = %+v", array)
	}
	inputOnly := byID["input-key-only"].Properties
	if inputOnly == nil || strings.Join(inputOnly.InputModalities, ",") != "text,pdf" {
		t.Fatalf("input-only object = %+v", inputOnly)
	}
	// An object that names only output declares no input modality; the row
	// stays "not published" rather than gaining a fabricated text modality.
	if outputOnly := byID["output-only"].Properties; outputOnly != nil && outputOnly.InputModalities != nil {
		t.Fatalf("output-only object must not declare input modalities: %+v", outputOnly)
	}
}

func TestFetchRemoteModelsReadsToolCallBoolean(t *testing.T) {
	// tool_call is the boolean a real gateway publishes; without any
	// supported_parameters it must still declare tool support. An explicit
	// false is a published fact too.
	server, _ := serveModels(t, `{
	  "data": [
	    {"id": "tool-call-true", "tool_call": true},
	    {"id": "tool-call-false", "tool_call": false},
	    {"id": "explicit-narrower", "tool_call": true, "supports_tool_calling": false}
	  ]
	}`)
	models, _, err := FetchRemoteModels(context.Background(), server.URL+"/v1", ProtocolOpenAI, "")
	if err != nil {
		t.Fatalf("FetchRemoteModels: %v", err)
	}
	byID := map[string]RemoteModel{}
	for _, model := range models {
		byID[model.ID] = model
	}
	tr := byID["tool-call-true"].Properties
	if tr == nil || tr.SupportsTools == nil || !*tr.SupportsTools {
		t.Fatalf("tool_call:true = %+v", tr)
	}
	fa := byID["tool-call-false"].Properties
	if fa == nil || fa.SupportsTools == nil || *fa.SupportsTools {
		t.Fatalf("tool_call:false must be a published false: %+v", fa)
	}
	// supports_tool_calling is the narrower claim and wins over tool_call.
	explicit := byID["explicit-narrower"].Properties
	if explicit == nil || explicit.SupportsTools == nil || *explicit.SupportsTools {
		t.Fatalf("supports_tool_calling:false must win over tool_call:true: %+v", explicit)
	}
}

func TestFetchRemoteModelsToolSpellingWinsAcrossScopes(t *testing.T) {
	// A capability container's narrow spelling beats the entry's broad one:
	// capabilities.supports_tool_calling:false must win over tool_call:true.
	// The old scope-by-scope scan returned the entry's tool_call first.
	server, _ := serveModels(t, `{
	  "data": [
	    {"id": "container-narrow", "tool_call": true,
	     "capabilities": {"supports_tool_calling": false}},
	    {"id": "container-narrow-alias", "tool_call": true,
	     "capabilities": {"tool_use": {"supported": false}}},
	    {"id": "entry-narrow-container-broad",
	     "supports_tool_calling": false, "capabilities": {"tool_call": true}},
	    {"id": "only-broad", "tool_call": true}
	  ]
	}`)
	models, _, err := FetchRemoteModels(context.Background(), server.URL+"/v1", ProtocolOpenAI, "")
	if err != nil {
		t.Fatalf("FetchRemoteModels: %v", err)
	}
	byID := map[string]RemoteModel{}
	for _, model := range models {
		byID[model.ID] = model
	}
	for _, id := range []string{"container-narrow", "container-narrow-alias", "entry-narrow-container-broad"} {
		props := byID[id].Properties
		if props == nil || props.SupportsTools == nil || *props.SupportsTools {
			t.Fatalf("%s: a narrower false in any scope must beat a broader true: %+v", id, props)
		}
	}
	if props := byID["only-broad"].Properties; props == nil || props.SupportsTools == nil || !*props.SupportsTools {
		t.Fatalf("only-broad: tool_call:true must still declare tools: %+v", props)
	}
}

func TestFetchRemoteModelsCarriesHasMore(t *testing.T) {
	// A paginated answer is one page, not the whole catalog. The flag must
	// survive the fetch so the probe does not call an unseen id "not served".
	server, _ := serveModels(t, `{
	  "data": [{"id": "page-one-model"}],
	  "has_more": true, "first_id": "page-one-model", "last_id": "page-one-model"
	}`)
	models, hasMore, err := FetchRemoteModels(context.Background(), server.URL, ProtocolAnthropic, "k")
	if err != nil {
		t.Fatalf("FetchRemoteModels: %v", err)
	}
	if len(models) != 1 || models[0].ID != "page-one-model" {
		t.Fatalf("models = %+v", models)
	}
	if !hasMore {
		t.Fatal("has_more:true must be reported as an incomplete catalog")
	}
}

func TestResolveRemoteModelPrefersTheID(t *testing.T) {
	models := []RemoteModel{
		{ID: "group/free", DisplayName: "free"},
		{ID: "group/paid", DisplayName: "paid"},
		{ID: "auto/glm-5.3", DisplayName: "GLM-5.3"},
		{ID: "comcode/glm-5.3", DisplayName: "GLM-5.3"},
	}
	// The label resolves to the id a request must carry (KEEL_AITEST_MODEL=free
	// names the entry whose wire id is group/free).
	free, matchedBy, err := ResolveRemoteModel(models, "free")
	if err != nil || matchedBy != "display_name" {
		t.Fatalf("free: matchedBy=%q err=%v, want display_name", matchedBy, err)
	}
	if free.ID != "group/free" {
		t.Fatalf("free resolved to %q, want group/free", free.ID)
	}
	// The id wins over the label, and is reported as an id match.
	byID, matchedBy, err := ResolveRemoteModel(models, "group/free")
	if err != nil || matchedBy != "id" || byID.ID != "group/free" {
		t.Fatalf("group/free: %+v matchedBy=%q err=%v", byID, matchedBy, err)
	}
	// A label several ids share is refused, never guessed.
	if _, _, err := ResolveRemoteModel(models, "GLM-5.3"); !errors.Is(err, ErrRemoteModelAmbiguous) {
		t.Fatalf("ambiguous label err = %v, want ErrRemoteModelAmbiguous", err)
	}
	// Case-insensitive matches resolve too.
	if model, matchedBy, err := ResolveRemoteModel(models, "Group/Free"); err != nil || matchedBy != "id" || model.ID != "group/free" {
		t.Fatalf("case-insensitive id: %+v %q %v", model, matchedBy, err)
	}
	// An unknown reference is a not-found, never the first entry.
	if _, _, err := ResolveRemoteModel(models, "missing"); !errors.Is(err, ErrRemoteModelNotFound) {
		t.Fatalf("missing err = %v, want ErrRemoteModelNotFound", err)
	}
	if _, _, err := ResolveRemoteModel(models, "   "); !errors.Is(err, ErrRemoteModelNotFound) {
		t.Fatalf("blank err = %v, want ErrRemoteModelNotFound", err)
	}
}

func TestResolveRemoteModelIDBeatsALabelOnAnotherEntry(t *testing.T) {
	// `free` is simultaneously a wire id and another entry's display_name. The
	// id wins: a resolver that scans labels before ids (or stops at the first
	// matching field) would return group/free here.
	models := []RemoteModel{
		{ID: "free", DisplayName: "x"},
		{ID: "group/free", DisplayName: "free"},
	}
	model, matchedBy, err := ResolveRemoteModel(models, "free")
	if err != nil {
		t.Fatalf("ResolveRemoteModel: %v", err)
	}
	if matchedBy != "id" || model.ID != "free" {
		t.Fatalf("free resolved to %+v via %q, want id free", model, matchedBy)
	}
}
