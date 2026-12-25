package store

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func TestCreateOwnedSessionWritesOwnershipAndOwnerRelation(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, _, bot := identityFixture(t, st)
	sessionID := uuid.New()
	ownership := SessionOwnership{
		TenantID: account.TenantID, SessionID: sessionID, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}
	if err := st.CreateOwnedSession(ctx, ownership); err != nil {
		t.Fatalf("CreateOwnedSession: %v", err)
	}
	got, err := st.GetSessionOwnership(ctx, account.TenantID, sessionID)
	if err != nil {
		t.Fatalf("GetSessionOwnership: %v", err)
	}
	if got.BotID != bot.ID || got.AccountID != account.ID || got.CreatedByAccountID != account.ID {
		t.Fatalf("ownership = %+v", got)
	}
	holder, err := st.HasResourceRelation(ctx, account.TenantID, "session", sessionID.String(),
		RelationOwner, RelationSubjectAccount, account.ID.String())
	if err != nil {
		t.Fatalf("HasResourceRelation: %v", err)
	}
	if !holder {
		t.Fatal("owner relation missing")
	}
	// Idempotent: repeating the same ownership is a success.
	if err := st.CreateOwnedSession(ctx, ownership); err != nil {
		t.Fatalf("repeat CreateOwnedSession: %v", err)
	}
}

func TestCreateOwnedSessionRejectsConflicts(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, _, bot := identityFixture(t, st)

	// A second account that does not own the bot.
	other, err := st.CreateAccount(ctx, AccountRecord{
		TenantID: account.TenantID, ID: uuid.New(), Username: "other-" + account.Username,
		DisplayName: "Other", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: account.TenantID, SessionID: uuid.New(), BotID: bot.ID,
		AccountID: other.ID, CreatedByAccountID: other.ID,
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("wrong account err = %v, want ErrConflict", err)
	}

	// A live session cannot be re-owned.
	sessionID := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: account.TenantID, SessionID: sessionID, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: account.TenantID, SessionID: sessionID, BotID: bot.ID,
		AccountID: other.ID, CreatedByAccountID: other.ID,
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("re-own err = %v, want ErrConflict", err)
	}

	// An archived bot refuses a new session; the existing one is untouched.
	if err := st.ArchiveBot(ctx, account.TenantID, bot.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: account.TenantID, SessionID: uuid.New(), BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("archived bot err = %v, want ErrConflict", err)
	}
	if _, err := st.GetSessionOwnership(ctx, account.TenantID, sessionID); err != nil {
		t.Fatalf("existing session lost after archived refusal: %v", err)
	}

	// A missing bot is ErrNotFound, not a new row.
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: account.TenantID, SessionID: uuid.New(), BotID: "nope",
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing bot err = %v, want ErrNotFound", err)
	}
}

func TestCreateOwnedSessionTeamBotSnapshot(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, _, bot := identityFixture(t, st)
	team, err := st.CreateTeamBot(ctx, TeamBotRecord{
		TenantID: account.TenantID, ID: "team-" + account.Username, Name: "Team",
		Mission: "ship", Roster: []byte(`[{"botId":"` + bot.ID + `","role":"captain"}]`),
		Revision: 1, ContentHash: "hash",
	})
	if err != nil {
		t.Fatal(err)
	}
	sessionID := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: account.TenantID, SessionID: sessionID, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID, TeamBotID: team.ID,
	}); err != nil {
		t.Fatalf("CreateOwnedSession: %v", err)
	}
	got, err := st.GetSessionOwnership(ctx, account.TenantID, sessionID)
	if err != nil || got.TeamBotID != team.ID {
		t.Fatalf("team snapshot = %+v err=%v", got, err)
	}
	if err := st.ArchiveTeamBot(ctx, account.TenantID, team.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: account.TenantID, SessionID: uuid.New(), BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID, TeamBotID: team.ID,
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("archived team err = %v, want ErrConflict", err)
	}
}

func TestCreateOwnedSessionClaimsAnUnownedSession(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, _, bot := identityFixture(t, st)
	sessionID := uuid.New()
	// The pre-A4 create path writes a tenant session with no owner columns.
	if err := st.CreateSession(ctx, account.TenantID, sessionID); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: account.TenantID, SessionID: sessionID, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatalf("claim unowned session: %v", err)
	}
	got, err := st.GetSessionOwnership(ctx, account.TenantID, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if got.BotID != bot.ID || got.AccountID != account.ID || got.CreatedByAccountID != account.ID {
		t.Fatalf("claimed ownership = %+v", got)
	}
	// A claimed session cannot be re-owned by another account.
	other, err := st.CreateAccount(ctx, AccountRecord{
		TenantID: account.TenantID, ID: uuid.New(), Username: "claim-other-" + account.Username,
		DisplayName: "Other", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: account.TenantID, SessionID: sessionID, BotID: bot.ID,
		AccountID: other.ID, CreatedByAccountID: other.ID,
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("re-own claimed session err = %v, want ErrConflict", err)
	}
}

// TestCreateSessionLikeParentInheritsOwner pins the sub-agent spawn/fork
// contract: a child session gets the parent's Bot/account ownership and the
// same owner relation, so its single-resource routes authorize like the
// parent's. A legacy account-owned parent is inherited through its relation.
func TestCreateSessionLikeParentInheritsOwner(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, _, bot := identityFixture(t, st)

	parent := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: account.TenantID, SessionID: parent, BotID: bot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatal(err)
	}
	child := uuid.New()
	if err := st.CreateSessionLikeParent(ctx, account.TenantID, parent, child); err != nil {
		t.Fatalf("inherit owned parent: %v", err)
	}
	got, err := st.GetSessionOwnership(ctx, account.TenantID, child)
	if err != nil {
		t.Fatal(err)
	}
	if got.BotID != bot.ID || got.AccountID != account.ID {
		t.Fatalf("child ownership = %+v, want bot %q account %s", got, bot.ID, account.ID)
	}
	holder, err := st.HasResourceRelation(ctx, account.TenantID, "session", child.String(),
		RelationOwner, RelationSubjectAccount, account.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	if !holder {
		t.Fatal("child owner relation missing")
	}

	// Legacy account-owned parent: no bot columns, only the owner relation.
	legacy := uuid.New()
	if err := st.CreateAccountOwnedSession(ctx, account.TenantID, legacy, account.ID); err != nil {
		t.Fatal(err)
	}
	legacyChild := uuid.New()
	if err := st.CreateSessionLikeParent(ctx, account.TenantID, legacy, legacyChild); err != nil {
		t.Fatalf("inherit legacy parent: %v", err)
	}
	holder, err = st.HasResourceRelation(ctx, account.TenantID, "session", legacyChild.String(),
		RelationOwner, RelationSubjectAccount, account.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	if !holder {
		t.Fatal("legacy child owner relation missing")
	}

	// A session with no ownership and no owner relation cannot have a child: the
	// child's owner would be unknowable.
	orphan := uuid.New()
	if err := st.CreateSession(ctx, account.TenantID, orphan); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSessionLikeParent(ctx, account.TenantID, orphan, uuid.New()); !errors.Is(err, ErrConflict) {
		t.Fatalf("orphan parent err = %v, want ErrConflict", err)
	}
}

// TestCreateSpawnedSessionOwnsTheMemberBot pins the delegation ownership
// contract: a spawn naming a member Bot creates a child owned by that Bot's
// Profile Account (so the member's tools run under its own Account ∩ Harness),
// while the team mission snapshot and the original initiator are preserved.
// A bindingless spawn still inherits the parent.
func TestCreateSpawnedSessionOwnsTheMemberBot(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	parentAccount, role, _, parentBot := identityFixture(t, st)

	memberAccount, err := st.CreateAccount(ctx, AccountRecord{
		TenantID: parentAccount.TenantID, ID: uuid.New(),
		Username:    "member-" + parentAccount.TenantID.String()[:8],
		DisplayName: "Member", Kind: "bot",
	})
	if err != nil {
		t.Fatal(err)
	}
	memberProfile, err := st.CreateProfile(ctx, ProfileRecord{
		TenantID: parentAccount.TenantID, ID: uuid.New(), AccountID: memberAccount.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	memberBot, err := st.CreateBot(ctx, BotRecord{
		TenantID: parentAccount.TenantID, ID: "member-bot-" + parentAccount.TenantID.String()[:8],
		Name: "Member Bot", ProfileID: memberProfile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"magpie","modelId":"qwen"}`),
		Harness:      json.RawMessage(`{"tools":[],"context":{"permissions":["session.read"]}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	team, err := st.CreateTeamBot(ctx, TeamBotRecord{
		TenantID: parentAccount.TenantID, ID: "team-" + parentAccount.TenantID.String()[:8],
		Name: "Team", Mission: "ship",
		Roster:   []byte(`[{"botId":"` + parentBot.ID + `","role":"captain"},{"botId":"` + memberBot.ID + `","role":"member"}]`),
		Revision: 1, ContentHash: "hash",
	})
	if err != nil {
		t.Fatal(err)
	}
	parent := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: parentAccount.TenantID, SessionID: parent, BotID: parentBot.ID,
		AccountID: parentAccount.ID, CreatedByAccountID: parentAccount.ID, TeamBotID: team.ID,
	}); err != nil {
		t.Fatal(err)
	}

	child := uuid.New()
	if err := st.CreateSpawnedSession(ctx, parentAccount.TenantID, parent, child, memberBot.ID); err != nil {
		t.Fatalf("CreateSpawnedSession: %v", err)
	}
	got, err := st.GetSessionOwnership(ctx, parentAccount.TenantID, child)
	if err != nil {
		t.Fatal(err)
	}
	if got.BotID != memberBot.ID || got.AccountID != memberAccount.ID {
		t.Fatalf("child ownership = %+v, want member bot %q account %s", got, memberBot.ID, memberAccount.ID)
	}
	if got.CreatedByAccountID != parentAccount.ID {
		t.Fatalf("child created-by = %s, want the original initiator %s", got.CreatedByAccountID, parentAccount.ID)
	}
	if got.TeamBotID != team.ID {
		t.Fatalf("child team snapshot = %q, want %q", got.TeamBotID, team.ID)
	}
	holder, err := st.HasResourceRelation(ctx, parentAccount.TenantID, "session", child.String(),
		RelationOwner, RelationSubjectAccount, memberAccount.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	if !holder {
		t.Fatal("member owner relation missing")
	}
	if held, err := st.HasResourceRelation(ctx, parentAccount.TenantID, "session", child.String(),
		RelationOwner, RelationSubjectAccount, parentAccount.ID.String()); err != nil {
		t.Fatal(err)
	} else if held {
		t.Fatal("the parent account must not own the member's child session")
	}
	// The delegating account can observe the child (the run DAG), but as a
	// viewer, never as the owner.
	if visible, err := st.HasResourceRelation(ctx, parentAccount.TenantID, "session", child.String(),
		RelationViewer, RelationSubjectAccount, parentAccount.ID.String()); err != nil {
		t.Fatal(err)
	} else if !visible {
		t.Fatal("the parent account viewer relation on the child is missing")
	}

	// A bindingless spawn keeps the parent's ownership.
	plain := uuid.New()
	if err := st.CreateSpawnedSession(ctx, parentAccount.TenantID, parent, plain, ""); err != nil {
		t.Fatalf("bindingless spawn: %v", err)
	}
	plainOwner, err := st.GetSessionOwnership(ctx, parentAccount.TenantID, plain)
	if err != nil {
		t.Fatal(err)
	}
	if plainOwner.BotID != parentBot.ID || plainOwner.AccountID != parentAccount.ID {
		t.Fatalf("bindingless child ownership = %+v, want parent %q/%s", plainOwner, parentBot.ID, parentAccount.ID)
	}

	// A missing member Bot is refused before a child row exists.
	if err := st.CreateSpawnedSession(ctx, parentAccount.TenantID, parent, uuid.New(), "missing-bot"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing member err = %v, want ErrNotFound", err)
	}
}

// assertDecisionModelBotOwnershipRefused pins the shared ownership seam: every
// producer that creates a session owned by a Bot (generic create, trigger fire,
// sub-agent spawn, inherited child) must refuse a decision model before any
// session row is written, while a text Bot keeps working.
func assertDecisionModelBotOwnershipRefused(t *testing.T, st *Store, account AccountRecord, textBot, decisionBot BotRecord) {
	t.Helper()
	ctx := context.Background()
	tenant := account.TenantID

	// Generic session create and trigger fire both go through CreateOwnedSession.
	refused := uuid.New()
	err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: refused, BotID: decisionBot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	})
	if !errors.Is(err, ErrDecisionModelSessionSubject) {
		t.Fatalf("decision owned session err = %v, want %v", err, ErrDecisionModelSessionSubject)
	}
	if _, err := st.GetSessionOwnership(ctx, tenant, refused); !errors.Is(err, ErrNotFound) {
		t.Fatalf("refused session row = %v, want ErrNotFound", err)
	}

	// The same write for a text Bot is unchanged.
	parent := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: parent, BotID: textBot.ID,
		AccountID: account.ID, CreatedByAccountID: account.ID,
	}); err != nil {
		t.Fatalf("text bot owned session: %v", err)
	}

	// Sub-agent spawn naming the decision member.
	spawned := uuid.New()
	if err := st.CreateSpawnedSession(ctx, tenant, parent, spawned, decisionBot.ID); !errors.Is(err, ErrDecisionModelSessionSubject) {
		t.Fatalf("decision spawn err = %v, want %v", err, ErrDecisionModelSessionSubject)
	}
	if _, err := st.GetSessionOwnership(ctx, tenant, spawned); !errors.Is(err, ErrNotFound) {
		t.Fatalf("refused spawned row = %v, want ErrNotFound", err)
	}

	// Inherit path: the parent's Bot is changed to a decision model after the
	// parent session exists. A new child must still be refused.
	updated, err := st.GetBot(ctx, tenant, textBot.ID)
	if err != nil {
		t.Fatal(err)
	}
	updated.ModelKind = "DECISION"
	if _, err := st.UpdateBot(ctx, updated, false); err != nil {
		t.Fatal(err)
	}
	inherited := uuid.New()
	if err := st.CreateSessionLikeParent(ctx, tenant, parent, inherited); !errors.Is(err, ErrDecisionModelSessionSubject) {
		t.Fatalf("decision inherit err = %v, want %v", err, ErrDecisionModelSessionSubject)
	}
	if _, err := st.GetSessionOwnership(ctx, tenant, inherited); !errors.Is(err, ErrNotFound) {
		t.Fatalf("refused inherited row = %v, want ErrNotFound", err)
	}
}

func TestDecisionModelBotCannotOwnASession(t *testing.T) {
	st := readyTestStore(t)
	ctx := context.Background()
	account, _, profile, textBot := identityFixture(t, st)
	decisionBot, err := st.CreateBot(ctx, BotRecord{
		TenantID: account.TenantID, ID: "decision-session-bot", Name: "Decision",
		ProfileID: profile.ID, ModelKind: "Decision",
		DefaultModel: json.RawMessage(`{"providerId":"magpie","modelId":"qwen"}`),
		Harness:      json.RawMessage(`{"tools":[],"context":{"permissions":[]}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	assertDecisionModelBotOwnershipRefused(t, st, account, textBot, decisionBot)
}

func TestDecisionModelBotCannotOwnASessionSQLite(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "decision-owner.db"))
	ctx := context.Background()
	account, _, profile, textBot := sqliteIdentityFixture(t, st)
	decisionBot, err := st.CreateBot(ctx, BotRecord{
		TenantID: account.TenantID, ID: "decision-session-bot", Name: "Decision",
		ProfileID: profile.ID, ModelKind: "DECISION",
		DefaultModel: json.RawMessage(`{"providerId":"magpie","modelId":"qwen"}`),
		Harness:      json.RawMessage(`{"tools":[],"context":{"permissions":[]}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	assertDecisionModelBotOwnershipRefused(t, st, account, textBot, decisionBot)
}
