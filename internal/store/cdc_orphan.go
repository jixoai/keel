package store

// Open-time cleanup of orphaned cdc watches.
//
// cdc.Watch installs triggers on a tenant file's events table that append a
// _liustack_queue row on every append; the queue's retention cleanup only runs
// inside queue.Follow, and the graceful path (last subscriber cancel or
// Store.Close) calls cdc.Unwatch. A process that dies by SIGKILL cannot call
// Unwatch, so its triggers and queued rows stay in the tenant file. A restarted
// process holds no cdc watches at Open time, so any watch it finds in an
// existing tenant file belongs to a dead process and must be removed: otherwise
// a tenant with no live SSE subscriber keeps growing _liustack_queue forever.
//
// A live watcher in ANOTHER process must not be removed: every live watcher
// holds a shared flock on <tenant-file>.cdc.lock for its lifetime (released by
// the kernel on SIGKILL). Cleanup takes an exclusive non-blocking flock; it
// only proceeds when no live watcher in any process holds the file.

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/liustack/sqlite/cdc"
)

// tenantCDCLockPath is the sidecar lock file for a tenant database.
func tenantCDCLockPath(tenantFile string) string { return tenantFile + ".cdc.lock" }

// cleanupOrphanedTenantCDCWatches scans the tenant directory at Store.Open and
// removes cdc watches whose owning process is gone. Best-effort: a missing or
// unreadable file is logged and skipped rather than failing the store open.
func cleanupOrphanedTenantCDCWatches(ctx context.Context, tenantDir string) {
	entries, err := os.ReadDir(tenantDir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			slog.Default().Debug("cdc orphan cleanup: read tenant dir", "dir", tenantDir, "err", err)
		}
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".db") {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.Size() == 0 {
			continue
		}
		cleanupOrphanedTenantCDCWatch(ctx, filepath.Join(tenantDir, entry.Name()))
	}
}

// cleanupOrphanedTenantCDCWatch removes the cdc watches of one tenant file if
// no live watcher holds its shared lock.
func cleanupOrphanedTenantCDCWatch(ctx context.Context, tenantFile string) {
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// A tenant file that predates cdc (or never used the events watcher) has no
	// _liustack_cdc table. Check with an authorizer-free raw handle BEFORE
	// touching the lock file, so ordinary tenant files are not opened/mutated
	// at boot and no sidecar file is created for them.
	db, err := sql.Open("sqlite", tenantFile)
	if err != nil {
		return
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	var hasRecord int
	if err := db.QueryRowContext(probeCtx,
		`SELECT count(*) FROM main.sqlite_schema WHERE type = 'table' AND name = '_liustack_cdc'`).Scan(&hasRecord); err != nil || hasRecord == 0 {
		return
	}

	lock, ok, err := tryAcquireCDCTenantCleanupLock(tenantCDCLockPath(tenantFile))
	if err != nil {
		slog.Default().Debug("cdc orphan cleanup: lock tenant file", "file", tenantFile, "err", err)
		return
	}
	if !ok {
		// A live watcher (another process, or the same process) holds the
		// shared lock; its watch is not orphaned.
		return
	}
	defer lock.release()

	watches, err := cdc.List(probeCtx, db)
	if err != nil {
		slog.Default().Warn("cdc orphan cleanup: list watches", "file", tenantFile, "err", err)
		return
	}
	if len(watches) == 0 {
		return
	}
	removed := 0
	for _, watch := range watches {
		unwatchCtx, cancelUnwatch := context.WithTimeout(ctx, 10*time.Second)
		err := cdc.Unwatch(unwatchCtx, db, watch.Table)
		cancelUnwatch()
		if err != nil {
			slog.Default().Warn("cdc orphan cleanup: unwatch failed",
				"file", tenantFile, "table", watch.Table, "err", err)
			continue
		}
		removed++
	}
	if removed > 0 {
		slog.Default().Info("cdc orphan cleanup: removed orphaned watches from a previous process",
			"file", filepath.Base(tenantFile), "watches", removed)
	}
}
