package harnessapi

// Account-level service key HTTP surface (change keel-account-api-keys):
// create-with-key, issue/list/revoke, permission and kind boundaries, audit and
// one-time plaintext. Uses the real PostgreSQL identity fixture.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/store"
)

func TestAccountKeysHTTPSurface(t *testing.T) {
	env := newIdentityEnv(t)
	ctx := context.Background()

	// Create a service account and its first key in one request.
	status, body := env.asAlice(http.MethodPost, "/v1/accounts", map[string]any{
		"username": "svc-one", "displayName": "Service One", "kind": "service", "issueKey": true,
	})
	wantStatus(t, status, body, http.StatusCreated, "create service account with key")
	account, _ := body["account"].(map[string]any)
	accountID, _ := uuid.Parse(stringOf(account["accountId"]))
	if accountID == uuid.Nil {
		t.Fatalf("created account = %v", body)
	}
	plaintext, _ := body["plaintext"].(string)
	if !strings.HasPrefix(plaintext, "keel_svc_") {
		t.Fatalf("plaintext = %q, want a keel_svc_ key", plaintext)
	}
	key, _ := body["key"].(map[string]any)
	if key["accountId"] != accountID.String() || strings.HasPrefix(stringOf(key["prefix"]), "keel_bot_") {
		t.Fatalf("key view = %v", key)
	}
	if _, leaked := key["keyHash"]; leaked {
		t.Fatal("key view carried a hash")
	}
	if body["notice"] == "" {
		t.Fatal("create-with-key response has no once-only notice")
	}

	// The issue is audited with the actor and prefix, never the plaintext/hash.
	issued, err := env.st.ListAuthEvents(ctx, env.tenant, store.AuthEventFilter{Kind: store.AuthEventAccountKeyIssued}, 0)
	if err != nil || len(issued) != 1 {
		t.Fatalf("account_key.issued events = %+v err=%v", issued, err)
	}
	detail := issued[0].Detail
	if detail["key_prefix"] != stringOf(key["prefix"]) || detail["key_id"] != stringOf(key["keyId"]) {
		t.Fatalf("audit detail = %+v", detail)
	}
	if rendered := fmt.Sprintf("%v", detail); strings.Contains(rendered, plaintext) ||
		strings.Contains(rendered, fmt.Sprintf("%x", store.AccountAPIKeyHash(plaintext))) {
		t.Fatalf("audit detail leaked the credential: %v", detail)
	}

	// List is metadata only.
	status, body = env.asAlice(http.MethodGet, "/v1/accounts/"+accountID.String()+"/keys", nil)
	wantStatus(t, status, body, http.StatusOK, "list account keys")
	keys := listField(body, "keys")
	if len(keys) != 1 {
		t.Fatalf("keys = %v", body)
	}
	listed, _ := keys[0].(map[string]any)
	if _, leaked := listed["plaintext"]; leaked {
		t.Fatal("list returned the plaintext")
	}
	if listed["prefix"] != key["prefix"] || listed["label"] != "initial" {
		t.Fatalf("listed key = %v", listed)
	}

	// A second issue is allowed and returns a fresh plaintext.
	status, body = env.asAlice(http.MethodPost, "/v1/accounts/"+accountID.String()+"/keys", map[string]any{
		"label": "rotation",
	})
	wantStatus(t, status, body, http.StatusCreated, "issue account key")
	second, _ := body["key"].(map[string]any)
	secondPlaintext := stringOf(body["plaintext"])
	if secondPlaintext == plaintext || second["label"] != "rotation" {
		t.Fatalf("second key = %v plaintext=%q", second, secondPlaintext)
	}

	// Revoke is immediate and idempotent.
	status, body = env.asAlice(http.MethodDelete,
		"/v1/accounts/"+accountID.String()+"/keys/"+stringOf(second["keyId"]), nil)
	wantStatus(t, status, body, http.StatusOK, "revoke account key")
	status, body = env.asAlice(http.MethodDelete,
		"/v1/accounts/"+accountID.String()+"/keys/"+stringOf(second["keyId"]), nil)
	wantStatus(t, status, body, http.StatusOK, "revoke account key twice")
	if _, err := env.st.LookupAccountAPIKey(ctx, store.AccountAPIKeyHash(secondPlaintext)); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("revoked key lookup = %v, want ErrNotFound", err)
	}
	revoked, err := env.st.ListAuthEvents(ctx, env.tenant, store.AuthEventFilter{Kind: store.AuthEventAccountKeyRevoked}, 0)
	if err != nil || len(revoked) != 1 {
		t.Fatalf("account_key.revoked events = %+v err=%v", revoked, err)
	}

	// A bot-kind or human account cannot use the account-key surface.
	for _, target := range []struct {
		name string
		id   uuid.UUID
	}{
		{"bot-kind", env.botAccount.ID},
		{"human", env.bob.ID},
	} {
		status, body = env.asAlice(http.MethodPost, "/v1/accounts/"+target.id.String()+"/keys", map[string]any{})
		wantStatus(t, status, body, http.StatusBadRequest, target.name+" account key issue")
		if body["code"] != "account_kind_not_service" {
			t.Fatalf("%s code = %v", target.name, body)
		}
		status, body = env.asAlice(http.MethodGet, "/v1/accounts/"+target.id.String()+"/keys", nil)
		wantStatus(t, status, body, http.StatusBadRequest, target.name+" account key list")
	}

	// Bob lacks account.manage; the same route answers the structured 403.
	status, body = env.do(http.MethodPost, "/v1/accounts/"+accountID.String()+"/keys", env.bob, false, map[string]any{})
	wantReason(t, status, body, http.StatusForbidden, access.ReasonMissingGrant, "bob issues an account key")

	// issueKey is refused for human and bot kinds before any account is written.
	for _, kind := range []string{"human", "bot"} {
		status, body = env.asAlice(http.MethodPost, "/v1/accounts", map[string]any{
			"username": "issue-key-" + kind, "kind": kind,
			"password": func() string {
				if kind == "human" {
					return "initial-password-123"
				}
				return ""
			}(), "issueKey": true,
		})
		wantStatus(t, status, body, http.StatusBadRequest, kind+" issueKey")
		if body["code"] != "issue_key_kind_mismatch" {
			t.Fatalf("%s issueKey code = %v", kind, body)
		}
	}

	// A service account is key-only: no password at creation and no password
	// reset. The account still exists; only the password paths are closed.
	status, body = env.asAlice(http.MethodPost, "/v1/accounts", map[string]any{
		"username": "svc-with-password", "kind": "service", "password": "initial-password-123",
	})
	wantStatus(t, status, body, http.StatusBadRequest, "service account with password")
	status, body = env.asAlice(http.MethodPost, "/v1/accounts/"+accountID.String()+"/password-reset",
		map[string]any{"password": "new-password-123"})
	wantStatus(t, status, body, http.StatusBadRequest, "service password reset")
	if body["code"] != "account_kind_password_forbidden" {
		t.Fatalf("service reset code = %v", body)
	}
}

func stringOf(value any) string {
	text, _ := value.(string)
	return text
}

// TestAccountKeyManagementRejectsMachinePrincipals pins the P0 boundary: a Bot
// or service key that holds account.manage still cannot mint, list or revoke
// account keys. Only a human browser session may manage them.
func TestAccountKeyManagementRejectsMachinePrincipals(t *testing.T) {
	env := newIdentityEnv(t)
	ctx := context.Background()

	// The human creates the target service account and its first key.
	status, body := env.asAlice(http.MethodPost, "/v1/accounts", map[string]any{
		"username": "svc-machine-target", "kind": "service", "issueKey": true,
	})
	wantStatus(t, status, body, http.StatusCreated, "create service target")
	target, _ := body["account"].(map[string]any)
	targetID, _ := uuid.Parse(stringOf(target["accountId"]))
	firstKey, _ := body["key"].(map[string]any)
	keyID := stringOf(firstKey["keyId"])
	if targetID == uuid.Nil || keyID == "" {
		t.Fatalf("target = %v key = %v", target, firstKey)
	}
	if _, err := env.st.AddPermissionGroupMember(ctx, env.tenant,
		access.BuiltinGroupID(env.tenant, "tenant-admin"), targetID, env.super.ID); err != nil {
		t.Fatal(err)
	}

	// The bot account gets the same tenant-admin authority; its Harness also
	// includes account.manage so the access gate itself would pass. The P0
	// guard, not the grant, must stop it.
	if _, err := env.st.AddPermissionGroupMember(ctx, env.tenant,
		access.BuiltinGroupID(env.tenant, "tenant-admin"), env.botAccount.ID, env.super.ID); err != nil {
		t.Fatal(err)
	}
	bot, err := env.st.CreateBot(ctx, store.BotRecord{
		TenantID: env.tenant, ID: "machine-key-bot", Name: "Machine Key Bot",
		ProfileID: env.botProfile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness:      json.RawMessage(`{"tools":[],"context":{"permissions":["account.manage","session.read","bot.invoke"]}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.st.PutResourceRelation(ctx, store.ResourceRelation{
		TenantID: env.tenant, ResourceType: "bot", ResourceID: bot.ID,
		Relation: store.RelationOwner, SubjectType: store.RelationSubjectAccount,
		SubjectID: env.botAccount.ID.String(), CreatedBy: env.super.ID,
	}); err != nil {
		t.Fatal(err)
	}

	machines := []struct {
		name      string
		principal auth.Principal
	}{
		{"bot", auth.Principal{
			Kind: auth.PrincipalBot, TenantID: env.tenant, AccountID: env.botAccount.ID,
			BotID: bot.ID, KeyID: uuid.New(), KeyPrefix: "keel_bot_machine",
		}},
		{"service", auth.Principal{
			Kind: auth.PrincipalService, TenantID: env.tenant, AccountID: targetID,
			KeyID: uuid.New(), KeyPrefix: "keel_svc_machine",
		}},
	}
	for _, machine := range machines {
		status, body = env.doAsPrincipal(http.MethodPost, "/v1/accounts/"+targetID.String()+"/keys",
			machine.principal, map[string]any{"label": machine.name})
		wantStatus(t, status, body, http.StatusForbidden, machine.name+" issues account key")
		if body["code"] != "human_session_required" {
			t.Fatalf("%s issue code = %v", machine.name, body)
		}
		status, body = env.doAsPrincipal(http.MethodGet, "/v1/accounts/"+targetID.String()+"/keys",
			machine.principal, nil)
		wantStatus(t, status, body, http.StatusForbidden, machine.name+" lists account keys")
		status, body = env.doAsPrincipal(http.MethodDelete,
			"/v1/accounts/"+targetID.String()+"/keys/"+keyID, machine.principal, nil)
		wantStatus(t, status, body, http.StatusForbidden, machine.name+" revokes account key")
		status, body = env.doAsPrincipal(http.MethodPost, "/v1/accounts", machine.principal,
			map[string]any{"username": "machine-created-" + machine.name, "kind": "service", "issueKey": true})
		wantStatus(t, status, body, http.StatusForbidden, machine.name+" creates with issueKey")
		if body["code"] != "human_session_required" {
			t.Fatalf("%s create code = %v", machine.name, body)
		}
	}

	// A human session still manages the same key.
	status, body = env.asAlice(http.MethodPost, "/v1/accounts/"+targetID.String()+"/keys",
		map[string]any{"label": "human-issued"})
	wantStatus(t, status, body, http.StatusCreated, "human issues account key")
}

// TestInlineBotCreateDefaultsHarnessAndCreatorCanIssueKey is the real HTTP
// regression for two P1s: the create request omits harness (server defaults
// {}), and the non-super-admin creator must be able to read/manage/issue the
// Bot it just created (owner relation for the creator).
func TestInlineBotCreateDefaultsHarnessAndCreatorCanIssueKey(t *testing.T) {
	env := newIdentityEnv(t)
	status, body := env.asAlice(http.MethodPost, "/v1/bots", map[string]any{
		"name": "HTTP Sprite",
		"account": map[string]any{
			"username": "http-sprite", "displayName": "HTTP Sprite",
		},
		"persona": map[string]any{
			"name": "HTTP Sprite", "instruction": "You are a test sprite.",
		},
		"modelKind":    "text",
		"defaultModel": map[string]any{"providerId": "fake", "modelId": "fake"},
		// harness deliberately omitted: the server must default it.
	})
	wantStatus(t, status, body, http.StatusCreated, "inline Bot create without harness")
	created, _ := body["bot"].(map[string]any)
	botID := stringOf(created["botId"])
	if botID == "" {
		t.Fatalf("created bot = %v", body)
	}
	status, body = env.asAlice(http.MethodGet, "/v1/bots/"+botID, nil)
	wantStatus(t, status, body, http.StatusOK, "creator reads the new Bot")
	status, body = env.asAlice(http.MethodPost, "/v1/bots/"+botID+"/keys", map[string]any{"label": "first"})
	wantStatus(t, status, body, http.StatusCreated, "creator issues the first Bot key")
	if plaintext := stringOf(body["plaintext"]); !strings.HasPrefix(plaintext, "keel_bot_") {
		t.Fatalf("bot key plaintext = %q", plaintext)
	}
}

// TestSuperAdminCreateWithKeyAuditsInTransaction proves the super-admin event
// is written with the account+key (the handler no longer audits after commit).
func TestSuperAdminCreateWithKeyAuditsInTransaction(t *testing.T) {
	env := newIdentityEnv(t)
	status, body := env.asSuper(http.MethodPost, "/v1/accounts", map[string]any{
		"username": "svc-super-audit", "kind": "service", "issueKey": true,
	})
	wantStatus(t, status, body, http.StatusCreated, "super-admin create with key")
	target, _ := body["account"].(map[string]any)
	targetID := stringOf(target["accountId"])
	if targetID == "" {
		t.Fatalf("created account = %v", body)
	}
	events, err := env.st.ListAuthEvents(context.Background(), env.tenant,
		store.AuthEventFilter{Kind: store.AuthEventSuperAdmin}, 0)
	if err != nil || len(events) != 1 {
		t.Fatalf("superadmin events = %+v err=%v", events, err)
	}
	if events[0].Detail["target_account_id"] != targetID || events[0].Detail["issue_key"] != true {
		t.Fatalf("superadmin detail = %+v", events[0].Detail)
	}
}
