package harnessapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accessgate"
	"github.com/jixoai/keel/internal/compaction"
	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/sessionpolicy"
	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/tasklog"
)

type freezeCheckpointStub struct{}

func (freezeCheckpointStub) Get(context.Context, uuid.UUID, uuid.UUID) (sessionpolicy.View, error) {
	return sessionpolicy.View{}, nil
}
func (freezeCheckpointStub) Put(context.Context, uuid.UUID, uuid.UUID, compaction.CheckpointPolicyOverrideDocument) (sessionpolicy.View, error) {
	return sessionpolicy.View{}, nil
}

type freezeTaskStub struct{}

func (freezeTaskStub) Create(context.Context, kernel.Scope, tasklog.CreateInput, string) (tasklog.Card, error) {
	panic("task write reached after frozen guard was removed")
}
func (freezeTaskStub) Update(context.Context, kernel.Scope, uuid.UUID, tasklog.UpdateInput, string) (tasklog.Card, error) {
	panic("task write reached after frozen guard was removed")
}
func (freezeTaskStub) Close(context.Context, kernel.Scope, uuid.UUID, string, string) (tasklog.Card, error) {
	panic("task write reached after frozen guard was removed")
}
func (freezeTaskStub) Note(context.Context, kernel.Scope, uuid.UUID, string, string) (tasklog.Event, error) {
	panic("task write reached after frozen guard was removed")
}

func newFrozenHarnessAPI(t *testing.T) (*Server, *store.Store, uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "harness-guard.db"),
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant, session, actor := uuid.New(), uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "guard"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.SetSessionFrozen(ctx, tenant, session, store.SessionFreezeOptions{
		Freeze: true, ActorAccountID: actor, Scope: "own", Reason: "guard coverage", Now: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.EnqueueRun(ctx, tenant, session); err != nil {
		t.Fatalf("enqueue run: %v", err)
	}
	accessFake := &fakeAccess{principal: access.Principal{TenantID: tenant, AccountID: actor}}
	api := New(Config{
		SessionStore: st,
		Stops:        st,
		Access:       accessFake,
		Cancel: func(context.Context, uuid.UUID, uuid.UUID) (harnessext.CancelResult, error) {
			return harnessext.CancelResult{}, nil
		},
		CompactSession: func(context.Context, uuid.UUID, uuid.UUID, string) (CompactResult, error) {
			return CompactResult{}, nil
		},
		CheckpointPolicies: freezeCheckpointStub{},
		Decisions:          harnessext.NewDecisionBroker(harnessext.DecisionBrokerOptions{}),
		TaskWrites:         freezeTaskStub{},
		Subagents:          &harnessext.SubagentRunner{},
		Logger:             testLogger(),
	})
	return api, st, tenant, session
}

// TestFrozenSessionRefusesEveryHarnessWriteRoute is the route-level negative
// control: it exercises the real handlers, not just the guard function. Removing
// any route's guard changes its response (or reaches a panic stub) and fails
// this test.
type frozenRouteCase struct {
	name    string
	method  string
	pattern string
	path    string
	body    string
}

func frozenHarnessWriteCases(id, decisionID, childID, runID string) []frozenRouteCase {
	return []frozenRouteCase{
		{"session-stop", http.MethodPost, "/v1/sessions/{id}/stop", "/v1/sessions/" + id + "/stop", `{"requestId":"frozen-stop"}`},
		{"run-stop", http.MethodPost, "/v1/runs/{id}/stop", "/v1/runs/" + runID + "/stop", `{"requestId":"frozen-run-stop"}`},
		{"compact", http.MethodPost, "/v1/sessions/{id}/compact", "/v1/sessions/" + id + "/compact", `{}`},
		{"checkpoint-policy", http.MethodPut, "/v1/sessions/{id}/checkpoint-policy", "/v1/sessions/" + id + "/checkpoint-policy", `{}`},
		{"open-decision", http.MethodPost, "/v1/sessions/{id}/decisions", "/v1/sessions/" + id + "/decisions", `{}`},
		{"answer-decision", http.MethodPost, "/v1/sessions/{id}/decisions/{decisionId}", "/v1/sessions/" + id + "/decisions/" + decisionID, `{}`},
		{"decision-deadline", http.MethodPost, "/v1/sessions/{id}/decisions/{decisionId}/deadline", "/v1/sessions/" + id + "/decisions/" + decisionID + "/deadline", `{"mode":"pause"}`},
		{"command", http.MethodPost, "/v1/sessions/{id}/commands/{name}", "/v1/sessions/" + id + "/commands/compact", `{}`},
		{"task-create", http.MethodPost, "/v1/sessions/{id}/tasks", "/v1/sessions/" + id + "/tasks", `{}`},
		{"task-update", http.MethodPatch, "/v1/sessions/{id}/tasks/{taskId}", "/v1/sessions/" + id + "/tasks/" + uuid.NewString(), `{}`},
		{"task-close", http.MethodPost, "/v1/sessions/{id}/tasks/{taskId}/close", "/v1/sessions/" + id + "/tasks/" + uuid.NewString() + "/close", `{}`},
		{"task-note", http.MethodPost, "/v1/sessions/{id}/tasks/{taskId}/notes", "/v1/sessions/" + id + "/tasks/" + uuid.NewString() + "/notes", `{}`},
		{"subagent-spawn", http.MethodPost, "/v1/sessions/{id}/subagents", "/v1/sessions/" + id + "/subagents", `{}`},
		{"subagent-fork", http.MethodPost, "/v1/sessions/{id}/fork", "/v1/sessions/" + id + "/fork", `{}`},
		{"subagent-resume", http.MethodPost, "/v1/sessions/{id}/resume", "/v1/sessions/" + id + "/resume", `{"sessionId":"` + childID + `"}`},
		// The child path id is the frozen session itself: the write guard runs
		// before the subagent relation lookup, so the route is still refused 409.
		{"subagent-cancel", http.MethodPost, "/v1/subagents/{id}/cancel", "/v1/subagents/" + id + "/cancel", `{"requestId":"frozen-child-stop"}`},
	}
}

func TestFrozenSessionRefusesEveryHarnessWriteRoute(t *testing.T) {
	api, st, tenant, session := newFrozenHarnessAPI(t)
	state, err := st.GetSessionRunState(context.Background(), tenant, session)
	if err != nil || state.HeadRunID == nil {
		t.Fatalf("frozen session run state = %+v err=%v", state, err)
	}
	id := session.String()
	cases := frozenHarnessWriteCases(id, uuid.NewString(), uuid.NewString(), state.HeadRunID.String())
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.Header.Set("X-Tenant-ID", tenant.String())
			rec := httptest.NewRecorder()
			api.ServeHTTP(rec, req)
			if rec.Code != http.StatusConflict {
				t.Fatalf("%s %s = %d, want 409 (body %s)", tc.method, tc.path, rec.Code, rec.Body.String())
			}
			var body map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode %s response: %v", tc.name, err)
			}
			if body["code"] != codeSessionFrozen {
				t.Fatalf("%s code = %v, want %s (body %s)", tc.name, body["code"], codeSessionFrozen, rec.Body.String())
			}
		})
	}
}

// TestHarnessFreezeCoverageTableRejectsNewRoute fails when a route declared
// FreezeGuarded in the shared matrix is registered by this server but has no
// negative-control case above. It also rejects stale table entries.
func TestHarnessFreezeCoverageTableRejectsNewRoute(t *testing.T) {
	id, decisionID, childID, runID := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	covered := map[string]bool{}
	for _, tc := range frozenHarnessWriteCases(id, decisionID, childID, runID) {
		covered[tc.method+" "+tc.pattern] = true
	}
	registered := map[string]bool{}
	for _, route := range New(Config{}).Routes() {
		registered[route] = true
	}
	for _, rule := range accessgate.AllRules() {
		if !rule.FreezeGuarded {
			continue
		}
		route := rule.Method + " " + rule.Pattern
		if !registered[route] {
			continue // runtime httpapi route; covered by that package's table
		}
		if !covered[route] {
			t.Errorf("freeze-guarded harness route %s has no 409 table case", route)
		}
	}
	for route := range covered {
		if !registered[route] {
			t.Errorf("stale freeze-guard table entry %s is not a harness route", route)
		}
	}
}

func TestFrozenSessionArchivedPrecedenceOnHarnessRoute(t *testing.T) {
	api, st, tenant, session := newFrozenHarnessAPI(t)
	if found, err := st.ArchiveSession(context.Background(), tenant, session); err != nil || !found {
		t.Fatalf("archive: found=%v err=%v", found, err)
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/sessions/"+session.String()+"/stop", strings.NewReader(`{"requestId":"archived-stop"}`))
	req.Header.Set("X-Tenant-ID", tenant.String())
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("archived+frozen cancel = %d, want 409", rec.Code)
	}
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body["code"] != codeSessionArchived {
		t.Fatalf("archived+frozen code = %v, want %s", body["code"], codeSessionArchived)
	}
}

// TestMCPAppSessionWritesUseSameGuard proves the MCP body-session write path is
// not a side door. Reads remain available while frozen.
// TestMCPContextWriteRouteUsesSameGuard exercises a real MCP app route (not
// just authorizeMCPAppSession) so a handler that forgets the guard fails.
// TestMCPWriteRoutesUseSameGuard exercises every MCP route that authorizes a
// session write, not just the shared helper. Removing any handler's guard must
// change the response (or hit a nil runtime) and fail this table.
func TestMCPWriteRoutesUseSameGuard(t *testing.T) {
	api, _, tenant, session := newFrozenHarnessAPI(t)
	api.cfg.MCPApps = &fakeMCPApps{tenant: tenant, published: true, surface: testSurface(t)}
	api.cfg.MCPAppRuntime = &fakeAppRuntime{}
	api.cfg.MCPAppContexts = &fakeContextStore{}
	api.cfg.MCPAppAudit = &fakeAppAudit{}
	api.cfg.MCPAppNow = time.Now
	api.cfg.MCPAppInputCommit = func(context.Context, uuid.UUID, uuid.UUID, string, string, json.RawMessage) (MCPAppInput, error) {
		return MCPAppInput{}, nil
	}
	id := session.String()
	cases := []struct {
		name string
		path string
		body string
	}{
		{"tools-call", "/v1/mcp/apps/" + testAppID + "/tools/call", `{"sessionId":"` + id + `","name":"noop","arguments":{}}`},
		{"ui-message", "/v1/mcp/apps/" + testAppID + "/ui/message", `{"sessionId":"` + id + `","role":"user","content":[{"type":"text","text":"x"}]}`},
		{"ui-open-link", "/v1/mcp/apps/" + testAppID + "/ui/open-link", `{"sessionId":"` + id + `","url":"https://example.com"}`},
		{"ui-update-context", "/v1/mcp/apps/" + testAppID + "/context", `{"sessionId":"` + id + `","content":[{"type":"text","text":"x"}]}`},
		{"host-audit", "/v1/mcp/apps/audit", `{"appId":"` + testAppID + `","sessionId":"` + id + `","action":"permission.granted"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			req.Header.Set("X-Tenant-ID", tenant.String())
			rec := httptest.NewRecorder()
			api.ServeHTTP(rec, req)
			if rec.Code != http.StatusConflict {
				t.Fatalf("%s = %d, want 409 (body %s)", tc.path, rec.Code, rec.Body.String())
			}
			var body map[string]any
			_ = json.Unmarshal(rec.Body.Bytes(), &body)
			if body["code"] != codeSessionFrozen {
				t.Fatalf("%s code = %v, want %s", tc.path, body["code"], codeSessionFrozen)
			}
		})
	}
}

func TestMCPContextWriteRouteUsesSameGuard(t *testing.T) {
	api, _, tenant, session := newFrozenHarnessAPI(t)
	api.cfg.MCPApps = &fakeMCPApps{tenant: tenant, published: true, surface: testSurface(t)}
	api.cfg.MCPAppContexts = &fakeContextStore{}
	api.cfg.MCPAppAudit = &fakeAppAudit{}
	api.cfg.MCPAppNow = time.Now
	body := `{"sessionId":"` + session.String() + `","content":[{"type":"text","text":"x"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/mcp/apps/"+testAppID+"/context", strings.NewReader(body))
	req.Header.Set("X-Tenant-ID", tenant.String())
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("MCP context write = %d, want 409 (body %s)", rec.Code, rec.Body.String())
	}
	var decoded map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &decoded)
	if decoded["code"] != codeSessionFrozen {
		t.Fatalf("MCP context code = %v, want %s", decoded["code"], codeSessionFrozen)
	}
}

func TestMCPAppSessionWritesUseSameGuard(t *testing.T) {
	api, _, tenant, session := newFrozenHarnessAPI(t)
	req := httptest.NewRequest(http.MethodPost, "/v1/mcp/apps/app/tools/call", nil)
	rec := httptest.NewRecorder()
	if api.authorizeMCPAppSession(rec, req, tenant, session, access.KeySessionWrite) {
		t.Fatal("MCP session write was allowed while frozen")
	}
	if rec.Code != http.StatusConflict {
		t.Fatalf("MCP frozen write = %d, want 409 (body %s)", rec.Code, rec.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body["code"] != codeSessionFrozen {
		t.Fatalf("MCP frozen code = %v, want %s", body["code"], codeSessionFrozen)
	}

	readRec := httptest.NewRecorder()
	if !api.authorizeMCPAppSession(readRec, req, tenant, session, access.KeySessionRead) {
		t.Fatalf("frozen session read was refused: %d %s", readRec.Code, readRec.Body.String())
	}
}
