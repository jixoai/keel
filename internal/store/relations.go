// Resource relations (ReBAC-lite) persistence
// (change keel-bot-identity-access, A1).
//
// One row is a relation tuple: (resource_type, resource_id, relation,
// subject_type, subject_id), tenant-scoped. The relation and subject-type
// vocabularies are closed; resource_type stays open so new resource kinds need
// no migration. This layer writes and reads tuples; A3's evaluator owns the
// "which key plus which relation" decision.
package store

import (
	"context"
	"errors"

	"strings"
	"time"

	"github.com/google/uuid"
)

// ErrRelationGuardRejected means a guarded relation delete rolled back: the
// keeper callback found the post-delete relation set no longer satisfies its
// invariant (the board last-owner guard uses this).
var ErrRelationGuardRejected = errors.New("store: guarded relation delete rejected")

// RelationGuardReader exposes the identity reads a guarded-delete keeper may
// perform. Every method reads through the same transaction that holds the
// delete lock, so account-disabled, group-membership and team-roster state
// cannot change between the delete and the keeper's decision. Implementations
// MUST use the transaction, never the pool.
type RelationGuardReader interface {
	Account(ctx context.Context, tenantID, accountID uuid.UUID) (AccountRecord, bool, error)
	GroupHasEnabledMember(ctx context.Context, tenantID, groupID uuid.UUID) (bool, error)
	TeamBotHasRoster(ctx context.Context, tenantID uuid.UUID, teamBotID string) (bool, error)
}

// Relation vocabulary (L3). There is no deny and no recursive rewrite.
const (
	RelationOwner      = "owner"
	RelationTeamMember = "team_member"
	RelationViewer     = "viewer"
	RelationEditor     = "editor"
)

// Relation subject types. A group is the permission group; a team_bot subject
// lets a team share a resource without becoming a permission subject itself.
const (
	RelationSubjectAccount = "account"
	RelationSubjectGroup   = "group"
	RelationSubjectTeamBot = "team_bot"
)

// ValidRelation reports whether relation is in the closed vocabulary.
func ValidRelation(relation string) bool {
	switch relation {
	case RelationOwner, RelationTeamMember, RelationViewer, RelationEditor:
		return true
	}
	return false
}

// ValidRelationSubject reports whether subjectType is account, group or
// team_bot.
func ValidRelationSubject(subjectType string) bool {
	switch subjectType {
	case RelationSubjectAccount, RelationSubjectGroup, RelationSubjectTeamBot:
		return true
	}
	return false
}

// ResourceRelation is one stored relation tuple.
type ResourceRelation struct {
	TenantID     uuid.UUID
	ResourceType string
	ResourceID   string
	Relation     string
	SubjectType  string
	SubjectID    string
	CreatedBy    uuid.UUID
	CreatedAt    time.Time
}

// PutResourceRelation writes one tuple. created=false means the exact tuple
// already existed (idempotent), not a failure.
func (s *Store) PutResourceRelation(ctx context.Context, relation ResourceRelation) (bool, error) {

	return s.sqlite.putResourceRelation(ctx, relation)

}

// DeleteResourceRelation removes one exact tuple. An absent tuple is
// ErrNotFound.
func (s *Store) DeleteResourceRelation(ctx context.Context, tenantID uuid.UUID, resourceType, resourceID, relation, subjectType, subjectID string) error {

	return s.sqlite.deleteResourceRelation(ctx, tenantID, resourceType, resourceID, relation, subjectType, subjectID)

}

// DeleteResourceRelationGuarded removes one exact tuple atomically and lets the
// caller veto the result against the resource's remaining relation set.
//
// PostgreSQL holds a transaction-scoped advisory lock keyed by
// (tenant, resource_type, resource_id) for the whole delete + re-read, so two
// concurrent removals on one channel serialize. SQLite takes the tenant's
// BEGIN IMMEDIATE writer slot. After the delete, every remaining tuple of the
// resource and ancestorIDs is read inside the same transaction and passed to
// keep. When keep returns false (or an error) the delete rolls back and
// ErrRelationGuardRejected is returned; ErrNotFound means the exact tuple was
// absent. keep runs while the transaction/lock is held: it may use the
// RelationGuardReader (which reads through the transaction) but MUST NOT call
// back into Store.
func (s *Store) DeleteResourceRelationGuarded(ctx context.Context, relation ResourceRelation, ancestorIDs []string, keep func(RelationGuardReader, []ResourceRelation) (bool, error)) error {

	return s.sqlite.deleteResourceRelationGuarded(ctx, relation, ancestorIDs, keep)

}

// PutResourceRelationIfOrphan writes one relation only when the resource, every
// ancestor in ancestorIDs, and every descendant path have no relation tuples at
// all. It is the explicit adoption path for a resource whose ACL was never
// written (keel-board-v1 Phase 1 P0-1): a board.manage holder may claim a fully
// relation-free board channel, but can never take over a channel whose own,
// inherited or descendant ACL already authorizes somebody. (Adopting a parent
// must not implicitly reach a child that already has an exact relation through
// the authorizer's ancestor walk.)
//
// The emptiness check and the insert share one transaction. Every checked id
// takes a transaction-scoped advisory lock (sorted), so two concurrent adopters
// of the same channel or of an ancestor/descendant pair cannot both become
// owner. created=false means an existing relation was found; the caller keeps
// whatever ACL it had.
func (s *Store) PutResourceRelationIfOrphan(ctx context.Context, relation ResourceRelation, ancestorIDs []string) (bool, error) {

	return s.sqlite.putResourceRelationIfOrphan(ctx, relation, ancestorIDs)

}

// HasResourceRelation reports whether one exact tuple exists.
func (s *Store) HasResourceRelation(ctx context.Context, tenantID uuid.UUID, resourceType, resourceID, relation, subjectType, subjectID string) (bool, error) {

	return s.sqlite.hasResourceRelation(ctx, tenantID, resourceType, resourceID, relation, subjectType, subjectID)

}

// ListResourceRelations returns up to limit tuples of one resource, ordered by
// relation then subject.
func (s *Store) ListResourceRelations(ctx context.Context, tenantID uuid.UUID, resourceType, resourceID string, limit int) ([]ResourceRelation, error) {

	return s.sqlite.listResourceRelations(ctx, tenantID, resourceType, resourceID, limit)

}

// ListResourceRelationsForSubject returns up to limit tuples held by one
// subject. An empty resourceType means every resource type.
func (s *Store) ListResourceRelationsForSubject(ctx context.Context, tenantID uuid.UUID, subjectType, subjectID, resourceType string, limit int) ([]ResourceRelation, error) {

	return s.sqlite.listResourceRelationsForSubject(ctx, tenantID, subjectType, subjectID, resourceType, limit)

}

// ResourceOwnerAccounts returns the owner account of every named resource, in
// one query. A resource with no owner tuple is absent from the map (the caller
// decides whether that is an error); a malformed stored subject is an error
// rather than a silently dropped row.
func (s *Store) ResourceOwnerAccounts(ctx context.Context, tenantID uuid.UUID, resourceType string, resourceIDs []string) (map[string]uuid.UUID, error) {

	return s.sqlite.resourceOwnerAccounts(ctx, tenantID, resourceType, resourceIDs)

}

// ResourceRelationCounts counts the named relations on each resource, in one
// query. It powers the "shared" badge on a list without a query per row.
func (s *Store) ResourceRelationCounts(ctx context.Context, tenantID uuid.UUID, resourceType string, resourceIDs []string, relations []string) (map[string]int, error) {

	return s.sqlite.resourceRelationCounts(ctx, tenantID, resourceType, resourceIDs, relations)

}

// normalizedIDs trims and de-duplicates a bounded resource-id list.
func normalizedIDs(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func validateResourceRelation(relation ResourceRelation) error {
	if err := validateResourceRelationTuple(relation); err != nil {
		return err
	}
	if relation.CreatedBy == uuid.Nil {
		return invalidIdentity("resource relation", "created-by account is required")
	}
	return nil
}

// validateResourceRelationTuple checks the tuple itself; reads and deletes do
// not need (or know) the original creator.
func validateResourceRelationTuple(relation ResourceRelation) error {
	switch {
	case relation.TenantID == uuid.Nil:
		return invalidIdentity("resource relation", "tenant id is required")
	case relation.ResourceType == "":
		return invalidIdentity("resource relation", "resource type is required")
	case relation.ResourceID == "":
		return invalidIdentity("resource relation", "resource id is required")
	case !ValidRelation(relation.Relation):
		return invalidIdentity("resource relation", "unknown relation %q (want owner, team_member, viewer or editor)", relation.Relation)
	case !ValidRelationSubject(relation.SubjectType):
		return invalidIdentity("resource relation", "unknown subject type %q (want account, group or team_bot)", relation.SubjectType)
	case relation.SubjectID == "":
		return invalidIdentity("resource relation", "subject id is required")
	}
	return nil
}

func scanResourceRelationRow(row rowScanner) (ResourceRelation, error) {
	var relation ResourceRelation
	err := row.Scan(&relation.TenantID, &relation.ResourceType, &relation.ResourceID,
		&relation.Relation, &relation.SubjectType, &relation.SubjectID,
		&relation.CreatedBy, &relation.CreatedAt)
	return relation, err
}
