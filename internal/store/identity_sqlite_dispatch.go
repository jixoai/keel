// SQLite identity dispatch surface (change keel-bot-identity-access; SQLite
// parity slice).
//
// The identity/auth/bot/role/profile/grant/quota/API-key methods are written
// against PostgreSQL SQL in their own files. A SQLite deployment cannot run
// that SQL, so each of those Store methods starts with a nil check on this
// interface and delegates to the sqlite-backed implementation
// (sqlite_identity.go). When the field is nil the
// existing PostgreSQL path runs unchanged.
//
// The interface lives in an untagged file (the default PostgreSQL build must
// compile it) but contains no driver types: it is only the method set. The
// concrete implementation and the per-tenant file routing live behind the
// SQLite dispatch, exactly like sqliteSubset.
package store

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type sqliteIdentityStore interface {
	// Accounts, roles and profiles (accounts.go).
	createAccount(context.Context, AccountRecord) (AccountRecord, error)
	getAccount(context.Context, uuid.UUID, uuid.UUID) (AccountRecord, error)
	getAccountByUsername(context.Context, uuid.UUID, string) (AccountRecord, error)
	listAccounts(context.Context, uuid.UUID, int) ([]AccountRecord, error)
	firstSuperAdminAccount(context.Context, uuid.UUID) (AccountRecord, bool, error)
	updateAccountDisplayName(context.Context, uuid.UUID, uuid.UUID, string) (AccountRecord, error)
	updateAccountDisplayNameAudited(context.Context, uuid.UUID, uuid.UUID, string, uuid.UUID) (AccountRecord, error)
	setAccountPasswordHash(context.Context, uuid.UUID, uuid.UUID, string) error
	setAccountDisabled(context.Context, uuid.UUID, uuid.UUID, bool) error
	createRole(context.Context, RoleRecord) (RoleRecord, error)
	getRole(context.Context, uuid.UUID, uuid.UUID) (RoleRecord, error)
	listRoles(context.Context, uuid.UUID, int) ([]RoleRecord, error)
	updateRole(context.Context, RoleRecord) (RoleRecord, error)
	deleteRole(context.Context, uuid.UUID, uuid.UUID) error
	createProfile(context.Context, ProfileRecord) (ProfileRecord, error)
	getProfile(context.Context, uuid.UUID, uuid.UUID) (ProfileRecord, error)
	listProfiles(context.Context, uuid.UUID, uuid.UUID, int) ([]ProfileRecord, error)
	updateProfile(context.Context, ProfileRecord) (ProfileRecord, error)
	updateProfileWithOwner(context.Context, ProfileRecord, uuid.UUID, uuid.UUID) (ProfileRecord, error)
	deleteProfile(context.Context, uuid.UUID, uuid.UUID) error

	// Bots and team bots (bots.go, team_bots.go).
	createBot(context.Context, BotRecord) (BotRecord, error)
	createBotWithOwner(context.Context, BotRecord, uuid.UUID, uuid.UUID) (BotRecord, error)
	createBotWithAccountProfile(context.Context, AccountRecord, RoleRecord, ProfileRecord, BotRecord, uuid.UUID) (BotRecord, error)
	updateBotWithOwner(context.Context, BotRecord, bool, uuid.UUID, uuid.UUID, uuid.UUID) (BotRecord, error)
	updateBotWithGrantReplacement(context.Context, BotRecord, bool, uuid.UUID, []GrantKeyScope, uuid.UUID) (BotRecord, GrantReplacement, error)
	createAccountGrants(context.Context, uuid.UUID, uuid.UUID, []GrantKeyScope, uuid.UUID) error
	getBot(context.Context, uuid.UUID, string) (BotRecord, error)
	listBots(context.Context, uuid.UUID, bool, int) ([]BotRecord, error)
	updateBot(context.Context, BotRecord, bool) (BotRecord, error)
	archiveBot(context.Context, uuid.UUID, string) error
	deleteBot(context.Context, uuid.UUID, string) error
	providersReferencingProvider(context.Context, uuid.UUID, string) ([]ProviderReference, error)
	createTeamBot(context.Context, TeamBotRecord) (TeamBotRecord, error)
	createTeamBotWithOwner(context.Context, TeamBotRecord, uuid.UUID, uuid.UUID) (TeamBotRecord, error)
	getTeamBot(context.Context, uuid.UUID, string) (TeamBotRecord, error)
	listTeamBots(context.Context, uuid.UUID, bool, int) ([]TeamBotRecord, error)
	updateTeamBot(context.Context, TeamBotRecord, int64) (TeamBotRecord, error)
	archiveTeamBot(context.Context, uuid.UUID, string) error
	deleteTeamBot(context.Context, uuid.UUID, string) error

	// Bot API keys (bot_keys.go). The lookup happens before the tenant is
	// known, so SQLite scans the initialized tenant files.
	createBotAPIKey(context.Context, uuid.UUID, uuid.UUID, []byte, string, uuid.UUID, string, string) (BotAPIKey, error)
	lookupBotAPIKey(context.Context, []byte) (BotAPIKey, error)
	revokeBotAPIKey(context.Context, uuid.UUID, uuid.UUID) error
	revokeBotAPIKeyAudited(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (BotAPIKey, error)
	getBotAPIKey(context.Context, uuid.UUID, uuid.UUID) (BotAPIKey, error)
	touchBotAPIKey(context.Context, uuid.UUID, uuid.UUID, time.Time) error
	listBotAPIKeys(context.Context, uuid.UUID, string, int) ([]BotAPIKey, error)

	// Account API keys (account_keys.go). The lookup happens before the tenant
	// is known, so SQLite scans the initialized tenant files.
	createAccountAPIKey(context.Context, uuid.UUID, uuid.UUID, []byte, string, uuid.UUID, string) (AccountAPIKey, error)
	createAccountAPIKeyAudited(context.Context, uuid.UUID, uuid.UUID, []byte, string, uuid.UUID, string, uuid.UUID) (AccountAPIKey, error)
	createAccountWithAPIKeyAudited(context.Context, AccountRecord, uuid.UUID, []byte, string, string, uuid.UUID, bool) (AccountRecord, AccountAPIKey, error)
	lookupAccountAPIKey(context.Context, []byte) (AccountAPIKey, error)
	getAccountAPIKey(context.Context, uuid.UUID, uuid.UUID) (AccountAPIKey, error)
	revokeAccountAPIKey(context.Context, uuid.UUID, uuid.UUID) error
	revokeAccountAPIKeyAudited(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (AccountAPIKey, error)
	touchAccountAPIKey(context.Context, uuid.UUID, uuid.UUID, time.Time) error
	listAccountAPIKeys(context.Context, uuid.UUID, uuid.UUID, int) ([]AccountAPIKey, error)

	// Browser auth sessions (auth_sessions.go). GetAuthSessionByID resolves the
	// cookie before the tenant is known.
	createAuthSession(context.Context, AuthSession) (AuthSession, error)
	getAuthSessionByID(context.Context, uuid.UUID) (AuthSession, error)
	getAuthSession(context.Context, uuid.UUID, uuid.UUID) (AuthSession, error)
	revokeAuthSession(context.Context, uuid.UUID, uuid.UUID) error
	revokeAuthSessionsForAccount(context.Context, uuid.UUID, uuid.UUID) (int64, error)
	listAuthSessionsForAccount(context.Context, uuid.UUID, uuid.UUID, int) ([]AuthSession, error)

	// Permission groups, members, grants and direct grants (permissions.go,
	// permission_reads.go).
	createPermissionGroup(context.Context, PermissionGroupRecord) (PermissionGroupRecord, error)
	getPermissionGroup(context.Context, uuid.UUID, uuid.UUID) (PermissionGroupRecord, error)
	listPermissionGroups(context.Context, uuid.UUID, int) ([]PermissionGroupRecord, error)
	renamePermissionGroup(context.Context, uuid.UUID, uuid.UUID, string) (PermissionGroupRecord, error)
	deletePermissionGroup(context.Context, uuid.UUID, uuid.UUID) error
	addPermissionGroupMember(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, uuid.UUID) (bool, error)
	removePermissionGroupMember(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) error
	listPermissionGroupMembers(context.Context, uuid.UUID, uuid.UUID, int) ([]PermissionGroupMemberRecord, error)
	addPermissionGroupGrant(context.Context, uuid.UUID, uuid.UUID, string, string) (bool, error)
	removePermissionGroupGrant(context.Context, uuid.UUID, uuid.UUID, string, string) error
	listPermissionGroupGrants(context.Context, uuid.UUID, uuid.UUID, int) ([]PermissionGroupGrantRecord, error)
	createPermissionGrant(context.Context, PermissionGrantRecord) (PermissionGrantRecord, error)
	listPermissionGrants(context.Context, uuid.UUID, string, uuid.UUID, int) ([]PermissionGrantRecord, error)
	deletePermissionGrant(context.Context, uuid.UUID, uuid.UUID) error
	listPermissionGroupGrantsForAccount(context.Context, uuid.UUID, uuid.UUID, int) ([]PermissionGroupGrantRecord, error)
	listPermissionGroupsForAccount(context.Context, uuid.UUID, uuid.UUID, int) ([]PermissionGroupRecord, error)
	permissionGroupMembership(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (bool, error)
	permissionGroupHasEnabledMember(context.Context, uuid.UUID, uuid.UUID) (bool, error)
	upsertBuiltinPermissionGroup(context.Context, uuid.UUID, uuid.UUID, string) (PermissionGroupRecord, error)
	replacePermissionGroupGrants(context.Context, uuid.UUID, uuid.UUID, []PermissionGroupGrantRecord) error

	// ReBAC-lite relations (relations.go), including the board adoption path.
	putResourceRelation(context.Context, ResourceRelation) (bool, error)
	deleteResourceRelation(context.Context, uuid.UUID, string, string, string, string, string) error
	deleteResourceRelationGuarded(context.Context, ResourceRelation, []string, func(RelationGuardReader, []ResourceRelation) (bool, error)) error
	putResourceRelationIfOrphan(context.Context, ResourceRelation, []string) (bool, error)
	hasResourceRelation(context.Context, uuid.UUID, string, string, string, string, string) (bool, error)
	listResourceRelations(context.Context, uuid.UUID, string, string, int) ([]ResourceRelation, error)
	listResourceRelationsForSubject(context.Context, uuid.UUID, string, string, string, int) ([]ResourceRelation, error)
	resourceOwnerAccounts(context.Context, uuid.UUID, string, []string) (map[string]uuid.UUID, error)
	resourceRelationCounts(context.Context, uuid.UUID, string, []string, []string) (map[string]int, error)
	listResourceRelationsForResources(context.Context, uuid.UUID, string, []string, int) (map[string][]ResourceRelation, error)

	// Auth audit, bootstrap and audited lifecycle writes (auth_events.go,
	// bootstrap.go), plus the bounded audit read projection (audit_reads.go).
	recordAuthEvent(context.Context, AuthEvent) (int64, error)
	listAuthEvents(context.Context, uuid.UUID, AuthEventFilter, int) ([]AuthEvent, error)
	hasSuperAdmin(context.Context) (bool, error)
	accountMustChangePassword(context.Context, uuid.UUID, uuid.UUID) (bool, error)
	queryAuditEvents(context.Context, uuid.UUID, AuditReadFilter) (AuditEventPage, error)
	getAuditEventByID(context.Context, uuid.UUID, int64) (AuditEventRecord, error)
	auditGrantableGroups(context.Context, uuid.UUID, []string) (map[string][]string, error)
	createBootstrapToken(context.Context, uuid.UUID, []byte, time.Time, string) (int64, error)
	ensureBootstrapToken(context.Context, uuid.UUID, []byte, time.Time, string) (bool, error)
	ensureLiveBootstrapToken(context.Context, uuid.UUID, []byte, time.Time, time.Duration) (bool, error)
	liveBootstrapToken(context.Context, uuid.UUID, time.Time) (bool, error)
	bootstrapTokenState(context.Context, uuid.UUID, []byte, time.Time) (BootstrapTokenState, error)
	bootstrapSuperAdmin(context.Context, BootstrapParams) (AccountRecord, error)
	createAccountAudited(context.Context, AccountRecord, uuid.UUID) (AccountRecord, error)
	changeAccountPassword(context.Context, uuid.UUID, uuid.UUID, string, uuid.UUID) (AccountRecord, error)
	resetAccountPassword(context.Context, uuid.UUID, uuid.UUID, string, string, uuid.UUID, string, string) (AccountRecord, error)
	disableAccountAudited(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, bool, string) (AccountRecord, error)

	// Session ownership writes and the owner-relation read (session_ownership.go).
	createOwnedSession(context.Context, SessionOwnership) error
	createAccountOwnedSession(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, string) error
	sessionOwnerAccount(context.Context, uuid.UUID, uuid.UUID) (uuid.UUID, bool, error)

	// Quota rows live in the control database (byte_usage.go).
	getTenantQuota(context.Context, uuid.UUID) (TenantQuota, error)
	setTenantQuota(context.Context, uuid.UUID, int, int64, int64) error
}
