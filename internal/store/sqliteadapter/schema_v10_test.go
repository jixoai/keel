package sqliteadapter

// Tenant schema v10 adds the placement model: groups, session_placement, the
// durable run queue columns (runs.group_id, runs.memory_bytes) with their
// indexes, the per-tenant queue sequence, run_duration_samples and
// trigger_state. This test pins the v9 -> v10 upgrade: an official v9 file
// keeps every row and value, the new runs columns read as the ungrouped
// defaults, the placement tables carry the PostgreSQL-equivalent checks and
// composite tenant/group foreign keys, and a reopen preserves written rows.

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

func TestTenantSchemaUpgradesFromV9ToV10(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v9.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range tenantSpec.migrations[:9] {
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
		tenantID  = "00000000-0000-0000-0000-000000000010"
		sessionID = "00000000-0000-0000-0000-0000000000c0"
	)
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO tenant_meta (id, tenant_id) VALUES (1, '`+tenantID+`')`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO sessions (tenant_id, session_id, next_seq, owner, owner_epoch, lease_until)
		 VALUES ('`+tenantID+`', '`+sessionID+`', 7, 'runtime-v9', 3, 123456789)`); err != nil {
		t.Fatalf("insert v9 session: %v", err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO runs (tenant_id, session_id, status, attempts, cursor_seq, pending_input, read_watermark,
		                   loadout_id, loadout_revision, loadout_generation, loadout_owner_epoch)
		 VALUES ('`+tenantID+`', '`+sessionID+`', 'pending', 2, 9, 1, 6, 'default', 4, 1, 3)`); err != nil {
		t.Fatalf("insert v9 run: %v", err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 9"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, Config{Path: path})
	if err != nil {
		t.Fatalf("open v9 file: %v", err)
	}
	defer db.Close()
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v10 upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version || version < 10 {
		t.Fatalf("user_version after upgrade = %d, want %d (>= v10)", version, tenantSpec.version)
	}
	var ledger int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&ledger); err != nil {
		t.Fatal(err)
	}
	if want := int64(len(tenantSpec.migrations)); ledger != want {
		t.Fatalf("schema_migrations rows = %d, want %d", ledger, want)
	}
	var stored string
	if err := db.QueryRow(ctx,
		`SELECT checksum FROM schema_migrations WHERE version = 10`).Scan(&stored); err != nil {
		t.Fatalf("v10 ledger row: %v", err)
	}
	if want := migrationChecksum(tenantSpec.migrations[9]); stored != want {
		t.Fatalf("v10 checksum = %s, want %s", stored, want)
	}

	// The v9 session and run survive and the new runs columns read as the
	// ungrouped defaults.
	var (
		next         int64
		sessionOwner string
		runStatus    string
		attempts     int64
		cursor       int64
		loadoutID    string
		groupRaw     string
		memoryBytes  int64
	)
	if err := db.QueryRow(ctx,
		`SELECT next_seq, COALESCE(owner, '') FROM sessions
		  WHERE tenant_id = ?1 AND session_id = ?2`, tenantID, sessionID).Scan(&next, &sessionOwner); err != nil {
		t.Fatalf("upgraded session: %v", err)
	}
	if next != 9 || sessionOwner != "runtime-v9" {
		t.Fatalf("session after upgrade = next %d owner %q, want 9/runtime-v9 (migrated task.created and run.canceled allocated seqs)", next, sessionOwner)
	}
	if err := db.QueryRow(ctx,
		`SELECT status, attempt_count, cursor_seq, COALESCE(group_id, ''), memory_bytes
		   FROM runs WHERE tenant_id = ?1 AND session_id = ?2`,
		tenantID, sessionID).Scan(&runStatus, &attempts, &cursor, &groupRaw, &memoryBytes); err != nil {
		t.Fatalf("upgraded run: %v", err)
	}
	if err := db.QueryRow(ctx,
		`SELECT loadout_id FROM run_attempts
		  WHERE tenant_id = ?1 AND status = 'canceled' LIMIT 1`, tenantID).Scan(&loadoutID); err != nil {
		t.Fatalf("migrated attempt loadout: %v", err)
	}
	if runStatus != "canceled" || attempts != 2 || cursor != 9 || loadoutID != "default" {
		t.Fatalf("run after upgrade = status %q attempts %d cursor %d loadout %q, want canceled/2/9/default",
			runStatus, attempts, cursor, loadoutID)
	}
	if groupRaw != "" || memoryBytes != 0 {
		t.Fatalf("ungrouped run after upgrade = group %q memory %d, want empty/0", groupRaw, memoryBytes)
	}

	// The placement tables exist and their checks/FKs behave like the
	// PostgreSQL placement DDL.
	for _, table := range []string{
		"groups", "session_placement", "placement_sequence",
		"run_duration_samples", "trigger_state",
	} {
		var exists bool
		if err := db.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = ?1)`,
			table).Scan(&exists); err != nil {
			t.Fatalf("probe table %s: %v", table, err)
		}
		if !exists {
			t.Fatalf("table %s missing after v10 migrate", table)
		}
	}
	for _, index := range []string{
		"groups_name", "groups_by_status", "session_placement_group",
		"session_placement_lease", "runs_active_group", "runs_active_tenant",
		"runs_queued_fifo", "run_duration_samples_group",
		"run_duration_samples_tenant",
	} {
		var exists bool
		if err := db.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM sqlite_schema WHERE type = 'index' AND name = ?1)`,
			index).Scan(&exists); err != nil {
			t.Fatalf("probe index %s: %v", index, err)
		}
		if !exists {
			t.Fatalf("index %s missing after v10 migrate", index)
		}
	}

	otherTenant := "00000000-0000-0000-0000-000000000011"
	groupA := "00000000-0000-0000-0000-0000000000a1"
	groupB := "00000000-0000-0000-0000-0000000000b1"
	if _, err := db.Exec(ctx,
		`INSERT INTO groups (tenant_id, group_id, name, max_concurrent_runs, memory_limit_bytes)
		 VALUES (?1, ?2, 'pack-default', 2, 1024)`,
		tenantID, groupA); err != nil {
		t.Fatalf("insert groups: %v", err)
	}
	// The tenant guard must reject a row labelled with another tenant even in
	// the schema-upgrade test.
	if _, err := db.Exec(ctx,
		`INSERT INTO groups (tenant_id, group_id, name) VALUES (?1, ?2, 'pack-default')`,
		otherTenant, groupB); err == nil {
		t.Fatal("cross-tenant group insert was accepted")
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO groups (tenant_id, group_id, name) VALUES (?1, ?2, 'pack-default')`,
		tenantID, "00000000-0000-0000-0000-0000000000a2"); err == nil {
		t.Fatal("duplicate (tenant, name) group was accepted")
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO groups (tenant_id, group_id, name, max_concurrent_runs) VALUES (?1, ?2, 'negative', -1)`,
		tenantID, "00000000-0000-0000-0000-0000000000a3"); err == nil {
		t.Fatal("negative group limit was accepted")
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO groups (tenant_id, group_id, name, status) VALUES (?1, ?2, 'unknown', 'paused')`,
		tenantID, "00000000-0000-0000-0000-0000000000a4"); err == nil {
		t.Fatal("unknown group status was accepted")
	}

	if _, err := db.Exec(ctx,
		`INSERT INTO session_placement (tenant_id, session_id, group_id, worker_id, epoch, lease_until)
		 VALUES (?1, ?2, ?3, 'worker-1', 1, 999999999)`,
		tenantID, sessionID, groupA); err != nil {
		t.Fatalf("insert placement: %v", err)
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO session_placement (tenant_id, session_id, group_id, epoch, lease_until)
		 VALUES (?1, ?2, ?3, 0, 999999999)`,
		tenantID, "00000000-0000-0000-0000-0000000000c1", groupA); err == nil {
		t.Fatal("epoch 0 placement was accepted")
	}
	// The composite FK is tenant-consistent: tenant A may not name tenant B's
	// group, even though both ids are valid on their own.
	if _, err := db.Exec(ctx,
		`INSERT INTO session_placement (tenant_id, session_id, group_id, epoch, lease_until)
		 VALUES (?1, ?2, ?3, 1, 999999999)`,
		tenantID, "00000000-0000-0000-0000-0000000000c2", groupB); err == nil {
		t.Fatal("a placement in another tenant's group was accepted")
	}

	var seq int64
	for want := int64(1); want <= 2; want++ {
		if err := db.QueryRow(ctx,
			`INSERT INTO placement_sequence (tenant_id, next_seq) VALUES (?1, 1)
			 ON CONFLICT (tenant_id) DO UPDATE SET next_seq = placement_sequence.next_seq + 1
			 RETURNING next_seq`, tenantID).Scan(&seq); err != nil {
			t.Fatalf("allocate queue sequence: %v", err)
		}
		if seq != want {
			t.Fatalf("queue sequence = %d, want %d", seq, want)
		}
	}

	if _, err := db.Exec(ctx,
		`INSERT INTO run_duration_samples (tenant_id, group_id, duration_ms) VALUES (?1, ?2, 1500)`,
		tenantID, groupA); err != nil {
		t.Fatalf("insert duration sample: %v", err)
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO run_duration_samples (tenant_id, group_id, duration_ms) VALUES (?1, ?2, 0)`,
		tenantID, groupA); err == nil {
		t.Fatal("non-positive duration sample was accepted")
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO run_duration_samples (tenant_id, group_id, duration_ms) VALUES (?1, ?2, 10)`,
		tenantID, groupB); err == nil {
		t.Fatal("a duration sample in another tenant's group was accepted")
	}

	if _, err := db.Exec(ctx,
		`INSERT INTO trigger_state (tenant_id, trigger_id, last_scheduled_at, last_status)
		 VALUES (?1, 'daily', 1735689600000000, 'ok')`, tenantID); err != nil {
		t.Fatalf("insert trigger state: %v", err)
	}
	var lastScheduled int64
	var lastStatus string
	if err := db.QueryRow(ctx,
		`SELECT last_scheduled_at, last_status FROM trigger_state
		  WHERE tenant_id = ?1 AND trigger_id = 'daily'`, tenantID).Scan(&lastScheduled, &lastStatus); err != nil {
		t.Fatalf("read trigger state: %v", err)
	}
	if lastScheduled != 1735689600000000 || lastStatus != "ok" {
		t.Fatalf("trigger state = %d/%q, want 1735689600000000/ok", lastScheduled, lastStatus)
	}

	// The new runs columns are writable, carry the group and estimate, and
	// survive a reopen.
	if _, err := db.Exec(ctx,
		`UPDATE runs SET group_id = ?3, memory_bytes = 4096, queue_seq = ?4
		  WHERE tenant_id = ?1 AND session_id = ?2`, tenantID, sessionID, groupA, seq); err != nil {
		t.Fatalf("write run placement: %v", err)
	}
	db.Close()
	reopened, err := Open(ctx, Config{Path: path})
	if err != nil {
		t.Fatalf("reopen v10 file: %v", err)
	}
	defer reopened.Close()
	var (
		reGroup  sql.NullString
		reMemory int64
		reSeq    sql.NullInt64
	)
	if err := reopened.QueryRow(ctx,
		`SELECT group_id, memory_bytes, queue_seq FROM runs
		  WHERE tenant_id = ?1 AND session_id = ?2`, tenantID, sessionID).
		Scan(&reGroup, &reMemory, &reSeq); err != nil {
		t.Fatalf("read run placement after reopen: %v", err)
	}
	if !reGroup.Valid || reGroup.String != groupA || reMemory != 4096 || !reSeq.Valid || reSeq.Int64 != seq {
		t.Fatalf("run placement after reopen = %v/%d/%v, want %s/4096/%d",
			reGroup, reMemory, reSeq, groupA, seq)
	}
}
