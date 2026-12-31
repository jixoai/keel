// Permission-group read projections for the access adapter
// (change keel-bot-identity-access, A4.1).
//
// The A1 store writes groups, members and grants one row at a time. The access
// adapter needs the two joined reads it cannot express with those methods: the
// grants an account receives through every group it belongs to, and the groups
// of one account. Keeping the joins here (instead of in internal/accesswire)
// preserves the rule that internal/access and its adapters never hand-write SQL
// against the tenant schema.
package store

import (
	"context"

	"github.com/google/uuid"
)

// maxAccountGroupGrants bounds the group-grant join for one account. The bound
// is far above any real preset combination; crossing it is an error, never a
// silent truncation, because a dropped grant would make authorization depend on
// row order.
const maxAccountGroupGrants = 2000

// ListPermissionGroupGrantsForAccount returns every (key, scope) granted to the
// account through its group memberships. Direct grants are NOT included: they
// have their own read path (ListPermissionGrants), and the access GrantSource
// contract keeps the two sources distinct (A1 decision 5).
func (s *Store) ListPermissionGroupGrantsForAccount(ctx context.Context, tenantID, accountID uuid.UUID, limit int) ([]PermissionGroupGrantRecord, error) {

	return s.sqlite.listPermissionGroupGrantsForAccount(ctx, tenantID, accountID, limit)

}

// ListPermissionGroupsForAccount returns the groups an account belongs to.
func (s *Store) ListPermissionGroupsForAccount(ctx context.Context, tenantID, accountID uuid.UUID, limit int) ([]PermissionGroupRecord, error) {

	return s.sqlite.listPermissionGroupsForAccount(ctx, tenantID, accountID, limit)

}

// PermissionGroupMembership answers the relation-source question "is this
// account a member of this group?" while distinguishing an absent group
// (ErrNotFound, which the access adapter turns into a fail-closed unresolved
// subject) from a group the account simply is not in (false, nil).
func (s *Store) PermissionGroupMembership(ctx context.Context, tenantID, groupID, accountID uuid.UUID) (bool, error) {

	return s.sqlite.permissionGroupMembership(ctx, tenantID, groupID, accountID)

	// The group must exist for "not a member" to be a resolvable answer.

}

// PermissionGroupHasEnabledMember reports whether the group exists and has at
// least one enabled account member. It is the active-principal test for a group
// owner: an empty group, or one holding only disabled accounts, authorizes
// nobody.
func (s *Store) PermissionGroupHasEnabledMember(ctx context.Context, tenantID, groupID uuid.UUID) (bool, error) {

	return s.sqlite.permissionGroupHasEnabledMember(ctx, tenantID, groupID)

}

// UpsertBuiltinPermissionGroup creates or refreshes a built-in group row. Only
// the deployment seed calls it: builtin is forced true, and a name conflict
// with a group of another id is ErrConflict (the seed then refuses to start
// instead of silently hijacking a user-created group).
func (s *Store) UpsertBuiltinPermissionGroup(ctx context.Context, tenantID, groupID uuid.UUID, name string) (PermissionGroupRecord, error) {

	return s.sqlite.upsertBuiltinPermissionGroup(ctx, tenantID, groupID, name)

}

// ReplacePermissionGroupGrants makes the group's grant set exactly grants. It
// runs in one transaction so a concurrent effective-permission read never sees
// a half-replaced preset. Only the built-in seed uses it; the API writes one
// pair at a time.
func (s *Store) ReplacePermissionGroupGrants(ctx context.Context, tenantID, groupID uuid.UUID, grants []PermissionGroupGrantRecord) error {

	return s.sqlite.replacePermissionGroupGrants(ctx, tenantID, groupID, grants)

}

// Relation fan-in bound for one batch visibility read. It is deliberately
// larger than the listing page bound and smaller than "unbounded"; crossing it
// is an error, not a silent truncation (a truncated tuple could hide a grant).
const maxBatchRelationRows = 20000

// ListResourceRelationsForResources returns the tuples of many resources of one
// type, keyed by resource id. A missing id simply has no tuples. The read is
// tenant-scoped and bounded; exceeding the bound fails closed.
func (s *Store) ListResourceRelationsForResources(ctx context.Context, tenantID uuid.UUID, resourceType string, ids []string, limit int) (map[string][]ResourceRelation, error) {

	return s.sqlite.listResourceRelationsForResources(ctx, tenantID, resourceType, ids, limit)

	// Fail closed instead of returning a truncated tuple set: a dropped
	// tuple could hide a grant or a share.

}
