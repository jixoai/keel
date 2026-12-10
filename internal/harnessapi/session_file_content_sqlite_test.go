package harnessapi

// The session file content route (issue #132, T4) over the SQLite store: a
// sub-agent's artifact is written through fileplugin into its own session
// layerfs, then retrieved by {sessionId, path} with the manifest's own hash.
// The route is exercised behind the real access gate, so the session.read
// relation on the target session is what grants the cross-session read.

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
	"github.com/jixoai/keel/internal/fileplugin"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/layerfs"
	"github.com/jixoai/keel/internal/store"
)

// fileRouteAccess is the gate's authorization seam for this test. It records
// every decision and can deny session.read on one target session, so the test
// proves the route's declared key and resource without a PostgreSQL engine.
type fileRouteAccess struct {
	accountID   uuid.UUID
	denySession uuid.UUID
	calls       []fileRouteCall
}

type fileRouteCall struct {
	Key      string
	Resource access.Resource
}

func (f *fileRouteAccess) Principal(_ context.Context, tenantID uuid.UUID) (access.Principal, error) {
	return access.Principal{TenantID: tenantID, AccountID: f.accountID}, nil
}

func (f *fileRouteAccess) Authorize(_ context.Context, _ access.Principal, key string, resource access.Resource) (access.Decision, error) {
	f.calls = append(f.calls, fileRouteCall{Key: key, Resource: resource})
	if f.denySession != uuid.Nil && key == access.KeySessionRead && resource.ID == f.denySession.String() {
		return access.Decision{Allow: false, Key: key, Reason: access.ReasonMissingRelation,
			Detail: "no relation satisfies session.read"}, nil
	}
	return access.Decision{Allow: true, Key: key, Reason: access.ReasonAllow, Scope: access.ScopeOwn}, nil
}

func (f *fileRouteAccess) Effective(context.Context, access.Principal) (access.Grants, error) {
	return access.Grants{}, nil
}

func (f *fileRouteAccess) Visible(_ context.Context, _ access.Principal, key, _ string, candidates []string) (access.VisibleResult, error) {
	return access.VisibleResult{IDs: candidates,
		Decision: access.Decision{Allow: true, Key: key, Reason: access.ReasonAllow}}, nil
}

func (f *fileRouteAccess) Denied(context.Context, access.Principal, access.Decision, access.Resource) {
}

type sessionFileRouteEnv struct {
	gate    http.Handler
	api     *Server
	seam    *fileRouteAccess
	st      *store.Store
	service *fileplugin.Service
	tenant  uuid.UUID
	parent  uuid.UUID
	child   uuid.UUID
	content string
	hash    string
}

func newSessionFileRouteEnv(t *testing.T) *sessionFileRouteEnv {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "session-files.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "files-"+tenant.String()[:8]); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	actor, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "files-" + tenant.String()[:8],
		DisplayName: "Files Actor", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	// The parent session owns the run; the child session is the sub-agent's
	// independent layerfs scope whose artifact the parent retrieves.
	parent, child := uuid.New(), uuid.New()
	for _, sessionID := range []uuid.UUID{parent, child} {
		if err := st.CreateAccountOwnedSession(ctx, tenant, sessionID, actor.ID); err != nil {
			t.Fatalf("create session %s: %v", sessionID, err)
		}
	}

	bytes, err := layerfs.Open(t.TempDir(), layerfs.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bytes.Close() })
	mem := kernel.NewMemStore()
	mem.CreateSession(tenant, parent)
	mem.CreateSession(tenant, child)
	mem.EnqueueRun(tenant, child)
	kern := kernel.New(mem, kernel.Options{})
	if _, err := kern.ClaimScope(ctx, kernel.Scope{TenantID: tenant, SessionID: child},
		"session-file-route-test", time.Hour); err != nil {
		t.Fatalf("claim child scope: %v", err)
	}
	service, err := fileplugin.New(fileplugin.Options{
		Store: bytes, Manifest: mustStoreManifest(t, st), Committer: kern, Leases: kern,
	})
	if err != nil {
		t.Fatal(err)
	}
	content := "<!doctype html><title>Pelican Bike</title>\n"
	encoded, err := json.Marshal(map[string]any{
		"path": "artifacts/pelican-bike.html", "content": content,
	})
	if err != nil {
		t.Fatal(err)
	}
	writeCtx := fileplugin.WithScope(ctx, fileplugin.Scope{TenantID: tenant, SessionID: child})
	writeCtx = fileplugin.WithCallID(writeCtx, "call-pelican")
	written, err := service.Write(writeCtx, encoded)
	if err != nil {
		t.Fatalf("write child artifact: %v", err)
	}
	if written.Hash == "" {
		t.Fatal("write returned no manifest hash")
	}

	seam := &fileRouteAccess{accountID: actor.ID}
	api := New(Config{
		Identity: st, FilePreview: service, Logger: testLogger(),
		SessionExists: func(ctx context.Context, tenantID, sessionID uuid.UUID) (bool, error) {
			_, exists, err := st.SessionOwner(ctx, tenantID, sessionID)
			return exists, err
		},
	})
	return &sessionFileRouteEnv{
		gate: accessgate.New(seam, api, testLogger()), api: api, seam: seam, st: st, service: service,
		tenant: tenant, parent: parent, child: child, content: content, hash: written.Hash,
	}
}

func mustStoreManifest(t *testing.T, st *store.Store) fileplugin.Manifest {
	t.Helper()
	manifest, err := fileplugin.NewStoreManifest(st)
	if err != nil {
		t.Fatal(err)
	}
	return manifest
}

func (e *sessionFileRouteEnv) get(t *testing.T, tenant uuid.UUID, path string) *httptest.ResponseRecorder {
	t.Helper()
	return e.request(t, e.gate, tenant, path)
}

// getDirect exercises the handler's own shape validation without the route
// gate: the gate's canonical-path and route matching answer 404/307 for an
// encoded leading slash or a trailing slash before the handler can return the
// typed 400, so the handler's contract is tested at the handler.
func (e *sessionFileRouteEnv) getDirect(t *testing.T, tenant uuid.UUID, path string) *httptest.ResponseRecorder {
	t.Helper()
	return e.request(t, e.api, tenant, path)
}

func (e *sessionFileRouteEnv) request(t *testing.T, handler http.Handler, tenant uuid.UUID, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("X-Tenant-ID", tenant.String())
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func (e *sessionFileRouteEnv) filePath(suffix string) string {
	return "/v1/sessions/" + e.child.String() + "/files/" + suffix
}

func TestSessionFileContentRouteReturnsExactBytesAndManifestHash(t *testing.T) {
	env := newSessionFileRouteEnv(t)
	rec := env.get(t, env.tenant, env.filePath("artifacts/pelican-bike.html"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var payload struct {
		SessionID string `json:"sessionId"`
		Path      string `json:"path"`
		Hash      string `json:"hash"`
		Content   string `json:"content"`
		Size      int64  `json:"size"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode: %v (%s)", err, rec.Body.String())
	}
	if payload.Content != env.content {
		t.Fatalf("content = %q, want %q", payload.Content, env.content)
	}
	if payload.Hash != env.hash {
		t.Fatalf("hash = %q, want manifest hash %q", payload.Hash, env.hash)
	}
	if payload.SessionID != env.child.String() || payload.Path != "artifacts/pelican-bike.html" {
		t.Fatalf("payload = %+v", payload)
	}
	if payload.Size != int64(len(env.content)) {
		t.Fatalf("size = %d, want %d", payload.Size, len(env.content))
	}
	// The answer's hash is the stored manifest row's hash, not a recomputation.
	entry, ok, err := env.service.Manifest().Get(context.Background(), env.tenant, env.child, "artifacts/pelican-bike.html")
	if err != nil || !ok {
		t.Fatalf("manifest entry: ok=%v err=%v", ok, err)
	}
	if entry.Hash.Prefixed() != payload.Hash {
		t.Fatalf("manifest hash = %q, answer = %q", entry.Hash.Prefixed(), payload.Hash)
	}
	// The gate decided session.read on the named session.
	if len(env.seam.calls) != 1 {
		t.Fatalf("gate calls = %+v", env.seam.calls)
	}
	if env.seam.calls[0].Key != access.KeySessionRead ||
		env.seam.calls[0].Resource.Type != "session" ||
		env.seam.calls[0].Resource.ID != env.child.String() {
		t.Fatalf("gate decision = %+v", env.seam.calls[0])
	}
	// The same path in the parent's view is a different layerfs scope: the
	// retrieval primitive is explicit, not an ambient-scope widening.
	parentView := env.get(t, env.tenant,
		"/v1/sessions/"+env.parent.String()+"/files/artifacts/pelican-bike.html")
	if parentView.Code != http.StatusNotFound {
		t.Fatalf("parent view status = %d, want 404 (child artifact stays isolated)", parentView.Code)
	}
}

func TestSessionFileContentRouteNeedsSessionReadOnTheChild(t *testing.T) {
	env := newSessionFileRouteEnv(t)
	env.seam.denySession = env.child
	rec := env.get(t, env.tenant, env.filePath("artifacts/pelican-bike.html"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d body=%s, want 403", rec.Code, rec.Body.String())
	}
	var payload struct {
		Code        string `json:"code"`
		RequiredKey string `json:"requiredKey"`
		Reason      string `json:"reason"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode: %v (%s)", err, rec.Body.String())
	}
	if payload.Code != "forbidden" || payload.RequiredKey != access.KeySessionRead ||
		payload.Reason != access.ReasonMissingRelation.String() {
		t.Fatalf("denial = %+v", payload)
	}
	// The denial happened at the target session, not at a tenant-level file key.
	if len(env.seam.calls) != 1 || env.seam.calls[0].Resource.ID != env.child.String() {
		t.Fatalf("gate calls = %+v", env.seam.calls)
	}
}

func TestSessionFileContentRouteHidesACrossTenantSession(t *testing.T) {
	env := newSessionFileRouteEnv(t)
	ctx := context.Background()
	otherTenant := uuid.New()
	if created, err := env.st.CreateTenantReport(ctx, otherTenant, "files-other-"+otherTenant.String()[:8]); err != nil || !created {
		t.Fatalf("create other tenant: created=%v err=%v", created, err)
	}
	rec := env.get(t, otherTenant, env.filePath("artifacts/pelican-bike.html"))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d body=%s, want 404 (no existence leak)", rec.Code, rec.Body.String())
	}
}

func TestSessionFileContentRouteRejectsBadShapes(t *testing.T) {
	env := newSessionFileRouteEnv(t)
	cases := []struct {
		name   string
		suffix string
		query  string
	}{
		{"traversal", "%2e%2e/secret", ""},
		{"absolute", "%2Fetc%2Fpasswd", ""},
		{"empty trailing segment", "artifacts/", ""},
		// The encoded slashes bypass ServeMux's canonical redirect so the
		// handler's own empty-segment check is what answers.
		{"empty segment", "artifacts%2F%2Fpelican-bike.html", ""},
		{"oversized path", strings.Repeat("a", fileplugin.MaxReadPathBytes+1), ""},
		{"oversized limit", "artifacts/pelican-bike.html", "?limit=2001"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := env.getDirect(t, env.tenant, env.filePath(tc.suffix)+tc.query)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d body=%s, want 400", rec.Code, rec.Body.String())
			}
		})
	}
	// A missing file in a valid session is 404, distinct from a bad shape.
	rec := env.get(t, env.tenant, env.filePath("artifacts/missing.html"))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing file status = %d body=%s, want 404", rec.Code, rec.Body.String())
	}
}
