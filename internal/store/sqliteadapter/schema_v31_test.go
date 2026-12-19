package sqliteadapter

// Tenant schema v31 adds runs.run_generation, the durable logical-run
// generation the Desk stop sweep uses to tell a new run from the pre-stop
// attempt. This pins the v30 -> v31 upgrade: an existing row keeps every value
// and reads generation 0, and a newly enqueued run gets generation 1.

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

func TestTenantSchemaUpgradesFromV30ToV31(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v30.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range tenantSpec.migrations[:30] {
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
		tenantID  = "00000000-0000-0000-0000-000000000031"
		sessionID = "00000000-0000-0000-0000-0000000000c1"
	)
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO tenant_meta (id, tenant_id) VALUES (1, '`+tenantID+`')`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO sessions (tenant_id, session_id, next_seq, owner, owner_epoch, lease_until)
		 VALUES ('`+tenantID+`', '`+sessionID+`', 7, 'runtime-v30', 3, 123456789)`); err != nil {
		t.Fatalf("insert v30 session: %v", err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO runs (tenant_id, session_id, status, attempts, cursor_seq, pending_input, read_watermark)
		 VALUES ('`+tenantID+`', '`+sessionID+`', 'pending', 2, 9, 1, 6)`); err != nil {
		t.Fatalf("insert v30 run: %v", err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 30"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, Config{Path: path})
	if err != nil {
		t.Fatalf("open v30 file: %v", err)
	}
	defer db.Close()
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("upgraded file is not ready: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version {
		t.Fatalf("user_version = %d, want %d", version, tenantSpec.version)
	}
	var generation int64
	if err := db.QueryRow(ctx,
		`SELECT run_generation FROM runs WHERE tenant_id = ?1 AND session_id = ?2`,
		tenantID, sessionID).Scan(&generation); err != nil {
		t.Fatal(err)
	}
	if generation != 0 {
		t.Fatalf("upgraded generation = %d, want the 0 default", generation)
	}
	var assigned, wakeGeneration int64
	if err := db.QueryRow(ctx,
		`SELECT run_generation_assigned, run_wake_generation FROM runs
		  WHERE tenant_id = ?1 AND session_id = ?2`,
		tenantID, sessionID).Scan(&assigned, &wakeGeneration); err != nil {
		t.Fatal(err)
	}
	if assigned != 0 || wakeGeneration != 0 {
		t.Fatalf("upgraded generation markers assigned=%d wake=%d, want 0 defaults", assigned, wakeGeneration)
	}
}
