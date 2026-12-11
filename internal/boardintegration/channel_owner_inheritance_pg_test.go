package boardintegration

// Issue #203: the channel management owner view and the last-owner guard
// resolve the same effective owner set the authorizer uses: account, group and
// team-bot owner subjects, inherited from parents, with disabled accounts
// non-effective.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/access"
	keelstore "github.com/jixoai/keel/internal/store"
)

type adminOwnerRow struct {
	SubjectType   string `json:"subjectType"`
	SubjectID     string `json:"subjectId"`
	AccountID     string `json:"accountId"`
	DisplayName   string `json:"displayName"`
	InheritedFrom string `json:"inheritedFrom"`
	CanRemove     bool   `json:"canRemove"`
}

type adminChannelRow struct {
	Path   string          `json:"path"`
	Owners []adminOwnerRow `json:"owners"`
}

func manageOwners(t *testing.T, env *testEnv, server *httptest.Server, who, path string) []adminOwnerRow {
	t.Helper()
	resp := env.do(t, server, http.MethodGet, "/v1/board/channels/manage", who, nil)
	if resp.status != http.StatusOK {
		t.Fatalf("manage list as %s = %d %s", who, resp.status, resp.body)
	}
	var page struct {
		Channels []adminChannelRow `json:"channels"`
	}
	if err := json.Unmarshal(resp.body, &page); err != nil {
		t.Fatalf("manage list body = %s (%v)", resp.body, err)
	}
	for _, channel := range page.Channels {
		if channel.Path == path {
			return channel.Owners
		}
	}
	t.Fatalf("%s missing from manage list: %s", path, resp.body)
	return nil
}

func ownerByAccount(t *testing.T, owners []adminOwnerRow, accountID string) adminOwnerRow {
	t.Helper()
	for _, owner := range owners {
		if owner.SubjectType == keelstore.RelationSubjectAccount && owner.AccountID == accountID {
			return owner
		}
	}
	t.Fatalf("account %s missing from owners %+v", accountID, owners)
	return adminOwnerRow{}
}

func ownerBySubject(t *testing.T, owners []adminOwnerRow, subjectType, subjectID string) adminOwnerRow {
	t.Helper()
	for _, owner := range owners {
		if owner.SubjectType == subjectType && owner.SubjectID == subjectID {
			return owner
		}
	}
	t.Fatalf("%s %s missing from owners %+v", subjectType, subjectID, owners)
	return adminOwnerRow{}
}

func createChannelAs(t *testing.T, env *testEnv, server *httptest.Server, who, path string) {
	t.Helper()
	resp := env.do(t, server, http.MethodPost, "/v1/board/channels", who, map[string]any{"path": path})
	if resp.status != http.StatusCreated && resp.status != http.StatusOK {
		t.Fatalf("create channel %s as %s = %d %s", path, who, resp.status, resp.body)
	}
}

func dropDirectOwner(t *testing.T, env *testEnv, tenant uuid.UUID, channel, accountID string) {
	t.Helper()
	if err := env.st.DeleteResourceRelation(context.Background(), tenant, BoardChannelResourceType, channel,
		keelstore.RelationOwner, keelstore.RelationSubjectAccount, accountID); err != nil {
		t.Fatalf("drop direct owner %s on %s: %v", accountID, channel, err)
	}
}

func TestChannelAdminOwnerInheritance(t *testing.T) {
	env := newTestEnv(t, nil)
	server := env.server()

	env.ensureChannel(t, server, "frontdesk")
	env.ensureChannel(t, server, "frontdesk/night")
	env.waitChannelOwner(t, "frontdesk", env.alice)
	env.waitChannelOwner(t, "frontdesk/night", env.alice)
	// The creator's direct grant would hide inheritance; drop it so the child
	// is owned only through frontdesk.
	dropDirectOwner(t, env, env.tenant, "frontdesk/night", env.alice.record.ID.String())

	owners := manageOwners(t, env, server, "alice", "frontdesk/night")
	if len(owners) != 1 {
		t.Fatalf("child owners = %+v, want one inherited owner", owners)
	}
	if owners[0].AccountID != env.alice.record.ID.String() || owners[0].InheritedFrom != "frontdesk" {
		t.Fatalf("child owner = %+v, want alice inherited from frontdesk", owners[0])
	}
	if owners[0].CanRemove {
		t.Fatalf("inherited owner is removable: %+v", owners[0])
	}
	// The parent row is a direct grant and must not claim inheritance; it is
	// the parent's sole owner, so the guard keeps it.
	parent := manageOwners(t, env, server, "alice", "frontdesk")
	if len(parent) != 1 || parent[0].InheritedFrom != "" || parent[0].CanRemove {
		t.Fatalf("parent owners = %+v, want one guarded direct owner", parent)
	}

	// A direct child owner is added next to the inherited one.
	resp := env.do(t, server, http.MethodPost, "/v1/board/channels/manage/owners", "alice", map[string]any{
		"path": "frontdesk/night", "accountId": env.carol.record.ID.String(), "action": "add",
	})
	if resp.status != http.StatusOK {
		t.Fatalf("add direct child owner = %d %s", resp.status, resp.body)
	}
	owners = manageOwners(t, env, server, "alice", "frontdesk/night")
	if len(owners) != 2 {
		t.Fatalf("child owners after add = %+v, want inherited + direct", owners)
	}
	if got := ownerByAccount(t, owners, env.carol.record.ID.String()); got.InheritedFrom != "" || !got.CanRemove {
		t.Fatalf("direct owner flagged wrong: %+v", got)
	}
	if got := ownerByAccount(t, owners, env.alice.record.ID.String()); got.InheritedFrom != "frontdesk" || got.CanRemove {
		t.Fatalf("inherited owner flagged wrong: %+v", got)
	}

	// Removing the last direct owner is allowed because the inherited owner
	// still authorizes the child.
	resp = env.do(t, server, http.MethodPost, "/v1/board/channels/manage/owners", "alice", map[string]any{
		"path": "frontdesk/night", "accountId": env.carol.record.ID.String(), "action": "remove",
	})
	if resp.status != http.StatusOK {
		t.Fatalf("remove direct child owner with inherited owner remaining = %d %s", resp.status, resp.body)
	}
	owners = manageOwners(t, env, server, "alice", "frontdesk/night")
	if len(owners) != 1 || owners[0].AccountID != env.alice.record.ID.String() || owners[0].InheritedFrom != "frontdesk" {
		t.Fatalf("child owners after remove = %+v, want the inherited alice only", owners)
	}

	// The sole effective owner is still protected, even though it is inherited.
	resp = env.do(t, server, http.MethodPost, "/v1/board/channels/manage/owners", "alice", map[string]any{
		"path": "frontdesk/night", "accountId": env.alice.record.ID.String(), "action": "remove",
	})
	if resp.status != http.StatusBadRequest || !strings.Contains(string(resp.body), "last_owner") {
		t.Fatalf("remove sole effective owner = %d %s, want 400 last_owner", resp.status, resp.body)
	}
	if has, err := env.st.HasResourceRelation(context.Background(), env.tenant, BoardChannelResourceType,
		"frontdesk", keelstore.RelationOwner, keelstore.RelationSubjectAccount, env.alice.record.ID.String()); err != nil || !has {
		t.Fatalf("parent owner relation after refused remove = %v/%v", has, err)
	}
}

func TestChannelAdminOwnerNestedResolutionAndTenantIsolation(t *testing.T) {
	env := newTestEnv(t, nil)
	server := env.server()

	// Tenant A: frontdesk (alice) -> frontdesk/night (carol) -> audit (none).
	env.ensureChannel(t, server, "frontdesk")
	env.ensureChannel(t, server, "frontdesk/night")
	env.waitChannelOwner(t, "frontdesk", env.alice)
	env.waitChannelOwner(t, "frontdesk/night", env.alice)
	dropDirectOwner(t, env, env.tenant, "frontdesk/night", env.alice.record.ID.String())
	env.relation(env.tenant, "frontdesk/night", keelstore.RelationOwner, env.carol.record.ID)
	env.ensureChannel(t, server, "frontdesk/night/audit")
	env.waitChannelOwner(t, "frontdesk/night/audit", env.alice)
	dropDirectOwner(t, env, env.tenant, "frontdesk/night/audit", env.alice.record.ID.String())

	owners := manageOwners(t, env, server, "alice", "frontdesk/night/audit")
	if len(owners) != 2 {
		t.Fatalf("grandchild owners = %+v, want alice + carol", owners)
	}
	if got := ownerByAccount(t, owners, env.alice.record.ID.String()); got.InheritedFrom != "frontdesk" {
		t.Fatalf("alice inheritedFrom = %q, want frontdesk", got.InheritedFrom)
	}
	if got := ownerByAccount(t, owners, env.carol.record.ID.String()); got.InheritedFrom != "frontdesk/night" {
		t.Fatalf("carol inheritedFrom = %q, want frontdesk/night", got.InheritedFrom)
	}

	// Most-specific-wins: a direct viewer at night narrows alice's owner at
	// frontdesk, so the grandchild no longer inherits her ownership.
	env.relation(env.tenant, "frontdesk/night", keelstore.RelationViewer, env.alice.record.ID)
	owners = manageOwners(t, env, server, "alice", "frontdesk/night/audit")
	if len(owners) != 1 || owners[0].AccountID != env.carol.record.ID.String() || owners[0].InheritedFrom != "frontdesk/night" {
		t.Fatalf("grandchild owners after narrowing = %+v, want carol inherited from frontdesk/night", owners)
	}

	// Tenant B uses the same paths. Dave owns other/frontdesk and inherits it
	// on other/frontdesk/night; neither direction may leak.
	createChannelAs(t, env, server, "dave", "frontdesk")
	createChannelAs(t, env, server, "dave", "frontdesk/night")
	env.waitChannelOwnerIn(t, env.other, "frontdesk", env.dave.record.ID)
	env.waitChannelOwnerIn(t, env.other, "frontdesk/night", env.dave.record.ID)
	dropDirectOwner(t, env, env.other, "frontdesk/night", env.dave.record.ID.String())
	otherOwners := manageOwners(t, env, server, "dave", "frontdesk/night")
	if len(otherOwners) != 1 || otherOwners[0].AccountID != env.dave.record.ID.String() || otherOwners[0].InheritedFrom != "frontdesk" {
		t.Fatalf("other tenant child owners = %+v, want dave inherited from frontdesk", otherOwners)
	}
	for _, owner := range owners {
		if owner.AccountID == env.dave.record.ID.String() {
			t.Fatalf("tenant A grandchild leaked tenant B owner: %+v", owners)
		}
	}
	for _, owner := range otherOwners {
		if owner.AccountID == env.alice.record.ID.String() || owner.AccountID == env.carol.record.ID.String() {
			t.Fatalf("tenant B child leaked tenant A owner: %+v", otherOwners)
		}
	}
}

// TestChannelAdminGroupOwnersAreEffective reproduces the product's superagent
// channel: the operator ACL grants tenant-admin and bot-operator (groups), and
// the management view must show them while the last-owner guard counts them.
func TestChannelAdminGroupOwnersAreEffective(t *testing.T) {
	env := newTestEnv(t, nil)
	server := env.server()
	ctx := context.Background()

	env.ensureChannel(t, server, "superagent")
	env.waitChannelOwner(t, "superagent", env.alice)
	tenantAdmin := access.BuiltinGroupID(env.tenant, "tenant-admin")
	botOperator := access.BuiltinGroupID(env.tenant, "bot-operator")
	for _, groupID := range []uuid.UUID{tenantAdmin, botOperator} {
		env.relationSubject(env.tenant, "superagent", keelstore.RelationOwner,
			keelstore.RelationSubjectGroup, groupID.String(), env.alice.record.ID)
	}
	// Leave the channel group-owned only: the writer path does not grant a
	// creator account, exactly like the superagent projection.
	dropDirectOwner(t, env, env.tenant, "superagent", env.alice.record.ID.String())

	owners := manageOwners(t, env, server, "alice", "superagent")
	if len(owners) != 2 {
		t.Fatalf("group-owned superagent owners = %+v, want tenant-admin + bot-operator", owners)
	}
	for _, groupID := range []uuid.UUID{tenantAdmin, botOperator} {
		row := ownerBySubject(t, owners, keelstore.RelationSubjectGroup, groupID.String())
		if row.CanRemove {
			t.Fatalf("group owner is removable: %+v", row)
		}
		if row.InheritedFrom != "" {
			t.Fatalf("direct group owner marked inherited: %+v", row)
		}
	}
	if got := ownerBySubject(t, owners, keelstore.RelationSubjectGroup, tenantAdmin.String()); got.DisplayName != "tenant-admin" {
		t.Fatalf("tenant-admin display name = %q", got.DisplayName)
	}
	if got := ownerBySubject(t, owners, keelstore.RelationSubjectGroup, botOperator.String()); got.DisplayName != "bot-operator" {
		t.Fatalf("bot-operator display name = %q", got.DisplayName)
	}

	// A group member still writes; the authorizer resolves the group relation.
	if _, err := env.st.AddPermissionGroupMember(ctx, env.tenant, tenantAdmin, env.bob.record.ID, env.alice.record.ID); err != nil {
		t.Fatalf("add bob to tenant-admin: %v", err)
	}
	resp := env.do(t, server, http.MethodPost, "/v1/board/tasks", "bob", map[string]any{
		"channel": "superagent", "text": "group owner can post",
	})
	if resp.status != http.StatusCreated {
		t.Fatalf("group member task create = %d %s", resp.status, resp.body)
	}

	// The sole account owner can be added and removed while the groups remain.
	resp = env.do(t, server, http.MethodPost, "/v1/board/channels/manage/owners", "alice", map[string]any{
		"path": "superagent", "accountId": env.carol.record.ID.String(), "action": "add",
	})
	if resp.status != http.StatusOK {
		t.Fatalf("add account owner beside groups = %d %s", resp.status, resp.body)
	}
	resp = env.do(t, server, http.MethodPost, "/v1/board/channels/manage/owners", "alice", map[string]any{
		"path": "superagent", "accountId": env.carol.record.ID.String(), "action": "remove",
	})
	if resp.status != http.StatusOK {
		t.Fatalf("remove sole account owner beside groups = %d %s", resp.status, resp.body)
	}
	// Removing a group member's account is not a direct owner removal: it is a
	// 404, never last_owner (the groups still own the channel).
	resp = env.do(t, server, http.MethodPost, "/v1/board/channels/manage/owners", "alice", map[string]any{
		"path": "superagent", "accountId": env.bob.record.ID.String(), "action": "remove",
	})
	if resp.status != http.StatusNotFound || strings.Contains(string(resp.body), "last_owner") {
		t.Fatalf("remove non-owner group member = %d %s, want 404 not_found", resp.status, resp.body)
	}

	// Tenant isolation: the other tenant's builtin group ids never appear here,
	// even when the other tenant owns the same channel path.
	createChannelAs(t, env, server, "dave", "superagent")
	env.waitChannelOwnerIn(t, env.other, "superagent", env.dave.record.ID)
	otherGroup := access.BuiltinGroupID(env.other, "tenant-admin")
	env.relationSubject(env.other, "superagent", keelstore.RelationOwner,
		keelstore.RelationSubjectGroup, otherGroup.String(), env.dave.record.ID)
	for _, owner := range manageOwners(t, env, server, "alice", "superagent") {
		if owner.SubjectID == otherGroup.String() {
			t.Fatalf("tenant A superagent leaked tenant B group owner: %+v", owner)
		}
	}
}

// TestChannelAdminTeamBotOwnerIsListedReadOnly covers the third subject type:
// a team-bot owner is an effective, read-only management row.
func TestChannelAdminTeamBotOwnerIsListedReadOnly(t *testing.T) {
	env := newTestEnv(t, nil)
	server := env.server()
	ctx := context.Background()

	env.ensureChannel(t, server, "crew")
	env.waitChannelOwner(t, "crew", env.alice)
	if _, err := env.st.CreateTeamBot(ctx, keelstore.TeamBotRecord{
		TenantID: env.tenant, ID: "night-audit", Name: "Night Audit", Mission: "Close the day.",
		Roster: json.RawMessage(`[]`), Revision: 1, ContentHash: "evidence",
	}); err != nil {
		t.Fatalf("create team bot: %v", err)
	}
	env.relationSubject(env.tenant, "crew", keelstore.RelationOwner,
		keelstore.RelationSubjectTeamBot, "night-audit", env.alice.record.ID)
	dropDirectOwner(t, env, env.tenant, "crew", env.alice.record.ID.String())

	owners := manageOwners(t, env, server, "alice", "crew")
	if len(owners) != 1 {
		t.Fatalf("team-bot-owned channel owners = %+v, want one row", owners)
	}
	row := ownerBySubject(t, owners, keelstore.RelationSubjectTeamBot, "night-audit")
	if row.DisplayName != "Night Audit" || row.CanRemove {
		t.Fatalf("team bot row = %+v, want read-only Night Audit", row)
	}
}

// TestChannelAdminDisabledOwnerIsNotEffective pins the active-principal
// decision: a disabled account cannot authenticate, so it is omitted from the
// effective owner view and does not keep the channel above the last-owner
// guard. Its direct grant is still cleanup-removable.
func TestChannelAdminDisabledOwnerIsNotEffective(t *testing.T) {
	env := newTestEnv(t, nil)
	server := env.server()
	ctx := context.Background()

	env.ensureChannel(t, server, "desk")
	env.waitChannelOwner(t, "desk", env.alice)
	resp := env.do(t, server, http.MethodPost, "/v1/board/channels/manage/owners", "alice", map[string]any{
		"path": "desk", "accountId": env.carol.record.ID.String(), "action": "add",
	})
	if resp.status != http.StatusOK {
		t.Fatalf("add carol owner = %d %s", resp.status, resp.body)
	}
	if err := env.st.SetAccountDisabled(ctx, env.tenant, env.carol.record.ID, true); err != nil {
		t.Fatalf("disable carol: %v", err)
	}
	owners := manageOwners(t, env, server, "alice", "desk")
	if len(owners) != 1 || owners[0].AccountID != env.alice.record.ID.String() {
		t.Fatalf("owners with disabled carol = %+v, want alice only", owners)
	}

	// Carol is not effective, so she does not let alice's removal through.
	resp = env.do(t, server, http.MethodPost, "/v1/board/channels/manage/owners", "alice", map[string]any{
		"path": "desk", "accountId": env.alice.record.ID.String(), "action": "remove",
	})
	if resp.status != http.StatusBadRequest || !strings.Contains(string(resp.body), "last_owner") {
		t.Fatalf("remove last active owner beside disabled owner = %d %s, want 400 last_owner", resp.status, resp.body)
	}

	// The disabled direct grant is cleanup: removing it is allowed.
	resp = env.do(t, server, http.MethodPost, "/v1/board/channels/manage/owners", "alice", map[string]any{
		"path": "desk", "accountId": env.carol.record.ID.String(), "action": "remove",
	})
	if resp.status != http.StatusOK {
		t.Fatalf("remove disabled direct owner = %d %s", resp.status, resp.body)
	}
	if got := manageOwners(t, env, server, "alice", "desk"); len(got) != 1 || got[0].AccountID != env.alice.record.ID.String() {
		t.Fatalf("owners after disabled cleanup = %+v", got)
	}

	// Re-enabled, carol becomes effective again and alice's removal is allowed.
	if err := env.st.SetAccountDisabled(ctx, env.tenant, env.carol.record.ID, false); err != nil {
		t.Fatalf("re-enable carol: %v", err)
	}
	resp = env.do(t, server, http.MethodPost, "/v1/board/channels/manage/owners", "alice", map[string]any{
		"path": "desk", "accountId": env.carol.record.ID.String(), "action": "add",
	})
	if resp.status != http.StatusOK {
		t.Fatalf("re-add carol owner = %d %s", resp.status, resp.body)
	}
	resp = env.do(t, server, http.MethodPost, "/v1/board/channels/manage/owners", "alice", map[string]any{
		"path": "desk", "accountId": env.alice.record.ID.String(), "action": "remove",
	})
	if resp.status != http.StatusOK {
		t.Fatalf("remove alice with active carol = %d %s", resp.status, resp.body)
	}
}

// TestChannelAdminDuplicateDirectAndInheritedOwnerRemovable is P2.1: the same
// account owning the child directly and through its parent must be able to drop
// the redundant direct grant. The guard evaluates the post-removal set.
func TestChannelAdminDuplicateDirectAndInheritedOwnerRemovable(t *testing.T) {
	env := newTestEnv(t, nil)
	server := env.server()

	env.ensureChannel(t, server, "frontdesk")
	env.ensureChannel(t, server, "frontdesk/night")
	env.waitChannelOwner(t, "frontdesk", env.alice)
	env.waitChannelOwner(t, "frontdesk/night", env.alice)

	owners := manageOwners(t, env, server, "alice", "frontdesk/night")
	if len(owners) != 1 || owners[0].AccountID != env.alice.record.ID.String() || !owners[0].CanRemove {
		t.Fatalf("duplicate owner view = %+v, want one removable direct alice", owners)
	}
	resp := env.do(t, server, http.MethodPost, "/v1/board/channels/manage/owners", "alice", map[string]any{
		"path": "frontdesk/night", "accountId": env.alice.record.ID.String(), "action": "remove",
	})
	if resp.status != http.StatusOK {
		t.Fatalf("remove duplicate direct owner = %d %s", resp.status, resp.body)
	}
	owners = manageOwners(t, env, server, "alice", "frontdesk/night")
	if len(owners) != 1 || owners[0].InheritedFrom != "frontdesk" || owners[0].CanRemove {
		t.Fatalf("owner after duplicate removal = %+v, want inherited alice", owners)
	}
}
