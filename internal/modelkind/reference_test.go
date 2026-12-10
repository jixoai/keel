package modelkind_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/modelkind"
)

// TestReferenceExactMatch pins the strongest match: the table's own model id,
// normalized (case/separator-insensitive) but not family-expanded.
func TestReferenceExactMatch(t *testing.T) {
	for _, probe := range []struct {
		modelID   string
		entryID   string
		matchedBy string
	}{
		{"deepseek-chat", "deepseek-chat", "exact"},
		{"DeepSeek-Chat", "deepseek-chat", "exact"},
		{"gpt-5", "gpt-5", "exact"},
		{"claude-sonnet-4-5", "claude-sonnet-4-5", "exact"},
		{"MiniMax-H3-Max", "minimax-h3-max", "exact"},
	} {
		match := modelkind.ModelReference(probe.modelID)
		if !match.Matched || match.Reference == nil {
			t.Fatalf("%q: no match", probe.modelID)
		}
		if match.MatchedBy != probe.matchedBy {
			t.Fatalf("%q matched by %q, want %q", probe.modelID, match.MatchedBy, probe.matchedBy)
		}
		if match.Reference.ModelID != probe.entryID {
			t.Fatalf("%q resolved to %q, want %q", probe.modelID, match.Reference.ModelID, probe.entryID)
		}
	}
}

func TestReferenceVendorPrefixIsNotPartOfTheIdentity(t *testing.T) {
	match := modelkind.ModelReference("openai/gpt-5")
	if !match.Matched || match.Reference == nil || match.Reference.ModelID != "gpt-5" {
		t.Fatalf("vendor-prefixed id: %+v", match)
	}
}

func TestReferenceAliasMatch(t *testing.T) {
	match := modelkind.ModelReference("deepseek-v4.1-flash")
	if !match.Matched || match.Reference == nil {
		t.Fatal("alias lookup missed")
	}
	if match.MatchedBy != "alias" && match.MatchedBy != "exact" {
		t.Fatalf("matchedBy = %q", match.MatchedBy)
	}
	if match.Reference.ModelID != "deepseek-v4-flash" {
		t.Fatalf("alias resolved to %q", match.Reference.ModelID)
	}
}

func TestReferenceFamilyPrefix(t *testing.T) {
	match := modelkind.ModelReference("deepseek-chat-0324")
	if !match.Matched || match.Reference == nil {
		t.Fatal("family prefix missed")
	}
	if match.MatchedBy != "family" {
		t.Fatalf("matchedBy = %q, want family", match.MatchedBy)
	}
	if match.Reference.ModelID != "deepseek-chat" {
		t.Fatalf("family resolved to %q", match.Reference.ModelID)
	}
}

func TestReferenceLongestFamilyWins(t *testing.T) {
	match := modelkind.ModelReference("deepseek-v4-flash-2027")
	if !match.Matched || match.Reference == nil || match.Reference.ModelID != "deepseek-v4-flash" {
		t.Fatalf("longest family: %+v", match)
	}
}

func TestReferenceTokenOverlap(t *testing.T) {
	match := modelkind.ModelReferenceForKind("anthropic-claude-sonnet-4-5-latest-2027", modelkind.KindText)
	if !match.Matched || match.Reference == nil {
		t.Fatal("token overlap missed")
	}
	if match.Reference.ModelID != "claude-sonnet-4-5" {
		t.Fatalf("token overlap resolved to %q", match.Reference.ModelID)
	}
	if match.MatchedBy != "token-overlap" {
		t.Fatalf("matchedBy = %q", match.MatchedBy)
	}
	if !match.KindMatched {
		t.Fatalf("a declared kind that agrees must report kindMatched: %+v", match)
	}
}

// TestReferenceTokenOverlapIsJaccard pins the metric the field matrix document
// states (交集/并集): similarity is |query ∩ entry| / |query ∪ entry|, not the
// query-coverage fraction. The two metrics disagree exactly on the documents
// where the entry's vocabulary is much larger than the query's, so the bound is
// built to be sensitive to that.
func TestReferenceTokenOverlapIsJaccard(t *testing.T) {
	// Query tokens: {totally, unrelated, claude, sonnet, frontier} (5).
	// The entry's token set is deliberately wider than the query's: the id,
	// family, every alias and a vendor tag contribute
	// {totally, unrelated, claude, sonnet, frontier, latest, anthropic, 4, 5,
	// pro} (10). Query coverage would be 5/5 = 1.0; Jaccard is 5/10 = 0.5 and
	// must miss. With the query-coverage metric this case matched (verified on
	// the pre-fix implementation), which is exactly the drift this test pins.
	table, err := modelkind.LoadReference([]byte(`{"schemaVersion":1,"models":[{
		"modelId":"claude-sonnet-4-5","family":"claude-sonnet-4-5",
		"aliases":["claude-sonnet-4-5-latest","anthropic/claude-sonnet-4-5","totally-unrelated-frontier","sonnet-4-5-pro"],
		"kind":"text","confidence":"reference","source":"t",
		"capabilities":{"input":["text"]}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	match := table.Lookup("totally-unrelated-claude-sonnet-frontier", modelkind.KindText)
	if match.Matched {
		t.Fatalf("Jaccard 5/10 is below 0.6 and must miss: %+v", match.Reference)
	}
	// The same query against the real table's narrower vocabulary does match:
	// query {anthropic, claude, sonnet, 4, 5, latest, 2027} (7) against entry
	// {claude, sonnet, 4, 5, latest, anthropic} (6), shared 6, Jaccard 6/7.
	if match := modelkind.ModelReferenceForKind("anthropic-claude-sonnet-4-5-latest-2027", modelkind.KindText); !match.Matched {
		t.Fatal("the documented Jaccard metric must still match the real entry")
	}
}

// TestReferenceLookupRefusesCrossKindCandidates is the discriminating suite for
// the borrowed-fact failure: a name-similar model of another kind must not
// answer with that kind's capability sheet.
func TestReferenceLookupRefusesCrossKindCandidates(t *testing.T) {
	cases := []struct {
		name    string
		modelID string
		kind    modelkind.Kind
	}{
		// gpt-4o used to resolve to gpt-4o-transcribe (kind=asr) on the single
		// shared tokens "gpt","4o".
		{name: "gpt-4o must not resolve to the ASR entry", modelID: "gpt-4o", kind: modelkind.KindText},
		// gemini-3-pro used to resolve to gemini-nano-banana-3 (kind=image).
		{name: "gemini-3-pro must not resolve to the image entry", modelID: "gemini-3-pro", kind: modelkind.KindText},
		// kling-2.1 used to resolve to gpt-5 (kind=text) on the numeric tokens
		// "2","1": a numeric-only overlap is not an identity.
		{name: "kling-2.1 must be a miss", modelID: "kling-2.1"},
		// gpt-4o-mini shares only "mini" with gpt-4.1-mini after "gpt"/"4o"
		// split differently; it must not borrow gpt-4.1's sheet.
		{name: "gpt-4o-mini must not match gpt-4.1 on mini alone", modelID: "gpt-4o-mini", kind: modelkind.KindText},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			match := modelkind.ModelReferenceForKind(tc.modelID, tc.kind)
			if match.Matched {
				t.Fatalf("%q resolved to %q (kind=%s, matchedBy=%s); it must be a miss",
					tc.modelID, match.Reference.ModelID, match.Reference.Kind, match.MatchedBy)
			}
			if match.Reference != nil {
				t.Fatalf("%q returned an entry on a miss: %+v", tc.modelID, match.Reference)
			}
		})
	}
}

// TestReferenceKindMatchedFlag pins the disclosure flag: an identity hit with
// no declared kind is a real answer (MatchedBy exact/alias) but it did not
// check a kind, so KindMatched must be false and a client must decide.
func TestReferenceKindMatchedFlag(t *testing.T) {
	generic := modelkind.ModelReference("claude-sonnet-4-5")
	if !generic.Matched || generic.KindMatched {
		t.Fatalf("a kind-less identity hit must be matched with kindMatched=false: %+v", generic)
	}
	typed := modelkind.ModelReferenceForKind("claude-sonnet-4-5", modelkind.KindText)
	if !typed.Matched || !typed.KindMatched {
		t.Fatalf("an agreeing kind must report kindMatched=true: %+v", typed)
	}
	// A cross-kind identity id is still the id's own fact, but the mismatch is
	// disclosed instead of hidden behind matched:true.
	crossKind := modelkind.ModelReferenceForKind("gpt-4o-transcribe", modelkind.KindText)
	if !crossKind.Matched || crossKind.KindMatched {
		t.Fatalf("a cross-kind identity hit must disclose kindMatched=false: %+v", crossKind)
	}
	miss := modelkind.ModelReferenceForKind("totally-unknown-model-zz9", modelkind.KindText)
	if miss.Matched || miss.KindMatched {
		t.Fatalf("a miss must not claim kind agreement: %+v", miss)
	}
}

// TestReferenceDeclaredKindFiltersFamily: family similarity also requires kind
// agreement, so a video family can never answer a text query.
func TestReferenceDeclaredKindFiltersFamily(t *testing.T) {
	wrong := modelkind.ModelReferenceForKind("veo-3.1-preview-2026", modelkind.KindText)
	if wrong.Matched {
		t.Fatalf("a text query must not resolve to the video family: %+v", wrong.Reference)
	}
	right := modelkind.ModelReferenceForKind("veo-3.1-preview-2026", modelkind.KindVideo)
	if !right.Matched || right.MatchedBy != "family" || right.Reference.ModelID != "veo3.1" {
		t.Fatalf("a video query must resolve to the video family: %+v", right)
	}
}

// TestReferenceNumericOnlyOverlapIsNotAMatch pins the token rule: shared
// version numbers alone are not an identity (kling-2.1 vs gpt-5 share "2","1"
// and nothing else).
func TestReferenceNumericOnlyOverlapIsNotAMatch(t *testing.T) {
	table, err := modelkind.LoadReference([]byte(`{"schemaVersion":1,"models":[{
		"modelId":"gpt-5","family":"gpt-5","kind":"text","confidence":"reference","source":"t",
		"capabilities":{"input":["text"]}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if match := table.Lookup("kling-2.1", modelkind.KindText); match.Matched {
		t.Fatalf("numeric-only overlap must not match: %+v", match.Reference)
	}
}

// TestReferenceUnknownDoesNotFabricate: the central anti-fabrication rule. An
// unknown model must produce no entry and no capability values.
func TestReferenceUnknownDoesNotFabricate(t *testing.T) {
	for _, modelID := range []string{"", "totally-unknown-model-zz9", "q", "internal/mystery"} {
		match := modelkind.ModelReference(modelID)
		if match.Matched || match.Reference != nil {
			t.Fatalf("%q must not match: %+v", modelID, match)
		}
		blob, err := json.Marshal(match)
		if err != nil {
			t.Fatal(err)
		}
		for _, forbidden := range []string{"capabilities", "contextWindow", "matched\":true"} {
			if strings.Contains(string(blob), forbidden) {
				t.Fatalf("%q fabricated %q: %s", modelID, forbidden, blob)
			}
		}
	}
}

// TestReferenceSingleGenericTokenIsNotAMatch: one shared generic word cannot
// invent a family match.
func TestReferenceSingleGenericTokenIsNotAMatch(t *testing.T) {
	match := modelkind.ModelReference("image")
	if match.Matched {
		t.Fatalf("a single generic token must not match: %+v", match.Reference)
	}
}

// TestReferenceValuesAreMarked: every seeded entry is a reference value, not a
// confirmed deployment fact, and the field survives the wire projection.
func TestReferenceValuesAreMarked(t *testing.T) {
	table := modelkind.EmbeddedReference()
	entries := table.Entries()
	if len(entries) < 20 {
		t.Fatalf("reference table has %d entries; the seed must cover text/image/video/audio/decision/embedding/rerank", len(entries))
	}
	kinds := make(map[modelkind.Kind]bool)
	for _, entry := range entries {
		if entry.Confidence != modelkind.ConfidenceConfirmed && entry.Confidence != modelkind.ConfidenceReference {
			t.Fatalf("%q confidence = %q", entry.ModelID, entry.Confidence)
		}
		if entry.Source == "" {
			t.Fatalf("%q has no provenance", entry.ModelID)
		}
		kinds[entry.Kind] = true
		// The embedded capabilities must decode through the same per-kind
		// validation as configuration — the table cannot drift from the schema.
		var probe map[string]json.RawMessage
		if err := json.Unmarshal(entry.Capabilities, &probe); err != nil {
			t.Fatalf("%q capabilities: %v", entry.ModelID, err)
		}
	}
	for _, kind := range []modelkind.Kind{
		modelkind.KindText, modelkind.KindImage, modelkind.KindVideo, modelkind.KindRealtime,
		modelkind.KindDecision, modelkind.KindTTS, modelkind.KindASR, modelkind.KindEmbedding, modelkind.KindRerank,
	} {
		if !kinds[kind] {
			t.Fatalf("reference table has no %q seed", kind)
		}
	}
	for _, entry := range entries {
		if entry.Confidence == modelkind.ConfidenceConfirmed {
			t.Fatalf("%q is marked confirmed, but the seed table may only publish reference values", entry.ModelID)
		}
	}
}

func TestReferenceWireProjectionCarriesTheFlag(t *testing.T) {
	match := modelkind.ModelReference("claude-sonnet-4-5")
	blob, err := json.Marshal(match)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"matched":true`, `"matchedBy":"exact"`, `"confidence":"reference"`, `"source":"Anthropic model docs`} {
		if !strings.Contains(string(blob), want) {
			t.Fatalf("reference projection lost %s: %s", want, blob)
		}
	}
}

func TestLoadReferenceRejectsInvalidEntries(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "unknown kind",
			raw:  `{"schemaVersion":1,"models":[{"modelId":"m","family":"m","kind":"hologram","confidence":"reference","source":"s","capabilities":{"input":["text"]}}]}`,
			want: "is not a model kind",
		},
		{
			name: "unknown confidence",
			raw:  `{"schemaVersion":1,"models":[{"modelId":"m","family":"m","kind":"text","confidence":"maybe","source":"s","capabilities":{"input":["text"]}}]}`,
			want: "confidence",
		},
		{
			name: "missing provenance",
			raw:  `{"schemaVersion":1,"models":[{"modelId":"m","family":"m","kind":"text","confidence":"reference","capabilities":{"input":["text"]}}]}`,
			want: "source is required",
		},
		{
			name: "capability drift",
			raw:  `{"schemaVersion":1,"models":[{"modelId":"m","family":"m","kind":"image","confidence":"reference","source":"s","capabilities":{"input":["text"],"resolutions":[{"width":0,"height":1}]}}]}`,
			want: "width and height must be positive",
		},
		{
			name: "duplicate family",
			raw:  `{"schemaVersion":1,"models":[{"modelId":"a","family":"f","kind":"text","confidence":"reference","source":"s","capabilities":{"input":["text"]}},{"modelId":"b","family":"f","kind":"text","confidence":"reference","source":"s","capabilities":{"input":["text"]}}]}`,
			want: "is duplicated",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := modelkind.LoadReference([]byte(tc.raw))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}

// TestReferenceDistinctProductsStayDistinct: a seed table must not alias two
// genuinely different products just because they share a vendor or a kind.
// whisper-1 and gpt-4o-transcribe are separate ASR products; an alias would
// hand one product's limits to the other as if they were confirmed facts.
func TestReferenceDistinctProductsStayDistinct(t *testing.T) {
	whisper := modelkind.ModelReference("whisper-1")
	if !whisper.Matched || whisper.Reference == nil {
		t.Fatal("whisper-1 must resolve to its own entry")
	}
	if whisper.Reference.ModelID != "whisper-1" {
		t.Fatalf("whisper-1 resolved to %q, want its own entry", whisper.Reference.ModelID)
	}
	transcribe := modelkind.ModelReference("gpt-4o-transcribe")
	if !transcribe.Matched || transcribe.Reference == nil {
		t.Fatal("gpt-4o-transcribe must resolve")
	}
	if transcribe.Reference.ModelID == "whisper-1" {
		t.Fatal("gpt-4o-transcribe must not fall back to whisper-1")
	}
	for _, entry := range modelkind.EmbeddedReference().Entries() {
		for _, alias := range entry.Aliases {
			if alias == "whisper-1" && entry.ModelID != "whisper-1" {
				t.Fatalf("%q must not alias whisper-1", entry.ModelID)
			}
		}
	}
}
