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
	"slices"
	"sync"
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

// recordingRuntime keeps the last candidate the settings write path validated
// (issue #62). ProviderIDs is the fact the write path's removal protection
// consumes; a test can then assert the PUT actually saw the provider instead of
// re-deriving it from a second validation pass.
type recordingRuntime struct {
	runtimeSeams
	mu   sync.Mutex
	last ModelCandidate
}

func (r *recordingRuntime) ValidateModelsDocument(document json.RawMessage) (ModelCandidate, []modelcfg.Issue, error) {
	candidate, issues, err := r.runtimeSeams.ValidateModelsDocument(document)
	if err == nil && len(issues) == 0 {
		r.mu.Lock()
		r.last = candidate
		r.mu.Unlock()
	}
	return candidate, issues, err
}

func (r *recordingRuntime) lastCandidate() ModelCandidate {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.last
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
	recorder := &recordingRuntime{runtimeSeams: seams}
	settings := newFakeModelSettingsStore()
	server := settingsServer(t, func(cfg *Config) {
		cfg.ModelSettingsStore = settings
		cfg.ModelSettingsRuntime = recorder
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
	// The candidate the write path validated names the provider the document
	// resolves to: the removal protection reads this list, so it must not be
	// empty while the document declares and serves magpie-bootstrap.
	if last := recorder.lastCandidate(); !slices.Contains(last.ProviderIDs, "magpie-bootstrap") {
		t.Fatalf("final PUT candidate provider ids = %v, want magpie-bootstrap", last.ProviderIDs)
	}
	// The catalog the same runtime serves agrees with that candidate.
	var providers providersResponse
	if code := doSettingsJSON(t, client, http.MethodGet, server.URL+"/v1/providers", tenant, nil, &providers); code != 200 {
		t.Fatalf("GET /v1/providers after the final PUT = %d", code)
	}
	ids := make([]string, 0, len(providers.Providers))
	for _, view := range providers.Providers {
		ids = append(ids, view.ProviderID)
	}
	if !slices.Contains(ids, "bootstrap-local") || !slices.Contains(ids, "magpie-bootstrap") {
		t.Fatalf("providers after the final PUT = %v, want both declared providers", ids)
	}
}

var _ agent.RunMirror = runMirror{}

// TestProviderBootstrapActivatesTheLiveCatalog is the wiring half of the boot
// contract (issue #62): a deployment with no models document answers 501 on the
// registry endpoints, and the provider-only draft save makes the SAME runtime
// serve them 200 — no restart and no re-boot. The write's own candidate names
// the provider, so the deletion-protection fact and the live catalog agree.
func TestProviderBootstrapActivatesTheLiveCatalog(t *testing.T) {
	upstream := fakeUpstream(t)
	tenant := uuid.New()
	// A fresh deployment: no models document at all (the E2E home's shape).
	rt := bootBootstrapRuntime(t, nil)
	seams := runtimeSeams{rt: rt}
	recorder := &recordingRuntime{runtimeSeams: seams}
	server := settingsServer(t, func(cfg *Config) {
		cfg.ModelSettingsStore = newFakeModelSettingsStore()
		cfg.ModelSettingsRuntime = recorder
		// The production wiring (cmd/keel): read the catalog off the current
		// generation per request; a generation without provider configuration
		// keeps answering 501.
		cfg.ModelsLive = func() ModelCatalog {
			if rt.Models() == nil {
				return nil
			}
			return seams
		}
		cfg.ProviderProber = seams
	})
	client := server.Client()

	// Before the write this process has no provider vocabulary.
	for _, path := range []string{"/v1/providers", "/v1/models"} {
		var body map[string]any
		if code := doSettingsJSON(t, client, http.MethodGet, server.URL+path, tenant, nil, &body); code != http.StatusNotImplemented {
			t.Fatalf("GET %s before bootstrap = %d %v, want 501", path, code, body)
		}
	}

	draft := map[string]any{"providers": []any{map[string]any{
		"id":       "magpie",
		"name":     "Magpie",
		"api":      map[string]any{"type": "openai-chat-completions", "baseUrl": upstream.URL + "/v1"},
		"access":   map[string]any{"type": "api-key", "env": "BOOTSTRAP_KEY"},
		"modelIds": []string{"deepseek-v4.1-flash"},
	}}}
	var written modelSettingsWriteResponse
	if code := doSettingsJSON(t, client, http.MethodPut, server.URL+"/v1/settings/models", tenant, draft, &written); code != 200 {
		t.Fatalf("PUT bootstrap draft = %d (%+v)", code, written)
	}
	if written.Selection.ModelID != "" {
		t.Fatalf("bootstrap summary invented a default: %+v", written.Selection)
	}
	if last := recorder.lastCandidate(); !slices.Contains(last.ProviderIDs, "magpie") {
		t.Fatalf("bootstrap candidate provider ids = %v, want magpie", last.ProviderIDs)
	}
	// The same runtime now carries the model service the write installed.
	if rt.Models() == nil {
		t.Fatal("the applied draft did not install a model service on the same runtime")
	}

	for _, path := range []string{"/v1/providers", "/v1/models"} {
		var raw json.RawMessage
		if code := doSettingsJSON(t, client, http.MethodGet, server.URL+path, tenant, nil, &raw); code != 200 {
			t.Fatalf("GET %s after bootstrap = %d %s, want 200 on the same runtime", path, code, raw)
		}
		if !json.Valid(raw) {
			t.Fatalf("GET %s body is not JSON: %s", path, raw)
		}
	}
	var providers providersResponse
	if code := doSettingsJSON(t, client, http.MethodGet, server.URL+"/v1/providers", tenant, nil, &providers); code != 200 {
		t.Fatalf("GET /v1/providers after bootstrap = %d", code)
	}
	// The builtin catalog still ships its own providers; the write made the
	// document's provider visible alongside them on the same generation.
	found := false
	for _, view := range providers.Providers {
		if view.ProviderID == "magpie" {
			found = true
		}
	}
	if !found {
		t.Fatalf("providers after bootstrap = %+v, want magpie", providers.Providers)
	}
	var models modelsResponse
	if code := doSettingsJSON(t, client, http.MethodGet, server.URL+"/v1/models", tenant, nil, &models); code != 200 {
		t.Fatalf("GET /v1/models after bootstrap = %d", code)
	}
	found = false
	for _, view := range models.Models {
		if view.ProviderID == "magpie" && view.ModelID == "deepseek-v4.1-flash" {
			found = true
		}
	}
	if !found {
		t.Fatalf("models after bootstrap = %+v, want magpie/deepseek-v4.1-flash", models.Models)
	}
}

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
