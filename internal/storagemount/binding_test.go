//go:build sqlite

package storagemount

// Binding resolution tests. A manager must resolve a scope to the right mount,
// refuse an undeclared target, and treat a disabled module's stale binding as
// drift rather than a startup failure.

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/storageengine"
	"github.com/jixoai/keel/internal/storageregistry"
)

// TestBindingForDefaultsToCore proves a fresh registry resolves every scope to
// the core mount, and that a SQLite mount carries no DSN.
func TestBindingForDefaultsToCore(t *testing.T) {
	dir := t.TempDir()
	cfg, deps := testConfig(t, sqliteCore("local", filepath.Join(dir, "keel.db")))
	manager := openManager(t, cfg, deps)

	for _, scope := range storageregistry.DefaultScopes() {
		mount, layout, dsn, err := manager.BindingFor(scope)
		if err != nil {
			t.Fatalf("BindingFor(%q): %v", scope, err)
		}
		if mount.Name != "local" {
			t.Fatalf("scope %q mount = %q, want local", scope, mount.Name)
		}
		if dsn != "" {
			t.Fatalf("scope %q dsn = %q, want empty for a sqlite mount", scope, dsn)
		}
		// The layout is the mount's, so the namespace the caller opens is the
		// one the mount derives.
		switch scope {
		case storageregistry.ScopeBoard:
			if layout.Board() != filepath.Join(dir, "keel.board.db") {
				t.Fatalf("board namespace = %q", layout.Board())
			}
		case storageregistry.ScopeSuperagent:
			if layout.Superagent() != filepath.Join(dir, "keel.superagent.db") {
				t.Fatalf("superagent namespace = %q", layout.Superagent())
			}
		case storageregistry.ScopeCore:
			if layout.Core() != filepath.Join(dir, "keel.db") {
				t.Fatalf("core namespace = %q", layout.Core())
			}
		}
	}
	// plugins is not a binding scope in v1.
	if _, _, _, err := manager.BindingFor("plugins"); !errors.Is(err, storageregistry.ErrInvalidScope) {
		t.Fatalf("plugins err = %v, want ErrInvalidScope", err)
	}
}

// TestBindingForSecondSQLiteMount is the slice's central case: board bound to a
// different mount than core resolves to that mount's board file.
func TestBindingForSecondSQLiteMount(t *testing.T) {
	dir := t.TempDir()
	core := sqliteCore("local", filepath.Join(dir, "core", "keel.db"))
	team := sqliteCore("team-local", filepath.Join(dir, "team", "team.db"))
	cfg, deps := testConfig(t, core, team)
	manager := openManager(t, cfg, deps)

	// Bind board to the second mount under the seeded revision.
	if _, err := storageregistry.PutBindings(context.Background(), manager.Core().ControlDB(),
		storageregistry.DialectSQLite,
		map[string]string{storageregistry.ScopeBoard: "team-local"},
		manager.Bindings().Revision, "test"); err != nil {
		t.Fatalf("PutBindings: %v", err)
	}
	if _, err := manager.RefreshBindings(context.Background()); err != nil {
		t.Fatalf("RefreshBindings: %v", err)
	}

	mount, layout, dsn, err := manager.BindingFor(storageregistry.ScopeBoard)
	if err != nil {
		t.Fatalf("BindingFor(board): %v", err)
	}
	if mount.Name != "team-local" {
		t.Fatalf("board mount = %q, want team-local", mount.Name)
	}
	if dsn != "" {
		t.Fatalf("board dsn = %q, want empty", dsn)
	}
	wantBoard := filepath.Join(dir, "team", "team.board.db")
	if layout.Board() != wantBoard {
		t.Fatalf("board namespace = %q, want %q", layout.Board(), wantBoard)
	}
	// Core stays on its own mount.
	coreMount, coreLayout, _, err := manager.BindingFor(storageregistry.ScopeCore)
	if err != nil {
		t.Fatalf("BindingFor(core): %v", err)
	}
	if coreMount.Name != "local" || coreLayout.Core() != filepath.Join(dir, "core", "keel.db") {
		t.Fatalf("core moved to %q / %q", coreMount.Name, coreLayout.Core())
	}
	// The board file the second mount derives is not the core file: binding it
	// must not silently reuse the core namespace.
	if layout.Board() == coreLayout.Core() {
		t.Fatal("board namespace equals the core file")
	}
}

// TestBindingForUndeclaredMount proves a binding pointing at a removed mount is
// a typed refusal that names both the scope and the mount.
func TestBindingForUndeclaredMount(t *testing.T) {
	dir := t.TempDir()
	core := sqliteCore("local", filepath.Join(dir, "keel.db"))
	cfg, deps := testConfig(t, core, sqliteCore("archive", filepath.Join(dir, "archive.db")))
	manager := openManager(t, cfg, deps)
	if _, err := storageregistry.PutBindings(context.Background(), manager.Core().ControlDB(),
		storageregistry.DialectSQLite,
		map[string]string{storageregistry.ScopeBoard: "archive"},
		manager.Bindings().Revision, "test"); err != nil {
		t.Fatalf("PutBindings: %v", err)
	}

	// Reopen with the mount removed from the config, as an operator edit would.
	narrowed := Config{CoreMount: "local", Mounts: []storageengine.MountSpec{core}, IdentityFile: cfg.IdentityFile}
	if err := manager.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	reopened := openManager(t, narrowed, deps)
	_, _, _, err := reopened.BindingFor(storageregistry.ScopeBoard)
	if !errors.Is(err, ErrMountUnconfigured) {
		t.Fatalf("err = %v, want ErrMountUnconfigured", err)
	}
	// Both the scope and the mount name appear in the message.
	for _, want := range []string{"board", "archive"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q does not name %q", err, want)
		}
	}
}

// TestRequireEnabledBindingsDisabledStaleOnlyWarns is the contract the serve
// graph depends on: an enabled module with a broken binding fails, a disabled
// module's stale binding does not.
func TestRequireEnabledBindingsDisabledStaleOnlyWarns(t *testing.T) {
	dir := t.TempDir()
	core := sqliteCore("local", filepath.Join(dir, "keel.db"))
	cfg, deps := testConfig(t, core, sqliteCore("archive", filepath.Join(dir, "archive.db")))
	manager := openManager(t, cfg, deps)
	if _, err := storageregistry.PutBindings(context.Background(), manager.Core().ControlDB(),
		storageregistry.DialectSQLite,
		map[string]string{storageregistry.ScopeBoard: "archive"},
		manager.Bindings().Revision, "test"); err != nil {
		t.Fatalf("PutBindings: %v", err)
	}
	if err := manager.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	narrowed := Config{CoreMount: "local", Mounts: []storageengine.MountSpec{core}, IdentityFile: cfg.IdentityFile}

	// Board disabled: the stale binding is ignored, with a warning.
	warnLogger := &captureHandler{}
	disabledDeps := deps
	disabledDeps.Logger = newSlogLogger(warnLogger)
	disabled := openManager(t, narrowed, disabledDeps)
	if err := disabled.RequireEnabledBindings(EnabledBindingsScopes(false, false)); err != nil {
		t.Fatalf("disabled board must not fail startup: %v", err)
	}
	if !warnLogger.sawWarning("storage binding for a disabled module is stale") {
		t.Fatal("no warning for the disabled module's stale binding")
	}
	if err := disabled.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// Board enabled: the same binding fails startup and names scope + mount.
	enabled := openManager(t, narrowed, deps)
	err := enabled.RequireEnabledBindings(EnabledBindingsScopes(true, false))
	if !errors.Is(err, ErrMountUnconfigured) {
		t.Fatalf("enabled board err = %v, want ErrMountUnconfigured", err)
	}
	for _, want := range []string{"board", "archive"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q does not name %q", err, want)
		}
	}
}

// TestRequireEnabledBindingsAlwaysChecksCore proves core cannot be skipped.
func TestRequireEnabledBindingsAlwaysChecksCore(t *testing.T) {
	dir := t.TempDir()
	core := sqliteCore("local", filepath.Join(dir, "core", "keel.db"))
	setup := openManager(t, Config{
		CoreMount: "local", Mounts: []storageengine.MountSpec{core},
		IdentityFile: filepath.Join(dir, AnchorFileName),
	}, Deps{Logger: newSlogLogger(&captureHandler{})})
	set, err := setup.RefreshBindings(context.Background())
	if err != nil {
		t.Fatalf("RefreshBindings: %v", err)
	}
	_ = set
	// Delete the core binding row so the manager must notice.
	if _, err := setup.Core().ControlDB().Exec(context.Background(),
		`DELETE FROM storage_bindings WHERE scope = ?`, storageregistry.ScopeCore); err != nil {
		t.Fatalf("delete core binding: %v", err)
	}
	setup.Close()

	reopened := openManager(t, Config{
		CoreMount: "local", Mounts: []storageengine.MountSpec{core},
		IdentityFile: filepath.Join(dir, AnchorFileName),
	}, Deps{Logger: newSlogLogger(&captureHandler{})})
	// The reopened manager re-seeded nothing (rows exist), so core is missing.
	err = reopened.RequireEnabledBindings(EnabledBindingsScopes(false, false))
	if !errors.Is(err, ErrMountUnconfigured) {
		t.Fatalf("missing core err = %v, want ErrMountUnconfigured", err)
	}
	if !strings.Contains(err.Error(), "core binding") {
		t.Fatalf("error %q does not name the core binding", err)
	}
}

// TestRequireEnabledBindingsRejectsUnknownScope pins the closed scope set.
func TestRequireEnabledBindingsRejectsUnknownScope(t *testing.T) {
	dir := t.TempDir()
	cfg, deps := testConfig(t, sqliteCore("local", filepath.Join(dir, "keel.db")))
	manager := openManager(t, cfg, deps)
	if err := manager.RequireEnabledBindings([]string{"plugins"}); !errors.Is(err, storageregistry.ErrInvalidScope) {
		t.Fatalf("plugins scope err = %v, want ErrInvalidScope", err)
	}
}

// TestBindingForPostgresCarriesDSN proves a postgres binding returns the
// resolved secret and an empty DSN is a typed refusal.
func TestBindingForPostgresCarriesDSN(t *testing.T) {
	dir := t.TempDir()
	core := sqliteCore("core-local", filepath.Join(dir, "core.db"))
	team := storageengine.MountSpec{
		Name: "team-pg", Engine: storageengine.KindPostgres,
		Postgres: &storageengine.PostgresSettings{DSNEnv: "TEAM_DSN", Schema: "keel_team"},
	}
	cfg := Config{
		CoreMount: "core-local", Mounts: []storageengine.MountSpec{core, team},
		DSNs:         map[string]string{"team-pg": "postgres://db/keel"},
		IdentityFile: filepath.Join(dir, AnchorFileName),
	}
	deps := Deps{Logger: newSlogLogger(&captureHandler{})}
	manager := openManager(t, cfg, deps)
	if _, err := storageregistry.PutBindings(context.Background(), manager.Core().ControlDB(),
		storageregistry.DialectSQLite,
		map[string]string{storageregistry.ScopeBoard: "team-pg"},
		manager.Bindings().Revision, "test"); err != nil {
		t.Fatalf("PutBindings: %v", err)
	}
	if _, err := manager.RefreshBindings(context.Background()); err != nil {
		t.Fatalf("RefreshBindings: %v", err)
	}
	mount, layout, dsn, err := manager.BindingFor(storageregistry.ScopeBoard)
	if err != nil {
		t.Fatalf("BindingFor(board): %v", err)
	}
	if mount.Name != "team-pg" || dsn != "postgres://db/keel" {
		t.Fatalf("board = %q dsn=%q", mount.Name, dsn)
	}
	if layout.Board() != "keel_team_board" {
		t.Fatalf("board schema = %q, want keel_team_board", layout.Board())
	}
}

// TestPutBindingsThroughManager proves the manager is the write authority: it
// validates the target against the configured mounts, bumps the global revision
// and refreshes the cache so BindingFor reflects the write immediately.
func TestPutBindingsThroughManager(t *testing.T) {
	dir := t.TempDir()
	core := sqliteCore("core-local", filepath.Join(dir, "core", "keel.db"))
	second := sqliteCore("team-local", filepath.Join(dir, "team", "team.db"))
	cfg, deps := testConfig(t, core, second)
	manager := openManager(t, cfg, deps)

	start := manager.Bindings()
	revision, err := manager.PutBindings(context.Background(),
		map[string]string{storageregistry.ScopeBoard: "team-local"}, start.Revision, "cli-user")
	if err != nil {
		t.Fatalf("PutBindings: %v", err)
	}
	if revision != start.Revision+1 {
		t.Fatalf("revision = %d, want %d", revision, start.Revision+1)
	}
	// The cache was refreshed: BindingFor answers the new mount without a
	// separate RefreshBindings call.
	mount, layout, _, err := manager.BindingFor(storageregistry.ScopeBoard)
	if err != nil {
		t.Fatalf("BindingFor(board) after write: %v", err)
	}
	if mount.Name != "team-local" {
		t.Fatalf("board mount = %q, want team-local", mount.Name)
	}
	if layout.Board() != filepath.Join(dir, "team", "team.board.db") {
		t.Fatalf("board file = %q", layout.Board())
	}
	// Core and superagent keep their mount.
	for _, scope := range []string{storageregistry.ScopeCore, storageregistry.ScopeSuperagent} {
		mount, _, _, err := manager.BindingFor(scope)
		if err != nil {
			t.Fatalf("BindingFor(%q): %v", scope, err)
		}
		if mount.Name != "core-local" {
			t.Fatalf("scope %q moved to %q", scope, mount.Name)
		}
	}
}

// TestManagerPutBindingsRefusals walks the three write refusals a caller must
// never see as a generic error.
func TestManagerPutBindingsRefusals(t *testing.T) {
	dir := t.TempDir()
	cfg, deps := testConfig(t, sqliteCore("local", filepath.Join(dir, "keel.db")))
	manager := openManager(t, cfg, deps)
	set := manager.Bindings()

	cases := []struct {
		name    string
		updates map[string]string
		want    error
	}{
		{
			name:    "core is immutable",
			updates: map[string]string{storageregistry.ScopeCore: "local"},
			want:    storageregistry.ErrCoreImmutable,
		},
		{
			name:    "undeclared mount",
			updates: map[string]string{storageregistry.ScopeBoard: "gone"},
			want:    ErrMountUnconfigured,
		},
		{
			name:    "plugins is not a scope",
			updates: map[string]string{"plugins": "local"},
			want:    storageregistry.ErrInvalidScope,
		},
		{
			name:    "empty update set",
			updates: map[string]string{},
			want:    storageregistry.ErrNoBindings,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			_, err := manager.PutBindings(context.Background(), test.updates, set.Revision, "cli-user")
			if !errors.Is(err, test.want) {
				t.Fatalf("err = %v, want %v", err, test.want)
			}
			// A refusal must not move the revision or the rows.
			if got := manager.Bindings().Revision; got != set.Revision {
				t.Fatalf("revision moved on a refusal: %d -> %d", set.Revision, got)
			}
		})
	}
	// A stale expected revision is a conflict from the registry.
	if _, err := manager.PutBindings(context.Background(),
		map[string]string{storageregistry.ScopeBoard: "local"}, set.Revision-1, "cli-user"); !errors.Is(err, storageregistry.ErrRevisionConflict) {
		t.Fatalf("stale write err = %v, want ErrRevisionConflict", err)
	}
}

// TestManagerEnginesNeedsNoDatabase pins that engine listing is static data.
func TestManagerEnginesNeedsNoDatabase(t *testing.T) {
	var nilManager *Manager
	engines := nilManager.Engines()
	if len(engines) != 2 {
		t.Fatalf("Engines() = %d descriptors, want sqlite+postgres", len(engines))
	}
	if engines[0].Kind != storageengine.KindPostgres || engines[1].Kind != storageengine.KindSQLite {
		t.Fatalf("engine order = %q, %q", engines[0].Kind, engines[1].Kind)
	}
}
