package servicehost

import (
	"bytes"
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
    {"id": "anthropic", "modelIds": ["claude-haiku-5-5"]}
  ],
  "providerModelRules": [
    {
      "providerId": "openai",
      "modelId": "gpt-5.2",
      "config": {
        "properties": {"contextWindow": 512000},
        "pricing": {"baseline": {"input": 1.5}}
      }
    },
    {
      "providerId": "anthropic",
      "modelId": "claude-haiku-5-5",
      "config": {"pricing": {"baseline": {"input": 0.11}}}
    }
  ],
  "selection": {"providerId": "openai", "modelId": "gpt-5.2", "reasoningLevel": "medium"}
}`

// TestModelServiceResolvesCSVCatalogModel is the servicehost end to end check
// for the embedded models.csv catalog: a tenant provider adds a catalog model,
// exact providerModelRules override its price/context, and the generation
// resolves and projects the merged CSV facts through the same catalog path the
// existing model tests use.
func TestModelServiceResolvesCSVCatalogModel(t *testing.T) {
	tenant := host.TenantConfig{Models: json.RawMessage(snapshotModelsDocument)}
	service := newTestModels(t, tenant, testLLM(map[string]string{
		"OPENAI_API_KEY":    "openai-key",
		"ANTHROPIC_API_KEY": "anthropic-key",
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
		t.Fatalf("ContextWindow = %d, want the exact rule 512000", active.ContextWindow)
	}
	if active.Properties == nil || !active.Properties.TextInput || !active.Properties.ImageInput || !active.Properties.SupportsToolCall {
		t.Fatalf("attempt properties = %+v", active.Properties)
	}
	if active.ThinkingLevel != "medium" {
		t.Fatalf("ThinkingLevel = %q", active.ThinkingLevel)
	}
	if active.RequestPatch["max_output_tokens"] != 128000 {
		t.Fatalf("RequestPatch max_output_tokens = %v, want CSV maxOutput 128000", active.RequestPatch["max_output_tokens"])
	}

	views := service.ModelViews()
	var gpt, haiku modelcfg.ModelView
	for _, view := range views {
		switch {
		case view.ProviderID == "openai" && view.ModelID == "gpt-5.2":
			gpt = view
		case view.ProviderID == "anthropic" && view.ModelID == "claude-haiku-5-5":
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
	if gpt.Pricing.Unit != "per_1m_tokens" || gpt.Pricing.Source != "models.dev" || len(gpt.Pricing.Raw) != 0 {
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
		t.Fatal("anthropic/claude-haiku-5-5 missing from ModelViews")
	}
	if haiku.Pricing == nil || len(haiku.Pricing.Tiers) != 1 || haiku.Pricing.Tiers[0].MinContextTokens != 100000 {
		t.Fatalf("haiku tiers = %+v", haiku.Pricing)
	}
	below := haiku.EffectivePrice(99999)
	at := haiku.EffectivePrice(100000)
	// 99999 takes the patched baseline input (0.11); 100000 takes the tier.
	if below.Input == nil || *below.Input != 0.11 || below.Output == nil || *below.Output != 0.5 {
		t.Fatalf("haiku below threshold = %+v", below)
	}
	if at.Input == nil || *at.Input != 0.5 || at.Output == nil || *at.Output != 2.5 {
		t.Fatalf("haiku at threshold = %+v", at)
	}
}

// TestModelServiceFailsClosedOnRemovedCatalogPatch pins the Alpha zero
// compatibility removal: a tenant document that still carries the old
// catalogPatch snapshot-patch vocabulary is refused at boot naming it.
func TestModelServiceFailsClosedOnRemovedCatalogPatch(t *testing.T) {
	badDocs := []string{
		`{"catalogPatch":{"patchVersion":"1","overrides":[]}}`,
		`{"catalogPatch":"nope"}`,
		`{"providers":[{"id":"openai","modelIds":["gpt-5.2"]}],"catalogPatch":{"patchVersion":"1","overrides":[]}}`,
	}
	for _, raw := range badDocs {
		_, err := newModelsService(host.TenantConfig{Models: json.RawMessage(raw)}, testLLM(nil, "flat-key"), nil)
		if err == nil {
			t.Fatalf("catalogPatch document booted: %s", raw)
		}
		if !strings.Contains(err.Error(), "catalogPatch") {
			t.Fatalf("error = %q, want it to name catalogPatch", err)
		}
	}
}

// TestRefreshModelCatalogReassemblesGeneration pins the serve refresh hook: a
// validated catalog swap followed by RefreshModelCatalog makes the serving
// generation resolve the new CSV facts without a restart or document edit,
// while exact providerModelRules still win over catalog values.
func TestRefreshModelCatalogReassemblesGeneration(t *testing.T) {
	tenant := host.TenantConfig{Models: json.RawMessage(snapshotModelsDocument)}
	rt := bootWithLLM(t, tenant, testLLM(map[string]string{
		"OPENAI_API_KEY":    "openai-key",
		"ANTHROPIC_API_KEY": "anthropic-key",
	}, ""))
	t.Cleanup(func() {
		modelcfg.InstallCSVCatalog(nil)
		rt.Close(context.Background())
	})

	before, err := rt.Models().Resolve(context.Background(), kernel.Scope{}, nil)
	if err != nil {
		t.Fatalf("Resolve before refresh: %v", err)
	}
	if before.ContextWindow != 512000 {
		t.Fatalf("context before refresh = %d", before.ContextWindow)
	}
	viewOutput := func() float64 {
		for _, view := range rt.Models().ModelViews() {
			if view.ProviderID == "openai" && view.ModelID == "gpt-5.2" {
				if view.Pricing == nil || view.Pricing.Output == nil {
					t.Fatalf("gpt-5.2 pricing = %+v", view.Pricing)
				}
				return *view.Pricing.Output
			}
		}
		t.Fatal("gpt-5.2 missing from ModelViews")
		return 0
	}
	if got := viewOutput(); got != 14 {
		t.Fatalf("pricing output before refresh = %v, want 14", got)
	}

	// Build a validated refreshed catalog whose gpt-5.2 output price differs.
	raw := modelcfg.EmbeddedCSVRawCSV()
	const (
		from = ",USD,per_1m_tokens,1.75,14,"
		to   = ",USD,per_1m_tokens,1.75,19,"
	)
	lines := bytes.Split(raw, []byte("\n"))
	replaced := 0
	for i, line := range lines {
		if bytes.HasPrefix(line, []byte("openai,gpt-5.2,")) {
			if bytes.Count(line, []byte(from)) != 1 {
				t.Fatalf("gpt-5.2 line lacks the pricing anchor: %q", line)
			}
			lines[i] = bytes.Replace(line, []byte(from), []byte(to), 1)
			replaced++
		}
	}
	if replaced != 1 {
		t.Fatalf("gpt-5.2 rows replaced = %d, want 1", replaced)
	}
	refreshed := bytes.Join(lines, []byte("\n"))
	catalog, err := modelcfg.LoadRefreshedCSVCatalog(refreshed, modelcfg.EmbeddedCSVColumnsContractJSON(), modelcfg.EmbeddedIconManifestJSON(), "v2026.12.28.1", strings.Repeat("b", 40))
	if err != nil {
		t.Fatalf("LoadRefreshedCSVCatalog: %v", err)
	}
	if m, ok := catalog.FindModel("openai", "gpt-5.2"); !ok || m.Pricing.Baseline == nil || m.Pricing.Baseline.Output == nil || *m.Pricing.Baseline.Output != 19 {
		t.Fatalf("refreshed catalog gpt-5.2 baseline = %+v ok=%v", m.Pricing, ok)
	}
	modelcfg.InstallCSVCatalog(catalog)
	if err := rt.RefreshModelCatalog(context.Background()); err != nil {
		t.Fatalf("RefreshModelCatalog: %v", err)
	}

	after, err := rt.Models().Resolve(context.Background(), kernel.Scope{}, nil)
	if err != nil {
		t.Fatalf("Resolve after refresh: %v", err)
	}
	// The exact rule still wins for context; the refreshed catalog price shows.
	if after.ContextWindow != 512000 {
		t.Fatalf("context after refresh = %d, want exact rule 512000", after.ContextWindow)
	}
	if got := viewOutput(); got != 19 {
		t.Fatalf("pricing output after refresh = %v, want 19", got)
	}
	if got := after.RequestPatch["max_output_tokens"]; got != 128000 {
		t.Fatalf("RequestPatch max_output_tokens after refresh = %v", got)
	}
}
