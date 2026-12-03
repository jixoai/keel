//go:build sqlite

package harnessapi

// The inline Bot identity create on the HTTP surface: one request writes the
// account, persona Role, Profile, Bot and owner relation. The SQLite store
// makes the transaction and rollback observable without PostgreSQL.
import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/store"
)

func postBot(t *testing.T, api *Server, tenant uuid.UUID, body any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/bots", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", tenant.String())
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	return rec
}

func TestInlineBotCreateWritesIdentityAndRollsBackConflict(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "control.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "inline-bot-"+tenant.String()[:8]); err != nil || !created {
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

	username := "sprite-inline-" + tenant.String()[:8]
	first := postBot(t, api, tenant, map[string]any{
		"botId":     "bot-inline-test",
		"name":      "Sprite One",
		"modelKind": "text",
		"defaultModel": map[string]any{
			"providerId": "magic", "modelId": "qwen",
		},
		"harness": map[string]any{
			"tools": []string{}, "context": map[string]any{"instruction": "", "permissions": []string{}},
		},
		"account": map[string]any{"username": username, "displayName": "Sprite One"},
		"persona": map[string]any{"name": "Sprite One", "instruction": "# Persona\nBe precise."},
	})
	if first.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", first.Code, first.Body.String())
	}
	var created struct {
		Bot struct {
			BotID     string `json:"botId"`
			ProfileID string `json:"profileId"`
			AccountID string `json:"accountId"`
		} `json:"bot"`
		AccountID string `json:"accountId"`
		ProfileID string `json:"profileId"`
		RoleID    string `json:"roleId"`
	}
	if err := json.Unmarshal(first.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Bot.BotID == "" || created.Bot.ProfileID != created.ProfileID ||
		created.Bot.AccountID != created.AccountID {
		t.Fatalf("created identity = %+v", created)
	}
	accountID, _ := uuid.Parse(created.AccountID)
	profileID, _ := uuid.Parse(created.ProfileID)
	roleID, _ := uuid.Parse(created.RoleID)
	storedAccount, err := st.GetAccount(ctx, tenant, accountID)
	if err != nil || storedAccount.Kind != "bot" || storedAccount.PasswordHash != "" {
		t.Fatalf("stored account = %+v err=%v", storedAccount, err)
	}
	storedProfile, err := st.GetProfile(ctx, tenant, profileID)
	if err != nil || storedProfile.AccountID != accountID || storedProfile.RoleID != roleID {
		t.Fatalf("stored profile = %+v err=%v", storedProfile, err)
	}
	storedRole, err := st.GetRole(ctx, tenant, roleID)
	if err != nil || storedRole.Instruction != "# Persona\nBe precise." {
		t.Fatalf("stored role = %+v err=%v", storedRole, err)
	}
	if held, err := st.HasResourceRelation(ctx, tenant, "bot", created.Bot.BotID,
		store.RelationOwner, store.RelationSubjectAccount, accountID.String()); err != nil || !held {
		t.Fatalf("owner relation held=%v err=%v", held, err)
	}
	events, err := st.ListAuthEvents(ctx, tenant, store.AuthEventFilter{
		AccountID: accountID, Kind: store.AuthEventAccountCreated,
	}, 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("account.created events = %d err=%v", len(events), err)
	}

	// A validation failure is answered before the transaction; no Account, Role,
	// Profile or Bot may remain.
	invalid := postBot(t, api, tenant, map[string]any{
		"name":      "Invalid Sprite",
		"modelKind": "text",
		"defaultModel": map[string]any{
			"providerId": "magic", "modelId": "qwen",
		},
		"harness": map[string]any{
			"tools": []string{}, "context": map[string]any{"instruction": "", "permissions": []string{}},
		},
		"account": map[string]any{"username": "bad name", "displayName": "Invalid"},
		"persona": map[string]any{"name": "Invalid", "instruction": "x"},
	})
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("invalid account status = %d body=%s", invalid.Code, invalid.Body.String())
	}
	if afterBadName, err := st.ListAccounts(ctx, tenant, 100); err != nil || len(afterBadName) != 2 {
		t.Fatalf("accounts after 400 = %d err=%v", len(afterBadName), err)
	}
	if afterBadName, err := st.ListBots(ctx, tenant, true, 100); err != nil || len(afterBadName) != 1 {
		t.Fatalf("bots after 400 = %d err=%v", len(afterBadName), err)
	}
	if afterBadName, err := st.ListRoles(ctx, tenant, 100); err != nil || len(afterBadName) != 1 {
		t.Fatalf("roles after 400 = %d err=%v", len(afterBadName), err)
	}
	if afterBadName, err := st.ListProfiles(ctx, tenant, 100); err != nil || len(afterBadName) != 1 {
		t.Fatalf("profiles after 400 = %d err=%v", len(afterBadName), err)
	}

	// The inline branch writes Account/Role/Profile: bot.create alone is not
	// enough. Each missing document key answers 403 with its own requiredKey.
	for index, key := range []string{access.KeyAccountManage, access.KeyRoleManage, access.KeyProfileManage} {
		fa.decisions = map[string]access.Decision{
			key: {Allow: false, Key: key, Reason: access.ReasonMissingGrant, Detail: "test denial"},
		}
		denied := postBot(t, api, tenant, map[string]any{
			"name":      "Denied " + key,
			"modelKind": "text",
			"defaultModel": map[string]any{
				"providerId": "magic", "modelId": "qwen",
			},
			"harness": map[string]any{
				"tools": []string{}, "context": map[string]any{"instruction": "", "permissions": []string{}},
			},
			"account": map[string]any{"username": username + "-denied-" + string(rune('a'+index))},
			"persona": map[string]any{"name": "Denied", "instruction": "x"},
		})
		if denied.Code != http.StatusForbidden {
			t.Fatalf("denied %s status = %d body=%s", key, denied.Code, denied.Body.String())
		}
		var body struct {
			RequiredKey string `json:"requiredKey"`
		}
		if err := json.Unmarshal(denied.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.RequiredKey != key {
			t.Fatalf("denied %s requiredKey = %q", key, body.RequiredKey)
		}
	}
	// Identity-only is not enough either: the first gate is bot.create, so a
	// caller holding account.manage/role.manage/profile.manage but not
	// bot.create must be refused before any identity row is written.
	fa.decisions = map[string]access.Decision{
		access.KeyBotCreate: {Allow: false, Key: access.KeyBotCreate, Reason: access.ReasonMissingGrant, Detail: "test denial"},
	}
	identityOnly := postBot(t, api, tenant, map[string]any{
		"name":      "Identity Only",
		"modelKind": "text",
		"defaultModel": map[string]any{
			"providerId": "magic", "modelId": "qwen",
		},
		"harness": map[string]any{
			"tools": []string{}, "context": map[string]any{"instruction": "", "permissions": []string{}},
		},
		"account": map[string]any{"username": username + "-identity-only", "displayName": "Identity Only"},
		"persona": map[string]any{"name": "Identity Only", "instruction": "x"},
	})
	if identityOnly.Code != http.StatusForbidden {
		t.Fatalf("identity-only status = %d body=%s", identityOnly.Code, identityOnly.Body.String())
	}
	var identityBody struct {
		RequiredKey string `json:"requiredKey"`
	}
	if err := json.Unmarshal(identityOnly.Body.Bytes(), &identityBody); err != nil {
		t.Fatal(err)
	}
	if identityBody.RequiredKey != access.KeyBotCreate {
		t.Fatalf("identity-only requiredKey = %q, want %q", identityBody.RequiredKey, access.KeyBotCreate)
	}
	fa.decisions = nil

	// A second request with the same username but a different Bot name loses the
	// uniqueness race; the transaction rolls back and the response names the
	// username field.
	second := postBot(t, api, tenant, map[string]any{
		"name":      "Sprite Two",
		"modelKind": "text",
		"defaultModel": map[string]any{
			"providerId": "magic", "modelId": "qwen",
		},
		"harness": map[string]any{
			"tools": []string{}, "context": map[string]any{"instruction": "", "permissions": []string{}},
		},
		"account": map[string]any{"username": username, "displayName": "Sprite Two"},
		"persona": map[string]any{"name": "Sprite Two", "instruction": "Be brief."},
	})
	if second.Code != http.StatusConflict {
		t.Fatalf("duplicate status = %d body=%s", second.Code, second.Body.String())
	}
	var conflict struct {
		Fields []struct {
			Field string `json:"field"`
		} `json:"fields"`
	}
	if err := json.Unmarshal(second.Body.Bytes(), &conflict); err != nil {
		t.Fatal(err)
	}
	if len(conflict.Fields) != 1 || conflict.Fields[0].Field != "username" {
		t.Fatalf("conflict fields = %+v body=%s", conflict.Fields, second.Body.String())
	}

	// A duplicate Bot handle is named as botId, not username.
	third := postBot(t, api, tenant, map[string]any{
		"botId":     "bot-inline-test",
		"name":      "Sprite Three",
		"modelKind": "text",
		"defaultModel": map[string]any{
			"providerId": "magic", "modelId": "qwen",
		},
		"harness": map[string]any{
			"tools": []string{}, "context": map[string]any{"instruction": "", "permissions": []string{}},
		},
		"account": map[string]any{"username": username + "-two", "displayName": "Sprite Three"},
		"persona": map[string]any{"name": "Sprite Three", "instruction": "Be brief."},
	})
	if third.Code != http.StatusConflict {
		t.Fatalf("duplicate handle status = %d body=%s", third.Code, third.Body.String())
	}
	var handleConflict struct {
		Fields []struct {
			Field string `json:"field"`
		} `json:"fields"`
	}
	if err := json.Unmarshal(third.Body.Bytes(), &handleConflict); err != nil {
		t.Fatal(err)
	}
	if len(handleConflict.Fields) != 1 || handleConflict.Fields[0].Field != "botId" {
		t.Fatalf("handle conflict fields = %+v body=%s", handleConflict.Fields, third.Body.String())
	}

	// A PATCH cannot smuggle create-only identity fields.
	patchBody := []byte(`{"name":"Renamed","account":{"username":"sneaky"},"persona":{"instruction":"x"}}`)
	patchReq := httptest.NewRequest(http.MethodPatch, "/v1/bots/bot-inline-test", bytes.NewReader(patchBody))
	patchReq.Header.Set("Content-Type", "application/json")
	patchReq.Header.Set("X-Tenant-ID", tenant.String())
	patchRec := httptest.NewRecorder()
	api.ServeHTTP(patchRec, patchReq)
	if patchRec.Code != http.StatusBadRequest {
		t.Fatalf("PATCH identity status = %d body=%s", patchRec.Code, patchRec.Body.String())
	}

	bots, err := st.ListBots(ctx, tenant, true, 100)
	if err != nil || len(bots) != 1 {
		t.Fatalf("bots after rollback = %d err=%v", len(bots), err)
	}
	accounts, err := st.ListAccounts(ctx, tenant, 100)
	if err != nil || len(accounts) != 2 { // actor + one Bot account
		t.Fatalf("accounts after rollback = %d err=%v", len(accounts), err)
	}
}

func TestRemoveBuiltinMembershipRequiresGrantable(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "control.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "remove-member-"+tenant.String()[:8]); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if err := accesswire.EnsureBuiltinGroups(ctx, st, tenant); err != nil {
		t.Fatal(err)
	}
	actor, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "admin-" + tenant.String()[:8],
		DisplayName: "Admin", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	superGroup := access.BuiltinGroupID(tenant, "super-admin")
	if _, err := st.AddPermissionGroupMember(ctx, tenant, superGroup, actor.ID, actor.ID); err != nil {
		t.Fatal(err)
	}
	fa := &fakeAccess{principal: access.Principal{TenantID: tenant, AccountID: actor.ID}}
	api := New(Config{Identity: st, Access: fa, Logger: testLogger()})
	remove := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodDelete,
			"/v1/accounts/"+actor.ID.String()+"/groups/"+superGroup.String(), nil)
		req.Header.Set("X-Tenant-ID", tenant.String())
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, req)
		return rec
	}
	removeFromGroupPage := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodDelete,
			"/v1/permission-groups/"+superGroup.String()+"/members/"+actor.ID.String(), nil)
		req.Header.Set("X-Tenant-ID", tenant.String())
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, req)
		return rec
	}
	fa.canGrantErr = errors.New("grant exceeds own")
	denied := remove()
	if denied.Code != http.StatusForbidden {
		t.Fatalf("low authority account remove status = %d body=%s", denied.Code, denied.Body.String())
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(denied.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != "grant_exceeds_own" {
		t.Fatalf("low authority account code = %q body=%s", body.Code, denied.Body.String())
	}
	// The group page route applies the same check before the store write.
	groupDenied := removeFromGroupPage()
	if groupDenied.Code != http.StatusForbidden {
		t.Fatalf("low authority group remove status = %d body=%s", groupDenied.Code, groupDenied.Body.String())
	}
	if err := json.Unmarshal(groupDenied.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != "grant_exceeds_own" {
		t.Fatalf("low authority group code = %q body=%s", body.Code, groupDenied.Body.String())
	}
	if held, err := st.PermissionGroupMembership(ctx, tenant, superGroup, actor.ID); err != nil || !held {
		t.Fatalf("membership removed by denied write held=%v err=%v", held, err)
	}
	fa.canGrantErr = nil
	allowed := remove()
	if allowed.Code != http.StatusOK {
		t.Fatalf("high authority remove status = %d body=%s", allowed.Code, allowed.Body.String())
	}
	if held, err := st.PermissionGroupMembership(ctx, tenant, superGroup, actor.ID); err != nil || held {
		t.Fatalf("membership still held=%v err=%v", held, err)
	}
}

func TestAccountCreateConflictNamesUsername(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "control.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "account-conflict-"+tenant.String()[:8]); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	actor, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "actor-" + tenant.String()[:8],
		DisplayName: "Actor", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	fa := &fakeAccess{principal: access.Principal{TenantID: tenant, AccountID: actor.ID}}
	api := New(Config{Identity: st, Access: fa, Logger: testLogger()})
	post := func(username string) *httptest.ResponseRecorder {
		raw, err := json.Marshal(map[string]any{
			"username": username, "displayName": "Human", "kind": "human", "password": "correct horse battery",
		})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/v1/accounts", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Tenant-ID", tenant.String())
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, req)
		return rec
	}
	username := "human-" + tenant.String()[:8]
	if first := post(username); first.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", first.Code, first.Body.String())
	}
	duplicate := post(username)
	if duplicate.Code != http.StatusConflict {
		t.Fatalf("duplicate status = %d body=%s", duplicate.Code, duplicate.Body.String())
	}
	var body struct {
		Code   string `json:"code"`
		Fields []struct {
			Field string `json:"field"`
			Code  string `json:"code"`
		} `json:"fields"`
	}
	if err := json.Unmarshal(duplicate.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != "username_taken" || len(body.Fields) != 1 ||
		body.Fields[0].Field != "username" || body.Fields[0].Code != "username_taken" {
		t.Fatalf("duplicate body = %s", duplicate.Body.String())
	}
}

func TestBuiltinGroupDescriptionsInAPI(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "control.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "preset-description-"+tenant.String()[:8]); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if err := accesswire.EnsureBuiltinGroups(ctx, st, tenant); err != nil {
		t.Fatal(err)
	}
	actor, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "reader-" + tenant.String()[:8],
		DisplayName: "Reader", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	api := New(Config{Identity: st, Access: &fakeAccess{
		principal: access.Principal{TenantID: tenant, AccountID: actor.ID},
	}, Logger: testLogger()})
	req := httptest.NewRequest(http.MethodGet, "/v1/permission-groups", nil)
	req.Header.Set("X-Tenant-ID", tenant.String())
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list groups status = %d body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Groups []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			Builtin     bool   `json:"builtin"`
		} `json:"groups"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Groups) != len(access.BuiltinGroups()) {
		t.Fatalf("groups = %d, want %d", len(body.Groups), len(access.BuiltinGroups()))
	}
	for _, group := range body.Groups {
		preset, ok := access.LookupBuiltinGroup(group.Name)
		if !group.Builtin || !ok {
			t.Fatalf("group %q builtin=%v ok=%v", group.Name, group.Builtin, ok)
		}
		if group.Description == "" || group.Description != preset.Description {
			t.Fatalf("group %q description = %q, want %q", group.Name, group.Description, preset.Description)
		}
	}
}
