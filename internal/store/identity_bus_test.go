package store

// Cross-process identity wakeups (#118). Identity rows (accounts, Bots,
// TeamBots) live in the tenant file; a second Store is the two-process
// topology (its own pools, its own bus, only the file shared). The identity
// stream keeps its own tenant data_version probe; session SSE uses the
// liustack cdc/queue watcher and the two watches are independent.

import (
	"context"
	"database/sql"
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
// transaction, which is an ordinary commit from the probe's point of view.
// Doing it after the probe starts leaves a wake that a later no-op assertion
// (a rollback) would misattribute to the no-op. _race slows that cold open
// enough for a poll interval to separate it from the test's real write, which
// is why the un-warmed test is flaky there.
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

// tenantDataVersion opens one plain connection to the tenant file and returns
// its data_version reader. It is the assertion seam: the probe is one
// connection's view, this reader is another's, and both must agree that a
// rollback commits nothing.
func tenantDataVersion(t *testing.T, control string, tenant uuid.UUID) *sql.Conn {
	t.Helper()
	dsn := "file:" + filepath.ToSlash(tenantFilePath(control, tenant)) + "?_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open raw tenant connection: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	conn, err := db.Conn(context.Background())
	if err != nil {
		t.Fatalf("acquire raw tenant connection: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

// readDataVersion reads PRAGMA data_version on the same raw connection. A
// fresh connection would always report a new value, so the read is pinned.
func readDataVersion(t *testing.T, conn *sql.Conn) int64 {
	t.Helper()
	var version int64
	if err := conn.QueryRowContext(context.Background(), "PRAGMA data_version").Scan(&version); err != nil {
		t.Fatalf("read data_version: %v", err)
	}
	return version
}

func TestSQLiteCrossStoreIdentityWakeup(t *testing.T) {
	ctx := context.Background()
	stA, stB, tenant, control := openIdentityWakePair(t)
	backend := sqliteBackendOf(t, stA)

	wake, cancel := stA.SubscribeIdentityEvents(tenant)
	defer cancel()
	waitForWatch(t, "tenant probe", func() bool { return backend.activeWatches() == 1 })
	// The probe's own start publishes one identity wake (its baseline is taken
	// at startup, so a commit before that baseline would otherwise be silent).
	// Consume it, so the next wake is unambiguously the write's.
	select {
	case <-wake:
	case <-time.After(2 * time.Second):
		t.Fatal("the probe start did not publish its baseline wake")
	}

	// A TeamBot is a tenant-file identity row written by the second Store. The
	// first Store's probe must see the commit; no in-process handler runs here.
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

	// Settle: the write's commit is consumed and no further data_version bump
	// may be pending. A leftover from setup or the WAL check would otherwise
	// land in the rollback window and be misread as a rollback wake.
	select {
	case <-wake:
		t.Fatal("a second wake arrived after the committed write settled")
	case <-time.After(700 * time.Millisecond):
	}

	// A rolled-back identity write commits nothing, so data_version is unchanged
	// both for the probe and for an independent connection on the file.
	raw := tenantDataVersion(t, control, tenant)
	before := readDataVersion(t, raw)
	tx, err := stB.BeginTenantTransaction(ctx, tenant)
	if err != nil {
		t.Fatalf("begin tenant transaction: %v", err)
	}
	// Index-bound placeholder (question-mark form), not the dollar form: SQLite
	// core assigns a dollar-numbered marker by first appearance, so the
	// index-bound spelling is the portable one (change #125's gate requires it
	// for SQLite-executed SQL). modernc binds both forms by index.
	if _, err := tx.Exec(ctx, `UPDATE team_bots SET name = 'rolled-back' WHERE tenant_id = ?1`, tenant.String()); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatalf("update in rolled-back transaction: %v", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if after := readDataVersion(t, raw); after != before {
		t.Fatalf("the rollback changed data_version (%d -> %d): a commit path is rolling back incorrectly", before, after)
	}
	select {
	case <-wake:
		t.Fatal("a rolled-back identity write woke the probe")
	case <-time.After(600 * time.Millisecond):
	}

	// An identity subscriber alone keeps the data_version probe alive; the last
	// cancel stops it.
	cancel()
	waitForWatch(t, "identity probe stop", func() bool { return backend.activeWatches() == 0 })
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
	// Identity and session SSE are decoupled now: identity keeps the file
	// data_version probe, session uses the cdc/queue watcher. Cancelling either
	// stops only its own watch.
	waitForWatch(t, "identity probe", func() bool { return backend.activeWatches() == 1 })
	waitForWatch(t, "session cdc watcher", func() bool { return backend.cdcActiveWatches() == 1 })
	cancelIdentity()
	waitForWatch(t, "identity probe stop", func() bool { return backend.activeWatches() == 0 })
	if backend.cdcActiveWatches() != 1 {
		t.Fatalf("identity cancel stopped the cdc watcher (active=%d)", backend.cdcActiveWatches())
	}
	cancelSession()
	waitForWatch(t, "cdc watcher stop", func() bool { return backend.cdcActiveWatches() == 0 })
}

// TestSQLiteTenantWatchRecoversAfterProbeDeath pins the recovery contract: a
// probe can exit on its own (a failed PRAGMA read, a closed pool) without an
// explicit cancel. The dead entry must leave the map so no later subscriber
// shares a watcher that will never fire, and live subscribers must get a fresh
// probe without reconnecting.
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
	waitForWatch(t, "initial probe", func() bool { return backend.activeWatches() == 1 })
	drainWakes(wake)

	var first *tenantEventWatch
	var stopFirst func()
	waitForWatch(t, "first probe entry published", func() bool {
		st.watchMu.Lock()
		defer st.watchMu.Unlock()
		first = st.watchTenants[tenant]
		if first == nil || first.stop == nil {
			return false
		}
		stopFirst = first.stop
		return true
	})
	// Kill the probe the way a failed data_version read does: the adapter closes
	// wake and the store's fanout goroutine exits. No subscriber canceled.
	stopFirst()

	waitForWatch(t, "replacement probe for the live subscriber", func() bool {
		st.watchMu.Lock()
		current := st.watchTenants[tenant]
		live := current != nil && current != first && !current.dead
		st.watchMu.Unlock()
		return live && backend.activeWatches() == 1
	})
	// A replacement baselines at the current data_version, so it publishes one
	// coarse wake covering commits made while no probe ran. Consume it before
	// writing, so the next wake is unambiguously the write's.
	select {
	case <-wake:
	case <-time.After(2 * time.Second):
		t.Fatal("the replacement probe did not publish the outage-covering wake")
	}

	if _, err := stB.CreateTeamBot(ctx, TeamBotRecord{
		TenantID: tenant, ID: "team-after-probe-death", Name: "After Death",
		Mission: "recovery probe", Roster: json.RawMessage(`[{"botId":"owner","role":"captain"}]`),
		Revision: 1, ContentHash: "hash-after-death",
	}); err != nil {
		t.Fatalf("write through the second store after the probe died: %v", err)
	}
	select {
	case <-wake:
	case <-time.After(2 * time.Second):
		t.Fatal("the replacement probe did not wake the live subscriber")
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
	// again and prove a fresh probe fires.
	cancel()
	waitForWatch(t, "replacement probe stop", func() bool {
		return backend.activeWatches() == 0 && st.watchTenantCount() == 0
	})
	again, cancelAgain := st.SubscribeIdentityEvents(tenant)
	defer cancelAgain()
	waitForWatch(t, "fresh probe for a later subscriber", func() bool { return backend.activeWatches() == 1 })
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
		t.Fatal("a later subscriber did not start a working probe")
	}
}

// TestSQLiteTenantWatchRecoversAfterStartFailure pins the startup-failure
// contract: a probe whose start fails must not leave a dead entry that later
// subscribers share. The entry retries with bounded backoff, and when a start
// finally succeeds it publishes one coarse wake so a write committed during the
// outage is not silently absorbed by the new probe's baseline.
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

	// Queue one injected start failure: the probe that would have started is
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
	waitForWatch(t, "probe recovers after a failed start", func() bool {
		st.watchMu.Lock()
		current := st.watchTenants[tenant]
		live := current != nil && current.stop != nil && !current.retry
		st.watchMu.Unlock()
		return live && backend.activeWatches() == 1
	})
	// The recovery wake covers writes the failed start could not observe.
	select {
	case <-wake:
	case <-time.After(2 * time.Second):
		t.Fatal("a recovered probe did not publish the outage-covering wake")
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

	// The recovered probe still fires for a later commit.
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
		t.Fatal("the recovered probe did not wake the live subscriber")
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
		t.Fatalf("the recovered probe's wake did not accompany a visible row: %+v", bots)
	}
}

// TestSQLiteTenantWatchStartBaselineWakes pins the startup window: the probe
// reads PRAGMA data_version once when it starts and then polls for changes. A
// commit made after the subscriber's own read but before that baseline produces
// no later change, so the start itself must publish one wake. The test commits
// inside that exact window (the adapter's startup seam) and requires the wake.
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

	// Commit exactly between the probe connection opening and its baseline read.
	backend.beforeBaseline = func() {
		backend.beforeBaseline = nil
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
		t.Fatal("the probe start did not publish a wake covering a commit made before its baseline")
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
	// The probe keeps working afterwards: a later commit still wakes.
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
		t.Fatal("the probe did not wake for a commit after its baseline")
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
