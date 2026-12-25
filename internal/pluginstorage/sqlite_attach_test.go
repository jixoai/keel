package pluginstorage_test

// Namespace files carry their own attach-deny policy (change
// keel-liustack-cutover). The store adapter's pools always denied ATTACH; the
// plugin namespaces opened the package driver directly, which the previous
// process-wide hook covered. The hook is gone with the driver change, so this
// test proves each namespace pool denies ATTACH and DETACH itself: a namespace
// owns one file and must never reach another.
//
// Every guarded case asserts the authorizer's own failure (SQLITE_AUTH, code
// 23), never only "an error occurred". The controls differ by statement,
// because DETACH has no success control: a bare connector completes the literal
// and bound ATTACH, reads a row through the attached schema, detaches it and
// completes VACUUM INTO; a bare DETACH of a never-attached name fails with code
// 1 ("no such database"), while the guarded pool reports 23 for the same
// statement because SQLite's authorizer runs before the name check. A final
// control opens a connector with LimitAttached=0 and no authorizer: its ATTACH
// fails with code 1 ("too many attached databases"), which is what proves the
// guarded pool's 23 can only come from the authorizer.

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liustack/sqlite"

	"github.com/jixoai/keel/internal/pluginstorage"
)

// TestSQLiteNamespacePoolsDenyAttach opens a real namespace and proves the
// connector's authorizer refuses ATTACH, DETACH and VACUUM INTO.
func TestSQLiteNamespacePoolsDenyAttach(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	provider, err := pluginstorage.NewSQLite(pluginstorage.SQLiteConfig{BaseDir: dir},
		testDefinitions("attachdeny"))
	if err != nil {
		t.Fatalf("new provider: %v", err)
	}
	defer provider.Close()
	ns, err := provider.Open(ctx, "alpha")
	if err != nil {
		t.Fatalf("open alpha: %v", err)
	}
	defer ns.Close()

	// A valid SQLite database the namespace must not be able to reach.
	outside := filepath.Join(dir, "outside.db")
	if err := createOutsideDatabase(t, outside); err != nil {
		t.Fatalf("create outside database: %v", err)
	}
	before, err := os.ReadFile(outside)
	if err != nil {
		t.Fatalf("read outside database: %v", err)
	}

	// Controls: a bare connector runs the same statements successfully. Without
	// them, a failure under the guarded pool would prove nothing. ATTACH is a
	// per-connection fact and database/sql pools connections, so the control
	// pins one.
	control := openBare(t, filepath.Join(dir, "control.db"))
	conn, err := control.Conn(ctx)
	if err != nil {
		t.Fatalf("control connection: %v", err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `ATTACH DATABASE '`+outside+`' AS c`); err != nil {
		t.Fatalf("control ATTACH failed (the statement is not the issue): %v", err)
	}
	var id int64
	if err := conn.QueryRowContext(ctx,
		`SELECT id FROM c.evidence LIMIT 1`).Scan(&id); err != nil {
		t.Fatalf("control cannot read the attached database: %v", err)
	}
	if id != 1 {
		t.Fatalf("control read evidence id %d, want the seeded row 1", id)
	}
	if _, err := conn.ExecContext(ctx, `DETACH DATABASE c`); err != nil {
		t.Fatalf("control DETACH failed: %v", err)
	}
	if _, err := conn.ExecContext(ctx, `VACUUM INTO '`+filepath.Join(dir, "control-snap.db")+`'`); err != nil {
		t.Fatalf("control VACUUM INTO failed: %v", err)
	}
	// A bare DETACH of a name that was never attached fails with SQLite's own
	// "no such database" (code 1), not the authorizer's code 23.
	_, bareDetachErr := conn.ExecContext(ctx, `DETACH DATABASE never_attached`)
	if !hasCode(bareDetachErr, sqlite.ERROR) {
		t.Fatalf("control DETACH of an unattached name = %v, want SQLite's ERROR (code 1); "+
			"the guarded DETACH assertion below depends on this being a different error", bareDetachErr)
	}
	if !strings.Contains(strings.ToLower(bareDetachErr.Error()), "no such database") {
		t.Fatalf("control DETACH error = %v, want \"no such database\"", bareDetachErr)
	}

	// A connector with the limit and no authorizer proves where the 23 comes
	// from: LimitAttached=0 alone fails ATTACH with ERROR (1, "too many
	// attached databases"), so the namespace pool's AUTH (23) can only be the
	// authorizer's denial.
	limitOnlyConnector, err := sqlite.NewConnector("file:"+filepath.Join(dir, "limit-only.db"),
		sqlite.WithLimit(sqlite.LimitAttached, 0))
	if err != nil {
		t.Fatalf("limit-only connector: %v", err)
	}
	limitOnly := sql.OpenDB(limitOnlyConnector)
	defer limitOnly.Close()
	_, limitErr := limitOnly.ExecContext(ctx, `ATTACH DATABASE '`+outside+`' AS limited`)
	if !hasCode(limitErr, sqlite.ERROR) {
		t.Fatalf("limit-only ATTACH = %v, want ERROR (1); if this were AUTH the guarded pool's "+
			"code would no longer distinguish the authorizer from the limit", limitErr)
	}
	if !strings.Contains(strings.ToLower(limitErr.Error()), "too many attached databases") {
		t.Fatalf("limit-only ATTACH = %v, want \"too many attached databases\"", limitErr)
	}

	// The namespace pool refuses every statement with the authorizer's denial.
	cases := []struct {
		name      string
		statement string
		args      []any
	}{
		{
			name:      "literal ATTACH",
			statement: `ATTACH DATABASE '` + outside + `' AS outside_bound`,
		},
		{
			name:      "bound ATTACH",
			statement: `ATTACH DATABASE ? AS outside_param`,
			args:      []any{outside},
		},
		{
			// VACUUM INTO reaches its destination through an ATTACH, so the
			// authorizer denies the ATTACH action and the whole statement fails.
			name:      "VACUUM INTO",
			statement: `VACUUM INTO '` + filepath.Join(dir, "snapshot.db") + `'`,
		},
		{
			// DETACH is denied for the action, before SQLite checks the name:
			// the window has no attached database and a bare connector says
			// code 1 here, while the guarded pool says code 23.
			name:      "DETACH",
			statement: `DETACH DATABASE outside_bound`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ns.DB().Exec(ctx, tc.statement, tc.args...)
			if err == nil {
				t.Fatalf("namespace pool allowed %q", tc.statement)
			}
			assertAuthorizerDenial(t, tc.statement, err)
		})
	}

	// The outside file must be untouched by the attempts above.
	after, err := os.ReadFile(outside)
	if err != nil {
		t.Fatalf("read outside database after refusals: %v", err)
	}
	if string(after) != string(before) {
		t.Fatalf("outside database changed after refused ATTACH")
	}
	// The namespace keeps working after the refusals.
	if _, err := ns.DB().Exec(ctx,
		`INSERT INTO alpha_items (tenant_id, id) VALUES ('t', 'x')`); err != nil {
		t.Fatalf("alpha insert after refused statements: %v", err)
	}
}

// openBare opens a database with no authorizer and no limit: the control that
// proves a statement is valid SQL rather than a broken path.
func openBare(t *testing.T, path string) *sql.DB {
	t.Helper()
	connector, err := sqlite.NewConnector("file:" + path)
	if err != nil {
		t.Fatalf("bare connector: %v", err)
	}
	db := sql.OpenDB(connector)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(context.Background(), `CREATE TABLE IF NOT EXISTS t (x INTEGER)`); err != nil {
		t.Fatalf("bare schema: %v", err)
	}
	return db
}

// createOutsideDatabase writes a valid SQLite file with one table, using a
// bare connector, so the ATTACH under test would genuinely succeed.
func createOutsideDatabase(t *testing.T, path string) error {
	t.Helper()
	connector, err := sqlite.NewConnector("file:" + path)
	if err != nil {
		return err
	}
	db := sql.OpenDB(connector)
	defer db.Close()
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `CREATE TABLE evidence (id INTEGER PRIMARY KEY)`); err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO evidence DEFAULT VALUES`)
	return err
}

// assertAuthorizerDenial fails unless err is the authorizer's denial: the
// statement must carry SQLite's AUTH result code (23). The code is the
// assertion; the message only pins which wording SQLite used ("not authorized"
// for ATTACH/DETACH, "authorization denied" for the ATTACH VACUUM INTO
// performs), so a different failure code cannot masquerade as the policy.
func assertAuthorizerDenial(t *testing.T, statement string, err error) {
	t.Helper()
	if !hasCode(err, sqlite.AUTH) {
		t.Fatalf("%q failed with %v, want SQLite's AUTH code (23): another error means the "+
			"statement failed for a different reason and proves nothing", statement, err)
	}
	if msg := strings.ToLower(err.Error()); !strings.Contains(msg, "not authoriz") &&
		!strings.Contains(msg, "authorization denied") {
		t.Fatalf("%q = %v, want one of SQLite's authorizer refusal messages", statement, err)
	}
}

// hasCode reports whether err is a *sqlite.Error whose primary result code is
// want. The code is read from the typed value, never from the message text.
func hasCode(err error, want int) bool {
	var sqliteErr *sqlite.Error
	if !errors.As(err, &sqliteErr) {
		return false
	}
	return sqliteErr.Code()&0xff == want&0xff
}
