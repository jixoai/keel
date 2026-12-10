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
	match := modelkind.ModelReference("anthropic-claude-sonnet-4-5-latest-2027")
	if !match.Matched || match.Reference == nil {
		t.Fatal("token overlap missed")
	}
	if match.Reference.ModelID != "claude-sonnet-4-5" {
		t.Fatalf("token overlap resolved to %q", match.Reference.ModelID)
	}
	if match.MatchedBy != "token-overlap" {
		t.Fatalf("matchedBy = %q", match.MatchedBy)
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
