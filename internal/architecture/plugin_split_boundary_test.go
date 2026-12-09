package architecture

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Plugin split (change keel-plugin-split) import boundaries.
//
// The board plugin owns the task/channel/thread substrate and must not import
// the superagent plugin (or its store). The superagent plugin may depend on the
// board's public service package, but must not import the board host
// integration (which owns the storage adapters/Surface) and must never import a
// board storage package. The old superagentboard package is deleted, so any
// edge to it is a regression.
const (
	boardPluginImportPath       = "github.com/jixoai/keel/internal/boardplugin"
	boardIntegrationImportPath  = "github.com/jixoai/keel/internal/boardintegration"
	superagentPluginImportPath  = "github.com/jixoai/keel/internal/superagentplugin"
	superagentStoreImportPath   = "github.com/jixoai/keel/internal/superagentstore"
	legacySuperagentBoardImport = "github.com/jixoai/keel/internal/superagentboard"
	superagentImportPath        = "github.com/jixoai/keel/internal/superagent"
	boardModulePrefix           = "github.com/jixoai/keel-board"
)

func TestBoardPluginDoesNotImportSuperagent(t *testing.T) {
	graph := packageGraph(t, boardPluginImportPath)
	for _, forbidden := range []string{
		superagentImportPath,
		superagentPluginImportPath,
		superagentStoreImportPath,
		legacySuperagentBoardImport,
		boardIntegrationImportPath,
	} {
		requireNoImport(t, graph, boardPluginImportPath, forbidden)
	}
}

func TestSuperagentDoesNotImportBoardAdaptersOrDrivers(t *testing.T) {
	// Include test-only imports so a fixture cannot smuggle a board adapter
	// into the dependent's build. Domain types from the board service contract
	// (board/store, board/storage, board/log) are allowed; concrete adapters
	// are not.
	graph := packageGraphWithTests(t, superagentPluginImportPath)
	forbiddenAdapters := []string{
		"github.com/jixoai/keel-board/pgadapter",
		"github.com/jixoai/keel-board/sqliteadapter",
	}
	// github.com/liustack/sqlite is allowed only through keel's own storage
	// packages (internal/store, internal/pluginstorage): SQLite is the
	// always-compiled standard storage, so the core store and the namespace
	// provider link the driver unconditionally. The rule still forbids the
	// driver whenever the chain crosses a keel-board package, which is what the
	// board-adapter boundary actually protects.
	for pkg := range graph {
		for _, prefix := range forbiddenAdapters {
			if pkg != prefix && !strings.HasPrefix(pkg, prefix+"/") {
				continue
			}
			if chain := importChain(graph, superagentPluginImportPath, pkg); chain != nil {
				t.Errorf("boundary violated: %s must not depend on board adapter %s\nimport chain:\n\t%s",
					superagentPluginImportPath, pkg, strings.Join(chain, "\n\t-> "))
			}
		}
	}
	for pkg := range graph {
		if pkg == "modernc.org/sqlite" || strings.HasPrefix(pkg, "modernc.org/sqlite/") {
			t.Errorf("boundary violated: %s depends on modernc.org/sqlite; the SQLite driver is github.com/liustack/sqlite",
				superagentPluginImportPath)
		}
	}
	for pkg := range graph {
		if pkg != "github.com/liustack/sqlite" && !strings.HasPrefix(pkg, "github.com/liustack/sqlite/") {
			continue
		}
		if chain := importChain(graph, superagentPluginImportPath, pkg); chain != nil && crossesBoardModule(chain) {
			t.Errorf("boundary violated: %s must not depend on the SQL driver through a board package %s\nimport chain:\n\t%s",
				superagentPluginImportPath, pkg, strings.Join(chain, "\n\t-> "))
		}
	}
	for _, forbidden := range []string{
		boardIntegrationImportPath,
		legacySuperagentBoardImport,
	} {
		requireNoImport(t, graph, superagentPluginImportPath, forbidden)
	}
}

// crossesBoardModule reports whether any package in the import chain belongs to
// the keel-board module. The driver itself is permitted only on a chain that
// stays inside keel: reaching the SQL driver through a board adapter would be
// the boundary violation.
func crossesBoardModule(chain []string) bool {
	for _, pkg := range chain {
		if pkg == boardModulePrefix || strings.HasPrefix(pkg, boardModulePrefix+"/") {
			return true
		}
	}
	return false
}

func TestSuperagentStoreHasNoBoardDependency(t *testing.T) {
	graph := packageGraph(t, superagentStoreImportPath)
	for _, forbidden := range []string{
		boardPluginImportPath,
		boardIntegrationImportPath,
		superagentPluginImportPath,
		legacySuperagentBoardImport,
		"github.com/jixoai/keel-board",
	} {
		// The board module itself (any subpackage) is the storage/API owner; the
		// superagent store must not reach it.
		if forbidden == "github.com/jixoai/keel-board" {
			for pkg := range graph {
				if strings.HasPrefix(pkg, forbidden) {
					t.Fatalf("%s transitively imports %s", superagentStoreImportPath, pkg)
				}
			}
			continue
		}
		requireNoImport(t, graph, superagentStoreImportPath, forbidden)
	}
}

func TestPluginSplitGuardedPackagesResolve(t *testing.T) {
	out, err := goList(boardPluginImportPath, superagentPluginImportPath, superagentStoreImportPath)
	if err != nil {
		t.Fatalf("go list guarded packages: %v", err)
	}
	if len(out) != 3 {
		t.Fatalf("resolved %d guarded packages, want 3: %v", len(out), out)
	}
}

// TestCoreStoreDoesNotReadPluginOwnedTables is the storage half of the split:
// after the import boundary, the core store must not grow a second write/read
// path into the superagent plugin's tables or the board log. The readiness
// listing (ready.go) and the RLS table list (rls.go) name the tables without
// querying them; schema.sql is DDL, not a read path.
func TestCoreStoreDoesNotReadPluginOwnedTables(t *testing.T) {
	dir := filepath.Join("..", "store")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read core store dir: %v", err)
	}
	allowed := map[string]bool{
		"ready.go": true, // the readiness table list, not a query
		"rls.go":   true, // the RLS apply list, not a query
	}
	// The board log's table names and the superagent plugin's tables. A core
	// store query naming one of these is a boundary regression.
	forbidden := []string{
		"superagent_",
		"board_heads", "board_events", "board_requests",
		"board_actors", "board_watchers", "board_watch_deliveries",
		"board_schedules", "board_audit", "board_sync_",
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || allowed[name] {
			continue
		}
		content, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		for _, table := range forbidden {
			if strings.Contains(string(content), table) {
				t.Errorf("internal/store/%s references plugin-owned table %q; the owning plugin's adapter must serve it", name, table)
			}
		}
	}
}

// TestImporterUsesBoardTaskLink pins the import idempotency mechanism: the
// importer must look up a task's ticket link before creating a ticket (the
// self-projection regression), not only the source-id key after the insert.
func TestImporterUsesBoardTaskLink(t *testing.T) {
	content, err := os.ReadFile(filepath.Join("..", "superagentplugin", "importer.go"))
	if err != nil {
		t.Fatalf("read importer: %v", err)
	}
	source := string(content)
	if !strings.Contains(source, "GetBoardLinkByTask(") {
		t.Fatal("importer does not call GetBoardLinkByTask; a projected board task would be imported as a second ticket")
	}
	if !strings.Contains(source, "projectedBoardTask(") {
		t.Fatal("importer has no projected-task label check")
	}
}
