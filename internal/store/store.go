// Package store is Keel's persistence layer. It speaks the dialect-neutral
// storage contract (internal/store/storage) and opens exactly one adapter:
// PostgreSQL through internal/store/pgadapter or SQLite through
// internal/store/sqliteadapter. The SQLite slice implements the core subset
// documented in sqlite_backend.go; every other method fails closed with
// ErrUnsupported instead of running PostgreSQL SQL against SQLite.
//
// The runtime process holds no conversation state. Events are the sole truth;
// checkpoints are projections; blobs are stored as 64KiB chunk rows so a read
// never materialises a whole image.
package store

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jixoai/keel/internal/store/pgadapter"
	"github.com/jixoai/keel/internal/store/storage"
)

//go:embed schema.sql
var schemaFS embed.FS

// Config selects the storage backend and tunes its handles. The PostgreSQL
// pool defaults follow docs/BACKPRESSURE.md §5: enough connections to keep
// 1000 image streams fed in 2-chunk batches, few enough that PG's per-backend
// memory stays bounded. SQLite fields are ignored by PostgreSQL.
type Config struct {
	// DSN names the database. postgres:// / postgresql:// selects PostgreSQL.
	// For SQLite it names the control database (tenant registry + catalog);
	// sqlite:<path> (or a bare path when Backend=sqlite) is the accepted form,
	// and tenant files live under SQLiteTenantDir.
	DSN string
	// Backend selects the dialect explicitly. Empty infers it from the DSN
	// scheme. An unknown value, or a value that contradicts the DSN scheme,
	// fails Open with ErrBackendUnsupported; there is no fallback.
	Backend        Backend
	MaxConns       int32         // default 24
	MinConns       int32         // default 8
	AcquireTimeout time.Duration // default 300ms
	// StatementTimeout is applied to every connection. A statement that exceeds
	// it is cancelled server-side instead of pinning a backend.
	StatementTimeout time.Duration // default 5s
	// MCPOAuthLockConns bounds the separate pool that holds session advisory
	// locks for MCP OAuth refreshes. It must stay small: a lock holder runs its
	// callback on the main pool, so the two pools must never be the same.
	MCPOAuthLockConns int32 // default 4
	// DisableRLS skips the row-level-security migration (see rls.go). RLS is
	// part of the schema contract, so only a deployment whose cluster forbids
	// CREATE ROLE and provisioned the role out of band — or a test asserting the
	// pre-RLS behaviour — sets this. The default is to apply it.
	DisableRLS bool
	// TenantConns bounds the tenant-scoped pool: the connections that run as the
	// non-owner RLS role and serve per-request tenant transactions. Zero uses the
	// default (8). The pool is created only when RLS is applied.
	TenantConns int32
	// SQLiteBusyTimeout bounds a SQLite writer's wait for the writer lock.
	// Zero uses 5s. Ignored by PostgreSQL. When it expires the adapter returns
	// ErrTransient rather than waiting forever.
	SQLiteBusyTimeout time.Duration
	// SQLiteSynchronous selects SQLite's synchronous policy: NORMAL, FULL or
	// EXTRA. Zero uses NORMAL (WAL+NORMAL survives a process restart; FULL adds
	// power-loss durability). OFF is refused because it would make the Durable
	// capability false. Ignored by PostgreSQL.
	SQLiteSynchronous string
	// SQLiteTenantDir is the directory holding one file per tenant. Zero uses
	// "<control-db-path>.tenants" (control-specific, so two control databases in
	// one directory never share tenant files). The control database is the file
	// named by DSN; sessions/events/checkpoints/tasks live in the tenant files.
	SQLiteTenantDir string
	// SQLiteMaxOpenTenants bounds open tenant files. Zero uses 16. Idle files
	// are closed by the LRU janitor; busy files are never evicted.
	SQLiteMaxOpenTenants int
	// SQLiteTenantIdleTimeout closes a tenant file idle for this long. Zero
	// uses 5m.
	SQLiteTenantIdleTimeout time.Duration
	// SQLiteTenantConns bounds each tenant file's database/sql pool. Zero uses
	// 2; values above 2 are clamped to 2 so the process-level FD/page-cache
	// cost stays bounded by the LRU.
	SQLiteTenantConns int
	// SQLiteWALLimit is the WAL size in bytes that triggers a RESTART
	// checkpoint after a write slot is released. Nil uses 64 MiB; 0 disables
	// the size-triggered path (close still truncates). Ignored by PostgreSQL.
	SQLiteWALLimit *int64
	// SQLiteFailClosedOnSyncError latches a SQLite file after a detected
	// sync/I-O failure, so every later call returns a typed transient error
	// until the handle is closed and reopened. Nil uses true. Ignored by
	// PostgreSQL.
	SQLiteFailClosedOnSyncError *bool
	// SQLiteObserver receives fixed-cardinality SQLite engine metrics. Nil
	// disables reporting without changing behavior. Ignored by PostgreSQL.
	SQLiteObserver storage.SQLiteObserver
	// PluginTenant, when set, adopts legacy deployment-level plugin rows into
	// this tenant during Migrate. `keel serve` passes its KEEL_SERVE_TENANT so an
	// upgrade moves the old inventory into the tenant view instead of failing.
	// A store without a tenant leaves old NULL rows inert and never assigns them.
	PluginTenant uuid.UUID
	// MountName names the storage mount this Store is the core handle of. It is
	// metadata: errors and logs can name the mount and a caller holding several
	// handles can tell them apart. Empty means the caller opened a store without
	// the mount model (the legacy KEEL_DSN path and most tests).
	MountName string
}

func (c *Config) applyDefaults() {
	if c.MaxConns == 0 {
		c.MaxConns = 24
	}
	if c.MinConns == 0 {
		c.MinConns = 8
	}
	if c.AcquireTimeout == 0 {
		c.AcquireTimeout = 300 * time.Millisecond
	}
	if c.StatementTimeout == 0 {
		c.StatementTimeout = 5 * time.Second
	}
	if c.MCPOAuthLockConns == 0 {
		c.MCPOAuthLockConns = 4
	}
	if c.TenantConns == 0 {
		c.TenantConns = 8
	}
}

// Store is the persistence API. It holds contract handles, not concrete pgx
// pools: PostgreSQL is one adapter behind them (pgadapter today; a SQLite
// adapter can be added without changing this struct or the method bodies that
// use only Query/QueryRow/Exec/Begin).
type Store struct {
	pool           storage.DB
	acquireTimeout time.Duration
	// backend is the dialect selected at Open. It is informational; dispatch
	// uses the concrete fields below so a zero-value Store still behaves like
	// the PostgreSQL test seams it always did.
	backend Backend
	// sqlite, when non-nil, owns the SQLite-supported core subset. Every other
	// method reaches pool (a failClosedDB in this mode) and returns
	// ErrUnsupported. The interface hides the SQLite-backed implementation from
	// the default PostgreSQL build (see sqlite_subset.go).
	sqlite sqliteSubset
	// identity, when non-nil, owns the SQLite implementation of the
	// identity/auth/bot/role/profile/grant/quota/API-key methods. Those methods
	// keep their PostgreSQL SQL and delegate here only when the field is set
	// (see identity_sqlite_dispatch.go).
	identity sqliteIdentityStore
	// closeErr records adapter close/checkpoint failures. Close has no return
	// value (the public API predates this), so callers that need the signal use
	// CloseError after Close.
	closeErr error
	// observer, when set, receives the kind of every committed event. It is an
	// observability seam (metrics), not durable state; nil disables it.
	observer atomic.Pointer[EventObserver]
	// sessionMu/sessionSubs hold the in-process fanout of cdc/queue session
	// wakeups (cdc_watch.go); every wake originates from cdc/queue Follow, never
	// from a commit-time publish in this process.
	sessionMu   sync.Mutex
	sessionSubs map[string]map[*sessionEventSub]struct{}
	// cdcMu/cdcWatches manage the per-tenant liustack cdc/queue Follow watchers
	// (cdc_watch.go). cdcFail and cdcRetrySleep are test seams only.
	cdcMu         sync.Mutex
	cdcWatches    map[uuid.UUID]*tenantSessionCDCWatch
	cdcFail       map[uuid.UUID]error
	cdcRetrySleep func(attempt int)
	// identityEventInit/identityEvents back the in-process identity wakeup bus.
	identityEventInit sync.Once
	identityEvents    *identityEventBus
	// watchMu guards watchTenants, the per-tenant PRAGMA data_version probes
	// that wake identity subscribers after another process commits
	// (tenant_watch.go). Identity is coarse, many-table invalidation and keeps
	// this single probe per tenant file; session SSE uses cdc/queue instead.
	// failWatch and retrySleep are the test seams for a failed start and its
	// backoff (nil in production).
	watchMu      sync.Mutex
	watchTenants map[uuid.UUID]*tenantEventWatch
	failWatch    map[uuid.UUID]error
	retrySleep   func(attempt int)
	// deviceRemoveFail is the Device removal rollback seam (issue #252): when a
	// test sets it, DeleteDevice calls it after the association and Sandbox
	// deletes and before the devices delete, and an error aborts the
	// transaction. Production leaves it nil, so the removal has no extra step.
	deviceRemoveFail func() error
	// deviceRemoveLocked is the Device removal concurrency seam (issue #252):
	// DeleteDevice calls it after locking the device/sandbox rows and loading
	// the plan, before the hash comparison and deletes. Production leaves it
	// nil; the PostgreSQL concurrency test uses it to drive a concurrent insert
	// while the transaction holds its locks.
	deviceRemoveLocked func()
	// botDeleteGuardLocked is the Bot delete concurrency seam (issue #66):
	// DeleteBot calls it after locking the Bot row and checking the sandbox and
	// TeamBot-roster guards, before deleting the row. Production leaves it nil;
	// the PostgreSQL concurrency tests use it to interleave a writer while the
	// transaction holds the Bot lock.
	botDeleteGuardLocked func()
	// readyProbeDelay is the readiness timing seam (ready.go): when set by an
	// in-package test, each PostgreSQL probe sleeps for the duration it
	// represents, so a test can prove the probe is bounded by the slowest step
	// rather than the sum. Production leaves it nil.
	readyProbeDelay func(probe string) time.Duration
	// lockPool is a tiny separate pool for MCP OAuth session advisory locks.
	// Lock holders run their callback on the main pool; sharing one pool would
	// let MaxConns lock holders deadlock every other query. The advisory-lock
	// operations themselves are PostgreSQL-only (see mcp_oauth.go).
	lockPool storage.DB
	// tenantPool runs as the non-owner RLS role. Every connection in it is
	// already SET ROLE'd, so a query without app.tenant_id returns zero rows.
	// Only TenantScoped uses it; nil when RLS is disabled.
	tenantPool storage.DB
	// skipRLS keeps Migrate from applying the RLS migration (see Config).
	skipRLS bool
	// pluginTenant is the tenant legacy deployment-level plugin rows are adopted
	// into during Migrate (zero: no adoption).
	pluginTenant uuid.UUID
}

// Open connects, tunes the session, and applies the schema (idempotent). The
// backend is selected explicitly (Config.Backend) or from the DSN scheme; an
// unknown, missing or contradictory selection fails before a connection is
// made.
func Open(ctx context.Context, cfg Config) (*Store, error) {
	cfg.applyDefaults()
	backend, err := cfg.resolveBackend()
	if err != nil {
		return nil, err
	}
	switch backend {
	case BackendPostgres:
		return openPostgres(ctx, cfg)
	case BackendSQLite:
		return openSQLite(ctx, cfg)
	default:
		// resolveBackend is exhaustive; this is a defensive fail-closed branch.
		return nil, unsupportedBackend("unknown backend %q", backend)
	}
}

// openPostgres is the PostgreSQL boot path. It is behavior-identical to the
// pre-SQLite Open: the same pools, session settings, schema and RLS migration.
func openPostgres(ctx context.Context, cfg Config) (*Store, error) {
	pc, err := pgxpool.ParseConfig(cfg.DSN)
	if err != nil {
		return nil, fmt.Errorf("store: parse dsn: %w", err)
	}
	pc.MaxConns = cfg.MaxConns
	pc.MinConns = cfg.MinConns
	pc.MaxConnLifetime = 30 * time.Minute
	pc.MaxConnIdleTime = 5 * time.Minute
	pc.HealthCheckPeriod = 30 * time.Second
	pc.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		// SET does not accept bind parameters; the value is an int64 we control.
		//
		// app.bypass_rls='on' marks this pool as the trusted internal path. Every
		// query on it already carries tenant_id, and the pool serves work that is
		// inherently cross-tenant (the migration, provisioning, the admin API, the
		// run queue's global claim). Without the marker a deployment whose DSN
		// names the table owner would see zero rows from FORCE ROW LEVEL SECURITY.
		// Request-scoped tenant access uses the separate tenant pool, which pins
		// the marker to 'off'.
		_, err := conn.Exec(ctx, fmt.Sprintf(
			"SET statement_timeout = %d; SET idle_in_transaction_session_timeout = '3s'; SET app.bypass_rls = 'on'",
			cfg.StatementTimeout.Milliseconds()))
		return err
	}
	pool, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		return nil, fmt.Errorf("store: pool: %w", err)
	}
	// The lock pool must never share connections with the main pool: a holder
	// runs Load/Save on the main pool while keeping its lock connection.
	lockConfig, err := pgxpool.ParseConfig(cfg.DSN)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("store: parse lock dsn: %w", err)
	}
	lockConfig.MaxConns = cfg.MCPOAuthLockConns
	lockConfig.MinConns = 0
	lockConfig.MaxConnLifetime = 30 * time.Minute
	lockConfig.MaxConnIdleTime = time.Minute
	lockConfig.HealthCheckPeriod = 30 * time.Second
	lockConfig.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		// A lock wait must be bounded by lock_timeout, not canceled early by the
		// pool-wide statement timeout.
		_, err := conn.Exec(ctx, "SET statement_timeout = 0; SET idle_in_transaction_session_timeout = '3s'")
		return err
	}
	lockPool, err := pgxpool.NewWithConfig(ctx, lockConfig)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("store: lock pool: %w", err)
	}
	s := &Store{pool: pgadapter.Wrap(pool), acquireTimeout: cfg.AcquireTimeout,
		backend:  BackendPostgres,
		lockPool: pgadapter.Wrap(lockPool), skipRLS: cfg.DisableRLS, pluginTenant: cfg.PluginTenant}
	if err := s.Migrate(ctx); err != nil {
		lockPool.Close()
		pool.Close()
		return nil, err
	}
	if !cfg.DisableRLS {
		// RLS comes after the base schema: the policies name every tenant table,
		// so applying it first would leave the later-created tables unprotected.
		if err := s.ApplyRLS(ctx); err != nil {
			lockPool.Close()
			pool.Close()
			return nil, err
		}
		if err := s.openTenantPool(ctx, cfg); err != nil {
			lockPool.Close()
			pool.Close()
			return nil, err
		}
	}
	return s, nil
}

// openTenantPool builds the pool whose connections run as the non-owner RLS
// role. Every connection is SET ROLE'd once (in AfterConnect) and carries
// app.bypass_rls='off' explicitly, so a leaked session variable can never make
// a tenant transaction see another tenant's rows.
func (s *Store) openTenantPool(ctx context.Context, cfg Config) error {
	tenantConfig, err := pgxpool.ParseConfig(cfg.DSN)
	if err != nil {
		return fmt.Errorf("store: parse tenant dsn: %w", err)
	}
	tenantConfig.MaxConns = cfg.TenantConns
	tenantConfig.MinConns = 0
	tenantConfig.MaxConnLifetime = 30 * time.Minute
	tenantConfig.MaxConnIdleTime = 5 * time.Minute
	tenantConfig.HealthCheckPeriod = 30 * time.Second
	tenantConfig.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		// SET ROLE makes the connection a member of the non-owner role, so FORCE
		// ROW LEVEL SECURITY applies to it; the role attributes are asserted by
		// the migration. statement_timeout mirrors the operator pool.
		_, err := conn.Exec(ctx, fmt.Sprintf(
			"SET statement_timeout = %d; SET idle_in_transaction_session_timeout = '3s'; SET ROLE %s; SET app.bypass_rls = 'off'",
			cfg.StatementTimeout.Milliseconds(), pgx.Identifier{RLSRoleName}.Sanitize()))
		return err
	}
	tenantPool, err := pgxpool.NewWithConfig(ctx, tenantConfig)
	if err != nil {
		return fmt.Errorf("store: tenant pool: %w", err)
	}
	s.tenantPool = pgadapter.Wrap(tenantPool)
	return nil
}

// Close releases the adapter handles. Only the handles this backend opened are
// non-nil. Cross-process probes are stopped first: each owns a separate
// connection pool that the backend's own close cannot reach.
func (s *Store) Close() {
	s.stopTenantWatches()
	s.stopSessionCDCWatches()
	var errs []error
	if s.sqlite != nil {
		if err := s.sqlite.close(); err != nil {
			errs = append(errs, err)
		}
	}
	if s.tenantPool != nil {
		s.tenantPool.Close()
	}
	if s.lockPool != nil {
		s.lockPool.Close()
	}
	if s.pool != nil {
		s.pool.Close()
	}
	s.closeErr = errors.Join(errs...)
}

// CloseError reports adapter close/checkpoint failures observed by Close. It is
// nil for PostgreSQL (whose pool Close has no error) and for a clean SQLite
// shutdown. It is safe to call after Close; calling it before Close reports nil.
func (s *Store) CloseError() error { return s.closeErr }

// PoolForTest exposes the underlying PostgreSQL pool to test fixtures that
// need pgx specifics (raw fixture SQL, SaveBatch setup). It is a PostgreSQL-only,
// test-only escape hatch: production code uses PoolStats (metrics),
// ListenNotifications (SSE) or ControlDB (control-level tables), and it returns
// nil for a zero-value Store or a non-PostgreSQL backend.
func (s *Store) PoolForTest() *pgxpool.Pool { return pgxPool(s.pool) }

// Backend reports the dialect selected at Open. A zero-value Store that still
// carries a PostgreSQL test seam reports postgres, matching its behaviour.
func (s *Store) Backend() Backend {
	if s == nil {
		return ""
	}
	if s.backend != "" {
		return s.backend
	}
	if s.sqlite != nil {
		return BackendSQLite
	}
	if s.pool != nil {
		return BackendPostgres
	}
	return ""
}

// ControlDB exposes the control-database contract handle: the PostgreSQL pool
// adapter, or the SQLite control file's adapter. It never returns a tenant-file
// handle. Callers that own control-level tables (the handoff audit) take this
// handle instead of Pool(), so they work on both dialects.
func (s *Store) ControlDB() storage.DB {
	if s == nil {
		return nil
	}
	if s.sqlite != nil {
		return s.sqlite.controlDB()
	}
	return s.pool
}

// Migrate applies the selected adapter's schema. It is safe to run on every
// start. PostgreSQL runs schema.sql under an advisory lock; SQLite runs the
// adapter-owned migrations in one BEGIN IMMEDIATE transaction.
func (s *Store) Migrate(ctx context.Context) error {
	if s.sqlite != nil {
		return s.sqlite.migrate(ctx)
	}
	sql, err := schemaFS.ReadFile("schema.sql")
	if err != nil {
		return fmt.Errorf("store: read schema: %w", err)
	}
	var lastErr error
	for attempt := 0; attempt < 6; attempt++ {
		if err := s.migrateOnce(ctx, string(sql)); err != nil {
			lastErr = err
			if !isRetryableTx(err) {
				return err
			}
			time.Sleep(time.Duration(50+attempt*75) * time.Millisecond)
			continue
		}
		return nil
	}
	return lastErr
}

func isRetryableTx(err error) bool {
	return errors.Is(err, storage.ErrTransient)
}

// execRetry executes one idempotent statement, retrying the transient
// transaction failures that a concurrent migration (the boot-time DDL every
// replica applies) or another writer can produce. Only statements that are
// safe to re-run may use it: the inserts here are upserts or conflict-deduped.
// The adapter normalizes 40P01/40001/55P03 to storage.ErrTransient.
func (s *Store) execRetry(ctx context.Context, statement string, args ...any) (storage.Result, error) {
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		tag, err := s.pool.Exec(ctx, statement, args...)
		if err == nil {
			return tag, nil
		}
		lastErr = err
		if !isRetryableTx(err) {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(10+attempt*20) * time.Millisecond):
		}
	}
	return nil, lastErr
}

func (s *Store) migrateOnce(ctx context.Context, sql string) error {
	// Serialize concurrent migrations (test packages and replicas start at the
	// same time); the lock is released automatically at commit.
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("store: migrate begin: %w", err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, migrateSessionSettings); err != nil {
		return fmt.Errorf("store: migrate settings: %w", err)
	}
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(714322)"); err != nil {
		return fmt.Errorf("store: migrate lock: %w", err)
	}
	if _, err := tx.Exec(ctx, sql); err != nil {
		return fmt.Errorf("store: migrate: %w", err)
	}
	// Alpha upgrade: adopt deployment-level plugin rows/audit into the serving
	// tenant under the same advisory lock as the schema, so an upgrade is one
	// atomic step and two replicas cannot adopt differently.
	if err := s.adoptLegacyPluginRowsTx(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("store: migrate commit: %w", err)
	}
	return nil
}

// migrateSessionSettings lifts the pool-wide statement timeout for the schema
// transaction. DDL cost is bounded by the data, not by a request budget: the
// kernel's tool-call index on a large events table (measured ~0.95 s at 200k
// rows, linear after that) would otherwise be canceled at the pool's 5 s
// statement timeout, failing the migration and taking every replica down with
// it. Both settings are SET LOCAL, so they revert when the transaction ends and
// never leak into pooled connections the request path uses; a lock wait is
// still bounded by lock_timeout, and 55P03 is in the retry loop's retryable
// set, so a busy database backs off instead of hanging.
const migrateSessionSettings = "SET LOCAL statement_timeout = 0; SET LOCAL lock_timeout = '30s'"

// CreateTenant inserts a tenant (idempotent by id).
func (s *Store) CreateTenant(ctx context.Context, tenantID uuid.UUID, name string) error {
	_, err := s.CreateTenantReport(ctx, tenantID, name)
	return err
}

// CreateTenantReport is CreateTenant with the outcome: created=false means the
// tenant already existed (the provisioning surface reports it instead of
// silently overwriting a tenant's name).
func (s *Store) CreateTenantReport(ctx context.Context, tenantID uuid.UUID, name string) (bool, error) {
	if s.sqlite != nil {
		return s.sqlite.createTenantReport(ctx, tenantID, name)
	}
	tag, err := s.pool.Exec(ctx,
		`WITH created AS (
		    INSERT INTO tenants (tenant_id, name) VALUES ($1, $2)
		    ON CONFLICT (tenant_id) DO NOTHING
		    RETURNING tenant_id
		 )
		 INSERT INTO tenant_stop_epochs (tenant_id, epoch)
		 SELECT tenant_id, 0 FROM created
		 ON CONFLICT (tenant_id) DO NOTHING`, tenantID, name)
	if err != nil {
		return false, fmt.Errorf("store: create tenant: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// CreateSession inserts a session (idempotent).
func (s *Store) CreateSession(ctx context.Context, tenantID, sessionID uuid.UUID) error {
	if s.sqlite != nil {
		return s.sqlite.createSession(ctx, tenantID, sessionID)
	}
	_, err := s.pool.Exec(ctx,
		`INSERT INTO sessions (tenant_id, session_id) VALUES ($1, $2)
		 ON CONFLICT (tenant_id, session_id) DO NOTHING`, tenantID, sessionID)
	if err != nil {
		return fmt.Errorf("store: create session: %w", err)
	}
	return nil
}

// ArchiveSession marks a session archived (the soft delete behind DELETE
// /v1/sessions/{id}). The event ledger is never touched: events, runs and
// usage rows stay — the ledger is the metering and audit truth. The result
// reports whether the session exists in this tenant, so a foreign or missing
// id is a 404 rather than a silent success. Idempotent: archiving an
// already-archived session reports true again.
func (s *Store) ArchiveSession(ctx context.Context, tenantID, sessionID uuid.UUID) (bool, error) {
	if s.sqlite != nil {
		return s.archiveSessionSQLite(ctx, tenantID, sessionID)
	}
	tag, err := s.pool.Exec(ctx,
		`UPDATE sessions SET archived_at = now()
		  WHERE tenant_id = $1 AND session_id = $2 AND archived_at IS NULL`, tenantID, sessionID)
	if err != nil {
		return false, fmt.Errorf("store: archive session: %w", err)
	}
	if tag.RowsAffected() > 0 {
		return true, nil
	}
	// No row updated: the session is either already archived or absent. The
	// caller needs existence, not change, so ask that question directly.
	var exists bool
	if err := s.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM sessions WHERE tenant_id = $1 AND session_id = $2)`,
		tenantID, sessionID).Scan(&exists); err != nil {
		return false, fmt.Errorf("store: archive session: %w", err)
	}
	return exists, nil
}

// SessionBinding is the execution binding projection of a session: the Bot the
// session belongs to and the optional TeamBot mission snapshot. Since A4.2b3a
// these are the ownership columns themselves (sessions.bot_id / team_bot_id),
// not a separate newest-selection index: a Session belongs to exactly one Bot,
// and an input cannot move that ownership.
type SessionBinding struct {
	// BotID is the owning Bot handle ("" for a never-owned pre-A4 session).
	BotID string
	// TeamBotID is the TeamBot mission snapshot ("" when none).
	TeamBotID string
}

// SetSessionBinding checks a committed input's selection projection against the
// session's ownership. The ownership columns are immutable after creation, so
// this is a consistency projection: a selection naming the session's own
// Bot/TeamBot is applied; a selection naming another Bot is a surface-only
// delegation (a child session may name a member Bot for its prompt/tools while
// keeping the parent's ownership) and is not applied; a session with no Bot
// owner (pre-A4) is refused — it is not runnable.
//
// applied=false is a normal outcome for a surface-only binding and for an
// unowned (pre-A4) session: the input is a ledger fact either way, and the run
// path refuses the unowned session when it resolves the attempt. ErrNoSession
// means the session row does not exist for this tenant.
func (s *Store) SetSessionBinding(ctx context.Context, tenantID, sessionID uuid.UUID,
	botID, teamBotID string) (bool, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return false, errors.New("store: session binding requires tenant and session ids")
	}
	botID = strings.TrimSpace(botID)
	teamBotID = strings.TrimSpace(teamBotID)
	if s.sqlite != nil {
		return s.setSessionBindingSQLite(ctx, tenantID, sessionID, botID, teamBotID)
	}
	var currentBot, currentTeam *string
	err := s.pool.QueryRow(ctx,
		`SELECT bot_id, team_bot_id FROM sessions WHERE tenant_id = $1 AND session_id = $2`,
		tenantID, sessionID).Scan(&currentBot, &currentTeam)
	if errors.Is(err, ErrNotFound) {
		return false, ErrNoSession
	}
	if err != nil {
		return false, fmt.Errorf("store: set session binding: %w", err)
	}
	if currentBot == nil || strings.TrimSpace(*currentBot) == "" {
		// A pre-A4 session has no Bot owner. The projection does not claim it (a
		// selection must never invent ownership); the run path refuses the session
		// when it resolves the attempt.
		return false, nil
	}
	applied := (botID == "" || botID == strings.TrimSpace(*currentBot)) &&
		(teamBotID == "" || currentTeam != nil && teamBotID == strings.TrimSpace(*currentTeam))
	return applied, nil
}

// GetSessionBinding reads the session's ownership projection. found=false means
// the session does not exist for this tenant; a found session with no Bot owner
// returns the zero value.
func (s *Store) GetSessionBinding(ctx context.Context, tenantID, sessionID uuid.UUID) (SessionBinding, bool, error) {
	if s.sqlite != nil {
		return s.getSessionBindingSQLite(ctx, tenantID, sessionID)
	}
	var (
		binding SessionBinding
		botID   *string
		teamID  *string
	)
	err := s.pool.QueryRow(ctx,
		`SELECT bot_id, team_bot_id FROM sessions WHERE tenant_id = $1 AND session_id = $2`,
		tenantID, sessionID).Scan(&botID, &teamID)
	if errors.Is(err, ErrNotFound) {
		return SessionBinding{}, false, nil
	}
	if err != nil {
		return SessionBinding{}, false, fmt.Errorf("store: get session binding: %w", err)
	}
	if botID != nil {
		binding.BotID = *botID
	}
	if teamID != nil {
		binding.TeamBotID = *teamID
	}
	return binding, true, nil
}

// Event is one committed fact.
type Event struct {
	Seq     int64           `json:"seq"`
	Kind    string          `json:"kind"`
	Payload json.RawMessage `json:"payload"`
}

// AppendEvent commits one event and returns its per-session sequence. The
// sequence is allocated under the session row lock, so two writers on the same
// session cannot interleave but different sessions never contend.
func (s *Store) AppendEvent(ctx context.Context, tenantID, sessionID uuid.UUID, kind string, payload any) (int64, error) {
	seq, _, err := s.AppendEventDedup(ctx, tenantID, sessionID, kind, payload, "")
	return seq, err
}

// AppendEventDedup is AppendEvent with an optional idempotency key. A non-empty
// key that already exists returns the existing sequence with inserted=false and
// writes nothing. The check and the allocation happen under the same session
// row lock, so concurrent retries cannot create a gap or a duplicate.
func (s *Store) AppendEventDedup(ctx context.Context, tenantID, sessionID uuid.UUID, kind string, payload any, dedupeKey string) (int64, bool, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return 0, false, fmt.Errorf("store: marshal event: %w", err)
	}
	if s.sqlite != nil {
		// Parity with the PostgreSQL retry loop: a bounded retry on the
		// normalized transient class (SQLite busy/locked after busy_timeout),
		// then the typed error. The observer fires only for a newly inserted
		// event, after commit.
		var lastErr error
		for attempt := 0; attempt < 4; attempt++ {
			seq, inserted, err := s.sqlite.appendEvent(ctx, tenantID, sessionID, kind, raw, dedupeKey)
			if err == nil {
				if inserted {
					s.notifyEvent(kind)
				}
				return seq, inserted, nil
			}
			lastErr = err
			if !isRetryableTx(err) {
				return 0, false, err
			}
			select {
			case <-ctx.Done():
				return 0, false, ctx.Err()
			case <-time.After(time.Duration(10+attempt*20) * time.Millisecond):
			}
		}
		return 0, false, lastErr
	}
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		seq, inserted, err := s.appendEventDedupOnce(ctx, tenantID, sessionID, kind, raw, dedupeKey)
		if err == nil {
			return seq, inserted, nil
		}
		lastErr = err
		if !isRetryableTx(err) {
			return 0, false, err
		}
		select {
		case <-ctx.Done():
			return 0, false, ctx.Err()
		case <-time.After(time.Duration(10+attempt*20) * time.Millisecond):
		}
	}
	return 0, false, lastErr
}

// appendEventDedupOnce is one transaction of AppendEventDedup. Concurrent
// session locks and the events insert can deadlock under parallel appends;
// the caller retries that class of failure.
func (s *Store) appendEventDedupOnce(ctx context.Context, tenantID, sessionID uuid.UUID, kind string, raw []byte, dedupeKey string) (int64, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, false, fmt.Errorf("store: begin: %w", err)
	}
	defer tx.Rollback(ctx)

	// Lock the session first: it serializes both dedupe checks and sequence
	// allocation for this session.
	var next int64
	err = tx.QueryRow(ctx,
		`SELECT next_seq FROM sessions
		 WHERE tenant_id = $1 AND session_id = $2 FOR UPDATE`,
		tenantID, sessionID).Scan(&next)
	if errors.Is(err, ErrNotFound) {
		return 0, false, ErrNoSession
	}
	if err != nil {
		return 0, false, fmt.Errorf("store: lock session: %w", err)
	}
	if dedupeKey != "" {
		var existing int64
		err := tx.QueryRow(ctx,
			`SELECT seq FROM events
			 WHERE tenant_id = $1 AND session_id = $2 AND dedupe_key = $3`,
			tenantID, sessionID, dedupeKey).Scan(&existing)
		if err == nil {
			if err := tx.Commit(ctx); err != nil {
				return 0, false, fmt.Errorf("store: commit dedupe hit: %w", err)
			}
			return existing, false, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return 0, false, fmt.Errorf("store: dedupe lookup: %w", err)
		}
	}
	seq := next
	if _, err := tx.Exec(ctx,
		`UPDATE sessions SET next_seq = next_seq + 1, updated_at = now()
		 WHERE tenant_id = $1 AND session_id = $2`, tenantID, sessionID); err != nil {
		return 0, false, fmt.Errorf("store: allocate seq: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO events (tenant_id, session_id, seq, kind, payload, dedupe_key)
		 VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''))`,
		tenantID, sessionID, seq, kind, raw, dedupeKey); err != nil {
		return 0, false, fmt.Errorf("store: insert event: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, false, fmt.Errorf("store: commit event: %w", err)
	}
	s.notifyEvent(kind)
	return seq, true, nil
}

// ErrNoSession is returned when the session does not exist for the tenant.
var ErrNoSession = errors.New("store: session not found")

// LoadEvents returns up to limit events with seq > afterSeq, in order.
func (s *Store) LoadEvents(ctx context.Context, tenantID, sessionID uuid.UUID, afterSeq int64, limit int) ([]Event, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	if s.sqlite != nil {
		return s.sqlite.loadEvents(ctx, tenantID, sessionID, afterSeq, limit)
	}
	rows, err := s.pool.Query(ctx,
		`SELECT seq, kind, payload FROM events
		 WHERE tenant_id = $1 AND session_id = $2 AND seq > $3
		 ORDER BY seq LIMIT $4`, tenantID, sessionID, afterSeq, limit)
	if err != nil {
		return nil, fmt.Errorf("store: load events: %w", err)
	}
	defer rows.Close()
	out := make([]Event, 0, limit)
	for rows.Next() {
		var ev Event
		if err := rows.Scan(&ev.Seq, &ev.Kind, &ev.Payload); err != nil {
			return nil, fmt.Errorf("store: scan event: %w", err)
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

// LatestEventSeq returns the highest committed sequence visible in a session's
// ledger, or 0 when the session has no events. The query carries tenant_id, so
// a foreign session reads as empty rather than revealing another tenant's
// sequence. It is the read counterpart of AppendEvent's allocated seq.
func (s *Store) LatestEventSeq(ctx context.Context, tenantID, sessionID uuid.UUID) (int64, error) {
	if s.sqlite != nil {
		return s.sqlite.latestEventSeq(ctx, tenantID, sessionID)
	}
	var seq int64
	if err := s.pool.QueryRow(ctx,
		`SELECT COALESCE(MAX(seq), 0) FROM events
		 WHERE tenant_id = $1 AND session_id = $2`,
		tenantID, sessionID).Scan(&seq); err != nil {
		return 0, fmt.Errorf("store: latest event seq: %w", err)
	}
	return seq, nil
}

// Checkpoint is one compaction projection row. UptoSeq is the seq of the
// compaction event that produced it; KeptFromSeq is the seq of the first event
// the compaction retained (0 when the row cannot be anchored to events yet);
// Summary is the event's summary; TokensBefore/TokensAfter and PolicyVersion
// record the accounting and policy identity; RequestID is the manual
// compaction's idempotency key. The event log itself is never modified.
type Checkpoint struct {
	UptoSeq       int64
	KeptFromSeq   int64
	Summary       string
	TokensBefore  int
	TokensAfter   int
	PolicyVersion string
	SummaryHash   string
	RequestID     string
	CreatedAt     time.Time
}

// CheckpointRecord is one durable checkpoint save.
type CheckpointRecord struct {
	UptoSeq       int64
	KeptFromSeq   int64
	Summary       string
	TokensBefore  int
	TokensAfter   int
	PolicyVersion string
	SummaryHash   string
	RequestID     string
}

// checkpointSummaryHash is the durable identity of a checkpoint summary. It is
// duplicated from kernel (store is below kernel and cannot import it).
func checkpointSummaryHash(summary string) string {
	sum := sha256.Sum256([]byte(summary))
	return hex.EncodeToString(sum[:])
}

// SaveCheckpoint stores a compaction projection. Events are never deleted.
// A replay of the same compaction (same upto_seq) updates the row instead of
// inserting a second one, and a later refinement that knows the retained tail
// fills kept_from_seq without clearing an already-known value. A non-empty
// requestId is unique per session: a replayed manual compaction for a different
// seq fails instead of creating a second projection.
func (s *Store) SaveCheckpoint(ctx context.Context, tenantID, sessionID uuid.UUID, rec CheckpointRecord) error {
	summaryHash := checkpointSummaryHash(rec.Summary)
	if rec.SummaryHash == "" {
		rec.SummaryHash = summaryHash
	} else if rec.SummaryHash != summaryHash {
		return fmt.Errorf("store: checkpoint summary hash does not match the summary")
	}
	if s.sqlite != nil {
		return s.sqlite.saveCheckpoint(ctx, tenantID, sessionID, rec)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("store: save checkpoint: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx,
		`INSERT INTO checkpoints (tenant_id, session_id, upto_seq, kept_from_seq, summary,
		                          tokens_before, tokens_after, policy_version, summary_hash, request_id)
		 VALUES ($1, $2, $3, NULLIF($4, 0), $5, $6, $7, $8, $9, NULLIF($10, ''))
		 ON CONFLICT (tenant_id, session_id, upto_seq) DO UPDATE
		 SET summary = EXCLUDED.summary,
		     summary_hash = EXCLUDED.summary_hash,
		     kept_from_seq = COALESCE(EXCLUDED.kept_from_seq, checkpoints.kept_from_seq),
		     tokens_before = CASE WHEN EXCLUDED.tokens_before <> 0 OR checkpoints.tokens_before = 0
		                          THEN EXCLUDED.tokens_before ELSE checkpoints.tokens_before END,
		     tokens_after = CASE WHEN EXCLUDED.tokens_after <> 0 OR checkpoints.tokens_after = 0
		                         THEN EXCLUDED.tokens_after ELSE checkpoints.tokens_after END,
		     policy_version = CASE WHEN EXCLUDED.policy_version <> '' THEN EXCLUDED.policy_version
		                           ELSE checkpoints.policy_version END,
		     request_id = COALESCE(EXCLUDED.request_id, checkpoints.request_id)`,
		tenantID, sessionID, rec.UptoSeq, rec.KeptFromSeq, rec.Summary,
		rec.TokensBefore, rec.TokensAfter, rec.PolicyVersion, rec.SummaryHash, rec.RequestID); err != nil {
		return fmt.Errorf("store: save checkpoint: %w", err)
	}
	if rec.RequestID != "" {
		tag, err := tx.Exec(ctx,
			`INSERT INTO checkpoint_requests
			     (tenant_id, session_id, request_id, upto_seq, kept_from_seq, summary, summary_hash,
			      tokens_before, tokens_after, policy_version, created_at)
			 SELECT tenant_id, session_id, $3,
			        upto_seq, COALESCE(kept_from_seq, 0), summary, summary_hash,
			        tokens_before, tokens_after, policy_version, created_at
			   FROM checkpoints
			  WHERE tenant_id = $1 AND session_id = $2 AND upto_seq = $4
			 ON CONFLICT (tenant_id, session_id, request_id) DO UPDATE
			 SET upto_seq = EXCLUDED.upto_seq,
			     kept_from_seq = EXCLUDED.kept_from_seq,
			     summary = EXCLUDED.summary,
			     summary_hash = EXCLUDED.summary_hash,
			     tokens_before = EXCLUDED.tokens_before,
			     tokens_after = EXCLUDED.tokens_after,
			     policy_version = EXCLUDED.policy_version
			 WHERE checkpoint_requests.upto_seq = EXCLUDED.upto_seq`,
			tenantID, sessionID, rec.RequestID, rec.UptoSeq)
		if err != nil {
			return fmt.Errorf("store: save checkpoint request: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("store: checkpoint requestId already produced a different checkpoint")
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("store: save checkpoint: %w", err)
	}
	return nil
}

// LoadCheckpoint returns the session's newest checkpoint (the largest
// upto_seq). found=false means the session has no checkpoint; the event log is
// then the only projection.
func (s *Store) LoadCheckpoint(ctx context.Context, tenantID, sessionID uuid.UUID) (Checkpoint, bool, error) {
	if s.sqlite != nil {
		return s.sqlite.loadCheckpoint(ctx, tenantID, sessionID)
	}
	var cp Checkpoint
	err := s.pool.QueryRow(ctx,
		`SELECT upto_seq, COALESCE(kept_from_seq, 0), summary,
		        tokens_before, tokens_after, policy_version, summary_hash, COALESCE(request_id, ''), created_at
		 FROM checkpoints
		 WHERE tenant_id = $1 AND session_id = $2 AND kept_from_seq IS NOT NULL
		 ORDER BY upto_seq DESC LIMIT 1`, tenantID, sessionID).
		Scan(&cp.UptoSeq, &cp.KeptFromSeq, &cp.Summary, &cp.TokensBefore, &cp.TokensAfter,
			&cp.PolicyVersion, &cp.SummaryHash, &cp.RequestID, &cp.CreatedAt)
	if errors.Is(err, ErrNotFound) {
		return Checkpoint{}, false, nil
	}
	if err != nil {
		return Checkpoint{}, false, fmt.Errorf("store: load checkpoint: %w", err)
	}
	return cp, true, nil
}

// CheckpointByRequest resolves a manual-compaction requestId from the
// idempotency ledger, not the prunable projection.
func (s *Store) CheckpointByRequest(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string) (Checkpoint, bool, error) {
	if s.sqlite != nil {
		return s.sqlite.checkpointByRequest(ctx, tenantID, sessionID, requestID)
	}
	var cp Checkpoint
	err := s.pool.QueryRow(ctx,
		`SELECT upto_seq, kept_from_seq, summary,
		        tokens_before, tokens_after, policy_version, summary_hash, request_id, created_at
		 FROM checkpoint_requests
		 WHERE tenant_id = $1 AND session_id = $2 AND request_id = $3`,
		tenantID, sessionID, requestID).
		Scan(&cp.UptoSeq, &cp.KeptFromSeq, &cp.Summary, &cp.TokensBefore, &cp.TokensAfter,
			&cp.PolicyVersion, &cp.SummaryHash, &cp.RequestID, &cp.CreatedAt)
	if errors.Is(err, ErrNotFound) {
		return Checkpoint{}, false, nil
	}
	if err != nil {
		return Checkpoint{}, false, fmt.Errorf("store: checkpoint by request: %w", err)
	}
	return cp, true, nil
}

// PruneCheckpoints deletes old checkpoint projections. The newest row is always
// kept; events are never touched.
func (s *Store) PruneCheckpoints(ctx context.Context, tenantID, sessionID uuid.UUID, maxCheckpoints int, ttl time.Duration) (int64, error) {
	if maxCheckpoints == 0 && ttl == 0 {
		return 0, nil
	}
	var ttlSeconds int64
	if ttl > 0 {
		ttlSeconds = int64(ttl / time.Second)
		if ttlSeconds == 0 {
			ttlSeconds = 1
		}
	}
	if s.sqlite != nil {
		return s.sqlite.pruneCheckpoints(ctx, tenantID, sessionID, maxCheckpoints, ttlSeconds)
	}
	tag, err := s.pool.Exec(ctx,
		`WITH ranked AS (
		     SELECT upto_seq, created_at,
		            row_number() OVER (ORDER BY upto_seq DESC) AS rn
		     FROM checkpoints
		     WHERE tenant_id = $1 AND session_id = $2 AND kept_from_seq IS NOT NULL
		 ),
		 newest AS (
		     SELECT max(upto_seq) AS seq FROM checkpoints
		     WHERE tenant_id = $1 AND session_id = $2 AND kept_from_seq IS NOT NULL
		 )
		 DELETE FROM checkpoints c
		 WHERE c.tenant_id = $1 AND c.session_id = $2
		   AND (
		       c.kept_from_seq IS NULL
		       OR (
		           c.upto_seq <> COALESCE((SELECT seq FROM newest), -1)
		           AND (
		               ($3 > 0 AND c.upto_seq IN (SELECT upto_seq FROM ranked WHERE rn > $3))
		               OR
		               ($4 > 0 AND c.created_at < now() - make_interval(secs => $4))
		           )
		       )
		   )`,
		tenantID, sessionID, maxCheckpoints, ttlSeconds)
	if err != nil {
		return 0, fmt.Errorf("store: prune checkpoints: %w", err)
	}
	return tag.RowsAffected(), nil
}

// Submission is the idempotent result of a client request.
type Submission struct {
	ID     uuid.UUID
	Seq    *int64
	Status string
}

// SubmissionOf reads the submission row for one (tenant, session, requestId)
// key without creating one. The shared input path uses it to recognize an
// idempotent replay before re-validating attachments: the bytes and quota were
// accepted when the input was first committed, and a later quota change must
// not turn the same requestId into a new refusal.
func (s *Store) SubmissionOf(ctx context.Context, tenantID, sessionID uuid.UUID, requestID string) (Submission, bool, error) {
	if s.sqlite != nil {
		return s.submissionOfSQLite(ctx, tenantID, sessionID, requestID)
	}
	var out Submission
	var seq *int64
	err := s.pool.QueryRow(ctx,
		`SELECT submission_id, seq, status FROM submissions
		 WHERE tenant_id = $1 AND session_id = $2 AND request_id = $3`,
		tenantID, sessionID, requestID).Scan(&out.ID, &seq, &out.Status)
	if errors.Is(err, ErrNotFound) {
		return Submission{}, false, nil
	}
	if err != nil {
		return Submission{}, false, fmt.Errorf("store: read submission: %w", err)
	}
	out.Seq = seq
	return out, true, nil
}

// Submit records a request idempotently. The key is (tenant, session,
// requestId), mirroring the event log's dedupe scope: a replay in the same
// session returns the existing row (and never creates a second user message),
// while the same requestId in another session is an independent submission. A
// tenant-wide key would leak the first session's submission/seq to the second
// (M3).
func (s *Store) Submit(ctx context.Context, tenantID uuid.UUID, requestID string, sessionID uuid.UUID, submissionID uuid.UUID) (Submission, bool, error) {
	if s.sqlite != nil {
		return s.submitSQLite(ctx, tenantID, requestID, sessionID, submissionID)
	}
	tag, err := s.execRetry(ctx,
		`INSERT INTO submissions (tenant_id, request_id, session_id, submission_id, status)
		 VALUES ($1, $2, $3, $4, 'pending')
		 ON CONFLICT (tenant_id, session_id, request_id) DO NOTHING`,
		tenantID, requestID, sessionID, submissionID)
	if err != nil {
		return Submission{}, false, fmt.Errorf("store: submit: %w", err)
	}
	created := tag.RowsAffected() == 1
	var out Submission
	var seq *int64
	err = s.pool.QueryRow(ctx,
		`SELECT submission_id, seq, status FROM submissions
		 WHERE tenant_id = $1 AND session_id = $2 AND request_id = $3`,
		tenantID, sessionID, requestID).Scan(&out.ID, &seq, &out.Status)
	if err != nil {
		return Submission{}, created, fmt.Errorf("store: read submission: %w", err)
	}
	out.Seq = seq
	return out, created, nil
}

// SetSubmissionStatus updates the submission state and the sequence at which it
// became visible. The session is part of the key: a requestId reused by another
// session has its own row.
func (s *Store) SetSubmissionStatus(ctx context.Context, tenantID, sessionID uuid.UUID, requestID, status string, seq int64) error {
	if s.sqlite != nil {
		return s.setSubmissionStatusSQLite(ctx, tenantID, sessionID, requestID, status, seq)
	}
	_, err := s.execRetry(ctx,
		`UPDATE submissions SET status = $4, seq = $5
		 WHERE tenant_id = $1 AND session_id = $2 AND request_id = $3`,
		tenantID, sessionID, requestID, status, seq)
	if err != nil {
		return fmt.Errorf("store: set submission status: %w", err)
	}
	return nil
}
