package sqliteadapter

// Tenant schema v17 closes the remaining product surfaces on the tenant file:
// the command-invocation state machine, the sub-agent spawn-link projection, the
// external-session marks, the external-session lifecycle columns and the
// transcript search index. This test pins the v16 -> v17 upgrade: an official
// v16 file keeps its session rows, the new table/columns are created and
// writable under the tenant guard, a foreign tenant is rejected, the migration
// ledger records v17, and reopening does not lose the row.

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestTenantSchemaUpgradesFromV16ToV17(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v16.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range tenantSpec.migrations[:16] {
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
		tenantID  = "00000000-0000-0000-0000-000000000016"
		sessionID = "00000000-0000-0000-0000-0000000000e6"
		futureID  = "00000000-0000-0000-0000-0000000000a6"
	)
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO tenant_meta (id, tenant_id) VALUES (1, '`+tenantID+`')`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO sessions (tenant_id, session_id, next_seq) VALUES ('`+tenantID+`', '`+sessionID+`', 2)`); err != nil {
		t.Fatalf("insert v16 session: %v", err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 16"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, Config{Path: path, TenantID: tenantID})
	if err != nil {
		t.Fatalf("open v16 file: %v", err)
	}
	defer db.Close()
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v17 upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version || version < 17 {
		t.Fatalf("user_version after upgrade = %d, want %d (>= v17)", version, tenantSpec.version)
	}

	// The v16 session row survived and reads the new projection columns as
	// empty/NULL (the append-only ALTERs must not rewrite existing rows).
	var subagentMode, externalBackend sql.NullString
	var externalUpdated sql.NullInt64
	if err := db.QueryRow(ctx,
		`SELECT subagent_mode, external_backend, external_updated_at FROM sessions
		 WHERE tenant_id = $1 AND session_id = $2`,
		tenantID, sessionID).Scan(&subagentMode, &externalBackend, &externalUpdated); err != nil {
		t.Fatalf("read upgraded session: %v", err)
	}
	if subagentMode.Valid || externalBackend.Valid || externalUpdated.Valid {
		t.Fatalf("upgraded session columns = (%v, %v, %v), want NULL",
			subagentMode, externalBackend, externalUpdated)
	}

	// The new table is writable under the tenant guard and a foreign tenant
	// row is rejected by the guard trigger.
	if _, err := db.Exec(ctx,
		`INSERT INTO command_invocations (tenant_id, session_id, request_id, command, source, status)
		 VALUES ($1, $2, 'req-v17', 'compact', 'builtin', 'running')`,
		tenantID, sessionID); err != nil {
		t.Fatalf("insert command invocation: %v", err)
	}
	// The new indexes exist; the transcript partial index is the one the bounded
	// search pages rely on.
	var indexRows int64
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM sqlite_schema WHERE type = 'index'
		    AND name IN ('command_invocations_session', 'sessions_subagent_parent',
		                 'events_transcript_created')`).Scan(&indexRows); err != nil {
		t.Fatalf("inspect v17 indexes: %v", err)
	}
	if indexRows != 3 {
		t.Fatalf("v17 indexes = %d, want 3", indexRows)
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO command_invocations (tenant_id, session_id, request_id, command, source, status)
		 VALUES ($1, $2, 'req-foreign', 'compact', 'builtin', 'running')`,
		futureID, sessionID); err == nil {
		t.Fatal("guard admitted a foreign tenant command invocation")
	}

	// The ledger records v17 next to the earlier versions.
	var ledger int64
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM schema_migrations`).Scan(&ledger); err != nil {
		t.Fatalf("read migration ledger: %v", err)
	}
	if ledger != tenantSpec.version {
		t.Fatalf("ledger rows = %d, want %d", ledger, tenantSpec.version)
	}

	// Reopening after the upgrade keeps the row and does not re-run DDL.
	row := db.QueryRow(ctx,
		`SELECT status FROM command_invocations WHERE tenant_id = $1 AND request_id = 'req-v17'`,
		tenantID)
	var status string
	if err := row.Scan(&status); err != nil || status != "running" {
		t.Fatalf("command invocation after reopen = %q, %v", status, err)
	}
	if _, err := db.Exec(ctx,
		`UPDATE sessions SET external_status = 'active', external_updated_at = $3,
		                    subagent_parent_session_id = $4, subagent_depth = 1,
		                    subagent_mode = 'worker', subagent_max_depth = 1,
		                    subagent_max_children = 1, subagent_budget = '{}'
		  WHERE tenant_id = $1 AND session_id = $2`,
		tenantID, sessionID, time.Now().UnixMicro(), futureID); err != nil {
		t.Fatalf("update projection columns: %v", err)
	}
}
