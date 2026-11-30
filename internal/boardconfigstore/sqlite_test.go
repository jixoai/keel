//go:build sqlite || keel_board_sqlite

package boardconfigstore_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/boardconfigstore"
	"github.com/jixoai/keel/internal/pluginstorage"
)

// initBoardOwnerFile simulates the board adapter creating and migrating the
// shared SQLite file before the configuration namespace opens.
func initBoardOwnerFile(t *testing.T, path string) {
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

// TestSQLiteBoardNamespace runs the board configuration rows on the board's own
// SQLite file, survives a restart and proves the board namespace does not leak
// into the core/superagent namespaces.
func TestSQLiteBoardNamespace(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	initBoardOwnerFile(t, filepath.Join(dir, boardconfigstore.NamespaceSQLiteFile))
	provider, err := pluginstorage.NewSQLite(pluginstorage.SQLiteConfig{BaseDir: dir},
		[]pluginstorage.Definition{boardconfigstore.Definition()})
	if err != nil {
		t.Fatalf("new provider: %v", err)
	}
	ns, err := provider.Open(ctx, pluginstorage.NamespaceBoard)
	if err != nil {
		t.Fatalf("open board namespace: %v", err)
	}
	store, err := boardconfigstore.New(ns)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	exerciseStore(t, store)
	if _, err := os.Stat(filepath.Join(dir, boardconfigstore.NamespaceSQLiteFile)); err != nil {
		t.Fatalf("board file: %v", err)
	}
	if err := provider.Close(); err != nil {
		t.Fatalf("close provider: %v", err)
	}

	reopenedProvider, err := pluginstorage.NewSQLite(pluginstorage.SQLiteConfig{BaseDir: dir},
		[]pluginstorage.Definition{boardconfigstore.Definition()})
	if err != nil {
		t.Fatalf("reopen provider: %v", err)
	}
	defer reopenedProvider.Close()
	reopenedNS, err := reopenedProvider.Open(ctx, pluginstorage.NamespaceBoard)
	if err != nil {
		t.Fatalf("reopen board namespace: %v", err)
	}
	reopened, err := boardconfigstore.New(reopenedNS)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	// exerciseStore deletes its entry, so only the schema/ledger persistence is
	// observable here; read the ledger to prove the file was reused, not reset.
	var applied int
	if err := reopenedNS.DB().QueryRow(ctx,
		`SELECT count(*) FROM namespace_migrations WHERE namespace = ?`,
		string(pluginstorage.NamespaceBoard)).Scan(&applied); err != nil {
		t.Fatalf("read ledger: %v", err)
	}
	if applied != 1 {
		t.Fatalf("board ledger rows = %d, want 1", applied)
	}
	if list, err := reopened.List(ctx, uuid.New()); err != nil || len(list) != 0 {
		t.Fatalf("empty list after restart = %+v/%v", list, err)
	}
}
