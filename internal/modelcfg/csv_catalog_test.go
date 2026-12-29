package modelcfg

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
)

func embeddedCSVBytes(t *testing.T) []byte {
	t.Helper()
	raw, err := gunzipModelSnapshot(embeddedCSVCatalogGzip)
	if err != nil {
		t.Fatalf("gunzip embedded CSV: %v", err)
	}
	return raw
}

// singleRowCSV returns a valid one-row CSV (header + the embedded catalog's
// row at index rowIndex, default 0) so mutation tests start from real data.
func singleRowCSV(t *testing.T, rowIndex int, mutate func(row []string, header []string)) []byte {
	t.Helper()
	raw := embeddedCSVBytes(t)
	records, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
	if err != nil {
		t.Fatalf("read embedded CSV: %v", err)
	}
	if rowIndex+1 >= len(records) {
		t.Fatalf("row index %d out of range", rowIndex)
	}
	header := records[0]
	row := append([]string(nil), records[rowIndex+1]...)
	if mutate != nil {
		mutate(row, header)
	}
	return encodeCSV(t, [][]string{header, row})
}

func embeddedRowIndex(t *testing.T, providerID, modelID string) int {
	t.Helper()
	raw := embeddedCSVBytes(t)
	records, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
	if err != nil {
		t.Fatalf("read embedded CSV: %v", err)
	}
	header := records[0]
	providerCol, idCol := -1, -1
	for i, h := range header {
		if h == "provider" {
			providerCol = i
		}
		if h == "id" {
			idCol = i
		}
	}
	for i, row := range records[1:] {
		if row[providerCol] == providerID && row[idCol] == modelID {
			return i
		}
	}
	t.Fatalf("row %s/%s not found", providerID, modelID)
	return -1
}

func encodeCSV(t *testing.T, records [][]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	writer := csv.NewWriter(&buf)
	writer.UseCRLF = true
	if err := writer.WriteAll(records); err != nil {
		t.Fatalf("write CSV: %v", err)
	}
	return buf.Bytes()
}

func contractWith(t *testing.T, mutate func(contract map[string]any)) []byte {
	t.Helper()
	var contract map[string]any
	if err := json.Unmarshal(embeddedCSVColumnsContract, &contract); err != nil {
		t.Fatalf("decode columns contract: %v", err)
	}
	if mutate != nil {
		mutate(contract)
	}
	raw, err := json.Marshal(contract)
	if err != nil {
		t.Fatalf("marshal columns contract: %v", err)
	}
	return raw
}

func TestEmbeddedCSVCatalogMatchesPinnedManifest(t *testing.T) {
	manifest := EmbeddedCSVCatalogManifest()
	if manifest.Source.Repository != "https://github.com/jixoai/models-json" {
		t.Fatalf("repository = %q", manifest.Source.Repository)
	}
	if manifest.Source.Commit != "df47dbd9e3fc16cab2e09978bb608f3fa9aac996" {
		t.Fatalf("pinned commit = %q", manifest.Source.Commit)
	}
	if manifest.Source.Release != "v2026.12.27.2" {
		t.Fatalf("pinned release = %q", manifest.Source.Release)
	}
	if manifest.Source.SHA256 != "4afc22e70d9158dae42b2186debe07526c49246be6a0cc60ccfc9f9c0811fbf8" {
		t.Fatalf("pinned CSV sha256 = %q", manifest.Source.SHA256)
	}
	if manifest.Source.Bytes != 199507 {
		t.Fatalf("pinned CSV bytes = %d", manifest.Source.Bytes)
	}
	if manifest.Source.Columns.SHA256 != "ffa13cdf927dba9eaafb7cb085363eda2b6224ed3fd7e47fd44d2a6502d61b1d" || manifest.Source.Columns.Bytes != 11536 {
		t.Fatalf("pinned columns contract = %+v", manifest.Source.Columns)
	}
	if manifest.Catalog.Rows != 700 || manifest.Catalog.Columns != 41 || manifest.Catalog.Providers != 42 {
		t.Fatalf("manifest counts = %d/%d/%d, want 700/41/42", manifest.Catalog.Rows, manifest.Catalog.Columns, manifest.Catalog.Providers)
	}
	wantKinds := map[string]int{"llm": 429, "realtime": 27, "image": 71, "audio": 118, "embedding": 6, "systemone": 10, "video": 39}
	for _, row := range manifest.Catalog.Kinds {
		if wantKinds[row.Kind] != row.Count {
			t.Fatalf("kind %q count = %d, want %d", row.Kind, row.Count, wantKinds[row.Kind])
		}
	}
	if manifest.Icons.BrandIcons != 16 || manifest.Icons.AgentIcons != 25 || len(manifest.Icons.BundledAssets) != 35 {
		t.Fatalf("icon manifest summary = %d brand / %d agent / %d bundled, want 16 / 25 / 35", manifest.Icons.BrandIcons, manifest.Icons.AgentIcons, len(manifest.Icons.BundledAssets))
	}
	// Issue #710 review P2-1: the six pre-pack legacy brand assets fill the
	// rest of the 41 icon-manifest entries; each entry is covered exactly once.
	if len(manifest.Icons.LegacyAssets) != 6 {
		t.Fatalf("icons.legacyAssets = %d entries, want 6", len(manifest.Icons.LegacyAssets))
	}
	covered := map[string]int{}
	for _, asset := range append(append([]IconAsset(nil), manifest.Icons.BundledAssets...), manifest.Icons.LegacyAssets...) {
		covered[asset.IconName]++
		if len(asset.Files) == 0 {
			t.Fatalf("bundled mark %s carries no file", asset.IconName)
		}
	}
	var iconManifest struct {
		Icons []struct {
			IconName string `json:"iconName"`
		} `json:"icons"`
	}
	if err := json.Unmarshal(embeddedIconManifest, &iconManifest); err != nil {
		t.Fatalf("embedded icon manifest: %v", err)
	}
	if len(iconManifest.Icons) != 41 {
		t.Fatalf("embedded icon manifest has %d entries, want 41", len(iconManifest.Icons))
	}
	for _, icon := range iconManifest.Icons {
		if covered[icon.IconName] != 1 {
			t.Fatalf("icon manifest entry %s covered %d times, want 1", icon.IconName, covered[icon.IconName])
		}
	}
	if len(covered) != 41 {
		t.Fatalf("bundled assets cover %d manifest entries, want 41", len(covered))
	}
	if manifest.Icons.Pack == nil || manifest.Icons.Pack.Release != "v2026.12.29" || manifest.Icons.Pack.Bytes != 38193 {
		t.Fatalf("icon pack provenance = %+v", manifest.Icons.Pack)
	}
	catalog := EmbeddedCSVCatalog()
	rows, providers := catalog.Counts()
	if rows != 700 || providers != 42 {
		t.Fatalf("catalog counts = %d rows / %d providers", rows, providers)
	}
	if catalog.CSVSHA256() != manifest.Source.SHA256 {
		t.Fatalf("catalog csv sha = %q", catalog.CSVSHA256())
	}
	if got, ok := catalog.Manifest(); !ok || got.Source.Commit != manifest.Source.Commit || got.Artifact.SHA256 != manifest.Artifact.SHA256 {
		t.Fatalf("catalog manifest = %+v, %v", got, ok)
	}
	// The embedded artifact is a deterministic gzip envelope (fixed header,
	// XFL 9, OS 255).
	header := embeddedCSVCatalogGzip[:10]
	wantHeader := []byte{0x1f, 0x8b, 0x08, 0x00, 0, 0, 0, 0, 0x02, 0xff}
	if !bytes.Equal(header, wantHeader) {
		t.Fatalf("gzip header = % x, want % x", header, wantHeader)
	}
	if manifest.Artifact.SHA256 != sha256Hex(embeddedCSVCatalogGzip) {
		t.Fatalf("artifact sha mismatch")
	}
	if len(embeddedCSVCatalogGzip) >= 30*1024 {
		t.Fatalf("gzip artifact is %d bytes, want under 30 KB", len(embeddedCSVCatalogGzip))
	}
}

func TestEmbeddedCSVCatalogExactFacts(t *testing.T) {
	catalog := EmbeddedCSVCatalog()
	gpt5, ok := catalog.FindModel("openai", "gpt-5")
	if !ok {
		t.Fatal("openai/gpt-5 missing")
	}
	if gpt5.DisplayName != "OpenAI: GPT-5" || gpt5.Kind != ProviderKindLLM {
		t.Fatalf("gpt-5 identity = %+v", gpt5)
	}
	if got := subcategoriesToStrings(gpt5.Subcategories); strings.Join(got, ",") != "chat,reasoning,vision" {
		t.Fatalf("gpt-5 subcategories = %v", got)
	}
	if gpt5.Capabilities.ContextWindow == nil || *gpt5.Capabilities.ContextWindow != 400000 ||
		gpt5.Capabilities.MaxOutput == nil || *gpt5.Capabilities.MaxOutput != 128000 {
		t.Fatalf("gpt-5 limits = %+v", gpt5.Capabilities)
	}
	if gpt5.Capabilities.WebSearch == nil || !*gpt5.Capabilities.WebSearch {
		t.Fatal("gpt-5 webSearch not parsed")
	}
	if gpt5.Capabilities.SystemMessages == nil || !*gpt5.Capabilities.SystemMessages {
		t.Fatal("gpt-5 systemMessages not parsed")
	}
	if gpt5.Capabilities.ReasoningEffort == nil || strings.Join(gpt5.Capabilities.ReasoningEffort.Values, ",") != "minimal,low,medium,high" ||
		gpt5.Capabilities.ReasoningEffort.Default != "medium" || gpt5.Capabilities.ReasoningEffort.Mandatory == nil || !*gpt5.Capabilities.ReasoningEffort.Mandatory {
		t.Fatalf("gpt-5 reasoningEffort = %+v", gpt5.Capabilities.ReasoningEffort)
	}
	if gpt5.AvgCacheHitRatePct == nil || *gpt5.AvgCacheHitRatePct != 96 {
		t.Fatalf("gpt-5 avgCacheHitRatePct = %v", gpt5.AvgCacheHitRatePct)
	}
	pricing := gpt5.KeelPricing()
	if pricing.Currency != "USD" || pricing.Unit != "per_1m_tokens" || pricing.Source != "openrouter-models-json" {
		t.Fatalf("gpt-5 pricing provenance = %+v", pricing)
	}
	if pricing.Input == nil || *pricing.Input != 1.25 || pricing.Output == nil || *pricing.Output != 10 ||
		pricing.CacheRead == nil || *pricing.CacheRead != 0.125 || pricing.CacheWrite != nil {
		t.Fatalf("gpt-5 pricing rates = %+v", pricing)
	}
	if len(pricing.Tiers) != 0 || len(pricing.Raw) != 0 {
		t.Fatalf("gpt-5 tiers/raw = %+v %+v", pricing.Tiers, pricing.Raw)
	}
	if tax := gpt5.Taxonomy(); tax.Kind != ProviderKindLLM || tax.Source != TaxonomySourceDeclared || !tax.Has(SubcategoryVision) {
		t.Fatalf("gpt-5 taxonomy = %+v", tax)
	}
	if icon := catalog.IconNameForProvider("openai"); icon != "openai" {
		t.Fatalf("openai icon = %q", icon)
	}
	// A model with no exact configured facts resolves through the CSV layer:
	// openai/gpt-5.2 is an exact catalog model (400K/128K, effort vocabulary
	// none/low/medium/high/xhigh mapped to off..xhigh).
	model := mustFindModel(t, resolveFrom(t, EmbeddedBuiltin(), mustOverlay(t, map[string]any{
		"providers": []any{map[string]any{"id": "openai", "modelIds": []any{"gpt-5.2"}}},
	}, LegacyAgent{})), "openai", "gpt-5.2")
	if model.Properties.ContextWindow != 400000 || model.Options.MaxOutputTokens.Max != 128000 {
		t.Fatalf("gpt-5.2 resolved limits = %d/%d", model.Properties.ContextWindow, model.Options.MaxOutputTokens.Max)
	}
	if model.Options.ReasoningLevel.Values == nil || strings.Join(model.Options.ReasoningLevel.Values, ",") != "off,low,medium,high,xhigh" {
		t.Fatalf("gpt-5.2 reasoning levels = %v", model.Options.ReasoningLevel.Values)
	}
	if model.Pricing == nil || model.Pricing.Input == nil || *model.Pricing.Input != 1.75 ||
		model.Pricing.Output == nil || *model.Pricing.Output != 14 ||
		model.Pricing.Source != "models.dev" {
		t.Fatalf("gpt-5.2 pricing = %+v", model.Pricing)
	}
	if model.Baseline || !model.Executable || !model.Selectable {
		t.Fatalf("gpt-5.2 flags = baseline:%v executable:%v selectable:%v issues:%v",
			model.Baseline, model.Executable, model.Selectable, issueMessages(model.Issues))
	}

	// A multi-tier model resolves context boundaries at the CSV tiers.
	multi, ok := catalog.FindModel("alibaba", "qwen3.7-flash")
	if !ok {
		t.Fatal("alibaba/qwen3.7-flash missing")
	}
	multiPricing := multi.KeelPricing()
	if len(multiPricing.Tiers) != 2 || multiPricing.Tiers[0].MinContextTokens != 32000 || multiPricing.Tiers[1].MinContextTokens != 256000 {
		t.Fatalf("multi tiers = %+v", multiPricing.Tiers)
	}
	cases := []struct {
		context       int
		input, output float64
	}{
		{0, 0.03, 0.13},
		{31999, 0.03, 0.13},
		{32000, 0.1, 0.4},
		{255999, 0.1, 0.4},
		{256000, 0.2, 0.8},
		{1000000, 0.2, 0.8},
	}
	for _, tc := range cases {
		line := multiPricing.EffectivePrice(tc.context)
		if line.Input == nil || *line.Input != tc.input || line.Output == nil || *line.Output != tc.output {
			t.Fatalf("context %d -> input %v output %v, want %v/%v", tc.context, line.Input, line.Output, tc.input, tc.output)
		}
	}
	if line, ok := catalog.PricingForContext("alibaba", "qwen3.7-flash", 256000); !ok || line.Input == nil || *line.Input != 0.2 {
		t.Fatalf("PricingForContext = %+v, %v", line, ok)
	}
	if _, ok := catalog.PricingForContext("alibaba", "missing", 1); ok {
		t.Fatal("PricingForContext resolved an unknown model")
	}
}

func TestEmbeddedCSVZeroVsMissingPriceAndCurrency(t *testing.T) {
	catalog := EmbeddedCSVCatalog()
	// Zero baseline output is a real zero rate.
	embed, ok := catalog.FindModel("openai", "text-embedding-3-small")
	if !ok {
		t.Fatal("openai/text-embedding-3-small missing")
	}
	if embed.Kind != ProviderKindEmbedding || len(embed.Subcategories) != 1 || embed.Subcategories[0] != SubcategoryTextEmbedding {
		t.Fatalf("embedding taxonomy = %+v", embed)
	}
	pricing := embed.KeelPricing()
	if pricing.Baseline == nil || pricing.Baseline.Output == nil || *pricing.Baseline.Output != 0 {
		t.Fatalf("zero output price lost: %+v", pricing.Baseline)
	}
	if pricing.Input == nil || *pricing.Input != 0.02 {
		t.Fatalf("embedding input = %v", pricing.Input)
	}
	// Missing price: empty baseline cells and empty source stay absent.
	missing, ok := catalog.FindModel("nvidia", "switchyard")
	if !ok {
		t.Fatal("nvidia/switchyard missing")
	}
	missingPricing := missing.KeelPricing()
	if missingPricing.Currency != "USD" || missingPricing.Unit != "per_1m_tokens" {
		t.Fatalf("currency/unit = %+v", missingPricing)
	}
	if missingPricing.Baseline != nil || missingPricing.Input != nil || missingPricing.Output != nil ||
		missingPricing.CacheRead != nil || missingPricing.CacheWrite != nil || missingPricing.Source != "" {
		t.Fatalf("missing price invented values: %+v", missingPricing)
	}
	if line := missingPricing.EffectivePrice(1000000); line.Input != nil || line.Output != nil {
		t.Fatalf("missing price resolved to numbers: %+v", line)
	}
	// CNY native official pricing survives (not forced to USD).
	cny, ok := catalog.FindModel("deepseek", "deepseek-flash")
	if !ok || cny.Pricing.Currency != "CNY" || cny.Pricing.Baseline == nil || *cny.Pricing.Baseline.Input != 1 || *cny.Pricing.Baseline.Output != 4 {
		t.Fatalf("CNY pricing = %+v", cny.Pricing)
	}
	// A systemone row with an empty subcategory array and maxOutput 0 parses
	// and maps to the decision family via the CSV config mapping.
	rerank, ok := catalog.FindModel("qwen", "qwen3-reranker-0.6b")
	if !ok {
		t.Fatal("qwen/qwen3-reranker-0.6b missing")
	}
	if rerank.Kind != ProviderKindSystemOne || len(rerank.Subcategories) != 0 {
		t.Fatalf("rerank taxonomy = %+v", rerank)
	}
	if rerank.Capabilities.MaxOutput == nil || *rerank.Capabilities.MaxOutput != 0 {
		t.Fatalf("rerank maxOutput = %v", rerank.Capabilities.MaxOutput)
	}
	if got := csvModelFamily(rerank); got != "decision" {
		t.Fatalf("rerank family = %q", got)
	}
}

func TestEmbeddedCSVTaxonomyCountsMatchKinds(t *testing.T) {
	catalog := EmbeddedCSVCatalog()
	counts := map[ProviderKind]int{}
	for _, model := range catalog.Models() {
		if !model.Kind.Valid() {
			t.Fatalf("model %s/%s kind %q invalid", model.Provider, model.ID, model.Kind)
		}
		for _, sub := range model.Subcategories {
			if !sub.FirstClass() || sub.Kind() != model.Kind {
				t.Fatalf("model %s/%s subcategory %q not first-class for %q", model.Provider, model.ID, sub, model.Kind)
			}
		}
		counts[model.Kind]++
	}
	want := map[ProviderKind]int{ProviderKindLLM: 429, ProviderKindAudio: 118, ProviderKindImage: 71, ProviderKindVideo: 39, ProviderKindRealtime: 27, ProviderKindSystemOne: 10, ProviderKindEmbedding: 6}
	for kind, count := range want {
		if counts[kind] != count {
			t.Fatalf("kind %q count = %d, want %d", kind, counts[kind], count)
		}
	}
}

func TestCSVCatalogStrictValidationRejectsBadInput(t *testing.T) {
	valid := singleRowCSV(t, 0, nil)
	if _, err := LoadCSVCatalog(valid, embeddedCSVColumnsContract, embeddedIconManifest, nil); err != nil {
		t.Fatalf("minimal valid CSV rejected: %v", err)
	}
	columnIndex := func(header []string, name string) int {
		for i, column := range header {
			if column == name {
				return i
			}
		}
		t.Fatalf("no column %q", name)
		return -1
	}
	cases := []struct {
		name     string
		csv      func(t *testing.T) []byte
		contract func(t *testing.T) []byte
		icons    func(t *testing.T) []byte
		wantErr  string
	}{
		{name: "empty file", csv: func(t *testing.T) []byte { return nil }, wantErr: "empty"},
		{name: "LF terminators", csv: func(t *testing.T) []byte {
			return bytes.ReplaceAll(singleRowCSV(t, 0, nil), []byte("\r\n"), []byte("\n"))
		}, wantErr: "bare LF"},
		{name: "row column count mismatch", csv: func(t *testing.T) []byte {
			raw := embeddedCSVBytes(t)
			records, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
			if err != nil {
				t.Fatal(err)
			}
			return encodeCSV(t, [][]string{records[0], append(append([]string(nil), records[1]...), "extra")})
		}, wantErr: "want 41"},
		{name: "required provider empty", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, 0, func(row, header []string) { row[columnIndex(header, "provider")] = "" })
		}, wantErr: "provider must not be empty"},
		{name: "required displayName empty", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, 0, func(row, header []string) { row[columnIndex(header, "displayName")] = "" })
		}, wantErr: "displayName must not be empty"},
		{name: "malformed JSON cell", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, 0, func(row, header []string) { row[columnIndex(header, "subcategories")] = "{not json" })
		}, wantErr: "subcategories"},
		{name: "unknown modality", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, 0, func(row, header []string) {
				row[columnIndex(header, "capabilities.modalities.input")] = `["text","smell"]`
			})
		}, wantErr: "not a known modality"},
		{name: "unknown kind", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, 0, func(row, header []string) { row[columnIndex(header, "kind")] = "hologram" })
		}, wantErr: "not a provider kind"},
		{name: "wrong kind subcategory", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, 0, func(row, header []string) { row[columnIndex(header, "subcategories")] = `["t2i"]` })
		}, wantErr: "belongs to kind"},
		{name: "negative context", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, 0, func(row, header []string) { row[columnIndex(header, "capabilities.contextWindow")] = "-1" })
		}, wantErr: "non-negative"},
		{name: "negative price", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, 0, func(row, header []string) { row[columnIndex(header, "pricing.baseline.input")] = "-1" })
		}, wantErr: "non-negative"},
		{name: "baseline without source", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, embeddedRowIndex(t, "openai", "gpt-5"), func(row, header []string) { row[columnIndex(header, "pricing.source")] = "" })
		}, wantErr: "pricing.source is required"},
		{name: "source without baseline", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, embeddedRowIndex(t, "openai", "gpt-5"), func(row, header []string) {
				for _, name := range []string{"pricing.baseline.input", "pricing.baseline.output", "pricing.baseline.cacheRead", "pricing.baseline.cacheWrite", "pricing.baseline.inputAudio", "pricing.baseline.outputAudio", "pricing.baseline.reasoning"} {
					row[columnIndex(header, name)] = ""
				}
			})
		}, wantErr: "pricing.source must be empty"},
		{name: "avgCacheHitRatePct NaN", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, 0, func(row, header []string) { row[columnIndex(header, "avgCacheHitRatePct")] = "NaN" })
		}, wantErr: "is not a finite number"},
		{name: "avgCacheHitRatePct +Inf", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, 0, func(row, header []string) { row[columnIndex(header, "avgCacheHitRatePct")] = "+Inf" })
		}, wantErr: "is not a finite number"},
		{name: "avgCacheHitRatePct Infinity", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, 0, func(row, header []string) { row[columnIndex(header, "avgCacheHitRatePct")] = "Infinity" })
		}, wantErr: "is not a finite number"},
		{name: "pricing baseline NaN", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, embeddedRowIndex(t, "openai", "gpt-5"), func(row, header []string) {
				row[columnIndex(header, "pricing.baseline.input")] = "NaN"
			})
		}, wantErr: "is not a finite number"},
		{name: "pricing baseline inf", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, embeddedRowIndex(t, "openai", "gpt-5"), func(row, header []string) {
				row[columnIndex(header, "pricing.baseline.output")] = "-Inf"
			})
		}, wantErr: "is not a finite number"},
		{name: "pricing baseline +Inf", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, embeddedRowIndex(t, "openai", "gpt-5"), func(row, header []string) {
				row[columnIndex(header, "pricing.baseline.cacheRead")] = "+Infinity"
			})
		}, wantErr: "is not a finite number"},
		{name: "pricing tier non-finite", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, 0, func(row, header []string) {
				row[columnIndex(header, "pricing.tiers")] = `[{"minContextTokens":1000,"baseline":{"input":1e400},"source":"models.dev"}]`
			})
		}, wantErr: "must be a number"},
		{name: "currency not ISO", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, 0, func(row, header []string) { row[columnIndex(header, "pricing.currency")] = "usd" })
		}, wantErr: "ISO-4217"},
		{name: "unit wrong", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, 0, func(row, header []string) { row[columnIndex(header, "pricing.unit")] = "per_1k_tokens" })
		}, wantErr: "per_1m_tokens"},
		{name: "tiers not array", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, 0, func(row, header []string) { row[columnIndex(header, "pricing.tiers")] = "{}" })
		}, wantErr: "pricing.tiers"},
		{name: "tiers unsorted", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, 0, func(row, header []string) {
				row[columnIndex(header, "pricing.tiers")] = `[{"minContextTokens":2000,"baseline":{"input":2},"source":"models.dev"},{"minContextTokens":1000,"baseline":{"input":1},"source":"models.dev"}]`
			})
		}, wantErr: "strictly ascending"},
		{name: "tier unknown field", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, 0, func(row, header []string) {
				row[columnIndex(header, "pricing.tiers")] = `[{"minContextTokens":1000,"baseline":{"input":2},"source":"models.dev","extra":1}]`
			})
		}, wantErr: `unknown field "extra"`},
		{name: "tier baseline unknown field", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, 0, func(row, header []string) {
				row[columnIndex(header, "pricing.tiers")] = `[{"minContextTokens":1000,"baseline":{"rule":2},"source":"models.dev"}]`
			})
		}, wantErr: "unknown field"},
		{name: "reasoning false with effort", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, 0, func(row, header []string) {
				row[columnIndex(header, "capabilities.reasoning")] = "false"
				row[columnIndex(header, "capabilities.reasoningModes")] = `["effort"]`
				row[columnIndex(header, "capabilities.reasoningEffort")] = `{"values":["low","high"]}`
			})
		}, wantErr: "reasoning=false contradicts"},
		{name: "effort without mode", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, 0, func(row, header []string) {
				row[columnIndex(header, "capabilities.reasoning")] = "true"
				row[columnIndex(header, "capabilities.reasoningModes")] = `["toggle"]`
				row[columnIndex(header, "capabilities.reasoningEffort")] = `{"values":["low","high"]}`
			})
		}, wantErr: "reasoningModes to include effort"},
		{name: "effort unknown value", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, 0, func(row, header []string) {
				row[columnIndex(header, "capabilities.reasoningModes")] = `["effort"]`
				row[columnIndex(header, "capabilities.reasoningEffort")] = `{"values":["low","turbo"]}`
			})
		}, wantErr: "not a known effort level"},
		{name: "budget min greater than max", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, 0, func(row, header []string) {
				row[columnIndex(header, "capabilities.reasoningModes")] = `["toggle","budget_tokens"]`
				row[columnIndex(header, "capabilities.reasoningBudget")] = `{"min":10,"max":1}`
			})
		}, wantErr: "min must not exceed max"},
		{name: "sources empty array", csv: func(t *testing.T) []byte {
			return singleRowCSV(t, 0, func(row, header []string) { row[columnIndex(header, "sources")] = `[]` })
		}, wantErr: "sources must be a non-empty array"},
		{name: "duplicate provider id", csv: func(t *testing.T) []byte {
			raw := embeddedCSVBytes(t)
			records, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
			if err != nil {
				t.Fatal(err)
			}
			records = records[:3]
			records[2] = append([]string(nil), records[1]...)
			return encodeCSV(t, records)
		}, wantErr: "duplicated"},
		{name: "contract sidecar version", contract: func(t *testing.T) []byte {
			return contractWith(t, func(contract map[string]any) { contract["sidecarVersion"] = "2" })
		}, wantErr: "sidecarVersion"},
		{name: "contract appliesTo", contract: func(t *testing.T) []byte {
			return contractWith(t, func(contract map[string]any) { contract["appliesTo"] = []any{"models.lite.csv"} })
		}, wantErr: "appliesTo"},
		{name: "contract dialect", contract: func(t *testing.T) []byte {
			return contractWith(t, func(contract map[string]any) {
				contract["dialect"].(map[string]any)["lineEnding"] = "LF"
			})
		}, wantErr: "lineEnding"},
		{name: "contract column count", contract: func(t *testing.T) []byte {
			return contractWith(t, func(contract map[string]any) {
				columns := contract["columns"].([]any)
				contract["columns"] = columns[:len(columns)-1]
			})
		}, wantErr: "want 41"},
		{name: "contract duplicate column", contract: func(t *testing.T) []byte {
			return contractWith(t, func(contract map[string]any) {
				columns := contract["columns"].([]any)
				columns[1] = columns[0]
			})
		}, wantErr: "duplicated"},
		{name: "contract unknown column type", contract: func(t *testing.T) []byte {
			return contractWith(t, func(contract map[string]any) {
				contract["columns"].([]any)[0].(map[string]any)["type"] = "blob"
			})
		}, wantErr: "not supported"},
		{name: "icons duplicate brand vendorId", icons: func(t *testing.T) []byte {
			return []byte(`{"schemaVersion":1,"icons":[{"iconName":"a","displayName":"A","vendorIds":["x"],"kind":"brand","license":"MIT","sourceSha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},{"iconName":"b","displayName":"B","vendorIds":["x"],"kind":"brand","license":"MIT","sourceSha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}]}`)
		}, wantErr: "duplicate brand vendorId"},
		{name: "icons wrong schema", icons: func(t *testing.T) []byte {
			return []byte(`{"schemaVersion":2,"icons":[]}`)
		}, wantErr: "schemaVersion"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			csvBytes := valid
			contract := embeddedCSVColumnsContract
			icons := embeddedIconManifest
			if test.csv != nil {
				csvBytes = test.csv(t)
			}
			if test.contract != nil {
				contract = test.contract(t)
			}
			if test.icons != nil {
				icons = test.icons(t)
			}
			_, err := LoadCSVCatalog(csvBytes, contract, icons, nil)
			if err == nil {
				t.Fatal("bad CSV accepted")
			}
			if !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("error = %q, want substring %q", err.Error(), test.wantErr)
			}
		})
	}
}

func TestCSVCatalogManifestCountMismatchRejected(t *testing.T) {
	var manifest CSVManifest
	if err := json.Unmarshal(embeddedCSVCatalogManifest, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest.Catalog.Rows = 699
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeCSVManifest(raw); err != nil {
		t.Fatalf("decodeCSVManifest: %v", err)
	}
	// The manifest itself decodes (shape), but loading a one-row CSV against its
	// full count fails closed.
	if _, err := LoadCSVCatalog(singleRowCSV(t, 0, nil), embeddedCSVColumnsContract, embeddedIconManifest, &manifest); err == nil || !strings.Contains(err.Error(), "do not match manifest") {
		t.Fatalf("count mismatch error = %v", err)
	}
	// A tampered embedded artifact fails the artifact digest check.
	tampered := append([]byte(nil), embeddedCSVCatalogGzip...)
	tampered[len(tampered)-1] ^= 0xff
	if err := validateCSVManifestArtifact(manifest, tampered); err == nil {
		t.Fatal("tampered artifact accepted")
	}
}

// TestEmbeddedSidecarDigestsRejectTamper pins the embedded columns/icon
// sidecar verification: swapping one byte must fail before parsing even when
// the result would still parse as valid JSON.
func TestEmbeddedSidecarDigestsRejectTamper(t *testing.T) {
	manifest := EmbeddedCSVCatalogManifest()
	if err := validateCSVManifestSidecars(manifest, embeddedCSVColumnsContract, embeddedIconManifest); err != nil {
		t.Fatalf("pinned sidecars rejected: %v", err)
	}
	for name, tc := range map[string]struct {
		columns func() []byte
		icons   func() []byte
	}{
		"columns": {columns: func() []byte {
			// Swap a byte inside a JSON string value: still valid JSON but a
			// different contract digest.
			raw := append([]byte(nil), embeddedCSVColumnsContract...)
			i := bytes.Index(raw, []byte(`"description"`))
			if i < 0 {
				t.Fatal("columns contract lacks description anchor")
			}
			for j := i; j < len(raw); j++ {
				if raw[j] == 'a' {
					raw[j] = 'b'
					break
				}
			}
			return raw
		}},
		"icons": {icons: func() []byte {
			raw := append([]byte(nil), embeddedIconManifest...)
			i := bytes.Index(raw, []byte(`"displayName"`))
			if i < 0 {
				t.Fatal("icon manifest lacks displayName anchor")
			}
			for j := i; j < len(raw); j++ {
				if raw[j] == 'a' {
					raw[j] = 'b'
					break
				}
			}
			return raw
		}},
	} {
		columns := embeddedCSVColumnsContract
		icons := embeddedIconManifest
		if tc.columns != nil {
			columns = tc.columns()
		}
		if tc.icons != nil {
			icons = tc.icons()
		}
		if err := validateCSVManifestSidecars(manifest, columns, icons); err == nil {
			t.Fatalf("tampered %s sidecar accepted", name)
		}
		raw := embeddedCSVBytes(t)
		if _, err := LoadCSVCatalog(raw, columns, icons, &manifest); err == nil {
			t.Fatalf("LoadCSVCatalog accepted tampered %s sidecar", name)
		}
	}
	// A single-byte swap in the CSV itself must fail the manifest source guard
	// before parsing (the manifest carries the pinned source digest).
	raw := append([]byte(nil), embeddedCSVBytes(t)...)
	i := bytes.Index(raw, []byte(`GPT-5`))
	if i < 0 {
		t.Fatal("CSV lacks displayName anchor")
	}
	raw[i] = 'X'
	if _, err := LoadCSVCatalog(raw, embeddedCSVColumnsContract, embeddedIconManifest, &manifest); err == nil {
		t.Fatal("LoadCSVCatalog accepted tampered CSV source")
	}
}

func TestCSVMatchByIDOrderAndConfidence(t *testing.T) {
	catalog := EmbeddedCSVCatalog()
	// 1. Exact.
	match := catalog.MatchModelByID("gpt-5.2", MatchOptions{})
	if !match.Matched || match.MatchedBy != MatchByExact || match.Confidence != MatchConfidenceConfirmed || match.Approximate {
		t.Fatalf("exact match = %+v", match)
	}
	if match.Model == nil || match.Model.Provider != "openai" || match.Model.ID != "gpt-5.2" || match.Model.Kind != ProviderKindLLM {
		t.Fatalf("exact model = %+v", match.Model)
	}
	if match.IconName != "openai" {
		t.Fatalf("exact iconName = %q", match.IconName)
	}
	// Provider-prefixed exact id (openai/gpt-5.2).
	prefixed := catalog.MatchModelByID("openai/gpt-5.2", MatchOptions{})
	if !prefixed.Matched || prefixed.MatchedBy != MatchByExact || prefixed.Model.ID != "gpt-5.2" || prefixed.Model.Provider != "openai" {
		t.Fatalf("prefixed exact = %+v", prefixed)
	}
	// A real CSV id that itself contains a slash (nvidia/nemotron-...) is exact,
	// not read as a provider prefix.
	slashed := catalog.MatchModelByID("nvidia/nemotron-3-nano-omni-30b-a3b-reasoning", MatchOptions{})
	if !slashed.Matched || slashed.MatchedBy != MatchByExact || slashed.Model.Provider != "nvidia" || slashed.IconName != "" {
		t.Fatalf("slashed id = %+v icon=%q", slashed, slashed.IconName)
	}
	// An unknown provider prefix stays part of the query: it must never be
	// stripped into a confirmed exact answer. The bare id still matches, but
	// only approximately (reference).
	for _, query := range []string{"my-gateway/gpt-5.2", "azure/gpt-5.2"} {
		unknown := catalog.MatchModelByID(query, MatchOptions{})
		if !unknown.Matched || unknown.MatchedBy != MatchByNormalized || unknown.Confidence != MatchConfidenceReference || !unknown.Approximate {
			t.Fatalf("unknown prefix %q = %+v, want approximate normalized reference", query, unknown)
		}
		if unknown.Model.ID != "gpt-5.2" {
			t.Fatalf("unknown prefix %q model = %+v", query, unknown.Model)
		}
	}
	// Nested provider-qualified ids resolve through the first known provider
	// segment: openrouter is not a catalog provider, anthropic is.
	nested := catalog.MatchModelByID("openrouter/anthropic/claude-haiku-5-5", MatchOptions{})
	if !nested.Matched || nested.MatchedBy != MatchByExact || nested.Confidence != MatchConfidenceConfirmed ||
		nested.Model.Provider != "anthropic" || nested.Model.ID != "claude-haiku-5-5" {
		t.Fatalf("nested provider query = %+v", nested)
	}
	// A case-variant unknown prefix must not look like a known provider
	// (Gemini is not google): the family match is approximate/reference only.
	gemma := catalog.MatchModelByID("Gemini/gemma-4", MatchOptions{})
	if !gemma.Matched || gemma.MatchedBy != MatchByFamilyPrefix || gemma.Confidence != MatchConfidenceReference ||
		!gemma.Approximate || gemma.Model.Provider != "google" {
		t.Fatalf("case-variant unknown prefix = %+v", gemma)
	}
	if bare := catalog.MatchModelByID("gemma-4", MatchOptions{}); !bare.Matched || bare.Model.Provider != "google" {
		t.Fatalf("bare gemma-4 = %+v", bare)
	}
	// 2. Case-insensitive.
	ci := catalog.MatchModelByID("GPT-5.2", MatchOptions{})
	if !ci.Matched || ci.MatchedBy != MatchByCaseInsensitive || ci.Confidence != MatchConfidenceReference || !ci.Approximate {
		t.Fatalf("case-insensitive = %+v", ci)
	}
	if ci.Model.ID != "gpt-5.2" {
		t.Fatalf("case-insensitive model = %+v", ci.Model)
	}
	// 3. Normalized separator form.
	norm := catalog.MatchModelByID("gpt_5_2", MatchOptions{})
	if !norm.Matched || norm.MatchedBy != MatchByNormalized || norm.Confidence != MatchConfidenceReference || !norm.Approximate {
		t.Fatalf("normalized = %+v", norm)
	}
	if norm.Model.ID != "gpt-5.2" {
		t.Fatalf("normalized model = %+v", norm.Model)
	}
	// Provider-prefixed case-insensitive query.
	provCI := catalog.MatchModelByID("OpenAI/GPT-5.2", MatchOptions{})
	if !provCI.Matched || provCI.Model.Provider != "openai" || provCI.Model.ID != "gpt-5.2" || provCI.MatchedBy != MatchByCaseInsensitive {
		t.Fatalf("provider case-insensitive = %+v", provCI)
	}
	// 4. Family/id prefix on a token boundary.
	prefix := catalog.MatchModelByID("gpt-5.2-codex-unknown", MatchOptions{})
	if !prefix.Matched || prefix.MatchedBy != MatchByFamilyPrefix || prefix.Confidence != MatchConfidenceReference || !prefix.Approximate {
		t.Fatalf("family-prefix = %+v", prefix)
	}
	if prefix.Model.ID != "gpt-5.2-codex" || prefix.Model.Provider != "openai" {
		t.Fatalf("family-prefix model = %+v", prefix.Model)
	}
	// A truncated token (missing characters, not a separator boundary) is not a
	// family prefix for a model without a family.
	noPrefix := catalog.MatchModelByID("deepseek-v4.1-flas", MatchOptions{})
	if noPrefix.Matched && noPrefix.MatchedBy == MatchByFamilyPrefix {
		t.Fatalf("partial token matched as family-prefix: %+v", noPrefix)
	}
	// 5. Token overlap requires a declared kind and enough shared tokens.
	overlap := catalog.MatchModelByID("v4.1 deepseek flash", MatchOptions{Kind: ProviderKindLLM})
	if !overlap.Matched || overlap.MatchedBy != MatchByTokenOverlap || overlap.Confidence != MatchConfidenceReference || !overlap.Approximate {
		t.Fatalf("token-overlap = %+v", overlap)
	}
	if overlap.Model.Provider != "deepseek" || overlap.Model.ID != "deepseek-v4.1-flash" {
		t.Fatalf("token-overlap model = %+v", overlap.Model)
	}
	// Without a declared kind, token overlap is refused (name similarity is not
	// a kind statement).
	if noKind := catalog.MatchModelByID("v4.1 deepseek flash", MatchOptions{}); noKind.Matched {
		t.Fatalf("token overlap without kind matched: %+v", noKind)
	}
	// A single shared generic token or numeric-only overlap does not match.
	if weak := catalog.MatchModelByID("deepseek mystery", MatchOptions{Kind: ProviderKindLLM}); weak.Matched {
		t.Fatalf("weak token overlap matched: %+v", weak)
	}
	// Unknown query is a miss with no model/icon.
	miss := catalog.MatchModelByID("xylophone-quantum-99", MatchOptions{Kind: ProviderKindLLM})
	if miss.Matched || miss.Model != nil || miss.IconName != "" || miss.MatchedBy != "" || miss.Confidence != "" {
		t.Fatalf("miss = %+v", miss)
	}
	// Kind filter refuses a cross-kind candidate even for an exact id.
	wrongKind := catalog.MatchModelByID("gpt-5", MatchOptions{Kind: ProviderKindImage})
	if wrongKind.Matched {
		t.Fatalf("exact id matched under wrong kind: %+v", wrongKind)
	}
	// Provider filter narrows the candidate creator.
	wrongProvider := catalog.MatchModelByID("gpt-5.2", MatchOptions{ProviderID: "anthropic"})
	if wrongProvider.Matched {
		t.Fatalf("provider filter matched another provider: %+v", wrongProvider)
	}
	// Right provider matches and sets KindMatched when kind agrees.
	rightProvider := catalog.MatchModelByID("gpt-5.2", MatchOptions{ProviderID: "openai", Kind: ProviderKindLLM})
	if !rightProvider.Matched || !rightProvider.KindMatched {
		t.Fatalf("provider+kind match = %+v", rightProvider)
	}
	// The UI/creator mark comes from the manifest; a vendor without a brand
	// entry carries no iconName (never another vendor's mark).
	if icon := catalog.IconNameForProvider("anthropic"); icon != "anthropic" {
		t.Fatalf("anthropic icon = %q", icon)
	}
	if icon := catalog.IconNameForProvider("qwen"); icon != "" {
		t.Fatalf("qwen must have no brand creator icon in the manifest, got %q", icon)
	}
	// Empty query is a miss.
	if empty := catalog.MatchModelByID("   ", MatchOptions{}); empty.Matched {
		t.Fatalf("empty query matched: %+v", empty)
	}
}

func TestCSVMatchTiesKeepRowOrder(t *testing.T) {
	raw := embeddedCSVBytes(t)
	records, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	// Build a two-row catalog where both rows normalize to the same key
	// (gpt-5-2 derived from two different ids differing only by case/separator).
	header := records[0]
	col := func(name string) int {
		for i, h := range header {
			if h == name {
				return i
			}
		}
		t.Fatalf("no column %q", name)
		return -1
	}
	first := append([]string(nil), records[1]...)
	second := append([]string(nil), records[1]...)
	first[col("provider")] = "zeta"
	first[col("id")] = "Shared-Model"
	second[col("provider")] = "alpha"
	second[col("id")] = "shared_model"
	rows := [][]string{header, first, second}
	catalog, err := LoadCSVCatalog(encodeCSV(t, rows), embeddedCSVColumnsContract, embeddedIconManifest, nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	match := catalog.MatchModelByID("shared-model", MatchOptions{})
	if !match.Matched || match.Model.Provider != "zeta" {
		t.Fatalf("tie did not keep CSV row order: %+v", match)
	}
	// Repeated lookups are stable.
	again := catalog.MatchModelByID("shared-model", MatchOptions{})
	if again.Model.Provider != "zeta" {
		t.Fatalf("repeat tie changed: %+v", again)
	}
	// A different case/separator query resolves deterministically to the first
	// matching row by normalized key too.
	normalized := catalog.MatchModelByID("SHARED MODEL", MatchOptions{})
	if !normalized.Matched || normalized.Model.Provider != "zeta" || normalized.MatchedBy != MatchByNormalized {
		t.Fatalf("normalized tie = %+v", normalized)
	}
}

func TestCSVConfigMappingAndReadyConfig(t *testing.T) {
	catalog := EmbeddedCSVCatalog()
	model, ok := catalog.FindModel("openai", "gpt-5")
	if !ok {
		t.Fatal("openai/gpt-5 missing")
	}
	config := catalog.CSVModelConfig(model)
	encoded, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["providerType"] != "llm" {
		t.Fatalf("providerType = %v", decoded["providerType"])
	}
	properties := decoded["properties"].(map[string]any)
	if properties["contextWindow"] != float64(400000) || properties["supportsToolCall"] != true ||
		properties["supportsJsonSchemaOutput"] != true || properties["supportsNativeWebSearch"] != true {
		t.Fatalf("properties = %v", properties)
	}
	input := properties["inputFormat"].(map[string]any)
	if input["text"] != true || input["image"] != true || input["pdf"] != true || input["audio"] != false || input["video"] != false {
		t.Fatalf("inputFormat = %v", input)
	}
	options := decoded["options"].(map[string]any)
	if options["maxOutputTokens"].(map[string]any)["max"] != float64(128000) {
		t.Fatalf("maxOutputTokens = %v", options["maxOutputTokens"])
	}
	reasoning := options["reasoningLevel"].(map[string]any)
	values := reasoning["values"].([]any)
	if len(values) != 4 || values[0] != "minimal" || values[3] != "high" {
		t.Fatalf("reasoning values = %v", values)
	}
	patchMap := reasoning["map"].(map[string]any)
	if len(patchMap) != 4 {
		t.Fatalf("reasoning map = %v", patchMap)
	}
	pricing := decoded["pricing"].(map[string]any)
	if pricing["currency"] != "USD" || pricing["unit"] != "per_1m_tokens" || pricing["source"] != "openrouter-models-json" {
		t.Fatalf("pricing = %v", pricing)
	}
	if pricing["baseline"].(map[string]any)["input"] != 1.25 {
		t.Fatalf("pricing baseline = %v", pricing["baseline"])
	}
	taxonomy := decoded["taxonomy"].(map[string]any)
	if taxonomy["kind"] != "llm" {
		t.Fatalf("taxonomy = %v", taxonomy)
	}
	// The ready config validates as a real model-config patch and can be stored
	// as one exact providerModelRules entry.
	if err := validateModelConfigMap(config); err != nil {
		t.Fatalf("generated config rejected by the document validator: %v", err)
	}
	document := map[string]any{
		"providers": []any{map[string]any{"id": "openai", "modelIds": []any{"gpt-5-unknown"}}},
		"providerModelRules": []any{map[string]any{
			"providerId": "openai",
			"modelId":    "gpt-5-unknown",
			"config":     config,
		}},
	}
	resolution := resolveFrom(t, EmbeddedBuiltin(), mustOverlay(t, document, LegacyAgent{}))
	view := mustFindModel(t, resolution, "openai", "gpt-5-unknown")
	if view.Properties.ContextWindow != 400000 || view.Options.MaxOutputTokens.Max != 128000 {
		t.Fatalf("applied config view = %d/%d", view.Properties.ContextWindow, view.Options.MaxOutputTokens.Max)
	}
	if view.Pricing == nil || view.Pricing.Input == nil || *view.Pricing.Input != 1.25 {
		t.Fatalf("applied pricing = %+v", view.Pricing)
	}
	// The 'none' effort maps onto 'off', never inventing a level.
	gpt52, _ := catalog.FindModel("openai", "gpt-5.2")
	values52 := csvModelConfig(gpt52)["options"].(map[string]any)["reasoningLevel"].(map[string]any)["values"].([]any)
	if len(values52) != 5 || values52[0] != "off" {
		t.Fatalf("gpt-5.2 mapped levels = %v", values52)
	}
	// A toggle-only row publishes no effort, so no reasoningLevel is emitted and
	// the baseline protocol vocabulary stays in force.
	haiku, ok := catalog.FindModel("anthropic", "claude-haiku-4-5")
	if !ok {
		t.Fatal("anthropic/claude-haiku-4-5 missing")
	}
	configHaiku := csvModelConfig(haiku)
	if _, has := configHaiku["options"]; has {
		opts := configHaiku["options"].(map[string]any)
		if _, hasLevels := opts["reasoningLevel"]; hasLevels {
			t.Fatalf("toggle-only row invented reasoning levels: %v", opts["reasoningLevel"])
		}
	}
	// Missing contextWindow/maxOutput stay absent rather than becoming zero.
	missing, _ := catalog.FindModel("alibaba", "happyhorse-1.0")
	missingConfig := csvModelConfig(missing)
	props := missingConfig["properties"].(map[string]any)
	if _, has := props["contextWindow"]; has {
		t.Fatalf("missing contextWindow was invented: %v", props)
	}
	if _, has := missingConfig["options"]; has {
		t.Fatalf("missing maxOutput was invented: %v", missingConfig["options"])
	}
	missingPricing := missingConfig["pricing"].(map[string]any)
	if _, has := missingPricing["baseline"]; has {
		t.Fatalf("missing price produced a baseline: %v", missingPricing)
	}
	if missingPricing["currency"] != "USD" || missingPricing["unit"] != "per_1m_tokens" {
		t.Fatalf("currency/unit missing: %v", missingPricing)
	}
	if missingConfig["providerType"] != "video" {
		t.Fatalf("video family = %v", missingConfig["providerType"])
	}
}

func TestCSVProbeFactsAndResolutionLayer(t *testing.T) {
	catalog := EmbeddedCSVCatalog()
	facts, named := CatalogModelFacts("openai", APITypeOpenAIResponses, "gpt-5.2")
	if !named {
		t.Fatal("CSV catalog names openai/gpt-5.2")
	}
	if facts.ContextWindow != 400000 || facts.MaxOutputTokens != 128000 {
		t.Fatalf("probe facts = %+v", facts)
	}
	if facts.Reasoning == nil || !facts.Reasoning.Supported || strings.Join(facts.Reasoning.Levels, ",") != "off,low,medium,high,xhigh" {
		t.Fatalf("probe reasoning = %+v", facts.Reasoning)
	}
	if facts.SupportsTools == nil || !*facts.SupportsTools {
		t.Fatal("probe tools = nil/false")
	}
	if strings.Join(facts.InputModalities, ",") != "text,image" {
		t.Fatalf("probe modalities = %v", facts.InputModalities)
	}
	rows := BuildProbeModels("openai", APITypeOpenAIResponses, []ProbeModelInput{{ModelID: "gpt-5.2"}})
	if len(rows) != 1 || rows[0].Source != ProbeSourceCatalog || rows[0].ContextWindow != 400000 || rows[0].MaxOutputTokens != 128000 {
		t.Fatalf("probe row = %+v", rows)
	}
	// Approximate matches never feed resolution or probe: an unknown id on a
	// provider stays baseline/heuristic-derived.
	overlay := mustOverlay(t, map[string]any{
		"providers": []any{map[string]any{"id": "openai", "modelIds": []any{"gpt-5.2-codex-unknown"}}},
	}, LegacyAgent{})
	resolution := resolveFrom(t, EmbeddedBuiltin(), overlay)
	view := mustFindModel(t, resolution, "openai", "gpt-5.2-codex-unknown")
	if !view.Baseline {
		t.Fatalf("approximate id became an exact catalog fact: %+v", view)
	}
	if view.Properties.ContextWindow != 128000 {
		t.Fatalf("approximate id inherited catalog window: %d", view.Properties.ContextWindow)
	}
	rows = BuildProbeModels("openai", APITypeOpenAIResponses, []ProbeModelInput{{ModelID: "gpt-5.2-codex-unknown"}})
	if rows[0].Source == ProbeSourceCatalog {
		t.Fatalf("approximate probe row claimed catalog: %+v", rows[0])
	}
	if rows[0].Source != ProbeSourceHeuristic {
		t.Fatalf("approximate probe row source = %q, want heuristic", rows[0].Source)
	}
	// Exact user rules stay stronger than the CSV catalog layer.
	overlay2 := mustOverlay(t, map[string]any{
		"providerModelRules": []any{
			map[string]any{
				"providerId": "openai",
				"modelId":    "gpt-5.2",
				"config": map[string]any{
					"properties": map[string]any{"contextWindow": 123456},
					"pricing":    map[string]any{"input": 9.5},
				},
			},
		},
	}, LegacyAgent{})
	overridden := mustFindModel(t, resolveFrom(t, EmbeddedBuiltin(), overlay2), "openai", "gpt-5.2")
	if overridden.Properties.ContextWindow != 123456 || overridden.Pricing.Input == nil || *overridden.Pricing.Input != 9.5 {
		t.Fatalf("exact user rule lost: %+v", overridden)
	}
	if overridden.Pricing.Output == nil || *overridden.Pricing.Output != 14 {
		t.Fatalf("catalog sibling price lost: %+v", overridden.Pricing)
	}
	if line := overridden.EffectivePrice(500000); line.Input == nil || *line.Input != 9.5 {
		t.Fatalf("effective price = %+v", line)
	}
	// Pricing tiers/taxonomy projection survives JSON.
	overlay3 := mustOverlay(t, map[string]any{
		"providers": []any{map[string]any{"id": "anthropic", "modelIds": []any{"claude-haiku-5-5"}}},
	}, LegacyAgent{})
	haiku := mustFindModel(t, resolveFrom(t, EmbeddedBuiltin(), overlay3), "anthropic", "claude-haiku-5-5")
	if haiku.Pricing == nil || len(haiku.Pricing.Tiers) != 1 || haiku.Pricing.Tiers[0].MinContextTokens != 100000 {
		t.Fatalf("haiku tiers = %+v", haiku.Pricing)
	}
	if below := haiku.EffectivePrice(99999); below.Input == nil || *below.Input != 0.1 || below.Output == nil || *below.Output != 0.5 ||
		below.CacheWrite == nil || *below.CacheWrite != 0.125 {
		t.Fatalf("haiku below threshold = %+v", below)
	}
	if at := haiku.EffectivePrice(100000); at.Input == nil || *at.Input != 0.5 || at.Output == nil || *at.Output != 2.5 ||
		at.CacheRead == nil || *at.CacheRead != 0.05 || at.CacheWrite == nil || *at.CacheWrite != 0.625 {
		t.Fatalf("haiku at threshold = %+v", at)
	}
	if haiku.Taxonomy == nil || haiku.Taxonomy.Source != TaxonomySourceDeclared || haiku.Taxonomy.Kind != ProviderKindLLM {
		t.Fatalf("haiku taxonomy = %+v", haiku.Taxonomy)
	}
	// CSV-only fields (avgCacheHitRatePct, webSearch) are preserved on the model.
	_ = catalog
}

func TestCatalogPatchRemovedFailsClosed(t *testing.T) {
	for _, raw := range []string{
		`{"catalogPatch":{"patchVersion":"1","overrides":[]}}`,
		`{"catalogPatch":"nope"}`,
		`{"catalogPatch":null}`,
	} {
		_, err := OverlayFromDocument([]byte(raw), LegacyAgent{})
		if err == nil || !strings.Contains(err.Error(), "catalogPatch") {
			t.Fatalf("catalogPatch document %s: err = %v, want naming catalogPatch removal", raw, err)
		}
	}
	// catalogPatch always routes to the resolver so the removed contract is
	// refused by name at boot instead of being silently ignored on the static
	// path.
	for _, raw := range []string{`{"catalogPatch":{"patchVersion":"1","overrides":[]}}`, `{"catalogPatch":null}`} {
		if !ModelsDocumentConfigured([]byte(raw)) {
			t.Fatalf("catalogPatch document %s must count as configured so boot rejects it", raw)
		}
	}
	// A plain provider/rule document stays accepted.
	if !ModelsDocumentConfigured([]byte(`{"selection":{"modelId":"x"}}`)) {
		t.Fatal("selection did not count as configured")
	}
}

func TestActiveCSVCatalogSwapIsAtomic(t *testing.T) {
	original := EmbeddedCSVCatalog()
	InstallCSVCatalog(nil)
	if ActiveCSVCatalog() != original {
		t.Fatal("nil install did not restore the embedded catalog")
	}
	// Build an alternative validated catalog (a one-row CSV) and swap it while
	// readers resolve concurrently. Every reader must see a complete catalog.
	alt, err := LoadCSVCatalog(singleRowCSV(t, 0, nil), embeddedCSVColumnsContract, embeddedIconManifest, nil)
	if err != nil {
		t.Fatalf("load alternative catalog: %v", err)
	}
	defer InstallCSVCatalog(nil)
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				cat := ActiveCSVCatalog()
				if rows, providers := cat.Counts(); rows == 0 || providers == 0 {
					t.Errorf("incomplete catalog observed: %d/%d", rows, providers)
				}
				_ = cat.MatchModelByID("gpt-5.2", MatchOptions{})
			}
		}()
	}
	for i := 0; i < 50; i++ {
		InstallCSVCatalog(alt)
		InstallCSVCatalog(original)
	}
	close(stop)
	wg.Wait()
	if ActiveCSVCatalog() != original {
		t.Fatal("catalog did not return to the embedded catalog")
	}
}

func TestEmbeddedCSVManifestArtifactRawRoundTrip(t *testing.T) {
	raw := embeddedCSVBytes(t)
	manifest := EmbeddedCSVCatalogManifest()
	if got := sha256Hex(raw); got != manifest.Source.SHA256 {
		t.Fatalf("decompressed CSV sha256 = %q, want %q", got, manifest.Source.SHA256)
	}
	reloaded, err := LoadCSVCatalog(raw, embeddedCSVColumnsContract, embeddedIconManifest, &manifest)
	if err != nil {
		t.Fatalf("LoadCSVCatalog: %v", err)
	}
	if rows, providers := reloaded.Counts(); rows != 700 || providers != 42 {
		t.Fatalf("reloaded counts = %d/%d", rows, providers)
	}
	if _, ok := os.Stat("catalog/models.csv.gz"); ok != nil {
		t.Fatalf("embedded artifact missing: %v", ok)
	}
}
