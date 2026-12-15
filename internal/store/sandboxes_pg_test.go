package store

// PostgreSQL parity for the Device/Sandbox data layer (change keel-work-ia,
// C.1/C.2 + B.4 grants). The SQLite twin is sandboxes_sqlite_test.go; this file
// proves the same statements survive the dialect seam (projectIDArg /
// projectTextID / projectTime), that the timestamps round-trip through
// timestamptz, and that the four new tables are registered with row-level
// security. Runs only with KEEL_TEST_DSN, like the other real-PG tests.

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func pgSandboxDevice(t *testing.T, st *Store, tenant uuid.UUID, deviceID, sshAddress, ownerBotID string) {
	t.Helper()
	if _, err := st.CreateDevice(context.Background(), DeviceRecord{
		TenantID: tenant, DeviceID: deviceID, Name: "设备 " + deviceID,
		SSHAddress: sshAddress, RootAddress: sandboxRootAddress(deviceID),
		OwnerBotID: ownerBotID, Probed: true, Status: "online",
	}); err != nil {
		t.Fatalf("create device %s: %v", deviceID, err)
	}
}

func TestPGSandboxTreeConstraints(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, _, bot := identityFixture(t, st)
	tenant := account.TenantID
	pgSandboxDevice(t, st, tenant, "local", "ssh://deploy@10.0.4.21:22", bot.ID)
	pgSandboxDevice(t, st, tenant, "prod", "ssh://deploy@10.0.4.31:22", bot.ID)

	root, err := st.GetSandbox(ctx, tenant, "device://local")
	if err != nil {
		t.Fatalf("device add did not create its root sandbox: %v", err)
	}
	if root.Access != "read,write" || root.ParentAddress != "" {
		t.Fatalf("root = %+v", root)
	}
	if root.CreatedAt.Year() < 2000 {
		t.Fatalf("root createdAt = %s: the projectTime cast lost its microseconds", root.CreatedAt)
	}
	child, err := st.CreateSandbox(ctx, SandboxRecord{
		TenantID: tenant, SandboxID: "sandbox://local/support", DeviceID: "local",
		ParentAddress: "device://local", OwnerBotID: bot.ID,
		Access: "write,read", AllowPaths: []string{"/srv/keel/support"},
		DenyPaths: []string{"/etc"}, AllowCommands: []string{"git"}, DenyCommands: []string{"rm -rf"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if child.Access != "read,write" || len(child.AllowPaths) != 1 || len(child.DenyPaths) != 1 {
		t.Fatalf("child = %+v", child)
	}
	createSandboxRow(t, st, tenant, bot.ID, "local", "sandbox://local/support/refunds", "sandbox://local/support")
	if list, err := st.ListSandboxes(ctx, tenant, SandboxListFilter{DeviceID: "local", Caller: SandboxCaller{Manage: true}}, 0); err != nil || len(list) != 3 {
		t.Fatalf("list local = %d err=%v", len(list), err)
	}

	if _, err := st.CreateSandbox(ctx, SandboxRecord{
		TenantID: tenant, SandboxID: "sandbox://local/support", DeviceID: "local",
		ParentAddress: "device://local", OwnerBotID: bot.ID,
	}); !errors.Is(err, ErrSandboxExists) {
		t.Fatalf("duplicate address err = %v, want ErrSandboxExists", err)
	}
	if _, err := st.CreateSandbox(ctx, SandboxRecord{
		TenantID: tenant, SandboxID: "sandbox://local/orphan", DeviceID: "local",
		ParentAddress: "sandbox://local/ghost", OwnerBotID: bot.ID,
	}); !errors.Is(err, ErrSandboxParentNotFound) {
		t.Fatalf("orphan parent err = %v, want ErrSandboxParentNotFound", err)
	}
	if _, err := st.CreateSandbox(ctx, SandboxRecord{
		TenantID: tenant, SandboxID: "sandbox://local/cross", DeviceID: "local",
		ParentAddress: "device://prod", OwnerBotID: bot.ID,
	}); !errors.Is(err, ErrSandboxDeviceMismatch) {
		t.Fatalf("cross-device parent err = %v, want ErrSandboxDeviceMismatch", err)
	}

	if err := st.UpdateSandboxParent(ctx, tenant, "sandbox://local/support", "sandbox://local/support/refunds"); !errors.Is(err, ErrSandboxParentCycle) {
		t.Fatalf("descendant-parent err = %v, want ErrSandboxParentCycle", err)
	}
	if err := st.UpdateSandboxParent(ctx, tenant, "sandbox://local/support", "sandbox://local/support"); !errors.Is(err, ErrSandboxParentCycle) {
		t.Fatalf("self-parent err = %v, want ErrSandboxParentCycle", err)
	}
	if err := st.UpdateSandboxParent(ctx, tenant, "device://local", "sandbox://local/support"); !errors.Is(err, ErrSandboxDeviceRoot) {
		t.Fatalf("root re-parent err = %v, want ErrSandboxDeviceRoot", err)
	}
	if current, err := st.GetSandbox(ctx, tenant, "sandbox://local/support"); err != nil || current.ParentAddress != "device://local" {
		t.Fatalf("after refusals = %+v err=%v", current, err)
	}
}

func TestPGSandboxDeleteRefusalsAndProjectGrants(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, _, bot := identityFixture(t, st)
	tenant := account.TenantID
	pgSandboxDevice(t, st, tenant, "local", "ssh://deploy@10.0.4.21:22", bot.ID)
	createSandboxRow(t, st, tenant, bot.ID, "local", "sandbox://local/a", "device://local")
	createSandboxRow(t, st, tenant, bot.ID, "local", "sandbox://local/a/b", "sandbox://local/a")

	if err := st.DeleteSandbox(ctx, tenant, "device://local"); !errors.Is(err, ErrSandboxDeviceRoot) {
		t.Fatalf("delete root err = %v, want ErrSandboxDeviceRoot", err)
	}
	if err := st.DeleteSandbox(ctx, tenant, "sandbox://local/a"); !errors.Is(err, ErrSandboxHasChildren) {
		t.Fatalf("delete with children err = %v, want ErrSandboxHasChildren", err)
	}
	sessionID := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: sessionID, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatal(err)
	}
	bindSandboxAssociation(t, st, tenant, "session_sandboxes", "session_id", sessionID.String(), "sandbox://local/a/b")
	if err := st.DeleteSandbox(ctx, tenant, "sandbox://local/a/b"); !errors.Is(err, ErrSandboxInUse) {
		t.Fatalf("delete in-use err = %v, want ErrSandboxInUse", err)
	}

	project, err := st.CreateProject(ctx, ProjectRecord{TenantID: tenant, ProjectID: uuid.New(), Name: "PG 售后"})
	if err != nil {
		t.Fatal(err)
	}
	bindSandboxAssociation(t, st, tenant, "bot_sandboxes", "bot_id", bot.ID, "sandbox://local/a/b")
	if created, err := st.AddProjectSandbox(ctx, tenant, project.ProjectID, "sandbox://local/a/b", "read"); err != nil || !created {
		t.Fatalf("add grant created=%v err=%v", created, err)
	}
	if created, err := st.AddProjectSandbox(ctx, tenant, project.ProjectID, "sandbox://local/a/b", "read,write,delete"); err != nil || created {
		t.Fatalf("re-add grant created=%v err=%v", created, err)
	}
	if grants, err := st.ListProjectSandboxes(ctx, tenant, project.ProjectID, 0); err != nil || len(grants) != 1 || grants[0].Access != "read,write,delete" {
		t.Fatalf("grants = %+v err=%v", grants, err)
	}
	// Grant removal keeps the sandbox and both independent association rows.
	if err := st.RemoveProjectSandbox(ctx, tenant, project.ProjectID, "sandbox://local/a/b"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetSandbox(ctx, tenant, "sandbox://local/a/b"); err != nil {
		t.Fatalf("sandbox disappeared with its grant: %v", err)
	}
	if n := countSandboxRows(t, st, tenant, "bot_sandboxes", "sandbox_id = ?", "sandbox://local/a/b"); n != 1 {
		t.Fatalf("bot grants after project removal = %d, want 1", n)
	}
	if err := st.RemoveProjectSandbox(ctx, tenant, project.ProjectID, "sandbox://local/a/b"); !errors.Is(err, ErrProjectSandboxNotFound) {
		t.Fatalf("second removal err = %v, want ErrProjectSandboxNotFound", err)
	}
	if _, err := st.AddProjectSandbox(ctx, tenant, project.ProjectID, "sandbox://local/missing", "read"); !errors.Is(err, ErrSandboxNotFound) {
		t.Fatalf("missing sandbox grant err = %v, want ErrSandboxNotFound", err)
	}
}

func TestPGSandboxDeviceRemovalAndTenancy(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, _, bot := identityFixture(t, st)
	tenant := account.TenantID
	pgSandboxDevice(t, st, tenant, "local", "ssh://deploy@10.0.4.21:22", bot.ID)
	createSandboxRow(t, st, tenant, bot.ID, "local", "sandbox://local/child", "device://local")

	if _, err := st.DeleteDevice(ctx, tenant, "local", false, ""); !errors.Is(err, ErrDeviceHasSandboxes) {
		t.Fatalf("device with a child sandbox err = %v, want ErrDeviceHasSandboxes", err)
	}
	if err := st.DeleteSandbox(ctx, tenant, "sandbox://local/child"); err != nil {
		t.Fatal(err)
	}
	sessionID := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: sessionID, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatal(err)
	}
	bindSandboxAssociation(t, st, tenant, "session_sandboxes", "session_id", sessionID.String(), "device://local")
	if _, err := st.DeleteDevice(ctx, tenant, "local", false, ""); !errors.Is(err, ErrDeviceHasSandboxes) {
		t.Fatalf("device with a session using its root err = %v, want ErrDeviceHasSandboxes", err)
	}
	project, err := st.CreateProject(ctx, ProjectRecord{TenantID: tenant, ProjectID: uuid.New(), Name: "PG 设备"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddProjectSandbox(ctx, tenant, project.ProjectID, "device://local", "read"); err != nil {
		t.Fatal(err)
	}
	bindSandboxAssociation(t, st, tenant, "bot_sandboxes", "bot_id", bot.ID, "device://local")
	unbindSandboxAssociation(t, st, tenant, "session_sandboxes", "session_id", sessionID.String(), "device://local")
	if _, err := st.DeleteDevice(ctx, tenant, "local", false, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetDevice(ctx, tenant, "local"); !errors.Is(err, ErrDeviceNotFound) {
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

	// Another tenant cannot see or mutate the row even by exact address.
	otherAccount, _, _, otherBot := identityFixture(t, st)
	otherTenant := otherAccount.TenantID
	pgSandboxDevice(t, st, otherTenant, "local", "ssh://deploy@10.0.4.99:22", otherBot.ID)
	if list, err := st.ListSandboxes(ctx, tenant, SandboxListFilter{Caller: SandboxCaller{Manage: true}}, 0); err != nil || len(list) != 0 {
		t.Fatalf("owner list after own device removal = %+v err=%v", list, err)
	}
	if list, err := st.ListSandboxes(ctx, otherTenant, SandboxListFilter{Caller: SandboxCaller{Manage: true}}, 0); err != nil || len(list) != 1 {
		t.Fatalf("other tenant list = %+v err=%v, want its own root", list, err)
	}
	if err := st.DeleteSandbox(ctx, otherTenant, "device://local"); !errors.Is(err, ErrSandboxDeviceRoot) {
		t.Fatalf("other tenant root delete err = %v, want ErrSandboxDeviceRoot", err)
	}
}

// TestSandboxSchemaAndRLS pins the integration points of the four tables,
// modelled on TestDeviceSchemaAndRLS: each exists after the ordinary migration,
// carries ENABLE + FORCE row level security with the tenant_isolation policy,
// and is a member of rlsTenantTables. A table dropped from rlsTenantTables
// would silently become cross-tenant readable and no other sandbox test would
// go red.
func TestSandboxSchemaAndRLS(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	registered := make(map[string]bool, len(rlsTenantTables))
	for _, table := range rlsTenantTables {
		registered[table] = true
	}
	for _, table := range []string{"sandboxes", "project_sandboxes", "bot_sandboxes", "session_sandboxes"} {
		var enabled, forced bool
		if err := st.pool.QueryRow(ctx,
			`SELECT c.relrowsecurity, c.relforcerowsecurity
			   FROM pg_class c
			   JOIN pg_namespace n ON n.oid = c.relnamespace
			  WHERE n.nspname = current_schema() AND c.relname = $1`, table).
			Scan(&enabled, &forced); err != nil {
			t.Fatalf("%s catalog row: %v", table, err)
		}
		if !enabled || !forced {
			t.Fatalf("%s row security: enabled=%v forced=%v, want both true", table, enabled, forced)
		}
		var policies int
		if err := st.pool.QueryRow(ctx,
			`SELECT count(*) FROM pg_policies WHERE schemaname = current_schema()
			    AND tablename = $1 AND policyname = 'tenant_isolation'`, table).Scan(&policies); err != nil {
			t.Fatalf("%s policies: %v", table, err)
		}
		if policies != 1 {
			t.Fatalf("%s tenant_isolation policies = %d, want 1", table, policies)
		}
		if !registered[table] {
			t.Fatalf("%s is missing from rlsTenantTables", table)
		}
	}
}
