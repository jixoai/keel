// Tenant-scoped database access through the SQLite tenant-file boundary.
//
// SQLite has no RLS and no session setting. A tenant-scoped call runs one
// BEGIN IMMEDIATE transaction on exactly one tenant file and asserts the
// file's immutable main.tenant_meta identity on it before the callback runs.
// Every tenant-owned table carries triggers that abort a row whose tenant_id
// differs from that pinned identity, so a callback that supplies another
// tenant id fails; the API is not a trusted exception. The runtime
// connection's authorizer additionally denies main-schema DDL and
// tenant_meta writes, so the callback cannot drop or replace the guard.
// ATTACH/DETACH are denied, so the transaction is confined to that file. The
// caller still writes its own tenant_id predicate as the first line; the
// trigger is the database backstop.
package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// ErrNoTenantScope reports a nil tenant id: an unscoped tenant transaction
// would see nothing (fail closed) and is a caller bug.
var ErrNoTenantScope = errors.New("store: tenant scope requires a tenant id")

// TenantTx is one tenant-scoped transaction. The transaction is bound to
// TenantID's own file and every tenant-owned table's guard triggers compare
// rows to that file's main.tenant_meta. The caller still writes its own
// tenant_id predicate (the boundary is the second line, not the first).
type TenantTx struct {
	Tx       storage.Tx
	TenantID uuid.UUID
}

// Query is a convenience pass-through.
func (t TenantTx) Query(ctx context.Context, sql string, args ...any) (storage.Rows, error) {
	return t.Tx.Query(ctx, sql, args...)
}

// QueryRow is a convenience pass-through.
func (t TenantTx) QueryRow(ctx context.Context, sql string, args ...any) storage.Row {
	return t.Tx.QueryRow(ctx, sql, args...)
}

// Exec is a convenience pass-through.
func (t TenantTx) Exec(ctx context.Context, sql string, args ...any) (storage.Result, error) {
	return t.Tx.Exec(ctx, sql, args...)
}

// TenantScoped runs fn inside one tenant-scoped transaction: one BEGIN
// IMMEDIATE transaction on exactly tenantID's file (see sqlite_backend.go).
// BeginTenant asserts the file's immutable tenant_meta on the same connection,
// and every tenant-owned table has guard triggers comparing rows to
// main.tenant_meta, so a callback that writes a different tenant_id is aborted
// by the database rather than silently stored in the scoped file. The runtime
// authorizer denies main-schema DDL and tenant_meta writes, so the callback
// cannot replace the authority. The caller keeps the same explicit tenant_id
// predicates. A nil tenant is ErrNoTenantScope; an unknown or uncatalogued
// tenant fails closed with ErrNoTenant.
func (s *Store) TenantScoped(ctx context.Context, tenantID uuid.UUID, fn func(TenantTx) error) error {
	if tenantID == uuid.Nil {
		return ErrNoTenantScope
	}
	if s.sqlite == nil {
		// A Store whose SQLite backend was never opened cannot scope anything:
		// fail closed instead of running transactions on no database.
		return fmt.Errorf("%w: the SQLite backend is selected but its store was not opened", ErrUnsupported)
	}
	return s.sqlite.tenantScoped(ctx, tenantID, fn)
}

// OperatorScoped is the PostgreSQL RLS bypass escape hatch. SQLite has no RLS
// and no tenant pool: the tenant file is the boundary, so a cross-tenant
// operator transaction has no meaning here and is refused with ErrUnsupported.
func (s *Store) OperatorScoped(ctx context.Context, fn func(TenantTx) error) error {
	return fmt.Errorf("%w: operator-scoped (RLS bypass) transactions do not exist on SQLite; each tenant file is its own boundary", ErrUnsupported)
}

// RLSEnabled reports whether this deployment has the PostgreSQL tenant pool.
// SQLite has no RLS: the answer is always false.
func (s *Store) RLSEnabled() bool { return false }
