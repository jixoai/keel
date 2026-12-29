package sqliteadapter

// Control schema v3 adds tenants.config/config_revision. This test pins the
// v2 -> v3 upgrade and the recorded checksum: an official v2 control file keeps
// its tenant row and reads the empty document at revision 1.

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

func TestControlSchemaUpgradesFromV2ToV3(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "control-v2.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", controlSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range controlSpec.migrations[:2] {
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
	tenant := "00000000-0000-0000-0000-000000000020"
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO tenants (tenant_id, name) VALUES (?1, 'v2')`, tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 2"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, Config{Path: path, Schema: ControlSchema})
	if err != nil {
		t.Fatalf("open v2 control file: %v", err)
	}
	defer db.Close()
	var (
		config   string
		revision int64
	)
	if err := db.QueryRow(ctx,
		`SELECT config, config_revision FROM tenants WHERE tenant_id = ?1`, tenant).
		Scan(&config, &revision); err != nil {
		t.Fatalf("read migrated tenant: %v", err)
	}
	if config != "{}" || revision != 1 {
		t.Fatalf("tenant document = %q/%d, want {}/1", config, revision)
	}
	var checksum string
	if err := db.QueryRow(ctx,
		`SELECT checksum FROM schema_migrations WHERE version = 3`).Scan(&checksum); err != nil {
		t.Fatalf("read v3 checksum: %v", err)
	}
	if want := migrationChecksum(controlSpec.migrations[2]); checksum != want {
		t.Fatalf("v3 checksum = %q, want %q", checksum, want)
	}
	var v4checksum string
	if err := db.QueryRow(ctx,
		`SELECT checksum FROM schema_migrations WHERE version = 4`).Scan(&v4checksum); err != nil {
		t.Fatalf("read v4 checksum: %v", err)
	}
	if want := migrationChecksum(controlSpec.migrations[3]); v4checksum != want {
		t.Fatalf("v4 checksum = %q, want %q", v4checksum, want)
	}
	for _, table := range []string{"plugins", "plugin_audit", "mcp_app_audit"} {
		var count int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("%s after migration = %d err=%v", table, count, err)
		}
	}
	var version int64
	if err := db.QueryRow(ctx, `SELECT max(version) FROM schema_migrations`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != controlSpec.version {
		t.Fatalf("control ledger version = %d, want %d", version, controlSpec.version)
	}
}
