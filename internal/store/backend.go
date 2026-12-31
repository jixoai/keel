// Storage backend selection. SQLite (github.com/liustack/sqlite) is the one
// compiled engine (issue #749): the PostgreSQL engine and its driver are gone,
// and any selection that names another backend or a PostgreSQL DSN fails
// Open with ErrBackendUnsupported before anything is opened.
package store

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"

	"github.com/jixoai/keel/internal/store/storage"
)

// Backend names one storage dialect.
type Backend string

const (
	// BackendSQLite is the embedded file-backed SQLite backend
	// (sqliteadapter, backed by github.com/liustack/sqlite). It is the only
	// backend.
	BackendSQLite Backend = "sqlite"
)

// ErrBackendUnsupported reports a missing, unknown or contradictory backend
// selection. Startup fails; nothing silently selects another backend.
var ErrBackendUnsupported = errors.New("store: unsupported storage backend")

// unsupportedBackend renders a selection error that always names the supported
// backend.
func unsupportedBackend(format string, args ...any) error {
	return fmt.Errorf("%w: %s (supported backends: %s)",
		ErrBackendUnsupported, fmt.Sprintf(format, args...), BackendSQLite)
}

// resolveBackend validates and returns the selected dialect. SQLite is the only
// compiled engine: empty Backend infers sqlite from a sqlite: DSN, an explicit
// "sqlite" is accepted, and every other value (including the removed
// "postgres") or a postgres:// DSN is refused.
func (c Config) resolveBackend() (Backend, error) {
	dsn := strings.TrimSpace(c.DSN)
	configured := strings.ToLower(strings.TrimSpace(string(c.Backend)))
	switch configured {
	case "":
		switch {
		case isSQLiteDSN(dsn):
			return BackendSQLite, nil
		case isRemovedPostgresDSN(dsn):
			return "", unsupportedBackend("backend \"postgres\" was removed; use SQLite (sqlite:<path>)")
		case dsn == "":
			return "", unsupportedBackend("no backend or DSN was configured")
		default:
			return "", unsupportedBackend("cannot infer the backend from DSN %q", c.DSN)
		}
	case string(BackendSQLite):
		if isRemovedPostgresDSN(dsn) {
			return "", unsupportedBackend("backend %q does not accept a PostgreSQL DSN", BackendSQLite)
		}
		return BackendSQLite, nil
	default:
		if configured == "postgres" {
			return "", unsupportedBackend("backend %q was removed; use SQLite", c.Backend)
		}
		return "", unsupportedBackend("unknown backend %q", c.Backend)
	}
}

func isRemovedPostgresDSN(dsn string) bool {
	lower := strings.ToLower(strings.TrimSpace(dsn))
	return strings.HasPrefix(lower, "postgres://") || strings.HasPrefix(lower, "postgresql://")
}

func isSQLiteDSN(dsn string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(dsn)), "sqlite:")
}

// sqlitePathFromDSN accepts "sqlite:<path>", "sqlite:///<absolute path>" and,
// for Backend=sqlite, a bare filesystem path. It rejects PostgreSQL and file:
// URIs so a typo cannot create a database with a strange literal name.
func sqlitePathFromDSN(dsn string) (string, error) {
	raw := strings.TrimSpace(dsn)
	if raw == "" {
		return "", unsupportedBackend("backend %q requires a database path", BackendSQLite)
	}
	lower := strings.ToLower(raw)
	switch {
	case isRemovedPostgresDSN(raw):
		return "", unsupportedBackend("backend %q does not accept a PostgreSQL DSN", BackendSQLite)
	case strings.HasPrefix(lower, "sqlite:"):
		raw = strings.TrimSpace(raw[len("sqlite:"):])
		if strings.HasPrefix(raw, "//") {
			raw = raw[2:]
		}
	case strings.HasPrefix(lower, "file:"):
		return "", unsupportedBackend("backend %q expects sqlite:<path> or a filesystem path, not a file: URI", BackendSQLite)
	case strings.Contains(raw, "://"):
		return "", unsupportedBackend("backend %q does not accept DSN %q", BackendSQLite, dsn)
	}
	if raw == "" {
		return "", unsupportedBackend("backend %q requires a database path", BackendSQLite)
	}
	if strings.HasPrefix(strings.ToLower(raw), "file:") {
		return "", unsupportedBackend("backend %q expects sqlite:<path> or a filesystem path, not a file: URI", BackendSQLite)
	}
	if scheme, ok := pathScheme(raw); ok {
		return "", unsupportedBackend("backend %q does not accept the %q DSN scheme; use sqlite:<path> or a plain filesystem path", BackendSQLite, scheme)
	}
	return raw, nil
}

// pathScheme reports a scheme-like "name:" prefix that is not a Windows drive
// path. With Backend=sqlite a bare path is accepted, but an explicit backend
// must not silently treat "mysql:..." or "postgres:..." as a filename.
func pathScheme(path string) (string, bool) {
	index := strings.IndexByte(path, ':')
	if index <= 0 {
		return "", false
	}
	if runtime.GOOS == "windows" && index == 1 && isASCIIAlpha(path[0]) &&
		(len(path) == 2 || path[2] == '\\' || path[2] == '/') {
		return "", false
	}
	for _, r := range path[:index] {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '+', r == '-', r == '.':
		default:
			return "", false
		}
	}
	return strings.ToLower(path[:index]), true
}

func isASCIIAlpha(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// failClosedDB is the control-level contract handle of the Store. Every SQLite
// statement goes through the sqlite backend's typed methods; a caller that
// bypasses them and sends raw SQL to this handle reaches the guard and returns
// ErrUnsupported. It never forwards SQL to the SQLite file, so a
// PostgreSQL-shaped query cannot accidentally succeed there.
type failClosedDB struct {
	backend Backend
	caps    storage.Capabilities
}

var _ storage.DB = failClosedDB{}

func (d failClosedDB) failure(operation string) error {
	return fmt.Errorf("%w: the %s backend does not implement %s in this slice", ErrUnsupported, d.backend, operation)
}

func (d failClosedDB) Query(context.Context, string, ...any) (storage.Rows, error) {
	return nil, d.failure("Query")
}

func (d failClosedDB) QueryRow(context.Context, string, ...any) storage.Row {
	return failClosedRow{err: d.failure("QueryRow")}
}

func (d failClosedDB) Exec(context.Context, string, ...any) (storage.Result, error) {
	return nil, d.failure("Exec")
}

func (d failClosedDB) Begin(context.Context) (storage.Tx, error) {
	return nil, d.failure("Begin")
}

func (d failClosedDB) Acquire(context.Context) (storage.Conn, error) {
	return nil, d.failure("Acquire")
}

func (d failClosedDB) Ping(context.Context) error { return d.failure("Ping") }

func (d failClosedDB) Close() {}

func (d failClosedDB) Capabilities() storage.Capabilities { return d.caps }

// failClosedRow is the QueryRow result of failClosedDB. QueryRow cannot return
// an error directly, so Scan carries the typed refusal the caller's
// error handling already inspects.
type failClosedRow struct {
	err error
}

func (r failClosedRow) Scan(...any) error { return r.err }
