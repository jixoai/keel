// Tenant-boundary handles for a feature store that lives outside package
// store.
//
// The placement store owns its own SQL (groups, session_placement, the run
// queue) but must run every statement inside the store's tenant boundary:
// one BEGIN IMMEDIATE transaction on exactly one tenant file for SQLite (with
// the per-file write coordinator held), or the RLS-scoped tenant transaction
// on PostgreSQL. These two entry points expose that boundary with
// storage-contract types, so an external package needs no dependency on
// package store (and cannot reach another tenant's file or the control
// database).
//
// TenantTransaction is the write path (callback-shaped, one transaction).
// TenantQuery is the non-transactional read path; it exists for SQLite because
// its DSN opens every transaction with BEGIN IMMEDIATE, so a plain read must
// not take the writer lock. On PostgreSQL TenantQuery fails closed with
// ErrUnsupported: the PostgreSQL placement store reads through the
// control-database handle instead.
//
// Cold-open side effect: the first TenantQuery or TenantTransaction for a
// catalogued tenant opens that tenant's file (through the LRU), runs the
// adapter migration and pins tenant_meta, and marks the catalog row
// initialized. A read is therefore not a pure lookup for a tenant whose file
// has never been opened: it may create the file and its schema as a side
// effect. Writers and readers share that one-time initialization; neither
// creates a file for a tenant that is not in the catalog (the pool fails
// closed with ErrNoTenant).

package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// TenantTransaction runs fn inside one transaction scoped to tenantID. On
// SQLite that is one BEGIN IMMEDIATE transaction on the tenant's own file,
// holding the tenant's FIFO write slot; on PostgreSQL it is the RLS tenant
// transaction with app.tenant_id set. The callback must use the transaction
// handle for every statement and must keep its own tenant_id predicates.
//
// A nil tenant is ErrNoTenantScope; an unknown or uncatalogued SQLite tenant
// fails closed with ErrNoTenant before a file is created.
func (s *Store) TenantTransaction(ctx context.Context, tenantID uuid.UUID, fn func(storage.Tx) error) error {
	if fn == nil {
		return errors.New("store: tenant transaction requires a callback")
	}
	return s.TenantScoped(ctx, tenantID, func(tx TenantTx) error {
		return fn(tx.Tx)
	})
}

// TenantQuery runs fn against exactly one tenant database without taking a
// write transaction. On SQLite the callback sees a WAL read of the tenant's
// file and the handle is query-only (no Exec/Begin). On PostgreSQL (and a
// build without SQLite support) it fails closed with ErrUnsupported: the
// caller must use its control-database handle instead.
func (s *Store) TenantQuery(ctx context.Context, tenantID uuid.UUID, fn func(storage.Queryer, storage.RowQueryer) error) error {
	if tenantID == uuid.Nil {
		return ErrNoTenantScope
	}
	if fn == nil {
		return errors.New("store: tenant query requires a callback")
	}
	return s.TenantRead(ctx, tenantID, func(q TenantQuerier) error {
		return fn(q, q)
	})
}

// RequireSQLiteTenantAccess reports a typed error when this store cannot serve
// tenant-file placement access (a PostgreSQL store, or a SQLite-selected
// binary without -tags sqlite). Placement wiring uses it to fail at boot with
// a clear message instead of on the first admission.
func (s *Store) RequireSQLiteTenantAccess() error {
	if s != nil && s.Backend() == BackendSQLite && s.sqlite != nil {
		return nil
	}
	return fmt.Errorf("%w: tenant-file placement access requires the SQLite backend built with -tags sqlite", ErrUnsupported)
}
