// Package storage is the dialect-neutral persistence contract beneath
// internal/store. It names the four operations a keel query needs (query,
// query-row, exec, begin), the checked-out connection a lock or a batch needs,
// and the normalized error taxonomy every adapter must produce.
//
// The package deliberately imports no driver. PostgreSQL lives behind
// internal/store/pgadapter; a SQLite adapter can be added without changing this
// file or any caller of the contract.
package storage

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Normalized errors. Callers may only branch on these four values; a
// backend-specific error is wrapped so errors.As still reaches it, but every
// decision in store code is made through errors.Is on this taxonomy.
var (
	// ErrNotFound reports that a query expected exactly one row and found none.
	ErrNotFound = errors.New("storage: not found")
	// ErrConflict reports a uniqueness or reference conflict with stored state.
	ErrConflict = errors.New("storage: conflict")
	// ErrTransient reports a failure that is safe to retry (serialization
	// failure, deadlock, busy lock, or a backend-specific retryable condition).
	ErrTransient = errors.New("storage: transient")
	// ErrUnsupported reports an operation or capability the selected backend
	// does not implement. It is returned before any data is mutated.
	ErrUnsupported = errors.New("storage: unsupported")
)

// Result is the outcome of one statement.
type Result interface {
	RowsAffected() int64
}

// Row is exactly one result row (the return of QueryRow).
type Row interface {
	Scan(dest ...any) error
}

// Rows is an open result set. Close must always be called; Err reports the
// failure that ended iteration, if any.
type Rows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
	Close()
}

// Queryer is the query surface shared by DB, Tx and Conn.
type Queryer interface {
	Query(ctx context.Context, sql string, args ...any) (Rows, error)
}

// RowQueryer is the single-row query surface shared by DB, Tx and Conn.
type RowQueryer interface {
	QueryRow(ctx context.Context, sql string, args ...any) Row
}

// Executor is the statement surface shared by DB, Tx and Conn.
type Executor interface {
	Exec(ctx context.Context, sql string, args ...any) (Result, error)
}

// Tx is one transaction. Begin starts a nested transaction (a savepoint on
// PostgreSQL); Commit and Rollback close only this level.
type Tx interface {
	Queryer
	RowQueryer
	Executor
	Begin(ctx context.Context) (Tx, error)
	Commit(ctx context.Context) error
	Rollback(ctx context.Context) error
}

// Conn is one checked-out connection. It is not a transaction; a caller that
// needs transactional semantics calls Begin. Release returns the connection to
// the backend's pool.
type Conn interface {
	Queryer
	RowQueryer
	Executor
	Begin(ctx context.Context) (Tx, error)
	Release()
}

// DB is a handle to one storage backend: a pool, a file, or a process-local
// database. It is safe for concurrent use.
type DB interface {
	Queryer
	RowQueryer
	Executor
	Begin(ctx context.Context) (Tx, error)
	// Acquire checks out one connection for session-scoped work such as
	// advisory locks or LISTEN. Callers must Release it.
	Acquire(ctx context.Context) (Conn, error)
	Ping(ctx context.Context) error
	Close()
	Capabilities() Capabilities
}

// Capabilities declares what an adapter can actually do. It is data, not an
// inference from the driver name: an assembly that needs a capability calls
// Require and fails closed with ErrUnsupported.
type Capabilities struct {
	// Durable means rows survive process restart.
	Durable bool
	// Migrations means the adapter owns and applies its schema idempotently.
	Migrations bool
	// RowLevelSecurity means the backend enforces tenant isolation in the
	// database itself (PostgreSQL RLS). False means isolation is the
	// repository's tenant predicates only.
	RowLevelSecurity bool
	// CrossProcessLeases means a lease/lock is visible to another process.
	CrossProcessLeases bool
	// ListenNotify means the backend can push change notifications to a
	// listener (PostgreSQL NOTIFY).
	ListenNotify bool
}

// Require returns an ErrUnsupported error naming every capability in need that
// the receiver does not declare. A nil result means the capability set is
// sufficient.
func (c Capabilities) Require(need Capabilities) error {
	missing := make([]string, 0, 5)
	if need.Durable && !c.Durable {
		missing = append(missing, "durable")
	}
	if need.Migrations && !c.Migrations {
		missing = append(missing, "migrations")
	}
	if need.RowLevelSecurity && !c.RowLevelSecurity {
		missing = append(missing, "row_level_security")
	}
	if need.CrossProcessLeases && !c.CrossProcessLeases {
		missing = append(missing, "cross_process_leases")
	}
	if need.ListenNotify && !c.ListenNotify {
		missing = append(missing, "listen_notify")
	}
	if len(missing) == 0 {
		return nil
	}
	return fmt.Errorf("%w: missing capabilities: %s", ErrUnsupported, strings.Join(missing, ", "))
}
