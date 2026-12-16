package modelcfg

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func minimalSnapshotDoc() map[string]any {
	return map[string]any{
		"$schema":       "https://raw.githubusercontent.com/jixoai/models-json/main/schema/v1/models-catalog.schema.json",
		"schemaVersion": "1",
		"sources": []any{
			map[string]any{
				"id":         "models.dev",
				"url":        "https://models.dev/api.json?type=all",
				"status":     "available",
				"sha256":     strings.Repeat("a", 64),
				"bytes":      100,
				"license":    "MIT",
				"licenseUrl": "https://example.invalid/LICENSE",
			},
		},
		"taxonomy": map[string]any{
			"kinds": []any{
				map[string]any{"kind": "llm", "subcategories": []any{"chat", "reasoning", "vision"}},
				map[string]any{"kind": "realtime", "subcategories": []any{"voice"}},
				map[string]any{"kind": "image", "subcategories": []any{"t2i", "i2i"}},
				map[string]any{"kind": "audio", "subcategories": []any{"asr", "tts"}},
				map[string]any{"kind": "embedding", "subcategories": []any{"text"}},
				map[string]any{"kind": "systemone", "subcategories": []any{"moderation", "guardrail", "classification", "rerank", "scoring"}},
				map[string]any{"kind": "video", "subcategories": []any{"t2v", "i2v"}},
			},
			"deferredPolicy": "first-class only",
		},
		"providers": []any{
			map[string]any{"id": "p", "name": "P", "api": "https://p.example/v1", "doc": "https://p.example", "env": []any{"P_KEY"}, "npm": "@ai-sdk/openai-compatible"},
		},
		"models": []any{minimalSnapshotModel()},
	}
}

func minimalSnapshotModel() map[string]any {
	return map[string]any{
		"provider":      "p",
		"id":            "m",
		"displayName":   "M",
		"family":        nil,
		"kind":          "llm",
		"subcategories": []any{"chat"},
		"capabilities": map[string]any{
			"modalities":          map[string]any{"input": []any{"text"}, "output": []any{"text"}},
			"contextWindow":       1000,
			"maxOutput":           100,
			"reasoning":           true,
			"toolCall":            true,
			"structuredOutput":    true,
			"attachment":          false,
			"temperature":         true,
			"openWeights":         false,
			"knowledgeCutoff":     nil,
			"releaseDate":         "2026-01-01",
			"lastUpdated":         "2026-01-01",
			"status":              nil,
			"supportedParameters": []any{},
		},
		"pricing": map[string]any{
			"currency": "USD",
			"unit":     "per_1m_tokens",
			"baseline": map[string]any{"input": 1.0, "output": 2.0, "cacheRead": 0.1},
			"tiers": []any{
				map[string]any{"minContextTokens": 1000, "baseline": map[string]any{"input": 2.0}, "source": "models.dev"},
			},
			"source": "models.dev",
			"raw":    map[string]any{"modelsDev": map[string]any{"input": 1.0}},
		},
		"sources": []any{"models.dev"},
	}
}

func snapshotBytes(t *testing.T, mutate func(map[string]any)) []byte {
	t.Helper()
	doc := minimalSnapshotDoc()
	if mutate != nil {
		mutate(doc)
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal snapshot fixture: %v", err)
	}
	return raw
}

func TestEmbeddedModelSnapshotMatchesPinnedManifest(t *testing.T) {
	manifest := EmbeddedModelSnapshotManifest()
	if manifest.Source.Repository != "https://github.com/jixoai/models-json" {
		t.Fatalf("repository = %q", manifest.Source.Repository)
	}
	if manifest.Source.Commit != "738a1da72b0e2793fb9228814681eb6286908b4b" {
		t.Fatalf("pinned commit = %q", manifest.Source.Commit)
	}
	if manifest.Source.SHA256 != "2c4c8c801a129fe0b95c758b0b829c44ebaac71566b0a8c3770395c45ab989f0" {
		t.Fatalf("pinned source sha256 = %q", manifest.Source.SHA256)
	}
	if manifest.Source.Bytes != 14170020 {
		t.Fatalf("pinned source bytes = %d", manifest.Source.Bytes)
	}
	if manifest.Snapshot.Providers != 332 || manifest.Snapshot.Models != 10381 {
		t.Fatalf("manifest counts = %d/%d, want 332/10381", manifest.Snapshot.Providers, manifest.Snapshot.Models)
	}
	snapshot := EmbeddedModelSnapshot()
	providers, models := snapshot.Counts()
	if providers != 332 || models != 10381 {
		t.Fatalf("snapshot counts = %d/%d, want 332/10381", providers, models)
	}
	if len(snapshot.Providers()) != 332 || len(snapshot.Models()) != 10381 {
		t.Fatalf("snapshot slices = %d/%d", len(snapshot.Providers()), len(snapshot.Models()))
	}
	if got, ok := snapshot.Manifest(); !ok || got.Source.Commit != manifest.Source.Commit ||
		got.Artifact.SHA256 != manifest.Artifact.SHA256 {
		t.Fatalf("snapshot manifest = %+v, %v", got, ok)
	}
	if snapshot.SchemaRef() != "https://raw.githubusercontent.com/jixoai/models-json/main/schema/v1/models-catalog.schema.json" {
		t.Fatalf("schemaRef = %q", snapshot.SchemaRef())
	}
	sources := snapshot.Sources()
	if len(sources) != 2 || sources[0].ID != "models.dev" || sources[1].ID != "openrouter-models-json" {
		t.Fatalf("sources = %+v", sources)
	}
	if sources[0].SHA256 != "b4a3e9e08fc247fc7b04764fc4206b74c0899b0473d1ebec59ad946078c60652" {
		t.Fatalf("models.dev source sha = %q", sources[0].SHA256)
	}
	// The embedded artifact is a deterministic gzip envelope: fixed header,
	// mtime 0, OS 255, XFL 9.
	header := embeddedModelSnapshotGzip[:10]
	wantHeader := []byte{0x1f, 0x8b, 0x08, 0x00, 0, 0, 0, 0, 0x02, 0xff}
	if !bytes.Equal(header, wantHeader) {
		t.Fatalf("gzip header = % x, want % x", header, wantHeader)
	}
	if manifest.Artifact.SHA256 != sha256Hex(embeddedModelSnapshotGzip) {
		t.Fatalf("artifact sha %s does not match embedded bytes %s", manifest.Artifact.SHA256, sha256Hex(embeddedModelSnapshotGzip))
	}

	model, ok := snapshot.FindModel("openrouter", "anthropic/claude-haiku-5.5")
	if !ok {
		t.Fatal("pinned snapshot must contain openrouter/anthropic/claude-haiku-5.5")
	}
	if model.Kind != "llm" || len(model.Subcategories) != 3 {
		t.Fatalf("sample model = %+v", model)
	}
	if len(model.Pricing.Tiers) != 1 || model.Pricing.Tiers[0].MinContextTokens != 100000 {
		t.Fatalf("sample model pricing tiers = %+v", model.Pricing.Tiers)
	}
	if _, ok := snapshot.FindModel("openrouter", "no-such-model"); ok {
		t.Fatal("unknown model resolved")
	}
}

func TestEmbeddedSnapshotRawRoundTripThroughValidator(t *testing.T) {
	raw, err := gunzipModelSnapshot(embeddedModelSnapshotGzip)
	if err != nil {
		t.Fatalf("gunzip: %v", err)
	}
	if got := sha256Hex(raw); got != EmbeddedModelSnapshotManifest().Source.SHA256 {
		t.Fatalf("decompressed sha256 = %q", got)
	}
	reloaded, err := LoadModelSnapshot(raw)
	if err != nil {
		t.Fatalf("LoadModelSnapshot: %v", err)
	}
	providers, models := reloaded.Counts()
	if providers != 332 || models != 10381 {
		t.Fatalf("reloaded counts = %d/%d", providers, models)
	}
	original := EmbeddedModelSnapshot().Models()
	loaded := reloaded.Models()
	if len(original) != len(loaded) {
		t.Fatalf("model slices differ: %d vs %d", len(original), len(loaded))
	}
	reencoded, err := json.Marshal(loaded[0])
	if err != nil {
		t.Fatal(err)
	}
	originalEncoded, err := json.Marshal(original[0])
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(reencoded, originalEncoded) {
		t.Fatalf("first model roundtrip differs:\n got %s\nwant %s", reencoded, originalEncoded)
	}
}

func TestSnapshotTaxonomyMapsToSevenKinds(t *testing.T) {
	snapshot := EmbeddedModelSnapshot()
	taxonomy := snapshot.Taxonomy()
	if len(taxonomy.Kinds) != 7 {
		t.Fatalf("taxonomy kinds = %d", len(taxonomy.Kinds))
	}
	wantOrder := []string{"llm", "realtime", "image", "audio", "embedding", "systemone", "video"}
	for i, row := range taxonomy.Kinds {
		if row.Kind != wantOrder[i] {
			t.Fatalf("taxonomy.kinds[%d] = %q, want %q", i, row.Kind, wantOrder[i])
		}
		kind, err := ParseProviderKind(row.Kind)
		if err != nil {
			t.Fatal(err)
		}
		for _, rawSub := range row.Subcategories {
			if _, err := DeclaredSubcategory(kind, rawSub); err != nil {
				t.Fatalf("taxonomy subcategory %q: %v", rawSub, err)
			}
			parsed := Subcategory(rawSub)
			if parsed.Kind() != kind {
				t.Fatalf("subcategory %q owner = %q, want %q", rawSub, parsed.Kind(), kind)
			}
		}
	}
	wantCounts := map[ProviderKind]int{
		ProviderKindLLM: 9856, ProviderKindImage: 174, ProviderKindAudio: 78, ProviderKindVideo: 67,
		ProviderKindEmbedding: 79, ProviderKindSystemOne: 118, ProviderKindRealtime: 9,
	}
	gotCounts := map[ProviderKind]int{}
	for _, model := range snapshot.Models() {
		tax := model.Taxonomy()
		if tax.Kind == "" || !tax.Kind.Valid() {
			t.Fatalf("model %s/%s taxonomy kind %q is not valid", model.Provider, model.ID, tax.Kind)
		}
		if tax.Source != TaxonomySourceDeclared {
			t.Fatalf("model %s/%s taxonomy source = %q, want declared", model.Provider, model.ID, tax.Source)
		}
		for _, sub := range tax.Subcategories {
			if !sub.FirstClass() || sub.Kind() != tax.Kind {
				t.Fatalf("model %s/%s taxonomy %+v has invalid subcategory %q", model.Provider, model.ID, tax, sub)
			}
		}
		gotCounts[tax.Kind]++
	}
	for kind, want := range wantCounts {
		if got := gotCounts[kind]; got != want {
			t.Fatalf("kind %q count = %d, want %d", kind, got, want)
		}
	}
}

func TestLoadModelSnapshotStrictValidation(t *testing.T) {
	if _, err := LoadModelSnapshot(snapshotBytes(t, nil)); err != nil {
		t.Fatalf("minimal valid snapshot rejected: %v", err)
	}
	firstModel := func(doc map[string]any) map[string]any {
		return doc["models"].([]any)[0].(map[string]any)
	}
	modelCaps := func(doc map[string]any) map[string]any {
		return firstModel(doc)["capabilities"].(map[string]any)
	}
	modelPricing := func(doc map[string]any) map[string]any {
		return firstModel(doc)["pricing"].(map[string]any)
	}
	tests := []struct {
		name    string
		mutate  func(map[string]any)
		wantErr string
	}{
		{name: "missing schema version", mutate: func(d map[string]any) { delete(d, "schemaVersion") }, wantErr: `required field "schemaVersion"`},
		{name: "wrong schema version", mutate: func(d map[string]any) { d["schemaVersion"] = "2" }, wantErr: `schemaVersion`},
		{name: "unknown top level", mutate: func(d map[string]any) { d["extra"] = true }, wantErr: `unknown field "extra"`},
		{name: "missing model family key", mutate: func(d map[string]any) { delete(firstModel(d), "family") }, wantErr: `required field "family"`},
		{name: "unknown model key", mutate: func(d map[string]any) { firstModel(d)["color"] = "red" }, wantErr: `unknown field "color"`},
		{name: "missing capabilities contextWindow", mutate: func(d map[string]any) { delete(modelCaps(d), "contextWindow") }, wantErr: `required field "contextWindow"`},
		{name: "unknown capability field", mutate: func(d map[string]any) { modelCaps(d)["vision"] = true }, wantErr: `unknown field "vision"`},
		{name: "empty input modalities", mutate: func(d map[string]any) {
			modelCaps(d)["modalities"] = map[string]any{"input": []any{}, "output": []any{"text"}}
		}, wantErr: "input must not be empty"},
		{name: "unknown modality", mutate: func(d map[string]any) {
			modelCaps(d)["modalities"] = map[string]any{"input": []any{"smell"}, "output": []any{"text"}}
		}, wantErr: "not a known modality"},
		{name: "negative context", mutate: func(d map[string]any) { modelCaps(d)["contextWindow"] = -1 }, wantErr: "contextWindow must be non-negative"},
		{name: "unknown kind", mutate: func(d map[string]any) { firstModel(d)["kind"] = "hologram" }, wantErr: `not a provider kind`},
		{name: "wrong kind subcategory", mutate: func(d map[string]any) { firstModel(d)["subcategories"] = []any{"t2i"} }, wantErr: "belongs to kind"},
		{name: "missing pricing source key", mutate: func(d map[string]any) { delete(modelPricing(d), "source") }, wantErr: `required field "source"`},
		{name: "pricing wrong currency", mutate: func(d map[string]any) { modelPricing(d)["currency"] = "EUR" }, wantErr: "currency"},
		{name: "pricing wrong unit", mutate: func(d map[string]any) { modelPricing(d)["unit"] = "per_1k_tokens" }, wantErr: "unit"},
		{name: "baseline null with source", mutate: func(d map[string]any) { modelPricing(d)["baseline"] = nil }, wantErr: "source must be null when baseline is null"},
		{name: "tiers unsorted", mutate: func(d map[string]any) {
			modelPricing(d)["tiers"] = []any{
				map[string]any{"minContextTokens": 2000, "baseline": map[string]any{"input": 2.0}, "source": "models.dev"},
				map[string]any{"minContextTokens": 1000, "baseline": map[string]any{"input": 1.5}, "source": "models.dev"},
			}
		}, wantErr: "strictly ascending"},
		{name: "tier missing baseline", mutate: func(d map[string]any) {
			modelPricing(d)["tiers"] = []any{map[string]any{"minContextTokens": 1000, "source": "models.dev"}}
		}, wantErr: `required field "baseline"`},
		{name: "tier unknown source", mutate: func(d map[string]any) {
			modelPricing(d)["tiers"] = []any{map[string]any{"minContextTokens": 1000, "baseline": map[string]any{"input": 2.0}, "source": "somewhere"}}
		}, wantErr: "not an upstream source"},
		{name: "negative price", mutate: func(d map[string]any) {
			modelPricing(d)["baseline"] = map[string]any{"input": -1.0}
		}, wantErr: "must be non-negative"},
		{name: "model unknown provider", mutate: func(d map[string]any) { firstModel(d)["provider"] = "ghost" }, wantErr: "not in providers"},
		{name: "duplicate provider", mutate: func(d map[string]any) {
			d["providers"] = append(d["providers"].([]any), d["providers"].([]any)[0])
		}, wantErr: "duplicated"},
		{name: "duplicate model target", mutate: func(d map[string]any) {
			d["models"] = append(d["models"].([]any), minimalSnapshotModel())
		}, wantErr: "duplicated"},
		{name: "duplicate subcategory", mutate: func(d map[string]any) {
			firstModel(d)["subcategories"] = []any{"chat", "chat"}
		}, wantErr: "duplicated"},
		{name: "unknown model source", mutate: func(d map[string]any) { firstModel(d)["sources"] = []any{"elsewhere"} }, wantErr: "not an upstream source"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := LoadModelSnapshot(snapshotBytes(t, test.mutate))
			if err == nil {
				t.Fatal("snapshot was accepted")
			}
			if !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("error = %q, want substring %q", err.Error(), test.wantErr)
			}
		})
	}
}

func TestSnapshotPatchExampleValidatesAndMerges(t *testing.T) {
	example, err := os.ReadFile("catalog/models-json.example.patch.json")
	if err != nil {
		t.Fatalf("read example patch: %v", err)
	}
	base := EmbeddedModelSnapshot()
	patched, err := base.ApplyPatch(example)
	if err != nil {
		t.Fatalf("example patch rejected: %v", err)
	}
	if p, m := patched.Counts(); p != 332 || m != 10381 {
		t.Fatalf("patched counts = %d/%d, want 332/10381", p, m)
	}

	// First override: partial baseline merge keeps output and cache prices.
	gpt, ok := patched.FindModel("openai", "gpt-5.2")
	if !ok || gpt.Pricing.Baseline == nil || gpt.Pricing.Baseline.Input == nil || *gpt.Pricing.Baseline.Input != 1.5 {
		t.Fatalf("gpt-5.2 baseline input after patch = %+v", gpt.Pricing)
	}
	if gpt.Pricing.Baseline.Output == nil || *gpt.Pricing.Baseline.Output != 14 ||
		gpt.Pricing.Baseline.CacheRead == nil || *gpt.Pricing.Baseline.CacheRead != 0.175 {
		t.Fatalf("gpt-5.2 sibling baseline fields lost: %+v", gpt.Pricing.Baseline)
	}
	if original, _ := base.FindModel("openai", "gpt-5.2"); original.Pricing.Baseline.Input == nil || *original.Pricing.Baseline.Input != 1.75 {
		t.Fatal("ApplyPatch mutated the embedded snapshot")
	}

	// Second override: embeddings contract price.
	embed, _ := patched.FindModel("openai", "text-embedding-3-small")
	if embed.Pricing.Baseline == nil || embed.Pricing.Baseline.Input == nil || *embed.Pricing.Baseline.Input != 0.01 {
		t.Fatalf("embedding price = %+v", embed.Pricing)
	}

	// Third override: arrays replace wholesale, so the tier list is exactly the
	// patch's one tier.
	haiku, _ := patched.FindModel("openrouter", "anthropic/claude-haiku-5.5")
	if len(haiku.Pricing.Tiers) != 1 {
		t.Fatalf("patched tiers = %+v, want exactly one replaced tier", haiku.Pricing.Tiers)
	}
	tier := haiku.Pricing.Tiers[0]
	if tier.MinContextTokens != 200000 || tier.Source != "openrouter-models-json" ||
		tier.Baseline.Input == nil || *tier.Baseline.Input != 0.5 || tier.Baseline.Output == nil || *tier.Baseline.Output != 2.5 {
		t.Fatalf("replaced tier = %+v", tier)
	}
	if haiku.Pricing.Baseline == nil || *haiku.Pricing.Baseline.Input != 0.1 || *haiku.Pricing.Baseline.Output != 0.5 {
		t.Fatalf("patched haiku baseline = %+v", haiku.Pricing.Baseline)
	}
	if len(haiku.Pricing.Raw) == 0 {
		t.Fatal("patch lost raw upstream pricing provenance")
	}
}

func TestSnapshotPatchMergeSemanticsAndImmutableFields(t *testing.T) {
	base := EmbeddedModelSnapshot()
	original, _ := base.FindModel("openrouter", "anthropic/claude-haiku-5.5")
	patch := []byte(`{
		"patchVersion": "1",
		"overrides": [{
			"provider": "openrouter",
			"id": "anthropic/claude-haiku-5.5",
			"set": {
				"displayName": "Claude Haiku 5.5 Local",
				"family": "claude-haiku-local",
				"subcategories": ["chat", "vision"],
				"capabilities": {"contextWindow": 500000, "toolCall": false, "reasoning": null},
				"pricing": {
					"baseline": {"input": 0.2},
					"tiers": [
						{"minContextTokens": 50000, "baseline": {"input": 0.25}, "source": "models.dev"},
						{"minContextTokens": 200000, "baseline": {"output": 1.0}, "source": "models.dev"}
					]
				}
			}
		}]
	}`)
	patched, err := base.ApplyPatch(patch)
	if err != nil {
		t.Fatalf("valid patch rejected: %v", err)
	}
	model, _ := patched.FindModel("openrouter", "anthropic/claude-haiku-5.5")
	if model.DisplayName != "Claude Haiku 5.5 Local" || model.Family == nil || *model.Family != "claude-haiku-local" {
		t.Fatalf("scalar merge = %+v", model)
	}
	if len(model.Subcategories) != 2 || model.Subcategories[0] != "chat" || model.Subcategories[1] != "vision" {
		t.Fatalf("array replacement = %v", model.Subcategories)
	}
	if model.Capabilities.ContextWindow == nil || *model.Capabilities.ContextWindow != 500000 {
		t.Fatalf("nested capabilities merge context = %v", model.Capabilities.ContextWindow)
	}
	if len(model.Capabilities.Modalities.Input) != 3 {
		t.Fatalf("nested capabilities merge lost modalities = %+v", model.Capabilities.Modalities)
	}
	if model.Capabilities.ToolCall == nil || *model.Capabilities.ToolCall {
		t.Fatalf("nested capabilities merge toolCall = %v", model.Capabilities.ToolCall)
	}
	if model.Capabilities.Reasoning != nil {
		t.Fatalf("null reasoning did not delete the member: %v", *model.Capabilities.Reasoning)
	}
	if model.Pricing.Baseline.Input == nil || *model.Pricing.Baseline.Input != 0.2 ||
		model.Pricing.Baseline.Output == nil || *model.Pricing.Baseline.Output != 0.5 {
		t.Fatalf("pricing baseline merge = %+v", model.Pricing.Baseline)
	}
	if len(model.Pricing.Tiers) != 2 || model.Pricing.Tiers[0].MinContextTokens != 50000 || model.Pricing.Tiers[1].MinContextTokens != 200000 {
		t.Fatalf("tier list replacement = %+v", model.Pricing.Tiers)
	}
	if model.Provider != original.Provider || model.ID != original.ID || !equalStringSlices(model.Sources, original.Sources) {
		t.Fatalf("structural provenance changed: %+v vs %+v", model, original)
	}
	if original.DisplayName != "Claude Haiku 5.5" {
		t.Fatal("patch mutated original snapshot")
	}
}

func TestSnapshotPatchBadPatchesFailClosed(t *testing.T) {
	valid := `{"patchVersion":"1","overrides":[{"provider":"openrouter","id":"anthropic/claude-haiku-5.5","set":%s}]}`
	tests := []struct {
		name    string
		patch   string
		wantErr string
	}{
		{name: "invalid JSON", patch: `{`, wantErr: "catalog patch"},
		{name: "not object", patch: `[]`, wantErr: "must be a JSON object"},
		{name: "missing version", patch: `{"overrides":[]}`, wantErr: "patchVersion is required"},
		{name: "wrong version", patch: `{"patchVersion":"2","overrides":[]}`, wantErr: `patchVersion must be "1"`},
		{name: "unknown top field", patch: `{"patchVersion":"1","overrides":[],"extra":true}`, wantErr: `unknown field "extra"`},
		{name: "overrides not array", patch: `{"patchVersion":"1","overrides":{}}`, wantErr: "overrides must be an array"},
		{name: "override not object", patch: `{"patchVersion":"1","overrides":[1]}`, wantErr: "must be an object"},
		{name: "missing provider", patch: `{"patchVersion":"1","overrides":[{"id":"x","set":{"displayName":"x"}}]}`, wantErr: "provider is required"},
		{name: "missing id", patch: `{"patchVersion":"1","overrides":[{"provider":"openrouter","set":{"displayName":"x"}}]}`, wantErr: "id is required"},
		{name: "missing set", patch: `{"patchVersion":"1","overrides":[{"provider":"openrouter","id":"x"}]}`, wantErr: "set is required"},
		{name: "empty set", patch: `{"patchVersion":"1","overrides":[{"provider":"openrouter","id":"anthropic/claude-haiku-5.5","set":{}}]}`, wantErr: "at least one field"},
		{name: "unknown override key", patch: `{"patchVersion":"1","overrides":[{"provider":"openrouter","id":"anthropic/claude-haiku-5.5","set":{"displayName":"x"},"replace":true}]}`, wantErr: `unknown field "replace"`},
		{name: "unknown set field", patch: `{"patchVersion":"1","overrides":[{"provider":"openrouter","id":"anthropic/claude-haiku-5.5","set":{"foo":"x"}}]}`, wantErr: `unknown field "foo"`},
		{name: "target provider immutable", patch: `{"patchVersion":"1","overrides":[{"provider":"openrouter","id":"anthropic/claude-haiku-5.5","set":{"provider":"other"}}]}`, wantErr: "immutable"},
		{name: "target id immutable", patch: `{"patchVersion":"1","overrides":[{"provider":"openrouter","id":"anthropic/claude-haiku-5.5","set":{"id":"other"}}]}`, wantErr: "immutable"},
		{name: "target sources immutable", patch: `{"patchVersion":"1","overrides":[{"provider":"openrouter","id":"anthropic/claude-haiku-5.5","set":{"sources":["models.dev"]}}]}`, wantErr: "immutable"},
		{name: "unknown target provider", patch: `{"patchVersion":"1","overrides":[{"provider":"ghost","id":"x","set":{"displayName":"x"}}]}`, wantErr: "patch target not found"},
		{name: "unknown target id", patch: `{"patchVersion":"1","overrides":[{"provider":"openrouter","id":"ghost","set":{"displayName":"x"}}]}`, wantErr: "patch target not found"},
		{name: "duplicate target", patch: `{"patchVersion":"1","overrides":[{"provider":"openrouter","id":"anthropic/claude-haiku-5.5","set":{"displayName":"a"}},{"provider":"openrouter","id":"anthropic/claude-haiku-5.5","set":{"displayName":"b"}}]}`, wantErr: "duplicate override target"},
		{name: "duplicate key", patch: `{"patchVersion":"1","patchVersion":"1","overrides":[]}`, wantErr: "duplicate key"},
		{name: "invalid kind", patch: strings.Replace(valid, "%s", `{"kind":"hologram"}`, 1), wantErr: "not a provider kind"},
		{name: "wrong kind subcategory", patch: strings.Replace(valid, "%s", `{"subcategories":["t2i"]}`, 1), wantErr: "belongs to kind"},
		{name: "unknown capability field", patch: strings.Replace(valid, "%s", `{"capabilities":{"smell":true}}`, 1), wantErr: `unknown field "smell"`},
		{name: "delete capabilities", patch: strings.Replace(valid, "%s", `{"capabilities":null}`, 1), wantErr: `required field "capabilities"`},
		{name: "delete modalities", patch: strings.Replace(valid, "%s", `{"capabilities":{"modalities":null}}`, 1), wantErr: `required field "modalities"`},
		{name: "delete pricing", patch: strings.Replace(valid, "%s", `{"pricing":null}`, 1), wantErr: `required field "pricing"`},
		{name: "delete pricing baseline", patch: strings.Replace(valid, "%s", `{"pricing":{"baseline":null}}`, 1), wantErr: `required field "baseline"`},
		{name: "baseline null with source", patch: strings.Replace(valid, "%s", `{"pricing":{"baseline":null,"source":null}}`, 1), wantErr: `required field "baseline"`},
		{name: "negative price", patch: strings.Replace(valid, "%s", `{"pricing":{"baseline":{"input":-1}}}`, 1), wantErr: "must be non-negative"},
		{name: "wrong price type", patch: strings.Replace(valid, "%s", `{"pricing":{"baseline":{"input":"cheap"}}}`, 1), wantErr: "cannot unmarshal"},
		{name: "tiers unsorted", patch: strings.Replace(valid, "%s", `{"pricing":{"tiers":[{"minContextTokens":2000,"baseline":{"input":2},"source":"models.dev"},{"minContextTokens":1000,"baseline":{"input":1},"source":"models.dev"}]}}`, 1), wantErr: "strictly ascending"},
		{name: "tier unknown field", patch: strings.Replace(valid, "%s", `{"pricing":{"tiers":[{"minContextTokens":1000,"baseline":{"input":1},"source":"models.dev","extra":1}]}}`, 1), wantErr: `unknown field "extra"`},
		{name: "tier bad source", patch: strings.Replace(valid, "%s", `{"pricing":{"tiers":[{"minContextTokens":1000,"baseline":{"input":1},"source":"nowhere"}]}}`, 1), wantErr: "not an upstream source"},
		{name: "delete model field", patch: strings.Replace(valid, "%s", `{"displayName":null}`, 1), wantErr: `required field "displayName"`},
		{name: "delete required nullable family", patch: strings.Replace(valid, "%s", `{"family":null}`, 1), wantErr: `required field "family"`},
	}
	base := EmbeddedModelSnapshot()
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := base.ApplyPatch([]byte(test.patch))
			if err == nil {
				t.Fatal("bad patch was accepted")
			}
			if !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("error = %q, want substring %q", err.Error(), test.wantErr)
			}
		})
	}
	if model, _ := base.FindModel("openrouter", "anthropic/claude-haiku-5.5"); model.DisplayName != "Claude Haiku 5.5" {
		t.Fatal("failed patch mutated the snapshot")
	}
}

func TestSnapshotPatchValidationHelper(t *testing.T) {
	base := EmbeddedModelSnapshot()
	if err := ValidateModelSnapshotPatched(base, []byte(`{"patchVersion":"1","overrides":[]}`)); err != nil {
		t.Fatalf("empty overrides must be valid: %v", err)
	}
	bad := `{"patchVersion":"1","overrides":[{"provider":"openrouter","id":"anthropic/claude-haiku-5.5","set":{"provider":"x"}}]}`
	if err := ValidateModelSnapshotPatched(base, []byte(bad)); err == nil {
		t.Fatal("immutable field patch accepted")
	}
}

func TestSnapshotStructuralMergeGuardAndRawProvenancePreserved(t *testing.T) {
	base := EmbeddedModelSnapshot()
	original, _ := base.FindModel("openrouter", "anthropic/claude-haiku-5.5")
	originalMap, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeJSONObject(originalMap)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"provider", "id", "sources"} {
		set := map[string]any{field: "mutated"}
		if _, err := mergeSnapshotModel(base, original, set); err == nil || !strings.Contains(err.Error(), "structural provenance") {
			t.Fatalf("structural merge guard accepted %s: %v", field, err)
		}
	}
	if _, ok := decoded["provider"]; !ok {
		t.Fatal("fixture map missing provider")
	}
	patched, err := base.ApplyPatch([]byte(`{
		"patchVersion": "1",
		"overrides": [{"provider": "openrouter", "id": "anthropic/claude-haiku-5.5", "set": {"displayName": "Renamed"}}]
	}`))
	if err != nil {
		t.Fatalf("rename patch: %v", err)
	}
	model, _ := patched.FindModel("openrouter", "anthropic/claude-haiku-5.5")
	if model.DisplayName != "Renamed" {
		t.Fatalf("displayName = %q", model.DisplayName)
	}
	beforeRaw, _ := json.Marshal(original.Pricing.Raw)
	afterRaw, _ := json.Marshal(model.Pricing.Raw)
	if !bytes.Equal(beforeRaw, afterRaw) {
		t.Fatalf("raw provenance changed on unrelated patch:\n got %s\nwant %s", afterRaw, beforeRaw)
	}
}
