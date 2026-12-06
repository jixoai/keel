//go:build !keel_board_sqlite

package main

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/jixoai/keel/internal/boardintegration"
	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/storageengine"
	"github.com/jixoai/keel/internal/storagemount"
)

// TestBoardEnabledSQLiteNeedsTheAdapterBuild proves an enabled SQLite board
// fails closed with the typed packaging refusal when the binary does not link
// the board adapter (the default build and the plain -tags sqlite build). It
// must never fall back to PostgreSQL, memory or an unopened store.
func TestBoardEnabledSQLiteNeedsTheAdapterBuild(t *testing.T) {
	// The board is bound to a SQLite mount; the adapter itself is not linked in
	// this build, which is the point of the test.
	mount := storageengine.MountSpec{
		Name: "local", Engine: storageengine.KindSQLite,
		SQLite: &storageengine.SQLiteSettings{Path: filepath.Join("/tmp", "does-not-matter", "board.db")},
	}
	layout, err := storagemount.NewLayout(mount)
	if err != nil {
		t.Fatalf("layout: %v", err)
	}
	cfg, err := boardConfigFromProject(deploymentconfig.BoardModuleConfig{Enabled: true},
		boardBinding{Mount: mount, Layout: layout})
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
