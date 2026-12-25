package sqliteadapter

// Tenant schema v8 adds the kernel lease's proven read point
// (runs.read_watermark). This test pins the v7 -> v8 upgrade: an official v7
// file keeps its session and run rows (including attempts/cursor/lease marks),
// the new column reads as the zero default, and the migration ledger records
// v8.

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

func TestTenantSchemaUpgradesFromV7ToV8(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v7.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range tenantSpec.migrations[:7] {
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
	const tenant = "00000000-0000-0000-0000-000000000008"
	const session = "00000000-0000-0000-0000-0000000000b8"
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO tenant_meta (id, tenant_id) VALUES (1, '`+tenant+`')`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO sessions (tenant_id, session_id, next_seq, owner, owner_epoch, lease_until)
		 VALUES ('`+tenant+`', '`+session+`', 9, 'runtime-v7', 4, 123456789)`); err != nil {
		t.Fatalf("insert v7 session: %v", err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO runs (tenant_id, session_id, status, attempts, cursor_seq, owner, owner_epoch, lease_until, pending_input)
		 VALUES ('`+tenant+`', '`+session+`', 'running', 3, 12, 'runtime-v7', 4, 123456789, 1)`); err != nil {
		t.Fatalf("insert v7 run: %v", err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 7"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, Config{Path: path})
	if err != nil {
		t.Fatalf("open v7 file: %v", err)
	}
	defer db.Close()
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v8 upgrade: %v", err)
	}
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != tenantSpec.version {
		t.Fatalf("user_version after upgrade = %d, want %d", version, tenantSpec.version)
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
		`SELECT checksum FROM schema_migrations WHERE version = 8`).Scan(&stored); err != nil {
		t.Fatalf("v8 ledger row: %v", err)
	}
	if want := migrationChecksum(tenantSpec.migrations[7]); stored != want {
		t.Fatalf("v8 checksum = %s, want %s", stored, want)
	}

	// The v7 session and run survive with every earlier field intact; the new
	// read point reads as zero.
	var (
		next          int64
		sessionOwner  string
		sessionEpoch  int64
		sessionLease  int64
		runStatus     string
		attempts      int64
		cursor        int64
		runOwner      string
		runEpoch      int64
		pendingInput  int64
		readWatermark int64
	)
	if err := db.QueryRow(ctx,
		`SELECT next_seq, COALESCE(owner, ''), owner_epoch, lease_until
		 FROM sessions WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant, session).Scan(&next, &sessionOwner, &sessionEpoch, &sessionLease); err != nil {
		t.Fatalf("upgraded session: %v", err)
	}
	if next != 11 || sessionOwner != "runtime-v7" || sessionEpoch != 4 || sessionLease != 123456789 {
		t.Fatalf("session after upgrade = next %d owner %q epoch %d lease %d, want next 11",
			next, sessionOwner, sessionEpoch, sessionLease)
	}
	if err := db.QueryRow(ctx,
		`SELECT status, attempt_count, cursor_seq, pending_input, read_watermark
		 FROM runs WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant, session).Scan(&runStatus, &attempts, &cursor, &pendingInput, &readWatermark); err != nil {
		t.Fatalf("upgraded run: %v", err)
	}
	if err := db.QueryRow(ctx,
		`SELECT owner, lease_epoch FROM run_attempts
		  WHERE tenant_id = ?1 AND status = 'canceled' LIMIT 1`,
		tenant).Scan(&runOwner, &runEpoch); err != nil {
		t.Fatalf("migrated attempt: %v", err)
	}
	if runStatus != "canceled" || attempts != 3 || cursor != 12 || runOwner != "migration" ||
		runEpoch != 1 || pendingInput != 1 || readWatermark != 0 {
		t.Fatalf("run after upgrade = status %q attempts %d cursor %d owner %q epoch %d pending %d watermark %d",
			runStatus, attempts, cursor, runOwner, runEpoch, pendingInput, readWatermark)
	}

	// The column is writable and survives a reopen (the finish path's write).
	execTenantScoped(t, db, tenant,
		`UPDATE runs SET read_watermark = 7 WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant, session)
	db.Close()
	reopened, err := Open(ctx, Config{Path: path})
	if err != nil {
		t.Fatalf("reopen v8 file: %v", err)
	}
	defer reopened.Close()
	if err := reopened.QueryRow(ctx,
		`SELECT read_watermark FROM runs WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant, session).Scan(&readWatermark); err != nil {
		t.Fatalf("read watermark after reopen: %v", err)
	}
	if readWatermark != 7 {
		t.Fatalf("read watermark after reopen = %d, want 7", readWatermark)
	}
}
