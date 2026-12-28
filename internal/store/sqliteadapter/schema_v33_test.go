package sqliteadapter

// Tenant schema v33 adds assistant_drafts and the event-kind partial indexes
// (change keel-streaming-pipeline, #680). This test pins the v32 -> v33
// upgrade: an existing file keeps its rows, the draft table arrives with the
// expected columns and kind CHECK, the partial indexes exist, and the
// migration registry stays collision-free.

import (
	"context"
	"testing"
)

func TestTenantSchemaUpgradesFromV32ToV33(t *testing.T) {
	path, tenantID, sessionID := writeTenantAtVersion(t, 32, "v32.db")
	ctx := context.Background()
	db, err := Open(ctx, Config{Path: path, TenantID: tenantID})
	if err != nil {
		t.Fatalf("open v32 file: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v33 upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version || version < 33 {
		t.Fatalf("user_version after upgrade = %d, want %d (>= v33)", version, tenantSpec.version)
	}
	var recorded int64
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM schema_migrations WHERE version = 33`).Scan(&recorded); err != nil || recorded != 1 {
		t.Fatalf("schema_migrations v33 = %d/%v", recorded, err)
	}
	var count int64
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='assistant_drafts'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("assistant_drafts table = %d/%v", count, err)
	}
	want := map[string]string{
		"tenant_id": "TEXT", "session_id": "TEXT", "attempt_id": "TEXT",
		"seq": "INTEGER", "kind": "TEXT", "payload": "TEXT", "created_at": "INTEGER",
	}
	columns := map[string]string{}
	rows, err := db.Query(ctx, `SELECT name, type FROM pragma_table_info('assistant_drafts')`)
	if err != nil {
		t.Fatalf("inspect assistant_drafts: %v", err)
	}
	for rows.Next() {
		var name, typ string
		if err := rows.Scan(&name, &typ); err != nil {
			t.Fatalf("scan column: %v", err)
		}
		columns[name] = typ
	}
	rows.Close()
	for name, typ := range want {
		if got, ok := columns[name]; !ok || got != typ {
			t.Fatalf("assistant_drafts column %s = %q/%v, want %q", name, got, ok, typ)
		}
	}
	for _, index := range []string{
		"assistant_drafts_session",
		"events_user_seq",
		"events_compaction_seq",
		"events_config_rotated_seq",
		"events_skill_loaded_seq",
	} {
		var n int64
		if err := db.QueryRow(ctx,
			`SELECT count(*) FROM sqlite_master WHERE type='index' AND name=?1`, index).Scan(&n); err != nil {
			t.Fatalf("inspect index %s: %v", index, err)
		}
		if n != 1 {
			t.Fatalf("index %s after v33 = %d, want 1", index, n)
		}
	}
	// The v32 session row survived.
	var nextSeq int64
	if err := db.QueryRow(ctx,
		`SELECT next_seq FROM sessions WHERE tenant_id=?1 AND session_id=?2`,
		tenantID, sessionID).Scan(&nextSeq); err != nil {
		t.Fatalf("v32 session lost: %v", err)
	}
	if nextSeq != 2 {
		t.Fatalf("v32 session next_seq = %d, want 2", nextSeq)
	}
	// The kind CHECK is a closed set.
	if _, err := db.Exec(ctx,
		`INSERT INTO assistant_drafts (tenant_id, session_id, attempt_id, seq, kind, payload)
		 VALUES (?1, ?2, 'attempt-1', 1, 'video', 'x')`, tenantID, sessionID); err == nil {
		t.Fatal("an unknown draft kind was accepted")
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO assistant_drafts (tenant_id, session_id, attempt_id, seq, kind, payload)
		 VALUES (?1, ?2, 'attempt-1', 1, 'text', 'hello')`, tenantID, sessionID); err != nil {
		t.Fatalf("insert draft chunk: %v", err)
	}
}

// TestStreamingPipelineTablesCarryTheVersionTag keeps the migration registry
// collision-free at the v33 head.
func TestStreamingPipelineTablesCarryTheVersionTag(t *testing.T) {
	seen := map[int64]string{}
	for _, m := range tenantSpec.migrations {
		if prev, ok := seen[m.version]; ok {
			t.Fatalf("migration version %d claimed twice (%s, %s)", m.version, prev, migrationChecksum(m))
		}
		seen[m.version] = migrationChecksum(m)
	}
	if int64(tenantSpec.version) < 33 {
		t.Fatalf("tenantSpec.version = %d, want at least 33", tenantSpec.version)
	}
	if len(tenantSchemaV33) == 0 {
		t.Fatal("tenantSchemaV33 is empty")
	}
}
