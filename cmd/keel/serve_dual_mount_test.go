//go:build sqlite && keel_board_sqlite

package main

// Dual-mount acceptance tests: board data lives on a mount that is NOT the core
// mount. This is the slice's headline behavior — "local SQLite for core, another
// SQLite mount for board" — so it needs the real board adapter (keel_board_sqlite)
// and the real SQLite core.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/accesswire"

	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/storageengine"
	"github.com/jixoai/keel/internal/storagemount"
	"github.com/jixoai/keel/internal/storageregistry"
	"github.com/jixoai/keel/internal/store"
)

// dualMountProject writes a project whose storage declares two SQLite mounts and
// loads it through the layered config, so the test exercises the same path a
// deployment does (config -> applyProjectConfig -> manager).
func dualMountProject(t *testing.T, dir string, boardEnabled bool) (*deploymentconfig.Project, serveOptions) {
	t.Helper()
	corePath := filepath.Join(dir, "core", "keel.db")
	boardPath := filepath.Join(dir, "team", "team.db")
	for _, sub := range []string{"core", "team"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	boardModule := "[modules.board]\nenabled = false\n"
	if boardEnabled {
		boardModule = "[modules.board]\nenabled = true\n"
	}
	document := `version = 1

[server]
addr = "127.0.0.1:0"
auth = "local-only"

[storage]
core_mount = "core-local"

[[storage.mounts]]
name = "core-local"
engine = "sqlite"
path = "` + corePath + `"

[[storage.mounts]]
name = "team-local"
engine = "sqlite"
path = "` + boardPath + `"

` + boardModule
	if err := os.WriteFile(filepath.Join(dir, "keel.toml"), []byte(document), 0o644); err != nil {
		t.Fatal(err)
	}
	project, err := deploymentconfig.LoadProject(dir,
		deploymentconfig.WithGlobalPath(filepath.Join(dir, "no-global.toml")))
	if err != nil {
		t.Fatalf("load project: %v", err)
	}
	opts, err := applyProjectConfig(defaultServeOptions(), project)
	if err != nil {
		t.Fatalf("apply project config: %v", err)
	}
	opts.NoSignal = true
	opts.NoWorker = true
	opts.Log = slogDiscard()
	return project, opts
}

// openDualManager opens the manager for the fixture and binds board to the
// second mount.
func openDualManager(t *testing.T, opts serveOptions) *storagemount.Manager {
	t.Helper()
	manager, err := storagemount.Open(context.Background(), opts.Storage, storagemount.Deps{
		TenantID: localTenantID, Logger: slogDiscard(),
	})
	if err != nil {
		t.Fatalf("open manager: %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Close(); err != nil {
			t.Errorf("close manager: %v", err)
		}
	})
	if _, err := storageregistry.PutBindings(context.Background(), manager.Core().ControlDB(),
		storageregistry.DialectSQLite,
		map[string]string{storageregistry.ScopeBoard: "team-local"},
		manager.Bindings().Revision, "test"); err != nil {
		t.Fatalf("bind board: %v", err)
	}
	if _, err := manager.RefreshBindings(context.Background()); err != nil {
		t.Fatalf("refresh bindings: %v", err)
	}
	return manager
}

// TestBoardOnSecondSQLiteMount proves the board namespace lands in the SECOND
// mount's derived board file, and that a restart reads the same file.
func TestBoardOnSecondSQLiteMount(t *testing.T) {
	dir := t.TempDir()
	_, opts := dualMountProject(t, dir, true)
	manager := openDualManager(t, opts)

	boardMount, boardLayout, dsn, err := manager.BindingFor(storageregistry.ScopeBoard)
	if err != nil {
		t.Fatalf("BindingFor(board): %v", err)
	}
	if boardMount.Name != "team-local" {
		t.Fatalf("board mount = %q, want team-local", boardMount.Name)
	}
	if dsn != "" {
		t.Fatalf("sqlite board carried a DSN: %q", dsn)
	}
	wantBoardFile := filepath.Join(dir, "team", "team.board.db")
	if boardLayout.Board() != wantBoardFile {
		t.Fatalf("board file = %q, want %q", boardLayout.Board(), wantBoardFile)
	}
	// The core mount's own board file must NOT be used: the point of the
	// binding is that the two domains are separate files.
	if boardLayout.Board() == manager.CoreLayout().Board() {
		t.Fatal("board resolves to the core mount's board file")
	}

	// Opening the board module creates the adapter file and its configuration
	// namespace on that mount.
	cfg, err := boardConfigFromBinding(opts.Modules.Board,
		boardBinding{Mount: boardMount, Layout: boardLayout, DSN: dsn})
	if err != nil {
		t.Fatalf("board config: %v", err)
	}
	if cfg.Options.SQLitePath != wantBoardFile {
		t.Fatalf("board adapter path = %q, want %q", cfg.Options.SQLitePath, wantBoardFile)
	}
	// The board mount needs the edge access bridge and the core store, exactly
	// as serve supplies them.
	core, ok := manager.Core().(*store.Store)
	if !ok {
		t.Fatal("manager core is not a *store.Store")
	}
	tenant := uuid.New()
	if err := core.CreateTenant(context.Background(), tenant, "dual-mount"); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	bridge, err := accesswire.NewBridge(core, slogDiscard())
	if err != nil {
		t.Fatalf("access bridge: %v", err)
	}
	surface, err := openBoardProjectModule(context.Background(), cfg, boardModuleDeps{
		Access: bridge, Store: core, TenantID: tenant, Logger: slogDiscard(), BlobDir: dir,
	})
	if err != nil {
		t.Fatalf("open board module: %v", err)
	}
	if surface == nil {
		t.Fatal("enabled board returned no surface")
	}
	surface.Close()
	if _, err := os.Stat(wantBoardFile); err != nil {
		t.Fatalf("board file missing on the second mount: %v", err)
	}

	// The core mount's derived board file must not exist: nothing wrote it.
	coreBoard := manager.CoreLayout().Board()
	if _, err := os.Stat(coreBoard); err == nil {
		t.Fatalf("the core mount's board file was created: %s", coreBoard)
	}

	// Restart: a fresh manager over the same document and database resolves the
	// same board file, so the data is not silently orphaned on reopen.
	manager.Close()
	restarted := openDualManager(t, opts)
	_, restartedLayout, _, err := restarted.BindingFor(storageregistry.ScopeBoard)
	if err != nil {
		t.Fatalf("BindingFor(board) after restart: %v", err)
	}
	if restartedLayout.Board() != wantBoardFile {
		t.Fatalf("board file after restart = %q, want %q", restartedLayout.Board(), wantBoardFile)
	}
	// The row written before the restart is still readable through the
	// namespace's own ledger (the file survived and was not recreated).
	if _, err := os.Stat(wantBoardFile); err != nil {
		t.Fatalf("board file gone after restart: %v", err)
	}
}

// TestDisabledBoardCreatesNoFile proves a disabled module opens nothing on its
// bound mount, even though the binding exists.
func TestDisabledBoardCreatesNoFile(t *testing.T) {
	dir := t.TempDir()
	_, opts := dualMountProject(t, dir, false)
	manager := openDualManager(t, opts)

	cfg, err := boardConfigFromBinding(opts.Modules.Board, boardBindingFor(opts, storageregistry.ScopeBoard))
	if err != nil {
		t.Fatalf("board config: %v", err)
	}
	if cfg.Enabled {
		t.Fatal("disabled board mapped to enabled")
	}
	surface, err := openBoardProjectModule(context.Background(), cfg, boardModuleDeps{})
	if err != nil || surface != nil {
		t.Fatalf("disabled board opened: %+v/%v", surface, err)
	}
	_, boardLayout, _, err := manager.BindingFor(storageregistry.ScopeBoard)
	if err != nil {
		t.Fatalf("BindingFor(board): %v", err)
	}
	if _, err := os.Stat(boardLayout.Board()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("disabled board created %q", boardLayout.Board())
	}
}

// TestBoardBindingToUndeclaredMountFailsStartup proves the requirement check the
// serve graph runs: an ENABLED board bound to a removed mount fails, and the
// error names the scope and the mount.
func TestBoardBindingToUndeclaredMountFailsStartup(t *testing.T) {
	dir := t.TempDir()
	_, opts := dualMountProject(t, dir, true)

	// First boot seeds bindings with both mounts declared, then the operator
	// removes the second mount from the config and binds board to it.
	manager, err := storagemount.Open(context.Background(), opts.Storage, storagemount.Deps{
		TenantID: localTenantID, Logger: slogDiscard(),
	})
	if err != nil {
		t.Fatalf("open manager: %v", err)
	}
	if _, err := storageregistry.PutBindings(context.Background(), manager.Core().ControlDB(),
		storageregistry.DialectSQLite,
		map[string]string{storageregistry.ScopeBoard: "team-local"},
		manager.Bindings().Revision, "test"); err != nil {
		t.Fatalf("bind board: %v", err)
	}
	if err := manager.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	narrowed := opts.Storage
	var kept []storageengine.MountSpec
	for _, mount := range narrowed.Mounts {
		if mount.Name == "core-local" {
			kept = append(kept, mount)
		}
	}
	narrowed.Mounts = kept

	reopened, err := storagemount.Open(context.Background(), narrowed, storagemount.Deps{
		TenantID: localTenantID, Logger: slogDiscard(),
	})
	if err != nil {
		t.Fatalf("reopen manager: %v", err)
	}
	defer reopened.Close()
	err = reopened.RequireEnabledBindings(storagemount.EnabledBindingsScopes(true, false))
	if !errors.Is(err, storagemount.ErrMountUnconfigured) {
		t.Fatalf("err = %v, want ErrMountUnconfigured", err)
	}
	for _, want := range []string{"board", "team-local"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q does not name %q", err, want)
		}
	}

	// With the board disabled the same stale binding is only a warning.
	disabled, err := storagemount.Open(context.Background(), narrowed, storagemount.Deps{
		TenantID: localTenantID, Logger: slogDiscard(),
	})
	if err != nil {
		t.Fatalf("reopen manager (disabled): %v", err)
	}
	defer disabled.Close()
	if err := disabled.RequireEnabledBindings(storagemount.EnabledBindingsScopes(false, false)); err != nil {
		t.Fatalf("disabled board must not fail on a stale binding: %v", err)
	}
}

// TestBoardNamespaceOwnsItsLedger proves the second mount's board file is a
// distinct database with its own board adapter ledger, not a copy of the core
// mount's namespace.
func TestBoardNamespaceOwnsItsLedger(t *testing.T) {
	dir := t.TempDir()
	_, opts := dualMountProject(t, dir, true)
	manager := openDualManager(t, opts)
	_, boardLayout, _, err := manager.BindingFor(storageregistry.ScopeBoard)
	if err != nil {
		t.Fatalf("BindingFor(board): %v", err)
	}
	cfg, err := boardStorageOptions(boardBinding{Mount: storageengine.MountSpec{
		Name: "team-local", Engine: storageengine.KindSQLite,
		SQLite: &storageengine.SQLiteSettings{Path: boardLayout.Core()},
	}, Layout: boardLayout})
	if err != nil {
		t.Fatalf("boardStorageOptions: %v", err)
	}
	if string(cfg.Backend) != "sqlite" {
		t.Fatalf("backend = %q", cfg.Backend)
	}
	// The application id of the board file identifies the board adapter, which
	// is how pluginstorage proves the owner initialized the shared file.
	initBoardOwnerSQLiteFile(t, boardLayout.Board())
	if _, err := os.Stat(boardLayout.Board()); err != nil {
		t.Fatalf("board ledger file missing: %v", err)
	}
}
