//go:build sqlite

package store

// Database-enforced tenant isolation tests at the Store layer. They pin the
// user-visible contract:
//
//   - TenantScoped / TenantTransaction callbacks cannot INSERT, UPDATE or
//     DELETE another tenant's row even with raw SQL; the database aborts;
//   - a bare tenant-file Exec outside a scoped transaction fails closed;
//   - the correct tenant still writes normally;
//   - the tenant_meta pin runs in a scoped transaction and leaves no committed
//     scope row behind, so reads stay unscoped;
//   - guard triggers are installed for a tenant-owned table added after the
//     first open (the dynamic-table requirement).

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
		t.Fatalf("%s succeeded, want a tenant scope mismatch", what)
	}
	if !strings.Contains(err.Error(), "keel: tenant scope mismatch") {
		t.Fatalf("%s = %v, want a tenant scope mismatch", what, err)
	}
}

// seedForeignTenantRow writes a row labelled with rowTenant into fileTenant's
// file through a transaction scoped to rowTenant. The store never does this
// (its pool pins the file identity), but a legacy or hand-edited file can
// contain such a row; the guard must still stop a scoped callback from
// touching it.
func seedForeignTenantRow(t *testing.T, st *Store, fileTenant, rowTenant uuid.UUID, statement string, args ...any) {
	t.Helper()
	ctx := context.Background()
	db, release, err := sqliteBackendOf(t, st).tenantDB(ctx, fileTenant)
	if err != nil {
		t.Fatalf("open tenant file: %v", err)
	}
	defer release()
	tx, err := db.BeginTenant(ctx, rowTenant.String())
	if err != nil {
		t.Fatalf("begin foreign row transaction: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, statement, args...); err != nil {
		t.Fatalf("seed foreign row: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit foreign row: %v", err)
	}
}

func TestSQLiteTenantScopedRejectsCrossTenantWrites(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "guard-scoped.db"))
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

	// Seed a B-labelled row in A's file, then prove UPDATE/DELETE cannot reach
	// it from an A-scoped callback.
	foreign := uuid.New()
	seedForeignTenantRow(t, st, tenantA, tenantB,
		`INSERT INTO task_cards (tenant_id, session_id, task_id, title) VALUES ($1, $2, $3, 'legacy')`,
		tenantB.String(), sessionA.String(), foreign.String())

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

	// The multi-call handle has the same database scope.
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
}

// TestSQLiteUnscopedTenantFileWriteFailsClosed proves the guard is not just a
// Store-API check: a bare Exec on the tenant handle, outside any scoped
// transaction, aborts.
func TestSQLiteUnscopedTenantFileWriteFailsClosed(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "guard-unscoped.db"))
	tenant, session := mustCreateSQLiteScope(t, st)

	db, release, err := sqliteBackendOf(t, st).tenantDB(ctx, tenant)
	if err != nil {
		t.Fatalf("tenant db: %v", err)
	}
	defer release()
	_, err = db.Exec(ctx,
		`INSERT INTO task_cards (tenant_id, session_id, task_id) VALUES ($1, $2, $3)`,
		tenant.String(), session.String(), uuid.New().String())
	requireGuardMismatch(t, "unscoped tenant-file insert", err)
}

// TestSQLiteTenantMetaPinLeavesNoScope pins the pin/read boundary: pinning a
// new tenant file is an explicit scoped transaction, and after it commits the
// scope table is empty, so reads run unscoped and a later unscoped write fails
// closed.
func TestSQLiteTenantMetaPinLeavesNoScope(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	controlPath := filepath.Join(dir, "guard-pin.db")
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
	st.Close()

	checkFile := func(stage string) {
		t.Helper()
		raw, err := sql.Open("sqlite", tenantFilePath(controlPath, tenant))
		if err != nil {
			t.Fatalf("%s: open raw tenant file: %v", stage, err)
		}
		defer raw.Close()
		var meta string
		if err := raw.QueryRow(`SELECT tenant_id FROM tenant_meta WHERE id = 1`).Scan(&meta); err != nil {
			t.Fatalf("%s: read tenant_meta: %v", stage, err)
		}
		if meta != tenant.String() {
			t.Fatalf("%s: tenant_meta = %q, want %q", stage, meta, tenant)
		}
		var scopeRows int64
		if err := raw.QueryRow(`SELECT count(*) FROM keel_scope`).Scan(&scopeRows); err != nil {
			t.Fatalf("%s: read keel_scope: %v", stage, err)
		}
		if scopeRows != 0 {
			t.Fatalf("%s: keel_scope rows = %d, want 0 (scope must not survive commit)", stage, scopeRows)
		}
	}
	checkFile("after first close")

	reopened := openSQLiteTestStore(t, controlPath)
	var cards int64
	if err := reopened.TenantRead(ctx, tenant, func(q TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT count(*) FROM task_cards WHERE tenant_id = $1`, tenant.String()).Scan(&cards)
	}); err != nil {
		t.Fatalf("unscoped read after reopen: %v", err)
	}
	if cards != 1 {
		t.Fatalf("task cards after reopen = %d, want 1", cards)
	}
	reopened.Close()
	checkFile("after read and close")
}

// TestSQLiteGuardCoversTableAddedAfterFirstOpen is the Store-level dynamic
// installation test: a table created directly in a tenant file after the first
// open (as a later migration would) is guarded by the next pool open, and the
// Store's scoped callbacks are rejected on it.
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

	raw, err := sql.Open("sqlite", tenantFilePath(controlPath, tenant))
	if err != nil {
		t.Fatalf("open raw tenant file: %v", err)
	}
	if _, err := raw.ExecContext(ctx,
		`CREATE TABLE future_placement (
			tenant_id TEXT NOT NULL,
			item_id   TEXT NOT NULL,
			PRIMARY KEY (tenant_id, item_id)
		)`); err != nil {
		raw.Close()
		t.Fatalf("create future table: %v", err)
	}
	raw.Close()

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
	err = reopened.TenantScoped(ctx, tenant, func(tx TenantTx) error {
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

// TestSQLiteGuardScopeUsesPinnedConnection pins the original failure mode:
// database/sql may pick a different pooled connection per Exec. A write path
// that issues several statements must keep them on one transaction, or the
// guard would reject the second statement for a missing scope. CreateSubmission
// inserts then reads in one callback; with a MaxOpenConns=1 tenant handle a
// non-pinned implementation would have to reuse the connection and would still
// lose the scope after autocommit.
func TestSQLiteGuardMultiStatementWriteStaysScoped(t *testing.T) {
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
		RequestID: "pinned-scope",
	})
	if err != nil {
		t.Fatalf("create submission: %v", err)
	}
	if !created || row.RequestID != "pinned-scope" {
		t.Fatalf("submission = %+v created=%v", row, created)
	}
	got, err := st.GetSubmissionByRequest(ctx, tenant, session, "pinned-scope")
	if err != nil {
		t.Fatalf("read submission: %v", err)
	}
	if got.SubmissionID != row.SubmissionID {
		t.Fatalf("submission id = %s, want %s", got.SubmissionID, row.SubmissionID)
	}
}
