package store

// P1 lifecycle regression tests from the #757 review: a terminal queue.Follow
// error closes the CDC handle (currentDB becomes nil) and the watcher enters
// its recovery backoff. Cancelling the last subscriber inside that window must
// still drop the cdc triggers and delete the queue's rows via a fresh handle
// opened from the tenant adapter. Before the fix the deferred cleanup passed a
// nil adapter, returned immediately, and left every trigger installed writing
// _liustack_queue rows with no watcher forever.

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestSQLiteSessionEventWatcherStopDuringRecoveryDropsTriggers(t *testing.T) {
	ctx := context.Background()
	control := filepath.Join(t.TempDir(), "recovery-leak.db")
	st := openSQLiteTestStore(t, control)
	tenant, session := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)
	raw := rawTenantFile(t, control, tenant)

	inRecovery := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	// The seam is set before the watcher starts (the goroutine reads the field
	// without a lock; set-before-start is the happens-before edge). It only
	// runs on the terminal-Follow-error recovery path, never at startup.
	backend.beforeCDCRecoveryRetry = func() {
		// Hold the goroutine here until the test has cancelled the subscriber:
		// currentDB is nil now, and the cancel lands inside the window the
		// regression leaked in. Releasing after cancel makes the stop path
		// deterministic (the retry loop sees watchCtx already done).
		once.Do(func() { close(inRecovery) })
		<-release
	}
	wake, cancel := st.SubscribeSessionEvents(tenant, session)
	waitForWatch(t, "cdc watcher start", func() bool { return backend.cdcActiveWatches() == 1 })
	drainStartupWake(t, wake)
	if got := cdcTriggerCount(t, raw); got != 3 {
		t.Fatalf("triggers while watching = %d, want 3", got)
	}
	// Delete the queue row: Follow's next read fails ("queue has no row"), a
	// terminal error that closes the CDC handle before the recovery backoff.
	if _, err := raw.ExecContext(ctx, `DELETE FROM _liustack_queue_queues`); err != nil {
		t.Fatalf("delete queue rows: %v", err)
	}
	select {
	case <-inRecovery:
	case <-time.After(5 * time.Second):
		t.Fatal("watcher never entered the recovery backoff after the Follow error")
	}
	// Cancel while currentDB is nil (the regression window). stop() blocks
	// until the goroutine exits, so run it in a goroutine and release the
	// recovery hook after cancel has cancelled watchCtx.
	cancelled := make(chan struct{})
	go func() {
		cancel()
		close(cancelled)
	}()
	// Give cancel() a moment to mark watchCtx done before the hook releases.
	time.Sleep(50 * time.Millisecond)
	close(release)
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("stop during recovery did not return")
	}
	waitForWatch(t, "cdc watcher stop", func() bool { return backend.cdcActiveWatches() == 0 })
	if got := cdcTriggerCount(t, raw); got != 0 {
		t.Fatalf("cdc triggers after stop during recovery = %d, want 0", got)
	}
	for i := 0; i < 20; i++ {
		if _, err := st.AppendEvent(ctx, tenant, session, "test.recovery.leak", map[string]int{"n": i}); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	time.Sleep(300 * time.Millisecond)
	if got := queueRowCount(t, raw); got != 0 {
		t.Fatalf("queue rows after 20 appends with no watcher = %d, want 0", got)
	}
}

func TestSQLiteIdentityWatcherStopDuringRecoveryDropsTriggers(t *testing.T) {
	ctx := context.Background()
	control := filepath.Join(t.TempDir(), "identity-recovery-leak.db")
	st := openSQLiteTestStore(t, control)
	tenant, _ := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)
	raw := rawTenantFile(t, control, tenant)

	inRecovery := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	backend.beforeCDCRecoveryRetry = func() {
		once.Do(func() { close(inRecovery) })
		<-release
	}
	wake, cancel := st.SubscribeIdentityEvents(tenant)
	waitForWatch(t, "identity cdc watcher start", func() bool { return backend.identityCDCActiveWatches() == 1 })
	drainWakes(wake)
	wantTriggers := len(identityCDCTables) * 3
	if got := cdcTriggerCount(t, raw); got != wantTriggers {
		t.Fatalf("identity cdc triggers while watching = %d, want %d", got, wantTriggers)
	}
	if _, err := raw.ExecContext(ctx, `DELETE FROM _liustack_queue_queues`); err != nil {
		t.Fatalf("delete queue rows: %v", err)
	}
	select {
	case <-inRecovery:
	case <-time.After(5 * time.Second):
		t.Fatal("identity watcher never entered the recovery backoff after the Follow error")
	}
	cancelled := make(chan struct{})
	go func() {
		cancel()
		close(cancelled)
	}()
	time.Sleep(50 * time.Millisecond)
	close(release)
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("identity stop during recovery did not return")
	}
	waitForWatch(t, "identity cdc watcher stop", func() bool { return backend.identityCDCActiveWatches() == 0 })
	if got := cdcTriggerCount(t, raw); got != 0 {
		t.Fatalf("identity cdc triggers after stop during recovery = %d, want 0", got)
	}
	for i := 0; i < 20; i++ {
		if _, err := st.CreateTeamBot(ctx, TeamBotRecord{
			TenantID: tenant, ID: "team-recovery-" + string(rune('a'+i)), Name: "Recovery",
			Mission: "post-stop write", Roster: json.RawMessage(`[{"botId":"owner","role":"captain"}]`),
			Revision: 1, ContentHash: "hash-recovery",
		}); err != nil {
			t.Fatalf("create team bot %d: %v", i, err)
		}
	}
	time.Sleep(300 * time.Millisecond)
	if got := queueRowCount(t, raw); got != 0 {
		t.Fatalf("identity queue rows after 20 post-stop writes = %d, want 0", got)
	}
}

// TestUnwatchTenantCDCNilAdapterPanics pins the loud guard: a nil tenant
// adapter must never turn the cleanup into a silent no-op (the #757 review
// P1 would otherwise be reproducible by any future refactor).
func TestUnwatchTenantCDCNilAdapterPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("unwatchTenantCDC(nil adapter) returned; want a panic")
		}
	}()
	unwatchTenantCDC(context.Background(), nil, nil, sessionCDCTables)
}
