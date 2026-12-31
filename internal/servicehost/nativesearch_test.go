package servicehost

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/host"
	"github.com/jixoai/keel/internal/kernel"
)

const nativeSearchModelsDocument = `{
  "providers": [
    {"id": "anthropic", "api": {"type": "anthropic-messages", "baseUrl": "https://api.anthropic.com"}, "access": {"type": "api-key", "env": "ANTHROPIC_API_KEY"}, "modelIds": ["claude-sonnet-4-5"]},
    {"id": "openai", "api": {"type": "openai-responses", "baseUrl": "https://api.openai.com/v1"}, "access": {"type": "api-key", "env": "OPENAI_API_KEY"}, "modelIds": ["gpt-5"]},
    {"id": "mygw", "api": {"type": "openai-chat-completions", "baseUrl": "https://gw.example/v1"}, "access": {"type": "api-key", "env": "GW_KEY"}, "modelIds": ["deepseek-v4.1-flash"]}
  ],
  "selection": {"providerId": "anthropic", "modelId": "claude-sonnet-4-5", "reasoningLevel": "off"}
}`

func testNativeSearchLLM() LLMOptions {
	return testLLM(map[string]string{
		"ANTHROPIC_API_KEY": "anthropic-key",
		"OPENAI_API_KEY":    "openai-key",
		"GW_KEY":            "gw-key",
	}, "")
}

// TestModelServiceNativeWebSearchDefaultOnAndSelectionOff pins the servicehost
// switch (issue #761): a supported model enables native search by default, a
// per-selection false disables it, and an explicit true on an unsupported
// model fails closed.
func TestModelServiceNativeWebSearchDefaultOnAndSelectionOff(t *testing.T) {
	tenant := host.TenantConfig{Models: json.RawMessage(nativeSearchModelsDocument)}
	service := newTestModels(t, tenant, testNativeSearchLLM())

	active, err := service.Resolve(context.Background(), kernel.Scope{}, nil)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if !active.NativeWebSearch || active.Properties == nil || !active.Properties.NativeWebSearchEnabled {
		t.Fatalf("default native search = %v / properties=%+v, want enabled for a supported model", active.NativeWebSearch, active.Properties)
	}
	if active.Properties.SupportsNativeWebSearch != true {
		t.Fatalf("SupportsNativeWebSearch = %v, want true", active.Properties.SupportsNativeWebSearch)
	}

	off, err := service.Resolve(context.Background(), kernel.Scope{}, json.RawMessage(`{"providerId":"anthropic","modelId":"claude-sonnet-4-5","nativeWebSearch":false}`))
	if err != nil {
		t.Fatalf("Resolve with switch off: %v", err)
	}
	if off.NativeWebSearch {
		t.Fatal("nativeWebSearch=false selection still enabled native search")
	}

	if _, err := service.Resolve(context.Background(), kernel.Scope{}, json.RawMessage(`{"providerId":"mygw","modelId":"deepseek-v4.1-flash","nativeWebSearch":true}`)); err == nil {
		t.Fatal("explicit nativeWebSearch=true on an unsupported model resolved; want a fail-closed error")
	} else if !strings.Contains(err.Error(), "native web search") {
		t.Fatalf("error = %q, want it to name native web search", err)
	}
}

// TestModelServiceNativeWebSearchTenantSwitchDisables pins the tenant
// agent.nativeWebSearch=false narrowing: every selection turns it off unless
// the selection itself opts in.
func TestModelServiceNativeWebSearchTenantSwitchDisables(t *testing.T) {
	disabled := false
	tenant := host.TenantConfig{
		Models: json.RawMessage(nativeSearchModelsDocument),
		Agent:  host.AgentConfig{NativeWebSearch: &disabled},
	}
	service := newTestModels(t, tenant, testNativeSearchLLM())
	active, err := service.Resolve(context.Background(), kernel.Scope{}, nil)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if active.NativeWebSearch {
		t.Fatal("tenant agent.nativeWebSearch=false did not disable native search")
	}
	if active.Properties == nil || active.Properties.SupportsNativeWebSearch != true {
		t.Fatal("the model capability itself must stay true; only the switch is off")
	}
	optIn, err := service.Resolve(context.Background(), kernel.Scope{}, json.RawMessage(`{"providerId":"anthropic","modelId":"claude-sonnet-4-5","nativeWebSearch":true}`))
	if err != nil {
		t.Fatalf("Resolve opt-in: %v", err)
	}
	if !optIn.NativeWebSearch {
		t.Fatal("per-selection nativeWebSearch=true did not win over the tenant switch")
	}
}

// TestNativeWebSearchUnsupportedWireIsNotCapable pins the OpenAI Chat
// Completions wire fact: gpt-4o on a first-party Chat Completions provider
// does not claim native search even though the CSV row says webSearch=true.
func TestNativeWebSearchUnsupportedWireIsNotCapable(t *testing.T) {
	doc := `{
	  "providers": [
	    {"id": "openai", "api": {"type": "openai-chat-completions", "baseUrl": "https://api.openai.com/v1"}, "access": {"type": "api-key", "env": "OPENAI_API_KEY"}, "modelIds": ["gpt-4o"]}
	  ]
	}`
	service := newTestModels(t, host.TenantConfig{Models: json.RawMessage(doc)}, testNativeSearchLLM())
	views := service.ModelViews()
	var model string
	for _, view := range views {
		if view.ProviderID == "openai" && view.ModelID == "gpt-4o" {
			model = view.ModelID
			if view.Properties.SupportsNativeWebSearch {
				t.Fatal("gpt-4o on first-party openai-chat-completions claims native web search")
			}
		}
	}
	if model == "" {
		t.Fatal("openai/gpt-4o missing from ModelViews")
	}
}
