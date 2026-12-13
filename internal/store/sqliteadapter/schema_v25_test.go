package sqliteadapter

// Tenant schema v25 adds devices (change keel-work-ia slice C, issue #195 Q1).
// This test pins the v24 -> v25 upgrade: an official v24 file keeps its
// project/pin rows, the new devices table arrives with the same contract on
// PostgreSQL and SQLite, the boolean `probed` default is false (never a
// fabricated "checked"), the status CHECK rejects an unknown value, the
// root_address CHECK keeps `device://<id>` tied to the id, and a duplicate
// (tenant, ssh_address) is a unique-index violation.

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

func TestTenantSchemaUpgradesFromV24ToV25(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v24.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range tenantSpec.migrations[:24] {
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
	const (
		tenantID  = "00000000-0000-0000-0000-000000000025"
		projectID = "00000000-0000-0000-0000-0000000000e5"
	)
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO tenant_meta (id, tenant_id) VALUES (1, '`+tenantID+`')`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO projects (tenant_id, project_id, name) VALUES (?1, ?2, 'v24-project')`,
		tenantID, projectID); err != nil {
		t.Fatalf("insert v24 project: %v", err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 24"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, Config{Path: path, TenantID: tenantID})
	if err != nil {
		t.Fatalf("open v24 file: %v", err)
	}
	defer db.Close()
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v25 upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version || version < 25 {
		t.Fatalf("user_version after upgrade = %d, want %d (>= v25)", version, tenantSpec.version)
	}

	// The pre-existing project row is intact.
	var name string
	if err := db.QueryRow(ctx, `SELECT name FROM projects WHERE tenant_id=?1 AND project_id=?2`,
		tenantID, projectID).Scan(&name); err != nil || name != "v24-project" {
		t.Fatalf("v24 project = %q/%v", name, err)
	}

	// The new table is empty, and a row inserted without probed/status reads the
	// deliberate "never checked" defaults: probed 0, status unverified.
	var count int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM devices WHERE tenant_id=?1`, tenantID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("devices before insert = %d/%v", count, err)
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO devices (tenant_id, device_id, name, ssh_address, root_address)
		 VALUES (?1, 'prod', 'Prod one', 'ssh://deploy@10.0.4.21:22', 'device://prod')`, tenantID); err != nil {
		t.Fatalf("insert device with defaults: %v", err)
	}
	var (
		probed    int64
		status    string
		createdAt int64
	)
	if err := db.QueryRow(ctx,
		`SELECT probed, status, created_at FROM devices WHERE tenant_id=?1 AND device_id='prod'`,
		tenantID).Scan(&probed, &status, &createdAt); err != nil {
		t.Fatalf("read device: %v", err)
	}
	if probed != 0 || status != "unverified" || createdAt <= 0 {
		t.Fatalf("device defaults = probed:%d status:%q created:%d", probed, status, createdAt)
	}

	// The status CHECK refuses a value the product does not define.
	if _, err := db.Exec(ctx,
		`INSERT INTO devices (tenant_id, device_id, name, ssh_address, root_address, status)
		 VALUES (?1, 'bad', 'Bad', 'ssh://deploy@10.0.4.22:22', 'device://bad', 'probing')`,
		tenantID); err == nil {
		t.Fatal("status CHECK accepted an undefined status")
	}

	// The root_address CHECK keeps the address tied to the id: a mismatched
	// root address is not a "device with a typo", it is a different address.
	if _, err := db.Exec(ctx,
		`INSERT INTO devices (tenant_id, device_id, name, ssh_address, root_address)
		 VALUES (?1, 'mismatch', 'Mismatch', 'ssh://deploy@10.0.4.23:22', 'device://other')`,
		tenantID); err == nil {
		t.Fatal("root_address CHECK accepted device://other for device id mismatch")
	}

	// The unique (tenant, ssh_address) index is what turns a duplicate into one
	// product answer instead of two rows pointing at one host.
	if _, err := db.Exec(ctx,
		`INSERT INTO devices (tenant_id, device_id, name, ssh_address, root_address)
		 VALUES (?1, 'prod-again', 'Prod again', 'ssh://deploy@10.0.4.21:22', 'device://prod-again')`,
		tenantID); err == nil {
		t.Fatal("duplicate ssh_address was accepted")
	}

	// The ledger records v25 next to the earlier versions.
	var ledger int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&ledger); err != nil {
		t.Fatalf("read migration ledger: %v", err)
	}
	if ledger != tenantSpec.version {
		t.Fatalf("ledger rows = %d, want %d", ledger, tenantSpec.version)
	}
}
