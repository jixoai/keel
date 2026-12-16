package harnessapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/store"
)

func TestDeleteBotHTTP(t *testing.T) {
	api, st, tenant, accountID, botID, fa := newWorkIATestAPIWithAccess(t)
	fa.grants[access.KeyBotManage] = access.ScopeTenant
	fa.grants[access.KeyBotRead] = access.ScopeTenant
	server := httptest.NewServer(api)
	defer server.Close()
	client := server.Client()
	ctx := context.Background()
	botPath := "/v1/bots/" + botID

	record, err := st.GetBot(ctx, tenant, botID)
	if err != nil {
		t.Fatalf("read fixture bot: %v", err)
	}
	profile, err := st.GetProfile(ctx, tenant, record.ProfileID)
	if err != nil {
		t.Fatalf("read fixture profile: %v", err)
	}

	avatarID := distinctIconBlob(t, st, tenant, "image/png")
	status, raw := doRawJSON(t, client, http.MethodPatch, server.URL+botPath, tenant, map[string]any{
		"avatar": map[string]any{"kind": "image", "fileId": avatarID.String()},
	})
	if status != http.StatusOK {
		t.Fatalf("attach avatar = %d body=%s", status, raw)
	}
	mustNotExpired(t, st, tenant, avatarID)

	project, err := st.CreateProject(ctx, store.ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "delete http",
		Logo: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	if created, err := st.AddProjectMember(ctx, tenant, project.ProjectID, botID); err != nil || !created {
		t.Fatalf("add project member: created=%v err=%v", created, err)
	}
	keyID := uuid.New()
	if _, err := st.CreateBotAPIKey(ctx, tenant, keyID,
		store.BotAPIKeyHash("http-delete-"+tenant.String()), "del-http", accountID, botID, "delete"); err != nil {
		t.Fatalf("create bot key: %v", err)
	}
	sessionID := uuid.New()
	if err := st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: tenant, SessionID: sessionID, BotID: botID,
		AccountID: accountID, CreatedByAccountID: accountID,
	}); err != nil {
		t.Fatalf("create owned session: %v", err)
	}

	// Missing key denies the route; the Bot stays.
	fa.decisions = map[string]access.Decision{
		access.KeyBotManage: {Allow: false, Key: access.KeyBotManage, Reason: access.ReasonMissingGrant},
	}
	status, raw = doRawJSON(t, client, http.MethodDelete, server.URL+botPath, tenant, nil)
	if status != http.StatusForbidden {
		t.Fatalf("denied delete = %d body=%s, want 403", status, raw)
	}
	fa.decisions = nil
	if _, err := st.GetBot(ctx, tenant, botID); err != nil {
		t.Fatalf("denied delete removed the bot: %v", err)
	}

	// Missing and foreign-tenant ids answer 404 without touching the Bot.
	status, raw = doRawJSON(t, client, http.MethodDelete, server.URL+"/v1/bots/no-such-bot", tenant, nil)
	if status != http.StatusNotFound {
		t.Fatalf("missing bot delete = %d body=%s, want 404", status, raw)
	}
	otherTenant := uuid.New()
	if _, err := st.CreateTenantReport(ctx, otherTenant, "http-other-"+otherTenant.String()[:8]); err != nil {
		t.Fatalf("create other tenant: %v", err)
	}
	status, raw = doRawJSON(t, client, http.MethodDelete, server.URL+botPath, otherTenant, nil)
	if status != http.StatusNotFound {
		t.Fatalf("foreign tenant delete = %d body=%s, want 404", status, raw)
	}
	if _, err := st.GetBot(ctx, tenant, botID); err != nil {
		t.Fatalf("foreign delete removed the bot: %v", err)
	}

	// A TeamBot roster still naming the Bot refuses with 409 and changes nothing.
	team, err := st.CreateTeamBot(ctx, store.TeamBotRecord{
		TenantID: tenant, ID: "http-team-" + tenant.String()[:8], Name: "Team", Mission: "m",
		Roster: json.RawMessage(`[{"botId":"` + botID + `","role":"captain"}]`),
	})
	if err != nil {
		t.Fatalf("create team: %v", err)
	}
	status, raw = doRawJSON(t, client, http.MethodDelete, server.URL+botPath, tenant, nil)
	if status != http.StatusConflict {
		t.Fatalf("delete in roster = %d body=%s, want 409", status, raw)
	}
	var refusal struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(raw, &refusal); err != nil {
		t.Fatalf("decode roster refusal: %v body=%s", err, raw)
	}
	if refusal.Code != "bot_in_team_roster" {
		t.Fatalf("roster refusal code = %q, want bot_in_team_roster", refusal.Code)
	}
	team.Roster = json.RawMessage(`[]`)
	team.Revision = 1
	if _, err := st.UpdateTeamBot(ctx, team, 0); err != nil {
		t.Fatalf("clear team roster: %v", err)
	}

	// A sandbox owner refuses with 409; that Bot uses a separate Profile so the
	// target Profile stays deletable after the target Bot is gone.
	sandboxRole, err := st.CreateRole(ctx, store.RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "Sandbox"})
	if err != nil {
		t.Fatalf("create sandbox role: %v", err)
	}
	sandboxProfile, err := st.CreateProfile(ctx, store.ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: accountID, RoleID: sandboxRole.ID,
	})
	if err != nil {
		t.Fatalf("create sandbox profile: %v", err)
	}
	sandboxBot, err := st.CreateBot(ctx, store.BotRecord{
		TenantID: tenant, ID: "sandbox-" + tenant.String()[:8], Name: "Sandbox",
		ProfileID: sandboxProfile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness:      json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("create sandbox bot: %v", err)
	}
	if _, err := st.CreateDevice(ctx, store.DeviceRecord{
		TenantID: tenant, DeviceID: "http-device", Name: "Device",
		SSHAddress: "ssh://http@example.com:22", RootAddress: "device://http-device",
		OwnerBotID: sandboxBot.ID, Probed: true, Status: "online",
	}); err != nil {
		t.Fatalf("create owned device: %v", err)
	}
	status, raw = doRawJSON(t, client, http.MethodDelete,
		server.URL+"/v1/bots/"+sandboxBot.ID, tenant, nil)
	if status != http.StatusConflict {
		t.Fatalf("delete sandbox owner = %d body=%s, want 409", status, raw)
	}
	refusal.Code = ""
	if err := json.Unmarshal(raw, &refusal); err != nil {
		t.Fatalf("decode sandbox refusal: %v body=%s", err, raw)
	}
	if refusal.Code != "bot_owns_sandboxes" {
		t.Fatalf("sandbox refusal code = %q, want bot_owns_sandboxes", refusal.Code)
	}

	// The real delete answers 200 {botId, deleted:true} and releases the avatar.
	status, raw = doRawJSON(t, client, http.MethodDelete, server.URL+botPath, tenant, nil)
	if status != http.StatusOK {
		t.Fatalf("delete bot = %d body=%s, want 200", status, raw)
	}
	var deleted struct {
		BotID   string `json:"botId"`
		Deleted bool   `json:"deleted"`
	}
	if err := json.Unmarshal(raw, &deleted); err != nil {
		t.Fatalf("decode delete response: %v body=%s", err, raw)
	}
	if deleted.BotID != botID || !deleted.Deleted {
		t.Fatalf("delete response = %+v, want botId=%s deleted=true", deleted, botID)
	}
	status, raw = doRawJSON(t, client, http.MethodGet, server.URL+botPath, tenant, nil)
	if status != http.StatusNotFound {
		t.Fatalf("read deleted bot = %d body=%s, want 404", status, raw)
	}
	mustExpired(t, st, tenant, avatarID)
	sweepExpired(t, st)
	mustBlobGone(t, st, tenant, avatarID)
	if keys, err := st.ListBotAPIKeys(ctx, tenant, botID, 0); err != nil || len(keys) != 0 {
		t.Fatalf("keys after delete = %+v err=%v", keys, err)
	}
	if _, err := st.GetBotAPIKey(ctx, tenant, keyID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("key after delete err = %v, want ErrNotFound", err)
	}
	if members, err := st.ListProjectMembers(ctx, tenant, project.ProjectID, 0); err != nil || len(members) != 0 {
		t.Fatalf("project members after delete = %+v err=%v", members, err)
	}
	if ownership, err := st.GetSessionOwnership(ctx, tenant, sessionID); err != nil || ownership.BotID != botID {
		t.Fatalf("session after bot delete = %+v err=%v", ownership, err)
	}

	// The Profile and Role can now be deleted through the same HTTP surface.
	status, raw = doRawJSON(t, client, http.MethodDelete,
		server.URL+"/v1/profiles/"+profile.ID.String(), tenant, nil)
	if status != http.StatusOK {
		t.Fatalf("delete profile after bot = %d body=%s, want 200", status, raw)
	}
	status, raw = doRawJSON(t, client, http.MethodDelete,
		server.URL+"/v1/roles/"+profile.RoleID.String(), tenant, nil)
	if status != http.StatusOK {
		t.Fatalf("delete role after bot = %d body=%s, want 200", status, raw)
	}
}
