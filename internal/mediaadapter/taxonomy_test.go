package mediaadapter

import (
	"testing"

	"github.com/jixoai/keel/internal/modelcfg"
)

// The taxonomy pins for the media adapter. The adapter names one family per
// Error/Usage row; each of those families must exist in the seven-kind provider
// taxonomy the resolver and the settings surface publish, or an error would
// name a family no classification describes.

// TestAdapterFamiliesClassifyInTheProviderTaxonomy pins Family* against
// modelcfg.ClassifyFamily: every family the adapter can name classifies, and
// the kind it classifies to is the one the family means.
func TestAdapterFamiliesClassifyInTheProviderTaxonomy(t *testing.T) {
	cases := []struct {
		family      string
		wantKind    modelcfg.ProviderKind
		wantSubtype modelcfg.Subcategory
	}{
		{FamilyImage, modelcfg.ProviderKindImage, ""},
		{FamilyVideo, modelcfg.ProviderKindVideo, ""},
		{FamilyTTS, modelcfg.ProviderKindAudio, modelcfg.SubcategoryTTS},
		{FamilySTT, modelcfg.ProviderKindAudio, modelcfg.SubcategoryASR},
		{FamilyDecision, modelcfg.ProviderKindSystemOne, ""},
	}
	for _, tc := range cases {
		kind, subtype, ok := modelcfg.ClassifyFamily(tc.family)
		if !ok {
			t.Fatalf("adapter family %q does not classify in the provider taxonomy", tc.family)
		}
		if kind != tc.wantKind {
			t.Fatalf("adapter family %q classified as %q, want %q", tc.family, kind, tc.wantKind)
		}
		if subtype != tc.wantSubtype {
			t.Fatalf("adapter family %q classified subcategory %q, want %q",
				tc.family, subtype, tc.wantSubtype)
		}
	}
}

// TestAdapterFamiliesAreNotDeferredSubcategories pins that no Error.Family
// names a capability this build cannot express: a diagnostic family must
// describe a call path that exists.
func TestAdapterFamiliesAreNotDeferredSubcategories(t *testing.T) {
	families := []string{FamilyImage, FamilyVideo, FamilyTTS, FamilySTT, FamilyDecision}
	deferred := []modelcfg.Subcategory{
		modelcfg.SubcategoryOCR,
		modelcfg.SubcategoryOmni,
		modelcfg.SubcategoryInpaint,
		modelcfg.SubcategoryUpscale,
		modelcfg.SubcategoryVoiceClone,
		modelcfg.SubcategoryMusic,
		modelcfg.SubcategoryMultimodal,
		modelcfg.SubcategoryV2V,
		modelcfg.SubcategoryLipSync,
	}
	for _, subcategory := range deferred {
		if subcategory.FirstClass() {
			t.Fatalf("subcategory %q is first-class; the deferred list needs updating", subcategory)
		}
		for _, family := range families {
			if family == string(subcategory) {
				t.Fatalf("adapter family %q names a deferred subcategory", family)
			}
		}
	}
}
