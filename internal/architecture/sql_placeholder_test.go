package architecture

// Numbered SQL placeholders on SQLite (issues #119, #88).
//
// SQLite's core grammar binds both `?N` and `$N` to index N, but `$N` is also
// the spelling a driver may parse as a *named* parameter (index assigned by
// first appearance). Keel's SQLite SQL therefore uses `?N` only. This guard:
//
//  1. fails when a string literal in SQLite-only code builds a `$N` bind
//     marker: a literal `$N`, a format-built `$%d`, or a SQL fragment that ends
//     with `$` before a concatenated index;
//  2. fails when a `$N` fragment in internal/store is handed to the SQLite
//     backend (`s.sqlite.<method>(..., "AND x = $2", ...)`);
//  3. fails when a dual-dialect package still writes `$N` but has lost the
//     storage.SQLitePlaceholders / storage.RebindSQLite boundary that makes
//     that spelling portable.
//
// Exemption: a literal is skipped when a comment containing
// `sqlplaceholder:allow` sits on its line or the line above (the parity test's
// `$N` controls use this). The marker is deliberately narrow: a whole file is
// never exempted, so a new statement cannot ride on an old exemption.
//
// Wiring: this is a Go test in the guard package, so the CI `go test -race -p 1
// ./...` job runs it; `go test ./internal/architecture` is the local form.

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const placeholderAllowMarker = "sqlplaceholder:allow"

// sqliteOnlyDirs lists directories whose base name rule decides what runs on
// SQLite. A file whose name contains "sqlite" runs only on the SQLite adapter;
// the sqliteadapter directory is scanned whole because its support files
// (schema.go, tenant_guard.go, authorizer.go) run SQL without a sqlite prefix.
var sqliteOnlyDirs = []string{
	"internal/store",
	"internal/placement",
	"internal/kernel",
	"internal/harnessapi",
	"internal/pluginstorage",
}

// sqliteOnlyExtraFiles are SQLite-only statements that do not live in a
// sqlite-named file: placement's session check reads the tenant file directly
// in the SQLite branch of the wiring file.
var sqliteOnlyExtraFiles = []string{
	"internal/placement/wiring/wiring.go",
}

// dualDialectSQLFiles write one SQL text for PostgreSQL (`$N`) and SQLite.
// They are portable only while their package normalizes at the SQLite
// boundary, so the guard requires that boundary whenever these files still use
// `$N`.
var dualDialectSQLFiles = []string{
	"internal/handoff/registry_db.go",
	"internal/superagentstore/store.go",
	"internal/superagentstore/links.go",
	"internal/boardconfigstore/boardconfigstore.go",
	"internal/storageregistry/bindings.go",
	"internal/storageregistry/meta.go",
}

type placeholderFinding struct {
	file    string
	line    int
	risk    string
	snippet string
}

// TestSQLiteSQLUsesQuestionPlaceholders is the static gate.
func TestSQLiteSQLUsesQuestionPlaceholders(t *testing.T) {
	root := repoRoot(t)
	files := sqliteOnlyFiles(t, root)
	if len(files) < 60 {
		t.Fatalf("only %d SQLite-only files found under %s; the guard would pass vacuously", len(files), root)
	}
	findings, err := scanDollarPlaceholders(root, files)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	for _, f := range findings {
		t.Errorf("%s:%d: %s in SQLite-only SQL; numbered bind markers must be ?N (same index, same argument order).\n"+
			"      %s\n      If this is a deliberate PostgreSQL-form control, add a //%s <reason> comment.",
			f.file, f.line, f.risk, f.snippet, placeholderAllowMarker)
	}
	t.Logf("scanned %d SQLite-only files; %d forbidden placeholders", len(files), len(findings))
}

// TestNoDollarFragmentsReachSQLiteBackend catches the cross-file form the file
// rule cannot see: a PostgreSQL file that builds a `$N` fragment and passes it
// to the SQLite backend.
func TestNoDollarFragmentsReachSQLiteBackend(t *testing.T) {
	root := repoRoot(t)
	storeDir := filepath.Join(root, "internal/store")
	entries, err := os.ReadDir(storeDir)
	if err != nil {
		t.Fatalf("read %s: %v", storeDir, err)
	}
	scanned := 0
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.Contains(name, "sqlite") {
			continue
		}
		path := filepath.Join(storeDir, name)
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		scanned++
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			receiver, ok := selector.X.(*ast.SelectorExpr)
			if !ok || receiver.Sel.Name != "sqlite" {
				return true
			}
			for _, arg := range call.Args {
				lit, ok := arg.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					continue
				}
				if risk, found := dollarPlaceholderRisk(lit.Value); found {
					t.Errorf("%s:%d: %s() receives the fragment %q; SQLite SQL uses ?N (same index, same argument order)",
						name, fset.Position(lit.Pos()).Line, selector.Sel.Name, risk)
				}
			}
			return true
		})
	}
	if scanned < 40 {
		t.Fatalf("only %d non-SQLite store files scanned; the guard would pass vacuously", scanned)
	}
}

// TestDualDialectPackagesKeepTheRewrite fails when a dual-dialect file still
// uses `$N` after its package lost the SQLite normalization boundary.
func TestDualDialectPackagesKeepTheRewrite(t *testing.T) {
	root := repoRoot(t)
	for _, rel := range dualDialectSQLFiles {
		path := filepath.Join(root, rel)
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s is missing; update the dual-dialect placeholder list: %v", rel, err)
			continue
		}
		findings, err := scanDollarPlaceholders(root, []string{path})
		if err != nil {
			t.Fatalf("scan %s: %v", rel, err)
		}
		if len(findings) == 0 {
			continue // the file moved to ?N; nothing to normalize
		}
		dir := filepath.Dir(path)
		if !packageUsesRewrite(t, dir) {
			t.Errorf("%s still uses $N but %s no longer calls storage.SQLitePlaceholders/RebindSQLite; "+
				"a SQLite driver that binds $N by appearance order would reorder every argument", rel, dir)
		}
	}
}

// TestPlaceholderGateFailsOnDeliberateFixture is the gate's own negative
// control: the scanner must find a planted `$N` and must ignore `?N` and a
// marked control.
func TestPlaceholderGateFailsOnDeliberateFixture(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatalf("write fixture: %v", err)
		}
		return path
	}
	bad := write("bad.go", "package fixture\n\nvar bad = `SELECT $2, $1`\n")
	good := write("good.go", "package fixture\n\nvar good = `SELECT ?2, ?1`\n")
	allowed := write("allowed.go", "package fixture\n\n// sqlplaceholder:allow control\nvar allowed = `SELECT $2, $1`\n")
	formatBuilt := write("format.go", "package fixture\n\nimport \"fmt\"\n\nvar built = fmt.Sprintf(\"SELECT x FROM t LIMIT $%d\", 2)\n")
	trailing := write("trailing.go", "package fixture\n\nvar trailing = \"SELECT x FROM t LIMIT $\" + \"2\"\n")
	notSQL := write("notsql.go", "package fixture\n\nvar testName = \"^TestWALCrashHelper$\"\n")

	findings, err := scanDollarPlaceholders(dir, []string{bad})
	if err != nil {
		t.Fatalf("scan bad fixture: %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("planted $N produced %d findings, want 1: %+v", len(findings), findings)
	}
	findings, err = scanDollarPlaceholders(dir, []string{good})
	if err != nil {
		t.Fatalf("scan good fixture: %v", err)
	}
	if len(findings) != 0 {
		t.Fatalf("?N produced %d findings, want 0: %+v", len(findings), findings)
	}
	findings, err = scanDollarPlaceholders(dir, []string{allowed})
	if err != nil {
		t.Fatalf("scan allowed fixture: %v", err)
	}
	if len(findings) != 0 {
		t.Fatalf("marked control produced %d findings, want 0: %+v", len(findings), findings)
	}
	for name, path := range map[string]string{"format-built": formatBuilt, "trailing": trailing} {
		findings, err = scanDollarPlaceholders(dir, []string{path})
		if err != nil {
			t.Fatalf("scan %s fixture: %v", name, err)
		}
		if len(findings) != 1 {
			t.Fatalf("%s $ fixture produced %d findings, want 1: %+v", name, len(findings), findings)
		}
	}
	findings, err = scanDollarPlaceholders(dir, []string{notSQL})
	if err != nil {
		t.Fatalf("scan non-SQL fixture: %v", err)
	}
	if len(findings) != 0 {
		t.Fatalf("non-SQL trailing $ produced %d findings, want 0: %+v", len(findings), findings)
	}
}

// sqliteOnlyFiles returns the absolute paths of SQLite-only Go files.
func sqliteOnlyFiles(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	for _, rel := range sqliteOnlyDirs {
		dir := filepath.Join(root, rel)
		err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				switch entry.Name() {
				case "testdata", "node_modules":
					return filepath.SkipDir
				}
				return nil
			}
			name := entry.Name()
			if !strings.HasSuffix(name, ".go") {
				return nil
			}
			// sqliteadapter support files run SQL without a sqlite prefix.
			inAdapter := strings.Contains(filepath.ToSlash(path), "/internal/store/sqliteadapter/")
			if !inAdapter && !strings.Contains(strings.ToLower(name), "sqlite") {
				return nil
			}
			files = append(files, path)
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
	}
	for _, rel := range sqliteOnlyExtraFiles {
		files = append(files, filepath.Join(root, rel))
	}
	sort.Strings(files)
	return files
}

// scanDollarPlaceholders reports every string literal with a `$N` marker that
// is not exempted by a nearby sqlplaceholder:allow comment.
func scanDollarPlaceholders(root string, paths []string) ([]placeholderFinding, error) {
	var findings []placeholderFinding
	for _, path := range paths {
		src, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, src, parser.ParseComments)
		if err != nil {
			return nil, err
		}
		exempt := allowedLines(fset, file)
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			rel = path
		}
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			marker, found := dollarPlaceholderRisk(lit.Value)
			if !found {
				return true
			}
			start := fset.Position(lit.Pos()).Line
			end := fset.Position(lit.End()).Line
			for line := start - 1; line <= end; line++ {
				if exempt[line] {
					return true
				}
			}
			snippet := strings.Join(strings.Fields(lit.Value), " ")
			if len(snippet) > 120 {
				snippet = snippet[:120]
			}
			findings = append(findings, placeholderFinding{
				file: filepath.ToSlash(rel), line: start, risk: marker, snippet: snippet,
			})
			return true
		})
	}
	return findings, nil
}

// dollarPlaceholderRisk classifies a raw Go literal that would build a `$N`
// bind marker: a literal `$N`, a format-built `$%d`, or a SQL fragment whose
// text ends with `$` before a concatenated index.
func dollarPlaceholderRisk(literal string) (string, bool) {
	for i := 0; i+1 < len(literal); i++ {
		if literal[i] != '$' {
			continue
		}
		switch next := literal[i+1]; {
		case next >= '1' && next <= '9':
			j := i + 1
			for j < len(literal) && literal[j] >= '0' && literal[j] <= '9' {
				j++
			}
			return fmt.Sprintf("$N placeholder %q", literal[i:j]), true
		case next == '%':
			return "format-built $ placeholder ($%)", true
		}
	}
	trimmed := strings.TrimSpace(strings.Trim(literal, "`\""))
	if strings.HasSuffix(trimmed, "$") && literalHasSQLKeyword(literal) {
		return "trailing $ followed by a concatenated index", true
	}
	return "", false
}

// literalHasSQLKeyword keeps the trailing-$ rule off non-SQL strings such as a
// test-name regex anchor.
func literalHasSQLKeyword(literal string) bool {
	lower := strings.ToLower(literal)
	for _, keyword := range []string{"select ", "insert ", "update ", "delete ", "where ", "limit ", "order by", "values "} {
		if strings.Contains(lower, keyword) {
			return true
		}
	}
	return false
}

// allowedLines returns the source lines covered by a sqlplaceholder:allow
// comment. A literal is exempt when the marker is on its line or the line above
// it, so a multi-line control comments the statement, not each line.
func allowedLines(fset *token.FileSet, file *ast.File) map[int]bool {
	lines := make(map[int]bool)
	for _, group := range file.Comments {
		for _, comment := range group.List {
			if !strings.Contains(comment.Text, placeholderAllowMarker) {
				continue
			}
			for line := fset.Position(comment.Pos()).Line; line <= fset.Position(comment.End()).Line; line++ {
				lines[line] = true
			}
		}
	}
	return lines
}

// packageUsesRewrite reports whether any Go file in dir references the shared
// SQLite placeholder boundary.
func packageUsesRewrite(t *testing.T, dir string) bool {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		src, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", entry.Name(), err)
		}
		if strings.Contains(string(src), "RebindSQLite") || strings.Contains(string(src), "SQLitePlaceholders") {
			return true
		}
	}
	return false
}

// repoRoot is the worktree root: guard tests run in their package directory.
func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("repo root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("repo root %s has no go.mod: %v", root, err)
	}
	return root
}
