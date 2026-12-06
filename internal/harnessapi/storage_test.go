package harnessapi

// /v1/storage/* contract tests. A fake StorageService stands in for the mount
// manager so the tests pin the HTTP surface only: route coverage, the
// super-admin gate, the typed refusals (core, stale revision, undeclared target)
// and the redaction guarantee (no DSN value ever reaches a response body).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accessgate"
	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/storageengine"
	"github.com/jixoai/keel/internal/storagemount"
	"github.com/jixoai/keel/internal/storageregistry"
)

// storageTestTenant is the tenant the fake deployment belongs to.
var storageTestTenant = uuid.MustParse("aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee")

// storageTestAccount is the super admin's account id.
var storageTestAccount = uuid.MustParse("aaaaaaaa-bbbb-cccc-dddd-ffffffffffff")

// storageTestSecret is the fake DSN value a response must never contain. A
// mount's public projection carries the environment VARIABLE name only.
const storageTestSecret = "postgres://keel:password@db.internal:5432/keel"

// fakeStorage is the API-side double. It records calls and answers canned
// projections/errors, so the contract is tested without a database.
type fakeStorage struct {
	mu sync.Mutex

	coreMount string
	revision  int64
	mounts    []StorageMount
	bindings  []StorageBindingView

	probeErr      error
	putErr        error
	putRevision   int64
	putUpdates    map[string]string
	putExpected   int64
	putActor      string
	putCalls      int
	enginesCalls  int
	mountsCalls   int
	probeCalls    int
	bindingsCalls int
}

func (f *fakeStorage) Engines() []storageengine.Descriptor {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.enginesCalls++
	return storageengine.Builtins().List()
}

func (f *fakeStorage) Mounts() []StorageMount {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mountsCalls++
	return append([]StorageMount(nil), f.mounts...)
}

func (f *fakeStorage) Mount(name string) (StorageMount, bool) {
	for _, mount := range f.mounts {
		if mount.Name == name {
			return mount, true
		}
	}
	return StorageMount{}, false
}

func (f *fakeStorage) Probe(_ context.Context, name string) (StorageMount, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.probeCalls++
	mount, ok := StorageMount{}, false
	for _, candidate := range f.mounts {
		if candidate.Name == name {
			mount, ok = candidate, true
			break
		}
	}
	if !ok {
		return StorageMount{}, fmt.Errorf("%w: %q", storagemount.ErrMountUnconfigured, name)
	}
	if f.probeErr != nil {
		mount.Health = storagemount.HealthUnavailable
		mount.Detail = f.probeErr.Error()
		return mount, f.probeErr
	}
	mount.Health = storagemount.HealthHealthy
	mount.Detail = "read-only probe succeeded"
	return mount, nil
}

func (f *fakeStorage) Bindings() StorageBindings {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bindingsCalls++
	out := StorageBindings{Revision: f.revision, Bindings: append([]StorageBindingView(nil), f.bindings...)}
	return out
}

func (f *fakeStorage) PutBindings(_ context.Context, updates map[string]string, expectedRevision int64, actor string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.putCalls++
	f.putUpdates, f.putExpected, f.putActor = updates, expectedRevision, actor
	if f.putErr != nil {
		return 0, f.putErr
	}
	if expectedRevision != f.revision {
		return 0, fmt.Errorf("%w: have %d, expected %d",
			storageregistry.ErrRevisionConflict, f.revision, expectedRevision)
	}
	f.revision++
	for scope, mount := range updates {
		matched := false
		for index := range f.bindings {
			if f.bindings[index].Scope == scope {
				f.bindings[index].Mount = mount
				f.bindings[index].Revision = f.revision
				matched = true
			}
		}
		if !matched {
			f.bindings = append(f.bindings, StorageBindingView{Scope: scope, Mount: mount, Revision: f.revision})
		}
	}
	if f.putRevision != 0 {
		f.revision = f.putRevision
	}
	return f.revision, nil
}

// storageAuditRecord is one recorded deployment-level super-admin audit row.
type storageAuditRecord struct {
	Principal access.Principal
	Action    string
	Detail    map[string]any
}

// storageAccess layers super-admin audit recording over the identity double.
// Denials stay on the embedded double, so both trails are observable.
type storageAccess struct {
	*fakeAccess
	superAdminAudits []storageAuditRecord
	auditErr         error
}

func (s *storageAccess) AuditSuperAdmin(_ context.Context, principal access.Principal, action string, detail map[string]any) error {
	if s.auditErr != nil {
		return s.auditErr
	}
	s.superAdminAudits = append(s.superAdminAudits, storageAuditRecord{
		Principal: principal, Action: action, Detail: detail,
	})
	return nil
}

// storageAPIHarness is one test server plus the access double it was built with.
type storageAPIHarness struct {
	server *httptest.Server
	access *storageAccess
}

// newStorageAPI builds a server over the seam. A nil principal means the edge
// middleware did not authenticate the request.
func newStorageAPI(t *testing.T, seam StorageService, principal *auth.Principal) *storageAPIHarness {
	t.Helper()
	accessDouble := &storageAccess{fakeAccess: permitAllAccess()}
	api := New(Config{Storage: seam, Access: accessDouble, Logger: testLogger()})
	if principal == nil {
		server := httptest.NewServer(api)
		t.Cleanup(server.Close)
		return &storageAPIHarness{server: server, access: accessDouble}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		api.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), *principal)))
	}))
	t.Cleanup(server.Close)
	return &storageAPIHarness{server: server, access: accessDouble}
}

// superAdminPrincipal is an authenticated deployment super admin.
func superAdminPrincipal() *auth.Principal {
	return &auth.Principal{
		Kind: auth.PrincipalHuman, TenantID: storageTestTenant,
		AccountID: storageTestAccount, Username: "root", IsSuperAdmin: true,
	}
}

// storageCall performs one request and returns the status and raw body. The body
// is returned undecoded so a test can grep it for a secret.
func (h *storageAPIHarness) storageCall(t *testing.T, method, path string, body any, headers map[string]string) (int, string) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, h.server.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	res, err := h.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw)
}

// decode unmarshals a body into out.
func decode(t *testing.T, raw string, out any) {
	t.Helper()
	if err := json.Unmarshal([]byte(raw), out); err != nil {
		t.Fatalf("decode %q: %v", raw, err)
	}
}

// assertNoSecret fails when a body carries the fake DSN value or a password
// marker.
func assertNoSecret(t *testing.T, raw string) {
	t.Helper()
	for _, needle := range []string{storageTestSecret, "postgres://", "password"} {
		if strings.Contains(raw, needle) {
			t.Fatalf("response leaks %q: %s", needle, raw)
		}
	}
}

// newFakeStorage is the two-mount projection the contract tests read.
func newFakeStorage() *fakeStorage {
	return &fakeStorage{
		coreMount: "core-local",
		revision:  1,
		mounts: []StorageMount{
			{
				Name: "team-pg", Engine: string(storageengine.KindPostgres), Core: false,
				BoundScopes: []string{storageregistry.ScopeBoard},
				Location:    "schema keel (dsn_env KEEL_TEAM_DSN)",
				Health:      storagemount.HealthHealthy,
			},
			{
				Name: "core-local", Engine: string(storageengine.KindSQLite), Core: true,
				BoundScopes: []string{storageregistry.ScopeCore, storageregistry.ScopeSuperagent},
				Location:    "/var/lib/keel/keel.db",
				Health:      storagemount.HealthHealthy,
			},
		},
		bindings: []StorageBindingView{
			{Scope: storageregistry.ScopeSuperagent, Mount: "core-local", Revision: 1},
			{Scope: storageregistry.ScopeBoard, Mount: "team-pg", Revision: 1},
			{Scope: storageregistry.ScopeCore, Mount: "core-local", Revision: 1},
		},
	}
}

// TestStorageRoutesAreDeclared proves the product mux exposes every storage route
// and the permission matrix declares each one: the same boot gate keel serve runs.
func TestStorageRoutesAreDeclared(t *testing.T) {
	seam := newFakeStorage()
	server := New(Config{Storage: seam, Logger: testLogger()})
	var storagePatterns []string
	for _, pattern := range server.Routes() {
		if strings.Contains(pattern, "/v1/storage/") {
			storagePatterns = append(storagePatterns, pattern)
		}
	}
	want := []string{
		"GET /v1/storage/engines",
		"GET /v1/storage/mounts",
		"GET /v1/storage/mounts/{name}",
		"POST /v1/storage/mounts/{name}/probe",
		"GET /v1/storage/bindings",
		"PUT /v1/storage/bindings",
		"GET /v1/storage/events",
	}
	if len(storagePatterns) != len(want) {
		t.Fatalf("storage routes = %v, want %v", storagePatterns, want)
	}
	for _, pattern := range want {
		found := false
		for _, registered := range storagePatterns {
			if registered == pattern {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("route %q not registered: %v", pattern, storagePatterns)
		}
	}
	// The matrix check the host runs at boot must pass with only these routes.
	if err := accessgate.CheckRoutes(want); err != nil {
		t.Fatal(err)
	}
}

// TestStorageCapabilitiesFollowTheSeam proves the capability flags are false
// when no seam is wired (so a client does not offer dead controls) and true
// otherwise.
func TestStorageCapabilitiesFollowTheSeam(t *testing.T) {
	type capabilitiesBody struct {
		Features map[string]bool `json:"features"`
	}
	for _, tc := range []struct {
		name   string
		seam   StorageService
		wanted bool
	}{
		{"unwired", nil, false},
		{"wired", newFakeStorage(), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			harness := newStorageAPI(t, tc.seam, superAdminPrincipal())
			code, raw := harness.storageCall(t, http.MethodGet, "/v1/capabilities", nil, nil)
			if code != http.StatusOK {
				t.Fatalf("GET /v1/capabilities = %d body=%s", code, raw)
			}
			var body capabilitiesBody
			decode(t, raw, &body)
			for _, key := range []string{"storage.manage", "storage.mounts", "storage.engines", "storage.bindings"} {
				if body.Features[key] != tc.wanted {
					t.Fatalf("%s = %v, want %v (body %s)", key, body.Features[key], tc.wanted, raw)
				}
			}
		})
	}
}

// tenantAdminPrincipal is an authenticated tenant administrator: signed in,
// granted, but not the deployment super admin.
func tenantAdminPrincipal() *auth.Principal {
	return &auth.Principal{
		Kind: auth.PrincipalHuman, TenantID: storageTestTenant,
		AccountID: uuid.MustParse("aaaaaaaa-bbbb-cccc-dddd-000000000001"), Username: "tenant-admin",
	}
}

// TestStorageManageCapabilityIsSuperAdminOnly is the reported bug: the write
// capability was wire-level, so a non-super-admin client was told it could
// manage storage and only learned otherwise from a 403 (or never did, because
// the client hid the page).
//
// The read bits stay wire-level on purpose: a signed-in non-super-admin still
// discovers the surface and gets the designed 403 from the GET routes, which is
// the permission face the UI renders.
func TestStorageManageCapabilityIsSuperAdminOnly(t *testing.T) {
	for _, tc := range []struct {
		name         string
		seam         StorageService
		principal    *auth.Principal
		wantManage   bool
		wantReadBits bool
	}{
		{name: "super admin, wired", seam: newFakeStorage(), principal: superAdminPrincipal(),
			wantManage: true, wantReadBits: true},
		{name: "tenant admin, wired", seam: newFakeStorage(), principal: tenantAdminPrincipal(),
			wantManage: false, wantReadBits: true},
		{name: "unauthenticated, wired", seam: newFakeStorage(), principal: nil,
			wantManage: false, wantReadBits: true},
		{name: "super admin, unwired", seam: nil, principal: superAdminPrincipal(),
			wantManage: false, wantReadBits: false},
		{name: "tenant admin, unwired", seam: nil, principal: tenantAdminPrincipal(),
			wantManage: false, wantReadBits: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			harness := newStorageAPI(t, tc.seam, tc.principal)
			code, raw := harness.storageCall(t, http.MethodGet, "/v1/capabilities", nil, nil)
			if code != http.StatusOK {
				t.Fatalf("GET /v1/capabilities = %d body=%s", code, raw)
			}
			var body Capabilities
			decode(t, raw, &body)
			if got := body.Features["storage.manage"]; got != tc.wantManage {
				t.Fatalf("storage.manage = %v, want %v (body %s)", got, tc.wantManage, raw)
			}
			for _, key := range []string{"storage.mounts", "storage.engines", "storage.bindings"} {
				if got := body.Features[key]; got != tc.wantReadBits {
					t.Fatalf("%s = %v, want %v (body %s)", key, got, tc.wantReadBits, raw)
				}
			}
			// The read routes keep their own authorization: an authenticated non
			// super admin on a wired deployment sees the designed 403, not a
			// hidden surface.
			if tc.seam != nil && tc.principal != nil && !tc.principal.IsSuperAdmin {
				code, raw := harness.storageCall(t, http.MethodGet, "/v1/storage/mounts", nil, nil)
				if code != http.StatusForbidden {
					t.Fatalf("GET /v1/storage/mounts as a tenant admin = %d, want 403 (body %s)", code, raw)
				}
				if !strings.Contains(raw, storageCodeForbidden) {
					t.Fatalf("403 does not carry %s: %s", storageCodeForbidden, raw)
				}
			}
			if tc.seam != nil && tc.principal == nil {
				code, raw := harness.storageCall(t, http.MethodGet, "/v1/storage/mounts", nil, nil)
				if code != http.StatusUnauthorized {
					t.Fatalf("GET /v1/storage/mounts unauthenticated = %d, want 401 (body %s)", code, raw)
				}
			}
		})
	}
}

// TestStorageRoutesRefuseAnUnwiredDeployment proves every route answers 503 with
// a code that names the condition instead of panicking or falling through.
func TestStorageRoutesRefuseAnUnwiredDeployment(t *testing.T) {
	harness := newStorageAPI(t, nil, superAdminPrincipal())
	for _, call := range []struct{ method, path string }{
		{http.MethodGet, "/v1/storage/engines"},
		{http.MethodGet, "/v1/storage/mounts"},
		{http.MethodGet, "/v1/storage/mounts/core-local"},
		{http.MethodPost, "/v1/storage/mounts/core-local/probe"},
		{http.MethodGet, "/v1/storage/bindings"},
		{http.MethodPut, "/v1/storage/bindings"},
	} {
		code, raw := harness.storageCall(t, call.method, call.path, nil, nil)
		if code != http.StatusServiceUnavailable {
			t.Fatalf("%s %s = %d, want 503 (body %s)", call.method, call.path, code, raw)
		}
		if !strings.Contains(raw, storageCodeNotConfigured) {
			t.Fatalf("%s %s code missing: %s", call.method, call.path, raw)
		}
	}
}

// TestStorageRoutesRequireAuthentication proves an unauthenticated request is a
// 401 before any seam call.
func TestStorageRoutesRequireAuthentication(t *testing.T) {
	seam := newFakeStorage()
	harness := newStorageAPI(t, seam, nil)
	code, raw := harness.storageCall(t, http.MethodGet, "/v1/storage/mounts", nil, nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated mounts = %d body=%s", code, raw)
	}
	if seam.mountsCalls != 0 {
		t.Fatal("the seam was called before authentication")
	}
}

// TestStorageRoutesRefuseANonSuperAdmin proves a tenant principal is a 403 with
// an audited denial, and that reads never reach the seam.
func TestStorageRoutesRefuseANonSuperAdmin(t *testing.T) {
	principal := auth.Principal{
		Kind: auth.PrincipalHuman, TenantID: storageTestTenant,
		AccountID: uuid.MustParse("aaaaaaaa-bbbb-cccc-dddd-111111111111"), Username: "tenant-admin",
	}
	seam := newFakeStorage()
	harness := newStorageAPI(t, seam, &principal)
	for _, call := range []struct{ method, path string }{
		{http.MethodGet, "/v1/storage/engines"},
		{http.MethodGet, "/v1/storage/mounts"},
		{http.MethodGet, "/v1/storage/mounts/core-local"},
		{http.MethodPost, "/v1/storage/mounts/core-local/probe"},
		{http.MethodGet, "/v1/storage/bindings"},
		{http.MethodPut, "/v1/storage/bindings"},
	} {
		code, raw := harness.storageCall(t, call.method, call.path, nil, nil)
		if code != http.StatusForbidden {
			t.Fatalf("%s %s = %d, want 403 (body %s)", call.method, call.path, code, raw)
		}
		if !strings.Contains(raw, storageCodeForbidden) {
			t.Fatalf("%s %s code missing: %s", call.method, call.path, raw)
		}
	}
	if seam.putCalls != 0 || seam.enginesCalls != 0 || seam.mountsCalls != 0 || seam.probeCalls != 0 {
		t.Fatalf("a non-super-admin reached the seam: %+v", seam)
	}
	if len(harness.access.denials) != len([]string{"engines", "mounts", "mount", "probe", "bindings", "put"}) {
		t.Fatalf("denials = %d, want one per route", len(harness.access.denials))
	}
	for _, denial := range harness.access.denials {
		if denial.Allow {
			t.Fatalf("a denial recorded allow: %+v", denial)
		}
	}
}

// TestStorageEnginesReadsWithoutADatabase proves GET /v1/storage/engines answers
// the compiled-in descriptors and never opens anything.
func TestStorageEnginesReadsWithoutADatabase(t *testing.T) {
	seam := newFakeStorage()
	harness := newStorageAPI(t, seam, superAdminPrincipal())
	code, raw := harness.storageCall(t, http.MethodGet, "/v1/storage/engines", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("engines = %d body=%s", code, raw)
	}
	assertNoSecret(t, raw)
	var body StorageEnginesResponse
	decode(t, raw, &body)
	if len(body.Engines) != 2 {
		t.Fatalf("engines = %d, want 2", len(body.Engines))
	}
	kinds := map[string]StorageEngineView{}
	for _, engine := range body.Engines {
		kinds[engine.Kind] = engine
	}
	sqlite, ok := kinds[string(storageengine.KindSQLite)]
	if !ok || !sqlite.BuiltIn || !sqlite.Capabilities.Embedded || sqlite.Capabilities.RequiresDSN {
		t.Fatalf("sqlite descriptor = %+v", sqlite)
	}
	postgres, ok := kinds[string(storageengine.KindPostgres)]
	if !ok || postgres.BuiltIn || !postgres.Capabilities.RequiresDSN {
		t.Fatalf("postgres descriptor = %+v", postgres)
	}
	if seam.mountsCalls != 0 || seam.bindingsCalls != 0 {
		t.Fatal("engines touched the mount registry")
	}
}

// TestStorageMountsIsRedactedAndSorted proves the mounts projection carries the
// core flag, the global revision, a stable name order and no DSN value.
func TestStorageMountsIsRedactedAndSorted(t *testing.T) {
	seam := newFakeStorage()
	harness := newStorageAPI(t, seam, superAdminPrincipal())
	code, raw := harness.storageCall(t, http.MethodGet, "/v1/storage/mounts", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("mounts = %d body=%s", code, raw)
	}
	assertNoSecret(t, raw)
	var body StorageMountsResponse
	decode(t, raw, &body)
	if body.CoreMount != "core-local" || body.Revision != 1 {
		t.Fatalf("mounts head = %+v", body)
	}
	if len(body.Mounts) != 2 || body.Mounts[0].Name != "core-local" || body.Mounts[1].Name != "team-pg" {
		t.Fatalf("mounts order = %+v", body.Mounts)
	}
	// A PostgreSQL mount's location names the environment variable, never the
	// connection string.
	if !strings.Contains(body.Mounts[1].Location, "KEEL_TEAM_DSN") {
		t.Fatalf("postgres location = %q", body.Mounts[1].Location)
	}
}

// TestStorageOneMountAndUnknown proves GET /v1/storage/mounts/{name} answers the
// projection and a 404 for a name the config does not declare.
func TestStorageOneMountAndUnknown(t *testing.T) {
	seam := newFakeStorage()
	harness := newStorageAPI(t, seam, superAdminPrincipal())
	code, raw := harness.storageCall(t, http.MethodGet, "/v1/storage/mounts/team-pg", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("one mount = %d body=%s", code, raw)
	}
	assertNoSecret(t, raw)
	var mount StorageMount
	decode(t, raw, &mount)
	if mount.Name != "team-pg" || mount.Engine != "postgres" || mount.Core {
		t.Fatalf("mount = %+v", mount)
	}
	code, raw = harness.storageCall(t, http.MethodGet, "/v1/storage/mounts/nope", nil, nil)
	if code != http.StatusNotFound {
		t.Fatalf("unknown mount = %d body=%s", code, raw)
	}
	if !strings.Contains(raw, storageCodeNotFound) {
		t.Fatalf("unknown mount code missing: %s", raw)
	}
}

// TestStorageProbe proves a success is 200 and a failed check is 503 with the
// redacted mount still in the body.
func TestStorageProbe(t *testing.T) {
	seam := newFakeStorage()
	harness := newStorageAPI(t, seam, superAdminPrincipal())
	code, raw := harness.storageCall(t, http.MethodPost, "/v1/storage/mounts/core-local/probe", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("probe = %d body=%s", code, raw)
	}
	assertNoSecret(t, raw)
	var body StorageProbeResponse
	decode(t, raw, &body)
	if body.Mount.Health != storagemount.HealthHealthy || body.Error != "" {
		t.Fatalf("probe body = %+v", body)
	}

	seam.mu.Lock()
	seam.probeErr = errors.New("connection refused by db.internal:5432")
	seam.mu.Unlock()
	code, raw = harness.storageCall(t, http.MethodPost, "/v1/storage/mounts/team-pg/probe", nil, nil)
	if code != http.StatusServiceUnavailable {
		t.Fatalf("failed probe = %d body=%s", code, raw)
	}
	assertNoSecret(t, raw)
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatalf("failed probe body: %v (%s)", err, raw)
	}
	if !strings.Contains(body.Error, "connection refused") || body.Code != storageCodeProbeFailed {
		t.Fatalf("failed probe body = %+v", body)
	}

	code, raw = harness.storageCall(t, http.MethodPost, "/v1/storage/mounts/nope/probe", nil, nil)
	if code != http.StatusNotFound {
		t.Fatalf("unknown mount probe = %d body=%s", code, raw)
	}
}

// TestStorageBindingsReadIsSorted proves GET returns the matrix in scope order
// with the global revision.
func TestStorageBindingsReadIsSorted(t *testing.T) {
	seam := newFakeStorage()
	harness := newStorageAPI(t, seam, superAdminPrincipal())
	code, raw := harness.storageCall(t, http.MethodGet, "/v1/storage/bindings", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("bindings = %d body=%s", code, raw)
	}
	assertNoSecret(t, raw)
	var body StorageBindings
	decode(t, raw, &body)
	if body.Revision != 1 || len(body.Bindings) != 3 {
		t.Fatalf("bindings = %+v", body)
	}
	for index, want := range []string{"board", "core", "superagent"} {
		if body.Bindings[index].Scope != want {
			t.Fatalf("bindings[%d] = %q, want %q", index, body.Bindings[index].Scope, want)
		}
	}
}

// TestStorageBindingsWrite proves a committed rebind answers the new revision,
// restartRequired and the committed matrix, records the audit action and passes
// the principal's actor name to the seam.
func TestStorageBindingsWrite(t *testing.T) {
	seam := newFakeStorage()
	harness := newStorageAPI(t, seam, superAdminPrincipal())
	code, raw := harness.storageCall(t, http.MethodPut, "/v1/storage/bindings",
		map[string]any{"bindings": map[string]string{"board": "core-local"}, "expectedRevision": 1}, nil)
	if code != http.StatusOK {
		t.Fatalf("bindings put = %d body=%s", code, raw)
	}
	assertNoSecret(t, raw)
	var body StorageBindingsWriteResponse
	decode(t, raw, &body)
	if body.Revision != 2 || !body.RestartRequired {
		t.Fatalf("write response = %+v", body)
	}
	byScope := map[string]string{}
	for _, binding := range body.Bindings {
		byScope[binding.Scope] = binding.Mount
	}
	if byScope[storageregistry.ScopeBoard] != "core-local" || byScope[storageregistry.ScopeCore] != "core-local" {
		t.Fatalf("committed matrix = %+v", byScope)
	}
	if seam.putCalls != 1 || seam.putExpected != 1 {
		t.Fatalf("seam put = %d expected=%d", seam.putCalls, seam.putExpected)
	}
	if want := "account:" + storageTestAccount.String(); seam.putActor != want {
		t.Fatalf("actor = %q, want %q", seam.putActor, want)
	}
}

// TestStorageBindingsWriteRefusals pins the four caller errors: core, a stale
// revision, an undeclared target and an empty body.
func TestStorageBindingsWriteRefusals(t *testing.T) {
	for _, tc := range []struct {
		name     string
		putErr   error
		body     any
		wantCode int
		wantMark string
	}{
		{
			name: "core", putErr: fmt.Errorf("%w: scope %q is fixed to storage.core_mount",
				storageregistry.ErrCoreImmutable, storageregistry.ScopeCore),
			body:     map[string]any{"bindings": map[string]string{"core": "team-pg"}, "expectedRevision": 1},
			wantCode: http.StatusBadRequest, wantMark: storageCodeCoreImmutable,
		},
		{
			name: "stale revision", putErr: fmt.Errorf("%w: have 2, expected 1",
				storageregistry.ErrRevisionConflict),
			body:     map[string]any{"bindings": map[string]string{"board": "core-local"}, "expectedRevision": 1},
			wantCode: http.StatusConflict, wantMark: storageCodeConflict,
		},
		{
			name: "undeclared target", putErr: fmt.Errorf("%w: scope %q targets mount %q, which the config does not declare",
				ErrStorageUndeclaredMount, storageregistry.ScopeBoard, "nope"),
			body:     map[string]any{"bindings": map[string]string{"board": "nope"}, "expectedRevision": 1},
			wantCode: http.StatusBadRequest, wantMark: storageCodeBadRequest,
		},
		{
			name: "invalid scope", putErr: fmt.Errorf("%w: %q (allowed: core, board, superagent)",
				storageregistry.ErrInvalidScope, "plugins"),
			body:     map[string]any{"bindings": map[string]string{"plugins": "core-local"}, "expectedRevision": 1},
			wantCode: http.StatusBadRequest, wantMark: storageCodeBadRequest,
		},
		{
			name:     "empty body",
			body:     map[string]any{"bindings": map[string]string{}, "expectedRevision": 1},
			wantCode: http.StatusBadRequest, wantMark: storageCodeBadRequest,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seam := newFakeStorage()
			seam.putErr = tc.putErr
			harness := newStorageAPI(t, seam, superAdminPrincipal())
			code, raw := harness.storageCall(t, http.MethodPut, "/v1/storage/bindings", tc.body, nil)
			if code != tc.wantCode {
				t.Fatalf("status = %d, want %d (body %s)", code, tc.wantCode, raw)
			}
			if !strings.Contains(raw, tc.wantMark) {
				t.Fatalf("body does not carry %q: %s", tc.wantMark, raw)
			}
			// A refusal must not commit: the seam reports zero successful
			// writes for the error cases and the empty body never reaches it.
			if tc.putErr != nil && seam.putCalls != 1 {
				t.Fatalf("seam put calls = %d, want 1", seam.putCalls)
			}
			if tc.putErr == nil && seam.putCalls != 0 {
				t.Fatal("an empty body reached the seam")
			}
		})
	}
}

// TestStorageBindingsWriteRejectsUnknownFields proves a typoed key is a 400, not
// a silently ignored field.
func TestStorageBindingsWriteRejectsUnknownFields(t *testing.T) {
	seam := newFakeStorage()
	harness := newStorageAPI(t, seam, superAdminPrincipal())
	code, raw := harness.storageCall(t, http.MethodPut, "/v1/storage/bindings",
		map[string]any{"bindings": map[string]string{"board": "core-local"}, "expected": 1}, nil)
	if code != http.StatusBadRequest {
		t.Fatalf("unknown field = %d body=%s", code, raw)
	}
	if seam.putCalls != 0 {
		t.Fatal("an unknown field reached the seam")
	}
}

// TestStorageNeverExposesADSN is the redaction sweep: every route's body is
// checked, including the probe failure and the write response.
func TestStorageNeverExposesADSN(t *testing.T) {
	seam := newFakeStorage()
	harness := newStorageAPI(t, seam, superAdminPrincipal())
	failures := 0
	check := func(label string, code int, raw string) {
		if code == 0 {
			t.Fatalf("%s answered no status", label)
		}
		assertNoSecret(t, raw)
		failures++
	}
	code, raw := harness.storageCall(t, http.MethodGet, "/v1/storage/engines", nil, nil)
	check("engines", code, raw)
	code, raw = harness.storageCall(t, http.MethodGet, "/v1/storage/mounts", nil, nil)
	check("mounts", code, raw)
	code, raw = harness.storageCall(t, http.MethodGet, "/v1/storage/mounts/team-pg", nil, nil)
	check("one mount", code, raw)
	code, raw = harness.storageCall(t, http.MethodPost, "/v1/storage/mounts/team-pg/probe", nil, nil)
	check("probe", code, raw)
	code, raw = harness.storageCall(t, http.MethodGet, "/v1/storage/bindings", nil, nil)
	check("bindings", code, raw)
	code, raw = harness.storageCall(t, http.MethodPut, "/v1/storage/bindings",
		map[string]any{"bindings": map[string]string{"board": "team-pg"}, "expectedRevision": 1}, nil)
	check("bindings put", code, raw)
	if failures != 6 {
		t.Fatalf("checked %d routes, want 6", failures)
	}
}

// TestStorageAuditOnWrite proves a committed rebind records the deployment-level
// super-admin audit action.
func TestStorageAuditOnWrite(t *testing.T) {
	seam := newFakeStorage()
	harness := newStorageAPI(t, seam, superAdminPrincipal())
	seam.putRevision = 9
	code, raw := harness.storageCall(t, http.MethodPut, "/v1/storage/bindings",
		map[string]any{"bindings": map[string]string{"board": "core-local"}, "expectedRevision": 1}, nil)
	if code != http.StatusOK {
		t.Fatalf("put = %d body=%s", code, raw)
	}
	audits := harness.access.superAdminAudits
	if len(audits) != 1 {
		t.Fatalf("super-admin audits = %d, want 1: %+v", len(audits), audits)
	}
	if audits[0].Action != "storage.bindings.put" {
		t.Fatalf("audit action = %q", audits[0].Action)
	}
	if audits[0].Principal.AccountID != storageTestAccount || !audits[0].Principal.IsSuperAdmin {
		t.Fatalf("audit principal = %+v", audits[0].Principal)
	}
	if revision, _ := audits[0].Detail["revision"].(int64); revision != 9 {
		t.Fatalf("audit detail = %+v", audits[0].Detail)
	}
}

// TestStorageAuditFailureIsReported proves a committed rebind whose audit row
// could not be written is a 500: the trail may not go missing silently.
func TestStorageAuditFailureIsReported(t *testing.T) {
	seam := newFakeStorage()
	harness := newStorageAPI(t, seam, superAdminPrincipal())
	harness.access.auditErr = errors.New("audit store unavailable")
	code, raw := harness.storageCall(t, http.MethodPut, "/v1/storage/bindings",
		map[string]any{"bindings": map[string]string{"board": "core-local"}, "expectedRevision": 1}, nil)
	if code != http.StatusInternalServerError {
		t.Fatalf("audit failure = %d body=%s", code, raw)
	}
	if seam.putCalls != 1 {
		t.Fatalf("seam put calls = %d, want the write attempted once", seam.putCalls)
	}
}
