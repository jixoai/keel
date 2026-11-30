package sqliteadapter

// Database-enforced tenant guard tests. They pin:
//
//   - an unscoped write to a tenant table aborts (missing scope fails closed);
//   - a transaction scoped to tenant A cannot INSERT/UPDATE/DELETE tenant B's
//     row, and tenant B's row is unchanged;
//   - the correct tenant succeeds;
//   - UPDATE checks OLD too, so a row cannot be moved between tenants;
//   - a reused pooled connection gets a fresh scope and commits with none;
//   - triggers are installed at open and cover a table added after the first
//     open (the "future placement/identity table" case), idempotently;
//   - the control schema is outside the guard;
//   - trigger overhead stays sane.

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	guardTenantA = "11111111-1111-1111-1111-111111111111"
	guardTenantB = "22222222-2222-2222-2222-222222222222"
)

func openGuardedTenant(t *testing.T, path string) *DB {
	t.Helper()
	db, err := Open(context.Background(), Config{
		Path:   path,
		Schema: TenantSchema,
		// The store always names the tenant; adapter tests do too so the
		// migration backfill scope is exercised.
		TenantID: guardTenantA,
	})
	if err != nil {
		t.Fatalf("open guarded tenant %s: %v", path, err)
	}
	return db
}

func countGuardTriggers(t *testing.T, db *DB, table string) int64 {
	t.Helper()
	var n int64
	if err := db.QueryRow(context.Background(),
		`SELECT count(*) FROM sqlite_schema WHERE type = 'trigger' AND tbl_name = ? AND name LIKE 'keel_guard_%'`,
		table).Scan(&n); err != nil {
		t.Fatalf("count guard triggers on %s: %v", table, err)
	}
	return n
}

func requireMismatch(t *testing.T, what string, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s succeeded, want a tenant scope mismatch", what)
	}
	if !strings.Contains(err.Error(), tenantScopeMismatch) {
		t.Fatalf("%s = %v, want %q", what, err, tenantScopeMismatch)
	}
}

// TestBeginTenantRequiresTenantID pins the fail-closed adapter entry point: an
// empty tenant cannot scope a transaction, and the failed begin leaves no open
// transaction behind.
func TestBeginTenantRequiresTenantID(t *testing.T) {
	ctx := context.Background()
	db := openGuardedTenant(t, filepath.Join(t.TempDir(), "guard-empty-tenant.db"))
	defer db.Close()
	if _, err := db.BeginTenant(ctx, "   "); !errors.Is(err, ErrTenantScopeRequired) {
		t.Fatalf("BeginTenant with an empty tenant = %v, want ErrTenantScopeRequired", err)
	}
	// The pool still works after the rejected begin.
	tx, err := db.BeginTenant(ctx, guardTenantA)
	if err != nil {
		t.Fatalf("begin after rejected scope: %v", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatalf("rollback: %v", err)
	}
}

// TestTenantGuardRejectsCrossTenantWrites is the core enforcement test: the
// trigger compares the row tenant with the transaction scope, not with the
// callback's intent.
func TestTenantGuardRejectsCrossTenantWrites(t *testing.T) {
	ctx := context.Background()
	db := openGuardedTenant(t, filepath.Join(t.TempDir(), "guard-cross.db"))
	defer db.Close()

	const sessionA = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	const sessionB = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"

	// Missing scope: a bare Exec has no transaction scope row, so even the
	// correct tenant aborts. This proves absent scope is not permission.
	_, err := db.Exec(ctx,
		`INSERT INTO sessions (tenant_id, session_id) VALUES (?, ?)`, guardTenantA, sessionA)
	requireMismatch(t, "unscoped insert", err)
	var count int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM sessions`).Scan(&count); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if count != 0 {
		t.Fatalf("unscoped insert left %d row(s), want 0", count)
	}

	// Correct tenant succeeds inside a scoped transaction.
	tx, err := db.BeginTenant(ctx, guardTenantA)
	if err != nil {
		t.Fatalf("begin tenant A: %v", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO sessions (tenant_id, session_id) VALUES (?, ?)`, guardTenantA, sessionA); err != nil {
		t.Fatalf("scoped insert for tenant A: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit tenant A insert: %v", err)
	}

	// Cross-tenant INSERT: scope A, row B.
	tx, err = db.BeginTenant(ctx, guardTenantA)
	if err != nil {
		t.Fatalf("begin tenant A: %v", err)
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO sessions (tenant_id, session_id) VALUES (?, ?)`, guardTenantB, sessionB)
	requireMismatch(t, "cross-tenant insert", err)
	if err := tx.Rollback(ctx); err != nil {
		t.Fatalf("rollback cross insert: %v", err)
	}

	// Seed a B row through a B-scoped transaction. The file guard allows it
	// because the scope says B; the store never does this (its pool pins the
	// file identity), but the trigger test needs a foreign row to attack.
	tx, err = db.BeginTenant(ctx, guardTenantB)
	if err != nil {
		t.Fatalf("begin tenant B: %v", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO sessions (tenant_id, session_id) VALUES (?, ?)`, guardTenantB, sessionB); err != nil {
		t.Fatalf("seed tenant B row: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit tenant B row: %v", err)
	}

	// Cross-tenant UPDATE and DELETE under scope A.
	tx, err = db.BeginTenant(ctx, guardTenantA)
	if err != nil {
		t.Fatalf("begin tenant A: %v", err)
	}
	_, err = tx.Exec(ctx,
		`UPDATE sessions SET state = 'hijacked' WHERE tenant_id = ? AND session_id = ?`,
		guardTenantB, sessionB)
	requireMismatch(t, "cross-tenant update", err)
	// Moving a foreign row into the scope tenant is still a cross-tenant
	// update: NEW matches the scope but OLD does not.
	_, err = tx.Exec(ctx,
		`UPDATE sessions SET tenant_id = ? WHERE tenant_id = ? AND session_id = ?`,
		guardTenantA, guardTenantB, sessionB)
	requireMismatch(t, "cross-tenant tenant_id rewrite", err)
	_, err = tx.Exec(ctx,
		`DELETE FROM sessions WHERE tenant_id = ? AND session_id = ?`, guardTenantB, sessionB)
	requireMismatch(t, "cross-tenant delete", err)
	if err := tx.Rollback(ctx); err != nil {
		t.Fatalf("rollback cross update/delete: %v", err)
	}

	// B's row is unchanged.
	var state string
	if err := db.QueryRow(ctx,
		`SELECT state FROM sessions WHERE tenant_id = ? AND session_id = ?`,
		guardTenantB, sessionB).Scan(&state); err != nil {
		t.Fatalf("read tenant B row: %v", err)
	}
	if state != "active" {
		t.Fatalf("tenant B row state = %q, want active", state)
	}

	// The correct tenant can still update and delete its own row.
	tx, err = db.BeginTenant(ctx, guardTenantA)
	if err != nil {
		t.Fatalf("begin tenant A: %v", err)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE sessions SET state = 'archived' WHERE tenant_id = ? AND session_id = ?`,
		guardTenantA, sessionA); err != nil {
		t.Fatalf("own update: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit own update: %v", err)
	}
	tx, err = db.BeginTenant(ctx, guardTenantA)
	if err != nil {
		t.Fatalf("begin tenant A: %v", err)
	}
	if _, err := tx.Exec(ctx,
		`DELETE FROM sessions WHERE tenant_id = ? AND session_id = ?`, guardTenantA, sessionA); err != nil {
		t.Fatalf("own delete: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit own delete: %v", err)
	}
}

// TestTenantScopeIsPerTransactionOnReusedConnection pins the pooled-connection
// requirement: MaxOpenConns=1 forces the second transaction onto the same
// physical connection, and it must still observe only its own scope. Commit
// leaves no scope behind.
func TestTenantScopeIsPerTransactionOnReusedConnection(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "guard-reuse.db")
	db, err := Open(ctx, Config{
		Path:         path,
		Schema:       TenantSchema,
		TenantID:     guardTenantA,
		MaxOpenConns: 1,
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	const sessionA = "cccccccc-cccc-cccc-cccc-cccccccccccc"
	const sessionB = "dddddddd-dddd-dddd-dddd-dddddddddddd"

	tx, err := db.BeginTenant(ctx, guardTenantA)
	if err != nil {
		t.Fatalf("begin tenant A: %v", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO sessions (tenant_id, session_id) VALUES (?, ?)`, guardTenantA, sessionA); err != nil {
		t.Fatalf("tenant A insert: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit tenant A: %v", err)
	}

	// The committed file carries no scope, so an unscoped write fails closed.
	var scopeRows int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM keel_scope`).Scan(&scopeRows); err != nil {
		t.Fatalf("read scope after commit: %v", err)
	}
	if scopeRows != 0 {
		t.Fatalf("scope rows after commit = %d, want 0", scopeRows)
	}

	// Same connection, new transaction, different tenant.
	tx, err = db.BeginTenant(ctx, guardTenantB)
	if err != nil {
		t.Fatalf("begin tenant B: %v", err)
	}
	var scope string
	if err := tx.QueryRow(ctx, `SELECT tenant_id FROM keel_scope LIMIT 1`).Scan(&scope); err != nil {
		t.Fatalf("read fresh scope: %v", err)
	}
	if scope != guardTenantB {
		t.Fatalf("fresh scope = %q, want %q", scope, guardTenantB)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO sessions (tenant_id, session_id) VALUES (?, ?)`, guardTenantB, sessionB); err != nil {
		t.Fatalf("tenant B insert after reuse: %v", err)
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO sessions (tenant_id, session_id) VALUES (?, ?)`, guardTenantA, "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee")
	requireMismatch(t, "tenant A insert in tenant B transaction", err)
	if err := tx.Rollback(ctx); err != nil {
		t.Fatalf("rollback tenant B: %v", err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM keel_scope`).Scan(&scopeRows); err != nil {
		t.Fatalf("read scope after rollback: %v", err)
	}
	if scopeRows != 0 {
		t.Fatalf("scope rows after rollback = %d, want 0", scopeRows)
	}
}

// TestTenantGuardCoversTablesAddedAfterOpen simulates a later migration that
// adds a tenant-owned table: the table is created after the first open, and the
// next open must install its triggers (no versioned guard migration exists).
func TestTenantGuardCoversTablesAddedAfterOpen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "guard-dynamic.db")
	db := openGuardedTenant(t, path)
	if got := countGuardTriggers(t, db, "sessions"); got != 3 {
		t.Fatalf("sessions guard triggers = %d, want 3", got)
	}
	// A table that did not exist when the guard first ran (the placement /
	// identity future-table shape).
	if _, err := db.Exec(ctx,
		`CREATE TABLE placement_targets (
			tenant_id TEXT NOT NULL,
			target_id TEXT NOT NULL,
			PRIMARY KEY (tenant_id, target_id)
		)`); err != nil {
		t.Fatalf("create future table: %v", err)
	}
	db.Close()

	reopened := openGuardedTenant(t, path)
	defer reopened.Close()
	if got := countGuardTriggers(t, reopened, "placement_targets"); got != 3 {
		t.Fatalf("placement_targets guard triggers after reopen = %d, want 3", got)
	}
	if got := countGuardTriggers(t, reopened, "sessions"); got != 3 {
		t.Fatalf("sessions guard triggers after reopen = %d, want 3 (idempotent)", got)
	}

	tx, err := reopened.BeginTenant(ctx, guardTenantA)
	if err != nil {
		t.Fatalf("begin tenant A: %v", err)
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO placement_targets (tenant_id, target_id) VALUES (?, ?)`, guardTenantB, "target-b")
	requireMismatch(t, "future table cross insert", err)
	if err := tx.Rollback(ctx); err != nil {
		t.Fatalf("rollback future table cross insert: %v", err)
	}
	tx, err = reopened.BeginTenant(ctx, guardTenantA)
	if err != nil {
		t.Fatalf("begin tenant A: %v", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO placement_targets (tenant_id, target_id) VALUES (?, ?)`, guardTenantA, "target-a"); err != nil {
		t.Fatalf("future table own insert: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit future table insert: %v", err)
	}
}

// withExtraTenantMigration temporarily appends one migration to the tenant
// spec and restores the package spec when the returned function runs. Adapter
// tests do not run in parallel, so this models "a later placement/identity
// migration" without changing binary schema state permanently.
func withExtraTenantMigration(t *testing.T, statements ...string) func() {
	t.Helper()
	original := tenantSpec
	version := original.version + 1
	migrations := append([]migration(nil), original.migrations...)
	migrations = append(migrations, migration{version: version, statements: statements})
	tenantSpec.version = version
	tenantSpec.migrations = migrations
	return func() { tenantSpec = original }
}

// TestTenantGuardMigrationBackfillUsesScope is the v9->v10 upgrade scenario:
// triggers exist on the old tables, the new migration backfills a guarded table
// with the tenant's scope, and the table added by the same migration is
// guarded by the time Open returns.
func TestTenantGuardMigrationBackfillUsesScope(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "guard-migration.db")
	// A v9 file with the guard already installed, like an existing tenant.
	first := openGuardedTenant(t, path)
	first.Close()

	restore := withExtraTenantMigration(t,
		`CREATE TABLE future_guarded (
			tenant_id TEXT NOT NULL,
			item_id   TEXT NOT NULL,
			PRIMARY KEY (tenant_id, item_id)
		)`,
		// Backfill into an already-guarded table: this only succeeds because
		// Migrate sets the scope before migration DML.
		`INSERT INTO plugin_state (tenant_id, plugin_id, key, value)
		 VALUES ('`+guardTenantA+`', 'migration', 'backfilled', 'yes')`,
		// The table this migration adds is not guarded yet; its own backfill
		// runs pre-trigger by design (triggers are installed after migrations).
		`INSERT INTO future_guarded (tenant_id, item_id) VALUES ('`+guardTenantA+`', 'from-migration')`,
	)
	defer restore()

	db := openGuardedTenant(t, path)
	defer db.Close()
	var version int64
	if err := db.QueryRow(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatalf("read user_version: %v", err)
	}
	if version != tenantSpec.version {
		t.Fatalf("user_version = %d, want %d", version, tenantSpec.version)
	}
	var value string
	if err := db.QueryRow(ctx,
		`SELECT value FROM plugin_state WHERE tenant_id = ? AND plugin_id = 'migration' AND key = 'backfilled'`,
		guardTenantA).Scan(&value); err != nil {
		t.Fatalf("read migration backfill: %v", err)
	}
	if value != "yes" {
		t.Fatalf("migration backfill = %q, want yes", value)
	}
	if got := countGuardTriggers(t, db, "future_guarded"); got != 3 {
		t.Fatalf("future_guarded triggers after migration = %d, want 3", got)
	}

	tx, err := db.BeginTenant(ctx, guardTenantA)
	if err != nil {
		t.Fatalf("begin tenant A: %v", err)
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO future_guarded (tenant_id, item_id) VALUES (?, ?)`, guardTenantB, "cross")
	requireMismatch(t, "cross insert into migrated table", err)
	if err := tx.Rollback(ctx); err != nil {
		t.Fatalf("rollback: %v", err)
	}
}

// TestTenantGuardMigrationRejectsCrossTenantBackfill proves a future migration
// cannot use its scope for another tenant: the backfill aborts and the file
// stays at the previous version.
func TestTenantGuardMigrationRejectsCrossTenantBackfill(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "guard-migration-cross.db")
	first := openGuardedTenant(t, path)
	first.Close()
	originalVersion := tenantSpec.version

	restore := withExtraTenantMigration(t,
		`INSERT INTO plugin_state (tenant_id, plugin_id, key, value)
		 VALUES ('`+guardTenantB+`', 'migration', 'cross', 'no')`)
	defer restore()

	_, err := Open(ctx, Config{Path: path, Schema: TenantSchema, TenantID: guardTenantA})
	requireMismatch(t, "cross-tenant migration backfill", err)

	// The failed migration rolled back; the file is still at the previous
	// version and has no row.
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open raw file: %v", err)
	}
	defer raw.Close()
	var version int64
	if err := raw.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		t.Fatalf("read user_version: %v", err)
	}
	if version != originalVersion {
		t.Fatalf("user_version after failed migration = %d, want %d", version, originalVersion)
	}
	var rows int64
	if err := raw.QueryRow(
		`SELECT count(*) FROM plugin_state WHERE tenant_id = ?`, guardTenantB).Scan(&rows); err != nil {
		t.Fatalf("count cross rows: %v", err)
	}
	if rows != 0 {
		t.Fatalf("failed migration left %d cross-tenant row(s), want 0", rows)
	}
}

// TestTenantGuardLeavesControlSchemaAlone pins the catalog boundary: control
// tables (including handoffs, which has a tenant_id column) are routing data
// and must not run tenant-file triggers.
func TestTenantGuardLeavesControlSchemaAlone(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, Config{
		Path:   filepath.Join(t.TempDir(), "control-guard.db"),
		Schema: ControlSchema,
	})
	if err != nil {
		t.Fatalf("open control: %v", err)
	}
	defer db.Close()

	var triggers, scopeTables int64
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM sqlite_schema WHERE type = 'trigger'`).Scan(&triggers); err != nil {
		t.Fatalf("count control triggers: %v", err)
	}
	if triggers != 0 {
		t.Fatalf("control schema has %d trigger(s), want 0", triggers)
	}
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name = 'keel_scope'`).Scan(&scopeTables); err != nil {
		t.Fatalf("check control scope table: %v", err)
	}
	if scopeTables != 0 {
		t.Fatalf("control schema has a keel_scope table, want none")
	}
	// A control-level tenant_id row is not a tenant-file write.
	if _, err := db.Exec(ctx,
		`INSERT INTO handoffs (handoff_id, tenant_id) VALUES ('handoff-1', ?)`, guardTenantA); err != nil {
		t.Fatalf("control handoff insert without scope: %v", err)
	}
}

// TestTenantGuardTriggerOverhead is the sanity measurement required by the
// design: a guarded insert must stay in the same order of magnitude as an
// unguarded insert on the same file/transaction. The bound is deliberately
// generous so the test measures pathology, not CI noise.
func TestTenantGuardTriggerOverhead(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "guard-overhead.db")
	db := openGuardedTenant(t, path)
	for _, ddl := range []string{
		`CREATE TABLE guard_bench (tenant_id TEXT NOT NULL, v INTEGER)`,
		`CREATE TABLE plain_bench (owner_id TEXT NOT NULL, v INTEGER)`,
	} {
		if _, err := db.Exec(ctx, ddl); err != nil {
			t.Fatalf("create bench table: %v", err)
		}
	}
	db.Close()
	db = openGuardedTenant(t, path)
	defer db.Close()
	if got := countGuardTriggers(t, db, "guard_bench"); got != 3 {
		t.Fatalf("guard_bench triggers = %d, want 3", got)
	}
	if got := countGuardTriggers(t, db, "plain_bench"); got != 0 {
		t.Fatalf("plain_bench triggers = %d, want 0", got)
	}

	const rows = 2000
	measure := func(statement string) time.Duration {
		t.Helper()
		tx, err := db.BeginTenant(ctx, guardTenantA)
		if err != nil {
			t.Fatalf("begin bench transaction: %v", err)
		}
		start := time.Now()
		for i := 0; i < rows; i++ {
			if _, err := tx.Exec(ctx, statement, guardTenantA, i); err != nil {
				_ = tx.Rollback(ctx)
				t.Fatalf("bench insert %d: %v", i, err)
			}
		}
		elapsed := time.Since(start)
		if err := tx.Rollback(ctx); err != nil {
			t.Fatalf("rollback bench transaction: %v", err)
		}
		return elapsed
	}
	guarded := measure(`INSERT INTO guard_bench (tenant_id, v) VALUES (?, ?)`)
	plain := measure(`INSERT INTO plain_bench (owner_id, v) VALUES (?, ?)`)
	t.Logf("trigger overhead: %d guarded inserts in %s, %d unguarded in %s (%.2fx)",
		rows, guarded, rows, plain, float64(guarded)/float64(plain))
	if guarded > 10*plain+200*time.Millisecond {
		t.Fatalf("guarded inserts took %s vs %s unguarded; trigger overhead is not sane", guarded, plain)
	}
	if guarded > 5*time.Second {
		t.Fatalf("guarded inserts took %s for %d rows; trigger overhead is not sane", guarded, rows)
	}
}

// TestTenantGuardAbortRollsBackStatementOnly pins SQLite's RAISE(ABORT)
// semantics: the offending statement is undone, and it is the caller's
// transaction (here an explicit rollback) that discards earlier statements.
func TestTenantGuardAbortRollsBackStatementOnly(t *testing.T) {
	ctx := context.Background()
	db := openGuardedTenant(t, filepath.Join(t.TempDir(), "guard-rollback.db"))
	defer db.Close()

	tx, err := db.BeginTenant(ctx, guardTenantA)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO sessions (tenant_id, session_id) VALUES (?, ?)`,
		guardTenantA, "ffffffff-ffff-ffff-ffff-ffffffffffff"); err != nil {
		t.Fatalf("first insert: %v", err)
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO sessions (tenant_id, session_id) VALUES (?, ?)`,
		guardTenantB, "99999999-9999-9999-9999-999999999999")
	requireMismatch(t, "second insert", err)
	if err := tx.Rollback(ctx); err != nil && !errors.Is(err, sql.ErrTxDone) {
		t.Fatalf("rollback after abort: %v", err)
	}
	var count int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM sessions`).Scan(&count); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if count != 0 {
		t.Fatalf("rolled-back transaction left %d row(s), want 0", count)
	}
}
