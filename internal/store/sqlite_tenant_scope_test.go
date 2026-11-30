//go:build sqlite

package store

// TenantScoped on SQLite: one BEGIN IMMEDIATE transaction on exactly one
// tenant file. The tests pin the properties this slice claims:
//
//   - commit persists (also across close/reopen) and rollback discards;
//   - reads inside fn see fn's own uncommitted writes;
//   - a tenant transaction is confined to one file (ATTACH is denied), and a
//     predicate-free scan inside it sees only that tenant's rows;
//   - unknown tenants fail closed with ErrNoTenant and a nil tenant with
//     ErrNoTenantScope, without running fn or creating a file;
//   - a provisioned but never-opened tenant works on first use (opening and
//     initializing the file happens before fn; a failed fn leaves it);
//   - concurrent writers serialize through SQLite's writer lock, so a
//     read-then-write inside fn cannot lose an update, and each file holds
//     only its own rows.
//
// The caller writes the explicit tenant_id predicate in every statement, as on
// PostgreSQL; the file's immutable main.tenant_meta identity and its row
// triggers are the database backstop, not a replacement for the predicate.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// insertTenantScopedTaskCard is the write shape a TenantScoped caller uses:
// the tenant file comes from the scope and the SQL still names tenant_id.
func insertTenantScopedTaskCard(ctx context.Context, tx TenantTx, sessionID, taskID uuid.UUID, title string) error {
	now := microsNow()
	_, err := tx.Exec(ctx,
		`INSERT INTO task_cards (tenant_id, session_id, task_id, title, status,
		                         origin, origin_seq, created_seq, updated_seq, closed_seq, created_at, updated_at)
		 VALUES ($1,$2,$3,$4,'open','session',0,1,1,0,$5,$5)`,
		tx.TenantID.String(), sessionID.String(), taskID.String(), title, now)
	return err
}

func countTenantFileTaskCards(t *testing.T, st *Store, tenantID uuid.UUID) int64 {
	t.Helper()
	ctx := context.Background()
	db, release, err := sqliteBackendOf(t, st).tenantDB(ctx, tenantID)
	if err != nil {
		t.Fatalf("open tenant file %s: %v", tenantID, err)
	}
	defer release()
	var own int64
	if err := db.QueryRow(ctx,
		`SELECT count(*) FROM task_cards WHERE tenant_id = $1`, tenantID.String()).Scan(&own); err != nil {
		t.Fatalf("count own rows in %s: %v", tenantID, err)
	}
	return own
}

func TestSQLiteTenantScopedCommitRollbackAndReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "tenant-scope.db")
	st := openSQLiteTestStore(t, path)
	tenant, session := mustCreateSQLiteScope(t, st)
	taskID := uuid.New()

	// Commit: the transaction handle sees its own write; BeginTenant asserted
	// the file's tenant_meta and the caller keeps its tenant_id predicate.
	if err := st.TenantScoped(ctx, tenant, func(tx TenantTx) error {
		if tx.TenantID != tenant {
			return fmt.Errorf("TenantID = %s, want %s", tx.TenantID, tenant)
		}
		if err := insertTenantScopedTaskCard(ctx, tx, session, taskID, "committed"); err != nil {
			return err
		}
		var count int64
		var title string
		if err := tx.QueryRow(ctx,
			`SELECT count(*), COALESCE(MAX(title), '') FROM task_cards
			  WHERE tenant_id = $1 AND task_id = $2`,
			tenant.String(), taskID.String()).Scan(&count, &title); err != nil {
			return err
		}
		if count != 1 || title != "committed" {
			return fmt.Errorf("read-your-writes = %d row(s), title %q", count, title)
		}
		return nil
	}); err != nil {
		t.Fatalf("commit scope: %v", err)
	}
	row, err := st.GetTaskCardRow(ctx, tenant, session, taskID)
	if err != nil || row.Title != "committed" {
		t.Fatalf("committed card = %+v err=%v", row, err)
	}

	// Rollback: a caller error discards the write, even though the transaction
	// itself saw it first.
	rollbackID := uuid.New()
	callerErr := errors.New("caller aborts the tenant transaction")
	err = st.TenantScoped(ctx, tenant, func(tx TenantTx) error {
		if err := insertTenantScopedTaskCard(ctx, tx, session, rollbackID, "rolled back"); err != nil {
			return err
		}
		var count int64
		if err := tx.QueryRow(ctx,
			`SELECT count(*) FROM task_cards WHERE tenant_id = $1 AND task_id = $2`,
			tenant.String(), rollbackID.String()).Scan(&count); err != nil {
			return err
		}
		if count != 1 {
			return fmt.Errorf("uncommitted row not visible inside its transaction: %d", count)
		}
		return callerErr
	})
	if !errors.Is(err, callerErr) {
		t.Fatalf("rollback scope = %v, want the caller error unchanged", err)
	}
	if _, err := st.GetTaskCardRow(ctx, tenant, session, rollbackID); !errors.Is(err, ErrTaskCardNotFound) {
		t.Fatalf("rolled-back card = %v, want ErrTaskCardNotFound", err)
	}

	// A statement error also rolls back: the transaction must not leave a
	// partially written row behind.
	if err := st.TenantScoped(ctx, tenant, func(tx TenantTx) error {
		if err := insertTenantScopedTaskCard(ctx, tx, session, rollbackID, "statement error"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO no_such_table (tenant_id) VALUES ($1)`, tenant.String())
		return err
	}); err == nil {
		t.Fatal("a statement error inside TenantScoped was swallowed")
	}
	if _, err := st.GetTaskCardRow(ctx, tenant, session, rollbackID); !errors.Is(err, ErrTaskCardNotFound) {
		t.Fatalf("card after statement error = %v, want ErrTaskCardNotFound", err)
	}

	st.Close()
	if err := st.CloseError(); err != nil {
		t.Fatalf("close error: %v", err)
	}

	// Reopen: the committed row survives, the rolled-back ones do not, and the
	// tenant handle was returned to the LRU rather than leaked.
	st = openSQLiteTestStore(t, path)
	got, err := st.GetTaskCardRow(ctx, tenant, session, taskID)
	if err != nil || got.Title != "committed" {
		t.Fatalf("card after reopen = %+v err=%v", got, err)
	}
	if _, err := st.GetTaskCardRow(ctx, tenant, session, rollbackID); !errors.Is(err, ErrTaskCardNotFound) {
		t.Fatalf("rolled-back card survived reopen: %v", err)
	}
	if open := sqliteBackendOf(t, st).openTenantFiles(); open != 1 {
		t.Fatalf("open tenant files after reopen = %d, want 1", open)
	}
}

func TestSQLiteTenantScopedIsolationAndFailClosed(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "tenant-scope-isolation.db")
	st := openSQLiteTestStore(t, path)

	tenantA, sessionA := mustCreateSQLiteScope(t, st)
	tenantB, sessionB := mustCreateSQLiteScope(t, st)
	taskA, taskB := uuid.New(), uuid.New()
	if err := st.TenantScoped(ctx, tenantA, func(tx TenantTx) error {
		return insertTenantScopedTaskCard(ctx, tx, sessionA, taskA, "tenant-a")
	}); err != nil {
		t.Fatalf("tenant A write: %v", err)
	}
	if err := st.TenantScoped(ctx, tenantB, func(tx TenantTx) error {
		return insertTenantScopedTaskCard(ctx, tx, sessionB, taskB, "tenant-b")
	}); err != nil {
		t.Fatalf("tenant B write: %v", err)
	}

	// Inside A's scope a predicate-free scan is still only A's file: one card,
	// and B's card is absent even with an explicit predicate for it.
	if err := st.TenantScoped(ctx, tenantA, func(tx TenantTx) error {
		var total, own, foreign int64
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM task_cards`).Scan(&total); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx,
			`SELECT count(*) FROM task_cards WHERE tenant_id = $1 AND task_id = $2`,
			tenantA.String(), taskA.String()).Scan(&own); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx,
			`SELECT count(*) FROM task_cards WHERE tenant_id = $1 AND task_id = $2`,
			tenantB.String(), taskB.String()).Scan(&foreign); err != nil {
			return err
		}
		if total != 1 || own != 1 || foreign != 0 {
			return fmt.Errorf("tenant A view: total=%d own=%d foreign=%d", total, own, foreign)
		}
		return nil
	}); err != nil {
		t.Fatalf("tenant A scope: %v", err)
	}

	// File-level proof: A's file holds only A's row and B's file only B's.
	for _, tc := range []struct {
		name        string
		tenant      uuid.UUID
		foreignTask uuid.UUID
	}{
		{"A", tenantA, taskB},
		{"B", tenantB, taskA},
	} {
		db, release, err := sqliteBackendOf(t, st).tenantDB(ctx, tc.tenant)
		if err != nil {
			t.Fatalf("open %s file: %v", tc.name, err)
		}
		var own, foreign int64
		if err := db.QueryRow(ctx,
			`SELECT count(*) FROM task_cards WHERE tenant_id = $1`, tc.tenant.String()).Scan(&own); err != nil {
			release()
			t.Fatalf("count %s own rows: %v", tc.name, err)
		}
		if err := db.QueryRow(ctx,
			`SELECT count(*) FROM task_cards WHERE task_id = $1`, tc.foreignTask.String()).Scan(&foreign); err != nil {
			release()
			t.Fatalf("count %s foreign rows: %v", tc.name, err)
		}
		release()
		if own != 1 || foreign != 0 {
			t.Fatalf("tenant %s file: own=%d foreign=%d, want 1/0", tc.name, own, foreign)
		}
	}

	// A cross-tenant write from B's scope cannot reach A's row: the update
	// matches zero rows in B's file and A's row is unchanged.
	if err := st.TenantScoped(ctx, tenantB, func(tx TenantTx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE task_cards SET title = 'hijacked' WHERE tenant_id = $1 AND task_id = $2`,
			tenantA.String(), taskA.String())
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 0 {
			return fmt.Errorf("cross-tenant update affected %d rows", tag.RowsAffected())
		}
		return nil
	}); err != nil {
		t.Fatalf("cross-tenant update: %v", err)
	}
	if row, err := st.GetTaskCardRow(ctx, tenantA, sessionA, taskA); err != nil || row.Title != "tenant-a" {
		t.Fatalf("tenant A row after cross-tenant update = %+v err=%v", row, err)
	}

	// Nil tenant: ErrNoTenantScope and fn never runs.
	ran := false
	if err := st.TenantScoped(ctx, uuid.Nil, func(TenantTx) error {
		ran = true
		return nil
	}); !errors.Is(err, ErrNoTenantScope) {
		t.Fatalf("nil tenant = %v, want ErrNoTenantScope", err)
	}
	if ran {
		t.Fatal("nil tenant ran the scoped callback")
	}

	// Unknown tenant: ErrNoTenant, fn never runs, and no file is created.
	unknown := uuid.New()
	if err := st.TenantScoped(ctx, unknown, func(TenantTx) error {
		ran = true
		return nil
	}); !errors.Is(err, ErrNoTenant) {
		t.Fatalf("unknown tenant = %v, want ErrNoTenant", err)
	}
	if ran {
		t.Fatal("unknown tenant ran the scoped callback")
	}
	if _, err := os.Stat(filepath.Join(path+".tenants", unknown.String()+".db")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unknown tenant created a file (stat = %v)", err)
	}

	// Unroutable tenant: a tenants row without its catalog row is the
	// "uninitialized" state. It must fail closed with ErrNoTenant instead of
	// guessing a file name.
	unroutable := uuid.New()
	if created, err := st.CreateTenantReport(ctx, unroutable, "unroutable"); err != nil || !created {
		t.Fatalf("provision unroutable tenant: created=%v err=%v", created, err)
	}
	if _, err := st.ControlDB().Exec(ctx,
		`DELETE FROM tenant_databases WHERE tenant_id = $1`, unroutable.String()); err != nil {
		t.Fatalf("remove unroutable catalog row: %v", err)
	}
	ran = false
	if err := st.TenantScoped(ctx, unroutable, func(TenantTx) error {
		ran = true
		return nil
	}); !errors.Is(err, ErrNoTenant) {
		t.Fatalf("unroutable tenant = %v, want ErrNoTenant", err)
	}
	if ran {
		t.Fatal("unroutable tenant ran the scoped callback")
	}
	if _, err := os.Stat(filepath.Join(path+".tenants", unroutable.String()+".db")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unroutable tenant created a file (stat = %v)", err)
	}

	// A provisioned tenant whose file was never opened is initialized by the
	// first transaction; it is not an unknown tenant.
	freshTenant, freshSession := uuid.New(), uuid.New()
	if created, err := st.CreateTenantReport(ctx, freshTenant, "first-use"); err != nil || !created {
		t.Fatalf("provision fresh tenant: created=%v err=%v", created, err)
	}
	var initialized int64
	if err := st.ControlDB().QueryRow(ctx,
		`SELECT initialized FROM tenant_databases WHERE tenant_id = $1`,
		freshTenant.String()).Scan(&initialized); err != nil {
		t.Fatalf("read catalog row: %v", err)
	}
	if initialized != 0 {
		t.Fatalf("fresh tenant catalog initialized = %d, want 0 before first use", initialized)
	}
	if err := st.TenantScoped(ctx, freshTenant, func(tx TenantTx) error {
		now := microsNow()
		_, err := tx.Exec(ctx,
			`INSERT INTO sessions (tenant_id, session_id, next_seq, state, created_at, updated_at)
			 VALUES ($1,$2,1,'active',$3,$3)`,
			freshTenant.String(), freshSession.String(), now)
		return err
	}); err != nil {
		t.Fatalf("first-use tenant transaction: %v", err)
	}
	if err := st.ControlDB().QueryRow(ctx,
		`SELECT initialized FROM tenant_databases WHERE tenant_id = $1`,
		freshTenant.String()).Scan(&initialized); err != nil {
		t.Fatalf("read catalog row after first use: %v", err)
	}
	if initialized != 1 {
		t.Fatalf("fresh tenant catalog initialized = %d, want 1 after first use", initialized)
	}
	if _, err := st.GetSessionOwnership(ctx, freshTenant, freshSession); err != nil {
		t.Fatalf("first-use session = %v", err)
	}
}

func TestSQLiteTenantScopedDeniesAttach(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "tenant-scope-attach.db")
	st := openSQLiteTestStore(t, path)
	tenant, _ := mustCreateSQLiteScope(t, st)
	err := st.TenantScoped(ctx, tenant, func(tx TenantTx) error {
		_, err := tx.Exec(ctx, `ATTACH DATABASE $1 AS other`, path)
		return err
	})
	if err == nil {
		t.Fatal("ATTACH inside a tenant scope succeeded; the file boundary is bypassable")
	}
}

func TestSQLiteTenantScopedPanicRollsBackAndPropagates(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "tenant-scope-panic.db"))
	tenant, session := mustCreateSQLiteScope(t, st)
	taskID := uuid.New()

	func() {
		defer func() {
			switch recovered := recover(); recovered {
			case nil:
				t.Fatal("TenantScoped swallowed the panic")
			case "boom":
				// Expected: the panic propagated.
			default:
				t.Fatalf("recovered %v, want boom", recovered)
			}
		}()
		_ = st.TenantScoped(ctx, tenant, func(tx TenantTx) error {
			if err := insertTenantScopedTaskCard(ctx, tx, session, taskID, "panic"); err != nil {
				return err
			}
			panic("boom")
		})
	}()

	if _, err := st.GetTaskCardRow(ctx, tenant, session, taskID); !errors.Is(err, ErrTaskCardNotFound) {
		t.Fatalf("card after panic = %v, want ErrTaskCardNotFound", err)
	}
	// The deferred rollback and release ran during the unwind: the next scope
	// can take the writer lock again instead of timing out on a leaked one.
	if err := st.TenantScoped(ctx, tenant, func(tx TenantTx) error {
		var count int64
		return tx.QueryRow(ctx,
			`SELECT count(*) FROM task_cards WHERE tenant_id = $1`, tenant.String()).Scan(&count)
	}); err != nil {
		t.Fatalf("scope after panic: %v", err)
	}
}

func TestSQLiteTenantScopedConcurrentWritersSerialize(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	path := filepath.Join(t.TempDir(), "tenant-scope-concurrent.db")
	st := openSQLiteTestStore(t, path)
	tenantA, sessionA := mustCreateSQLiteScope(t, st)
	tenantB, sessionB := mustCreateSQLiteScope(t, st)

	const perTenant = 6
	type writer struct {
		tenant  uuid.UUID
		session uuid.UUID
	}
	writers := make([]writer, 0, perTenant*2)
	for i := 0; i < perTenant; i++ {
		writers = append(writers, writer{tenantA, sessionA}, writer{tenantB, sessionB})
	}

	start := make(chan struct{})
	errs := make(chan error, len(writers))
	var wg sync.WaitGroup
	for _, w := range writers {
		w := w
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs <- st.TenantScoped(ctx, w.tenant, func(tx TenantTx) error {
				var next int64
				if err := tx.QueryRow(ctx,
					`SELECT next_seq FROM sessions WHERE tenant_id = $1 AND session_id = $2`,
					w.tenant.String(), w.session.String()).Scan(&next); err != nil {
					return err
				}
				// Widen the read -> write window. Without BEGIN IMMEDIATE two
				// writers would read the same `next` and one increment would be
				// lost.
				time.Sleep(2 * time.Millisecond)
				if _, err := tx.Exec(ctx,
					`UPDATE sessions SET next_seq = $3 WHERE tenant_id = $1 AND session_id = $2`,
					w.tenant.String(), w.session.String(), next+1); err != nil {
					return err
				}
				return insertTenantScopedTaskCard(ctx, tx, w.session, uuid.New(), "concurrent")
			})
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent TenantScoped writer: %v", err)
		}
	}

	// The counter proves the writers serialized per file: every increment
	// observed the previous committed value.
	for _, tc := range []struct {
		name    string
		tenant  uuid.UUID
		session uuid.UUID
	}{
		{"A", tenantA, sessionA},
		{"B", tenantB, sessionB},
	} {
		var next int64
		if err := st.TenantScoped(ctx, tc.tenant, func(tx TenantTx) error {
			return tx.QueryRow(ctx,
				`SELECT next_seq FROM sessions WHERE tenant_id = $1 AND session_id = $2`,
				tc.tenant.String(), tc.session.String()).Scan(&next)
		}); err != nil {
			t.Fatalf("read tenant %s counter: %v", tc.name, err)
		}
		if want := int64(1 + perTenant); next != want {
			t.Fatalf("tenant %s next_seq = %d, want %d (lost update)", tc.name, next, want)
		}
	}

	// No transaction crossed files: each tenant file holds exactly its own
	// writer's rows.
	for _, tc := range []struct {
		name   string
		tenant uuid.UUID
		other  uuid.UUID
	}{
		{"A", tenantA, tenantB},
		{"B", tenantB, tenantA},
	} {
		own := countTenantFileTaskCards(t, st, tc.tenant)
		if own != perTenant {
			t.Fatalf("tenant %s file has %d own rows, want %d", tc.name, own, perTenant)
		}
		db, release, err := sqliteBackendOf(t, st).tenantDB(ctx, tc.tenant)
		if err != nil {
			t.Fatalf("open tenant %s file: %v", tc.name, err)
		}
		var foreign int64
		err = db.QueryRow(ctx,
			`SELECT count(*) FROM task_cards WHERE tenant_id = $1`, tc.other.String()).Scan(&foreign)
		release()
		if err != nil {
			t.Fatalf("count foreign rows in tenant %s file: %v", tc.name, err)
		}
		if foreign != 0 {
			t.Fatalf("tenant %s file holds %d foreign rows", tc.name, foreign)
		}
	}
}
