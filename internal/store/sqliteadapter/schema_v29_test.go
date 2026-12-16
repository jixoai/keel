package sqliteadapter

// Tenant schema v29 adds the task-projection staleness index
// (jixoai/keel#137): a partial index over the six task.* ledger kinds, so the
// repair's ledger-side MAX(seq) probe reads task rows only instead of walking
// the session's transcript. This test pins the v28 -> v29 upgrade: an existing
// file keeps its rows and gains the partial index with the same name and
// predicate as PostgreSQL (events_task_seq).

import (
	"context"
	"strings"
	"testing"
)

func TestTenantSchemaUpgradesFromV28ToV29(t *testing.T) {
	path, tenantID, sessionID := writeTenantAtVersion(t, 28, "v28.db")
	ctx := context.Background()
	db, err := Open(ctx, Config{Path: path, TenantID: tenantID})
	if err != nil {
		t.Fatalf("open v28 file: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v29 upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version || version < 29 {
		t.Fatalf("user_version after upgrade = %d, want %d (>= v29)", version, tenantSpec.version)
	}
	// The pre-upgrade session row survived.
	var state string
	if err := db.QueryRow(ctx,
		`SELECT state FROM sessions WHERE tenant_id=?1 AND session_id=?2`,
		tenantID, sessionID).Scan(&state); err != nil {
		t.Fatalf("v28 session lost: %v", err)
	}
	if state != "active" {
		t.Fatalf("v28 session state = %q", state)
	}

	// The partial index exists with the task-kind predicate the store queries
	// filter on, so the MAX probe is an index scan over task rows.
	var sql string
	if err := db.QueryRow(ctx,
		`SELECT sql FROM sqlite_master WHERE type='index' AND name='events_task_seq'`).Scan(&sql); err != nil {
		t.Fatalf("index events_task_seq missing after v29: %v", err)
	}
	for _, kind := range []string{
		"task.created", "task.updated", "task.attached",
		"task.detached", "task.closed", "task.note",
	} {
		if !strings.Contains(sql, "'"+kind+"'") {
			t.Fatalf("index events_task_seq predicate does not carry %s: %s", kind, sql)
		}
	}
	if !strings.Contains(strings.ToUpper(sql), "WHERE") {
		t.Fatalf("index events_task_seq is not partial: %s", sql)
	}
}
