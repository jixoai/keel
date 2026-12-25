package sqliteadapter

// Attack-focused tests for the tenant_meta authority. They pin:
//
//   - cross-tenant INSERT/UPDATE/DELETE aborts, including NULL tenant_id and
//     rewriting tenant_id (OLD check);
//   - tenant_meta is immutable: UPDATE/DELETE/INSERT-over-row and INSERT OR
//     REPLACE are rejected by triggers, and the runtime authorizer denies
//     tenant_meta writes, main-schema DDL, trigger replacement and
//     PRAGMA writable_schema;
//   - a wrong-file open fails before a pending migration runs (unchanged
//     user_version, no rows);
//   - INSERT OR REPLACE / UPDATE OR REPLACE fire DELETE triggers because
//     recursive_triggers is on;
//   - a nullable tenant_id or a tenant-owned virtual table fails closed with a
//     typed error;
//   - a replaced permissive trigger body is repaired on the next open;
//   - a migration-created table is guarded before a same-migration backfill;
//   - the legacy writable keel_scope table is dropped;
//   - a panic leaves no partial guard state.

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

// openTenantAs opens (and on a fresh file pins) the tenant file.
func openTenantAs(t *testing.T, path, tenantID string) *DB {
	t.Helper()
	db, err := Open(context.Background(), Config{Path: path, Schema: TenantSchema, TenantID: tenantID})
	if err != nil {
		t.Fatalf("open tenant %s as %s: %v", path, tenantID, err)
	}
	return db
}

func openGuardedTenant(t *testing.T, path string) *DB {
	t.Helper()
	return openTenantAs(t, path, guardTenantA)
}

func rawOpen(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open raw sqlite %s: %v", path, err)
	}
	return db
}

func rawExec(t *testing.T, path string, statements ...string) {
	t.Helper()
	db := rawOpen(t, path)
	defer db.Close()
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("raw exec %q: %v", statement, err)
		}
	}
}

func rawInt(t *testing.T, path, query string, args ...any) int64 {
	t.Helper()
	db := rawOpen(t, path)
	defer db.Close()
	var n int64
	if err := db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("raw query %q: %v", query, err)
	}
	return n
}

func rawText(t *testing.T, path, query string, args ...any) string {
	t.Helper()
	db := rawOpen(t, path)
	defer db.Close()
	var s string
	if err := db.QueryRow(query, args...).Scan(&s); err != nil {
		t.Fatalf("raw query %q: %v", query, err)
	}
	return s
}

// dropRowGuardTriggers removes the row guard triggers so a test can seed a
// legacy foreign-tenant row or a replaced trigger body. tenant_meta triggers
// are intentionally left in place unless dropTenantMetaTriggers is used too.
func dropRowGuardTriggers(t *testing.T, path string) {
	t.Helper()
	db := rawOpen(t, path)
	defer db.Close()
	rows, err := db.Query(`SELECT name FROM sqlite_schema WHERE type = 'trigger' AND name GLOB 'keel_guard_*'`)
	if err != nil {
		t.Fatalf("list guard triggers: %v", err)
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan guard trigger: %v", err)
		}
		names = append(names, name)
	}
	if err := rows.Close(); err != nil {
		t.Fatalf("close guard trigger rows: %v", err)
	}
	for _, name := range names {
		if _, err := db.Exec(`DROP TRIGGER IF EXISTS "` + name + `"`); err != nil {
			t.Fatalf("drop guard trigger %s: %v", name, err)
		}
	}
}

func dropTenantMetaTriggers(t *testing.T, path string) {
	t.Helper()
	db := rawOpen(t, path)
	defer db.Close()
	for _, name := range []string{"keel_tenant_meta_insert", "keel_tenant_meta_update", "keel_tenant_meta_delete"} {
		if _, err := db.Exec(`DROP TRIGGER IF EXISTS "` + name + `"`); err != nil {
			t.Fatalf("drop %s: %v", name, err)
		}
	}
}

func countGuardTriggers(t *testing.T, db *DB, table string) int64 {
	t.Helper()
	var n int64
	if err := db.QueryRow(context.Background(),
		`SELECT count(*) FROM sqlite_schema WHERE type = 'trigger' AND tbl_name = ? AND name GLOB 'keel_guard_*'`,
		table).Scan(&n); err != nil {
		t.Fatalf("count guard triggers on %s: %v", table, err)
	}
	return n
}

func requireGuardReject(t *testing.T, what string, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s succeeded, want a tenant guard rejection", what)
	}
	if !strings.Contains(err.Error(), tenantGuardRejectPrefix) {
		t.Fatalf("%s = %v, want %q", what, err, tenantGuardRejectPrefix)
	}
}

func requireNotAuthorized(t *testing.T, what string, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s succeeded, want an authorizer denial", what)
	}
	if !strings.Contains(strings.ToLower(err.Error()), "not authorized") {
		t.Fatalf("%s = %v, want a SQLite authorizer denial", what, err)
	}
}

// withExtraTenantMigration temporarily appends one migration to the tenant
// spec and restores the package spec when the returned function runs. Adapter
// tests do not run in parallel, so this models a later schema migration.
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

// TestTenantGuardRejectsCrossTenantWrites is the core enforcement test. The
// inserted row must name exactly the file's tenant_meta value.
func TestTenantGuardRejectsCrossTenantWrites(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "guard-cross.db")
	db := openGuardedTenant(t, path)

	const sessionA = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	const sessionB = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"

	// The correct tenant works without any transaction-local scope: the
	// authority is the file identity.
	if _, err := db.Exec(ctx,
		`INSERT INTO sessions (tenant_id, session_id) VALUES (?, ?)`, guardTenantA, sessionA); err != nil {
		t.Fatalf("own-tenant insert: %v", err)
	}
	_, err := db.Exec(ctx,
		`INSERT INTO sessions (tenant_id, session_id) VALUES (?, ?)`, guardTenantB, sessionB)
	requireGuardReject(t, "cross-tenant insert", err)
	_, err = db.Exec(ctx,
		`INSERT INTO sessions (tenant_id, session_id) VALUES (NULL, ?)`, sessionB)
	requireGuardReject(t, "NULL tenant insert", err)

	// Seed a legacy B-labelled row in A's file by dropping the row triggers
	// (raw SQL is outside the guarded connection). The next open restores them.
	db.Close()
	dropRowGuardTriggers(t, path)
	rawExec(t, path,
		`INSERT INTO sessions (tenant_id, session_id, state) VALUES ('`+guardTenantB+`', '`+sessionB+`', 'active')`)
	db = openGuardedTenant(t, path)
	defer db.Close()

	_, err = db.Exec(ctx,
		`UPDATE sessions SET state = 'hijacked' WHERE tenant_id = ? AND session_id = ?`, guardTenantB, sessionB)
	requireGuardReject(t, "cross-tenant update", err)
	_, err = db.Exec(ctx,
		`UPDATE sessions SET tenant_id = ? WHERE tenant_id = ? AND session_id = ?`,
		guardTenantA, guardTenantB, sessionB)
	requireGuardReject(t, "cross-tenant tenant_id rewrite", err)
	_, err = db.Exec(ctx,
		`DELETE FROM sessions WHERE tenant_id = ? AND session_id = ?`, guardTenantB, sessionB)
	requireGuardReject(t, "cross-tenant delete", err)

	var state string
	if err := db.QueryRow(ctx,
		`SELECT state FROM sessions WHERE tenant_id = ? AND session_id = ?`, guardTenantB, sessionB).Scan(&state); err != nil {
		t.Fatalf("read foreign row: %v", err)
	}
	if state != "active" {
		t.Fatalf("foreign row state = %q, want active (unchanged)", state)
	}

	// Own-row update/delete still work.
	if _, err := db.Exec(ctx,
		`UPDATE sessions SET state = 'archived' WHERE tenant_id = ? AND session_id = ?`, guardTenantA, sessionA); err != nil {
		t.Fatalf("own update: %v", err)
	}
	if _, err := db.Exec(ctx,
		`DELETE FROM sessions WHERE tenant_id = ? AND session_id = ?`, guardTenantA, sessionA); err != nil {
		t.Fatalf("own delete: %v", err)
	}

	// BeginTenant is the API-level identity assertion: asking for the wrong
	// tenant fails before any statement runs.
	if _, err := db.BeginTenant(ctx, guardTenantB); !errors.Is(err, ErrTenantIdentityMismatch) {
		t.Fatalf("BeginTenant as the wrong tenant = %v, want ErrTenantIdentityMismatch", err)
	}
	tx, err := db.BeginTenant(ctx, guardTenantA)
	if err != nil {
		t.Fatalf("begin tenant A: %v", err)
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO sessions (tenant_id, session_id) VALUES (?, ?)`, guardTenantB, "cccccccc-cccc-cccc-cccc-cccccccccccc")
	requireGuardReject(t, "cross-tenant insert in BeginTenant", err)
	if err := tx.Rollback(ctx); err != nil {
		t.Fatalf("rollback: %v", err)
	}
}

// TestTenantGuardTenantMetaIsImmutable covers the authority itself: the
// runtime authorizer denies writes/DDL, and the triggers stop a raw connection
// that has no authorizer.
func TestTenantGuardTenantMetaIsImmutable(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "guard-identity.db")
	db := openGuardedTenant(t, path)

	denied := []struct {
		name string
		sql  string
	}{
		{"update tenant_meta", `UPDATE tenant_meta SET tenant_id = '` + guardTenantB + `' WHERE id = 1`},
		{"delete tenant_meta", `DELETE FROM tenant_meta WHERE id = 1`},
		{"insert tenant_meta", `INSERT INTO tenant_meta (id, tenant_id) VALUES (1, '` + guardTenantB + `')`},
		{"replace tenant_meta", `INSERT OR REPLACE INTO tenant_meta (id, tenant_id) VALUES (1, '` + guardTenantB + `')`},
		{"drop tenant_meta", `DROP TABLE tenant_meta`},
		{"drop guard trigger", `DROP TRIGGER keel_guard_sessions_insert`},
		{"create guard trigger", `CREATE TRIGGER evil_guard BEFORE INSERT ON sessions BEGIN SELECT 1; END`},
		{"create table", `CREATE TABLE evil_table (id INTEGER)`},
		{"alter table", `ALTER TABLE sessions ADD COLUMN evil TEXT`},
		{"writable_schema", `PRAGMA writable_schema = ON`},
		{"disable recursive triggers", `PRAGMA recursive_triggers = 0`},
	}
	for _, attack := range denied {
		_, err := db.Exec(ctx, attack.sql)
		requireNotAuthorized(t, attack.name, err)
	}
	tx, err := db.BeginTenant(ctx, guardTenantA)
	if err != nil {
		t.Fatalf("begin tenant A: %v", err)
	}
	for _, attack := range denied {
		_, err := tx.Exec(ctx, attack.sql)
		requireNotAuthorized(t, attack.name+" in transaction", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatalf("rollback: %v", err)
	}

	// The guard still rejects a foreign row after all attempts, and the
	// REPLACE-critical recursive-triggers setting never changed.
	var recursive int64
	if err := db.QueryRow(ctx, `PRAGMA recursive_triggers`).Scan(&recursive); err != nil {
		t.Fatalf("read recursive_triggers: %v", err)
	}
	if recursive != 1 {
		t.Fatalf("recursive_triggers = %d after denial attempts, want 1", recursive)
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO sessions (tenant_id, session_id) VALUES (?, ?)`, guardTenantB, "dddddddd-dddd-dddd-dddd-dddddddddddd"); err == nil {
		t.Fatal("cross-tenant insert succeeded after guard attacks")
	}
	db.Close()

	// A raw connection has no authorizer, so it reaches the triggers.
	raw := rawOpen(t, path)
	defer raw.Close()
	for _, statement := range []string{
		`UPDATE tenant_meta SET tenant_id = '` + guardTenantB + `' WHERE id = 1`,
		`DELETE FROM tenant_meta WHERE id = 1`,
		`INSERT OR REPLACE INTO tenant_meta (id, tenant_id) VALUES (1, '` + guardTenantB + `')`,
	} {
		_, err := raw.ExecContext(ctx, statement)
		if err == nil || !strings.Contains(err.Error(), tenantMetaImmutableMessage) {
			t.Fatalf("raw %q = %v, want %q", statement, err, tenantMetaImmutableMessage)
		}
	}
	var stored string
	if err := raw.QueryRow(`SELECT tenant_id FROM tenant_meta WHERE id = 1`).Scan(&stored); err != nil {
		t.Fatalf("read identity: %v", err)
	}
	if stored != guardTenantA {
		t.Fatalf("tenant_meta = %q, want %q", stored, guardTenantA)
	}
}

// TestTenantGuardWrongFileOpenFailsBeforeMigration seeds a file pinned to B
// and opens it as A while a pending migration would write a row. The identity
// check must fail before the migration; user_version and row counts stay put.
func TestTenantGuardWrongFileOpenFailsBeforeMigration(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "guard-wrong-file.db")
	seed := openTenantAs(t, path, guardTenantB)
	seed.Close()
	originalVersion := tenantSpec.version

	restore := withExtraTenantMigration(t,
		`INSERT INTO plugin_state (tenant_id, plugin_id, key, value)
		 VALUES ('`+guardTenantA+`', 'migration', 'pending', 'yes')`)
	defer restore()

	_, err := Open(ctx, Config{Path: path, Schema: TenantSchema, TenantID: guardTenantA})
	if !errors.Is(err, ErrTenantIdentityMismatch) {
		t.Fatalf("wrong-file open = %v, want ErrTenantIdentityMismatch", err)
	}
	if !strings.Contains(err.Error(), "belongs to "+guardTenantB+"") {
		t.Fatalf("wrong-file error = %v, want the pinned tenant named", err)
	}
	if got := rawInt(t, path, `PRAGMA user_version`); got != originalVersion {
		t.Fatalf("user_version after rejected open = %d, want %d", got, originalVersion)
	}
	if got := rawInt(t, path, `SELECT count(*) FROM plugin_state`); got != 0 {
		t.Fatalf("plugin_state rows after rejected open = %d, want 0", got)
	}
	if got := rawInt(t, path,
		`SELECT count(*) FROM schema_migrations WHERE version = ?`, originalVersion+1); got != 0 {
		t.Fatalf("pending migration ledger rows after rejected open = %d, want 0", got)
	}
	if got := rawText(t, path, `SELECT tenant_id FROM tenant_meta WHERE id = 1`); got != guardTenantB {
		t.Fatalf("identity after rejected open = %q, want %q", got, guardTenantB)
	}
}

// TestTenantGuardMissingOrAdoptableIdentity pins the initialized/uninitialized
// distinction: an initialized file with no pin is refused unless the caller
// explicitly says it is uninitialized, in which case the adapter pins.
func TestTenantGuardMissingOrAdoptableIdentity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "guard-missing-identity.db")
	seed := openGuardedTenant(t, path)
	seed.Close()
	dropTenantMetaTriggers(t, path)
	rawExec(t, path, `DELETE FROM tenant_meta`)

	if _, err := Open(context.Background(), Config{Path: path, Schema: TenantSchema, TenantID: guardTenantA}); !errors.Is(err, ErrTenantIdentityMissing) {
		t.Fatalf("initialized file without tenant_meta = %v, want ErrTenantIdentityMissing", err)
	}
	db, err := Open(context.Background(), Config{
		Path: path, Schema: TenantSchema, TenantID: guardTenantA, InitializeTenant: true,
	})
	if err != nil {
		t.Fatalf("uninitialized file should be pinnable: %v", err)
	}
	defer db.Close()
	if got := rawText(t, path, `SELECT tenant_id FROM tenant_meta WHERE id = 1`); got != guardTenantA {
		t.Fatalf("pinned identity = %q, want %q", got, guardTenantA)
	}
	if _, err := db.Exec(context.Background(),
		`INSERT INTO sessions (tenant_id, session_id) VALUES (?, ?)`, guardTenantA, "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee"); err != nil {
		t.Fatalf("write after pinning: %v", err)
	}
}

// TestTenantGuardReplaceFiresDeleteTrigger pins recursive_triggers: replacing a
// conflicting foreign row must fire its DELETE trigger instead of silently
// removing it.
func TestTenantGuardReplaceFiresDeleteTrigger(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "guard-replace.db")
	db := openGuardedTenant(t, path)
	db.Close()
	// Create a probe table with a globally unique id and seed a B row before
	// the guard exists; the reopen installs its triggers.
	rawExec(t, path,
		`CREATE TABLE replace_probe (tenant_id TEXT NOT NULL, id TEXT PRIMARY KEY, v TEXT)`,
		`INSERT INTO replace_probe (tenant_id, id, v) VALUES ('`+guardTenantB+`', '1', 'foreign')`)
	db = openGuardedTenant(t, path)
	defer db.Close()

	var recursive int64
	if err := db.QueryRow(ctx, `PRAGMA recursive_triggers`).Scan(&recursive); err != nil {
		t.Fatalf("read recursive_triggers: %v", err)
	}
	if recursive != 1 {
		t.Fatalf("recursive_triggers = %d, want 1", recursive)
	}

	_, err := db.Exec(ctx,
		`INSERT OR REPLACE INTO replace_probe (tenant_id, id, v) VALUES (?, '1', 'replacement')`, guardTenantA)
	requireGuardReject(t, "INSERT OR REPLACE over a foreign row", err)
	if _, err := db.Exec(ctx,
		`INSERT INTO replace_probe (tenant_id, id, v) VALUES (?, '2', 'own')`, guardTenantA); err != nil {
		t.Fatalf("insert own probe row: %v", err)
	}
	_, err = db.Exec(ctx,
		`UPDATE OR REPLACE replace_probe SET id = '1' WHERE tenant_id = ? AND id = '2'`, guardTenantA)
	requireGuardReject(t, "UPDATE OR REPLACE over a foreign row", err)

	var foreign, own int64
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM replace_probe WHERE tenant_id = ? AND id = '1' AND v = 'foreign'`, guardTenantB).Scan(&foreign); err != nil {
		t.Fatalf("count foreign row: %v", err)
	}
	if foreign != 1 {
		t.Fatalf("foreign row count = %d, want 1 (unchanged)", foreign)
	}
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM replace_probe WHERE tenant_id = ? AND id = '2'`, guardTenantA).Scan(&own); err != nil {
		t.Fatalf("count own row: %v", err)
	}
	if own != 1 {
		t.Fatalf("own row count = %d, want 1", own)
	}
}

// TestTenantGuardNullableTenantIDRejected: a tenant-owned table that lets
// tenant_id be NULL cannot be guarded and fails closed at open.
func TestTenantGuardNullableTenantIDRejected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "guard-nullable.db")
	db := openGuardedTenant(t, path)
	db.Close()
	rawExec(t, path, `CREATE TABLE nullable_probe (tenant_id TEXT, v TEXT)`)

	_, err := Open(context.Background(), Config{Path: path, Schema: TenantSchema, TenantID: guardTenantA})
	if !errors.Is(err, ErrNullableTenantID) {
		t.Fatalf("nullable tenant_id open = %v, want ErrNullableTenantID", err)
	}
}

// TestTenantGuardVirtualTableRejected: a virtual table declaring tenant_id
// cannot carry BEFORE triggers, so open fails closed. A virtual table without
// tenant_id is not tenant-owned and is skipped.
func TestTenantGuardVirtualTableRejected(t *testing.T) {
	badPath := filepath.Join(t.TempDir(), "guard-vtab-bad.db")
	db := openGuardedTenant(t, badPath)
	db.Close()
	rawExec(t, badPath, `CREATE VIRTUAL TABLE tenant_vtab USING fts5(tenant_id, body)`)
	_, err := Open(context.Background(), Config{Path: badPath, Schema: TenantSchema, TenantID: guardTenantA})
	if !errors.Is(err, ErrVirtualTenantTable) {
		t.Fatalf("tenant-owned virtual table open = %v, want ErrVirtualTenantTable", err)
	}

	okPath := filepath.Join(t.TempDir(), "guard-vtab-ok.db")
	db = openGuardedTenant(t, okPath)
	db.Close()
	rawExec(t, okPath, `CREATE VIRTUAL TABLE plain_vtab USING fts5(body)`)
	db = openGuardedTenant(t, okPath)
	defer db.Close()
	if _, err := db.Exec(context.Background(),
		`INSERT INTO sessions (tenant_id, session_id) VALUES (?, ?)`, guardTenantA, "ffffffff-ffff-ffff-ffff-ffffffffffff"); err != nil {
		t.Fatalf("write with a tenant-less virtual table present: %v", err)
	}
}

// TestTenantGuardTriggerBodyIsRefreshed: a permissively replaced trigger body
// must not survive the next open.
func TestTenantGuardTriggerBodyIsRefreshed(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "guard-body.db")
	db := openGuardedTenant(t, path)
	db.Close()
	rawExec(t, path,
		`DROP TRIGGER keel_guard_sessions_insert`,
		`CREATE TRIGGER keel_guard_sessions_insert BEFORE INSERT ON sessions BEGIN SELECT 1; END`)
	before := rawText(t, path,
		`SELECT sql FROM sqlite_schema WHERE type = 'trigger' AND name = 'keel_guard_sessions_insert'`)
	if strings.Contains(before, "tenant_meta") {
		t.Fatalf("replacement body was not permissive: %s", before)
	}
	db = openGuardedTenant(t, path)
	defer db.Close()
	after := rawText(t, path,
		`SELECT sql FROM sqlite_schema WHERE type = 'trigger' AND name = 'keel_guard_sessions_insert'`)
	if !strings.Contains(after, "main.tenant_meta") {
		t.Fatalf("refreshed trigger body = %s, want main.tenant_meta", after)
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO sessions (tenant_id, session_id) VALUES (?, ?)`, guardTenantB, "99999999-9999-9999-9999-999999999999"); err == nil {
		t.Fatal("cross-tenant insert succeeded after the trigger body was refreshed")
	}
}

// TestTenantGuardLegacyScopeTableDropped proves the removed writable scope
// object cannot linger in an upgraded file.
func TestTenantGuardLegacyScopeTableDropped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "guard-legacy-scope.db")
	db := openGuardedTenant(t, path)
	db.Close()
	rawExec(t, path,
		`CREATE TABLE keel_scope (tenant_id TEXT PRIMARY KEY)`,
		`INSERT INTO keel_scope (tenant_id) VALUES ('`+guardTenantB+`')`,
		`CREATE TRIGGER keel_guard_keel_scope_insert BEFORE INSERT ON keel_scope BEGIN SELECT 1; END`)
	db = openGuardedTenant(t, path)
	defer db.Close()
	if got := rawInt(t, path, `SELECT count(*) FROM sqlite_schema WHERE type='table' AND name='keel_scope'`); got != 0 {
		t.Fatalf("legacy keel_scope table survived open (count %d)", got)
	}
}

// TestTenantGuardMigrationCreatedTableIsGuarded: triggers are installed right
// after a table-creating migration statement, so a later statement in the same
// migration cannot insert a foreign tenant id.
func TestTenantGuardMigrationCreatedTableIsGuarded(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "guard-migration-table.db")
	db := openGuardedTenant(t, path)
	db.Close()
	originalVersion := tenantSpec.version

	// Failure case: create a table, then backfill a foreign tenant id.
	restore := withExtraTenantMigration(t,
		`CREATE TABLE future_guarded (
			tenant_id TEXT NOT NULL,
			item_id   TEXT NOT NULL,
			PRIMARY KEY (tenant_id, item_id)
		)`,
		`INSERT INTO future_guarded (tenant_id, item_id) VALUES ('`+guardTenantB+`', 'cross')`)
	_, err := Open(ctx, Config{Path: path, Schema: TenantSchema, TenantID: guardTenantA})
	requireGuardReject(t, "same-migration foreign backfill", err)
	if got := rawInt(t, path, `PRAGMA user_version`); got != originalVersion {
		t.Fatalf("user_version after rejected migration = %d, want %d", got, originalVersion)
	}
	if got := rawInt(t, path, `SELECT count(*) FROM sqlite_schema WHERE type='table' AND name='future_guarded'`); got != 0 {
		t.Fatalf("future_guarded table survived the rejected migration (count %d)", got)
	}
	restore()

	// Success case: the same table with the file's tenant id, plus a backfill
	// into an existing guarded table.
	restore = withExtraTenantMigration(t,
		`CREATE TABLE future_guarded (
			tenant_id TEXT NOT NULL,
			item_id   TEXT NOT NULL,
			PRIMARY KEY (tenant_id, item_id)
		)`,
		`INSERT INTO future_guarded (tenant_id, item_id) VALUES ('`+guardTenantA+`', 'own')`,
		`INSERT INTO plugin_state (tenant_id, plugin_id, key, value)
		 VALUES ('`+guardTenantA+`', 'migration', 'backfilled', 'yes')`)
	defer restore()
	db = openGuardedTenant(t, path)
	defer db.Close()
	if got := countGuardTriggers(t, db, "future_guarded"); got != 3 {
		t.Fatalf("future_guarded guard triggers = %d, want 3", got)
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO future_guarded (tenant_id, item_id) VALUES (?, ?)`, guardTenantB, "late-cross"); err == nil {
		t.Fatal("cross-tenant insert into the migrated table succeeded")
	}
	if got := rawInt(t, path,
		`SELECT count(*) FROM plugin_state WHERE tenant_id = ? AND plugin_id = 'migration'`, guardTenantA); got != 1 {
		t.Fatalf("migration backfill rows = %d, want 1", got)
	}
}

// TestTenantGuardPanicLeavesNoGuardState: a panic in a tenant transaction must
// leave no partial row and no scope-like artifact, and the guard must still
// work afterwards.
func TestTenantGuardPanicLeavesNoGuardState(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "guard-panic.db")
	db := openGuardedTenant(t, path)
	defer db.Close()

	func() {
		defer func() {
			if recovered := recover(); recovered != "guard-panic" {
				t.Fatalf("recovered %v, want guard-panic", recovered)
			}
		}()
		tx, err := db.BeginTenant(ctx, guardTenantA)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx,
			`INSERT INTO sessions (tenant_id, session_id) VALUES (?, ?)`, guardTenantA, "12121212-1212-1212-1212-121212121212"); err != nil {
			t.Fatalf("insert before panic: %v", err)
		}
		panic("guard-panic")
	}()

	var rows int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM sessions`).Scan(&rows); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if rows != 0 {
		t.Fatalf("panic left %d session row(s), want 0", rows)
	}
	if got := rawInt(t, path, `SELECT count(*) FROM sqlite_schema WHERE type='table' AND name='keel_scope'`); got != 0 {
		t.Fatalf("panic left a keel_scope table (count %d)", got)
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO sessions (tenant_id, session_id) VALUES (?, ?)`, guardTenantA, "34343434-3434-3434-3434-343434343434"); err != nil {
		t.Fatalf("write after panic: %v", err)
	}
	if got := countGuardTriggers(t, db, "sessions"); got != 3 {
		t.Fatalf("sessions guard triggers after panic = %d, want 3", got)
	}
}

// TestBeginTenantRequiresTenantID pins the fail-closed API assertion.
func TestBeginTenantRequiresTenantID(t *testing.T) {
	ctx := context.Background()
	db := openGuardedTenant(t, filepath.Join(t.TempDir(), "guard-empty-tenant.db"))
	defer db.Close()
	if _, err := db.BeginTenant(ctx, "   "); !errors.Is(err, ErrTenantScopeRequired) {
		t.Fatalf("BeginTenant with an empty tenant = %v, want ErrTenantScopeRequired", err)
	}
}

// TestTenantGuardLeavesControlSchemaAlone pins the catalog boundary: control
// tables (including handoffs, which has tenant_id) are routing data, not
// tenant-file rows, and the control pool keeps DDL rights for catalog
// migrations.
func TestTenantGuardLeavesControlSchemaAlone(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, Config{Path: filepath.Join(t.TempDir(), "control-guard.db"), Schema: ControlSchema})
	if err != nil {
		t.Fatalf("open control: %v", err)
	}
	defer db.Close()

	for _, table := range []string{"keel_scope", "tenant_meta"} {
		var n int64
		if err := db.QueryRow(ctx,
			`SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name = ?`, table).Scan(&n); err != nil {
			t.Fatalf("check control table %s: %v", table, err)
		}
		if n != 0 {
			t.Fatalf("control schema has a %s table, want none", table)
		}
	}
	var triggers int64
	if err := db.QueryRow(ctx, `SELECT count(*) FROM sqlite_schema WHERE type = 'trigger'`).Scan(&triggers); err != nil {
		t.Fatalf("count control triggers: %v", err)
	}
	if triggers != 0 {
		t.Fatalf("control schema has %d trigger(s), want 0", triggers)
	}
	if _, err := db.Exec(ctx,
		`INSERT INTO handoffs (handoff_id, tenant_id) VALUES ('handoff-1', ?)`, guardTenantA); err != nil {
		t.Fatalf("control handoff insert: %v", err)
	}
	// Control catalog DDL stays available (the control pool is not guarded).
	if _, err := db.Exec(ctx, `CREATE TABLE control_probe (id INTEGER)`); err != nil {
		t.Fatalf("control DDL: %v", err)
	}
}

// TestTenantGuardTempShadowCannotInvertIdentity pins the main. qualification:
// even a connection-local temp table named tenant_meta cannot change the row
// decision.
func TestTenantGuardTempShadowCannotInvertIdentity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "guard-temp-shadow.db")
	db := openGuardedTenant(t, path)
	db.Close()

	raw := rawOpen(t, path)
	defer raw.Close()
	if _, err := raw.Exec(
		`CREATE TEMP TABLE tenant_meta (id INTEGER PRIMARY KEY, tenant_id TEXT)`); err != nil {
		t.Fatalf("create temp shadow: %v", err)
	}
	if _, err := raw.Exec(
		`INSERT INTO temp.tenant_meta (id, tenant_id) VALUES (1, ?)`, guardTenantB); err != nil {
		t.Fatalf("populate temp shadow: %v", err)
	}
	_, err := raw.Exec(
		`INSERT INTO main.sessions (tenant_id, session_id) VALUES (?, ?)`,
		guardTenantB, "abababab-abab-abab-abab-abababababab")
	requireGuardReject(t, "write under a temp tenant_meta shadow", err)
	if _, err := raw.Exec(
		`INSERT INTO main.sessions (tenant_id, session_id) VALUES (?, ?)`,
		guardTenantA, "cdcdcdcd-cdcd-cdcd-cdcd-cdcdcdcdcdcd"); err != nil {
		t.Fatalf("own-tenant write under a temp shadow: %v", err)
	}
}

// TestTenantGuardTriggerOverhead is the sanity measurement: guarded inserts
// stay in the same order of magnitude as unguarded inserts on the same file.
func TestTenantGuardTriggerOverhead(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "guard-overhead.db")
	db := openGuardedTenant(t, path)
	db.Close()
	rawExec(t, path,
		`CREATE TABLE guard_bench (tenant_id TEXT NOT NULL, v INTEGER)`,
		`CREATE TABLE plain_bench (owner_id TEXT NOT NULL, v INTEGER)`)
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
// semantics: the offending statement is undone; the caller's transaction is
// then rolled back explicitly.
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
		guardTenantA, "56565656-5656-5656-5656-565656565656"); err != nil {
		t.Fatalf("first insert: %v", err)
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO sessions (tenant_id, session_id) VALUES (?, ?)`,
		guardTenantB, "78787878-7878-7878-7878-787878787878")
	requireGuardReject(t, "second insert", err)
	if err := tx.Rollback(ctx); err != nil {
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
