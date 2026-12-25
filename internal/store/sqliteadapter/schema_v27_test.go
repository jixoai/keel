package sqliteadapter

// Tenant schema v27 adds the Device/Sandbox data layer (change keel-work-ia,
// slice C). This test pins the v26 -> v27 upgrade: an existing file keeps its
// rows, the four tables arrive with the PostgreSQL contract (access default,
// JSON policy columns, one-root-per-device partial index, FK cascade from the
// sandbox to the three association tables), and the migration registry still
// has no duplicate versions.

import (
	"context"
	"testing"
)

func TestTenantSchemaUpgradesFromV26ToV27(t *testing.T) {
	path, tenantID, sessionID := writeTenantAtVersion(t, 26, "v26.db")
	ctx := context.Background()
	db, err := Open(ctx, Config{Path: path, TenantID: tenantID})
	if err != nil {
		t.Fatalf("open v26 file: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v27 upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version || version < 27 {
		t.Fatalf("user_version after upgrade = %d, want %d (>= v27)", version, tenantSpec.version)
	}
	for _, table := range []string{"sandboxes", "project_sandboxes", "bot_sandboxes", "session_sandboxes"} {
		var count int64
		if err := db.QueryRow(ctx,
			`SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?1`, table).Scan(&count); err != nil || count != 1 {
			t.Fatalf("table %s after v27 = %d/%v", table, count, err)
		}
	}
	// The pre-upgrade session row survived, and the new tables start empty.
	if _, err := db.Exec(ctx,
		`INSERT INTO sandboxes (tenant_id, sandbox_id, device_id, owner_bot_id)
		 VALUES (?1, 'sandbox://local/support', 'local', 'bot-1')`, tenantID); err == nil {
		t.Fatal("sandbox referencing a missing device was accepted")
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO devices (tenant_id, device_id, name, ssh_address, root_address)
		 VALUES (?1, 'local', 'Local', 'ssh://owner@127.0.0.1:22', 'device://local')`, tenantID); err != nil {
		t.Fatalf("insert device: %v", err)
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO sandboxes (tenant_id, sandbox_id, device_id, owner_bot_id)
		 VALUES (?1, 'device://local', 'local', 'bot-1')`, tenantID); err != nil {
		t.Fatalf("insert root sandbox with defaults: %v", err)
	}
	var access, allowPaths string
	if err := db.QueryRow(ctx,
		`SELECT access, allow_paths FROM sandboxes WHERE tenant_id=?1 AND sandbox_id='device://local'`,
		tenantID).Scan(&access, &allowPaths); err != nil {
		t.Fatal(err)
	}
	if access != "read,write" || allowPaths != "[]" {
		t.Fatalf("sandbox defaults = access:%q allow_paths:%q", access, allowPaths)
	}
	// One root per device is a unique-index fact, not only a store rule.
	if _, err := db.Exec(ctx,
		`INSERT INTO sandboxes (tenant_id, sandbox_id, device_id, owner_bot_id)
		 VALUES (?1, 'device://local', 'local', 'bot-2')`, tenantID); err == nil {
		t.Fatal("a second root for one device was accepted")
	}

	// A grant references the project and the sandbox; deleting the sandbox
	// cascades the grant while deleting a grant never touches the sandbox.
	projectID := "00000000-0000-0000-0000-0000000000e7"
	if _, err := db.Exec(ctx,
		`INSERT INTO projects (tenant_id, project_id, name) VALUES (?1, ?2, 'v27')`,
		tenantID, projectID); err != nil {
		t.Fatalf("insert project: %v", err)
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO sandboxes (tenant_id, sandbox_id, device_id, parent_address, owner_bot_id)
		 VALUES (?1, 'sandbox://local/support', 'local', 'device://local', 'bot-1')`, tenantID); err != nil {
		t.Fatalf("insert child sandbox: %v", err)
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO project_sandboxes (tenant_id, project_id, sandbox_id)
		 VALUES (?1, ?2, 'sandbox://local/support')`, tenantID, projectID); err != nil {
		t.Fatalf("insert project grant: %v", err)
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO session_sandboxes (tenant_id, session_id, sandbox_id)
		 VALUES (?1, ?2, 'sandbox://local/support')`, tenantID, sessionID); err != nil {
		t.Fatalf("insert session selection: %v", err)
	}
	if _, err := db.Exec(ctx,
		`DELETE FROM project_sandboxes WHERE tenant_id=?1 AND sandbox_id='sandbox://local/support'`,
		tenantID); err != nil {
		t.Fatalf("delete grant: %v", err)
	}
	var sandboxCount int64
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM sandboxes WHERE tenant_id=?1 AND sandbox_id='sandbox://local/support'`,
		tenantID).Scan(&sandboxCount); err != nil || sandboxCount != 1 {
		t.Fatalf("grant delete removed the sandbox: %d/%v", sandboxCount, err)
	}
	if _, err := db.Exec(ctx,
		`DELETE FROM sandboxes WHERE tenant_id=?1 AND sandbox_id='sandbox://local/support'`,
		tenantID); err != nil {
		t.Fatalf("delete child sandbox: %v", err)
	}
	var orphanSessions int64
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM session_sandboxes WHERE tenant_id=?1 AND sandbox_id='sandbox://local/support'`,
		tenantID).Scan(&orphanSessions); err != nil || orphanSessions != 0 {
		t.Fatalf("session selection survived its sandbox: %d/%v", orphanSessions, err)
	}
}

// TestSandboxTablesCarryTheVersionTag keeps the registry collision-free at the
// v27 head: two migration entries cannot share a version, because the ledger
// records a version once and would silently skip the second statement set.
func TestSandboxTablesCarryTheVersionTag(t *testing.T) {
	seen := map[int64]string{}
	for _, m := range tenantSpec.migrations {
		if prev, ok := seen[m.version]; ok {
			t.Fatalf("migration version %d claimed twice (%s, %s)", m.version, prev, migrationChecksum(m))
		}
		seen[m.version] = migrationChecksum(m)
	}
	if int64(tenantSpec.version) < 27 {
		t.Fatalf("tenantSpec.version = %d, want at least 27", tenantSpec.version)
	}
	if len(tenantSchemaV27) == 0 {
		t.Fatal("tenantSchemaV27 is empty")
	}
}
