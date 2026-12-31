// Accounts, roles and profiles: the identity graph of a tenant
// (change keel-bot-identity-access, A1).
//
// This layer is scalar and document-free: it stores exactly the columns the
// schema declares and never imports internal/botteam (the architecture guard
// keeps the domain package a value package). Validation here is the minimum a
// SQL write needs; normalization and vocabulary checks belong to botteam and
// the A2/A4 callers.
package store

import (
	"context"

	"strings"
	"time"

	"github.com/google/uuid"
)

// AccountRecord is one tenant account row. PasswordHash is the Argon2id
// envelope as produced by A2; the store never interprets it.
type AccountRecord struct {
	TenantID     uuid.UUID
	ID           uuid.UUID
	Username     string
	DisplayName  string
	Kind         string
	PasswordHash string
	IsSuperAdmin bool
	DisabledAt   *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// RoleRecord is one role row: identity and soul, never a permission source.
type RoleRecord struct {
	TenantID    uuid.UUID
	ID          uuid.UUID
	Name        string
	Instruction string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// ProfileRecord binds one account to one role.
type ProfileRecord struct {
	TenantID  uuid.UUID
	ID        uuid.UUID
	AccountID uuid.UUID
	RoleID    uuid.UUID
	CreatedAt time.Time
	UpdatedAt time.Time
}

// CreateAccount inserts an account. A duplicate account id or username is
// ErrConflict; a missing tenant is not checked here (tenants are provisioned by
// the operator path, and accounts have no FK to them for the same reason
// model_settings/agents do not).
func (s *Store) CreateAccount(ctx context.Context, record AccountRecord) (AccountRecord, error) {

	return s.sqlite.createAccount(ctx, record)

}

// GetAccount reads one account by id. Another tenant's account is ErrNotFound.
func (s *Store) GetAccount(ctx context.Context, tenantID, accountID uuid.UUID) (AccountRecord, error) {

	return s.sqlite.getAccount(ctx, tenantID, accountID)

}

// GetAccountByUsername reads one account by login name. The match is
// case-insensitive, mirroring the unique index; the stored spelling is
// returned.
func (s *Store) GetAccountByUsername(ctx context.Context, tenantID uuid.UUID, username string) (AccountRecord, error) {

	return s.sqlite.getAccountByUsername(ctx, tenantID, username)

}

// ListAccounts returns up to limit accounts ordered by username. The result is
// always bounded (see identityListLimit).
func (s *Store) ListAccounts(ctx context.Context, tenantID uuid.UUID, limit int) ([]AccountRecord, error) {

	return s.sqlite.listAccounts(ctx, tenantID, limit)

}

// FirstSuperAdminAccount returns the oldest enabled super admin of a tenant.
// It is the Owner Bot's bootstrap lookup; a miss is (zero, false, nil).
func (s *Store) FirstSuperAdminAccount(ctx context.Context, tenantID uuid.UUID) (AccountRecord, bool, error) {

	return s.sqlite.firstSuperAdminAccount(ctx, tenantID)

}

// UpdateAccountDisplayName updates the display name. Username (login identity)
// and kind are not changed by this method.
func (s *Store) UpdateAccountDisplayName(ctx context.Context, tenantID, accountID uuid.UUID, displayName string) (AccountRecord, error) {

	return s.sqlite.updateAccountDisplayName(ctx, tenantID, accountID, displayName)

}

// SetAccountPasswordHash replaces the stored credential hash. An empty hash is
// allowed (bot/service accounts and a password reset-to-unset); A2 decides when
// that is legal.
func (s *Store) SetAccountPasswordHash(ctx context.Context, tenantID, accountID uuid.UUID, passwordHash string) error {

	return s.sqlite.setAccountPasswordHash(ctx, tenantID, accountID, passwordHash)

}

// SetAccountDisabled soft-deletes (disables) or re-enables an account. Disabling
// sets the mark once; enabling clears it. The row, its bots and its audit
// history stay either way. A super admin cannot be disabled: the deployment must
// always keep at least one, and this is the low-level write every caller shares.
func (s *Store) SetAccountDisabled(ctx context.Context, tenantID, accountID uuid.UUID, disabled bool) error {

	return s.sqlite.setAccountDisabled(ctx, tenantID, accountID, disabled)

	// Enabling an already-enabled account is a no-op success.

}

// CreateRole inserts a role.
func (s *Store) CreateRole(ctx context.Context, record RoleRecord) (RoleRecord, error) {

	return s.sqlite.createRole(ctx, record)

}

// GetRole reads one role.
func (s *Store) GetRole(ctx context.Context, tenantID, roleID uuid.UUID) (RoleRecord, error) {

	return s.sqlite.getRole(ctx, tenantID, roleID)

}

// ListRoles returns up to limit roles ordered by name.
func (s *Store) ListRoles(ctx context.Context, tenantID uuid.UUID, limit int) ([]RoleRecord, error) {

	return s.sqlite.listRoles(ctx, tenantID, limit)

}

// UpdateRole replaces the role's name and instruction.
func (s *Store) UpdateRole(ctx context.Context, record RoleRecord) (RoleRecord, error) {

	return s.sqlite.updateRole(ctx, record)

}

// DeleteRole removes a role. A profile that still references it makes the
// delete ErrConflict (the FK is RESTRICT): rebind or delete the profile first.
func (s *Store) DeleteRole(ctx context.Context, tenantID, roleID uuid.UUID) error {

	return s.sqlite.deleteRole(ctx, tenantID, roleID)

}

// CreateProfile inserts a profile. A missing account or role is ErrConflict
// (the composite FK is tenant-consistent). The account row is share-locked so a
// concurrent exclusive-profile grant replacement cannot interleave with a
// second Profile being attached to the same Account.
func (s *Store) CreateProfile(ctx context.Context, record ProfileRecord) (ProfileRecord, error) {

	return s.sqlite.createProfile(ctx, record)

}

// GetProfile reads one profile.
func (s *Store) GetProfile(ctx context.Context, tenantID, profileID uuid.UUID) (ProfileRecord, error) {

	return s.sqlite.getProfile(ctx, tenantID, profileID)

}

// ListProfiles returns up to limit profiles ordered by profile id.
func (s *Store) ListProfiles(ctx context.Context, tenantID uuid.UUID, limit int) ([]ProfileRecord, error) {

	return s.sqlite.listProfiles(ctx, tenantID, uuid.Nil, limit)

}

// ListProfilesForAccount returns up to limit profiles of one account.
func (s *Store) ListProfilesForAccount(ctx context.Context, tenantID, accountID uuid.UUID, limit int) ([]ProfileRecord, error) {
	if accountID == uuid.Nil {
		return nil, invalidIdentity("list profiles", "account id is required")
	}

	return s.sqlite.listProfiles(ctx, tenantID, accountID, limit)

}

// UpdateProfile rebinds a profile to another account/role pair. The target
// account is share-locked so a grant replacement that is checking exclusivity
// cannot be interleaved with this rebind.
func (s *Store) UpdateProfile(ctx context.Context, record ProfileRecord) (ProfileRecord, error) {

	return s.sqlite.updateProfile(ctx, record)

}

// UpdateProfileWithOwner rebinds a profile and, when its account changes, moves
// the owner relation of every Bot that references it in the same transaction.
// A Bot's owner is the Account named by its Profile (design §3.3), so leaving
// the old tuple behind would let the previous account keep authorizing against
// a Bot that now belongs to someone else.
func (s *Store) UpdateProfileWithOwner(ctx context.Context, record ProfileRecord, oldAccountID, actor uuid.UUID) (ProfileRecord, error) {

	return s.sqlite.updateProfileWithOwner(ctx, record, oldAccountID, actor)

	// The bots table join keeps the move scoped to this profile; the tuple
	// itself stays in the generic relation table.

}

// DeleteProfile removes a profile. A bot still bound to it makes the delete
// ErrConflict; rebind the bot first.
func (s *Store) DeleteProfile(ctx context.Context, tenantID, profileID uuid.UUID) error {

	return s.sqlite.deleteProfile(ctx, tenantID, profileID)

}

// identityRowsResult turns a zero-row write into ErrNotFound.
func identityRowsResult(op string, rows int64) error {
	if rows == 0 {
		return identityWriteError(op, ErrNotFound)
	}
	return nil
}

// nullableUUID renders the nil uuid as NULL for an optional filter.
func nullableUUID(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id
}

func validateAccountRecord(record AccountRecord) error {
	switch {
	case record.TenantID == uuid.Nil:
		return invalidIdentity("account", "tenant id is required")
	case record.ID == uuid.Nil:
		return invalidIdentity("account", "account id is required")
	case strings.TrimSpace(record.Username) == "":
		return invalidIdentity("account", "username is required")
	case strings.TrimSpace(record.DisplayName) == "":
		return invalidIdentity("account", "display name is required")
	case !validAccountKind(record.Kind):
		return invalidIdentity("account", "unknown kind %q (want human, bot or service)", record.Kind)
	}
	return nil
}

// validAccountKind mirrors the accounts_kind_check constraint. The store stays
// independent of botteam; the database constraint and this check say the same
// three words.
func validAccountKind(kind string) bool {
	return kind == "human" || kind == "bot" || kind == "service"
}

func validateRoleRecord(record RoleRecord) error {
	switch {
	case record.TenantID == uuid.Nil:
		return invalidIdentity("role", "tenant id is required")
	case record.ID == uuid.Nil:
		return invalidIdentity("role", "role id is required")
	case strings.TrimSpace(record.Name) == "":
		return invalidIdentity("role", "name is required")
	}
	return nil
}

func validateProfileRecord(record ProfileRecord) error {
	switch {
	case record.TenantID == uuid.Nil:
		return invalidIdentity("profile", "tenant id is required")
	case record.ID == uuid.Nil:
		return invalidIdentity("profile", "profile id is required")
	case record.AccountID == uuid.Nil:
		return invalidIdentity("profile", "account id is required")
	case record.RoleID == uuid.Nil:
		return invalidIdentity("profile", "role id is required")
	}
	return nil
}

func scanAccountRow(row rowScanner) (AccountRecord, error) {
	var record AccountRecord
	err := row.Scan(&record.TenantID, &record.ID, &record.Username, &record.DisplayName,
		&record.Kind, &record.PasswordHash, &record.IsSuperAdmin, &record.DisabledAt,
		&record.CreatedAt, &record.UpdatedAt)
	return record, err
}

func scanRoleRow(row rowScanner) (RoleRecord, error) {
	var record RoleRecord
	err := row.Scan(&record.TenantID, &record.ID, &record.Name, &record.Instruction,
		&record.CreatedAt, &record.UpdatedAt)
	return record, err
}

func scanProfileRow(row rowScanner) (ProfileRecord, error) {
	var record ProfileRecord
	err := row.Scan(&record.TenantID, &record.ID, &record.AccountID, &record.RoleID,
		&record.CreatedAt, &record.UpdatedAt)
	return record, err
}
