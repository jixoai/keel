package store

// PostgreSQL parity for the Bot/Session Sandbox associations and the
// effective-access union (change keel-work-ia C.2/C.4 prerequisites). The
// SQLite twin is sandbox_grants_sqlite_test.go. Runs only with KEEL_TEST_DSN.

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestPGEffectiveSandboxAccessAndSessionSubset(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, profile, ownerBot := identityFixture(t, st)
	tenant := account.TenantID
	if _, err := st.CreateDevice(ctx, DeviceRecord{
		TenantID: tenant, DeviceID: "local", Name: "Local", OwnerBotID: ownerBot.ID,
		SSHAddress: "ssh://deploy@10.0.4.21:22", RootAddress: "device://local",
		Probed: true, Status: "online",
	}); err != nil {
		t.Fatal(err)
	}
	const childID = "sandbox://local/support"
	if _, err := st.CreateSandbox(ctx, SandboxRecord{
		TenantID: tenant, SandboxID: childID, DeviceID: "local",
		ParentAddress: "device://local", OwnerBotID: ownerBot.ID,
	}); err != nil {
		t.Fatal(err)
	}
	extraBot := createSandboxTestBot(t, st, tenant, profile.ID, "pg-bot-extra")
	project, err := st.CreateProject(ctx, ProjectRecord{TenantID: tenant, ProjectID: uuid.New(), Name: "PG 售后"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddProjectMember(ctx, tenant, project.ProjectID, extraBot.ID); err != nil {
		t.Fatal(err)
	}

	if access, err := st.EffectiveSandboxAccess(ctx, tenant, extraBot.ID, childID); err != nil || access != "" {
		t.Fatalf("no-grant effective access = %q err=%v", access, err)
	}
	if _, err := st.AddProjectSandbox(ctx, tenant, project.ProjectID, childID, "read"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddBotSandbox(ctx, tenant, extraBot.ID, childID, "write"); err != nil {
		t.Fatal(err)
	}
	if access, err := st.EffectiveSandboxAccess(ctx, tenant, extraBot.ID, childID); err != nil || access != "read,write" {
		t.Fatalf("project+bot union = %q err=%v, want read,write", access, err)
	}
	effective, err := st.ListEffectiveBotSandboxes(ctx, tenant, extraBot.ID, 0)
	if err != nil || len(effective) != 1 || effective[0].Access != "read,write" {
		t.Fatalf("effective list = %+v err=%v", effective, err)
	}
	if len(effective[0].Sources) != 2 {
		t.Fatalf("effective sources = %v, want two sources", effective[0].Sources)
	}

	// Owner-bot full capability on the root and its descendants.
	for _, sandboxID := range []string{"device://local", childID} {
		if access, err := st.EffectiveSandboxAccess(ctx, tenant, ownerBot.ID, sandboxID); err != nil || access != "read,write,delete" {
			t.Fatalf("owner-bot access on %s = %q err=%v", sandboxID, access, err)
		}
	}

	// The Session subset gate reads the same union in the same transaction.
	sessionID := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: sessionID, BotID: extraBot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddSessionSandbox(ctx, tenant, sessionID, childID); err != nil {
		t.Fatalf("authorized selection: %v", err)
	}
	selected, err := st.ListSessionSandboxes(ctx, tenant, sessionID, 0)
	if err != nil || len(selected) != 1 || selected[0].Access != "read,write" {
		t.Fatalf("session selections = %+v err=%v", selected, err)
	}

	// Removing the project grant keeps the Bot extra grant.
	if err := st.RemoveProjectSandbox(ctx, tenant, project.ProjectID, childID); err != nil {
		t.Fatal(err)
	}
	if access, err := st.EffectiveSandboxAccess(ctx, tenant, extraBot.ID, childID); err != nil || access != "write" {
		t.Fatalf("bot-only access = %q err=%v", access, err)
	}

	// Another tenant cannot use the Bot handle or the Sandbox address.
	otherAccount, _, _, otherBot := identityFixture(t, st)
	otherTenant := otherAccount.TenantID
	if _, err := st.CreateDevice(ctx, DeviceRecord{
		TenantID: otherTenant, DeviceID: "local", Name: "Local", OwnerBotID: otherBot.ID,
		SSHAddress: "ssh://deploy@10.0.4.31:22", RootAddress: "device://local",
		Probed: true, Status: "online",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddBotSandbox(ctx, otherTenant, extraBot.ID, "device://local", "read"); !errors.Is(err, ErrBotNotFound) {
		t.Fatalf("foreign bot grant err = %v, want ErrBotNotFound", err)
	}
	if access, err := st.EffectiveSandboxAccess(ctx, otherTenant, extraBot.ID, "device://local"); err != nil || access != "" {
		t.Fatalf("foreign handle effective access = %q err=%v", access, err)
	}
	if _, err := st.EffectiveSandboxAccess(ctx, tenant, extraBot.ID, "device://missing"); !errors.Is(err, ErrSandboxNotFound) {
		t.Fatalf("missing sandbox effective err = %v", err)
	}
}
