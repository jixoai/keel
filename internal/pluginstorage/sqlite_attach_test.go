package pluginstorage_test

// Namespace files carry their own attach-deny policy (change
// keel-liustack-cutover). The store adapter's pools always denied ATTACH; the
// plugin namespaces opened the package driver directly, which the previous
// process-wide hook covered. The hook is gone with the driver change, so this
// test proves each namespace pool denies ATTACH itself: a namespace owns one
// file and must never reach another.

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liustack/sqlite"

	"github.com/jixoai/keel/internal/pluginstorage"
)

// TestSQLiteNamespacePoolsDenyAttach opens a real namespace and proves the
// connector's authorizer refuses ATTACH. A control connector reads the same
// target, so a failure with SQLITE_AUTH is the policy and not a broken path.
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

	// The statement itself is valid: a bare connector reads the target. Without
	// this control an ATTACH failure would only prove the path was wrong.
	control, err := sqlite.NewConnector("file:" + outside)
	if err != nil {
		t.Fatalf("control connector: %v", err)
	}
	controlDB := sql.OpenDB(control)
	var table string
	if err := controlDB.QueryRowContext(ctx,
		`SELECT name FROM sqlite_master WHERE type = 'table' LIMIT 1`).Scan(&table); err != nil {
		_ = controlDB.Close()
		t.Fatalf("control cannot read the target: %v", err)
	}
	_ = controlDB.Close()
	if table != "evidence" {
		t.Fatalf("control read table %q, want evidence", table)
	}

	// The namespace pool refuses the same statement with the authorizer's
	// denial (SQLITE_AUTH), not "not a database" or "no such table".
	_, err = ns.DB().Exec(ctx, `ATTACH DATABASE '`+outside+`' AS outside_bound`)
	if err == nil {
		t.Fatal("namespace pool allowed ATTACH DATABASE")
	}
	if !isAuthorizerDenial(err) {
		t.Fatalf("ATTACH failed with %v, want an authorizer denial (SQLITE_AUTH); "+
			"another error means the statement failed for a different reason and proves nothing", err)
	}
	if _, err := ns.DB().Exec(ctx, `ATTACH DATABASE ? AS outside_param`, outside); err == nil {
		t.Fatal("namespace pool allowed ATTACH DATABASE with a bound path")
	}

	// VACUUM INTO reaches its target through an ATTACH.
	if _, err := ns.DB().Exec(ctx, `VACUUM INTO '`+filepath.Join(dir, "snapshot.db")+`'`); err == nil {
		t.Fatal("namespace pool allowed VACUUM INTO, which needs ATTACH")
	}

	// The namespace keeps working after the refusals.
	if _, err := ns.DB().Exec(ctx,
		`INSERT INTO alpha_items (tenant_id, id) VALUES ('t', 'x')`); err != nil {
		t.Fatalf("alpha insert after refused attach: %v", err)
	}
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

// isAuthorizerDenial reports whether err is SQLite's authorizer refusal
// (SQLITE_AUTH, code 23). liustack wraps it in *sqlite.Error; the code is read
// from that value rather than from the message text.
func isAuthorizerDenial(err error) bool {
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) {
		return sqliteErr.Code()&0xff == sqlite.AUTH
	}
	// A driver that does not expose the typed error still names the refusal.
	return strings.Contains(strings.ToLower(err.Error()), "not authorized")
}
