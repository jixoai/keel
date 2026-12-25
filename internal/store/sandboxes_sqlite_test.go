package store

// SQLite coverage for the Device/Sandbox data layer (change keel-work-ia,
// C.1/C.2 + B.4 grants): root/child creation, the parent-chain constraints,
// delete refusals, grant independence, device-removal rules and cross-tenant
// isolation. The PostgreSQL twin is sandboxes_pg_test.go.

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

// sqliteSandboxFixture creates a tenant with an account, a Bot and one online
// device whose root sandbox address is `device://<deviceID>`.
func sqliteSandboxFixture(t *testing.T, st *Store, deviceID string) (AccountRecord, BotRecord, string) {
	t.Helper()
	account, _, _, bot := sqliteIdentityFixture(t, st)
	if _, err := st.CreateDevice(context.Background(), DeviceRecord{
		TenantID: account.TenantID, DeviceID: deviceID, Name: "设备 " + deviceID,
		SSHAddress: "ssh://deploy@10.0.4.21:22", RootAddress: sandboxRootAddress(deviceID),
		OwnerBotID: bot.ID, Probed: true, Status: "online",
	}); err != nil {
		t.Fatalf("create device %s: %v", deviceID, err)
	}
	return account, bot, deviceID
}

// createSandboxRow creates one sandbox and returns the stored row.
func createSandboxRow(t *testing.T, st *Store, tenant uuid.UUID, botID, deviceID, sandboxID, parent string) SandboxRecord {
	t.Helper()
	record, err := st.CreateSandbox(context.Background(), SandboxRecord{
		TenantID: tenant, SandboxID: sandboxID, DeviceID: deviceID,
		ParentAddress: parent, OwnerBotID: botID,
	})
	if err != nil {
		t.Fatalf("create sandbox %s: %v", sandboxID, err)
	}
	return record
}

// bindSandboxAssociation seeds one association row. The Bot/Session grant
// endpoints are a later slice, so the tests write the row they need with the
// same statement shape the future methods will use.
func bindSandboxAssociation(t *testing.T, st *Store, tenant uuid.UUID, table, subjectColumn, subjectID, sandboxID string) {
	t.Helper()
	err := st.projectWrite(context.Background(), tenant, func(db projectDB) error {
		_, err := db.Exec(context.Background(), st.projectQuery(
			`INSERT INTO `+table+` (tenant_id, `+subjectColumn+`, sandbox_id) VALUES (?, ?, ?)`),
			st.projectIDArg(tenant), subjectID, sandboxID)
		return err
	})
	if err != nil {
		t.Fatalf("seed %s for %s: %v", table, sandboxID, err)
	}
}

func unbindSandboxAssociation(t *testing.T, st *Store, tenant uuid.UUID, table, subjectColumn, subjectID, sandboxID string) {
	t.Helper()
	err := st.projectWrite(context.Background(), tenant, func(db projectDB) error {
		_, err := db.Exec(context.Background(), st.projectQuery(
			`DELETE FROM `+table+` WHERE tenant_id = ? AND `+subjectColumn+` = ? AND sandbox_id = ?`),
			st.projectIDArg(tenant), subjectID, sandboxID)
		return err
	})
	if err != nil {
		t.Fatalf("unbind %s for %s: %v", table, sandboxID, err)
	}
}

func countSandboxRows(t *testing.T, st *Store, tenant uuid.UUID, table, where string, args ...any) int {
	t.Helper()
	var count int
	err := st.projectRead(context.Background(), tenant, func(db projectDB) error {
		queryArgs := append([]any{st.projectIDArg(tenant)}, args...)
		return db.QueryRow(context.Background(), st.projectQuery(
			`SELECT COUNT(*) FROM `+table+` WHERE tenant_id = ? AND `+where), queryArgs...).Scan(&count)
	})
	if err != nil {
		t.Fatalf("count %s (%s): %v", table, where, err)
	}
	return count
}

func execSandboxSQL(t *testing.T, st *Store, tenant uuid.UUID, query string, args ...any) {
	t.Helper()
	err := st.projectWrite(context.Background(), tenant, func(db projectDB) error {
		_, err := db.Exec(context.Background(), st.projectQuery(query), args...)
		return err
	})
	if err != nil {
		t.Fatalf("seed sandbox SQL: %v", err)
	}
}

func TestSQLiteSandboxTreeCreateReadAndConstraints(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "sandboxes.db"))
	ctx := context.Background()
	account, bot, deviceID := sqliteSandboxFixture(t, st, "local")
	tenant := account.TenantID

	root, err := st.GetSandbox(ctx, tenant, "device://local")
	if err != nil {
		t.Fatalf("device add did not create its root sandbox: %v", err)
	}
	if root.ParentAddress != "" || root.DeviceID != deviceID {
		t.Fatalf("root = %+v", root)
	}
	if root.Access != "read,write" {
		t.Fatalf("root access = %q, want the delete-free default", root.Access)
	}
	if root.CreatedAt.IsZero() || root.UpdatedAt.IsZero() {
		t.Fatalf("root timestamps not read back: %+v", root)
	}

	child, err := st.CreateSandbox(ctx, SandboxRecord{
		TenantID: tenant, SandboxID: "sandbox://local/support", DeviceID: deviceID,
		ParentAddress: "device://local", OwnerBotID: bot.ID,
		Access:        "write,read",
		AllowPaths:    []string{"/srv/keel/support", "/srv/keel/support"},
		DenyPaths:     []string{"/etc"},
		AllowCommands: []string{"git", "go"},
		DenyCommands:  []string{"rm -rf"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if child.Access != "read,write" {
		t.Fatalf("child access = %q, want canonical read,write", child.Access)
	}
	if len(child.AllowPaths) != 1 || child.AllowPaths[0] != "/srv/keel/support" {
		t.Fatalf("allow paths = %v, want deduped", child.AllowPaths)
	}
	if len(child.DenyPaths) != 1 || len(child.AllowCommands) != 2 || len(child.DenyCommands) != 1 {
		t.Fatalf("policies not round-tripped: %+v", child)
	}
	grandchild := createSandboxRow(t, st, tenant, bot.ID, deviceID, "sandbox://local/support/refunds", "sandbox://local/support")

	list, err := st.ListSandboxes(ctx, tenant, SandboxListFilter{DeviceID: deviceID, Caller: SandboxCaller{Manage: true}}, 0)
	if err != nil || len(list) != 3 {
		t.Fatalf("list = %d err=%v", len(list), err)
	}
	got, err := st.GetSandbox(ctx, tenant, grandchild.SandboxID)
	if err != nil || got.ParentAddress != "sandbox://local/support" {
		t.Fatalf("get grandchild = %+v err=%v", got, err)
	}

	// Duplicate address and a second root for the same device are conflicts,
	// not raw primary-key errors.
	if _, err := st.CreateSandbox(ctx, SandboxRecord{
		TenantID: tenant, SandboxID: "sandbox://local/support", DeviceID: deviceID,
		ParentAddress: "device://local", OwnerBotID: bot.ID,
	}); !errors.Is(err, ErrSandboxExists) {
		t.Fatalf("duplicate address err = %v, want ErrSandboxExists", err)
	}
	// The device add already wrote the one root; a second root for the same
	// device is a duplicate, not a second tree.
	if _, err := st.CreateSandbox(ctx, SandboxRecord{
		TenantID: tenant, SandboxID: "device://local", DeviceID: deviceID, OwnerBotID: bot.ID,
	}); !errors.Is(err, ErrSandboxExists) {
		t.Fatalf("duplicate root err = %v, want ErrSandboxExists", err)
	}
	// A root whose address names another device is not a root for this one.
	if _, err := st.CreateSandbox(ctx, SandboxRecord{
		TenantID: tenant, SandboxID: "device://other", DeviceID: deviceID, OwnerBotID: bot.ID,
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("mismatched root address err = %v, want ErrInvalid", err)
	}
	// Access and owner are validated before any row is written.
	if _, err := st.CreateSandbox(ctx, SandboxRecord{
		TenantID: tenant, SandboxID: "sandbox://local/bad", DeviceID: deviceID,
		ParentAddress: "device://local", OwnerBotID: bot.ID, Access: "read,admin",
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown access err = %v, want ErrInvalid", err)
	}
	if _, err := st.CreateSandbox(ctx, SandboxRecord{
		TenantID: tenant, SandboxID: "sandbox://local/bad", DeviceID: deviceID,
		ParentAddress: "device://local", OwnerBotID: "missing-bot",
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("missing owner err = %v, want ErrInvalid", err)
	}

	// An orphan parent is a missing row, not a device mismatch.
	if _, err := st.CreateSandbox(ctx, SandboxRecord{
		TenantID: tenant, SandboxID: "sandbox://local/orphan", DeviceID: deviceID,
		ParentAddress: "sandbox://local/ghost", OwnerBotID: bot.ID,
	}); !errors.Is(err, ErrSandboxParentNotFound) {
		t.Fatalf("orphan parent err = %v, want ErrSandboxParentNotFound", err)
	}

	// A parent on another device would make one sandbox belong to two devices.
	// The second device lives in the same tenant (distinct id and SSH address),
	// and its root is a valid sandbox — just not this sandbox's device.
	if _, err := st.CreateDevice(ctx, DeviceRecord{
		TenantID: tenant, DeviceID: "prod", Name: "Prod",
		SSHAddress: "ssh://deploy@10.0.4.31:22", RootAddress: "device://prod",
		OwnerBotID: bot.ID, Probed: true, Status: "online",
	}); err != nil {
		t.Fatalf("create second device: %v", err)
	}
	if _, err := st.CreateSandbox(ctx, SandboxRecord{
		TenantID: tenant, SandboxID: "sandbox://local/cross", DeviceID: deviceID,
		ParentAddress: "device://prod", OwnerBotID: bot.ID,
	}); !errors.Is(err, ErrSandboxDeviceMismatch) {
		t.Fatalf("cross-device parent err = %v, want ErrSandboxDeviceMismatch", err)
	}
}

func TestSQLiteSandboxParentCycleAndBrokenChainRefused(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "sandbox-cycles.db"))
	ctx := context.Background()
	account, bot, deviceID := sqliteSandboxFixture(t, st, "local")
	tenant := account.TenantID
	createSandboxRow(t, st, tenant, bot.ID, deviceID, "sandbox://local/a", "device://local")
	createSandboxRow(t, st, tenant, bot.ID, deviceID, "sandbox://local/b", "sandbox://local/a")

	// Descendant-parent and self-parent are cycles. The descendant case is the
	// load-bearing one: the schema's CHECK can catch a self-pointer, but only
	// the walk can see that `b` is below `a`.
	if err := st.UpdateSandboxParent(ctx, tenant, "sandbox://local/a", "sandbox://local/b"); !errors.Is(err, ErrSandboxParentCycle) {
		t.Fatalf("descendant-parent err = %v, want ErrSandboxParentCycle", err)
	}
	if err := st.UpdateSandboxParent(ctx, tenant, "sandbox://local/a", "sandbox://local/a"); !errors.Is(err, ErrSandboxParentCycle) {
		t.Fatalf("self-parent err = %v, want ErrSandboxParentCycle", err)
	}
	// The root cannot be re-parented.
	if err := st.UpdateSandboxParent(ctx, tenant, "device://local", "sandbox://local/a"); !errors.Is(err, ErrSandboxDeviceRoot) {
		t.Fatalf("root re-parent err = %v, want ErrSandboxDeviceRoot", err)
	}
	// A refused move leaves the stored pointer untouched.
	current, err := st.GetSandbox(ctx, tenant, "sandbox://local/a")
	if err != nil || current.ParentAddress != "device://local" {
		t.Fatalf("after refusals = %+v err=%v", current, err)
	}

	// Negative control for the broken-chain guard: the schema cannot enforce
	// "parent chain reaches the root", so a raw write can strand a row. Turning
	// that row into a parent must still be refused; if the walk were removed,
	// the update below would succeed.
	execSandboxSQL(t, st, tenant, `
		INSERT INTO sandboxes (tenant_id, sandbox_id, device_id, parent_address, owner_bot_id)
		VALUES (?, 'sandbox://local/floating', 'local', 'sandbox://local/ghost', ?)`,
		st.projectIDArg(tenant), bot.ID)
	if err := st.UpdateSandboxParent(ctx, tenant, "sandbox://local/b", "sandbox://local/floating"); !errors.Is(err, ErrSandboxParentNotDevice) {
		t.Fatalf("broken-chain parent err = %v, want ErrSandboxParentNotDevice", err)
	}
}

func TestSQLiteSandboxDeleteRefusalsAndCascade(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "sandbox-delete.db"))
	ctx := context.Background()
	account, bot, deviceID := sqliteSandboxFixture(t, st, "local")
	tenant := account.TenantID
	sessionID := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: sessionID, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatal(err)
	}
	createSandboxRow(t, st, tenant, bot.ID, deviceID, "sandbox://local/a", "device://local")
	createSandboxRow(t, st, tenant, bot.ID, deviceID, "sandbox://local/a/b", "sandbox://local/a")

	if err := st.DeleteSandbox(ctx, tenant, "device://local"); !errors.Is(err, ErrSandboxDeviceRoot) {
		t.Fatalf("delete root err = %v, want ErrSandboxDeviceRoot", err)
	}
	if err := st.DeleteSandbox(ctx, tenant, "sandbox://local/a"); !errors.Is(err, ErrSandboxHasChildren) {
		t.Fatalf("delete with children err = %v, want ErrSandboxHasChildren", err)
	}
	// The refused delete left both rows intact.
	if _, err := st.GetSandbox(ctx, tenant, "sandbox://local/a/b"); err != nil {
		t.Fatalf("child disappeared after a refused parent delete: %v", err)
	}

	bindSandboxAssociation(t, st, tenant, "session_sandboxes", "session_id", sessionID.String(), "sandbox://local/a/b")
	if err := st.DeleteSandbox(ctx, tenant, "sandbox://local/a/b"); !errors.Is(err, ErrSandboxInUse) {
		t.Fatalf("delete in-use err = %v, want ErrSandboxInUse", err)
	}

	// Associations on the leaf survive until the leaf is actually deleted, then
	// cascade with it.
	project, err := st.CreateProject(ctx, ProjectRecord{TenantID: tenant, ProjectID: uuid.New(), Name: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddProjectSandbox(ctx, tenant, project.ProjectID, "sandbox://local/a/b", "read"); err != nil {
		t.Fatal(err)
	}
	bindSandboxAssociation(t, st, tenant, "bot_sandboxes", "bot_id", bot.ID, "sandbox://local/a/b")
	unbindSandboxAssociation(t, st, tenant, "session_sandboxes", "session_id", sessionID.String(), "sandbox://local/a/b")
	if err := st.DeleteSandbox(ctx, tenant, "sandbox://local/a/b"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetSandbox(ctx, tenant, "sandbox://local/a/b"); !errors.Is(err, ErrSandboxNotFound) {
		t.Fatalf("deleted sandbox get err = %v, want ErrSandboxNotFound", err)
	}
	if n := countSandboxRows(t, st, tenant, "project_sandboxes", "sandbox_id = ?", "sandbox://local/a/b"); n != 0 {
		t.Fatalf("project grants after delete = %d, want cascade", n)
	}
	if n := countSandboxRows(t, st, tenant, "bot_sandboxes", "sandbox_id = ?", "sandbox://local/a/b"); n != 0 {
		t.Fatalf("bot grants after delete = %d, want cascade", n)
	}
	if err := st.DeleteSandbox(ctx, tenant, "sandbox://local/a/b"); !errors.Is(err, ErrSandboxNotFound) {
		t.Fatalf("second delete err = %v, want ErrSandboxNotFound", err)
	}
}

func TestSQLiteProjectSandboxGrantIndependence(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "project-sandboxes.db"))
	ctx := context.Background()
	account, bot, deviceID := sqliteSandboxFixture(t, st, "local")
	tenant := account.TenantID
	createSandboxRow(t, st, tenant, bot.ID, deviceID, "sandbox://local/support", "device://local")

	project, err := st.CreateProject(ctx, ProjectRecord{TenantID: tenant, ProjectID: uuid.New(), Name: "售后"})
	if err != nil {
		t.Fatal(err)
	}
	// A Bot extra grant and a Session selection exist independently of the
	// project group.
	bindSandboxAssociation(t, st, tenant, "bot_sandboxes", "bot_id", bot.ID, "sandbox://local/support")
	sessionID := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: sessionID, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatal(err)
	}
	bindSandboxAssociation(t, st, tenant, "session_sandboxes", "session_id", sessionID.String(), "sandbox://local/support")

	created, err := st.AddProjectSandbox(ctx, tenant, project.ProjectID, "sandbox://local/support", "read")
	if err != nil || !created {
		t.Fatalf("add grant created=%v err=%v", created, err)
	}
	if created, err := st.AddProjectSandbox(ctx, tenant, project.ProjectID, "sandbox://local/support", "read,write,delete"); err != nil || created {
		t.Fatalf("re-add grant created=%v err=%v, want access update", created, err)
	}
	grants, err := st.ListProjectSandboxes(ctx, tenant, project.ProjectID, 0)
	if err != nil || len(grants) != 1 {
		t.Fatalf("grants = %+v err=%v", grants, err)
	}
	if grants[0].Access != "read,write,delete" || grants[0].DeviceID != deviceID || grants[0].ParentAddress != "device://local" {
		t.Fatalf("grant = %+v", grants[0])
	}

	// Negative control for grant-delete: removing the project grant must leave
	// the sandbox row and the other two association tables exactly as they were.
	if err := st.RemoveProjectSandbox(ctx, tenant, project.ProjectID, "sandbox://local/support"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetSandbox(ctx, tenant, "sandbox://local/support"); err != nil {
		t.Fatalf("sandbox disappeared with its project grant: %v", err)
	}
	if n := countSandboxRows(t, st, tenant, "bot_sandboxes", "sandbox_id = ?", "sandbox://local/support"); n != 1 {
		t.Fatalf("bot grants after project removal = %d, want 1", n)
	}
	if n := countSandboxRows(t, st, tenant, "session_sandboxes", "sandbox_id = ?", "sandbox://local/support"); n != 1 {
		t.Fatalf("session grants after project removal = %d, want 1", n)
	}
	if grants, err := st.ListProjectSandboxes(ctx, tenant, project.ProjectID, 0); err != nil || len(grants) != 0 {
		t.Fatalf("grants after removal = %+v err=%v", grants, err)
	}
	if err := st.RemoveProjectSandbox(ctx, tenant, project.ProjectID, "sandbox://local/support"); !errors.Is(err, ErrProjectSandboxNotFound) {
		t.Fatalf("second removal err = %v, want ErrProjectSandboxNotFound", err)
	}

	if _, err := st.AddProjectSandbox(ctx, tenant, project.ProjectID, "sandbox://local/missing", "read"); !errors.Is(err, ErrSandboxNotFound) {
		t.Fatalf("missing sandbox grant err = %v, want ErrSandboxNotFound", err)
	}
	if _, err := st.AddProjectSandbox(ctx, tenant, project.ProjectID, "sandbox://local/support", "read,admin"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown access err = %v, want ErrInvalid", err)
	}
}

func TestSQLiteDeviceRemovalCascadesRootSandbox(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "device-remove.db"))
	ctx := context.Background()
	account, bot, deviceID := sqliteSandboxFixture(t, st, "local")
	tenant := account.TenantID
	createSandboxRow(t, st, tenant, bot.ID, deviceID, "sandbox://local/child", "device://local")

	if _, err := st.DeleteDevice(ctx, tenant, deviceID, false, ""); !errors.Is(err, ErrDeviceHasSandboxes) {
		t.Fatalf("device with a child sandbox err = %v, want ErrDeviceHasSandboxes", err)
	}
	if err := st.DeleteSandbox(ctx, tenant, "sandbox://local/child"); err != nil {
		t.Fatal(err)
	}

	// Now only the root remains. The root alone must not block removal, but a
	// Session using it must.
	sessionID := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: sessionID, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatal(err)
	}
	bindSandboxAssociation(t, st, tenant, "session_sandboxes", "session_id", sessionID.String(), "device://local")
	if _, err := st.DeleteDevice(ctx, tenant, deviceID, false, ""); !errors.Is(err, ErrDeviceHasSandboxes) {
		t.Fatalf("device with a session using its root err = %v, want ErrDeviceHasSandboxes", err)
	}

	// The root carries Project and Bot associations; a successful removal
	// cascades them with the device and the root row.
	project, err := st.CreateProject(ctx, ProjectRecord{TenantID: tenant, ProjectID: uuid.New(), Name: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddProjectSandbox(ctx, tenant, project.ProjectID, "device://local", "read"); err != nil {
		t.Fatal(err)
	}
	bindSandboxAssociation(t, st, tenant, "bot_sandboxes", "bot_id", bot.ID, "device://local")
	unbindSandboxAssociation(t, st, tenant, "session_sandboxes", "session_id", sessionID.String(), "device://local")

	if _, err := st.DeleteDevice(ctx, tenant, deviceID, false, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetDevice(ctx, tenant, deviceID); !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("device after removal err = %v, want ErrDeviceNotFound", err)
	}
	if _, err := st.GetSandbox(ctx, tenant, "device://local"); !errors.Is(err, ErrSandboxNotFound) {
		t.Fatalf("root sandbox after removal err = %v, want ErrSandboxNotFound", err)
	}
	for _, table := range []string{"project_sandboxes", "bot_sandboxes", "session_sandboxes"} {
		if n := countSandboxRows(t, st, tenant, table, "sandbox_id = ?", "device://local"); n != 0 {
			t.Fatalf("%s rows after device removal = %d, want cascade", table, n)
		}
	}
}

func TestSQLiteSandboxCrossTenantIsolation(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "sandbox-tenancy.db"))
	ctx := context.Background()
	account, _, deviceID := sqliteSandboxFixture(t, st, "local")
	tenant := account.TenantID
	project, err := st.CreateProject(ctx, ProjectRecord{TenantID: tenant, ProjectID: uuid.New(), Name: "p"})
	if err != nil {
		t.Fatal(err)
	}

	otherAccount, _, _ := sqliteSandboxFixture(t, st, "other")
	otherTenant := otherAccount.TenantID
	if _, err := st.GetSandbox(ctx, otherTenant, "device://local"); !errors.Is(err, ErrSandboxNotFound) {
		t.Fatalf("foreign sandbox get err = %v, want ErrSandboxNotFound", err)
	}
	if list, err := st.ListSandboxes(ctx, otherTenant, SandboxListFilter{Caller: SandboxCaller{Manage: true}}, 0); err != nil || len(list) != 1 || list[0].DeviceID != "other" {
		t.Fatalf("foreign sandbox list = %+v err=%v, want only its own device", list, err)
	}
	if err := st.DeleteSandbox(ctx, otherTenant, "device://local"); !errors.Is(err, ErrSandboxNotFound) {
		t.Fatalf("foreign delete err = %v, want ErrSandboxNotFound", err)
	}
	if _, err := st.DeleteDevice(ctx, otherTenant, deviceID, false, ""); !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("foreign device removal err = %v, want ErrDeviceNotFound", err)
	}
	if _, err := st.AddProjectSandbox(ctx, otherTenant, project.ProjectID, "sandbox://other/none", "read"); !errors.Is(err, ErrProjectNotFound) {
		t.Fatalf("foreign project grant err = %v, want ErrProjectNotFound", err)
	}
	if _, err := st.GetSandbox(ctx, tenant, "device://local"); err != nil {
		t.Fatalf("owner sandbox after foreign attempts: %v", err)
	}
}
