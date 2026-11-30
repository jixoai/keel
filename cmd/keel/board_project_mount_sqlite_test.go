//go:build sqlite && keel_board_sqlite

package main

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/boardintegration"
	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/store"
)

// TestBoardSQLiteModuleMount opens the full board mount (adapter + namespace)
// on a SQLite core: the surface must own both halves and report the sqlite
// backend, so serve can mount its handlers.
func TestBoardSQLiteModuleMount(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(dir, "control.db"),
	})
	if err != nil {
		t.Fatalf("open core store: %v", err)
	}
	defer st.Close()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "board-mount"); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	bridge, err := accesswire.NewBridge(st, logger)
	if err != nil {
		t.Fatalf("access bridge: %v", err)
	}
	cfg, err := boardConfigFromProject(deploymentconfig.BoardModuleConfig{
		Enabled: true, Backend: deploymentconfig.StorageSQLite, Profile: deploymentconfig.ProfileSingle,
		SQLitePath: filepath.Join(dir, "board.db"), SQLiteBusyTimeout: 250 * time.Millisecond,
	}, deploymentconfig.Secrets{})
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	surface, err := openBoardProjectModule(ctx, cfg, boardModuleDeps{
		Access: bridge, Store: st, TenantID: tenant, Logger: logger, BlobDir: dir,
	})
	if err != nil {
		t.Fatalf("open board module: %v", err)
	}
	if surface == nil || surface.Board() == nil || surface.API() == nil || surface.Webhook() == nil {
		t.Fatalf("incomplete board surface: %+v", surface)
	}
	if surface.Backend() != boardintegration.BackendSQLite {
		t.Fatalf("surface backend = %q, want sqlite", surface.Backend())
	}
	surface.Close()
}
