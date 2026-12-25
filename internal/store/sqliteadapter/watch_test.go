package sqliteadapter

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// waitWatchClosed drains a watcher channel until it is closed, so a test can
// prove the probe goroutine exited (the channel is closed by its defer).
func waitWatchClosed(t *testing.T, wake <-chan struct{}, budget time.Duration) {
	t.Helper()
	deadline := time.NewTimer(budget)
	defer deadline.Stop()
	for {
		select {
		case _, ok := <-wake:
			if !ok {
				return
			}
		case <-deadline.C:
			t.Fatal("watcher channel was not closed")
		}
	}
}

// TestWatchDataVersionCrossConnection proves the probe sees a commit made by a
// different connection to the same file, and that stop closes the channel and
// unregisters the probe.
func TestWatchDataVersionCrossConnection(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "watch.db")
	db, err := Open(ctx, Config{Path: path, Schema: ControlSchema})
	if err != nil {
		t.Fatalf("open watcher db: %v", err)
	}
	defer db.Close()

	wake, stop, err := db.WatchDataVersion(ctx)
	if err != nil {
		t.Fatalf("watch: %v", err)
	}
	// The probe lives on its own one-connection pool: the main pool must stay
	// untouched while it runs.
	if inUse := db.Stats().InUse; inUse != 0 {
		t.Fatalf("main pool in use = %d, want 0 (the probe must not hold a main connection)", inUse)
	}
	if n := db.watchCount(); n != 1 {
		t.Fatalf("registered probes = %d, want 1", n)
	}

	// A second adapter handle is a different connection; its commit is exactly
	// the cross-connection change the probe must observe.
	other, err := Open(ctx, Config{Path: path, Schema: ControlSchema})
	if err != nil {
		t.Fatalf("open writer db: %v", err)
	}
	defer other.Close()
	if _, err := other.Exec(ctx, `CREATE TABLE watch_probe (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatalf("write from the second connection: %v", err)
	}

	select {
	case <-wake:
	case <-time.After(2 * time.Second):
		t.Fatal("watcher did not observe a commit from another connection")
	}

	stop()
	// stop is idempotent.
	stop()
	if n := db.watchCount(); n != 0 {
		t.Fatalf("registered probes after stop = %d, want 0", n)
	}
	waitWatchClosed(t, wake, 2*time.Second)
}

// TestWatchDataVersionStopsOnClose proves a probe is stopped by DB.Close: the
// probe pool is separate from the main pool, so without this the goroutine
// would outlive the handle.
func TestWatchDataVersionStopsOnClose(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, Config{Path: filepath.Join(t.TempDir(), "close.db"), Schema: ControlSchema})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	wake, _, err := db.WatchDataVersion(ctx)
	if err != nil {
		t.Fatalf("watch: %v", err)
	}
	db.Close()
	waitWatchClosed(t, wake, 2*time.Second)
}

// TestWatchDataVersionTenantAuthorizer proves the guarded tenant authorizer
// allows the read-only PRAGMA data_version probe (no policy change is needed).
func TestWatchDataVersionTenantAuthorizer(t *testing.T) {
	db := openTestDB(t)
	wake, stop, err := db.WatchDataVersion(context.Background())
	if err != nil {
		t.Fatalf("tenant-schema watch: %v", err)
	}
	stop()
	waitWatchClosed(t, wake, 2*time.Second)
}
