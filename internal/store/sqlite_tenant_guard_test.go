//go:build sqlite

package store

// Database-enforced tenant isolation tests at the Store layer. They pin the
// user-visible contract:
//
//   - TenantScoped / TenantTransaction callbacks cannot INSERT, UPDATE or
//     DELETE another tenant's row even with raw SQL; the database aborts;
//   - the file identity (main.tenant_meta) is immutable: a callback cannot
//     update/delete it, drop the guard triggers, create objects or set
//     writable_schema (the runtime authorizer denies all of it);
//   - a bare tenant-file Exec is file-bound: the correct tenant works without a
//     transaction-local scope, a foreign tenant aborts;
//   - a wrong-file open fails before migrations/rows;
//   - guard triggers cover a table added after the first open;
//   - a panic leaves no row and no guard artifact.

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func requireGuardMismatch(t *testing.T, what string, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s succeeded, want a tenant guard rejection", what)
	}
	if !strings.Contains(err.Error(), "keel: tenant guard") {
		t.Fatalf("%s = %v, want a tenant guard rejection", what, err)
	}
}

func requireStoreNotAuthorized(t *testing.T, what string, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s succeeded, want an authorizer denial", what)
	}
	if !strings.Contains(strings.ToLower(err.Error()), "not authorized") {
		t.Fatalf("%s = %v, want a SQLite authorizer denial", what, err)
	}
}

func rawTenantExec(t *testing.T, path string, statements ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open raw tenant file: %v", err)
	}
	defer db.Close()
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("raw tenant exec %q: %v", statement, err)
		}
	}
}

func dropTenantRowGuardTriggers(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open raw tenant file: %v", err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT name FROM sqlite_schema WHERE type = 'trigger' AND name GLOB 'keel_guard_*'`)
	if err != nil {
		t.Fatalf("list row guard triggers: %v", err)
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

func dropTenantMetaGuardTriggers(t *testing.T, path string) {
	t.Helper()
	rawTenantExec(t, path,
		`DROP TRIGGER IF EXISTS keel_tenant_meta_insert`,
		`DROP TRIGGER IF EXISTS keel_tenant_meta_update`,
		`DROP TRIGGER IF EXISTS keel_tenant_meta_delete`)
}

func TestSQLiteTenantScopedRejectsCrossTenantWrites(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	controlPath := filepath.Join(dir, "guard-scoped.db")
	st := openSQLiteTestStore(t, controlPath)
	tenantA, sessionA := mustCreateSQLiteScope(t, st)
	tenantB, _ := mustCreateSQLiteScope(t, st)

	// Cross-tenant INSERT through the callback-shaped API.
	rejected := uuid.New()
	err := st.TenantScoped(ctx, tenantA, func(tx TenantTx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO task_cards (tenant_id, session_id, task_id) VALUES ($1, $2, $3)`,
			tenantB.String(), sessionA.String(), rejected.String())
		return err
	})
	requireGuardMismatch(t, "cross-tenant insert through TenantScoped", err)

	var leaked int64
	if err := st.TenantRead(ctx, tenantA, func(q TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT count(*) FROM task_cards WHERE tenant_id = $1`, tenantB.String()).Scan(&leaked)
	}); err != nil {
		t.Fatalf("read for leaked row: %v", err)
	}
	if leaked != 0 {
		t.Fatalf("cross-tenant insert left %d row(s), want 0", leaked)
	}

	// The correct tenant succeeds through the same API.
	own := uuid.New()
	if err := st.TenantScoped(ctx, tenantA, func(tx TenantTx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO task_cards (tenant_id, session_id, task_id) VALUES ($1, $2, $3)`,
			tenantA.String(), sessionA.String(), own.String())
		return err
	}); err != nil {
		t.Fatalf("own-tenant insert through TenantScoped: %v", err)
	}

	// Seed a B-labelled legacy row in A's file (raw SQL, outside the guarded
	// connection), then prove UPDATE/DELETE cannot reach it from A.
	foreign := uuid.New()
	st.Close()
	tenantPath := tenantFilePath(controlPath, tenantA)
	dropTenantRowGuardTriggers(t, tenantPath)
	rawTenantExec(t, tenantPath,
		`INSERT INTO task_cards (tenant_id, session_id, task_id, title)
		 VALUES ('`+tenantB.String()+`', '`+sessionA.String()+`', '`+foreign.String()+`', 'legacy')`)
	st = openSQLiteTestStore(t, controlPath)

	err = st.TenantScoped(ctx, tenantA, func(tx TenantTx) error {
		_, err := tx.Exec(ctx,
			`UPDATE task_cards SET title = 'hijacked' WHERE tenant_id = $1 AND task_id = $2`,
			tenantB.String(), foreign.String())
		return err
	})
	requireGuardMismatch(t, "cross-tenant update through TenantScoped", err)

	err = st.TenantScoped(ctx, tenantA, func(tx TenantTx) error {
		_, err := tx.Exec(ctx,
			`UPDATE task_cards SET tenant_id = $1 WHERE tenant_id = $2 AND task_id = $3`,
			tenantA.String(), tenantB.String(), foreign.String())
		return err
	})
	requireGuardMismatch(t, "cross-tenant tenant_id rewrite through TenantScoped", err)

	err = st.TenantScoped(ctx, tenantA, func(tx TenantTx) error {
		_, err := tx.Exec(ctx,
			`DELETE FROM task_cards WHERE tenant_id = $1 AND task_id = $2`,
			tenantB.String(), foreign.String())
		return err
	})
	requireGuardMismatch(t, "cross-tenant delete through TenantScoped", err)

	var title string
	if err := st.TenantRead(ctx, tenantA, func(q TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT title FROM task_cards WHERE tenant_id = $1 AND task_id = $2`,
			tenantB.String(), foreign.String()).Scan(&title)
	}); err != nil {
		t.Fatalf("foreign row after rejected writes: %v", err)
	}
	if title != "legacy" {
		t.Fatalf("foreign row title = %q, want legacy (unchanged)", title)
	}

	// The multi-call handle has the same database guard.
	txn, err := st.BeginTenantTransaction(ctx, tenantA)
	if err != nil {
		t.Fatalf("begin tenant transaction: %v", err)
	}
	_, err = txn.Exec(ctx,
		`INSERT INTO task_cards (tenant_id, session_id, task_id) VALUES ($1, $2, $3)`,
		tenantB.String(), sessionA.String(), uuid.New().String())
	requireGuardMismatch(t, "cross-tenant insert through TenantTransaction", err)
	if err := txn.Rollback(ctx); err != nil {
		t.Fatalf("rollback tenant transaction: %v", err)
	}

	// The runtime authorizer denies every attempt to replace the authority.
	attacks := []struct {
		name string
		sql  string
	}{
		{"update tenant_meta", `UPDATE tenant_meta SET tenant_id = '` + tenantB.String() + `' WHERE id = 1`},
		{"delete tenant_meta", `DELETE FROM tenant_meta WHERE id = 1`},
		{"drop guard trigger", `DROP TRIGGER keel_guard_task_cards_insert`},
		{"create table", `CREATE TABLE evil_table (id INTEGER)`},
		{"create temp shadow", `CREATE TEMP TABLE sessions (tenant_id TEXT, session_id TEXT)`},
		{"create temp view", `CREATE TEMP VIEW events AS SELECT 1`},
		{"disable synchronous", `PRAGMA synchronous = OFF`},
		{"write migration ledger", `INSERT INTO schema_migrations (version, checksum) VALUES (999, 'x')`},
		{"writable schema", `PRAGMA writable_schema = ON`},
	}
	for _, attack := range attacks {
		err := st.TenantScoped(ctx, tenantA, func(tx TenantTx) error {
			_, err := tx.Exec(ctx, attack.sql)
			return err
		})
		requireStoreNotAuthorized(t, attack.name+" through TenantScoped", err)
	}

	// The guard still works after the attack attempts.
	requireGuardMismatch(t, "cross-tenant insert after attacks", func() error {
		return st.TenantScoped(ctx, tenantA, func(tx TenantTx) error {
			_, err := tx.Exec(ctx,
				`INSERT INTO task_cards (tenant_id, session_id, task_id) VALUES ($1, $2, $3)`,
				tenantB.String(), sessionA.String(), uuid.New().String())
			return err
		})
	}())
}

// TestSQLiteTenantFileWriteIsFileBound replaces the old scope test: without a
// transaction-local scope, a bare write is allowed for the file's tenant and
// rejected for any other tenant.
func TestSQLiteTenantFileWriteIsFileBound(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "guard-file-bound.db"))
	tenant, session := mustCreateSQLiteScope(t, st)

	db, release, err := sqliteBackendOf(t, st).tenantDB(ctx, tenant)
	if err != nil {
		t.Fatalf("tenant db: %v", err)
	}
	defer release()
	if _, err := db.Exec(ctx,
		`INSERT INTO task_cards (tenant_id, session_id, task_id) VALUES ($1, $2, $3)`,
		tenant.String(), session.String(), uuid.New().String()); err != nil {
		t.Fatalf("own-tenant bare insert: %v", err)
	}
	_, err = db.Exec(ctx,
		`INSERT INTO task_cards (tenant_id, session_id, task_id) VALUES ($1, $2, $3)`,
		uuid.New().String(), session.String(), uuid.New().String())
	requireGuardMismatch(t, "foreign-tenant bare insert", err)
}

// TestSQLiteTenantMetaIdentityIsImmutable covers the authority at the Store
// boundary. The guarded handle cannot touch tenant_meta or the trigger set; a
// raw operator can only do so by removing the triggers, and then the next open
// refuses the wrong identity before migrating.
func TestSQLiteTenantMetaIdentityIsImmutable(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	controlPath := filepath.Join(dir, "guard-identity.db")
	st := openSQLiteTestStore(t, controlPath)
	tenant, session := mustCreateSQLiteScope(t, st)
	if err := st.TenantScoped(ctx, tenant, func(tx TenantTx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO task_cards (tenant_id, session_id, task_id) VALUES ($1, $2, $3)`,
			tenant.String(), session.String(), uuid.New().String())
		return err
	}); err != nil {
		t.Fatalf("own-tenant write before close: %v", err)
	}

	// The guarded handle cannot rewrite the identity or the trigger set.
	db, release, err := sqliteBackendOf(t, st).tenantDB(ctx, tenant)
	if err != nil {
		t.Fatalf("tenant db: %v", err)
	}
	for _, statement := range []string{
		`UPDATE tenant_meta SET tenant_id = '` + uuid.New().String() + `' WHERE id = 1`,
		`DELETE FROM tenant_meta WHERE id = 1`,
		`INSERT OR REPLACE INTO tenant_meta (id, tenant_id) VALUES (1, '` + uuid.New().String() + `')`,
	} {
		_, err := db.Exec(ctx, statement)
		requireStoreNotAuthorized(t, statement, err)
	}
	release()
	st.Close()

	tenantPath := tenantFilePath(controlPath, tenant)
	if got := rawTenantInt(t, tenantPath, `SELECT count(*) FROM sqlite_schema WHERE type='table' AND name='keel_scope'`); got != 0 {
		t.Fatalf("keel_scope table present after close (count %d)", got)
	}
	if got := rawTenantText(t, tenantPath, `SELECT tenant_id FROM tenant_meta WHERE id = 1`); got != tenant.String() {
		t.Fatalf("tenant_meta = %q, want %q", got, tenant.String())
	}
	for _, statement := range []string{
		`UPDATE tenant_meta SET tenant_id = '` + uuid.New().String() + `' WHERE id = 1`,
		`DELETE FROM tenant_meta WHERE id = 1`,
		`INSERT OR REPLACE INTO tenant_meta (id, tenant_id) VALUES (1, '` + uuid.New().String() + `')`,
	} {
		raw, err := sql.Open("sqlite", tenantPath)
		if err != nil {
			t.Fatalf("open raw tenant file: %v", err)
		}
		_, execErr := raw.ExecContext(ctx, statement)
		raw.Close()
		if execErr == nil || !strings.Contains(execErr.Error(), "tenant_meta is immutable") {
			t.Fatalf("raw %q = %v, want the immutability trigger", statement, execErr)
		}
	}

	// Operator corruption: remove the identity triggers, repin the file to B.
	originalVersion := rawTenantInt(t, tenantPath, `PRAGMA user_version`)
	dropTenantMetaGuardTriggers(t, tenantPath)
	other := uuid.New()
	rawTenantExec(t, tenantPath,
		`UPDATE tenant_meta SET tenant_id = '`+other.String()+`' WHERE id = 1`)

	reopened := openSQLiteTestStore(t, controlPath)
	defer reopened.Close()
	_, err = reopened.LoadEvents(ctx, tenant, session, 0, 10)
	if err == nil || !strings.Contains(err.Error(), "belongs to "+other.String()) {
		t.Fatalf("wrong-file open = %v, want an identity mismatch naming %s", err, other)
	}
	// The mismatch is caught before any migration/row work.
	if got := rawTenantInt(t, tenantPath, `PRAGMA user_version`); got != originalVersion {
		t.Fatalf("user_version after rejected open = %d, want %d", got, originalVersion)
	}
}

// TestSQLiteGuardCoversTableAddedAfterFirstOpen is the Store-level dynamic
// installation test: a table created directly in a tenant file after the first
// open is guarded by the next pool open.
func TestSQLiteGuardCoversTableAddedAfterFirstOpen(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	controlPath := filepath.Join(dir, "guard-dynamic.db")
	st := openSQLiteTestStore(t, controlPath)
	tenant, session := mustCreateSQLiteScope(t, st)
	if err := st.TenantScoped(ctx, tenant, func(tx TenantTx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO task_cards (tenant_id, session_id, task_id) VALUES ($1, $2, $3)`,
			tenant.String(), session.String(), uuid.New().String())
		return err
	}); err != nil {
		t.Fatalf("write before close: %v", err)
	}
	st.Close()

	tenantPath := tenantFilePath(controlPath, tenant)
	rawTenantExec(t, tenantPath,
		`CREATE TABLE future_placement (
			tenant_id TEXT NOT NULL,
			item_id   TEXT NOT NULL,
			PRIMARY KEY (tenant_id, item_id)
		)`,
		`INSERT INTO future_placement (tenant_id, item_id) VALUES ('`+uuid.New().String()+`', 'legacy-foreign')`)

	reopened := openSQLiteTestStore(t, controlPath)
	defer reopened.Close()
	// Force the tenant file open (and therefore the guard install).
	if err := reopened.TenantRead(ctx, tenant, func(q TenantQuerier) error {
		var n int64
		return q.QueryRow(ctx, `SELECT count(*) FROM future_placement`).Scan(&n)
	}); err != nil {
		t.Fatalf("read future table: %v", err)
	}

	other := uuid.New()
	err := reopened.TenantScoped(ctx, tenant, func(tx TenantTx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO future_placement (tenant_id, item_id) VALUES ($1, $2)`,
			other.String(), "item-b")
		return err
	})
	requireGuardMismatch(t, "cross-tenant insert into future table", err)

	if err := reopened.TenantScoped(ctx, tenant, func(tx TenantTx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO future_placement (tenant_id, item_id) VALUES ($1, $2)`,
			tenant.String(), "item-a")
		return err
	}); err != nil {
		t.Fatalf("own-tenant insert into future table: %v", err)
	}
}

// TestSQLiteGuardMultiStatementWriteStaysAtomic: the identity is file-bound,
// but a multi-statement write (insert then read-back) still runs in one
// transaction on one connection.
func TestSQLiteGuardMultiStatementWriteStaysAtomic(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	controlPath := filepath.Join(dir, "guard-pinned.db")
	st, err := Open(ctx, Config{
		Backend:           BackendSQLite,
		DSN:               "sqlite:" + controlPath,
		SQLiteTenantConns: 1,
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant, session := mustCreateSQLiteScope(t, st)

	row, created, err := st.CreateSubmission(ctx, SubmissionRow{
		TenantID: tenant, SessionID: session, SubmissionID: uuid.New(),
		RequestID: "file-bound",
	})
	if err != nil {
		t.Fatalf("create submission: %v", err)
	}
	if !created || row.RequestID != "file-bound" {
		t.Fatalf("submission = %+v created=%v", row, created)
	}
	got, err := st.GetSubmissionByRequest(ctx, tenant, session, "file-bound")
	if err != nil {
		t.Fatalf("read submission: %v", err)
	}
	if got.SubmissionID != row.SubmissionID {
		t.Fatalf("submission id = %s, want %s", got.SubmissionID, row.SubmissionID)
	}
}

// TestSQLiteTenantScopedPanicLeavesNoGuardState: a panic in TenantScoped rolls
// back its row, leaves no scope-like artifact, and the guard still works.
func TestSQLiteTenantScopedPanicLeavesNoGuardState(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	controlPath := filepath.Join(dir, "guard-panic.db")
	st := openSQLiteTestStore(t, controlPath)
	tenant, session := mustCreateSQLiteScope(t, st)

	func() {
		defer func() {
			if recovered := recover(); recovered != "tenant-scoped-panic" {
				t.Fatalf("recovered %v, want tenant-scoped-panic", recovered)
			}
		}()
		_ = st.TenantScoped(ctx, tenant, func(tx TenantTx) error {
			if _, err := tx.Exec(ctx,
				`INSERT INTO task_cards (tenant_id, session_id, task_id) VALUES ($1, $2, $3)`,
				tenant.String(), session.String(), uuid.New().String()); err != nil {
				t.Fatalf("insert before panic: %v", err)
			}
			panic("tenant-scoped-panic")
		})
	}()
	assertCoordinatorIdle(t, sqliteBackendOf(t, st), tenant)

	var cards int64
	if err := st.TenantRead(ctx, tenant, func(q TenantQuerier) error {
		return q.QueryRow(ctx, `SELECT count(*) FROM task_cards WHERE tenant_id = $1`, tenant.String()).Scan(&cards)
	}); err != nil {
		t.Fatalf("read after panic: %v", err)
	}
	if cards != 0 {
		t.Fatalf("panic left %d task card row(s), want 0", cards)
	}
	if err := st.TenantScoped(ctx, tenant, func(tx TenantTx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO task_cards (tenant_id, session_id, task_id) VALUES ($1, $2, $3)`,
			tenant.String(), session.String(), uuid.New().String())
		return err
	}); err != nil {
		t.Fatalf("write after panic: %v", err)
	}
	if got := rawTenantInt(t, tenantFilePath(controlPath, tenant),
		`SELECT count(*) FROM sqlite_schema WHERE type='table' AND name='keel_scope'`); got != 0 {
		t.Fatalf("panic left a keel_scope table (count %d)", got)
	}
}

// rawTenantInt/rawTenantText are small raw-file readers (no authorizer).
func rawTenantInt(t *testing.T, path, query string, args ...any) int64 {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open raw tenant file: %v", err)
	}
	defer db.Close()
	var n int64
	if err := db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("raw query %q: %v", query, err)
	}
	return n
}

func rawTenantText(t *testing.T, path, query string, args ...any) string {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open raw tenant file: %v", err)
	}
	defer db.Close()
	var s string
	if err := db.QueryRow(query, args...).Scan(&s); err != nil {
		t.Fatalf("raw query %q: %v", query, err)
	}
	return s
}
