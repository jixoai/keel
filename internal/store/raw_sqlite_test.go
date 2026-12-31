package store

// Raw SQLite access helpers for in-package tests that must assert or tamper
// with rows the public Store API does not expose (issue #749: SQLite is the
// only backend, so tests that used PoolForTest now open the tenant's SQLite
// file directly through the store's own tenant routing).

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"
)

// rawTenantDB opens the tenant's SQLite file directly with one connection.
func rawTenantDB(t *testing.T, st *Store, tenant uuid.UUID) *sql.DB {
	t.Helper()
	// Open a dedicated no-authorizer connection through the adapter's own CDC
	// handle: the tenant file path is not exposed by the Store, so resolve it by
	// opening the tenant once (which initializes it) and letting the adapter
	// build its DSN.
	b, ok := st.sqlite.(*sqliteBackend)
	if !ok || b == nil {
		t.Fatalf("store is not a SQLite backend: %T", st.sqlite)
	}
	handle, release, err := b.tenantDB(context.Background(), tenant)
	if err != nil {
		t.Fatalf("open tenant handle: %v", err)
	}
	defer release()
	db, err := handle.OpenCDC(context.Background())
	if err != nil {
		t.Fatalf("open raw tenant connection: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	return db
}

// rawTenantExec runs one statement directly against the tenant file.
func rawTenantExecStore(t *testing.T, st *Store, tenant uuid.UUID, query string, args ...any) {
	t.Helper()
	if _, err := rawTenantDB(t, st, tenant).Exec(query, args...); err != nil {
		t.Fatalf("raw tenant exec %q: %v", query, err)
	}
}

// rawTenantCount reads one integer count from the tenant file.
func rawTenantCount(t *testing.T, st *Store, tenant uuid.UUID, query string, args ...any) int {
	t.Helper()
	var n int
	if err := rawTenantDB(t, st, tenant).QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("raw tenant query %q: %v", query, err)
	}
	return n
}

// sqliteNowMicrosSQL is the SQLite expression for the current time in Unix
// microseconds, the tenant schema's timestamp encoding.
const sqliteNowMicrosSQL = `CAST(unixepoch('subsec') * 1000000 AS INTEGER)`

// microsOf converts a UTC time to the tenant schema's INTEGER microseconds.
func microsOf(at time.Time) int64 { return at.UTC().UnixMicro() }
