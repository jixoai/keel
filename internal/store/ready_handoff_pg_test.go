//go:build !sqlite

package store

// applyHandoffSchema applies the handoff audit migration (runtime_instances +
// handoffs), which cmd/runtime runs at boot after store/kernel. Only readiness
// tests need it; keeping it out of readyTestStore avoids adding two DDL
// statements (and their table locks) to every store test. It is build-tagged
// like applyKernelSchema because internal/handoff imports the kernel, which
// imports this package in the SQLite build (in-package test import cycle).

import (
	"context"
	"testing"

	"github.com/jixoai/keel/internal/handoff"
)

func applyHandoffSchema(t *testing.T, st *Store) {
	t.Helper()
	if _, err := handoff.NewRegistry(context.Background(), st.ControlDB(), handoff.DialectPostgres, true); err != nil {
		t.Fatalf("apply handoff migration: %v", err)
	}
}
