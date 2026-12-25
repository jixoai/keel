package store

// SQLite parity for the guarded relation delete (#204): the keeper's identity
// reads must come from the same transaction as the delete.

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func sqliteOwnerRelation(tenant, account uuid.UUID, channel string) ResourceRelation {
	return ResourceRelation{
		TenantID: tenant, ResourceType: "board_channel", ResourceID: channel,
		Relation: RelationOwner, SubjectType: RelationSubjectAccount,
		SubjectID: account.String(), CreatedBy: account,
	}
}

func TestSQLiteGuardedRelationDeleteReadsActiveState(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "guarded-relation.db"))
	ctx := context.Background()
	tenant := uuid.New()
	if _, err := st.CreateTenantReport(ctx, tenant, "guarded-"+tenant.String()[:8]); err != nil {
		t.Fatal(err)
	}
	newAccount := func(name string) AccountRecord {
		record, err := st.CreateAccount(ctx, AccountRecord{
			TenantID: tenant, ID: uuid.New(), Username: name + "-" + tenant.String()[:8],
			DisplayName: name, Kind: "human",
		})
		if err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		return record
	}
	alice := newAccount("alice")
	bob := newAccount("bob")
	channel := "guarded"

	if _, err := st.PutResourceRelation(ctx, sqliteOwnerRelation(tenant, alice.ID, channel)); err != nil {
		t.Fatal(err)
	}
	if _, err := st.PutResourceRelation(ctx, sqliteOwnerRelation(tenant, bob.ID, channel)); err != nil {
		t.Fatal(err)
	}
	keeper := func(reader RelationGuardReader, _ []ResourceRelation) (bool, error) {
		record, found, err := reader.Account(ctx, tenant, bob.ID)
		return found && record.DisabledAt == nil, err
	}
	if err := st.DeleteResourceRelationGuarded(ctx, sqliteOwnerRelation(tenant, alice.ID, channel), nil, keeper); err != nil {
		t.Fatalf("guarded delete with active bob: %v", err)
	}
	if has, err := st.HasResourceRelation(ctx, tenant, "board_channel", channel,
		RelationOwner, RelationSubjectAccount, alice.ID.String()); err != nil || has {
		t.Fatalf("alice after guarded delete = %v/%v, want deleted", has, err)
	}

	// Re-add alice, disable bob, and attempt again: the keeper must see bob's
	// disabled state through the transaction and reject.
	if _, err := st.PutResourceRelation(ctx, sqliteOwnerRelation(tenant, alice.ID, channel)); err != nil {
		t.Fatal(err)
	}
	if err := st.SetAccountDisabled(ctx, tenant, bob.ID, true); err != nil {
		t.Fatal(err)
	}
	err := st.DeleteResourceRelationGuarded(ctx, sqliteOwnerRelation(tenant, alice.ID, channel), nil, keeper)
	if !errors.Is(err, ErrRelationGuardRejected) {
		t.Fatalf("guarded delete with disabled bob = %v, want ErrRelationGuardRejected", err)
	}
	if has, err := st.HasResourceRelation(ctx, tenant, "board_channel", channel,
		RelationOwner, RelationSubjectAccount, alice.ID.String()); err != nil || !has {
		t.Fatalf("alice after rejected delete = %v/%v, want retained", has, err)
	}
}

func TestSQLiteGuardedRelationDeleteReadsGroupAndTeamState(t *testing.T) {
	st := openSQLiteTestStore(t, filepath.Join(t.TempDir(), "guarded-group.db"))
	ctx := context.Background()
	tenant := uuid.New()
	if _, err := st.CreateTenantReport(ctx, tenant, "guarded-"+tenant.String()[:8]); err != nil {
		t.Fatal(err)
	}
	owner, err := st.CreateAccount(ctx, AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "owner-" + tenant.String()[:8],
		DisplayName: "Owner", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	member, err := st.CreateAccount(ctx, AccountRecord{
		TenantID: tenant, ID: uuid.New(), Username: "member-" + tenant.String()[:8],
		DisplayName: "Member", Kind: "human",
	})
	if err != nil {
		t.Fatal(err)
	}
	group, err := st.CreatePermissionGroup(ctx, PermissionGroupRecord{
		TenantID: tenant, ID: uuid.New(), Name: "guarded-group",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddPermissionGroupMember(ctx, tenant, group.ID, member.ID, owner.ID); err != nil {
		t.Fatal(err)
	}
	if enabled, err := st.PermissionGroupHasEnabledMember(ctx, tenant, group.ID); err != nil || !enabled {
		t.Fatalf("enabled group member = %v/%v, want true", enabled, err)
	}
	if err := st.SetAccountDisabled(ctx, tenant, member.ID, true); err != nil {
		t.Fatal(err)
	}
	if enabled, err := st.PermissionGroupHasEnabledMember(ctx, tenant, group.ID); err != nil || enabled {
		t.Fatalf("disabled-only group member = %v/%v, want false", enabled, err)
	}

	channel := "guarded-team"
	if _, err := st.PutResourceRelation(ctx, sqliteOwnerRelation(tenant, owner.ID, channel)); err != nil {
		t.Fatal(err)
	}
	role, err := st.CreateRole(ctx, RoleRecord{TenantID: tenant, ID: uuid.New(), Name: "Guarded"})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := st.CreateProfile(ctx, ProfileRecord{
		TenantID: tenant, ID: uuid.New(), AccountID: owner.ID, RoleID: role.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateBot(ctx, BotRecord{
		TenantID: tenant, ID: "night-bot", Name: "Night Bot", ProfileID: profile.ID,
		ModelKind: "text", DefaultModel: json.RawMessage(`{"providerId":"fake","modelId":"fake"}`),
		Harness: json.RawMessage(`{}`),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateTeamBot(ctx, TeamBotRecord{
		TenantID: tenant, ID: "night", Name: "Night", Mission: "test",
		Roster: json.RawMessage(`[]`), Revision: 1, ContentHash: "one",
	}); err != nil {
		t.Fatal(err)
	}
	teamKeeper := func(reader RelationGuardReader, _ []ResourceRelation) (bool, error) {
		return reader.TeamBotHasRoster(ctx, tenant, "night")
	}
	err = st.DeleteResourceRelationGuarded(ctx, sqliteOwnerRelation(tenant, owner.ID, channel), nil, teamKeeper)
	if !errors.Is(err, ErrRelationGuardRejected) {
		t.Fatalf("guarded delete with empty roster = %v, want ErrRelationGuardRejected", err)
	}
	if _, err := st.UpdateTeamBot(ctx, TeamBotRecord{
		TenantID: tenant, ID: "night", Name: "Night", Mission: "test",
		Roster: json.RawMessage(`[{"botId":"night-bot"}]`), Revision: 2, ContentHash: "two",
	}, 1); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteResourceRelationGuarded(ctx, sqliteOwnerRelation(tenant, owner.ID, channel), nil, teamKeeper); err != nil {
		t.Fatalf("guarded delete with staffed roster: %v", err)
	}
}
