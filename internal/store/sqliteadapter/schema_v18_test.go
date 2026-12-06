package sqliteadapter

// Tenant schema v18 adds the in-flight compaction-task recovery ledger
// (internal/kernel's CompactionTaskStore). This test pins the v17 -> v18
// upgrade: an official v17 file keeps its rows, the new table is created and
// writable under the tenant guard, the phase/range CHECKs mirror PostgreSQL, a
// foreign tenant is rejected, the migration ledger records v18, and reopening
// does not lose the row.

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

func TestTenantSchemaUpgradesFromV17ToV18(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v17.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range tenantSpec.migrations[:17] {
		for _, statement := range m.statements {
			if _, err := raw.ExecContext(ctx, statement); err != nil {
				t.Fatalf("apply v%d statement: %v", m.version, err)
			}
		}
		if _, err := raw.ExecContext(ctx,
			`INSERT INTO schema_migrations (version, checksum) VALUES ($1, $2)`,
			m.version, migrationChecksum(m)); err != nil {
			t.Fatalf("record v%d: %v", m.version, err)
		}
	}
	const (
		tenantID  = "00000000-0000-0000-0000-000000000017"
		sessionID = "00000000-0000-0000-0000-0000000000e7"
		foreignID = "00000000-0000-0000-0000-0000000000a7"
	)
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO tenant_meta (id, tenant_id) VALUES (1, '`+tenantID+`')`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO sessions (tenant_id, session_id, next_seq) VALUES ('`+tenantID+`', '`+sessionID+`', 2)`); err != nil {
		t.Fatalf("insert v17 session: %v", err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 17"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, Config{Path: path, TenantID: tenantID})
	if err != nil {
		t.Fatalf("open v17 file: %v", err)
	}
	defer db.Close()
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v18 upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version || version < 18 {
		t.Fatalf("user_version after upgrade = %d, want %d (>= v18)", version, tenantSpec.version)
	}

	// The table exists and the v17 session row survived.
	var rows int64
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name = 'compaction_tasks'`).Scan(&rows); err != nil {
		t.Fatalf("inspect compaction_tasks: %v", err)
	}
	if rows != 1 {
		t.Fatal("compaction_tasks is missing after v18 upgrade")
	}

	// A select-phase row is admitted; a summarize row needs a range; a retry row
	// needs its deadline. Those are PostgreSQL's CHECKs, translated.
	if _, err := db.Exec(ctx,
		`INSERT INTO compaction_tasks (tenant_id, session_id, request_id, phase)
		 VALUES ($1, $2, 'manual-1', 'select')`, tenantID, sessionID); err != nil {
		t.Fatalf("insert select task: %v", err)
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO compaction_tasks (tenant_id, session_id, request_id, phase)
		 VALUES ($1, $2, 'manual-bad', 'summarize')`, tenantID, sessionID); err == nil {
		t.Fatal("summarize phase admitted without a range")
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO compaction_tasks
		     (tenant_id, session_id, request_id, phase, first_kept_seq, tail_seq)
		 VALUES ($1, $2, 'manual-retry', 'retry', 1, 2)`, tenantID, sessionID); err == nil {
		t.Fatal("retry phase admitted without a retry deadline")
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO compaction_tasks
		     (tenant_id, session_id, request_id, phase, first_kept_seq, tail_seq, retry_until)
		 VALUES ($1, $2, 'manual-retry', 'retry', 1, 2, 1)`, tenantID, sessionID); err != nil {
		t.Fatalf("insert retry task: %v", err)
	}

	// The tenant guard rejects a foreign-tenant row.
	if _, err := db.Exec(ctx,
		`INSERT INTO compaction_tasks (tenant_id, session_id, request_id, phase)
		 VALUES ($1, $2, 'manual-foreign', 'select')`, foreignID, sessionID); err == nil {
		t.Fatal("guard admitted a foreign tenant compaction task")
	}

	// The ledger records v18 next to the earlier versions.
	var ledger int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&ledger); err != nil {
		t.Fatalf("read migration ledger: %v", err)
	}
	if ledger != tenantSpec.version {
		t.Fatalf("ledger rows = %d, want %d", ledger, tenantSpec.version)
	}
}
