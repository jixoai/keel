package store

// Crash-path cdc watch cleanup tests.
//
// A graceful shutdown (last subscriber cancels or Store.Close) calls
// cdc.Unwatch, so a clean process leaves no triggers behind. A SIGKILLed
// process cannot: cdc.Watch's triggers and _liustack_queue rows stay in the
// tenant file, and with no live subscriber the queue grows on every append
// forever (queue retention cleanup only runs inside Follow). A restarted
// process holds no watch at Store.Open time, so it must remove those orphaned
// watches. A live watcher in another process holds a shared flock for its
// lifetime; cleanup takes an exclusive lock and must leave a live process's
// watch alone.

import (
	"context"
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/liustack/sqlite/cdc"
)

func rawTenantFile(t *testing.T, controlPath string, tenant uuid.UUID) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", tenantFilePath(controlPath, tenant))
	if err != nil {
		t.Fatalf("open raw tenant file: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	return db
}

func sqliteScalar(t *testing.T, db *sql.DB, query string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(query).Scan(&n); err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	return n
}

func cdcTriggerCount(t *testing.T, db *sql.DB) int {
	return sqliteScalar(t, db, `SELECT count(*) FROM sqlite_master WHERE type='trigger' AND name LIKE '_liustack_cdc_%'`)
}

func queueRowCount(t *testing.T, db *sql.DB) int {
	return sqliteScalar(t, db, `SELECT count(*) FROM _liustack_queue`)
}

// TestSQLiteOrphanedCDCWatchCleanedOnOpen simulates a SIGKILLed process: an
// installed cdc.Watch with queued rows left in the tenant file, with no live
// watcher and no lock holder. Reopening the Store cleans the watch; appends
// with no subscriber do not grow the queue; a fresh subscription re-watches
// and delivers.
func TestSQLiteOrphanedCDCWatchCleanedOnOpen(t *testing.T) {
	ctx := context.Background()
	control := filepath.Join(t.TempDir(), "orphan.db")
	st := openSQLiteTestStore(t, control)
	tenant, session := mustCreateSQLiteScope(t, st)
	// Install a cdc watch, append rows, then drop the watch lock and handle
	// WITHOUT Unwatch: exactly what SIGKILL leaves behind (triggers in
	// sqlite_master, queued rows in _liustack_queue, no lock holder).
	watchLock, err := acquireCDCTenantWatchLock(ctx, tenantCDCLockPath(tenantFilePath(control, tenant)))
	if err != nil {
		t.Fatalf("acquire watch lock: %v", err)
	}
	cdcDB, err := sql.Open("sqlite", tenantFilePath(control, tenant))
	if err != nil {
		watchLock.release()
		t.Fatalf("open cdc handle: %v", err)
	}
	if _, err := cdc.Watch(ctx, cdcDB, "events"); err != nil {
		_ = cdcDB.Close()
		watchLock.release()
		t.Fatalf("install orphan watch: %v", err)
	}
	for i := 0; i < 3; i++ {
		if _, err := st.AppendEvent(ctx, tenant, session, "test.orphan", map[string]int{"n": i}); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	_ = cdcDB.Close()
	watchLock.release()
	st.Close() // graceful close with no live watcher: triggers stay (nothing installed them)

	raw := rawTenantFile(t, control, tenant)
	if got := cdcTriggerCount(t, raw); got != 3 {
		t.Fatalf("orphan triggers after crash simulation = %d, want 3", got)
	}
	if got := queueRowCount(t, raw); got < 3 {
		t.Fatalf("orphan queue rows = %d, want >= 3", got)
	}

	// Restart: Store.Open holds no watches, so the orphan must be removed.
	reopened := openSQLiteTestStore(t, control)
	if got := cdcTriggerCount(t, raw); got != 0 {
		t.Fatalf("cdc triggers after reopen = %d, want 0 (open-time cleanup)", got)
	}
	if got := queueRowCount(t, raw); got != 0 {
		t.Fatalf("queue rows after reopen = %d, want 0", got)
	}

	// Appends with no subscriber must not accumulate queue rows.
	const appends = 30
	for i := 0; i < appends; i++ {
		if _, err := reopened.AppendEvent(ctx, tenant, session, "test.after.reopen", map[string]int{"n": i}); err != nil {
			t.Fatalf("append %d after reopen: %v", i, err)
		}
	}
	time.Sleep(200 * time.Millisecond)
	if got := queueRowCount(t, raw); got != 0 {
		t.Fatalf("queue rows after %d appends with no subscriber = %d, want 0", appends, got)
	}

	// A fresh subscription re-watches and delivers.
	backend2 := sqliteBackendOf(t, reopened)
	wake, cancel := reopened.SubscribeSessionEvents(tenant, session)
	defer cancel()
	waitForWatch(t, "re-watched cdc watcher", func() bool { return backend2.cdcActiveWatches() == 1 })
	drainStartupWake(t, wake)
	if _, err := reopened.AppendEvent(ctx, tenant, session, "test.after.rewatch", map[string]string{"n": "1"}); err != nil {
		t.Fatalf("append after rewatch: %v", err)
	}
	select {
	case <-wake:
	case <-time.After(2 * time.Second):
		t.Fatal("fresh subscriber did not receive the post-reopen append")
	}
}

// TestSQLiteLiveCDCWatchSurvivesAnotherStoresOpen proves the cross-process
// lock: a live watcher's shared lock blocks open-time cleanup in a second
// Store over the same files, so its triggers are not removed underneath it.
func TestSQLiteLiveCDCWatchSurvivesAnotherStoresOpen(t *testing.T) {
	ctx := context.Background()
	control := filepath.Join(t.TempDir(), "live.db")
	st := openSQLiteTestStore(t, control)
	tenant, session := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)

	wake, cancel := st.SubscribeSessionEvents(tenant, session)
	defer cancel()
	waitForWatch(t, "live cdc watcher", func() bool { return backend.cdcActiveWatches() == 1 })
	drainStartupWake(t, wake)

	// A second Store opens over the same files while the first process's
	// watcher is live: its open-time cleanup must see the shared lock and leave
	// the watch alone.
	other := openSQLiteTestStore(t, control)
	_ = other
	raw := rawTenantFile(t, control, tenant)
	if got := cdcTriggerCount(t, raw); got != 3 {
		t.Fatalf("cdc triggers after second store open = %d, want 3 (live watcher must be untouched)", got)
	}

	// The original subscriber still receives a commit.
	if _, err := st.AppendEvent(ctx, tenant, session, "test.live", map[string]string{"n": "1"}); err != nil {
		t.Fatalf("append: %v", err)
	}
	select {
	case <-wake:
	case <-time.After(2 * time.Second):
		t.Fatal("live watcher stopped delivering after another Store opened")
	}
}

// TestSQLiteSIGKILLedWatcherCleanedByRestart runs the real two-process crash
// scenario: a child process holds a live cdc watch, is SIGKILLed (its lock is
// released by the kernel), and a restarted Store removes the orphaned watch.
func TestSQLiteSIGKILLedWatcherCleanedByRestart(t *testing.T) {
	if os.Getenv("KEEL_CDC_CRASH_HELPER") != "" {
		t.Skip("child helper process")
	}
	ctx := context.Background()
	dir := t.TempDir()
	control := filepath.Join(dir, "crash.db")
	tenant, session := uuid.New(), uuid.New()
	// Parent creates the tenant/session and warms the file.
	st := openSQLiteTestStore(t, control)
	if created, err := st.CreateTenantReport(ctx, tenant, "crash"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	st.Close()

	cmd := exec.Command(os.Args[0], "-test.run=^TestSQLiteSIGKILLedWatcherHelper$")
	cmd.Env = append(os.Environ(),
		"KEEL_CDC_CRASH_HELPER=1",
		"KEEL_CDC_CRASH_CONTROL="+control,
		"KEEL_CDC_CRASH_TENANT="+tenant.String(),
		"KEEL_CDC_CRASH_SESSION="+session.String(),
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("helper stdout: %v", err)
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start helper: %v", err)
	}
	// Wait for the child to announce its watch is installed.
	buf := make([]byte, 64)
	deadline := time.Now().Add(15 * time.Second)
	ready := false
	for time.Now().Before(deadline) {
		n, readErr := stdout.Read(buf)
		if n > 0 && strings.Contains(string(buf[:n]), "ready") {
			ready = true
			break
		}
		if readErr != nil {
			break
		}
	}
	if !ready {
		_ = cmd.Process.Kill()
		t.Fatalf("helper did not become ready: %v\n%s", err, stderr.String())
	}
	// SIGKILL: the kernel releases the child's flock but leaves the triggers
	// and queued rows in the tenant file.
	if err := cmd.Process.Kill(); err != nil {
		t.Fatalf("kill helper: %v", err)
	}
	_ = cmd.Wait()

	raw := rawTenantFile(t, control, tenant)
	if got := cdcTriggerCount(t, raw); got != 3 {
		t.Fatalf("triggers after SIGKILL = %d, want 3", got)
	}
	// Reopen: the crashed process held no live lock, so cleanup removes it.
	reopened := openSQLiteTestStore(t, control)
	if got := cdcTriggerCount(t, raw); got != 0 {
		t.Fatalf("triggers after restart = %d, want 0", got)
	}
	if got := queueRowCount(t, raw); got != 0 {
		t.Fatalf("queue rows after restart = %d, want 0", got)
	}
	for i := 0; i < 20; i++ {
		if _, err := reopened.AppendEvent(ctx, tenant, session, "test.after.sigkill", map[string]int{"n": i}); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	time.Sleep(200 * time.Millisecond)
	if got := queueRowCount(t, raw); got != 0 {
		t.Fatalf("queue rows after 20 appends with no subscriber = %d, want 0", got)
	}
	// Fresh subscribe after cleanup still works.
	backend := sqliteBackendOf(t, reopened)
	wake, cancel := reopened.SubscribeSessionEvents(tenant, session)
	defer cancel()
	waitForWatch(t, "post-crash watcher", func() bool { return backend.cdcActiveWatches() == 1 })
	drainStartupWake(t, wake)
	if _, err := reopened.AppendEvent(ctx, tenant, session, "test.after.crash.rewatch", map[string]string{"n": "1"}); err != nil {
		t.Fatalf("append after rewatch: %v", err)
	}
	select {
	case <-wake:
	case <-time.After(2 * time.Second):
		t.Fatal("post-crash subscriber did not receive the append")
	}
}

// TestSQLiteSIGKILLedWatcherHelper is the child half of the crash test: it
// opens a Store, subscribes (installing triggers), and sleeps until SIGKILLed.
func TestSQLiteSIGKILLedWatcherHelper(t *testing.T) {
	if os.Getenv("KEEL_CDC_CRASH_HELPER") == "" {
		t.Skip("helper process only")
	}
	control := os.Getenv("KEEL_CDC_CRASH_CONTROL")
	tenant, err := uuid.Parse(os.Getenv("KEEL_CDC_CRASH_TENANT"))
	if err != nil {
		t.Fatalf("tenant: %v", err)
	}
	session, err := uuid.Parse(os.Getenv("KEEL_CDC_CRASH_SESSION"))
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	st, err := Open(context.Background(), Config{Backend: BackendSQLite, DSN: "sqlite:" + control})
	if err != nil {
		t.Fatalf("helper open: %v", err)
	}
	wake, cancel := st.SubscribeSessionEvents(tenant, session)
	defer cancel()
	backend := sqliteBackendOf(t, st)
	deadline := time.Now().Add(10 * time.Second)
	for backend.cdcActiveWatches() != 1 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if backend.cdcActiveWatches() != 1 {
		t.Fatal("helper watcher did not start")
	}
	select {
	case <-wake:
	case <-time.After(3 * time.Second):
	}
	if _, err := st.AppendEvent(context.Background(), tenant, session, "test.before.sigkill", map[string]string{"n": "1"}); err != nil {
		t.Fatalf("helper append: %v", err)
	}
	_, _ = os.Stdout.WriteString("ready\n")
	time.Sleep(30 * time.Second)
}
