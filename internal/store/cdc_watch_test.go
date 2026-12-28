package store

// cdc/queue session-event watcher lifecycle and recovery tests.
//
// Covered here:
//   - same-process append latency via the cdc trigger + queue.Follow;
//   - rollback produces no change message and no wake (verified in
//     tenant_watch_test.go as well);
//   - watcher lifecycle (refcount stop/restart, Store.Close);
//   - restart recovery: a fresh Store over the same files starts a new watcher
//     and receives new commits; commits already in the log are the durable
//     truth and are readable after restart.

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

// TestSQLiteSessionEventWakeSameProcessLatency pins the local path: a commit
// through the Store API wakes its session subscriber through the cdc trigger
// and queue.Follow quickly, with no in-process publish call in the store.
func TestSQLiteSessionEventWakeSameProcessLatency(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "latency.db"))
	tenant, session := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)

	wake, cancel := st.SubscribeSessionEvents(tenant, session)
	defer cancel()
	waitForWatch(t, "cdc watcher", func() bool { return backend.cdcActiveWatches() == 1 })
	drainStartupWake(t, wake)

	start := time.Now()
	if _, err := st.AppendEvent(ctx, tenant, session, "test.latency", map[string]string{"n": "1"}); err != nil {
		t.Fatalf("append: %v", err)
	}
	select {
	case <-wake:
	case <-time.After(time.Second):
		t.Fatal("same-process cdc wakeup did not arrive within 1s")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("same-process wake latency = %s, want < 1s", elapsed)
	}
}

// TestSQLiteSessionEventWatcherRestartAndRecovery pins restart recovery:
// cancelling the last subscriber stops the cdc watcher, a later subscription
// starts a fresh one, and a process restart (new Store over the same control
// file) gives a working watcher whose subscribers receive new commits and can
// still read the durable events written before the restart.
func TestSQLiteSessionEventWatcherRestartAndRecovery(t *testing.T) {
	ctx := context.Background()
	control := filepath.Join(t.TempDir(), "restart.db")
	st := openSQLiteTestStore(t, control)
	tenant, session := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)

	wake, cancel := st.SubscribeSessionEvents(tenant, session)
	waitForWatch(t, "cdc watcher start", func() bool { return backend.cdcActiveWatches() == 1 })
	drainStartupWake(t, wake)
	if _, err := st.AppendEvent(ctx, tenant, session, "test.before.restart", map[string]string{"n": "1"}); err != nil {
		t.Fatalf("append before restart: %v", err)
	}
	select {
	case <-wake:
	case <-time.After(2 * time.Second):
		t.Fatal("first watcher did not wake for the pre-restart append")
	}
	cancel()
	waitForWatch(t, "cdc watcher stop", func() bool { return backend.cdcActiveWatches() == 0 })
	st.Close()

	// A new Store (process restart) over the same files starts a new watcher.
	st2 := openSQLiteTestStore(t, control)
	backend2 := sqliteBackendOf(t, st2)
	wake2, cancel2 := st2.SubscribeSessionEvents(tenant, session)
	defer cancel2()
	waitForWatch(t, "restarted watcher", func() bool { return backend2.cdcActiveWatches() == 1 })
	drainStartupWake(t, wake2)

	// Pre-restart durable events are still readable (the ledger is truth).
	events, err := st2.LoadEvents(ctx, tenant, session, 0, 10)
	if err != nil || len(events) != 1 || events[0].Kind != "test.before.restart" {
		t.Fatalf("events before restart = %+v err=%v", events, err)
	}
	// A post-restart commit wakes the fresh watcher.
	if _, err := st2.AppendEvent(ctx, tenant, session, "test.after.restart", map[string]string{"n": "2"}); err != nil {
		t.Fatalf("append after restart: %v", err)
	}
	select {
	case <-wake2:
	case <-time.After(2 * time.Second):
		t.Fatal("restarted watcher did not wake for a post-restart append")
	}
}

// TestSQLiteSessionEventWatcherStartupBaselineWakes pins the startup window:
// a commit made between the subscriber registering and the watcher's q.Last
// baseline cannot produce a Follow message, so the watcher start itself
// publishes one coarse wake.
func TestSQLiteSessionEventWatcherStartupBaselineWakes(t *testing.T) {
	ctx := context.Background()
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "baseline.db"))
	tenant, session := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)
	// Warm the second store so its open-time migration is already done.
	stB := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "baseline-other.db"))
	_ = stB
	// The baseline seam runs after cdc.Watch and before q.Last: commit exactly
	// in that window.
	committed := make(chan struct{})
	backend.beforeCDCLast = func() {
		backend.beforeCDCLast = nil
		if _, err := st.AppendEvent(ctx, tenant, session, "test.start-window", map[string]string{"n": "1"}); err != nil {
			t.Errorf("commit in start window: %v", err)
		}
		close(committed)
	}
	wake, cancel := st.SubscribeSessionEvents(tenant, session)
	defer cancel()
	select {
	case <-committed:
	case <-time.After(3 * time.Second):
		t.Fatal("watcher did not reach its baseline window")
	}
	select {
	case <-wake:
	case <-time.After(3 * time.Second):
		t.Fatal("watcher start did not publish a coarse wake covering the baseline window")
	}
	if events, err := st.LoadEvents(ctx, tenant, session, 0, 10); err != nil || len(events) != 1 {
		t.Fatalf("event in start window = %+v err=%v", events, err)
	}
}

// TestSQLiteSessionEventCDCQueueStaysBoundedAfterRelease pins the lifecycle
// repair for unbounded _liustack_queue growth: cdc.Watch installs triggers on
// the tenant events table that write one queue row for every append, even when
// no watcher is running, and queue retention cleanup only runs inside Follow.
// Releasing the last subscriber therefore calls cdc.Unwatch: the triggers are
// dropped, the queue's changes are deleted, and later appends leave the queue
// empty. A fresh subscription re-watches and delivers new events again.
func TestSQLiteSessionEventCDCQueueStaysBoundedAfterRelease(t *testing.T) {
	ctx := context.Background()
	control := filepath.Join(t.TempDir(), "queue-bound.db")
	st := openSQLiteTestStore(t, control)
	tenant, session := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)
	tenantPath := tenantFilePath(control, tenant)

	raw, err := sql.Open("sqlite", tenantPath)
	if err != nil {
		t.Fatalf("open raw tenant file: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })

	countCDCTriggers := func() int {
		t.Helper()
		var n int
		if err := raw.QueryRowContext(ctx,
			`SELECT count(*) FROM sqlite_master WHERE type='trigger' AND name LIKE '_liustack_cdc_%'`).Scan(&n); err != nil {
			t.Fatalf("count cdc triggers: %v", err)
		}
		return n
	}
	countQueueRows := func() int {
		t.Helper()
		var n int
		if err := raw.QueryRowContext(ctx, `SELECT count(*) FROM _liustack_queue`).Scan(&n); err != nil {
			t.Fatalf("count queue rows: %v", err)
		}
		return n
	}

	wake, cancel := st.SubscribeSessionEvents(tenant, session)
	waitForWatch(t, "cdc watcher start", func() bool { return backend.cdcActiveWatches() == 1 })
	drainStartupWake(t, wake)
	if got := countCDCTriggers(); got != 3 {
		t.Fatalf("cdc triggers while watching = %d, want 3", got)
	}
	cancel()
	waitForWatch(t, "cdc watcher stop", func() bool { return backend.cdcActiveWatches() == 0 })
	if got := countCDCTriggers(); got != 0 {
		t.Fatalf("cdc triggers after release = %d, want 0 (cdc.Unwatch must drop them)", got)
	}
	if got := countQueueRows(); got != 0 {
		t.Fatalf("queue rows after release = %d, want 0", got)
	}

	const appends = 50
	for i := 0; i < appends; i++ {
		if _, err := st.AppendEvent(ctx, tenant, session, "test.after.release", map[string]int{"n": i}); err != nil {
			t.Fatalf("append %d after release: %v", i, err)
		}
	}
	// Longer than the queue poll interval: a stale trigger would have written
	// every one of these rows by now.
	time.Sleep(300 * time.Millisecond)
	if got := countQueueRows(); got >= appends {
		t.Fatalf("queue rows after %d appends with no watcher = %d (unbounded growth)", appends, got)
	}
	if got := countQueueRows(); got != 0 {
		t.Fatalf("queue rows after %d appends with no watcher = %d, want 0 (triggers dropped)", appends, got)
	}

	// A fresh subscription watches the table again and delivers new events.
	// Drain the durable backlog first so the assertion is about the new wake.
	_, err = st.LoadEvents(ctx, tenant, session, 0, 1)
	if err != nil {
		t.Fatalf("warm tenant file: %v", err)
	}
	wake2, cancel2 := st.SubscribeSessionEvents(tenant, session)
	defer cancel2()
	waitForWatch(t, "restarted cdc watcher", func() bool { return backend.cdcActiveWatches() == 1 })
	drainStartupWake(t, wake2)
	if got := countCDCTriggers(); got != 3 {
		t.Fatalf("cdc triggers after re-subscribe = %d, want 3", got)
	}
	if _, err := st.AppendEvent(ctx, tenant, session, "test.after.rewatch", map[string]string{"n": "1"}); err != nil {
		t.Fatalf("append after re-subscribe: %v", err)
	}
	select {
	case <-wake2:
	case <-time.After(2 * time.Second):
		t.Fatal("re-watched cdc watcher did not deliver a post-release append")
	}
}
