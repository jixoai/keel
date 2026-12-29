package architecture

// Numbered SQL placeholders on SQLite (issues #119, #88).
//
// SQLite's core grammar treats `$N` as a *named* parameter whose index comes
// from first appearance, while `?N` is the explicit positional parameter with
// index N. Keel's SQLite SQL therefore uses `?N` only. This guard:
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
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const placeholderAllowMarker = "sqlplaceholder:allow"

// SQLite-executed SQL is discovered, not listed by directory.
//
// Three discovery rules cover every way a statement reaches the SQLite engine:
//
//  1. NAME: a Go file whose name contains "sqlite", anywhere under internal/
//     or cmd/. This is where almost every SQLite statement lives, including
//     the per-adapter test fixtures; cmd/ is scanned because harnesses such as
//     cmd/e2e open their own SQLite handle and run SQL directly.
//  2. ADAPTER SUPPORT: the whole internal/store/sqliteadapter directory, whose
//     schema.go/tenant_guard.go/authorizer.go run SQL without a sqlite prefix.
//  3. EXECUTION: any Go file that imports github.com/liustack/sqlite or opens a
//     SQLite handle itself (`sql.Open("sqlite", ...)`, `sql.OpenDB`, `sqlite.Driver`).
//     This is what caught internal/storagemount/reset_test.go, which asserts on
//     a SQLite backup file through its own read-only handle: it is not
//     sqlite-named and would otherwise escape both the conversion and the gate.
//
// The rules cannot see a file that reaches SQLite through the store's tenant
// boundary (st.TenantQuery / TenantScoped + tx.Exec) without importing the
// engine or carrying a sqlite name; sqliteExtraExecutedFiles lists those
// blind spots explicitly and the per-root test pins them.
//
// A discovery completeness test asserts that every file matching any rule is in
// the scanned set, so a new shape cannot silently drop out.

const (
	sqliteAdapterDir = "internal/store/sqliteadapter"
	sqliteNameNeedle = "sqlite"
)

// sqliteDiscoveryRoots are the trees the discovery rules walk. cmd/ is included
// because command harnesses (cmd/e2e, cmd/chaos) open their own SQLite handles
// and run SQL against them.
var sqliteDiscoveryRoots = []string{"internal", "cmd"}

// sqliteExecutionNeedles mark a file that opens or links the SQLite engine
// itself. A file containing one executes (or directly frames) SQLite SQL.
var sqliteExecutionNeedles = []string{
	`"github.com/liustack/sqlite"`,
	`sql.Open("sqlite"`,
	`sql.OpenDB(`,
	`sqlite.Driver`,
}

// sqliteGateSelf is the guard's own file. It contains the needles above as
// string data (and its own planted fixtures), so it must not scan itself.
const sqliteGateSelf = "internal/architecture/sql_placeholder_test.go"

// mixedDialectBranchFiles mix PostgreSQL and SQLite in one file: they branch on
// `s.sqlite != nil` or `s.identity != nil` (or `store.BackendSQLite`) and
// return before the statement on the SQLite path, or delegate to a SQLite
// backend method. Their plain `$N` statements are PostgreSQL-only and correct
// as written, so the literal rule does not scan them. What the gate does
// enforce for these files:
//
//   - TestNoDollarFragmentsReachSQLiteBackend fails if a `$N` fragment is passed
//     to the SQLite backend from any of them;
//   - TestMixedDialectBranchFilesAreStillMixed fails if an entry below no longer
//     contains a SQLite branch, so the exemption cannot outlive its reason;
//   - TestSQLiteDiscoveryIsComplete fails if the file starts opening a SQLite
//     handle itself (then it moves into the scanned set).
//
// A file whose SQLite branch writes its own `$N` statement must move it to a
// `?N` statement (or to an `sqlplaceholder:allow`-marked control); adding a new
// entry here is not a way to exempt one.
var mixedDialectBranchFiles = []string{
	"internal/store/approval_provenance.go",
	"internal/store/blob.go",
	"internal/store/blob_lifecycle.go",
	"internal/store/blob_refs.go",
	"internal/store/browser_port_journal.go",
	"internal/store/byte_usage.go",
	"internal/store/command_invocations.go",
	"internal/store/external.go",
	"internal/store/file_manifest.go",
	"internal/store/jobs.go",
	"internal/store/mcp_app_audit.go",
	"internal/store/mcp_app_context.go",
	"internal/store/mcp_oauth.go",
	"internal/store/model_settings.go",
	"internal/store/notification.go",
	"internal/store/placement_tenant.go",
	"internal/store/plugin.go",
	"internal/store/plugin_actions.go",
	"internal/store/plugin_platform.go",
	"internal/store/ready.go",
	"internal/store/rls.go",
	"internal/store/runs.go",
	"internal/store/secrets.go",
	"internal/store/session_checkpoint_policy.go",
	"internal/store/session_fork.go",
	"internal/store/session_ownership.go",
	"internal/store/store.go",
	"internal/store/subagent_links.go",
	"internal/store/supervision.go",
	"internal/store/tasks.go",
	"internal/store/tenant_rows.go",
	"internal/store/tenant_scope.go",
	"internal/store/tenants.go",
	"internal/store/triggers.go",
	"internal/harnessapi/session_query_pg.go",
	"internal/harnessapi/sessions_pg.go",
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

// sqliteExtraExecutedFiles execute SQLite SQL without matching any discovery
// rule: they neither carry "sqlite" in the file name nor open a SQLite handle,
// because they reach the engine through the store's tenant boundary.
//
//   - wiring.go's SQLite branch runs its session check with st.TenantQuery;
//   - tenant_watch_test.go appends through TenantScoped and tx.Exec.
//
// The tenant boundary is still SQLite SQL, so both must stay scanned. A new
// entry needs the same shape (SQLite-only SQL that no rule can see) and must
// be added to TestGateCoversEverySQLiteDiscoveryRoot.
var sqliteExtraExecutedFiles = []string{
	"internal/placement/wiring/wiring.go",
	"internal/store/tenant_watch_test.go",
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
	files := sqliteExecutedFiles(t, root)
	if len(files) < 100 {
		t.Fatalf("only %d SQLite-executed files found under %s; the guard would pass vacuously", len(files), root)
	}
	findings, err := scanDollarPlaceholders(root, files)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	for _, f := range findings {
		t.Errorf("%s:%d: %s in SQLite-executed SQL; numbered bind markers must be ?N (same index, same argument order).\n"+
			"      %s\n      If this is a deliberate PostgreSQL-form control, add a //%s <reason> comment.",
			f.file, f.line, f.risk, f.snippet, placeholderAllowMarker)
	}
	t.Logf("scanned %d SQLite-executed files; %d forbidden placeholders", len(files), len(findings))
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

// TestSQLiteDiscoveryIsComplete is the anti-vacuity check for the discovery
// rules: every file matching NAME, ADAPTER SUPPORT or EXECUTION must be either
// scanned or a listed mixed-branch file. A new sqlite-named file, a new adapter
// support file, or a new file that opens its own SQLite handle therefore cannot
// slip past the gate the way internal/storagemount/reset_test.go did.
func TestSQLiteDiscoveryIsComplete(t *testing.T) {
	root := repoRoot(t)
	scanned := sqliteExecutedFiles(t, root)
	scannedSet := make(map[string]bool, len(scanned))
	for _, path := range scanned {
		rel, err := filepath.Rel(root, path)
		if err != nil {
			t.Fatalf("rel %s: %v", path, err)
		}
		scannedSet[filepath.ToSlash(rel)] = true
	}

	var gaps []string
	for _, dir := range sqliteDiscoveryRoots {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, entry os.DirEntry, err error) error {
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
			if !strings.HasSuffix(entry.Name(), ".go") {
				return nil
			}
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return relErr
			}
			rel = filepath.ToSlash(rel)
			matches := strings.Contains(strings.ToLower(entry.Name()), sqliteNameNeedle) ||
				rel == sqliteAdapterDir || strings.HasPrefix(rel, sqliteAdapterDir+"/") ||
				fileExecutesSQLite(t, path)
			if !matches {
				return nil
			}
			// The guard's own file holds the needles and fixtures as data.
			if rel == sqliteGateSelf {
				return nil
			}
			if scannedSet[rel] {
				return nil
			}
			if isMixedDialectBranchAt(root, rel) && listedMixedDialectBranch(rel) {
				return nil
			}
			gaps = append(gaps, rel)
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
	}
	for _, rel := range gaps {
		t.Errorf("%s executes or is named for SQLite but is neither scanned nor a listed mixed-dialect branch; "+
			"a `$N` there would not be gated", rel)
	}
	t.Logf("discovery: %d scanned files, %d mixed-dialect branches, %d gaps",
		len(scanned), len(mixedDialectBranchFiles), len(gaps))
}

// TestMixedDialectBranchFilesAreStillMixed keeps the exemption honest: a listed
// file must still contain a SQLite branch. If it stops branching (or is
// renamed), the entry is stale and the file belongs in the scanned set.
func TestMixedDialectBranchFilesAreStillMixed(t *testing.T) {
	root := repoRoot(t)
	if len(mixedDialectBranchFiles) == 0 {
		t.Fatalf("no mixed-dialect branch files listed; the exemption would be vacuous")
	}
	for _, rel := range mixedDialectBranchFiles {
		path := filepath.Join(root, rel)
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s is missing; remove it from mixedDialectBranchFiles: %v", rel, err)
			continue
		}
		if !isMixedDialectBranch(rel) {
			t.Errorf("%s no longer contains a SQLite branch; remove the exemption so the literal gate scans it", rel)
		}
	}
}

// isMixedDialectBranch reports whether the file still branches on the SQLite
// backend. Both spellings the store uses are accepted: the `s.sqlite` backend
// handle and the explicit `BackendSQLite` selector.
func isMixedDialectBranch(rel string) bool {
	return isMixedDialectBranchAt(repoRootOrEmpty(), rel)
}

// TestMixedDialectDollarStatementsStayOffSQLitePath proves the file exemption is
// real rather than a name list. A `$N` statement in an exempted file is accepted
// only when it cannot reach SQLite:
//
//  1. the enclosing function returns on a SQLite guard before the statement
//     (`s.sqlite`/`s.identity`/`BackendSQLite` with a return), or
//  2. every statement call in the function runs on `s.pool`, which is a
//     `failClosedDB` in SQLite mode (sqlite_open.go assigns it), or
//  3. the function takes a PostgreSQL transaction/connection parameter and is
//     listed in pgTypedParameterHelpers, whose signature the test re-checks.
//
// Anything else fails: a `$N` that could reach the SQLite engine would bind by
// appearance order there.
func TestMixedDialectDollarStatementsStayOffSQLitePath(t *testing.T) {
	root := repoRoot(t)
	for _, rel := range mixedDialectBranchFiles {
		path := filepath.Join(root, rel)
		fset := token.NewFileSet()
		src, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("read %s: %v", rel, err)
			continue
		}
		file, err := parser.ParseFile(fset, path, src, 0)
		if err != nil {
			t.Errorf("parse %s: %v", rel, err)
			continue
		}
		ast.Inspect(file, func(n ast.Node) bool {
			decl, ok := n.(*ast.FuncDecl)
			if !ok || decl.Body == nil || decl.Recv == nil {
				return true
			}
			var markers []int
			ast.Inspect(decl.Body, func(m ast.Node) bool {
				lit, ok := m.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				value, uerr := strconv.Unquote(lit.Value)
				if uerr != nil || !dollarMarkerPattern.MatchString(value) {
					return true
				}
				markers = append(markers, fset.Position(lit.Pos()).Line)
				return true
			})
			if len(markers) == 0 {
				return true
			}
			// A `$N` inside the SQLite branch body is executed on SQLite by
			// definition: no guard or pool exemption can excuse it.
			for _, line := range sqliteBranchMarkerLines(decl.Body, fset) {
				t.Errorf("%s:%d: %s.%s writes a $N statement inside its SQLite branch; "+
					"SQLite SQL spells numbered markers ?N",
					rel, line, rel, decl.Name.Name)
			}
			guards := sqliteGuardLines(decl.Body, fset)
			poolOnly := allStatementsUsePool(decl.Body) || allStatementsUsePGParams(decl)
			pgTyped := pgTypedParameterHelpers[rel+"."+decl.Name.Name]
			if pgTyped && !takePGParameter(decl) {
				t.Errorf("%s: pgTypedParameterHelpers lists %s, but its signature takes no "+
					"transaction/connection parameter; remove it so the literal gate applies", rel, decl.Name.Name)
			}
			for _, line := range markers {
				if sqliteBranchCovers(line, decl.Body, fset) {
					continue // already reported by the branch check above
				}
				guarded := false
				for _, guard := range guards {
					if guard < line {
						guarded = true
						break
					}
				}
				if guarded || poolOnly || pgTyped {
					continue
				}
				t.Errorf("%s:%d: %s.%s has a $N statement that no SQLite guard precedes and is "+
					"not confined to s.pool; a SQLite call could bind it by appearance order",
					rel, line, rel, decl.Name.Name)
			}
			return true
		})
	}
}

// sqliteBranchRanges returns the source line ranges of every SQLite-selection
// branch body in the function: an `if` whose condition mentions sqlite or the
// SQLite identity store, or a `case` of a switch on the backend.
type lineRange struct{ start, end int }

func sqliteBranchRanges(body *ast.BlockStmt, fset *token.FileSet) []lineRange {
	var ranges []lineRange
	ast.Inspect(body, func(n ast.Node) bool {
		iff, ok := n.(*ast.IfStmt)
		if !ok {
			iff = nil
		}
		if iff != nil {
			condition := sourceText(fset, iff.Cond)
			if strings.Contains(condition, "sqlite") || strings.Contains(condition, "identity") ||
				strings.Contains(condition, "BackendSQLite") {
				ranges = append(ranges, lineRange{
					start: fset.Position(iff.Body.Pos()).Line,
					end:   fset.Position(iff.Body.End()).Line,
				})
			}
			return true
		}
		clause, ok := n.(*ast.CaseClause)
		if !ok {
			return true
		}
		for _, expr := range clause.List {
			if strings.Contains(sourceText(fset, expr), "BackendSQLite") {
				ranges = append(ranges, lineRange{
					start: fset.Position(clause.Pos()).Line,
					end:   fset.Position(clause.End()).Line,
				})
				break
			}
		}
		return true
	})
	return ranges
}

// sqliteBranchCovers reports whether line falls inside a SQLite branch body.
func sqliteBranchCovers(line int, body *ast.BlockStmt, fset *token.FileSet) bool {
	for _, r := range sqliteBranchRanges(body, fset) {
		if line >= r.start && line <= r.end {
			return true
		}
	}
	return false
}

// sqliteBranchMarkerLines returns the lines of `$N` literals that sit inside a
// SQLite branch body.
func sqliteBranchMarkerLines(body *ast.BlockStmt, fset *token.FileSet) []int {
	ranges := sqliteBranchRanges(body, fset)
	if len(ranges) == 0 {
		return nil
	}
	var lines []int
	ast.Inspect(body, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		value, uerr := strconv.Unquote(lit.Value)
		if uerr != nil || !dollarMarkerPattern.MatchString(value) {
			return true
		}
		line := fset.Position(lit.Pos()).Line
		for _, r := range ranges {
			if line >= r.start && line <= r.end {
				lines = append(lines, line)
				break
			}
		}
		return true
	})
	return lines
}

// pgTypedParameterHelpers are functions whose SQL runs on a PostgreSQL
// transaction or connection passed in by a caller that already returned on the
// SQLite path. takePGParameter re-checks each signature, so the list cannot
// cover a function that takes no such parameter.
var pgTypedParameterHelpers = map[string]bool{
	"internal/store/mcp_oauth.go.unlockMCPOAuth":             true,
	"internal/store/model_settings.go.lockModelSettings":     true,
	"internal/store/model_settings.go.modelSettingsRevision": true,
}

// takePGParameter reports whether the declaration takes a storage.Tx,
// storage.Conn or pgx pool parameter.
func takePGParameter(decl *ast.FuncDecl) bool {
	for _, field := range decl.Type.Params.List {
		name := typeName(field.Type)
		for _, want := range []string{"storage.Tx", "storage.Conn", "pgxpool.", "*pgx"} {
			if strings.Contains(name, want) {
				return true
			}
		}
	}
	return false
}

// typeName renders a named or pointer type from its AST shape.
func typeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.SelectorExpr:
		if pkg, ok := t.X.(*ast.Ident); ok {
			return pkg.Name + "." + t.Sel.Name
		}
		return t.Sel.Name
	case *ast.StarExpr:
		return "*" + typeName(t.X)
	case *ast.Ident:
		return t.Name
	case *ast.ArrayType:
		return typeName(t.Elt)
	}
	return ""
}

// allStatementsUsePool reports whether every statement call in the body runs on
// a handle that cannot reach SQLite: `s.pool` itself (a failClosedDB in SQLite
// mode) or a transaction/connection opened from it. A local is recognized when
// it is assigned from `s.pool.Begin(...)`, `s.pool.Acquire(...)` or
// `s.pool.Conn()...`, or when it is a function parameter of PostgreSQL
// transaction/connection type.
func allStatementsUsePool(body *ast.BlockStmt) bool {
	pgLocals := make(map[string]bool)
	ast.Inspect(body, func(n ast.Node) bool {
		assign, ok := n.(*ast.AssignStmt)
		if !ok || len(assign.Lhs) == 0 {
			return true
		}
		// `tx, err := s.pool.Begin(ctx)` pairs one call RHS with the first LHS.
		for index, rhs := range assign.Rhs {
			if !opensFromPool(rhs) {
				continue
			}
			if ident, ok := assign.Lhs[0].(*ast.Ident); ok {
				pgLocals[ident.Name] = true
			}
			_ = index
			break
		}
		return true
	})
	statements := 0
	qualified := 0
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || !sqlExecutionMethod(selector.Sel.Name) {
			return true
		}
		statements++
		if handleCannotReachSQLite(selector.X, pgLocals) {
			qualified++
		}
		return true
	})
	return statements > 0 && qualified == statements
}

// opensFromPool reports whether expr is `s.pool.<Begin|Acquire|Conn>`.
func opensFromPool(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	if receiver, ok := selector.X.(*ast.SelectorExpr); ok {
		base, baseOK := receiver.X.(*ast.Ident)
		return baseOK && base.Name == "s" && receiver.Sel.Name == "pool"
	}
	return false
}

// handleCannotReachSQLite reports whether the receiver of a statement call is
// `s.pool` or a local opened from it (optionally through a method such as
// `tx.QueryRow`).
func handleCannotReachSQLite(expr ast.Expr, pgLocals map[string]bool) bool {
	switch receiver := expr.(type) {
	case *ast.SelectorExpr:
		if base, ok := receiver.X.(*ast.Ident); ok {
			return base.Name == "s" && receiver.Sel.Name == "pool"
		}
		return handleCannotReachSQLite(receiver.X, pgLocals)
	case *ast.Ident:
		return pgLocals[receiver.Name]
	}
	return false
}

// allStatementsUsePGParams reports whether every statement call in the body
// runs on a function parameter of PostgreSQL transaction/connection type.
func allStatementsUsePGParams(decl *ast.FuncDecl) bool {
	pgNames := pgTypedParameterNames(decl)
	if len(pgNames) == 0 {
		return false
	}
	statements := 0
	qualified := 0
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || !sqlExecutionMethod(selector.Sel.Name) {
			return true
		}
		statements++
		if handleCannotReachSQLite(selector.X, pgNames) {
			qualified++
		}
		return true
	})
	return statements > 0 && qualified == statements
}

// pgTypedParameterNames records function parameters that are PostgreSQL
// transactions/connections; their statements never run on SQLite.
func pgTypedParameterNames(decl *ast.FuncDecl) map[string]bool {
	names := make(map[string]bool)
	for _, field := range decl.Type.Params.List {
		name := typeName(field.Type)
		pg := false
		for _, want := range []string{"storage.Tx", "storage.Conn", "pgxpool.", "*pgx"} {
			if strings.Contains(name, want) {
				pg = true
				break
			}
		}
		if !pg {
			continue
		}
		for _, ident := range field.Names {
			names[ident.Name] = true
		}
	}
	return names
}

// sqlExecutionMethod names the storage.DB methods that run a statement.
func sqlExecutionMethod(name string) bool {
	switch name {
	case "Query", "QueryRow", "Exec", "Begin":
		return true
	}
	return false
}

// dollarMarkerPattern matches a numbered bind marker in SQL text.
var dollarMarkerPattern = regexp.MustCompile(`\$[1-9][0-9]*`)

// sqliteGuardLines returns the line of every `if <sqlite condition> { ... return ... }`
// whose body returns before completing the function body.
func sqliteGuardLines(body *ast.BlockStmt, fset *token.FileSet) []int {
	var lines []int
	ast.Inspect(body, func(n ast.Node) bool {
		iff, ok := n.(*ast.IfStmt)
		if !ok {
			return true
		}
		condition := sourceText(fset, iff.Cond)
		if !strings.Contains(condition, "sqlite") && !strings.Contains(condition, "identity") &&
			!strings.Contains(condition, "BackendSQLite") {
			return true
		}
		if !blockReturns(iff.Body) {
			return true
		}
		lines = append(lines, fset.Position(iff.Pos()).Line)
		return true
	})
	return lines
}

// blockReturns reports whether the block contains a return statement.
func blockReturns(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if _, ok := n.(*ast.ReturnStmt); ok {
			found = true
		}
		return !found
	})
	return found
}

// sourceText returns the source text of an expression node.
func sourceText(fset *token.FileSet, expr ast.Expr) string {
	start := fset.Position(expr.Pos())
	end := fset.Position(expr.End())
	src, err := os.ReadFile(start.Filename)
	if err != nil || start.Offset >= end.Offset || end.Offset > len(src) {
		return ""
	}
	return string(src[start.Offset:end.Offset])
}

// listedMixedDialectBranch reports whether rel is an explicitly listed
// mixed-dialect exemption. A SQLite branch alone is not enough: an unlisted file
// whose SQLite branch writes its own statement must be scanned.
func listedMixedDialectBranch(rel string) bool {
	for _, listed := range mixedDialectBranchFiles {
		if filepath.ToSlash(listed) == rel {
			return true
		}
	}
	return false
}

// repoRootOrEmpty resolves the repository root from this package's directory.
func repoRootOrEmpty() string {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		return ""
	}
	return root
}

// isMixedDialectBranchAt is isMixedDialectBranch with an explicit root.
func isMixedDialectBranchAt(root, rel string) bool {
	if root == "" {
		return false
	}
	return fileHasSQLiteBranch(filepath.Join(root, rel))
}

// fileHasSQLiteBranch reports whether the file contains a SQLite selection or
// delegation branch. `s.identity != nil` counts: Store.identity is the
// sqliteIdentityStore handle assigned only by openSQLite, so an early return on
// it is a SQLite guard exactly like `s.sqlite != nil`.
func fileHasSQLiteBranch(path string) bool {
	src, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	text := string(src)
	for _, needle := range []string{"s.sqlite != nil", "s.identity != nil", "store.BackendSQLite", "BackendSQLite"} {
		if strings.Contains(text, needle) {
			return true
		}
	}
	return false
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

// TestGateCoversEverySQLiteDiscoveryRoot plants a `$N` in each discovery root
// and asserts the gate fails, so no rule can silently drop a file. The roots
// mirror the three discovery rules plus the directories the previous directory
// list missed; internal/storagemount is the one whose planted `$1` passed the
// old gate.
func TestGateCoversEverySQLiteDiscoveryRoot(t *testing.T) {
	cases := []struct {
		name string
		rel  string // file that must be scanned
	}{
		{"named store file", "internal/store/sqlite_identity.go"},
		{"named kernel file", "internal/kernel/sqlite_leases.go"},
		{"named placement file", "internal/placement/sqlite.go"},
		{"named harnessapi file", "internal/harnessapi/sessions_sqlite.go"},
		{"named pluginstorage file", "internal/pluginstorage/sqlite_open.go"},
		{"adapter support dir", "internal/store/sqliteadapter/schema.go"},
		{"executes sqlite (storagemount)", "internal/storagemount/reset_sqlite.go"},
		{"executes sqlite (storagemount test)", "internal/storagemount/reset_test.go"},
		{"executes sqlite (registry test support)", "internal/storageregistry/testsupport_test.go"},
		{"named boardintegration test", "internal/boardintegration/storage_sqlite_test.go"},
		{"named auth test", "internal/auth/accountkeys_sqlite_test.go"},
		{"named notify test", "internal/notify/store_sqlite_test.go"},
		{"named httpapi test", "internal/httpapi/hub_sqlite_test.go"},
		{"named pluginaction test", "internal/pluginaction/e2e_sqlite_test.go"},
		{"named fileplugin test", "internal/fileplugin/manifest_sqlite_test.go"},
		{"named browserport test", "internal/browserport/storeadapter/audit_sqlite_test.go"},
		{"named handoff test", "internal/handoff/registry_sqlite_test.go"},
		{"named agent test", "internal/agent/sqlite_agent_run_test.go"},
		{"tenant boundary (placement wiring)", "internal/placement/wiring/wiring.go"},
		{"tenant boundary (store watch test)", "internal/store/tenant_watch_test.go"},
		{"executes sqlite (cmd e2e harness)", "cmd/e2e/mcp_apps.go"},
		{"executes sqlite (cmd chaos harness)", "cmd/chaos/audit_sqlite.go"},
	}
	root := repoRoot(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			full := filepath.Join(root, tc.rel)
			if _, err := os.Stat(full); err != nil {
				t.Fatalf("%s is missing; update the discovery case list: %v", tc.rel, err)
			}
			// The real file must be in the scanned set.
			files := sqliteExecutedFiles(t, root)
			discovered := false
			for _, path := range files {
				if path == full {
					discovered = true
					break
				}
			}
			if !discovered {
				t.Fatalf("%s is not discovered by any rule; a $N there would escape the gate", tc.rel)
			}
			// A planted `$N` in a sibling file of the same directory must fail.
			dir := t.TempDir()
			planted := filepath.Join(dir, "planted.go")
			if err := os.WriteFile(planted, []byte("package fixture\n\nvar planted = `SELECT $1`\n"), 0o644); err != nil {
				t.Fatalf("write planted fixture: %v", err)
			}
			findings, err := scanDollarPlaceholders(dir, []string{planted})
			if err != nil {
				t.Fatalf("scan planted fixture: %v", err)
			}
			if len(findings) != 1 {
				t.Fatalf("planted $N in %s produced %d findings, want 1", tc.rel, len(findings))
			}
		})
	}
}

// sqliteExecutedFiles returns the absolute paths of every Go file discovered by
// the three rules in the header comment (sqlite-named, adapter support, or
// SQLite-executing) plus the explicit tenant-boundary blind spots in
// sqliteExtraExecutedFiles. Files listed in mixedDialectBranchFiles are excluded
// from the literal rule but still checked by the fragment/branch/discovery
// tests.
func sqliteExecutedFiles(t *testing.T, root string) []string {
	t.Helper()
	exempt := make(map[string]bool, len(mixedDialectBranchFiles))
	for _, rel := range mixedDialectBranchFiles {
		exempt[filepath.ToSlash(rel)] = true
	}
	var files []string
	for _, dir := range sqliteDiscoveryRoots {
		walkErr := filepath.WalkDir(filepath.Join(root, dir), func(path string, entry os.DirEntry, err error) error {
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
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return relErr
			}
			rel = filepath.ToSlash(rel)
			// The guard's own file holds the needles and fixtures as data.
			if exempt[rel] || rel == sqliteGateSelf {
				return nil
			}
			named := strings.Contains(strings.ToLower(name), sqliteNameNeedle)
			inAdapter := rel == sqliteAdapterDir || strings.HasPrefix(rel, sqliteAdapterDir+"/")
			if named || inAdapter || fileExecutesSQLite(t, path) {
				files = append(files, path)
			}
			return nil
		})
		if walkErr != nil {
			t.Fatalf("walk %s: %v", dir, walkErr)
		}
	}
	for _, rel := range sqliteExtraExecutedFiles {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("sqliteExtraExecutedFiles entry %s is missing: %v", rel, err)
		}
		files = append(files, path)
	}
	sort.Strings(files)
	// An extra file can also match a discovery rule; keep one entry per path.
	unique := files[:0]
	for i, path := range files {
		if i == 0 || path != files[i-1] {
			unique = append(unique, path)
		}
	}
	return unique
}

// fileExecutesSQLite reports whether src imports the SQLite engine or opens a
// SQLite handle itself.
func fileExecutesSQLite(t *testing.T, path string) bool {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	text := string(src)
	for _, needle := range sqliteExecutionNeedles {
		if strings.Contains(text, needle) {
			return true
		}
	}
	return false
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
