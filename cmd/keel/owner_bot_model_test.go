package main

// Issue #714 regression: a fresh local-only install seeds the Owner Bot with the
// zero-config fake/fake placeholder. Configuring a provider through
// PUT /v1/settings/models must converge that seeded Bot onto the serving
// default model without a restart, the next run must resolve the real model,
// and a process restart must stay consistent. The boot reconcile guards
// (operator-managed, archived) still win, and a reset to a deployment document
// with no model leaves the seeded identity untouched.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/botteam"
	"github.com/jixoai/keel/internal/harnessapi"
	"github.com/jixoai/keel/internal/host"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/servicehost"
	"github.com/jixoai/keel/internal/store"
)

// ownerBotModelUpstream is a minimal chat-completions vendor that records the
// model id it was asked for and answers one SSE turn.
type ownerBotModelUpstream struct {
	server *httptest.Server
	mu     sync.Mutex
	models []string
}

func newOwnerBotModelUpstream(t *testing.T) *ownerBotModelUpstream {
	t.Helper()
	upstream := &ownerBotModelUpstream{}
	upstream.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			Model string `json:"model"`
		}
		_ = json.Unmarshal(raw, &body)
		upstream.mu.Lock()
		upstream.models = append(upstream.models, body.Model)
		upstream.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, ownerBotOpenAISSEBody("seen"))
	}))
	t.Cleanup(upstream.server.Close)
	return upstream
}

func (u *ownerBotModelUpstream) seenModels() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]string(nil), u.models...)
}

func ownerBotOpenAISSEBody(text string) string {
	return "data: {\"id\":\"c1\",\"choices\":[{\"delta\":{\"content\":\"" + text + "\"}}]}\n\n" +
		"data: {\"id\":\"c1\",\"choices\":[{\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1}}\n\n" +
		"data: [DONE]\n\n"
}

// ownerBotModelTestEnv assembles the production pieces over one SQLite store:
// the seeded local-only Owner Bot, a real servicehost runtime, and the real
// harnessapi settings write path.
type ownerBotModelTestEnv struct {
	st       *store.Store
	tenant   uuid.UUID
	admin    store.AccountRecord
	kernel   *kernel.Kernel
	mem      *kernel.MemStore
	runtime  *servicehost.Runtime
	settings *httptest.Server
	upstream *ownerBotModelUpstream
}

func newOwnerBotModelTestEnv(t *testing.T, deploymentDoc json.RawMessage) *ownerBotModelTestEnv {
	t.Helper()
	ctx := context.Background()
	st := testStore(t)
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "owner-model-"+tenant.String()[:8]); err != nil {
		t.Fatal(err)
	}
	cleanupAuthTenant(t, st, tenant)
	if err := accesswire.EnsureBuiltinGroups(ctx, st, tenant); err != nil {
		t.Fatal(err)
	}
	admin := ownerTestAdmin(t, st, tenant)
	// Fresh local-only install: no deployment model, the seed uses fake/fake.
	seedOwnerBotForBoot(ctx, st, tenant, admin.ID, nil, nil, nil, true)
	upstream := newOwnerBotModelUpstream(t)
	env := &ownerBotModelTestEnv{st: st, tenant: tenant, admin: admin, upstream: upstream}
	env.bootRuntime(t, deploymentDoc)
	env.startSettings(t)
	return env
}

// bootOwnerBotModelRuntime boots a servicehost runtime whose credential lookup
// resolves the test provider's env key and whose bindings read the SQLite store.
func bootOwnerBotModelRuntime(t *testing.T, st *store.Store, tenant uuid.UUID, models json.RawMessage) (*servicehost.Runtime, *kernel.MemStore, *kernel.Kernel) {
	t.Helper()
	mem := kernel.NewMemStore()
	k := kernel.New(mem, kernel.Options{})
	rt, err := servicehost.Boot(context.Background(), servicehost.Config{
		Seams: servicehost.Seams{
			Committer: k, Reader: k, Leases: k, External: k, Runs: st, Logger: discardLogger(),
		},
		Tenant:    host.TenantConfig{Models: models},
		RuntimeID: "owner-bot-model-test",
		LLM: servicehost.LLMOptions{
			LookupEnv: func(name string) (string, bool) {
				if name == "AIWEB_KEY" {
					return "aiweb-test-key", true
				}
				return "", false
			},
		},
		Bindings: servicehost.BindingsOptions{Reader: st, TenantID: tenant},
	})
	if err != nil {
		t.Fatalf("boot servicehost runtime: %v", err)
	}
	t.Cleanup(func() { _ = rt.Close(context.Background()) })
	return rt, mem, k
}

func (e *ownerBotModelTestEnv) bootRuntime(t *testing.T, models json.RawMessage) {
	t.Helper()
	e.runtime, e.mem, e.kernel = bootOwnerBotModelRuntime(t, e.st, e.tenant, models)
}

func (e *ownerBotModelTestEnv) startSettings(t *testing.T) {
	t.Helper()
	if e.settings != nil {
		e.settings.Close()
	}
	rt := e.runtime
	modelSeam := modelRuntimeSeam{rt: rt}
	api := harnessapi.New(harnessapi.Config{
		ModelsLive: func() harnessapi.ModelCatalog {
			if rt.Models() == nil {
				return nil
			}
			return modelSeam
		},
		ModelSettingsStore:   e.st,
		ModelSettingsRuntime: modelSeam,
		ModelSettingsApplied: func(ctx context.Context, tenantID uuid.UUID) {
			ownerBotModelSettingsApplied(ctx, e.st, rt, tenantID, e.admin.ID, true, discardLogger())
		},
		Logger: discardLogger(),
	})
	e.settings = httptest.NewServer(api)
	t.Cleanup(e.settings.Close)
}

func (e *ownerBotModelTestEnv) do(t *testing.T, method, path string, body any) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, e.settings.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Tenant-ID", e.tenant.String())
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := e.settings.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	payload, _ := io.ReadAll(res.Body)
	return res.StatusCode, payload
}

func (e *ownerBotModelTestEnv) ownerBotModel(t *testing.T) botteam.ModelRef {
	t.Helper()
	bot, err := e.st.GetBot(context.Background(), e.tenant, ownerBotID)
	if err != nil {
		t.Fatalf("read owner bot: %v", err)
	}
	var model botteam.ModelRef
	if err := json.Unmarshal(bot.DefaultModel, &model); err != nil {
		t.Fatalf("decode owner bot model %s: %v", bot.DefaultModel, err)
	}
	return model
}

// runOwnerBotTurn commits one user input into a session owned by the Owner Bot
// and runs one attempt through the given runtime's runner.
func (e *ownerBotModelTestEnv) runOwnerBotTurn(t *testing.T, requestID string) error {
	t.Helper()
	ctx := context.Background()
	session := uuid.New()
	if err := e.st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: e.tenant, SessionID: session, BotID: ownerBotID,
		AccountID: ownerBotAccountID(e.tenant), CreatedByAccountID: e.admin.ID,
	}); err != nil {
		t.Fatalf("create owned session: %v", err)
	}
	e.mem.CreateSession(e.tenant, session)
	payload, _ := json.Marshal(map[string]any{"text": "hello", "requestId": requestID})
	if _, err := e.kernel.Commit(ctx, kernel.CommitRequest{
		Scope:      kernel.Scope{TenantID: e.tenant, SessionID: session},
		Kind:       kernel.KindUserMessage,
		RequestID:  requestID,
		Payload:    payload,
		NativeEdge: true,
	}); err != nil {
		t.Fatalf("commit input: %v", err)
	}
	lease, err := e.kernel.ClaimScope(ctx, kernel.Scope{TenantID: e.tenant, SessionID: session}, "owner-bot-model-test", time.Minute)
	if err != nil {
		t.Fatalf("claim scope: %v", err)
	}
	bound, err := e.runtime.Binding().Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire runtime binding: %v", err)
	}
	defer bound.Release(ctx)
	result, runErr := bound.Runner().RunAttempt(ctx, lease)
	if finishErr := e.kernel.Finish(ctx, kernel.FinishRequest{Lease: lease, Cursor: result.Cursor, Err: runErr, MaxAttempts: 3}); finishErr != nil {
		t.Fatalf("finish run: %v", finishErr)
	}
	return runErr
}

func ownerBotAiwewDocument(upstreamURL string) map[string]any {
	return map[string]any{
		"providers": []any{map[string]any{
			"id":       "aiweb",
			"api":      map[string]any{"type": "openai-chat-completions", "baseUrl": upstreamURL},
			"access":   map[string]any{"type": "api-key", "env": "AIWEB_KEY"},
			"modelIds": []string{"group/deepseek-v4.1-flash-1214"},
		}},
		"selection": map[string]any{"providerId": "aiweb", "modelId": "group/deepseek-v4.1-flash-1214"},
	}
}

func TestOwnerBotModelConvergesOnSettingsWriteWithoutRestart(t *testing.T) {
	ctx := context.Background()
	env := newOwnerBotModelTestEnv(t, nil)

	if got := env.ownerBotModel(t); !got.IsPlaceholder() {
		t.Fatalf("seeded owner bot model = %+v, want the fake/fake placeholder", got)
	}

	// The settings write applies the aiweb document and converges the seeded
	// Owner Bot synchronously, before the response is returned.
	code, payload := env.do(t, http.MethodPut, "/v1/settings/models", ownerBotAiwewDocument(env.upstream.server.URL))
	if code != http.StatusOK {
		t.Fatalf("PUT /v1/settings/models = %d %s", code, payload)
	}
	want := botteam.ModelRef{ProviderID: "aiweb", ModelID: "group/deepseek-v4.1-flash-1214"}
	if got := env.ownerBotModel(t); got != want {
		t.Fatalf("owner bot model after PUT = %+v, want %+v (no restart)", got, want)
	}

	// No restart: the very next run resolves the real model and reaches the
	// vendor with that model id.
	if err := env.runOwnerBotTurn(t, "req-no-restart"); err != nil {
		t.Fatalf("run after settings write: %v", err)
	}
	models := env.upstream.seenModels()
	if len(models) != 1 || models[0] != want.ModelID {
		t.Fatalf("vendor models = %v, want [%s]", models, want.ModelID)
	}

	// Restart consistency: a new process booted on the stored override serves
	// the same model, the Owner Bot row is unchanged, and another run resolves
	// it too.
	stored, revision, _, found, err := env.st.GetModelSettings(ctx, env.tenant)
	if err != nil || !found || revision != 1 {
		t.Fatalf("stored override = found:%v revision:%d err:%v", found, revision, err)
	}
	env.bootRuntime(t, stored)
	if got := env.ownerBotModel(t); got != want {
		t.Fatalf("owner bot model after restart = %+v, want %+v", got, want)
	}
	if err := env.runOwnerBotTurn(t, "req-after-restart"); err != nil {
		t.Fatalf("run after restart: %v", err)
	}
	models = env.upstream.seenModels()
	if len(models) != 2 || models[1] != want.ModelID {
		t.Fatalf("vendor models after restart = %v, want the real model twice", models)
	}

	// Reset to the model-less deployment document: ApplyModels(nil) serves no
	// model, so the convergence is a no-op and the seeded Owner Bot's real
	// model is not damaged back to the placeholder.
	var reset struct {
		Revision int64  `json:"revision"`
		Source   string `json:"source"`
	}
	if code, payload := env.do(t, http.MethodDelete, "/v1/settings/models?expectedRevision=1", nil); code != http.StatusOK {
		t.Fatalf("DELETE /v1/settings/models = %d %s", code, payload)
	} else if err := json.Unmarshal(payload, &reset); err != nil || reset.Revision != 2 || reset.Source != "deployment" {
		t.Fatalf("reset response = %s (%v)", payload, err)
	}
	if got := env.ownerBotModel(t); got != want {
		t.Fatalf("owner bot model after model-less reset = %+v, want %+v untouched", got, want)
	}
}

// TestOwnerBotModelConvergePreservesGuards pins the boot reconcile guards on the
// settings-write path: an operator-managed owner Bot, an archived seeded Owner
// Bot and a Bot with a complete operator-chosen model are never rewritten.
func TestOwnerBotModelConvergePreservesGuards(t *testing.T) {
	ctx := context.Background()
	upstream := newOwnerBotModelUpstream(t)
	_ = upstream
	serving := json.RawMessage(`{
	  "providers": [{"id": "aiweb", "api": {"type": "openai-chat-completions", "baseUrl": "https://aiweb.example.invalid/v1"},
	                 "access": {"type": "api-key", "env": "AIWEB_KEY"}, "modelIds": ["m-aiweb"]}],
	  "selection": {"providerId": "aiweb", "modelId": "m-aiweb"}
	}`)

	newStoreTenant := func(t *testing.T, prefix string) (*store.Store, uuid.UUID, store.AccountRecord) {
		t.Helper()
		st := testStore(t)
		tenant := uuid.New()
		if err := st.CreateTenant(ctx, tenant, prefix+"-"+tenant.String()[:8]); err != nil {
			t.Fatal(err)
		}
		cleanupAuthTenant(t, st, tenant)
		if err := accesswire.EnsureBuiltinGroups(ctx, st, tenant); err != nil {
			t.Fatal(err)
		}
		return st, tenant, ownerTestAdmin(t, st, tenant)
	}
	readModel := func(t *testing.T, st *store.Store, tenant uuid.UUID) botteam.ModelRef {
		t.Helper()
		bot, err := st.GetBot(ctx, tenant, ownerBotID)
		if err != nil {
			t.Fatal(err)
		}
		var model botteam.ModelRef
		if err := json.Unmarshal(bot.DefaultModel, &model); err != nil {
			t.Fatalf("decode owner bot model: %v", err)
		}
		return model
	}

	t.Run("operator-managed owner is untouched", func(t *testing.T) {
		st, tenant, admin := newStoreTenant(t, "owner-model-op")
		role, err := st.CreateRole(ctx, store.RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "Custom"})
		if err != nil {
			t.Fatal(err)
		}
		profile, err := st.CreateProfile(ctx, store.ProfileRecord{
			TenantID: tenant, ID: uuid.New(), AccountID: admin.ID, RoleID: role.ID,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.CreateBotWithOwner(ctx, store.BotRecord{
			TenantID: tenant, ID: ownerBotID, Name: "Operator-owned bot",
			ProfileID: profile.ID, ModelKind: "text",
			DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
			Harness:      json.RawMessage(`{"tools":[]}`),
		}, admin.ID, admin.ID); err != nil {
			t.Fatal(err)
		}
		rt, _, _ := bootOwnerBotModelRuntime(t, st, tenant, serving)
		ownerBotModelSettingsApplied(ctx, st, rt, tenant, admin.ID, true, discardLogger())
		if got := readModel(t, st, tenant); !got.IsPlaceholder() {
			t.Fatalf("operator-managed owner model = %+v, want placeholder preserved", got)
		}
	})

	t.Run("archived seeded owner is untouched", func(t *testing.T) {
		st, tenant, admin := newStoreTenant(t, "owner-model-arch")
		seedOwnerBotForBoot(ctx, st, tenant, admin.ID, nil, nil, nil, true)
		if err := st.ArchiveBot(ctx, tenant, ownerBotID); err != nil {
			t.Fatal(err)
		}
		rt, _, _ := bootOwnerBotModelRuntime(t, st, tenant, serving)
		ownerBotModelSettingsApplied(ctx, st, rt, tenant, admin.ID, true, discardLogger())
		if got := readModel(t, st, tenant); !got.IsPlaceholder() {
			t.Fatalf("archived seeded owner model = %+v, want placeholder preserved", got)
		}
	})

	t.Run("complete custom model is preserved", func(t *testing.T) {
		st, tenant, admin := newStoreTenant(t, "owner-model-custom")
		custom := botteam.ModelRef{ProviderID: "chosen", ModelID: "chosen-model"}
		seedOwnerBotForBoot(ctx, st, tenant, admin.ID, nil, nil, nil, true)
		bot, err := st.GetBot(ctx, tenant, ownerBotID)
		if err != nil {
			t.Fatal(err)
		}
		encoded, _ := json.Marshal(custom)
		bot.DefaultModel = encoded
		if _, err := st.UpdateBot(ctx, bot, false); err != nil {
			t.Fatal(err)
		}
		rt, _, _ := bootOwnerBotModelRuntime(t, st, tenant, serving)
		ownerBotModelSettingsApplied(ctx, st, rt, tenant, admin.ID, true, discardLogger())
		if got := readModel(t, st, tenant); got != custom {
			t.Fatalf("custom owner model = %+v, want %+v preserved", got, custom)
		}
	})

	t.Run("settings write failure does not touch owner", func(t *testing.T) {
		st, tenant, admin := newStoreTenant(t, "owner-model-fail")
		seedOwnerBotForBoot(ctx, st, tenant, admin.ID, nil, nil, nil, true)
		rt, _, _ := bootOwnerBotModelRuntime(t, st, tenant, nil)
		ownerBotModelSettingsApplied(ctx, st, rt, tenant, admin.ID, true, discardLogger())
		if got := readModel(t, st, tenant); !got.IsPlaceholder() {
			t.Fatalf("model-less runtime changed the placeholder: %+v", got)
		}
	})
}

// TestOwnerBotModelConvergeUsesServingDefaultWhenResetRestoresOne pins the
// reset half with a deployment document: after DELETE the deployment document
// is serving again, and a seeded placeholder converges to that default.
func TestOwnerBotModelConvergeUsesServingDefaultWhenResetRestoresOne(t *testing.T) {
	ctx := context.Background()
	st := testStore(t)
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "owner-model-reset-"+tenant.String()[:8]); err != nil {
		t.Fatal(err)
	}
	cleanupAuthTenant(t, st, tenant)
	if err := accesswire.EnsureBuiltinGroups(ctx, st, tenant); err != nil {
		t.Fatal(err)
	}
	admin := ownerTestAdmin(t, st, tenant)
	seedOwnerBotForBoot(ctx, st, tenant, admin.ID, nil, nil, nil, true)
	deployment := json.RawMessage(`{
	  "providers": [{"id": "depgw", "api": {"type": "openai-chat-completions", "baseUrl": "https://dep.example.invalid/v1"},
	                 "access": {"type": "api-key", "env": "AIWEB_KEY"}, "modelIds": ["dep-model"]}],
	  "selection": {"providerId": "depgw", "modelId": "dep-model"}
	}`)
	rt, _, _ := bootOwnerBotModelRuntime(t, st, tenant, deployment)
	ownerBotModelSettingsApplied(ctx, st, rt, tenant, admin.ID, true, discardLogger())
	want := botteam.ModelRef{ProviderID: "depgw", ModelID: "dep-model"}
	bot, err := st.GetBot(ctx, tenant, ownerBotID)
	if err != nil {
		t.Fatal(err)
	}
	var stored botteam.ModelRef
	if err := json.Unmarshal(bot.DefaultModel, &stored); err != nil || stored != want {
		t.Fatalf("converged after reset serving a deployment default = %+v (%v), want %+v", stored, err, want)
	}
}
