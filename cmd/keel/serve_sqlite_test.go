//go:build sqlite

package main

// The serve/admin graphs are still PostgreSQL-only. A SQLite DSN must fail
// typed at startup instead of reaching kernel.NewPG with a nil *pgxpool.Pool.

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"testing"

	"github.com/jixoai/keel/internal/store"
)

func TestServeRejectsSQLiteDSN(t *testing.T) {
	path := filepath.Join(t.TempDir(), "control.db")
	err := runServe(context.Background(), serveOptions{
		DSN:      "sqlite:" + path,
		Addr:     "127.0.0.1:0",
		AuthMode: authModeOff,
		Insecure: true,
	})
	if !errors.Is(err, store.ErrBackendUnsupported) {
		t.Fatalf("runServe(SQLite) = %v, want ErrBackendUnsupported", err)
	}
}

func TestAdminRejectsSQLiteDSN(t *testing.T) {
	path := filepath.Join(t.TempDir(), "control.db")
	t.Setenv("KEEL_DSN", "sqlite:"+path)
	_, err := adminStore(context.Background(), io.Discard)
	if !errors.Is(err, store.ErrBackendUnsupported) {
		t.Fatalf("adminStore(SQLite) = %v, want ErrBackendUnsupported", err)
	}
}
