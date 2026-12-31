package storagemount

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/storageengine"
)

func sqliteSpec(name, path string) storageengine.MountSpec {
	return storageengine.MountSpec{
		Name:   name,
		Engine: storageengine.KindSQLite,
		SQLite: &storageengine.SQLiteSettings{Path: path},
	}
}

func TestNewLayoutSQLiteDefault(t *testing.T) {
	// Expectations are built with filepath so the test holds on Windows:
	// filepath.Clean("C:/data/keel.db") is "C:\\data\\keel.db".
	dir := filepath.FromSlash("/data")
	control := filepath.Join(dir, "keel.db")
	layout, err := NewLayout(sqliteSpec("local", control))
	if err != nil {
		t.Fatalf("NewLayout: %v", err)
	}
	if got := layout.Core(); got != control {
		t.Fatalf("Core() = %q, want %q", got, control)
	}
	if got := layout.Tenants(); got != control+".tenants" {
		t.Fatalf("Tenants() = %q, want %q", got, control+".tenants")
	}
	if want := filepath.Join(dir, "keel.board.db"); layout.Board() != want {
		t.Fatalf("Board() = %q, want %q", layout.Board(), want)
	}
	if want := filepath.Join(dir, "keel.superagent.db"); layout.Superagent() != want {
		t.Fatalf("Superagent() = %q, want %q", layout.Superagent(), want)
	}
	if layout.Engine != storageengine.KindSQLite || layout.Mount != "local" {
		t.Fatalf("layout identity = %+v, want local/sqlite", layout)
	}
}

// TestSQLiteStemPreservesDoubleExtension documents the D3 stem rule: the
// stem is the base name minus its last extension. An existing control file
// named keel.db stays keel.board.db for board, which lets a deployment adopt
// today's files without a rename.
func TestSQLiteStemPreservesDoubleExtension(t *testing.T) {
	dir := filepath.FromSlash("/data")
	control := filepath.Join(dir, "keel.control.db")
	layout, err := NewLayout(sqliteSpec("local", control))
	if err != nil {
		t.Fatalf("NewLayout: %v", err)
	}
	if want := filepath.Join(dir, "keel.control.board.db"); layout.Board() != want {
		t.Fatalf("Board() = %q, want %q", layout.Board(), want)
	}
	if want := filepath.Join(dir, "keel.control.superagent.db"); layout.Superagent() != want {
		t.Fatalf("Superagent() = %q, want %q", layout.Superagent(), want)
	}
}

func TestNewLayoutSQLiteExplicitOverrides(t *testing.T) {
	dir := filepath.FromSlash("/data")
	control := filepath.Join(dir, "keel.db")
	tenants := filepath.Join(filepath.FromSlash("/srv"), "tenants")
	board := filepath.Join(filepath.FromSlash("/srv"), "adopted", "board.db")
	agent := filepath.Join(filepath.FromSlash("/srv"), "adopted", "superagent.db")
	spec := sqliteSpec("local", control)
	spec.SQLite.Tenants = tenants
	spec.Namespaces = map[string]string{
		storageengine.ScopeBoard:      board,
		storageengine.ScopeSuperagent: agent,
	}
	layout, err := NewLayout(spec)
	if err != nil {
		t.Fatalf("NewLayout: %v", err)
	}
	if got := layout.Tenants(); got != tenants {
		t.Fatalf("Tenants() = %q, want %q", got, tenants)
	}
	if got := layout.Board(); got != board {
		t.Fatalf("Board() = %q, want the override %q", got, board)
	}
	if got := layout.Superagent(); got != agent {
		t.Fatalf("Superagent() = %q, want the override %q", got, agent)
	}
	// Core is never overridable; validation would have refused a core key.
	if got := layout.Core(); got != control {
		t.Fatalf("Core() = %q, want %q", got, control)
	}
}

func TestNewLayoutSQLiteCleansPaths(t *testing.T) {
	dir := filepath.FromSlash("/data")
	dirty := filepath.Join(dir, ".", "nested", "..", "keel.db")
	clean := filepath.Join(dir, "keel.db")
	layout, err := NewLayout(sqliteSpec("local", dirty))
	if err != nil {
		t.Fatalf("NewLayout: %v", err)
	}
	if got := layout.Core(); got != clean {
		t.Fatalf("Core() = %q, want the cleaned path %q", got, clean)
	}
	if want := filepath.Join(dir, "keel.board.db"); layout.Board() != want {
		t.Fatalf("Board() = %q, want %q", layout.Board(), want)
	}
	if got := layout.Tenants(); got != clean+".tenants" {
		t.Fatalf("Tenants() = %q, want the cleaned suffix", got)
	}
}

func TestNewLayoutCollisions(t *testing.T) {
	cases := []struct {
		name  string
		build func() storageengine.MountSpec
		// want lists substrings the refusal must name.
		want []string
	}{
		{
			name: "sqlite board equals superagent",
			build: func() storageengine.MountSpec {
				dir := filepath.FromSlash("/data")
				spec := sqliteSpec("local", filepath.Join(dir, "keel.db"))
				spec.Namespaces = map[string]string{
					storageengine.ScopeBoard:      filepath.Join(dir, "shared.db"),
					storageengine.ScopeSuperagent: filepath.Join(dir, ".", "shared.db"),
				}
				return spec
			},
			want: []string{"board", "superagent"},
		},
		{
			name: "sqlite board equals core",
			build: func() storageengine.MountSpec {
				control := filepath.Join(filepath.FromSlash("/data"), "keel.db")
				spec := sqliteSpec("local", control)
				spec.Namespaces = map[string]string{storageengine.ScopeBoard: control}
				return spec
			},
			want: []string{"core", "board"},
		},
		{
			name: "sqlite superagent equals core",
			build: func() storageengine.MountSpec {
				control := filepath.Join(filepath.FromSlash("/data"), "keel.db")
				spec := sqliteSpec("local", control)
				spec.Namespaces = map[string]string{storageengine.ScopeSuperagent: control}
				return spec
			},
			want: []string{"core", "superagent"},
		},
		{
			name: "sqlite tenants equals board",
			build: func() storageengine.MountSpec {
				dir := filepath.FromSlash("/data")
				spec := sqliteSpec("local", filepath.Join(dir, "keel.db"))
				spec.SQLite.Tenants = filepath.Join(dir, "keel.board.db")
				return spec
			},
			want: []string{"tenants", "board"},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			_, err := NewLayout(test.build())
			if !errors.Is(err, ErrCollision) {
				t.Fatalf("err = %v, want ErrCollision", err)
			}
			for _, want := range test.want {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("refusal %q does not mention %q", err, want)
				}
			}
		})
	}
}

func TestNewLayoutRejectsInvalidMount(t *testing.T) {
	// The removed postgres engine is refused: no compiled engine exists under
	// that kind, so a spec selecting it fails before any derivation.
	removed := storageengine.MountSpec{Name: "team-pg", Engine: "postgres"}
	if _, err := NewLayout(removed); !errors.Is(err, ErrUnknownEngine) {
		t.Fatalf("engine=postgres err = %v, want ErrUnknownEngine", err)
	}
	// A missing engine is a layout-level refusal.
	unknown := storageengine.MountSpec{Name: "x", Engine: "mysql"}
	if _, err := NewLayout(unknown); !errors.Is(err, ErrUnknownEngine) {
		t.Fatalf("unknown engine err = %v, want ErrUnknownEngine", err)
	}
	// An in-memory SQLite path is not durable.
	memory := sqliteSpec("local", ":memory:")
	if _, err := NewLayout(memory); !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("in-memory path err = %v, want ErrUnsafePath", err)
	}
}

func TestLayoutNamespaceRejectsPlugins(t *testing.T) {
	dir := filepath.FromSlash("/data")
	layout, err := NewLayout(sqliteSpec("local", filepath.Join(dir, "keel.db")))
	if err != nil {
		t.Fatalf("NewLayout: %v", err)
	}
	for scope, want := range map[string]string{
		storageengine.ScopeCore:       filepath.Join(dir, "keel.db"),
		storageengine.ScopeBoard:      filepath.Join(dir, "keel.board.db"),
		storageengine.ScopeSuperagent: filepath.Join(dir, "keel.superagent.db"),
	} {
		if got, err := layout.Namespace(scope); err != nil || got != want {
			t.Fatalf("Namespace(%q) = %q, %v; want %q", scope, got, err, want)
		}
	}
	if _, err := layout.Namespace("plugins"); !errors.Is(err, ErrUnknownNamespace) {
		t.Fatalf("Namespace(plugins) err = %v, want ErrUnknownNamespace", err)
	}
}

func TestIdentityStableAndDistinct(t *testing.T) {
	dir := filepath.FromSlash("/data")
	control := filepath.Join(dir, "keel.db")
	first, err := Identity(sqliteSpec("local", control))
	if err != nil {
		t.Fatalf("Identity: %v", err)
	}
	if len(first) != 64 {
		t.Fatalf("identity %q is not a SHA-256 hex digest", first)
	}
	// The same location under a redundant spelling is the same identity.
	same, err := Identity(sqliteSpec("local", filepath.Join(dir, ".", "nested", "..", "keel.db")))
	if err != nil {
		t.Fatalf("Identity: %v", err)
	}
	if same != first {
		t.Fatalf("identity changed with a redundant path: %q vs %q", same, first)
	}
	// A different control path is a different identity.
	other, err := Identity(sqliteSpec("local", filepath.Join(dir, "other.db")))
	if err != nil {
		t.Fatalf("Identity: %v", err)
	}
	if other == first {
		t.Fatal("two control paths share an identity")
	}
	// The mount name is not part of the identity: renaming a mount must not
	// forge a new database identity, only the location counts.
	renamed, err := Identity(sqliteSpec("renamed", control))
	if err != nil {
		t.Fatalf("Identity: %v", err)
	}
	if renamed != first {
		t.Fatal("identity changed with the mount name")
	}
}

// TestIdentityRelativePathsAreAbsolute pins that a relative control path is
// made absolute before hashing, so the same config resolves to the same identity
// regardless of where the process happens to have been started from... within
// one working directory. Two different working directories remain different
// locations, which is why config loading resolves paths to absolute first.
func TestIdentityRelativePathsAreAbsolute(t *testing.T) {
	relative, err := Identity(sqliteSpec("local", "data/keel.db"))
	if err != nil {
		t.Fatalf("Identity: %v", err)
	}
	absolute, err := Identity(sqliteSpec("local", filepath.Join(mustGetwd(t), "data/keel.db")))
	if err != nil {
		t.Fatalf("Identity: %v", err)
	}
	if relative != absolute {
		t.Fatalf("relative identity %q != absolute identity %q", relative, absolute)
	}
}

func TestIdentityRejectsInvalidMount(t *testing.T) {
	if _, err := Identity(storageengine.MountSpec{Name: "x", Engine: "mysql"}); !errors.Is(err, ErrUnknownEngine) {
		t.Fatalf("err = %v, want ErrUnknownEngine", err)
	}
}

func mustGetwd(t *testing.T) string {
	t.Helper()
	wd, err := filepath.Abs(".")
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return wd
}
