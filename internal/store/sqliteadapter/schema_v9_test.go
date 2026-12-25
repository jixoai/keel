package sqliteadapter

// Tenant schema v9 adds the kernel's run-loadout pin
// (runs.loadout_id / loadout_revision / loadout_generation /
// loadout_owner_epoch). This test pins the v8 -> v9 upgrade: an official v8
// file keeps its session, run, cursor and read-watermark values, the new
// columns read as the unpinned defaults, and the migration ledger records v9.

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

func TestTenantSchemaUpgradesFromV8ToV9(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v8.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", tenantSpec.applicationID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range tenantSpec.migrations[:8] {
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
	const tenant = "00000000-0000-0000-0000-000000000009"
	const session = "00000000-0000-0000-0000-0000000000b9"
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO tenant_meta (id, tenant_id) VALUES (1, '`+tenant+`')`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO sessions (tenant_id, session_id, next_seq, owner, owner_epoch, lease_until)
		 VALUES ('`+tenant+`', '`+session+`', 11, 'runtime-v8', 5, 123456789)`); err != nil {
		t.Fatalf("insert v8 session: %v", err)
	}
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO runs (tenant_id, session_id, status, attempts, cursor_seq, owner, owner_epoch,
		                   lease_until, pending_input, read_watermark)
		 VALUES ('`+tenant+`', '`+session+`', 'running', 4, 21, 'runtime-v8', 5, 123456789, 1, 17)`); err != nil {
		t.Fatalf("insert v8 run: %v", err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 8"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(ctx, Config{Path: path})
	if err != nil {
		t.Fatalf("open v8 file: %v", err)
	}
	defer db.Close()
	if err := db.CheckReady(ctx); err != nil {
		t.Fatalf("ready after v9 upgrade: %v", err)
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
		`SELECT checksum FROM schema_migrations WHERE version = 9`).Scan(&stored); err != nil {
		t.Fatalf("v9 ledger row: %v", err)
	}
	if want := migrationChecksum(tenantSpec.migrations[8]); stored != want {
		t.Fatalf("v9 checksum = %s, want %s", stored, want)
	}

	// The v8 session and run survive as a migrated lifecycle Run (in-flight
	// legacy rows become terminal canceled); the v9 loadout columns now live on
	// the migrated run_attempts row and read as the unpinned defaults.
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
		runLease      int64
		pendingInput  int64
		readWatermark int64
		loadoutID     string
		revision      int64
		generation    int64
	)
	if err := db.QueryRow(ctx,
		`SELECT next_seq, COALESCE(owner, ''), owner_epoch, lease_until
		 FROM sessions WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant, session).Scan(&next, &sessionOwner, &sessionEpoch, &sessionLease); err != nil {
		t.Fatalf("upgraded session: %v", err)
	}
	if next != 13 || sessionOwner != "runtime-v8" || sessionEpoch != 5 || sessionLease != 123456789 {
		t.Fatalf("session after upgrade = next %d owner %q epoch %d lease %d, want next 13",
			next, sessionOwner, sessionEpoch, sessionLease)
	}
	if err := db.QueryRow(ctx,
		`SELECT status, attempt_count, cursor_seq, pending_input, read_watermark
		 FROM runs WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant, session).Scan(&runStatus, &attempts, &cursor, &pendingInput, &readWatermark); err != nil {
		t.Fatalf("upgraded run: %v", err)
	}
	if err := db.QueryRow(ctx,
		`SELECT owner, lease_epoch, COALESCE(lease_until, 0),
		        loadout_id, loadout_revision, loadout_generation
		 FROM run_attempts
		 WHERE tenant_id = ?1 AND status = 'canceled' LIMIT 1`,
		tenant).Scan(&runOwner, &runEpoch, &runLease, &loadoutID, &revision, &generation); err != nil {
		t.Fatalf("migrated attempt: %v", err)
	}
	if runStatus != "canceled" || attempts != 4 || cursor != 21 || runOwner != "migration" ||
		runEpoch != 1 || runLease != 0 || pendingInput != 1 || readWatermark != 17 {
		t.Fatalf("run after upgrade = status %q attempts %d cursor %d owner %q epoch %d lease %d pending %d watermark %d",
			runStatus, attempts, cursor, runOwner, runEpoch, runLease, pendingInput, readWatermark)
	}
	if loadoutID != "" || revision != 0 || generation != 0 {
		t.Fatalf("unpinned loadout defaults = %q/%d/%d, want ''/0/0",
			loadoutID, revision, generation)
	}

	// The loadout columns are writable and survive a reopen (the claim/pin/settle path).
	execTenantScoped(t, db, tenant,
		`UPDATE run_attempts SET loadout_id = 'default', loadout_revision = 3,
		                 loadout_generation = 2
		 WHERE tenant_id = ?1 AND status = 'canceled'`,
		tenant)
	db.Close()
	reopened, err := Open(ctx, Config{Path: path})
	if err != nil {
		t.Fatalf("reopen v9 file: %v", err)
	}
	defer reopened.Close()
	if err := reopened.QueryRow(ctx,
		`SELECT loadout_id, loadout_revision, loadout_generation
		 FROM run_attempts WHERE tenant_id = ?1 AND status = 'canceled' LIMIT 1`,
		tenant).Scan(&loadoutID, &revision, &generation); err != nil {
		t.Fatalf("read loadout after reopen: %v", err)
	}
	if loadoutID != "default" || revision != 3 || generation != 2 {
		t.Fatalf("loadout after reopen = %q/%d/%d, want default/3/2",
			loadoutID, revision, generation)
	}
}
