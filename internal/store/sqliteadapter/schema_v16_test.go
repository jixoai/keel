package sqliteadapter

// Tenant schema v16 adds the BrowserPort unknown-outcome journal (change
// keel-browser-port, task 3.3). This test pins the v15 -> v16 upgrade: an
// official v15 file keeps its session rows, the new table is created and
// writable under the tenant guard, only unknown_outcome rows are accepted, a
// foreign tenant is rejected, the migration ledger records v16, and reopening
// does not lose the row.

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestTenantSchemaUpgradesFromV15ToV16(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v15.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range tenantSpec.migrations[:15] {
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
		tenantID  = "00000000-0000-0000-0000-000000000015"
		accountID = "00000000-0000-0000-0000-0000000000a5"
		sessionID = "00000000-0000-0000-0000-0000000000e5"
	)
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO tenant_meta (id, tenant_id) VALUES (1, '`+tenantID+`')`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO sessions (tenant_id, session_id, next_seq) VALUES ('`+tenantID+`', '`+sessionID+`', 2)`); err != nil {
		t.Fatalf("insert v15 session: %v", err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 15"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, Config{Path: path})
	if err != nil {
		t.Fatalf("open v15 file: %v", err)
	}
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v16 upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version || version < 16 {
		t.Fatalf("user_version after upgrade = %d, want %d (>= v16)", version, tenantSpec.version)
	}
	var tableRows int64
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name = 'browser_port_journal'`).Scan(&tableRows); err != nil {
		t.Fatalf("inspect browser_port_journal: %v", err)
	}
	if tableRows != 1 {
		t.Fatal("browser_port_journal is missing after v16 upgrade")
	}
	var sessionRows int64
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM sessions WHERE tenant_id = ?1 AND session_id = ?2`,
		tenantID, sessionID).Scan(&sessionRows); err != nil {
		t.Fatalf("read migrated session: %v", err)
	}
	if sessionRows != 1 {
		t.Fatalf("session rows after upgrade = %d, want 1", sessionRows)
	}

	journalID := "bpj_test00000000000000000000000001"
	if _, err := db.Exec(ctx,
		`INSERT INTO browser_port_journal
		 (tenant_id, journal_id, request_id, caller_kind, caller_id, bot_id, account_id,
		  session_id, tool_call_id, account_ref, profile_ref, lease_id, command, outcome,
		  phase, attempted, html_sha256, text_sha256, snapshot_sha256, screenshot_sha256,
		  download_sha256, created_at, purge_at)
		 VALUES (?1, ?2, 'req-1', 'plugin', 'lens', 'bot-a', ?3, ?4, 'call-1',
		         'lens-acct:1', 'lens-profile:1', 'lease-1', 'click', 'unknown_outcome',
		         'dispatch', 1, 'h1', 'h2', 'h3', 'h4', 'h5', 1700000000000000, 1702592000000000)`,
		tenantID, journalID, accountID, sessionID); err != nil {
		t.Fatalf("write browser_port_journal: %v", err)
	}
	// The primary key is (tenant, journalId).
	if _, err := db.Exec(ctx,
		`INSERT INTO browser_port_journal
		 (tenant_id, journal_id, request_id, bot_id, account_id, session_id, tool_call_id,
		  account_ref, profile_ref, command, outcome, created_at, purge_at)
		 VALUES (?1, ?2, 'req-2', 'bot-a', ?3, ?4, 'call-2', 'a', 'p', 'click',
		         'unknown_outcome', 1, 2)`,
		tenantID, journalID, accountID, sessionID); err == nil {
		t.Fatal("duplicate journalId was accepted")
	}
	// Only unknown_outcome rows are allowed.
	if _, err := db.Exec(ctx,
		`INSERT INTO browser_port_journal
		 (tenant_id, journal_id, request_id, bot_id, account_id, session_id, tool_call_id,
		  account_ref, profile_ref, command, outcome, created_at, purge_at)
		 VALUES (?1, 'bpj_ordinary', 'req-3', 'bot-a', ?2, ?3, 'call-3', 'a', 'p', 'click',
		         'ok', 1, 2)`,
		tenantID, accountID, sessionID); err == nil {
		t.Fatal("an ordinary ok outcome was accepted")
	}
	// The database tenant guard rejects a row tagged with another tenant.
	if _, err := db.Exec(ctx,
		`INSERT INTO browser_port_journal
		 (tenant_id, journal_id, request_id, bot_id, account_id, session_id, tool_call_id,
		  account_ref, profile_ref, command, outcome, created_at, purge_at)
		 VALUES ('00000000-0000-0000-0000-000000000099', 'bpj_foreign', 'req-4', 'bot-a',
		         ?1, ?2, 'call-4', 'a', 'p', 'click', 'unknown_outcome', 1, 2)`,
		accountID, sessionID); err == nil || !strings.Contains(err.Error(), "keel: tenant guard") {
		t.Fatalf("foreign tenant insert = %v, want a tenant guard rejection", err)
	}
	var ledger int64
	if err := db.QueryRow(ctx, `SELECT max(version) FROM schema_migrations`).Scan(&ledger); err != nil {
		t.Fatalf("read ledger: %v", err)
	}
	if ledger != tenantSpec.version {
		t.Fatalf("ledger version = %d, want %d", ledger, tenantSpec.version)
	}
	db.Close()

	// Reopen: the v16 row survives and no migration re-runs.
	db, err = Open(ctx, Config{Path: path})
	if err != nil {
		t.Fatalf("reopen v16 file: %v", err)
	}
	defer db.Close()
	var outcome string
	if err := db.QueryRow(ctx,
		`SELECT outcome FROM browser_port_journal WHERE tenant_id = ?1 AND journal_id = ?2`,
		tenantID, journalID).Scan(&outcome); err != nil {
		t.Fatalf("read journal after reopen: %v", err)
	}
	if outcome != "unknown_outcome" {
		t.Fatalf("journal outcome = %q, want unknown_outcome", outcome)
	}
}
