package sqliteadapter

// Tenant schema v26 adds the freeze record (change keel-session-freeze). This
// test pins two upgrades in one place, because v26's whole point is that it
// sits behind v25 (`devices`, change keel-work-ia) and must not be shadowed by
// it:
//
//   - v24 -> v26: a file written before either migration reaches the current
//     version with BOTH tables (devices) and columns (frozen_*) present;
//   - v25 -> v26: a file that already ran devices gets only the freeze columns,
//     and the devices rows it held are intact.
//
// The second case is the collision guard: if both change sets shared version
// 25, the ledger would record 25 once and the freeze columns would never
// arrive, which is exactly what this test would catch.

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

// writeTenantAtVersion writes a tenant file at the given user_version by
// applying the migrations in order (all of them, so the file is a real
// historical schema, not a partial one), then closes it.
func writeTenantAtVersion(t *testing.T, version int64, name string) (string, string, string) {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), name)
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range tenantSpec.migrations {
		if int64(m.version) > version {
			break
		}
		for _, statement := range m.statements {
			if _, err := raw.ExecContext(ctx, statement); err != nil {
				t.Fatalf("apply v%d statement: %v", m.version, err)
			}
		}
		if _, err := raw.ExecContext(ctx,
			`INSERT INTO schema_migrations (version, checksum) VALUES (?1, ?2)`,
			m.version, migrationChecksum(m)); err != nil {
			t.Fatalf("record v%d: %v", m.version, err)
		}
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", version)); err != nil {
		t.Fatal(err)
	}
	suffix := fmt.Sprintf("%d", version)
	tenantID := "00000000-0000-0000-0000-0000000000" + suffix
	sessionID := "00000000-0000-0000-0000-0000000001" + suffix
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO tenant_meta (id, tenant_id) VALUES (1, ?1)`, tenantID); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO sessions (tenant_id, session_id, next_seq) VALUES (?1, ?2, 2)`,
		tenantID, sessionID); err != nil {
		t.Fatalf("insert session at v%d: %v", version, err)
	}
	return path, tenantID, sessionID
}

func assertTenantAtV26(t *testing.T, path, tenantID, sessionID string) *DB {
	t.Helper()
	ctx := context.Background()
	db, err := Open(ctx, Config{Path: path, TenantID: tenantID})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v26 upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version || version < 26 {
		t.Fatalf("user_version after upgrade = %d, want %d (>= v26)", version, tenantSpec.version)
	}
	// Both halves of the history are present: v25's table and v26's columns.
	var devices int64
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='devices'`).Scan(&devices); err != nil || devices != 1 {
		t.Fatalf("devices table after v26 = %d/%v", devices, err)
	}
	for _, column := range []string{"frozen_at", "frozen_by_account_id", "frozen_by_scope", "freeze_reason"} {
		var present int64
		if err := db.QueryRow(ctx,
			`SELECT count(*) FROM pragma_table_info('sessions') WHERE name = ?1`, column).Scan(&present); err != nil || present != 1 {
			t.Fatalf("sessions.%s after v26 = %d/%v", column, present, err)
		}
	}
	// The pre-upgrade session row survived with the lock unset.
	var frozen sql.NullInt64
	var nextSeq int64
	if err := db.QueryRow(ctx,
		`SELECT frozen_at, next_seq FROM sessions WHERE tenant_id=?1 AND session_id=?2`,
		tenantID, sessionID).Scan(&frozen, &nextSeq); err != nil {
		t.Fatalf("read upgraded session: %v", err)
	}
	if frozen.Valid || nextSeq != 2 {
		t.Fatalf("upgraded session frozen_at=%v next_seq=%d, want NULL/2", frozen, nextSeq)
	}
	return db
}

func TestTenantSchemaUpgradesFromV24ToV26(t *testing.T) {
	path, tenantID, sessionID := writeTenantAtVersion(t, 24, "v24.db")
	assertTenantAtV26(t, path, tenantID, sessionID)
}

func TestTenantSchemaUpgradesFromV25ToV26(t *testing.T) {
	path, tenantID, sessionID := writeTenantAtVersion(t, 25, "v25.db")
	ctx := context.Background()
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	// A device row written at v25 must survive the v26 step untouched.
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO devices (tenant_id, device_id, name, ssh_address, root_address)
		 VALUES (?1, 'dev-1', '前台机', 'root@10.0.0.9', 'device://dev-1')`, tenantID); err != nil {
		t.Fatalf("insert v25 device: %v", err)
	}
	raw.Close()

	db := assertTenantAtV26(t, path, tenantID, sessionID)
	var name, status string
	if err := db.QueryRow(ctx,
		`SELECT name, status FROM devices WHERE tenant_id=?1 AND device_id='dev-1'`, tenantID).Scan(&name, &status); err != nil {
		t.Fatalf("read v25 device after v26: %v", err)
	}
	if name != "前台机" || status != "unverified" {
		t.Fatalf("v25 device after v26 = %q/%q", name, status)
	}
}

// TestFreezeColumnsCarryTheVersionTag pins the number itself: the freeze
// statement set is registered as 26, and no other migration claims 26. A
// shared version is what makes one change silently skip the other. The head
// moved on to 27 (sandboxes, change keel-work-ia slice C), so the test guards
// the collision-free registry instead of a frozen head number.
func TestFreezeColumnsCarryTheVersionTag(t *testing.T) {
	seen := map[int64]string{}
	for _, m := range tenantSpec.migrations {
		if prev, ok := seen[m.version]; ok {
			t.Fatalf("migration version %d claimed twice (%s, %s)", m.version, prev, migrationChecksum(m))
		}
		seen[m.version] = migrationChecksum(m)
	}
	if int64(tenantSpec.version) < 26 {
		t.Fatalf("tenantSpec.version = %d, want at least 26", tenantSpec.version)
	}
	var freeze int64
	for _, statement := range tenantSchemaV26 {
		if len(statement) > 0 && statement[:len("ALTER TABLE sessions ADD COLUMN frozen_at")] == "ALTER TABLE sessions ADD COLUMN frozen_at" {
			freeze++
		}
	}
	if freeze != 1 {
		t.Fatalf("tenantSchemaV26 no longer adds frozen_at: %v", tenantSchemaV26)
	}
}
