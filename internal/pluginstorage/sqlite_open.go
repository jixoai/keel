package pluginstorage

// SQLite namespace adapter. The pure-Go driver is linked into every build:
// SQLite is the standard storage, so there is no optional variant.
//
// Each namespace owns one file and one ledger (namespace_migrations, keyed by
// namespace). The board namespace is the documented exception: its file is
// already owned by github.com/jixoai/keel-board's adapter, so the namespace
// shares it and adds only its own tables/ledger.
//
// Every namespace pool is its own connector with an attach-deny authorizer and
// LimitAttached=0: a namespace never needs a second database file, and the
// driver has no process-wide connection hook, so the policy must be installed
// here (sqlite_attach_test.go pins it).

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/liustack/sqlite"

	"github.com/jixoai/keel/internal/store/storage"
)

var sqliteNamespaceCapabilities = storage.Capabilities{
	Durable:            true,
	Migrations:         true,
	RowLevelSecurity:   false,
	CrossProcessLeases: false,
	ListenNotify:       false,
}

var sqliteCapabilities = sqliteNamespaceCapabilities

const namespaceLedgerTable = "namespace_migrations"

func migrationChecksum(migration Migration) string {
	hash := sha256.New()
	for _, statement := range migration.Statements {
		_, _ = hash.Write([]byte(strings.TrimSpace(statement)))
		_, _ = hash.Write([]byte{0})
	}
	return hex.EncodeToString(hash.Sum(nil))
}

const (
	defaultSQLiteBusyTimeout = 5 * time.Second
	defaultSQLiteMaxOpen     = 4
)

// ErrIncompatibleSQLiteFile reports a file that is not this namespace's
// database (another application or an unrelated SQLite file).
var ErrIncompatibleSQLiteFile = errors.New("pluginstorage: incompatible SQLite database")

// ErrSharedSQLiteOwnerMissing reports a shared namespace opened before the
// owning adapter created and migrated its file.
var ErrSharedSQLiteOwnerMissing = errors.New("pluginstorage: shared SQLite owner has not initialized the file")

// NewSQLite validates the definitions and prepares the provider. At least one
// namespace path must be resolvable.
func NewSQLite(cfg SQLiteConfig, defs []Definition) (*SQLiteProvider, error) {
	validated, err := validateDefinitions(defs)
	if err != nil {
		return nil, err
	}
	for name, def := range validated {
		if len(def.SQLiteMigrations) == 0 {
			return nil, fmt.Errorf("pluginstorage: namespace %q has no SQLite migrations", name)
		}
		if _, err := sqlitePath(cfg, def); err != nil {
			return nil, err
		}
	}
	return &SQLiteProvider{cfg: cfg, defs: validated, handles: make(map[NamespaceName]Namespace)}, nil
}

func sqlitePath(cfg SQLiteConfig, def Definition) (string, error) {
	if explicit := strings.TrimSpace(string(cfg.Paths[def.Name])); explicit != "" {
		return explicit, nil
	}
	if def.SQLiteFile == "" {
		return "", fmt.Errorf("pluginstorage: namespace %q needs an explicit SQLite path or file name", def.Name)
	}
	base := strings.TrimSpace(cfg.BaseDir)
	if base == "" {
		return "", fmt.Errorf("pluginstorage: namespace %q needs a SQLite base directory", def.Name)
	}
	return filepath.Join(base, def.SQLiteFile), nil
}

// Open opens (or returns the cached handle for) one namespace.
func (p *SQLiteProvider) Open(ctx context.Context, name NamespaceName) (Namespace, error) {
	if p == nil {
		return nil, errors.New("pluginstorage: nil provider")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, fmt.Errorf("%w: provider", ErrClosed)
	}
	if handle, ok := p.handles[name]; ok {
		return handle, nil
	}
	def, ok := p.defs[name]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownNamespace, name)
	}
	path, err := sqlitePath(p.cfg, def)
	if err != nil {
		return nil, err
	}
	handle, err := openSQLiteNamespace(ctx, p.cfg, def, path)
	if err != nil {
		return nil, err
	}
	p.handles[name] = handle
	return handle, nil
}

// Close releases every opened namespace. It is idempotent.
func (p *SQLiteProvider) Close() error {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	p.closed = true
	var errs []error
	for _, name := range sortedNames(p.handles) {
		if err := p.handles[name].Close(); err != nil {
			errs = append(errs, err)
		}
	}
	p.handles = nil
	return errors.Join(errs...)
}

func openSQLiteNamespace(ctx context.Context, cfg SQLiteConfig, def Definition, path string) (Namespace, error) {
	abs, err := normalizeSQLitePath(path)
	if err != nil {
		return nil, err
	}
	busy := cfg.BusyTimeout
	if busy <= 0 {
		busy = defaultSQLiteBusyTimeout
	}
	if busy < time.Millisecond {
		busy = time.Millisecond
	}
	syncPolicy := strings.ToUpper(strings.TrimSpace(cfg.Synchronous))
	if syncPolicy == "" {
		syncPolicy = "NORMAL"
	}
	switch syncPolicy {
	case "NORMAL", "FULL", "EXTRA":
	case "OFF":
		return nil, fmt.Errorf("%w: SQLite synchronous=OFF is not durable", storage.ErrUnsupported)
	default:
		return nil, fmt.Errorf("pluginstorage: invalid SQLite synchronous policy %q", cfg.Synchronous)
	}
	maxOpen := cfg.MaxOpenConns
	if maxOpen <= 0 {
		maxOpen = defaultSQLiteMaxOpen
	}

	if def.SharedSQLiteFile {
		info, statErr := os.Stat(abs)
		if statErr != nil || info.IsDir() {
			return nil, fmt.Errorf("%w: namespace %q expects %s", ErrSharedSQLiteOwnerMissing, def.Name, abs)
		}
	}
	dsn := buildSQLiteDSN(abs, busy, syncPolicy)
	// The connector, not the package driver: a namespace file never needs a
	// second database file, so every connection denies ATTACH/DETACH and the
	// engine refuses a second attached database outright. The store adapter's
	// pools carry the same rule; liustack has no process-wide hook, so each
	// opener has to install its own policy.
	connector, err := sqlite.NewConnector(dsn,
		sqlite.WithAuthorizer(denyAttach),
		sqlite.WithLimit(sqlite.LimitAttached, 0),
	)
	if err != nil {
		return nil, fmt.Errorf("pluginstorage: connector %s: %w", abs, err)
	}
	raw := sql.OpenDB(connector)
	raw.SetMaxOpenConns(maxOpen)
	raw.SetMaxIdleConns(maxOpen)
	raw.SetConnMaxLifetime(0)
	cleanup := func() { _ = raw.Close() }
	if err := raw.PingContext(ctx); err != nil {
		cleanup()
		return nil, fmt.Errorf("pluginstorage: ping %s: %w", abs, classifySQLite(err))
	}
	if err := verifySQLitePragmas(ctx, raw, busy, syncPolicy); err != nil {
		cleanup()
		return nil, err
	}
	if def.SharedSQLiteFile {
		// The owner must have created and migrated the file first. Migrating a
		// shared file before its owner would make this namespace look like the
		// owner on an empty database.
		if err := verifySQLiteOwner(ctx, raw, def); err != nil {
			cleanup()
			return nil, err
		}
	} else {
		if err := ensureSQLiteApplicationID(ctx, raw, def); err != nil {
			cleanup()
			return nil, err
		}
		if err := os.Chmod(abs, 0o600); err != nil && !errors.Is(err, os.ErrNotExist) {
			cleanup()
			return nil, fmt.Errorf("pluginstorage: restrict %s: %w", abs, err)
		}
	}
	if err := migrateSQLite(ctx, raw, def); err != nil {
		cleanup()
		return nil, err
	}
	db := &sqliteDB{db: raw}
	handle := &handleBase{
		name:     def.Name,
		kind:     KindSQLite,
		identity: "sqlite:" + abs,
		db:       db,
		caps:     sqliteNamespaceCapabilities,
		closeFn:  func() error { return raw.Close() },
	}
	handle.migrateFn = func(ctx context.Context) error {
		return migrateSQLite(ctx, raw, def)
	}
	return handle, nil
}

func normalizeSQLitePath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", errors.New("pluginstorage: a SQLite file path is required")
	}
	if path == ":memory:" || strings.Contains(path, "mode=memory") {
		return "", fmt.Errorf("%w: in-memory SQLite is not a durable namespace", storage.ErrUnsupported)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("pluginstorage: resolve %s: %w", path, err)
	}
	if info, err := os.Stat(abs); err == nil && info.IsDir() {
		return "", fmt.Errorf("pluginstorage: %s is a directory, not a database file", abs)
	}
	return abs, nil
}

func buildSQLiteDSN(path string, busy time.Duration, syncPolicy string) string {
	u := url.URL{Scheme: "file", Path: sqliteFileURLPath(path)}
	q := url.Values{}
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busy.Milliseconds()))
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", fmt.Sprintf("synchronous(%s)", syncPolicy))
	q.Add("_pragma", "cache_size(-2000)")
	q.Set("_txlock", "immediate")
	// TIMESTAMP columns are TEXT written in SQLite's own parseable form; the
	// driver parses them back into time.Time.
	q.Set("_time_format", "sqlite")
	u.RawQuery = q.Encode()
	return u.String()
}

func sqliteFileURLPath(path string) string {
	p := filepath.ToSlash(path)
	if runtime.GOOS == "windows" && !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return p
}

func verifySQLitePragmas(ctx context.Context, db *sql.DB, busy time.Duration, syncPolicy string) error {
	syncValue := map[string]string{"NORMAL": "1", "FULL": "2", "EXTRA": "3"}[syncPolicy]
	checks := []struct {
		name string
		want string
	}{
		{"journal_mode", "wal"},
		{"foreign_keys", "1"},
		{"busy_timeout", fmt.Sprintf("%d", busy.Milliseconds())},
		{"synchronous", syncValue},
	}
	for _, check := range checks {
		var got string
		if err := db.QueryRowContext(ctx, "PRAGMA "+check.name).Scan(&got); err != nil {
			return fmt.Errorf("pluginstorage: read PRAGMA %s: %w", check.name, classifySQLite(err))
		}
		if !strings.EqualFold(got, check.want) {
			return fmt.Errorf("pluginstorage: PRAGMA %s = %q, want %q", check.name, got, check.want)
		}
	}
	return nil
}

// verifySQLiteOwner proves the shared file belongs to its declared owner and
// has already run at least one owner migration. This is the ordering guard for
// a board-owned file: the namespace must not create tables on a fresh database.
func verifySQLiteOwner(ctx context.Context, db *sql.DB, def Definition) error {
	owner := def.SharedOwner
	if owner == nil {
		return fmt.Errorf("pluginstorage: namespace %q shares a file without an owner identity", def.Name)
	}
	var current int64
	if err := db.QueryRowContext(ctx, "PRAGMA application_id").Scan(&current); err != nil {
		return fmt.Errorf("pluginstorage: read shared application_id: %w", classifySQLite(err))
	}
	if current != owner.ApplicationID {
		return fmt.Errorf("%w: namespace %q file has application_id %#x, want owner %#x",
			ErrIncompatibleSQLiteFile, def.Name, current, owner.ApplicationID)
	}
	var applied int64
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM "`+owner.LedgerTable+`"`).Scan(&applied); err != nil {
		return fmt.Errorf("%w: namespace %q owner ledger %s is not readable: %v",
			ErrSharedSQLiteOwnerMissing, def.Name, owner.LedgerTable, err)
	}
	if applied == 0 {
		return fmt.Errorf("%w: namespace %q owner ledger %s has no migrations",
			ErrSharedSQLiteOwnerMissing, def.Name, owner.LedgerTable)
	}
	return nil
}

func ensureSQLiteApplicationID(ctx context.Context, db *sql.DB, def Definition) error {
	want := def.ApplicationID
	if want == 0 {
		want = derivedApplicationID(def.Name)
	}
	var current int64
	if err := db.QueryRowContext(ctx, "PRAGMA application_id").Scan(&current); err != nil {
		return fmt.Errorf("pluginstorage: read application_id: %w", classifySQLite(err))
	}
	if current != 0 {
		if current != want {
			return fmt.Errorf("%w: namespace %q file has application_id %#x, want %#x", ErrIncompatibleSQLiteFile, def.Name, current, want)
		}
		return nil
	}
	var tables int
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`).Scan(&tables); err != nil {
		return fmt.Errorf("pluginstorage: inspect %q file: %w", def.Name, classifySQLite(err))
	}
	if tables > 0 {
		return fmt.Errorf("%w: namespace %q file has tables but no application_id", ErrIncompatibleSQLiteFile, def.Name)
	}
	if _, err := db.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", want)); err != nil {
		return fmt.Errorf("pluginstorage: set application_id: %w", classifySQLite(err))
	}
	return nil
}

func migrateSQLite(ctx context.Context, db *sql.DB, def Definition) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("pluginstorage: migrate %q begin: %w", def.Name, classifySQLite(err))
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS `+namespaceLedgerTable+` (
		namespace  TEXT NOT NULL,
		version    INTEGER NOT NULL,
		checksum   TEXT NOT NULL,
		applied_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
		PRIMARY KEY (namespace, version)
	)`); err != nil {
		return fmt.Errorf("pluginstorage: migrate %q ledger: %w", def.Name, classifySQLite(err))
	}

	stored := make(map[int64]string, len(def.SQLiteMigrations))
	rows, err := tx.QueryContext(ctx,
		`SELECT version, checksum FROM `+namespaceLedgerTable+` WHERE namespace = ? ORDER BY version`, string(def.Name))
	if err != nil {
		return fmt.Errorf("pluginstorage: migrate %q read ledger: %w", def.Name, classifySQLite(err))
	}
	for rows.Next() {
		var version int64
		var checksum string
		if err := rows.Scan(&version, &checksum); err != nil {
			rows.Close()
			return fmt.Errorf("pluginstorage: migrate %q scan ledger: %w", def.Name, classifySQLite(err))
		}
		stored[version] = checksum
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("pluginstorage: migrate %q read ledger: %w", def.Name, classifySQLite(err))
	}
	rows.Close()

	highest := int64(0)
	for _, migration := range def.SQLiteMigrations {
		checksum := migrationChecksum(migration)
		if applied, ok := stored[migration.Version]; ok {
			if applied != checksum {
				return fmt.Errorf("pluginstorage: namespace %q migration %d checksum mismatch (stored %s, binary %s)",
					def.Name, migration.Version, applied, checksum)
			}
		} else {
			for _, statement := range migration.Statements {
				if _, err := tx.ExecContext(ctx, statement); err != nil {
					return fmt.Errorf("pluginstorage: namespace %q migration %d: %w", def.Name, migration.Version, classifySQLite(err))
				}
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO `+namespaceLedgerTable+` (namespace, version, checksum) VALUES (?, ?, ?)`,
				string(def.Name), migration.Version, checksum); err != nil {
				return fmt.Errorf("pluginstorage: namespace %q record migration %d: %w", def.Name, migration.Version, classifySQLite(err))
			}
		}
		if migration.Version > highest {
			highest = migration.Version
		}
	}
	for version := range stored {
		if version > highest {
			return fmt.Errorf("pluginstorage: namespace %q database is newer than this binary (schema version %d, binary %d)",
				def.Name, version, highest)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("pluginstorage: migrate %q commit: %w", def.Name, classifySQLite(err))
	}
	return nil
}

// sqliteDB adapts database/sql to the storage contract.
type sqliteDB struct {
	db *sql.DB
}

var _ storage.DB = (*sqliteDB)(nil)

func (d *sqliteDB) Query(ctx context.Context, sqlText string, args ...any) (storage.Rows, error) {
	rows, err := d.db.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, classifySQLite(err)
	}
	return &sqliteRows{rows: rows}, nil
}

func (d *sqliteDB) QueryRow(ctx context.Context, sqlText string, args ...any) storage.Row {
	return sqliteRow{row: d.db.QueryRowContext(ctx, sqlText, args...)}
}

func (d *sqliteDB) Exec(ctx context.Context, sqlText string, args ...any) (storage.Result, error) {
	result, err := d.db.ExecContext(ctx, sqlText, args...)
	if err != nil {
		return nil, classifySQLite(err)
	}
	return sqliteResult{result: result}, nil
}

func (d *sqliteDB) Begin(ctx context.Context) (storage.Tx, error) {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, classifySQLite(err)
	}
	depth := 0
	return &sqliteTx{tx: tx, depth: &depth}, nil
}

func (d *sqliteDB) Acquire(ctx context.Context) (storage.Conn, error) {
	conn, err := d.db.Conn(ctx)
	if err != nil {
		return nil, classifySQLite(err)
	}
	return &sqliteConn{conn: conn}, nil
}

func (d *sqliteDB) Ping(ctx context.Context) error { return classifySQLite(d.db.PingContext(ctx)) }
func (d *sqliteDB) Close()                         { _ = d.db.Close() }
func (d *sqliteDB) Capabilities() storage.Capabilities {
	return sqliteNamespaceCapabilities
}

type sqliteRow struct{ row *sql.Row }

func (r sqliteRow) Scan(dest ...any) error { return classifySQLite(r.row.Scan(dest...)) }

type sqliteRows struct{ rows *sql.Rows }

func (r *sqliteRows) Next() bool             { return r.rows.Next() }
func (r *sqliteRows) Scan(dest ...any) error { return classifySQLite(r.rows.Scan(dest...)) }
func (r *sqliteRows) Err() error             { return classifySQLite(r.rows.Err()) }
func (r *sqliteRows) Close()                 { _ = r.rows.Close() }

type sqliteResult struct{ result sql.Result }

func (r sqliteResult) RowsAffected() int64 {
	affected, err := r.result.RowsAffected()
	if err != nil {
		return 0
	}
	return affected
}

type sqliteTx struct {
	tx        *sql.Tx
	depth     *int
	savepoint string
	mu        sync.Mutex
}

func (t *sqliteTx) Query(ctx context.Context, sqlText string, args ...any) (storage.Rows, error) {
	rows, err := t.tx.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, classifySQLite(err)
	}
	return &sqliteRows{rows: rows}, nil
}

func (t *sqliteTx) QueryRow(ctx context.Context, sqlText string, args ...any) storage.Row {
	return sqliteRow{row: t.tx.QueryRowContext(ctx, sqlText, args...)}
}

func (t *sqliteTx) Exec(ctx context.Context, sqlText string, args ...any) (storage.Result, error) {
	result, err := t.tx.ExecContext(ctx, sqlText, args...)
	if err != nil {
		return nil, classifySQLite(err)
	}
	return sqliteResult{result: result}, nil
}

func (t *sqliteTx) Begin(ctx context.Context) (storage.Tx, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	*t.depth = *t.depth + 1
	name := fmt.Sprintf("keel_sp_%d", *t.depth)
	if _, err := t.tx.ExecContext(ctx, "SAVEPOINT "+name); err != nil {
		return nil, classifySQLite(err)
	}
	return &sqliteTx{tx: t.tx, depth: t.depth, savepoint: name}, nil
}

func (t *sqliteTx) Commit(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.savepoint != "" {
		if _, err := t.tx.ExecContext(ctx, "RELEASE SAVEPOINT "+t.savepoint); err != nil {
			return classifySQLite(err)
		}
		return nil
	}
	return classifySQLite(t.tx.Commit())
}

func (t *sqliteTx) Rollback(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.savepoint != "" {
		_, rollbackErr := t.tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+t.savepoint)
		_, releaseErr := t.tx.ExecContext(ctx, "RELEASE SAVEPOINT "+t.savepoint)
		return classifySQLite(errors.Join(rollbackErr, releaseErr))
	}
	return classifySQLite(t.tx.Rollback())
}

type sqliteConn struct{ conn *sql.Conn }

func (c *sqliteConn) Query(ctx context.Context, sqlText string, args ...any) (storage.Rows, error) {
	rows, err := c.conn.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, classifySQLite(err)
	}
	return &sqliteRows{rows: rows}, nil
}

func (c *sqliteConn) QueryRow(ctx context.Context, sqlText string, args ...any) storage.Row {
	return sqliteRow{row: c.conn.QueryRowContext(ctx, sqlText, args...)}
}

func (c *sqliteConn) Exec(ctx context.Context, sqlText string, args ...any) (storage.Result, error) {
	result, err := c.conn.ExecContext(ctx, sqlText, args...)
	if err != nil {
		return nil, classifySQLite(err)
	}
	return sqliteResult{result: result}, nil
}

func (c *sqliteConn) Begin(ctx context.Context) (storage.Tx, error) {
	tx, err := c.conn.BeginTx(ctx, nil)
	if err != nil {
		return nil, classifySQLite(err)
	}
	depth := 0
	return &sqliteTx{tx: tx, depth: &depth}, nil
}

func (c *sqliteConn) Release() { _ = c.conn.Close() }

type classifiedSQLiteError struct {
	kind  error
	cause error
}

func (e *classifiedSQLiteError) Error() string { return e.cause.Error() }
func (e *classifiedSQLiteError) Unwrap() error { return e.cause }
func (e *classifiedSQLiteError) Is(target error) bool {
	return target == e.kind || errors.Is(e.cause, target)
}

// denyAttach is the namespace-file policy: a namespace owns exactly one file,
// so ATTACH and DETACH are denied on every connection. LimitAttached=0 backs it
// up at the engine level (the connector installs both). Namespace SQL never
// needs a second database.
func denyAttach(action sqlite.AuthAction, _, _, _, _ string) (sqlite.AuthResult, error) {
	switch action {
	case sqlite.ActionAttach, sqlite.ActionDetach:
		return sqlite.AuthDeny, nil
	default:
		return sqlite.AuthAllow, nil
	}
}

func classifySQLite(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, storage.ErrNotFound) || errors.Is(err, storage.ErrConflict) ||
		errors.Is(err, storage.ErrTransient) || errors.Is(err, storage.ErrUnsupported) {
		return err
	}
	if errors.Is(err, sql.ErrNoRows) {
		return &classifiedSQLiteError{kind: storage.ErrNotFound, cause: err}
	}
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) {
		// liustack's Code() is the primary result code; ExtendedCode() carries
		// UNIQUE/PRIMARYKEY/FOREIGNKEY, which the conflict taxonomy matches.
		code := sqliteErr.ExtendedCode()
		switch code & 0xff {
		case sqlite.BUSY, sqlite.LOCKED:
			return &classifiedSQLiteError{kind: storage.ErrTransient, cause: err}
		case sqlite.CONSTRAINT:
			switch code {
			case sqlite.CONSTRAINT_UNIQUE,
				sqlite.CONSTRAINT_PRIMARYKEY,
				sqlite.CONSTRAINT_FOREIGNKEY:
				return &classifiedSQLiteError{kind: storage.ErrConflict, cause: err}
			}
		}
	}
	return err
}
