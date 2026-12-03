package harnessapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/pluginaction"
	"github.com/jixoai/keel/internal/pluginassembly"
)

type fakePluginActionService struct {
	tenantID   uuid.UUID
	tasks      map[uuid.UUID]pluginaction.Task
	enqueueErr error
	resolveErr error
}

func (f *fakePluginActionService) TenantID() uuid.UUID { return f.tenantID }

func (f *fakePluginActionService) Enqueue(_ context.Context, req pluginaction.EnqueueRequest) (pluginaction.Task, bool, error) {
	if f.enqueueErr != nil {
		return pluginaction.Task{}, false, f.enqueueErr
	}
	for _, task := range f.tasks {
		if task.PluginID == req.PluginID && task.IdempotencyKey == req.IdempotencyKey {
			return task, false, nil
		}
	}
	payload, fingerprint, err := pluginaction.CanonicalPayload(req.Payload)
	if err != nil {
		return pluginaction.Task{}, false, err
	}
	task := pluginaction.Task{
		ID: uuid.New(), TenantID: f.tenantID, PluginID: req.PluginID, Method: req.Method,
		Capability: req.Capability, IdempotencyKey: req.IdempotencyKey, Payload: payload,
		PayloadSHA256: fingerprint, RetrySafe: req.RetrySafe, State: pluginaction.StatePending,
	}
	f.tasks[task.ID] = task
	return task, true, nil
}

func (f *fakePluginActionService) Status(_ context.Context, taskID uuid.UUID) (pluginaction.Task, error) {
	task, ok := f.tasks[taskID]
	if !ok {
		return pluginaction.Task{}, pluginaction.ErrTaskNotFound
	}
	return task, nil
}

func (f *fakePluginActionService) Resolve(_ context.Context, taskID uuid.UUID) (pluginaction.Task, error) {
	if f.resolveErr != nil {
		return f.tasks[taskID], f.resolveErr
	}
	task, ok := f.tasks[taskID]
	if !ok {
		return pluginaction.Task{}, pluginaction.ErrTaskNotFound
	}
	task.State = pluginaction.StateSucceeded
	f.tasks[taskID] = task
	return task, nil
}

func TestPluginActionRoutes(t *testing.T) {
	tenant := uuid.New()
	service := &fakePluginActionService{tenantID: tenant, tasks: map[uuid.UUID]pluginaction.Task{}}
	server := httptest.NewServer(New(Config{
		PluginActions: service,
		StaticPlugins: func() []pluginassembly.Status {
			return []pluginassembly.Status{{
				ID: "test.echo", Version: "1.0.0", State: "ready", Ready: true,
				Capabilities: []string{"echo"},
			}}
		},
		Plugins: harnessext.NewRuntime(harnessext.RuntimeOptions{Logger: testLogger()}),
		Logger:  testLogger(),
	}))
	defer server.Close()
	client := server.Client()

	var created map[string]any
	code := doJSON(t, client, http.MethodPost, server.URL+"/v1/plugins/test.echo/actions", tenant, map[string]any{
		"method": "echo", "capability": "echo", "idempotencyKey": "api-1",
		"payload": map[string]any{"message": "hello"}, "retrySafe": true,
	}, &created)
	if code != http.StatusAccepted {
		t.Fatalf("enqueue status = %d body=%v", code, created)
	}
	if created["state"] != "pending" || created["pluginId"] != "test.echo" || created["retrySafe"] != true {
		t.Fatalf("enqueue body = %v", created)
	}
	var replay map[string]any
	if code := doJSON(t, client, http.MethodPost, server.URL+"/v1/plugins/test.echo/actions", tenant, map[string]any{
		"method": "echo", "idempotencyKey": "api-1", "payload": map[string]any{"message": "hello"},
	}, &replay); code != http.StatusOK {
		t.Fatalf("replay status = %d body=%v", code, replay)
	}
	if replay["id"] != created["id"] {
		t.Fatalf("replay id = %v, want %v", replay["id"], created["id"])
	}

	taskPath := server.URL + "/v1/plugin-actions/" + created["id"].(string)
	var status map[string]any
	if code := doJSON(t, client, http.MethodGet, taskPath, tenant, nil, &status); code != http.StatusOK || status["state"] != "pending" {
		t.Fatalf("status = %d body=%v", code, status)
	}
	var resolved map[string]any
	if code := doJSON(t, client, http.MethodPost, taskPath+"/resolve", tenant, map[string]any{}, &resolved); code != http.StatusOK ||
		resolved["state"] != "succeeded" {
		t.Fatalf("resolve = %d body=%v", code, resolved)
	}

	// Tenant from the identity, never the body: another tenant is a 404.
	other := uuid.New()
	if code := doJSON(t, client, http.MethodGet, taskPath, other, nil, nil); code != http.StatusNotFound {
		t.Fatalf("foreign tenant status = %d, want 404", code)
	}
	if code := doJSON(t, client, http.MethodGet, server.URL+"/v1/plugin-actions/not-a-uuid", tenant, nil, nil); code != http.StatusBadRequest {
		t.Fatalf("bad task id status = %d, want 400", code)
	}

	// The managed inventory carries the static assembly, and only a ready
	// plugin advertises ready=true.
	var inventory struct {
		Static []pluginassembly.Status `json:"static"`
	}
	if code := doJSON(t, client, http.MethodGet, server.URL+"/v1/plugins", tenant, nil, &inventory); code != http.StatusOK {
		t.Fatalf("inventory status = %d", code)
	}
	if len(inventory.Static) != 1 || !inventory.Static[0].Ready || inventory.Static[0].ID != "test.echo" {
		t.Fatalf("inventory static = %+v", inventory.Static)
	}

	var capabilities struct {
		Features map[string]bool `json:"features"`
	}
	if code := doJSON(t, client, http.MethodGet, server.URL+"/v1/capabilities", uuid.Nil, nil, &capabilities); code != http.StatusOK {
		t.Fatalf("capabilities status = %d", code)
	}
	if !capabilities.Features["plugins.static"] || !capabilities.Features["plugins.actions"] {
		t.Fatalf("capability flags = %+v", capabilities.Features)
	}
}

func TestPluginActionRouteErrors(t *testing.T) {
	tenant := uuid.New()
	service := &fakePluginActionService{tenantID: tenant, tasks: map[uuid.UUID]pluginaction.Task{}}
	server := httptest.NewServer(New(Config{PluginActions: service, Logger: testLogger()}))
	defer server.Close()
	client := server.Client()

	cases := []struct {
		name string
		err  error
		want int
	}{
		{"unknown plugin", pluginaction.ErrUnknownPlugin, http.StatusNotFound},
		{"capability", pluginaction.ErrCapabilityNotDeclared, http.StatusBadRequest},
		{"conflict", pluginaction.ErrIdempotencyConflict, http.StatusConflict},
		{"too large", pluginaction.ErrPayloadTooLarge, http.StatusRequestEntityTooLarge},
		{"unavailable", pluginaction.ErrPluginUnavailable, http.StatusServiceUnavailable},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			service.enqueueErr = test.err
			code := doJSON(t, client, http.MethodPost, server.URL+"/v1/plugins/test.echo/actions", tenant,
				map[string]any{"method": "echo"}, nil)
			if code != test.want {
				t.Fatalf("status = %d, want %d", code, test.want)
			}
		})
	}
	service.enqueueErr = nil

	// An unknown outcome on resolve is 202 with the task still unknown.
	service.tasks[uuid.MustParse("00000000-0000-7000-8000-000000000001")] = pluginaction.Task{
		ID: uuid.MustParse("00000000-0000-7000-8000-000000000001"), TenantID: tenant,
		PluginID: "test.echo", Method: "echo", State: pluginaction.StateUnknown,
	}
	service.resolveErr = pluginaction.ErrOutcomeUnknown
	var body map[string]any
	code := doJSON(t, client, http.MethodPost,
		server.URL+"/v1/plugin-actions/00000000-0000-7000-8000-000000000001/resolve",
		tenant, map[string]any{}, &body)
	if code != http.StatusAccepted || body["outcomeUnknown"] != true {
		t.Fatalf("outcome-unknown resolve = %d body=%v", code, body)
	}
	// A plugin that cannot answer is a 503, not a 500.
	service.resolveErr = pluginaction.ErrPluginUnavailable
	if code := doJSON(t, client, http.MethodPost,
		server.URL+"/v1/plugin-actions/00000000-0000-7000-8000-000000000001/resolve",
		tenant, map[string]any{}, nil); code != http.StatusServiceUnavailable {
		t.Fatalf("unavailable resolve = %d, want 503", code)
	}

	// The routes answer 503 when no service is wired.
	unwired := httptest.NewServer(New(Config{Logger: testLogger()}))
	defer unwired.Close()
	if code := doJSON(t, unwired.Client(), http.MethodGet,
		unwired.URL+"/v1/plugin-actions/00000000-0000-7000-8000-000000000001",
		tenant, nil, nil); code != http.StatusServiceUnavailable {
		t.Fatalf("unwired status = %d, want 503", code)
	}
}
