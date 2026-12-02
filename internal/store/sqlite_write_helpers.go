//go:build sqlite

package store

// Coordinated write entry points for the SQLite backend.
//
// Every Store write resolves its target file and takes that file's FIFO slot
// before the first statement, then releases it after the last statement or
// transaction:
//
//   - withTenantWrite / withTenantWriteTx wrap one tenant file;
//   - withControlWrite / withControlWriteTx wrap the control file;
//   - coordinatedControlDB is the Store.ControlDB() handle, so an external
//     control-level writer (the handoff audit, the superagent store) queues its
//     Exec/Begin calls on the same control-file slot instead of bypassing it.
//
// Reads never use these helpers: TenantRead, Load/List and the catalog reads
// stay non-transactional WAL reads. Handles returned to callers
// (TenantScoped, BeginTenantTransaction) release the slot from their own
// Commit/Rollback/Close, and the callback helpers release it on every return
// path including panic. No helper nests another file's slot: an operation
// holds exactly one tenant slot or the control slot, except the first-open
// catalog update (tenant file already held, then the control slot for the
// catalog row), which is the only documented nesting and always in that order.

import (
	"context"
	"fmt"
	"sync"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/sqliteadapter"
	"github.com/jixoai/keel/internal/store/storage"
)

// controlWriteKey is the control file's queue key. The control coordinator is
// not keyed by tenant, so every control write serializes on one FIFO.
var controlWriteKey struct{}

// tenantWrite resolves one tenant file with the tenant's write slot already
// held. The returned release releases the pool reference and the slot exactly
// once; it must be called after the last statement or transaction.
func (b *sqliteBackend) tenantWrite(ctx context.Context, tenantID uuid.UUID) (*sqliteadapter.DB, func(), error) {
	releaseSlot, err := b.writer.acquire(ctx, tenantID)
	if err != nil {
		return nil, nil, err
	}
	db, releaseHandle, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		releaseSlot()
		return nil, nil, err
	}
	var once sync.Once
	return db, func() {
		once.Do(func() {
			releaseHandle()
			releaseSlot()
			// The WAL check runs after the slot is released: a slow reader
			// must never hold the tenant's writer slot. It is non-blocking.
			db.MaybeCheckpointWAL()
		})
	}, nil
}

// withTenantWrite runs fn inside one explicit BEGIN IMMEDIATE transaction on
// the tenant's file, with the tenant's write slot held. BeginTenant verifies
// the file's immutable tenant_meta on that same transaction before fn runs, and
// the database triggers compare every row to main.tenant_meta, so the identity
// is file-bound rather than caller-bound. The transaction is still required
// for multi-statement atomicity and to pin one pooled connection; any error or
// panic rolls it back and releases the slot.
func (b *sqliteBackend) withTenantWrite(ctx context.Context, tenantID uuid.UUID, fn func(*sqliteadapter.Tx) error) error {
	db, release, err := b.tenantWrite(ctx, tenantID)
	if err != nil {
		return err
	}
	defer release()
	tx, err := db.BeginTenant(ctx, tenantID.String())
	if err != nil {
		return fmt.Errorf("store: begin tenant write transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("store: commit tenant write transaction: %w", err)
	}
	return nil
}

// withTenantWriteTx runs fn inside the same tenant transaction. It is the
// storage.Tx-shaped spelling used by write paths that were already
// transactional; splitting the two would create an unasserted path.
func (b *sqliteBackend) withTenantWriteTx(ctx context.Context, tenantID uuid.UUID, fn func(storage.Tx) error) error {
	return b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		return fn(tx)
	})
}

// withControlWrite runs fn with the control file's write slot held. Only
// control-level writes use it; control reads stay plain adapter queries.
func (b *sqliteBackend) withControlWrite(ctx context.Context, fn func(storage.DB) error) error {
	release, err := b.controlWriter.acquire(ctx, controlWriteKey)
	if err != nil {
		return err
	}
	defer func() {
		release()
		b.control.MaybeCheckpointWAL()
	}()
	return fn(b.control)
}

// withControlWriteTx runs fn inside one BEGIN IMMEDIATE transaction on the
// control file with its write slot held. Commit/rollback and slot release
// follow the same rule as withTenantWriteTx.
func (b *sqliteBackend) withControlWriteTx(ctx context.Context, fn func(storage.Tx) error) error {
	return b.withControlWrite(ctx, func(db storage.DB) error {
		tx, err := db.Begin(ctx)
		if err != nil {
			return fmt.Errorf("store: begin control write transaction: %w", err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if err := fn(tx); err != nil {
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("store: commit control write transaction: %w", err)
		}
		return nil
	})
}

// coordinatedControlDB is the storage.DB handed out by Store.ControlDB(). Reads
// pass through; Exec and Begin take the control file's write slot, and a
// returned transaction releases it from Commit/Rollback. A transaction's
// nested Begin is the adapter's savepoint and does not take a second slot.
type coordinatedControlDB struct {
	backend *sqliteBackend
}

var _ storage.DB = coordinatedControlDB{}

// coordinatedControlTx is one control transaction holding the control slot.
// Commit and Rollback are the only release points; a caller that abandons the
// handle without either leaks the slot, exactly like a forgotten
// TenantTransaction.
type coordinatedControlTx struct {
	storage.Tx
	release func()
	once    sync.Once
}

func (t *coordinatedControlTx) releaseSlot() {
	t.once.Do(t.release)
}

// Commit commits the control transaction and releases the slot.
func (t *coordinatedControlTx) Commit(ctx context.Context) error {
	err := t.Tx.Commit(ctx)
	t.releaseSlot()
	return err
}

// Rollback rolls the control transaction back and releases the slot.
func (t *coordinatedControlTx) Rollback(ctx context.Context) error {
	err := t.Tx.Rollback(ctx)
	t.releaseSlot()
	return err
}

func (d coordinatedControlDB) Query(ctx context.Context, sqlText string, args ...any) (storage.Rows, error) {
	return d.backend.control.Query(ctx, sqlText, args...)
}

func (d coordinatedControlDB) QueryRow(ctx context.Context, sqlText string, args ...any) storage.Row {
	return d.backend.control.QueryRow(ctx, sqlText, args...)
}

func (d coordinatedControlDB) Exec(ctx context.Context, sqlText string, args ...any) (storage.Result, error) {
	var result storage.Result
	err := d.backend.withControlWrite(ctx, func(db storage.DB) error {
		var err error
		result, err = db.Exec(ctx, sqlText, args...)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (d coordinatedControlDB) Begin(ctx context.Context) (storage.Tx, error) {
	release, err := d.backend.controlWriter.acquire(ctx, controlWriteKey)
	if err != nil {
		return nil, err
	}
	releaseAndCheck := func() {
		release()
		d.backend.control.MaybeCheckpointWAL()
	}
	tx, err := d.backend.control.Begin(ctx)
	if err != nil {
		releaseAndCheck()
		return nil, err
	}
	return &coordinatedControlTx{Tx: tx, release: releaseAndCheck}, nil
}

func (d coordinatedControlDB) Acquire(ctx context.Context) (storage.Conn, error) {
	return d.backend.control.Acquire(ctx)
}

func (d coordinatedControlDB) Ping(ctx context.Context) error { return d.backend.control.Ping(ctx) }

func (d coordinatedControlDB) Close() { d.backend.control.Close() }

func (d coordinatedControlDB) Capabilities() storage.Capabilities {
	return d.backend.control.Capabilities()
}
