//go:build sqlite || keel_board_sqlite

package pluginstorage_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/pluginstorage"
	"github.com/jixoai/keel/internal/store/storage"
)

// TestSQLiteNamespacesAreIndependent proves the one-file-per-namespace rule,
// independent ledgers, independent transactions and the application-id guard.
func TestSQLiteNamespacesAreIndependent(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	defs := testDefinitions("sqlitecheck")
	provider, err := pluginstorage.NewSQLite(pluginstorage.SQLiteConfig{BaseDir: dir}, defs)
	if err != nil {
		t.Fatalf("new provider: %v", err)
	}
	defer provider.Close()
	alpha, err := provider.Open(ctx, "alpha")
	if err != nil {
		t.Fatalf("open alpha: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "beta.db")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("opening alpha created beta.db (stat err=%v)", err)
	}
	if _, err := alpha.DB().Exec(ctx, `SELECT 1 FROM beta_items`); err == nil {
		t.Fatal("alpha namespace can read a beta table")
	}
	tx, err := alpha.DB().Begin(ctx)
	if err != nil {
		t.Fatalf("begin alpha tx: %v", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO beta_items (tenant_id, id) VALUES ('t', 'x')`); err == nil {
		t.Fatal("cross-namespace transaction reached the beta namespace")
	}
	_ = tx.Rollback(ctx)
	if _, err := alpha.DB().Exec(ctx, `INSERT INTO alpha_items (tenant_id, id) VALUES ('t', 'x')`); err != nil {
		t.Fatalf("alpha insert: %v", err)
	}
	var version int64
	if err := alpha.DB().QueryRow(ctx,
		`SELECT max(version) FROM namespace_migrations WHERE namespace = ?`, "alpha").Scan(&version); err != nil {
		t.Fatalf("read alpha ledger: %v", err)
	}
	if version != 1 {
		t.Fatalf("alpha ledger version = %d, want 1", version)
	}

	beta, err := provider.Open(ctx, "beta")
	if err != nil {
		t.Fatalf("open beta: %v", err)
	}
	var betaRows int
	if err := beta.DB().QueryRow(ctx, `SELECT count(*) FROM beta_items`).Scan(&betaRows); err != nil {
		t.Fatalf("count beta: %v", err)
	}
	if betaRows != 0 {
		t.Fatalf("beta rows = %d, want 0", betaRows)
	}

	// A file belongs to exactly one namespace: pointing beta at alpha's file is
	// refused by application_id.
	wrongProvider, err := pluginstorage.NewSQLite(pluginstorage.SQLiteConfig{
		Paths: map[pluginstorage.NamespaceName]string{
			"beta": filepath.Join(dir, "alpha.db"),
		},
	}, []pluginstorage.Definition{{
		Name:               "beta",
		SQLiteFile:         "beta.db",
		ApplicationID:      0x42455441,
		SQLiteMigrations:   defs[1].SQLiteMigrations,
		PostgresMigrations: defs[1].PostgresMigrations,
	}})
	if err != nil {
		t.Fatalf("new wrong provider: %v", err)
	}
	defer wrongProvider.Close()
	if _, err := wrongProvider.Open(ctx, "beta"); !errors.Is(err, pluginstorage.ErrIncompatibleSQLiteFile) {
		t.Fatalf("mis-opened file = %v, want ErrIncompatibleSQLiteFile", err)
	}

	// Capabilities are truthful: SQLite has no cross-process lease.
	if alpha.Capabilities().CrossProcessLeases {
		t.Fatal("SQLite namespace claims cross-process leases")
	}
	if err := alpha.Capabilities().Require(storage.Capabilities{CrossProcessLeases: true}); !errors.Is(err, storage.ErrUnsupported) {
		t.Fatalf("Require(cross-process) = %v, want ErrUnsupported", err)
	}
}

// TestSQLiteMigrationChecksumIsPinned pins the ledger's append-only rule: an
// edited historical migration is refused instead of silently diverging.
func TestSQLiteMigrationChecksumIsPinned(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	defs := testDefinitions("checksum")
	provider, err := pluginstorage.NewSQLite(pluginstorage.SQLiteConfig{BaseDir: dir}, defs)
	if err != nil {
		t.Fatalf("new provider: %v", err)
	}
	if _, err := provider.Open(ctx, "alpha"); err != nil {
		t.Fatalf("open alpha: %v", err)
	}
	if err := provider.Close(); err != nil {
		t.Fatalf("close provider: %v", err)
	}
	edited := testDefinitions("checksum")
	edited[0].SQLiteMigrations[0].Statements = []string{
		`CREATE TABLE alpha_items (tenant_id TEXT NOT NULL, id TEXT NOT NULL, extra TEXT, PRIMARY KEY (tenant_id, id))`,
	}
	reopened, err := pluginstorage.NewSQLite(pluginstorage.SQLiteConfig{BaseDir: dir}, edited)
	if err != nil {
		t.Fatalf("new edited provider: %v", err)
	}
	defer reopened.Close()
	if _, err := reopened.Open(ctx, "alpha"); err == nil {
		t.Fatal("edited historical migration was accepted")
	}
}

// TestSQLiteDefaultFileNames pins the default file name and namespace order.
func TestSQLiteDefaultFileNames(t *testing.T) {
	dir := t.TempDir()
	provider, err := pluginstorage.NewSQLite(pluginstorage.SQLiteConfig{BaseDir: dir}, testDefinitions("names"))
	if err != nil {
		t.Fatalf("new provider: %v", err)
	}
	defer provider.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := provider.Open(ctx, "alpha"); err != nil {
		t.Fatalf("open alpha: %v", err)
	}
	info, err := os.Stat(filepath.Join(dir, "alpha.db"))
	if err != nil || info.IsDir() {
		t.Fatalf("alpha.db: %v", err)
	}
	if names := provider.Namespaces(); len(names) != 2 || names[0] != "alpha" || names[1] != "beta" {
		t.Fatalf("Namespaces = %v", names)
	}
}

// TestSharedSQLiteNamespaceRequiresOwner pins the ordering guard: a namespace
// that shares another adapter's file may not migrate an uninitialized file.
func TestSharedSQLiteNamespaceRequiresOwner(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	shared := pluginstorage.Definition{
		Name:             "shared",
		SQLiteFile:       "shared.db",
		SharedSQLiteFile: true,
		SharedOwner: &pluginstorage.SQLiteOwner{
			ApplicationID: 0x53484152,
			LedgerTable:   "owner_migrations",
		},
		SQLiteMigrations: []pluginstorage.Migration{{
			Version: 1,
			Statements: []string{
				`CREATE TABLE shared_items (tenant_id TEXT NOT NULL, id TEXT NOT NULL, PRIMARY KEY (tenant_id, id))`,
			},
		}},
	}
	provider, err := pluginstorage.NewSQLite(pluginstorage.SQLiteConfig{BaseDir: dir}, []pluginstorage.Definition{shared})
	if err != nil {
		t.Fatalf("new provider: %v", err)
	}
	defer provider.Close()
	path := filepath.Join(dir, "shared.db")
	if _, err := provider.Open(ctx, "shared"); !errors.Is(err, pluginstorage.ErrSharedSQLiteOwnerMissing) {
		t.Fatalf("open before owner init = %v, want ErrSharedSQLiteOwnerMissing", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("shared namespace created the file before the owner did (stat err=%v)", err)
	}

	// A foreign application_id is refused even when the owner ledger exists.
	initSharedOwnerFile(t, path, 0x11111111, "owner_migrations")
	if _, err := provider.Open(ctx, "shared"); !errors.Is(err, pluginstorage.ErrIncompatibleSQLiteFile) {
		t.Fatalf("open with foreign application_id = %v, want ErrIncompatibleSQLiteFile", err)
	}

	// The correct owner identity and a migrated ledger allow the namespace.
	initSharedOwnerFile(t, path, 0x53484152, "owner_migrations")
	ns, err := provider.Open(ctx, "shared")
	if err != nil {
		t.Fatalf("open after owner init: %v", err)
	}
	var applied int
	if err := ns.DB().QueryRow(ctx,
		`SELECT count(*) FROM namespace_migrations WHERE namespace = ?`, "shared").Scan(&applied); err != nil {
		t.Fatalf("read namespace ledger: %v", err)
	}
	if applied != 1 {
		t.Fatalf("shared namespace ledger rows = %d, want 1", applied)
	}
}

func initSharedOwnerFile(t *testing.T, path string, applicationID int64, ledger string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open owner file: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(fmt.Sprintf("PRAGMA application_id = %d", applicationID)); err != nil {
		t.Fatalf("set application_id: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS ` + ledger + ` (version INTEGER PRIMARY KEY)`); err != nil {
		t.Fatalf("create owner ledger: %v", err)
	}
	if _, err := db.Exec(`INSERT OR IGNORE INTO ` + ledger + ` (version) VALUES (1)`); err != nil {
		t.Fatalf("record owner migration: %v", err)
	}
}
