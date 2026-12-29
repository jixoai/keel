package sqliteadapter

// Control schema v5 adds the MCP app audit table (issue #712). This test pins
// the v4 -> v5 upgrade: an existing v4 control file keeps its plugin rows, the
// new table arrives empty with the PostgreSQL-mirrored shape (nullable tenant,
// monotonic audit_id cursor, bounded detail columns), and it is added to
// requiredTables so a file missing it fails readiness.

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

func TestControlSchemaUpgradesFromV4ToV5(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "control-v4.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", controlSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range controlSpec.migrations[:4] {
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
	const tenant = "00000000-0000-0000-0000-000000000051"
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO tenants (tenant_id, name) VALUES (?1, 'v4')`, tenant); err != nil {
		t.Fatal(err)
	}
	// A v4 plugin row must survive the v5 upgrade.
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO plugins (tenant_id, id, version, kind) VALUES (?1, 'keel.creation', '1.0.0', 'inproc')`,
		tenant); err != nil {
		t.Fatalf("insert v4 plugin: %v", err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 4"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, Config{Path: path, Schema: ControlSchema})
	if err != nil {
		t.Fatalf("open v4 control file: %v", err)
	}
	defer db.Close()
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v5 upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != controlSpec.version || version < 5 {
		t.Fatalf("user_version after upgrade = %d, want %d (>= v5)", version, controlSpec.version)
	}
	var checksum string
	if err := db.QueryRow(ctx,
		`SELECT checksum FROM schema_migrations WHERE version = 5`).Scan(&checksum); err != nil {
		t.Fatalf("read v5 checksum: %v", err)
	}
	if want := migrationChecksum(controlSpec.migrations[4]); checksum != want {
		t.Fatalf("v5 checksum = %q, want %q", checksum, want)
	}
	var pluginID string
	if err := db.QueryRow(ctx,
		`SELECT id FROM plugins WHERE tenant_id = ?1`, tenant).Scan(&pluginID); err != nil || pluginID != "keel.creation" {
		t.Fatalf("v4 plugin row = %q/%v", pluginID, err)
	}
	var count int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM mcp_app_audit`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("mcp_app_audit after upgrade = %d/%v", count, err)
	}
	// The table is in the readiness contract and nullable tenant/session columns
	// accept NULL-tenant rows (process-global catalogue audit).
	found := false
	for _, table := range controlSpec.requiredTables {
		if table == "mcp_app_audit" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("mcp_app_audit is missing from controlSpec.requiredTables")
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO mcp_app_audit (tenant_id, session_id, server, app_id, action, result, detail)
		 VALUES (NULL, NULL, 'fixture', 'mcpapp_0123456789abcdef', 'document.fetch', 'ok', 'hash=abc')`); err != nil {
		t.Fatalf("insert NULL-tenant audit row: %v", err)
	}
	var auditID, ts int64
	if err := db.QueryRow(ctx,
		`SELECT audit_id, ts FROM mcp_app_audit WHERE server = 'fixture'`).Scan(&auditID, &ts); err != nil {
		t.Fatalf("read audit row: %v", err)
	}
	if auditID < 1 || ts <= 0 {
		t.Fatalf("audit row = id:%d ts:%d, want positive cursor and microsecond timestamp", auditID, ts)
	}
	// Removing the table must fail readiness.
	if _, err := db.Exec(ctx, `DROP TABLE mcp_app_audit`); err != nil {
		t.Fatalf("drop mcp_app_audit: %v", err)
	}
	if report := db.ProbeReady(ctx); report.State == ReadyOK {
		t.Fatal("control file missing mcp_app_audit reported ready")
	}
}
