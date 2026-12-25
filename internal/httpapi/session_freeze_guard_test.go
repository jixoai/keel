package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/accessgate"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/store"
)

// frozenEdge must never be reached by a frozen write: the shared guard runs
// before any commit/queue side effect.
type frozenEdge struct{}

func (frozenEdge) Commit(context.Context, kernel.CommitRequest) (kernel.Receipt, error) {
	panic("commit reached after frozen guard was removed")
}
func (frozenEdge) Lookup(context.Context, kernel.Scope, kernel.KeyRef) (kernel.Receipt, bool, error) {
	return kernel.Receipt{}, false, nil
}

func newFrozenHTTPServer(t *testing.T) (*httptest.Server, *store.Store, uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "http-guard.db"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	tenant, session := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "http-guard"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.SetSessionFrozen(ctx, tenant, session, store.SessionFreezeOptions{
		Freeze: true, ActorAccountID: uuid.New(), Scope: "own", Reason: "http guard", Now: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(New(Config{
		Store:    st,
		Edge:     frozenEdge{},
		External: &fakeExternal{},
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	}))
	t.Cleanup(server.Close)
	return server, st, tenant, session
}

func assertFrozenCode(t *testing.T, rec *httptest.ResponseRecorder, want string) {
	t.Helper()
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409 (body %s)", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body["code"] != want {
		t.Fatalf("code = %v, want %s (body %s)", body["code"], want, rec.Body.String())
	}
}

type frozenRuntimeRouteCase struct {
	name    string
	method  string
	pattern string
	path    string
	body    string
}

func frozenRuntimeWriteCases(id string) []frozenRuntimeRouteCase {
	return []frozenRuntimeRouteCase{
		{"input", http.MethodPost, "/v1/sessions/{id}/input", "/v1/sessions/" + id + "/input", `{"text":"hi","requestId":"r1"}`},
		{"retry", http.MethodPost, "/v1/sessions/{id}/retry", "/v1/sessions/" + id + "/retry", `{}`},
		{"run", http.MethodPost, "/v1/sessions/{id}/run", "/v1/sessions/" + id + "/run", `{}`},
		{"events", http.MethodPost, "/v1/sessions/{id}/events", "/v1/sessions/" + id + "/events", `{"kind":"user.message","payload":{"text":"hi"}}`},
		{"pending-input-update", http.MethodPatch, "/v1/sessions/{id}/inputs/{requestId}", "/v1/sessions/" + id + "/inputs/r1", `{"text":"edited"}`},
		{"pending-input-delete", http.MethodDelete, "/v1/sessions/{id}/inputs/{requestId}", "/v1/sessions/" + id + "/inputs/r1", `{}`},
		{"external-message", http.MethodPost, "/v1/external/sessions/{id}/messages", "/v1/external/sessions/" + id + "/messages", `{"text":"hi"}`},
		{"external-cancel", http.MethodPost, "/v1/external/sessions/{id}/cancel", "/v1/external/sessions/" + id + "/cancel", `{}`},
		{"external-close", http.MethodPost, "/v1/external/sessions/{id}/close", "/v1/external/sessions/" + id + "/close", `{}`},
	}
}

func TestFrozenSessionRefusesRuntimeWriteRoutes(t *testing.T) {
	server, _, tenant, session := newFrozenHTTPServer(t)
	id := session.String()
	cases := frozenRuntimeWriteCases(id)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.Header.Set("X-Tenant-ID", tenant.String())
			rec := httptest.NewRecorder()
			server.Config.Handler.ServeHTTP(rec, req)
			assertFrozenCode(t, rec, "session_frozen")
		})
	}
}

// TestRuntimeFreezeCoverageTableRejectsNewRoute fails when a freeze-guarded
// route registered by this server has no negative-control case.
func TestRuntimeFreezeCoverageTableRejectsNewRoute(t *testing.T) {
	id := uuid.NewString()
	covered := map[string]bool{}
	for _, tc := range frozenRuntimeWriteCases(id) {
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
			continue // harnessapi route; covered by that package's table
		}
		if !covered[route] {
			t.Errorf("freeze-guarded runtime route %s has no 409 table case", route)
		}
	}
	for route := range covered {
		if !registered[route] {
			t.Errorf("stale freeze-guard table entry %s is not a runtime route", route)
		}
	}
}

func TestFrozenRuntimeArchivedPrecedence(t *testing.T) {
	server, st, tenant, session := newFrozenHTTPServer(t)
	if _, err := st.ArchiveSession(context.Background(), tenant, session); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/sessions/"+session.String()+"/run", strings.NewReader(`{}`))
	req.Header.Set("X-Tenant-ID", tenant.String())
	rec := httptest.NewRecorder()
	server.Config.Handler.ServeHTTP(rec, req)
	assertFrozenCode(t, rec, "session_archived")
}

// Keep the external fake's imports honest: this test file uses the same fake
// surface as external_test.go, and compiling it catches a missing method.
var _ ExternalSessions = (*fakeExternal)(nil)
