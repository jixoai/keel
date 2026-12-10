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

// TestSchemaParametersCredentialRule is the inverted-quantifier regression:
// the old rule was {"not": {"propertyNames": {{pattern}}}} which means "NOT
// every name is credential-shaped", so {} was refused and a mixed object
// smuggling one credential was accepted — exactly backwards from the decoder.
func TestSchemaParametersCredentialRule(t *testing.T) {
	cases := []struct {
		name       string
		parameters map[string]any
		wantErr    bool
	}{
		{name: "empty object is accepted", parameters: map[string]any{}},
		{name: "benign knob is accepted", parameters: map[string]any{"temperature": 0.7}},
		{name: "several benign knobs are accepted", parameters: map[string]any{"temperature": 0.7, "topP": 0.9, "maxTokens": 512}},
		{name: "credential name alone is rejected", parameters: map[string]any{"apiKey": "sk-1"}, wantErr: true},
		{name: "mixed-key smuggled credential is rejected", parameters: map[string]any{"temperature": 0.7, "apiKey": "sk-1"}, wantErr: true},
		{name: "credential spelling variants are rejected", parameters: map[string]any{"API_KEY": "sk-1"}, wantErr: true},
		{name: "authorization is rejected", parameters: map[string]any{"authorization": "Bearer x"}, wantErr: true},
		{name: "credential nested under a benign key is rejected", parameters: map[string]any{"temperature": 0.7, "credential": "sk-1"}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var doc map[string]any
			readFixtureMap(t, &doc)
			firstModelOfKind(doc, "text")["parameters"] = tc.parameters
			raw, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			schemaErr := modelkind.ValidateSchemaDocument(raw)
			decoderErr := func() error {
				_, err := modelkind.LoadDocument(raw)
				return err
			}()
			if tc.wantErr {
				if schemaErr == nil || decoderErr == nil {
					t.Fatalf("both halves must reject the credential: schema=%v decoder=%v", schemaErr, decoderErr)
				}
				return
			}
			if schemaErr != nil || decoderErr != nil {
				t.Fatalf("both halves must accept a credential-free parameters object: schema=%v decoder=%v", schemaErr, decoderErr)
			}
		})
	}
}

// TestSchemaHeadersRule is the headers regression: additionalProperties:false
// used to forbid every header whose name was not a credential name, so the
// repo's own anthropic-version header (internal/provider/modelfetch.go) was
// schema-invalid but decoder-valid.
func TestSchemaHeadersRule(t *testing.T) {
	cases := []struct {
		name    string
		headers map[string]any
		wantErr bool
	}{
		{name: "benign version header is accepted", headers: map[string]any{"anthropic-version": "2023-06-01"}},
		{name: "several benign headers are accepted", headers: map[string]any{"anthropic-version": "2023-06-01", "X-Title": "keel", "anthropic-beta": "tools-2024"}},
		{name: "credential header is rejected", headers: map[string]any{"Authorization": "Bearer x"}, wantErr: true},
		{name: "credential header mixed with a benign one is rejected", headers: map[string]any{"anthropic-version": "2023-06-01", "x-api-key": "sk-1"}, wantErr: true},
		{name: "uppercase credential spelling is rejected", headers: map[string]any{"X-API-KEY": "sk-1"}, wantErr: true},
		{name: "line break in a value is rejected", headers: map[string]any{"anthropic-version": "2023-06-01\r\nInjected: x"}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var doc map[string]any
			readFixtureMap(t, &doc)
			firstTextWire(doc)["headers"] = tc.headers
			raw, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			schemaErr := modelkind.ValidateSchemaDocument(raw)
			decoderErr := func() error {
				_, err := modelkind.LoadDocument(raw)
				return err
			}()
			if tc.wantErr {
				if schemaErr == nil || decoderErr == nil {
					t.Fatalf("both halves must reject the header: schema=%v decoder=%v", schemaErr, decoderErr)
				}
				return
			}
			if schemaErr != nil || decoderErr != nil {
				t.Fatalf("both halves must accept a benign header: schema=%v decoder=%v", schemaErr, decoderErr)
			}
		})
	}
}

func firstTextWire(doc map[string]any) map[string]any {
	return firstProvider(doc)["wire"].(map[string]any)["text"].(map[string]any)
}

func firstVideoWire(doc map[string]any) map[string]any {
	return firstProvider(doc)["wire"].(map[string]any)["video"].(map[string]any)
}

// TestSchemaNeverRejectsADecoderAcceptedDocument is the direction guard that
// actually protects the editor: every document the server accepts must also
// pass the published schema, otherwise an editor that validates locally blocks
// a document that would in fact work. An earlier probe found four such cases
// (integral float and exponent spellings, explicit nulls, padded enum tokens,
// padded names); they now pass because the decoder was tightened to the schema
// rather than the schema loosened to the decoder.
func TestSchemaNeverRejectsADecoderAcceptedDocument(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{
			name: "integral float schemaVersion",
			raw:  `{"schemaVersion":2.0,"providers":[],"models":[]}`,
		},
		{
			name: "exponent schemaVersion",
			raw:  `{"schemaVersion":2e0,"providers":[],"models":[]}`,
		},
		{
			name: "exponent context window",
			raw:  `{"schemaVersion":2,"providers":[{"id":"p","access":{"type":"none"},"wire":{"text":{"type":"openai-chat-completions","baseUrl":"https://p.example.test/v1"}}}],"models":[{"id":"m","providerId":"p","kind":"text","capabilities":{"input":["text"],"contextWindow":1e6}}]}`,
		},
		{
			name: "parameters with a null member",
			raw:  `{"schemaVersion":2,"providers":[{"id":"p","access":{"type":"none"},"wire":{"text":{"type":"openai-chat-completions","baseUrl":"https://p.example.test/v1"}}}],"models":[{"id":"m","providerId":"p","kind":"text","capabilities":{"input":["text"]},"parameters":{"stop":null}}]}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := modelkind.LoadDocument([]byte(tc.raw)); err != nil {
				t.Fatalf("decoder must accept the case (the direction under test): %v", err)
			}
			if err := modelkind.ValidateSchemaDocument([]byte(tc.raw)); err != nil {
				t.Fatalf("the schema rejected a document the decoder accepts: %v", err)
			}
		})
	}
}

// TestSchemaAndDecoderAgree is the drift guard for the structural rules: for
// the same mutations the decoder rejects, the schema must reject too. If they
// disagree, an editor would happily save a document the server then refuses
// (or the schema would block a document the server accepts).
//
// Direction of truth: the schema is a strict SUPERSET of decoder-accepted
// documents — every document the decoder accepts, the schema accepts. The
// reverse (schema-rejected ⇒ decoder-rejected) also holds for everything
// expressible in plain JSON Schema, which is what this table checks. What the
// schema cannot express is listed in TestSchemaAgreementGaps below: cross-entry
// referential integrity ($data) and intra-object comparisons (-$data). Both
// gaps are one-way by construction (schema accepts, decoder may reject); the
// gap list is itself a test, so a new decoder-only rule cannot appear silently.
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
			name: "mixed-key smuggled credential in parameters",
			mutate: func(doc map[string]any) {
				doc["models"].([]any)[0].(map[string]any)["parameters"] = map[string]any{
					"temperature": 0.7, "API_KEY": "sk-1",
				}
			},
		},
		{
			name: "credential-key smuggled into a benign-looking object",
			mutate: func(doc map[string]any) {
				doc["models"].([]any)[0].(map[string]any)["parameters"] = map[string]any{
					"topP": 0.9, "credentials": map[string]any{"value": "sk-1"},
				}
			},
		},
		{
			name: "credential-valued header",
			mutate: func(doc map[string]any) {
				firstTextWire(doc)["headers"] = map[string]any{"Authorization": "Bearer x"}
			},
		},
		{
			name: "baseUrl missing on a non-demo wire",
			mutate: func(doc map[string]any) {
				delete(firstTextWire(doc), "baseUrl")
			},
		},
		{
			name: "baseUrl present on the demo wire",
			mutate: func(doc map[string]any) {
				firstTextWire(doc)["baseUrl"] = "https://demo.example.test/v1"
				firstTextWire(doc)["type"] = "demo"
			},
		},
		{
			name: "job on the demo video wire",
			mutate: func(doc map[string]any) {
				firstVideoWire(doc)["type"] = "demo"
			},
		},
		{
			name: "providers key missing",
			mutate: func(doc map[string]any) {
				delete(doc, "providers")
			},
		},
		{
			name: "models key missing",
			mutate: func(doc map[string]any) {
				delete(doc, "models")
			},
		},
		{
			name: "channels zero",
			mutate: func(doc map[string]any) {
				firstModelOfKind(doc, "realtime")["capabilities"].(map[string]any)["channels"] = 0
			},
		},
		{
			name: "video fps out of bounds",
			mutate: func(doc map[string]any) {
				firstModelOfKind(doc, "video")["capabilities"].(map[string]any)["fps"] = []any{0}
			},
		},
		{
			name: "numeric capability out of the schema range",
			mutate: func(doc map[string]any) {
				firstModelOfKind(doc, "image")["capabilities"].(map[string]any)["maxImages"] = 100000
			},
		},
		{
			name: "video fps out of the schema range",
			mutate: func(doc map[string]any) {
				firstModelOfKind(doc, "video")["capabilities"].(map[string]any)["fps"] = []any{1000}
			},
		},
		{
			name: "durationsSeconds maxSeconds out of the schema range",
			mutate: func(doc map[string]any) {
				firstModelOfKind(doc, "video")["capabilities"].(map[string]any)["durationsSeconds"] = map[string]any{
					"minSeconds": 1, "maxSeconds": 1000,
				}
			},
		},
		{
			name: "resolution out of the schema range",
			mutate: func(doc map[string]any) {
				firstModelOfKind(doc, "image")["capabilities"].(map[string]any)["resolutions"] = []any{
					map[string]any{"width": 100000, "height": 1024},
				}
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

// TestSchemaAgreementGaps itemizes the rules that are decoder-only, one per
// example. It asserts the exact one-way direction (schema accepts, decoder
// rejects) so the gap stays visible instead of quietly growing: a decoder rule
// added without a schema counterpart must be added here, which forces the
// developer to state why the schema cannot express it.
func TestSchemaAgreementGaps(t *testing.T) {
	cases := []struct {
		name    string
		decoder string // the decoder error this mutation produces
		mutate  func(doc map[string]any)
		reason  string // why the schema cannot express it
	}{
		{
			name:    "cross-entry: model names a missing provider",
			decoder: `providerId "nobody" does not match any provider`,
			mutate: func(doc map[string]any) {
				doc["models"].([]any)[0].(map[string]any)["providerId"] = "nobody"
			},
			reason: "no $data reference: a schema cannot compare one entry's value to another entry's id",
		},
		{
			name:    "cross-entry: model kind has no wire on that provider",
			decoder: `kind "image" has no wire`,
			mutate: func(doc map[string]any) {
				delete(firstProvider(doc)["wire"].(map[string]any), "image")
			},
			reason: "the requirement depends on which provider the model names",
		},
		{
			name:    "cross-entry: duplicate model identity",
			decoder: "is duplicated",
			mutate: func(doc map[string]any) {
				models := doc["models"].([]any)
				doc["models"] = append(models, models[0])
			},
			reason: "uniqueness across array entries is not expressible",
		},
		{
			name:    "cross-entry: duplicate provider id",
			decoder: "is duplicated",
			mutate: func(doc map[string]any) {
				providers := doc["providers"].([]any)
				doc["providers"] = append(providers, providers[0])
			},
			reason: "uniqueness across array entries is not expressible",
		},
		{
			name:    "cross-entry: decision config without a decision wire",
			decoder: "capabilities.decision requires a decision wire",
			mutate: func(doc map[string]any) {
				firstProvider(doc)["capabilities"] = map[string]any{"decision": map[string]any{"adapter": "typesafe"}}
			},
			reason: "the condition is a sibling key of the provider's wire map",
		},
		{
			name:    "cross-field: durationsSeconds min > max",
			decoder: "minSeconds must not exceed maxSeconds",
			mutate: func(doc map[string]any) {
				firstModelOfKind(doc, "video")["capabilities"].(map[string]any)["durationsSeconds"] = map[string]any{
					"minSeconds": 10, "maxSeconds": 5,
				}
			},
			reason: "a schema cannot compare two numeric siblings",
		},
		{
			name:    "cross-field: reasoning.default not among levels",
			decoder: `reasoning.default "high" is not one of reasoning.levels`,
			mutate: func(doc map[string]any) {
				firstModelOfKind(doc, "text")["capabilities"].(map[string]any)["reasoning"] = map[string]any{
					"levels": []any{"low"}, "default": "high",
				}
			},
			reason: "a schema cannot test membership of one value in a sibling array",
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
			if decoderErr == nil || !strings.Contains(decoderErr.Error(), tc.decoder) {
				t.Fatalf("decoder must reject with %q, got %v", tc.decoder, decoderErr)
			}
			// The direction is schema-accepts, decoder-rejects. If the schema
			// ever gains this rule, move the case into TestSchemaAndDecoderAgree
			// and delete it here (the reason string must go with it).
			if schemaErr := modelkind.ValidateSchemaDocument(raw); schemaErr != nil {
				t.Fatalf("schema unexpectedly expresses a decoder-only rule (%s): %v", tc.reason, schemaErr)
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
	// of the published schema is not misled about its scope. It also enumerates
	// every decoder-only rule, so "strict superset" is never stated bare.
	schema := string(modelkind.Schema())
	for _, want := range []string{
		"internal/modelkind/document.go",
		"TestSchemaAgreementGaps",
		"providerId exists",
		"wire covers the model kind",
		"(providerId, modelId) is unique",
		"provider id is unique",
		"decision wire",
		"minSeconds <= maxSeconds",
		"reasoning.default",
	} {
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

// TestDocContractEnumeratesTheGaps pins the published contract to the test:
// the durable design doc must name every decoder-only rule the gap table
// guards, so "strict superset" is never claimed without the exception list
// attached. A rule added to TestSchemaAgreementGaps without a doc line fails
// here, and a doc that drops a listed rule fails here too.
//
// The target is design/model-taxonomy.md, not the OpenSpec change: that doc is
// durable across the change archive, while openspec/changes/<id> moves to
// openspec/changes/archive/ when the change closes.
func TestDocContractEnumeratesTheGaps(t *testing.T) {
	raw, err := os.ReadFile("../../design/model-taxonomy.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"providerId",
		"wire 覆盖",
		"(providerId, modelId)",
		"provider id",
		"capabilities.decision",
		"minSeconds",
		"reasoning.default",
		"严格超集",
	} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("design/model-taxonomy.md must enumerate the decoder-only rule %q", want)
		}
	}
}
