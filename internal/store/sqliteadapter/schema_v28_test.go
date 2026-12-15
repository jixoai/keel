package sqliteadapter

// Tenant schema v28 adds the notification delivery devices (change
// keel-notify-devices, #349 stage 1). This test pins the v27 -> v28 upgrade:
// an existing file keeps its rows, the table arrives with the PostgreSQL
// contract (TEXT ids, INTEGER Unix-microsecond timestamps, the platform and
// disabled-reason checks, the unique endpoint index and the partial active
// index), and the migration registry still has no duplicate versions.

import (
	"context"
	"testing"
)

func TestTenantSchemaUpgradesFromV27ToV28(t *testing.T) {
	path, tenantID, sessionID := writeTenantAtVersion(t, 27, "v27.db")
	ctx := context.Background()
	db, err := Open(ctx, Config{Path: path, TenantID: tenantID})
	if err != nil {
		t.Fatalf("open v27 file: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v28 upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version || version < 28 {
		t.Fatalf("user_version after upgrade = %d, want %d (>= v28)", version, tenantSpec.version)
	}
	var count int64
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='notification_devices'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("table notification_devices after v28 = %d/%v", count, err)
	}
	// The column set is the PostgreSQL contract, with INTEGER timestamps.
	columns := map[string]string{}
	rows, err := db.Query(ctx, `SELECT name, type FROM pragma_table_info('notification_devices')`)
	if err != nil {
		t.Fatalf("inspect notification_devices: %v", err)
	}
	for rows.Next() {
		var name, typ string
		if err := rows.Scan(&name, &typ); err != nil {
			t.Fatalf("scan column: %v", err)
		}
		columns[name] = typ
	}
	rows.Close()
	want := map[string]string{
		"tenant_id": "TEXT", "account_id": "TEXT", "device_id": "TEXT",
		"platform": "TEXT", "endpoint": "TEXT", "p256dh": "TEXT", "auth": "TEXT",
		"user_agent": "TEXT", "label": "TEXT",
		"created_at": "INTEGER", "last_seen_at": "INTEGER", "disabled_at": "INTEGER",
		"disabled_reason": "TEXT",
	}
	for name, typ := range want {
		if got, ok := columns[name]; !ok || got != typ {
			t.Fatalf("column %s = %q/%v, want %q", name, got, ok, typ)
		}
	}
	// The pre-upgrade session row survived.
	var state string
	if err := db.QueryRow(ctx,
		`SELECT state FROM sessions WHERE tenant_id=?1 AND session_id=?2`,
		tenantID, sessionID).Scan(&state); err != nil {
		t.Fatalf("v27 session lost: %v", err)
	}
	if state != "active" {
		t.Fatalf("v27 session state = %q", state)
	}

	// The indexes carry the same names as PostgreSQL. The unique endpoint index
	// is what makes one physical channel one row; the partial index is what the
	// active-device read uses.
	for _, index := range []string{
		"notification_devices_by_endpoint",
		"notification_devices_by_account",
		"notification_devices_active",
	} {
		var n int64
		if err := db.QueryRow(ctx,
			`SELECT count(*) FROM sqlite_master WHERE type='index' AND name=?1`, index).Scan(&n); err != nil {
			t.Fatalf("inspect index %s: %v", index, err)
		}
		if n != 1 {
			t.Fatalf("index %s after v28 = %d, want 1", index, n)
		}
	}

	// The platform CHECK is a closed set.
	if _, err := db.Exec(ctx,
		`INSERT INTO notification_devices
		   (tenant_id, account_id, device_id, platform, endpoint, p256dh, auth)
		 VALUES (?1, 'acct-1', 'dev-1', 'toaster', 'https://push.example/1', 'pk', 'au')`,
		tenantID); err == nil {
		t.Fatal("an unknown platform was accepted")
	}
	// A disabled row must name a reason; an active row must leave it empty.
	if _, err := db.Exec(ctx,
		`INSERT INTO notification_devices
		   (tenant_id, account_id, device_id, endpoint, p256dh, auth, disabled_at)
		 VALUES (?1, 'acct-1', 'dev-1', 'https://push.example/1', 'pk', 'au', 1)`,
		tenantID); err == nil {
		t.Fatal("disabled_at without a reason was accepted")
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO notification_devices
		   (tenant_id, account_id, device_id, endpoint, p256dh, auth)
		 VALUES (?1, 'acct-1', 'dev-1', 'https://push.example/1', 'pk', 'au')`,
		tenantID); err != nil {
		t.Fatalf("insert device with defaults: %v", err)
	}
	var platform, reason string
	if err := db.QueryRow(ctx,
		`SELECT platform, disabled_reason FROM notification_devices
		  WHERE tenant_id=?1 AND device_id='dev-1'`, tenantID).Scan(&platform, &reason); err != nil {
		t.Fatal(err)
	}
	if platform != "web" || reason != "" {
		t.Fatalf("device defaults = platform:%q reason:%q", platform, reason)
	}
	// One endpoint is one physical channel.
	if _, err := db.Exec(ctx,
		`INSERT INTO notification_devices
		   (tenant_id, account_id, device_id, endpoint, p256dh, auth)
		 VALUES (?1, 'acct-2', 'dev-2', 'https://push.example/1', 'pk', 'au')`,
		tenantID); err == nil {
		t.Fatal("a second device for one endpoint was accepted")
	}
}

// TestNotificationDeviceTablesCarryTheVersionTag keeps the registry
// collision-free at the v28 head: two migration entries cannot share a
// version, because the ledger records a version once and would silently skip
// the second statement set.
func TestNotificationDeviceTablesCarryTheVersionTag(t *testing.T) {
	seen := map[int64]string{}
	for _, m := range tenantSpec.migrations {
		if prev, ok := seen[m.version]; ok {
			t.Fatalf("migration version %d claimed twice (%s, %s)", m.version, prev, migrationChecksum(m))
		}
		seen[m.version] = migrationChecksum(m)
	}
	if int64(tenantSpec.version) < 28 {
		t.Fatalf("tenantSpec.version = %d, want at least 28", tenantSpec.version)
	}
	if len(tenantSchemaV28) == 0 {
		t.Fatal("tenantSchemaV28 is empty")
	}
}
