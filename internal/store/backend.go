// Storage backend selection and the fail-closed guard for unimplemented
// operations.
//
// A deployment selects exactly one dialect. Backend is the explicit setting;
// when it is empty the DSN scheme decides (postgres:// or sqlite:). There is no
// default, no fallback and no shared "try one then the other" path: an unknown
// name, an ambiguous DSN or a backend/DSN mismatch fails Open with
// ErrBackendUnsupported before any connection is made.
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
	// BackendPostgres is the full-feature PostgreSQL backend (pgadapter).
	BackendPostgres Backend = "postgres"
	// BackendSQLite is the embedded file-backed SQLite backend
	// (sqliteadapter). It supports the core subset listed in sqlite_backend.go.
	BackendSQLite Backend = "sqlite"
)

// ErrBackendUnsupported reports a missing, unknown or contradictory backend
// selection. Startup fails; nothing silently selects another backend.
var ErrBackendUnsupported = errors.New("store: unsupported storage backend")

// unsupportedBackend renders a selection error that always names the supported
// backends.
func unsupportedBackend(format string, args ...any) error {
	return fmt.Errorf("%w: %s (supported backends: %s, %s)",
		ErrBackendUnsupported, fmt.Sprintf(format, args...), BackendPostgres, BackendSQLite)
}

// resolveBackend validates and returns the selected dialect.
func (c Config) resolveBackend() (Backend, error) {
	dsn := strings.TrimSpace(c.DSN)
	configured := strings.ToLower(strings.TrimSpace(string(c.Backend)))
	switch configured {
	case "":
		switch {
		case isPostgresDSN(dsn):
			return BackendPostgres, nil
		case isSQLiteDSN(dsn):
			return BackendSQLite, nil
		case dsn == "":
			return "", unsupportedBackend("no backend or DSN was configured")
		default:
			return "", unsupportedBackend("cannot infer the backend from DSN %q", c.DSN)
		}
	case string(BackendPostgres):
		if isSQLiteDSN(dsn) {
			return "", unsupportedBackend("backend %q does not accept a SQLite DSN", BackendPostgres)
		}
		if dsn == "" {
			return "", unsupportedBackend("backend %q requires a DSN", BackendPostgres)
		}
		return BackendPostgres, nil
	case string(BackendSQLite):
		if isPostgresDSN(dsn) {
			return "", unsupportedBackend("backend %q does not accept a PostgreSQL DSN", BackendSQLite)
		}
		return BackendSQLite, nil
	default:
		return "", unsupportedBackend("unknown backend %q", c.Backend)
	}
}

func isPostgresDSN(dsn string) bool {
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
	case isPostgresDSN(raw):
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

// RequirePostgres reports ErrUnsupported when this Store is not backed by the
// PostgreSQL adapter. Legacy operator-only paths that still unconditionally
// construct PG-only components call it right after Open: the PostgreSQL handle
// is nil on SQLite, and handing that typed-nil pool to those components would
// panic instead of failing closed. Production boot paths do not call it:
// cmd/runtime, cmd/keel admin and keel serve all run on the SQLite kernel
// (streaming/lite storage); PostgreSQL remains only an external mount provider
// for non-core namespaces (board/superagent/plugins).
func (s *Store) RequirePostgres() error {
	if s == nil || s.pool == nil || s.Backend() != BackendPostgres {
		return fmt.Errorf("%w: this command requires the PostgreSQL backend; the runtime/admin operator graph is not ported to SQLite", ErrUnsupported)
	}
	return nil
}

// failClosedDB is the operator pool of a backend whose full Store surface is
// not implemented. Any statement that is not routed through the explicitly
// supported subset reaches this guard and returns ErrUnsupported. It never
// forwards SQL to SQLite, so a PostgreSQL-shaped query cannot accidentally
// succeed (or fail with a misleading "no such table") there.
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
