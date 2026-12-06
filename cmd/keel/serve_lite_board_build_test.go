//go:build sqlite && !keel_board_sqlite

package main

// A SQLite core without the board adapter build tag must fail the enabled board
// module with the typed packaging refusal at startup, before any board file or
// namespace exists.

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/boardintegration"
)

func TestLiteServeBoardWithoutAdapterFailsTyped(t *testing.T) {
	dir := t.TempDir()
	// The board is enabled and its binding defaults to the local SQLite mount;
	// this build simply does not link the board adapter.
	project := newLiteProjectWithModules(t, dir, `
[modules.board]
enabled = true
`)
	opts := project.opts
	opts.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	opts.NoSignal = true
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := runServe(ctx, opts)
	if err == nil {
		t.Fatal("serve started a SQLite board without the board adapter")
	}
	if !errors.Is(err, ErrModuleStorage) {
		t.Fatalf("error = %v, want ErrModuleStorage", err)
	}
	if !errors.Is(err, boardintegration.ErrSQLiteNotCompiled) {
		t.Fatalf("error = %v, want ErrSQLiteNotCompiled", err)
	}
	if _, statErr := os.Stat(filepath.Join(project.root, "data", "board.db")); !os.IsNotExist(statErr) {
		t.Fatalf("board file exists after the typed refusal: %v", statErr)
	}
}
