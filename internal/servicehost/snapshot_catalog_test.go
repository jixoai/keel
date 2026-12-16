package servicehost

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/host"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/modelcfg"
)

const snapshotModelsDocument = `{
  "providers": [
    {"id": "openai", "modelIds": ["gpt-5.2"]},
    {"id": "openrouter", "modelIds": ["anthropic/claude-haiku-5.5"]}
  ],
  "catalogPatch": {
    "patchVersion": "1",
    "overrides": [
      {
        "provider": "openai",
        "id": "gpt-5.2",
        "set": {
          "capabilities": {"contextWindow": 512000},
          "pricing": {"baseline": {"input": 1.5}}
        }
      },
      {
        "provider": "openrouter",
        "id": "anthropic/claude-haiku-5.5",
        "set": {"pricing": {"baseline": {"input": 0.11}}}
      }
    ]
  },
  "selection": {"providerId": "openai", "modelId": "gpt-5.2", "reasoningLevel": "medium"}
}`

// TestModelServiceResolvesSnapshotModelWithCatalogPatch is the servicehost end
// to end check for the embedded models-json snapshot: a tenant provider patch
// adds a snapshot model, catalogPatch overrides its price/context, and the
// generation resolves and projects the merged facts through the same catalog
// path the existing model tests use.
func TestModelServiceResolvesSnapshotModelWithCatalogPatch(t *testing.T) {
	tenant := host.TenantConfig{Models: json.RawMessage(snapshotModelsDocument)}
	service := newTestModels(t, tenant, testLLM(map[string]string{
		"OPENAI_API_KEY":     "openai-key",
		"OPENROUTER_API_KEY": "openrouter-key",
	}, ""))

	active, err := service.Resolve(context.Background(), kernel.Scope{}, nil)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if active.ProviderID != "openai" || active.Model != "gpt-5.2" {
		t.Fatalf("resolved identity = %s/%s", active.ProviderID, active.Model)
	}
	if active.APIKey != "openai-key" {
		t.Fatalf("API key = %q", active.APIKey)
	}
	if active.ContextWindow != 512000 {
		t.Fatalf("ContextWindow = %d, want the patched snapshot 512000", active.ContextWindow)
	}
	if active.Properties == nil || !active.Properties.TextInput || !active.Properties.ImageInput || !active.Properties.SupportsToolCall {
		t.Fatalf("attempt properties = %+v", active.Properties)
	}
	if active.ThinkingLevel != "medium" {
		t.Fatalf("ThinkingLevel = %q", active.ThinkingLevel)
	}
	if active.RequestPatch["max_output_tokens"] != 128000 {
		t.Fatalf("RequestPatch max_output_tokens = %v, want snapshot maxOutput 128000", active.RequestPatch["max_output_tokens"])
	}

	views := service.ModelViews()
	var gpt, haiku modelcfg.ModelView
	for _, view := range views {
		switch {
		case view.ProviderID == "openai" && view.ModelID == "gpt-5.2":
			gpt = view
		case view.ProviderID == "openrouter" && view.ModelID == "anthropic/claude-haiku-5.5":
			haiku = view
		}
	}
	if gpt.ModelID == "" {
		t.Fatal("openai/gpt-5.2 missing from ModelViews")
	}
	if gpt.Pricing == nil || gpt.Pricing.Input == nil || *gpt.Pricing.Input != 1.5 ||
		gpt.Pricing.Output == nil || *gpt.Pricing.Output != 14 ||
		gpt.Pricing.Baseline == nil || gpt.Pricing.Baseline.Input == nil || *gpt.Pricing.Baseline.Input != 1.5 {
		t.Fatalf("patched gpt-5.2 pricing = %+v", gpt.Pricing)
	}
	if gpt.Pricing.Unit != "per_1m_tokens" || gpt.Pricing.Source != "models.dev" || len(gpt.Pricing.Raw) == 0 {
		t.Fatalf("gpt-5.2 pricing provenance = %+v", gpt.Pricing)
	}
	if gpt.Taxonomy == nil || gpt.Taxonomy.Kind != modelcfg.ProviderKindLLM || gpt.Taxonomy.Source != modelcfg.TaxonomySourceDeclared ||
		!gpt.Taxonomy.Has(modelcfg.SubcategoryChat) || !gpt.Taxonomy.Has(modelcfg.SubcategoryReasoning) {
		t.Fatalf("gpt-5.2 taxonomy = %+v", gpt.Taxonomy)
	}
	if gpt.Baseline || !gpt.Executable || !gpt.Selectable {
		t.Fatalf("gpt-5.2 flags = baseline=%v executable=%v selectable=%v issues=%+v",
			gpt.Baseline, gpt.Executable, gpt.Selectable, gpt.Issues)
	}

	if haiku.ModelID == "" {
		t.Fatal("openrouter/anthropic/claude-haiku-5.5 missing from ModelViews")
	}
	if haiku.Pricing == nil || len(haiku.Pricing.Tiers) != 1 || haiku.Pricing.Tiers[0].MinContextTokens != 100000 {
		t.Fatalf("haiku tiers = %+v", haiku.Pricing)
	}
	below := haiku.EffectivePrice(99999)
	at := haiku.EffectivePrice(100000)
	// 99999 takes the patched baseline input (0.11); 100000 takes the tier (0.5).
	if below.Input == nil || *below.Input != 0.11 || below.Output == nil || *below.Output != 0.5 {
		t.Fatalf("haiku below threshold = %+v", below)
	}
	if at.Input == nil || *at.Input != 0.5 || at.Output == nil || *at.Output != 2.5 {
		t.Fatalf("haiku at threshold = %+v", at)
	}
}

func TestModelServiceFailsClosedOnBadCatalogPatch(t *testing.T) {
	badDocs := []string{
		`{"catalogPatch":{"patchVersion":"1","overrides":[{"provider":"openrouter","id":"anthropic/claude-haiku-5.5","set":{"provider":"other"}}]}}`,
		`{"catalogPatch":{"patchVersion":"1","overrides":[{"provider":"openrouter","id":"missing","set":{"displayName":"x"}}]}}`,
		`{"catalogPatch":{"patchVersion":"1","overrides":[{"provider":"openrouter","id":"anthropic/claude-haiku-5.5","set":{"pricing":{"baseline":{"input":-1}}}}]}}`,
	}
	for _, raw := range badDocs {
		_, err := newModelsService(host.TenantConfig{Models: json.RawMessage(raw)}, testLLM(nil, "flat-key"), nil)
		if err == nil {
			t.Fatalf("bad catalog patch booted: %s", raw)
		}
		if !strings.Contains(err.Error(), "catalogPatch") {
			t.Fatalf("error = %q, want it to name catalogPatch", err)
		}
	}
}
