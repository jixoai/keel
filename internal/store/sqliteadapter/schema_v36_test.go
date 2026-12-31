package sqliteadapter

import (
	"context"
	"testing"
)

// TestTenantSchemaUpgradesFromV35ToV36 pins the web_search_requests migration
// (issue #761): an existing v35 file (access_mode, #745) keeps its rows, the
// usage_ledger column arrives with the non-negative CHECK and default 0, and a
// negative value is rejected by SQL.
func TestTenantSchemaUpgradesFromV35ToV36(t *testing.T) {
	path, tenantID, sessionID := writeTenantAtVersion(t, 35, "v35.db")
	ctx := context.Background()
	db, err := Open(ctx, Config{Path: path, TenantID: tenantID})
	if err != nil {
		t.Fatalf("open v35 file: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v36 upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version || version < 36 {
		t.Fatalf("user_version after upgrade = %d, want %d (>= v36)", version, tenantSpec.version)
	}
	var recorded int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM schema_migrations WHERE version = 36`).Scan(&recorded); err != nil || recorded != 1 {
		t.Fatalf("schema_migrations v36 = %d/%v", recorded, err)
	}
	// The v35 access_mode column and its default survive the v36 migration.
	var mode string
	if err := db.QueryRow(ctx,
		`SELECT access_mode FROM sessions WHERE tenant_id=?1 AND session_id=?2`,
		tenantID, sessionID).Scan(&mode); err != nil {
		t.Fatalf("read upgraded session access_mode: %v", err)
	}
	if mode != "ask" {
		t.Fatalf("existing session access_mode = %q, want ask", mode)
	}
	columns := map[string]string{}
	rows, err := db.Query(ctx, `SELECT name, type FROM pragma_table_info('usage_ledger')`)
	if err != nil {
		t.Fatalf("inspect usage_ledger: %v", err)
	}
	for rows.Next() {
		var name, typ string
		if err := rows.Scan(&name, &typ); err != nil {
			t.Fatal(err)
		}
		columns[name] = typ
	}
	rows.Close()
	if columns["web_search_requests"] != "INTEGER" {
		t.Fatalf("usage_ledger web_search_requests column = %q/%v, want INTEGER", columns["web_search_requests"], columns["web_search_requests"] != "")
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO usage_ledger (tenant_id, session_id, request_id, seq, provider, model, input_tokens, web_search_requests)
		 VALUES (?1, ?2, 'req-web', 1, 'anthropic', 'claude-sonnet-4-5', 10, 2)`, tenantID, sessionID); err != nil {
		t.Fatalf("insert web search usage row: %v", err)
	}
	var stored int64
	if err := db.QueryRow(ctx,
		`SELECT web_search_requests FROM usage_ledger WHERE tenant_id=?1 AND session_id=?2 AND request_id='req-web'`,
		tenantID, sessionID).Scan(&stored); err != nil || stored != 2 {
		t.Fatalf("web_search_requests = %d/%v, want 2", stored, err)
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO usage_ledger (tenant_id, session_id, request_id, seq, web_search_requests)
		 VALUES (?1, ?2, 'req-neg', 1, -1)`, tenantID, sessionID); err == nil {
		t.Fatal("negative web_search_requests accepted by SQL")
	}
}
