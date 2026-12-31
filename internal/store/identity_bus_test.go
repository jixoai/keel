package store

// Cross-process identity wakeups (#118, #749). Identity rows (accounts, Bots,
// TeamBots, identity tables) live in the tenant file; a second Store is the
// two-process topology (its own pools, its own bus, only the file shared). The
// identity stream uses the liustack cdc/queue watcher over identityCDCTables
// (tenant_watch.go); session SSE uses its own cdc/queue watcher over events and
// the two watches are independent.

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
)

// openIdentityWakePair opens two Stores over the same control file and warms
// the second Store's tenant file before the caller subscribes the first one.
// The first open of a tenant file commits the adapter's guard-trigger refresh
// transaction; warming first keeps that setup commit out of the measured wake
// window.
func openIdentityWakePair(t *testing.T) (stA, stB *Store, tenant uuid.UUID, control string) {
	t.Helper()
	ctx := context.Background()
	control = filepath.Join(t.TempDir(), "control.db")
	stA = openSQLiteTestStore(t, control)
	tenant, _ = mustCreateSQLiteScope(t, stA)
	stB = openSQLiteTestStore(t, control)
	if _, err := stB.ListTeamBots(ctx, tenant, true, 1); err != nil {
		t.Fatalf("warm second store's tenant file: %v", err)
	}
	return stA, stB, tenant, control
}

func TestSQLiteCrossStoreIdentityWakeup(t *testing.T) {
	ctx := context.Background()
	stA, stB, tenant, _ := openIdentityWakePair(t)
	backend := sqliteBackendOf(t, stA)

	wake, cancel := stA.SubscribeIdentityEvents(tenant)
	defer cancel()
	waitForWatch(t, "identity cdc watcher", func() bool { return backend.identityCDCActiveWatches() == 1 })
	// The watcher's own start publishes one identity wake (its queue.Last
	// baseline is taken at startup, so a commit before that baseline would
	// otherwise be silent). Consume it, so the next wake is unambiguously the
	// write's.
	select {
	case <-wake:
	case <-time.After(2 * time.Second):
		t.Fatal("the watcher start did not publish its baseline wake")
	}

	// A TeamBot is a tenant-file identity row written by the second Store. The
	// first Store's cdc watcher must see the commit; no in-process handler runs
	// here.
	if _, err := stB.CreateTeamBot(ctx, TeamBotRecord{
		TenantID: tenant, ID: "team-identity-watch", Name: "Identity Watch",
		Mission: "cross-store probe", Roster: json.RawMessage(`[{"botId":"owner","role":"captain"}]`),
		Revision: 1, ContentHash: "hash-identity-watch",
	}); err != nil {
		t.Fatalf("create team bot through the second store: %v", err)
	}
	select {
	case <-wake:
	case <-time.After(2 * time.Second):
		t.Fatal("the second store's identity write did not wake the first store's identity subscriber")
	}

	// Settle: the write's change is consumed and no further trigger message may
	// be pending. A leftover from setup would otherwise land in the rollback
	// window and be misread as a rollback wake.
	select {
	case <-wake:
		t.Fatal("a second wake arrived after the committed write settled")
	case <-time.After(700 * time.Millisecond):
	}

	// A rolled-back identity write leaves no trigger change message, so no wake
	// is delivered.
	tx, err := stB.BeginTenantTransaction(ctx, tenant)
	if err != nil {
		t.Fatalf("begin tenant transaction: %v", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE team_bots SET name = 'rolled-back' WHERE tenant_id = ?1`, tenant.String()); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatalf("update in rolled-back transaction: %v", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	select {
	case <-wake:
		t.Fatal("a rolled-back identity write woke the cdc watcher")
	case <-time.After(600 * time.Millisecond):
	}

	// An identity subscriber alone keeps the cdc watcher alive; the last cancel
	// stops it.
	cancel()
	waitForWatch(t, "identity cdc watcher stop", func() bool { return backend.identityCDCActiveWatches() == 0 })
}

func TestSQLiteIdentityAndSessionWatchersAreDecoupled(t *testing.T) {
	control := filepath.Join(t.TempDir(), "control.db")
	st := openSQLiteTestStore(t, control)
	tenant, session := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)

	_, cancelIdentity := st.SubscribeIdentityEvents(tenant)
	defer cancelIdentity()
	_, cancelSession := st.SubscribeSessionEvents(tenant, session)
	defer cancelSession()
	// Identity and session SSE are decoupled: each runs its own cdc/queue
	// watcher (identity tables vs events). Cancelling either stops only its own
	// watch.
	waitForWatch(t, "identity cdc watcher", func() bool { return backend.identityCDCActiveWatches() == 1 })
	waitForWatch(t, "session cdc watcher", func() bool { return backend.cdcActiveWatches() == 1 })
	cancelIdentity()
	waitForWatch(t, "identity cdc watcher stop", func() bool { return backend.identityCDCActiveWatches() == 0 })
	if backend.cdcActiveWatches() != 1 {
		t.Fatalf("identity cancel stopped the cdc watcher (active=%d)", backend.cdcActiveWatches())
	}
	cancelSession()
	waitForWatch(t, "cdc watcher stop", func() bool { return backend.cdcActiveWatches() == 0 })
}

// TestSQLiteTenantWatchRecoversAfterProbeDeath pins the recovery contract: a
// watcher can exit on its own (a Follow error, a closed handle) without an
// explicit cancel. The dead entry must leave the map so no later subscriber
// shares a watcher that will never fire, and live subscribers must get a fresh
// watcher without reconnecting.
func TestSQLiteTenantWatchRecoversAfterProbeDeath(t *testing.T) {
	ctx := context.Background()
	control := filepath.Join(t.TempDir(), "control.db")
	st := openSQLiteTestStore(t, control)
	tenant, _ := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)
	// Warm the second Store's tenant file before the probe exists: its first
	// open commits the guard-trigger refresh, which a live probe would report
	// as a wake and a recovery assertion could misread as the writer's commit.
	stB := openSQLiteTestStore(t, control)
	if _, err := stB.ListTeamBots(ctx, tenant, true, 1); err != nil {
		t.Fatalf("warm second store's tenant file: %v", err)
	}

	wake, cancel := st.SubscribeIdentityEvents(tenant)
	defer cancel()
	waitForWatch(t, "initial identity cdc watcher", func() bool { return backend.identityCDCActiveWatches() == 1 })
	drainWakes(wake)

	var first *tenantIdentityWatch
	var stopFirst func()
	waitForWatch(t, "first identity watcher entry published", func() bool {
		st.watchMu.Lock()
		defer st.watchMu.Unlock()
		first = st.watchTenants[tenant]
		if first == nil || first.stop == nil {
			return false
		}
		stopFirst = first.stop
		return true
	})
	// Kill the watcher the way a Follow error/handle close does: its stop
	// cancels Follow and the goroutine exits. No subscriber canceled.
	stopFirst()

	waitForWatch(t, "replacement identity watcher for the live subscriber", func() bool {
		st.watchMu.Lock()
		current := st.watchTenants[tenant]
		live := current != nil && current != first && !current.dead
		st.watchMu.Unlock()
		return live && backend.identityCDCActiveWatches() == 1
	})
	// A replacement baselines at queue.Last, so it publishes one coarse wake
	// covering commits made while no watcher ran. Consume it before writing, so
	// the next wake is unambiguously the write's.
	select {
	case <-wake:
	case <-time.After(2 * time.Second):
		t.Fatal("the replacement watcher did not publish the outage-covering wake")
	}

	if _, err := stB.CreateTeamBot(ctx, TeamBotRecord{
		TenantID: tenant, ID: "team-after-probe-death", Name: "After Death",
		Mission: "recovery probe", Roster: json.RawMessage(`[{"botId":"owner","role":"captain"}]`),
		Revision: 1, ContentHash: "hash-after-death",
	}); err != nil {
		t.Fatalf("write through the second store after the watcher died: %v", err)
	}
	select {
	case <-wake:
	case <-time.After(2 * time.Second):
		t.Fatal("the replacement watcher did not wake the live subscriber")
	}
	// The wake is a signal, never delivery: the row must be readable from the
	// first Store after it.
	bots, err := st.ListTeamBots(ctx, tenant, true, 10)
	if err != nil {
		t.Fatalf("list team bots after the recovery wake: %v", err)
	}
	found := false
	for _, bot := range bots {
		if bot.ID == "team-after-probe-death" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("the recovery wake did not accompany a visible row: %+v", bots)
	}

	// A later subscriber also recovers: cancel the replacement, then subscribe
	// again and prove a fresh watcher fires.
	cancel()
	waitForWatch(t, "replacement watcher stop", func() bool {
		return backend.identityCDCActiveWatches() == 0 && st.watchTenantCount() == 0
	})
	again, cancelAgain := st.SubscribeIdentityEvents(tenant)
	defer cancelAgain()
	waitForWatch(t, "fresh watcher for a later subscriber", func() bool { return backend.identityCDCActiveWatches() == 1 })
	drainWakes(again)
	if _, err := stB.CreateTeamBot(ctx, TeamBotRecord{
		TenantID: tenant, ID: "team-after-reconnect", Name: "After Reconnect",
		Mission: "recovery probe 2", Roster: json.RawMessage(`[{"botId":"owner","role":"captain"}]`),
		Revision: 1, ContentHash: "hash-after-reconnect",
	}); err != nil {
		t.Fatalf("write through the second store for the later subscriber: %v", err)
	}
	select {
	case <-again:
	case <-time.After(2 * time.Second):
		t.Fatal("a later subscriber did not start a working watcher")
	}
}

// TestSQLiteTenantWatchRecoversAfterStartFailure pins the startup-failure
// contract: a watcher whose start fails must not leave a dead entry that later
// subscribers share. The entry retries with bounded backoff, and when a start
// finally succeeds it publishes one coarse wake so a write committed during the
// outage is not silently absorbed by the new watcher's baseline.
func TestSQLiteTenantWatchRecoversAfterStartFailure(t *testing.T) {
	ctx := context.Background()
	control := filepath.Join(t.TempDir(), "control.db")
	st := openSQLiteTestStore(t, control)
	tenant, _ := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)
	stB := openSQLiteTestStore(t, control)
	if _, err := stB.ListTeamBots(ctx, tenant, true, 1); err != nil {
		t.Fatalf("warm second store's tenant file: %v", err)
	}

	// Queue one injected start failure: the watcher that would have started is
	// stopped and the entry retries.
	st.watchMu.Lock()
	if st.failWatch == nil {
		st.failWatch = make(map[uuid.UUID]error)
	}
	st.failWatch[tenant] = errors.New("injected transient start failure")
	st.watchMu.Unlock()

	// Hold the retry before its re-attempt, so the outage write is committed
	// while no probe can observe it. The replacement then baselines past the
	// commit; only the start wake can announce it, which is exactly the
	// contract under test. Without this hold the write could race the retry and
	// the probe's own poll would satisfy the assertion vacuously.
	retryHeld := make(chan struct{})
	retryRelease := make(chan struct{})
	st.watchMu.Lock()
	st.retrySleep = func(int) {
		close(retryHeld)
		<-retryRelease
	}
	st.watchMu.Unlock()

	wake, cancel := st.SubscribeIdentityEvents(tenant)
	defer cancel()
	if _, err := stB.CreateTeamBot(ctx, TeamBotRecord{
		TenantID: tenant, ID: "team-during-start-gap", Name: "During Start Gap",
		Mission: "written while the probe was down", Roster: json.RawMessage(`[{"botId":"owner","role":"captain"}]`),
		Revision: 1, ContentHash: "hash-during-start-gap",
	}); err != nil {
		t.Fatalf("write during the failed start's window: %v", err)
	}
	select {
	case <-retryHeld:
	case <-time.After(2 * time.Second):
		t.Fatal("the retry did not reach its backoff step")
	}
	// Release the retry only after the outage write is committed, so the probe
	// cannot have baselined past it unnoticed.
	close(retryRelease)
	waitForWatch(t, "watcher recovers after a failed start", func() bool {
		st.watchMu.Lock()
		current := st.watchTenants[tenant]
		live := current != nil && current.stop != nil && !current.retry
		st.watchMu.Unlock()
		return live && backend.identityCDCActiveWatches() == 1
	})
	// The recovery wake covers writes the failed start could not observe.
	select {
	case <-wake:
	case <-time.After(2 * time.Second):
		t.Fatal("a recovered watcher did not publish the outage-covering wake")
	}
	bots, err := st.ListTeamBots(ctx, tenant, true, 10)
	if err != nil {
		t.Fatalf("list team bots after the start-failure recovery: %v", err)
	}
	gapVisible := false
	for _, bot := range bots {
		if bot.ID == "team-during-start-gap" {
			gapVisible = true
			break
		}
	}
	if !gapVisible {
		t.Fatalf("the outage write is not visible after the recovery wake: %+v", bots)
	}

	// The recovered watcher still fires for a later commit.
	drainWakes(wake)
	if _, err := stB.CreateTeamBot(ctx, TeamBotRecord{
		TenantID: tenant, ID: "team-after-start-failure", Name: "After Start Failure",
		Mission: "recovery after start failure", Roster: json.RawMessage(`[{"botId":"owner","role":"captain"}]`),
		Revision: 1, ContentHash: "hash-after-start-failure",
	}); err != nil {
		t.Fatalf("write after the recovered start: %v", err)
	}
	select {
	case <-wake:
	case <-time.After(2 * time.Second):
		t.Fatal("the recovered watcher did not wake the live subscriber")
	}
	bots, err = st.ListTeamBots(ctx, tenant, true, 10)
	if err != nil {
		t.Fatalf("list team bots after the recovered write: %v", err)
	}
	found := false
	for _, bot := range bots {
		if bot.ID == "team-after-start-failure" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("the recovered watcher's wake did not accompany a visible row: %+v", bots)
	}
}

// TestSQLiteTenantWatchStartBaselineWakes pins the startup window: the watcher
// takes queue.Last as its baseline after cdc.Watch. A commit made after the
// subscriber's own read but before that baseline produces no later change, so
// the start itself must publish one wake. The test commits inside that exact
// window (the startup seam) and requires the wake.
func TestSQLiteTenantWatchStartBaselineWakes(t *testing.T) {
	ctx := context.Background()
	control := filepath.Join(t.TempDir(), "control.db")
	st := openSQLiteTestStore(t, control)
	tenant, _ := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)
	stB := openSQLiteTestStore(t, control)
	if _, err := stB.ListTeamBots(ctx, tenant, true, 1); err != nil {
		t.Fatalf("warm second store's tenant file: %v", err)
	}

	// Commit exactly between cdc.Watch and queue.Last (the baseline read).
	backend.beforeIdentityCDCLast = func() {
		backend.beforeIdentityCDCLast = nil
		if _, err := stB.CreateTeamBot(ctx, TeamBotRecord{
			TenantID: tenant, ID: "team-in-start-window", Name: "In Start Window",
			Mission:  "written inside the probe's baseline window",
			Roster:   json.RawMessage(`[{"botId":"owner","role":"captain"}]`),
			Revision: 1, ContentHash: "hash-in-start-window",
		}); err != nil {
			t.Errorf("write inside the baseline window: %v", err)
		}
	}

	wake, cancel := st.SubscribeIdentityEvents(tenant)
	defer cancel()
	// The start wake covers the window; no poll can, because the baseline was
	// read after the commit.
	select {
	case <-wake:
	case <-time.After(2 * time.Second):
		t.Fatal("the watcher start did not publish a wake covering a commit made before its baseline")
	}
	// The fact is not the delivery: the row is readable through the first Store.
	bots, err := st.ListTeamBots(ctx, tenant, true, 10)
	if err != nil {
		t.Fatalf("list team bots after the start wake: %v", err)
	}
	found := false
	for _, bot := range bots {
		if bot.ID == "team-in-start-window" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("the start wake did not accompany a visible row: %+v", bots)
	}
	// The watcher keeps working afterwards: a later commit still wakes.
	drainWakes(wake)
	if _, err := stB.CreateTeamBot(ctx, TeamBotRecord{
		TenantID: tenant, ID: "team-after-start-window", Name: "After Start Window",
		Mission: "written after the baseline", Roster: json.RawMessage(`[{"botId":"owner","role":"captain"}]`),
		Revision: 1, ContentHash: "hash-after-start-window",
	}); err != nil {
		t.Fatalf("write after the start window: %v", err)
	}
	select {
	case <-wake:
	case <-time.After(2 * time.Second):
		t.Fatal("the watcher did not wake for a commit after its baseline")
	}
}

// drainWakes consumes every currently queued wake on sub, so a later assertion
// is about the commit it makes and not about setup bookkeeping.
func drainWakes(sub <-chan struct{}) {
	for {
		select {
		case <-sub:
		default:
			return
		}
	}
}
