//go:build !sqlite

package store

// applyKernelSchema applies the kernel's additive PostgreSQL migration, which
// cmd/runtime does at boot. The readiness tests assert the columns it adds, so
// they must apply it too. This helper lives behind !sqlite: the kernel's SQLite
// backend imports this package, and keeping the import out of the in-package
// test binary avoids an import cycle under -tags sqlite.

import (
	"context"
	"testing"

	"github.com/jixoai/keel/internal/kernel"
)

func applyKernelSchema(t *testing.T, st *Store) {
	t.Helper()
	if _, err := kernel.NewPG(context.Background(), st.ControlDB()); err != nil {
		t.Fatalf("apply kernel migration: %v", err)
	}
}
