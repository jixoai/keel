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
//   - _time_integer_format=unix_micro makes any time.Time the caller binds land
//     as INTEGER Unix microseconds; the subset itself binds int64 micros and
//     converts on read, because its columns are declared INTEGER (not a date
//     type _inttotime would recognize).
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
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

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
}

var _ storage.DB = (*DB)(nil)

// The store never needs ATTACH. Denying it on every physical connection keeps
// a callback from opening a second database file. The guarded tenant pool and
// the control pool install their own authorizers (authorizer.go); this
// process-wide hook also covers raw connections opened through the package
// driver, such as a board adapter sharing the process.
var installConnectionAuthorizer sync.Once

func denyAttach() {
	installConnectionAuthorizer.Do(func() {
		sqlite.RegisterConnectionHook(func(driverConn sqlite.ExecQuerierContext, _ string) error {
			registerer, ok := driverConn.(sqlite.AuthorizerRegisterer)
			if !ok {
				return nil
			}
			return registerer.RegisterAuthorizer(attachDenyOnly)
		})
	})
}

// Open opens (creating if absent) a file-backed SQLite database, applies the
// adapter-owned migrations and verifies the connection pragmas.
//
// A tenant file is migrated on a privileged connection and then served by a
// guarded pool whose authorizer denies main-schema DDL and tenant_meta writes.
// A control file needs DDL for catalog Migrate, so it uses an attach-deny-only
// pool. The privileged pool is closed before Open returns.
func Open(ctx context.Context, cfg Config) (*DB, error) {
	denyAttach()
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
	}
	const attempts = 6
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		lastErr = d.initialize(ctx)
		if lastErr == nil {
			return d, nil
		}
		d.closeDB()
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
	if d.db != nil {
		_ = d.db.Close()
		d.db = nil
	}
}

// initialize is the startup sequence. A tenant file is migrated on a
// privileged pool, then reopened as the guarded runtime pool. A control file is
// migrated on its own attach-deny pool (its catalog needs DDL). A transient
// result is retried by Open with a fresh pool.
func (d *DB) initialize(ctx context.Context) error {
	if d.spec.tenantGuard {
		if err := d.runPrivilegedMigration(ctx); err != nil {
			return err
		}
		d.db = openPool(d.dsn, tenantGuardAuthorizer, d.maxOpenConns)
	} else {
		d.db = openPool(d.dsn, attachDenyOnly, d.maxOpenConns)
	}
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

// Capabilities implements storage.DB.
func (d *DB) Capabilities() storage.Capabilities { return sqliteCapabilities }

// Query implements storage.DB.
func (d *DB) Query(ctx context.Context, sqlText string, args ...any) (storage.Rows, error) {
	rows, err := d.db.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, Classify(err)
	}
	return &Rows{rows: rows}, nil
}

// QueryRow implements storage.DB.
func (d *DB) QueryRow(ctx context.Context, sqlText string, args ...any) storage.Row {
	return &Row{row: d.db.QueryRowContext(ctx, sqlText, args...)}
}

// Exec implements storage.DB.
func (d *DB) Exec(ctx context.Context, sqlText string, args ...any) (storage.Result, error) {
	res, err := d.db.ExecContext(ctx, sqlText, args...)
	if err != nil {
		return nil, Classify(err)
	}
	return Result{res: res}, nil
}

// Begin implements storage.DB. Every transaction is BEGIN IMMEDIATE because of
// the _txlock=immediate DSN setting. It asserts no tenant identity; callers
// that need the assertion use BeginTenant.
func (d *DB) Begin(ctx context.Context) (storage.Tx, error) {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, Classify(err)
	}
	return &Tx{tx: tx}, nil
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
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, Classify(err)
	}
	if err := verifyPinnedTenant(ctx, tx, tenantID); err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	return &Tx{tx: tx}, nil
}

// Acquire implements storage.DB. SQLite has no session-scoped lease or LISTEN
// connection; callers that need one must select a lease-capable backend.
func (d *DB) Acquire(ctx context.Context) (storage.Conn, error) {
	return nil, fmt.Errorf("%w: SQLite has no checked-out session connections (no cross-process leases or LISTEN/NOTIFY)", storage.ErrUnsupported)
}

// Ping implements storage.DB.
func (d *DB) Ping(ctx context.Context) error { return Classify(d.db.PingContext(ctx)) }

// Close implements storage.DB.
func (d *DB) Close() {
	if d == nil || d.db == nil {
		return
	}
	_ = d.db.Close()
}

// CloseWithCheckpoint checkpoints the WAL before closing and returns both the
// checkpoint and close errors. The tenant LRU and Store.Close use it so a busy
// checkpoint or a close failure is recorded instead of silently discarded.
func (d *DB) CloseWithCheckpoint() error {
	if d == nil || d.db == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var busy, logFrames, checkpointed int64
	err := d.db.QueryRowContext(ctx, "PRAGMA wal_checkpoint(PASSIVE)").Scan(&busy, &logFrames, &checkpointed)
	closeErr := d.db.Close()
	if err != nil {
		return errors.Join(fmt.Errorf("sqliteadapter: wal_checkpoint: %w", err), closeErr)
	}
	if busy != 0 {
		return errors.Join(fmt.Errorf("sqliteadapter: wal_checkpoint busy (log=%d checkpointed=%d)", logFrames, checkpointed), closeErr)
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

// runPrivilegedMigration opens a single-connection pool with no authorizer,
// runs the migration transaction and closes the pool. The guarded runtime pool
// is not involved and cannot be used for DDL.
func (d *DB) runPrivilegedMigration(ctx context.Context) error {
	priv := openPool(d.dsn, attachDenyOnly, 1)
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
			`INSERT INTO schema_migrations (version, checksum) VALUES ($1, $2)`,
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
		`SELECT checksum FROM schema_migrations WHERE version = $1`, d.spec.version).Scan(&stored); err != nil {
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
	return nil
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
			return fmt.Errorf("sqliteadapter: read PRAGMA %s: %w", check.name, Classify(err))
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
	savepoint string
}

var _ storage.Tx = (*Tx)(nil)

var savepointSeq atomic.Uint64

// Query implements storage.Tx.
func (t *Tx) Query(ctx context.Context, sqlText string, args ...any) (storage.Rows, error) {
	rows, err := t.tx.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, Classify(err)
	}
	return &Rows{rows: rows}, nil
}

// QueryRow implements storage.Tx.
func (t *Tx) QueryRow(ctx context.Context, sqlText string, args ...any) storage.Row {
	return &Row{row: t.tx.QueryRowContext(ctx, sqlText, args...)}
}

// Exec implements storage.Tx.
func (t *Tx) Exec(ctx context.Context, sqlText string, args ...any) (storage.Result, error) {
	res, err := t.tx.ExecContext(ctx, sqlText, args...)
	if err != nil {
		return nil, Classify(err)
	}
	return Result{res: res}, nil
}

// Begin implements storage.Tx with a savepoint.
func (t *Tx) Begin(ctx context.Context) (storage.Tx, error) {
	name := fmt.Sprintf("keel_sp_%d", savepointSeq.Add(1))
	if _, err := t.tx.ExecContext(ctx, "SAVEPOINT "+name); err != nil {
		return nil, Classify(err)
	}
	return &Tx{tx: t.tx, savepoint: name}, nil
}

// Commit implements storage.Tx. A nested transaction releases its savepoint.
func (t *Tx) Commit(ctx context.Context) error {
	if t.savepoint != "" {
		_, err := t.tx.ExecContext(ctx, "RELEASE SAVEPOINT "+t.savepoint)
		return Classify(err)
	}
	return Classify(t.tx.Commit())
}

// Rollback implements storage.Tx. A nested transaction rolls back to its
// savepoint and releases it; the enclosing transaction stays usable.
func (t *Tx) Rollback(ctx context.Context) error {
	if t.savepoint != "" {
		if _, err := t.tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+t.savepoint); err != nil {
			return Classify(err)
		}
		_, err := t.tx.ExecContext(ctx, "RELEASE SAVEPOINT "+t.savepoint)
		return Classify(err)
	}
	return Classify(t.tx.Rollback())
}

// Rows adapts a database/sql result set.
type Rows struct {
	rows *sql.Rows
}

var _ storage.Rows = (*Rows)(nil)

// Next implements storage.Rows.
func (r *Rows) Next() bool { return r.rows.Next() }

// Scan implements storage.Rows.
func (r *Rows) Scan(dest ...any) error { return Classify(r.rows.Scan(dest...)) }

// Err implements storage.Rows.
func (r *Rows) Err() error { return Classify(r.rows.Err()) }

// Close implements storage.Rows.
func (r *Rows) Close() {
	if r.rows != nil {
		_ = r.rows.Close()
	}
}

// Row adapts a database/sql single row.
type Row struct {
	row *sql.Row
}

var _ storage.Row = (*Row)(nil)

// Scan implements storage.Row and normalizes sql.ErrNoRows to
// storage.ErrNotFound.
func (r *Row) Scan(dest ...any) error { return Classify(r.row.Scan(dest...)) }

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
	if errors.Is(err, storage.ErrNotFound) || errors.Is(err, storage.ErrConflict) ||
		errors.Is(err, storage.ErrTransient) || errors.Is(err, storage.ErrUnsupported) {
		return err
	}
	if errors.Is(err, sql.ErrNoRows) {
		return &classifiedError{kind: storage.ErrNotFound, cause: err}
	}
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) {
		code := sqliteErr.Code()
		switch code & 0xff { // primary result code
		case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED:
			return &classifiedError{kind: storage.ErrTransient, cause: err}
		case sqlite3.SQLITE_CONSTRAINT:
			switch code {
			case sqlite3.SQLITE_CONSTRAINT_UNIQUE,
				sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY,
				sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY:
				return &classifiedError{kind: storage.ErrConflict, cause: err}
			}
		}
	}
	return err
}

// ConstraintInvalid reports a SQLITE_CONSTRAINT_CHECK or
// SQLITE_CONSTRAINT_NOTNULL failure. Those are caller input the store's
// validation did not catch, so the identity layer maps them to store.ErrInvalid.
// It is exported for the sqlite-tagged store hook; the default PostgreSQL build
// never links this package through the store.
func ConstraintInvalid(err error) bool {
	var sqliteErr *sqlite.Error
	if !errors.As(err, &sqliteErr) {
		return false
	}
	switch sqliteErr.Code() {
	case sqlite3.SQLITE_CONSTRAINT_CHECK, sqlite3.SQLITE_CONSTRAINT_NOTNULL:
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
	if errors.As(err, &sqliteErr) && sqliteErr.Code()&0xff == sqlite3.SQLITE_NOTADB {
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
	q.Set("_time_integer_format", "unix_micro")
	q.Set("_inttotime", "1")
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
