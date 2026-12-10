package harnessapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestModelReferenceEndpoint: the endpoint answers a known id with its closest
// reference entry, marks it as a reference value and publishes the kind
// vocabulary — all through the same tenant-gated surface as GET /v1/models.
func TestModelReferenceEndpoint(t *testing.T) {
	server := httptest.NewServer(New(Config{Logger: testLogger()}))
	defer server.Close()
	tenant := uuid.New()

	var raw json.RawMessage
	path := "/v1/models/reference?" + url.Values{"modelId": {"claude-sonnet-4-5"}}.Encode()
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+path, tenant, nil, &raw); code != 200 {
		t.Fatalf("GET %s = %d %s", path, code, raw)
	}
	for _, want := range []string{
		`"matched":true`,
		`"matchedBy":"exact"`,
		`"confidence":"reference"`,
		`"kind":"text"`,
		`"kinds":["text","image","video","realtime","decision","tts","asr","embedding","rerank"]`,
		`"contextWindow":200000`,
	} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("reference response lost %s: %s", want, raw)
		}
	}
	// The reference table never carries a credential: no field of a provider
	// document may appear here.
	for _, forbidden := range []string{"access", "baseUrl", "apiKey", "providerId"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("reference response leaked %q: %s", forbidden, raw)
		}
	}
}

// TestModelReferenceUnknownIsASuccessfulMiss: an unknown model is not an
// error and never a fabricated entry.
func TestModelReferenceUnknownIsASuccessfulMiss(t *testing.T) {
	server := httptest.NewServer(New(Config{Logger: testLogger()}))
	defer server.Close()
	tenant := uuid.New()

	var body modelsReferenceResponse
	path := "/v1/models/reference?" + url.Values{"modelId": {"no-such-model-zz9"}}.Encode()
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+path, tenant, nil, &body); code != 200 {
		t.Fatalf("unknown model = %d %+v", code, body)
	}
	if len(body.Results) != 1 || body.Results[0].Matched || body.Results[0].Reference != nil {
		t.Fatalf("unknown model must be an unmatched, empty result: %+v", body.Results)
	}
	if body.Query != "no-such-model-zz9" {
		t.Fatalf("query echo = %q", body.Query)
	}
}

// TestModelReferenceBatch: one request answers a whole discovered lineup in
// the caller's order.
func TestModelReferenceBatch(t *testing.T) {
	server := httptest.NewServer(New(Config{Logger: testLogger()}))
	defer server.Close()
	tenant := uuid.New()

	values := url.Values{}
	for _, modelID := range []string{"gpt-5", "unknown-zz", "MiniMax-H3-Max"} {
		values.Add("modelId", modelID)
	}
	var body modelsReferenceResponse
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/models/reference?"+values.Encode(), tenant, nil, &body); code != 200 {
		t.Fatalf("batch = %d %+v", code, body)
	}
	if len(body.Results) != 3 {
		t.Fatalf("batch answers = %d, want 3", len(body.Results))
	}
	if body.Results[0].Reference == nil || body.Results[0].Reference.Kind != "text" {
		t.Fatalf("first row: %+v", body.Results[0])
	}
	if body.Results[1].Matched {
		t.Fatalf("second row must be a miss: %+v", body.Results[1])
	}
	if body.Results[2].Reference == nil || body.Results[2].Reference.Kind != "video" {
		t.Fatalf("third row: %+v", body.Results[2])
	}
}

func TestModelReferenceRejectsMalformedRequests(t *testing.T) {
	server := httptest.NewServer(New(Config{Logger: testLogger()}))
	defer server.Close()
	tenant := uuid.New()

	cases := []struct {
		name string
		path string
		want string
	}{
		{"missing modelId", "/v1/models/reference", "modelId is required"},
		{"blank modelId", "/v1/models/reference?modelId=", "modelId must not be empty"},
		{"batch over the cap", "/v1/models/reference?" + strings.Repeat("modelId=a&", 65), "at most 64"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var body map[string]any
			code := doJSON(t, server.Client(), http.MethodGet, server.URL+tc.path, tenant, nil, &body)
			if code != 400 {
				t.Fatalf("%s = %d %v, want 400", tc.name, code, body)
			}
			if message, _ := body["error"].(string); !strings.Contains(message, tc.want) {
				t.Fatalf("%s error = %v, want %q", tc.name, body["error"], tc.want)
			}
		})
	}
}

// TestModelReferenceRequiresTenant: the endpoint sits behind the same tenant
// gate as the registry it belongs to.
func TestModelReferenceRequiresTenant(t *testing.T) {
	server := httptest.NewServer(New(Config{Logger: testLogger()}))
	defer server.Close()

	var body map[string]any
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/models/reference?modelId=gpt-5", uuid.Nil, nil, &body); code != 401 {
		t.Fatalf("no tenant = %d %v, want 401", code, body)
	}
}
