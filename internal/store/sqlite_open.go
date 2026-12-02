//go:build sqlite

package store

// This file is compiled only with -tags sqlite. The tag exists because
// modernc.org/sqlite adds roughly 4.6 MiB to a binary, which would exceed the
// repository's 4 MiB binary-size gate on the PostgreSQL artifact. The default
// build keeps that artifact unchanged and returns ErrBackendUnsupported when
// SQLite is selected (sqlite_disabled.go); the lite artifact (Phase 2) is built
// with -tags sqlite.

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
	return &Store{
		pool:           failClosedDB{backend: BackendSQLite, caps: control.Capabilities()},
		backend:        BackendSQLite,
		sqlite:         backend,
		identity:       backend,
		acquireTimeout: cfg.AcquireTimeout,
	}, nil
}
