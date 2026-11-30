//go:build sqlite && keel_board_sqlite

package boardintegration

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/jixoai/keel/internal/boardconfigstore"
	"github.com/jixoai/keel/internal/pluginstorage"
)

// sqliteBoardOptions switches the fixture to a board-owned SQLite file. The
// Surface must open and close the board configuration namespace itself.
func sqliteBoardOptions(path string) func(*Options) {
	return func(options *Options) {
		options.Backend = BackendSQLite
		options.Profile = ProfileSingle
		options.DSN = ""
		options.Schema = ""
		options.SQLitePath = path
	}
}

// TestSQLiteSurfaceOwnsAndClosesBoardNamespace is the real Surface close path:
// New opens the namespace, the surface serves before Close, and Close releases
// the namespace so the configuration store can no longer answer.
func TestSQLiteSurfaceOwnsAndClosesBoardNamespace(t *testing.T) {
	env := newTestEnvBefore(t, sqliteBoardOptions(filepath.Join(t.TempDir(), "board.db")), nil)
	surface := env.surf
	ctx := context.Background()
	if surface.entries == nil || surface.namespaceProvider == nil {
		t.Fatalf("surface did not own its board namespace: entries=%v provider=%v",
			surface.entries, surface.namespaceProvider)
	}
	if _, err := surface.entries.List(ctx, env.tenant); err != nil {
		t.Fatalf("owned board namespace before close: %v", err)
	}
	if _, err := surface.Board().Head(env.tenant.String()); err != nil {
		t.Fatalf("board log over SQLite: %v", err)
	}
	surface.Close()
	if _, err := surface.entries.List(ctx, env.tenant); err == nil {
		t.Fatal("the owned board namespace still works after Surface.Close")
	}
}

// TestSQLiteSurfaceDoesNotCloseInjectedBoardNamespace proves the other half:
// a caller-owned namespace survives the surface shutdown.
func TestSQLiteSurfaceDoesNotCloseInjectedBoardNamespace(t *testing.T) {
	ctx := context.Background()
	externalDir := t.TempDir()
	initBoardOwnerFile(t, filepath.Join(externalDir, boardconfigstore.NamespaceSQLiteFile))
	externalProvider, err := pluginstorage.NewSQLite(pluginstorage.SQLiteConfig{BaseDir: externalDir},
		[]pluginstorage.Definition{boardconfigstore.Definition()})
	if err != nil {
		t.Fatalf("external provider: %v", err)
	}
	t.Cleanup(func() { _ = externalProvider.Close() })
	externalNS, err := externalProvider.Open(ctx, pluginstorage.NamespaceBoard)
	if err != nil {
		t.Fatalf("external namespace: %v", err)
	}
	env := newTestEnvBefore(t, func(options *Options) {
		sqliteBoardOptions(filepath.Join(t.TempDir(), "board.db"))(options)
		options.BoardNamespace = externalNS
	}, nil)
	surface := env.surf
	if surface.namespaceProvider != nil {
		t.Fatal("the surface claimed ownership of an injected namespace")
	}
	if _, err := surface.entries.List(ctx, env.tenant); err != nil {
		t.Fatalf("injected namespace before close: %v", err)
	}
	surface.Close()
	if _, err := surface.entries.List(ctx, env.tenant); err != nil {
		t.Fatalf("injected namespace was closed by Surface.Close: %v", err)
	}
	if err := externalNS.DB().Ping(ctx); err != nil {
		t.Fatalf("external namespace handle stopped working: %v", err)
	}
}

// TestSQLiteSurfaceBlobMapping drives the board blob adapter end to end: bytes
// go through keel's blob store and the key translation lands in the SQLite
// board namespace.
func TestSQLiteSurfaceBlobMapping(t *testing.T) {
	env := newTestEnvBefore(t, sqliteBoardOptions(filepath.Join(t.TempDir(), "board.db")), nil)
	ctx := context.Background()
	blobs := newKeelBlobs(env.st, env.surf.entries, t.TempDir())
	if blobs == nil {
		t.Fatal("blob adapter is not wired")
	}
	key := "tenants/" + hashTenant(env.tenant) + "/attachments/a1"
	payload := []byte("attachment bytes")
	if err := blobs.Put(ctx, key, payload, "text/plain"); err != nil {
		t.Fatalf("put blob: %v", err)
	}
	mapping, found, err := env.surf.entries.GetBlobKey(ctx, key)
	if err != nil || !found || mapping.TenantID != env.tenant || mapping.Size != int64(len(payload)) {
		t.Fatalf("mapping = %+v/%v/%v", mapping, found, err)
	}
	got, contentType, err := blobs.Get(ctx, key)
	if err != nil || string(got) != string(payload) || contentType != "text/plain" {
		t.Fatalf("get blob = %q/%q/%v", got, contentType, err)
	}
	if size, err := blobs.Stat(ctx, key); err != nil || size != int64(len(payload)) {
		t.Fatalf("stat blob = %d/%v", size, err)
	}
	if err := blobs.Delete(ctx, key); err != nil {
		t.Fatalf("delete blob: %v", err)
	}
	if _, found, err := env.surf.entries.GetBlobKey(ctx, key); err != nil || found {
		t.Fatalf("mapping after delete = %v/%v", found, err)
	}
}
