package harnessapi

// The provider-taxonomy surface (issue #372): GET /v1/models publishes the
// vocabulary a client renders its kind picker from, and every resolved provider
// and model already carries its own taxonomy block. The endpoint is the only
// place the vocabulary is published, so the settings UI never hard-codes it.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/modelcfg"
)

// TestModelListPublishesTheTaxonomyVocabulary pins the vocabulary block: all
// seven kinds in display order, the subcategory sets, the first-class/deferred
// flags and the family derivation table.
func TestModelListPublishesTheTaxonomyVocabulary(t *testing.T) {
	providers, models, _ := testViews()
	server := httptest.NewServer(New(Config{
		Models: stubCatalog{providers: providers, models: models},
		Logger: testLogger(),
	}))
	defer server.Close()
	tenant := uuid.New()

	var list modelsResponse
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/models", tenant, nil, &list); code != 200 {
		t.Fatalf("GET /v1/models = %d", code)
	}
	wantKinds := []string{"llm", "realtime", "image", "audio", "embedding", "systemone", "video"}
	if len(list.Taxonomy.Kinds) != len(wantKinds) {
		t.Fatalf("published %d kinds, want %d: %+v", len(list.Taxonomy.Kinds), len(wantKinds), list.Taxonomy.Kinds)
	}
	for i, want := range wantKinds {
		if string(list.Taxonomy.Kinds[i].Kind) != want {
			t.Fatalf("kind[%d] = %q, want %q", i, list.Taxonomy.Kinds[i].Kind, want)
		}
		if len(list.Taxonomy.Kinds[i].Subcategories) == 0 {
			t.Fatalf("kind %q publishes no subcategories", want)
		}
	}
	// The deferred split is on the wire: a picker can disable a coming-later
	// entry instead of hiding it.
	firstClass := map[string]bool{}
	seen := map[string]bool{}
	for _, kind := range list.Taxonomy.Kinds {
		for _, subcategory := range kind.Subcategories {
			seen[string(subcategory.Subcategory)] = true
			firstClass[string(subcategory.Subcategory)] = subcategory.FirstClass
		}
	}
	for _, deferred := range []string{
		"ocr", "omni", "inpaint", "upscale", "voice-clone", "music", "multimodal", "v2v", "lip-sync",
	} {
		if !seen[deferred] {
			t.Fatalf("the vocabulary does not publish the deferred subcategory %q", deferred)
		}
		if firstClass[deferred] {
			t.Fatalf("subcategory %q is published as first-class", deferred)
		}
	}
	for _, declarable := range []string{"chat", "reasoning", "code", "vision", "voice", "t2i", "i2i", "asr", "tts", "text", "moderation", "guardrail", "classification", "rerank", "scoring", "t2v", "i2v"} {
		if !seen[declarable] {
			t.Fatalf("the vocabulary does not publish %q", declarable)
		}
		if !firstClass[declarable] {
			t.Fatalf("subcategory %q is not published as first-class", declarable)
		}
	}
	// The derivation table is published, deterministically sorted within each
	// kind, with the speech rows carrying their subcategory. The order is pinned
	// exactly, not merely deduplicated: the table is built from a Go map, so
	// without the explicit sort the iteration order would vary between runs and
	// this list would not hold.
	if len(list.Taxonomy.FamilyTokens) == 0 {
		t.Fatal("the derivation table is empty")
	}
	wantOrder := []string{
		"llm", "text",
		"realtime",
		"image",
		"asr", "audio", "stt", "tts",
		"embedding",
		"decision", "rerank", "systemone",
		"video",
	}
	gotOrder := make([]string, len(list.Taxonomy.FamilyTokens))
	derived := map[string]modelcfg.TaxonomyFamilyToken{}
	for i, token := range list.Taxonomy.FamilyTokens {
		gotOrder[i] = token.Family
		derived[token.Family] = token
	}
	if strings.Join(gotOrder, " ") != strings.Join(wantOrder, " ") {
		t.Fatalf("derivation table order = %q, want %q", gotOrder, wantOrder)
	}
	if token, ok := derived["tts"]; !ok || token.Kind != modelcfg.ProviderKindAudio ||
		token.Subcategory != modelcfg.SubcategoryTTS {
		t.Fatalf("tts derivation row = %+v", token)
	}
	if token, ok := derived["stt"]; !ok || token.Subcategory != modelcfg.SubcategoryASR {
		t.Fatalf("stt derivation row = %+v", token)
	}
	// The client dialect is not published as a server family: the table is the
	// family vocabulary, not the UI alias list.
	for _, clientOnly := range []string{"chat", "voice", "t2i", "t2v", "text-to-speech"} {
		if _, ok := derived[clientOnly]; ok {
			t.Fatalf("the derivation table publishes the client dialect token %q", clientOnly)
		}
	}
}

// TestModelListPublishesEachEntryTaxonomy pins the per-entry half: a resolved
// provider and model carry their taxonomy block on both views, and an
// unclassified family publishes kind "" explicitly rather than a guessed kind.
func TestModelListPublishesEachEntryTaxonomy(t *testing.T) {
	provider := modelcfg.ProviderView{
		ProviderID:   "voice",
		ProviderType: modelcfg.ProviderTypeTTS,
		SurfaceKind:  modelcfg.SurfaceKindSpeech,
		Visibility:   modelcfg.VisibilityVisible,
		Access:       modelcfg.Access{Type: modelcfg.AccessTypeAPIKey, Env: "VOICE_KEY"},
		Taxonomy: &modelcfg.Taxonomy{
			Kind:          modelcfg.ProviderKindAudio,
			Subcategories: []modelcfg.Subcategory{modelcfg.SubcategoryTTS},
			Source:        modelcfg.TaxonomySourceDerived,
		},
		Models: []modelcfg.ModelView{{
			ProviderID:   "voice",
			ProviderType: modelcfg.ProviderTypeTTS,
			SurfaceKind:  modelcfg.SurfaceKindSpeech,
			Taxonomy: &modelcfg.Taxonomy{
				Kind:          modelcfg.ProviderKindAudio,
				Subcategories: []modelcfg.Subcategory{modelcfg.SubcategoryTTS},
				Source:        modelcfg.TaxonomySourceDeclared,
			},
			Enabled:    true,
			Executable: true,
			Selectable: true,
		}},
		Executable: true,
		Selectable: true,
	}
	unclassifiedProvider := modelcfg.ProviderView{
		ProviderID:   "holo",
		ProviderType: "hologram",
		SurfaceKind:  modelcfg.SurfaceKindGeneric,
		Visibility:   modelcfg.VisibilityVisible,
		Access:       modelcfg.Access{Type: modelcfg.AccessTypeAPIKey, Env: "HOLO_KEY"},
		Taxonomy: &modelcfg.Taxonomy{
			Source: modelcfg.TaxonomySourceUnclassified,
		},
		Models: []modelcfg.ModelView{{
			ProviderID:   "holo",
			ProviderType: "hologram",
			SurfaceKind:  modelcfg.SurfaceKindGeneric,
			Taxonomy: &modelcfg.Taxonomy{
				Source: modelcfg.TaxonomySourceUnclassified,
			},
			Enabled:    true,
			Executable: true,
			Selectable: true,
		}},
		Executable: true,
		Selectable: true,
	}
	catalog := stubCatalog{
		providers: []modelcfg.ProviderView{provider, unclassifiedProvider},
		models:    append(append([]modelcfg.ModelView{}, provider.Models...), unclassifiedProvider.Models...),
	}
	server := httptest.NewServer(New(Config{Models: catalog, Logger: testLogger()}))
	defer server.Close()
	tenant := uuid.New()

	var raw json.RawMessage
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/providers", tenant, nil, &raw); code != 200 {
		t.Fatalf("GET /v1/providers = %d %s", code, raw)
	}
	for _, want := range []string{
		`"taxonomy":{"kind":"audio","subcategories":["tts"],"source":"derived"}`,
		`"taxonomy":{"kind":"audio","subcategories":["tts"],"source":"declared"}`,
		`"taxonomy":{"kind":"","source":"unclassified"}`,
	} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("the settings view lost %s: %s", want, raw)
		}
	}
	var settings providersResponse
	if err := json.Unmarshal(raw, &settings); err != nil {
		t.Fatal(err)
	}
	if len(settings.Providers) != 2 {
		t.Fatalf("settings providers = %d", len(settings.Providers))
	}
	if settings.Providers[0].Taxonomy == nil || !settings.Providers[0].Taxonomy.Has(modelcfg.SubcategoryTTS) {
		t.Fatalf("voice provider taxonomy = %+v", settings.Providers[0].Taxonomy)
	}
	if settings.Providers[1].Taxonomy == nil || !settings.Providers[1].Taxonomy.Unclassified() {
		t.Fatalf("unclassified provider taxonomy = %+v", settings.Providers[1].Taxonomy)
	}
}
