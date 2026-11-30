//go:build sqlite

package store

// applyKernelSchema is the sqlite-tagged build's stand-in for the PostgreSQL
// kernel migration helper. The kernel's SQLite backend imports this package, so
// the PG migration call cannot be linked into the in-package test binary here.
// These tests are PostgreSQL integration tests (KEEL_TEST_DSN); the sqlite-tag
// run skips them, and the default PostgreSQL run remains authoritative.

import "testing"

func applyKernelSchema(t *testing.T, st *Store) {
	t.Helper()
	t.Skip("PostgreSQL kernel readiness tests are not linked in the sqlite-tagged build; run the default suite")
}
