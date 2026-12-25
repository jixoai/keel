package harnessapi

// PATCH /v1/accounts/{id} on the SQLite backend (change keel-admin-parity).
//
// The audit row and the display_name write commit in one tenant transaction,
// which SQLite can observe without PostgreSQL: the fixture runs the real store,
// the real handler and a principal-injecting server, and asserts that the
// account row and its account.updated event are always both present.

import (
	"bytes"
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
	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/store"
)

// patchAccountEnv is the SQLite fixture: one tenant, a tenant-admin caller and
// one account with no account.manage grant.
type patchAccountEnv struct {
	t        *testing.T
	st       *store.Store
	tenant   uuid.UUID
	admin    store.AccountRecord
	limited  store.AccountRecord
	other    store.AccountRecord
	otherTen uuid.UUID
	server   *httptest.Server
}

func newPatchAccountEnv(t *testing.T) *patchAccountEnv {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "accounts.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "patch-"+tenant.String()[:8]); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if err := accesswire.EnsureBuiltinGroups(ctx, st, tenant); err != nil {
		t.Fatalf("seed builtin groups: %v", err)
	}
	makeAccount := func(name, kind string) store.AccountRecord {
		t.Helper()
		account, err := st.CreateAccount(ctx, store.AccountRecord{
			TenantID: tenant, ID: uuid.New(), Username: name + "-" + tenant.String()[:8],
			DisplayName: name, Kind: kind,
		})
		if err != nil {
			t.Fatalf("create account %s: %v", name, err)
		}
		return account
	}
	env := &patchAccountEnv{
		t: t, st: st, tenant: tenant,
		admin:   makeAccount("admin", "human"),
		limited: makeAccount("limited", "human"),
	}
	// The admin holds the built-in tenant-admin preset (all tenant-scope keys);
	// limited holds only account.read, so a write is a missing_grant denial.
	if _, err := st.AddPermissionGroupMember(ctx, tenant,
		access.BuiltinGroupID(tenant, "tenant-admin"), env.admin.ID, env.admin.ID); err != nil {
		t.Fatalf("add admin to tenant-admin: %v", err)
	}
	if _, err := st.CreatePermissionGrant(ctx, store.PermissionGrantRecord{
		TenantID: tenant, ID: uuid.New(), SubjectType: store.PermissionSubjectAccount,
		SubjectID: env.limited.ID, PermissionKey: access.KeyAccountRead,
		Scope: string(access.ScopeTenant), GrantedBy: env.admin.ID,
	}); err != nil {
		t.Fatalf("grant account.read to limited: %v", err)
	}
	env.otherTen = uuid.New()
	if created, err := st.CreateTenantReport(ctx, env.otherTen, "patch-other-"+env.otherTen.String()[:8]); err != nil || !created {
		t.Fatalf("create other tenant: created=%v err=%v", created, err)
	}
	env.other, err = st.CreateAccount(ctx, store.AccountRecord{
		TenantID: env.otherTen, ID: uuid.New(), Username: "outsider-" + env.otherTen.String()[:8],
		DisplayName: "Outsider", Kind: "human",
	})
	if err != nil {
		t.Fatalf("create outsider: %v", err)
	}
	bridge, err := accesswire.NewBridge(st, testLogger())
	if err != nil {
		t.Fatalf("bridge: %v", err)
	}
	api := New(Config{Identity: st, Access: bridge, Logger: testLogger()})
	env.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := r.Header.Get("X-Test-Account")
		accountID, err := uuid.Parse(raw)
		if err != nil {
			t.Fatalf("X-Test-Account must be a uuid: %q", raw)
		}
		principal := auth.Principal{
			Kind: auth.PrincipalHuman, TenantID: tenant, AccountID: accountID,
			IsSuperAdmin: r.Header.Get("X-Test-Super") == "1",
		}
		r.Header.Del("X-Test-Account")
		r.Header.Del("X-Test-Super")
		r.Header.Set("X-Tenant-ID", tenant.String())
		api.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), principal)))
	}))
	t.Cleanup(env.server.Close)
	return env
}

func (e *patchAccountEnv) patch(account store.AccountRecord, targetID string, body any) (int, map[string]any) {
	e.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		e.t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPatch, e.server.URL+"/v1/accounts/"+targetID, bytes.NewReader(raw))
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-Account", account.ID.String())
	res, err := e.server.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	var decoded map[string]any
	if err := json.NewDecoder(res.Body).Decode(&decoded); err != nil {
		e.t.Fatalf("decode: %v", err)
	}
	return res.StatusCode, decoded
}

func TestPatchAccountDisplayNameSQLite(t *testing.T) {
	env := newPatchAccountEnv(t)
	ctx := context.Background()

	status, body := env.patch(env.admin, env.limited.ID.String(), map[string]any{"displayName": "Limited One"})
	wantStatus(t, status, body, http.StatusOK, "rename")
	account, _ := body["account"].(map[string]any)
	if account["displayName"] != "Limited One" {
		t.Fatalf("account = %v", account)
	}
	if account["username"] != env.limited.Username || account["kind"] != "human" {
		t.Fatalf("identity facts changed: %v", account)
	}
	// The projection never carries credential material.
	for _, forbidden := range []string{"passwordHash", "password_hash", "salt", "token", "sessionId"} {
		if _, present := account[forbidden]; present {
			t.Fatalf("rename response exposed %q: %v", forbidden, account)
		}
	}

	returned := account["updatedAt"]
	status, body = env.patch(env.admin, env.limited.ID.String(), map[string]any{"displayName": "Limited One"})
	wantStatus(t, status, body, http.StatusOK, "idempotent rename")
	again, _ := body["account"].(map[string]any)
	// Idempotency is the terminal fact, not the timestamp: the name and the
	// other identity fields are unchanged, while updated_at advances because a
	// write (and its audit row) really happened both times.
	if again["displayName"] != "Limited One" || again["username"] != env.limited.Username ||
		again["kind"] != "human" {
		t.Fatalf("second rename = %v", again)
	}
	first, err := time.Parse(time.RFC3339Nano, stringOf(returned))
	if err != nil {
		t.Fatalf("first updatedAt %v: %v", returned, err)
	}
	second, err := time.Parse(time.RFC3339Nano, stringOf(again["updatedAt"]))
	if err != nil {
		t.Fatalf("second updatedAt %v: %v", again["updatedAt"], err)
	}
	if second.Before(first) {
		t.Fatalf("updatedAt went backwards: %v then %v", first, second)
	}

	// Both PATCH calls produced exactly one account.updated each, and the
	// display_name write is durable and paired with its audit row.
	events, err := env.st.ListAuthEvents(ctx, env.tenant,
		store.AuthEventFilter{Kind: store.AuthEventAccountUpdated}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("account.updated rows = %d, want 2", len(events))
	}
	for _, event := range events {
		if event.Detail["username"] != env.limited.Username || event.Detail["display_name"] != "Limited One" {
			t.Fatalf("audit detail = %+v", event.Detail)
		}
		if event.AccountID == nil || *event.AccountID != env.limited.ID {
			t.Fatalf("audit subject = %v, want the renamed account", event.AccountID)
		}
		if event.ActorAccountID == nil || *event.ActorAccountID != env.admin.ID {
			t.Fatalf("audit actor = %v, want the admin", event.ActorAccountID)
		}
	}
	stored, err := env.st.GetAccount(ctx, env.tenant, env.limited.ID)
	if err != nil || stored.DisplayName != "Limited One" {
		t.Fatalf("stored account = %+v err=%v", stored, err)
	}

	// No account.manage: denied before the row is read.
	forbiddenStatus, forbiddenBody := env.patch(env.limited, env.admin.ID.String(), map[string]any{"displayName": "Hijack"})
	wantReason(t, forbiddenStatus, forbiddenBody, http.StatusForbidden, access.ReasonMissingGrant, "limited renames admin")

	// Another tenant's account is indistinguishable from a missing one.
	status, body = env.patch(env.admin, env.other.ID.String(), map[string]any{"displayName": "Hijack"})
	wantStatus(t, status, body, http.StatusNotFound, "cross-tenant rename")
	if body["code"] != "not_found" {
		t.Fatalf("cross-tenant code = %v", body)
	}

	// uuid.Nil and non-UUID path ids are usage errors, not lookups.
	status, body = env.patch(env.admin, uuid.Nil.String(), map[string]any{"displayName": "Nobody"})
	wantStatus(t, status, body, http.StatusBadRequest, "nil account id")
	if body["code"] != "invalid_account_id" {
		t.Fatalf("nil id code = %v", body)
	}
	status, body = env.patch(env.admin, "not-a-uuid", map[string]any{"displayName": "Nobody"})
	wantStatus(t, status, body, http.StatusBadRequest, "malformed account id")

	// Empty, whitespace-only, absent and unknown fields all refuse without a write.
	for name, request := range map[string]any{
		"empty":      map[string]any{"displayName": ""},
		"whitespace": map[string]any{"displayName": "   "},
		"absent":     map[string]any{},
		"unknown":    map[string]any{"username": "renamed"},
	} {
		status, body = env.patch(env.admin, env.limited.ID.String(), request)
		wantStatus(t, status, body, http.StatusBadRequest, "validation: "+name)
		if name == "empty" || name == "whitespace" || name == "absent" {
			fields, _ := body["fields"].([]any)
			if len(fields) == 0 {
				t.Fatalf("%s: no field error: %v", name, body)
			}
			first, _ := fields[0].(map[string]any)
			if first["code"] != "missing_display_name" {
				t.Fatalf("%s: field code = %v", name, first)
			}
		}
	}
	// A refused write leaves the stored name alone.
	stored, err = env.st.GetAccount(ctx, env.tenant, env.limited.ID)
	if err != nil || stored.DisplayName != "Limited One" {
		t.Fatalf("stored after refusals = %+v err=%v", stored, err)
	}
	if events, err := env.st.ListAuthEvents(ctx, env.tenant,
		store.AuthEventFilter{Kind: store.AuthEventAccountUpdated}, 0); err != nil || len(events) != 2 {
		t.Fatalf("refusals wrote audit rows: %d err=%v", len(events), err)
	}

	// Unknown fields are refused by name, which is what keeps username/kind out.
	status, body = env.patch(env.admin, env.limited.ID.String(), map[string]any{
		"displayName": "Fine", "kind": "service",
	})
	wantStatus(t, status, body, http.StatusBadRequest, "kind is not writable")
	if message := stringOf(body["error"]); !strings.Contains(message, "unknown field") {
		t.Fatalf("unknown-field message = %q", message)
	}
}
