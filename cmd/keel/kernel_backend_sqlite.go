//go:build sqlite

package main

// The lite build links the SQLite kernel log store. The default build keeps
// the PostgreSQL artifact free of the SQLite driver and fails closed through
// kernel_backend_nosqlite.go.

import (
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/store"
)

// newSQLiteKernel builds the SQLite log store over a SQLite-backed store.
func newSQLiteKernel(st *store.Store) (kernel.LogStore, error) {
	return kernel.NewSQLite(st)
}
