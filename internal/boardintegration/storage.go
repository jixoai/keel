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
	"fmt"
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
)

// ErrUnsupported is the board storage contract's typed refusal. It is
// re-exported so a caller of New can test errors.Is without importing the
// board storage package for this one sentinel.
var ErrUnsupported = storage.ErrUnsupported

// Backend names the board storage dialect. An empty value means postgres,
// which is also what a deployment with a DSN gets when it does not select one.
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
	backend    Backend
	profile    Profile
	closeOnce  sync.Once
}

// Close releases every opened store in reverse dependency order. It is safe on
// a nil receiver, on a partially assembled value and on repeated calls.
func (s *boardStorage) Close() {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() {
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
	backend           Backend
	profile           Profile
	dsn               string
	schema            string
	sqlitePath        string
	sqliteBusyTimeout time.Duration
	syncConfig        boardsyncstore.Config
}

// resolveStorageOptions validates the explicit selection. PostgreSQL is the
// default only when a DSN is present: Backend empty with a DSN selects it;
// Backend empty without one keeps the historical "a board PostgreSQL DSN is
// required" error. SQLite requires its own path, refuses a PostgreSQL DSN or
// schema instead of ignoring them, and defaults to the cluster profile so an
// unadorned SQLite request fails closed rather than silently becoming
// single-process.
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
	if selection.backend == "" {
		selection.backend = BackendPostgres
	}
	switch selection.backend {
	case BackendPostgres, BackendSQLite:
	default:
		return storageSelection{}, fmt.Errorf("boardintegration: unknown board storage backend %q (want postgres or sqlite)", opts.Backend)
	}
	if selection.profile == "" {
		selection.profile = ProfileCluster
	}
	switch selection.profile {
	case ProfileCluster, ProfileSingle:
	default:
		return storageSelection{}, fmt.Errorf("boardintegration: unknown board storage profile %q (want cluster or single)", opts.Profile)
	}
	switch selection.backend {
	case BackendPostgres:
		if selection.dsn == "" {
			return storageSelection{}, fmt.Errorf("boardintegration: a board PostgreSQL DSN is required")
		}
		if selection.sqlitePath != "" {
			return storageSelection{}, fmt.Errorf("boardintegration: SQLitePath is set but the board backend is postgres")
		}
		if selection.sqliteBusyTimeout != 0 {
			return storageSelection{}, fmt.Errorf("boardintegration: SQLiteBusyTimeout is set but the board backend is postgres")
		}
	case BackendSQLite:
		if selection.sqliteBusyTimeout < 0 {
			return storageSelection{}, fmt.Errorf("boardintegration: SQLiteBusyTimeout must not be negative")
		}
		if selection.dsn != "" {
			return storageSelection{}, fmt.Errorf("boardintegration: a PostgreSQL DSN is set but the board backend is sqlite; use SQLitePath")
		}
		if selection.schema != "" {
			return storageSelection{}, fmt.Errorf("boardintegration: Schema is PostgreSQL-only and is refused for the sqlite backend")
		}
		if selection.sqlitePath == "" {
			return storageSelection{}, fmt.Errorf("boardintegration: a board SQLite file path is required")
		}
	}
	return selection, nil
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
			return fmt.Errorf("boardintegration: sqlite board storage is not compiled into this build (build with -tags %s): %w", sqliteBuildTag, storage.ErrUnsupported)
		}
		declared = capabilities
	default:
		return fmt.Errorf("boardintegration: unexpected board storage backend %q", selection.backend)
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
	opened := &boardStorage{log: logStore, sync: syncStore, audit: auditStore, backend: selection.backend, profile: selection.profile}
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
