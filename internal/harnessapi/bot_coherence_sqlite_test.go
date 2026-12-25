package harnessapi

// HTTP-path tool/permission coherence (change keel-bot-grant-coherence, T6).
// The rule is shared with the owner tool: a Bot that declares tools it cannot
// invoke is refused at the save edge, not silently persisted.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/botteam"
	"github.com/jixoai/keel/internal/store"
)

func newSQLiteIdentityAPI(t *testing.T) (*Server, *store.Store, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "coherence.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "coherence-"+tenant.String()[:8]); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	actor, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "actor-" + tenant.String()[:8],
		DisplayName: "Actor", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	fa := &fakeAccess{principal: access.Principal{
		TenantID: tenant, AccountID: actor.ID,
	}}
	api := New(Config{Identity: st, Access: fa, Logger: testLogger()})
	return api, st, tenant
}

func TestBotCreateRefusesIncoherentHarness(t *testing.T) {
	api, st, tenant := newSQLiteIdentityAPI(t)
	ctx := context.Background()

	// Declared tools with no permission coverage is refused with the same code
	// the domain layer uses, and no Bot row is written.
	recorder := postBot(t, api, tenant, map[string]any{
		"botId": "incoherent-1", "name": "Incoherent", "modelKind": "text",
		"defaultModel": map[string]any{"providerId": "fake", "modelId": "fake"},
		"harness": map[string]any{
			"tools":   []string{"read", "write", "bash"},
			"context": map[string]any{"permissions": []string{}},
		},
		"account": map[string]any{"username": "incoherent-" + tenant.String()[:8], "displayName": "Incoherent"},
		"persona": map[string]any{"name": "Incoherent", "instruction": "Be precise."},
	})
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body=%s, want 400", recorder.Code, recorder.Body.String())
	}
	var payload struct {
		Fields []botteamField `json:"fields"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode body: %v (%s)", err, recorder.Body.String())
	}
	if len(payload.Fields) == 0 || payload.Fields[0].Code != "incoherent_harness" {
		t.Fatalf("fields = %+v body=%s", payload.Fields, recorder.Body.String())
	}
	if _, err := st.GetBot(ctx, tenant, "incoherent-1"); err == nil {
		t.Fatal("an incoherent bot was persisted")
	}
}

func TestBotCreateAcceptsCoherentHarness(t *testing.T) {
	api, st, tenant := newSQLiteIdentityAPI(t)
	ctx := context.Background()

	recorder := postBot(t, api, tenant, map[string]any{
		"botId": "coherent-1", "name": "Coherent", "modelKind": "text",
		"defaultModel": map[string]any{"providerId": "fake", "modelId": "fake"},
		"harness": map[string]any{
			"tools":   []string{"read", "write"},
			"context": map[string]any{"permissions": []string{"file.read", "file.write"}},
		},
		"account": map[string]any{"username": "coherent-" + tenant.String()[:8], "displayName": "Coherent"},
		"persona": map[string]any{"name": "Coherent", "instruction": "Be precise."},
	})
	if recorder.Code != http.StatusCreated {
		t.Fatalf("status = %d body=%s, want 201", recorder.Code, recorder.Body.String())
	}
	if _, err := st.GetBot(ctx, tenant, "coherent-1"); err != nil {
		t.Fatalf("coherent bot missing: %v", err)
	}
}

// botteamField mirrors the wire FieldError without importing the domain type's
// JSON tags twice.
type botteamField struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// TestBotPatchRefusesIncoherentHarness pins the repair edge: PATCH validates the
// merged document with the same rule, and a refused write leaves the stored
// Harness untouched.
func TestBotPatchRefusesIncoherentHarness(t *testing.T) {
	api, st, tenant := newSQLiteIdentityAPI(t)
	ctx := context.Background()

	created := postBot(t, api, tenant, map[string]any{
		"botId": "patch-coherent", "name": "Patch Coherent", "modelKind": "text",
		"defaultModel": map[string]any{"providerId": "fake", "modelId": "fake"},
		"harness": map[string]any{
			"tools":   []string{"read"},
			"context": map[string]any{"permissions": []string{"file.read"}},
		},
		"account": map[string]any{"username": "patch-" + tenant.String()[:8], "displayName": "Patch Coherent"},
		"persona": map[string]any{"name": "Patch Coherent", "instruction": "Be precise."},
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", created.Code, created.Body.String())
	}

	recorder := patchBot(t, api, tenant, "patch-coherent", map[string]any{
		"harness": map[string]any{
			"tools":   []string{"read", "write"},
			"context": map[string]any{"permissions": []string{"file.read"}},
		},
	})
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("PATCH status = %d body=%s, want 400", recorder.Code, recorder.Body.String())
	}
	var payload struct {
		Fields []botteamField `json:"fields"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode body: %v (%s)", err, recorder.Body.String())
	}
	if len(payload.Fields) == 0 || payload.Fields[0].Code != "incoherent_harness" {
		t.Fatalf("fields = %+v body=%s", payload.Fields, recorder.Body.String())
	}
	stored, err := st.GetBot(ctx, tenant, "patch-coherent")
	if err != nil {
		t.Fatal(err)
	}
	var harness botteam.Harness
	if err := json.Unmarshal(stored.Harness, &harness); err != nil {
		t.Fatal(err)
	}
	if len(harness.Tools) != 1 || harness.Tools[0] != "read" {
		t.Fatalf("stored tools = %v, want the refused PATCH not applied", harness.Tools)
	}
}

func patchBot(t *testing.T, api *Server, tenant uuid.UUID, botID string, body any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPatch, "/v1/bots/"+botID, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", tenant.String())
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	return rec
}
