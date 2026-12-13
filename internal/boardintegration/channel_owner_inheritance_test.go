package boardintegration

// Issue #231: owner management is direct-only while read/write authorization
// keeps the authorizer's most-specific-wins ancestor inheritance. These tests
// are database-free so the contract runs in every environment; the PG suite
// covers the HTTP management surface and the guarded delete.

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/access"
	"github.com/jixoai/keel/internal/store"

	"github.com/jixoai/keel-board/protocol"
)

func directOwnerRelation(tenantID uuid.UUID, channel, subjectType, subjectID string) store.ResourceRelation {
	return store.ResourceRelation{
		TenantID: tenantID, ResourceType: BoardChannelResourceType, ResourceID: channel,
		Relation: store.RelationOwner, SubjectType: subjectType, SubjectID: subjectID,
	}
}

func TestChannelOwnerSetUsesDirectOwnerRowsOnly(t *testing.T) {
	tenantID := uuid.New()
	alice, carol, dave := uuid.New(), uuid.New(), uuid.New()
	groupID := uuid.New()
	paths := []string{"frontdesk/night", "frontdesk"}
	set := newChannelOwnerSet(paths, []store.ResourceRelation{
		directOwnerRelation(tenantID, "frontdesk", store.RelationSubjectAccount, alice.String()),
		directOwnerRelation(tenantID, "frontdesk", store.RelationSubjectGroup, groupID.String()),
		directOwnerRelation(tenantID, "frontdesk", store.RelationSubjectTeamBot, "parent-bot"),
		directOwnerRelation(tenantID, "frontdesk/night", store.RelationSubjectAccount, carol.String()),
		directOwnerRelation(tenantID, "frontdesk/night", store.RelationSubjectGroup, groupID.String()),
		directOwnerRelation(tenantID, "frontdesk/night", store.RelationSubjectTeamBot, "night-bot"),
		{
			TenantID: tenantID, ResourceType: BoardChannelResourceType, ResourceID: "frontdesk/night",
			Relation: store.RelationViewer, SubjectType: store.RelationSubjectAccount, SubjectID: dave.String(),
		},
	})

	owners := set.Owners()
	if len(owners) != 3 {
		t.Fatalf("owners = %+v, want direct account, group and team-bot rows", owners)
	}
	bySubject := make(map[string]ChannelOwner, len(owners))
	for _, owner := range owners {
		if owner.InheritedFrom != "" {
			t.Fatalf("direct owner carries inheritedFrom: %+v", owner)
		}
		if !owner.Direct {
			t.Fatalf("direct owner is not marked direct: %+v", owner)
		}
		bySubject[owner.SubjectType+"\x00"+owner.SubjectID] = owner
	}
	if _, ok := bySubject[store.RelationSubjectAccount+"\x00"+carol.String()]; !ok {
		t.Fatalf("direct account owner missing: %+v", owners)
	}
	if _, ok := bySubject[store.RelationSubjectGroup+"\x00"+groupID.String()]; !ok {
		t.Fatalf("direct group owner missing: %+v", owners)
	}
	if _, ok := bySubject[store.RelationSubjectTeamBot+"\x00"+"night-bot"]; !ok {
		t.Fatalf("direct team-bot owner missing: %+v", owners)
	}
	if _, ok := bySubject[store.RelationSubjectAccount+"\x00"+alice.String()]; ok {
		t.Fatalf("ancestor account owner leaked into child owners: %+v", owners)
	}
	if _, ok := bySubject[store.RelationSubjectTeamBot+"\x00"+"parent-bot"]; ok {
		t.Fatalf("ancestor team-bot owner leaked into child owners: %+v", owners)
	}
	if _, ok := bySubject[store.RelationSubjectAccount+"\x00"+dave.String()]; ok {
		t.Fatalf("direct viewer became an owner: %+v", owners)
	}
}

func TestChannelOwnerSetWithoutDirectHasNoAncestorFallback(t *testing.T) {
	tenantID := uuid.New()
	alice, bob := uuid.New(), uuid.New()
	paths := []string{"frontdesk/night", "frontdesk"}
	parentOwner := directOwnerRelation(tenantID, "frontdesk", store.RelationSubjectAccount, alice.String())
	directAlice := directOwnerRelation(tenantID, "frontdesk/night", store.RelationSubjectAccount, alice.String())
	directBob := directOwnerRelation(tenantID, "frontdesk/night", store.RelationSubjectAccount, bob.String())

	set := newChannelOwnerSet(paths, []store.ResourceRelation{parentOwner, directAlice, directBob})
	after := set.WithoutDirect(store.RelationSubjectAccount, alice.String())
	if len(after) != 1 || after[0].AccountID != bob || !after[0].Direct {
		t.Fatalf("post-removal owners = %+v, want direct bob only", after)
	}

	// Removing the child's only direct owner must not fall back to the same
	// account's ancestor owner row.
	onlyDirect := newChannelOwnerSet(paths, []store.ResourceRelation{parentOwner, directAlice})
	if after := onlyDirect.WithoutDirect(store.RelationSubjectAccount, alice.String()); len(after) != 0 {
		t.Fatalf("post-removal owners = %+v, want empty: ancestor owner must not rescue", after)
	}
}

// ownerRelationSource is a minimal access.RelationSource. Account tuples are
// matched locally by access.EvaluateRelations, so ResolveSubject is unused.
type ownerRelationSource struct {
	byResource map[string][]access.RelationTuple
}

func (s *ownerRelationSource) RelationsForResource(_ context.Context, resource access.Resource) ([]access.RelationTuple, error) {
	return append([]access.RelationTuple(nil), s.byResource[resource.ID]...), nil
}

func (s *ownerRelationSource) ResolveSubject(context.Context, access.Principal, access.SubjectType, string) (bool, error) {
	return false, nil
}

func TestAuthorizerChannelRelationStillInheritsAncestorOwner(t *testing.T) {
	tenantID := uuid.New()
	alice := uuid.New()
	source := &ownerRelationSource{byResource: map[string][]access.RelationTuple{
		"frontdesk": {
			{Relation: access.RelationOwner, SubjectType: access.SubjectTypeAccount, SubjectID: alice.String()},
		},
	}}
	authorizer := &Authorizer{Relations: source}
	principal := access.Principal{TenantID: tenantID, AccountID: alice}

	evaluation, chosen, err := authorizer.channelRelation(context.Background(), principal, tenantID, "frontdesk/night")
	if err != nil {
		t.Fatalf("channelRelation: %v", err)
	}
	if chosen != "frontdesk" {
		t.Fatalf("chosen path = %q, want frontdesk", chosen)
	}
	for _, permission := range []protocol.Permission{
		protocol.PermissionRead, protocol.PermissionPost, protocol.PermissionManage,
	} {
		if !relationHeld(evaluation, relationForPermission(permission), access.ScopeTenant) {
			t.Fatalf("ancestor owner does not satisfy %s", permission)
		}
	}

	// The authorizer's most-specific-wins rule is unchanged: an explicit child
	// viewer narrows the inherited owner for read/write decisions.
	source.byResource["frontdesk/night"] = []access.RelationTuple{
		{Relation: access.RelationViewer, SubjectType: access.SubjectTypeAccount, SubjectID: alice.String()},
	}
	evaluation, chosen, err = authorizer.channelRelation(context.Background(), principal, tenantID, "frontdesk/night")
	if err != nil {
		t.Fatalf("channelRelation with direct viewer: %v", err)
	}
	if chosen != "frontdesk/night" {
		t.Fatalf("chosen path = %q, want frontdesk/night", chosen)
	}
	if !relationHeld(evaluation, access.RelationViewer, access.ScopeTenant) {
		t.Fatalf("direct viewer is not readable: %+v", evaluation)
	}
	if relationHeld(evaluation, access.RelationEditor, access.ScopeTenant) ||
		relationHeld(evaluation, access.RelationOwner, access.ScopeTenant) {
		t.Fatalf("direct viewer did not narrow the inherited owner: %+v", evaluation)
	}
}
