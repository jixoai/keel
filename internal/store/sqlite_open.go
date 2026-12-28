package store

// SQLite is the always-compiled standard storage: github.com/liustack/sqlite is
// linked into every build, so no tag selects this file.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jixoai/keel/internal/store/sqliteadapter"
)

// openSQLite opens the control database and the tenant-file router. Only the
// control file is opened at boot; a tenant file opens on first use and is kept
// in the bounded LRU (sqlite_tenant_pool.go). This is the multi-file layout the
// owner requires: control (tenants/auth/catalog) + one file per tenant/cell,
// with all of a tenant's session/event/checkpoint/task rows in that one file so
// transactions stay atomic.
func openSQLite(ctx context.Context, cfg Config) (*Store, error) {
	controlPath, err := sqlitePathFromDSN(cfg.DSN)
	if err != nil {
		return nil, err
	}
	tenantDir := cfg.SQLiteTenantDir
	if tenantDir == "" {
		// Control-specific: two control databases in one directory must not
		// share tenant files. "<control>.tenants" is unique per control file.
		tenantDir = controlPath + ".tenants"
	}
	tenantDir, err = filepath.Abs(tenantDir)
	if err != nil {
		return nil, fmt.Errorf("store: resolve SQLite tenant directory: %w", err)
	}
	if err := os.MkdirAll(tenantDir, 0o700); err != nil {
		return nil, fmt.Errorf("store: create SQLite tenant directory: %w", err)
	}

	adapterCfg := sqliteadapter.Config{
		BusyTimeout:           cfg.SQLiteBusyTimeout,
		Synchronous:           cfg.SQLiteSynchronous,
		WALLimit:              cfg.SQLiteWALLimit,
		FailClosedOnSyncError: cfg.SQLiteFailClosedOnSyncError,
		Observer:              cfg.SQLiteObserver,
	}
	tenantCfg := adapterCfg
	tenantCfg.MaxOpenConns = cfg.SQLiteTenantConns
	control, err := sqliteadapter.Open(ctx, sqliteadapter.Config{
		Path:                  controlPath,
		Schema:                sqliteadapter.ControlSchema,
		BusyTimeout:           adapterCfg.BusyTimeout,
		Synchronous:           adapterCfg.Synchronous,
		WALLimit:              adapterCfg.WALLimit,
		FailClosedOnSyncError: adapterCfg.FailClosedOnSyncError,
		Observer:              adapterCfg.Observer,
	})
	if err != nil {
		return nil, fmt.Errorf("store: open sqlite control database: %w", err)
	}
	controlWriter := newControlWriteCoordinator()
	tenants := newTenantDBPool(control, tenantDir, tenantCfg,
		cfg.SQLiteMaxOpenTenants, cfg.SQLiteTenantIdleTimeout, controlWriter)
	backend := &sqliteBackend{
		control:       control,
		tenants:       tenants,
		writer:        newTenantWriteCoordinator(),
		controlWriter: controlWriter,
		oauthLocks:    &keyedLockSet{},
	}
	// A previous process killed while a cdc watch was installed left triggers
	// and queue rows in its tenant files. This process holds no cdc watches at
	// open time, so any watch found now (and not held by a live process's
	// shared lock) is an orphan that would grow _liustack_queue unbounded.
	cleanupOrphanedTenantCDCWatches(ctx, tenantDir)
	return &Store{
		pool:           failClosedDB{backend: BackendSQLite, caps: control.Capabilities()},
		backend:        BackendSQLite,
		sqlite:         backend,
		identity:       backend,
		acquireTimeout: cfg.AcquireTimeout,
	}, nil
}
