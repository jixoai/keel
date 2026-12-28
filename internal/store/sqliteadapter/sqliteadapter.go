// Package sqliteadapter is the SQLite implementation of the storage contract.
// It is the pure-Go counterpart of internal/store/pgadapter: no cgo, no
// PostgreSQL runtime, and no translation of PostgreSQL SQL. The adapter owns
// its schema (schema.go) and its error classification.
//
// Connection policy:
//   - WAL journal, foreign_keys=1, recursive_triggers=1, a bounded busy_timeout
//     and synchronous=NORMAL are set through the DSN, so every pooled
//     connection carries them (they are per-connection settings).
//     recursive_triggers makes INSERT OR REPLACE / UPDATE OR REPLACE fire the
//     DELETE triggers of the rows they replace, which the tenant guard relies
//     on.
//   - _txlock=immediate makes every database/sql transaction BEGIN IMMEDIATE:
//     a write takes the SQLite writer lock before its first statement, which is
//     the serialization point for event sequence allocation.
//   - _wal_limit=0 disables the driver's WAL restart so the adapter's WAL
//     governor (wal.go) is the only size-triggered checkpoint policy.
//   - The subset binds int64 Unix microseconds and converts on read; its
//     columns are declared INTEGER. liustack has no integer-time format mode,
//     so no time.Time value is bound into these columns.
//
// Tenant files have two connection modes (authorizer.go): a privileged
// migration pool that may DDL and write tenant_meta, and the guarded runtime
// pool that denies main-schema DDL, tenant_meta writes and PRAGMA
// writable_schema. Control files use a third, attach-deny-only mode because
// their catalog writes need DDL.
//
// Capabilities are truthful: SQLite is durable and owns its migrations, but it
// has no RLS, no cross-process lease primitive and no LISTEN/NOTIFY.
package sqliteadapter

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
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/liustack/sqlite"

	"github.com/jixoai/keel/internal/store/storage"
)

const (
	defaultBusyTimeout = 5 * time.Second
	defaultMaxOpenConn = 8
)

// sqliteCapabilities is what this adapter actually provides. The false values
// are load-bearing: an assembly that needs RLS, a lease or NOTIFY must fail
// closed with ErrUnsupported instead of silently degrading.
var sqliteCapabilities = storage.Capabilities{
	Durable:            true,
	Migrations:         true,
	RowLevelSecurity:   false,
	CrossProcessLeases: false,
	ListenNotify:       false,
}

// ErrIncompatibleSchema reports that the opened file is not a Keel SQLite
// database (another application, a newer schema, or a non-SQLite file). It is
// returned before any table is created or dropped.
var ErrIncompatibleSchema = errors.New("sqliteadapter: incompatible SQLite database")

// ErrSyncFailed reports that SQLite returned SQLITE_IOERR for a WAL or
// main-database write/sync. With fail-closed enabled the file latches: every
// later call on the handle returns this error (which also satisfies
// storage.ErrTransient) until the handle is closed and reopened.
var ErrSyncFailed = errors.New("sqliteadapter: durability failure: SQLite sync/I-O error; file is fail-closed")

// syncFailureError is the typed transient error returned after a file latches.
type syncFailureError struct {
	cause error
}

func (e *syncFailureError) Error() string {
	if e.cause == nil {
		return ErrSyncFailed.Error()
	}
	return ErrSyncFailed.Error() + ": " + e.cause.Error()
}

func (e *syncFailureError) Unwrap() []error {
	if e.cause == nil {
		return []error{storage.ErrTransient, ErrSyncFailed}
	}
	return []error{storage.ErrTransient, ErrSyncFailed, e.cause}
}

// sqliteCoder is the result-code surface of a SQLite driver error. It is an
// interface so tests can inject a code without constructing the driver's
// unexported Error value.
//
// Code() is the primary result code (CONSTRAINT); ExtendedCode() carries the
// extended one (CONSTRAINT_UNIQUE). The adapter prefers ExtendedCode so its
// unique/primary-key/foreign-key matching does not depend on which of the two
// a driver returns first.
type sqliteCoder interface {
	Code() int
}

type sqliteExtendedCoder interface {
	ExtendedCode() int
}

func sqliteCode(err error) (int, bool) {
	var extended sqliteExtendedCoder
	if errors.As(err, &extended) {
		return extended.ExtendedCode(), true
	}
	var coder sqliteCoder
	if errors.As(err, &coder) {
		return coder.Code(), true
	}
	return 0, false
}

// IsSyncFailure reports whether err is SQLite's I/O error family. That family
// covers WAL and main-database write/fsync failures (primary result code 10,
// including its extended codes). If the driver wraps a platform error without
// this code, the adapter cannot classify it; that limitation is documented.
func IsSyncFailure(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrSyncFailed) {
		return true
	}
	code, ok := sqliteCode(err)
	return ok && code&0xff == sqlite.IOERR
}

// Config tunes one SQLite database handle.
type Config struct {
	// Path is a filesystem path. ":memory:" and in-memory URIs are refused: a
	// durable capability claim requires a file, and database/sql would open a
	// separate memory database per pooled connection.
	Path string
	// Schema selects the control or tenant schema. Zero is TenantSchema; a
	// mis-opened file is refused by application_id, never migrated.
	Schema Schema
	// BusyTimeout bounds how long a writer waits for SQLite's writer lock.
	// Zero uses 5s. The timeout is a wait, not an unbounded retry loop; when it
	// expires the adapter returns storage.ErrTransient.
	BusyTimeout time.Duration
	// Synchronous is NORMAL, FULL or EXTRA. Zero value uses NORMAL.
	// WAL+NORMAL survives a process restart; use FULL for power-loss durability.
	// OFF is refused: it would make the adapter's Durable capability a lie.
	Synchronous string
	// MaxOpenConns bounds the database/sql pool. Zero uses 8 for control
	// databases; tenant handles are clamped by the store to 1-2 connections.
	// Reads run concurrently under WAL; write transactions serialize on BEGIN
	// IMMEDIATE.
	MaxOpenConns int
	// TenantID is the tenant that owns a TenantSchema file. The store always
	// supplies it; the adapter verifies the file's tenant_meta against it
	// before migrations and pins it for a fresh file. It is ignored for
	// ControlSchema.
	TenantID string
	// InitializeTenant declares that the caller's catalog says this tenant
	// file is not initialized yet, so an existing-but-unpinned tenant_meta may
	// be pinned. An initialized file with no pin is refused instead of being
	// adopted. The store sets it from its catalog row; direct adapter users
	// leave it false and get the fail-closed behavior.
	InitializeTenant bool
	// WALLimit is the WAL size in bytes that triggers a RESTART checkpoint after
	// a write slot is released. Nil uses DefaultWALLimit (64 MiB); 0 disables
	// the size-triggered checkpoint (close still truncates).
	WALLimit *int64
	// FailClosedOnSyncError makes a detected SQLITE_IOERR latch this file
	// fail-closed until the handle is closed and reopened. Nil uses true.
	FailClosedOnSyncError *bool
	// Observer receives fixed-cardinality WAL/checkpoint/sync metrics. Nil
	// disables reporting without changing behavior.
	Observer storage.SQLiteObserver
}

// DB adapts one SQLite database/sql handle to storage.DB.
type DB struct {
	db               *sql.DB
	path             string
	dsn              string
	busyTimeout      time.Duration
	syncPolicy       string
	spec             schemaSpec
	tenantID         string
	initializeTenant bool
	maxOpenConns     int
	walLimit         int64
	failClosed       bool
	observer         storage.SQLiteObserver
	wal              *walGovernor
	failed           atomic.Bool
	syncReported     atomic.Bool
	failMu           sync.Mutex
	failCause        error
	closeOnce        sync.Once
	closeResult      error
	closed           atomic.Bool
	// watchMu guards watchStops, the live data_version probes (watch.go). Each
	// probe runs on its own pool, which the main pool's Close cannot reach, so
	// Close stops them explicitly.
	watchMu    sync.Mutex
	watchStops map[*watchProbe]struct{}
}

var _ storage.DB = (*DB)(nil)

// Open opens (creating if absent) a file-backed SQLite database, applies the
// adapter-owned migrations and verifies the connection pragmas.
//
// A tenant file is migrated on a privileged connection and then served by a
// guarded pool whose authorizer denies main-schema DDL and tenant_meta writes.
// A control file needs DDL for catalog Migrate, so it uses an attach-deny-only
// pool. The privileged pool is closed before Open returns.
func Open(ctx context.Context, cfg Config) (*DB, error) {
	path, err := normalizePath(cfg.Path)
	if err != nil {
		return nil, err
	}
	spec := specFor(cfg.Schema)
	if cfg.Schema != TenantSchema && cfg.Schema != ControlSchema {
		return nil, fmt.Errorf("sqliteadapter: unknown schema %d", cfg.Schema)
	}
	busy := cfg.BusyTimeout
	if busy <= 0 {
		busy = defaultBusyTimeout
	}
	// SQLite's busy_timeout is an integer millisecond setting; rounding down a
	// sub-millisecond value to 0 would silently disable the wait.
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
		return nil, fmt.Errorf("%w: SQLite synchronous=OFF is not durable; use NORMAL or FULL", storage.ErrUnsupported)
	default:
		return nil, fmt.Errorf("sqliteadapter: invalid synchronous policy %q (want NORMAL, FULL or EXTRA)", cfg.Synchronous)
	}
	maxOpen := cfg.MaxOpenConns
	if maxOpen <= 0 {
		maxOpen = defaultMaxOpenConn
	}
	walLimit := DefaultWALLimit
	if cfg.WALLimit != nil {
		walLimit = *cfg.WALLimit
		if walLimit < 0 {
			return nil, fmt.Errorf("sqliteadapter: wal_limit must not be negative")
		}
	}
	failClosed := true
	if cfg.FailClosedOnSyncError != nil {
		failClosed = *cfg.FailClosedOnSyncError
	}

	dsn := buildDSN(path, busy, syncPolicy)
	d := &DB{
		path:             path,
		dsn:              dsn,
		busyTimeout:      busy,
		syncPolicy:       syncPolicy,
		spec:             spec,
		tenantID:         strings.TrimSpace(cfg.TenantID),
		initializeTenant: cfg.InitializeTenant,
		maxOpenConns:     maxOpen,
		walLimit:         walLimit,
		failClosed:       failClosed,
		observer:         cfg.Observer,
	}
	const attempts = 6
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		lastErr = d.initialize(ctx)
		if lastErr == nil {
			return d, nil
		}
		d.closeDB()
		// A cold-open IOERR must not turn the bounded retry into an immediate
		// rejection loop: clear the latch before the next attempt. The runtime
		// close path deliberately keeps it.
		d.resetFailure()
		// Only a normalized busy/locked failure is worth retrying: another
		// process may still be converting the file to WAL or committing its
		// migration. The wait is bounded and then the typed ErrTransient is
		// returned; this is not the unbounded busy loop the spec forbids.
		if !errors.Is(lastErr, storage.ErrTransient) {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(10+attempt*20) * time.Millisecond):
		}
	}
	return nil, fmt.Errorf("sqliteadapter: open %s: %w", path, lastErr)
}

func (d *DB) closeDB() {
	if d.wal != nil {
		d.wal.close()
	}
	if d.db != nil {
		_ = d.db.Close()
	}
}

// resetFailure clears the sync-failure latch. Open calls it between bounded
// retry attempts so one IOERR on a cold open does not make every later attempt
// fail immediately; the runtime close path keeps the latch. The per-handle
// sync metric is intentionally not reset: one cold-open failure counts once,
// not once per retry.
func (d *DB) resetFailure() {
	d.failMu.Lock()
	d.failCause = nil
	d.failMu.Unlock()
	d.failed.Store(false)
}

// initialize is the startup sequence. A tenant file is migrated on a
// privileged pool, then reopened as the guarded runtime pool. A control file is
// migrated on its own attach-deny pool (its catalog needs DDL). A transient
// result is retried by Open with a fresh pool.
func (d *DB) initialize(ctx context.Context) error {
	mode := poolAttachDeny
	if d.spec.tenantGuard {
		if err := d.runPrivilegedMigration(ctx); err != nil {
			return err
		}
		mode = poolTenantGuard
	}
	pool, err := openPool(d.dsn, mode, d.maxOpenConns)
	if err != nil {
		return err
	}
	d.db = pool
	// The checkpoint pool is a separate one-connection pool: a RESTART
	// checkpoint can wait behind readers and must never consume one of the
	// tenant's 1-2 main connections.
	walPool, err := openPool(d.dsn, mode, 1)
	if err != nil {
		return err
	}
	d.wal = newWALGovernor(d, walPool, d.path, d.dbKind(), d.walLimit, d.observer)
	if err := d.Ping(ctx); err != nil {
		return fmt.Errorf("ping: %w", err)
	}
	if err := d.verifyPragmas(ctx); err != nil {
		return err
	}
	if d.spec.tenantGuard {
		return nil
	}
	return d.Migrate(ctx)
}

// dbKind is the fixed metric label for this file.
func (d *DB) dbKind() string {
	if d.spec.tenantGuard {
		return storage.SQLiteDBKindTenant
	}
	return storage.SQLiteDBKindControl
}

// Capabilities implements storage.DB.
func (d *DB) Capabilities() storage.Capabilities { return sqliteCapabilities }

// SyncFailed reports whether this handle has latched after a sync/I-O failure.
// A latched tenant handle is discarded by the store's LRU when its last
// reference is released.
func (d *DB) SyncFailed() bool { return d != nil && d.failed.Load() }

// WALimit reports the configured WAL limit in bytes (0 disables the
// size-triggered checkpoint).
func (d *DB) WALimit() int64 {
	if d == nil {
		return 0
	}
	return d.walLimit
}

// failure is the latch check at every public entry point.
func (d *DB) failure() error {
	if d == nil || !d.failed.Load() {
		return nil
	}
	d.failMu.Lock()
	cause := d.failCause
	d.failMu.Unlock()
	return &syncFailureError{cause: cause}
}

// noteSyncFailure records the first detected sync/I-O failure. The metric is
// emitted even when the latch is disabled; only the latch is configurable.
func (d *DB) noteSyncFailure(err error) {
	if d == nil || !IsSyncFailure(err) {
		return
	}
	if d.syncReported.CompareAndSwap(false, true) && d.observer != nil {
		d.observer.SyncFailure()
	}
	if !d.failClosed {
		return
	}
	d.failMu.Lock()
	if d.failCause == nil {
		d.failCause = err
	}
	d.failMu.Unlock()
	d.failed.Store(true)
}

// classify applies the storage taxonomy. When the fail-closed latch is
// disabled, a sync/I-O error is returned unchanged (the caller sees the
// original driver error); the metric still records it.
func (d *DB) classify(err error) error {
	if err == nil {
		return nil
	}
	if d != nil && !d.failClosed && IsSyncFailure(err) {
		return err
	}
	return Classify(err)
}

// MaybeCheckpointWAL starts a non-blocking WAL check after a write slot is
// released. It is a no-op when wal_limit=0, the handle is latched or the
// database is closed.
func (d *DB) MaybeCheckpointWAL() {
	if d == nil || d.failed.Load() || d.wal == nil {
		return
	}
	d.wal.maybeCheckpoint()
}

// Query implements storage.DB.
func (d *DB) Query(ctx context.Context, sqlText string, args ...any) (storage.Rows, error) {
	if err := d.failure(); err != nil {
		return nil, err
	}
	rows, err := d.db.QueryContext(ctx, sqlText, args...)
	if err != nil {
		classified := d.classify(err)
		d.noteSyncFailure(classified)
		return nil, classified
	}
	return &Rows{rows: rows, db: d}, nil
}

// QueryRow implements storage.DB.
func (d *DB) QueryRow(ctx context.Context, sqlText string, args ...any) storage.Row {
	if err := d.failure(); err != nil {
		return &Row{err: err}
	}
	return &Row{row: d.db.QueryRowContext(ctx, sqlText, args...), db: d}
}

// Exec implements storage.DB.
func (d *DB) Exec(ctx context.Context, sqlText string, args ...any) (storage.Result, error) {
	if err := d.failure(); err != nil {
		return nil, err
	}
	res, err := d.db.ExecContext(ctx, sqlText, args...)
	if err != nil {
		classified := d.classify(err)
		d.noteSyncFailure(classified)
		return nil, classified
	}
	return Result{res: res}, nil
}

// Begin implements storage.DB. Every transaction is BEGIN IMMEDIATE because of
// the _txlock=immediate DSN setting. It asserts no tenant identity; callers
// that need the assertion use BeginTenant.
func (d *DB) Begin(ctx context.Context) (storage.Tx, error) {
	if err := d.failure(); err != nil {
		return nil, err
	}
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		classified := d.classify(err)
		d.noteSyncFailure(classified)
		return nil, classified
	}
	return &Tx{tx: tx, db: d}, nil
}

// BeginTenant starts one BEGIN IMMEDIATE transaction on this tenant file and
// verifies, on that transaction's own connection, that the file's immutable
// tenant_meta still names tenantID. The database guard (triggers comparing
// every row to main.tenant_meta) is the authority; this check is the API-level
// assertion that the caller opened the file it meant to open. The transaction
// must be committed or rolled back by the caller.
func (d *DB) BeginTenant(ctx context.Context, tenantID string) (*Tx, error) {
	tenantID = strings.TrimSpace(tenantID)
	if tenantID == "" {
		return nil, ErrTenantScopeRequired
	}
	if err := d.failure(); err != nil {
		return nil, err
	}
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		classified := d.classify(err)
		d.noteSyncFailure(classified)
		return nil, classified
	}
	if err := verifyPinnedTenant(ctx, tx, tenantID); err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	return &Tx{tx: tx, db: d}, nil
}

// Acquire implements storage.DB. SQLite has no session-scoped lease or LISTEN
// connection; callers that need one must select a lease-capable backend.
func (d *DB) Acquire(ctx context.Context) (storage.Conn, error) {
	return nil, fmt.Errorf("%w: SQLite has no checked-out session connections (no cross-process leases or LISTEN/NOTIFY)", storage.ErrUnsupported)
}

// Ping implements storage.DB.
func (d *DB) Ping(ctx context.Context) error {
	if err := d.failure(); err != nil {
		return err
	}
	classified := d.classify(d.db.PingContext(ctx))
	d.noteSyncFailure(classified)
	return classified
}

// Close implements storage.DB. The db/wal pointers stay non-nil so a
// concurrent read on an already-closing handle cannot race with a nil store;
// database/sql returns ErrDBClosed and the governor's closed flag gates new
// checks. Close and CloseWithCheckpoint share one closeOnce, so a second call
// is a no-op instead of a query against a closed pool.
func (d *DB) Close() {
	if d == nil || d.db == nil {
		return
	}
	d.closeOnce.Do(func() {
		d.closed.Store(true)
		d.stopWatches()
		d.wal.close()
		_ = d.db.Close()
	})
}

// CloseWithCheckpoint checkpoints the WAL before closing and returns both the
// checkpoint and close errors. The tenant LRU and Store.Close use it so a busy
// checkpoint or a close failure is recorded instead of silently discarded.
// Shutdown uses TRUNCATE: a stopped process must leave no committed frames in
// the WAL. A latched handle skips the checkpoint (the file is already unsafe)
// and returns the typed durability error. It is idempotent; the first result
// is returned to every later caller.
func (d *DB) CloseWithCheckpoint() error {
	if d == nil || d.db == nil {
		return nil
	}
	d.closeOnce.Do(func() {
		d.closeResult = d.closeWithCheckpoint()
	})
	return d.closeResult
}

func (d *DB) closeWithCheckpoint() error {
	d.stopWatches()
	if err := d.failure(); err != nil {
		d.closeDB()
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), walTruncateBudget)
	defer cancel()
	var busy, logFrames, checkpointed int64
	var err error
	if d.wal != nil {
		d.wal.stop()
		busy, logFrames, checkpointed, err = d.wal.truncate(ctx, d.db)
	}
	closeErr := d.db.Close()
	if d.wal != nil {
		d.wal.close()
	}
	if err != nil {
		return errors.Join(fmt.Errorf("sqliteadapter: wal_checkpoint(TRUNCATE): %w", err), closeErr)
	}
	if busy != 0 {
		return errors.Join(fmt.Errorf("sqliteadapter: wal_checkpoint(TRUNCATE) busy (log=%d checkpointed=%d)", logFrames, checkpointed), closeErr)
	}
	return closeErr
}

// Stats exposes database/sql pool counters for bounds evidence/tests.
func (d *DB) Stats() sql.DBStats {
	if d == nil || d.db == nil {
		return sql.DBStats{}
	}
	return d.db.Stats()
}

// Migrate applies every adapter-owned migration newer than PRAGMA
// user_version. A tenant file is migrated through a privileged connection that
// is opened for this call and closed immediately; the runtime pool never has
// DDL rights. A control file migrates on its own pool (the catalog needs DDL).
//
// The tenant identity is verified before any migration DDL/DML: an existing
// file pinned to another tenant, or an initialized file with no pin, is refused
// without running the pending migrations. A fresh file is pinned as soon as
// the v1 schema creates tenant_meta (or immediately when the table predates the
// pin). Guard triggers are refreshed before migration DML and again after each
// statement that can create/alter a table, so a same-migration backfill is
// guarded; the whole sequence commits or rolls back as one transaction.
func (d *DB) Migrate(ctx context.Context) error {
	if d.spec.tenantGuard {
		return d.runPrivilegedMigration(ctx)
	}
	return d.migrate(ctx, d.db)
}

// runPrivilegedMigration opens a single-connection pool whose only rule is
// attach-deny, runs the migration transaction and closes the pool. The guarded
// runtime pool is not involved and cannot be used for DDL.
func (d *DB) runPrivilegedMigration(ctx context.Context) error {
	priv, err := openPool(d.dsn, poolAttachDeny, 1)
	if err != nil {
		return err
	}
	defer priv.Close()
	return d.migrate(ctx, priv)
}

func (d *DB) migrate(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqliteadapter: migrate begin: %w", classifySchema(err))
	}
	defer func() { _ = tx.Rollback() }()

	var appID, version, tables int64
	if err := tx.QueryRowContext(ctx, "PRAGMA application_id").Scan(&appID); err != nil {
		return fmt.Errorf("sqliteadapter: read application_id: %w", classifySchema(err))
	}
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("sqliteadapter: read user_version: %w", classifySchema(err))
	}
	if err := tx.QueryRowContext(ctx,
		`SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`).Scan(&tables); err != nil {
		return fmt.Errorf("sqliteadapter: inspect schema: %w", classifySchema(err))
	}

	switch {
	case appID == 0 && tables > 0:
		return fmt.Errorf("%w: the file already contains %d table(s) but no Keel application id", ErrIncompatibleSchema, tables)
	case appID != 0 && appID != d.spec.applicationID:
		return fmt.Errorf("%w: application id 0x%X is not the Keel %s schema", ErrIncompatibleSchema, appID, d.spec.name)
	case version > d.spec.version:
		return fmt.Errorf("%w: %s schema version %d is newer than this binary (%d)", ErrIncompatibleSchema, d.spec.name, version, d.spec.version)
	}
	fresh := appID == 0 && tables == 0
	pending := version < d.spec.version

	if d.spec.tenantGuard {
		// The identity check comes before PRAGMA application_id, any
		// migration statement and any trigger DDL. A wrong-file open must not
		// commit a pending migration.
		if err := verifyTenantIdentity(ctx, tx, d.tenantID, d.initializeTenant); err != nil {
			return err
		}
		// Repair/replace existing guard triggers before migration DML so a
		// permissively replaced body cannot be used by a backfill. With no
		// pending migration there is no DML; the final refresh below is the
		// single open-time repair.
		hasMeta, err := tenantMetaExists(ctx, tx)
		if err != nil {
			return err
		}
		if hasMeta && pending {
			if err := refreshGuardTriggers(ctx, tx); err != nil {
				return err
			}
		}
	}

	if appID == 0 {
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", d.spec.applicationID)); err != nil {
			return fmt.Errorf("sqliteadapter: set application_id: %w", classifySchema(err))
		}
	}

	for _, m := range d.spec.migrations {
		if m.version <= version {
			continue
		}
		for _, statement := range m.statements {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("sqliteadapter: migrate %s v%d: %w", d.spec.name, m.version, classifySchema(err))
			}
			if d.spec.tenantGuard {
				if err := d.afterMigrationStatement(ctx, tx, statement, fresh); err != nil {
					return fmt.Errorf("sqliteadapter: migrate %s v%d: %w", d.spec.name, m.version, err)
				}
			}
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO schema_migrations (version, checksum) VALUES (?1, ?2)`,
			m.version, migrationChecksum(m)); err != nil {
			return fmt.Errorf("sqliteadapter: record %s migration v%d: %w", d.spec.name, m.version, classifySchema(err))
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", m.version)); err != nil {
			return fmt.Errorf("sqliteadapter: set user_version %d: %w", m.version, classifySchema(err))
		}
	}
	// A file whose user_version already matches must still carry the checksum
	// of the exact migration text this binary embeds. This catches an edited or
	// half-replaced schema, not just a different version.
	expected, ok := checksumForVersion(d.spec, d.spec.version)
	if !ok {
		return fmt.Errorf("sqliteadapter: no migration definition for %s schema v%d", d.spec.name, d.spec.version)
	}
	var stored string
	if err := tx.QueryRowContext(ctx,
		`SELECT checksum FROM schema_migrations WHERE version = ?1`, d.spec.version).Scan(&stored); err != nil {
		if errors.Is(err, ErrIncompatibleSchema) {
			return err
		}
		return fmt.Errorf("%w: %s schema checksum missing for v%d: %v", ErrIncompatibleSchema, d.spec.name, d.spec.version, err)
	}
	if stored != expected {
		return fmt.Errorf("%w: %s schema checksum mismatch for v%d (database %s, binary %s)",
			ErrIncompatibleSchema, d.spec.name, d.spec.version, stored, expected)
	}
	if err := verifyTables(ctx, tx, d.spec.requiredTables); err != nil {
		return err
	}
	if err := verifyColumns(ctx, tx, d.spec.requiredColumns); err != nil {
		return err
	}
	if d.spec.tenantGuard {
		// Recreate the full guard from this binary's SQL after all migrations:
		// covers tables added by the migration and replaces any trigger body
		// left by an older binary (or a permissive replacement).
		if err := refreshGuardTriggers(ctx, tx); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqliteadapter: migrate commit: %w", classifySchema(err))
	}
	return nil
}

// afterMigrationStatement keeps the identity and the guard current within a
// migration transaction. It pins a fresh tenant as soon as tenant_meta exists
// and installs missing triggers right after a table-creating statement, so a
// later statement in the same migration cannot write a foreign tenant id.
func (d *DB) afterMigrationStatement(ctx context.Context, tx *sql.Tx, statement string, fresh bool) error {
	hasMeta, err := tenantMetaExists(ctx, tx)
	if err != nil {
		return err
	}
	if !hasMeta {
		return nil
	}
	if d.tenantID != "" {
		stored, found, err := readTenantMeta(ctx, tx)
		if err != nil {
			return err
		}
		if !found {
			if !fresh && !d.initializeTenant {
				return fmt.Errorf("%w: initialized tenant database has no tenant_meta", ErrTenantIdentityMissing)
			}
			if err := pinTenantMeta(ctx, tx, d.tenantID); err != nil {
				return err
			}
		} else if stored != d.tenantID {
			return fmt.Errorf("%w: tenant_meta belongs to %s, not %s", ErrTenantIdentityMismatch, stored, d.tenantID)
		}
	}
	if statementMayCreateTable(statement) {
		return ensureGuardTriggers(ctx, tx)
	}
	return nil
}

// CheckReady verifies the connection and that the exact schema version this
// binary expects is present.
// verifyColumns checks the migrated-column contract: a table missing any named
// column fails readiness with the missing table.column list. It is shared by
// Migrate, CheckReady and ProbeReady.
func verifyColumns(ctx context.Context, db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, required []requiredColumn) error {
	if len(required) == 0 {
		return nil
	}
	byTable := map[string][]string{}
	for _, c := range required {
		byTable[c.table] = append(byTable[c.table], c.column)
	}
	var missing []string
	for table, cols := range byTable {
		rows, err := db.QueryContext(ctx, "PRAGMA table_info("+quoteIdent(table)+")")
		if err != nil {
			return fmt.Errorf("sqliteadapter: inspect %s columns: %w", table, classifySchema(err))
		}
		present := map[string]bool{}
		for rows.Next() {
			var (
				cid, notnull, pk int
				name, typ        string
				dflt             any
			)
			if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
				rows.Close()
				return fmt.Errorf("sqliteadapter: scan %s columns: %w", table, classifySchema(err))
			}
			present[name] = true
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return fmt.Errorf("sqliteadapter: inspect %s columns: %w", table, classifySchema(err))
		}
		rows.Close()
		for _, col := range cols {
			if !present[col] {
				missing = append(missing, table+"."+col)
			}
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return fmt.Errorf("%w: missing columns: %s", ErrIncompatibleSchema, strings.Join(missing, ", "))
	}
	return nil
}

func (d *DB) CheckReady(ctx context.Context) error {
	if err := d.Ping(ctx); err != nil {
		return fmt.Errorf("sqliteadapter: ready: ping: %w", err)
	}
	var version int64
	if err := d.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("sqliteadapter: ready: version: %w", err)
	}
	if version != d.spec.version {
		return fmt.Errorf("sqliteadapter: ready: %s schema version %d, want %d", d.spec.name, version, d.spec.version)
	}
	if err := verifyTables(ctx, d.db, d.spec.requiredTables); err != nil {
		return err
	}
	return verifyColumns(ctx, d.db, d.spec.requiredColumns)
}

// ReadyState names the step a SQLite readiness probe stopped at. It mirrors the
// store vocabulary (ping|schema|migration|ok) so both dialects report the same
// ready_state.
type ReadyState string

const (
	ReadyPing      ReadyState = "ping"
	ReadySchema    ReadyState = "schema"
	ReadyMigration ReadyState = "migration"
	ReadyOK        ReadyState = "ok"
)

// ReadyReport is one SQLite readiness outcome: the state, the per-step
// duration (the ping, then one schema/version round trip) and the internal
// error detail for the log.
//
// Measured lists the steps this probe timed ("ping"|"schema"|"migration"|
// "total"). The version PRAGMA and the table check are separate round trips
// here, so migration is a real, separately measured step (unlike the merged
// PostgreSQL catalog query, where it is not timed at all).
type ReadyReport struct {
	State     ReadyState
	Ping      time.Duration
	Schema    time.Duration
	Migration time.Duration
	Total     time.Duration
	Measured  []string
	Err       error
}

// ProbeReady is CheckReady with the state/duration report. The acceptance
// semantics are identical: an unresponsive handle is a ping failure, a schema
// version that is not this binary's is a migration failure, and a missing
// required table is a schema failure.
func (d *DB) ProbeReady(ctx context.Context) ReadyReport {
	begin := time.Now()
	pingBegin := time.Now()
	if err := d.Ping(ctx); err != nil {
		return ReadyReport{State: ReadyPing, Ping: time.Since(pingBegin), Total: time.Since(begin),
			Measured: []string{"ping", "total"},
			Err:      fmt.Errorf("sqliteadapter: ready: ping: %w", err)}
	}
	ping := time.Since(pingBegin)
	schemaBegin := time.Now()
	var version int64
	if err := d.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return ReadyReport{State: ReadySchema, Ping: ping, Schema: time.Since(schemaBegin), Total: time.Since(begin),
			Measured: []string{"ping", "schema", "total"},
			Err:      fmt.Errorf("sqliteadapter: ready: version: %w", err)}
	}
	migration := time.Since(schemaBegin)
	if version != d.spec.version {
		return ReadyReport{State: ReadyMigration, Ping: ping, Migration: migration, Total: time.Since(begin),
			Measured: []string{"ping", "migration", "total"},
			Err:      fmt.Errorf("sqliteadapter: ready: %s schema version %d, want %d", d.spec.name, version, d.spec.version)}
	}
	schemaBegin = time.Now()
	if err := verifyTables(ctx, d.db, d.spec.requiredTables); err != nil {
		return ReadyReport{State: ReadySchema, Ping: ping, Schema: time.Since(schemaBegin), Migration: migration, Total: time.Since(begin),
			Measured: []string{"ping", "schema", "migration", "total"},
			Err:      err}
	}
	if err := verifyColumns(ctx, d.db, d.spec.requiredColumns); err != nil {
		return ReadyReport{State: ReadyMigration, Ping: ping, Schema: time.Since(schemaBegin), Migration: migration, Total: time.Since(begin),
			Measured: []string{"ping", "schema", "migration", "total"},
			Err:      err}
	}
	return ReadyReport{State: ReadyOK, Ping: ping, Schema: time.Since(schemaBegin), Migration: migration, Total: time.Since(begin),
		Measured: []string{"ping", "schema", "migration", "total"}}
}

// verifyTables is shared by Migrate and CheckReady. db is satisfied by both
// *sql.Tx and *sql.DB.
func verifyTables(ctx context.Context, db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, requiredTables []string) error {
	rows, err := db.QueryContext(ctx,
		`SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		return fmt.Errorf("sqliteadapter: inspect tables: %w", classifySchema(err))
	}
	defer rows.Close()
	present := make(map[string]bool, len(requiredTables))
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return fmt.Errorf("sqliteadapter: scan table: %w", err)
		}
		present[name] = true
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("sqliteadapter: inspect tables: %w", err)
	}
	var missing []string
	for _, name := range requiredTables {
		if !present[name] {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w: missing tables: %s", ErrIncompatibleSchema, strings.Join(missing, ", "))
	}
	return nil
}

// migrationChecksum is the durable identity of one migration definition. It is
// stored in schema_migrations and compared on every open, so editing a
// statement in place is refused rather than silently running against a schema
// created from different text.
func migrationChecksum(m migration) string {
	h := sha256.New()
	fmt.Fprintf(h, "v%d\n", m.version)
	for _, statement := range m.statements {
		h.Write([]byte(statement))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func checksumForVersion(spec schemaSpec, version int64) (string, bool) {
	for _, m := range spec.migrations {
		if m.version == version {
			return migrationChecksum(m), true
		}
	}
	return "", false
}

func (d *DB) verifyPragmas(ctx context.Context) error {
	syncValue := map[string]string{
		"NORMAL": "1", "FULL": "2", "EXTRA": "3",
	}[d.syncPolicy]
	checks := []struct {
		name string
		want string
	}{
		{"journal_mode", "wal"},
		{"foreign_keys", "1"},
		{"recursive_triggers", "1"},
		{"busy_timeout", fmt.Sprintf("%d", d.busyTimeout.Milliseconds())},
		{"synchronous", syncValue},
		{"cache_size", "-2000"}, // ~2 MiB per connection
	}
	for _, check := range checks {
		var got string
		if err := d.db.QueryRowContext(ctx, "PRAGMA "+check.name).Scan(&got); err != nil {
			classified := d.classify(err)
			d.noteSyncFailure(classified)
			return fmt.Errorf("sqliteadapter: read PRAGMA %s: %w", check.name, classified)
		}
		if !strings.EqualFold(got, check.want) {
			return fmt.Errorf("sqliteadapter: PRAGMA %s = %q, want %q", check.name, got, check.want)
		}
	}
	return nil
}

// Tx adapts one database/sql transaction. Begin on it creates a SQLite
// savepoint, which is the nested-transaction equivalent. The tenant identity
// is the file's immutable tenant_meta, not transaction state, so Commit has no
// scope to clear; savepoints and root transactions share the same guards.
type Tx struct {
	tx        *sql.Tx
	db        *DB
	savepoint string
}

var _ storage.Tx = (*Tx)(nil)

var savepointSeq atomic.Uint64

// Query implements storage.Tx.
func (t *Tx) Query(ctx context.Context, sqlText string, args ...any) (storage.Rows, error) {
	if err := t.db.failure(); err != nil {
		return nil, err
	}
	rows, err := t.tx.QueryContext(ctx, sqlText, args...)
	if err != nil {
		classified := t.db.classify(err)
		t.db.noteSyncFailure(classified)
		return nil, classified
	}
	return &Rows{rows: rows, db: t.db}, nil
}

// QueryRow implements storage.Tx.
func (t *Tx) QueryRow(ctx context.Context, sqlText string, args ...any) storage.Row {
	if err := t.db.failure(); err != nil {
		return &Row{err: err}
	}
	return &Row{row: t.tx.QueryRowContext(ctx, sqlText, args...), db: t.db}
}

// Exec implements storage.Tx.
func (t *Tx) Exec(ctx context.Context, sqlText string, args ...any) (storage.Result, error) {
	if err := t.db.failure(); err != nil {
		return nil, err
	}
	res, err := t.tx.ExecContext(ctx, sqlText, args...)
	if err != nil {
		classified := t.db.classify(err)
		t.db.noteSyncFailure(classified)
		return nil, classified
	}
	return Result{res: res}, nil
}

// Begin implements storage.Tx with a savepoint.
func (t *Tx) Begin(ctx context.Context) (storage.Tx, error) {
	if err := t.db.failure(); err != nil {
		return nil, err
	}
	name := fmt.Sprintf("keel_sp_%d", savepointSeq.Add(1))
	if _, err := t.tx.ExecContext(ctx, "SAVEPOINT "+name); err != nil {
		classified := t.db.classify(err)
		t.db.noteSyncFailure(classified)
		return nil, classified
	}
	return &Tx{tx: t.tx, db: t.db, savepoint: name}, nil
}

// Commit implements storage.Tx. A nested transaction releases its savepoint.
func (t *Tx) Commit(ctx context.Context) error {
	if err := t.db.failure(); err != nil {
		// Do not run a commit after the file latched; clean up the transaction
		// and report the durability failure.
		_ = t.tx.Rollback()
		return err
	}
	if t.savepoint != "" {
		_, err := t.tx.ExecContext(ctx, "RELEASE SAVEPOINT "+t.savepoint)
		classified := t.db.classify(err)
		t.db.noteSyncFailure(classified)
		return classified
	}
	classified := t.db.classify(t.tx.Commit())
	t.db.noteSyncFailure(classified)
	return classified
}

// Rollback implements storage.Tx. A nested transaction rolls back to its
// savepoint and releases it; the enclosing transaction stays usable.
func (t *Tx) Rollback(ctx context.Context) error {
	latchErr := t.db.failure()
	if t.savepoint != "" {
		if _, err := t.tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+t.savepoint); err != nil {
			classified := t.db.classify(err)
			t.db.noteSyncFailure(classified)
			if latchErr != nil {
				return latchErr
			}
			return classified
		}
		_, err := t.tx.ExecContext(ctx, "RELEASE SAVEPOINT "+t.savepoint)
		classified := t.db.classify(err)
		t.db.noteSyncFailure(classified)
		if latchErr != nil {
			return latchErr
		}
		return classified
	}
	classified := t.db.classify(t.tx.Rollback())
	t.db.noteSyncFailure(classified)
	if latchErr != nil {
		return latchErr
	}
	return classified
}

// Rows adapts a database/sql result set.
type Rows struct {
	rows *sql.Rows
	db   *DB
}

var _ storage.Rows = (*Rows)(nil)

// Next implements storage.Rows.
func (r *Rows) Next() bool { return r.rows.Next() }

// Scan implements storage.Rows.
func (r *Rows) Scan(dest ...any) error {
	classified := r.db.classify(r.rows.Scan(dest...))
	r.db.noteSyncFailure(classified)
	return classified
}

// Err implements storage.Rows.
func (r *Rows) Err() error {
	classified := r.db.classify(r.rows.Err())
	r.db.noteSyncFailure(classified)
	return classified
}

// Close implements storage.Rows.
func (r *Rows) Close() {
	if r.rows != nil {
		_ = r.rows.Close()
	}
}

// Row adapts a database/sql single row.
type Row struct {
	row *sql.Row
	db  *DB
	err error
}

var _ storage.Row = (*Row)(nil)

// Scan implements storage.Row and normalizes sql.ErrNoRows to
// storage.ErrNotFound. A latched handle returns its typed durability error
// instead of touching the driver.
func (r *Row) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	classified := r.db.classify(r.row.Scan(dest...))
	r.db.noteSyncFailure(classified)
	return classified
}

// Result adapts a database/sql result.
type Result struct {
	res sql.Result
}

var _ storage.Result = Result{}

// RowsAffected implements storage.Result.
func (r Result) RowsAffected() int64 {
	n, err := r.res.RowsAffected()
	if err != nil {
		return -1
	}
	return n
}

// classifiedError attaches one normalized kind to a backend error while
// keeping the original cause in the chain (so errors.As still reaches
// *sqlite.Error and its Code for diagnostics).
type classifiedError struct {
	kind  error
	cause error
}

func (e *classifiedError) Error() string { return e.kind.Error() + ": " + e.cause.Error() }

func (e *classifiedError) Unwrap() []error { return []error{e.kind, e.cause} }

// Classify maps a SQLite driver error to the storage taxonomy:
//
//	sql.ErrNoRows                         -> storage.ErrNotFound
//	SQLITE_CONSTRAINT_UNIQUE/PRIMARYKEY   -> storage.ErrConflict
//	SQLITE_CONSTRAINT_FOREIGNKEY          -> storage.ErrConflict
//	SQLITE_BUSY / SQLITE_LOCKED           -> storage.ErrTransient
//
// Everything else (including context cancellation and NOT NULL/CHECK
// violations) is returned unchanged; those are caller or schema bugs, not
// decisions the contract makes.
func Classify(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrSyncFailed) {
		return err
	}
	if errors.Is(err, storage.ErrNotFound) || errors.Is(err, storage.ErrConflict) ||
		errors.Is(err, storage.ErrTransient) || errors.Is(err, storage.ErrUnsupported) {
		return err
	}
	if errors.Is(err, sql.ErrNoRows) {
		return &classifiedError{kind: storage.ErrNotFound, cause: err}
	}
	if code, ok := sqliteCode(err); ok {
		switch code & 0xff { // primary result code
		case sqlite.IOERR:
			// WAL/main-database write or fsync failure. The typed error also
			// satisfies storage.ErrTransient, so retry-aware callers stop
			// after the handle latches.
			return &syncFailureError{cause: err}
		case sqlite.BUSY, sqlite.LOCKED:
			return &classifiedError{kind: storage.ErrTransient, cause: err}
		case sqlite.CONSTRAINT:
			switch code {
			case sqlite.CONSTRAINT_UNIQUE,
				sqlite.CONSTRAINT_PRIMARYKEY,
				sqlite.CONSTRAINT_FOREIGNKEY:
				return &classifiedError{kind: storage.ErrConflict, cause: err}
			}
		}
	}
	return err
}

// ConstraintInvalid reports a SQLITE_CONSTRAINT_CHECK or
// SQLITE_CONSTRAINT_NOTNULL failure. Those are caller input the store's
// validation did not catch, so the identity layer maps them to store.ErrInvalid.
// It is exported for the store's SQLite hook; the PostgreSQL build
// never links this package through the store.
func ConstraintInvalid(err error) bool {
	var sqliteErr *sqlite.Error
	if !errors.As(err, &sqliteErr) {
		return false
	}
	switch sqliteErr.ExtendedCode() {
	case sqlite.CONSTRAINT_CHECK, sqlite.CONSTRAINT_NOTNULL:
		return true
	}
	return false
}

// classifySchema turns "file is not a database" into the typed incompatible
// schema error so Open never reports it as a generic driver failure.
func classifySchema(err error) error {
	if err == nil {
		return nil
	}
	classified := Classify(err)
	if errors.Is(classified, storage.ErrTransient) || errors.Is(classified, storage.ErrConflict) {
		return classified
	}
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) && sqliteErr.ExtendedCode()&0xff == sqlite.NOTADB {
		return fmt.Errorf("%w: file is not a SQLite database: %v", ErrIncompatibleSchema, err)
	}
	return err
}

func normalizePath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", errors.New("sqliteadapter: database path is required")
	}
	if path == ":memory:" || strings.HasPrefix(path, "file::memory:") ||
		strings.Contains(path, "mode=memory") {
		return "", fmt.Errorf("%w: in-memory SQLite is not a durable backend", storage.ErrUnsupported)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("sqliteadapter: resolve %s: %w", path, err)
	}
	if info, err := os.Stat(abs); err == nil && info.IsDir() {
		return "", fmt.Errorf("sqliteadapter: %s is a directory, not a database file", abs)
	}
	return abs, nil
}

func buildDSN(path string, busy time.Duration, syncPolicy string) string {
	u := url.URL{Scheme: "file", Path: fileURLPath(path)}
	q := url.Values{}
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busy.Milliseconds()))
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "recursive_triggers(1)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", fmt.Sprintf("synchronous(%s)", syncPolicy))
	q.Add("_pragma", "cache_size(-2000)")
	q.Set("_txlock", "immediate")
	// The adapter's own WAL governor owns size-triggered restarts; the
	// driver's 64 MiB _wal_limit would be a second, unreported checkpoint
	// policy for the same file.
	q.Set("_wal_limit", "0")
	u.RawQuery = q.Encode()
	return u.String()
}

// fileURLPath makes an absolute filesystem path a SQLite file: URI path on
// every OS. Windows drive paths need the leading slash (file:///C:/...); Unix
// paths already have it.
func fileURLPath(path string) string {
	p := filepath.ToSlash(path)
	if runtime.GOOS == "windows" && !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return p
}
