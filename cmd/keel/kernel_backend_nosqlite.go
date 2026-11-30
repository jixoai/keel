//go:build !sqlite

package main

// The default PostgreSQL artifact does not link the SQLite driver. Selecting
// the SQLite backend already fails in store.Open; this seam exists so serve's
// backend switch compiles without referencing kernel.NewSQLite (which is only
// compiled with -tags sqlite).

import (
	"fmt"

	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/store"
)

func newSQLiteKernel(*store.Store) (kernel.LogStore, error) {
	return nil, fmt.Errorf("serve storage backend: SQLite support is not compiled into this binary (build with -tags sqlite): %w",
		store.ErrBackendUnsupported)
}
