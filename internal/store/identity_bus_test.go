package store

// Cross-process identity wakeups (#118). Identity rows (accounts, Bots,
// TeamBots) live in the tenant file; a second Store is the two-process
// topology (its own pools, its own bus, only the file shared). The identity
// stream shares the tenant data_version probe with session SSE.

import (
	"context"
	"database/sql"
	"encoding/json"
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
	if _, err := tx.Exec(ctx, `UPDATE team_bots SET name = 'rolled-back' WHERE tenant_id = $1`, tenant.String()); err != nil {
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

	// The probe is shared with session SSE: an identity subscriber alone keeps
	// it alive, and the last cancel stops it.
	cancel()
	waitForWatch(t, "identity probe stop", func() bool { return backend.activeWatches() == 0 })
}

func TestSQLiteIdentityAndSessionSubscribersShareOneProbe(t *testing.T) {
	control := filepath.Join(t.TempDir(), "control.db")
	st := openSQLiteTestStore(t, control)
	tenant, session := mustCreateSQLiteScope(t, st)
	backend := sqliteBackendOf(t, st)

	_, cancelIdentity := st.SubscribeIdentityEvents(tenant)
	defer cancelIdentity()
	_, cancelSession := st.SubscribeSessionEvents(tenant, session)
	defer cancelSession()
	waitForWatch(t, "shared tenant probe", func() bool { return backend.activeWatches() == 1 })

	// The last identity cancel must not stop a probe a session subscriber still
	// depends on, and vice versa.
	cancelIdentity()
	if backend.activeWatches() != 1 {
		t.Fatalf("identity cancel stopped the shared probe (active=%d)", backend.activeWatches())
	}
	cancelSession()
	waitForWatch(t, "shared probe stop", func() bool { return backend.activeWatches() == 0 })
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

	wake, cancel := st.SubscribeIdentityEvents(tenant)
	defer cancel()
	waitForWatch(t, "initial probe", func() bool { return backend.activeWatches() == 1 })

	st.watchMu.Lock()
	first := st.watchTenants[tenant]
	st.watchMu.Unlock()
	if first == nil || first.stop == nil {
		t.Fatal("the first subscription did not publish a stoppable probe entry")
	}
	// Kill the probe the way a failed data_version read does: the adapter closes
	// wake and the store's fanout goroutine exits. No subscriber canceled.
	first.stop()

	waitForWatch(t, "replacement probe for the live subscriber", func() bool {
		st.watchMu.Lock()
		current := st.watchTenants[tenant]
		st.watchMu.Unlock()
		return current != nil && current != first && !current.dead && backend.activeWatches() == 1
	})

	stB := openSQLiteTestStore(t, control)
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

	// A later subscriber also recovers: cancel the replacement, then subscribe
	// again and prove a fresh probe fires.
	cancel()
	waitForWatch(t, "replacement probe stop", func() bool {
		return backend.activeWatches() == 0 && st.watchTenantCount() == 0
	})
	again, cancelAgain := st.SubscribeIdentityEvents(tenant)
	defer cancelAgain()
	waitForWatch(t, "fresh probe for a later subscriber", func() bool { return backend.activeWatches() == 1 })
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
