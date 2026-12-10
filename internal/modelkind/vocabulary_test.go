package modelkind_test

// Vocabulary pins. internal/modelkind duplicates four closed vocabularies that
// other packages already own:
//
//   - the runtime thinking levels (agentcore's ThinkingLevel constants, which
//     internal/modelcfg pins its own copy to in TestReasoningLevelsMatchAgentcore);
//   - the realtime audio encodings (internal/modelprovider.AudioEncodings);
//   - the secret-reference grammar (internal/host's tenant-document vocabulary);
//   - the session surface names (internal/modelcfg's SurfaceKind* constants).
//
// The pins live in this external test package (like modelcfg's own vocabulary
// tests) so the import graph of the production package is untouched:
// TestModelKindStaysPure inspects the production graph only, and a test-only
// dependency on modelcfg/host/modelprovider cannot leak into the shipped code.

import (
	"reflect"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/agentcore"
	"github.com/jixoai/keel/internal/host"
	"github.com/jixoai/keel/internal/modelcfg"
	"github.com/jixoai/keel/internal/modelkind"
	"github.com/jixoai/keel/internal/modelprovider"
)

// TestReasoningLevelsMatchRuntime pins modelkind.ReasoningLevels to the same
// agentcore constants internal/modelcfg's TestReasoningLevelsMatchAgentcore
// pins its copy to. Both sets are therefore equal to one authority, in both
// directions: neither can drop or add a level without failing here.
func TestReasoningLevelsMatchRuntime(t *testing.T) {
	want := []string{
		string(agentcore.ThinkingOff),
		string(agentcore.ThinkingMinimal),
		string(agentcore.ThinkingLow),
		string(agentcore.ThinkingMedium),
		string(agentcore.ThinkingHigh),
		string(agentcore.ThinkingXHigh),
		string(agentcore.ThinkingMax),
	}
	if got := modelkind.ReasoningLevels(); !reflect.DeepEqual(got, want) {
		t.Fatalf("modelkind.ReasoningLevels() = %v, want the agentcore levels %v", got, want)
	}
	// The host's agent.thinking validator draws from the same set; a level it
	// refuses must be refused here too.
	for _, level := range modelkind.ReasoningLevels() {
		config := host.TenantConfig{Agent: host.AgentConfig{Thinking: level}}
		if err := config.Validate(); err != nil {
			t.Fatalf("host refuses a level modelkind publishes (%q): %v", level, err)
		}
	}
	invalid := host.TenantConfig{Agent: host.AgentConfig{Thinking: "turbo"}}
	if err := invalid.Validate(); err == nil {
		t.Fatal("host accepted a level outside the vocabulary; the two sets may have drifted")
	}
}

// TestAudioEncodingsMatchModelProvider pins the realtime encoding vocabulary to
// internal/modelprovider's exported set. Order matters: both publish the same
// stable display order.
func TestAudioEncodingsMatchModelProvider(t *testing.T) {
	want := modelprovider.AudioEncodings()
	if got := modelkind.AudioEncodings(); !reflect.DeepEqual(got, want) {
		t.Fatalf("modelkind.AudioEncodings() = %v, want modelprovider.AudioEncodings() = %v", got, want)
	}
	if len(want) == 0 {
		t.Fatal("modelprovider.AudioEncodings() is empty; the pin would be vacuous")
	}
	// The capability validator must accept exactly this set.
	var caps modelkind.RealtimeCapabilities
	for _, encoding := range want {
		caps.Encodings = append(caps.Encodings, encoding)
	}
	if err := decodeRealtimeProbe(t, want); err != nil {
		t.Fatalf("modelkind refuses an encoding modelprovider publishes: %v", err)
	}
}

// decodeRealtimeProbe builds a minimal realtime document whose encodings are
// the given vocabulary and returns the decoder's answer.
func decodeRealtimeProbe(t *testing.T, encodings []string) error {
	t.Helper()
	quoted := make([]string, len(encodings))
	for i, encoding := range encodings {
		quoted[i] = `"` + encoding + `"`
	}
	raw := `{"schemaVersion":2,
		"providers":[{"id":"p","access":{"type":"none"},"wire":{"realtime":{"type":"openai-realtime","baseUrl":"wss://p.example.test/v1"}}}],
		"models":[{"id":"m","providerId":"p","kind":"realtime","capabilities":{
			"input":["text","audio"],"output":["text","audio"],"encodings":[` + strings.Join(quoted, ",") + `]}}]}`
	_, err := modelkind.LoadDocument([]byte(raw))
	return err
}

// TestSecretRefVocabularyMatchesHost pins providers[].access.ref to the host's
// tenant-document grammar (`internal/host/config.go`'s secretRefPattern): a
// reference the host accepts must be legal in the v2 document, and one it
// refuses must be refused here. The empty string is "not declared" and is
// compared by the api-key completeness rule instead.
func TestSecretRefVocabularyMatchesHost(t *testing.T) {
	samples := []string{
		"env:NAME", "env:_under", "secret:NAME", "${NAME}", "${A1_B}",
		"hunter2", "sk-1234", "pk-live", "Bearer abc", "basic xyz",
		"env:", "secret:", "${}", "${NAME", "NAME}", "env:1BAD", "env:BAD-NAME",
		"ENV:NAME", " name", "name ", "   ", "a/b",
		"env:" + strings.Repeat("A", 64), "env:" + strings.Repeat("A", 65),
		"secret:" + strings.Repeat("A", 65), "${" + strings.Repeat("A", 65) + "}",
	}
	for _, sample := range samples {
		hostConfig := host.TenantConfig{Agent: host.AgentConfig{APIKeyRef: sample}}
		hostErr := hostConfig.Validate()
		modelErr := modelkind.Provider{
			ID:     "p",
			Access: modelkind.Access{Type: "api-key", Ref: sample},
			Wire:   map[modelkind.Kind]modelkind.Wire{modelkind.KindText: {Type: modelkind.WireDemo}},
		}.Validate()
		if (hostErr == nil) != (modelErr == nil) {
			t.Fatalf("secret reference %q: host accepts=%v (%v), modelkind accepts=%v (%v)",
				sample, hostErr == nil, hostErr, modelErr == nil, modelErr)
		}
	}
}

// TestSurfaceKindMatchesModelcfg pins the session-surface names a kind maps to.
// The client registry reads both vocabularies, so a rename on either side must
// fail here rather than open a panel the other side cannot render.
func TestSurfaceKindMatchesModelcfg(t *testing.T) {
	pairs := []struct {
		kind         modelkind.Kind
		providerType string
	}{
		{modelkind.KindText, modelcfg.ProviderTypeLLM},
		{modelkind.KindImage, modelcfg.ProviderTypeImage},
		{modelkind.KindVideo, modelcfg.ProviderTypeVideo},
		{modelkind.KindRealtime, modelcfg.ProviderTypeRealtime},
		{modelkind.KindTTS, modelcfg.ProviderTypeTTS},
		{modelkind.KindASR, modelcfg.ProviderTypeSTT},
	}
	for _, pair := range pairs {
		want := modelcfg.SurfaceKindForType(pair.providerType)
		if got := pair.kind.SurfaceKind(); got != want {
			t.Fatalf("kind %q surface = %q, modelcfg surface for %q = %q", pair.kind, got, pair.providerType, want)
		}
	}
	// The panels without a dedicated kind still resolve to the same generic
	// surface modelcfg publishes.
	for _, kind := range []modelkind.Kind{modelkind.KindDecision, modelkind.KindEmbedding, modelkind.KindRerank} {
		if got := kind.SurfaceKind(); got != modelcfg.SurfaceKindGeneric {
			t.Fatalf("kind %q surface = %q, want the shared generic surface %q", kind, got, modelcfg.SurfaceKindGeneric)
		}
	}
	// The names modelkind returns must be the exported constants themselves.
	for _, name := range []string{
		modelcfg.SurfaceKindLLM, modelcfg.SurfaceKindImage, modelcfg.SurfaceKindVideo,
		modelcfg.SurfaceKindRealtime, modelcfg.SurfaceKindSpeech, modelcfg.SurfaceKindGeneric,
	} {
		found := false
		for _, kind := range modelkind.Kinds() {
			if kind.SurfaceKind() == name {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("no model kind maps to the modelcfg surface %q", name)
		}
	}
}
