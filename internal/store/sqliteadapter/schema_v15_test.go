package sqliteadapter

// Tenant schema v15 adds the durable plugin action task table (change
// keel-plugin-runtime). This test pins the v14 -> v15 upgrade: an official v14
// file keeps its session rows, the new table is created and writable under the
// tenant guard, the idempotency key is unique, a foreign tenant is rejected,
// the migration ledger records v15, and reopening does not lose the row.

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

func TestTenantSchemaUpgradesFromV14ToV15(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v14.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range tenantSpec.migrations[:14] {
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
		tenantID  = "00000000-0000-0000-0000-000000000014"
		sessionID = "00000000-0000-0000-0000-0000000000e4"
	)
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO tenant_meta (id, tenant_id) VALUES (1, '`+tenantID+`')`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO sessions (tenant_id, session_id, next_seq) VALUES ('`+tenantID+`', '`+sessionID+`', 2)`); err != nil {
		t.Fatalf("insert v14 session: %v", err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 14"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, Config{Path: path})
	if err != nil {
		t.Fatalf("open v14 file: %v", err)
	}
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v15 upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version || version < 15 {
		t.Fatalf("user_version after upgrade = %d, want %d (>= v15)", version, tenantSpec.version)
	}
	var tableRows int64
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name = 'plugin_action_tasks'`).Scan(&tableRows); err != nil {
		t.Fatalf("inspect plugin_action_tasks: %v", err)
	}
	if tableRows != 1 {
		t.Fatal("plugin_action_tasks is missing after v15 upgrade")
	}
	var sessionRows int64
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM sessions WHERE tenant_id = $1 AND session_id = $2`,
		tenantID, sessionID).Scan(&sessionRows); err != nil {
		t.Fatalf("read migrated session: %v", err)
	}
	if sessionRows != 1 {
		t.Fatalf("session rows after upgrade = %d, want 1", sessionRows)
	}

	taskID := "00000000-0000-7000-8000-000000000001"
	if _, err := db.Exec(ctx,
		`INSERT INTO plugin_action_tasks
		 (id, tenant_id, plugin_id, method, idempotency_key, payload, payload_sha256,
		  state, created_at, updated_at)
		 VALUES ($1, $2, 'test.echo', 'echo', 'key-1', '{"n":1}', 'hash-1', 'pending', 1, 1)`,
		taskID, tenantID); err != nil {
		t.Fatalf("write plugin_action_tasks: %v", err)
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO plugin_action_tasks
		 (id, tenant_id, plugin_id, method, idempotency_key, payload, payload_sha256,
		  state, created_at, updated_at)
		 VALUES ($1, $2, 'test.echo', 'echo', 'key-1', '{"n":2}', 'hash-2', 'pending', 2, 2)`,
		"00000000-0000-7000-8000-000000000002", tenantID); err == nil {
		t.Fatal("duplicate idempotency key was accepted")
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO plugin_action_tasks
		 (id, tenant_id, plugin_id, method, idempotency_key, payload, payload_sha256,
		  state, created_at, updated_at)
		 VALUES ($1, '00000000-0000-0000-0000-000000000099', 'test.echo', 'echo', 'key-x', '{}', 'h', 'pending', 3, 3)`,
		"00000000-0000-7000-8000-000000000003"); err == nil {
		t.Fatal("plugin_action_tasks accepted a foreign tenant row")
	}
	var ledger int64
	if err := db.QueryRow(ctx, `SELECT max(version) FROM schema_migrations`).Scan(&ledger); err != nil {
		t.Fatalf("read ledger: %v", err)
	}
	if ledger != tenantSpec.version {
		t.Fatalf("ledger version = %d, want %d", ledger, tenantSpec.version)
	}
	db.Close()

	// Reopen: the v15 row survives and no migration re-runs.
	db, err = Open(ctx, Config{Path: path})
	if err != nil {
		t.Fatalf("reopen v15 file: %v", err)
	}
	defer db.Close()
	var state string
	if err := db.QueryRow(ctx,
		`SELECT state FROM plugin_action_tasks WHERE tenant_id = $1 AND id = $2`,
		tenantID, taskID).Scan(&state); err != nil {
		t.Fatalf("read plugin action after reopen: %v", err)
	}
	if state != "pending" {
		t.Fatalf("plugin action state = %q, want pending", state)
	}
}
