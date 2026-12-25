package store

// SQLite coverage for the Bot/Session Sandbox associations and the
// effective-access union (change keel-work-ia C.2/C.4 prerequisites). The
// PostgreSQL twin is sandbox_grants_pg_test.go.

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func containsSandboxSource(sources []string, want string) bool {
	for _, source := range sources {
		if source == want {
			return true
		}
	}
	return false
}

// createSandboxTestBot adds one more Bot to an existing tenant, sharing the
// fixture profile so the test does not need a second account.
func createSandboxTestBot(t *testing.T, st *Store, tenant, profileID uuid.UUID, botID string) BotRecord {
	t.Helper()
	bot, err := st.CreateBot(context.Background(), BotRecord{
		TenantID: tenant, ID: botID, Name: botID, ProfileID: profileID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness:      json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("create bot %s: %v", botID, err)
	}
	return bot
}

// sandboxGrantFixture builds: tenant with ownerBot owning device://local, a child
// sandbox, a second Bot, and a project that the second Bot is a member of.
func sandboxGrantFixture(t *testing.T, st *Store) (AccountRecord, BotRecord, BotRecord, uuid.UUID, string, string) {
	t.Helper()
	ctx := context.Background()
	account, _, profile, ownerBot := sqliteIdentityFixture(t, st)
	tenant := account.TenantID
	if _, err := st.CreateDevice(ctx, DeviceRecord{
		TenantID: tenant, DeviceID: "local", Name: "Local", OwnerBotID: ownerBot.ID,
		SSHAddress: "ssh://deploy@10.0.4.21:22", RootAddress: "device://local",
		Probed: true, Status: "online",
	}); err != nil {
		t.Fatalf("create device: %v", err)
	}
	const childID = "sandbox://local/support"
	if _, err := st.CreateSandbox(ctx, SandboxRecord{
		TenantID: tenant, SandboxID: childID, DeviceID: "local",
		ParentAddress: "device://local", OwnerBotID: ownerBot.ID,
	}); err != nil {
		t.Fatalf("create child sandbox: %v", err)
	}
	extraBot := createSandboxTestBot(t, st, tenant, profile.ID, "bot-extra")
	project, err := st.CreateProject(ctx, ProjectRecord{TenantID: tenant, ProjectID: uuid.New(), Name: "售后"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddProjectMember(ctx, tenant, project.ProjectID, extraBot.ID); err != nil {
		t.Fatal(err)
	}
	return account, ownerBot, extraBot, project.ProjectID, childID, "device://local"
}

func TestSQLiteEffectiveSandboxAccessUnion(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "effective-sandboxes.db"))
	ctx := context.Background()
	account, ownerBot, extraBot, projectID, childID, rootID := sandboxGrantFixture(t, st)
	tenant := account.TenantID

	// No grant: an existing Bot and Sandbox still yield no access.
	if access, err := st.EffectiveSandboxAccess(ctx, tenant, extraBot.ID, childID); err != nil || access != "" {
		t.Fatalf("no-grant effective access = %q err=%v, want empty", access, err)
	}

	// Project group branch.
	if _, err := st.AddProjectSandbox(ctx, tenant, projectID, childID, "read"); err != nil {
		t.Fatal(err)
	}
	if access, err := st.EffectiveSandboxAccess(ctx, tenant, extraBot.ID, childID); err != nil || access != "read" {
		t.Fatalf("project union = %q err=%v, want read", access, err)
	}

	// Bot extra grant unions with the project group instead of replacing it.
	if created, err := st.AddBotSandbox(ctx, tenant, extraBot.ID, childID, "write"); err != nil || !created {
		t.Fatalf("add bot grant created=%v err=%v", created, err)
	}
	if access, err := st.EffectiveSandboxAccess(ctx, tenant, extraBot.ID, childID); err != nil || access != "read,write" {
		t.Fatalf("project+bot union = %q err=%v, want read,write", access, err)
	}
	if created, err := st.AddBotSandbox(ctx, tenant, extraBot.ID, childID, "write,delete"); err != nil || created {
		t.Fatalf("re-add bot grant created=%v err=%v, want access update", created, err)
	}
	if access, err := st.EffectiveSandboxAccess(ctx, tenant, extraBot.ID, childID); err != nil || access != "read,write,delete" {
		t.Fatalf("project+bot delete union = %q err=%v, want full", access, err)
	}

	// Removing the project grant keeps the Bot extra grant (independence).
	if err := st.RemoveProjectSandbox(ctx, tenant, projectID, childID); err != nil {
		t.Fatal(err)
	}
	if access, err := st.EffectiveSandboxAccess(ctx, tenant, extraBot.ID, childID); err != nil || access != "write,delete" {
		t.Fatalf("bot-only effective access = %q err=%v, want the extra grant", access, err)
	}
	if err := st.RemoveBotSandbox(ctx, tenant, extraBot.ID, childID); err != nil {
		t.Fatal(err)
	}
	if access, err := st.EffectiveSandboxAccess(ctx, tenant, extraBot.ID, childID); err != nil || access != "" {
		t.Fatalf("after both removals = %q err=%v, want empty", access, err)
	}

	// Owner-bot branch: full capability on the root and every descendant, even
	// with no grant rows at all.
	for _, sandboxID := range []string{rootID, childID} {
		if access, err := st.EffectiveSandboxAccess(ctx, tenant, ownerBot.ID, sandboxID); err != nil || access != "read,write,delete" {
			t.Fatalf("owner-bot access on %s = %q err=%v, want full", sandboxID, access, err)
		}
	}

	// The effective list reports one row per Sandbox with source labels.
	if _, err := st.AddProjectSandbox(ctx, tenant, projectID, childID, "read"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddBotSandbox(ctx, tenant, extraBot.ID, childID, "write"); err != nil {
		t.Fatal(err)
	}
	effective, err := st.ListEffectiveBotSandboxes(ctx, tenant, extraBot.ID, 0)
	if err != nil || len(effective) != 1 {
		t.Fatalf("effective list = %+v err=%v", effective, err)
	}
	if effective[0].Access != "read,write" {
		t.Fatalf("effective access = %q, want read,write", effective[0].Access)
	}
	if len(effective[0].Sources) != 2 || !containsSandboxSource(effective[0].Sources, SandboxSourceProject) || !containsSandboxSource(effective[0].Sources, SandboxSourceBot) {
		t.Fatalf("effective sources = %v, want project+bot", effective[0].Sources)
	}
	ownerEffective, err := st.ListEffectiveBotSandboxes(ctx, tenant, ownerBot.ID, 0)
	if err != nil || len(ownerEffective) != 2 {
		t.Fatalf("owner effective list = %+v err=%v, want root and child", ownerEffective, err)
	}
	for _, record := range ownerEffective {
		if record.Access != "read,write,delete" || len(record.Sources) != 1 || record.Sources[0] != SandboxSourceOwnerBot {
			t.Fatalf("owner effective row = %+v", record)
		}
	}

	// Direct listing is only the editable bot_sandboxes rows.
	direct, err := st.ListBotSandboxes(ctx, tenant, extraBot.ID, 0)
	if err != nil || len(direct) != 1 || direct[0].Access != "write" {
		t.Fatalf("direct bot grants = %+v err=%v", direct, err)
	}
}

func TestSQLiteBotSandboxGrantRefusals(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "bot-grant-refusals.db"))
	ctx := context.Background()
	account, _, extraBot, _, childID, _ := sandboxGrantFixture(t, st)
	tenant := account.TenantID

	if _, err := st.AddBotSandbox(ctx, tenant, extraBot.ID, childID, "read,admin"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown access err = %v, want ErrInvalid", err)
	}
	if _, err := st.AddBotSandbox(ctx, tenant, "missing-bot", childID, "read"); !errors.Is(err, ErrBotNotFound) {
		t.Fatalf("missing bot err = %v, want ErrBotNotFound", err)
	}
	if _, err := st.AddBotSandbox(ctx, tenant, extraBot.ID, "sandbox://local/ghost", "read"); !errors.Is(err, ErrSandboxNotFound) {
		t.Fatalf("missing sandbox err = %v, want ErrSandboxNotFound", err)
	}
	if err := st.RemoveBotSandbox(ctx, tenant, extraBot.ID, childID); !errors.Is(err, ErrBotSandboxNotFound) {
		t.Fatalf("missing grant removal err = %v, want ErrBotSandboxNotFound", err)
	}
	if _, err := st.ListBotSandboxes(ctx, tenant, "missing-bot", 0); !errors.Is(err, ErrBotNotFound) {
		t.Fatalf("list missing bot err = %v, want ErrBotNotFound", err)
	}
	if _, err := st.EffectiveSandboxAccess(ctx, tenant, extraBot.ID, "sandbox://local/ghost"); !errors.Is(err, ErrSandboxNotFound) {
		t.Fatalf("effective on missing sandbox err = %v, want ErrSandboxNotFound", err)
	}
}

func TestSQLiteSessionSandboxSubsetAndLifecycle(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "session-sandboxes.db"))
	ctx := context.Background()
	account, _, extraBot, projectID, childID, _ := sandboxGrantFixture(t, st)
	tenant := account.TenantID

	sessionID := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: sessionID, BotID: extraBot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatal(err)
	}

	// A selection outside the Bot's effective access is refused and writes no row.
	if _, err := st.AddSessionSandbox(ctx, tenant, sessionID, childID); !errors.Is(err, ErrSandboxNotAuthorized) {
		t.Fatalf("unauthorized selection err = %v, want ErrSandboxNotAuthorized", err)
	}
	if n := countSandboxRows(t, st, tenant, "session_sandboxes", "session_id = ?", sessionID.String()); n != 0 {
		t.Fatalf("unauthorized selection wrote %d row(s)", n)
	}

	// A Bot extra grant makes it selectable; the selection is explicit data.
	if _, err := st.AddBotSandbox(ctx, tenant, extraBot.ID, childID, "read"); err != nil {
		t.Fatal(err)
	}
	if created, err := st.AddSessionSandbox(ctx, tenant, sessionID, childID); err != nil || !created {
		t.Fatalf("add selection created=%v err=%v", created, err)
	}
	if created, err := st.AddSessionSandbox(ctx, tenant, sessionID, childID); err != nil || created {
		t.Fatalf("repeat selection created=%v err=%v, want 200/idempotent", created, err)
	}

	// The session list carries the effective access and its sources.
	if _, err := st.AddProjectSandbox(ctx, tenant, projectID, childID, "read,write"); err != nil {
		t.Fatal(err)
	}
	selected, err := st.ListSessionSandboxes(ctx, tenant, sessionID, 0)
	if err != nil || len(selected) != 1 {
		t.Fatalf("session selections = %+v err=%v", selected, err)
	}
	if selected[0].Access != "read,write" {
		t.Fatalf("selection access = %q, want the union read,write", selected[0].Access)
	}
	if len(selected[0].Sources) != 2 {
		t.Fatalf("selection sources = %v, want project+bot", selected[0].Sources)
	}

	if err := st.RemoveSessionSandbox(ctx, tenant, sessionID, childID); err != nil {
		t.Fatal(err)
	}
	if err := st.RemoveSessionSandbox(ctx, tenant, sessionID, childID); !errors.Is(err, ErrSessionSandboxNotFound) {
		t.Fatalf("second removal err = %v, want ErrSessionSandboxNotFound", err)
	}
	if _, err := st.AddSessionSandbox(ctx, tenant, uuid.New(), childID); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("missing session err = %v, want ErrSessionNotFound", err)
	}
	if _, err := st.ListSessionSandboxes(ctx, tenant, uuid.New(), 0); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("list missing session err = %v, want ErrSessionNotFound", err)
	}

	// An unowned session cannot acquire access through a selection.
	unowned := uuid.New()
	if err := st.CreateAccountOwnedSession(ctx, tenant, unowned, account.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddSessionSandbox(ctx, tenant, unowned, childID); !errors.Is(err, ErrSandboxNotAuthorized) {
		t.Fatalf("unowned session selection err = %v, want ErrSandboxNotAuthorized", err)
	}
}

func TestSQLiteSandboxGrantCrossTenantIsolation(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "sandbox-grant-tenancy.db"))
	ctx := context.Background()
	accountA, botA, _, _, _, _ := sandboxGrantFixture(t, st)
	tenantA := accountA.TenantID
	accountB, _, _, botB := sqliteIdentityFixture(t, st)
	tenantB := accountB.TenantID
	if _, err := st.CreateDevice(ctx, DeviceRecord{
		TenantID: tenantB, DeviceID: "local", Name: "Local", OwnerBotID: botB.ID,
		SSHAddress: "ssh://deploy@10.0.4.31:22", RootAddress: "device://local",
		Probed: true, Status: "online",
	}); err != nil {
		t.Fatal(err)
	}

	// A Bot handle from tenant A does not exist in tenant B.
	if _, err := st.AddBotSandbox(ctx, tenantB, botA.ID, "device://local", "read"); !errors.Is(err, ErrBotNotFound) {
		t.Fatalf("foreign bot grant err = %v, want ErrBotNotFound", err)
	}
	if access, err := st.EffectiveSandboxAccess(ctx, tenantB, botA.ID, "device://local"); err != nil || access != "" {
		t.Fatalf("foreign bot handle effective access = %q err=%v, want empty", access, err)
	}
	// Tenant A cannot reach tenant B's Sandbox by address.
	if err := st.RemoveBotSandbox(ctx, tenantA, botA.ID, "device://local"); !errors.Is(err, ErrBotSandboxNotFound) {
		t.Fatalf("foreign sandbox removal err = %v, want ErrBotSandboxNotFound", err)
	}
	if _, err := st.EffectiveSandboxAccess(ctx, tenantA, botB.ID, "device://other"); !errors.Is(err, ErrSandboxNotFound) {
		t.Fatalf("foreign sandbox effective err = %v, want ErrSandboxNotFound", err)
	}
	if _, err := st.ListEffectiveBotSandboxes(ctx, tenantB, botA.ID, 0); !errors.Is(err, ErrBotNotFound) {
		t.Fatalf("foreign effective list err = %v, want ErrBotNotFound", err)
	}
}
