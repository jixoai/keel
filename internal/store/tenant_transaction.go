// Tenant transaction and read handles (SQLite-only).
//
// TenantScoped is callback-shaped: it owns the transaction for the duration of
// one function call. That is enough for a request handler, but not for a
// caller that must hold one live transaction across several calls (the
// kernel's SessionTxn: lock the session row, read it, decide, append, commit).
// BeginTenantTransaction returns that handle: one checked-out tenant file, one
// BEGIN IMMEDIATE transaction, explicit Commit/Rollback and a Close that
// releases the tenant-pool reference.
//
// The handle is deliberately narrow. It exposes Query/QueryRow/Exec on the
// transaction (never the raw storage.Tx), so a caller cannot start a nested
// transaction or reach another file. BeginTenant asserts the file's immutable
// tenant_meta on the transaction's connection, and guard triggers compare every
// row to main.tenant_meta, so raw SQL on the handle cannot write another
// tenant's row. The runtime connection's authorizer denies main-schema DDL and
// tenant_meta writes, so the handle cannot drop or replace that authority. The
// caller keeps its explicit tenant_id predicate exactly as on PostgreSQL. A nil
// tenant fails with ErrNoTenantScope; an unknown tenant fails with ErrNoTenant
// before a file is created. PostgreSQL has no equivalent handle (its kernel log
// keeps PGStore), so these entry points fail closed with ErrUnsupported there.
//
// TenantRead is the matching read-only entry point: a reference-counted handle
// to one tenant file without a transaction. SQLite's DSN opens every
// transaction as BEGIN IMMEDIATE (the writer lock is the sequence-allocation
// serialization point), so using a transaction for a read would serialize it
// against every writer. TenantRead lets the kernel's Lookup path stay a WAL
// read, matching PGStore's non-transactional Query/QueryRow reads.
//
// Both entry points are fronted by the per-tenant write coordinator
// (sqlite_write_coordinator.go): a writer queues in Go, takes the tenant's slot,
// then starts BEGIN IMMEDIATE. The handle releases the slot from
// Commit/Rollback/Close, so a caller canceled while queued returns ctx.Err
// without a transaction and a panic in TenantScoped cannot strand the slot.
package store

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// ErrTenantTransactionClosed reports an operation on a tenant transaction that
// has already been committed, rolled back or closed. Commit and Rollback are
// idempotent (a repeated call is a no-op); Query, QueryRow and Exec are not:
// they return this typed error so a use-after-close cannot silently run on a
// pooled connection.
var ErrTenantTransactionClosed = errors.New("store: tenant transaction is closed")

// TenantQuerier is the query-only surface of exactly one tenant database. A
// TenantRead callback receives it; the interface has no Exec/Begin, but the
// callback is trusted Go code, so it must not type-assert the handle back to a
// writable storage.DB.
type TenantQuerier interface {
	storage.Queryer
	storage.RowQueryer
}

// TenantTransaction is one live transaction on exactly one tenant file. It is
// not safe for concurrent use by multiple goroutines: like a database/sql
// transaction it belongs to one logical operation. Commit and Rollback are
// serialized internally and are safe to defer.
//
// The handle intentionally exposes Commit/Rollback because it owns a live
// transaction; it does not expose Begin or the raw storage.Tx. Exec remains a
// raw SQL surface, but the guarded connection's authorizer denies main-schema
// DDL, tenant_meta writes and writable_schema, so a callback cannot replace the
// guard. The residual trust is Go-level: callers are trusted not to close the
// Store under the transaction, leak the handle, or bypass the Store APIs
// entirely; those are resource/lifecycle issues, not tenant-identity bypasses.
type TenantTransaction struct {
	tx       storage.Tx
	tenantID uuid.UUID
	release  func()

	mu       sync.Mutex
	done     bool
	released sync.Once
}

// newTenantTransaction wraps an open tenant transaction. release is the tenant
// pool's reference release; it runs exactly once, when the transaction ends.
func newTenantTransaction(tx storage.Tx, tenantID uuid.UUID, release func()) *TenantTransaction {
	return &TenantTransaction{tx: tx, tenantID: tenantID, release: release}
}

// TenantID reports the tenant whose file this transaction holds. Every
// statement must still carry its own tenant_id predicate.
func (t *TenantTransaction) TenantID() uuid.UUID {
	if t == nil {
		return uuid.Nil
	}
	return t.tenantID
}

// Query runs a read inside the transaction. It returns
// ErrTenantTransactionClosed after Commit/Rollback/Close.
func (t *TenantTransaction) Query(ctx context.Context, sql string, args ...any) (storage.Rows, error) {
	if err := t.checkOpen(); err != nil {
		return nil, err
	}
	return t.tx.Query(ctx, sql, args...)
}

// QueryRow runs a single-row read inside the transaction. When the transaction
// is closed the returned row carries ErrTenantTransactionClosed from Scan
// (QueryRow itself cannot return an error).
func (t *TenantTransaction) QueryRow(ctx context.Context, sql string, args ...any) storage.Row {
	if err := t.checkOpen(); err != nil {
		return closedTenantRow{err: err}
	}
	return t.tx.QueryRow(ctx, sql, args...)
}

// Exec runs a statement inside the transaction. It returns
// ErrTenantTransactionClosed after Commit/Rollback/Close.
func (t *TenantTransaction) Exec(ctx context.Context, sql string, args ...any) (storage.Result, error) {
	if err := t.checkOpen(); err != nil {
		return nil, err
	}
	return t.tx.Exec(ctx, sql, args...)
}

func (t *TenantTransaction) checkOpen() error {
	if t == nil {
		return ErrTenantTransactionClosed
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.done {
		return ErrTenantTransactionClosed
	}
	return nil
}

// Commit applies the transaction and releases the tenant-pool reference. A
// second call is a no-op (idempotent), including after Rollback/Close.
func (t *TenantTransaction) Commit(ctx context.Context) error {
	if t == nil {
		return ErrTenantTransactionClosed
	}
	t.mu.Lock()
	if t.done {
		t.mu.Unlock()
		return nil
	}
	t.done = true
	tx := t.tx
	t.mu.Unlock()
	defer t.releaseRef()
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("store: commit tenant transaction: %w", err)
	}
	return nil
}

// Rollback discards the transaction and releases the tenant-pool reference. A
// second call, and a call after Commit, is a no-op (idempotent).
func (t *TenantTransaction) Rollback(ctx context.Context) error {
	if t == nil {
		return ErrTenantTransactionClosed
	}
	t.mu.Lock()
	if t.done {
		t.mu.Unlock()
		return nil
	}
	t.done = true
	tx := t.tx
	t.mu.Unlock()
	defer t.releaseRef()
	if err := tx.Rollback(ctx); err != nil {
		return fmt.Errorf("store: rollback tenant transaction: %w", err)
	}
	return nil
}

// Close ends the transaction if it is still open (rollback) and releases the
// tenant-pool reference. It is idempotent and safe to defer: after an explicit
// Commit it only releases the already-released reference again (a no-op).
func (t *TenantTransaction) Close() error {
	if t == nil {
		return nil
	}
	return t.Rollback(context.Background())
}

func (t *TenantTransaction) releaseRef() {
	if t.release == nil {
		return
	}
	t.released.Do(t.release)
}

// closedTenantRow carries the use-after-close error out of QueryRow, whose
// signature has no error return.
type closedTenantRow struct{ err error }

// Scan implements storage.Row.
func (r closedTenantRow) Scan(...any) error { return r.err }

// BeginTenantTransaction opens one BEGIN IMMEDIATE transaction on exactly one
// tenant file and returns a handle that stays live across calls. It is the
// SQLite-only seam a caller needs when a callback-shaped TenantScoped cannot
// work (one live transaction, multiple calls). It takes the tenant's FIFO
// write slot before BEGIN; the handle releases it on Commit/Rollback/Close, and
// a caller canceled while queued gets ctx.Err without a transaction. The caller
// must Commit or Rollback; Close is the deferred safety net.
//
// A nil tenant is ErrNoTenantScope. An unknown or uncatalogued tenant fails
// closed with ErrNoTenant before a file is created. PostgreSQL (and a default
// build without the sqlite tag) fails with ErrUnsupported: PG callers use
// PGStore over the control-database handle instead.
func (s *Store) BeginTenantTransaction(ctx context.Context, tenantID uuid.UUID) (*TenantTransaction, error) {
	if tenantID == uuid.Nil {
		return nil, ErrNoTenantScope
	}
	if s == nil || s.sqlite == nil {
		return nil, fmt.Errorf("%w: tenant transaction handles require the SQLite backend", ErrUnsupported)
	}
	return s.sqlite.beginTenantTransaction(ctx, tenantID)
}

// TenantRead runs fn against exactly one tenant file without a transaction.
// The callback receives the query-only surface; it is trusted Go code and must
// not type-assert the handle to a writable database. The tenant-pool reference
// is released when fn returns.
//
// It exists for read paths that must not take SQLite's writer lock (PGStore's
// Lookup/LoadEvents reads are deliberately non-transactional). PostgreSQL has
// no equivalent entry point in this slice: tenant reads there go through RLS
// and the tenant pool, so this method fails closed with ErrUnsupported.
func (s *Store) TenantRead(ctx context.Context, tenantID uuid.UUID, fn func(TenantQuerier) error) error {
	if tenantID == uuid.Nil {
		return ErrNoTenantScope
	}
	if fn == nil {
		return errors.New("store: tenant read requires a callback")
	}
	if s == nil || s.sqlite == nil {
		return fmt.Errorf("%w: tenant reads require the SQLite backend", ErrUnsupported)
	}
	return s.sqlite.tenantRead(ctx, tenantID, fn)
}
