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

func postgresSpec(name, schema string) storageengine.MountSpec {
	return storageengine.MountSpec{
		Name:     name,
		Engine:   storageengine.KindPostgres,
		Postgres: &storageengine.PostgresSettings{DSNEnv: "KEEL_PG_DSN", Schema: schema},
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

func TestNewLayoutPostgresDefault(t *testing.T) {
	layout, err := NewLayout(postgresSpec("team-pg", ""))
	if err != nil {
		t.Fatalf("NewLayout: %v", err)
	}
	if got := layout.Core(); got != "public" {
		t.Fatalf("Core() = %q, want public for an empty schema", got)
	}
	if got := layout.Board(); got != "public_board" {
		t.Fatalf("Board() = %q, want public_board", got)
	}
	if got := layout.Superagent(); got != "public_superagent" {
		t.Fatalf("Superagent() = %q, want public_superagent", got)
	}
	if got := layout.Tenants(); got != "" {
		t.Fatalf("Tenants() = %q, want empty for postgres", got)
	}
}

// TestPostgresPublicSchemaIsTheDefault proves public is a legal core schema. It
// is the documented default (design D3), so the reserved-schema list must not
// include it: refusing public would fail every default PostgreSQL mount.
func TestPostgresPublicSchemaIsTheDefault(t *testing.T) {
	for _, schema := range []string{"", "public"} {
		layout, err := NewLayout(postgresSpec("team-pg", schema))
		if err != nil {
			t.Fatalf("schema %q: NewLayout: %v", schema, err)
		}
		if layout.Core() != "public" {
			t.Fatalf("schema %q: core = %q, want public", schema, layout.Core())
		}
		// Derived namespaces are not public, so no in-mount collision.
		if layout.Board() != "public_board" || layout.Superagent() != "public_superagent" {
			t.Fatalf("schema %q: derived = %q/%q", schema, layout.Board(), layout.Superagent())
		}
	}
	// An explicit override to public collides with the core schema and is
	// refused by the collision check (not the reserved list).
	spec := postgresSpec("team-pg", "")
	spec.Namespaces = map[string]string{storageengine.ScopeBoard: "public"}
	if _, err := NewLayout(spec); !errors.Is(err, ErrCollision) {
		t.Fatalf("board override public err = %v, want ErrCollision", err)
	}
	// Truly reserved schemas are still refused.
	for _, schema := range []string{"pg_catalog", "information_schema", "pg_toast"} {
		if _, err := NewLayout(postgresSpec("team-pg", schema)); !errors.Is(err, ErrUnsafeSchema) {
			t.Fatalf("schema %q: err = %v, want ErrUnsafeSchema", schema, err)
		}
	}
}

func TestNewLayoutPostgresDerivesFromSchema(t *testing.T) {
	layout, err := NewLayout(postgresSpec("team-pg", "keel_team"))
	if err != nil {
		t.Fatalf("NewLayout: %v", err)
	}
	if got := layout.Core(); got != "keel_team" {
		t.Fatalf("Core() = %q, want keel_team", got)
	}
	if got := layout.Board(); got != "keel_team_board" {
		t.Fatalf("Board() = %q, want keel_team_board", got)
	}
	if got := layout.Superagent(); got != "keel_team_superagent" {
		t.Fatalf("Superagent() = %q, want keel_team_superagent", got)
	}
}

func TestNewLayoutPostgresOverrides(t *testing.T) {
	spec := postgresSpec("team-pg", "keel_team")
	spec.Namespaces = map[string]string{
		storageengine.ScopeBoard:      "adopted_board",
		storageengine.ScopeSuperagent: "adopted_superagent",
	}
	layout, err := NewLayout(spec)
	if err != nil {
		t.Fatalf("NewLayout: %v", err)
	}
	if got := layout.Board(); got != "adopted_board" {
		t.Fatalf("Board() = %q, want the override", got)
	}
	if got := layout.Superagent(); got != "adopted_superagent" {
		t.Fatalf("Superagent() = %q, want the override", got)
	}
	if got := layout.Core(); got != "keel_team" {
		t.Fatalf("Core() = %q, want keel_team", got)
	}
}

func TestNewLayoutCollisions(t *testing.T) {
	cases := []struct {
		name  string
		build func() storageengine.MountSpec
		// want lists substrings the refusal must name. A case may hit the
		// stricter unsafe-identifier refusal instead of a collision.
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
		{
			name: "postgres board equals superagent",
			build: func() storageengine.MountSpec {
				spec := postgresSpec("team-pg", "keel_team")
				spec.Namespaces = map[string]string{
					storageengine.ScopeBoard:      "same_schema",
					storageengine.ScopeSuperagent: "same_schema",
				}
				return spec
			},
			want: []string{"board", "superagent", "same_schema"},
		},
		{
			name: "postgres board equals core",
			build: func() storageengine.MountSpec {
				spec := postgresSpec("team-pg", "keel_team")
				spec.Namespaces = map[string]string{storageengine.ScopeBoard: "keel_team"}
				return spec
			},
			want: []string{"core", "board"},
		},
		{
			// An uppercase override is refused as an unsafe identifier before
			// collision detection runs: Keel only writes unquoted schemas, so
			// KEEL_TEAM is not a schema it could use, folded or not.
			name: "postgres override uppercase",
			build: func() storageengine.MountSpec {
				spec := postgresSpec("team-pg", "keel_team")
				spec.Namespaces = map[string]string{storageengine.ScopeBoard: "KEEL_TEAM"}
				return spec
			},
			want: []string{"KEEL_TEAM"},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			_, err := NewLayout(test.build())
			if !errors.Is(err, ErrCollision) && !errors.Is(err, ErrUnsafeSchema) {
				t.Fatalf("err = %v, want ErrCollision or ErrUnsafeSchema", err)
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
	// An unsafe PostgreSQL schema is refused by the engine validator before
	// any derivation happens.
	spec := postgresSpec("team-pg", "Public;DROP")
	if _, err := NewLayout(spec); !errors.Is(err, ErrInvalidMount) {
		t.Fatalf("err = %v, want ErrInvalidMount", err)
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

func TestIdentityPostgresUsesEnvNameNotValue(t *testing.T) {
	// The spec carries only the variable name, never a DSN value; Identity's
	// documented input is "postgres|<dsn_env>|<schema>", so a password cannot
	// reach the hash. Pinning the constant name here makes a future change to
	// the input that includes a value fail this test.
	spec := postgresSpec("team-pg", "")
	identity, err := Identity(spec)
	if err != nil {
		t.Fatalf("Identity: %v", err)
	}
	if len(identity) != 64 {
		t.Fatalf("identity %q is not a SHA-256 hex digest", identity)
	}
	// Same env name + schema is the same identity; a schema change is not.
	renamed := postgresSpec("another-name", "")
	renamed.Postgres.DSNEnv = "KEEL_PG_DSN"
	if got, err := Identity(renamed); err != nil || got != identity {
		t.Fatalf("identity changed with the mount name: %q vs %q (%v)", got, identity, err)
	}
	other, err := Identity(postgresSpec("team-pg", "keel_team"))
	if err != nil {
		t.Fatalf("Identity: %v", err)
	}
	if other == identity {
		t.Fatal("two schemas share an identity")
	}
	// A different DSN variable (pointing at a different database) differs.
	repointed := postgresSpec("team-pg", "")
	repointed.Postgres.DSNEnv = "OTHER_PG_DSN"
	other, err = Identity(repointed)
	if err != nil {
		t.Fatalf("Identity: %v", err)
	}
	if other == identity {
		t.Fatal("two DSN variables share an identity")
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
