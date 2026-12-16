package harnessapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/modelcfg"
)

type resolutionModelCatalog struct {
	resolution modelcfg.Resolution
}

func (c resolutionModelCatalog) ProviderViews() []modelcfg.ProviderView {
	return c.resolution.Settings()
}

func (c resolutionModelCatalog) ModelViews() []modelcfg.ModelView {
	return c.resolution.Models()
}

func (c resolutionModelCatalog) ResolutionIssues() []modelcfg.Issue { return nil }

func (c resolutionModelCatalog) DefaultSelection() modelcfg.Selection {
	var empty modelcfg.Selection
	return empty
}

const snapshotAPIDocument = `{
  "providers": [
    {"id": "openai", "modelIds": ["gpt-5.2"]},
    {"id": "openrouter", "modelIds": ["anthropic/claude-haiku-5.5"]}
  ],
  "catalogPatch": {
    "patchVersion": "1",
    "overrides": [
      {"provider": "openai", "id": "gpt-5.2", "set": {"pricing": {"baseline": {"input": 1.5}}}},
      {"provider": "openrouter", "id": "anthropic/claude-haiku-5.5", "set": {"pricing": {"baseline": {"input": 0.11}}}}
    ]
  }
}`

// TestModelListPublishesEmbeddedSnapshotModel is the harnessapi end-to-end
// check: the same real modelcfg resolution the service uses is exposed over
// GET /v1/models and /v1/providers with snapshot pricing (baseline + tiers +
// raw provenance), taxonomy and patched prices intact.
func TestModelListPublishesEmbeddedSnapshotModel(t *testing.T) {
	overlay, err := modelcfg.OverlayFromDocument([]byte(snapshotAPIDocument), modelcfg.LegacyAgent{})
	if err != nil {
		t.Fatalf("OverlayFromDocument: %v", err)
	}
	resolver, err := modelcfg.NewResolver(modelcfg.EmbeddedBuiltin(), overlay)
	if err != nil {
		t.Fatalf("NewResolver: %v", err)
	}
	server := httptest.NewServer(New(Config{
		Models: resolutionModelCatalog{resolution: resolver.Resolve()},
		Logger: testLogger(),
	}))
	defer server.Close()
	tenant := uuid.New()

	var raw json.RawMessage
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/models", tenant, nil, &raw); code != 200 {
		t.Fatalf("GET /v1/models = %d %s", code, raw)
	}
	for _, want := range []string{
		`"modelId":"gpt-5.2"`,
		`"currency":"USD"`,
		`"unit":"per_1m_tokens"`,
		`"baseline":{"input":1.5,"output":14,"cacheRead":0.175}`,
		`"minContextTokens":100000`,
		`"source":"models.dev"`,
		`"taxonomy":{"kind":"llm","subcategories":["chat","reasoning","vision"],"source":"declared"}`,
	} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("/v1/models lost %s: %s", want, raw)
		}
	}
	var list modelsResponse
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	byKey := map[string]modelcfg.ModelView{}
	for _, model := range list.Models {
		byKey[model.ProviderID+"/"+model.ModelID] = model
	}
	gpt, ok := byKey["openai/gpt-5.2"]
	if !ok || gpt.Pricing == nil || gpt.Pricing.Input == nil || *gpt.Pricing.Input != 1.5 {
		t.Fatalf("gpt-5.2 view = %+v", gpt)
	}
	if gpt.Properties.ContextWindow != 400000 || gpt.Pricing.Unit != "per_1m_tokens" ||
		gpt.Pricing.Baseline == nil || gpt.Pricing.Source != "models.dev" || len(gpt.Pricing.Raw) == 0 {
		t.Fatalf("gpt-5.2 snapshot facts = %+v", gpt)
	}
	if gpt.Taxonomy == nil || gpt.Taxonomy.Kind != modelcfg.ProviderKindLLM ||
		!gpt.Taxonomy.Has(modelcfg.SubcategoryVision) || gpt.Taxonomy.Source != modelcfg.TaxonomySourceDeclared {
		t.Fatalf("gpt-5.2 taxonomy = %+v", gpt.Taxonomy)
	}
	haiku, ok := byKey["openrouter/anthropic/claude-haiku-5.5"]
	if !ok || haiku.Pricing == nil || len(haiku.Pricing.Tiers) != 1 {
		t.Fatalf("haiku view = %+v", haiku)
	}
	if line := haiku.EffectivePrice(99999); line.Input == nil || *line.Input != 0.11 {
		t.Fatalf("haiku below tier = %+v", line)
	}
	if line := haiku.EffectivePrice(100000); line.Input == nil || *line.Input != 0.5 || *line.Output != 2.5 {
		t.Fatalf("haiku at tier = %+v", line)
	}

	raw = nil
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/providers", tenant, nil, &raw); code != 200 {
		t.Fatalf("GET /v1/providers = %d %s", code, raw)
	}
	var settings providersResponse
	if err := json.Unmarshal(raw, &settings); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, provider := range settings.Providers {
		if provider.ProviderID != "openai" {
			continue
		}
		for _, model := range provider.Models {
			if model.ModelID == "gpt-5.2" {
				found = true
				if model.Pricing == nil || model.Pricing.Baseline == nil || model.Pricing.Baseline.Input == nil || *model.Pricing.Baseline.Input != 1.5 {
					t.Fatalf("settings pricing = %+v", model.Pricing)
				}
				if model.Taxonomy == nil || model.Taxonomy.Kind != modelcfg.ProviderKindLLM {
					t.Fatalf("settings taxonomy = %+v", model.Taxonomy)
				}
			}
		}
	}
	if !found {
		t.Fatalf("settings view lost openai/gpt-5.2: %s", raw)
	}
}
