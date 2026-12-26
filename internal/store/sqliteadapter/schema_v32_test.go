package sqliteadapter

// Tenant schema v32 adds permission_policies (change keel-bash-host-exec, #621):
// a v31 file upgrades in place, existing session rows survive, the table, its
// unique subject+kind index and the check constraints arrive, and the tenant
// guard covers rows written through the adapter.

import (
	"context"
	"database/sql"
	"testing"
)

func TestTenantSchemaUpgradesFromV31ToV32(t *testing.T) {
	path, tenantID, sessionID := writeTenantAtVersion(t, 31, "v31.db")
	ctx := context.Background()
	db, err := Open(ctx, Config{Path: path, TenantID: tenantID})
	if err != nil {
		t.Fatalf("open v31 file: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v32 upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version || version < 32 {
		t.Fatalf("user_version after upgrade = %d, want %d (>= v32)", version, tenantSpec.version)
	}
	if int64(tenantSpec.version) < 32 {
		t.Fatalf("tenantSpec.version = %d, want at least 32", tenantSpec.version)
	}
	// The migration ledger recorded v32.
	var recorded int64
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM schema_migrations WHERE version = 32`).Scan(&recorded); err != nil || recorded != 1 {
		t.Fatalf("schema_migrations v32 = %d/%v", recorded, err)
	}
	// The pre-upgrade session row survived.
	var nextSeq int64
	if err := db.QueryRow(ctx,
		`SELECT next_seq FROM sessions WHERE tenant_id=?1 AND session_id=?2`,
		tenantID, sessionID).Scan(&nextSeq); err != nil {
		t.Fatalf("read upgraded session: %v", err)
	}
	if nextSeq != 2 {
		t.Fatalf("upgraded session next_seq = %d, want 2", nextSeq)
	}
	// Table, unique index and check constraints are present.
	for _, probe := range []string{
		`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='permission_policies'`,
		`SELECT count(*) FROM sqlite_master WHERE type='index' AND name='permission_policies_subject_unique'`,
	} {
		var count int64
		if err := db.QueryRow(ctx, probe).Scan(&count); err != nil || count != 1 {
			t.Fatalf("schema probe %q = %d/%v", probe, count, err)
		}
	}
	for _, column := range []string{
		"tenant_id", "policy_id", "subject_kind", "subject_id", "kind",
		"policy", "revision", "created_by", "updated_by", "updated_reason",
		"created_at", "updated_at",
	} {
		var present int64
		if err := db.QueryRow(ctx,
			`SELECT count(*) FROM pragma_table_info('permission_policies') WHERE name = ?1`, column).
			Scan(&present); err != nil || present != 1 {
			t.Fatalf("permission_policies.%s = %d/%v", column, present, err)
		}
	}
	// CHECK constraints refuse an unknown subject kind / kind directly in SQL.
	if _, err := db.Exec(ctx,
		`INSERT INTO permission_policies (tenant_id, policy_id, subject_kind, subject_id, kind, policy, revision, created_by, updated_by)
		 VALUES (?1, 'pp1', 'global', 'x', 'shell.host_exec', '{}', 1, 'u1', 'u1')`, tenantID); err == nil {
		t.Fatal("unknown subject_kind row accepted by SQL")
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO permission_policies (tenant_id, policy_id, subject_kind, subject_id, kind, policy, revision, created_by, updated_by)
		 VALUES (?1, 'pp1', 'tenant', ?2, 'shell.other', '{}', 1, 'u1', 'u1')`, tenantID, tenantID); err == nil {
		t.Fatal("unknown policy kind row accepted by SQL")
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO permission_policies (tenant_id, policy_id, subject_kind, subject_id, kind, policy, revision, created_by, updated_by)
		 VALUES (?1, 'pp1', 'tenant', ?2, 'shell.host_exec', '{}', 0, 'u1', 'u1')`, tenantID, tenantID); err == nil {
		t.Fatal("revision 0 row accepted by SQL")
	}
	// A valid row inserts and the unique subject+kind index refuses a second one.
	if _, err := db.Exec(ctx,
		`INSERT INTO permission_policies (tenant_id, policy_id, subject_kind, subject_id, kind, policy, revision, created_by, updated_by)
		 VALUES (?1, 'pp1', 'tenant', ?2, 'shell.host_exec', '{}', 1, ?3, ?3)`,
		tenantID, tenantID, tenantID); err != nil {
		t.Fatalf("valid policy row refused: %v", err)
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO permission_policies (tenant_id, policy_id, subject_kind, subject_id, kind, policy, revision, created_by, updated_by)
		 VALUES (?1, 'pp2', 'tenant', ?2, 'shell.host_exec', '{}', 1, ?3, ?3)`,
		tenantID, tenantID, tenantID); err == nil {
		t.Fatal("duplicate subject+kind row accepted by the unique index")
	}
}

func TestTenantReadinessRequiresPermissionPolicies(t *testing.T) {
	path, tenantID, _ := writeTenantAtVersion(t, 32, "v32-ready.db")
	ctx := context.Background()
	db, err := Open(ctx, Config{Path: path, TenantID: tenantID})
	if err != nil {
		t.Fatalf("open v32 file: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("complete v32 file not ready: %v", err)
	}
	isMissing := false
	for _, table := range tenantSpec.requiredTables {
		if table == "permission_policies" {
			isMissing = true
			break
		}
	}
	if !isMissing {
		t.Fatal("permission_policies is missing from tenantSpec.requiredTables")
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, "DROP TABLE permission_policies"); err != nil {
		raw.Close()
		t.Fatalf("drop permission_policies: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	report := db.ProbeReady(ctx)
	if report.State == ReadyOK {
		t.Fatal("tenant file missing permission_policies reported ready")
	}
}
