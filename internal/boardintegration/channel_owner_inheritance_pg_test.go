package boardintegration

// Issue #231: the channel management owner view and the last-owner guard are
// direct-only: owner rows on the exact channel path, account/group/team-bot
// subjects, disabled accounts non-effective. The authorizer's read/write
// inheritance is unchanged, so an ancestor owner still reads and writes a
// child but is not listed as its owner and cannot satisfy the child's guard.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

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
	// Drop the child's direct grant so only the ancestor owner relation remains.
	dropDirectOwner(t, env, env.tenant, "frontdesk/night", env.alice.record.ID.String())

	// (a) An ancestor owner is not an owner of the child.
	if owners := manageOwners(t, env, server, "alice", "frontdesk/night"); len(owners) != 0 {
		t.Fatalf("child owners = %+v, want none: owner relations are direct-only", owners)
	}
	// The parent row is a direct grant and must not claim inheritance; it is
	// the parent's sole direct owner, so the guard keeps it.
	parent := manageOwners(t, env, server, "alice", "frontdesk")
	if len(parent) != 1 || parent[0].AccountID != env.alice.record.ID.String() ||
		parent[0].InheritedFrom != "" || parent[0].CanRemove {
		t.Fatalf("parent owners = %+v, want one guarded direct owner", parent)
	}

	// (d) The ancestor owner still authorizes read/write on the child.
	if resp := env.do(t, server, http.MethodPost, "/v1/board/messages", "alice", map[string]any{
		"channel": "frontdesk/night", "text": "ancestor owner can write",
	}); resp.status != http.StatusCreated {
		t.Fatalf("ancestor owner write on child = %d %s", resp.status, resp.body)
	}
	if resp := env.do(t, server, http.MethodGet, "/v1/board/messages?channel=frontdesk/night", "alice", nil); resp.status != http.StatusOK {
		t.Fatalf("ancestor owner read on child = %d %s", resp.status, resp.body)
	}

	// A direct child owner is added next to the ancestor owner.
	resp := env.do(t, server, http.MethodPost, "/v1/board/channels/manage/owners", "alice", map[string]any{
		"path": "frontdesk/night", "accountId": env.carol.record.ID.String(), "action": "add",
	})
	if resp.status != http.StatusOK {
		t.Fatalf("add direct child owner = %d %s", resp.status, resp.body)
	}
	owners := manageOwners(t, env, server, "alice", "frontdesk/night")
	if len(owners) != 1 {
		t.Fatalf("child owners after add = %+v, want direct carol only", owners)
	}
	if got := ownerByAccount(t, owners, env.carol.record.ID.String()); got.InheritedFrom != "" || got.CanRemove {
		t.Fatalf("sole direct owner flagged wrong: %+v", got)
	}

	// (c) Removing the only direct owner is refused even though an ancestor
	// owner exists; the ancestor owner cannot satisfy the direct-owner guard.
	resp = env.do(t, server, http.MethodPost, "/v1/board/channels/manage/owners", "alice", map[string]any{
		"path": "frontdesk/night", "accountId": env.carol.record.ID.String(), "action": "remove",
	})
	if resp.status != http.StatusBadRequest || !strings.Contains(string(resp.body), "last_owner") {
		t.Fatalf("remove sole direct owner with ancestor owner = %d %s, want 400 last_owner", resp.status, resp.body)
	}
	if has, err := env.st.HasResourceRelation(context.Background(), env.tenant, BoardChannelResourceType,
		"frontdesk/night", keelstore.RelationOwner, keelstore.RelationSubjectAccount, env.carol.record.ID.String()); err != nil || !has {
		t.Fatalf("direct owner relation after refused remove = %v/%v", has, err)
	}

	// (b) A direct owner is removable once another direct owner remains.
	resp = env.do(t, server, http.MethodPost, "/v1/board/channels/manage/owners", "alice", map[string]any{
		"path": "frontdesk/night", "accountId": env.bob.record.ID.String(), "action": "add",
	})
	if resp.status != http.StatusOK {
		t.Fatalf("add second direct child owner = %d %s", resp.status, resp.body)
	}
	owners = manageOwners(t, env, server, "alice", "frontdesk/night")
	if len(owners) != 2 {
		t.Fatalf("child owners with two direct owners = %+v, want carol + bob", owners)
	}
	if got := ownerByAccount(t, owners, env.carol.record.ID.String()); !got.CanRemove {
		t.Fatalf("direct owner beside another direct owner is not removable: %+v", got)
	}
	resp = env.do(t, server, http.MethodPost, "/v1/board/channels/manage/owners", "alice", map[string]any{
		"path": "frontdesk/night", "accountId": env.carol.record.ID.String(), "action": "remove",
	})
	if resp.status != http.StatusOK {
		t.Fatalf("remove direct child owner beside another direct owner = %d %s", resp.status, resp.body)
	}
	var removed struct {
		Channel adminChannelRow `json:"channel"`
	}
	if err := json.Unmarshal(resp.body, &removed); err != nil {
		t.Fatalf("remove response = %s (%v)", resp.body, err)
	}
	for _, owner := range removed.Channel.Owners {
		if owner.AccountID == env.carol.record.ID.String() {
			t.Fatalf("remove response still lists the removed owner: %+v", removed.Channel.Owners)
		}
	}
	owners = manageOwners(t, env, server, "alice", "frontdesk/night")
	if len(owners) != 1 || owners[0].AccountID != env.bob.record.ID.String() || owners[0].InheritedFrom != "" {
		t.Fatalf("child owners after remove = %+v, want direct bob only", owners)
	}
	if owners[0].CanRemove {
		t.Fatalf("sole remaining direct owner is removable: %+v", owners[0])
	}
}

func TestChannelAdminOwnerNestedResolutionAndTenantIsolation(t *testing.T) {
	env := newTestEnv(t, nil)
	server := env.server()

	// Tenant A: frontdesk (alice), frontdesk/night (carol), audit (no direct).
	env.ensureChannel(t, server, "frontdesk")
	env.ensureChannel(t, server, "frontdesk/night")
	env.waitChannelOwner(t, "frontdesk", env.alice)
	env.waitChannelOwner(t, "frontdesk/night", env.alice)
	dropDirectOwner(t, env, env.tenant, "frontdesk/night", env.alice.record.ID.String())
	env.relation(env.tenant, "frontdesk/night", keelstore.RelationOwner, env.carol.record.ID)
	env.ensureChannel(t, server, "frontdesk/night/audit")
	env.waitChannelOwner(t, "frontdesk/night/audit", env.alice)
	dropDirectOwner(t, env, env.tenant, "frontdesk/night/audit", env.alice.record.ID.String())

	// Ancestor owners (parent carol, grandparent alice) are not owners of the
	// grandchild, which has no direct owner row.
	if owners := manageOwners(t, env, server, "alice", "frontdesk/night/audit"); len(owners) != 0 {
		t.Fatalf("grandchild owners = %+v, want none: owner relations are direct-only", owners)
	}

	// A direct row is the grandchild's only owner source.
	env.relation(env.tenant, "frontdesk/night/audit", keelstore.RelationOwner, env.bob.record.ID)
	owners := manageOwners(t, env, server, "alice", "frontdesk/night/audit")
	if len(owners) != 1 || owners[0].AccountID != env.bob.record.ID.String() || owners[0].InheritedFrom != "" {
		t.Fatalf("grandchild owners with direct bob = %+v, want direct bob only", owners)
	}
	if owners[0].CanRemove {
		t.Fatalf("sole direct grandchild owner is removable: %+v", owners[0])
	}

	// Tenant B uses the same paths. Dave's parent owner is not listed on his
	// child after the direct grant is removed.
	createChannelAs(t, env, server, "dave", "frontdesk")
	createChannelAs(t, env, server, "dave", "frontdesk/night")
	env.waitChannelOwnerIn(t, env.other, "frontdesk", env.dave.record.ID)
	env.waitChannelOwnerIn(t, env.other, "frontdesk/night", env.dave.record.ID)
	dropDirectOwner(t, env, env.other, "frontdesk/night", env.dave.record.ID.String())
	otherOwners := manageOwners(t, env, server, "dave", "frontdesk/night")
	if len(otherOwners) != 0 {
		t.Fatalf("other tenant child owners = %+v, want none", otherOwners)
	}
	// Re-add a direct owner in tenant B: it must not appear in tenant A.
	resp := env.do(t, server, http.MethodPost, "/v1/board/channels/manage/owners", "dave", map[string]any{
		"path": "frontdesk/night", "accountId": env.dave.record.ID.String(), "action": "add",
	})
	if resp.status != http.StatusOK {
		t.Fatalf("re-add tenant B direct child owner = %d %s", resp.status, resp.body)
	}
	otherOwners = manageOwners(t, env, server, "dave", "frontdesk/night")
	if len(otherOwners) != 1 || otherOwners[0].AccountID != env.dave.record.ID.String() || otherOwners[0].InheritedFrom != "" {
		t.Fatalf("other tenant child owners = %+v, want direct dave only", otherOwners)
	}
	for _, owner := range owners {
		if owner.AccountID == env.dave.record.ID.String() {
			t.Fatalf("tenant A grandchild leaked tenant B owner: %+v", owners)
		}
	}
	for _, owner := range manageOwners(t, env, server, "alice", "frontdesk/night") {
		if owner.AccountID == env.dave.record.ID.String() {
			t.Fatalf("tenant A child leaked tenant B direct owner: %+v", owner)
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
	// Both groups need a member to be effective owners; an empty group is
	// covered separately below.
	if _, err := env.st.AddPermissionGroupMember(ctx, env.tenant, tenantAdmin, env.bob.record.ID, env.alice.record.ID); err != nil {
		t.Fatalf("add bob to tenant-admin: %v", err)
	}
	if _, err := env.st.AddPermissionGroupMember(ctx, env.tenant, botOperator, env.carol.record.ID, env.alice.record.ID); err != nil {
		t.Fatalf("add carol to bot-operator: %v", err)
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
// a team-bot owner is effective only when its roster has at least one member.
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

	// An empty roster authorizes no principal, so it is not effective.
	if owners := manageOwners(t, env, server, "alice", "crew"); len(owners) != 0 {
		t.Fatalf("empty team-bot owners = %+v, want none", owners)
	}
	// A roster names a real Bot: UpdateTeamBot locks and validates the reference.
	env.makeBot(env.tenant, env.alice.record.ID, "night")
	if _, err := env.st.UpdateTeamBot(ctx, keelstore.TeamBotRecord{
		TenantID: env.tenant, ID: "night-audit", Name: "Night Audit", Mission: "Close the day.",
		Roster: json.RawMessage(`[{"botId":"night"}]`), Revision: 2, ContentHash: "evidence-2",
	}, 1); err != nil {
		t.Fatalf("give team bot a roster: %v", err)
	}
	owners := manageOwners(t, env, server, "alice", "crew")
	if len(owners) != 1 {
		t.Fatalf("team-bot-owned channel owners = %+v, want one row", owners)
	}
	row := ownerBySubject(t, owners, keelstore.RelationSubjectTeamBot, "night-audit")
	if row.DisplayName != "Night Audit" || row.CanRemove {
		t.Fatalf("team bot row = %+v, want read-only Night Audit", row)
	}
}

// TestChannelAdminGroupNeedsEnabledMember pins the group half of the
// active-principal rule: an empty group, or one holding only disabled members,
// authorizes nobody; it is omitted from the view and cannot keep the last
// account owner above the guard.
func TestChannelAdminGroupNeedsEnabledMember(t *testing.T) {
	env := newTestEnv(t, nil)
	server := env.server()
	ctx := context.Background()

	env.ensureChannel(t, server, "group-empty")
	env.waitChannelOwner(t, "group-empty", env.alice)
	groupID := access.BuiltinGroupID(env.tenant, "auditor")
	env.relationSubject(env.tenant, "group-empty", keelstore.RelationOwner,
		keelstore.RelationSubjectGroup, groupID.String(), env.alice.record.ID)

	owners := manageOwners(t, env, server, "alice", "group-empty")
	if len(owners) != 1 || owners[0].AccountID != env.alice.record.ID.String() {
		t.Fatalf("owners with an empty group = %+v, want alice only", owners)
	}
	resp := env.do(t, server, http.MethodPost, "/v1/board/channels/manage/owners", "alice", map[string]any{
		"path": "group-empty", "accountId": env.alice.record.ID.String(), "action": "remove",
	})
	if resp.status != http.StatusBadRequest || !strings.Contains(string(resp.body), "last_owner") {
		t.Fatalf("remove last owner beside an empty group = %d %s, want 400 last_owner", resp.status, resp.body)
	}

	// A disabled-only group is still not effective.
	if _, err := env.st.AddPermissionGroupMember(ctx, env.tenant, groupID, env.carol.record.ID, env.alice.record.ID); err != nil {
		t.Fatalf("add carol to auditor: %v", err)
	}
	if err := env.st.SetAccountDisabled(ctx, env.tenant, env.carol.record.ID, true); err != nil {
		t.Fatalf("disable carol: %v", err)
	}
	owners = manageOwners(t, env, server, "alice", "group-empty")
	if len(owners) != 1 || owners[0].AccountID != env.alice.record.ID.String() {
		t.Fatalf("owners with a disabled-only group = %+v, want alice only", owners)
	}
	resp = env.do(t, server, http.MethodPost, "/v1/board/channels/manage/owners", "alice", map[string]any{
		"path": "group-empty", "accountId": env.alice.record.ID.String(), "action": "remove",
	})
	if resp.status != http.StatusBadRequest || !strings.Contains(string(resp.body), "last_owner") {
		t.Fatalf("remove last owner beside a disabled-only group = %d %s, want 400 last_owner", resp.status, resp.body)
	}

	if _, err := env.st.AddPermissionGroupMember(ctx, env.tenant, groupID, env.bob.record.ID, env.alice.record.ID); err != nil {
		t.Fatalf("add bob to auditor: %v", err)
	}
	owners = manageOwners(t, env, server, "alice", "group-empty")
	if len(owners) != 2 {
		t.Fatalf("owners with an enabled group member = %+v, want alice + group", owners)
	}
	if got := ownerBySubject(t, owners, keelstore.RelationSubjectGroup, groupID.String()); got.CanRemove {
		t.Fatalf("group owner is removable: %+v", got)
	}
	resp = env.do(t, server, http.MethodPost, "/v1/board/channels/manage/owners", "alice", map[string]any{
		"path": "group-empty", "accountId": env.alice.record.ID.String(), "action": "remove",
	})
	if resp.status != http.StatusOK {
		t.Fatalf("remove alice beside a staffed group = %d %s", resp.status, resp.body)
	}
}

// TestChannelAdminConcurrentOwnerRemoval is the #204 regression: two removals
// of different direct owners must serialize on the store's per-channel guard.
// Exactly one succeeds, one returns 400 last_owner, and one owner remains.
func TestChannelAdminConcurrentOwnerRemoval(t *testing.T) {
	env := newTestEnv(t, nil)
	server := env.server()

	env.ensureChannel(t, server, "race")
	env.waitChannelOwner(t, "race", env.alice)
	for _, owner := range []kAccount{env.bob, env.carol} {
		resp := env.do(t, server, http.MethodPost, "/v1/board/channels/manage/owners", "alice", map[string]any{
			"path": "race", "accountId": owner.record.ID.String(), "action": "add",
		})
		if resp.status != http.StatusOK {
			t.Fatalf("seed owner %s = %d %s", owner.record.ID, resp.status, resp.body)
		}
	}
	resp := env.do(t, server, http.MethodPost, "/v1/board/channels/manage/owners", "alice", map[string]any{
		"path": "race", "accountId": env.alice.record.ID.String(), "action": "remove",
	})
	if resp.status != http.StatusOK {
		t.Fatalf("drop creator owner = %d %s", resp.status, resp.body)
	}
	if got := len(manageOwners(t, env, server, "alice", "race")); got != 2 {
		t.Fatalf("seed owners = %d, want bob + carol", got)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	removeOwner := func(accountID string) (int, []byte, error) {
		body := strings.NewReader(`{"path":"race","accountId":"` + accountID + `","action":"remove"}`)
		request, err := http.NewRequest(http.MethodPost, server.URL+"/v1/board/channels/manage/owners", body)
		if err != nil {
			return 0, nil, err
		}
		request.Header.Set("content-type", "application/json")
		request.Header.Set("X-Test-Who", "alice")
		response, err := client.Do(request)
		if err != nil {
			return 0, nil, err
		}
		defer response.Body.Close()
		payload, err := io.ReadAll(response.Body)
		return response.StatusCode, payload, err
	}

	const iterations = 50
	for iteration := 0; iteration < iterations; iteration++ {
		for _, owner := range []kAccount{env.bob, env.carol} {
			resp := env.do(t, server, http.MethodPost, "/v1/board/channels/manage/owners", "alice", map[string]any{
				"path": "race", "accountId": owner.record.ID.String(), "action": "add",
			})
			if resp.status != http.StatusOK {
				t.Fatalf("iteration %d: restore owner %s = %d %s", iteration, owner.record.ID, resp.status, resp.body)
			}
		}
		if got := len(manageOwners(t, env, server, "alice", "race")); got != 2 {
			t.Fatalf("iteration %d: owners before race = %d, want 2", iteration, got)
		}
		type result struct {
			status int
			body   []byte
			err    error
		}
		results := make(chan result, 2)
		start := make(chan struct{})
		var wait sync.WaitGroup
		for _, accountID := range []string{env.bob.record.ID.String(), env.carol.record.ID.String()} {
			wait.Add(1)
			go func(id string) {
				defer wait.Done()
				<-start
				status, payload, err := removeOwner(id)
				results <- result{status: status, body: payload, err: err}
			}(accountID)
		}
		close(start)
		wait.Wait()
		close(results)
		success, lastOwner := 0, 0
		for outcome := range results {
			if outcome.err != nil {
				t.Fatalf("iteration %d: remove request: %v", iteration, outcome.err)
			}
			switch outcome.status {
			case http.StatusOK:
				success++
			case http.StatusBadRequest:
				if strings.Contains(string(outcome.body), "last_owner") {
					lastOwner++
				}
			}
		}
		if success != 1 || lastOwner != 1 {
			t.Fatalf("iteration %d: statuses success=%d last_owner=%d, want 1/1", iteration, success, lastOwner)
		}
		owners := manageOwners(t, env, server, "alice", "race")
		if len(owners) != 1 {
			t.Fatalf("iteration %d: owners after race = %+v, want exactly one", iteration, owners)
		}
	}
	t.Logf("concurrent removals: %d iterations, each exactly one 200 + one 400 last_owner, one owner remained", iterations)
}

// TestChannelAdminDisableDuringGuardedRemoval is the identity-state half of
// #204: the keeper must read active state through the delete transaction, not
// from the pre-read map. The hook pauses the handler after its pre-read while
// the test disables the only other owner; the guarded transaction then sees the
// disabled account and rolls the removal back.
func TestChannelAdminDisableDuringGuardedRemoval(t *testing.T) {
	env := newTestEnv(t, nil)
	server := env.server()
	ctx := context.Background()

	env.ensureChannel(t, server, "disable-race")
	env.waitChannelOwner(t, "disable-race", env.alice)
	for _, owner := range []kAccount{env.bob, env.carol} {
		resp := env.do(t, server, http.MethodPost, "/v1/board/channels/manage/owners", "alice", map[string]any{
			"path": "disable-race", "accountId": owner.record.ID.String(), "action": "add",
		})
		if resp.status != http.StatusOK {
			t.Fatalf("seed owner %s = %d %s", owner.record.ID, resp.status, resp.body)
		}
	}
	resp := env.do(t, server, http.MethodPost, "/v1/board/channels/manage/owners", "alice", map[string]any{
		"path": "disable-race", "accountId": env.alice.record.ID.String(), "action": "remove",
	})
	if resp.status != http.StatusOK {
		t.Fatalf("drop creator owner = %d %s", resp.status, resp.body)
	}

	reached := make(chan struct{})
	proceed := make(chan struct{})
	env.surf.handler.channels.setBeforeGuardedRemove(func() {
		close(reached)
		<-proceed
	})
	defer env.surf.handler.channels.setBeforeGuardedRemove(nil)

	type result struct {
		status int
		body   []byte
		err    error
	}
	results := make(chan result, 1)
	go func() {
		body := strings.NewReader(`{"path":"disable-race","accountId":"` + env.bob.record.ID.String() + `","action":"remove"}`)
		request, err := http.NewRequest(http.MethodPost, server.URL+"/v1/board/channels/manage/owners", body)
		if err != nil {
			results <- result{err: err}
			return
		}
		request.Header.Set("content-type", "application/json")
		request.Header.Set("X-Test-Who", "alice")
		response, err := (&http.Client{Timeout: 10 * time.Second}).Do(request)
		if err != nil {
			results <- result{err: err}
			return
		}
		defer response.Body.Close()
		payload, err := io.ReadAll(response.Body)
		results <- result{status: response.StatusCode, body: payload, err: err}
	}()

	<-reached
	if err := env.st.SetAccountDisabled(ctx, env.tenant, env.carol.record.ID, true); err != nil {
		t.Fatalf("disable carol: %v", err)
	}
	close(proceed)
	outcome := <-results
	if outcome.err != nil {
		t.Fatalf("remove request: %v", outcome.err)
	}
	if outcome.status != http.StatusBadRequest || !strings.Contains(string(outcome.body), "last_owner") {
		t.Fatalf("remove during concurrent disable = %d %s, want 400 last_owner", outcome.status, outcome.body)
	}
	owners := manageOwners(t, env, server, "alice", "disable-race")
	if len(owners) != 1 || owners[0].AccountID != env.bob.record.ID.String() {
		t.Fatalf("owners after rejected removal = %+v, want bob (carol disabled)", owners)
	}
	if has, err := env.st.HasResourceRelation(ctx, env.tenant, BoardChannelResourceType, "disable-race",
		keelstore.RelationOwner, keelstore.RelationSubjectAccount, env.bob.record.ID.String()); err != nil || !has {
		t.Fatalf("bob owner relation after rollback = %v/%v", has, err)
	}
	t.Logf("guarded removal rejected after concurrent disable; bob relation remained")
}

// TestChannelAdminMembershipRemovalDuringGuardedRemoval is the group half of
// the same identity-state race: the keeper must see a membership removal that
// lands after the pre-read and roll the last-account-owner removal back.
func TestChannelAdminMembershipRemovalDuringGuardedRemoval(t *testing.T) {
	env := newTestEnv(t, nil)
	server := env.server()
	ctx := context.Background()

	env.ensureChannel(t, server, "member-race")
	env.waitChannelOwner(t, "member-race", env.alice)
	groupID := access.BuiltinGroupID(env.tenant, "auditor")
	if _, err := env.st.AddPermissionGroupMember(ctx, env.tenant, groupID, env.bob.record.ID, env.alice.record.ID); err != nil {
		t.Fatalf("add bob to auditor: %v", err)
	}
	env.relationSubject(env.tenant, "member-race", keelstore.RelationOwner,
		keelstore.RelationSubjectGroup, groupID.String(), env.alice.record.ID)

	reached := make(chan struct{})
	proceed := make(chan struct{})
	env.surf.handler.channels.setBeforeGuardedRemove(func() {
		close(reached)
		<-proceed
	})
	defer env.surf.handler.channels.setBeforeGuardedRemove(nil)

	type result struct {
		status int
		body   []byte
		err    error
	}
	results := make(chan result, 1)
	go func() {
		body := strings.NewReader(`{"path":"member-race","accountId":"` + env.alice.record.ID.String() + `","action":"remove"}`)
		request, err := http.NewRequest(http.MethodPost, server.URL+"/v1/board/channels/manage/owners", body)
		if err != nil {
			results <- result{err: err}
			return
		}
		request.Header.Set("content-type", "application/json")
		request.Header.Set("X-Test-Who", "alice")
		response, err := (&http.Client{Timeout: 10 * time.Second}).Do(request)
		if err != nil {
			results <- result{err: err}
			return
		}
		defer response.Body.Close()
		payload, err := io.ReadAll(response.Body)
		results <- result{status: response.StatusCode, body: payload, err: err}
	}()

	<-reached
	if err := env.st.RemovePermissionGroupMember(ctx, env.tenant, groupID, env.bob.record.ID); err != nil {
		t.Fatalf("remove bob from auditor: %v", err)
	}
	close(proceed)
	outcome := <-results
	if outcome.err != nil {
		t.Fatalf("remove request: %v", outcome.err)
	}
	if outcome.status != http.StatusBadRequest || !strings.Contains(string(outcome.body), "last_owner") {
		t.Fatalf("remove during concurrent membership removal = %d %s, want 400 last_owner", outcome.status, outcome.body)
	}
	owners := manageOwners(t, env, server, "alice", "member-race")
	if len(owners) != 1 || owners[0].AccountID != env.alice.record.ID.String() {
		t.Fatalf("owners after rejected removal = %+v, want alice (empty group omitted)", owners)
	}
	t.Logf("guarded removal rejected after concurrent membership removal; alice relation remained")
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

// TestChannelAdminLastDirectOwnerNotRescuedByAncestor pins issue #231: an
// account may be a direct owner of the child and an owner of the parent, but
// the ancestor row is not part of the child's owner set. Removing the child's
// only direct owner must therefore return last_owner, while the parent owner
// keeps its read/write access through the authorizer.
func TestChannelAdminLastDirectOwnerNotRescuedByAncestor(t *testing.T) {
	env := newTestEnv(t, nil)
	server := env.server()

	env.ensureChannel(t, server, "frontdesk")
	env.ensureChannel(t, server, "frontdesk/night")
	env.waitChannelOwner(t, "frontdesk", env.alice)
	env.waitChannelOwner(t, "frontdesk/night", env.alice)

	owners := manageOwners(t, env, server, "alice", "frontdesk/night")
	if len(owners) != 1 || owners[0].AccountID != env.alice.record.ID.String() ||
		owners[0].InheritedFrom != "" || owners[0].CanRemove {
		t.Fatalf("duplicate owner view = %+v, want one guarded direct alice", owners)
	}
	resp := env.do(t, server, http.MethodPost, "/v1/board/channels/manage/owners", "alice", map[string]any{
		"path": "frontdesk/night", "accountId": env.alice.record.ID.String(), "action": "remove",
	})
	if resp.status != http.StatusBadRequest || !strings.Contains(string(resp.body), "last_owner") {
		t.Fatalf("remove only direct owner beside ancestor owner = %d %s, want 400 last_owner", resp.status, resp.body)
	}
	if has, err := env.st.HasResourceRelation(context.Background(), env.tenant, BoardChannelResourceType,
		"frontdesk/night", keelstore.RelationOwner, keelstore.RelationSubjectAccount, env.alice.record.ID.String()); err != nil || !has {
		t.Fatalf("child direct owner relation after rollback = %v/%v", has, err)
	}
	if has, err := env.st.HasResourceRelation(context.Background(), env.tenant, BoardChannelResourceType,
		"frontdesk", keelstore.RelationOwner, keelstore.RelationSubjectAccount, env.alice.record.ID.String()); err != nil || !has {
		t.Fatalf("parent owner relation after refused child removal = %v/%v", has, err)
	}
	// The ancestor relation still authorizes the child through the authorizer.
	if resp := env.do(t, server, http.MethodPost, "/v1/board/messages", "alice", map[string]any{
		"channel": "frontdesk/night", "text": "still writable through the ancestor owner",
	}); resp.status != http.StatusCreated {
		t.Fatalf("ancestor owner write after refused direct removal = %d %s", resp.status, resp.body)
	}
}
