package store

// Row visibility and the parent filter for device-bound sandboxes
// (change keel-bash-modules, slice 1a, task B.0/B.1/B.3).
//
// The predicate is part of the SQL, so the tests assert on store reads, not on
// an HTTP projection: a foreign row must never be returned and then hidden by
// the handler. The SQLite test runs unconditionally; the PostgreSQL twin is
// sandboxes_visibility_pg_test.go.

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

type sandboxVisibilityFixture struct {
	tenant    uuid.UUID
	account   AccountRecord
	ownerBot  BotRecord
	viewerBot BotRecord
	// All is every address in the tenant.
	All []string
	// Viewer is what the viewer Bot sees through owner (beta), a direct Bot
	// grant, a project grant and a session selection.
	Viewer []string
	// Owner is what the owning Bot sees (row ownership on alpha).
	Owner []string
	// Foreign is the address only the owner (and a sandbox.manage holder) sees.
	Foreign string
	// Granted is the address that carries all three grant kinds.
	Granted string
	Project string
	Session uuid.UUID
}

func seedSandboxVisibility(t *testing.T, st *Store, account AccountRecord, profile ProfileRecord, ownerBot BotRecord, prefix string) *sandboxVisibilityFixture {
	t.Helper()
	ctx := context.Background()
	tenant := account.TenantID
	viewerBot, err := st.CreateBot(ctx, BotRecord{
		TenantID: tenant, ID: "viewer-" + prefix, Name: "Viewer " + prefix,
		ProfileID: profile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness:      json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("create viewer bot: %v", err)
	}
	for index, device := range []string{"alpha", "beta"} {
		owner := ownerBot.ID
		if device == "beta" {
			owner = viewerBot.ID
		}
		if _, err := st.CreateDevice(ctx, DeviceRecord{
			TenantID: tenant, DeviceID: device, Name: "device " + device,
			SSHAddress:  "ssh://deploy@10.0.4.21" + string(rune('0'+index)) + ":22",
			RootAddress: sandboxRootAddress(device),
			OwnerBotID:  owner, Probed: true, Status: "online",
		}); err != nil {
			t.Fatalf("create device %s: %v", device, err)
		}
	}
	createSandboxRow(t, st, tenant, ownerBot.ID, "alpha", "sandbox://alpha/foreign", "device://alpha")
	createSandboxRow(t, st, tenant, ownerBot.ID, "alpha", "sandbox://alpha/granted", "device://alpha")
	createSandboxRow(t, st, tenant, ownerBot.ID, "alpha", "sandbox://alpha/project", "device://alpha")
	createSandboxRow(t, st, tenant, ownerBot.ID, "alpha", "sandbox://alpha/other-project", "device://alpha")
	createSandboxRow(t, st, tenant, viewerBot.ID, "alpha", "sandbox://alpha/owned-by-viewer", "device://alpha")
	createSandboxRow(t, st, tenant, viewerBot.ID, "beta", "sandbox://beta/own", "device://beta")

	// A project the viewer is a member of, and a second project it is not.
	sharedProject, err := st.CreateProject(ctx, ProjectRecord{TenantID: tenant, ProjectID: uuid.New(), Name: "shared-" + prefix})
	if err != nil {
		t.Fatalf("create shared project: %v", err)
	}
	otherProject, err := st.CreateProject(ctx, ProjectRecord{TenantID: tenant, ProjectID: uuid.New(), Name: "other-" + prefix})
	if err != nil {
		t.Fatalf("create other project: %v", err)
	}
	if _, err := st.AddProjectMember(ctx, tenant, sharedProject.ProjectID, viewerBot.ID); err != nil {
		t.Fatalf("add viewer to project: %v", err)
	}
	// A direct Bot grant and both project grants.
	bindSandboxAssociation(t, st, tenant, "bot_sandboxes", "bot_id", viewerBot.ID, "sandbox://alpha/granted")
	bindSandboxAssociation(t, st, tenant, "project_sandboxes", "project_id", sharedProject.ProjectID.String(), "sandbox://alpha/project")
	bindSandboxAssociation(t, st, tenant, "project_sandboxes", "project_id", sharedProject.ProjectID.String(), "sandbox://alpha/granted")
	bindSandboxAssociation(t, st, tenant, "project_sandboxes", "project_id", otherProject.ProjectID.String(), "sandbox://alpha/other-project")

	// A session owned by the viewer with an explicit selection of the granted
	// address.
	sessionID := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: sessionID, BotID: viewerBot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatalf("create viewer session: %v", err)
	}
	bindSandboxAssociation(t, st, tenant, "session_sandboxes", "session_id", sessionID.String(), "sandbox://alpha/granted")

	return &sandboxVisibilityFixture{
		tenant: tenant, account: account, ownerBot: ownerBot, viewerBot: viewerBot,
		All: []string{
			"device://alpha",
			"sandbox://alpha/foreign",
			"sandbox://alpha/granted",
			"sandbox://alpha/project",
			"sandbox://alpha/other-project",
			"sandbox://alpha/owned-by-viewer",
			"device://beta",
			"sandbox://beta/own",
		},
		Viewer: []string{
			"device://beta",
			"sandbox://beta/own",
			"sandbox://alpha/owned-by-viewer",
			"sandbox://alpha/granted",
			"sandbox://alpha/project",
		},
		// The owner sees every alpha row it owns: its own root and children.
		// The other-project grant is visible to the owner through ownership,
		// so it stays in this set.
		Owner: []string{
			"device://alpha",
			"sandbox://alpha/foreign",
			"sandbox://alpha/granted",
			"sandbox://alpha/project",
			"sandbox://alpha/other-project",
		},
		Foreign: "sandbox://alpha/foreign",
		Granted: "sandbox://alpha/granted",
		Project: sharedProject.ProjectID.String(),
		Session: sessionID,
	}
}

func sandboxIDs(records []SandboxRecord) map[string]bool {
	ids := make(map[string]bool, len(records))
	for _, record := range records {
		ids[record.SandboxID] = true
	}
	return ids
}

func assertSandboxSet(t *testing.T, label string, records []SandboxRecord, want []string) {
	t.Helper()
	got := sandboxIDs(records)
	if len(got) != len(want) {
		t.Fatalf("%s returned %d rows (%v), want %d (%v)", label, len(got), got, len(want), want)
	}
	for _, id := range want {
		if !got[id] {
			t.Fatalf("%s is missing %s (got %v)", label, id, got)
		}
	}
}

func TestSQLiteSandboxRowVisibilityAndParentFilter(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "sandbox-visibility.db"))
	ctx := context.Background()
	account, _, profile, ownerBot := sqliteIdentityFixture(t, st)
	fixture := seedSandboxVisibility(t, st, account, profile, ownerBot, "sqlite")

	// A sandbox.manage holder (and sandbox.read) sees the tenant's tree.
	manage := SandboxCaller{Manage: true}
	all, err := st.ListSandboxes(ctx, fixture.tenant, SandboxListFilter{Caller: manage}, 500)
	if err != nil {
		t.Fatal(err)
	}
	assertSandboxSet(t, "manage list", all, fixture.All)

	// A Bot principal sees owner + Bot grant + project grant + session selection.
	viewer := SandboxCaller{BotID: fixture.viewerBot.ID}
	visible, err := st.ListSandboxes(ctx, fixture.tenant, SandboxListFilter{Caller: viewer}, 500)
	if err != nil {
		t.Fatal(err)
	}
	assertSandboxSet(t, "viewer list", visible, fixture.Viewer)

	// The owning Bot sees its rows without any grant.
	ownerRecords, err := st.ListSandboxes(ctx, fixture.tenant, SandboxListFilter{Caller: SandboxCaller{BotID: fixture.ownerBot.ID}}, 500)
	if err != nil {
		t.Fatal(err)
	}
	assertSandboxSet(t, "owner list", ownerRecords, fixture.Owner)

	// A human/service account without sandbox.manage and without a Bot principal
	// fails closed instead of listing the tenant.
	empty, err := st.ListSandboxes(ctx, fixture.tenant, SandboxListFilter{Caller: SandboxCaller{}}, 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(empty) != 0 {
		t.Fatalf("account without manage saw %d rows: %v", len(empty), sandboxIDs(empty))
	}

	// The parent filter is exact and server-side: only direct children of the
	// device root, intersected with visibility.
	children, err := st.ListSandboxes(ctx, fixture.tenant, SandboxListFilter{
		ParentAddress: "device://alpha",
		Caller:        viewer,
	}, 500)
	if err != nil {
		t.Fatal(err)
	}
	assertSandboxSet(t, "viewer children of alpha", children, []string{
		"sandbox://alpha/owned-by-viewer",
		"sandbox://alpha/granted",
		"sandbox://alpha/project",
	})
	// The device filter composes with visibility.
	alpha, err := st.ListSandboxes(ctx, fixture.tenant, SandboxListFilter{
		DeviceID: "alpha",
		Caller:   viewer,
	}, 500)
	if err != nil {
		t.Fatal(err)
	}
	assertSandboxSet(t, "viewer alpha", alpha, []string{
		"sandbox://alpha/owned-by-viewer",
		"sandbox://alpha/granted",
		"sandbox://alpha/project",
	})
	// A parent under another device yields nothing, not the whole tree.
	none, err := st.ListSandboxes(ctx, fixture.tenant, SandboxListFilter{
		ParentAddress: "device://beta",
		Caller:        SandboxCaller{BotID: fixture.ownerBot.ID},
	}, 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(none) != 0 {
		t.Fatalf("parent filter leaked %v", sandboxIDs(none))
	}

	// GetSandboxVisible answers ErrSandboxNotFound for an invisible row, exactly
	// like a missing one; a sandbox.manage holder still reads it.
	if _, err := st.GetSandboxVisible(ctx, fixture.tenant, fixture.Foreign, viewer); !errors.Is(err, ErrSandboxNotFound) {
		t.Fatalf("foreign visible read err = %v, want ErrSandboxNotFound", err)
	}
	if _, err := st.GetSandboxVisible(ctx, fixture.tenant, "sandbox://alpha/missing", viewer); !errors.Is(err, ErrSandboxNotFound) {
		t.Fatalf("missing visible read err = %v, want ErrSandboxNotFound", err)
	}
	if record, err := st.GetSandboxVisible(ctx, fixture.tenant, fixture.Granted, viewer); err != nil || record.SandboxID != fixture.Granted {
		t.Fatalf("granted visible read = %+v err=%v", record, err)
	}
	if record, err := st.GetSandboxVisible(ctx, fixture.tenant, fixture.Foreign, manage); err != nil || record.SandboxID != fixture.Foreign {
		t.Fatalf("manage visible read = %+v err=%v", record, err)
	}

	// The grant projection reports all three independent groups.
	grants, err := st.ListSandboxGrants(ctx, fixture.tenant, fixture.Granted)
	if err != nil {
		t.Fatal(err)
	}
	if len(grants) != 3 {
		t.Fatalf("grants = %+v, want project+bot+session", grants)
	}
	if grants[0].GranteeType != SandboxGrantBot || grants[0].GranteeID != fixture.viewerBot.ID {
		t.Fatalf("first grant = %+v, want the bot grant", grants[0])
	}
	if grants[1].GranteeType != SandboxGrantProject || grants[1].GranteeID != fixture.Project {
		t.Fatalf("second grant = %+v, want the project grant", grants[1])
	}
	if grants[2].GranteeType != SandboxGrantSession || grants[2].GranteeID != fixture.Session.String() || grants[2].Access != "" {
		t.Fatalf("third grant = %+v, want the session selection with no access", grants[2])
	}
	if records, err := st.ListSandboxGrants(ctx, fixture.tenant, "sandbox://alpha/foreign"); err != nil || len(records) != 0 {
		t.Fatalf("grants of an ungranted row = %+v err=%v", records, err)
	}
}
