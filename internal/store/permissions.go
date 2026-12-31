// Permission groups and grants persistence (change keel-bot-identity-access,
// A1).
//
// The store keeps the rows; it does not evaluate them. A3's access package owns
// the key registry, scope ranking, union and grant ⊆ own. Here a grant is three
// strings and an id, and the only vocabulary enforced is the closed scope and
// subject-type set the database also checks.
package store

import (
	"context"

	"strings"
	"time"

	"github.com/google/uuid"
)

// PermissionGroupRecord is one permission-group row. Builtin groups are seeded
// by the deployment, not by ordinary API calls (A3/A4 own the seeding).
type PermissionGroupRecord struct {
	TenantID  uuid.UUID
	ID        uuid.UUID
	Name      string
	Builtin   bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// PermissionGroupMemberRecord is one account's membership in a group.
type PermissionGroupMemberRecord struct {
	TenantID  uuid.UUID
	GroupID   uuid.UUID
	AccountID uuid.UUID
	AddedBy   uuid.UUID
	CreatedAt time.Time
}

// PermissionGroupGrantRecord is one (key, scope) pair granted to a group.
type PermissionGroupGrantRecord struct {
	TenantID      uuid.UUID
	GroupID       uuid.UUID
	PermissionKey string
	Scope         string
}

// PermissionGrantRecord is one direct grant to an account or a group. The
// subject id is a uuid because both accounts and groups are uuid identities.
type PermissionGrantRecord struct {
	TenantID      uuid.UUID
	ID            uuid.UUID
	SubjectType   string
	SubjectID     uuid.UUID
	PermissionKey string
	Scope         string
	GrantedBy     uuid.UUID
	CreatedAt     time.Time
}

// Permission scopes, ordered from narrowest to widest. The ranking is A3's
// contract; the store only rejects values outside this set.
const (
	PermissionScopeOwn    = "own"
	PermissionScopeTeam   = "team"
	PermissionScopeTenant = "tenant"
	PermissionScopeAll    = "all"
)

// Permission subject type for direct grants. Group authorization is stored
// exclusively in permission_group_grants; a group subject on a direct grant is
// rejected so there is only one group-authorization truth (L5 / A1 decision 5).
const PermissionSubjectAccount = "account"

// ValidPermissionScope reports whether scope is in the closed scope set.
func ValidPermissionScope(scope string) bool {
	switch scope {
	case PermissionScopeOwn, PermissionScopeTeam, PermissionScopeTenant, PermissionScopeAll:
		return true
	}
	return false
}

// ValidPermissionSubject reports whether subjectType is the account (direct
// grants only).
func ValidPermissionSubject(subjectType string) bool {
	return subjectType == PermissionSubjectAccount
}

// CreatePermissionGroup inserts a group. A duplicate id or name (case folded)
// is ErrConflict.
func (s *Store) CreatePermissionGroup(ctx context.Context, record PermissionGroupRecord) (PermissionGroupRecord, error) {

	return s.sqlite.createPermissionGroup(ctx, record)

}

// GetPermissionGroup reads one group.
func (s *Store) GetPermissionGroup(ctx context.Context, tenantID, groupID uuid.UUID) (PermissionGroupRecord, error) {

	return s.sqlite.getPermissionGroup(ctx, tenantID, groupID)

}

// ListPermissionGroups returns up to limit groups ordered by name.
func (s *Store) ListPermissionGroups(ctx context.Context, tenantID uuid.UUID, limit int) ([]PermissionGroupRecord, error) {

	return s.sqlite.listPermissionGroups(ctx, tenantID, limit)

}

// RenamePermissionGroup changes a group's display name.
func (s *Store) RenamePermissionGroup(ctx context.Context, tenantID, groupID uuid.UUID, name string) (PermissionGroupRecord, error) {

	return s.sqlite.renamePermissionGroup(ctx, tenantID, groupID, name)

}

// DeletePermissionGroup removes a group; its memberships and group grants are
// deleted by the ON DELETE CASCADE foreign keys.
func (s *Store) DeletePermissionGroup(ctx context.Context, tenantID, groupID uuid.UUID) error {

	return s.sqlite.deletePermissionGroup(ctx, tenantID, groupID)

}

// AddPermissionGroupMember adds an account to a group. created=false means the
// membership already existed (idempotent); a missing group/account is
// ErrConflict.
func (s *Store) AddPermissionGroupMember(ctx context.Context, tenantID, groupID, accountID, addedBy uuid.UUID) (bool, error) {

	return s.sqlite.addPermissionGroupMember(ctx, tenantID, groupID, accountID, addedBy)

}

// RemovePermissionGroupMember removes a membership; an absent one is
// ErrNotFound.
func (s *Store) RemovePermissionGroupMember(ctx context.Context, tenantID, groupID, accountID uuid.UUID) error {

	return s.sqlite.removePermissionGroupMember(ctx, tenantID, groupID, accountID)

}

// ListPermissionGroupMembers returns up to limit memberships of one group.
func (s *Store) ListPermissionGroupMembers(ctx context.Context, tenantID, groupID uuid.UUID, limit int) ([]PermissionGroupMemberRecord, error) {

	return s.sqlite.listPermissionGroupMembers(ctx, tenantID, groupID, limit)

}

// AddPermissionGroupGrant adds one (key, scope) grant to a group. created=false
// means the exact pair already existed; a missing group is ErrConflict.
func (s *Store) AddPermissionGroupGrant(ctx context.Context, tenantID, groupID uuid.UUID, permissionKey, scope string) (bool, error) {

	return s.sqlite.addPermissionGroupGrant(ctx, tenantID, groupID, permissionKey, scope)

}

// RemovePermissionGroupGrant removes one exact (key, scope) pair; an absent
// pair is ErrNotFound.
func (s *Store) RemovePermissionGroupGrant(ctx context.Context, tenantID, groupID uuid.UUID, permissionKey, scope string) error {

	return s.sqlite.removePermissionGroupGrant(ctx, tenantID, groupID, permissionKey, scope)

}

// ListPermissionGroupGrants returns up to limit grants of one group.
func (s *Store) ListPermissionGroupGrants(ctx context.Context, tenantID, groupID uuid.UUID, limit int) ([]PermissionGroupGrantRecord, error) {

	return s.sqlite.listPermissionGroupGrants(ctx, tenantID, groupID, limit)

}

// CreatePermissionGrant inserts one direct grant. The same
// (subject, key, scope) tuple twice is ErrConflict; a different scope for the
// same key is a legal additional row (the union takes the maximum).
func (s *Store) CreatePermissionGrant(ctx context.Context, record PermissionGrantRecord) (PermissionGrantRecord, error) {

	return s.sqlite.createPermissionGrant(ctx, record)

}

// ListPermissionGrants returns up to limit direct grants of one subject. The
// read is bounded; crossing the bound is an error, never a silent truncation,
// because a dropped grant would make authorization depend on row order
// (A4.2a §7: 直授读取 >500 报错).
func (s *Store) ListPermissionGrants(ctx context.Context, tenantID uuid.UUID, subjectType string, subjectID uuid.UUID, limit int) ([]PermissionGrantRecord, error) {

	return s.sqlite.listPermissionGrants(ctx, tenantID, subjectType, subjectID, limit)

}

// DeletePermissionGrant removes one direct grant by id.
func (s *Store) DeletePermissionGrant(ctx context.Context, tenantID, grantID uuid.UUID) error {

	return s.sqlite.deletePermissionGrant(ctx, tenantID, grantID)

}

func validatePermissionGroupRecord(record PermissionGroupRecord) error {
	switch {
	case record.TenantID == uuid.Nil:
		return invalidIdentity("permission group", "tenant id is required")
	case record.ID == uuid.Nil:
		return invalidIdentity("permission group", "group id is required")
	case strings.TrimSpace(record.Name) == "":
		return invalidIdentity("permission group", "name is required")
	}
	return nil
}

// validatePermissionGrantFields checks the two strings every grant carries. The
// key's existence in the permission registry is A3's check; here a key must at
// least be a non-empty token without whitespace.
func validatePermissionGrantFields(permissionKey, scope string) error {
	switch {
	case permissionKey == "":
		return invalidIdentity("permission grant", "permission key is required")
	case strings.ContainsAny(permissionKey, " \t\r\n"):
		return invalidIdentity("permission grant", "permission key %q must not contain whitespace", permissionKey)
	case !ValidPermissionScope(scope):
		return invalidIdentity("permission grant", "unknown scope %q (want own, team, tenant or all)", scope)
	}
	return nil
}

func scanPermissionGroupRow(row rowScanner) (PermissionGroupRecord, error) {
	var record PermissionGroupRecord
	err := row.Scan(&record.TenantID, &record.ID, &record.Name, &record.Builtin,
		&record.CreatedAt, &record.UpdatedAt)
	return record, err
}

func scanPermissionGrantRow(row rowScanner) (PermissionGrantRecord, error) {
	var record PermissionGrantRecord
	err := row.Scan(&record.TenantID, &record.ID, &record.SubjectType, &record.SubjectID,
		&record.PermissionKey, &record.Scope, &record.GrantedBy, &record.CreatedAt)
	return record, err
}
