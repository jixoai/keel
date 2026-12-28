package store

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
)

func openFreezeStore(t *testing.T) (*Store, uuid.UUID, uuid.UUID, string) {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "freeze.db")
	st, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + path})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant, session := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "freeze"); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	return st, tenant, session, path
}

func freezeOpts(actor uuid.UUID, scope, reason string) SessionFreezeOptions {
	return SessionFreezeOptions{
		Freeze:         true,
		ActorAccountID: actor,
		Scope:          scope,
		Reason:         reason,
		Now:            time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC),
	}
}

func TestSessionFreezeRoundTripAndIdempotentEvents(t *testing.T) {
	ctx := context.Background()
	st, tenant, session, _ := openFreezeStore(t)
	actor := uuid.New()
	wake, cancel := st.SubscribeSessionEvents(tenant, session)
	defer cancel()
	waitForWatch(t, "cdc session watcher", func() bool { return sqliteBackendOf(t, st).cdcActiveWatches() == 1 })
	drainStartupWake(t, wake)

	state, changed, err := st.SetSessionFrozen(ctx, tenant, session, freezeOpts(actor, "all", "handoff"))
	if err != nil || !changed {
		t.Fatalf("freeze: changed=%v err=%v", changed, err)
	}
	select {
	case <-wake:
	case <-time.After(3 * time.Second):
		t.Fatal("freeze did not wake the session-event cdc subscriber")
	}
	if !state.Frozen() || state.FrozenByAccountID == nil || *state.FrozenByAccountID != actor ||
		state.FrozenByScope != "all" || state.FreezeReason != "handoff" {
		t.Fatalf("freeze state = %+v", state)
	}
	events, err := st.LoadEvents(ctx, tenant, session, 0, 10)
	if err != nil || len(events) != 1 || events[0].Kind != EventSessionFrozen {
		t.Fatalf("events = %+v err=%v", events, err)
	}
	var payload map[string]any
	if err := json.Unmarshal(events[0].Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["actorAccountId"] != actor.String() || payload["scope"] != "all" ||
		payload["reason"] != "handoff" || payload["at"] == "" {
		t.Fatalf("freeze payload = %+v", payload)
	}

	// A repeated freeze is a no-op: the original actor/scope/reason stay, and
	// no second event is appended.
	again, changed, err := st.SetSessionFrozen(ctx, tenant, session, freezeOpts(uuid.New(), "own", "different"))
	if err != nil || changed {
		t.Fatalf("repeat freeze: changed=%v err=%v", changed, err)
	}
	if again.FrozenByAccountID == nil || *again.FrozenByAccountID != actor || again.FreezeReason != "handoff" {
		t.Fatalf("repeat freeze changed the record: %+v", again)
	}
	if events, _ := st.LoadEvents(ctx, tenant, session, 0, 10); len(events) != 1 {
		t.Fatalf("repeat freeze appended an event: %d", len(events))
	}

	unfreeze := freezeOpts(actor, "all", "recovered")
	unfreeze.Freeze = false
	var sawScope string
	unfreeze.AuthorizeUnfreeze = func(recorded string) error {
		sawScope = recorded
		return nil
	}
	state, changed, err = st.SetSessionFrozen(ctx, tenant, session, unfreeze)
	if err != nil || !changed || state.Frozen() {
		t.Fatalf("unfreeze: state=%+v changed=%v err=%v", state, changed, err)
	}
	if sawScope != "all" {
		t.Fatalf("unfreeze callback scope = %q, want all", sawScope)
	}
	events, _ = st.LoadEvents(ctx, tenant, session, 0, 10)
	if len(events) != 2 || events[1].Kind != EventSessionUnfrozen {
		t.Fatalf("unfreeze events = %+v", events)
	}
	select {
	case <-wake:
	case <-time.After(3 * time.Second):
		t.Fatal("unfreeze did not wake the session-event cdc subscriber")
	}
	// Repeated unfreeze is also a no-op.
	unfreeze.AuthorizeUnfreeze = func(string) error {
		t.Fatal("unfreeze callback ran for an already-unfrozen session")
		return nil
	}
	if _, changed, err := st.SetSessionFrozen(ctx, tenant, session, unfreeze); err != nil || changed {
		t.Fatalf("repeat unfreeze: changed=%v err=%v", changed, err)
	}
}

func TestSessionFreezeProjectionNamesActor(t *testing.T) {
	ctx := context.Background()
	st, tenant, session, _ := openFreezeStore(t)
	actor := uuid.New()
	if _, err := st.CreateAccount(ctx, AccountRecord{
		TenantID: tenant, ID: actor, Username: "freezer", DisplayName: "冻结管理员", Kind: "human",
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.SetSessionFrozen(ctx, tenant, session, freezeOpts(actor, "own", "交接")); err != nil {
		t.Fatal(err)
	}
	state, err := st.ReadSessionFreezeProjection(ctx, tenant, session)
	if err != nil {
		t.Fatal(err)
	}
	if state.FrozenByDisplayName != "冻结管理员" {
		t.Fatalf("display name = %q, want 冻结管理员", state.FrozenByDisplayName)
	}
}

func TestSessionFreezeUnfreezeAuthorityCallback(t *testing.T) {
	ctx := context.Background()
	st, tenant, session, _ := openFreezeStore(t)
	actor := uuid.New()
	if _, _, err := st.SetSessionFrozen(ctx, tenant, session, freezeOpts(actor, "all", "admin lock")); err != nil {
		t.Fatal(err)
	}
	denied := errors.New("scope too narrow")
	unfreeze := freezeOpts(actor, "own", "try")
	unfreeze.Freeze = false
	unfreeze.AuthorizeUnfreeze = func(recorded string) error {
		if recorded != "all" {
			t.Fatalf("recorded scope = %q", recorded)
		}
		return denied
	}
	if _, _, err := st.SetSessionFrozen(ctx, tenant, session, unfreeze); !errors.Is(err, denied) {
		t.Fatalf("unfreeze error = %v, want authority refusal", err)
	}
	state, _ := st.ReadSessionWriteState(ctx, tenant, session)
	if !state.Frozen() {
		t.Fatal("refused unfreeze cleared the lock")
	}
	events, _ := st.LoadEvents(ctx, tenant, session, 0, 10)
	if len(events) != 1 {
		t.Fatalf("refused unfreeze wrote an event: %d", len(events))
	}
}

func TestSessionFreezeRowAndEventAreAtomic(t *testing.T) {
	ctx := context.Background()
	st, tenant, session, _ := openFreezeStore(t)
	if _, err := st.AppendEvent(ctx, tenant, session, EventUserMessage, map[string]any{"text": "seed"}); err != nil {
		t.Fatal(err)
	}
	// Force the next freeze event onto the existing seq 1. The insert must
	// violate the event primary key and roll the row update back with it.
	tx, err := st.BeginTenantTransaction(ctx, tenant)
	if err != nil {
		t.Fatal(err)
	}
	// The next.commit uses next_seq; writing 1 makes it collide with the seed
	// event appended below (seq 1).
	if _, err := tx.Exec(ctx, `UPDATE sessions SET next_seq = 1 WHERE tenant_id = ?1 AND session_id = ?2`,
		tenant.String(), session.String()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.SetSessionFrozen(ctx, tenant, session, freezeOpts(uuid.New(), "own", "must roll back")); err == nil {
		t.Fatal("freeze unexpectedly succeeded")
	}
	state, err := st.ReadSessionWriteState(ctx, tenant, session)
	if err != nil {
		t.Fatal(err)
	}
	if state.Frozen() {
		t.Fatal("row changed even though its event insert failed")
	}
	events, _ := st.LoadEvents(ctx, tenant, session, 0, 10)
	if len(events) != 1 || events[0].Kind != EventUserMessage {
		t.Fatalf("event log diverged: %+v", events)
	}
}

func TestSessionFreezeSurvivesReopen(t *testing.T) {
	ctx := context.Background()
	st, tenant, session, path := openFreezeStore(t)
	actor := uuid.New()
	if _, _, err := st.SetSessionFrozen(ctx, tenant, session, freezeOpts(actor, "tenant", "restart")); err != nil {
		t.Fatal(err)
	}
	st.Close()

	reopened, err := Open(ctx, Config{Backend: BackendSQLite, DSN: "sqlite:" + path})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(reopened.Close)
	state, err := reopened.ReadSessionWriteState(ctx, tenant, session)
	if err != nil {
		t.Fatal(err)
	}
	if !state.Frozen() || state.FrozenByAccountID == nil || *state.FrozenByAccountID != actor ||
		state.FrozenByScope != "tenant" || state.FreezeReason != "restart" {
		t.Fatalf("state after reopen = %+v", state)
	}
}
