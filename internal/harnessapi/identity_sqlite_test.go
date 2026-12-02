//go:build sqlite

package harnessapi

// The inline Bot identity create on the HTTP surface: one request writes the
// account, persona Role, Profile, Bot and owner relation. The SQLite store
// makes the transaction and rollback observable without PostgreSQL.
import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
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
