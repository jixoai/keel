// Tenant-scoped database access through the RLS boundary.
//
// The operator pool (Store.pool) connects as whatever identity the deployment's
// DSN names — normally the database owner — and is used by provisioning, the
// migration, the kernel's cross-tenant queue and the admin API. Those paths
// must see every tenant, which is exactly what FORCE ROW LEVEL SECURITY
// forbids for the table owner.
//
// The tenant pool connects as the non-owner role (RLSRoleName) with
// app.bypass_rls='off'. A request-scoped transaction on it sets app.tenant_id
// and nothing else, so:
//
//   - a query that forgets its tenant predicate returns zero rows instead of
//     another tenant's data;
//   - the same transaction identity is what a test uses to prove the boundary
//     (see TestRLSCrossTenantReadsReturnNoRows).
//
// The setting travels with the transaction (SET LOCAL), so a pooled connection
// never carries a tenant between checkouts.
//
// SQLite has no RLS and no session setting. The same call runs one BEGIN
// IMMEDIATE transaction on exactly one tenant file and asserts the file's
// immutable main.tenant_meta identity on it before the callback runs. Every
// tenant-owned table carries triggers that abort a row whose tenant_id differs
// from that pinned identity, so a callback that supplies another tenant id
// fails; the API is not a trusted exception. The runtime connection's
// authorizer additionally denies main-schema DDL and tenant_meta writes, so the
// callback cannot drop or replace the guard. ATTACH/DETACH are denied, so the
// transaction is confined to that file. The caller still writes its own
// tenant_id predicate as the first line; the trigger is the database backstop.
// PostgreSQL keeps its RLS path unchanged.
package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// ErrRLSUnavailable reports that the tenant pool does not exist (RLS disabled
// for this deployment). Callers must not silently fall back to the operator
// pool: that would turn a missing enforcement into an open one.
var ErrRLSUnavailable = errors.New("store: tenant-scoped access is not available (RLS disabled)")

// ErrNoTenantScope reports a nil tenant id: an unscoped tenant transaction
// would see nothing (fail closed) and is a caller bug.
var ErrNoTenantScope = errors.New("store: tenant scope requires a tenant id")

// TenantTx is one tenant-scoped transaction. On PostgreSQL every statement
// inside it is filtered by row-level security to TenantID; on SQLite the
// transaction is bound to TenantID's own file. In both cases the caller still
// writes its own tenant_id predicate (the boundary is the second line, not the
// first).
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

// TenantScoped runs fn inside one tenant-scoped transaction. On PostgreSQL it
// is a transaction on the tenant pool with app.tenant_id set to tenantID; the
// transaction is read-write, and a caller that only reads still gets the RLS
// setting.
//
// Isolation: read committed (the pool default). A tenant transaction is short —
// one request's write or read — and read committed keeps it from holding
// snapshots that block vacuum.
//
// On SQLite it is one BEGIN IMMEDIATE transaction on exactly tenantID's file
// (see sqlite_backend.go). BeginTenant asserts the file's immutable
// tenant_meta on the same connection, and every tenant-owned table has guard
// triggers comparing rows to main.tenant_meta, so a callback that writes a
// different tenant_id is aborted by the database rather than silently stored
// in the scoped file. The runtime authorizer denies main-schema DDL and
// tenant_meta writes, so the callback cannot replace the authority. The caller
// keeps the same explicit tenant_id predicates. A nil tenant is
// ErrNoTenantScope; an unknown or uncatalogued tenant fails closed with
// ErrNoTenant.
func (s *Store) TenantScoped(ctx context.Context, tenantID uuid.UUID, fn func(TenantTx) error) error {
	if tenantID == uuid.Nil {
		return ErrNoTenantScope
	}
	if s.sqlite != nil {
		return s.sqlite.tenantScoped(ctx, tenantID, fn)
	}
	if s.backend == BackendSQLite {
		// A SQLite-selected Store without a backend cannot scope anything:
		// fail closed instead of running transactions on no database.
		return fmt.Errorf("%w: SQLite support is not compiled into this binary (build with -tags sqlite)", ErrUnsupported)
	}
	if s.tenantPool == nil {
		return ErrRLSUnavailable
	}
	tx, err := s.tenantPool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("store: begin tenant tx: %w", err)
	}
	defer tx.Rollback(ctx)
	// set_config(..., true) scopes the setting to this transaction, so the
	// pooled connection is clean when it returns to the pool.
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenantID.String()); err != nil {
		return fmt.Errorf("store: set tenant scope: %w", err)
	}
	if err := fn(TenantTx{Tx: tx, TenantID: tenantID}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("store: commit tenant tx: %w", err)
	}
	return nil
}

// OperatorScoped runs fn inside a transaction on the tenant pool with both
// app.tenant_id (the tenant being acted on) and app.bypass_rls='on' set. It is
// the escape hatch the policy's bypass term exists for: cross-tenant operator
// work that must still run as the non-owner role (for example an admin listing
// that has already filtered by tenant in SQL, or the auth lookup that resolves
// a key before its tenant is known).
//
// It is deliberately NOT reachable from a request handler: a request path that
// can choose its tenant is the bug RLS is meant to catch.
func (s *Store) OperatorScoped(ctx context.Context, fn func(TenantTx) error) error {
	if s.sqlite != nil || s.backend == BackendSQLite {
		return fmt.Errorf("%w: operator-scoped transactions require PostgreSQL RLS; SQLite has no tenant pool", ErrUnsupported)
	}
	if s.tenantPool == nil {
		return ErrRLSUnavailable
	}
	tx, err := s.tenantPool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("store: begin operator tx: %w", err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT set_config('app.bypass_rls', 'on', true)`); err != nil {
		return fmt.Errorf("store: set operator bypass: %w", err)
	}
	if err := fn(TenantTx{Tx: tx}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("store: commit operator tx: %w", err)
	}
	return nil
}

// RLSEnabled reports whether this deployment has the tenant pool.
func (s *Store) RLSEnabled() bool { return s.tenantPool != nil }
