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

// TestCreateOwnedSessionGrantsNonOwnerCreatorAccessSQLite pins #715: a session
// created by a human on a Bot owned by another account keeps the Bot's Account
// as the owner (owner relation + account_id) while the human creator receives
// a direct editor relation (never owner) so their own session is visible and
// continuable. The relation's created_by equals the creator's subject id,
// which marks it as a self-grant rather than a share. PG parity lives in
// internal/harnessapi/session_creator_visibility_pg_test.go.
func TestCreateOwnedSessionGrantsNonOwnerCreatorAccessSQLite(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "creator-relation.db"))
	ctx := context.Background()
	account, _, _, bot := sqliteIdentityFixture(t, st)
	tenant := account.TenantID
	makeAccount := func(name string) AccountRecord {
		t.Helper()
		created, err := st.CreateAccount(ctx, AccountRecord{
			TenantID: tenant, ID: uuid.New(), Username: name + "-" + tenant.String()[:8],
			DisplayName: name, Kind: "human",
		})
		if err != nil {
			t.Fatal(err)
		}
		return created
	}
	human, other := makeAccount("creator"), makeAccount("viewer")
	profile, err := st.GetProfile(ctx, tenant, bot.ProfileID)
	if err != nil {
		t.Fatal(err)
	}
	owner := profile.AccountID
	sessionID := uuid.New()
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: sessionID, BotID: bot.ID,
		AccountID: owner, CreatedByAccountID: human.ID,
	}); err != nil {
		t.Fatalf("CreateOwnedSession: %v", err)
	}
	ownership, err := st.GetSessionOwnership(ctx, tenant, sessionID)
	if err != nil {
		t.Fatalf("GetSessionOwnership: %v", err)
	}
	if ownership.AccountID != owner || ownership.CreatedByAccountID != human.ID {
		t.Fatalf("ownership = %+v, want owner %s created_by %s", ownership, owner, human.ID)
	}
	if got, found, err := st.SessionOwnerAccount(ctx, tenant, sessionID); err != nil || !found || got != owner {
		t.Fatalf("SessionOwnerAccount = %s/%v err=%v, want %s", got, found, err, owner)
	}
	if held, err := st.HasResourceRelation(ctx, tenant, "session", sessionID.String(),
		RelationEditor, RelationSubjectAccount, human.ID.String()); err != nil || !held {
		t.Fatalf("creator editor relation = %v err=%v, want true", held, err)
	}
	if held, err := st.HasResourceRelation(ctx, tenant, "session", sessionID.String(),
		RelationOwner, RelationSubjectAccount, human.ID.String()); err != nil || held {
		t.Fatalf("creator owner relation = %v err=%v, want false", held, err)
	}
	relations, err := st.ListResourceRelations(ctx, tenant, "session", sessionID.String(), 0)
	if err != nil {
		t.Fatal(err)
	}
	var editor *ResourceRelation
	for i := range relations {
		if relations[i].Relation == RelationEditor && relations[i].SubjectID == human.ID.String() {
			editor = &relations[i]
		}
	}
	if editor == nil || editor.CreatedBy != human.ID {
		t.Fatalf("creator editor tuple = %+v, want created_by = %s (self-grant marker)", editor, human.ID)
	}
	if held, err := st.HasResourceRelation(ctx, tenant, "session", sessionID.String(),
		RelationViewer, RelationSubjectAccount, other.ID.String()); err != nil || held {
		t.Fatalf("other viewer relation = %v err=%v, want false", held, err)
	}
	// Repeat (idempotent) keeps one viewer/editor tuple.
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: sessionID, BotID: bot.ID,
		AccountID: owner, CreatedByAccountID: human.ID,
	}); err != nil {
		t.Fatalf("repeat CreateOwnedSession: %v", err)
	}
	counts, err := st.ResourceRelationCounts(ctx, tenant, "session", []string{sessionID.String()}, nil)
	if err != nil || counts[sessionID.String()] != 1 {
		t.Fatalf("viewer/editor counts = %v err=%v, want 1", counts, err)
	}
	// Repeat with a different created-by is a conflict and grants nothing: a
	// caller cannot mint an editor relation by re-supplying an existing session.
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: sessionID, BotID: bot.ID,
		AccountID: owner, CreatedByAccountID: other.ID,
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("cross-creator repeat err = %v, want ErrConflict", err)
	}
	if held, err := st.HasResourceRelation(ctx, tenant, "session", sessionID.String(),
		RelationEditor, RelationSubjectAccount, other.ID.String()); err != nil || held {
		t.Fatalf("cross-creator repeat editor relation = %v err=%v, want false", held, err)
	}
}

// TestCreateOwnedSessionClaimGuardsSQLite pins the claim branch: a legacy
// account-owned session (owner relation, null ownership columns) can only be
// claimed by its owner; another account's Bot cannot take it over. A fresh or
// unowned session stays claimable and the claimer keeps editor access.
func TestCreateOwnedSessionClaimGuardsSQLite(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "claim-guards.db"))
	ctx := context.Background()
	account, role, _, _ := sqliteIdentityFixture(t, st)
	tenant := account.TenantID
	makeAccount := func(name, kind string) AccountRecord {
		t.Helper()
		created, err := st.CreateAccount(ctx, AccountRecord{
			TenantID: tenant, ID: uuid.New(), Username: name + "-" + tenant.String()[:8],
			DisplayName: name, Kind: kind,
		})
		if err != nil {
			t.Fatal(err)
		}
		return created
	}
	humanA, humanB := makeAccount("human-a", "human"), makeAccount("human-b", "human")
	botAcct := makeAccount("bot-acct", "bot")
	profile, err := st.CreateProfile(ctx, ProfileRecord{TenantID: tenant, ID: uuid.New(), AccountID: botAcct.ID, RoleID: role.ID})
	if err != nil {
		t.Fatal(err)
	}
	supportBot, err := st.CreateBot(ctx, BotRecord{
		TenantID: tenant, ID: "claim-bot-" + tenant.String()[:8], Name: "Claim Bot",
		ProfileID: profile.ID, ModelKind: "text",
		DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness:      json.RawMessage(`{"tools":[],"context":{"permissions":["session.read"]}}`),
	})
	if err != nil {
		t.Fatal(err)
	}

	// A legacy account-owned session (humanA owns it) cannot be claimed by
	// humanB through the Bot path.
	legacyID := uuid.New()
	if err := st.CreateAccountOwnedSession(ctx, tenant, legacyID, humanA.ID); err != nil {
		t.Fatalf("CreateAccountOwnedSession: %v", err)
	}
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: legacyID, BotID: supportBot.ID,
		AccountID: botAcct.ID, CreatedByAccountID: humanB.ID,
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("foreign claim err = %v, want ErrConflict", err)
	}
	if held, err := st.HasResourceRelation(ctx, tenant, "session", legacyID.String(),
		RelationEditor, RelationSubjectAccount, humanB.ID.String()); err != nil || held {
		t.Fatalf("foreign claim editor relation = %v err=%v, want false", held, err)
	}
	if owner, found, err := st.SessionOwnerAccount(ctx, tenant, legacyID); err != nil || !found || owner != humanA.ID {
		t.Fatalf("legacy owner after refused claim = %s/%v err=%v, want %s", owner, found, err, humanA.ID)
	}
	ownership, err := st.GetSessionOwnership(ctx, tenant, legacyID)
	if err != nil || ownership.BotID != "" || ownership.AccountID != uuid.Nil {
		t.Fatalf("legacy ownership after refused claim = %+v err=%v", ownership, err)
	}

	// The owner can claim it: the Bot Account becomes the owner, the legacy
	// owner becomes the creator editor self-grant (no owner tuple stays).
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: legacyID, BotID: supportBot.ID,
		AccountID: botAcct.ID, CreatedByAccountID: humanA.ID,
	}); err != nil {
		t.Fatalf("owner claim: %v", err)
	}
	if owner, found, err := st.SessionOwnerAccount(ctx, tenant, legacyID); err != nil || !found || owner != botAcct.ID {
		t.Fatalf("owner claim relation = %s/%v err=%v, want %s", owner, found, err, botAcct.ID)
	}
	if held, err := st.HasResourceRelation(ctx, tenant, "session", legacyID.String(),
		RelationEditor, RelationSubjectAccount, humanA.ID.String()); err != nil || !held {
		t.Fatalf("owner claim creator editor = %v err=%v, want true", held, err)
	}
	if held, err := st.HasResourceRelation(ctx, tenant, "session", legacyID.String(),
		RelationOwner, RelationSubjectAccount, humanA.ID.String()); err != nil || held {
		t.Fatalf("owner claim leftover owner tuple = %v err=%v, want false", held, err)
	}

	// A newly claimed unowned entry session still grants its human creator the
	// editor relation while the Bot Account owns it.
	freshID := uuid.New()
	if err := st.CreateSession(ctx, tenant, freshID); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if err := st.CreateOwnedSession(ctx, SessionOwnership{
		TenantID: tenant, SessionID: freshID, BotID: supportBot.ID,
		AccountID: botAcct.ID, CreatedByAccountID: humanB.ID,
	}); err != nil {
		t.Fatalf("fresh claim: %v", err)
	}
	if owner, found, err := st.SessionOwnerAccount(ctx, tenant, freshID); err != nil || !found || owner != botAcct.ID {
		t.Fatalf("fresh claim owner = %s/%v err=%v", owner, found, err)
	}
	if held, err := st.HasResourceRelation(ctx, tenant, "session", freshID.String(),
		RelationEditor, RelationSubjectAccount, humanB.ID.String()); err != nil || !held {
		t.Fatalf("fresh claim editor = %v err=%v, want true", held, err)
	}
	if held, err := st.HasResourceRelation(ctx, tenant, "session", freshID.String(),
		RelationOwner, RelationSubjectAccount, humanB.ID.String()); err != nil || held {
		t.Fatalf("fresh claim creator owner = %v err=%v, want false", held, err)
	}
}
