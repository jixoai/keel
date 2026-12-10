package modelkind_test

import (
	"encoding/json"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/modelkind"
)

// loadFixture loads the multi-kind v2 document that every test shares.
func loadFixture(t *testing.T) *modelkind.Document {
	t.Helper()
	raw, err := os.ReadFile("testdata/models.v2.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	doc, err := modelkind.LoadDocument(raw)
	if err != nil {
		t.Fatalf("LoadDocument(fixture): %v", err)
	}
	return doc
}

// TestEveryKindRoundTrips pins the core contract: a document declaring one
// model of every kind decodes, validates and re-encodes to the same document.
func TestEveryKindRoundTrips(t *testing.T) {
	doc := loadFixture(t)
	seen := make(map[modelkind.Kind]bool)
	for _, model := range doc.Models {
		seen[model.Kind] = true
		if model.Capabilities == nil {
			t.Fatalf("model %q has no capabilities", model.ID)
		}
		if model.Capabilities.Kind() != model.Kind {
			t.Fatalf("model %q kind %q carries %q capabilities", model.ID, model.Kind, model.Capabilities.Kind())
		}
	}
	for _, kind := range modelkind.Kinds() {
		if !seen[kind] {
			t.Fatalf("fixture is missing a %q model; every kind must round-trip", kind)
		}
	}

	blob, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	again, err := modelkind.LoadDocument(blob)
	if err != nil {
		t.Fatalf("re-load marshalled document: %v", err)
	}
	if !reflect.DeepEqual(doc, again) {
		t.Fatalf("round-trip changed the document:\nfirst  %#v\nsecond %#v", doc, again)
	}
}

func TestLoadDocumentRejectsLegacySchema(t *testing.T) {
	legacy := `{"schemaVersion":1,"providers":[{"id":"p","api":{"type":"openai-chat-completions","baseUrl":"https://x.test/v1"},"access":{"type":"api-key","env":"K"},"modelIds":["m"]}]}`
	_, err := modelkind.LoadDocument([]byte(legacy))
	if err == nil {
		t.Fatal("schemaVersion 1 must be rejected")
	}
	for _, want := range []string{"schemaVersion 1 is not supported", "rebuild", "no migration shim"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q must mention %q", err, want)
		}
	}
}

// TestLoadDocumentRejectsTheRealLegacyCatalog is the regression for the
// reachable-readability bug: the version gate used to run AFTER the strict
// envelope decode, so the real v1 document (modelRules / modelApiRules /
// siteRules / providerModelRules + providers[].modelIds) failed with
// `unknown field "modelRules"` and the promised rebuild instruction was
// unreachable. The probe fixture above is minimal (no v1 rule keys), so it
// passed even while the real document did not.
func TestLoadDocumentRejectsTheRealLegacyCatalog(t *testing.T) {
	raw, err := os.ReadFile("../modelcfg/catalog/builtin.json")
	if err != nil {
		t.Fatalf("read the deployment's real v1 catalog: %v", err)
	}
	_, err = modelkind.LoadDocument(raw)
	if err == nil {
		t.Fatal("the real v1 catalog must be rejected")
	}
	const want = "model document: schemaVersion 1 is not supported: rebuild the configuration in the schemaVersion 2 model document (providers[].wire + models[].kind/capabilities); no migration shim"
	if got := err.Error(); got != want {
		t.Fatalf("real v1 catalog error = %q, want %q", got, want)
	}
}

// TestLoadDocumentRejectsAnUnversionedV1Document: a v1 document that predates
// schemaVersion still gets the rebuild instruction (its rule keys identify it),
// not a generic "schemaVersion is required".
func TestLoadDocumentRejectsAnUnversionedV1Document(t *testing.T) {
	raw, err := os.ReadFile("../modelcfg/catalog/builtin.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	delete(doc, "schemaVersion")
	stripped, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := modelkind.LoadDocument(stripped); err == nil || !strings.Contains(err.Error(), "schemaVersion 1 is not supported") {
		t.Fatalf("an unversioned v1 document must get the rebuild instruction, got %v", err)
	}
}

// TestLoadDocumentReadsTheVersionBeforeStrictDecoding pins the ordering
// directly: a v1-shaped document with a v2 schemaVersion is a version-shaped
// answer, not an "unknown field" one.
func TestLoadDocumentReadsTheVersionBeforeStrictDecoding(t *testing.T) {
	raw := []byte(`{"schemaVersion":1,"providers":[],"models":[],"modelRules":[]}`)
	_, err := modelkind.LoadDocument(raw)
	if err == nil || !strings.Contains(err.Error(), "schemaVersion 1 is not supported") {
		t.Fatalf("v1 with extra keys must still get the rebuild instruction, got %v", err)
	}
}

func TestLoadDocumentRequiresSchemaVersion(t *testing.T) {
	for _, raw := range []string{`{}`, `{"providers":[],"models":[]}`, `{"schemaVersion":3}`} {
		if _, err := modelkind.LoadDocument([]byte(raw)); err == nil {
			t.Fatalf("%s must be rejected", raw)
		}
	}
}

// TestDocumentValidateChecksTheVersion: Document is exported, so a caller that
// builds one by hand must not be able to skip the version gate. Before this
// test, Validate accepted any version and a document whose providers/models
// were absent.
func TestDocumentValidateChecksTheVersion(t *testing.T) {
	cases := []struct {
		name string
		doc  modelkind.Document
		want string
	}{
		{
			name: "v1 document",
			doc:  modelkind.Document{SchemaVersion: 1, Providers: []modelkind.Provider{}, Models: []modelkind.Model{}},
			want: "schemaVersion 1 is not supported",
		},
		{
			name: "empty version",
			doc:  modelkind.Document{Providers: []modelkind.Provider{}, Models: []modelkind.Model{}},
			want: "schemaVersion 0 is not supported",
		},
		{
			name: "v2 without providers",
			doc:  modelkind.Document{SchemaVersion: 2, Models: []modelkind.Model{}},
			want: "providers is required",
		},
		{
			name: "v2 without models",
			doc:  modelkind.Document{SchemaVersion: 2, Providers: []modelkind.Provider{}},
			want: "models is required",
		},
		{
			name: "v2 with explicit empty arrays",
			doc:  modelkind.Document{SchemaVersion: 2, Providers: []modelkind.Provider{}, Models: []modelkind.Model{}},
			// An explicitly empty document is structurally valid: a deployment
			// that has no provider configured yet writes exactly this, and
			// refusing it would make an empty settings document impossible to
			// save. The required-array check only catches a *missing* array.
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.doc.Validate()
			if tc.want == "" {
				if err != nil {
					t.Fatalf("an explicitly empty v2 document must validate: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
	// A decoded document still validates end to end.
	if err := loadFixture(t).Validate(); err != nil {
		t.Fatalf("the decoded fixture must validate: %v", err)
	}
}

// TestLoadDocumentRequiresTheTopLevelArrays: a document that omits providers or
// models is refused by both halves rather than decoding as an empty set.
func TestLoadDocumentRequiresTheTopLevelArrays(t *testing.T) {
	for _, raw := range []string{
		`{"schemaVersion":2,"models":[]}`,
		`{"schemaVersion":2,"providers":[]}`,
	} {
		_, err := modelkind.LoadDocument([]byte(raw))
		if err == nil || !strings.Contains(err.Error(), "is required") {
			t.Fatalf("%s must be rejected for a missing array, got %v", raw, err)
		}
		if schemaErr := modelkind.ValidateSchemaDocument([]byte(raw)); schemaErr == nil {
			t.Fatalf("%s must fail schema validation too", raw)
		}
	}
}

func TestModelKindIsRequired(t *testing.T) {
	var doc map[string]any
	readFixtureMap(t, &doc)
	delete(doc["models"].([]any)[0].(map[string]any), "kind")
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := modelkind.LoadDocument(raw); err == nil || !strings.Contains(err.Error(), "kind is required") {
		t.Fatalf("missing kind: %v", err)
	}
}

func TestUnknownModelKindFails(t *testing.T) {
	var doc map[string]any
	readFixtureMap(t, &doc)
	doc["models"].([]any)[0].(map[string]any)["kind"] = "hologram"
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	_, err = modelkind.LoadDocument(raw)
	if err == nil || !strings.Contains(err.Error(), `kind "hologram" is not a model kind`) {
		t.Fatalf("unknown kind: %v", err)
	}
}

// TestCapabilitiesAreStrictPerKind: a text model carrying an image field is an
// unknown field, not a harmless extra.
func TestCapabilitiesAreStrictPerKind(t *testing.T) {
	var doc map[string]any
	readFixtureMap(t, &doc)
	for _, item := range doc["models"].([]any) {
		model := item.(map[string]any)
		if model["kind"] == "text" {
			caps := model["capabilities"].(map[string]any)
			caps["resolutions"] = []any{map[string]any{"width": 1024, "height": 1024}}
		}
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	_, err = modelkind.LoadDocument(raw)
	if err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("text model with image capabilities: %v", err)
	}
}

func TestCapabilityValidationPerKind(t *testing.T) {
	base := func() map[string]any {
		var doc map[string]any
		readFixtureMap(t, &doc)
		return doc
	}

	cases := []struct {
		name   string
		mutate func(doc map[string]any)
		want   string
	}{
		{
			name: "text requires text input",
			mutate: func(doc map[string]any) {
				firstModelOfKind(doc, "text")["capabilities"].(map[string]any)["input"] = []any{"image"}
			},
			want: `input must include "text"`,
		},
		{
			name: "text reasoning level is runtime vocabulary",
			mutate: func(doc map[string]any) {
				firstModelOfKind(doc, "text")["capabilities"].(map[string]any)["reasoning"] = map[string]any{
					"levels": []any{"turbo"},
				}
			},
			want: "is not a runtime reasoning level",
		},
		{
			name: "text reasoning default must be a declared level",
			mutate: func(doc map[string]any) {
				firstModelOfKind(doc, "text")["capabilities"].(map[string]any)["reasoning"] = map[string]any{
					"levels":  []any{"low"},
					"default": "high",
				}
			},
			want: `reasoning.default "high" is not one of reasoning.levels`,
		},
		{
			name: "image resolution must be positive",
			mutate: func(doc map[string]any) {
				firstModelOfKind(doc, "image")["capabilities"].(map[string]any)["resolutions"] = []any{
					map[string]any{"width": 0, "height": 1024},
				}
			},
			want: "width and height must be positive",
		},
		{
			name: "image aspect ratio shape",
			mutate: func(doc map[string]any) {
				firstModelOfKind(doc, "image")["capabilities"].(map[string]any)["aspectRatios"] = []any{"wide"}
			},
			want: "must be a ratio like 16:9",
		},
		{
			name: "video duration window must be ordered",
			mutate: func(doc map[string]any) {
				firstModelOfKind(doc, "video")["capabilities"].(map[string]any)["durationsSeconds"] = map[string]any{
					"minSeconds": 10, "maxSeconds": 5,
				}
			},
			want: "minSeconds must not exceed maxSeconds",
		},
		{
			name: "video fps bounds",
			mutate: func(doc map[string]any) {
				firstModelOfKind(doc, "video")["capabilities"].(map[string]any)["fps"] = []any{0}
			},
			want: "must be between 1 and 240",
		},
		{
			name: "realtime requires audio input",
			mutate: func(doc map[string]any) {
				firstModelOfKind(doc, "realtime")["capabilities"].(map[string]any)["input"] = []any{"text"}
			},
			want: `input must include "audio"`,
		},
		{
			name: "realtime encoding vocabulary",
			mutate: func(doc map[string]any) {
				firstModelOfKind(doc, "realtime")["capabilities"].(map[string]any)["encodings"] = []any{"mp3"}
			},
			want: "is not a known audio encoding",
		},
		{
			name: "tts language tag",
			mutate: func(doc map[string]any) {
				firstModelOfKind(doc, "tts")["capabilities"].(map[string]any)["languages"] = []any{"Chinese"}
			},
			want: "must be a language tag",
		},
		{
			name: "embedding dimensions positive",
			mutate: func(doc map[string]any) {
				firstModelOfKind(doc, "embedding")["capabilities"].(map[string]any)["dimensions"] = 0
			},
			want: "dimensions must be a positive integer",
		},
		{
			name: "realtime channels zero",
			mutate: func(doc map[string]any) {
				firstModelOfKind(doc, "realtime")["capabilities"].(map[string]any)["channels"] = 0
			},
			want: "channels 0 must be between 1 and 2",
		},
		{
			name: "realtime channels three",
			mutate: func(doc map[string]any) {
				firstModelOfKind(doc, "realtime")["capabilities"].(map[string]any)["channels"] = 3
			},
			want: "channels 3 must be between 1 and 2",
		},
		{
			name: "sample rate bounds",
			mutate: func(doc map[string]any) {
				firstModelOfKind(doc, "asr")["capabilities"].(map[string]any)["sampleRatesHz"] = []any{4000}
			},
			want: "must be between 8000 and 192000",
		},
		{
			name: "input modality vocabulary",
			mutate: func(doc map[string]any) {
				firstModelOfKind(doc, "decision")["capabilities"].(map[string]any)["input"] = []any{"smell"}
			},
			want: "is not a modality",
		},
		{
			name: "duplicate modality",
			mutate: func(doc map[string]any) {
				firstModelOfKind(doc, "rerank")["capabilities"].(map[string]any)["input"] = []any{"text", "text"}
			},
			want: "is duplicated",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := base()
			tc.mutate(doc)
			raw, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			_, err = modelkind.LoadDocument(raw)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}

func TestProviderWireCoherence(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(doc map[string]any)
		want   string
	}{
		{
			name: "model kind without provider wire",
			mutate: func(doc map[string]any) {
				delete(firstProvider(doc)["wire"].(map[string]any), "image")
			},
			want: `kind "image" has no wire`,
		},
		{
			name: "unknown provider reference",
			mutate: func(doc map[string]any) {
				firstModelOfKind(doc, "text")["providerId"] = "nobody"
			},
			want: `providerId "nobody" does not match any provider`,
		},
		{
			name: "wire type must match kind",
			mutate: func(doc map[string]any) {
				firstProvider(doc)["wire"].(map[string]any)["text"] = map[string]any{
					"type": "openai-images", "baseUrl": "https://api.a6api.com/v1",
				}
			},
			want: `type "openai-images" is not valid for kind "text"`,
		},
		{
			name: "video wire requires job",
			mutate: func(doc map[string]any) {
				wire := firstProvider(doc)["wire"].(map[string]any)
				delete(wire["video"].(map[string]any), "job")
			},
			want: "job is required",
		},
		{
			name: "job only on video wire",
			mutate: func(doc map[string]any) {
				firstProvider(doc)["wire"].(map[string]any)["text"] = map[string]any{
					"type": "openai-chat-completions", "baseUrl": "https://api.a6api.com/v1", "job": "async",
				}
			},
			want: "job is only legal for openai-videos",
		},
		{
			name: "credential literal in access.ref",
			mutate: func(doc map[string]any) {
				providers(doc)[1]["access"] = map[string]any{"type": "api-key", "ref": "sk-live-123"}
			},
			want: "must be a secret reference",
		},
		{
			name: "credential in provider headers",
			mutate: func(doc map[string]any) {
				firstProvider(doc)["wire"].(map[string]any)["text"] = map[string]any{
					"type": "openai-chat-completions", "baseUrl": "https://api.a6api.com/v1",
					"headers": map[string]any{"Authorization": "Bearer x"},
				}
			},
			want: "must not carry a credential",
		},
		{
			name: "credential smuggled into parameters",
			mutate: func(doc map[string]any) {
				firstModelOfKind(doc, "text")["parameters"] = map[string]any{"apiKey": "sk-1"}
			},
			want: "must not carry a credential",
		},
		{
			name: "decision config without decision wire",
			mutate: func(doc map[string]any) {
				firstProvider(doc)["capabilities"] = map[string]any{"decision": map[string]any{"adapter": "typesafe"}}
			},
			want: "capabilities.decision requires a decision wire",
		},
		{
			name: "duplicate model identity",
			mutate: func(doc map[string]any) {
				models := doc["models"].([]any)
				doc["models"] = append(models, models[0])
			},
			want: "is duplicated",
		},
		{
			name: "duplicate provider id",
			mutate: func(doc map[string]any) {
				providers := doc["providers"].([]any)
				doc["providers"] = append(providers, providers[0])
			},
			want: "is duplicated",
		},
		{
			name: "unknown top-level field",
			mutate: func(doc map[string]any) {
				doc["modelRules"] = []any{}
			},
			want: `unknown field "modelRules"`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var doc map[string]any
			readFixtureMap(t, &doc)
			tc.mutate(doc)
			raw, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			_, err = modelkind.LoadDocument(raw)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}

func TestSurfaceKindFollowsModelKind(t *testing.T) {
	cases := map[modelkind.Kind]string{
		modelkind.KindText:      "llm",
		modelkind.KindImage:     "image",
		modelkind.KindVideo:     "video",
		modelkind.KindRealtime:  "realtime",
		modelkind.KindTTS:       "speech",
		modelkind.KindASR:       "speech",
		modelkind.KindDecision:  "generic",
		modelkind.KindEmbedding: "generic",
		modelkind.KindRerank:    "generic",
	}
	for kind, want := range cases {
		if got := kind.SurfaceKind(); got != want {
			t.Fatalf("%q surface = %q, want %q", kind, got, want)
		}
	}
}

func TestParseKind(t *testing.T) {
	if _, err := modelkind.ParseKind("  "); err == nil {
		t.Fatal("an empty kind must be rejected, not defaulted")
	}
	if kind, err := modelkind.ParseKind(" image "); err != nil || kind != modelkind.KindImage {
		t.Fatalf("ParseKind(image) = %q, %v", kind, err)
	}
	if _, err := modelkind.ParseKind("IMAGE"); err == nil {
		t.Fatal("kind tokens are lowercase; IMAGE is not a kind")
	}
}

func readFixtureMap(t *testing.T, dst *map[string]any) {
	t.Helper()
	raw, err := os.ReadFile("testdata/models.v2.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
}

func firstModelOfKind(doc map[string]any, kind string) map[string]any {
	for _, item := range doc["models"].([]any) {
		model := item.(map[string]any)
		if model["kind"] == kind {
			return model
		}
	}
	return nil
}

func firstProvider(doc map[string]any) map[string]any {
	return providers(doc)[0]
}

func providers(doc map[string]any) []map[string]any {
	out := make([]map[string]any, 0)
	for _, item := range doc["providers"].([]any) {
		out = append(out, item.(map[string]any))
	}
	return out
}

// TestOpaqueParametersAreNotReinterpreted: the numeric normalization that keeps
// the schema and the decoder in step must not touch models[].parameters. That
// subtree is opaque data, so 1.0 and 1e2 must survive with their original
// spelling; rewriting them would silently change model request knobs.
func TestOpaqueParametersAreNotReinterpreted(t *testing.T) {
	raw := []byte(`{"schemaVersion":2.0,
		"providers":[{"id":"p","access":{"type":"none"},"wire":{"text":{"type":"demo"}}}],
		"models":[{"id":"m","providerId":"p","kind":"text","capabilities":{"input":["text"],"contextWindow":1e6},
			"parameters":{"temperature":0.7,"topP":1.0,"steps":[1e2],"stop":null,"nested":{"a":2.0}}}]}`)
	doc, err := modelkind.LoadDocument(raw)
	if err != nil {
		t.Fatalf("the document is valid and must load: %v", err)
	}
	// The active field was normalized into an integer the decoder can hold.
	text, ok := doc.Models[0].Capabilities.(modelkind.TextCapabilities)
	if !ok {
		t.Fatalf("capabilities decoded as %T", doc.Models[0].Capabilities)
	}
	if text.ContextWindow != 1000000 {
		t.Fatalf("contextWindow = %d, want 1000000 (1e6 normalized)", text.ContextWindow)
	}
	// The opaque subtree kept every spelling, including the null member.
	parameters := doc.Models[0].Parameters
	for _, probe := range []struct {
		path []string
		want any
	}{
		{[]string{"temperature"}, json.Number("0.7")},
		{[]string{"topP"}, json.Number("1.0")},
		{[]string{"steps", "0"}, json.Number("1e2")},
		{[]string{"nested", "a"}, json.Number("2.0")},
		{[]string{"stop"}, nil},
	} {
		value, found := lookupPath(parameters, probe.path)
		if !found {
			t.Fatalf("parameters[%v] is missing", probe.path)
		}
		if probe.want == nil {
			if value != nil {
				t.Fatalf("parameters[%v] = %#v, want an explicit null", probe.path, value)
			}
			continue
		}
		if value != probe.want {
			t.Fatalf("parameters[%v] = %#v, want the original spelling %#v", probe.path, value, probe.want)
		}
	}
}

func lookupPath(root map[string]any, path []string) (any, bool) {
	var current any = root
	for _, key := range path {
		switch typed := current.(type) {
		case map[string]any:
			value, ok := typed[key]
			if !ok {
				return nil, false
			}
			current = value
		case []any:
			index, err := strconv.Atoi(key)
			if err != nil || index < 0 || index >= len(typed) {
				return nil, false
			}
			current = typed[index]
		default:
			return nil, false
		}
	}
	return current, true
}
