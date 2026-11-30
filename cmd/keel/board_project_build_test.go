//go:build !keel_board_sqlite

package main

import (
	"context"
	"errors"
	"testing"

	"github.com/jixoai/keel/internal/boardintegration"
	"github.com/jixoai/keel/internal/deploymentconfig"
)

// TestBoardEnabledSQLiteNeedsTheAdapterBuild proves an enabled SQLite board
// fails closed with the typed packaging refusal when the binary does not link
// the board adapter (the default build and the plain -tags sqlite build). It
// must never fall back to PostgreSQL, memory or an unopened store.
func TestBoardEnabledSQLiteNeedsTheAdapterBuild(t *testing.T) {
	cfg, err := boardConfigFromProject(deploymentconfig.BoardModuleConfig{
		Enabled: true, Backend: deploymentconfig.StorageSQLite, Profile: deploymentconfig.ProfileSingle,
		SQLitePath: "/tmp/does-not-matter/board.db",
	}, deploymentconfig.Secrets{})
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	surface, err := openBoardProjectModule(context.Background(), cfg, boardModuleDeps{})
	if err == nil || surface != nil {
		t.Fatalf("uncompiled sqlite adapter opened: %+v/%v", surface, err)
	}
	if !errors.Is(err, boardintegration.ErrSQLiteNotCompiled) {
		t.Fatalf("error = %v, want ErrSQLiteNotCompiled", err)
	}
	if !errors.Is(err, ErrModuleStorage) {
		t.Fatalf("error = %v, want ErrModuleStorage", err)
	}
}
