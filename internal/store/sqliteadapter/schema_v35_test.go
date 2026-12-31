package sqliteadapter

import (
	"context"
	"testing"
)

// TestTenantSchemaUpgradesFromV34ToV35 pins the session access-mode migration
// (change keel-composer-model-context-access, #745): an existing v34 file
// keeps its rows, gains the sessions.access_mode column defaulting to `ask`,
// and the CHECK refuses an unknown value.
func TestTenantSchemaUpgradesFromV34ToV35(t *testing.T) {
	path, tenantID, sessionID := writeTenantAtVersion(t, 34, "v34.db")
	ctx := context.Background()
	db, err := Open(ctx, Config{Path: path, TenantID: tenantID})
	if err != nil {
		t.Fatalf("open v34 file: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v35 upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version || version < 35 {
		t.Fatalf("user_version after upgrade = %d, want %d (>= v35)", version, tenantSpec.version)
	}
	var recorded int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM schema_migrations WHERE version = 35`).Scan(&recorded); err != nil || recorded != 1 {
		t.Fatalf("schema_migrations v35 = %d/%v", recorded, err)
	}
	var mode string
	if err := db.QueryRow(ctx,
		`SELECT access_mode FROM sessions WHERE tenant_id=?1 AND session_id=?2`,
		tenantID, sessionID).Scan(&mode); err != nil {
		t.Fatalf("read upgraded session access_mode: %v", err)
	}
	if mode != "ask" {
		t.Fatalf("existing session access_mode = %q, want ask", mode)
	}
	if _, err := db.Exec(ctx,
		`UPDATE sessions SET access_mode = 'full' WHERE tenant_id=?1 AND session_id=?2`,
		tenantID, sessionID); err != nil {
		t.Fatalf("set full: %v", err)
	}
	if _, err := db.Exec(ctx,
		`UPDATE sessions SET access_mode = 'bogus' WHERE tenant_id=?1 AND session_id=?2`,
		tenantID, sessionID); err == nil {
		t.Fatal("unknown access_mode accepted by SQL")
	}
}

func TestTenantReadinessRequiresAccessMode(t *testing.T) {
	path, tenantID, _ := writeTenantAtVersion(t, 35, "v35-ready.db")
	ctx := context.Background()
	db, err := Open(ctx, Config{Path: path, TenantID: tenantID})
	if err != nil {
		t.Fatalf("open v35 file: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("complete v35 file not ready: %v", err)
	}
	found := false
	for _, column := range tenantSpec.requiredColumns {
		if column.table == "sessions" && column.column == "access_mode" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("sessions.access_mode is missing from tenantSpec.requiredColumns")
	}
}
