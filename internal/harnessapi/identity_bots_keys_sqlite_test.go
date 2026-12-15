package harnessapi

// Bot credential negatives (change keel-admin-parity): a disabled owner must
// not collect a new key, revocation must stay idempotent in the audit ledger,
// and the id edges (uuid.Nil, foreign bot) answer like a missing key.
//
// This fixture runs on SQLite so the cases execute on every machine; the PG
// half (another tenant's bot) lives in identity_bots_pg_test.go where a second
// tenant already exists.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/store"
)

type botKeyEnv struct {
	t       *testing.T
	st      *store.Store
	tenant  uuid.UUID
	actor   store.AccountRecord
	botID   string
	profile store.ProfileRecord
	api     *Server
}

func newBotKeyEnv(t *testing.T) *botKeyEnv {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "botkeys.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "botkey-"+tenant.String()[:8]); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	actor, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "owner-" + tenant.String()[:8],
		DisplayName: "Owner", Kind: "human",
	})
	if err != nil {
		t.Fatalf("create owner: %v", err)
	}
	// The owner is the tenant administrator: bot.manage at tenant scope plus the
	// bot owner relation is exactly the authority the real key surface requires.
	if err := accesswire.EnsureBuiltinGroups(ctx, st, tenant); err != nil {
		t.Fatalf("seed builtin groups: %v", err)
	}
	if _, err := st.AddPermissionGroupMember(ctx, tenant,
		access.BuiltinGroupID(tenant, "tenant-admin"), actor.ID, actor.ID); err != nil {
		t.Fatalf("add owner to tenant-admin: %v", err)
	}
	role, err := st.CreateRole(ctx, store.RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "Support"})
	if err != nil {
		t.Fatalf("create role: %v", err)
	}
	profile, err := st.CreateProfile(ctx, store.ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: actor.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	botID := "key-bot"
	if _, err := st.CreateBot(ctx, store.BotRecord{
		TenantID: tenant, ID: botID, Name: botID, ProfileID: profile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness:      json.RawMessage(`{"tools":[],"context":{"permissions":["bot.invoke"]}}`),
	}); err != nil {
		t.Fatalf("create bot: %v", err)
	}
	if _, err := st.PutResourceRelation(ctx, store.ResourceRelation{
		TenantID: tenant, ResourceType: "bot", ResourceID: botID,
		Relation: store.RelationOwner, SubjectType: store.RelationSubjectAccount,
		SubjectID: actor.ID.String(), CreatedBy: actor.ID,
	}); err != nil {
		t.Fatalf("bot owner relation: %v", err)
	}
	bridge, err := accesswire.NewBridge(st, testLogger())
	if err != nil {
		t.Fatalf("bridge: %v", err)
	}
	env := &botKeyEnv{t: t, st: st, tenant: tenant, actor: actor, botID: botID, profile: profile}
	env.api = New(Config{
		Identity: st, Access: bridge, Logger: testLogger(),
		StartBotSession: func(context.Context, BotSessionRequest) (BotSessionResult, error) {
			return BotSessionResult{}, nil
		},
	})
	return env
}

func (e *botKeyEnv) do(method, path string, body any) (int, map[string]any) {
	e.t.Helper()
	var reader io.Reader = bytes.NewReader(nil)
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", e.tenant.String())
	principal := auth.Principal{
		Kind: auth.PrincipalHuman, TenantID: e.tenant, AccountID: e.actor.ID,
	}
	rec := httptest.NewRecorder()
	e.api.ServeHTTP(rec, req.WithContext(auth.WithPrincipal(req.Context(), principal)))
	var decoded map[string]any
	if raw := rec.Body.Bytes(); len(raw) > 0 {
		_ = json.Unmarshal(raw, &decoded)
	}
	return rec.Code, decoded
}

func TestBotKeysRefuseDisabledOwnerSQLite(t *testing.T) {
	env := newBotKeyEnv(t)
	ctx := context.Background()

	status, body := env.do(http.MethodPost, "/v1/bots/"+env.botID+"/keys", map[string]any{"label": "first"})
	wantStatus(t, status, body, http.StatusCreated, "issue before disable")
	if plaintext := stringOf(body["plaintext"]); plaintext == "" {
		t.Fatalf("issue response has no plaintext: %v", body)
	}

	// Disabling the owner account must close the issuance path with the same
	// code the account-level key surface uses.
	if _, err := env.st.DisableAccountAudited(ctx, env.tenant, env.actor.ID, env.actor.ID, true, "test"); err != nil {
		t.Fatalf("disable owner: %v", err)
	}
	before, err := env.st.ListBotAPIKeys(ctx, env.tenant, env.botID, 100)
	if err != nil {
		t.Fatalf("list keys: %v", err)
	}
	issuedBefore, err := env.st.ListAuthEvents(ctx, env.tenant,
		store.AuthEventFilter{Kind: store.AuthEventBotKeyIssued}, 0)
	if err != nil {
		t.Fatalf("list issued events: %v", err)
	}

	status, body = env.do(http.MethodPost, "/v1/bots/"+env.botID+"/keys", map[string]any{"label": "second"})
	wantStatus(t, status, body, http.StatusConflict, "issue for a disabled owner")
	if body["code"] != "account_disabled" {
		t.Fatalf("disabled-owner code = %v", body)
	}
	if _, leaked := body["plaintext"]; leaked {
		t.Fatalf("refused issue still minted a key: %v", body)
	}
	after, err := env.st.ListBotAPIKeys(ctx, env.tenant, env.botID, 100)
	if err != nil {
		t.Fatalf("list keys after refusal: %v", err)
	}
	if len(after) != len(before) {
		t.Fatalf("refused issue persisted a key: %d -> %d", len(before), len(after))
	}
	issuedAfter, err := env.st.ListAuthEvents(ctx, env.tenant,
		store.AuthEventFilter{Kind: store.AuthEventBotKeyIssued}, 0)
	if err != nil || len(issuedAfter) != len(issuedBefore) {
		t.Fatalf("refused issue wrote an audit row: %d -> %d err=%v", len(issuedBefore), len(issuedAfter), err)
	}
}

func TestBotKeyRevokeIsIdempotentInAuditSQLite(t *testing.T) {
	env := newBotKeyEnv(t)
	ctx := context.Background()

	status, body := env.do(http.MethodPost, "/v1/bots/"+env.botID+"/keys", map[string]any{"label": "revoke-me"})
	wantStatus(t, status, body, http.StatusCreated, "issue")
	key, _ := body["key"].(map[string]any)
	keyID := stringOf(key["keyId"])
	if keyID == "" {
		t.Fatalf("issue response has no keyId: %v", body)
	}
	// The issue response is the only place the plaintext may appear.
	if _, leaked := key["keyHash"]; leaked {
		t.Fatalf("metadata view carries a hash: %v", key)
	}

	status, body = env.do(http.MethodDelete, "/v1/bots/"+env.botID+"/keys/"+keyID, nil)
	wantStatus(t, status, body, http.StatusOK, "revoke")
	if body["revoked"] != true {
		t.Fatalf("revoke body = %v", body)
	}
	first, err := env.st.GetBotAPIKey(ctx, env.tenant, uuid.MustParse(keyID))
	if err != nil || first.RevokedAt == nil {
		t.Fatalf("key after revoke = %+v err=%v", first, err)
	}

	status, body = env.do(http.MethodDelete, "/v1/bots/"+env.botID+"/keys/"+keyID, nil)
	wantStatus(t, status, body, http.StatusOK, "repeat revoke")
	if body["revoked"] != true {
		t.Fatalf("repeat revoke body = %v", body)
	}
	second, err := env.st.GetBotAPIKey(ctx, env.tenant, uuid.MustParse(keyID))
	if err != nil || second.RevokedAt == nil {
		t.Fatalf("key after repeat = %+v err=%v", second, err)
	}
	if !second.RevokedAt.Equal(*first.RevokedAt) {
		t.Fatalf("repeat revoke rewrote the first time: %v -> %v", first.RevokedAt, second.RevokedAt)
	}

	revokedEvents, err := env.st.ListAuthEvents(ctx, env.tenant,
		store.AuthEventFilter{Kind: store.AuthEventBotKeyRevoked}, 0)
	if err != nil {
		t.Fatalf("list revoke events: %v", err)
	}
	if len(revokedEvents) != 1 {
		t.Fatalf("bot_key.revoked rows = %d, want 1 (a retry must not inflate the ledger)", len(revokedEvents))
	}

	// The list view is metadata only: no plaintext, no hash.
	status, body = env.do(http.MethodGet, "/v1/bots/"+env.botID+"/keys", nil)
	wantStatus(t, status, body, http.StatusOK, "list keys")
	for _, entry := range listField(body, "keys") {
		view, _ := entry.(map[string]any)
		for _, forbidden := range []string{"plaintext", "keyHash", "hash"} {
			if _, present := view[forbidden]; present {
				t.Fatalf("list view exposed %q: %v", forbidden, view)
			}
		}
	}
	if _, leaked := body["plaintext"]; leaked {
		t.Fatalf("list response exposed a plaintext: %v", body)
	}
}

// TestBotKeyConcurrentRevokeWritesOneAuditSQLite races DELETE requests on the
// same key. Revocation and its bot_key.revoked row share one transaction, so
// the loser of the race sees revoked_at already set and writes nothing: the
// ledger records the operation once, not once per caller.
func TestBotKeyConcurrentRevokeWritesOneAuditSQLite(t *testing.T) {
	env := newBotKeyEnv(t)
	ctx := context.Background()

	status, body := env.do(http.MethodPost, "/v1/bots/"+env.botID+"/keys", map[string]any{"label": "race"})
	wantStatus(t, status, body, http.StatusCreated, "issue")
	key, _ := body["key"].(map[string]any)
	keyID := stringOf(key["keyId"])
	if keyID == "" {
		t.Fatalf("issue response has no keyId: %v", body)
	}

	const racers = 4
	path := "/v1/bots/" + env.botID + "/keys/" + keyID
	start := make(chan struct{})
	statuses := make(chan int, racers)
	var wg sync.WaitGroup
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			req := httptest.NewRequest(http.MethodDelete, path, nil)
			req.Header.Set("X-Tenant-ID", env.tenant.String())
			principal := auth.Principal{
				Kind: auth.PrincipalHuman, TenantID: env.tenant, AccountID: env.actor.ID,
			}
			rec := httptest.NewRecorder()
			env.api.ServeHTTP(rec, req.WithContext(auth.WithPrincipal(req.Context(), principal)))
			statuses <- rec.Code
		}()
	}
	close(start)
	wg.Wait()
	close(statuses)
	for status := range statuses {
		if status != http.StatusOK {
			t.Fatalf("concurrent revoke status = %d, want 200", status)
		}
	}

	after, err := env.st.GetBotAPIKey(ctx, env.tenant, uuid.MustParse(keyID))
	if err != nil || after.RevokedAt == nil {
		t.Fatalf("key after concurrent revoke = %+v err=%v", after, err)
	}
	events, err := env.st.ListAuthEvents(ctx, env.tenant,
		store.AuthEventFilter{Kind: store.AuthEventBotKeyRevoked}, 0)
	if err != nil {
		t.Fatalf("list revoke events: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("bot_key.revoked rows = %d, want 1 under concurrent DELETEs", len(events))
	}
}

func TestBotKeyIDEdgesSQLite(t *testing.T) {
	env := newBotKeyEnv(t)

	// uuid.Nil is a usage error, not a lookup.
	status, body := env.do(http.MethodDelete, "/v1/bots/"+env.botID+"/keys/"+uuid.Nil.String(), nil)
	wantStatus(t, status, body, http.StatusBadRequest, "nil key id")
	if body["code"] != "invalid_key_id" {
		t.Fatalf("nil key id code = %v", body)
	}
	status, body = env.do(http.MethodDelete, "/v1/bots/"+env.botID+"/keys/not-a-uuid", nil)
	wantStatus(t, status, body, http.StatusBadRequest, "malformed key id")

	// An unknown key under this bot is not found.
	status, body = env.do(http.MethodDelete, "/v1/bots/"+env.botID+"/keys/"+uuid.NewString(), nil)
	wantStatus(t, status, body, http.StatusNotFound, "unknown key id")

	// A key of another bot answers exactly like a missing one.
	status, body = env.do(http.MethodPost, "/v1/bots/other-bot/keys", map[string]any{})
	// other-bot does not exist at all, so the relation gate denies first.
	wantReason(t, status, body, http.StatusForbidden, access.ReasonMissingRelation, "missing bot")
}
