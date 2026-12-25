package servicehost

// Provider probe tests: the one upstream request a `keel model provider test`
// (or `keel model catalog --refresh`) triggers. The tests pin the ordering —
// incomplete configuration and unresolvable credentials answer without a
// request, a reachable provider reports the live catalog, and no credential
// value ever appears in the exported result.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/host"
	"github.com/jixoai/keel/internal/modelcfg"
)

// probeDocument builds one tenant provider entry. The model id is a builtin
// one so per-model capability rules resolve; the provider itself is the
// tenant's (base URL and credential are what the probe consumes).
func probeDocument(providerID, baseURL, envName string) string {
	document := map[string]any{
		"providers": []any{map[string]any{
			"id":       providerID,
			"name":     providerID,
			"api":      map[string]any{"type": "openai-chat-completions", "baseUrl": baseURL},
			"access":   map[string]any{"type": "api-key", "env": envName},
			"modelIds": []any{"deepseek-v4.1-flash"},
		}},
	}
	raw, _ := json.Marshal(document)
	return string(raw)
}

func buildProbeService(t *testing.T, document string, lookup map[string]string) *modelsService {
	t.Helper()
	service, err := buildModelsService(host.TenantConfig{Models: json.RawMessage(document)}, testLLM(lookup, ""), nil)
	if err != nil {
		t.Fatalf("buildModelsService: %v", err)
	}
	return service
}

// TestProviderProbeReachesUpstream: a provider with a resolvable credential
// gets one authenticated model-list request, and the exported probe carries
// the measured catalog but never the key.
func TestProviderProbeReachesUpstream(t *testing.T) {
	const key = "probe-upstream-key-value"
	var hits int
	var authorization string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		authorization = r.Header.Get("Authorization")
		if r.URL.Path != "/v1/models" {
			t.Errorf("upstream path = %q, want /v1/models", r.URL.Path)
		}
		writeProbeJSON(w, map[string]any{"data": []any{
			map[string]any{"id": "model-b"}, map[string]any{"id": "model-a"},
		}})
	}))
	defer upstream.Close()

	service := buildProbeService(t, probeDocument("gw", upstream.URL+"/v1", "GW_KEY"), map[string]string{"GW_KEY": key})
	probe, found, err := service.ProbeProvider(context.Background(), "gw")
	if err != nil || !found {
		t.Fatalf("ProbeProvider: found=%v err=%v", found, err)
	}
	if !probe.OK || probe.Status != modelcfg.ProbeStatusReady {
		t.Fatalf("probe = %+v, want ready", probe)
	}
	if hits != 1 {
		t.Fatalf("upstream hits = %d, want 1", hits)
	}
	if authorization != "Bearer "+key {
		t.Fatal("the probe did not authenticate with the resolved credential")
	}
	if probe.ModelCount != 2 || len(probe.Models) != 2 || probe.Models[0] != "model-a" || probe.Models[1] != "model-b" {
		t.Fatalf("probe models = %+v", probe.Models)
	}
	raw, _ := json.Marshal(probe)
	if strings.Contains(string(raw), key) {
		t.Fatal("the credential value leaked into the probe result")
	}
}

// TestProviderProbeNeedsAuthWithoutRequest: an unresolvable credential is a
// measured needs_auth with a field path, and no request leaves the process.
func TestProviderProbeNeedsAuthWithoutRequest(t *testing.T) {
	hits := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	defer upstream.Close()

	service := buildProbeService(t, probeDocument("gw", upstream.URL+"/v1", "GW_MISSING_KEY"), nil)
	probe, found, err := service.ProbeProvider(context.Background(), "gw")
	if err != nil || !found {
		t.Fatalf("ProbeProvider: found=%v err=%v", found, err)
	}
	if probe.OK || probe.Status != modelcfg.ProbeStatusNeedsAuth {
		t.Fatalf("probe = %+v, want needs_auth", probe)
	}
	if len(probe.Issues) != 1 || probe.Issues[0].Field != "access.env" {
		t.Fatalf("probe issues = %+v", probe.Issues)
	}
	if hits != 0 {
		t.Fatalf("a needs_auth probe sent %d request(s)", hits)
	}
}

// TestProviderProbeUnreachableReportsTheFailure: a non-200 upstream is an
// unreachable probe carrying the status text, not a fabricated success.
func TestProviderProbeUnreachableReportsTheFailure(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "no catalog here", http.StatusBadGateway)
	}))
	defer upstream.Close()

	service := buildProbeService(t, probeDocument("gw", upstream.URL+"/v1", "GW_KEY"), map[string]string{"GW_KEY": "k"})
	probe, found, err := service.ProbeProvider(context.Background(), "gw")
	if err != nil || !found {
		t.Fatalf("ProbeProvider: found=%v err=%v", found, err)
	}
	if probe.OK || probe.Status != modelcfg.ProbeStatusUnreachable {
		t.Fatalf("probe = %+v, want unreachable", probe)
	}
	if !strings.Contains(probe.Error, "502") {
		t.Fatalf("probe error = %q, want the upstream status", probe.Error)
	}
}

// TestProviderProbeRejectedCredentialIsNeedsAuth: an endpoint that answers 401
// rejected the credential. That is needs_auth (the fix is the reference), not
// a transport failure, and the result still carries no value.
func TestProviderProbeRejectedCredentialIsNeedsAuth(t *testing.T) {
	const key = "probe-rejected-key-value"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "bad key", http.StatusUnauthorized)
	}))
	defer upstream.Close()

	service := buildProbeService(t, probeDocument("gw", upstream.URL+"/v1", "GW_KEY"), map[string]string{"GW_KEY": key})
	probe, found, err := service.ProbeProvider(context.Background(), "gw")
	if err != nil || !found {
		t.Fatalf("ProbeProvider: found=%v err=%v", found, err)
	}
	if probe.OK || probe.Status != modelcfg.ProbeStatusNeedsAuth {
		t.Fatalf("probe = %+v, want needs_auth", probe)
	}
	if len(probe.Issues) != 1 || probe.Issues[0].Field != "access" {
		t.Fatalf("probe issues = %+v", probe.Issues)
	}
	raw, _ := json.Marshal(probe)
	if strings.Contains(string(raw), key) {
		t.Fatal("the rejected credential leaked into the probe result")
	}
}

// TestProviderProbeIncompleteConfigurationSendsNothing: a provider that is
// not executable on paper is invalid_config with the settings issue, and no
// request is sent.
func TestProviderProbeIncompleteConfigurationSendsNothing(t *testing.T) {
	hits := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	defer upstream.Close()

	// No base URL: the provider cannot execute, so the probe must not guess one.
	document := `{"providers":[{"id":"gw","api":{"type":"openai-chat-completions"},` +
		`"access":{"type":"api-key","env":"GW_KEY"},"modelIds":["deepseek-v4.1-flash"]}]}`
	service := buildProbeService(t, document, map[string]string{"GW_KEY": "k"})
	probe, found, err := service.ProbeProvider(context.Background(), "gw")
	if err != nil || !found {
		t.Fatalf("ProbeProvider: found=%v err=%v", found, err)
	}
	if probe.OK || probe.Status != modelcfg.ProbeStatusInvalidConfig {
		t.Fatalf("probe = %+v, want invalid_config", probe)
	}
	if hits != 0 {
		t.Fatalf("an invalid provider sent %d request(s)", hits)
	}
}

// TestProviderProbeUnknownAndHiddenAreMisses: the id must name a visible
// provider of this resolution; an unknown or hidden id is found=false.
func TestProviderProbeUnknownAndHiddenAreMisses(t *testing.T) {
	document := `{"providers":[
		{"id":"gw","api":{"type":"openai-chat-completions","baseUrl":"https://gw.example.invalid/v1"},
		 "access":{"type":"api-key","env":"GW_KEY"},"modelIds":["deepseek-v4.1-flash"]},
		{"id":"hidden-gw","visibility":"hidden",
		 "api":{"type":"openai-chat-completions","baseUrl":"https://hidden.example.invalid/v1"},
		 "access":{"type":"api-key","env":"HIDDEN_KEY"},"modelIds":["deepseek-v4.1-flash"]}
	]}`
	service := buildProbeService(t, document, map[string]string{"GW_KEY": "k", "HIDDEN_KEY": "k"})
	for _, id := range []string{"nope", "hidden-gw"} {
		if _, found, err := service.ProbeProvider(context.Background(), id); err != nil || found {
			t.Fatalf("ProbeProvider(%q): found=%v err=%v, want a miss", id, found, err)
		}
	}
}

func writeProbeJSON(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(body)
}

// ---- capability discovery through the probe seam (issue #76) ----------------
//
// The probe answers both "which models" and "what do they support", merging the
// upstream's published fields with the built-in catalog and a conservative
// default, and labeling each row with its strongest source. These tests run the
// real modelsService against three upstream shapes plus an unknown model.

// probeDocFor builds a tenant provider of the given protocol whose model list
// names one builtin id (the catalog fallback anchor) and returns the service.
func probeDocFor(t *testing.T, providerID, apiType, baseURL, envName string, modelIDs ...string) *modelsService {
	t.Helper()
	document := map[string]any{
		"providers": []any{map[string]any{
			"id":       providerID,
			"name":     providerID,
			"api":      map[string]any{"type": apiType, "baseUrl": baseURL},
			"access":   map[string]any{"type": "api-key", "env": envName},
			"modelIds": modelIDs,
		}},
	}
	raw, err := json.Marshal(document)
	if err != nil {
		t.Fatalf("marshal document: %v", err)
	}
	return buildProbeService(t, string(raw), map[string]string{envName: "probe-key"})
}

func probeRow(t *testing.T, probe modelcfg.ProviderProbe, modelID string) modelcfg.ProbeModel {
	t.Helper()
	for _, row := range probe.ModelDetails {
		if row.ModelID == modelID {
			return row
		}
	}
	t.Fatalf("probe rows = %+v, want %q", probe.ModelDetails, modelID)
	return modelcfg.ProbeModel{}
}

// TestProviderProbeReadsOpenAIExtensions: an OpenAI-compatible gateway that
// publishes context_window / max_output_tokens / supports_reasoning /
// capabilities is reported with those facts, labeled upstream, while Models
// stays the plain sorted id list existing callers read.
func TestProviderProbeReadsOpenAIExtensions(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		writeProbeJSON(w, map[string]any{"data": []any{
			map[string]any{
				"id":                 "brand-new-model",
				"display_name":       "Brand New",
				"context_window":     262144,
				"max_output_tokens":  32768,
				"supports_reasoning": true,
				"reasoning_levels":   []any{"low", "medium", "high"},
				"capabilities":       map[string]any{"vision": true, "tools": true},
			},
			map[string]any{"id": "deepseek-v4.1-flash"},
		}})
	}))
	defer upstream.Close()

	service := probeDocFor(t, "gw", "openai-chat-completions", upstream.URL+"/v1", "GW_KEY", "deepseek-v4.1-flash")
	probe, found, err := service.ProbeProvider(context.Background(), "gw")
	if err != nil || !found {
		t.Fatalf("ProbeProvider: found=%v err=%v", found, err)
	}
	if !probe.OK || probe.ModelCount != 2 || len(probe.Models) != 2 {
		t.Fatalf("probe = %+v", probe)
	}
	if probe.Models[0] != "brand-new-model" || probe.Models[1] != "deepseek-v4.1-flash" {
		t.Fatalf("models = %v, want sorted ids", probe.Models)
	}
	if len(probe.ModelDetails) != 2 {
		t.Fatalf("modelDetails = %+v", probe.ModelDetails)
	}
	row := probeRow(t, probe, "brand-new-model")
	if row.Source != modelcfg.ProbeSourceUpstream {
		t.Fatalf("source = %q, want upstream", row.Source)
	}
	if row.ContextWindow != 262144 || row.MaxOutputTokens != 32768 {
		t.Fatalf("limits = %+v", row)
	}
	if !row.SupportsReasoning || strings.Join(row.ReasoningLevels, ",") != "low,medium,high" {
		t.Fatalf("reasoning = %+v", row)
	}
	if !row.SupportsImage || !row.SupportsTools {
		t.Fatalf("capabilities = %+v", row)
	}
	// The catalog-known model carries the catalog's facts, labeled catalog.
	catalogRow := probeRow(t, probe, "deepseek-v4.1-flash")
	if catalogRow.Source != modelcfg.ProbeSourceCatalog {
		t.Fatalf("catalog source = %q, want catalog", catalogRow.Source)
	}
	if catalogRow.ContextWindow != 128000 || catalogRow.MaxOutputTokens != 8192 {
		t.Fatalf("catalog facts = %+v", catalogRow)
	}
}

// TestProviderProbeReadsAnthropicOfficialFields: the real /v1/models answer
// (max_input_tokens / max_tokens / the official ModelCapabilities object) is
// read for the anthropic protocol, an explicit false is a published fact, and
// client tool support — which the official endpoint does NOT publish — comes
// from the catalog for a catalog-named model and from the conservative default
// for an unknown one (issue #82 review, P1-2).
func TestProviderProbeReadsAnthropicOfficialFields(t *testing.T) {
	official := func(id string) map[string]any {
		return map[string]any{
			"type": "model", "id": id, "display_name": id,
			"max_input_tokens": 200000, "max_tokens": 8192,
			"capabilities": map[string]any{
				"batch":              map[string]any{"supported": true},
				"citations":          map[string]any{"supported": true},
				"code_execution":     map[string]any{"supported": true},
				"context_management": map[string]any{"supported": true},
				"effort":             map[string]any{"supported": true},
				"image_input":        map[string]any{"supported": true},
				"pdf_input":          map[string]any{"supported": true},
				"server_tools":       map[string]any{"supported": true},
				"structured_outputs": map[string]any{"supported": true},
				"thinking":           map[string]any{"supported": true},
			},
		}
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		writeProbeJSON(w, map[string]any{
			"data":     []any{official("claude-sonnet-4-5"), official("vendor-unknown")},
			"has_more": false, "first_id": "claude-sonnet-4-5", "last_id": "vendor-unknown",
		})
	}))
	defer upstream.Close()

	service := probeDocFor(t, "anthropic-tenant", "anthropic-messages", upstream.URL, "ANTHROPIC_KEY",
		"claude-sonnet-4-5", "vendor-unknown")
	probe, found, err := service.ProbeProvider(context.Background(), "anthropic-tenant")
	if err != nil || !found {
		t.Fatalf("ProbeProvider: found=%v err=%v", found, err)
	}
	if !probe.OK || len(probe.ModelDetails) != 2 {
		t.Fatalf("probe = %+v", probe)
	}
	catalogRow := probeRow(t, probe, "claude-sonnet-4-5")
	if catalogRow.Source != modelcfg.ProbeSourceUpstream {
		t.Fatalf("source = %q, want upstream (the entry published limits and capabilities)", catalogRow.Source)
	}
	if catalogRow.ContextWindow != 200000 || catalogRow.MaxOutputTokens != 8192 {
		t.Fatalf("official fields = %+v", catalogRow)
	}
	if !catalogRow.SupportsImage || !catalogRow.SupportsReasoning {
		t.Fatalf("official image/thinking = %+v", catalogRow)
	}
	// The official set publishes no client-tool fact: the catalog's baseline
	// supplies it for a catalog-named model.
	if !catalogRow.SupportsTools {
		t.Fatalf("a catalog-named anthropic model must get tools from the catalog, got %+v", catalogRow)
	}
	unknownRow := probeRow(t, probe, "vendor-unknown")
	if unknownRow.Source != modelcfg.ProbeSourceUpstream {
		t.Fatalf("unknown model source = %q, want upstream", unknownRow.Source)
	}
	if !unknownRow.SupportsImage || !unknownRow.SupportsReasoning {
		t.Fatalf("unknown official capabilities = %+v", unknownRow)
	}
	// Nobody published tool support for it: the conservative default applies
	// and says false rather than inventing a capability.
	if unknownRow.SupportsTools {
		t.Fatalf("an upstream that publishes no tool fact must not gain tools: %+v", unknownRow)
	}
}

// TestProviderProbeReadsOllamaContextLength: Ollama's details/model_info
// context_length is read for a local gateway that publishes no credential.
func TestProviderProbeReadsOllamaContextLength(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" {
			http.NotFound(w, r)
			return
		}
		writeProbeJSON(w, map[string]any{"data": []any{
			map[string]any{
				"id":      "llama3.2",
				"details": map[string]any{"family": "llama", "context_length": 131072},
				"model_info": map[string]any{
					"general.architecture": "llama",
					"llama.context_length": 131072,
				},
			},
		}})
	}))
	defer upstream.Close()

	document := map[string]any{
		"providers": []any{map[string]any{
			"id":       "ollama-local",
			"api":      map[string]any{"type": "openai-chat-completions", "baseUrl": upstream.URL},
			"access":   map[string]any{"type": "none"},
			"modelIds": []string{"llama3.2"},
		}},
	}
	raw, err := json.Marshal(document)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	service := buildProbeService(t, string(raw), nil)
	probe, found, err := service.ProbeProvider(context.Background(), "ollama-local")
	if err != nil || !found {
		t.Fatalf("ProbeProvider: found=%v err=%v", found, err)
	}
	if !probe.OK {
		t.Fatalf("probe = %+v", probe)
	}
	row := probeRow(t, probe, "llama3.2")
	if row.Source != modelcfg.ProbeSourceUpstream {
		t.Fatalf("source = %q, want upstream", row.Source)
	}
	if row.ContextWindow != 131072 {
		t.Fatalf("contextWindow = %d, want 131072", row.ContextWindow)
	}
	// Ollama published no reasoning/tools fact, so those gaps come from the
	// built-in catalog's entry for llama3.2 (a provider of the same protocol
	// serving the same id). The label stays upstream because the upstream
	// contributed a fact; the row is not presented as fully upstream-discovered.
	if !row.SupportsReasoning || !row.SupportsTools {
		t.Fatalf("catalog gap filling = %+v, want the catalog's tools/reasoning", row)
	}
	if row.MaxOutputTokens != 8192 {
		t.Fatalf("maxOutputTokens = %d, want the catalog gap filler", row.MaxOutputTokens)
	}
}

// TestProviderProbeUnknownModelIsHeuristic: an upstream id nobody described —
// no extension fields, no catalog entry — is answered with the conservative
// default and the heuristic source, never a fabricated fact.
func TestProviderProbeUnknownModelIsHeuristic(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeProbeJSON(w, map[string]any{"data": []any{
			map[string]any{"id": "vendor-mystery-1"},
		}})
	}))
	defer upstream.Close()

	service := probeDocFor(t, "gw", "openai-chat-completions", upstream.URL+"/v1", "GW_KEY", "deepseek-v4.1-flash")
	probe, found, err := service.ProbeProvider(context.Background(), "gw")
	if err != nil || !found {
		t.Fatalf("ProbeProvider: found=%v err=%v", found, err)
	}
	row := probeRow(t, probe, "vendor-mystery-1")
	if row.Source != modelcfg.ProbeSourceHeuristic {
		t.Fatalf("source = %q, want heuristic", row.Source)
	}
	if row.ContextWindow != modelcfg.HeuristicContextWindow || row.MaxOutputTokens != modelcfg.HeuristicMaxOutputTokens {
		t.Fatalf("heuristic row = %+v, want the conservative default", row)
	}
	if row.SupportsReasoning || row.SupportsImage || row.SupportsTools || len(row.ReasoningLevels) != 0 {
		t.Fatalf("a heuristic row must not promise capabilities: %+v", row)
	}
}

// TestProviderProbeReportsUserDeclaredFacts: a document that already declares a
// model's capability is reported as "what would execute today" and labeled
// user, with the upstream's other facts still visible.
func TestProviderProbeReportsUserDeclaredFacts(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeProbeJSON(w, map[string]any{"data": []any{
			map[string]any{"id": "declared-model", "context_window": 400000, "supports_reasoning": true},
		}})
	}))
	defer upstream.Close()

	document := map[string]any{
		"providers": []any{map[string]any{
			"id":       "gw",
			"api":      map[string]any{"type": "openai-chat-completions", "baseUrl": upstream.URL + "/v1"},
			"access":   map[string]any{"type": "api-key", "env": "GW_KEY"},
			"modelIds": []string{"declared-model"},
		}},
		"providerModelRules": []any{map[string]any{
			"providerId": "gw",
			"modelId":    "declared-model",
			"config": map[string]any{
				"properties": map[string]any{"contextWindow": 65536},
				"options": map[string]any{
					"maxOutputTokens": map[string]any{"max": 4096, "map": map[string]any{"": map[string]any{}}},
					"reasoningLevel": map[string]any{
						"values": []string{"off", "low"},
						"map":    map[string]any{"off": map[string]any{}, "low": map[string]any{}},
					},
				},
			},
		}},
	}
	raw, err := json.Marshal(document)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	service := buildProbeService(t, string(raw), map[string]string{"GW_KEY": "k"})
	probe, found, err := service.ProbeProvider(context.Background(), "gw")
	if err != nil || !found {
		t.Fatalf("ProbeProvider: found=%v err=%v", found, err)
	}
	if !probe.OK {
		t.Fatalf("probe = %+v", probe)
	}
	row := probeRow(t, probe, "declared-model")
	if row.Source != modelcfg.ProbeSourceUser {
		t.Fatalf("source = %q, want user", row.Source)
	}
	if row.ContextWindow != 65536 {
		t.Fatalf("contextWindow = %d, want the declared 65536", row.ContextWindow)
	}
	if row.MaxOutputTokens != 4096 {
		t.Fatalf("maxOutputTokens = %d, want the declared 4096", row.MaxOutputTokens)
	}
	if !row.SupportsReasoning || strings.Join(row.ReasoningLevels, ",") != "off,low" {
		t.Fatalf("declared reasoning = %+v", row)
	}
	// The image/tool groups were not declared, and the upstream published
	// neither, so they stay conservative.
	if row.SupportsImage || row.SupportsTools {
		t.Fatalf("undeclared, unpublished groups must stay off: %+v", row)
	}
}

// TestProviderProbeDemoCarriesNoDetails: the in-process demo provider answers
// ready without a request and without invented model facts.
func TestProviderProbeDemoCarriesNoDetails(t *testing.T) {
	document := `{"providers":[{"id":"demo-hint","api":{"type":"demo"},"access":{"type":"none"},
		"modelIds":["demo-llm"]}]}`
	service := buildProbeService(t, document, nil)
	probe, found, err := service.ProbeProvider(context.Background(), "demo-hint")
	if err != nil || !found {
		t.Fatalf("ProbeProvider: found=%v err=%v", found, err)
	}
	if !probe.OK || probe.Status != modelcfg.ProbeStatusReady {
		t.Fatalf("demo probe = %+v", probe)
	}
	if len(probe.Models) != 0 || len(probe.ModelDetails) != 0 {
		t.Fatalf("the demo protocol has no upstream lineup to report: %+v", probe)
	}
}

// ---- real payload through the probe seam (issue #82) ------------------------
//
// TestProviderProbeReadsTheRealMagpiePayload replays the recorded 365-entry
// catalog (testdata/provider-fixtures/models/magpie-models.json) through the
// real modelsService probe: the object-shaped modalities declaration, the
// tool_call boolean and the display-name-vs-id split must all survive the seam
// and appear on group/free's row with source=upstream.
func TestProviderProbeReadsTheRealMagpiePayload(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("..", "..", "testdata", "provider-fixtures", "models", "magpie-models.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer upstream.Close()

	// The provider's own model list names group/free: the wire id, not the
	// gateway's label `free` (the label is a display fact).
	document := map[string]any{
		"providers": []any{map[string]any{
			"id":       "magpie-real",
			"name":     "Magpie (recorded)",
			"api":      map[string]any{"type": "openai-chat-completions", "baseUrl": upstream.URL + "/v1"},
			"access":   map[string]any{"type": "api-key", "env": "MAGPIE_TEST_KEY"},
			"modelIds": []string{"group/free"},
		}},
		"selection": map[string]any{"providerId": "magpie-real", "modelId": "group/free"},
	}
	raw, err := json.Marshal(document)
	if err != nil {
		t.Fatalf("marshal document: %v", err)
	}
	service := buildProbeService(t, string(raw), map[string]string{"MAGPIE_TEST_KEY": "probe-key"})
	probe, found, err := service.ProbeProvider(context.Background(), "magpie-real")
	if err != nil || !found {
		t.Fatalf("ProbeProvider: found=%v err=%v", found, err)
	}
	if !probe.OK || probe.Status != modelcfg.ProbeStatusReady {
		t.Fatalf("probe = %+v, want ready", probe)
	}
	if probe.ModelCount != 365 || len(probe.Models) != 365 || len(probe.ModelDetails) != 365 {
		t.Fatalf("probe counts = %d/%d/%d, want 365", probe.ModelCount, len(probe.Models), len(probe.ModelDetails))
	}
	// models stays a plain sorted id array (the existing contract).
	for i := 1; i < len(probe.Models); i++ {
		if probe.Models[i-1] > probe.Models[i] {
			t.Fatalf("models is not sorted at %d: %q > %q", i, probe.Models[i-1], probe.Models[i])
		}
	}

	free := probeRow(t, probe, "group/free")
	if free.DisplayName != "free" {
		t.Fatalf("displayName = %q, want free (the gateway's label beside id group/free)", free.DisplayName)
	}
	if free.ContextWindow != 983040 || free.MaxOutputTokens != 65536 {
		t.Fatalf("limits = %d/%d, want 983040/65536", free.ContextWindow, free.MaxOutputTokens)
	}
	if !free.SupportsImage {
		t.Fatalf("group/free supportsImage = false; the object modalities {input:[text,image]} must be read")
	}
	if !free.SupportsTools {
		t.Fatalf("group/free supportsTools = false; tool_call:true must be read")
	}
	if !free.SupportsReasoning || strings.Join(free.ReasoningLevels, ",") != "high" {
		t.Fatalf("reasoning = %v/%v, want true/[high]", free.SupportsReasoning, free.ReasoningLevels)
	}
	if free.Source != modelcfg.ProbeSourceUpstream {
		t.Fatalf("source = %q, want upstream (the entry published every group)", free.Source)
	}

	// A model whose entry declares no modalities (7 in the fixture) never gains
	// a fabricated modality from its name.
	if row, ok := findProbeRow(probe, "moss/moss-speech"); ok && row.SupportsImage {
		t.Fatalf("moss/moss-speech declares no modalities; image must not be invented: %+v", row)
	}

	// The 294 entries that declare image input through the object form are
	// reported as image-capable — the regression the issue names.
	if got := countProbeRows(probe, func(row modelcfg.ProbeModel) bool { return row.SupportsImage }); got != 294 {
		t.Fatalf("image-capable rows = %d, want the fixture's 294", got)
	}
	if got := countProbeRows(probe, func(row modelcfg.ProbeModel) bool { return row.SupportsTools }); got != 365 {
		t.Fatalf("tool-capable rows = %d, want 365 (tool_call:true on every entry)", got)
	}
}

func findProbeRow(probe modelcfg.ProviderProbe, modelID string) (modelcfg.ProbeModel, bool) {
	for _, row := range probe.ModelDetails {
		if row.ModelID == modelID {
			return row, true
		}
	}
	return modelcfg.ProbeModel{}, false
}

func countProbeRows(probe modelcfg.ProviderProbe, accept func(modelcfg.ProbeModel) bool) int {
	count := 0
	for _, row := range probe.ModelDetails {
		if accept(row) {
			count++
		}
	}
	return count
}

// TestProviderProbeReportsLabelInsteadOfID: a modelIds entry that names a
// display name probes fine (the label resolves) but would execute nothing: the
// resolver matches by id. The probe MUST name the wire id on a field-path issue
// so the reader fixes the document before the first run (issue #82).
func TestProviderProbeReportsLabelInsteadOfID(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeProbeJSON(w, map[string]any{"data": []any{
			map[string]any{"id": "group/free", "display_name": "free", "context_window": 983040},
			map[string]any{"id": "group/paid", "display_name": "paid"},
		}})
	}))
	defer upstream.Close()

	// The document saved the label the account's docs name ("free"), plus one id
	// the upstream does not serve at all.
	document := map[string]any{
		"providers": []any{map[string]any{
			"id":       "gw",
			"api":      map[string]any{"type": "openai-chat-completions", "baseUrl": upstream.URL + "/v1"},
			"access":   map[string]any{"type": "api-key", "env": "GW_KEY"},
			"modelIds": []string{"free", "retired-model"},
		}},
	}
	raw, err := json.Marshal(document)
	if err != nil {
		t.Fatalf("marshal document: %v", err)
	}
	service := buildProbeService(t, string(raw), map[string]string{"GW_KEY": "probe-key"})
	probe, found, err := service.ProbeProvider(context.Background(), "gw")
	if err != nil || !found {
		t.Fatalf("ProbeProvider: found=%v err=%v", found, err)
	}
	if !probe.OK {
		t.Fatalf("the mismatch is a configuration defect, not a failed probe: %+v", probe)
	}
	if len(probe.Issues) != 2 {
		t.Fatalf("probe issues = %+v, want one per mismatched modelIds entry", probe.Issues)
	}
	byModel := map[string]string{}
	for _, issue := range probe.Issues {
		if issue.Field != "providers[gw].modelIds" {
			t.Fatalf("issue field = %q, want the provider's modelIds path", issue.Field)
		}
		byModel[issue.Message] = issue.Field
	}
	var labelIssue, missingIssue bool
	for message := range byModel {
		if strings.Contains(message, `"free"`) && strings.Contains(message, `"group/free"`) {
			labelIssue = true
		}
		if strings.Contains(message, `"retired-model"`) && strings.Contains(message, "not served") {
			missingIssue = true
		}
	}
	if !labelIssue || !missingIssue {
		t.Fatalf("issues = %+v, want a display-name→id hint and a not-served notice", probe.Issues)
	}
	// A correct document answers no such issue.
	correct := map[string]any{
		"providers": []any{map[string]any{
			"id":       "gw",
			"api":      map[string]any{"type": "openai-chat-completions", "baseUrl": upstream.URL + "/v1"},
			"access":   map[string]any{"type": "api-key", "env": "GW_KEY"},
			"modelIds": []string{"group/free"},
		}},
	}
	correctRaw, _ := json.Marshal(correct)
	clean, _, err := buildProbeService(t, string(correctRaw), map[string]string{"GW_KEY": "probe-key"}).
		ProbeProvider(context.Background(), "gw")
	if err != nil {
		t.Fatalf("ProbeProvider (correct document): %v", err)
	}
	if len(clean.Issues) != 0 {
		t.Fatalf("a correct document must not carry a mismatch issue: %+v", clean.Issues)
	}
	if clean.HasMore {
		t.Fatal("a single-page catalog must not be reported as paginated")
	}
}

// TestProviderProbeDoesNotCallAnUnseenIDNotServedOnAPaginatedAnswer: with
// `has_more:true` the probe saw one page, not the whole catalog. An id absent
// from that page may be served later, so the issue must say "not in the
// discovered page" instead of the stronger, false "not served".
func TestProviderProbeDoesNotCallAnUnseenIDNotServedOnAPaginatedAnswer(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeProbeJSON(w, map[string]any{
			"data":     []any{map[string]any{"id": "page-one-model"}},
			"has_more": true, "first_id": "page-one-model", "last_id": "page-one-model",
		})
	}))
	defer upstream.Close()

	document := map[string]any{
		"providers": []any{map[string]any{
			"id":       "gw",
			"api":      map[string]any{"type": "anthropic-messages", "baseUrl": upstream.URL},
			"access":   map[string]any{"type": "api-key", "env": "GW_KEY"},
			"modelIds": []string{"page-one-model", "second-page-model"},
		}},
	}
	raw, err := json.Marshal(document)
	if err != nil {
		t.Fatalf("marshal document: %v", err)
	}
	probe, found, err := buildProbeService(t, string(raw), map[string]string{"GW_KEY": "probe-key"}).
		ProbeProvider(context.Background(), "gw")
	if err != nil || !found {
		t.Fatalf("ProbeProvider: found=%v err=%v", found, err)
	}
	if !probe.OK || !probe.HasMore {
		t.Fatalf("probe = %+v, want ready with hasMore=true", probe)
	}
	if len(probe.Issues) != 1 {
		t.Fatalf("probe issues = %+v, want one for the unseen id", probe.Issues)
	}
	message := probe.Issues[0].Message
	if !strings.Contains(message, `"second-page-model"`) || !strings.Contains(message, "not in the discovered page") {
		t.Fatalf("message = %q, want the partial-page wording", message)
	}
	if strings.Contains(message, "not served") {
		t.Fatalf("message = %q, must not claim an unseen id is not served when has_more=true", message)
	}
}
