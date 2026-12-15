package modelprovider_test

import (
	"testing"

	"github.com/jixoai/keel/internal/modelcfg"
	"github.com/jixoai/keel/internal/modelprovider"
)

// The registry's provider type vocabulary predates the seven-kind taxonomy: it
// declares families (llm/realtime/image/video/decision/tts/stt) and its
// vocabulary is open by design (a plugin may declare "embedding"). The taxonomy
// does not replace that vocabulary; it classifies the families both sides name.
// These pins keep the two from drifting into different dialects.

// TestBuiltinTypeIDsClassifyInTheTaxonomy pins every builtin family id to a
// provider kind. A builtin family outside the taxonomy would mean the shipped
// vocabulary describes a capability family the seven kinds cannot place.
func TestBuiltinTypeIDsClassifyInTheTaxonomy(t *testing.T) {
	faces := map[string]modelcfg.ProviderKind{
		modelprovider.TypeLLM:      modelcfg.ProviderKindLLM,
		modelprovider.TypeRealtime: modelcfg.ProviderKindRealtime,
		modelprovider.TypeImage:    modelcfg.ProviderKindImage,
		modelprovider.TypeVideo:    modelcfg.ProviderKindVideo,
		modelprovider.TypeDecision: modelcfg.ProviderKindSystemOne,
		modelprovider.TypeTTS:      modelcfg.ProviderKindAudio,
		modelprovider.TypeSTT:      modelcfg.ProviderKindAudio,
	}
	for _, typeID := range modelprovider.BuiltinTypeIDs() {
		want, ok := faces[typeID]
		if !ok {
			t.Fatalf("builtin provider type %q is not in the taxonomy pin table; update it", typeID)
		}
		kind, _, ok := modelcfg.ClassifyFamily(typeID)
		if !ok {
			t.Fatalf("builtin provider type %q does not classify in the provider taxonomy", typeID)
		}
		if kind != want {
			t.Fatalf("builtin provider type %q classified as %q, want %q", typeID, kind, want)
		}
	}
}

// TestFirstBatchFamiliesAreIndependent pins the registries' rejection of
// folding TTS/STT/realtime into llm or image, and adds the taxonomy half: the
// three audio-side rows are all one provider kind (audio), while realtime is
// its own kind. A client that opened a panel from the kind alone must be able
// to tell them apart from their families.
func TestFirstBatchFamiliesAreIndependent(t *testing.T) {
	audioKind, _, _ := modelcfg.ClassifyFamily(modelprovider.TypeTTS)
	sttKind, _, _ := modelcfg.ClassifyFamily(modelprovider.TypeSTT)
	if audioKind != sttKind || audioKind != modelcfg.ProviderKindAudio {
		t.Fatalf("tts/stt classify as %q/%q, want audio/audio", audioKind, sttKind)
	}
	realtimeKind, _, _ := modelcfg.ClassifyFamily(modelprovider.TypeRealtime)
	if realtimeKind != modelcfg.ProviderKindRealtime {
		t.Fatalf("realtime classified as %q, want realtime", realtimeKind)
	}
	if realtimeKind == audioKind {
		t.Fatalf("realtime and the speech rows must be different provider kinds, both are %q", audioKind)
	}
	// The two speech families must carry their own subcategory: they share one
	// kind and one surface, and only the subcategory distinguishes them.
	_, ttsSubcategory, _ := modelcfg.ClassifyFamily(modelprovider.TypeTTS)
	_, sttSubcategory, _ := modelcfg.ClassifyFamily(modelprovider.TypeSTT)
	if ttsSubcategory == sttSubcategory {
		t.Fatalf("tts and stt derived the same subcategory %q", ttsSubcategory)
	}
	if !ttsSubcategory.FirstClass() || !sttSubcategory.FirstClass() {
		t.Fatalf("derived speech subcategories must be first-class: %q/%q", ttsSubcategory, sttSubcategory)
	}
}

// TestPluginDeclaredFamiliesStayUnclassified pins the openness the registry
// promises: a plugin family this taxonomy has never heard of must not be
// rejected or downgraded. ClassifyFamily reports it unclassified (ok=false),
// which is exactly the "keep every execution path, publish no kind" answer; the
// embedding family is the one plugin-style token the taxonomy does place.
func TestPluginDeclaredFamiliesStayUnclassified(t *testing.T) {
	for _, family := range []string{"hologram", "plugin.vision-v2", "generic", "my-ext"} {
		if kind, _, ok := modelcfg.ClassifyFamily(family); ok {
			t.Fatalf("plugin family %q must stay unclassified, classified as %q", family, kind)
		}
	}
	if kind, _, ok := modelcfg.ClassifyFamily("embedding"); !ok || kind != modelcfg.ProviderKindEmbedding {
		t.Fatalf("the embedding family classified as %q/%v, want embedding", kind, ok)
	}
}
