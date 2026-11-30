//go:build sqlite

package store

// applyHandoffSchema is unreachable in the sqlite-tagged build: the kernel
// schema helper skips first, because internal/handoff imports the kernel, whose
// SQLite backend imports this package (in-package test import cycle). The
// default PostgreSQL run is authoritative for these integration tests.

import "testing"

func applyHandoffSchema(t *testing.T, st *Store) {
	t.Helper()
	t.Skip("PostgreSQL handoff readiness tests are not linked in the sqlite-tagged build; run the default suite")
}
