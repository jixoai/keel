//go:build sqlite

package storagemount

// The SQLite snapshot half of reset-core. It is behind the same build tag as the
// store's SQLite backend: the default PostgreSQL artifact drops the 4.6 MiB
// driver on purpose, so the reset can only promise "consistent SQLite backup"
// where that driver is compiled in.
//
// VACUUM INTO reaches the destination file through an ATTACH, and the store's
// sqliteadapter installs a PROCESS-WIDE hook that denies ATTACH on the package
// driver (so no Keel SQL can reach another file). The reset must therefore use a
// private driver instance: it keeps the snapshot outside that policy without
// weakening it for the store.

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"modernc.org/sqlite"
)

func init() {
	resetSnapshotAvailable = true
	resetSnapshot = vacuumInto
}

// vacuumInto snapshots one SQLite database through a read-only connection, so a
// writer in another process cannot be corrupted and its WAL is included.
func vacuumInto(ctx context.Context, src, dest string) error {
	// Remove a stale destination: VACUUM INTO refuses an existing target.
	if err := os.Remove(dest); err != nil && !os.IsNotExist(err) {
		return err
	}
	connector := &snapshotConnector{dsn: resetReadOnlyDSN(src), driver: new(sqlite.Driver)}
	db := sql.OpenDB(connector)
	defer db.Close()
	// One connection: the snapshot is a single statement, and a second
	// read-only handle would only add a file lock.
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, dest); err != nil {
		return err
	}
	return os.Chmod(dest, 0o600)
}

// snapshotConnector opens reset-only SQLite connections through a private
// driver, so the store's process-wide ATTACH denial does not apply.
type snapshotConnector struct {
	dsn    string
	driver *sqlite.Driver
}

// Connect implements driver.Connector. The driver is created by the caller, so
// Connect never mutates the connector and a pool may call it concurrently.
func (c *snapshotConnector) Connect(ctx context.Context) (driver.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return c.driver.Open(c.dsn)
}

// Driver implements driver.Connector.
func (c *snapshotConnector) Driver() driver.Driver { return c.driver }

// resetReadOnlyDSN builds the read-only file URI the snapshot uses.
func resetReadOnlyDSN(path string) string {
	slash := filepath.ToSlash(path)
	if runtime.GOOS == "windows" && !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	u := url.URL{Scheme: "file", Path: slash}
	query := url.Values{}
	query.Set("mode", "ro")
	// A busy timeout keeps a snapshot of a live WAL from failing instantly
	// while a writer is mid-transaction.
	query.Add("_pragma", "busy_timeout(5000)")
	u.RawQuery = query.Encode()
	return u.String()
}

// resetSnapshotReadOnlyDSN is exported for tests that need to read a snapshot
// back without the store's driver policy.
func resetSnapshotReadOnlyDSN(path string) string { return resetReadOnlyDSN(path) }
