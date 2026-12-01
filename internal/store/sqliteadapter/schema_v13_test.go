package sqliteadapter

// Tenant schema v13 adds the stored model-settings override and its history,
// encrypted tenant secrets, MCP OAuth credentials/pending browser steps and MCP
// app contexts. This test pins the v12 -> v13 upgrade: an official v12 file
// keeps its session and bash-job rows, every new table is created, the new
// tables are writable, the migration ledger records v13, and reopening the file
// does not re-run or lose anything.

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

func TestTenantSchemaUpgradesFromV12ToV13(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v12.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range tenantSpec.migrations[:12] {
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
		tenantID  = "00000000-0000-0000-0000-000000000012"
		sessionID = "00000000-0000-0000-0000-0000000000c2"
	)
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO tenant_meta (id, tenant_id) VALUES (1, '`+tenantID+`')`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO sessions (tenant_id, session_id, next_seq) VALUES ('`+tenantID+`', '`+sessionID+`', 4)`); err != nil {
		t.Fatalf("insert v12 session: %v", err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO bash_jobs (tenant_id, job_id, command, status, created_at, started_at)
		 VALUES ('`+tenantID+`', 'job-v12', 'echo v12', 'running', 100, 100)`); err != nil {
		t.Fatalf("insert v12 bash job: %v", err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 12"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, Config{Path: path})
	if err != nil {
		t.Fatalf("open v12 file: %v", err)
	}
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v13 upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version || version < 13 {
		t.Fatalf("user_version after upgrade = %d, want %d (>= v13)", version, tenantSpec.version)
	}
	for _, table := range []string{
		"model_settings", "model_settings_history", "tenant_secrets",
		"mcp_oauth_credentials", "mcp_oauth_pending", "mcp_app_contexts",
	} {
		var count int64
		if err := db.QueryRow(ctx,
			`SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name = $1`, table).Scan(&count); err != nil {
			t.Fatalf("inspect %s: %v", table, err)
		}
		if count != 1 {
			t.Fatalf("%s is missing after v13 upgrade", table)
		}
	}
	var sessions, jobs int64
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM sessions WHERE tenant_id = $1 AND session_id = $2`,
		tenantID, sessionID).Scan(&sessions); err != nil {
		t.Fatalf("read migrated session: %v", err)
	}
	if sessions != 1 {
		t.Fatalf("session rows after upgrade = %d, want 1", sessions)
	}
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM bash_jobs WHERE tenant_id = $1 AND job_id = 'job-v12'`,
		tenantID).Scan(&jobs); err != nil {
		t.Fatalf("read migrated bash job: %v", err)
	}
	if jobs != 1 {
		t.Fatalf("bash job rows after upgrade = %d, want 1", jobs)
	}

	// The new tables are writable under the tenant guard (tenant_id matches the
	// pinned identity) and refuse a foreign tenant.
	if _, err := db.Exec(ctx,
		`INSERT INTO model_settings (tenant_id, revision, document, updated_at)
		 VALUES ($1, 1, '{"selection":{"provider":"x"}}', 1)`, tenantID); err != nil {
		t.Fatalf("write model_settings: %v", err)
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO tenant_secrets (tenant_id, name, ciphertext, preview, created_at, updated_at)
		 VALUES ($1, 'OPENAI_API_KEY', X'00', '••••', 1, 1)`, tenantID); err != nil {
		t.Fatalf("write tenant_secrets: %v", err)
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO mcp_oauth_pending
		 (tenant_id, server, state, code_verifier, redirect_uri, authorization_url, expires_at, created_at)
		 VALUES ($1, 'srv', 'state-1', 'verifier', 'https://cb', 'https://auth', 2, 1)`, tenantID); err != nil {
		t.Fatalf("write mcp_oauth_pending: %v", err)
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO mcp_app_contexts (tenant_id, session_id, app_id, content, updated_at)
		 VALUES ($1, $2, 'app', '{"x":1}', 1)`, tenantID, sessionID); err != nil {
		t.Fatalf("write mcp_app_contexts: %v", err)
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO model_settings (tenant_id, revision, document, updated_at)
		 VALUES ('00000000-0000-0000-0000-000000000099', 1, '{}', 1)`); err == nil {
		t.Fatal("model_settings accepted a foreign tenant row")
	}

	var ledger int64
	if err := db.QueryRow(ctx, `SELECT max(version) FROM schema_migrations`).Scan(&ledger); err != nil {
		t.Fatalf("read ledger: %v", err)
	}
	if ledger != tenantSpec.version {
		t.Fatalf("ledger version = %d, want %d", ledger, tenantSpec.version)
	}
	db.Close()

	// Reopen: the v13 rows survive and no migration re-runs.
	db, err = Open(ctx, Config{Path: path})
	if err != nil {
		t.Fatalf("reopen v13 file: %v", err)
	}
	defer db.Close()
	var document string
	if err := db.QueryRow(ctx,
		`SELECT document FROM model_settings WHERE tenant_id = $1`, tenantID).Scan(&document); err != nil {
		t.Fatalf("read model_settings after reopen: %v", err)
	}
	if document == "" {
		t.Fatal("model_settings document is empty after reopen")
	}
}
