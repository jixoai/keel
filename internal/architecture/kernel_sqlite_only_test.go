package architecture

// Kernel SQLite-only gate (issue #749).
//
// Owner decision: PostgreSQL is removed completely. The kernel, store,
// commands and every production package bind only github.com/liustack/sqlite;
// pgx is not a dependency at all. The gate walks every production Go file under
// cmd/ and internal/ (excluding _test.go) — it is not a hand-picked file list,
// so a new production file that imports pgx or reintroduces a PG kernel
// constructor fails here.
//
// Rules:
//  1. No production Go file may import github.com/jackc/pgx (or pgxpool); the
//     allowlist is empty and no pgx module is in go.mod.
//  2. No production Go file may reference the removed PG store constructors /
//     options or a PostgreSQL backend constant.
//  3. The removed PG definition files (internal/kernel/pg*.go,
//     internal/placement/pg.go, internal/store/pgadapter) must not exist.
//  4. cmd/keel/serve.go and cmd/runtime/main.go must actually construct the
//     SQLite kernel (the gate is not vacuous).
//  5. storageengine advertises sqlite only and rejects engine="postgres".

import (
	"errors"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/storageengine"
)

// pgxProductionAllowlist is intentionally empty: issue #749 removed every
// PostgreSQL provider and the pgx dependency itself. Keeping the map (rather
// than deleting the check) makes the failure message explicit.
var pgxProductionAllowlist = map[string]string{}

// forbiddenKernelRefs are source patterns that must not appear in production
// code. They are matched per non-comment line.
var forbiddenKernelRefs = []string{
	"kernel.NewPG(",
	"kernel.NewPGTestOnly",
	"kernel.PGOption",
	"kernel.WithPlacementAdmission(",
	"placement.NewPGStore",
	"NewPGTestOnly(",
	"PGOption(",
	"NewPGStore(",
	"KindPostgres",
	"BackendPostgres",
	"DialectPostgres",
	"ErrPostgresCoreMount",
}

// removedPGDefinitionFiles must not exist after #749; a reintroduced file fails
// the gate by name.
var removedPGDefinitionFiles = []string{
	"internal/kernel/pg.go",
	"internal/kernel/external_pg.go",
	"internal/kernel/pg_bounded.go",
	"internal/kernel/pg_drafts.go",
	"internal/kernel/pg_range.go",
	"internal/placement/pg.go",
	"internal/placement/pg_run_adapter.go",
	"internal/store/pgadapter",
	"internal/store/pgx_escape.go",
	"internal/pluginstorage/postgres.go",
	"internal/storagemount/postgres_core.go",
}

var productionScanRoots = []string{"cmd", "internal"}

// repoRootForArchitecture resolves the repository root from internal/architecture.
func repoRootForArchitecture(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("repository root not found")
		}
		dir = parent
	}
}

// walkProductionGoFiles calls fn with the repo-relative path and contents of
// every non-test Go file under the production roots.
func walkProductionGoFiles(t *testing.T, root string, fn func(rel, text string)) {
	t.Helper()
	for _, dir := range productionScanRoots {
		base := filepath.Join(root, dir)
		err := filepath.WalkDir(base, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if entry.Name() == "testdata" || entry.Name() == "vendor" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			raw, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Errorf("read %s: %v", path, readErr)
				return nil
			}
			rel, _ := filepath.Rel(root, path)
			fn(filepath.ToSlash(rel), string(raw))
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", base, err)
		}
	}
}

// TestProductionKernelUsesOnlySQLite is the package-wide gate: every production
// Go file under cmd/ and internal/ must not reference the removed PG kernel
// constructors/options or PG backend constants.
func TestProductionKernelUsesOnlySQLite(t *testing.T) {
	root := repoRootForArchitecture(t)
	scanned := 0
	walkProductionGoFiles(t, root, func(rel, text string) {
		scanned++
		for _, line := range strings.Split(text, "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "//") {
				continue
			}
			for _, banned := range forbiddenKernelRefs {
				if strings.Contains(trimmed, banned) {
					t.Errorf("%s references removed PG symbol %q; the kernel binds only github.com/liustack/sqlite", rel, banned)
					break
				}
			}
		}
	})
	if scanned < 50 {
		t.Fatalf("production scan saw only %d Go files; the walk is broken", scanned)
	}
	// The removed PG definition files must not come back.
	for _, rel := range removedPGDefinitionFiles {
		if _, err := os.Stat(filepath.Join(root, rel)); err == nil {
			t.Errorf("%s exists; PostgreSQL was removed completely (issue #749)", rel)
		} else if !errors.Is(err, os.ErrNotExist) {
			t.Errorf("stat %s: %v", rel, err)
		}
	}
	// cmd/keel/serve.go and cmd/runtime/main.go must actually construct the
	// SQLite kernel (the gate is not vacuous).
	for _, rel := range []string{"cmd/keel/serve.go", "cmd/runtime/main.go"} {
		raw, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), "NewSQLite") {
			t.Errorf("%s does not construct the SQLite kernel", rel)
		}
	}
}

// TestProductionCommandsDoNotImportPgxDirectly asserts pgx is not imported by
// any production file (or test file): the dependency was removed from go.mod.
// Imports are parsed (not string-matched) so a comment cannot trip it and an
// aliased import cannot hide.
func TestProductionCommandsDoNotImportPgxDirectly(t *testing.T) {
	root := repoRootForArchitecture(t)
	for _, dir := range productionScanRoots {
		base := filepath.Join(root, dir)
		err := filepath.WalkDir(base, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if entry.Name() == "testdata" || entry.Name() == "vendor" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") {
				return nil
			}
			rel, _ := filepath.Rel(root, path)
			rel = filepath.ToSlash(rel)
			file, parseErr := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if parseErr != nil {
				t.Errorf("parse %s: %v", rel, parseErr)
				return nil
			}
			for _, spec := range file.Imports {
				importPath, unquoteErr := strconv.Unquote(spec.Path.Value)
				if unquoteErr != nil {
					t.Errorf("unquote import in %s: %v", rel, unquoteErr)
					continue
				}
				if strings.HasPrefix(importPath, "github.com/jackc/pgx") || strings.HasPrefix(importPath, "github.com/jackc/puddle") {
					t.Errorf("%s imports %s; pgx was removed with the postgres engine (issue #749)", rel, importPath)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", base, err)
		}
	}
}

// TestCoreMountPostgresIsRejected pins the SQLite-only engine invariant as a
// regression guard: the built-in registry advertises sqlite only, and
// engine="postgres" is rejected with ErrUnknownEngine naming sqlite.
func TestCoreMountPostgresIsRejected(t *testing.T) {
	if _, ok := storageengine.Builtins().Lookup(storageengine.Kind("postgres")); ok {
		t.Fatal("storageengine.Builtins() advertises postgres; only sqlite may be compiled in")
	}
	err := storageengine.ValidateMounts(storageengine.Builtins(), "team-pg", []storageengine.MountSpec{{
		Name:   "team-pg",
		Engine: storageengine.Kind("postgres"),
	}})
	if !errors.Is(err, storageengine.ErrUnknownEngine) {
		t.Fatalf("engine=postgres: err = %v, want ErrUnknownEngine", err)
	}
	if !strings.Contains(err.Error(), "sqlite") {
		t.Fatalf("engine=postgres error does not name sqlite as supported: %v", err)
	}
	// deploymentconfig must refuse the same engine at load with a typed error
	// keyed to the offending mount (See TestPostgresEngineIsRefused in
	// internal/deploymentconfig for the end-to-end load assertion).
	root := repoRootForArchitecture(t)
	raw, err := os.ReadFile(filepath.Join(root, "internal/deploymentconfig/load.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `removedPostgresMountKey`) {
		t.Error("deploymentconfig no longer rejects removed postgres mount keys")
	}
	if strings.Contains(string(raw), "ErrPostgresCoreMount") {
		t.Error("deploymentconfig still references the removed ErrPostgresCoreMount")
	}
}
