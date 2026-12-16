package store

// SQLite coverage for the Work IA store surface (change keel-work-ia, T0 S.2):
// project CRUD, explicit membership, session M2M, account-scoped pins and the
// reorder version conflict.

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestSQLiteProjectMembershipAndSessionLinks(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "projects.db"))
	ctx := context.Background()
	account, _, _, bot := sqliteIdentityFixture(t, st)
	tenant := account.TenantID

	logoBlob := sqliteCompleteBlob(t, st, tenant, true)
	project, err := st.CreateProject(ctx, ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "  售后支持  ",
		Description: "退款与换货", Logo: json.RawMessage(`{"fileId":"` + logoBlob.String() + `"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	// The persisted logo is the canonical image reference; a recipe shape is
	// refused by the store contract (change keel-icon-image-storage).
	if _, err := st.CreateProject(ctx, ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "配方项目",
		Logo: json.RawMessage(`{"text":"售","pattern":"dots","shape":"circle"}`),
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("recipe logo err = %v, want ErrInvalid", err)
	}
	if project.Name != "售后支持" || project.Description != "退款与换货" {
		t.Fatalf("project = %+v", project)
	}
	if project.CreatedAt.IsZero() || project.UpdatedAt.IsZero() {
		t.Fatalf("timestamps not read back: %+v", project)
	}
	got, err := st.GetProject(ctx, tenant, project.ProjectID)
	if err != nil || string(got.Logo) != string(project.Logo) {
		t.Fatalf("get = %+v err=%v", got, err)
	}
	list, err := st.ListProjects(ctx, tenant, false, 0)
	if err != nil || len(list) != 1 || list[0].ProjectID != project.ProjectID {
		t.Fatalf("list = %+v err=%v", list, err)
	}

	// Another tenant cannot see the project, even by id.
	otherTenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, otherTenant, "other-"+otherTenant.String()[:8]); err != nil || !created {
		t.Fatalf("create other tenant: created=%v err=%v", created, err)
	}
	if _, err := st.GetProject(ctx, otherTenant, project.ProjectID); !errors.Is(err, ErrProjectNotFound) {
		t.Fatalf("foreign get err = %v", err)
	}
	if list, err := st.ListProjects(ctx, otherTenant, true, 0); err != nil || len(list) != 0 {
		t.Fatalf("foreign list = %+v err=%v", list, err)
	}

	if created, err := st.AddProjectMember(ctx, tenant, project.ProjectID, bot.ID); err != nil || !created {
		t.Fatalf("add member created=%v err=%v", created, err)
	}
	if created, err := st.AddProjectMember(ctx, tenant, project.ProjectID, bot.ID); err != nil || created {
		t.Fatalf("duplicate member created=%v err=%v", created, err)
	}
	members, err := st.ListProjectMembers(ctx, tenant, project.ProjectID, 0)
	if err != nil || len(members) != 1 || members[0].BotID != bot.ID {
		t.Fatalf("members = %+v err=%v", members, err)
	}

	sessionID := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: sessionID, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if created, err := st.LinkProjectSession(ctx, tenant, project.ProjectID, sessionID, false); err != nil || !created {
		t.Fatalf("link created=%v err=%v", created, err)
	}
	if created, err := st.LinkProjectSession(ctx, tenant, project.ProjectID, sessionID, false); err != nil || created {
		t.Fatalf("duplicate link created=%v err=%v", created, err)
	}
	links, err := st.ListProjectSessions(ctx, tenant, project.ProjectID, 0)
	if err != nil || len(links) != 1 || links[0].SessionID != sessionID {
		t.Fatalf("links = %+v err=%v", links, err)
	}
	chips, err := st.ListProjectChipsForSessions(ctx, tenant, []uuid.UUID{sessionID})
	if err != nil || len(chips[sessionID]) != 1 || chips[sessionID][0].ProjectID != project.ProjectID {
		t.Fatalf("chips = %+v err=%v", chips, err)
	}
	projects, err := st.ListSessionProjects(ctx, tenant, sessionID)
	if err != nil || len(projects) != 1 || projects[0].ProjectID != project.ProjectID {
		t.Fatalf("session projects = %+v err=%v", projects, err)
	}

	// Removing a member does not remove the session link.
	if err := st.RemoveProjectMember(ctx, tenant, project.ProjectID, bot.ID); err != nil {
		t.Fatal(err)
	}
	if links, err := st.ListProjectSessions(ctx, tenant, project.ProjectID, 0); err != nil || len(links) != 1 {
		t.Fatalf("links after member removal = %+v err=%v", links, err)
	}
	if err := st.UnlinkProjectSession(ctx, tenant, project.ProjectID, sessionID); err != nil {
		t.Fatal(err)
	}
	if err := st.UnlinkProjectSession(ctx, tenant, project.ProjectID, sessionID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second unlink err = %v", err)
	}

	// A non-member Bot's session links without adding a member row: link and
	// membership are independent (the Bot left the project above).
	secondSession := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: secondSession, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if created, err := st.LinkProjectSession(ctx, tenant, project.ProjectID, secondSession, false); err != nil || !created {
		t.Fatalf("non-member link created=%v err=%v", created, err)
	}
	if members, err := st.ListProjectMembers(ctx, tenant, project.ProjectID, 0); err != nil || len(members) != 0 {
		t.Fatalf("non-member link added a member: %+v err=%v", members, err)
	}

	// addMember=true is the explicit opt-in that also adds membership.
	thirdSession := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: thirdSession, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if created, err := st.LinkProjectSession(ctx, tenant, project.ProjectID, thirdSession, true); err != nil || !created {
		t.Fatalf("link with addMember created=%v err=%v", created, err)
	}
	if members, err := st.ListProjectMembers(ctx, tenant, project.ProjectID, 0); err != nil || len(members) != 1 || members[0].BotID != bot.ID {
		t.Fatalf("member was not added by explicit opt-in: %+v err=%v", members, err)
	}

	if err := st.SetProjectArchived(ctx, tenant, project.ProjectID, true); err != nil {
		t.Fatal(err)
	}
	if active, _ := st.ListProjects(ctx, tenant, false, 0); len(active) != 0 {
		t.Fatalf("archived project still in active list: %+v", active)
	}
	if all, _ := st.ListProjects(ctx, tenant, true, 0); len(all) != 1 {
		t.Fatalf("archived project missing from includeArchived: %+v", all)
	}
}

func TestSQLiteCreateProjectBundleMembership(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "project-bundle.db"))
	ctx := context.Background()
	account, _, _, bot := sqliteIdentityFixture(t, st)
	tenant := account.TenantID

	// Zero-member create is allowed: membership is exactly memberBotIDs.
	empty, err := st.CreateProjectBundle(ctx, ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "空项目",
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if members, err := st.ListProjectMembers(ctx, tenant, empty.ProjectID, 0); err != nil || len(members) != 0 {
		t.Fatalf("zero-member project members = %+v err=%v", members, err)
	}

	sessionID := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: sessionID, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatal(err)
	}

	// Create from a session: the session is linked, its Bot is not a member.
	fromSession, err := st.CreateProjectBundle(ctx, ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "来自会话",
	}, nil, &sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if members, err := st.ListProjectMembers(ctx, tenant, fromSession.ProjectID, 0); err != nil || len(members) != 0 {
		t.Fatalf("create-from-session members = %+v err=%v", members, err)
	}
	links, err := st.ListProjectSessions(ctx, tenant, fromSession.ProjectID, 0)
	if err != nil || len(links) != 1 || links[0].SessionID != sessionID {
		t.Fatalf("create-from-session links = %+v err=%v", links, err)
	}

	// A bundle with a source session still writes exactly the explicit members.
	withMember, err := st.CreateProjectBundle(ctx, ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "显式成员",
	}, []string{bot.ID}, &sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if members, err := st.ListProjectMembers(ctx, tenant, withMember.ProjectID, 0); err != nil || len(members) != 1 || members[0].BotID != bot.ID {
		t.Fatalf("explicit member = %+v err=%v", members, err)
	}
}

func TestSQLitePinsOrderAndVersionConflict(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "pins.db"))
	ctx := context.Background()
	account, _, _, bot := sqliteIdentityFixture(t, st)
	tenant := account.TenantID

	sessions := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	for _, sessionID := range sessions {
		if err := st.CreateOwnedSession(ctx, SessionOwnership{
			TenantID: tenant, SessionID: sessionID, BotID: bot.ID,
			AccountID: account.ID, CreatedByAccountID: account.ID,
		}); err != nil {
			t.Fatal(err)
		}
	}
	first, version, err := st.PinSession(ctx, tenant, account.ID, sessions[0])
	if err != nil || version != 1 || first.SortVersion != 1 {
		t.Fatalf("pin first = %+v version=%d err=%v", first, version, err)
	}
	second, version, err := st.PinSession(ctx, tenant, account.ID, sessions[1])
	if err != nil || version != 2 {
		t.Fatalf("pin second = %+v version=%d err=%v", second, version, err)
	}
	pins, err := st.ListSessionPins(ctx, tenant, account.ID)
	if err != nil || len(pins) != 2 || pins[0].SessionID != sessions[1] {
		t.Fatalf("pins = %+v err=%v", pins, err)
	}
	// The second pin is above the first.
	if pins[0].SortKey <= pins[1].SortKey {
		t.Fatalf("sort keys = %d, %d", pins[0].SortKey, pins[1].SortKey)
	}

	reordered, version, err := st.ReorderSessionPins(ctx, tenant, account.ID,
		[]uuid.UUID{sessions[0], sessions[1]}, 2)
	if err != nil || version != 3 {
		t.Fatalf("reorder version=%d err=%v", version, err)
	}
	if reordered[0].SessionID != sessions[0] || reordered[1].SessionID != sessions[1] {
		t.Fatalf("reordered = %+v", reordered)
	}

	// A stale writer gets the authoritative order and does not change it.
	_, _, err = st.ReorderSessionPins(ctx, tenant, account.ID,
		[]uuid.UUID{sessions[1], sessions[0]}, 2)
	var conflict *PinVersionConflictError
	if !errors.As(err, &conflict) || conflict.CurrentVersion != 3 || len(conflict.Pins) != 2 {
		t.Fatalf("stale reorder err = %#v", err)
	}
	after, _ := st.ListSessionPins(ctx, tenant, account.ID)
	if after[0].SessionID != sessions[0] || after[1].SessionID != sessions[1] {
		t.Fatalf("stale reorder modified order: %+v", after)
	}

	if removed, err := st.UnpinSession(ctx, tenant, account.ID, sessions[0]); err != nil || !removed {
		t.Fatalf("unpin removed=%v err=%v", removed, err)
	}
	if removed, err := st.UnpinSession(ctx, tenant, account.ID, sessions[0]); err != nil || removed {
		t.Fatalf("repeat unpin removed=%v err=%v", removed, err)
	}

	// A different account has an independent pin list.
	otherAccount := uuid.New()
	if _, err := st.CreateAccount(ctx, AccountRecord{
		TenantID: tenant, ID: otherAccount, Username: "other-" + otherAccount.String()[:8],
		DisplayName: "Other", Kind: "human",
	}); err != nil {
		t.Fatal(err)
	}
	if pins, err := st.ListSessionPins(ctx, tenant, otherAccount); err != nil || len(pins) != 0 {
		t.Fatalf("other account pins = %+v err=%v", pins, err)
	}
	// The first account still has its remaining pin.
	if pins, _ := st.ListSessionPins(ctx, tenant, account.ID); len(pins) != 1 || pins[0].SessionID != sessions[1] {
		t.Fatalf("owner pins after unpin = %+v", pins)
	}
}

// TestSQLiteProjectWritesAreTenantScoped closes the review's gap: reads were
// covered, but a foreign tenant must also be unable to write into another
// tenant's project or pin rows.
func TestSQLiteProjectWritesAreTenantScoped(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "projects-writes.db"))
	ctx := context.Background()
	account, _, _, bot := sqliteIdentityFixture(t, st)
	tenant := account.TenantID

	project, err := st.CreateProject(ctx, ProjectRecord{
		TenantID: tenant, ProjectID: uuid.New(), Name: "租户一项目",
		Description: "", Logo: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	session := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: session, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if created, err := st.AddProjectMember(ctx, tenant, project.ProjectID, bot.ID); err != nil || !created {
		t.Fatalf("add member created=%v err=%v", created, err)
	}
	if created, err := st.LinkProjectSession(ctx, tenant, project.ProjectID, session, false); err != nil || !created {
		t.Fatalf("link created=%v err=%v", created, err)
	}

	otherTenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, otherTenant, "other-"+otherTenant.String()[:8]); err != nil || !created {
		t.Fatalf("create other tenant: created=%v err=%v", created, err)
	}

	// A foreign tenant may not mutate the project, its members or its links.
	if _, err := st.UpdateProject(ctx, ProjectRecord{
		TenantID: otherTenant, ProjectID: project.ProjectID, Name: "劫持",
	}); !errors.Is(err, ErrProjectNotFound) {
		t.Fatalf("foreign update err = %v", err)
	}
	if _, err := st.AddProjectMember(ctx, otherTenant, project.ProjectID, bot.ID); !errors.Is(err, ErrProjectNotFound) {
		t.Fatalf("foreign add member err = %v", err)
	}
	if _, err := st.LinkProjectSession(ctx, otherTenant, project.ProjectID, session, false); !errors.Is(err, ErrProjectNotFound) {
		t.Fatalf("foreign link err = %v", err)
	}
	if err := st.SetProjectArchived(ctx, otherTenant, project.ProjectID, true); !errors.Is(err, ErrProjectNotFound) {
		t.Fatalf("foreign archive err = %v", err)
	}

	// Pins are account-scoped within a tenant: a foreign tenant sees none of
	// this account's pins, and cannot read them by session id.
	if _, _, err := st.PinSession(ctx, tenant, account.ID, session); err != nil {
		t.Fatalf("pin = %v", err)
	}
	pins, err := st.ListSessionPins(ctx, otherTenant, account.ID)
	if err != nil {
		t.Fatalf("foreign list pins = %v", err)
	}
	if len(pins) != 0 {
		t.Fatalf("foreign tenant saw %d pins", len(pins))
	}
}

// TestSQLitePinVersionIsMonotonicAcrossEmptySet is the A6 regression: the token
// used to be MAX(sort_version), so unpinning everything reset it to 0 and a
// client holding a pre-reset version could match again and overwrite a newer
// order (change keel-pin-version).
func TestSQLitePinVersionIsMonotonicAcrossEmptySet(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "pins-aba.db"))
	ctx := context.Background()
	account, _, _, bot := sqliteIdentityFixture(t, st)
	tenant := account.TenantID

	sessions := []uuid.UUID{uuid.New(), uuid.New()}
	for _, sessionID := range sessions {
		if err := st.CreateOwnedSession(ctx, SessionOwnership{
			TenantID: tenant, SessionID: sessionID, BotID: bot.ID,
			AccountID: account.ID, CreatedByAccountID: account.ID,
		}); err != nil {
			t.Fatal(err)
		}
	}

	var highest int64
	for _, sessionID := range sessions {
		if _, version, err := st.PinSession(ctx, tenant, account.ID, sessionID); err != nil {
			t.Fatalf("pin = %v", err)
		} else if version > highest {
			highest = version
		}
	}

	// Empty the set: this is the state that used to reset the counter.
	for _, sessionID := range sessions {
		if _, err := st.UnpinSession(ctx, tenant, account.ID, sessionID); err != nil {
			t.Fatalf("unpin = %v", err)
		}
	}
	if pins, err := st.ListSessionPins(ctx, tenant, account.ID); err != nil || len(pins) != 0 {
		t.Fatalf("pins after unpin = %+v err=%v", pins, err)
	}

	// Pinning again must continue above the last issued version, not restart.
	for _, sessionID := range sessions {
		_, version, err := st.PinSession(ctx, tenant, account.ID, sessionID)
		if err != nil {
			t.Fatalf("repin = %v", err)
		}
		if version <= highest {
			t.Fatalf("repin issued version %d, want > %d (the counter reset)", version, highest)
		}
		highest = version
	}

	// A client that still holds the pre-reset token must be refused.
	if _, _, err := st.ReorderSessionPins(ctx, tenant, account.ID,
		[]uuid.UUID{sessions[1], sessions[0]}, 2); err == nil {
		t.Fatal("a stale pre-reset version was accepted; the ABA window is open")
	} else if conflict, ok := err.(*PinVersionConflictError); !ok {
		t.Fatalf("stale reorder err = %v, want *PinVersionConflictError", err)
	} else if conflict.CurrentVersion <= 2 {
		t.Fatalf("conflict version = %d, want above the stale 2", conflict.CurrentVersion)
	}
}

// TestSQLitePinVersionSeedsFromExistingRows covers the upgrade path: an account
// with pin rows but no counter must continue above what is on disk.
func TestSQLitePinVersionSeedsFromExistingRows(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "pins-seed.db"))
	ctx := context.Background()
	account, _, _, bot := sqliteIdentityFixture(t, st)
	tenant := account.TenantID

	session := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: session, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatal(err)
	}
	// Simulate an upgraded database: rows carry a version, no counter row exists.
	if err := st.projectWrite(ctx, tenant, func(db projectDB) error {
		_, execErr := db.Exec(ctx, st.projectQuery(`
			INSERT INTO session_pins (tenant_id, owner_account_id, session_id, sort_key, sort_version)
			VALUES (?, ?, ?, 7, 42)`),
			st.projectIDArg(tenant), st.projectIDArg(account.ID), st.projectIDArg(session))
		return execErr
	}); err != nil {
		t.Fatalf("seed rows = %v", err)
	}

	_, version, err := st.PinSession(ctx, tenant, account.ID, uuid.New())
	if err == nil {
		t.Fatal("pinning a nonexistent session should fail")
	}
	// The failed call must not have consumed a version; the next real pin must
	// still start above the seeded 42.
	second := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: second, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if _, version, err = st.PinSession(ctx, tenant, account.ID, second); err != nil {
		t.Fatalf("pin after seed = %v", err)
	}
	if version <= 42 {
		t.Fatalf("version = %d, want above the seeded 42", version)
	}
}

// TestSQLiteUnpinLeavesTheListVersionUsable is the regression the PR-237 review
// found: UnpinSession advanced the counter but left the remaining rows carrying
// the old version, and the list route derived its answer from those rows, so a
// reorder built from the list answer got a false 409.
func TestSQLiteUnpinLeavesTheListVersionUsable(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "pins-unpin.db"))
	ctx := context.Background()
	account, _, _, bot := sqliteIdentityFixture(t, st)
	tenant := account.TenantID

	sessions := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	for _, sessionID := range sessions {
		if err := st.CreateOwnedSession(ctx, SessionOwnership{
			TenantID: tenant, SessionID: sessionID, BotID: bot.ID,
			AccountID: account.ID, CreatedByAccountID: account.ID,
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, sessionID := range sessions {
		if _, _, err := st.PinSession(ctx, tenant, account.ID, sessionID); err != nil {
			t.Fatalf("pin = %v", err)
		}
	}

	// Unpin one of three: two rows survive, so the list still has something to
	// report a version from.
	if _, err := st.UnpinSession(ctx, tenant, account.ID, sessions[2]); err != nil {
		t.Fatalf("unpin = %v", err)
	}
	pins, err := st.ListSessionPins(ctx, tenant, account.ID)
	if err != nil || len(pins) != 2 {
		t.Fatalf("pins = %+v err=%v", pins, err)
	}
	// The list version must match what a reorder will demand. The constant used
	// to be MAX(row sort_version), which the unpin left behind.
	listVersion, err := st.PinSortVersion(ctx, tenant, account.ID)
	if err != nil {
		t.Fatalf("PinSortVersion = %v", err)
	}
	// Every surviving row must carry the version the counter now reports. This
	// is what the unpin used to skip: the rows kept the pre-unpin version, so a
	// reader that trusted the rows (the list route did) saw a stale token.
	for _, pin := range pins {
		if pin.SortVersion != listVersion {
			t.Fatalf("row %s version = %d, want the counter's %d (the unpin did not stamp it)",
				pin.SessionID, pin.SortVersion, listVersion)
		}
	}
	// A reorder that sends the version the list just returned must be accepted,
	// not answered with a false conflict.
	ordered := []uuid.UUID{pins[1].SessionID, pins[0].SessionID}
	if _, _, err := st.ReorderSessionPins(ctx, tenant, account.ID, ordered, listVersion); err != nil {
		t.Fatalf("reorder at the list version %d = %v (false conflict)", listVersion, err)
	}
}

func TestSQLiteLegacyProjectRecipeUpdateIsExplicit(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "legacy-project.db"))
	ctx := context.Background()
	account, _, _, _ := sqliteIdentityFixture(t, st)
	tenant := account.TenantID
	project, err := st.CreateProject(ctx, ProjectRecord{TenantID: tenant, ProjectID: uuid.New(), Name: "旧配方"})
	if err != nil {
		t.Fatal(err)
	}
	// A row written before keel-icon-image-storage: the store never creates one
	// now, so seed it directly.
	if err := st.TenantScoped(ctx, tenant, func(tx TenantTx) error {
		_, err := tx.Exec(ctx, `UPDATE projects SET logo = ? WHERE tenant_id = ? AND project_id = ?`,
			`{"text":"售","pattern":"dots","shape":"circle"}`, tenant.String(), project.ProjectID.String())
		return err
	}); err != nil {
		t.Fatalf("seed legacy logo: %v", err)
	}
	legacy, err := st.GetProject(ctx, tenant, project.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateProject(ctx, ProjectRecord{
		TenantID: tenant, ProjectID: project.ProjectID, Name: "改名", Logo: legacy.Logo,
	}); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "predates image storage") {
		t.Fatalf("legacy rename err = %v, want an explicit ErrInvalid explaining the reset", err)
	}
	// Clearing the retired logo is the documented escape hatch; the rename then
	// succeeds and the row holds the empty image reference.
	cleared, err := st.UpdateProject(ctx, ProjectRecord{
		TenantID: tenant, ProjectID: project.ProjectID, Name: "改名", Logo: json.RawMessage(`{}`),
	})
	if err != nil || cleared.Name != "改名" || string(cleared.Logo) != `{}` {
		t.Fatalf("cleared rename = %+v err=%v", cleared, err)
	}
}

func TestNormalizeProjectLogoRejectsTrailingJSON(t *testing.T) {
	if _, err := NormalizeProjectLogo(json.RawMessage(`{"fileId":"` + uuid.NewString() + `"}{"text":"售"}`)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("trailing token err = %v, want ErrInvalid", err)
	}
}
