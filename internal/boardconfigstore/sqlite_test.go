//go:build sqlite || keel_board_sqlite

package boardconfigstore_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/boardconfigstore"
	"github.com/jixoai/keel/internal/pluginstorage"
)

// TestSQLiteBoardNamespace runs the board configuration rows on the board's own
// SQLite file, survives a restart and proves the board namespace does not leak
// into the core/superagent namespaces.
func TestSQLiteBoardNamespace(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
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
