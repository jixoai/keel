package boardintegration

// Board storage assembly (change keel-storage-dialects, Phase 1).
//
// Keel's board mount owns the process wiring, not the dialect. The board module
// declares the domain interfaces and the capability contract; a dialect
// adapter (pgadapter or sqliteadapter) implements them and owns its schema.
// This file selects one adapter explicitly, refuses an unsupported assembly
// before opening or migrating anything, and exposes only the narrow interfaces
// the rest of boardintegration uses.
//
// SQLite is a board-only backend in this change. Keel's own identity store
// remains PostgreSQL; the board SQLite file is opened by the board adapter, not
// by keel's pgx path, and the board adapter never shares keel's pool.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	boardaudit "github.com/jixoai/keel-board/audit"
	boardautomation "github.com/jixoai/keel-board/automation"
	"github.com/jixoai/keel-board/pgadapter"
	pglogstore "github.com/jixoai/keel-board/pgadapter/logstore"
	"github.com/jixoai/keel-board/storage"
	boardstore "github.com/jixoai/keel-board/store"
	boardsyncstore "github.com/jixoai/keel-board/syncstore"

	"github.com/jixoai/keel/internal/boardconfigstore"
	"github.com/jixoai/keel/internal/pluginstorage"
)

// ErrUnsupported is the board storage contract's typed refusal. It is
// re-exported so a caller of New can test errors.Is without importing the
// board storage package for this one sentinel.
var ErrUnsupported = storage.ErrUnsupported

// ErrNotConfigured means the board mount received no storage configuration at
// all. A host treats it as a disabled board; New never guesses PostgreSQL. An
// empty backend with a recognizable DSN is inferred from the scheme instead.
var ErrNotConfigured = errors.New("boardintegration: no board storage backend is configured")

// ErrInvalidStorageConfig marks an unusable backend/scheme/profile/setting
// combination. It is returned before any adapter opens.
var ErrInvalidStorageConfig = errors.New("boardintegration: invalid board storage configuration")

// ErrMixedStorageSources marks a selection that names two backends or two
// sources at once (a PostgreSQL DSN plus a SQLite path, or a backend that
// contradicts its DSN).
var ErrMixedStorageSources = errors.New("boardintegration: mixed board storage sources")

// ErrSQLiteNotCompiled marks a build that selected SQLite without linking the
// adapter. It is a packaging refusal, not a capability claim.
var ErrSQLiteNotCompiled = errors.New("boardintegration: sqlite board storage is not compiled into this build")

func invalidStorageConfig(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidStorageConfig, fmt.Sprintf(format, args...))
}

func mixedStorageSources(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrMixedStorageSources, fmt.Sprintf(format, args...))
}

// Backend names the board storage dialect. Empty is only valid as an input:
// resolveStorageOptions infers it from DSN/Path, or returns ErrNotConfigured.
type Backend string

const (
	BackendPostgres Backend = "postgres"
	BackendSQLite   Backend = "sqlite"
)

// Profile names the process topology the board storage must support. cluster
// (the default) is multi-process and requires cross-process leases; single is
// exactly one process and does not. A backend that declares no cross-process
// leases is refused under cluster before its file is created.
type Profile string

const (
	ProfileCluster Profile = "cluster"
	ProfileSingle  Profile = "single"
)

// LogStorage is the board log storage contract the mount depends on: the
// board's append log plus the reads keel's owner reconciler uses. Both
// pgadapter/logstore and sqliteadapter/logstore satisfy it.
type LogStorage interface {
	boardstore.EventStore
	boardstore.HistoryStore
	boardstore.TenantStore
	Close()
	storage.Reporter
}

// SyncStorage is the board sync store contract. Both pgadapter.SyncStore and
// sqliteadapter.SyncStore satisfy it; the mount never names either concrete
// type.
type SyncStorage interface {
	boardsyncstore.Store
	Close()
	storage.Reporter
}

// AuditStorage is the board operational audit contract.
type AuditStorage interface {
	boardaudit.Store
	Close()
	storage.Reporter
}

// AutomationStorage is the board watcher/schedule contract.
type AutomationStorage interface {
	boardautomation.Store
	Close()
	storage.Reporter
}

// boardStorage is one opened board backend: the four domain stores selected
// from the same explicit configuration. Automation is nil when the deployment
// disables it.
type boardStorage struct {
	log        LogStorage
	sync       SyncStorage
	audit      AuditStorage
	automation AutomationStorage
	// config is the board namespace adapter; provider owns the namespace when
	// the mount opened it (nil when a caller injected BoardNamespace).
	config    *boardconfigstore.Store
	provider  pluginstorage.Provider
	closeOnce sync.Once
}

// Close releases every opened store in reverse dependency order. It is safe on
// a nil receiver, on a partially assembled value and on repeated calls.
func (s *boardStorage) Close() {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() {
		if s.provider != nil {
			_ = s.provider.Close()
		}
		if s.automation != nil {
			s.automation.Close()
		}
		if s.audit != nil {
			s.audit.Close()
		}
		if s.sync != nil {
			s.sync.Close()
		}
		if s.log != nil {
			s.log.Close()
		}
	})
}

// storageSelection is the resolved, validated backend choice. It carries no
// defaulting after resolveStorageOptions.
type storageSelection struct {
	backend              Backend
	profile              Profile
	dsn                  string
	schema               string
	sqlitePath           string
	sqlitePathFromScheme bool
	sqliteBusyTimeout    time.Duration
	syncConfig           boardsyncstore.Config
}

// resolveStorageOptions resolves and validates exactly one backend. An empty
// Backend is never defaulted to PostgreSQL: it is inferred only from a
// recognized DSN scheme or SQLite path. No storage configuration at all is
// ErrNotConfigured, which the host keeps as a disabled board.
func resolveStorageOptions(opts Options) (storageSelection, error) {
	selection := storageSelection{
		backend:           Backend(strings.ToLower(strings.TrimSpace(string(opts.Backend)))),
		profile:           Profile(strings.ToLower(strings.TrimSpace(string(opts.Profile)))),
		dsn:               strings.TrimSpace(opts.DSN),
		schema:            strings.TrimSpace(opts.Schema),
		sqlitePath:        strings.TrimSpace(opts.SQLitePath),
		sqliteBusyTimeout: opts.SQLiteBusyTimeout,
		syncConfig:        opts.SyncStoreConfig,
	}
	if selection.profile == "" {
		selection.profile = ProfileCluster
	}
	switch selection.profile {
	case ProfileCluster, ProfileSingle:
	default:
		return storageSelection{}, invalidStorageConfig("unknown board storage profile %q (want cluster or single)", opts.Profile)
	}
	if selection.backend == "" {
		if err := inferStorageBackend(&selection); err != nil {
			return storageSelection{}, err
		}
	}
	switch selection.backend {
	case BackendPostgres:
		if selection.dsn == "" {
			return storageSelection{}, invalidStorageConfig("a board PostgreSQL DSN is required")
		}
		if !isPostgresDSN(selection.dsn) {
			if isSQLiteDSN(selection.dsn) || looksLikeSQLitePath(selection.dsn) {
				return storageSelection{}, mixedStorageSources("backend postgres contradicts the configured SQLite DSN")
			}
			return storageSelection{}, invalidStorageConfig("backend postgres requires a postgres://, postgresql:// or libpq keyword DSN")
		}
		if selection.sqlitePath != "" {
			return storageSelection{}, mixedStorageSources("SQLitePath is set but the board backend is postgres")
		}
		if selection.sqliteBusyTimeout != 0 {
			return storageSelection{}, invalidStorageConfig("SQLiteBusyTimeout is set but the board backend is postgres")
		}
	case BackendSQLite:
		if err := validateSQLiteBusyTimeout(selection.sqliteBusyTimeout); err != nil {
			return storageSelection{}, err
		}
		if selection.sqlitePath != "" && !selection.sqlitePathFromScheme {
			if err := validateSQLitePathField(selection.sqlitePath); err != nil {
				return storageSelection{}, err
			}
		}
		if selection.dsn != "" {
			if selection.sqlitePath != "" {
				return storageSelection{}, mixedStorageSources("both a SQLite DSN and SQLitePath are set")
			}
			fromScheme := isSQLiteDSN(selection.dsn)
			path, ok, err := sqlitePathFromDSN(selection.dsn)
			if err != nil {
				return storageSelection{}, err
			}
			if !ok {
				if isPostgresDSN(selection.dsn) {
					return storageSelection{}, mixedStorageSources("backend sqlite refuses a PostgreSQL DSN; use SQLitePath or sqlite:/file:")
				}
				return storageSelection{}, invalidStorageConfig("backend sqlite requires a SQLite path or sqlite:/file: DSN")
			}
			selection.sqlitePath = path
			selection.sqlitePathFromScheme = fromScheme
			selection.dsn = ""
		}
		if selection.schema != "" {
			return storageSelection{}, invalidStorageConfig("Schema is PostgreSQL-only and is refused for the sqlite backend")
		}
		if selection.sqlitePath == "" {
			return storageSelection{}, invalidStorageConfig("a board SQLite file path is required")
		}
		if err := validateSQLitePathTarget(selection.sqlitePath); err != nil {
			return storageSelection{}, err
		}
	default:
		return storageSelection{}, invalidStorageConfig("unknown board storage backend %q (want postgres or sqlite)", opts.Backend)
	}
	return selection, nil
}

// inferStorageBackend resolves an empty Backend from the configured source. It
// accepts a postgres:// or postgresql:// DSN as PostgreSQL, sqlite:/file:
// DSNs or a path-like value as SQLite, and refuses anything else. With no
// source it returns ErrNotConfigured rather than guessing PostgreSQL.
func inferStorageBackend(selection *storageSelection) error {
	if selection.dsn != "" && selection.sqlitePath != "" {
		return mixedStorageSources("both a DSN and SQLitePath are set; set Backend to postgres or sqlite and keep one source")
	}
	if selection.dsn != "" {
		switch {
		case isPostgresDSN(selection.dsn):
			selection.backend = BackendPostgres
			return nil
		case isSQLiteDSN(selection.dsn):
			path, ok, err := sqlitePathFromDSN(selection.dsn)
			if err != nil {
				return err
			}
			if !ok {
				return invalidStorageConfig("cannot infer the board storage backend from the configured DSN")
			}
			selection.backend = BackendSQLite
			selection.sqlitePath = path
			selection.sqlitePathFromScheme = true
			selection.dsn = ""
			return nil
		case looksLikeSQLitePath(selection.dsn):
			selection.backend = BackendSQLite
			selection.sqlitePath = selection.dsn
			selection.dsn = ""
			return nil
		case looksLikePlainPath(selection.dsn):
			return invalidStorageConfig("a plain SQLite path must not contain %s; use sqlite:/path or a path-safe name", plainPathProblem(selection.dsn))
		default:
			return invalidStorageConfig("cannot infer the board storage backend from the configured DSN; set Backend to postgres or sqlite")
		}
	}
	if selection.sqlitePath != "" {
		if err := validateSQLitePathField(selection.sqlitePath); err != nil {
			return err
		}
		selection.backend = BackendSQLite
		return nil
	}
	if selection.schema != "" {
		return invalidStorageConfig("Schema is PostgreSQL-only and needs a postgres backend/DSN")
	}
	if selection.sqliteBusyTimeout != 0 {
		return invalidStorageConfig("SQLiteBusyTimeout is set but no board storage backend is configured")
	}
	return ErrNotConfigured
}

func isPostgresDSN(value string) bool {
	lower := strings.ToLower(strings.TrimSpace(value))
	if strings.HasPrefix(lower, "postgres://") || strings.HasPrefix(lower, "postgresql://") {
		return true
	}
	return isLibpqKeywordDSN(value)
}

// isLibpqKeywordDSN recognizes a key=value connection string such as
// "host=/var/run/postgresql dbname=keel". The first key must look like an
// identifier and must not itself be path-like, which keeps "/tmp/a=b.db" on
// the SQLite-path side for a precise rejection.
func isLibpqKeywordDSN(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || strings.Contains(value, "://") {
		return false
	}
	index := strings.IndexByte(value, '=')
	if index <= 0 {
		return false
	}
	key := strings.TrimSpace(value[:index])
	if key == "" || strings.ContainsAny(key, `/\`) {
		return false
	}
	for i, r := range key {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '_':
		case r >= '0' && r <= '9', r == '-':
			if i == 0 {
				return false
			}
		default:
			return false
		}
	}
	_, known := libpqKeywords[strings.ToLower(key)]
	return known
}

// libpqKeywords is the keyword set libpq, pgx and pgxpool connection strings
// use. An arbitrary "a=b.db" is not a PostgreSQL DSN; treating it as one would
// hide a mistyped SQLite path.
var libpqKeywords = map[string]struct{}{
	"application_name": {}, "channel_binding": {}, "client_encoding": {},
	"connect_timeout": {}, "database": {}, "dbname": {},
	"default_query_exec_mode": {}, "fallback_application_name": {},
	"gssencmode": {}, "gsslib": {}, "host": {}, "hostaddr": {},
	"keepalives": {}, "keepalives_count": {}, "keepalives_idle": {},
	"keepalives_interval": {}, "krbspn": {}, "krbsrvname": {},
	"load_balance_hosts": {}, "description_cache_capacity": {},
	"max_protocol_version": {}, "min_protocol_version": {}, "oauth_issuer": {},
	"options": {}, "passfile": {}, "password": {},
	"pool_health_check_period": {}, "pool_max_conn_idle_time": {},
	"pool_max_conn_lifetime": {}, "pool_max_conn_lifetime_jitter": {},
	"pool_max_conns": {}, "pool_min_conns": {}, "pool_min_idle_conns": {},
	"pool_ping_timeout": {}, "port": {}, "replication": {},
	"require_auth": {}, "requirepeer": {}, "requiressl": {}, "service": {},
	"servicefile": {}, "statement_cache_capacity": {},
	"ssl_max_protocol_version": {}, "ssl_min_protocol_version": {},
	"sslcert": {}, "sslcertmode": {}, "sslcompression": {}, "sslcrl": {},
	"sslcrldir": {}, "sslkey": {}, "sslmode": {}, "sslnegotiation": {},
	"sslpassword": {}, "sslrootcert": {}, "sslsni": {},
	"target_session_attrs": {}, "tcp_user_timeout": {}, "user": {},
}

func isSQLiteDSN(value string) bool {
	lower := strings.ToLower(strings.TrimSpace(value))
	return strings.HasPrefix(lower, "sqlite:") || strings.HasPrefix(lower, "file:")
}

// sqlitePathFromDSN normalizes a sqlite:/file:/plain-path DSN. The board
// adapter owns WAL, busy timeout, foreign keys and file permissions, so URL
// forms and query parameters are refused here exactly as the adapter does. A
// plain path with whitespace or "=" is ambiguous with a libpq keyword DSN and
// is rejected; use the sqlite: scheme for such a filename.
func sqlitePathFromDSN(value string) (string, bool, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", false, nil
	}
	if isSQLiteDSN(value) {
		if strings.Contains(value, "://") {
			return "", false, invalidStorageConfig("a SQLite DSN uses sqlite:/path or file:/path, not a :// URL")
		}
		if strings.ContainsAny(value, "#?") {
			return "", false, invalidStorageConfig("a SQLite DSN must not carry a fragment or query parameters")
		}
		lower := strings.ToLower(value)
		switch {
		case strings.HasPrefix(lower, "sqlite:"):
			value = value[len("sqlite:"):]
		case strings.HasPrefix(lower, "file:"):
			value = value[len("file:"):]
		}
		value = strings.TrimSpace(value)
		if value == "" {
			return "", false, invalidStorageConfig("a SQLite DSN needs a file path")
		}
		return value, true, nil
	}
	if isPostgresDSN(value) {
		return "", false, nil
	}
	if looksLikePlainPath(value) {
		if problem := plainPathProblem(value); problem != "" {
			return "", false, invalidStorageConfig("a plain SQLite path must not contain %s; use sqlite:/path or a path-safe name", problem)
		}
		return value, true, nil
	}
	return "", false, nil
}

// looksLikePlainPath is the loose test for a path-shaped value. It is used to
// reject a path with ambiguous characters instead of silently treating it as a
// keyword DSN or an unknown scheme.
func looksLikePlainPath(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || strings.Contains(value, "://") {
		return false
	}
	if filepath.IsAbs(value) || strings.HasPrefix(value, ".") || strings.HasPrefix(value, "~") ||
		strings.ContainsAny(value, `/\`) {
		return true
	}
	if len(value) >= 2 && value[1] == ':' && ((value[0] >= 'a' && value[0] <= 'z') || (value[0] >= 'A' && value[0] <= 'Z')) {
		return true
	}
	switch strings.ToLower(filepath.Ext(value)) {
	case ".db", ".sqlite", ".sqlite3", ".db3":
		return true
	default:
		return false
	}
}

// looksLikeSQLitePath accepts a path-like value without a scheme and without
// characters that make it ambiguous with a libpq keyword DSN or a URL.
func looksLikeSQLitePath(value string) bool {
	return looksLikePlainPath(value) && plainPathProblem(value) == ""
}

// validateSQLitePathTarget rejects NUL, empty, trailing-separator, :memory:
// and existing directory targets regardless of whether the path came from a
// field or a sqlite: DSN. A trailing slash would otherwise be cleaned by the
// adapter into a regular file unexpectedly; :memory: is not a durable board
// store. The adapter still owns file permissions, WAL and identity.
func validateSQLitePathTarget(value string) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return invalidStorageConfig("a board SQLite file path is required")
	}
	if strings.ContainsRune(value, 0) {
		return invalidStorageConfig("SQLitePath must not contain NUL")
	}
	if strings.HasSuffix(trimmed, "/") || (filepath.Separator == '\\' && strings.HasSuffix(trimmed, `\`)) {
		return invalidStorageConfig("SQLitePath must not end with a directory separator")
	}
	if trimmed == ":memory:" {
		return invalidStorageConfig("SQLitePath must name a durable file, not :memory:")
	}
	if info, err := os.Stat(trimmed); err == nil && info.IsDir() {
		return invalidStorageConfig("SQLitePath must name a file, not a directory")
	}
	return nil
}

// validateSQLitePathField rejects characters that make a plain SQLitePath
// ambiguous with a libpq keyword DSN or a URL. The sqlite:/file: DSN forms are
// validated separately and remain the escape hatch for host-specific names.
func validateSQLitePathField(value string) error {
	if strings.Contains(value, "://") {
		return invalidStorageConfig("SQLitePath must be a filesystem path, not a URL")
	}
	if problem := plainPathProblem(value); problem != "" {
		return invalidStorageConfig("SQLitePath must not contain %s; use a path-safe name or a sqlite:/file: DSN", problem)
	}
	return nil
}

func plainPathProblem(value string) string {
	switch {
	case strings.ContainsRune(value, 0):
		return "NUL"
	case strings.ContainsAny(value, " \t\r\n"):
		return "whitespace"
	case strings.ContainsAny(value, "=?#"):
		return "'=', '?' or '#'"
	default:
		return ""
	}
}

// validateSQLiteBusyTimeout refuses a negative timeout and the sub-millisecond
// window the adapter would silently round to zero/default. SQLite's
// busy_timeout is milliseconds, so a positive value below 1ms has no
// representable profile and must fail instead of widening.
func validateSQLiteBusyTimeout(value time.Duration) error {
	if value < 0 {
		return invalidStorageConfig("SQLiteBusyTimeout must not be negative")
	}
	if value > 0 && (value < time.Millisecond || value%time.Millisecond != 0) {
		return invalidStorageConfig("SQLiteBusyTimeout must be a whole number of milliseconds and at least 1ms (SQLite busy_timeout is milliseconds)")
	}
	return nil
}

// openBoardNamespace opens the board-owned configuration namespace. The board
// namespace lives beside the board database (the board's PostgreSQL schema when
// one is configured, the board's SQLite file), but it is opened through the
// storage plugin: the core catalog does not carry board_tenant_* rows, and the
// core store handle is never used for them.
//
// A caller may inject a namespace (test seam or a process that already opened
// the board namespace); the mount then does not own/close it.
func openBoardNamespace(ctx context.Context, opts Options, selection storageSelection) (*boardconfigstore.Store, pluginstorage.Provider, error) {
	if opts.BoardNamespace != nil {
		entries, err := boardconfigstore.New(opts.BoardNamespace)
		if err != nil {
			return nil, nil, err
		}
		return entries, nil, nil
	}
	defs := []pluginstorage.Definition{boardconfigstore.Definition()}
	var (
		provider pluginstorage.Provider
		err      error
	)
	switch selection.backend {
	case BackendPostgres:
		if selection.schema == "" {
			// The board configuration rows live in the board's own schema so the
			// host catalog does not carry them and a board backup includes them.
			// The board adapter can still use the default schema on its own, but
			// this namespace needs an explicit schema to share.
			return nil, nil, invalidStorageConfig("modules.board.schema is required for PostgreSQL board storage: board_tenant_* rows must live in the board's schema, not the default host schema")
		}
		provider, err = pluginstorage.NewPostgres(pluginstorage.PostgresConfig{
			DSN:        selection.dsn,
			DisableRLS: opts.DisableBoardConfigRLS,
			Schemas: map[pluginstorage.NamespaceName]string{
				pluginstorage.NamespaceBoard: selection.schema,
			},
		}, defs)
	case BackendSQLite:
		provider, err = pluginstorage.NewSQLite(pluginstorage.SQLiteConfig{
			Paths: map[pluginstorage.NamespaceName]string{
				pluginstorage.NamespaceBoard: selection.sqlitePath,
			},
			BusyTimeout: selection.sqliteBusyTimeout,
			// The board adapter owns this file with synchronous=FULL; keep the
			// configuration rows on the same durability profile.
			Synchronous: "FULL",
		}, defs)
	default:
		return nil, nil, fmt.Errorf("boardintegration: unexpected board storage backend %q", selection.backend)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("boardintegration: open board namespace: %w", err)
	}
	ns, err := provider.Open(ctx, pluginstorage.NamespaceBoard)
	if err != nil {
		_ = provider.Close()
		return nil, nil, fmt.Errorf("boardintegration: open board namespace: %w", err)
	}
	entries, err := boardconfigstore.New(ns)
	if err != nil {
		_ = provider.Close()
		return nil, nil, err
	}
	return entries, provider, nil
}

// preflightStorage checks the selected profile against the adapter's declared
// capabilities before any adapter is opened or migrated. This is what makes a
// cluster/SQLite refusal happen before the database file exists.
func preflightStorage(selection storageSelection) error {
	var declared storage.Capabilities
	switch selection.backend {
	case BackendPostgres:
		declared = pgadapter.DeclaredCapabilities()
	case BackendSQLite:
		capabilities, compiled := sqliteDeclaredCapabilities()
		if !compiled {
			return fmt.Errorf("%w (build with -tags %s)", ErrSQLiteNotCompiled, sqliteBuildTag)
		}
		declared = capabilities
	default:
		if selection.backend == "" {
			return ErrNotConfigured
		}
		return invalidStorageConfig("unexpected board storage backend %q", selection.backend)
	}
	if err := requireCapabilities(declared, selection.profile); err != nil {
		return fmt.Errorf("boardintegration: board storage backend %s does not satisfy the %s profile: %w", selection.backend, selection.profile, err)
	}
	return nil
}

// requireCapabilities is the assembly contract: every durable profile needs
// durable rows and adapter-owned migrations; cluster additionally needs
// cross-process leases. It returns the board storage contract's typed
// ErrUnsupported (wrapped) when a capability is absent.
func requireCapabilities(capabilities storage.Capabilities, profile Profile) error {
	required := []storage.Capability{storage.Durable, storage.Migrations}
	if profile == ProfileCluster {
		required = append(required, storage.CrossProcessLeases)
	}
	for _, capability := range required {
		if err := capabilities.Require(capability); err != nil {
			return err
		}
	}
	return nil
}

// openBoardStorage opens the selected backend. PostgreSQL keeps the historical
// path exactly: the optional schema, the board's own migrations, and the
// dedicated DSN. SQLite is opened by its adapter (build-tag selected) and never
// through keel's pgx pool.
func openBoardStorage(ctx context.Context, opts Options, selection storageSelection) (*boardStorage, error) {
	switch selection.backend {
	case BackendPostgres:
		return openPostgresBoardStorage(ctx, opts, selection)
	case BackendSQLite:
		return openSQLiteBoardStorage(ctx, opts, selection)
	default:
		return nil, fmt.Errorf("boardintegration: unexpected board storage backend %q", selection.backend)
	}
}

func openPostgresBoardStorage(ctx context.Context, opts Options, selection storageSelection) (*boardStorage, error) {
	if selection.schema != "" {
		if err := ensureSchema(ctx, selection.dsn, selection.schema); err != nil {
			return nil, openError("create board schema", err, selection.dsn)
		}
	}
	logStore, err := pglogstore.OpenLog(ctx, pglogstore.LogOptions{DSN: selection.dsn, SearchPath: selection.schema})
	if err != nil {
		return nil, openError("open board store", err, selection.dsn)
	}
	if err := verifyStorageCapabilities(logStore, selection.profile); err != nil {
		logStore.Close()
		return nil, err
	}
	syncStore, err := pgadapter.OpenSync(ctx, pgadapter.SyncOptions{
		DSN: selection.dsn, SearchPath: selection.schema, Config: opts.SyncStoreConfig,
	})
	if err != nil {
		logStore.Close()
		return nil, openError("open sync store", err, selection.dsn)
	}
	if err := verifyStorageCapabilities(syncStore, selection.profile); err != nil {
		syncStore.Close()
		logStore.Close()
		return nil, err
	}
	auditStore, err := pgadapter.OpenAudit(ctx, pgadapter.AuditOptions{DSN: selection.dsn, SearchPath: selection.schema})
	if err != nil {
		syncStore.Close()
		logStore.Close()
		return nil, openError("open board audit", err, selection.dsn)
	}
	if err := verifyStorageCapabilities(auditStore, selection.profile); err != nil {
		auditStore.Close()
		syncStore.Close()
		logStore.Close()
		return nil, err
	}
	opened := &boardStorage{log: logStore, sync: syncStore, audit: auditStore}
	if opts.DisableAutomation {
		return opened, nil
	}
	automationStore, err := pgadapter.OpenAutomation(ctx, pgadapter.AutomationOptions{DSN: selection.dsn, SearchPath: selection.schema})
	if err != nil {
		opened.Close()
		return nil, openError("open automation store", err, selection.dsn)
	}
	if err := verifyStorageCapabilities(automationStore, selection.profile); err != nil {
		automationStore.Close()
		opened.Close()
		return nil, err
	}
	opened.automation = automationStore
	return opened, nil
}

// verifyStorageCapabilities checks the opened adapter, not only its static
// declaration: a backend that lies about its file mode or lease semantics is
// refused after open instead of serving weaker than the profile requires.
func verifyStorageCapabilities(adapter storage.Reporter, profile Profile) error {
	if err := requireCapabilities(adapter.Capabilities(), profile); err != nil {
		return fmt.Errorf("boardintegration: the opened board adapter does not satisfy the %s profile: %w", profile, err)
	}
	return nil
}
