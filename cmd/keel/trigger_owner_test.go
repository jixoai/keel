package main

// A trigger fires as exactly one Bot. A decision model is a capability endpoint
// (decision_ask), never a session subject, so the resolver must refuse it before
// the fire reaches CreateOwnedSession. The store seam re-checks the same rule in
// the ownership transaction.

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store"
)

func TestTriggerBotResolverRejectsDecisionModel(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, store.Config{
		Backend: store.BackendSQLite,
		DSN:     "sqlite:" + filepath.Join(t.TempDir(), "trigger-owner.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(st.Close)

	tenant := uuid.New()
	if created, err := st.CreateTenantReport(ctx, tenant, "trigger-owner"); err != nil || !created {
		t.Fatalf("create tenant: created=%v err=%v", created, err)
	}
	account, err := st.CreateAccount(ctx, store.AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "trigger-owner-" + tenant.String()[:8],
		DisplayName: "Owner", Kind: "bot",
	})
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	role, err := st.CreateRole(ctx, store.RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "Owner"})
	if err != nil {
		t.Fatalf("create role: %v", err)
	}
	profile, err := st.CreateProfile(ctx, store.ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: account.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	createBot := func(id, kind string) store.BotRecord {
		t.Helper()
		bot, err := st.CreateBot(ctx, store.BotRecord{
			TenantID: tenant, ID: id, Name: id, ProfileID: profile.ID, ModelKind: kind,
			DefaultModel: json.RawMessage(`{"providerId":"p","modelId":"m"}`),
			Harness:      json.RawMessage(`{"tools":[]}`),
		})
		if err != nil {
			t.Fatalf("create bot %s: %v", id, err)
		}
		return bot
	}
	decisionBot := createBot("decision-trigger-bot", "Decision")
	textBot := createBot("text-trigger-bot", "text")

	owner := triggerBotOwner{store: st}
	if _, err := owner.ResolveTriggerBot(ctx, tenant, decisionBot.ID); !errors.Is(err, store.ErrDecisionModelSessionSubject) {
		t.Fatalf("decision trigger resolve = %v, want %v", err, store.ErrDecisionModelSessionSubject)
	}
	resolved, err := owner.ResolveTriggerBot(ctx, tenant, textBot.ID)
	if err != nil {
		t.Fatalf("text trigger resolve: %v", err)
	}
	if resolved.BotID != textBot.ID || resolved.AccountID != account.ID {
		t.Fatalf("resolved = %+v, want bot %q account %s", resolved, textBot.ID, account.ID)
	}
}
