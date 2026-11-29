//go:build keel_board_sqlite

package boardintegration

// This build-tag variant links the board module's pure-Go SQLite adapter. The
// default keel binary stays PostgreSQL-only so the SQLite driver does not add
// ~5 MiB to every deployment (scripts/binary-size.sh); a SQLite-capable build
// opts in with `-tags keel_board_sqlite`.
//
// The adapter opens its own database/sql handles with WAL, synchronous=FULL,
// BEGIN IMMEDIATE and 0600 files. Keel's pgx pool is never passed to it.

import (
	"context"

	sqliteadapter "github.com/jixoai/keel-board/sqliteadapter"
	sqlitelogstore "github.com/jixoai/keel-board/sqliteadapter/logstore"
	"github.com/jixoai/keel-board/storage"
)

// sqliteBuildTag is the build tag that links this file. The default-build stub
// names it in its refusal so an operator has the exact fix.
const sqliteBuildTag = "keel_board_sqlite"

// sqliteDeclaredCapabilities is the board adapter's declaration, read without
// opening or creating a file. The preflight uses it to refuse a cluster
// assembly before the database file exists.
func sqliteDeclaredCapabilities() (storage.Capabilities, bool) {
	return sqliteadapter.DeclaredCapabilities(), true
}

// openSQLiteBoardStorage opens the board log, sync, audit (and automation)
// stores from one SQLite file. Every factory applies the adapter's migrations
// and connection policy; all four share the same file so board transactions
// stay in one database, as the board module's SQLite runbook requires.
func openSQLiteBoardStorage(ctx context.Context, opts Options, selection storageSelection) (*boardStorage, error) {
	logStore, err := sqlitelogstore.OpenLog(ctx, sqlitelogstore.LogOptions{
		Path: selection.sqlitePath, BusyTimeout: selection.sqliteBusyTimeout,
	})
	if err != nil {
		return nil, openError("open board store", err, selection.sqlitePath)
	}
	if err := verifyStorageCapabilities(logStore, selection.profile); err != nil {
		logStore.Close()
		return nil, err
	}
	syncStore, err := sqliteadapter.OpenSync(ctx, sqliteadapter.SyncOptions{
		Path: selection.sqlitePath, BusyTimeout: selection.sqliteBusyTimeout,
		Config: selection.syncConfig,
	})
	if err != nil {
		logStore.Close()
		return nil, openError("open sync store", err, selection.sqlitePath)
	}
	if err := verifyStorageCapabilities(syncStore, selection.profile); err != nil {
		syncStore.Close()
		logStore.Close()
		return nil, err
	}
	auditStore, err := sqliteadapter.OpenAudit(ctx, sqliteadapter.AuditOptions{
		Path: selection.sqlitePath, BusyTimeout: selection.sqliteBusyTimeout,
	})
	if err != nil {
		syncStore.Close()
		logStore.Close()
		return nil, openError("open board audit", err, selection.sqlitePath)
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
	automationStore, err := sqliteadapter.OpenAutomation(ctx, sqliteadapter.AutomationOptions{
		Path: selection.sqlitePath, BusyTimeout: selection.sqliteBusyTimeout,
	})
	if err != nil {
		opened.Close()
		return nil, openError("open automation store", err, selection.sqlitePath)
	}
	if err := verifyStorageCapabilities(automationStore, selection.profile); err != nil {
		automationStore.Close()
		opened.Close()
		return nil, err
	}
	opened.automation = automationStore
	return opened, nil
}
