// Package pgadapter is the PostgreSQL implementation of the storage contract.
// It wraps a *pgxpool.Pool (and, for checked-out work, a *pgxpool.Conn) and is
// the only package in the store stack that classifies pgx/pgconn errors into
// the storage taxonomy.
//
// A SQLite adapter will implement the same interfaces; nothing here leaks into
// the contract or into callers that only use internal/store.
package pgadapter

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jixoai/keel/internal/store/storage"
)

// postgresCapabilities is what a PostgreSQL pool actually provides. All five
// are native features Keel relies on today (schema migrations, FORCE ROW LEVEL
// SECURITY, session advisory locks / leases, and LISTEN/NOTIFY).
var postgresCapabilities = storage.Capabilities{
	Durable:            true,
	Migrations:         true,
	RowLevelSecurity:   true,
	CrossProcessLeases: true,
	ListenNotify:       true,
}

// DB adapts one pgx pool to storage.DB.
type DB struct {
	pool *pgxpool.Pool
}

var _ storage.DB = (*DB)(nil)

// Wrap adapts a pgx pool. It does not take ownership beyond Close.
func Wrap(pool *pgxpool.Pool) *DB { return &DB{pool: pool} }

// Capabilities implements storage.DB.
func (d *DB) Capabilities() storage.Capabilities { return postgresCapabilities }

// Query implements storage.DB.
func (d *DB) Query(ctx context.Context, sql string, args ...any) (storage.Rows, error) {
	rows, err := d.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, Classify(err)
	}
	return &Rows{rows: rows}, nil
}

// QueryRow implements storage.DB.
func (d *DB) QueryRow(ctx context.Context, sql string, args ...any) storage.Row {
	return &Row{row: d.pool.QueryRow(ctx, sql, args...)}
}

// Exec implements storage.DB.
func (d *DB) Exec(ctx context.Context, sql string, args ...any) (storage.Result, error) {
	tag, err := d.pool.Exec(ctx, sql, args...)
	if err != nil {
		return nil, Classify(err)
	}
	return Result{tag: tag}, nil
}

// Begin implements storage.DB.
func (d *DB) Begin(ctx context.Context) (storage.Tx, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return nil, Classify(err)
	}
	return &Tx{tx: tx}, nil
}

// Acquire implements storage.DB.
func (d *DB) Acquire(ctx context.Context) (storage.Conn, error) {
	conn, err := d.pool.Acquire(ctx)
	if err != nil {
		return nil, Classify(err)
	}
	return &Conn{conn: conn}, nil
}

// Ping implements storage.DB.
func (d *DB) Ping(ctx context.Context) error {
	return Classify(d.pool.Ping(ctx))
}

// Close implements storage.DB.
func (d *DB) Close() {
	if d == nil || d.pool == nil {
		return
	}
	d.pool.Close()
}

// Tx adapts one pgx transaction (including a nested savepoint).
type Tx struct {
	tx pgx.Tx
}

var _ storage.Tx = (*Tx)(nil)

// WrapTx adapts a pgx transaction the caller already owns. The kernel uses it
// to hand its own pgx transaction to the store's blob-ref sink; it is the
// PostgreSQL-only seam of the contract between those two packages.
func WrapTx(tx pgx.Tx) storage.Tx { return &Tx{tx: tx} }

// Query implements storage.Tx.
func (t *Tx) Query(ctx context.Context, sql string, args ...any) (storage.Rows, error) {
	rows, err := t.tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, Classify(err)
	}
	return &Rows{rows: rows}, nil
}

// QueryRow implements storage.Tx.
func (t *Tx) QueryRow(ctx context.Context, sql string, args ...any) storage.Row {
	return &Row{row: t.tx.QueryRow(ctx, sql, args...)}
}

// Exec implements storage.Tx.
func (t *Tx) Exec(ctx context.Context, sql string, args ...any) (storage.Result, error) {
	tag, err := t.tx.Exec(ctx, sql, args...)
	if err != nil {
		return nil, Classify(err)
	}
	return Result{tag: tag}, nil
}

// Begin implements storage.Tx as a savepoint.
func (t *Tx) Begin(ctx context.Context) (storage.Tx, error) {
	nested, err := t.tx.Begin(ctx)
	if err != nil {
		return nil, Classify(err)
	}
	return &Tx{tx: nested}, nil
}

// Commit implements storage.Tx.
func (t *Tx) Commit(ctx context.Context) error { return Classify(t.tx.Commit(ctx)) }

// Rollback implements storage.Tx.
func (t *Tx) Rollback(ctx context.Context) error { return Classify(t.tx.Rollback(ctx)) }

// Conn adapts one checked-out pgx pool connection.
type Conn struct {
	conn *pgxpool.Conn
}

var _ storage.Conn = (*Conn)(nil)

// Query implements storage.Conn.
func (c *Conn) Query(ctx context.Context, sql string, args ...any) (storage.Rows, error) {
	rows, err := c.conn.Query(ctx, sql, args...)
	if err != nil {
		return nil, Classify(err)
	}
	return &Rows{rows: rows}, nil
}

// QueryRow implements storage.Conn.
func (c *Conn) QueryRow(ctx context.Context, sql string, args ...any) storage.Row {
	return &Row{row: c.conn.QueryRow(ctx, sql, args...)}
}

// Exec implements storage.Conn.
func (c *Conn) Exec(ctx context.Context, sql string, args ...any) (storage.Result, error) {
	tag, err := c.conn.Exec(ctx, sql, args...)
	if err != nil {
		return nil, Classify(err)
	}
	return Result{tag: tag}, nil
}

// Begin implements storage.Conn.
func (c *Conn) Begin(ctx context.Context) (storage.Tx, error) {
	tx, err := c.conn.Begin(ctx)
	if err != nil {
		return nil, Classify(err)
	}
	return &Tx{tx: tx}, nil
}

// Release implements storage.Conn.
func (c *Conn) Release() { c.conn.Release() }

// Rows adapts a pgx result set.
type Rows struct {
	rows pgx.Rows
}

var _ storage.Rows = (*Rows)(nil)

// Next implements storage.Rows.
func (r *Rows) Next() bool { return r.rows.Next() }

// Scan implements storage.Rows.
func (r *Rows) Scan(dest ...any) error { return Classify(r.rows.Scan(dest...)) }

// Err implements storage.Rows.
func (r *Rows) Err() error { return Classify(r.rows.Err()) }

// Close implements storage.Rows.
func (r *Rows) Close() { r.rows.Close() }

// Row adapts a pgx single row.
type Row struct {
	row pgx.Row
}

var _ storage.Row = (*Row)(nil)

// Scan implements storage.Row and normalizes pgx.ErrNoRows to
// storage.ErrNotFound.
func (r *Row) Scan(dest ...any) error { return Classify(r.row.Scan(dest...)) }

// Result adapts a pgconn command tag.
type Result struct {
	tag pgconn.CommandTag
}

var _ storage.Result = Result{}

// RowsAffected implements storage.Result.
func (r Result) RowsAffected() int64 { return r.tag.RowsAffected() }

// classifiedError attaches one normalized kind to a backend error while keeping
// the original cause in the chain, so errors.As still reaches *pgconn.PgError
// for PostgreSQL-only diagnostics and callers that need a finer code.
type classifiedError struct {
	kind  error
	cause error
}

func (e *classifiedError) Error() string {
	return e.kind.Error() + ": " + e.cause.Error()
}

func (e *classifiedError) Unwrap() []error { return []error{e.kind, e.cause} }

// Classify maps a PostgreSQL driver error to the storage taxonomy:
//
//	pgx.ErrNoRows          -> storage.ErrNotFound
//	23505 unique_violation -> storage.ErrConflict
//	40001 serialization    -> storage.ErrTransient
//	40P01 deadlock         -> storage.ErrTransient
//	55P03 lock_not_available -> storage.ErrTransient
//
// Everything else (including context cancellation and SQLSTATE codes the
// identity layer classifies itself, such as 23502/23514/22P02) is returned
// unchanged or wrapped with its cause preserved.
func Classify(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, storage.ErrNotFound) || errors.Is(err, storage.ErrConflict) ||
		errors.Is(err, storage.ErrTransient) || errors.Is(err, storage.ErrUnsupported) {
		return err
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return &classifiedError{kind: storage.ErrNotFound, cause: err}
	}
	if pgErr, ok := asPGError(err); ok {
		switch pgErr.Code {
		case "23505": // unique_violation
			return &classifiedError{kind: storage.ErrConflict, cause: err}
		case "40001", // serialization_failure
			"40P01", // deadlock_detected
			"55P03": // lock_not_available (statement/lock timeout)
			return &classifiedError{kind: storage.ErrTransient, cause: err}
		}
	}
	return err
}

func asPGError(err error) (*pgconn.PgError, bool) {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr, true
	}
	return nil, false
}

// IsForeignKeyViolation reports whether err carries SQLSTATE 23503. It exists
// because the blob-ref savepoint path must tell an FK race (a sweep deleted the
// blob) apart from a real failure; SQLite will express the same condition with
// its own code inside its adapter.
func IsForeignKeyViolation(err error) bool {
	pgErr, ok := asPGError(err)
	return ok && pgErr.Code == "23503"
}

// SQLState returns the PostgreSQL SQLSTATE carried by err, or "" when err is
// not a PgError. PostgreSQL-only escape hatch: the advisory-lock manager, the
// RLS migration and the identity error mapper use it for codes outside the
// four-value taxonomy. Phase 2 replaces them with adapter error predicates.
func SQLState(err error) string {
	if pgErr, ok := asPGError(err); ok {
		return pgErr.Code
	}
	return ""
}

// Pool returns the pgx pool behind db, and false when db is another adapter.
// PostgreSQL-only unwrap used by Store.PoolForTest (test fixtures) and by the
// store-owned PoolStats/ListenNotifications seams; production code never hands
// the pool to a caller.
func UnwrapPool(db storage.DB) (*pgxpool.Pool, bool) {
	pg, ok := db.(*DB)
	if !ok || pg == nil || pg.pool == nil {
		return nil, false
	}
	return pg.pool, true
}

// Conn returns the checked-out pgx connection behind c, and false for another
// adapter. PostgreSQL-only escape hatch for the session advisory-lock manager
// (it needs Hijack to destroy a poisoned connection).
func UnwrapConn(c storage.Conn) (*pgxpool.Conn, bool) {
	pg, ok := c.(*Conn)
	if !ok || pg == nil || pg.conn == nil {
		return nil, false
	}
	return pg.conn, true
}

// PGTx returns the pgx transaction behind tx, and false for another adapter.
// PostgreSQL-only escape hatch for SendBatch, which has no contract operation
// in Phase 0.
func UnwrapTx(tx storage.Tx) (pgx.Tx, bool) {
	pg, ok := tx.(*Tx)
	if !ok || pg == nil || pg.tx == nil {
		return nil, false
	}
	return pg.tx, true
}
