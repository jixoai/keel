//go:build sqlite

package main

// The runtime is still PostgreSQL-only. These tests pin that a SQLite DSN is a
// typed startup refusal instead of a panic in the pgx-only serve graph.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jixoai/keel/internal/store"
)

func TestRuntimeRejectsSQLiteDSN(t *testing.T) {
	path := filepath.Join(t.TempDir(), "control.db")
	_, err := openRuntimeStore(context.Background(), "sqlite:"+path)
	if !errors.Is(err, store.ErrBackendUnsupported) {
		t.Fatalf("openRuntimeStore(SQLite) = %v, want ErrBackendUnsupported", err)
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Fatalf("rejected runtime open created %s (stat error %v)", path, statErr)
	}
}

func TestRequirePostgresRejectsSQLiteStore(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(context.Background(), store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(dir, "control.db"),
	})
	if err != nil {
		t.Fatalf("open SQLite store: %v", err)
	}
	defer st.Close()
	if err := st.RequirePostgres(); !errors.Is(err, store.ErrUnsupported) {
		t.Fatalf("RequirePostgres() = %v, want ErrUnsupported", err)
	}
	if st.PoolForTest() != nil {
		t.Fatal("SQLite store exposed a PostgreSQL pool")
	}
}
