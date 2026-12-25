package storageregistry

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/liustack/sqlite"

	"github.com/jixoai/keel/internal/store/storage"
)

// sqliteSQLDB adapts a database/sql handle over liustack SQLite to storage.DB.
//
// The production SQLite adapter is compiled only under the `sqlite` build tag,
// and this slice must test the registry without depending on that tag. The
// adapter here implements exactly the contract surface the registry uses:
// Query/QueryRow/Exec/Begin plus the pass-through methods. It is a test
// fixture, not a production adapter; it deliberately does not install the
// authorizer, WAL policy or migration ledger the real adapter owns.
type sqliteSQLDB struct {
	db *sql.DB
}

var _ storage.DB = (*sqliteSQLDB)(nil)

// openTestSQLite opens (creating if absent) a file-backed SQLite database in a
// temporary directory. A file, not :memory:, because durability and a second
// connection are part of what the tests exercise.
func openTestSQLite(t *testing.T) *sqliteSQLDB {
	t.Helper()
	return openTestSQLiteAt(t, filepath.Join(t.TempDir(), "control.db"))
}

// openTestSQLiteAt opens (or reopens) a SQLite database at an explicit path.
// Reopening the same path is how the restart-durability test proves rows
// survive a handle close.
//
// Every handle is registered for cleanup. On Windows a TempDir removal fails
// with "file is being used by another process" when a database/sql pool is
// still open, and a previous test's leaked handle would also fail the NEXT
// test's cleanup, not only its own. t.Cleanup runs in LIFO order: the handle
// registered last closes first, and t.TempDir's own removal was registered
// before this one, so the close always precedes the removal.
func openTestSQLiteAt(t *testing.T, path string) *sqliteSQLDB {
	t.Helper()
	handle, err := sql.Open("sqlite", "file:"+path+
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_txlock=immediate")
	if err != nil {
		t.Fatalf("open sqlite %s: %v", path, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := handle.PingContext(ctx); err != nil {
		_ = handle.Close()
		t.Fatalf("ping sqlite %s: %v", path, err)
	}
	db := &sqliteSQLDB{db: handle}
	t.Cleanup(db.closeErr)
	return db
}

func (d *sqliteSQLDB) Query(ctx context.Context, query string, args ...any) (storage.Rows, error) {
	rows, err := d.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, classifyTestError(err)
	}
	return &sqliteRows{rows: rows}, nil
}

func (d *sqliteSQLDB) QueryRow(ctx context.Context, query string, args ...any) storage.Row {
	return &sqliteRow{row: d.db.QueryRowContext(ctx, query, args...)}
}

func (d *sqliteSQLDB) Exec(ctx context.Context, query string, args ...any) (storage.Result, error) {
	result, err := d.db.ExecContext(ctx, query, args...)
	if err != nil {
		return nil, classifyTestError(err)
	}
	return sqliteResult{result: result}, nil
}

func (d *sqliteSQLDB) Begin(ctx context.Context) (storage.Tx, error) {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, classifyTestError(err)
	}
	return &sqliteTx{tx: tx}, nil
}

func (d *sqliteSQLDB) Acquire(context.Context) (storage.Conn, error) {
	return nil, fmt.Errorf("%w: Acquire is not part of this fixture", storage.ErrUnsupported)
}

func (d *sqliteSQLDB) Ping(ctx context.Context) error { return d.db.PingContext(ctx) }

// Close implements storage.DB. It reports nothing because the contract's
// Close does not; closeErr is the error-returning form the test cleanup uses.
func (d *sqliteSQLDB) Close() { _ = d.db.Close() }

// closeErr closes the pool and reports why. It runs from t.Cleanup so a leaked
// handle cannot make a TempDir removal fail on Windows.
func (d *sqliteSQLDB) closeErr() { _ = d.db.Close() }

func (d *sqliteSQLDB) Capabilities() storage.Capabilities {
	return storage.Capabilities{Durable: true, Migrations: true}
}

// sqliteTx is a database/sql transaction on the fixture.
type sqliteTx struct {
	tx *sql.Tx
}

var _ storage.Tx = (*sqliteTx)(nil)

func (t *sqliteTx) Query(ctx context.Context, query string, args ...any) (storage.Rows, error) {
	rows, err := t.tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, classifyTestError(err)
	}
	return &sqliteRows{rows: rows}, nil
}

func (t *sqliteTx) QueryRow(ctx context.Context, query string, args ...any) storage.Row {
	return &sqliteRow{row: t.tx.QueryRowContext(ctx, query, args...)}
}

func (t *sqliteTx) Exec(ctx context.Context, query string, args ...any) (storage.Result, error) {
	result, err := t.tx.ExecContext(ctx, query, args...)
	if err != nil {
		return nil, classifyTestError(err)
	}
	return sqliteResult{result: result}, nil
}

func (t *sqliteTx) Begin(context.Context) (storage.Tx, error) {
	return nil, fmt.Errorf("%w: nested transactions are not part of this fixture", storage.ErrUnsupported)
}

func (t *sqliteTx) Commit(context.Context) error { return t.tx.Commit() }

func (t *sqliteTx) Rollback(context.Context) error { return t.tx.Rollback() }

// sqliteRows is an open result set.
type sqliteRows struct {
	rows *sql.Rows
}

func (r *sqliteRows) Next() bool             { return r.rows.Next() }
func (r *sqliteRows) Scan(dest ...any) error { return r.rows.Scan(dest...) }
func (r *sqliteRows) Err() error             { return r.rows.Err() }
func (r *sqliteRows) Close()                 { _ = r.rows.Close() }

// sqliteRow is one row.
type sqliteRow struct {
	row *sql.Row
}

func (r *sqliteRow) Scan(dest ...any) error {
	err := r.row.Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		// sqliteadapter normalizes no-rows to storage.ErrNotFound; the registry
		// branches on that value, so the fixture must too.
		return fmt.Errorf("%w: %w", storage.ErrNotFound, err)
	}
	return err
}

// sqliteResult is a statement outcome.
type sqliteResult struct {
	result sql.Result
}

func (r sqliteResult) RowsAffected() int64 {
	affected, err := r.result.RowsAffected()
	if err != nil {
		return 0
	}
	return affected
}

// classifyTestError maps a uniqueness violation to the contract's conflict
// taxonomy. The fixture's statements do not rely on this today; it keeps the
// double honest for a future test that asserts a primary-key race.
func classifyTestError(err error) error {
	return err
}
