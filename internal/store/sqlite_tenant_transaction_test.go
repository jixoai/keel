//go:build sqlite

package store

// Tenant transaction handle tests: one live BEGIN IMMEDIATE transaction on
// exactly one tenant file, with an explicit Commit/Rollback and a Close that
// releases the tenant-pool reference. The contract pinned here:
//
//   - reads inside the handle see its own uncommitted writes;
//   - Commit persists (also across close/reopen) and Rollback discards;
//   - Commit/Rollback are idempotent, use-after-close is a typed error;
//   - Close rolls back an open transaction and is safe to defer;
//   - nil and unknown tenants fail closed without a handle;
//   - a read handle (TenantRead) does not take the writer lock.

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSQLiteTenantTransactionCommitPersists(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "tenant-tx.db")
	st := openSQLiteTestStore(t, path)
	tenant, session := mustCreateSQLiteScope(t, st)
	taskID := uuid.New()

	txn, err := st.BeginTenantTransaction(ctx, tenant)
	if err != nil {
		t.Fatalf("begin tenant transaction: %v", err)
	}
	if txn.TenantID() != tenant {
		t.Fatalf("TenantID = %s, want %s", txn.TenantID(), tenant)
	}
	if err := insertTenantScopedTaskCard(ctx, TenantTx{Tx: txn.tx, TenantID: tenant}, session, taskID, "from-handle"); err != nil {
		t.Fatalf("insert through handle: %v", err)
	}
	var visible int64
	if err := txn.QueryRow(ctx,
		`SELECT count(*) FROM task_cards WHERE tenant_id = $1 AND task_id = $2`,
		tenant.String(), taskID.String()).Scan(&visible); err != nil {
		t.Fatalf("read own write: %v", err)
	}
	if visible != 1 {
		t.Fatalf("own uncommitted row count = %d, want 1", visible)
	}
	if err := txn.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	// Commit is idempotent, and Rollback/Close after a commit are no-ops.
	if err := txn.Commit(ctx); err != nil {
		t.Fatalf("second commit = %v, want nil", err)
	}
	if err := txn.Rollback(ctx); err != nil {
		t.Fatalf("rollback after commit = %v, want nil", err)
	}
	if err := txn.Close(); err != nil {
		t.Fatalf("close after commit = %v, want nil", err)
	}
	// Use after close is typed, not a silent pooled-connection write.
	if _, err := txn.Exec(ctx, `DELETE FROM task_cards WHERE tenant_id = $1`, tenant.String()); !errors.Is(err, ErrTenantTransactionClosed) {
		t.Fatalf("exec after close = %v, want ErrTenantTransactionClosed", err)
	}
	if _, err := txn.Query(ctx, `SELECT 1`); !errors.Is(err, ErrTenantTransactionClosed) {
		t.Fatalf("query after close = %v, want ErrTenantTransactionClosed", err)
	}
	if err := txn.QueryRow(ctx, `SELECT 1`).Scan(new(int64)); !errors.Is(err, ErrTenantTransactionClosed) {
		t.Fatalf("query row after close = %v, want ErrTenantTransactionClosed", err)
	}

	// The row survives a close/reopen of the whole store.
	st.Close()
	reopened := openSQLiteTestStore(t, path)
	var persisted int64
	if err := reopened.TenantRead(ctx, tenant, func(q TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT count(*) FROM task_cards WHERE tenant_id = $1 AND task_id = $2`,
			tenant.String(), taskID.String()).Scan(&persisted)
	}); err != nil {
		t.Fatalf("read after reopen: %v", err)
	}
	if persisted != 1 {
		t.Fatalf("persisted row count after reopen = %d, want 1", persisted)
	}
}

func TestSQLiteTenantTransactionRollbackAndCloseDiscard(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "tenant-tx-rollback.db"))
	tenant, session := mustCreateSQLiteScope(t, st)

	rolledBack := uuid.New()
	txn, err := st.BeginTenantTransaction(ctx, tenant)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := insertTenantScopedTaskCard(ctx, TenantTx{Tx: txn.tx, TenantID: tenant}, session, rolledBack, "rolled-back"); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if err := txn.Rollback(ctx); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if err := txn.Rollback(ctx); err != nil {
		t.Fatalf("second rollback = %v, want nil", err)
	}

	closed := uuid.New()
	txn, err = st.BeginTenantTransaction(ctx, tenant)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := insertTenantScopedTaskCard(ctx, TenantTx{Tx: txn.tx, TenantID: tenant}, session, closed, "closed"); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if err := txn.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if err := txn.Close(); err != nil {
		t.Fatalf("second close = %v, want nil", err)
	}

	var count int64
	if err := st.TenantRead(ctx, tenant, func(q TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT count(*) FROM task_cards WHERE tenant_id = $1 AND task_id IN ($2, $3)`,
			tenant.String(), rolledBack.String(), closed.String()).Scan(&count)
	}); err != nil {
		t.Fatalf("read: %v", err)
	}
	if count != 0 {
		t.Fatalf("discarded rows = %d, want 0", count)
	}
}

func TestSQLiteTenantTransactionFailsClosed(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "tenant-tx-refuse.db"))

	if _, err := st.BeginTenantTransaction(ctx, uuid.Nil); !errors.Is(err, ErrNoTenantScope) {
		t.Fatalf("nil tenant = %v, want ErrNoTenantScope", err)
	}
	unknown := uuid.New()
	if _, err := st.BeginTenantTransaction(ctx, unknown); !errors.Is(err, ErrNoTenant) {
		t.Fatalf("unknown tenant = %v, want ErrNoTenant", err)
	}
	if err := st.TenantRead(ctx, uuid.Nil, func(TenantQuerier) error { return nil }); !errors.Is(err, ErrNoTenantScope) {
		t.Fatalf("read nil tenant = %v, want ErrNoTenantScope", err)
	}
	if err := st.TenantRead(ctx, unknown, func(TenantQuerier) error { return nil }); !errors.Is(err, ErrNoTenant) {
		t.Fatalf("read unknown tenant = %v, want ErrNoTenant", err)
	}
	if err := st.TenantRead(ctx, unknown, nil); err == nil {
		t.Fatal("nil callback must fail")
	}
}

func TestSQLiteTenantReadDoesNotTakeWriterLock(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "tenant-read.db"))
	tenant, session := mustCreateSQLiteScope(t, st)
	if err := st.TenantScoped(ctx, tenant, func(tx TenantTx) error {
		return insertTenantScopedTaskCard(ctx, tx, session, uuid.New(), "visible")
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	// Hold the writer lock through an open transaction handle, then prove a
	// TenantRead on the same file still completes (WAL read, no BEGIN
	// IMMEDIATE). A read that took the writer lock would block until the
	// heading transaction ends.
	writer, err := st.BeginTenantTransaction(ctx, tenant)
	if err != nil {
		t.Fatalf("begin writer: %v", err)
	}
	defer writer.Close()
	if _, err := writer.Exec(ctx,
		`INSERT INTO task_cards (tenant_id, session_id, task_id, title, status, origin,
		                         origin_seq, created_seq, updated_seq, closed_seq, created_at, updated_at)
		 VALUES ($1,$2,$3,'uncommitted','open','session',0,1,1,0,$4,$4)`,
		tenant.String(), session.String(), uuid.New().String(), time.Now().UnixMicro()); err != nil {
		t.Fatalf("write while holding lock: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		done <- st.TenantRead(ctx, tenant, func(q TenantQuerier) error {
			var count int64
			return q.QueryRow(ctx,
				`SELECT count(*) FROM task_cards WHERE tenant_id = $1`, tenant.String()).Scan(&count)
		})
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("tenant read: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("TenantRead blocked behind the open writer transaction")
	}
}
