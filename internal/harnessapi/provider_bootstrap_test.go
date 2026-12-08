package harnessapi

// Bootstrap gate for issue #55: a fresh deployment whose models document names
// no default selection must still be able to save a provider-only draft and
// probe it. These tests wire the *real* servicehost runtime (the one the
// production process uses) into the HTTP surface, so the 400 the UI saw is
// reproduced at the same composition: settings store + runtime validation +
// PUT /v1/settings/models + POST /v1/providers/{id}/test.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/agent"
	"github.com/jixoai/keel/internal/host"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/modelcfg"
	"github.com/jixoai/keel/internal/servicehost"
	"github.com/jixoai/keel/internal/store"
)

// runtimeSeams adapts the real servicehost runtime to the three harness seams
// the settings surface consumes (the same adapter cmd/keel wires).
type runtimeSeams struct{ rt *servicehost.Runtime }

func (s runtimeSeams) DeploymentModels() json.RawMessage { return s.rt.DeploymentModels() }

func (s runtimeSeams) RejectedModelsOverride() (int64, string, bool) {
	rejected, ok := s.rt.RejectedModelsOverride()
	if !ok {
		return 0, "", false
	}
	return rejected.Revision, rejected.Reason, true
}

func (s runtimeSeams) ValidateModelsDocument(document json.RawMessage) (ModelCandidate, []modelcfg.Issue, error) {
	candidate, issues, err := s.rt.ValidateModelsDocument(document)
	if err != nil || len(issues) > 0 {
		return ModelCandidate{}, issues, err
	}
	return ModelCandidate{
		Selection:           candidate.Selection,
		ProvidersExecutable: candidate.ProvidersExecutable,
		ModelsSelectable:    candidate.ModelsSelectable,
		ProviderIDs:         candidate.ProviderIDs,
	}, nil, nil
}

func (s runtimeSeams) ApplyModels(ctx context.Context, document json.RawMessage) error {
	_, err := s.rt.ApplyModels(ctx, document)
	return err
}

func (s runtimeSeams) ProviderViews() []modelcfg.ProviderView {
	if service := s.rt.Models(); service != nil {
		return service.ProviderViews()
	}
	return nil
}

func (s runtimeSeams) ModelViews() []modelcfg.ModelView {
	if service := s.rt.Models(); service != nil {
		return service.ModelViews()
	}
	return nil
}

func (s runtimeSeams) ResolutionIssues() []modelcfg.Issue {
	if service := s.rt.Models(); service != nil {
		return service.ResolutionIssues()
	}
	return nil
}

func (s runtimeSeams) DefaultSelection() modelcfg.Selection {
	if service := s.rt.Models(); service != nil {
		return service.DefaultSelection()
	}
	return modelcfg.Selection{}
}

func (s runtimeSeams) ProbeProvider(ctx context.Context, providerID string) (modelcfg.ProviderProbe, bool, error) {
	service := s.rt.Models()
	if service == nil {
		return modelcfg.ProviderProbe{}, false, nil
	}
	return service.ProbeProvider(ctx, providerID)
}

// runMirror is the run-row mirror seam; the worker only reads it for logs.
type runMirror struct{}

func (runMirror) GetRun(context.Context, uuid.UUID, uuid.UUID) (store.Run, error) {
	return store.Run{}, store.ErrNoRun
}

// bootBootstrapRuntime boots the production runtime over an in-memory kernel.
func bootBootstrapRuntime(t *testing.T, models json.RawMessage) *servicehost.Runtime {
	t.Helper()
	mem := kernel.NewMemStore()
	k := kernel.New(mem, kernel.Options{})
	rt, err := servicehost.Boot(context.Background(), servicehost.Config{
		Seams: servicehost.Seams{
			Committer: k, Reader: k, Leases: k, External: k, Runs: runMirror{}, Logger: testLogger(),
		},
		Tenant:    host.TenantConfig{Models: models},
		RuntimeID: "provider-bootstrap-test",
		LLM: servicehost.LLMOptions{LookupEnv: func(name string) (string, bool) {
			if name == "BOOTSTRAP_KEY" {
				return "bootstrap-test-key", true
			}
			return "", false
		}},
	})
	if err != nil {
		t.Fatalf("boot runtime: %v", err)
	}
	t.Cleanup(func() { rt.Close(context.Background()) })
	return rt
}

// fakeUpstream answers the provider probe's model-catalog GET.
func fakeUpstream(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"deepseek-v4.1-flash"},{"id":"claude-sonnet-5"}]}`))
	}))
	t.Cleanup(server.Close)
	return server
}

// TestProviderBootstrapWithoutDefaultSelection is the issue #55 acceptance
// path at the HTTP composition: a document with no default selection accepts a
// provider-only draft (200), the probe runs through the same runtime instead of
// being rejected by the models document gate, and an explicit run selection
// resolves against the applied document.
func TestProviderBootstrapWithoutDefaultSelection(t *testing.T) {
	upstream := fakeUpstream(t)
	tenant := uuid.New()
	deployment := map[string]any{
		"providers": []any{map[string]any{
			"id":       "bootstrap-local",
			"api":      map[string]any{"type": "openai-chat-completions", "baseUrl": upstream.URL + "/v1"},
			"access":   map[string]any{"type": "none"},
			"modelIds": []string{"deepseek-v4.1-flash"},
		}},
	}
	deploymentRaw, err := json.Marshal(deployment)
	if err != nil {
		t.Fatal(err)
	}
	rt := bootBootstrapRuntime(t, deploymentRaw)
	seams := runtimeSeams{rt: rt}
	settings := newFakeModelSettingsStore()
	server := settingsServer(t, func(cfg *Config) {
		cfg.ModelSettingsStore = settings
		cfg.ModelSettingsRuntime = seams
		cfg.ModelsLive = func() ModelCatalog { return seams }
		cfg.ProviderProber = seams
	})
	client := server.Client()

	// The fresh deployment names no default: the read reports the zero value.
	var read modelSettingsResponse
	if code := doSettingsJSON(t, client, http.MethodGet, server.URL+"/v1/settings/models", tenant, nil, &read); code != 200 {
		t.Fatalf("GET models = %d", code)
	}
	if read.Selection.ModelID != "" {
		t.Fatalf("fresh deployment selection = %+v, want none", read.Selection)
	}

	// The draft the UI writes before probing: the existing provider plus the
	// new one, and deliberately no selection (selectModel: []).
	candidate := map[string]any{
		"providers": []any{
			deployment["providers"].([]any)[0],
			map[string]any{
				"id":       "magpie-bootstrap",
				"name":     "Magpie",
				"api":      map[string]any{"type": "openai-chat-completions", "baseUrl": upstream.URL + "/v1"},
				"access":   map[string]any{"type": "api-key", "env": "BOOTSTRAP_KEY"},
				"modelIds": []string{"deepseek-v4.1-flash"},
			},
		},
	}
	var rawWrite json.RawMessage
	if code := doSettingsJSON(t, client, http.MethodPut, server.URL+"/v1/settings/models", tenant, candidate, &rawWrite); code != 200 {
		t.Fatalf("PUT bootstrap draft = %d body=%s; a fresh deployment must save a provider-only draft", code, rawWrite)
	}
	var written modelSettingsWriteResponse
	if err := json.Unmarshal(rawWrite, &written); err != nil {
		t.Fatalf("decode PUT response: %v body=%s", err, rawWrite)
	}
	if written.Selection.ModelID != "" || written.Selection.ProviderID != "" {
		t.Fatalf("bootstrap summary selection = %+v, want zero", written.Selection)
	}
	if written.Revision != 1 {
		t.Fatalf("bootstrap revision = %d, want 1", written.Revision)
	}

	// The probe now runs (a real upstream here): 200 with the live line-up.
	var probe modelcfg.ProviderProbe
	code := doSettingsJSON(t, client, http.MethodPost, server.URL+"/v1/providers/magpie-bootstrap/test", tenant, nil, &probe)
	if code != 200 {
		t.Fatalf("POST provider probe = %d (%+v), the models document gate must not reject it", code, probe)
	}
	if !probe.OK || probe.ProviderID != "magpie-bootstrap" || len(probe.Models) != 2 {
		t.Fatalf("probe = %+v, want the upstream line-up", probe)
	}
	// The probe's capability discovery travels with the line-up (issue #76):
	// one row per id, each labeled with where its facts came from. The fake
	// upstream publishes no capability fields, so a catalog-named id reads as
	// catalog facts and an id nobody knows reads as the conservative default.
	if len(probe.ModelDetails) != 2 {
		t.Fatalf("probe.modelDetails = %+v, want one row per model", probe.ModelDetails)
	}
	rows := map[string]modelcfg.ProbeModel{}
	for _, row := range probe.ModelDetails {
		rows[row.ModelID] = row
	}
	catalogRow := rows["deepseek-v4.1-flash"]
	if catalogRow.Source != modelcfg.ProbeSourceCatalog || catalogRow.ContextWindow != 128000 {
		t.Fatalf("catalog row = %+v, want the built-in facts", catalogRow)
	}
	unknownRow := rows["claude-sonnet-5"]
	if unknownRow.Source != modelcfg.ProbeSourceHeuristic {
		t.Fatalf("unknown row source = %q, want heuristic", unknownRow.Source)
	}
	if unknownRow.ContextWindow != modelcfg.HeuristicContextWindow ||
		unknownRow.MaxOutputTokens != modelcfg.HeuristicMaxOutputTokens ||
		unknownRow.SupportsReasoning || unknownRow.SupportsTools {
		t.Fatalf("unknown row = %+v, want the conservative default", unknownRow)
	}

	// Applying the draft did not invent a default, and a run that carries its
	// own selection resolves against the applied document.
	if got := rt.Models().DefaultSelection(); got.ModelID != "" {
		t.Fatalf("apply invented a default selection: %+v", got)
	}
	active, err := rt.Models().Resolve(context.Background(), kernel.Scope{}, json.RawMessage(
		`{"providerId":"magpie-bootstrap","modelId":"deepseek-v4.1-flash"}`))
	if err != nil {
		t.Fatalf("resolve explicit selection after bootstrap: %v", err)
	}
	if active.ProviderID != "magpie-bootstrap" || active.Model != "deepseek-v4.1-flash" {
		t.Fatalf("explicit selection resolved to %s/%s", active.ProviderID, active.Model)
	}
	if _, err := rt.Models().Resolve(context.Background(), kernel.Scope{}, nil); err == nil {
		t.Fatal("a run without a selection must still fail: the document names no default")
	}

	// The final save (the UI's selectModel path) still writes the default.
	final := map[string]any{
		"providers": candidate["providers"],
		"selection": map[string]any{"providerId": "magpie-bootstrap", "modelId": "deepseek-v4.1-flash"},
	}
	written = modelSettingsWriteResponse{}
	if code := doSettingsJSON(t, client, http.MethodPut, server.URL+"/v1/settings/models", tenant, final, &written); code != 200 {
		t.Fatalf("PUT final selection = %d (%+v)", code, written)
	}
	if written.Selection.ProviderID != "magpie-bootstrap" || written.Selection.ModelID != "deepseek-v4.1-flash" {
		t.Fatalf("final selection = %+v", written.Selection)
	}
}

var _ agent.RunMirror = runMirror{}

// TestProviderBootstrapStillRefusesClearingTheDefault is the other side of the
// bootstrap contract at the HTTP surface: once the serving document names a
// default, a candidate that drops it still answers 400 with selection.modelId.
func TestProviderBootstrapStillRefusesClearingTheDefault(t *testing.T) {
	upstream := fakeUpstream(t)
	tenant := uuid.New()
	deployment := `{
		"providers": [
			{"id": "bootstrap-local", "api": {"type": "openai-chat-completions", "baseUrl": "` + upstream.URL + `/v1"},
			 "access": {"type": "none"}, "modelIds": ["deepseek-v4.1-flash"]}
		],
		"selection": {"providerId": "bootstrap-local", "modelId": "deepseek-v4.1-flash"}
	}`
	rt := bootBootstrapRuntime(t, json.RawMessage(deployment))
	seams := runtimeSeams{rt: rt}
	server := settingsServer(t, func(cfg *Config) {
		cfg.ModelSettingsStore = newFakeModelSettingsStore()
		cfg.ModelSettingsRuntime = seams
		cfg.ModelsLive = func() ModelCatalog { return seams }
		cfg.ProviderProber = seams
	})

	// Same provider, no selection: this is the silent clear the write path
	// exists to refuse.
	candidate := map[string]any{
		"providers": []any{map[string]any{
			"id":       "bootstrap-local",
			"api":      map[string]any{"type": "openai-chat-completions", "baseUrl": upstream.URL + "/v1"},
			"access":   map[string]any{"type": "none"},
			"modelIds": []string{"deepseek-v4.1-flash"},
		}},
	}
	var refusal struct {
		Error  string           `json:"error"`
		Issues []modelcfg.Issue `json:"issues"`
	}
	if code := doSettingsJSON(t, server.Client(), http.MethodPut, server.URL+"/v1/settings/models", tenant, candidate, &refusal); code != http.StatusBadRequest {
		t.Fatalf("PUT clearing the default = %d (%+v), want 400", code, refusal)
	}
	if len(refusal.Issues) != 1 || refusal.Issues[0].Field != "selection.modelId" {
		t.Fatalf("refusal issues = %+v, want selection.modelId", refusal.Issues)
	}
	if got := rt.Models().DefaultSelection(); got.ProviderID != "bootstrap-local" || got.ModelID != "deepseek-v4.1-flash" {
		t.Fatalf("serving default after a refused clear = %+v", got)
	}
}
