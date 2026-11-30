//go:build sqlite || keel_board_sqlite

package boardintegration

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/boardconfigstore"
	"github.com/jixoai/keel/internal/pluginstorage"
)

// TestOpenBoardNamespaceExternalOwnership pins that the board mount never
// closes a namespace it did not open. The caller that injected BoardNamespace
// keeps the handle after the board surface closes.
func TestOpenBoardNamespaceExternalOwnership(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	externalProvider, err := pluginstorage.NewSQLite(pluginstorage.SQLiteConfig{BaseDir: dir},
		[]pluginstorage.Definition{boardconfigstore.Definition()})
	if err != nil {
		t.Fatalf("external provider: %v", err)
	}
	t.Cleanup(func() { _ = externalProvider.Close() })
	externalNS, err := externalProvider.Open(ctx, pluginstorage.NamespaceBoard)
	if err != nil {
		t.Fatalf("external namespace: %v", err)
	}
	entries, provider, err := openBoardNamespace(ctx, Options{BoardNamespace: externalNS}, storageSelection{})
	if err != nil {
		t.Fatalf("openBoardNamespace(injected): %v", err)
	}
	if provider != nil {
		t.Fatal("the board mount claimed ownership of an injected namespace")
	}
	tenant := uuid.New()
	if _, err := entries.List(ctx, tenant); err != nil {
		t.Fatalf("use injected namespace: %v", err)
	}
	// This is the exact close path Surface.Close uses.
	(&boardStorage{config: entries}).Close()
	if _, err := entries.List(ctx, tenant); err != nil {
		t.Fatalf("injected namespace was closed by the board mount: %v", err)
	}
	if err := externalNS.DB().Ping(ctx); err != nil {
		t.Fatalf("external namespace handle stopped working: %v", err)
	}
}

// TestOpenBoardNamespaceOwnedIsClosedOnShutdown pins the other half: when the
// board mount opens the namespace itself, its shutdown releases the handle.
func TestOpenBoardNamespaceOwnedIsClosedOnShutdown(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "board.db")
	entries, provider, err := openBoardNamespace(ctx, Options{}, storageSelection{
		backend:    BackendSQLite,
		sqlitePath: path,
	})
	if err != nil {
		t.Fatalf("openBoardNamespace(owned): %v", err)
	}
	if provider == nil {
		t.Fatal("the board mount did not own the namespace it opened")
	}
	tenant := uuid.New()
	if _, err := entries.List(ctx, tenant); err != nil {
		t.Fatalf("use owned namespace: %v", err)
	}
	(&boardStorage{config: entries, provider: provider}).Close()
	if _, err := entries.List(ctx, tenant); err == nil {
		t.Fatal("the owned namespace still works after board shutdown")
	}
}
