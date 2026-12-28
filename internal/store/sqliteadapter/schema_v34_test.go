package sqliteadapter

import (
	"context"
	"database/sql"
	"testing"
)

// TestTenantSchemaUpgradesFromV33ToV34 pins the provider token usage ledger
// migration on top of main's v33 (assistant_drafts, #680): an existing v33
// file keeps its rows and draft table, usage_ledger arrives with the expected
// columns/checks, and the registry stays collision-free.
func TestTenantSchemaUpgradesFromV33ToV34(t *testing.T) {
	path, tenantID, sessionID := writeTenantAtVersion(t, 33, "v33.db")
	ctx := context.Background()
	db, err := Open(ctx, Config{Path: path, TenantID: tenantID})
	if err != nil {
		t.Fatalf("open v33 file: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v34 upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version || version < 34 {
		t.Fatalf("user_version after upgrade = %d, want %d (>= v34)", version, tenantSpec.version)
	}
	var recorded int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM schema_migrations WHERE version = 34`).Scan(&recorded); err != nil || recorded != 1 {
		t.Fatalf("schema_migrations v34 = %d/%v", recorded, err)
	}
	for _, probe := range []string{
		`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='usage_ledger'`,
		`SELECT count(*) FROM sqlite_master WHERE type='index' AND name='usage_ledger_by_model'`,
		`SELECT count(*) FROM sqlite_master WHERE type='index' AND name='usage_ledger_by_session'`,
		`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='assistant_drafts'`,
	} {
		var count int64
		if err := db.QueryRow(ctx, probe).Scan(&count); err != nil || count != 1 {
			t.Fatalf("schema probe %q = %d/%v", probe, count, err)
		}
	}
	var nextSeq int64
	if err := db.QueryRow(ctx,
		`SELECT next_seq FROM sessions WHERE tenant_id=?1 AND session_id=?2`,
		tenantID, sessionID).Scan(&nextSeq); err != nil {
		t.Fatalf("read upgraded session: %v", err)
	}
	if nextSeq != 2 {
		t.Fatalf("upgraded session next_seq = %d, want 2", nextSeq)
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO usage_ledger (tenant_id, session_id, request_id, seq, provider, model, input_tokens)
		 VALUES (?1, ?2, 'req-1', 1, 'openai', 'gpt-5', 10)`, tenantID, sessionID); err != nil {
		t.Fatalf("insert usage row: %v", err)
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO usage_ledger (tenant_id, session_id, request_id, seq, status, input_tokens)
		 VALUES (?1, ?2, 'req-bad', 1, 'bogus', 10)`, tenantID, sessionID); err == nil {
		t.Fatal("unknown status accepted by SQL")
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO usage_ledger (tenant_id, session_id, request_id, seq, input_tokens)
		 VALUES (?1, ?2, 'req-neg', 1, -1)`, tenantID, sessionID); err == nil {
		t.Fatal("negative token accepted by SQL")
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO usage_ledger (tenant_id, session_id, request_id, seq) VALUES (?1, ?2, 'req-1', 2)`,
		tenantID, sessionID); err == nil {
		t.Fatal("duplicate (tenant, session, request_id) accepted")
	}
}

func TestTenantReadinessRequiresUsageLedger(t *testing.T) {
	path, tenantID, _ := writeTenantAtVersion(t, 34, "v34-ready.db")
	ctx := context.Background()
	db, err := Open(ctx, Config{Path: path, TenantID: tenantID})
	if err != nil {
		t.Fatalf("open v34 file: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("complete v34 file not ready: %v", err)
	}
	found := false
	for _, table := range tenantSpec.requiredTables {
		if table == "usage_ledger" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("usage_ledger is missing from tenantSpec.requiredTables")
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, "DROP TABLE usage_ledger"); err != nil {
		raw.Close()
		t.Fatalf("drop usage_ledger: %v", err)
	}
	raw.Close()
	if report := db.ProbeReady(ctx); report.State == ReadyOK {
		t.Fatal("tenant file missing usage_ledger reported ready")
	}
}
