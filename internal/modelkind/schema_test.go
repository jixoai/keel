package modelkind_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/modelkind"
)

// TestSchemaAcceptsTheFixture: the published configuration schema accepts the
// canonical multi-kind document. The schema is what an editor validates against
// before sending; the Go decoder is the server's authority.
func TestSchemaAcceptsTheFixture(t *testing.T) {
	raw, err := os.ReadFile("testdata/models.v2.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := modelkind.ValidateSchemaDocument(raw); err != nil {
		t.Fatalf("schema rejected the canonical fixture: %v", err)
	}
}

// TestSchemaAndDecoderAgree is the drift guard for the structural rules: for
// the same mutations the decoder rejects, the schema must reject too. If they
// disagree, an editor would happily save a document the server then refuses
// (or the schema would block a document the server accepts).
//
// Cross-entry referential integrity (a model naming a missing provider, a kind
// with no wire, duplicate identities) is deliberately NOT in this list: plain
// JSON Schema cannot express $data references, and the schema's own
// description names the Go decoder as that authority. That half is pinned by
// TestProviderWireCoherence instead.
func TestSchemaAndDecoderAgree(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(doc map[string]any)
	}{
		{
			name: "missing kind",
			mutate: func(doc map[string]any) {
				delete(doc["models"].([]any)[0].(map[string]any), "kind")
			},
		},
		{
			name: "unknown kind",
			mutate: func(doc map[string]any) {
				doc["models"].([]any)[0].(map[string]any)["kind"] = "hologram"
			},
		},
		{
			name: "text model with image capabilities",
			mutate: func(doc map[string]any) {
				for _, item := range doc["models"].([]any) {
					model := item.(map[string]any)
					if model["kind"] == "text" {
						model["capabilities"].(map[string]any)["resolutions"] = []any{
							map[string]any{"width": 1024, "height": 1024},
						}
					}
				}
			},
		},
		{
			name: "text model without text input",
			mutate: func(doc map[string]any) {
				for _, item := range doc["models"].([]any) {
					model := item.(map[string]any)
					if model["kind"] == "text" {
						model["capabilities"].(map[string]any)["input"] = []any{"image"}
					}
				}
			},
		},
		{
			name: "unknown top-level field",
			mutate: func(doc map[string]any) {
				doc["modelRules"] = []any{}
			},
		},
		{
			name: "credential in parameters",
			mutate: func(doc map[string]any) {
				doc["models"].([]any)[0].(map[string]any)["parameters"] = map[string]any{"apiKey": "sk-1"}
			},
		},
		{
			name: "credential literal",
			mutate: func(doc map[string]any) {
				doc["providers"].([]any)[1].(map[string]any)["access"] = map[string]any{
					"type": "api-key", "ref": "sk-live-123",
				}
			},
		},
		{
			name: "video wire without job",
			mutate: func(doc map[string]any) {
				wire := doc["providers"].([]any)[0].(map[string]any)["wire"].(map[string]any)
				delete(wire["video"].(map[string]any), "job")
			},
		},
		{
			name: "wire type wrong for kind",
			mutate: func(doc map[string]any) {
				doc["providers"].([]any)[0].(map[string]any)["wire"].(map[string]any)["text"] = map[string]any{
					"type": "openai-images", "baseUrl": "https://api.a6api.com/v1",
				}
			},
		},
		{
			name: "reasoning level outside the runtime vocabulary",
			mutate: func(doc map[string]any) {
				for _, item := range doc["models"].([]any) {
					model := item.(map[string]any)
					if model["kind"] == "text" {
						model["capabilities"].(map[string]any)["reasoning"] = map[string]any{"levels": []any{"turbo"}}
					}
				}
			},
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
			decoderErr := func() error {
				_, err := modelkind.LoadDocument(raw)
				return err
			}()
			schemaErr := modelkind.ValidateSchemaDocument(raw)
			if decoderErr == nil {
				t.Fatalf("decoder accepted the mutation %q", tc.name)
			}
			if schemaErr == nil {
				t.Fatalf("schema accepted a document the decoder rejects (%q): decoder said %v", tc.name, decoderErr)
			}
			if strings.Contains(schemaErr.Error(), "schemaValue") {
				t.Fatalf("schema error leaked an internal path: %v", schemaErr)
			}
		})
	}
}

// TestSchemaVersionGateIsStricterOrEqual: the schema also refuses a v1 document
// by shape (schemaVersion is const 2), so an editor validates before sending
// and the decoder's rebuild message is the server-side explanation.
func TestSchemaVersionGate(t *testing.T) {
	for _, raw := range []string{
		`{"schemaVersion":1,"providers":[],"models":[]}`,
		`{"providers":[],"models":[]}`,
		`{"schemaVersion":2}`,
	} {
		if err := modelkind.ValidateSchemaDocument([]byte(raw)); err == nil {
			t.Fatalf("%s must fail schema validation", raw)
		}
	}
	if len(modelkind.Schema()) == 0 {
		t.Fatal("Schema() returned an empty document")
	}
}

// TestSchemaLeavesReferentialIntegrityToTheDecoder documents the boundary
// explicitly: a model naming a missing provider passes the structural schema
// (no $data reference), and the decoder is the authority that refuses it.
// If a future schema gains cross-entry checks, this test flips and the
// mutation moves into TestSchemaAndDecoderAgree.
func TestSchemaLeavesReferentialIntegrityToTheDecoder(t *testing.T) {
	var doc map[string]any
	readFixtureMap(t, &doc)
	doc["models"].([]any)[0].(map[string]any)["providerId"] = "nobody"
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := modelkind.ValidateSchemaDocument(raw); err != nil {
		t.Fatalf("the structural schema is not expected to check provider existence: %v", err)
	}
	if _, err := modelkind.LoadDocument(raw); err == nil {
		t.Fatal("the decoder must refuse a model naming a missing provider")
	}

	// The schema's description names the decoder as that authority, so a reader
	// of the published schema is not misled about its scope.
	schema := string(modelkind.Schema())
	for _, want := range []string{"Cross-entry referential integrity", "internal/modelkind/document.go"} {
		if !strings.Contains(schema, want) {
			t.Fatalf("schema description must state the decoder-only rules (%q missing)", want)
		}
	}
}

// TestSchemaCoversEveryKind pins the schema against the Go vocabulary: a kind
// added to modelkind.Kinds() without a capability branch in the published
// schema would let an editor save a document with unchecked capabilities.
func TestSchemaCoversEveryKind(t *testing.T) {
	var doc struct {
		Defs struct {
			Model struct {
				Properties struct {
					Kind struct {
						Enum []string `json:"enum"`
					} `json:"kind"`
				} `json:"properties"`
				AllOf []struct {
					If struct {
						Properties struct {
							Kind struct {
								Const string `json:"const"`
							} `json:"kind"`
						} `json:"properties"`
					} `json:"if"`
				} `json:"allOf"`
			} `json:"model"`
			Provider struct {
				Properties struct {
					Wire struct {
						Properties map[string]json.RawMessage `json:"properties"`
					} `json:"wire"`
				} `json:"properties"`
			} `json:"provider"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(modelkind.Schema(), &doc); err != nil {
		t.Fatalf("schema is not readable JSON: %v", err)
	}
	if len(modelkind.Kinds()) != len(doc.Defs.Model.Properties.Kind.Enum) {
		t.Fatalf("schema kind enum has %d values, Go vocabulary has %d", len(doc.Defs.Model.Properties.Kind.Enum), len(modelkind.Kinds()))
	}
	branches := make(map[string]bool, len(doc.Defs.Model.AllOf))
	for _, branch := range doc.Defs.Model.AllOf {
		branches[branch.If.Properties.Kind.Const] = true
	}
	for _, kind := range modelkind.Kinds() {
		token := string(kind)
		if !branches[token] {
			t.Fatalf("schema has no capability branch for kind %q", token)
		}
		if _, ok := doc.Defs.Provider.Properties.Wire.Properties[token]; !ok {
			t.Fatalf("schema has no wire slot for kind %q", token)
		}
	}
}
