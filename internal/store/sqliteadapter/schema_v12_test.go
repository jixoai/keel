package sqliteadapter

// Tenant schema v12 adds bash_jobs. This test pins the v11 -> v12 upgrade: an
// official v11 file keeps its session row, the new table is created, and the
// migration ledger records v12.

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

func TestTenantSchemaUpgradesFromV11ToV12(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v11.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range tenantSpec.migrations[:11] {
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
	const tenant = "00000000-0000-0000-0000-000000000011"
	const session = "00000000-0000-0000-0000-0000000000c1"
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO tenant_meta (id, tenant_id) VALUES (1, '`+tenant+`')`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO sessions (tenant_id, session_id, next_seq) VALUES ('`+tenant+`', '`+session+`', 3)`); err != nil {
		t.Fatalf("insert v11 session: %v", err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 11"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, Config{Path: path})
	if err != nil {
		t.Fatalf("open v11 file: %v", err)
	}
	defer db.Close()
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v12 upgrade: %v", err)
	}
	var count int64
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name = 'bash_jobs'`).Scan(&count); err != nil {
		t.Fatalf("inspect bash_jobs: %v", err)
	}
	if count != 1 {
		t.Fatal("bash_jobs is missing after v12 upgrade")
	}
	var sessions int64
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM sessions WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant, session).Scan(&sessions); err != nil {
		t.Fatalf("read migrated session: %v", err)
	}
	if sessions != 1 {
		t.Fatalf("session rows after upgrade = %d, want 1", sessions)
	}
	var version int64
	if err := db.QueryRow(ctx, `SELECT max(version) FROM schema_migrations`).Scan(&version); err != nil {
		t.Fatalf("read ledger: %v", err)
	}
	if version != tenantSpec.version {
		t.Fatalf("ledger version = %d, want %d", version, tenantSpec.version)
	}
}
