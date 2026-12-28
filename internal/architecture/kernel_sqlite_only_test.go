package architecture

// Kernel SQLite-only gate (issue #679, T0 architecture requirement).
//
// The kernel MUST be bound only to github.com/liustack/sqlite; PostgreSQL is an
// external mount provider for non-core namespaces (board/superagent/plugins),
// never a kernel/core backend. The gate walks every production Go file under
// cmd/ and internal/ (excluding _test.go) — it is not a hand-picked file list,
// so a new production file that calls a PG kernel constructor or imports pgx
// outside the external mount provider fails here.
//
// Rules:
//  1. No production Go file may reference the legacy PG kernel store
//     constructors/options (kernel.NewPG, kernel.NewPGTestOnly,
//     kernel.PGOption, kernel.WithPlacementAdmission, placement.NewPGStore) or
//     call placement.NewPGStore. The legacy definitions stay compiled in
//     internal/kernel/pg.go and internal/placement/pg.go for PG integration
//     tests only; those two definition files are the explicit allowlist.
//  2. No production Go file may import github.com/jackc/pgx or pgxpool except
//     the external postgres mount provider and PG integration-test harnesses
//     listed in pgxProductionAllowlist with their reason.
//  3. cmd/keel/serve.go and cmd/runtime/main.go must actually construct the
//     SQLite kernel (the gate is not vacuous).
//  4. storageengine/deploymentconfig reject a postgres core_mount.

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pgxProductionAllowlist is the complete set of production (non-_test.go) files
// allowed to import github.com/jackc/pgx. Each entry is an external PostgreSQL
// mount provider / PG integration harness whose own store or fixture needs pgx;
// none of them constructs a kernel store for core data.
var pgxProductionAllowlist = map[string]string{
	"internal/storagemount/postgres_core.go":      "external postgres mount placement/location (probe/location helpers only; rejects core_mount)",
	"internal/storagemount/probe.go":              "external postgres mount probe for board/superagent/plugins namespaces",
	"internal/pluginstorage/postgres.go":          "external postgres namespace provider for plugins",
	"internal/boardintegration/surface.go":        "board PostgreSQL external mount integration surface",
	"internal/boardintegration/channel_owners.go": "board PostgreSQL external mount integration surface",
	"internal/store/pgadapter/pgadapter.go":       "PostgreSQL adapter behind the external mount / PG integration tests",
	"internal/store/pgx_escape.go":                "explicit pgx escape hatches (pgxTx/pgxConn/pgxPool) for PG-only store paths",
	"internal/store/store.go":                     "PostgreSQL adapter open path (external mount/tests; SQLite is the kernel core)",
	"internal/store/tasks.go":                     "PostgreSQL task/submission projection (PG external integration tests)",
	"internal/store/relations.go":                 "PostgreSQL resource-relations projection (PG external integration tests)",
	"internal/store/file_manifest.go":             "PostgreSQL file-manifest projection (PG external integration tests)",
	"cmd/e2e/main.go":                             "Unix-only E2E harness; mcp-apps scenario audits the product shell's PostgreSQL fixture",
	"cmd/e2e/mcp_apps.go":                         "Unix-only E2E harness; mcp-apps scenario audits the product shell's PostgreSQL fixture",
	"cmd/r1diff/main.go":                          "Unix-only R1 differential harness; resets the PostgreSQL database for the pre-SQLite pinned baseline",
}

// legacySeamDefinitionFiles are the only production files allowed to contain
// the legacy PG kernel/placement definitions. They are compiled for the PG
// integration suite; no production call site may reference them.
var legacySeamDefinitionFiles = map[string]string{
	"internal/kernel/pg.go":    "legacy PGStore definition + NewPGTestOnly/PGOption seam (PG integration tests only)",
	"internal/placement/pg.go": "legacy placement PGStore definition (PG integration tests only)",
}

// forbiddenKernelRefs are source patterns that must not appear in production
// code (except the seam definition files above). They are matched per
// non-comment line.
var forbiddenKernelRefs = []string{
	"kernel.NewPG(",
	"kernel.NewPGTestOnly",
	"kernel.PGOption",
	"kernel.WithPlacementAdmission(",
	"placement.NewPGStore",
	"NewPGTestOnly(",
	"PGOption(",
	"NewPGStore(",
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
// Go file under cmd/ and internal/ must not reference the legacy PG kernel
// constructors/options or call placement.NewPGStore.
func TestProductionKernelUsesOnlySQLite(t *testing.T) {
	root := repoRootForArchitecture(t)
	scanned := 0
	walkProductionGoFiles(t, root, func(rel, text string) {
		scanned++
		if _, seam := legacySeamDefinitionFiles[rel]; seam {
			return
		}
		for _, line := range strings.Split(text, "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "//") {
				continue
			}
			for _, banned := range forbiddenKernelRefs {
				if strings.Contains(trimmed, banned) {
					t.Errorf("%s references production PG kernel symbol %q; the kernel binds only github.com/liustack/sqlite", rel, banned)
					break
				}
			}
		}
	})
	if scanned < 50 {
		t.Fatalf("production scan saw only %d Go files; the walk is broken", scanned)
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

// TestProductionCommandsDoNotImportPgxDirectly asserts the direct pgx/pgxpool
// dependency is confined to the explicit external-postgres-mount allowlist.
// Kernel, placement, commands and any new production package outside that list
// must not import pgx.
func TestProductionCommandsDoNotImportPgxDirectly(t *testing.T) {
	root := repoRootForArchitecture(t)
	walkProductionGoFiles(t, root, func(rel, text string) {
		if reason, ok := pgxProductionAllowlist[rel]; ok {
			_ = reason
			return
		}
		for _, line := range strings.Split(text, "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "//") {
				continue
			}
			if strings.Contains(trimmed, `"github.com/jackc/pgx`) {
				t.Errorf("%s directly imports pgx (%s); add an explicit external-mount allowlist entry only if this is not a kernel/core path", rel, trimmed)
			}
		}
	})
}

// TestCoreMountPostgresIsRejected pins the config-level invariant as a
// regression guard: the validator rejects a postgres core.
func TestCoreMountPostgresIsRejected(t *testing.T) {
	root := repoRootForArchitecture(t)
	raw, err := os.ReadFile(filepath.Join(root, "internal/storageengine/mount.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "ErrPostgresCoreMount") {
		t.Error("storageengine.ValidateMounts does not define ErrPostgresCoreMount")
	}
	deployRaw, err := os.ReadFile(filepath.Join(root, "internal/deploymentconfig/mounts.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(deployRaw), "ErrPostgresCoreMount") {
		t.Error("deploymentconfig does not map ErrPostgresCoreMount to storage.core_mount")
	}
}
