package harnessapi

// Provider custom logos are identity-image references (issues #145/#161): the
// settings write path must prove the blob is this tenant's complete raster
// upload before storing the document. The fixture mirrors a project logo / Bot
// avatar: the same store blob metadata and the same identityRasterMime
// vocabulary, and no write on refusal.

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/modelcfg"
)

func providerLogoDocument(logo any) map[string]any {
	provider := map[string]any{
		"id":       "acme",
		"name":     "Acme",
		"api":      map[string]any{"type": "openai-chat-completions", "baseUrl": "https://acme.test/v1"},
		"access":   map[string]any{"type": "api-key", "env": "ACME_KEY"},
		"modelIds": []any{"m1"},
	}
	if logo != nil {
		provider["logo"] = logo
	}
	return map[string]any{
		"schemaVersion": 1,
		"providers":     []any{provider},
		"selection":     map[string]any{"providerId": "acme", "modelId": "m1"},
	}
}

func TestProviderLogoRefusesForeignIncompleteSVGAndMalformed(t *testing.T) {
	_, st, tenant, _, _ := newWorkIATestAPI(t)
	ctx := context.Background()
	foreignTenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, foreignTenant, "foreign-"+foreignTenant.String()[:8]); err != nil || !created {
		t.Fatalf("create foreign tenant: created=%v err=%v", created, err)
	}

	settings := newFakeModelSettingsStore()
	runtime := &fakeSettingsRuntime{
		candidate: ModelCandidate{
			Selection:           modelcfg.Selection{ProviderID: "acme", ModelID: "m1"},
			ProvidersExecutable: 1,
			ModelsSelectable:    1,
		},
	}
	server := settingsServer(t, func(cfg *Config) {
		cfg.Identity = st
		cfg.ModelSettingsStore = settings
		cfg.ModelSettingsRuntime = runtime
	})
	client := server.Client()

	body := func(logo any) map[string]any { return providerLogoDocument(logo) }
	put := func(logo any) (int, map[string]any) {
		var out map[string]any
		code := doSettingsJSON(t, client, http.MethodPut, server.URL+"/v1/settings/models", tenant, body(logo), &out)
		return code, out
	}
	assertNoWrite := func(t *testing.T) {
		t.Helper()
		_, revision, _, found, err := settings.GetModelSettings(ctx, tenant)
		if err != nil {
			t.Fatalf("read stored settings: %v", err)
		}
		if found || revision != 0 {
			t.Fatalf("a refused logo wrote settings: found=%v revision=%d", found, revision)
		}
		if applied := runtime.appliedDocuments(); len(applied) != 0 {
			t.Fatalf("a refused logo reached ApplyModels: %s", applied)
		}
	}

	cases := []struct {
		name  string
		logo  any
		field string
	}{
		{
			name:  "foreign tenant upload",
			logo:  map[string]any{"fileId": completeTestBlob(t, st, foreignTenant, "image/png").String()},
			field: "providers[acme].logo.fileId",
		},
		{
			name:  "incomplete upload",
			logo:  map[string]any{"fileId": incompleteTestBlob(t, st, tenant, "image/png").String()},
			field: "providers[acme].logo.fileId",
		},
		{
			name:  "SVG is not an identity image",
			logo:  map[string]any{"fileId": completeTestBlob(t, st, tenant, "image/svg+xml").String()},
			field: "providers[acme].logo.fileId",
		},
		{
			name:  "unknown upload",
			logo:  map[string]any{"fileId": uuid.NewString()},
			field: "providers[acme].logo.fileId",
		},
		{
			name:  "malformed file id",
			logo:  map[string]any{"fileId": "not-a-uuid"},
			field: "providers[acme].logo.fileId",
		},
		{
			name:  "retired recipe shape",
			logo:  map[string]any{"text": "A"},
			field: "providers[acme].logo",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, out := put(tc.logo)
			if code != http.StatusBadRequest {
				t.Fatalf("PUT = %d, want 400 (body %v)", code, out)
			}
			raw, _ := json.Marshal(out)
			if !strings.Contains(string(raw), tc.field) {
				t.Fatalf("refusal does not name %s: %s", tc.field, raw)
			}
			assertNoWrite(t)
		})
	}

	// A complete PNG the tenant owns is accepted, persisted and applied.
	valid := completeTestBlob(t, st, tenant, "image/png")
	code, out := put(map[string]any{"fileId": valid.String()})
	if code != http.StatusOK {
		t.Fatalf("valid logo PUT = %d (body %v)", code, out)
	}
	stored, revision, _, found, err := settings.GetModelSettings(ctx, tenant)
	if err != nil || !found || revision != 1 {
		t.Fatalf("valid logo was not stored: found=%v revision=%d err=%v", found, revision, err)
	}
	if !strings.Contains(string(stored), valid.String()) {
		t.Fatalf("stored document lost the logo fileId: %s", stored)
	}
	if applied := runtime.appliedDocuments(); len(applied) != 1 {
		t.Fatalf("valid logo applied %d documents, want 1", len(applied))
	}
}
