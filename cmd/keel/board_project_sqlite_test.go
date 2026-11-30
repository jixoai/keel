//go:build sqlite || keel_board_sqlite

package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/boardconfigstore"
	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/pluginstorage"
)

// initBoardOwnerSQLiteFile simulates the board adapter creating and migrating
// the shared SQLite file before the board configuration namespace opens. The
// real board mount (boardintegration.New) performs this step; the namespace
// helper deliberately refuses to create the owner's file itself.
func initBoardOwnerSQLiteFile(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open owner file: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(fmt.Sprintf("PRAGMA application_id = %d", boardconfigstore.BoardSQLiteApplicationID)); err != nil {
		t.Fatalf("set owner application_id: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS ` + boardconfigstore.BoardSQLiteLedgerTable + ` (version INTEGER PRIMARY KEY)`); err != nil {
		t.Fatalf("create owner ledger: %v", err)
	}
	if _, err := db.Exec(`INSERT OR IGNORE INTO ` + boardconfigstore.BoardSQLiteLedgerTable + ` (version) VALUES (1)`); err != nil {
		t.Fatalf("record owner migration: %v", err)
	}
}

// TestBoardSQLiteNamespaceRestart opens the board configuration namespace on
// the board's own file, writes an entry, closes the provider and reopens the
// same file. The row must survive; a fresh namespace would answer empty.
func TestBoardSQLiteNamespaceRestart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "board.db")
	initBoardOwnerSQLiteFile(t, path)

	cfg, err := boardConfigFromProject(deploymentconfig.BoardModuleConfig{
		Enabled:           true,
		Backend:           deploymentconfig.StorageSQLite,
		Profile:           deploymentconfig.ProfileSingle,
		SQLitePath:        path,
		SQLiteBusyTimeout: 250 * time.Millisecond,
	}, deploymentconfig.Secrets{})
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	storage, err := openBoardProjectStorage(ctx, cfg)
	if err != nil {
		t.Fatalf("open board storage: %v", err)
	}
	tenant := uuid.New()
	created, err := storage.Entries.Create(ctx, boardconfigstore.SyncEntryRecord{
		TenantID: tenant, Key: "slack", Platform: "slack", Enabled: true,
	})
	if err != nil {
		t.Fatalf("create sync entry: %v", err)
	}
	if err := storage.Close(); err != nil {
		t.Fatalf("close board storage: %v", err)
	}

	reopened, err := openBoardProjectStorage(ctx, cfg)
	if err != nil {
		t.Fatalf("reopen board storage: %v", err)
	}
	defer reopened.Close()
	entry, found, err := reopened.Entries.Get(ctx, tenant, "slack")
	if err != nil {
		t.Fatalf("get sync entry: %v", err)
	}
	if !found || entry.Platform != "slack" || entry.Revision != created.Revision {
		t.Fatalf("entry after restart = %+v found=%v", entry, found)
	}
	// The board namespace ledger is independent and persisted.
	var applied int
	if err := reopened.Namespace.DB().QueryRow(ctx,
		`SELECT count(*) FROM namespace_migrations WHERE namespace = ?`,
		string(reopened.Namespace.Name())).Scan(&applied); err != nil {
		t.Fatalf("read ledger: %v", err)
	}
	if applied != 1 {
		t.Fatalf("board namespace ledger rows = %d, want 1", applied)
	}
	if err := reopened.Close(); err != nil {
		t.Fatalf("close board storage: %v", err)
	}
	if err := reopened.Namespace.DB().Ping(ctx); err == nil {
		t.Fatal("board namespace still answers after its provider closed")
	}
}

// TestBoardSQLiteNamespaceRefusesUninitializedFile proves the shared-file
// ownership guard: the namespace never creates the board adapter's file.
func TestBoardSQLiteNamespaceRefusesUninitializedFile(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "board.db")
	cfg, err := boardConfigFromProject(deploymentconfig.BoardModuleConfig{
		Enabled: true, Backend: deploymentconfig.StorageSQLite, Profile: deploymentconfig.ProfileSingle,
		SQLitePath: path,
	}, deploymentconfig.Secrets{})
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	storage, err := openBoardProjectStorage(ctx, cfg)
	if err == nil || storage != nil {
		t.Fatalf("uninitialized file opened: %+v/%v", storage, err)
	}
	if !errors.Is(err, ErrModuleStorage) {
		t.Fatalf("error = %v, want ErrModuleStorage", err)
	}
	if !errors.Is(err, pluginstorage.ErrSharedSQLiteOwnerMissing) {
		t.Fatalf("error = %v, want ErrSharedSQLiteOwnerMissing", err)
	}
}
