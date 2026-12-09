package storagemount

// The SQLite snapshot half of reset-core. SQLite is the always-compiled
// standard storage, so the consistent-backup path is present in every binary;
// there is no build variant without the driver.
//
// VACUUM INTO reaches the destination file through an ATTACH, and the store's
// sqliteadapter connectors deny ATTACH on every pool they own (so no Keel SQL
// can reach another file). The reset therefore opens its own connector with
// no authorizer: it keeps the snapshot outside that policy without weakening
// it for the store.

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/liustack/sqlite"
)

// vacuumInto snapshots one SQLite database through a read-only connection, so a
// writer in another process cannot be corrupted and its WAL is included.
func vacuumInto(ctx context.Context, src, dest string) error {
	// Remove a stale destination: VACUUM INTO refuses an existing target.
	if err := os.Remove(dest); err != nil && !os.IsNotExist(err) {
		return err
	}
	connector, err := sqlite.NewConnector(resetReadOnlyDSN(src))
	if err != nil {
		return err
	}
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

// resetSnapshotReadOnlyDSN lets tests read a snapshot back without the store's
// driver policy.
func resetSnapshotReadOnlyDSN(path string) string { return resetReadOnlyDSN(path) }
