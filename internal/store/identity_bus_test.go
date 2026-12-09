package store

// Cross-process identity wakeups (#118). Identity rows (accounts, Bots,
// TeamBots) live in the tenant file; a second Store is the two-process
// topology (its own pools, its own bus, only the file shared). The identity
// stream shares the tenant data_version probe with session SSE.

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

func TestSQLiteCrossStoreIdentityWakeup(t *testing.T) {
	ctx := context.Background()
	control := filepath.Join(t.TempDir(), "control.db")
	stA := openSQLiteTestStore(t, control)
	tenant, _ := mustCreateSQLiteScope(t, stA)
	stB := openSQLiteTestStore(t, control)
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

	// A rolled-back identity write commits nothing, so data_version is unchanged.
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
