package modelcfg

import (
	"encoding/json"
	"strings"
	"testing"
)

// The provider taxonomy (issue #372). These tests pin the closed vertices,
// every subcategory's owning kind, the first-class/deferred split, the
// derivation table, and the two guarantees the lane must not trade away: a
// wrong declaration never makes an entry unexecutable, and an unknown family
// is never downgraded to a made-up kind.

// TestProviderKindsAreTheSevenOwnedKinds pins the top-level vocabulary and its
// display order. The seven kinds are the Owner's list (issue #372); adding or
// removing one is a product decision, not a refactor.
func TestProviderKindsAreTheSevenOwnedKinds(t *testing.T) {
	want := []string{"llm", "realtime", "image", "audio", "embedding", "systemone", "video"}
	got := ProviderKindTokens()
	if len(got) != len(want) {
		t.Fatalf("ProviderKindTokens() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ProviderKindTokens() = %v, want %v", got, want)
		}
	}
	for _, token := range want {
		kind := ProviderKind(token)
		if !kind.Valid() {
			t.Fatalf("%q is not a valid provider kind", token)
		}
	}
	// The copy is fresh: a caller must not be able to mutate the vocabulary.
	kinds := ProviderKinds()
	kinds[0] = "hologram"
	if ProviderKinds()[0] != ProviderKindLLM {
		t.Fatal("ProviderKinds() returned a live slice")
	}
}

// TestSubcategoriesArePartitionedByKind pins that every subcategory belongs to
// exactly one kind, that the per-kind vocabulary is non-empty, and that the
// whole set is the union — so a token cannot be silently shared by two kinds.
func TestSubcategoriesArePartitionedByKind(t *testing.T) {
	total := 0
	for _, kind := range ProviderKinds() {
		values := Subcategories(kind)
		if len(values) == 0 {
			t.Fatalf("kind %q has no subcategories", kind)
		}
		total += len(values)
		for _, value := range values {
			if owner := value.Kind(); owner != kind {
				t.Fatalf("subcategory %q of kind %q reports owning kind %q", value, kind, owner)
			}
		}
	}
	if len(AllSubcategoryTokens()) != total {
		t.Fatalf("AllSubcategoryTokens() has %d entries, per-kind vocabularies have %d",
			len(AllSubcategoryTokens()), total)
	}
	// An unknown kind owns nothing, and nil is not "any".
	if got := Subcategories(ProviderKind("hologram")); got != nil {
		t.Fatalf("Subcategories(unknown) = %v, want nil", got)
	}
	if got := Subcategories(ProviderKind("")); got != nil {
		t.Fatalf("Subcategories(\"\") = %v, want nil", got)
	}
}

// TestEveryDeclaredSubcategoryIsFirstClassOrDeferred pins the split: every
// vocabulary token is exactly one of the two, and the deferred set is the
// documented one. Deferred tokens stay in the vocabulary on purpose (the
// settings surface lists them as coming later) but a document must not declare
// them.
func TestEveryDeclaredSubcategoryIsFirstClassOrDeferred(t *testing.T) {
	wantDeferred := []Subcategory{
		SubcategoryOCR,
		SubcategoryOmni,
		SubcategoryInpaint,
		SubcategoryUpscale,
		SubcategoryVoiceClone,
		SubcategoryMusic,
		SubcategoryMultimodal,
		SubcategoryV2V,
		SubcategoryLipSync,
	}
	for _, value := range []Subcategory{
		SubcategoryChat, SubcategoryReasoning, SubcategoryCode, SubcategoryVision,
		SubcategoryVoice, SubcategoryT2I, SubcategoryI2I, SubcategoryASR,
		SubcategoryTTS, SubcategoryTextEmbedding, SubcategoryModeration,
		SubcategoryGuardrail, SubcategoryClassification, SubcategoryRerank,
		SubcategoryScoring, SubcategoryT2V, SubcategoryI2V,
	} {
		if value.Deferred() || !value.FirstClass() {
			t.Fatalf("%q must be first-class", value)
		}
	}
	for _, value := range wantDeferred {
		if !value.Deferred() || value.FirstClass() {
			t.Fatalf("%q must be deferred", value)
		}
	}
	// Every token of the vocabulary is one of the two: no third answer.
	for _, token := range AllSubcategoryTokens() {
		value := Subcategory(token)
		if value.FirstClass() == value.Deferred() {
			t.Fatalf("%q is neither first-class nor deferred", token)
		}
	}
}

// TestParseProviderKindRejectsUnknownTokens is the rejection contract for the
// top-level vocabulary: missing, padded, mixed-case and unknown tokens are all
// refused with the allowed set. Mixed case is refused because the vocabulary is
// exact — "Audio" is not "audio", and accepting it would publish a token no
// consumer can compare.
func TestParseProviderKindRejectsUnknownTokens(t *testing.T) {
	for _, raw := range []string{"", " audio", "audio ", "Audio", "AUDIO", "hologram", "llm/audio", "text"} {
		if _, err := ParseProviderKind(raw); err == nil {
			t.Fatalf("ParseProviderKind(%q) accepted the token", raw)
		}
	}
	for _, token := range ProviderKindTokens() {
		if _, err := ParseProviderKind(token); err != nil {
			t.Fatalf("ParseProviderKind(%q) = %v", token, err)
		}
	}
}

// TestDeclaredSubcategoryIsKindAndImplementationChecked: a declaration must
// name a token of its own kind, and a deferred token is refused by name with
// the declarable set. These are the two ways a declaration can lie about a
// capability nothing serves.
func TestDeclaredSubcategoryIsKindAndImplementationChecked(t *testing.T) {
	if _, err := DeclaredSubcategory(ProviderKindAudio, "tts"); err != nil {
		t.Fatalf("audio/tts must declare: %v", err)
	}
	if _, err := DeclaredSubcategory(ProviderKindAudio, "inpaint"); err == nil {
		t.Fatal("audio/inpaint must be refused (wrong kind)")
	} else if !strings.Contains(err.Error(), "belongs to kind") {
		t.Fatalf("wrong-kind refusal must name the owning kind: %v", err)
	}
	if _, err := DeclaredSubcategory(ProviderKindAudio, "voice-clone"); err == nil {
		t.Fatal("audio/voice-clone must be refused (deferred)")
	} else if !strings.Contains(err.Error(), "not implemented by this build") {
		t.Fatalf("deferred refusal must say so: %v", err)
	}
	if _, err := DeclaredSubcategory(ProviderKindImage, "inpaint"); err == nil {
		t.Fatal("image/inpaint must be refused (deferred)")
	}
	if _, err := DeclaredSubcategory(ProviderKindLLM, "chat"); err != nil {
		t.Fatalf("llm/chat must declare: %v", err)
	}
	if _, err := DeclaredSubcategory(ProviderKind("hologram"), "chat"); err == nil {
		t.Fatal("an unknown kind must not accept subcategories")
	}
	if _, err := DeclaredSubcategory(ProviderKindLLM, "hologram"); err == nil {
		t.Fatal("an unknown subcategory must be refused")
	}
	// ParseSubcategory still answers the whole vocabulary: only a declaration
	// is refused the deferred set.
	if _, err := ParseSubcategory("voice-clone"); err != nil {
		t.Fatalf("ParseSubcategory must accept a deferred vocabulary token: %v", err)
	}
}

// TestTaxonomyDeclarationValidation pins the block-level rules: the kind is
// required, subcategories are optional but unique, and each is declared-checked.
func TestTaxonomyDeclarationValidation(t *testing.T) {
	valid := TaxonomyDeclaration{Kind: "image", Subcategories: []string{"t2i", "i2i"}}
	kind, subcategories, err := valid.Validate()
	if err != nil {
		t.Fatalf("valid declaration refused: %v", err)
	}
	if kind != ProviderKindImage || len(subcategories) != 2 || subcategories[0] != SubcategoryT2I {
		t.Fatalf("declaration parsed as %q/%v", kind, subcategories)
	}
	if _, _, err := (TaxonomyDeclaration{Kind: ""}).Validate(); err == nil {
		t.Fatal("a missing kind must be refused")
	}
	if _, _, err := (TaxonomyDeclaration{
		Kind: "image", Subcategories: []string{"t2i", "t2i"},
	}).Validate(); err == nil {
		t.Fatal("a duplicated subcategory must be refused")
	}
	if _, _, err := (TaxonomyDeclaration{Kind: "image", Subcategories: []string{"tts"}}).Validate(); err == nil {
		t.Fatal("a foreign subcategory must be refused")
	}
	// A declaration with a kind and no subcategories is legal: the kind is the
	// coarse claim and the subcategory may genuinely not be declared.
	if _, subcategories, err := (TaxonomyDeclaration{Kind: "video"}).Validate(); err != nil {
		t.Fatalf("kind-only declaration refused: %v", err)
	} else if len(subcategories) != 0 {
		t.Fatalf("kind-only declaration produced subcategories %v", subcategories)
	}
}

// TestClassifyFamilyIsTheAliasTable pins the derivation table: only tokens the
// repository already uses classify, the token's own subcategory is derived only
// when the token states one, and everything else (plugin families, generic,
// client dialect) stays unclassified.
func TestClassifyFamilyIsTheAliasTable(t *testing.T) {
	cases := []struct {
		family      string
		kind        ProviderKind
		subcategory Subcategory
		ok          bool
	}{
		{"llm", ProviderKindLLM, "", true},
		{" LLM ", ProviderKindLLM, "", true},
		{"Text", ProviderKindLLM, "", true},
		// An absent family is the documented legacy llm default.
		{"", ProviderKindLLM, "", true},
		{"realtime", ProviderKindRealtime, "", true},
		{"image", ProviderKindImage, "", true},
		{"video", ProviderKindVideo, "", true},
		{"audio", ProviderKindAudio, "", true},
		{"tts", ProviderKindAudio, SubcategoryTTS, true},
		{"stt", ProviderKindAudio, SubcategoryASR, true},
		{"asr", ProviderKindAudio, SubcategoryASR, true},
		{"embedding", ProviderKindEmbedding, "", true},
		{"decision", ProviderKindSystemOne, "", true},
		{"systemone", ProviderKindSystemOne, "", true},
		{"rerank", ProviderKindSystemOne, SubcategoryRerank, true},
		// Unclassified families keep executing and publish no kind.
		{"generic", "", "", false},
		{"hologram", "", "", false},
		// The client dialect is not a server vocabulary token.
		{"chat", "", "", false},
		{"voice", "", "", false},
		{"t2i", "", "", false},
		{"text-to-speech", "", "", false},
	}
	for _, tc := range cases {
		kind, sub, ok := ClassifyFamily(tc.family)
		if ok != tc.ok || kind != tc.kind || sub != tc.subcategory {
			t.Fatalf("ClassifyFamily(%q) = %q/%q/%v, want %q/%q/%v",
				tc.family, kind, sub, ok, tc.kind, tc.subcategory, tc.ok)
		}
	}
}

// TestProviderKindForModelKindCoversTheModelVocabularies pins the bridge: every
// model kind the v2 document accepts maps onto one of the seven kinds, and the
// mapping is a function (no model kind maps to two provider kinds). The v2
// vocabulary itself is pinned in internal/modelkind's external test, which
// imports this package.
func TestProviderKindForModelKindCoversTheModelVocabularies(t *testing.T) {
	cases := map[string]ProviderKind{
		"text":      ProviderKindLLM,
		"image":     ProviderKindImage,
		"video":     ProviderKindVideo,
		"realtime":  ProviderKindRealtime,
		"decision":  ProviderKindSystemOne,
		"rerank":    ProviderKindSystemOne,
		"tts":       ProviderKindAudio,
		"asr":       ProviderKindAudio,
		"embedding": ProviderKindEmbedding,
		"":          "",
		"hologram":  "",
	}
	for modelKind, want := range cases {
		if got := ProviderKindForModelKind(modelKind); got != want {
			t.Fatalf("ProviderKindForModelKind(%q) = %q, want %q", modelKind, got, want)
		}
		if got := ProviderKindForModelKind(modelKind); got != "" && !got.Valid() {
			t.Fatalf("ProviderKindForModelKind(%q) returned an unknown kind %q", modelKind, got)
		}
	}
}

// TestTaxonomyDerivationIsDocumented pins the derivation outcome for a provider
// with no declaration: the family token decides, and the audio family's speech
// rows carry their subcategory while the multi-subcategory families carry none.
func TestTaxonomyDerivationIsDocumented(t *testing.T) {
	cases := []struct {
		family        string
		kind          ProviderKind
		subcategories []Subcategory
	}{
		{"", ProviderKindLLM, nil}, // absent family is llm (the legacy default)
		{"llm", ProviderKindLLM, nil},
		{"image", ProviderKindImage, nil},
		{"video", ProviderKindVideo, nil},
		{"realtime", ProviderKindRealtime, nil},
		{"tts", ProviderKindAudio, []Subcategory{SubcategoryTTS}},
		{"stt", ProviderKindAudio, []Subcategory{SubcategoryASR}},
		{"asr", ProviderKindAudio, []Subcategory{SubcategoryASR}},
		{"embedding", ProviderKindEmbedding, nil},
		{"decision", ProviderKindSystemOne, nil},
		{"systemone", ProviderKindSystemOne, nil},
		{"rerank", ProviderKindSystemOne, []Subcategory{SubcategoryRerank}},
		{"generic", "", nil},
		{"hologram", "", nil},
	}
	for _, tc := range cases {
		taxonomy, err := deriveTaxonomy(tc.family, nil)
		if err != nil {
			t.Fatalf("deriveTaxonomy(%q) = %v", tc.family, err)
		}
		if taxonomy.Kind != tc.kind {
			t.Fatalf("deriveTaxonomy(%q).Kind = %q, want %q", tc.family, taxonomy.Kind, tc.kind)
		}
		if len(taxonomy.Subcategories) != len(tc.subcategories) {
			t.Fatalf("deriveTaxonomy(%q).Subcategories = %v, want %v",
				tc.family, taxonomy.Subcategories, tc.subcategories)
		}
		for i, want := range tc.subcategories {
			if taxonomy.Subcategories[i] != want {
				t.Fatalf("deriveTaxonomy(%q).Subcategories[%d] = %q, want %q",
					tc.family, i, taxonomy.Subcategories[i], want)
			}
		}
		wantSource := TaxonomySourceDerived
		if tc.kind == "" {
			wantSource = TaxonomySourceUnclassified
			if taxonomy.Source != TaxonomySourceUnclassified || !taxonomy.Unclassified() {
				t.Fatalf("deriveTaxonomy(%q).Source = %q, want %q", tc.family, taxonomy.Source, wantSource)
			}
		}
		if taxonomy.Source != wantSource {
			t.Fatalf("deriveTaxonomy(%q).Source = %q, want %q", tc.family, taxonomy.Source, wantSource)
		}
	}
}

// TestDeclaredTaxonomyWinsAndContradictionIsAnIssue pins both halves of the
// declaration rule: a declaration overrides the family derivation, and a
// contradiction between the two is reported (with the family answer kept) but
// never makes the entry unexecutable.
func TestDeclaredTaxonomyWinsAndContradictionIsAnIssue(t *testing.T) {
	declared := &TaxonomyDeclaration{Kind: "image", Subcategories: []string{"i2i"}}
	taxonomy, err := deriveTaxonomy("image", declared)
	if err != nil {
		t.Fatalf("a consistent declaration must be accepted: %v", err)
	}
	if taxonomy.Kind != ProviderKindImage || taxonomy.Source != TaxonomySourceDeclared ||
		!taxonomy.Has(SubcategoryI2I) {
		t.Fatalf("declared taxonomy = %+v", taxonomy)
	}

	// The provider declares llm but is a tts family: the family wins for
	// execution, and the conflict is an error for the settings view.
	taxonomy, err = deriveTaxonomy("tts", &TaxonomyDeclaration{Kind: "llm"})
	if err == nil {
		t.Fatal("a contradicting declaration must be reported")
	}
	if !strings.Contains(err.Error(), "contradicts") {
		t.Fatalf("conflict message must say so: %v", err)
	}
	if taxonomy.Kind != ProviderKindAudio || taxonomy.Source != TaxonomySourceDerived {
		t.Fatalf("conflict fallback = %+v, want the family derivation", taxonomy)
	}

	// An unclassified family may declare a kind: the document is the only
	// statement of intent there is, so it is accepted.
	taxonomy, err = deriveTaxonomy("my-plugin-family", &TaxonomyDeclaration{Kind: "audio", Subcategories: []string{"tts"}})
	if err != nil {
		t.Fatalf("a declaration on an unclassified family must be accepted: %v", err)
	}
	if taxonomy.Kind != ProviderKindAudio || taxonomy.Source != TaxonomySourceDeclared {
		t.Fatalf("unclassified family declaration = %+v", taxonomy)
	}
}

// TestDeclaredTaxonomySurvivesResolution is the resolution half: the provider
// and model views carry the taxonomy, a model declaration wins over the
// provider's, and a per-model family override re-derives.
func TestDeclaredTaxonomySurvivesResolution(t *testing.T) {
	doc := testCatalogDoc([]any{
		testProviderWithType("gw", ProviderTypeLLM,
			APITypeOpenAIChatCompletions, "https://gw.example/v1", "GW_KEY", "chat-model", "code-model"),
	})
	providers := doc["providers"].([]any)
	providers[0].(map[string]any)["taxonomy"] = map[string]any{
		"kind":          "llm",
		"subcategories": []any{"chat"},
	}
	doc["providerModelRules"] = []any{
		map[string]any{
			"providerId": "gw",
			"modelId":    "code-model",
			"config": map[string]any{
				"taxonomy": map[string]any{"kind": "llm", "subcategories": []any{"code"}},
			},
		},
	}
	resolution := resolveFrom(t, loadTestCatalog(t, doc), Overlay{})

	provider := mustFindProvider(t, resolution, "gw")
	if provider.Taxonomy == nil || provider.Taxonomy.Kind != ProviderKindLLM ||
		provider.Taxonomy.Source != TaxonomySourceDeclared ||
		!provider.Taxonomy.Has(SubcategoryChat) {
		t.Fatalf("provider taxonomy = %+v", provider.Taxonomy)
	}

	chat := mustFindModel(t, resolution, "gw", "chat-model")
	if chat.Taxonomy == nil || chat.Taxonomy.Kind != ProviderKindLLM ||
		!chat.Taxonomy.Has(SubcategoryChat) || chat.Taxonomy.Source != TaxonomySourceDeclared {
		t.Fatalf("inheriting model taxonomy = %+v", chat.Taxonomy)
	}
	code := mustFindModel(t, resolution, "gw", "code-model")
	if code.Taxonomy == nil || !code.Taxonomy.Has(SubcategoryCode) ||
		code.Taxonomy.Has(SubcategoryChat) {
		t.Fatalf("declared model taxonomy = %+v", code.Taxonomy)
	}
}

// TestModelTaxonomyConflictKeepsTheModelExecutable is the model-level half of
// the no-silent-downgrade guard: a model rule that declares a kind contradicting
// its effective family keeps the model's execution path, keeps Selectable, and
// reports the contradiction at taxonomy.kind. The provider-level guard above
// cannot stand in for this one: the model path re-derives its own taxonomy and
// appends its own issue, so deleting that append has to fail here.
func TestModelTaxonomyConflictKeepsTheModelExecutable(t *testing.T) {
	doc := testCatalogDoc([]any{
		testProviderWithType("gw", ProviderTypeLLM,
			APITypeOpenAIChatCompletions, "https://gw.example/v1", "GW_KEY", "chat-model"),
	})
	doc["providerModelRules"] = []any{
		map[string]any{
			"providerId": "gw",
			"modelId":    "chat-model",
			"config": map[string]any{
				"taxonomy": map[string]any{"kind": "video"},
			},
		},
	}
	resolution := resolveFrom(t, loadTestCatalog(t, doc), Overlay{})

	// The provider itself declares nothing, so it is not the one reporting the
	// conflict: the issue can only come from the model's own derivation.
	provider := mustFindProvider(t, resolution, "gw")
	for _, issue := range provider.Issues {
		if issue.Field == "taxonomy.kind" {
			t.Fatalf("the provider carries the model's conflict: %v", issueMessages(provider.Issues))
		}
	}
	if !provider.Executable || provider.Taxonomy == nil ||
		provider.Taxonomy.Kind != ProviderKindLLM || provider.Taxonomy.Source != TaxonomySourceDerived {
		t.Fatalf("provider taxonomy = %+v, want the llm derivation", provider.Taxonomy)
	}

	model := mustFindModel(t, resolution, "gw", "chat-model")
	if !model.Executable || !model.Selectable {
		t.Fatalf("a model taxonomy conflict must not clear Executable/Selectable, issues: %v",
			issueMessages(model.Issues))
	}
	requireIssue(t, model.Issues, "taxonomy.kind",
		`taxonomy.kind "video" contradicts the family "llm", which is kind "llm"`)
	// The family stays the execution fact: the model publishes the derived llm
	// kind, not the contradicting declaration.
	if model.Taxonomy == nil || model.Taxonomy.Kind != ProviderKindLLM ||
		model.Taxonomy.Source != TaxonomySourceDerived {
		t.Fatalf("conflicting model taxonomy = %+v, want the family derivation", model.Taxonomy)
	}
}

// TestTaxonomyConflictKeepsTheEntryExecutable is the no-silent-downgrade guard:
// a provider whose declaration contradicts its family still executes (and its
// model stays selectable), and the settings view carries the conflict as an
// issue rather than a completeness defect.
func TestTaxonomyConflictKeepsTheEntryExecutable(t *testing.T) {
	doc := testCatalogDoc([]any{
		testProviderWithType("voice", ProviderTypeTTS,
			APITypeOpenAIChatCompletions, "https://voice.example/v1", "VOICE_KEY", "voice-model"),
	})
	providers := doc["providers"].([]any)
	providers[0].(map[string]any)["taxonomy"] = map[string]any{"kind": "video"}
	resolution := resolveFrom(t, loadTestCatalog(t, doc), Overlay{})

	provider := mustFindProvider(t, resolution, "voice")
	if !provider.Executable {
		t.Fatalf("a taxonomy conflict must not clear Executable, issues: %v", issueMessages(provider.Issues))
	}
	requireIssue(t, provider.Issues, "taxonomy.kind",
		`taxonomy.kind "video" contradicts the family "tts", which is kind "audio"`)
	if provider.Taxonomy == nil || provider.Taxonomy.Kind != ProviderKindAudio ||
		provider.Taxonomy.Source != TaxonomySourceDerived {
		t.Fatalf("conflicting provider taxonomy = %+v, want the family derivation", provider.Taxonomy)
	}

	model := mustFindModel(t, resolution, "voice", "voice-model")
	if !model.Executable || !model.Selectable {
		t.Fatalf("a taxonomy conflict must not make the model unexecutable, issues: %v", issueMessages(model.Issues))
	}
	if model.Taxonomy == nil || model.Taxonomy.Kind != ProviderKindAudio {
		t.Fatalf("model taxonomy = %+v, want the audio family", model.Taxonomy)
	}
}

// TestUnclassifiedFamilyKeepsEveryProviderExecutable pins the open-family
// promise of the pre-taxonomy design: a plugin family ("hologram") and the
// builtin "generic" family keep executing, resolve their generic surface, and
// publish an explicitly unclassified taxonomy instead of a guessed kind.
func TestUnclassifiedFamilyKeepsEveryProviderExecutable(t *testing.T) {
	for _, family := range []string{ProviderTypeGeneric, "hologram", "my-plugin-family"} {
		doc := testCatalogDoc([]any{
			testProviderWithType("p-"+family, family,
				APITypeOpenAIChatCompletions, "https://"+family+".example/v1",
				"P_KEY", "m"),
		})
		resolution := resolveFrom(t, loadTestCatalog(t, doc), Overlay{})

		provider := mustFindProvider(t, resolution, "p-"+family)
		if !provider.Executable {
			t.Fatalf("%q provider must stay executable, issues: %v", family, issueMessages(provider.Issues))
		}
		if provider.Taxonomy == nil || !provider.Taxonomy.Unclassified() ||
			provider.Taxonomy.Source != TaxonomySourceUnclassified {
			t.Fatalf("%q provider taxonomy = %+v, want unclassified", family, provider.Taxonomy)
		}
		model := mustFindModel(t, resolution, "p-"+family, "m")
		if !model.Executable || !model.Selectable {
			t.Fatalf("%q model must stay executable/selectable, issues: %v", family, issueMessages(model.Issues))
		}
		if model.SurfaceKind != SurfaceKindGeneric {
			t.Fatalf("%q model surface = %q, want generic", family, model.SurfaceKind)
		}
		if model.Taxonomy == nil || !model.Taxonomy.Unclassified() {
			t.Fatalf("%q model taxonomy = %+v, want unclassified", family, model.Taxonomy)
		}
	}
}

// TestBuiltinAndDemoCatalogsStayExecutable is the regression guard for the lane:
// every provider and model the shipped catalogs declare keeps its executable
// flag and gains a taxonomy block. The demo provider declares one model per
// family, so it also proves the per-model override still derives per model.
func TestBuiltinAndDemoCatalogsStayExecutable(t *testing.T) {
	catalogs := map[string]*Catalog{
		"builtin": EmbeddedBuiltin(),
		"demo":    DemoCatalog(true),
	}
	for name, catalog := range catalogs {
		resolution := resolveFrom(t, catalog, Overlay{})
		if len(resolution.Providers) == 0 {
			t.Fatalf("%s: no providers resolved", name)
		}
		providerCount, modelCount := 0, 0
		for _, provider := range resolution.Providers {
			if !provider.Executable {
				t.Fatalf("%s: provider %q is not executable, issues: %v",
					name, provider.ProviderID, issueMessages(provider.Issues))
			}
			if provider.Taxonomy == nil {
				t.Fatalf("%s: provider %q carries no taxonomy", name, provider.ProviderID)
			}
			if provider.Taxonomy.Kind != "" && !provider.Taxonomy.Kind.Valid() {
				t.Fatalf("%s: provider %q taxonomy kind %q is not a provider kind",
					name, provider.ProviderID, provider.Taxonomy.Kind)
			}
			providerCount++
			for _, model := range provider.Models {
				if !model.Executable {
					t.Fatalf("%s: model %s/%s is not executable, issues: %v",
						name, provider.ProviderID, model.ModelID, issueMessages(model.Issues))
				}
				if model.Taxonomy == nil {
					t.Fatalf("%s: model %s/%s carries no taxonomy",
						name, provider.ProviderID, model.ModelID)
				}
				modelCount++
			}
		}
		if providerCount == 0 || modelCount == 0 {
			t.Fatalf("%s: resolved %d providers / %d models", name, providerCount, modelCount)
		}
	}

	// The demo provider's families are the per-model derivation, so each model
	// must land on the kind its family names, and its speech rows on the
	// audio subcategory.
	resolution := resolveFrom(t, DemoCatalog(true), Overlay{})
	demo := mustFindProvider(t, resolution, "demo")
	if demo.Taxonomy == nil || !demo.Taxonomy.Unclassified() {
		t.Fatalf("demo provider taxonomy = %+v, want unclassified (generic family)", demo.Taxonomy)
	}
	cases := map[string]struct {
		kind        ProviderKind
		subcategory Subcategory
	}{
		"demo-llm":      {ProviderKindLLM, ""},
		"demo-image":    {ProviderKindImage, ""},
		"demo-decision": {ProviderKindSystemOne, ""},
		"demo-realtime": {ProviderKindRealtime, ""},
		"demo-tts":      {ProviderKindAudio, SubcategoryTTS},
		"demo-stt":      {ProviderKindAudio, SubcategoryASR},
	}
	for modelID, want := range cases {
		model := mustFindModel(t, resolution, "demo", modelID)
		if model.Taxonomy == nil || model.Taxonomy.Kind != want.kind {
			t.Fatalf("%s taxonomy = %+v, want kind %q", modelID, model.Taxonomy, want.kind)
		}
		if model.Taxonomy.Source != TaxonomySourceDerived {
			t.Fatalf("%s taxonomy source = %q, want derived", modelID, model.Taxonomy.Source)
		}
		if want.subcategory != "" && !model.Taxonomy.Has(want.subcategory) {
			t.Fatalf("%s taxonomy = %+v, want subcategory %q", modelID, model.Taxonomy, want.subcategory)
		}
	}
}

// TestTaxonomyDeclarationIsStrictlyDecoded pins the document half: the block
// rejects unknown members, a missing kind, a foreign subcategory and a deferred
// subcategory at LoadCatalog time, so a saved document can never claim a
// capability nothing serves.
func TestTaxonomyDeclarationIsStrictlyDecoded(t *testing.T) {
	cases := []struct {
		name     string
		taxonomy map[string]any
		wantErr  string
	}{
		{
			name:     "valid declaration",
			taxonomy: map[string]any{"kind": "audio", "subcategories": []any{"tts", "asr"}},
		},
		{
			name:     "kind only",
			taxonomy: map[string]any{"kind": "audio"},
		},
		{
			name:     "unknown member",
			taxonomy: map[string]any{"kind": "audio", "source": "declared"},
			wantErr:  `unknown field "source"`,
		},
		{
			name:     "missing kind",
			taxonomy: map[string]any{"subcategories": []any{"tts"}},
			wantErr:  "kind is required",
		},
		{
			name:     "unknown kind",
			taxonomy: map[string]any{"kind": "hologram"},
			wantErr:  `kind "hologram" is not a provider kind`,
		},
		{
			name:     "padded kind",
			taxonomy: map[string]any{"kind": " audio"},
			wantErr:  "must not have surrounding whitespace",
		},
		{
			name:     "foreign subcategory",
			taxonomy: map[string]any{"kind": "audio", "subcategories": []any{"t2i"}},
			wantErr:  `belongs to kind "image"`,
		},
		{
			name:     "deferred subcategory",
			taxonomy: map[string]any{"kind": "audio", "subcategories": []any{"voice-clone"}},
			wantErr:  "not implemented by this build",
		},
		{
			name:     "duplicated subcategory",
			taxonomy: map[string]any{"kind": "audio", "subcategories": []any{"tts", "tts"}},
			wantErr:  "is duplicated",
		},
		{
			name:     "subcategories not an array",
			taxonomy: map[string]any{"kind": "audio", "subcategories": "tts"},
			wantErr:  "cannot unmarshal",
		},
	}
	provider := `{"id":"p","type":"audio","api":{"type":"openai-chat-completions","baseUrl":"https://p.example/v1"},"access":{"type":"api-key","env":"P_KEY"},"modelIds":["m"],"taxonomy":%s}`
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(tc.taxonomy)
			if err != nil {
				t.Fatal(err)
			}
			doc := `{"schemaVersion":1,"providers":[` + strings.Replace(provider, "%s", string(raw), 1) +
				`],"modelRules":[],"modelApiRules":[],"siteRules":[],"providerModelRules":[]}`
			_, err = LoadCatalog([]byte(doc))
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("valid declaration refused: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("the invalid declaration was accepted")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error %q does not name %q", err, tc.wantErr)
			}
		})
	}
}

// TestModelTaxonomyInRulesIsStrictlyDecoded pins the second document half: a
// rule-supplied taxonomy is validated too, so the settings editor cannot save a
// per-model claim the resolver would ignore (or a claim about a deferred
// capability).
func TestModelTaxonomyInRulesIsStrictlyDecoded(t *testing.T) {
	doc := `{"schemaVersion":1,"providers":[{"id":"p","api":{"type":"openai-chat-completions","baseUrl":"https://p.example/v1"},"access":{"type":"api-key","env":"P_KEY"},"modelIds":["m"]}],"modelRules":[],"modelApiRules":[],"siteRules":[],"providerModelRules":[{"providerId":"p","modelId":"m","config":{"taxonomy":{"kind":"image","subcategories":["inpaint"]}}}]}`
	_, err := LoadCatalog([]byte(doc))
	if err == nil {
		t.Fatal("a deferred subcategory in a model rule was accepted")
	}
	if !strings.Contains(err.Error(), "not implemented by this build") {
		t.Fatalf("error does not name the deferred refusal: %v", err)
	}

	doc = `{"schemaVersion":1,"providers":[{"id":"p","api":{"type":"openai-chat-completions","baseUrl":"https://p.example/v1"},"access":{"type":"api-key","env":"P_KEY"},"modelIds":["m"]}],"modelRules":[],"modelApiRules":[],"siteRules":[],"providerModelRules":[{"providerId":"p","modelId":"m","config":{"taxonomy":{"kind":"image","subcategories":["t2i"],"tier":"free"}}}]}`
	_, err = LoadCatalog([]byte(doc))
	if err == nil {
		t.Fatal("an unknown taxonomy member in a model rule was accepted")
	}
	if !strings.Contains(err.Error(), `unknown field "tier"`) {
		t.Fatalf("error does not name the unknown member: %v", err)
	}
}

// TestTaxonomySurvivesTheJSONProjection pins the wire shape: both views carry
// the block, the derived and declared sources are distinguishable, and an
// unclassified entry publishes kind "" explicitly rather than a guessed kind.
func TestTaxonomySurvivesTheJSONProjection(t *testing.T) {
	doc := testCatalogDoc([]any{
		testProviderWithType("voice", ProviderTypeTTS,
			APITypeOpenAIChatCompletions, "https://voice.example/v1", "VOICE_KEY", "voice-model"),
		testProviderWithType("holo", "hologram",
			APITypeOpenAIChatCompletions, "https://holo.example/v1", "HOLO_KEY", "holo-model"),
	})
	resolution := resolveFrom(t, loadTestCatalog(t, doc), Overlay{})
	raw, err := json.Marshal(resolution)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"taxonomy":{"kind":"audio","subcategories":["tts"],"source":"derived"}`,
		`"taxonomy":{"kind":"","source":"unclassified"}`,
	} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("resolution JSON lost %s: %s", want, raw)
		}
	}

	// A settings read must not be able to mutate the classification a resolution
	// keeps: Settings() clones the block.
	settings := resolution.Settings()
	for i := range settings {
		if settings[i].Taxonomy != nil && len(settings[i].Taxonomy.Subcategories) > 0 {
			settings[i].Taxonomy.Subcategories[0] = SubcategoryChat
		}
	}
	for _, provider := range resolution.Settings() {
		if provider.ProviderID == "voice" && provider.Taxonomy != nil &&
			len(provider.Taxonomy.Subcategories) > 0 &&
			provider.Taxonomy.Subcategories[0] != SubcategoryTTS {
			t.Fatal("Settings() returned a live taxonomy slice")
		}
	}
}

// TestPublishTaxonomyIsDeterministicallySorted pins the published derivation
// table's order: rows are grouped by kind in display order and sorted by family
// token inside each kind. It renders the vocabulary many times on purpose —
// without the explicit sort a Go map's iteration order would vary between calls
// and the pinned sequence would not hold.
func TestPublishTaxonomyIsDeterministicallySorted(t *testing.T) {
	want := []string{
		"llm", "text",
		"realtime",
		"image",
		"asr", "audio", "stt", "tts",
		"embedding",
		"decision", "rerank", "systemone",
		"video",
	}
	for attempt := 0; attempt < 100; attempt++ {
		vocabulary := PublishTaxonomy()
		got := make([]string, len(vocabulary.FamilyTokens))
		for i, token := range vocabulary.FamilyTokens {
			got[i] = token.Family
		}
		if strings.Join(got, " ") != strings.Join(want, " ") {
			t.Fatalf("attempt %d: derivation order = %q, want %q", attempt, got, want)
		}
	}
	// The kinds are in display order and every row of a kind precedes the next
	// kind's rows: the table is grouped, not merely sorted.
	previous := -1
	for _, token := range PublishTaxonomy().FamilyTokens {
		position := -1
		for i, kind := range ProviderKindTokens() {
			if kind == string(token.Kind) {
				position = i
				break
			}
		}
		if position < 0 {
			t.Fatalf("derivation row %q names %q, which is not a provider kind", token.Family, token.Kind)
		}
		if position < previous {
			t.Fatalf("derivation row %q (%q) is published after a later kind", token.Family, token.Kind)
		}
		previous = position
	}
}

// TestTenantTaxonomyPatchIsValidated pins the tenant half of the document rule:
// a sparse provider patch carrying a taxonomy block is refused on the same
// rules as the catalog (unknown member, foreign subcategory, deferred
// subcategory) and a legal one reaches the resolved provider view. Without this
// check a tenant could store a claim the resolver then ignores.
func TestTenantTaxonomyPatchIsValidated(t *testing.T) {
	invalid := []string{
		`{"providers":[{"id":"chat","taxonomy":{"kind":"hologram"}}]}`,
		`{"providers":[{"id":"chat","taxonomy":{"kind":"audio","subcategories":["t2i"]}}]}`,
		`{"providers":[{"id":"chat","taxonomy":{"kind":"audio","subcategories":["voice-clone"]}}]}`,
		`{"providers":[{"id":"chat","taxonomy":{"kind":"audio","source":"declared"}}]}`,
		`{"providers":[{"id":"chat","taxonomy":{"subcategories":["tts"]}}]}`,
		`{"providers":[{"id":"chat","taxonomy":"audio"}]}`,
	}
	for _, document := range invalid {
		if _, err := OverlayFromDocument([]byte(document), LegacyAgent{}); err == nil {
			t.Fatalf("tenant patch must be refused: %s", document)
		}
	}

	// A legal patch is applied and resolved: the catalog provider keeps its
	// family (llm) and gains the declared taxonomy block.
	overlay := mustOverlay(t, map[string]any{
		"providers": []any{
			map[string]any{
				"id":       "chat",
				"taxonomy": map[string]any{"kind": "llm", "subcategories": []any{"chat"}},
			},
		},
	}, LegacyAgent{})
	resolution := resolveFrom(t, newTestCatalog(t, nil), overlay)
	provider := mustFindProvider(t, resolution, "chat")
	if provider.Taxonomy == nil || provider.Taxonomy.Kind != ProviderKindLLM ||
		provider.Taxonomy.Source != TaxonomySourceDeclared ||
		!provider.Taxonomy.Has(SubcategoryChat) {
		t.Fatalf("tenant taxonomy patch = %+v, want the declared llm/chat block", provider.Taxonomy)
	}
	model := mustFindModel(t, resolution, "chat", "deepseek-v4.1-flash")
	if model.Taxonomy == nil || model.Taxonomy.Kind != ProviderKindLLM ||
		!model.Taxonomy.Has(SubcategoryChat) {
		t.Fatalf("model inherited taxonomy = %+v, want the tenant patch", model.Taxonomy)
	}
	if !provider.Executable || !model.Executable {
		t.Fatalf("a legal tenant taxonomy patch must keep the entry executable, issues: %v %v",
			issueMessages(provider.Issues), issueMessages(model.Issues))
	}
}

// mustJSON renders a fixture map for the strict-decode table.
func mustJSON(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal fixture: %v", err)
	}
	return string(raw)
}
