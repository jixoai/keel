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
		"MAGPIE_KEY":        "magpie-key",
	}, "")
}

// nativeSearchModelsDocumentWithTenantSwitch is nativeSearchModelsDocument with
// the tenant default selection pointing at an anthropic-messages GATEWAY
// (magpie) and opting into native web search. The gateway endpoint defaults
// native search OFF (see TestModelServiceNativeWebSearchGatewayDefaultOff), so
// `nativeWebSearch:true` on the resolved model can only come from inheriting
// the tenant selection switch — making the inheritance assertion self-contained
// instead of riding on the first-party default-on.
func nativeSearchModelsDocumentWithTenantSwitch(switchValue string) string {
	return `{
  "providers": [
    {"id": "anthropic", "api": {"type": "anthropic-messages", "baseUrl": "https://api.anthropic.com"}, "access": {"type": "api-key", "env": "ANTHROPIC_API_KEY"}, "modelIds": ["claude-sonnet-4-5"]},
    {"id": "openai", "api": {"type": "openai-responses", "baseUrl": "https://api.openai.com/v1"}, "access": {"type": "api-key", "env": "OPENAI_API_KEY"}, "modelIds": ["gpt-5"]},
    {"id": "mygw", "api": {"type": "openai-chat-completions", "baseUrl": "https://gw.example/v1"}, "access": {"type": "api-key", "env": "GW_KEY"}, "modelIds": ["deepseek-v4.1-flash"]},
    {"id": "magpie", "api": {"type": "anthropic-messages", "baseUrl": "https://magpie.aiweb.xin"}, "access": {"type": "api-key", "env": "MAGPIE_KEY"}, "modelIds": ["claude-sonnet-4-5"]}
  ],
  "selection": {"providerId": "magpie", "modelId": "claude-sonnet-4-5", "reasoningLevel": "off", "nativeWebSearch": ` + switchValue + `}
}`
}

// TestModelServiceNativeWebSearchInheritedOnlyOnTenantModel pins the issue #777
// selection inheritance guard: the tenant default selection's nativeWebSearch
// switch belongs to the tenant's own model and is NOT inherited by a fact that
// names another model (owner-bot default switched to a gateway DeepSeek without
// native search support). The fact's own explicit true still fails closed, and
// a fact naming the tenant's model still inherits the switch.
func TestModelServiceNativeWebSearchInheritedOnlyOnTenantModel(t *testing.T) {
	tenant := host.TenantConfig{Models: json.RawMessage(nativeSearchModelsDocumentWithTenantSwitch("true"))}
	service := newTestModels(t, tenant, testNativeSearchLLM())

	// a) Switching the owner bot to a gateway DeepSeek model without a per-fact
	// switch resolves: the tenant's nativeWebSearch:true is not forced onto a
	// model that cannot support it.
	active, err := service.Resolve(context.Background(), kernel.Scope{}, json.RawMessage(`{"providerId":"mygw","modelId":"deepseek-v4.1-flash"}`))
	if err != nil {
		t.Fatalf("Resolve gateway model: %v", err)
	}
	if active.NativeWebSearch {
		t.Fatal("gateway model inherited the tenant default model's nativeWebSearch:true")
	}

	// b) The caller itself asking for native search on an unsupported model
	// still fails closed.
	if _, err := service.Resolve(context.Background(), kernel.Scope{}, json.RawMessage(`{"providerId":"mygw","modelId":"deepseek-v4.1-flash","nativeWebSearch":true}`)); err == nil {
		t.Fatal("explicit nativeWebSearch=true on an unsupported model resolved; want a fail-closed error")
	} else if !strings.Contains(err.Error(), "native web search") {
		t.Fatalf("error = %q, want it to name native web search", err)
	}

	// c) A fact naming the tenant's own model still inherits the tenant switch.
	// The tenant model sits on a gateway endpoint whose own default is OFF, so
	// this true can only come from inheritance.
	inherited, err := service.Resolve(context.Background(), kernel.Scope{}, json.RawMessage(`{"providerId":"magpie","modelId":"claude-sonnet-4-5"}`))
	if err != nil {
		t.Fatalf("Resolve tenant model: %v", err)
	}
	if !inherited.NativeWebSearch {
		t.Fatal("tenant model did not inherit the tenant default nativeWebSearch:true (gateway default is off)")
	}

	// d) Regression: a tenant switch of false (or absent) leaves another model
	// unaffected — the other model keeps its own capability (the first-party
	// gpt-5 defaults on, the unsupported gateway model stays off), and the
	// tenant gateway model stays off since its endpoint default is off.
	for _, value := range []string{"false", "null"} {
		other := newTestModels(t, host.TenantConfig{Models: json.RawMessage(nativeSearchModelsDocumentWithTenantSwitch(value))}, testNativeSearchLLM())
		offModel, err := other.Resolve(context.Background(), kernel.Scope{}, json.RawMessage(`{"providerId":"mygw","modelId":"deepseek-v4.1-flash"}`))
		if err != nil {
			t.Fatalf("Resolve gateway model (tenant switch %s): %v", value, err)
		}
		if offModel.NativeWebSearch {
			t.Fatalf("gateway model enabled native search with tenant switch %s", value)
		}
		supported, err := other.Resolve(context.Background(), kernel.Scope{}, json.RawMessage(`{"providerId":"openai","modelId":"gpt-5"}`))
		if err != nil {
			t.Fatalf("Resolve supported model (tenant switch %s): %v", value, err)
		}
		if !supported.NativeWebSearch {
			t.Fatalf("first-party gpt-5 native search = false with tenant switch %s; want its own default on", value)
		}
		tenantModel, err := other.Resolve(context.Background(), kernel.Scope{}, json.RawMessage(`{"providerId":"magpie","modelId":"claude-sonnet-4-5"}`))
		if err != nil {
			t.Fatalf("Resolve tenant gateway model (tenant switch %s): %v", value, err)
		}
		if tenantModel.NativeWebSearch {
			t.Fatalf("tenant gateway model enabled native search with tenant switch %s", value)
		}
	}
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

// TestModelServiceNativeWebSearchGatewayDefaultOff pins the gateway policy:
// a first-party endpoint defaults native search on when the model declares
// support, while a gateway endpoint (anthropic-messages gateway, Responses
// gateway) defaults OFF and requires an explicit tenant or per-selection opt-in.
func TestModelServiceNativeWebSearchGatewayDefaultOff(t *testing.T) {
	doc := `{
	  "providers": [
	    {"id": "magpie", "api": {"type": "anthropic-messages", "baseUrl": "https://magpie.aiweb.xin"}, "access": {"type": "api-key", "env": "MAGPIE_KEY"}, "modelIds": ["claude-sonnet-4-5"]},
	    {"id": "resp-gw", "api": {"type": "openai-responses", "baseUrl": "https://gw.example/v1"}, "access": {"type": "api-key", "env": "GW_KEY"}, "modelIds": ["gpt-5"]},
	    {"id": "anthropic", "api": {"type": "anthropic-messages", "baseUrl": "https://api.anthropic.com"}, "access": {"type": "api-key", "env": "ANTHROPIC_API_KEY"}, "modelIds": ["claude-sonnet-4-5"]}
	  ],
	  "selection": {"providerId": "magpie", "modelId": "claude-sonnet-4-5", "reasoningLevel": "off"}
	}`
	llm := testLLM(map[string]string{
		"MAGPIE_KEY":        "magpie-key",
		"GW_KEY":            "gw-key",
		"ANTHROPIC_API_KEY": "anthropic-key",
	}, "")

	// Gateway default: capability declared, default switch off.
	service := newTestModels(t, host.TenantConfig{Models: json.RawMessage(doc)}, llm)
	for _, tc := range []struct{ provider, model string }{
		{"magpie", "claude-sonnet-4-5"},
		{"resp-gw", "gpt-5"},
	} {
		active, err := service.Resolve(context.Background(), kernel.Scope{}, json.RawMessage(`{"providerId":"`+tc.provider+`","modelId":"`+tc.model+`"}`))
		if err != nil {
			t.Fatalf("Resolve %s/%s: %v", tc.provider, tc.model, err)
		}
		if active.Properties == nil || !active.Properties.SupportsNativeWebSearch {
			t.Fatalf("%s/%s capability = false, want true", tc.provider, tc.model)
		}
		if active.NativeWebSearch {
			t.Fatalf("%s/%s gateway defaulted native search ON; want explicit opt-in", tc.provider, tc.model)
		}
		// Per-selection opt-in turns it on.
		optIn, err := service.Resolve(context.Background(), kernel.Scope{}, json.RawMessage(`{"providerId":"`+tc.provider+`","modelId":"`+tc.model+`","nativeWebSearch":true}`))
		if err != nil {
			t.Fatalf("Resolve opt-in %s/%s: %v", tc.provider, tc.model, err)
		}
		if !optIn.NativeWebSearch {
			t.Fatalf("%s/%s per-selection opt-in did not enable native search", tc.provider, tc.model)
		}
	}
	// First-party endpoint keeps default-on.
	firstParty, err := service.Resolve(context.Background(), kernel.Scope{}, json.RawMessage(`{"providerId":"anthropic","modelId":"claude-sonnet-4-5"}`))
	if err != nil {
		t.Fatalf("Resolve first-party: %v", err)
	}
	if !firstParty.NativeWebSearch {
		t.Fatal("first-party anthropic default native search = false, want true")
	}
	// Tenant opt-in (agent.nativeWebSearch=true) enables gateways for every selection.
	enabled := true
	optedIn := newTestModels(t, host.TenantConfig{
		Models: json.RawMessage(doc),
		Agent:  host.AgentConfig{NativeWebSearch: &enabled},
	}, llm)
	gateway, err := optedIn.Resolve(context.Background(), kernel.Scope{}, json.RawMessage(`{"providerId":"magpie","modelId":"claude-sonnet-4-5"}`))
	if err != nil {
		t.Fatalf("Resolve tenant opt-in: %v", err)
	}
	if !gateway.NativeWebSearch {
		t.Fatal("tenant agent.nativeWebSearch=true did not opt the gateway in")
	}
	// An unsupported model stays off even with tenant opt-in.
	noSupport, err := optedIn.Resolve(context.Background(), kernel.Scope{}, json.RawMessage(`{"providerId":"magpie","modelId":"claude-sonnet-4-5","nativeWebSearch":false}`))
	if err != nil {
		t.Fatalf("Resolve explicit false: %v", err)
	}
	if noSupport.NativeWebSearch {
		t.Fatal("explicit false still enabled native search")
	}
}

// TestModelIssuesReportsUnsupportedManualNativeSearch pins the settings-side
// hint: a manual supportsNativeWebSearch=true on a wire/model the driver cannot
// encode yields a resolver Issue (the runtime still fails closed).
func TestModelIssuesReportsUnsupportedManualNativeSearch(t *testing.T) {
	doc := `{
	  "providers": [
	    {"id": "openai", "api": {"type": "openai-chat-completions", "baseUrl": "https://gw.example/v1"}, "access": {"type": "api-key", "env": "GW_KEY"}, "modelIds": ["gemini-3.1-pro-preview"]},
	    {"id": "gw", "api": {"type": "openai-responses", "baseUrl": "https://gw.example/v1"}, "access": {"type": "api-key", "env": "GW_KEY"}, "modelIds": ["gpt-5"]}
	  ],
	  "providerModelRules": [
	    {"providerId": "openai", "modelId": "gemini-3.1-pro-preview", "config": {"properties": {"supportsNativeWebSearch": true}}},
	    {"providerId": "gw", "modelId": "gpt-5", "config": {"properties": {"supportsNativeWebSearch": true}}}
	  ]
	}`
	service := newTestModels(t, host.TenantConfig{Models: json.RawMessage(doc)}, testNativeSearchLLM())
	found := false
	for _, view := range service.ModelViews() {
		if view.ProviderID == "openai" && view.ModelID == "gemini-3.1-pro-preview" {
			for _, issue := range view.Issues {
				if issue.Field == "properties.supportsNativeWebSearch" {
					found = true
				}
			}
		}
	}
	if !found {
		t.Fatal("manual supportsNativeWebSearch=true on an unsupported wire produced no resolver issue")
	}
}
