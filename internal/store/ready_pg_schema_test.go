package store

// PostgreSQL schema helpers for the in-package store tests.
//
// The DDL is replayed from the on-disk migration directories instead of calling
// kernel.NewPG / handoff.NewRegistry. internal/kernel imports this package
// unconditionally now that SQLite is always compiled (kernel/sqlite.go), and
// internal/handoff imports the kernel, so an in-package test that imported
// either would be an import cycle in every build — a pgtest tag cannot fix
// that. Replaying the files keeps the migrations themselves the single source
// of truth: a new kernel/handoff migration is exercised here without a second
// copy of its statements.

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/jixoai/keel/internal/store/storage"
)

// applyKernelSchema applies the kernel's additive PostgreSQL migration, which
// cmd/runtime does at boot. The readiness tests assert the columns it adds, so
// they must apply it too.
func applyKernelSchema(t *testing.T, st *Store) {
	t.Helper()
	applyMigrationDir(t, st.ControlDB(), filepath.Join("..", "kernel", "schema"))
}

// applyHandoffSchema applies the handoff audit migration (runtime_instances +
// handoffs), which cmd/runtime runs at boot after store/kernel. Only the
// readiness tests need it; keeping it out of readyTestStore avoids adding two
// DDL statements (and their table locks) to every store test.
func applyHandoffSchema(t *testing.T, st *Store) {
	t.Helper()
	applyMigrationDir(t, st.ControlDB(), filepath.Join("..", "handoff", "schema"))
}

// applyMigrationDir replays every entry in dir in lexical order inside one
// transaction, under the same timeout discipline and advisory lock store.Open
// and the kernel/handoff migrations use.
func applyMigrationDir(t *testing.T, db storage.DB, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read migrations %s: %v", dir, err)
	}
	ctx := context.Background()
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatalf("migrate begin: %v", err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = 0; SET LOCAL lock_timeout = '30s'"); err != nil {
		t.Fatalf("migrate settings: %v", err)
	}
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(714322)"); err != nil {
		t.Fatalf("migrate lock: %v", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ddl, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", entry.Name(), err)
		}
		if _, err := tx.Exec(ctx, string(ddl)); err != nil {
			t.Fatalf("migrate %s: %v", entry.Name(), err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("migrate commit: %v", err)
	}
}
