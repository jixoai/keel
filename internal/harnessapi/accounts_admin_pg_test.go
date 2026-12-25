package harnessapi

// PATCH /v1/accounts/{id} against the real PostgreSQL identity fixture, plus the
// cross-tenant Bot credential case that needs a second tenant (change
// keel-admin-parity). Skipped without KEEL_TEST_DSN by newIdentityEnv, which is
// the repo's standing convention: a skipped PG suite is reported as skipped,
// never as a pass.

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/store"
)

func TestPatchAccountDisplayName(t *testing.T) {
	env := newIdentityEnv(t)
	ctx := context.Background()

	status, body := env.asAlice(http.MethodPatch, "/v1/accounts/"+env.bob.ID.String(),
		map[string]any{"displayName": "Bob Renamed"})
	wantStatus(t, status, body, http.StatusOK, "alice renames bob")
	account, _ := body["account"].(map[string]any)
	if account["displayName"] != "Bob Renamed" {
		t.Fatalf("renamed account = %v", account)
	}
	if account["username"] != env.bob.Username || account["kind"] != "human" {
		t.Fatalf("identity facts changed: %v", account)
	}
	for _, forbidden := range []string{"passwordHash", "password_hash", "salt", "token"} {
		if _, present := account[forbidden]; present {
			t.Fatalf("rename response exposed %q: %v", forbidden, account)
		}
	}

	// The audit row and the write are one transaction, so a successful response
	// implies both. Two calls mean two rows: the ledger counts operations.
	stored, err := env.st.GetAccount(ctx, env.tenant, env.bob.ID)
	if err != nil || stored.DisplayName != "Bob Renamed" {
		t.Fatalf("stored account = %+v err=%v", stored, err)
	}
	events, err := env.st.ListAuthEvents(ctx, env.tenant,
		store.AuthEventFilter{Kind: store.AuthEventAccountUpdated}, 0)
	if err != nil || len(events) != 1 {
		t.Fatalf("account.updated rows = %d err=%v, want 1", len(events), err)
	}
	if events[0].ActorAccountID == nil || *events[0].ActorAccountID != env.alice.ID {
		t.Fatalf("audit actor = %v, want alice", events[0].ActorAccountID)
	}
	if events[0].Detail["display_name"] != "Bob Renamed" {
		t.Fatalf("audit detail = %+v", events[0].Detail)
	}

	// Idempotent: the same value again is still a 200 and a second audit row.
	status, body = env.asAlice(http.MethodPatch, "/v1/accounts/"+env.bob.ID.String(),
		map[string]any{"displayName": "Bob Renamed"})
	wantStatus(t, status, body, http.StatusOK, "repeat rename")
	if events, err := env.st.ListAuthEvents(ctx, env.tenant,
		store.AuthEventFilter{Kind: store.AuthEventAccountUpdated}, 0); err != nil || len(events) != 2 {
		t.Fatalf("repeat rename rows = %d err=%v, want 2", len(events), err)
	}

	// limited holds permission.manage but no account.manage at all.
	status, body = env.do(http.MethodPatch, "/v1/accounts/"+env.bob.ID.String(), env.limited, false,
		map[string]any{"displayName": "Hijack"})
	wantReason(t, status, body, http.StatusForbidden, access.ReasonMissingGrant, "limited renames bob")

	// Another tenant's account answers like a missing one.
	status, body = env.asAlice(http.MethodPatch, "/v1/accounts/"+env.otherAcct.ID.String(),
		map[string]any{"displayName": "Hijack"})
	wantStatus(t, status, body, http.StatusNotFound, "cross-tenant rename")
	if body["code"] != "not_found" {
		t.Fatalf("cross-tenant code = %v", body)
	}

	// uuid.Nil is refused by the path parser, not treated as a row.
	status, body = env.asAlice(http.MethodPatch, "/v1/accounts/"+uuid.Nil.String(),
		map[string]any{"displayName": "Nobody"})
	wantStatus(t, status, body, http.StatusBadRequest, "nil account id")
	if body["code"] != "invalid_account_id" {
		t.Fatalf("nil id code = %v", body)
	}

	// Absent, empty, whitespace and unknown fields: 400 with no write.
	for name, request := range map[string]any{
		"absent":     map[string]any{},
		"empty":      map[string]any{"displayName": ""},
		"whitespace": map[string]any{"displayName": "   "},
	} {
		status, body = env.asAlice(http.MethodPatch, "/v1/accounts/"+env.bob.ID.String(), request)
		wantStatus(t, status, body, http.StatusBadRequest, "validation: "+name)
		fields, _ := body["fields"].([]any)
		if len(fields) == 0 {
			t.Fatalf("%s: no field error: %v", name, body)
		}
		first, _ := fields[0].(map[string]any)
		if first["code"] != "missing_display_name" {
			t.Fatalf("%s: field code = %v", name, first)
		}
	}
	status, body = env.asAlice(http.MethodPatch, "/v1/accounts/"+env.bob.ID.String(),
		map[string]any{"displayName": "Fine", "kind": "service"})
	wantStatus(t, status, body, http.StatusBadRequest, "kind is not writable")
	if message := stringOf(body["error"]); !strings.Contains(message, "unknown field") {
		t.Fatalf("unknown-field message = %q", message)
	}
	if stored, err := env.st.GetAccount(ctx, env.tenant, env.bob.ID); err != nil || stored.DisplayName != "Bob Renamed" {
		t.Fatalf("refusals changed the row: %+v err=%v", stored, err)
	}
	if events, err := env.st.ListAuthEvents(ctx, env.tenant,
		store.AuthEventFilter{Kind: store.AuthEventAccountUpdated}, 0); err != nil || len(events) != 2 {
		t.Fatalf("refusals wrote audit rows: %d err=%v", len(events), err)
	}

	// A super admin leaves a second, deployment-level row naming the action.
	status, body = env.asSuper(http.MethodPatch, "/v1/accounts/"+env.limited.ID.String(),
		map[string]any{"displayName": "Limited Renamed"})
	wantStatus(t, status, body, http.StatusOK, "super renames limited")
	supers, err := env.st.ListAuthEvents(ctx, env.tenant,
		store.AuthEventFilter{Kind: store.AuthEventSuperAdmin}, 0)
	if err != nil {
		t.Fatalf("list superadmin events: %v", err)
	}
	found := false
	for _, event := range supers {
		if event.Detail["action"] == "account.rename" &&
			event.Detail["target_account_id"] == env.limited.ID.String() {
			found = true
		}
	}
	if !found {
		t.Fatalf("no account.rename superadmin row: %+v", supers)
	}
}

// TestBotKeyCrossTenantAndDisabledOwnerPG covers the two Bot credential cases
// that need the real PostgreSQL identity fixture: a bot living in another
// tenant, and an owner account disabled through the shipped admin path.
func TestBotKeyCrossTenantAndDisabledOwnerPG(t *testing.T) {
	env := newIdentityEnv(t)
	ctx := context.Background()

	// A bot in the second tenant is invisible through the first tenant's path:
	// the relation gate denies before any row is read, so the answer cannot
	// distinguish "another tenant" from "does not exist".
	role, err := env.st.CreateRole(ctx, store.RoleRecord{
		TenantID: env.otherTenant, ID: uuid.New(), Name: "Outsider Support",
	})
	if err != nil {
		t.Fatalf("create other-tenant role: %v", err)
	}
	profile, err := env.st.CreateProfile(ctx, store.ProfileRecord{
		TenantID: env.otherTenant, ID: uuid.New(), AccountID: env.otherAcct.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatalf("create other-tenant profile: %v", err)
	}
	otherBotID := "outside-1"
	if _, err := env.st.CreateBot(ctx, store.BotRecord{
		TenantID: env.otherTenant, ID: otherBotID, Name: otherBotID, ProfileID: profile.ID,
		ModelKind:    "text",
		DefaultModel: []byte(`{"providerId":"fake","modelId":"fake"}`),
		Harness:      []byte(`{"tools":[],"context":{"permissions":["bot.invoke"]}}`),
	}); err != nil {
		t.Fatalf("create other-tenant bot: %v", err)
	}
	status, body := env.asSuper(http.MethodPost, "/v1/bots/"+otherBotID+"/keys", map[string]any{})
	wantStatus(t, status, body, http.StatusNotFound, "issue a key for another tenant's bot")
	if body["code"] != "not_found" {
		t.Fatalf("cross-tenant bot code = %v", body)
	}

	// Disabling the owner closes issuance for its own bot with the shared code.
	botAccountBotID := "disabled-owner-1"
	if _, err := env.st.CreateBot(ctx, store.BotRecord{
		TenantID: env.tenant, ID: botAccountBotID, Name: botAccountBotID,
		ProfileID: env.botProfile.ID, ModelKind: "text",
		DefaultModel: []byte(`{"providerId":"fake","modelId":"fake"}`),
		Harness:      []byte(`{"tools":[],"context":{"permissions":["bot.invoke"]}}`),
	}); err != nil {
		t.Fatalf("create bot for the bot account: %v", err)
	}
	if _, err := env.st.PutResourceRelation(ctx, store.ResourceRelation{
		TenantID: env.tenant, ResourceType: "bot", ResourceID: botAccountBotID,
		Relation: store.RelationOwner, SubjectType: store.RelationSubjectAccount,
		SubjectID: env.botAccount.ID.String(), CreatedBy: env.super.ID,
	}); err != nil {
		t.Fatalf("owner relation: %v", err)
	}
	status, body = env.asSuper(http.MethodPost, "/v1/bots/"+botAccountBotID+"/keys", map[string]any{})
	wantStatus(t, status, body, http.StatusCreated, "issue before disabling the owner")

	if _, err := env.st.DisableAccountAudited(ctx, env.tenant, env.botAccount.ID, env.super.ID,
		true, "test"); err != nil {
		t.Fatalf("disable owner account: %v", err)
	}
	status, body = env.asSuper(http.MethodPost, "/v1/bots/"+botAccountBotID+"/keys", map[string]any{})
	wantStatus(t, status, body, http.StatusConflict, "issue for a disabled owner")
	if body["code"] != "account_disabled" {
		t.Fatalf("disabled owner code = %v", body)
	}
	if _, leaked := body["plaintext"]; leaked {
		t.Fatalf("refused issue minted a key: %v", body)
	}

	// Revocation stays idempotent in the ledger on PG too.
	status, body = env.asSuper(http.MethodPost, "/v1/bots/"+env.aliceBot.ID+"/keys", map[string]any{})
	wantStatus(t, status, body, http.StatusCreated, "issue for revocation")
	key, _ := body["key"].(map[string]any)
	keyID := stringOf(key["keyId"])
	status, body = env.asSuper(http.MethodDelete, "/v1/bots/"+env.aliceBot.ID+"/keys/"+keyID, nil)
	wantStatus(t, status, body, http.StatusOK, "revoke")
	status, body = env.asSuper(http.MethodDelete, "/v1/bots/"+env.aliceBot.ID+"/keys/"+keyID, nil)
	wantStatus(t, status, body, http.StatusOK, "repeat revoke")
	revoked, err := env.st.ListAuthEvents(ctx, env.tenant,
		store.AuthEventFilter{Kind: store.AuthEventBotKeyRevoked}, 0)
	if err != nil {
		t.Fatalf("list revoke events: %v", err)
	}
	if len(revoked) != 1 {
		t.Fatalf("bot_key.revoked rows = %d, want 1", len(revoked))
	}
}

// TestBotKeyConcurrentRevokeWritesOneAuditPG is the FOR UPDATE half of the
// concurrent-revoke contract: four DELETEs race on one row, serialize on the
// lock, and only the winner appends bot_key.revoked.
func TestBotKeyConcurrentRevokeWritesOneAuditPG(t *testing.T) {
	env := newIdentityEnv(t)
	ctx := context.Background()

	status, body := env.asSuper(http.MethodPost, "/v1/bots/"+env.aliceBot.ID+"/keys",
		map[string]any{"label": "race"})
	wantStatus(t, status, body, http.StatusCreated, "issue")
	key, _ := body["key"].(map[string]any)
	keyID := stringOf(key["keyId"])
	if keyID == "" {
		t.Fatalf("issue response has no keyId: %v", body)
	}

	const racers = 4
	path := "/v1/bots/" + env.aliceBot.ID + "/keys/" + keyID
	start := make(chan struct{})
	statuses := make(chan int, racers)
	var wg sync.WaitGroup
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			req, err := http.NewRequest(http.MethodDelete, env.server.URL+path, nil)
			if err != nil {
				statuses <- -1
				return
			}
			req.Header.Set("X-Test-Account", env.super.ID.String())
			req.Header.Set("X-Test-Kind", auth.PrincipalHuman)
			req.Header.Set("X-Test-Super", "1")
			res, err := env.server.Client().Do(req)
			if err != nil {
				statuses <- -1
				return
			}
			res.Body.Close()
			statuses <- res.StatusCode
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

	events, err := env.st.ListAuthEvents(ctx, env.tenant,
		store.AuthEventFilter{Kind: store.AuthEventBotKeyRevoked}, 0)
	if err != nil {
		t.Fatalf("list revoke events: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("bot_key.revoked rows = %d, want 1 under concurrent DELETEs", len(events))
	}
}
