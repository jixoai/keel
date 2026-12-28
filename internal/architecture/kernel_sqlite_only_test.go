package architecture

// Kernel SQLite-only gate (issue #679, T0 architecture requirement).
//
// The kernel MUST be bound only to github.com/liustack/sqlite; PostgreSQL is an
// external mount provider for non-core namespaces (board/superagent/plugins),
// never a kernel/core backend. These guards enforce the invariant structurally
// on the production import graph:
//
//  1. production boot paths (cmd/keel, cmd/runtime, internal/kernel,
//     internal/placement/wiring, internal/storagemount) must not import pgx /
//     pgxpool directly except the external postgres mount provider files;
//  2. no production package may reference the test-only kernel.NewPGTestOnly,
//     the legacy PG kernel store constructor, or placement.NewPGStore;
//  3. cmd/keel/serve.go and cmd/runtime must not call kernel.NewPG or
//     kernel.PGOption.
//
// The README/design caveat: pgx remains linked where the external postgres
// mount provider lives (internal/storagemount probe/location, board/superagent
// PG adapters, internal/store/pgadapter for PG integration tests and external
// mounts). Those are allowed; the kernel boot paths are not.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// productionKernelBootFiles are the files that assemble a production kernel.
// The check is a source scan (not a go list graph) because the legacy PGStore
// code remains compiled in internal/kernel for the KEEL_TEST_DSN integration
// suite; what must never exist is a production call site.
var productionKernelBootFiles = []string{
	"cmd/keel/serve.go",
	"cmd/keel/kernel_backend_sqlite.go",
	"cmd/runtime/main.go",
	"internal/placement/wiring/wiring.go",
	"internal/placement/wiring/fromenv.go",
	"internal/placement/wiring/queue.go",
}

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

// TestProductionKernelBootUsesOnlySQLite asserts the production boot files
// construct the SQLite kernel and never call the legacy PG kernel constructor
// or wire the PG placement store.
func TestProductionKernelBootUsesOnlySQLite(t *testing.T) {
	root := repoRootForArchitecture(t)
	for _, rel := range productionKernelBootFiles {
		path := filepath.Join(root, rel)
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		text := string(raw)
		for _, banned := range []string{
			"kernel.NewPGTestOnly",
			"kernel.PGOption",
			"kernel.WithPlacementAdmission(",
			"placement.NewPGStore",
			"kernel.NewPG(",
		} {
			if strings.Contains(text, banned) {
				t.Errorf("%s contains production PG kernel reference %q; the kernel binds only github.com/liustack/sqlite", rel, banned)
			}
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

// TestProductionCommandsDoNotImportPgxDirectly asserts the direct pgx/pgxpool
// dependency was removed from kernel/core boot paths: internal/kernel,
// internal/placement (including wiring), cmd/keel and cmd/runtime production
// sources must not import github.com/jackc/pgx or pgxpool. The external
// postgres mount provider packages (storagemount probe, board PG adapter,
// pluginstorage) and internal/store/pgadapter are intentionally allowed to
// keep their pgx dependency; they never construct a kernel store.
func TestProductionCommandsDoNotImportPgxDirectly(t *testing.T) {
	root := repoRootForArchitecture(t)
	dirs := []string{
		"internal/kernel",
		"internal/placement",
		"internal/placement/wiring",
		"cmd/keel",
		"cmd/runtime",
	}
	for _, dir := range dirs {
		base := filepath.Join(root, dir)
		_ = filepath.Walk(base, func(path string, info os.FileInfo, err error) error {
			if err != nil || info == nil || info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			raw, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Errorf("read %s: %v", path, readErr)
				return nil
			}
			for _, line := range strings.Split(string(raw), "\n") {
				trimmed := strings.TrimSpace(line)
				if strings.HasPrefix(trimmed, "//") {
					continue
				}
				if strings.Contains(trimmed, `"github.com/jackc/pgx`) {
					rel, _ := filepath.Rel(root, path)
					t.Errorf("%s directly imports pgx (%s); core/kernel/placement/command production code must not depend on pgx", rel, trimmed)
				}
			}
			return nil
		})
	}
}

// TestNoProductionPlacementPGStoreConstruction asserts the legacy
// placement.NewPGStore is only referenced by tests.
func TestNoProductionPlacementPGStoreConstruction(t *testing.T) {
	root := repoRootForArchitecture(t)
	for _, dir := range []string{"internal/placement", "cmd", "internal/servicehost", "internal/httpapi", "internal/harnessapi"} {
		walk := filepath.Join(root, dir)
		_ = filepath.Walk(walk, func(path string, info os.FileInfo, err error) error {
			if err != nil || info == nil || info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			raw, readErr := os.ReadFile(path)
			if readErr != nil {
				return nil
			}
			for _, line := range strings.Split(string(raw), "\n") {
				trimmed := strings.TrimSpace(line)
				if strings.HasPrefix(trimmed, "//") {
					continue
				}
				// The legacy constructor definition lives in placement/pg.go for
				// the PG integration tests; only call sites are forbidden in
				// production.
				if strings.Contains(trimmed, "NewPGStore(") && !strings.HasPrefix(trimmed, "func NewPGStore(") {
					rel, _ := filepath.Rel(root, path)
					t.Errorf("%s constructs placement.NewPGStore in production code; placement is SQLite-only", rel)
					break
				}
			}
			return nil
		})
	}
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
