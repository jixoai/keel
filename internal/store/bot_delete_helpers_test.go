package store

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

type deleteBotHazards struct {
	projectID uuid.UUID
	sessionID uuid.UUID
	sandboxID string
	keyID     uuid.UUID
	viewerID  string
}

func seedDeleteBotHazards(t *testing.T, st *Store, account AccountRecord, profile ProfileRecord, bot BotRecord) deleteBotHazards {
	t.Helper()
	ctx := context.Background()
	tenant := account.TenantID

	otherRole, err := st.CreateRole(ctx, RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "Other"})
	if err != nil {
		t.Fatalf("create other role: %v", err)
	}
	otherProfile, err := st.CreateProfile(ctx, ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: account.ID, RoleID: otherRole.ID,
	})
	if err != nil {
		t.Fatalf("create other profile: %v", err)
	}
	otherBot, err := st.CreateBot(ctx, BotRecord{
		TenantID: tenant, ID: "other-" + tenant.String()[:8], Name: "Other",
		ProfileID: otherProfile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"magpie","modelId":"qwen"}`),
		Harness:      json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("create other bot: %v", err)
	}

	project, err := st.CreateProject(ctx, ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "delete project",
		Logo: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	if created, err := st.AddProjectMember(ctx, tenant, project.ProjectID, bot.ID); err != nil || !created {
		t.Fatalf("add project member: created=%v err=%v", created, err)
	}

	keyID := uuid.New()
	if _, err := st.CreateBotAPIKey(ctx, tenant, keyID,
		BotAPIKeyHash("bot-delete-key-"+tenant.String()), "del-prefix", account.ID, bot.ID, "delete"); err != nil {
		t.Fatalf("create bot key: %v", err)
	}

	sessionID := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: sessionID, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatalf("create owned session: %v", err)
	}

	const deviceID = "delete-device"
	if _, err := st.CreateDevice(ctx, DeviceRecord{
		TenantID: tenant, DeviceID: deviceID, Name: "Delete Device",
		SSHAddress: "ssh://delete@example.com:22", RootAddress: "device://" + deviceID,
		OwnerBotID: otherBot.ID, Probed: true, Status: "online",
	}); err != nil {
		t.Fatalf("create device: %v", err)
	}
	sandboxID := "device://" + deviceID
	if created, err := st.AddBotSandbox(ctx, tenant, bot.ID, sandboxID, "read"); err != nil || !created {
		t.Fatalf("add bot sandbox: created=%v err=%v", created, err)
	}

	if _, err := st.PutResourceRelation(ctx, ResourceRelation{
		TenantID: tenant, ResourceType: "bot", ResourceID: bot.ID,
		Relation: RelationOwner, SubjectType: RelationSubjectAccount,
		SubjectID: account.ID.String(), CreatedBy: account.ID,
	}); err != nil {
		t.Fatalf("put owner relation: %v", err)
	}
	viewer := uuid.New().String()
	if _, err := st.PutResourceRelation(ctx, ResourceRelation{
		TenantID: tenant, ResourceType: "bot", ResourceID: bot.ID,
		Relation: RelationViewer, SubjectType: RelationSubjectAccount,
		SubjectID: viewer, CreatedBy: account.ID,
	}); err != nil {
		t.Fatalf("put viewer relation: %v", err)
	}
	return deleteBotHazards{
		projectID: project.ProjectID,
		sessionID: sessionID,
		sandboxID: sandboxID,
		keyID:     keyID,
		viewerID:  viewer,
	}
}

func exerciseDeleteBot(t *testing.T, st *Store, account AccountRecord, role RoleRecord, profile ProfileRecord, bot BotRecord) {
	t.Helper()
	ctx := context.Background()
	tenant := account.TenantID
	hazards := seedDeleteBotHazards(t, st, account, profile, bot)

	team, err := st.CreateTeamBot(ctx, TeamBotRecord{
		TenantID: tenant, ID: "team-" + tenant.String()[:8], Name: "Delete Team",
		Mission: "m", Roster: json.RawMessage(`[{"botId":"` + bot.ID + `","role":"captain"}]`),
	})
	if err != nil {
		t.Fatalf("create team: %v", err)
	}
	if err := st.DeleteBot(ctx, tenant, bot.ID); !errors.Is(err, ErrBotInTeamRoster) {
		t.Fatalf("delete bot in roster err = %v, want ErrBotInTeamRoster", err)
	}
	if _, err := st.GetBot(ctx, tenant, bot.ID); err != nil {
		t.Fatalf("refused delete removed the bot: %v", err)
	}
	team.Roster = json.RawMessage(`[]`)
	team.Revision = 1
	if _, err := st.UpdateTeamBot(ctx, team, 0); err != nil {
		t.Fatalf("clear team roster: %v", err)
	}

	otherTenant := uuid.New()
	if _, err := st.CreateTenantReport(ctx, otherTenant, "delete-other-"+otherTenant.String()[:8]); err != nil {
		t.Fatalf("create other tenant: %v", err)
	}
	if err := st.DeleteBot(ctx, otherTenant, bot.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign tenant delete err = %v, want ErrNotFound", err)
	}
	if err := st.DeleteBot(ctx, tenant, "no-such-bot"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing bot delete err = %v, want ErrNotFound", err)
	}
	if _, err := st.GetBot(ctx, tenant, bot.ID); err != nil {
		t.Fatalf("failed deletes removed the bot: %v", err)
	}

	if err := st.DeleteBot(ctx, tenant, bot.ID); err != nil {
		t.Fatalf("delete bot: %v", err)
	}
	if _, err := st.GetBot(ctx, tenant, bot.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted bot read err = %v, want ErrNotFound", err)
	}
	if err := st.DeleteBot(ctx, tenant, bot.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("double delete err = %v, want ErrNotFound", err)
	}
	if keys, err := st.ListBotAPIKeys(ctx, tenant, bot.ID, 0); err != nil || len(keys) != 0 {
		t.Fatalf("keys after delete = %+v err=%v", keys, err)
	}
	if _, err := st.GetBotAPIKey(ctx, tenant, hazards.keyID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("key after delete err = %v, want ErrNotFound", err)
	}
	if members, err := st.ListProjectMembers(ctx, tenant, hazards.projectID, 0); err != nil || len(members) != 0 {
		t.Fatalf("project members after delete = %+v err=%v", members, err)
	}
	if access, err := st.EffectiveSandboxAccess(ctx, tenant, bot.ID, hazards.sandboxID); err != nil || access != "" {
		t.Fatalf("sandbox access after delete = %q err=%v, want empty", access, err)
	}
	if held, err := st.HasResourceRelation(ctx, tenant, "bot", bot.ID, RelationOwner,
		RelationSubjectAccount, account.ID.String()); err != nil || held {
		t.Fatalf("owner relation after delete held=%v err=%v", held, err)
	}
	if held, err := st.HasResourceRelation(ctx, tenant, "bot", bot.ID, RelationViewer,
		RelationSubjectAccount, hazards.viewerID); err != nil || held {
		t.Fatalf("viewer relation after delete held=%v err=%v", held, err)
	}
	if ownership, err := st.GetSessionOwnership(ctx, tenant, hazards.sessionID); err != nil || ownership.BotID != bot.ID {
		t.Fatalf("session after bot delete = %+v err=%v", ownership, err)
	}
	if err := st.DeleteProfile(ctx, tenant, profile.ID); err != nil {
		t.Fatalf("delete profile after bot delete: %v", err)
	}
	if err := st.DeleteRole(ctx, tenant, role.ID); err != nil {
		t.Fatalf("delete role after bot delete: %v", err)
	}
}

func exerciseDeleteBotSandboxGuard(t *testing.T, st *Store, profile ProfileRecord, bot BotRecord) {
	t.Helper()
	ctx := context.Background()
	tenant := bot.TenantID
	if _, err := st.CreateDevice(ctx, DeviceRecord{
		TenantID: tenant, DeviceID: "owner-device", Name: "Owned",
		SSHAddress: "ssh://owner@example.com:22", RootAddress: "device://owner-device",
		OwnerBotID: bot.ID, Probed: true, Status: "online",
	}); err != nil {
		t.Fatalf("create owned device: %v", err)
	}
	if err := st.DeleteBot(ctx, tenant, bot.ID); !errors.Is(err, ErrBotOwnsSandboxes) {
		t.Fatalf("delete sandbox owner err = %v, want ErrBotOwnsSandboxes", err)
	}
	if _, err := st.GetBot(ctx, tenant, bot.ID); err != nil {
		t.Fatalf("refused delete removed the bot: %v", err)
	}
	if err := st.DeleteProfile(ctx, tenant, profile.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("delete profile while bot remains err = %v, want ErrConflict", err)
	}
}

func TestDeleteBotStore(t *testing.T) {
	st := readyTestStore(t)
	account, role, profile, bot := identityFixture(t, st)
	exerciseDeleteBot(t, st, account, role, profile, bot)
}

func TestDeleteBotSandboxGuardStore(t *testing.T) {
	st := readyTestStore(t)
	_, _, profile, bot := identityFixture(t, st)
	exerciseDeleteBotSandboxGuard(t, st, profile, bot)
}

func TestSQLiteDeleteBotStore(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "bot-delete.db"))
	account, role, profile, bot := sqliteIdentityFixture(t, st)
	exerciseDeleteBot(t, st, account, role, profile, bot)
}

func TestSQLiteDeleteBotSandboxGuardStore(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "bot-delete-guard.db"))
	_, _, profile, bot := sqliteIdentityFixture(t, st)
	exerciseDeleteBotSandboxGuard(t, st, profile, bot)
}
