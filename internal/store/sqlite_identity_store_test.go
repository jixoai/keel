package store

// SQLite identity parity tests: the same behaviours identity_store_test.go and
// auth_store_test.go pin on PostgreSQL, exercised through the per-tenant file
// backend. No PostgreSQL is needed.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
)

func sqliteIdentityFixture(t *testing.T, st *Store) (AccountRecord, RoleRecord, ProfileRecord, BotRecord) {
	t.Helper()
	ctx := context.Background()
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "id-"+tenant.String()[:8]); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	account, err := st.CreateAccount(ctx, AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "owner-" + tenant.String()[:8],
		DisplayName: "Owner", Kind: "human", PasswordHash: "argon2id-demo",
	})
	if err != nil {
		t.Fatal(err)
	}
	role, err := st.CreateRole(ctx, RoleRecord{
		TenantID: tenant, ID: uuid.New(), Name: "Support", Instruction: "Be kind.",
	})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := st.CreateProfile(ctx, ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: account.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	bot, err := st.CreateBot(ctx, BotRecord{
		TenantID: tenant, ID: "bot-" + tenant.String()[:8], Name: "Support One",
		ProfileID: profile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"magpie","modelId":"qwen"}`),
		Harness:      json.RawMessage(`{"tools":["bash"],"context":{"permissions":["session.read"]}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	return account, role, profile, bot
}

func TestSQLiteIdentityAccountRoleProfileBotCRUD(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "identity-crud.db"))
	ctx := context.Background()
	account, role, profile, bot := sqliteIdentityFixture(t, st)
	tenant := account.TenantID

	byName, err := st.GetAccountByUsername(ctx, tenant, "  OWNER-"+tenant.String()[:8]+"  ")
	if err != nil || byName.ID != account.ID {
		t.Fatalf("get by username: %+v err=%v", byName, err)
	}
	if _, err := st.CreateAccount(ctx, AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "OWNER-" + tenant.String()[:8],
		DisplayName: "Duplicate", Kind: "human",
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate username err = %v, want ErrConflict", err)
	}
	if _, err := st.CreateAccount(ctx, AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "robot", DisplayName: "Robot", Kind: "robot",
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown kind err = %v, want ErrInvalid", err)
	}
	renamed, err := st.UpdateAccountDisplayName(ctx, tenant, account.ID, "Owner Two")
	if err != nil || renamed.DisplayName != "Owner Two" {
		t.Fatalf("rename: %+v err=%v", renamed, err)
	}
	if err := st.SetAccountPasswordHash(ctx, tenant, account.ID, "hash-2"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetAccountDisabled(ctx, tenant, account.ID, true); err != nil {
		t.Fatal(err)
	}
	disabled, err := st.GetAccount(ctx, tenant, account.ID)
	if err != nil || disabled.DisabledAt == nil || disabled.PasswordHash != "hash-2" {
		t.Fatalf("after disable: %+v err=%v", disabled, err)
	}
	if err := st.SetAccountDisabled(ctx, tenant, account.ID, false); err != nil {
		t.Fatal(err)
	}

	if _, err := st.CreateProfile(ctx, ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: uuid.New(), RoleID: role.ID,
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("profile with missing account err = %v, want ErrConflict", err)
	}
	gotProfile, err := st.GetProfile(ctx, tenant, profile.ID)
	if err != nil || gotProfile.AccountID != account.ID || gotProfile.RoleID != role.ID {
		t.Fatalf("get profile: %+v err=%v", gotProfile, err)
	}
	if profiles, err := st.ListProfilesForAccount(ctx, tenant, account.ID, 0); err != nil || len(profiles) != 1 {
		t.Fatalf("profiles for account = %+v err=%v", profiles, err)
	}

	bot.Name = "Support Two"
	bot.Harness = json.RawMessage(`{"tools":["bash","tasks"]}`)
	updated, err := st.UpdateBot(ctx, bot, false)
	if err != nil || updated.Name != "Support Two" {
		t.Fatalf("update bot: %+v err=%v", updated, err)
	}
	if err := st.ArchiveBot(ctx, tenant, bot.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.ArchiveBot(ctx, tenant, bot.ID); err != nil {
		t.Fatalf("archive is not idempotent: %v", err)
	}
	if active, err := st.ListBots(ctx, tenant, false, 0); err != nil || len(active) != 0 {
		t.Fatalf("archived bot leaked: %+v err=%v", active, err)
	}
	bot.Archived = false
	if _, err := st.UpdateBot(ctx, bot, false); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale bot update err = %v, want ErrConflict", err)
	}
	if err := st.DeleteProfile(ctx, tenant, profile.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("delete referenced profile err = %v, want ErrConflict", err)
	}
	if err := st.DeleteRole(ctx, tenant, role.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("delete referenced role err = %v, want ErrConflict", err)
	}
	if _, err := st.CreateBot(ctx, BotRecord{
		TenantID: tenant, ID: "missing-profile", Name: "Missing", ProfileID: uuid.New(),
		ModelKind: "text", DefaultModel: json.RawMessage(`{}`), Harness: json.RawMessage(`{}`),
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("missing profile err = %v, want ErrConflict", err)
	}

	// Team bots: revision guard and archive are one-way.
	team, err := st.CreateTeamBot(ctx, TeamBotRecord{
		TenantID: tenant, ID: "team-1", Name: "Team", Mission: "Resolve.",
		Roster: json.RawMessage(`[{"botId":"bot-1","role":"captain"}]`),
	})
	if err != nil {
		t.Fatal(err)
	}
	team.Revision, team.ContentHash = 1, "hash-1"
	if _, err := st.UpdateTeamBot(ctx, team, 0); err != nil {
		t.Fatal(err)
	}
	stale := team
	stale.Mission = "Stale"
	if _, err := st.UpdateTeamBot(ctx, stale, 0); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale team update err = %v, want ErrConflict", err)
	}
	if err := st.ArchiveTeamBot(ctx, tenant, team.ID); err != nil {
		t.Fatal(err)
	}
	if all, err := st.ListTeamBots(ctx, tenant, true, 0); err != nil || len(all) != 1 || !all[0].Archived {
		t.Fatalf("team list = %+v err=%v", all, err)
	}

	// Cross-tenant isolation is the file plus the predicate.
	other := uuid.New()
	if created, err := st.CreateTenantReport(ctx, other, "id-other"); err != nil || !created {
		t.Fatalf("create other tenant: created=%v err=%v", created, err)
	}
	if _, err := st.GetAccount(ctx, other, account.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign account err = %v, want ErrNotFound", err)
	}
	if _, err := st.GetBot(ctx, other, bot.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign bot err = %v, want ErrNotFound", err)
	}
	if list, err := st.ListAccounts(ctx, other, 0); err != nil || len(list) != 0 {
		t.Fatalf("foreign accounts = %+v err=%v", list, err)
	}
}

func TestSQLitePermissionGroupsAndGrants(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "identity-grants.db"))
	ctx := context.Background()
	account, _, _, _ := sqliteIdentityFixture(t, st)
	tenant := account.TenantID

	group, err := st.CreatePermissionGroup(ctx, PermissionGroupRecord{
		TenantID: tenant, ID: uuid.New(), Name: "Operators",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreatePermissionGroup(ctx, PermissionGroupRecord{
		TenantID: tenant, ID: uuid.New(), Name: "operators",
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate group name err = %v, want ErrConflict", err)
	}
	if created, err := st.AddPermissionGroupMember(ctx, tenant, group.ID, account.ID, account.ID); err != nil || !created {
		t.Fatalf("add member created=%v err=%v", created, err)
	}
	if created, err := st.AddPermissionGroupMember(ctx, tenant, group.ID, account.ID, account.ID); err != nil || created {
		t.Fatalf("duplicate member created=%v err=%v", created, err)
	}
	if _, err := st.AddPermissionGroupMember(ctx, tenant, uuid.New(), account.ID, account.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("missing group err = %v, want ErrConflict", err)
	}
	if added, err := st.AddPermissionGroupGrant(ctx, tenant, group.ID, "session.read", PermissionScopeTenant); err != nil || !added {
		t.Fatalf("add grant added=%v err=%v", added, err)
	}
	if _, err := st.AddPermissionGroupGrant(ctx, tenant, group.ID, "session.read", "world"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad scope err = %v, want ErrInvalid", err)
	}
	grants, err := st.ListPermissionGroupGrantsForAccount(ctx, tenant, account.ID, 0)
	if err != nil || len(grants) != 1 || grants[0].PermissionKey != "session.read" {
		t.Fatalf("account group grants = %+v err=%v", grants, err)
	}
	direct, err := st.CreatePermissionGrant(ctx, PermissionGrantRecord{
		TenantID: tenant, ID: uuid.New(), SubjectType: PermissionSubjectAccount,
		SubjectID: account.ID, PermissionKey: "session.write", Scope: PermissionScopeOwn,
		GrantedBy: account.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreatePermissionGrant(ctx, PermissionGrantRecord{
		TenantID: tenant, ID: uuid.New(), SubjectType: PermissionSubjectAccount,
		SubjectID: account.ID, PermissionKey: "session.write", Scope: PermissionScopeOwn,
		GrantedBy: account.ID,
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate direct grant err = %v, want ErrConflict", err)
	}
	if list, err := st.ListPermissionGrants(ctx, tenant, PermissionSubjectAccount, account.ID, 0); err != nil || len(list) != 1 {
		t.Fatalf("direct grants = %+v err=%v", list, err)
	}
	if _, err := st.UpsertBuiltinPermissionGroup(ctx, tenant, uuid.New(), "builtin"); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplacePermissionGroupGrants(ctx, tenant, group.ID, []PermissionGroupGrantRecord{
		{TenantID: tenant, GroupID: group.ID, PermissionKey: "session.read", Scope: PermissionScopeOwn},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.DeletePermissionGrant(ctx, tenant, direct.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DeletePermissionGroup(ctx, tenant, group.ID); err != nil {
		t.Fatal(err)
	}
	if members, err := st.ListPermissionGroupMembers(ctx, tenant, group.ID, 0); err != nil || len(members) != 0 {
		t.Fatalf("cascaded members = %+v err=%v", members, err)
	}
}

func TestSQLiteBotAPIKeysAndAuthSessions(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "identity-credentials.db"))
	ctx := context.Background()
	account, _, _, bot := sqliteIdentityFixture(t, st)
	tenant := account.TenantID

	keyID := uuid.New()
	hash := BotAPIKeyHash("keel_bot_" + uuid.NewString())
	key, err := st.CreateBotAPIKey(ctx, tenant, keyID, hash, "keel_bot_abcd1234", account.ID, bot.ID, "primary")
	if err != nil {
		t.Fatal(err)
	}
	if key.KeyID != keyID || key.BotID != bot.ID || key.AccountID != account.ID {
		t.Fatalf("created key = %+v", key)
	}
	if _, err := st.CreateBotAPIKey(ctx, tenant, uuid.New(), hash, "keel_bot_other", account.ID, bot.ID, ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate hash err = %v, want ErrConflict", err)
	}
	if _, err := st.CreateBotAPIKey(ctx, tenant, uuid.New(), hash[:16], "prefix", account.ID, bot.ID, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("short hash err = %v, want ErrInvalid", err)
	}
	mismatch, err := st.CreateAccount(ctx, AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "mismatch-" + tenant.String()[:8],
		DisplayName: "Mismatch", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateBotAPIKey(ctx, tenant, uuid.New(), BotAPIKeyHash("mismatch-"+uuid.NewString()),
		"prefix", mismatch.ID, bot.ID, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("account/bot mismatch err = %v, want ErrInvalid", err)
	}
	lookedUp, err := st.LookupBotAPIKey(ctx, hash)
	if err != nil || lookedUp.KeyID != keyID {
		t.Fatalf("lookup = %+v err=%v", lookedUp, err)
	}
	first := time.Now().UTC().Truncate(time.Microsecond)
	if err := st.TouchBotAPIKey(ctx, tenant, keyID, first); err != nil {
		t.Fatal(err)
	}
	if err := st.TouchBotAPIKey(ctx, tenant, keyID, first.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	touched, err := st.GetBotAPIKey(ctx, tenant, keyID)
	if err != nil || touched.LastUsedAt == nil || !touched.LastUsedAt.Equal(first) {
		t.Fatalf("last_used_at = %v err=%v, want %v", touched.LastUsedAt, err, first)
	}
	if keys, err := st.ListBotAPIKeys(ctx, tenant, bot.ID, 0); err != nil || len(keys) != 1 {
		t.Fatalf("keys = %+v err=%v", keys, err)
	}

	session, err := st.CreateAuthSession(ctx, AuthSession{
		TenantID: tenant, SessionID: uuid.New(), AccountID: account.ID,
		IssuedAt: time.Now().UTC(), ExpiresAt: time.Now().UTC().Add(time.Hour),
		UserAgentHash: BotAPIKeyHash("agent"), IPHash: BotAPIKeyHash("ip"),
	})
	if err != nil {
		t.Fatal(err)
	}
	// The cookie lookup happens before the tenant is known on PostgreSQL; the
	// SQLite backend scans the initialized tenant catalog for the same answer.
	found, err := st.GetAuthSessionByID(ctx, session.SessionID)
	if err != nil || found.TenantID != tenant || found.AccountID != account.ID {
		t.Fatalf("session by id = %+v err=%v", found, err)
	}
	if list, err := st.ListAuthSessionsForAccount(ctx, tenant, account.ID, 0); err != nil || len(list) != 1 {
		t.Fatalf("account sessions = %+v err=%v", list, err)
	}
	if revoked, err := st.RevokeAuthSessionsForAccount(ctx, tenant, account.ID); err != nil || revoked != 1 {
		t.Fatalf("revoke all = %d err=%v", revoked, err)
	}
	if err := st.RevokeAuthSession(ctx, tenant, session.SessionID); err != nil {
		t.Fatalf("revoke is not idempotent: %v", err)
	}

	if err := st.RevokeBotAPIKey(ctx, tenant, keyID); err != nil {
		t.Fatal(err)
	}
	if err := st.RevokeBotAPIKey(ctx, tenant, keyID); err != nil {
		t.Fatalf("revoke is not idempotent: %v", err)
	}
	if _, err := st.LookupBotAPIKey(ctx, hash); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoked key lookup err = %v, want ErrNotFound", err)
	}

	other := uuid.New()
	if created, err := st.CreateTenantReport(ctx, other, "credentials-other"); err != nil || !created {
		t.Fatalf("create other tenant: created=%v err=%v", created, err)
	}
	if _, err := st.GetBotAPIKey(ctx, other, keyID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign key err = %v, want ErrNotFound", err)
	}
	if _, err := st.GetAuthSession(ctx, other, session.SessionID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign session err = %v, want ErrNotFound", err)
	}
}

func TestSQLiteAuthEventsOwnerBotAndQuota(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "identity-auth.db"))
	ctx := context.Background()
	account, _, profile, bot := sqliteIdentityFixture(t, st)
	tenant := account.TenantID

	if has, err := st.HasSuperAdmin(ctx); err != nil || has {
		t.Fatalf("HasSuperAdmin before bootstrap = %v, %v; want false", has, err)
	}
	admin, err := st.CreateAccount(ctx, AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "admin-" + tenant.String()[:8],
		DisplayName: "Admin", Kind: "human", PasswordHash: "admin-hash", IsSuperAdmin: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if has, err := st.HasSuperAdmin(ctx); err != nil || !has {
		t.Fatalf("HasSuperAdmin = %v, %v; want true", has, err)
	}
	first, found, err := st.FirstSuperAdminAccount(ctx, tenant)
	if err != nil || !found || first.ID != admin.ID {
		t.Fatalf("first super admin = %+v/%v err=%v", first, found, err)
	}
	if err := st.SetAccountDisabled(ctx, tenant, admin.ID, true); !errors.Is(err, ErrSuperAdminProtected) {
		t.Fatalf("disable super admin err = %v, want ErrSuperAdminProtected", err)
	}

	eventID, err := st.RecordAuthEvent(ctx, AuthEvent{
		TenantID: tenant, AccountID: &account.ID, Kind: AuthEventLoginSucceeded,
		Detail: map[string]any{"username": account.Username},
	})
	if err != nil || eventID == 0 {
		t.Fatalf("record auth event id=%d err=%v", eventID, err)
	}
	events, err := st.ListAuthEvents(ctx, tenant, AuthEventFilter{AccountID: account.ID}, 0)
	if err != nil || len(events) != 1 || events[0].Kind != AuthEventLoginSucceeded {
		t.Fatalf("auth events = %+v err=%v", events, err)
	}
	if _, err := st.ResetAccountPasswordByID(ctx, tenant, account.ID, "temporary-hash", admin.ID); err != nil {
		t.Fatal(err)
	}
	if must, err := st.AccountMustChangePassword(ctx, tenant, account.ID); err != nil || !must {
		t.Fatalf("must change = %v err=%v, want true", must, err)
	}
	if _, err := st.ChangeAccountPassword(ctx, tenant, account.ID, "final-hash", account.ID); err != nil {
		t.Fatal(err)
	}
	if must, err := st.AccountMustChangePassword(ctx, tenant, account.ID); err != nil || must {
		t.Fatalf("must change after change = %v err=%v, want false", must, err)
	}

	// Owner bot lookup: the Bot's Profile account is its owner; a session
	// written through CreateOwnedSession carries that owner relation.
	if owner, err := st.GetAccount(ctx, tenant, profile.AccountID); err != nil || owner.ID != account.ID {
		t.Fatalf("profile owner = %+v err=%v", owner, err)
	}
	sessionID := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: sessionID, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: admin.ID,
	}); err != nil {
		t.Fatal(err)
	}
	ownership, err := st.GetSessionOwnership(ctx, tenant, sessionID)
	if err != nil || ownership.BotID != bot.ID || ownership.AccountID != account.ID {
		t.Fatalf("session ownership = %+v err=%v", ownership, err)
	}
	owner, found, err := st.SessionOwnerAccount(ctx, tenant, sessionID)
	if err != nil || !found || owner != account.ID {
		t.Fatalf("session owner = %s/%v err=%v", owner, found, err)
	}
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: sessionID, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: admin.ID,
	}); err != nil {
		t.Fatalf("idempotent ownership repeat: %v", err)
	}
	victim := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: uuid.New(), BotID: bot.ID,
		AccountID: victim, CreatedByAccountID: admin.ID,
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("wrong owner err = %v, want ErrConflict", err)
	}

	// Quota is a control-database row and is writable on SQLite.
	defaults, err := st.GetTenantQuota(ctx, tenant)
	if err != nil || defaults.Streams != 20 {
		t.Fatalf("default quota = %+v err=%v", defaults, err)
	}
	if err := st.SetTenantQuota(ctx, tenant, 3, 1<<20, 1<<30); err != nil {
		t.Fatal(err)
	}
	quota, err := st.GetTenantQuota(ctx, tenant)
	if err != nil || quota.Streams != 3 || quota.BytesPerSec != 1<<20 || quota.StorageBytes != 1<<30 {
		t.Fatalf("quota = %+v err=%v", quota, err)
	}
	if _, err := st.GetTenantQuota(ctx, uuid.New()); !errors.Is(err, ErrNoTenant) {
		t.Fatalf("unknown tenant quota err = %v, want ErrNoTenant", err)
	}
	if err := st.SetTenantQuota(ctx, tenant, -1, 0, 0); err == nil {
		t.Fatal("negative quota was accepted")
	}
}

func TestSQLiteIdentityRestartDurability(t *testing.T) {
	ctx := context.Background()
	control := filepath.Join(t.TempDir(), "durable.db")
	st, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + control})
	if err != nil {
		t.Fatal(err)
	}
	account, _, _, bot := sqliteIdentityFixture(t, st)
	tenant := account.TenantID
	hash := BotAPIKeyHash("keel_bot_durable_" + uuid.NewString())
	key, err := st.CreateBotAPIKey(ctx, tenant, uuid.New(), hash, "keel_bot_durable", account.ID, bot.ID, "durable")
	if err != nil {
		t.Fatal(err)
	}
	tenantFile := filepath.Join(control+".tenants", tenant.String()+".db")
	if _, statErr := os.Stat(tenantFile); statErr != nil {
		t.Fatalf("tenant file %s: %v", tenantFile, statErr)
	}
	st.Close()
	if err := st.CloseError(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + control})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(reopened.Close)
	got, err := reopened.GetAccount(ctx, tenant, account.ID)
	if err != nil || got.Username != account.Username {
		t.Fatalf("account after restart = %+v err=%v", got, err)
	}
	if _, err := reopened.GetBot(ctx, tenant, bot.ID); err != nil {
		t.Fatalf("bot after restart: %v", err)
	}
	if found, err := reopened.LookupBotAPIKey(ctx, hash); err != nil || found.KeyID != key.KeyID {
		t.Fatalf("key after restart = %+v err=%v", found, err)
	}
}

func TestSQLiteBotOwnerRelationsAndBoardAdoption(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "identity-relations.db"))
	ctx := context.Background()
	account, _, profile, _ := sqliteIdentityFixture(t, st)
	tenant := account.TenantID

	owned, err := st.CreateBotWithOwner(ctx, BotRecord{
		TenantID: tenant, ID: "owned-bot", Name: "Owned", ProfileID: profile.ID,
		ModelKind: "text", DefaultModel: json.RawMessage(`{"providerId":"p","modelId":"m"}`),
		Harness: json.RawMessage(`{"tools":[]}`),
	}, account.ID, account.ID)
	if err != nil {
		t.Fatal(err)
	}
	has, err := st.HasResourceRelation(ctx, tenant, "bot", owned.ID,
		RelationOwner, RelationSubjectAccount, account.ID.String())
	if err != nil || !has {
		t.Fatalf("bot owner relation = %v err=%v", has, err)
	}
	if _, err := st.CreateBotWithOwner(ctx, BotRecord{
		TenantID: tenant, ID: "stale-bot", Name: "Stale", ProfileID: profile.ID,
		ModelKind: "text", DefaultModel: json.RawMessage(`{"providerId":"p","modelId":"m"}`),
		Harness: json.RawMessage(`{"tools":[]}`),
	}, uuid.New(), account.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale bot owner err = %v, want ErrConflict", err)
	}
	if _, err := st.CreateBotWithOwner(ctx, BotRecord{
		TenantID: tenant, ID: "dup-bot", Name: "Dup", ProfileID: profile.ID,
		ModelKind: "text", DefaultModel: json.RawMessage(`{"providerId":"p","modelId":"m"}`),
		Harness: json.RawMessage(`{"tools":[]}`),
	}, account.ID, account.ID); err != nil {
		t.Fatal(err)
	}

	// Rebind the profile to another account: the bot owner relation moves with
	// it in the same transaction.
	other, err := st.CreateAccount(ctx, AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "other-" + tenant.String()[:8],
		DisplayName: "Other", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	profile.AccountID = other.ID
	if _, err := st.UpdateProfileWithOwner(ctx, profile, account.ID, account.ID); err != nil {
		t.Fatalf("move profile owner: %v", err)
	}
	if has, err := st.HasResourceRelation(ctx, tenant, "bot", owned.ID,
		RelationOwner, RelationSubjectAccount, other.ID.String()); err != nil || !has {
		t.Fatalf("new bot owner relation = %v err=%v", has, err)
	}
	if has, err := st.HasResourceRelation(ctx, tenant, "bot", owned.ID,
		RelationOwner, RelationSubjectAccount, account.ID.String()); err != nil || has {
		t.Fatalf("stale bot owner relation = %v err=%v", has, err)
	}

	// Board channel adoption: an exact relation refuses, a descendant refuses,
	// and a fully relation-free channel is adopted exactly once.
	if _, err := st.PutResourceRelation(ctx, ResourceRelation{
		TenantID: tenant, ResourceType: "board_channel", ResourceID: "work/child",
		Relation: RelationViewer, SubjectType: RelationSubjectAccount,
		SubjectID: account.ID.String(), CreatedBy: account.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if created, err := st.PutResourceRelationIfOrphan(ctx, ResourceRelation{
		TenantID: tenant, ResourceType: "board_channel", ResourceID: "work",
		Relation: RelationOwner, SubjectType: RelationSubjectAccount,
		SubjectID: other.ID.String(), CreatedBy: other.ID,
	}, []string{"work"}); err != nil || created {
		t.Fatalf("descendant adoption created=%v err=%v, want refused", created, err)
	}
	adopted := ResourceRelation{
		TenantID: tenant, ResourceType: "board_channel", ResourceID: "fresh",
		Relation: RelationOwner, SubjectType: RelationSubjectAccount,
		SubjectID: other.ID.String(), CreatedBy: other.ID,
	}
	if created, err := st.PutResourceRelationIfOrphan(ctx, adopted, nil); err != nil || !created {
		t.Fatalf("orphan adoption created=%v err=%v", created, err)
	}
	if created, err := st.PutResourceRelationIfOrphan(ctx, adopted, nil); err != nil || created {
		t.Fatalf("second adoption created=%v err=%v, want false", created, err)
	}
	owners, err := st.ResourceOwnerAccounts(ctx, tenant, "board_channel", []string{"fresh", "work"})
	if err != nil || owners["fresh"] != other.ID || owners["work"] != uuid.Nil {
		t.Fatalf("owners = %+v err=%v", owners, err)
	}
	counts, err := st.ResourceRelationCounts(ctx, tenant, "board_channel", []string{"work/child", "fresh"}, nil)
	if err != nil || counts["work/child"] != 1 || counts["fresh"] != 0 {
		// The default relations are viewer/editor; only the first is a viewer.
		t.Fatalf("counts = %+v err=%v", counts, err)
	}
	counts, err = st.ResourceRelationCounts(ctx, tenant, "board_channel", []string{"work/child"}, []string{RelationViewer})
	if err != nil || counts["work/child"] != 1 {
		t.Fatalf("viewer counts = %+v err=%v", counts, err)
	}
	batch, err := st.ListResourceRelationsForResources(ctx, tenant, "board_channel", []string{"work/child", "fresh"}, 0)
	if err != nil || len(batch["work/child"]) != 1 || len(batch["fresh"]) != 1 {
		t.Fatalf("batch relations = %+v err=%v", batch, err)
	}
}

func TestSQLiteBootstrapTokenStateAndLive(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "identity-bootstrap.db"))
	ctx := context.Background()
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "bootstrap"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	hash := BotAPIKeyHash("keel_setup_" + uuid.NewString())
	if created, err := st.EnsureBootstrapToken(ctx, tenant, hash, time.Now().UTC().Add(time.Hour), "env"); err != nil || !created {
		t.Fatalf("ensure token created=%v err=%v", created, err)
	}
	if created, err := st.EnsureBootstrapToken(ctx, tenant, hash, time.Now().UTC().Add(time.Hour), "env"); err != nil || created {
		t.Fatalf("second ensure created=%v err=%v", created, err)
	}
	state, err := st.BootstrapTokenState(ctx, tenant, hash, time.Now().UTC())
	if err != nil || state != BootstrapTokenValid {
		t.Fatalf("token state = %q err=%v", state, err)
	}
	if live, err := st.LiveBootstrapToken(ctx, tenant, time.Now().UTC()); err != nil || !live {
		t.Fatalf("live token = %v err=%v", live, err)
	}
	if unknown, err := st.BootstrapTokenState(ctx, tenant, BotAPIKeyHash("other"), time.Now().UTC()); err != nil || unknown != BootstrapTokenUnknown {
		t.Fatalf("unknown state = %q err=%v", unknown, err)
	}
	expired := BotAPIKeyHash("keel_setup_expired_" + uuid.NewString())
	if _, err := st.EnsureLiveBootstrapToken(ctx, tenant, expired, time.Now().UTC(), BootstrapTokenTTL); err != nil {
		t.Fatal(err)
	}
	if live, err := st.LiveBootstrapToken(ctx, tenant, time.Now().UTC()); err != nil || !live {
		t.Fatalf("live after refresh = %v err=%v", live, err)
	}
}

func TestSQLiteSessionOwnershipInheritanceAndStaleBotOwner(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "identity-sessions.db"))
	ctx := context.Background()
	account, _, profile, bot := sqliteIdentityFixture(t, st)
	tenant := account.TenantID

	// Account-owned legacy session, then a child inherits the same relation.
	parent := uuid.New()
	if err := st.CreateAccountOwnedSession(ctx, tenant, parent, account.ID); err != nil {
		t.Fatalf("account-owned session: %v", err)
	}
	owner, found, err := st.SessionOwnerAccount(ctx, tenant, parent)
	if err != nil || !found || owner != account.ID {
		t.Fatalf("account owner = %s/%v err=%v", owner, found, err)
	}
	child := uuid.New()
	if err := st.CreateSessionLikeParent(ctx, tenant, parent, child); err != nil {
		t.Fatalf("inherit session owner: %v", err)
	}
	owner, found, err = st.SessionOwnerAccount(ctx, tenant, child)
	if err != nil || !found || owner != account.ID {
		t.Fatalf("inherited owner = %s/%v err=%v", owner, found, err)
	}

	// A spawned session names a member bot and takes that bot's profile account.
	member, err := st.CreateBot(ctx, BotRecord{
		TenantID: tenant, ID: "member", Name: "Member", ProfileID: profile.ID,
		ModelKind: "text", DefaultModel: json.RawMessage(`{"providerId":"p","modelId":"m"}`),
		Harness: json.RawMessage(`{"tools":[]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	botParent := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: botParent, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatalf("bot parent session: %v", err)
	}
	spawned := uuid.New()
	if err := st.CreateSpawnedSession(ctx, tenant, botParent, spawned, member.ID); err != nil {
		t.Fatalf("spawned session: %v", err)
	}
	ownership, err := st.GetSessionOwnership(ctx, tenant, spawned)
	if err != nil || ownership.BotID != member.ID || ownership.AccountID != account.ID {
		t.Fatalf("spawned ownership = %+v err=%v", ownership, err)
	}

	// Stale owner on update is a conflict; the matching owner succeeds.
	other, err := st.CreateAccount(ctx, AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "stale-" + tenant.String()[:8],
		DisplayName: "Stale Other", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	update := bot
	update.Name = "Renamed"
	if _, err := st.UpdateBotWithOwner(ctx, update, false, other.ID, account.ID, account.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale owner update err = %v, want ErrConflict", err)
	}
	if _, err := st.UpdateBotWithOwner(ctx, update, false, account.ID, account.ID, account.ID); err != nil {
		t.Fatalf("matching owner update: %v", err)
	}

	// A role/profile still referenced cannot be deleted; an unreferenced one can.
	if err := st.DeleteProfile(ctx, tenant, profile.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("delete referenced profile = %v, want ErrConflict", err)
	}
	spareRole, err := st.CreateRole(ctx, RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "Spare"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteRole(ctx, tenant, spareRole.ID); err != nil {
		t.Fatalf("delete unreferenced role: %v", err)
	}
}

func TestSQLiteAuditReadProjectionAndFilters(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "identity-audit.db"))
	ctx := context.Background()
	account, _, _, bot := sqliteIdentityFixture(t, st)
	tenant := account.TenantID

	group, err := st.CreatePermissionGroup(ctx, PermissionGroupRecord{
		TenantID: tenant, ID: uuid.New(), Name: "Operators",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddPermissionGroupGrant(ctx, tenant, group.ID, "session.read", PermissionScopeTenant); err != nil {
		t.Fatal(err)
	}
	deniedID, err := st.RecordAuthEvent(ctx, AuthEvent{
		TenantID: tenant, AccountID: &account.ID, ActorAccountID: &account.ID,
		Kind: AuthEventPermissionDenied, Result: AuthResultDenied,
		Detail: map[string]any{
			"bot_id":       bot.ID,
			"group_id":     group.ID.String(),
			"required_key": "session.write",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.RecordAuthEvent(ctx, AuthEvent{
		TenantID: tenant, Kind: "bot.invoked", Result: AuthResultOK,
		Detail: map[string]any{"result": "failed", "bot_id": bot.ID},
	}); err != nil {
		t.Fatal(err)
	}

	page, err := st.QueryAuditEvents(ctx, tenant, AuditReadFilter{Kinds: []string{AuthEventPermissionDenied}})
	if err != nil || len(page.Events) != 1 {
		t.Fatalf("audit page = %+v err=%v", page, err)
	}
	event := page.Events[0]
	if event.EventID != deniedID || event.Result != AuthResultDenied {
		t.Fatalf("audit event = %+v", event)
	}
	if event.Actor == nil || event.Actor.DisplayName != "Owner" ||
		event.Subject == nil || event.Subject.Username != account.Username {
		t.Fatalf("joined accounts = %+v %+v", event.Actor, event.Subject)
	}
	if event.BotName != bot.Name || event.GroupName != group.Name {
		t.Fatalf("joined objects = bot %q group %q", event.BotName, event.GroupName)
	}
	if event.BotOwner == nil || event.BotOwner.ID != account.ID {
		t.Fatalf("bot owner = %+v", event.BotOwner)
	}

	if byID, err := st.GetAuditEventByID(ctx, tenant, deniedID); err != nil || byID.EventID != deniedID {
		t.Fatalf("audit by id = %+v err=%v", byID, err)
	}
	if page, err := st.QueryAuditEvents(ctx, tenant, AuditReadFilter{Query: "session.write"}); err != nil || len(page.Events) != 1 {
		t.Fatalf("audit query filter = %+v err=%v", page, err)
	}
	// bot.invoked's effective result is detail.result, not the write result.
	if page, err := st.QueryAuditEvents(ctx, tenant, AuditReadFilter{Results: []string{"failed"}}); err != nil ||
		len(page.Events) != 1 || page.Events[0].Kind != "bot.invoked" {
		t.Fatalf("effective result filter = %+v err=%v", page, err)
	}
	groups, err := st.AuditGrantableGroups(ctx, tenant, []string{"session.read", "missing"})
	if err != nil || len(groups["session.read"]) != 1 || groups["session.read"][0] != group.Name {
		t.Fatalf("grantable groups = %+v err=%v", groups, err)
	}
	firstPage, err := st.QueryAuditEvents(ctx, tenant, AuditReadFilter{Limit: 1})
	if err != nil || len(firstPage.Events) != 1 || !firstPage.HasMore || firstPage.NextCursor == "" {
		t.Fatalf("audit first page = %+v err=%v", firstPage, err)
	}
	secondPage, err := st.QueryAuditEvents(ctx, tenant, AuditReadFilter{Limit: 1, After: firstPage.NextCursor})
	if err != nil || len(secondPage.Events) != 1 ||
		secondPage.Events[0].EventID == firstPage.Events[0].EventID {
		t.Fatalf("audit second page = %+v err=%v", secondPage, err)
	}

	// Unknown tenant: the read projection answers PostgreSQL's empty shape.
	unknown := uuid.New()
	if page, err := st.QueryAuditEvents(ctx, unknown, AuditReadFilter{}); err != nil || len(page.Events) != 0 {
		t.Fatalf("unknown tenant page = %+v err=%v", page, err)
	}
	if _, err := st.GetAuditEventByID(ctx, unknown, deniedID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown tenant get = %v, want ErrNotFound", err)
	}
	if groups, err := st.AuditGrantableGroups(ctx, unknown, []string{"session.read"}); err != nil || len(groups) != 0 {
		t.Fatalf("unknown tenant groups = %+v err=%v", groups, err)
	}
}

func TestSQLiteLiveBootstrapTokenIgnoresMoreThanTwentyUsedTokens(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "identity-live-token.db"))
	ctx := context.Background()
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "live-token"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	liveHash := BotAPIKeyHash("keel_setup_live_" + uuid.NewString())
	if _, err := st.CreateBootstrapToken(ctx, tenant, liveHash, time.Now().UTC().Add(time.Hour), "test"); err != nil {
		t.Fatal(err)
	}
	// Twenty-five newer tokens are redeemed. The live token is older than the
	// LIMIT 20 window, so an implementation that filters used rows in Go would
	// answer false.
	for i := 0; i < 25; i++ {
		hash := BotAPIKeyHash(fmt.Sprintf("keel_setup_used_%d_%s", i, uuid.NewString()))
		id, err := st.CreateBootstrapToken(ctx, tenant, hash, time.Now().UTC().Add(time.Hour), "test")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.RecordAuthEvent(ctx, AuthEvent{
			TenantID: tenant, Kind: AuthEventBootstrapUsed,
			Detail: map[string]any{"token_event_id": id},
		}); err != nil {
			t.Fatal(err)
		}
	}
	if live, err := st.LiveBootstrapToken(ctx, tenant, time.Now().UTC()); err != nil || !live {
		t.Fatalf("live token behind 25 used tokens = %v err=%v, want true", live, err)
	}
}

func TestSQLiteListProfilesForAccountRejectsNilAccount(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "identity-profile-nil.db"))
	ctx := context.Background()
	account, _, _, _ := sqliteIdentityFixture(t, st)
	if _, err := st.ListProfilesForAccount(ctx, account.TenantID, uuid.Nil, 0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil account list = %v, want ErrInvalid", err)
	}
}

func TestSQLiteResetPasswordInputValidationAndTrim(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "identity-reset.db"))
	ctx := context.Background()
	account, _, _, _ := sqliteIdentityFixture(t, st)
	tenant := account.TenantID

	if _, err := st.ResetAccountPassword(ctx, tenant, "   ", "hash", "actor"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("blank username = %v, want ErrInvalid", err)
	}
	if _, err := st.ResetAccountPassword(ctx, uuid.Nil, account.Username, "hash", "actor"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil tenant = %v, want ErrInvalid", err)
	}
	if _, err := st.ResetAccountPassword(ctx, tenant, account.Username, "   ", "actor"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("blank hash = %v, want ErrInvalid", err)
	}
	if _, err := st.ResetAccountPasswordByID(ctx, tenant, uuid.Nil, "hash", account.ID); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil account = %v, want ErrInvalid", err)
	}
	if _, err := st.ResetAccountPasswordByID(ctx, tenant, account.ID, "  ", account.ID); !errors.Is(err, ErrInvalid) {
		t.Fatalf("blank by-id hash = %v, want ErrInvalid", err)
	}
	reset, err := st.ResetAccountPassword(ctx, tenant, "  "+account.Username+"  ", "temporary", account.ID.String())
	if err != nil || reset.ID != account.ID {
		t.Fatalf("trimmed username reset = %+v err=%v", reset, err)
	}
}

func TestSQLiteConstraintViolationsMapToInvalid(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "identity-constraints.db"))
	ctx := context.Background()
	account, _, _, _ := sqliteIdentityFixture(t, st)
	tenant := account.TenantID

	checkErr := st.TenantScoped(ctx, tenant, func(tx TenantTx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO accounts (tenant_id, account_id, username, display_name, kind)
			 VALUES (?1, ?2, 'check-robot', 'Check', 'robot')`,
			tenant.String(), uuid.NewString())
		return err
	})
	if checkErr == nil {
		t.Fatal("CHECK violation was accepted")
	}
	if mapped := identityWriteError("direct check", checkErr); !errors.Is(mapped, ErrInvalid) {
		t.Fatalf("CHECK error = %v, want ErrInvalid", mapped)
	}

	notNullErr := st.TenantScoped(ctx, tenant, func(tx TenantTx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO auth_events (tenant_id, kind) VALUES (?1, NULL)`, tenant.String())
		return err
	})
	if notNullErr == nil {
		t.Fatal("NOT NULL violation was accepted")
	}
	if mapped := identityWriteError("direct not null", notNullErr); !errors.Is(mapped, ErrInvalid) {
		t.Fatalf("NOT NULL error = %v, want ErrInvalid", mapped)
	}
}

func TestSQLiteCredentialLookupSpansSecondTenant(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "identity-multitenant.db"))
	ctx := context.Background()
	tenantA := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	tenantB := uuid.MustParse("00000000-0000-0000-0000-000000000002")
	for _, tenant := range []uuid.UUID{tenantA, tenantB} {
		if created, err := st.CreateTenantReport(ctx, tenant, "multi-"+tenant.String()[:8]); err != nil || !created {
			t.Fatalf("create tenant %s: created=%v err=%v", tenant, created, err)
		}
	}
	// Initialize A (it sorts first) so the credential scan visits an empty
	// tenant file before B's.
	emptyAccount, err := st.CreateAccount(ctx, AccountRecord{
		TenantID: tenantA, ID: uuid.New(), Username: "empty-" + tenantA.String()[:8],
		DisplayName: "Empty", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = emptyAccount
	account, _, _, bot := sqliteIdentityFixtureForTenant(t, st, tenantB)
	keyHash := BotAPIKeyHash("keel_bot_multitenant_" + uuid.NewString())
	if _, err := st.CreateBotAPIKey(ctx, tenantB, uuid.New(), keyHash, "keel_bot_multi", account.ID, bot.ID, "multi"); err != nil {
		t.Fatal(err)
	}
	if key, err := st.LookupBotAPIKey(ctx, keyHash); err != nil || key.TenantID != tenantB {
		t.Fatalf("bot key lookup = %+v err=%v, want tenant B", key, err)
	}
	session, err := st.CreateAuthSession(ctx, AuthSession{
		TenantID: tenantB, SessionID: uuid.New(), AccountID: account.ID,
		IssuedAt: time.Now().UTC(), ExpiresAt: time.Now().UTC().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	if found, err := st.GetAuthSessionByID(ctx, session.SessionID); err != nil || found.TenantID != tenantB {
		t.Fatalf("auth session lookup = %+v err=%v, want tenant B", found, err)
	}
}

// sqliteIdentityFixtureForTenant builds the identity graph in an explicit
// tenant, for the multi-tenant credential scan test.
func sqliteIdentityFixtureForTenant(t *testing.T, st *Store, tenant uuid.UUID) (AccountRecord, RoleRecord, ProfileRecord, BotRecord) {
	t.Helper()
	ctx := context.Background()
	account, err := st.CreateAccount(ctx, AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "owner-" + tenant.String()[:8],
		DisplayName: "Owner", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	role, err := st.CreateRole(ctx, RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "Role"})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := st.CreateProfile(ctx, ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: account.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	bot, err := st.CreateBot(ctx, BotRecord{
		TenantID: tenant, ID: "bot-" + tenant.String()[:8], Name: "Bot",
		ProfileID: profile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"p","modelId":"m"}`),
		Harness:      json.RawMessage(`{"tools":[]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	return account, role, profile, bot
}

func TestSQLiteUnknownTenantReadsMatchPostgresEmptyAnswers(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "identity-unknown.db"))
	ctx := context.Background()
	unknown := uuid.MustParse("00000000-0000-0000-0000-0000000000ff")

	if _, err := st.GetAccount(ctx, unknown, uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetAccount = %v, want ErrNotFound", err)
	}
	if _, err := st.GetAccountByUsername(ctx, unknown, "nobody"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetAccountByUsername = %v, want ErrNotFound", err)
	}
	if _, err := st.GetRole(ctx, unknown, uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetRole = %v, want ErrNotFound", err)
	}
	if _, err := st.GetProfile(ctx, unknown, uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetProfile = %v, want ErrNotFound", err)
	}
	if _, err := st.GetBot(ctx, unknown, "bot"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetBot = %v, want ErrNotFound", err)
	}
	if _, err := st.GetTeamBot(ctx, unknown, "team"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetTeamBot = %v, want ErrNotFound", err)
	}
	if _, err := st.GetPermissionGroup(ctx, unknown, uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetPermissionGroup = %v, want ErrNotFound", err)
	}
	if _, err := st.GetBotAPIKey(ctx, unknown, uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetBotAPIKey = %v, want ErrNotFound", err)
	}
	if _, err := st.GetAuthSession(ctx, unknown, uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetAuthSession = %v, want ErrNotFound", err)
	}
	if _, err := st.GetSessionOwnership(ctx, unknown, uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetSessionOwnership = %v, want ErrNotFound", err)
	}
	if _, found, err := st.FirstSuperAdminAccount(ctx, unknown); err != nil || found {
		t.Fatalf("FirstSuperAdminAccount = %v/%v, want false,nil", found, err)
	}
	if owner, found, err := st.SessionOwnerAccount(ctx, unknown, uuid.New()); err != nil || found || owner != uuid.Nil {
		t.Fatalf("SessionOwnerAccount = %s/%v/%v, want zero,false,nil", owner, found, err)
	}
	if must, err := st.AccountMustChangePassword(ctx, unknown, uuid.New()); err != nil || must {
		t.Fatalf("AccountMustChangePassword = %v/%v, want false,nil", must, err)
	}
	if ok, err := st.HasResourceRelation(ctx, unknown, "r", "id", RelationOwner, RelationSubjectAccount, "a"); err != nil || ok {
		t.Fatalf("HasResourceRelation = %v/%v, want false,nil", ok, err)
	}
	if _, err := st.PermissionGroupMembership(ctx, unknown, uuid.New(), uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("PermissionGroupMembership = %v, want ErrNotFound", err)
	}
	if live, err := st.LiveBootstrapToken(ctx, unknown, time.Now().UTC()); err != nil || live {
		t.Fatalf("LiveBootstrapToken = %v/%v, want false,nil", live, err)
	}
	if state, err := st.BootstrapTokenState(ctx, unknown, BotAPIKeyHash("x"), time.Now().UTC()); err != nil || state != BootstrapTokenUnknown {
		t.Fatalf("BootstrapTokenState = %q/%v, want unknown,nil", state, err)
	}

	if list, err := st.ListAccounts(ctx, unknown, 0); err != nil || len(list) != 0 {
		t.Fatalf("ListAccounts = %+v/%v, want empty", list, err)
	}
	if list, err := st.ListRoles(ctx, unknown, 0); err != nil || len(list) != 0 {
		t.Fatalf("ListRoles = %+v/%v, want empty", list, err)
	}
	if list, err := st.ListProfiles(ctx, unknown, 0); err != nil || len(list) != 0 {
		t.Fatalf("ListProfiles = %+v/%v, want empty", list, err)
	}
	if list, err := st.ListBots(ctx, unknown, true, 0); err != nil || len(list) != 0 {
		t.Fatalf("ListBots = %+v/%v, want empty", list, err)
	}
	if list, err := st.ListTeamBots(ctx, unknown, true, 0); err != nil || len(list) != 0 {
		t.Fatalf("ListTeamBots = %+v/%v, want empty", list, err)
	}
	if list, err := st.ListPermissionGroups(ctx, unknown, 0); err != nil || len(list) != 0 {
		t.Fatalf("ListPermissionGroups = %+v/%v, want empty", list, err)
	}
	if list, err := st.ListBotAPIKeys(ctx, unknown, "", 0); err != nil || len(list) != 0 {
		t.Fatalf("ListBotAPIKeys = %+v/%v, want empty", list, err)
	}
	if list, err := st.ListAuthSessionsForAccount(ctx, unknown, uuid.New(), 0); err != nil || len(list) != 0 {
		t.Fatalf("ListAuthSessionsForAccount = %+v/%v, want empty", list, err)
	}
	if list, err := st.ListResourceRelations(ctx, unknown, "r", "id", 0); err != nil || len(list) != 0 {
		t.Fatalf("ListResourceRelations = %+v/%v, want empty", list, err)
	}
	if list, err := st.ListAuthEvents(ctx, unknown, AuthEventFilter{}, 0); err != nil || len(list) != 0 {
		t.Fatalf("ListAuthEvents = %+v/%v, want empty", list, err)
	}
	if owners, err := st.ResourceOwnerAccounts(ctx, unknown, "r", []string{"id"}); err != nil || len(owners) != 0 {
		t.Fatalf("ResourceOwnerAccounts = %+v/%v, want empty", owners, err)
	}
}

func TestSQLiteCreateBotWithAccountProfileIsAtomic(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "bot-identity.db"))
	ctx := context.Background()
	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "bot-id-"+tenant.String()[:8]); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	actor, err := st.CreateAccount(ctx, AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "actor-" + tenant.String()[:8],
		DisplayName: "Actor", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	account := AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "sprite-" + tenant.String()[:8],
		DisplayName: "Sprite One", Kind: "bot",
	}
	role := RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "Sprite One", Instruction: "# Persona\nBe concise."}
	profile := ProfileRecord{TenantID: tenant, ID: uuid.New(), AccountID: account.ID, RoleID: role.ID}
	bot := BotRecord{
		TenantID: tenant, ID: "bot-" + tenant.String()[:8], Name: "Sprite One",
		ProfileID: profile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"magpie","modelId":"qwen"}`),
		Harness:      json.RawMessage(`{"tools":[],"context":{"permissions":[]}}`),
	}
	created, err := st.CreateBotWithAccountProfile(ctx, account, role, profile, bot, actor.ID)
	if err != nil {
		t.Fatalf("create bot identity: %v", err)
	}
	if created.ID != bot.ID || created.ProfileID != profile.ID {
		t.Fatalf("created bot = %+v", created)
	}
	storedAccount, err := st.GetAccount(ctx, tenant, account.ID)
	if err != nil || storedAccount.Kind != "bot" || storedAccount.PasswordHash != "" {
		t.Fatalf("stored account = %+v err=%v", storedAccount, err)
	}
	storedRole, err := st.GetRole(ctx, tenant, role.ID)
	if err != nil || storedRole.Instruction != role.Instruction {
		t.Fatalf("stored role = %+v err=%v", storedRole, err)
	}
	if _, err := st.GetProfile(ctx, tenant, profile.ID); err != nil {
		t.Fatalf("stored profile: %v", err)
	}
	if _, err := st.GetBot(ctx, tenant, bot.ID); err != nil {
		t.Fatalf("stored bot: %v", err)
	}

	// A duplicate username rolls the whole insert back: no second bot, no
	// orphan profile/role, and no second account row.
	accountsBefore, err := st.ListAccounts(ctx, tenant, 100)
	if err != nil {
		t.Fatal(err)
	}
	profilesBefore, err := st.ListProfiles(ctx, tenant, 100)
	if err != nil {
		t.Fatal(err)
	}
	duplicate := account
	duplicate.ID = uuid.New()
	duplicateRole := RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "Duplicate", Instruction: "x"}
	duplicateProfile := ProfileRecord{TenantID: tenant, ID: uuid.New(), AccountID: duplicate.ID, RoleID: duplicateRole.ID}
	duplicateBot := bot
	duplicateBot.ID = "bot-dup-" + tenant.String()[:8]
	duplicateBot.ProfileID = duplicateProfile.ID
	if _, err := st.CreateBotWithAccountProfile(ctx, duplicate, duplicateRole, duplicateProfile, duplicateBot, actor.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate username err = %v, want ErrConflict", err)
	}
	accountsAfter, err := st.ListAccounts(ctx, tenant, 100)
	if err != nil {
		t.Fatal(err)
	}
	profilesAfter, err := st.ListProfiles(ctx, tenant, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(accountsAfter) != len(accountsBefore) || len(profilesAfter) != len(profilesBefore) {
		t.Fatalf("rollback left rows: accounts %d→%d, profiles %d→%d",
			len(accountsBefore), len(accountsAfter), len(profilesBefore), len(profilesAfter))
	}
}

func TestSQLiteBotDefaultReasoningAndAvatar(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "identity-bot-defaults.db"))
	ctx := context.Background()
	_, _, _, bot := sqliteIdentityFixture(t, st)
	tenant := bot.TenantID

	if bot.DefaultReasoning != "" || len(bot.Avatar) != 0 {
		t.Fatalf("new bot defaults = (%q, %s), want empty",
			bot.DefaultReasoning, bot.Avatar)
	}
	bot.DefaultReasoning = "high"
	bot.Avatar = json.RawMessage(`{"kind":"text","text":"K","preset":0}`)
	updated, err := st.UpdateBot(ctx, bot, false)
	if err != nil {
		t.Fatalf("update bot defaults: %v", err)
	}
	if updated.DefaultReasoning != "high" || !jsonDocEqual(t, updated.Avatar, `{"kind":"text","text":"K","preset":0}`) {
		t.Fatalf("updated bot = %+v", updated)
	}

	got, err := st.GetBot(ctx, tenant, bot.ID)
	if err != nil {
		t.Fatalf("get bot: %v", err)
	}
	if got.DefaultReasoning != "high" || string(got.Avatar) != string(updated.Avatar) {
		t.Fatalf("get bot defaults = (%q, %s)", got.DefaultReasoning, got.Avatar)
	}
	listed, err := st.ListBots(ctx, tenant, false, 0)
	if err != nil || len(listed) != 1 {
		t.Fatalf("list bots = %+v err=%v", listed, err)
	}
	if listed[0].DefaultReasoning != "high" || string(listed[0].Avatar) != string(updated.Avatar) {
		t.Fatalf("listed bot defaults = (%q, %s)", listed[0].DefaultReasoning, listed[0].Avatar)
	}

	// Clearing is a real write: '' for the level and NULL for the avatar.
	got.DefaultReasoning = ""
	got.Avatar = nil
	cleared, err := st.UpdateBot(ctx, got, false)
	if err != nil {
		t.Fatalf("clear bot defaults: %v", err)
	}
	if cleared.DefaultReasoning != "" || len(cleared.Avatar) != 0 {
		t.Fatalf("cleared bot = (%q, %s), want empty",
			cleared.DefaultReasoning, cleared.Avatar)
	}
	reloaded, err := st.GetBot(ctx, tenant, bot.ID)
	if err != nil || reloaded.DefaultReasoning != "" || len(reloaded.Avatar) != 0 {
		t.Fatalf("reloaded cleared bot = (%+v, %s) err=%v",
			reloaded.DefaultReasoning, reloaded.Avatar, err)
	}
}

func TestSQLiteUpdateBotWithGrantReplacementKeepsIdentityFacts(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "identity-bot-grants.db"))
	ctx := context.Background()
	_, _, _, bot := sqliteIdentityFixture(t, st)
	tenant := bot.TenantID
	botAccount, err := st.CreateAccount(ctx, AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "bot-" + tenant.String()[:8],
		DisplayName: "Bot Owner", Kind: "bot",
	})
	if err != nil {
		t.Fatalf("create bot account: %v", err)
	}
	role, err := st.CreateRole(ctx, RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "Repair"})
	if err != nil {
		t.Fatalf("create role: %v", err)
	}
	botProfile, err := st.CreateProfile(ctx, ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: botAccount.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatalf("create bot profile: %v", err)
	}
	bot.ProfileID = botProfile.ID
	bot.DefaultReasoning = "high"
	bot.Avatar = json.RawMessage(`{"kind":"mascot","nonce":2}`)
	if _, err := st.UpdateBot(ctx, bot, false); err != nil {
		t.Fatalf("seed identity facts: %v", err)
	}

	updated, replacement, err := st.UpdateBotWithGrantReplacement(ctx, bot, false,
		botAccount.ID, []GrantKeyScope{{Key: "session.read", Scope: "own"}}, botAccount.ID)
	if err != nil {
		t.Fatalf("grant replacement: %v", err)
	}
	if len(replacement.Granted) == 0 {
		t.Fatalf("replacement granted nothing: %+v", replacement)
	}
	if updated.DefaultReasoning != "high" || len(updated.Avatar) == 0 {
		t.Fatalf("repair cleared identity facts: (%q, %s)", updated.DefaultReasoning, updated.Avatar)
	}
	read, err := st.GetBot(ctx, tenant, bot.ID)
	if err != nil || read.DefaultReasoning != "high" || !jsonDocEqual(t, read.Avatar, `{"kind":"mascot","nonce":2}`) {
		t.Fatalf("read after repair = (%q, %s) err=%v", read.DefaultReasoning, read.Avatar, err)
	}
}
