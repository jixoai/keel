package boardintegration

// Issue #203: the channel management owner view and the last-owner guard
// resolve the same effective owner set the authorizer uses, including owner
// relations inherited from parent channels.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	keelstore "github.com/jixoai/keel/internal/store"
)

type adminOwnerRow struct {
	AccountID     string `json:"accountId"`
	InheritedFrom string `json:"inheritedFrom"`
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
		if owner.AccountID == accountID {
			return owner
		}
	}
	t.Fatalf("account %s missing from owners %+v", accountID, owners)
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
	// The parent row is a direct grant and must not claim inheritance.
	parent := manageOwners(t, env, server, "alice", "frontdesk")
	if len(parent) != 1 || parent[0].InheritedFrom != "" {
		t.Fatalf("parent owners = %+v, want one direct owner", parent)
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
	if got := ownerByAccount(t, owners, env.carol.record.ID.String()); got.InheritedFrom != "" {
		t.Fatalf("direct owner marked inherited: %+v", got)
	}
	if got := ownerByAccount(t, owners, env.alice.record.ID.String()); got.InheritedFrom != "frontdesk" {
		t.Fatalf("inherited owner lost its path: %+v", got)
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
	dropDirectOwner(t, env, env.tenant, "frontdesk/night", env.alice.record.ID.String())
	env.relation(env.tenant, "frontdesk/night", keelstore.RelationOwner, env.carol.record.ID)
	env.ensureChannel(t, server, "frontdesk/night/audit")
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
