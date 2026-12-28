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

func TestModelCatalogLookupEndpoint(t *testing.T) {
	server := httptest.NewServer(New(Config{Logger: testLogger()}))
	defer server.Close()
	tenant := uuid.New()

	var raw json.RawMessage
	path := "/v1/models/catalog?" + url.Values{"modelId": {"gpt-5.2"}}.Encode()
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+path, tenant, nil, &raw); code != 200 {
		t.Fatalf("GET %s = %d %s", path, code, raw)
	}
	for _, want := range []string{
		`"matched":true`,
		`"matchedBy":"exact"`,
		`"confidence":"confirmed"`,
		`"approximate":false`,
		`"providerId":"openai"`,
		`"displayName":"GPT-5.2"`,
		`"kind":"llm"`,
		`"iconName":"openai"`,
		`"contextWindow":400000`,
		`"maxOutput":128000`,
		`"maxOutputTokens":{"max":128000}`,
		`"currency":"USD"`,
		`"input":1.75`,
		`"release":"v2026.12.27.2"`,
		`"commit":"df47dbd9e3fc16cab2e09978bb608f3fa9aac996"`,
	} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("catalog lookup lost %s: %s", want, raw)
		}
	}
	// The response never leaks credential/endpoint material.
	for _, forbidden := range []string{"baseUrl", "apiKey", "access", "secret"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("catalog lookup leaked %q: %s", forbidden, raw)
		}
	}
	var body modelCatalogResponse
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if body.Query != "gpt-5.2" || len(body.Results) != 1 {
		t.Fatalf("body = %+v", body)
	}
	result := body.Results[0]
	if result.Config == nil || result.Config["providerType"] != "llm" {
		t.Fatalf("ready config = %+v", result.Config)
	}
	properties, _ := result.Config["properties"].(map[string]any)
	if value, _ := properties["contextWindow"].(float64); value != 400000 {
		t.Fatalf("ready config properties = %+v", properties)
	}
	if result.Facts == nil || result.Facts.Pricing == nil || result.Facts.Pricing.Input == nil || *result.Facts.Pricing.Input != 1.75 {
		t.Fatalf("facts pricing = %+v", result.Facts)
	}
	if result.Facts.WebSearch == nil || !*result.Facts.WebSearch {
		t.Fatalf("facts webSearch = %+v", result.Facts)
	}
	if result.Facts.ReasoningEffort == nil || result.Facts.ReasoningEffort.Default != "medium" {
		t.Fatalf("facts reasoningEffort = %+v", result.Facts.ReasoningEffort)
	}
	if result.Facts.AvgCacheHitRatePct == nil || *result.Facts.AvgCacheHitRatePct != 96 {
		t.Fatalf("facts cache hit rate = %v", result.Facts.AvgCacheHitRatePct)
	}
}

func TestModelCatalogLookupApproximateAndMiss(t *testing.T) {
	server := httptest.NewServer(New(Config{Logger: testLogger()}))
	defer server.Close()
	tenant := uuid.New()

	// Case-insensitive match is approximate and labeled reference.
	var approx modelCatalogResponse
	path := "/v1/models/catalog?" + url.Values{"modelId": {"GPT-5.2"}}.Encode()
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+path, tenant, nil, &approx); code != 200 {
		t.Fatalf("approx = %d", code)
	}
	if len(approx.Results) != 1 || !approx.Results[0].Matched || !approx.Results[0].Approximate ||
		approx.Results[0].Confidence != "reference" || approx.Results[0].MatchedBy != "case-insensitive" {
		t.Fatalf("approx result = %+v", approx.Results)
	}

	// Unknown id is a successful miss with no facts/config/icon.
	var miss modelCatalogResponse
	path = "/v1/models/catalog?" + url.Values{"modelId": {"xylophone-quantum-99"}}.Encode()
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+path, tenant, nil, &miss); code != 200 {
		t.Fatalf("miss = %d", code)
	}
	if len(miss.Results) != 1 || miss.Results[0].Matched || miss.Results[0].Facts != nil || miss.Results[0].Config != nil ||
		miss.Results[0].IconName != "" || miss.Results[0].ProviderID != "" {
		t.Fatalf("miss result = %+v", miss.Results)
	}

	// Batch keeps caller order and applies provider/kind filters.
	values := url.Values{}
	values.Add("modelId", "gpt-5.2")
	values.Add("modelId", "unknown-zz")
	values.Add("modelId", "openai/gpt-5")
	values.Set("providerId", "openai")
	values.Set("kind", "llm")
	var batch modelCatalogResponse
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/models/catalog?"+values.Encode(), tenant, nil, &batch); code != 200 {
		t.Fatalf("batch = %d", code)
	}
	if len(batch.Results) != 3 {
		t.Fatalf("batch answers = %d, want 3", len(batch.Results))
	}
	if batch.Results[0].ProviderID != "openai" || batch.Results[0].ModelID != "gpt-5.2" {
		t.Fatalf("batch[0] = %+v", batch.Results[0])
	}
	if batch.Results[1].Matched {
		t.Fatalf("batch[1] must be a miss: %+v", batch.Results[1])
	}
	if batch.Results[2].ProviderID != "openai" || batch.Results[2].ModelID != "gpt-5" || batch.Results[2].IconName != "openai" {
		t.Fatalf("batch[2] = %+v", batch.Results[2])
	}
}

func TestModelCatalogLookupRejectsMalformedRequests(t *testing.T) {
	server := httptest.NewServer(New(Config{Logger: testLogger()}))
	defer server.Close()
	tenant := uuid.New()

	cases := []struct {
		name string
		path string
		want string
	}{
		{"missing modelId", "/v1/models/catalog", "modelId is required"},
		{"blank modelId", "/v1/models/catalog?modelId=", "modelId must not be empty"},
		{"batch over cap", "/v1/models/catalog?" + strings.Repeat("modelId=a&", 65), "at most 64"},
		{"unknown kind", "/v1/models/catalog?modelId=gpt-5&kind=hologram", `kind "hologram" is not a provider kind`},
		{"blank kind", "/v1/models/catalog?modelId=gpt-5&kind=", "kind must not be empty"},
		{"repeated kind", "/v1/models/catalog?modelId=gpt-5&kind=llm&kind=image", "at most one kind"},
		{"blank providerId", "/v1/models/catalog?modelId=gpt-5&providerId=", "providerId must not be empty"},
		{"repeated providerId", "/v1/models/catalog?modelId=gpt-5&providerId=openai&providerId=anthropic", "at most one providerId"},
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
			if code, _ := body["code"].(string); code != referenceCodeInvalidRequest {
				t.Fatalf("%s code = %v, want invalid_request", tc.name, body["code"])
			}
		})
	}
}

func TestModelCatalogLookupRequiresTenant(t *testing.T) {
	server := httptest.NewServer(New(Config{Logger: testLogger()}))
	defer server.Close()
	var body map[string]any
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/models/catalog?modelId=gpt-5", uuid.Nil, nil, &body); code != 401 {
		t.Fatalf("missing tenant = %d, want 401", code)
	}
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/models/catalog/status", uuid.Nil, nil, &body); code != 401 {
		t.Fatalf("status missing tenant = %d, want 401", code)
	}
}

func TestModelCatalogStatusEndpoint(t *testing.T) {
	server := httptest.NewServer(New(Config{Logger: testLogger()}))
	defer server.Close()
	tenant := uuid.New()
	var status modelCatalogStatusResponse
	if code := doJSON(t, server.Client(), http.MethodGet, server.URL+"/v1/models/catalog/status", tenant, nil, &status); code != 200 {
		t.Fatalf("status = %d", code)
	}
	if status.Source != "embedded" || status.Rows != 700 || status.Providers != 42 || status.Columns != 41 ||
		status.Release != "v2026.12.27.2" || status.Commit != "df47dbd9e3fc16cab2e09978bb608f3fa9aac996" ||
		status.SHA256 != "4afc22e70d9158dae42b2186debe07526c49246be6a0cc60ccfc9f9c0811fbf8" || status.EmbeddedSHA256 != status.SHA256 {
		t.Fatalf("embedded status = %+v", status)
	}

	// A wired refresher status is reported, with the error redacted.
	server2 := httptest.NewServer(New(Config{Logger: testLogger(), ModelCatalogStatus: func() ModelCatalogRefreshStatus {
		return ModelCatalogRefreshStatus{
			Source:          "refreshed",
			Release:         "v2027.01.01.1",
			Commit:          strings.Repeat("a", 40),
			SHA256:          strings.Repeat("b", 64),
			EmbeddedSHA256:  status.EmbeddedSHA256,
			Rows:            701,
			Columns:         41,
			Providers:       43,
			LastAttemptAt:   "2026-12-28T08:00:00Z",
			LastSuccessAt:   "2026-12-28T08:00:00Z",
			LastError:       "previous attempt failed: token=secretvalue",
			RefreshInterval: "8h0m0s",
		}
	}}))
	defer server2.Close()
	var refreshed modelCatalogStatusResponse
	if code := doJSON(t, server2.Client(), http.MethodGet, server2.URL+"/v1/models/catalog/status", tenant, nil, &refreshed); code != 200 {
		t.Fatalf("refreshed status = %d", code)
	}
	if refreshed.Source != "refreshed" || refreshed.Release != "v2027.01.01.1" || refreshed.Rows != 701 ||
		refreshed.LastAttemptAt != "2026-12-28T08:00:00Z" || refreshed.RefreshInterval != "8h0m0s" {
		t.Fatalf("refreshed status = %+v", refreshed)
	}
	if strings.Contains(refreshed.LastError, "secretvalue") {
		t.Fatalf("status leaked an unredacted error: %q", refreshed.LastError)
	}
	// The lookup result provenance follows the active status when its sha agrees.
	var raw json.RawMessage
	path := "/v1/models/catalog?" + url.Values{"modelId": {"gpt-5.2"}}.Encode()
	if code := doJSON(t, server2.Client(), http.MethodGet, server2.URL+path, tenant, nil, &raw); code != 200 {
		t.Fatalf("lookup = %d", code)
	}
	if !strings.Contains(string(raw), `"source":"embedded"`) {
		// active catalog is still the embedded one (sha differs from refreshed), so
		// provenance stays embedded rather than claiming an unapplied release.
		t.Fatalf("lookup provenance = %s", raw)
	}
}
