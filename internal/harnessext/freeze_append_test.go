package harnessext_test

// Freeze coverage for the turn-append seam (change keel-session-freeze, P0).
//
// Bot invoke, team start, trigger fire, super-agent delivery and sub-agent
// spawn/fork all append a user.message through harnessext.TurnStarter.StartTurn.
// The archived/frozen refusal lives there, so these paths are refused without
// each route carrying its own session.write check. The tests are SQLite-backed
// so they run on every CI platform (issue #749 removed the PostgreSQL harness
// and its KEEL_TEST_DSN gate; a skip is not coverage).

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/harnessext"
	"github.com/jixoai/keel/internal/kernel"
	"github.com/jixoai/keel/internal/sessionstate"
	"github.com/jixoai/keel/internal/store"
)

// appendSeamStore opens a SQLite store with one tenant/session pair.
func appendSeamStore(t *testing.T) (*store.Store, uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "append-seam.db"),
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	tenant, session := uuid.New(), uuid.New()
	if err := st.CreateTenant(ctx, tenant, "append-seam"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, tenant, session); err != nil {
		t.Fatal(err)
	}
	return st, tenant, session
}

// appendSeamStarter wires the real starter over the real store, exactly as
// cmd/keel does (Writes = the store).
func appendSeamStarter(st *store.Store, commit kernel.Committer) *harnessext.TurnStarter {
	starter := harnessext.NewTurnStarter(storeGate{st}, commit, nil, testLogger())
	starter.Writes = st
	return starter
}

type storeGate struct{ st *store.Store }

func (g storeGate) CreateSession(ctx context.Context, tenantID, sessionID uuid.UUID) error {
	return g.st.CreateSession(ctx, tenantID, sessionID)
}
func (g storeGate) SessionOwner(ctx context.Context, tenantID, sessionID uuid.UUID) (string, bool, error) {
	return g.st.SessionOwner(ctx, tenantID, sessionID)
}

type countingCommitter struct{ commits int }

func (c *countingCommitter) Commit(_ context.Context, request kernel.CommitRequest) (kernel.Receipt, error) {
	c.commits++
	return kernel.Receipt{Seq: int64(c.commits), Kind: request.Kind}, nil
}

func (c *countingCommitter) Lookup(context.Context, kernel.Scope, kernel.KeyRef) (kernel.Receipt, bool, error) {
	return kernel.Receipt{}, false, nil
}

// TestStartTurnRefusesAppendToFrozenSession is the seam-level negative control:
// every append path shares this call, so the frozen refusal cannot depend on
// which capability key authorized the request.
func TestStartTurnRefusesAppendToFrozenSession(t *testing.T) {
	for _, archived := range []bool{false, true} {
		name := "frozen"
		if archived {
			name = "archived"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			st, tenant, session := appendSeamStore(t)
			if archived {
				if found, err := st.ArchiveSession(ctx, tenant, session); err != nil || !found {
					t.Fatalf("archive: found=%v err=%v", found, err)
				}
			}
			if _, _, err := st.SetSessionFrozen(ctx, tenant, session, store.SessionFreezeOptions{
				Freeze: true, ActorAccountID: uuid.New(), Scope: "own", Reason: "seam", Now: time.Now().UTC(),
			}); err != nil {
				t.Fatal(err)
			}
			committer := &countingCommitter{}
			starter := appendSeamStarter(st, committer)
			_, err := starter.StartTurn(ctx, harnessext.StartTurnRequest{
				TenantID: tenant, SessionID: session, Text: "append", RequestID: "seam-1",
			})
			if err == nil {
				t.Fatal("append to a read-only session succeeded")
			}
			want := sessionstate.ErrSessionFrozen
			if archived {
				want = sessionstate.ErrSessionArchived
			}
			if !errors.Is(err, want) {
				t.Fatalf("append error = %v, want %v", err, want)
			}
			if committer.commits != 0 {
				t.Fatalf("commits = %d, want 0 (nothing may be written)", committer.commits)
			}
			events, err := st.LoadEvents(ctx, tenant, session, 0, 10)
			if err != nil {
				t.Fatal(err)
			}
			for _, event := range events {
				if event.Kind == string(kernel.KindUserMessage) {
					t.Fatalf("frozen session gained a turn: %+v", event)
				}
			}
		})
	}
}

// TestStartTurnCreatesANewSession: a fresh id is creation, not an append, and
// must still work (refusing it would break bot invoke's first call).
func TestStartTurnCreatesANewSession(t *testing.T) {
	ctx := context.Background()
	st, tenant, _ := appendSeamStore(t)
	committer := &countingCommitter{}
	starter := appendSeamStarter(st, committer)
	result, err := starter.StartTurn(ctx, harnessext.StartTurnRequest{
		TenantID: tenant, Text: "first", RequestID: "seam-new",
	})
	if err != nil {
		t.Fatalf("new session turn: %v", err)
	}
	if committer.commits != 1 || result.SessionID == uuid.Nil {
		t.Fatalf("commits=%d session=%s", committer.commits, result.SessionID)
	}
}

// TestTriggerFireRefusesPinnedFrozenSession covers the trigger path end to
// end: a trigger pinned to a frozen session must refuse the fire and leave the
// ledger untouched.
func TestTriggerFireRefusesPinnedFrozenSession(t *testing.T) {
	ctx := context.Background()
	st, tenant, session := appendSeamStore(t)
	if _, _, err := st.SetSessionFrozen(ctx, tenant, session, store.SessionFreezeOptions{
		Freeze: true, ActorAccountID: uuid.New(), Scope: "own", Reason: "trigger", Now: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	committer := &countingCommitter{}
	starter := appendSeamStarter(st, committer)
	engine := harnessext.NewTriggerEngine(harnessext.TriggerEngineOptions{
		Starter: starter,
		Logger:  testLogger(),
		Bots:    appendSeamBots{st: st},
		Ownership: appendSeamOwnership{
			st: st,
		},
	})
	t.Cleanup(engine.Close)
	botID, accountID := appendSeamBot(t, st, tenant)
	if _, err := engine.Register(harnessext.TriggerSpec{
		ID: "pinned", Kind: harnessext.TriggerWebhook, TenantID: tenant.String(),
		Prompt: "fire me", Enabled: true, BotID: botID, SessionID: session.String(),
	}); err != nil {
		t.Fatalf("register trigger: %v", err)
	}
	result, err := engine.Fire(ctx, "pinned", tenant, harnessext.FireRequest{
		IdempotencyKey: "fire-1", Reason: "manual", CreatedByAccountID: accountID,
	})
	if err == nil {
		t.Fatalf("fire onto a frozen pinned session succeeded: %+v", result)
	}
	if !strings.Contains(err.Error(), "frozen") && !errors.Is(err, sessionstate.ErrSessionFrozen) {
		t.Fatalf("fire error = %v, want the frozen refusal", err)
	}
	if committer.commits != 0 {
		t.Fatalf("commits = %d, want 0", committer.commits)
	}
	events, _ := st.LoadEvents(ctx, tenant, session, 0, 20)
	for _, event := range events {
		if event.Kind == string(kernel.KindUserMessage) {
			t.Fatalf("frozen trigger session gained a turn: %+v", event)
		}
	}
}

type appendSeamBots struct{ st *store.Store }

func (b appendSeamBots) ResolveTriggerBot(ctx context.Context, tenantID uuid.UUID, botID string) (harnessext.TriggerBot, error) {
	record, err := b.st.GetBot(ctx, tenantID, botID)
	if err != nil {
		return harnessext.TriggerBot{}, harnessext.ErrTriggerBotMissing
	}
	profile, err := b.st.GetProfile(ctx, tenantID, record.ProfileID)
	if err != nil {
		return harnessext.TriggerBot{}, harnessext.ErrTriggerBotMissing
	}
	return harnessext.TriggerBot{TenantID: tenantID, BotID: record.ID, AccountID: profile.AccountID}, nil
}

type appendSeamOwnership struct{ st *store.Store }

func (o appendSeamOwnership) CreateOwnedSession(ctx context.Context, ownership harnessext.TriggerSessionOwnership) error {
	return o.st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID:           ownership.TenantID,
		SessionID:          ownership.SessionID,
		BotID:              ownership.BotID,
		AccountID:          ownership.AccountID,
		CreatedByAccountID: ownership.CreatedByAccountID,
		TeamBotID:          ownership.TeamBotID,
	})
}

// appendSeamBot creates one account/profile/role/bot tuple and returns the bot
// handle plus its owning account.
func appendSeamBot(t *testing.T, st *store.Store, tenant uuid.UUID) (string, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	account, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "seam-" + tenant.String()[:8],
		DisplayName: "Seam", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	role, err := st.CreateRole(ctx, store.RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "Seam"})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := st.CreateProfile(ctx, store.ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: account.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	bot, err := st.CreateBot(ctx, store.BotRecord{
		TenantID: tenant, ID: "seam-bot-" + tenant.String()[:8], Name: "Seam",
		ProfileID: profile.ID, ModelKind: "text",
		DefaultModel: []byte(`{"providerId":"p","modelId":"m"}`),
		Harness:      []byte(`{"tools":[]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	return bot.ID, account.ID
}
