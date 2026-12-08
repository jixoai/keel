package provider

// Online model discovery tests (issue #76): the capability fields mainstream
// gateways publish on /models must be read when present, and their absence must
// never fail discovery or invent a fact.

import (
	"context"
	"net/http"
	"net/http/httptest"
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
	models, err := FetchRemoteModels(context.Background(), server.URL+"/v1", ProtocolOpenAI, "sk-test")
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
	server, _ := serveModels(t, `{
	  "data": [
	    {"id": "claude-large", "display_name": "Claude Large", "type": "model",
	     "max_input_tokens": 200000, "max_tokens": 8192,
	     "capabilities": {"image_input": {"supported": true},
	                      "thinking": {"supported": true},
	                      "tool_use": {"supported": true}}},
	    {"id": "claude-small", "max_input_tokens": 100000, "max_tokens": 4096,
	     "capabilities": {"image_input": {"supported": false},
	                      "thinking": {"supported": false}}}
	  ]
	}`)
	models, err := FetchRemoteModels(context.Background(), server.URL, ProtocolAnthropic, "anthropic-key")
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
	large := byID["claude-large"]
	if large.Properties == nil {
		t.Fatal("anthropic official fields must be read")
	}
	if large.Properties.ContextWindow != 200000 || large.Properties.MaxOutputTokens != 8192 {
		t.Fatalf("limits = %+v", large.Properties)
	}
	if len(large.Properties.InputModalities) != 2 || large.Properties.InputModalities[1] != "image" {
		t.Fatalf("modalities = %v", large.Properties.InputModalities)
	}
	if large.Properties.SupportsTools == nil || !*large.Properties.SupportsTools {
		t.Fatalf("tool_use must map onto supportsTools, got %+v", large.Properties.SupportsTools)
	}
	if large.Properties.SupportsReasoning == nil || !*large.Properties.SupportsReasoning {
		t.Fatalf("thinking must map onto supportsReasoning, got %+v", large.Properties.SupportsReasoning)
	}
	small := byID["claude-small"]
	if small.Properties == nil {
		t.Fatal("claude-small must carry limits")
	}
	if small.Properties.ContextWindow != 100000 || small.Properties.MaxOutputTokens != 4096 {
		t.Fatalf("limits = %+v", small.Properties)
	}
	if len(small.Properties.InputModalities) != 1 || small.Properties.InputModalities[0] != "text" {
		t.Fatalf("an explicit image_input:false must be text-only, got %v", small.Properties.InputModalities)
	}
	if small.Properties.SupportsReasoning == nil || *small.Properties.SupportsReasoning {
		t.Fatalf("thinking:false must be a published false, got %+v", small.Properties.SupportsReasoning)
	}
}

func TestFetchRemoteModelsReadsOllamaDetails(t *testing.T) {
	server, _ := serveModels(t, `{
	  "data": [
	    {"id": "llama3.2", "details": {"family": "llama", "parameter_size": "3.2B", "context_length": 131072},
	     "model_info": {"general.architecture": "llama", "llama.context_length": 131072}}
	  ]
	}`)
	models, err := FetchRemoteModels(context.Background(), server.URL+"/v1", ProtocolOpenAI, "")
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
	models, err := FetchRemoteModels(context.Background(), server.URL+"/v1", ProtocolOpenAI, "")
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
	models, err := FetchRemoteModels(context.Background(), server.URL+"/v1", ProtocolOpenAI, "")
	if err != nil {
		t.Fatalf("unrecognized fields must not fail discovery: %v", err)
	}
	if len(models) != 1 || models[0].ID != "plain" || models[0].Properties != nil {
		t.Fatalf("models = %+v", models)
	}
}

func TestFetchRemoteModelsRejectsUnrecognizedShape(t *testing.T) {
	server, _ := serveModels(t, `{"unexpected": true}`)
	if _, err := FetchRemoteModels(context.Background(), server.URL+"/v1", ProtocolOpenAI, ""); err == nil {
		t.Fatal("a body with no model array must be an error, not an empty success")
	}
}

func TestFetchRemoteModelsReadsOpenRouterSupportedParameters(t *testing.T) {
	server, _ := serveModels(t, `{
	  "data": [
	    {"id": "or-model", "supported_parameters": ["tools", "tool_choice", "reasoning"]}
	  ]
	}`)
	models, err := FetchRemoteModels(context.Background(), server.URL+"/v1", ProtocolOpenAI, "")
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
