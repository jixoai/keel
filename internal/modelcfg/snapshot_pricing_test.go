package modelcfg

import (
	"encoding/json"
	"strings"
	"testing"
)

func floatPtr(value float64) *float64 { return &value }

func TestSnapshotPricingShapeAndTierBoundaries(t *testing.T) {
	snapshot := EmbeddedModelSnapshot()
	model, ok := snapshot.FindModel("openrouter", "anthropic/claude-haiku-5.5")
	if !ok {
		t.Fatal("tiered sample model missing")
	}
	pricing := model.KeelPricing()
	if pricing == nil {
		t.Fatal("snapshot model must expose pricing")
	}
	if pricing.Currency != "USD" || pricing.Unit != "per_1m_tokens" || pricing.Source != "models.dev" {
		t.Fatalf("pricing provenance = %+v", pricing)
	}
	if pricing.Input == nil || *pricing.Input != 0.1 || pricing.Output == nil || *pricing.Output != 0.5 ||
		pricing.CacheRead == nil || *pricing.CacheRead != 0.01 || pricing.CacheWrite == nil || *pricing.CacheWrite != 0.125 {
		t.Fatalf("legacy flat pricing mirror = %+v", pricing)
	}
	if pricing.Baseline == nil || pricing.Baseline.Input == nil || *pricing.Baseline.Input != 0.1 ||
		pricing.Baseline.Output == nil || *pricing.Baseline.Output != 0.5 ||
		pricing.Baseline.CacheWrite == nil || *pricing.Baseline.CacheWrite != 0.125 {
		t.Fatalf("baseline line = %+v", pricing.Baseline)
	}
	if len(pricing.Tiers) != 1 || pricing.Tiers[0].MinContextTokens != 100000 || pricing.Tiers[0].Source != "models.dev" {
		t.Fatalf("tiers = %+v", pricing.Tiers)
	}
	if len(pricing.Raw) == 0 {
		t.Fatal("raw upstream pricing provenance was dropped")
	}
	if pricing.Raw["modelsDev"] == nil || pricing.Raw["openrouter"] == nil {
		t.Fatalf("raw provenance keys = %+v", pricing.Raw)
	}

	baseline := pricing.EffectivePrice(99999)
	if baseline.Input == nil || *baseline.Input != 0.1 || baseline.Output == nil || *baseline.Output != 0.5 ||
		baseline.CacheRead == nil || *baseline.CacheRead != 0.01 || baseline.CacheWrite == nil || *baseline.CacheWrite != 0.125 {
		t.Fatalf("below threshold = %+v", baseline)
	}
	atBoundary := pricing.EffectivePrice(100000)
	if atBoundary.Input == nil || *atBoundary.Input != 0.5 || atBoundary.Output == nil || *atBoundary.Output != 2.5 ||
		atBoundary.CacheRead == nil || *atBoundary.CacheRead != 0.05 || atBoundary.CacheWrite == nil || *atBoundary.CacheWrite != 0.625 {
		t.Fatalf("at threshold = %+v", atBoundary)
	}
	above := pricing.EffectivePrice(1000000)
	if *above.Input != 0.5 || *above.Output != 2.5 {
		t.Fatalf("above threshold = %+v", above)
	}
	if got := pricing.EffectivePrice(-1); got.Input == nil || *got.Input != 0.1 {
		t.Fatalf("negative context must use baseline: %+v", got)
	}
	// The snapshot helper resolves through the same pricing block.
	viaSnapshot, ok := snapshot.PricingForContext("openrouter", "anthropic/claude-haiku-5.5", 100000)
	if !ok || viaSnapshot.Input == nil || *viaSnapshot.Input != 0.5 {
		t.Fatalf("snapshot PricingForContext = %+v, %v", viaSnapshot, ok)
	}
	if _, ok := snapshot.PricingForContext("openrouter", "missing", 100000); ok {
		t.Fatal("PricingForContext resolved an unknown model")
	}

	// Multi-tier model boundaries in the pinned snapshot.
	multi, ok := snapshot.FindModel("302ai", "doubao-seed-1-8-251215")
	if !ok {
		t.Fatal("multi-tier sample model missing")
	}
	multiPricing := multi.KeelPricing()
	if len(multiPricing.Tiers) != 2 || multiPricing.Tiers[0].MinContextTokens != 32000 || multiPricing.Tiers[1].MinContextTokens != 128000 {
		t.Fatalf("multi tiers = %+v", multiPricing.Tiers)
	}
	cases := []struct {
		context int
		input   float64
		output  float64
	}{
		{0, 0.1143, 0.286},
		{31999, 0.1143, 0.286},
		{32000, 0.1715, 2.286},
		{127999, 0.1715, 2.286},
		{128000, 0.343, 3.43},
		{1000000, 0.343, 3.43},
	}
	for _, tc := range cases {
		line := multiPricing.EffectivePrice(tc.context)
		if line.Input == nil || *line.Input != tc.input || line.Output == nil || *line.Output != tc.output {
			t.Fatalf("context %d -> %+v, want input %v output %v", tc.context, line, tc.input, tc.output)
		}
	}
}

func TestEffectivePriceFieldFallbackAndLegacyFlat(t *testing.T) {
	pricing := &Pricing{
		Currency: "USD",
		Baseline: &PriceLine{Input: floatPtr(1), Output: floatPtr(2), CacheRead: floatPtr(0.1)},
		Tiers: []PriceTier{
			{MinContextTokens: 100000, Baseline: PriceLine{Input: floatPtr(1.5)}},
			{MinContextTokens: 200000, Baseline: PriceLine{Output: floatPtr(5)}},
			{MinContextTokens: 300000, Baseline: PriceLine{Input: floatPtr(3), CacheRead: floatPtr(0.3)}},
		},
	}
	cases := []struct {
		context          int
		input, output    float64
		cacheRead        float64
		missingCacheRead bool
	}{
		{0, 1, 2, 0.1, false},
		{99999, 1, 2, 0.1, false},
		{100000, 1.5, 2, 0.1, false},
		{199999, 1.5, 2, 0.1, false},
		{200000, 1.5, 5, 0.1, false},
		{299999, 1.5, 5, 0.1, false},
		{300000, 3, 5, 0.3, false},
	}
	for _, tc := range cases {
		line := pricing.EffectivePrice(tc.context)
		if line.Input == nil || *line.Input != tc.input || line.Output == nil || *line.Output != tc.output ||
			line.CacheRead == nil || *line.CacheRead != tc.cacheRead {
			t.Fatalf("context %d -> %+v", tc.context, line)
		}
	}
	legacy := &Pricing{
		Currency: "USD", Input: floatPtr(0.27), Output: floatPtr(1.1), CacheRead: floatPtr(0.07),
		CacheWrite: floatPtr(0.27), Free: true, Notes: "list price",
	}
	line := legacy.BasePriceLine()
	if *line.Input != 0.27 || *line.Output != 1.1 || *line.CacheRead != 0.07 || *line.CacheWrite != 0.27 {
		t.Fatalf("legacy flat projection = %+v", line)
	}
	if legacy.Free != true || legacy.Notes != "list price" {
		t.Fatalf("legacy fields changed: %+v", legacy)
	}
	view := ModelView{Pricing: legacy}
	if got := view.EffectivePrice(42); got.Input == nil || *got.Input != 0.27 {
		t.Fatalf("ModelView.EffectivePrice = %+v", got)
	}
	var empty *Pricing
	if got := empty.EffectivePrice(10); got.Input != nil || got.Output != nil {
		t.Fatalf("nil pricing invented values: %+v", got)
	}
	if got := (ModelView{}).EffectivePrice(10); got.Input != nil || got.Output != nil {
		t.Fatalf("model without pricing invented values: %+v", got)
	}
}

func TestSnapshotMissingPriceStaysAbsent(t *testing.T) {
	snapshot := EmbeddedModelSnapshot()
	model, ok := snapshot.FindModel("openrouter", "nvidia/switchyard")
	if !ok {
		t.Fatal("no-price sample model missing")
	}
	if model.Pricing.Baseline != nil || model.Pricing.Source != nil || len(model.Pricing.Tiers) != 0 {
		t.Fatalf("no-price model carries a price: %+v", model.Pricing)
	}
	pricing := model.KeelPricing()
	if pricing == nil {
		t.Fatal("no-price model must still carry its currency/unit block")
	}
	if pricing.Currency != "USD" || pricing.Unit != "per_1m_tokens" {
		t.Fatalf("currency/unit = %+v", pricing)
	}
	if pricing.Baseline != nil || pricing.Input != nil || pricing.Output != nil || pricing.CacheRead != nil || pricing.CacheWrite != nil {
		t.Fatalf("missing price invented numbers: %+v", pricing)
	}
	if pricing.Source != "" || len(pricing.Tiers) != 0 {
		t.Fatalf("missing price invented provenance: %+v", pricing)
	}
	if len(pricing.Raw) == 0 || pricing.Raw["openrouter"] == nil {
		t.Fatalf("raw provenance lost: %+v", pricing.Raw)
	}
	line := pricing.EffectivePrice(500000)
	if line.Input != nil || line.Output != nil || line.CacheRead != nil || line.CacheWrite != nil {
		t.Fatalf("missing price resolved to numbers: %+v", line)
	}
	// A zero baseline is a real price, not absence.
	free, ok := snapshot.FindModel("openai", "text-embedding-3-small")
	if !ok || free.Pricing.Baseline == nil || free.Pricing.Baseline.Output == nil || *free.Pricing.Baseline.Output != 0 {
		t.Fatalf("zero-valued price must survive as 0: %+v", free.Pricing)
	}
}

func TestPricingShapeValidationAcceptsModelsJSONAndRejectsBadValues(t *testing.T) {
	valid := map[string]any{"pricing": map[string]any{
		"currency": "USD",
		"unit":     "per_1m_tokens",
		"baseline": map[string]any{"input": 1.0, "output": 2.0, "cacheRead": 0.1},
		"tiers": []any{
			map[string]any{"minContextTokens": 1000, "baseline": map[string]any{"input": 2.0}, "source": "models.dev"},
		},
		"source": "models.dev",
		"raw":    map[string]any{"modelsDev": map[string]any{"input": 1.0}},
		"free":   false,
		"notes":  "list",
	}}
	if err := validateModelConfigMap(valid); err != nil {
		t.Fatalf("valid models-json pricing shape rejected: %v", err)
	}
	decoded, err := decodeModelConfig(valid)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Pricing == nil || decoded.Pricing.Baseline == nil || len(decoded.Pricing.Tiers) != 1 {
		t.Fatalf("decoded pricing = %+v", decoded.Pricing)
	}
	badCases := []struct {
		name    string
		pricing map[string]any
		wantErr string
	}{
		{name: "bad unit", pricing: map[string]any{"unit": "per_token"}, wantErr: "unit must be"},
		{name: "baseline not object", pricing: map[string]any{"baseline": "cheap"}, wantErr: "baseline must be an object"},
		{name: "baseline unknown field", pricing: map[string]any{"baseline": map[string]any{"inputPrice": 1}}, wantErr: `unknown field "inputPrice"`},
		{name: "baseline empty", pricing: map[string]any{"baseline": map[string]any{}}, wantErr: "at least one price field"},
		{name: "baseline negative", pricing: map[string]any{"baseline": map[string]any{"rule": -1}}, wantErr: `unknown field "rule"`},
		{name: "tiers not array", pricing: map[string]any{"tiers": map[string]any{}}, wantErr: "tiers must be an array"},
		{name: "tier missing threshold", pricing: map[string]any{"tiers": []any{map[string]any{"baseline": map[string]any{"input": 1}, "source": "models.dev"}}}, wantErr: "minContextTokens is required"},
		{name: "tier negative threshold", pricing: map[string]any{"tiers": []any{map[string]any{"minContextTokens": -1, "baseline": map[string]any{"input": 1}, "source": "models.dev"}}}, wantErr: "non-negative integer"},
		{name: "tier missing baseline", pricing: map[string]any{"tiers": []any{map[string]any{"minContextTokens": 1, "source": "models.dev"}}}, wantErr: "baseline is required"},
		{name: "tiers unsorted", pricing: map[string]any{"tiers": []any{
			map[string]any{"minContextTokens": 2, "baseline": map[string]any{"input": 1}, "source": "models.dev"},
			map[string]any{"minContextTokens": 1, "baseline": map[string]any{"input": 1}, "source": "models.dev"},
		}}, wantErr: "strictly ascending"},
		{name: "source not string", pricing: map[string]any{"source": 7}, wantErr: "source must be"},
		{name: "raw not object", pricing: map[string]any{"raw": []any{1}}, wantErr: "raw must be an object"},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateModelConfigMap(map[string]any{"pricing": tc.pricing})
			if err == nil {
				t.Fatal("bad pricing accepted")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %q, want %q", err.Error(), tc.wantErr)
			}
		})
	}
}

func TestSnapshotFactsEnrichResolvedModelAndExactRulesWin(t *testing.T) {
	resolution := resolveFrom(t, EmbeddedBuiltin(), Overlay{})
	model := mustFindModel(t, resolution, "openrouter", "openai/gpt-5")
	if model.Properties.ContextWindow != 400000 {
		t.Fatalf("contextWindow = %d, want snapshot 400000", model.Properties.ContextWindow)
	}
	if !model.Properties.InputFormat.Text || !model.Properties.InputFormat.Image || !model.Properties.InputFormat.PDF ||
		model.Properties.InputFormat.Audio || model.Properties.InputFormat.Video {
		t.Fatalf("inputFormat = %+v", model.Properties.InputFormat)
	}
	if !model.Properties.OutputFormat.Text || model.Properties.OutputFormat.Image {
		t.Fatalf("outputFormat = %+v", model.Properties.OutputFormat)
	}
	if !model.Properties.SupportsToolCall || !model.Properties.SupportsJSONSchemaOutput {
		t.Fatalf("tool flags = %+v", model.Properties)
	}
	if model.Options.MaxOutputTokens.Max != 128000 {
		t.Fatalf("maxOutputTokens = %d, want 128000", model.Options.MaxOutputTokens.Max)
	}
	if model.Pricing == nil || model.Pricing.Currency != "USD" || model.Pricing.Unit != "per_1m_tokens" ||
		model.Pricing.Source != "models.dev" {
		t.Fatalf("pricing = %+v", model.Pricing)
	}
	if model.Pricing.Input == nil || *model.Pricing.Input != 1.25 || model.Pricing.Output == nil || *model.Pricing.Output != 10 ||
		model.Pricing.CacheRead == nil || *model.Pricing.CacheRead != 0.125 {
		t.Fatalf("flat pricing = %+v", model.Pricing)
	}
	if model.Pricing.Baseline == nil || model.Pricing.Baseline.Input == nil || *model.Pricing.Baseline.Input != 1.25 {
		t.Fatalf("baseline = %+v", model.Pricing.Baseline)
	}
	if len(model.Pricing.Raw) == 0 || model.Pricing.Raw["openrouter"] == nil {
		t.Fatalf("raw pricing provenance = %+v", model.Pricing.Raw)
	}
	if model.Taxonomy == nil || model.Taxonomy.Kind != ProviderKindLLM ||
		model.Taxonomy.Source != TaxonomySourceDeclared || !model.Taxonomy.Has(SubcategoryChat) ||
		!model.Taxonomy.Has(SubcategoryReasoning) || !model.Taxonomy.Has(SubcategoryVision) {
		t.Fatalf("taxonomy = %+v", model.Taxonomy)
	}
	if model.Baseline {
		t.Fatal("a snapshot-named model is an exact catalog fact, not a baseline heuristic")
	}
	if !model.Executable || !model.Selectable {
		t.Fatalf("snapshot model not executable/selectable: %v", issueMessages(model.Issues))
	}
	if line := model.EffectivePrice(500000); line.Input == nil || *line.Input != 1.25 || *line.Output != 10 {
		t.Fatalf("EffectivePrice = %+v", line)
	}

	// An exact user rule stays stronger than the snapshot layer.
	overlay := mustOverlay(t, map[string]any{
		"providerModelRules": []any{
			map[string]any{
				"providerId": "openrouter",
				"modelId":    "openai/gpt-5",
				"config": map[string]any{
					"properties": map[string]any{"contextWindow": 123456},
					"pricing":    map[string]any{"input": 9.5},
				},
			},
		},
	}, LegacyAgent{})
	overridden := mustFindModel(t, resolveFrom(t, EmbeddedBuiltin(), overlay), "openrouter", "openai/gpt-5")
	if overridden.Properties.ContextWindow != 123456 {
		t.Fatalf("exact rule context = %d", overridden.Properties.ContextWindow)
	}
	if overridden.Pricing.Input == nil || *overridden.Pricing.Input != 9.5 {
		t.Fatalf("exact rule pricing = %+v", overridden.Pricing)
	}
	if line := overridden.EffectivePrice(500000); line.Input == nil || *line.Input != 9.5 {
		t.Fatalf("effective price with legacy exact override = %+v", line)
	}

	// An exact models-json shape baseline override also wins and mirrors to the
	// legacy flat fields.
	overlay2 := mustOverlay(t, map[string]any{
		"providerModelRules": []any{
			map[string]any{
				"providerId": "openrouter",
				"modelId":    "openai/gpt-5",
				"config": map[string]any{
					"pricing": map[string]any{"baseline": map[string]any{"input": 2.25}},
				},
			},
		},
	}, LegacyAgent{})
	overridden2 := mustFindModel(t, resolveFrom(t, EmbeddedBuiltin(), overlay2), "openrouter", "openai/gpt-5")
	if overridden2.Pricing.Input == nil || *overridden2.Pricing.Input != 2.25 ||
		overridden2.Pricing.Baseline == nil || overridden2.Pricing.Baseline.Input == nil || *overridden2.Pricing.Baseline.Input != 2.25 {
		t.Fatalf("exact baseline override = %+v", overridden2.Pricing)
	}
}

func TestCatalogPatchInTenantDocumentChangesResolvedModel(t *testing.T) {
	doc := map[string]any{
		"providers": []any{
			map[string]any{"id": "openai", "modelIds": []any{"gpt-5.2"}},
		},
		"catalogPatch": map[string]any{
			"patchVersion": "1",
			"overrides": []any{
				map[string]any{
					"provider": "openai",
					"id":       "gpt-5.2",
					"set": map[string]any{
						"capabilities":  map[string]any{"contextWindow": 512000},
						"subcategories": []any{"chat", "vision"},
						"pricing":       map[string]any{"baseline": map[string]any{"input": 1.5}},
					},
				},
			},
		},
	}
	overlay := mustOverlay(t, doc, LegacyAgent{})
	resolution := resolveFrom(t, EmbeddedBuiltin(), overlay)
	model := mustFindModel(t, resolution, "openai", "gpt-5.2")
	if model.Properties.ContextWindow != 512000 {
		t.Fatalf("patched context = %d", model.Properties.ContextWindow)
	}
	if model.Pricing == nil || model.Pricing.Input == nil || *model.Pricing.Input != 1.5 {
		t.Fatalf("patched flat input = %+v", model.Pricing)
	}
	if model.Pricing.Baseline == nil || model.Pricing.Baseline.Input == nil || *model.Pricing.Baseline.Input != 1.5 {
		t.Fatalf("patched baseline input = %+v", model.Pricing.Baseline)
	}
	if model.Pricing.Output == nil || *model.Pricing.Output != 14 {
		t.Fatalf("patched output must keep upstream value: %+v", model.Pricing)
	}
	if model.Pricing.Source != "models.dev" || model.Pricing.Unit != "per_1m_tokens" || len(model.Pricing.Raw) == 0 {
		t.Fatalf("patched provenance = %+v", model.Pricing)
	}
	if model.Taxonomy == nil || model.Taxonomy.Kind != ProviderKindLLM || model.Taxonomy.Has(SubcategoryReasoning) ||
		!model.Taxonomy.Has(SubcategoryChat) || !model.Taxonomy.Has(SubcategoryVision) {
		t.Fatalf("patched taxonomy = %+v", model.Taxonomy)
	}
	original, _ := EmbeddedModelSnapshot().FindModel("openai", "gpt-5.2")
	if original.Pricing.Baseline.Input == nil || *original.Pricing.Baseline.Input != 1.75 {
		t.Fatal("tenant catalogPatch leaked into the embedded snapshot")
	}
}

func TestBadCatalogPatchInOverlayFailsClosed(t *testing.T) {
	docs := []struct {
		name    string
		raw     string
		wantErr string
	}{
		{
			name:    "structural field",
			raw:     `{"catalogPatch":{"patchVersion":"1","overrides":[{"provider":"openrouter","id":"anthropic/claude-haiku-5.5","set":{"provider":"other"}}]}}`,
			wantErr: "catalogPatch",
		},
		{
			name:    "missing target",
			raw:     `{"catalogPatch":{"patchVersion":"1","overrides":[{"provider":"openrouter","id":"ghost","set":{"displayName":"x"}}]}}`,
			wantErr: "patch target not found",
		},
		{
			name:    "invalid merged model",
			raw:     `{"catalogPatch":{"patchVersion":"1","overrides":[{"provider":"openrouter","id":"anthropic/claude-haiku-5.5","set":{"pricing":{"baseline":{"input":-1}}}}]}}`,
			wantErr: "must be non-negative",
		},
		{
			name:    "wrong version",
			raw:     `{"catalogPatch":{"patchVersion":"2","overrides":[]}}`,
			wantErr: "patchVersion",
		},
		{
			name:    "not an object",
			raw:     `{"catalogPatch":"nope"}`,
			wantErr: "catalogPatch",
		},
	}
	for _, tc := range docs {
		t.Run(tc.name, func(t *testing.T) {
			_, err := OverlayFromDocument([]byte(tc.raw), LegacyAgent{})
			if err == nil {
				t.Fatal("bad catalogPatch accepted")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %q, want %q", err.Error(), tc.wantErr)
			}
		})
	}
	// A null catalogPatch is absence; a valid patch-only document is configured.
	overlay, err := OverlayFromDocument([]byte(`{"catalogPatch":null}`), LegacyAgent{})
	if err != nil {
		t.Fatalf("null catalogPatch rejected: %v", err)
	}
	if overlay.snapshot != nil {
		t.Fatal("null catalogPatch installed a patched snapshot")
	}
	if !ModelsDocumentConfigured([]byte(`{"catalogPatch":{"patchVersion":"1","overrides":[]}}`)) {
		t.Fatal("catalogPatch did not count as configured")
	}
	if ModelsDocumentConfigured([]byte(`{"catalogPatch":null}`)) {
		t.Fatal("null catalogPatch counted as configured")
	}
}

func TestResolvedSnapshotPricingJSONExposesModelsJSONShape(t *testing.T) {
	overlay := mustOverlay(t, map[string]any{
		"providers": []any{
			map[string]any{"id": "openrouter", "modelIds": []any{"anthropic/claude-haiku-5.5"}},
		},
	}, LegacyAgent{})
	model := mustFindModel(t, resolveFrom(t, EmbeddedBuiltin(), overlay), "openrouter", "anthropic/claude-haiku-5.5")
	raw, err := json.Marshal(model)
	if err != nil {
		t.Fatal(err)
	}
	var projected map[string]any
	if err := json.Unmarshal(raw, &projected); err != nil {
		t.Fatal(err)
	}
	block, ok := projected["pricing"].(map[string]any)
	if !ok {
		t.Fatalf("pricing block missing: %s", raw)
	}
	if block["currency"] != "USD" || block["unit"] != "per_1m_tokens" {
		t.Fatalf("pricing metadata = %v", block)
	}
	if block["input"] != 0.1 || block["output"] != 0.5 {
		t.Fatalf("legacy flat fields = %v", block)
	}
	baseline, ok := block["baseline"].(map[string]any)
	if !ok || baseline["input"] != 0.1 {
		t.Fatalf("baseline block = %v", block["baseline"])
	}
	tiers, ok := block["tiers"].([]any)
	if !ok || len(tiers) != 1 {
		t.Fatalf("tiers block = %v", block["tiers"])
	}
	first, _ := tiers[0].(map[string]any)
	if first["minContextTokens"] != float64(100000) {
		t.Fatalf("tier = %v", first)
	}
	if block["raw"] == nil {
		t.Fatal("raw provenance absent from projection")
	}
	taxonomy, ok := projected["taxonomy"].(map[string]any)
	if !ok || taxonomy["kind"] != "llm" || taxonomy["source"] != "declared" {
		t.Fatalf("taxonomy projection = %v", projected["taxonomy"])
	}
}

func TestSnapshotModelFeedsProbeCatalogFacts(t *testing.T) {
	facts, named := CatalogModelFacts("openai", APITypeOpenAIResponses, "gpt-5.2")
	if !named {
		t.Fatal("the embedded snapshot must name openai/gpt-5.2")
	}
	if facts.ContextWindow != 400000 || facts.MaxOutputTokens != 128000 {
		t.Fatalf("snapshot probe facts = %+v", facts)
	}
	if facts.Reasoning == nil || !facts.Reasoning.Supported {
		t.Fatalf("snapshot reasoning = %+v", facts.Reasoning)
	}
	if facts.SupportsTools == nil || !*facts.SupportsTools {
		t.Fatalf("snapshot tools = %+v", facts.SupportsTools)
	}
	if len(facts.InputModalities) != 2 || facts.InputModalities[0] != "text" || facts.InputModalities[1] != "image" {
		t.Fatalf("snapshot modalities = %v", facts.InputModalities)
	}
	rows := BuildProbeModels("openai", APITypeOpenAIResponses, []ProbeModelInput{{ModelID: "gpt-5.2"}})
	if len(rows) != 1 || rows[0].Source != ProbeSourceCatalog || rows[0].ContextWindow != 400000 {
		t.Fatalf("probe row = %+v", rows)
	}
}

func TestPricingCloneDeepCopiesSnapshotFields(t *testing.T) {
	pricing := &Pricing{
		Currency: "USD",
		Unit:     "per_1m_tokens",
		Baseline: &PriceLine{Input: floatPtr(1), Output: floatPtr(2)},
		Tiers: []PriceTier{
			{MinContextTokens: 100000, Baseline: PriceLine{Input: floatPtr(1.5)}, Source: "models.dev"},
		},
		Source: "models.dev",
		Raw:    map[string]any{"modelsDev": map[string]any{"input": 1.0}},
	}
	clone := clonePricing(pricing)
	*clone.Baseline.Input = 99
	clone.Tiers[0].Baseline.Input = floatPtr(9)
	clone.Tiers[0].MinContextTokens = 1
	clone.Raw["modelsDev"].(map[string]any)["input"] = 9.0
	if *pricing.Baseline.Input != 1 || *pricing.Tiers[0].Baseline.Input != 1.5 ||
		pricing.Tiers[0].MinContextTokens != 100000 || pricing.Raw["modelsDev"].(map[string]any)["input"] != 1.0 {
		t.Fatalf("clonePricing shares state with the original: %+v", pricing)
	}
}
