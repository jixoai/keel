package main

// SQLite is the standard storage, so the SQLite kernel log store is linked
// into every build.

import (
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/store"
)

// newSQLiteKernel builds the SQLite log store over a SQLite-backed store.
func newSQLiteKernel(st *store.Store, opts ...kernel.SQLiteOption) (kernel.LogStore, error) {
	return kernel.NewSQLite(st, opts...)
}
