package main

// SQLite negative control for the #715 review P0 on POST /v1/sessions: a
// caller holding bot.invoke (or session.write on the collection) must not be
// able to attach an existing victim session to their Bot or create an
// account-owned session reusing a victim's sessionId. The serve callbacks
// (newSessionOwner / newAccountSessionOwner) refuse before the store write.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/auth"
	"github.com/jixoai/keel/internal/httpapi"
	"github.com/jixoai/keel/internal/store"
)

func TestSessionOwnerSuppliedVictimSessionIDRefusedSQLite(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	tenant := uuid.New()
	if err := st.CreateTenant(ctx, tenant, "owner-guard-"+tenant.String()[:8]); err != nil {
		t.Fatal(err)
	}
	makeAccount := func(name, kind string) store.AccountRecord {
		t.Helper()
		account, err := st.CreateAccount(ctx, store.AccountRecord{
			TenantID: tenant, ID: uuid.New(), Username: name + "-" + tenant.String()[:8],
			DisplayName: name, Kind: kind,
		})
		if err != nil {
			t.Fatal(err)
		}
		return account
	}
	owner, attacker := makeAccount("owner", "human"), makeAccount("attacker", "human")
	role, err := st.CreateRole(ctx, store.RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "Role"})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := st.CreateProfile(ctx, store.ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: owner.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	bot, err := st.CreateBotWithOwner(ctx, store.BotRecord{
		TenantID: tenant, ID: "guard-bot", Name: "Guard", ProfileID: profile.ID,
		ModelKind: "text", DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness: json.RawMessage(`{"tools":[],"context":{"permissions":[]}}`),
	}, owner.ID, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Attacker holds bot.invoke on the bot (viewer) and session.write on the
	// collection, but no relation to the victim session.
	for _, grant := range []struct {
		accountID uuid.UUID
		key       string
	}{
		{attacker.ID, access.KeyBotInvoke},
		{attacker.ID, access.KeySessionWrite},
		{owner.ID, access.KeyBotInvoke},
		{owner.ID, access.KeySessionWrite},
	} {
		if _, err := st.CreatePermissionGrant(ctx, store.PermissionGrantRecord{
			TenantID: tenant, ID: uuid.New(), SubjectType: store.PermissionSubjectAccount,
			SubjectID: grant.accountID, PermissionKey: grant.key,
			Scope: string(access.ScopeTenant), GrantedBy: owner.ID,
		}); err != nil {
			t.Fatalf("grant %s: %v", grant.key, err)
		}
	}
	if _, err := st.PutResourceRelation(ctx, store.ResourceRelation{
		TenantID: tenant, ResourceType: "bot", ResourceID: bot.ID,
		Relation: store.RelationViewer, SubjectType: store.RelationSubjectAccount,
		SubjectID: attacker.ID.String(), CreatedBy: owner.ID,
	}); err != nil {
		t.Fatal(err)
	}
	bridge, err := accesswire.NewBridge(st, nil)
	if err != nil {
		t.Fatal(err)
	}
	ownerCtx := auth.WithPrincipal(ctx, auth.Principal{Kind: auth.PrincipalHuman, TenantID: tenant, AccountID: owner.ID})
	attackerCtx := auth.WithPrincipal(ctx, auth.Principal{Kind: auth.PrincipalHuman, TenantID: tenant, AccountID: attacker.ID})

	victimSession := uuid.New()
	if err := st.CreateOwnedSession(ctx, store.SessionOwnership{
		TenantID: tenant, SessionID: victimSession, BotID: bot.ID,
		AccountID: owner.ID, CreatedByAccountID: owner.ID,
	}); err != nil {
		t.Fatal(err)
	}
	owned := newSessionOwner(st, bridge)
	var ownerErr *httpapi.SessionOwnerError

	// Attacker supplies the victim's sessionId with the Bot path: 403, and the
	// victim's ownership / relations are unchanged.
	if err := owned(attackerCtx, tenant, victimSession, bot.ID); !errors.As(err, &ownerErr) ||
		ownerErr.Status != http.StatusForbidden {
		t.Fatalf("attacker bot-owned supplied victim = %v, want 403", err)
	}
	if held, err := st.HasResourceRelation(ctx, tenant, "session", victimSession.String(),
		store.RelationEditor, store.RelationSubjectAccount, attacker.ID.String()); err != nil || held {
		t.Fatalf("attacker editor relation after refused create = %v err=%v, want false", held, err)
	}
	ownership, err := st.GetSessionOwnership(ctx, tenant, victimSession)
	if err != nil || ownership.CreatedByAccountID != owner.ID || ownership.AccountID != owner.ID {
		t.Fatalf("victim ownership after refused create = %+v err=%v", ownership, err)
	}
	// A fresh id still creates under attacker as creator (owner stays owner).
	fresh := uuid.New()
	if err := owned(attackerCtx, tenant, fresh, bot.ID); err != nil {
		t.Fatalf("fresh bot-owned create: %v", err)
	}
	if ownership, err := st.GetSessionOwnership(ctx, tenant, fresh); err != nil ||
		ownership.CreatedByAccountID != attacker.ID || ownership.AccountID != owner.ID {
		t.Fatalf("fresh ownership = %+v err=%v", ownership, err)
	}
	// The owner can reuse its own session.
	if err := owned(ownerCtx, tenant, victimSession, bot.ID); err != nil {
		t.Fatalf("owner repeat of own session: %v", err)
	}

	// Account-owned create path (no botId) also refuses a foreign supplied id.
	accountOwned := newAccountSessionOwner(st, bridge)
	if err := accountOwned(attackerCtx, tenant, victimSession); !errors.As(err, &ownerErr) ||
		ownerErr.Status != http.StatusForbidden {
		t.Fatalf("attacker account-owned supplied victim = %v, want 403", err)
	}
	if sessionOwner, found, err := st.SessionOwnerAccount(ctx, tenant, victimSession); err != nil || !found || sessionOwner != owner.ID {
		t.Fatalf("victim owner after refused account create = %s/%v err=%v", sessionOwner, found, err)
	}
	if err := accountOwned(attackerCtx, tenant, uuid.New()); err != nil {
		t.Fatalf("fresh account-owned create: %v", err)
	}
}
