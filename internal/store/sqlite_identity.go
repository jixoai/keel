// SQLite implementation of the identity/auth/bot/role/profile/grant/quota/
// API-key surface (change keel-bot-identity-access; SQLite parity slice).
//
// The PostgreSQL methods stay the reference semantics: same validation, same
// sentinel errors (ErrNotFound, ErrConflict, ErrInvalid), same bounded list
// limits and the same one-transaction ownership writes. The SQL is rewritten
// for the SQLite tenant file:
//
//   - UUIDs and JSON documents are TEXT, times are INTEGER Unix microseconds;
//   - boolean columns are INTEGER 0/1;
//   - the tenant file is the isolation boundary, and every statement still
//     carries its own tenant_id predicate (SQLite has no RLS);
//   - every write runs under the per-file write coordinator via
//     withTenantWrite/withTenantWriteTx, never a raw uncoordinated Exec.
//
// Two PostgreSQL constraints name a row before its tenant is known: the global
// auth_sessions.session_id index and the global bot_api_keys.key_hash index.
// One SQLite file per tenant cannot express either. The backend resolves those
// lookups by scanning the initialized tenant catalog (the same explicit
// operator scan the run queue uses) and checks the catalog on create. Within a
// tenant the per-file unique indexes still apply, so a duplicate is a conflict.
//
// Unknown-tenant reads answer what PostgreSQL's empty database answers: a
// single-row read is ErrNotFound and a list/map is empty. Writes deliberately
// keep the routing miss (ErrNoTenant): SQLite cannot create a tenant file for a
// tenant id the control catalog does not provision, so the operator must create
// the tenant first. Credential scans only cover initialized tenants; an
// uninitialized tenant has no file and therefore no rows.
package store

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/sqliteadapter"
	"github.com/jixoai/keel/internal/store/storage"
)

// --- shared helpers -------------------------------------------------------

// sqliteIdentityQuerier is the statement surface shared by a tenant adapter and
// one transaction. It intentionally does not include Begin/Commit: an identity
// helper never starts a nested transaction.
type sqliteIdentityQuerier interface {
	storage.Queryer
	storage.RowQueryer
	storage.Executor
}

func parseSQLiteUUID(value string) (uuid.UUID, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(value))
	if err != nil {
		return uuid.Nil, fmt.Errorf("store: invalid stored uuid %q: %w", value, err)
	}
	return parsed, nil
}

func microsOrNil(value *time.Time) any {
	if value == nil {
		return nil
	}
	return value.UTC().UnixMicro()
}

func microsPointer(value sql.NullInt64) *time.Time {
	if !value.Valid {
		return nil
	}
	at := microTime(value.Int64)
	return &at
}

func sqliteBoolArg(value bool) int64 {
	if value {
		return 1
	}
	return 0
}

// sqliteAvatarArg passes a JSON document or SQL NULL for an unset avatar. Like
// the PostgreSQL path, an empty document is not turned into '{}': NULL is the
// only "not set", so a read never has to interpret two spellings.
func sqliteAvatarArg(avatar json.RawMessage) any {
	if len(avatar) == 0 {
		return nil
	}
	return string(avatar)
}

// identityReadError classifies a single-row read. A routing miss (the tenant
// has no catalog row, so no file exists) is PostgreSQL's empty-table answer:
// ErrNotFound. Writes do not use this: a write to an unprovisioned tenant stays
// ErrNoTenant because SQLite cannot invent a tenant file.
func identityReadError(op string, err error) error {
	if errors.Is(err, ErrNoTenant) {
		return fmt.Errorf("%s: %w", op, ErrNotFound)
	}
	return identityWriteError(op, err)
}

// identityReadList is the list form of identityReadError: PostgreSQL answers
// an unknown tenant with an empty page, not an error.
func identityReadList[T any](values []T, err error, op string) ([]T, error) {
	if errors.Is(err, ErrNoTenant) {
		return []T{}, nil
	}
	if err != nil {
		return nil, identityWriteError(op, err)
	}
	return values, nil
}

// identityReadMap is the map form for the relation/credential projections.
func identityReadMap[K comparable, V any](values map[K]V, err error, op string) (map[K]V, error) {
	if errors.Is(err, ErrNoTenant) {
		return map[K]V{}, nil
	}
	if err != nil {
		return nil, identityWriteError(op, err)
	}
	return values, nil
}

func scanAccountSQLite(row storage.Row) (AccountRecord, error) {
	var (
		record       AccountRecord
		rawTenant    string
		rawAccount   string
		passwordHash sql.NullString
		superAdmin   int64
		disabledAt   sql.NullInt64
		createdAt    int64
		updatedAt    int64
	)
	if err := row.Scan(&rawTenant, &rawAccount, &record.Username, &record.DisplayName,
		&record.Kind, &passwordHash, &superAdmin, &disabledAt, &createdAt, &updatedAt); err != nil {
		return AccountRecord{}, err
	}
	var err error
	if record.TenantID, err = parseSQLiteUUID(rawTenant); err != nil {
		return AccountRecord{}, err
	}
	if record.ID, err = parseSQLiteUUID(rawAccount); err != nil {
		return AccountRecord{}, err
	}
	if passwordHash.Valid {
		record.PasswordHash = passwordHash.String
	}
	record.IsSuperAdmin = superAdmin != 0
	record.DisabledAt = microsPointer(disabledAt)
	record.CreatedAt = microTime(createdAt)
	record.UpdatedAt = microTime(updatedAt)
	return record, nil
}

func scanRoleSQLite(row storage.Row) (RoleRecord, error) {
	var (
		record    RoleRecord
		rawTenant string
		rawRole   string
		createdAt int64
		updatedAt int64
	)
	if err := row.Scan(&rawTenant, &rawRole, &record.Name, &record.Instruction,
		&createdAt, &updatedAt); err != nil {
		return RoleRecord{}, err
	}
	var err error
	if record.TenantID, err = parseSQLiteUUID(rawTenant); err != nil {
		return RoleRecord{}, err
	}
	if record.ID, err = parseSQLiteUUID(rawRole); err != nil {
		return RoleRecord{}, err
	}
	record.CreatedAt = microTime(createdAt)
	record.UpdatedAt = microTime(updatedAt)
	return record, nil
}

func scanProfileSQLite(row storage.Row) (ProfileRecord, error) {
	var (
		record     ProfileRecord
		rawTenant  string
		rawProfile string
		rawAccount string
		rawRole    string
		createdAt  int64
		updatedAt  int64
	)
	if err := row.Scan(&rawTenant, &rawProfile, &rawAccount, &rawRole,
		&createdAt, &updatedAt); err != nil {
		return ProfileRecord{}, err
	}
	var err error
	if record.TenantID, err = parseSQLiteUUID(rawTenant); err != nil {
		return ProfileRecord{}, err
	}
	if record.ID, err = parseSQLiteUUID(rawProfile); err != nil {
		return ProfileRecord{}, err
	}
	if record.AccountID, err = parseSQLiteUUID(rawAccount); err != nil {
		return ProfileRecord{}, err
	}
	if record.RoleID, err = parseSQLiteUUID(rawRole); err != nil {
		return ProfileRecord{}, err
	}
	record.CreatedAt = microTime(createdAt)
	record.UpdatedAt = microTime(updatedAt)
	return record, nil
}

const accountColumns = `tenant_id, account_id, username, display_name, kind,
	COALESCE(password_hash, ''), is_super_admin, disabled_at, created_at, updated_at`

const roleColumns = `tenant_id, role_id, name, instruction, created_at, updated_at`

const profileColumns = `tenant_id, profile_id, account_id, role_id, created_at, updated_at`

// botColumns is the Bot row projection on the SQLite tenant file. botRowColumns
// in bots.go is the PostgreSQL twin; both lists MUST stay identical.
const botColumns = `tenant_id, bot_id, name, profile_id, model_kind,
	default_model, default_reasoning, media_models, harness, avatar, archived, created_at, updated_at`

const teamBotColumns = `tenant_id, team_bot_id, name, mission, roster, revision,
	content_hash, archived, created_at, updated_at`

// --- accounts -------------------------------------------------------------

func (b *sqliteBackend) createAccount(ctx context.Context, record AccountRecord) (AccountRecord, error) {
	if err := validateAccountRecord(record); err != nil {
		return AccountRecord{}, err
	}
	now := microsNow()
	var out AccountRecord
	err := b.withTenantWriteTx(ctx, record.TenantID, func(tx storage.Tx) error {
		var err error
		out, err = scanAccountSQLite(tx.QueryRow(ctx,
			`INSERT INTO accounts
			    (tenant_id, account_id, username, display_name, kind, password_hash,
			     is_super_admin, disabled_at, created_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, NULLIF(?6, ''), ?7, ?8, ?9, ?9)
			 RETURNING `+accountColumns,
			record.TenantID.String(), record.ID.String(), record.Username, record.DisplayName,
			record.Kind, record.PasswordHash, sqliteBoolArg(record.IsSuperAdmin),
			microsOrNil(record.DisabledAt), now))
		return err
	})
	if err != nil {
		return AccountRecord{}, identityWriteError("create account", err)
	}
	return out, nil
}

func (b *sqliteBackend) getAccount(ctx context.Context, tenantID, accountID uuid.UUID) (AccountRecord, error) {
	var out AccountRecord
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		var err error
		out, err = scanAccountSQLite(q.QueryRow(ctx,
			`SELECT `+accountColumns+` FROM accounts WHERE tenant_id = ?1 AND account_id = ?2`,
			tenantID.String(), accountID.String()))
		return err
	})
	if err != nil {
		return AccountRecord{}, identityReadError("get account", err)
	}
	return out, nil
}

func (b *sqliteBackend) getAccountByUsername(ctx context.Context, tenantID uuid.UUID, username string) (AccountRecord, error) {
	username = strings.TrimSpace(username)
	if tenantID == uuid.Nil || username == "" {
		return AccountRecord{}, invalidIdentity("get account by username", "tenant and username are required")
	}
	var out AccountRecord
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		var err error
		out, err = scanAccountSQLite(q.QueryRow(ctx,
			`SELECT `+accountColumns+` FROM accounts
			  WHERE tenant_id = ?1 AND lower(username) = lower(?2)`,
			tenantID.String(), username))
		return err
	})
	if err != nil {
		return AccountRecord{}, identityReadError("get account by username", err)
	}
	return out, nil
}

func (b *sqliteBackend) listAccounts(ctx context.Context, tenantID uuid.UUID, limit int) ([]AccountRecord, error) {
	if tenantID == uuid.Nil {
		return nil, invalidIdentity("list accounts", "tenant id is required")
	}
	var out []AccountRecord
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		rows, err := q.Query(ctx,
			`SELECT `+accountColumns+` FROM accounts
			  WHERE tenant_id = ?1
			  ORDER BY lower(username), account_id
			  LIMIT ?2`, tenantID.String(), identityListLimit(limit))
		if err != nil {
			return err
		}
		defer rows.Close()
		out = make([]AccountRecord, 0, 8)
		for rows.Next() {
			record, err := scanAccountSQLite(rows)
			if err != nil {
				return err
			}
			out = append(out, record)
		}
		return rows.Err()
	})
	return identityReadList(out, err, "list accounts")
}

func (b *sqliteBackend) firstSuperAdminAccount(ctx context.Context, tenantID uuid.UUID) (AccountRecord, bool, error) {
	if tenantID == uuid.Nil {
		return AccountRecord{}, false, invalidIdentity("first super admin", "tenant id is required")
	}
	var out AccountRecord
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		var err error
		out, err = scanAccountSQLite(q.QueryRow(ctx,
			`SELECT `+accountColumns+` FROM accounts
			  WHERE tenant_id = ?1 AND is_super_admin = 1 AND disabled_at IS NULL
			  ORDER BY created_at, account_id
			  LIMIT 1`, tenantID.String()))
		return err
	})
	if errors.Is(err, ErrNoTenant) || errors.Is(err, ErrNotFound) {
		return AccountRecord{}, false, nil
	}
	if err != nil {
		return AccountRecord{}, false, identityWriteError("first super admin", err)
	}
	return out, true, nil
}

func (b *sqliteBackend) updateAccountDisplayName(ctx context.Context, tenantID, accountID uuid.UUID, displayName string) (AccountRecord, error) {
	displayName = strings.TrimSpace(displayName)
	if tenantID == uuid.Nil || accountID == uuid.Nil || displayName == "" {
		return AccountRecord{}, invalidIdentity("update account", "tenant, account and display name are required")
	}
	var out AccountRecord
	err := b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		var err error
		out, err = scanAccountSQLite(tx.QueryRow(ctx,
			`UPDATE accounts SET display_name = ?3, updated_at = ?4
			  WHERE tenant_id = ?1 AND account_id = ?2
			  RETURNING `+accountColumns,
			tenantID.String(), accountID.String(), displayName, microsNow()))
		return err
	})
	if err != nil {
		return AccountRecord{}, identityWriteError("update account", err)
	}
	return out, nil
}

// updateAccountDisplayNameAudited is the SQLite half of the HTTP PATCH write:
// the UPDATE and its account.updated row land in the same tenant transaction,
// so a concurrent reader never sees a renamed account with no audit row.
func (b *sqliteBackend) updateAccountDisplayNameAudited(ctx context.Context, tenantID, accountID uuid.UUID,
	displayName string, actor uuid.UUID) (AccountRecord, error) {
	displayName = strings.TrimSpace(displayName)
	if tenantID == uuid.Nil || accountID == uuid.Nil || displayName == "" {
		return AccountRecord{}, invalidIdentity("update account", "tenant, account and display name are required")
	}
	now := microsNow()
	var out AccountRecord
	err := b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		var err error
		out, err = scanAccountSQLite(tx.QueryRow(ctx,
			`UPDATE accounts SET display_name = ?3, updated_at = ?4
			  WHERE tenant_id = ?1 AND account_id = ?2
			  RETURNING `+accountColumns,
			tenantID.String(), accountID.String(), displayName, now))
		if err != nil {
			return err
		}
		detail, _ := json.Marshal(map[string]any{
			"username":     out.Username,
			"display_name": out.DisplayName,
		})
		var actorID any
		if actor != uuid.Nil {
			actorID = actor.String()
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO auth_events (tenant_id, account_id, actor_account_id, kind, result, detail, created_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)`,
			tenantID.String(), accountID.String(), actorID, AuthEventAccountUpdated,
			AuthResultOK, string(detail), now); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return AccountRecord{}, identityWriteError("update account", err)
	}
	return out, nil
}

func (b *sqliteBackend) setAccountPasswordHash(ctx context.Context, tenantID, accountID uuid.UUID, passwordHash string) error {
	if tenantID == uuid.Nil || accountID == uuid.Nil {
		return invalidIdentity("set account password", "tenant and account ids are required")
	}
	return b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`UPDATE accounts SET password_hash = NULLIF(?3, ''), updated_at = ?4
			  WHERE tenant_id = ?1 AND account_id = ?2`,
			tenantID.String(), accountID.String(), passwordHash, microsNow())
		if err != nil {
			return identityWriteError("set account password", err)
		}
		return identityRowsResult("set account password", tag.RowsAffected())
	})
}

func (b *sqliteBackend) setAccountDisabled(ctx context.Context, tenantID, accountID uuid.UUID, disabled bool) error {
	if tenantID == uuid.Nil || accountID == uuid.Nil {
		return invalidIdentity("set account disabled", "tenant and account ids are required")
	}
	var affected int64
	err := b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		now := microsNow()
		tag, err := db.Exec(ctx,
			`UPDATE accounts
			    SET disabled_at = CASE WHEN ?3 = 1 THEN COALESCE(disabled_at, ?4) ELSE NULL END,
			        updated_at = ?4
			  WHERE tenant_id = ?1 AND account_id = ?2
			    AND (?3 = 0 OR is_super_admin = 0)`,
			tenantID.String(), accountID.String(), sqliteBoolArg(disabled), now)
		if err != nil {
			return identityWriteError("set account disabled", err)
		}
		affected = tag.RowsAffected()
		return nil
	})
	if err != nil {
		return err
	}
	if affected > 0 {
		return nil
	}
	current, err := b.getAccount(ctx, tenantID, accountID)
	if err != nil {
		return err
	}
	if disabled && current.IsSuperAdmin {
		return fmt.Errorf("%w: %w: a super admin cannot be disabled", ErrConflict, ErrSuperAdminProtected)
	}
	return nil
}

// --- roles ----------------------------------------------------------------

func (b *sqliteBackend) createRole(ctx context.Context, record RoleRecord) (RoleRecord, error) {
	if err := validateRoleRecord(record); err != nil {
		return RoleRecord{}, err
	}
	now := microsNow()
	var out RoleRecord
	err := b.withTenantWriteTx(ctx, record.TenantID, func(tx storage.Tx) error {
		var err error
		out, err = scanRoleSQLite(tx.QueryRow(ctx,
			`INSERT INTO roles (tenant_id, role_id, name, instruction, created_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?5)
			 RETURNING `+roleColumns,
			record.TenantID.String(), record.ID.String(), record.Name, record.Instruction, now))
		return err
	})
	if err != nil {
		return RoleRecord{}, identityWriteError("create role", err)
	}
	return out, nil
}

func (b *sqliteBackend) getRole(ctx context.Context, tenantID, roleID uuid.UUID) (RoleRecord, error) {
	var out RoleRecord
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		var err error
		out, err = scanRoleSQLite(q.QueryRow(ctx,
			`SELECT `+roleColumns+` FROM roles WHERE tenant_id = ?1 AND role_id = ?2`,
			tenantID.String(), roleID.String()))
		return err
	})
	if err != nil {
		return RoleRecord{}, identityReadError("get role", err)
	}
	return out, nil
}

func (b *sqliteBackend) listRoles(ctx context.Context, tenantID uuid.UUID, limit int) ([]RoleRecord, error) {
	if tenantID == uuid.Nil {
		return nil, invalidIdentity("list roles", "tenant id is required")
	}
	var out []RoleRecord
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		rows, err := q.Query(ctx,
			`SELECT `+roleColumns+` FROM roles
			  WHERE tenant_id = ?1
			  ORDER BY lower(name), role_id
			  LIMIT ?2`, tenantID.String(), identityListLimit(limit))
		if err != nil {
			return err
		}
		defer rows.Close()
		out = make([]RoleRecord, 0, 8)
		for rows.Next() {
			record, err := scanRoleSQLite(rows)
			if err != nil {
				return err
			}
			out = append(out, record)
		}
		return rows.Err()
	})
	return identityReadList(out, err, "list roles")
}

func (b *sqliteBackend) updateRole(ctx context.Context, record RoleRecord) (RoleRecord, error) {
	if err := validateRoleRecord(record); err != nil {
		return RoleRecord{}, err
	}
	var out RoleRecord
	err := b.withTenantWriteTx(ctx, record.TenantID, func(tx storage.Tx) error {
		var err error
		out, err = scanRoleSQLite(tx.QueryRow(ctx,
			`UPDATE roles SET name = ?3, instruction = ?4, updated_at = ?5
			  WHERE tenant_id = ?1 AND role_id = ?2
			  RETURNING `+roleColumns,
			record.TenantID.String(), record.ID.String(), record.Name, record.Instruction, microsNow()))
		return err
	})
	if err != nil {
		return RoleRecord{}, identityWriteError("update role", err)
	}
	return out, nil
}

func (b *sqliteBackend) deleteRole(ctx context.Context, tenantID, roleID uuid.UUID) error {
	if tenantID == uuid.Nil || roleID == uuid.Nil {
		return invalidIdentity("delete role", "tenant and role ids are required")
	}
	return b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`DELETE FROM roles WHERE tenant_id = ?1 AND role_id = ?2`,
			tenantID.String(), roleID.String())
		if err != nil {
			return identityWriteError("delete role", err)
		}
		return identityRowsResult("delete role", tag.RowsAffected())
	})
}

// --- profiles -------------------------------------------------------------

func (b *sqliteBackend) createProfile(ctx context.Context, record ProfileRecord) (ProfileRecord, error) {
	if err := validateProfileRecord(record); err != nil {
		return ProfileRecord{}, err
	}
	now := microsNow()
	var out ProfileRecord
	err := b.withTenantWriteTx(ctx, record.TenantID, func(tx storage.Tx) error {
		var err error
		out, err = scanProfileSQLite(tx.QueryRow(ctx,
			`INSERT INTO profiles (tenant_id, profile_id, account_id, role_id, created_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?5)
			 RETURNING `+profileColumns,
			record.TenantID.String(), record.ID.String(), record.AccountID.String(),
			record.RoleID.String(), now))
		return err
	})
	if err != nil {
		return ProfileRecord{}, identityWriteError("create profile", err)
	}
	return out, nil
}

func (b *sqliteBackend) getProfile(ctx context.Context, tenantID, profileID uuid.UUID) (ProfileRecord, error) {
	var out ProfileRecord
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		var err error
		out, err = scanProfileSQLite(q.QueryRow(ctx,
			`SELECT `+profileColumns+` FROM profiles WHERE tenant_id = ?1 AND profile_id = ?2`,
			tenantID.String(), profileID.String()))
		return err
	})
	if err != nil {
		return ProfileRecord{}, identityReadError("get profile", err)
	}
	return out, nil
}

func (b *sqliteBackend) listProfiles(ctx context.Context, tenantID, accountID uuid.UUID, limit int) ([]ProfileRecord, error) {
	if tenantID == uuid.Nil {
		return nil, invalidIdentity("list profiles", "tenant id is required")
	}
	var out []ProfileRecord
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		query := `SELECT ` + profileColumns + ` FROM profiles WHERE tenant_id = ?1`
		args := []any{tenantID.String()}
		if accountID != uuid.Nil {
			args = append(args, accountID.String())
			query += fmt.Sprintf(" AND account_id = ?%d", len(args))
		}
		args = append(args, identityListLimit(limit))
		query += fmt.Sprintf(" ORDER BY profile_id LIMIT ?%d", len(args))
		rows, err := q.Query(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		out = make([]ProfileRecord, 0, 8)
		for rows.Next() {
			record, err := scanProfileSQLite(rows)
			if err != nil {
				return err
			}
			out = append(out, record)
		}
		return rows.Err()
	})
	return identityReadList(out, err, "list profiles")
}

func (b *sqliteBackend) updateProfile(ctx context.Context, record ProfileRecord) (ProfileRecord, error) {
	if err := validateProfileRecord(record); err != nil {
		return ProfileRecord{}, err
	}
	var out ProfileRecord
	err := b.withTenantWriteTx(ctx, record.TenantID, func(tx storage.Tx) error {
		var err error
		out, err = scanProfileSQLite(tx.QueryRow(ctx,
			`UPDATE profiles SET account_id = ?3, role_id = ?4, updated_at = ?5
			  WHERE tenant_id = ?1 AND profile_id = ?2
			  RETURNING `+profileColumns,
			record.TenantID.String(), record.ID.String(), record.AccountID.String(),
			record.RoleID.String(), microsNow()))
		return err
	})
	if err != nil {
		return ProfileRecord{}, identityWriteError("update profile", err)
	}
	return out, nil
}

func (b *sqliteBackend) updateProfileWithOwner(ctx context.Context, record ProfileRecord, oldAccountID, actor uuid.UUID) (ProfileRecord, error) {
	if err := validateProfileRecord(record); err != nil {
		return ProfileRecord{}, err
	}
	if record.AccountID != oldAccountID && actor == uuid.Nil {
		return ProfileRecord{}, invalidIdentity("update profile", "an actor account is required to move bot ownership")
	}
	var out ProfileRecord
	err := b.withTenantWriteTx(ctx, record.TenantID, func(tx storage.Tx) error {
		var err error
		out, err = scanProfileSQLite(tx.QueryRow(ctx,
			`UPDATE profiles SET account_id = ?3, role_id = ?4, updated_at = ?5
			  WHERE tenant_id = ?1 AND profile_id = ?2
			  RETURNING `+profileColumns,
			record.TenantID.String(), record.ID.String(), record.AccountID.String(),
			record.RoleID.String(), microsNow()))
		if err != nil {
			return err
		}
		if record.AccountID == oldAccountID {
			return nil
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO resource_relations
			    (tenant_id, resource_type, resource_id, relation, subject_type, subject_id, created_by)
			 SELECT ?1, 'bot', b.bot_id, ?2, ?3, ?4, ?5
			   FROM bots b
			  WHERE b.tenant_id = ?1 AND b.profile_id = ?6
			 ON CONFLICT (tenant_id, resource_type, resource_id, relation, subject_type, subject_id)
			 DO NOTHING`,
			record.TenantID.String(), RelationOwner, RelationSubjectAccount,
			record.AccountID.String(), actor.String(), record.ID.String()); err != nil {
			return fmt.Errorf("store: move bot owner relation: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`DELETE FROM resource_relations
			  WHERE tenant_id = ?1 AND resource_type = 'bot'
			    AND relation = ?2 AND subject_type = ?3 AND subject_id = ?4
			    AND resource_id IN (
			        SELECT bot_id FROM bots WHERE tenant_id = ?1 AND profile_id = ?5)`,
			record.TenantID.String(), RelationOwner, RelationSubjectAccount,
			oldAccountID.String(), record.ID.String()); err != nil {
			return fmt.Errorf("store: delete stale bot owner relation: %w", err)
		}
		return nil
	})
	if err != nil {
		return ProfileRecord{}, identityWriteError("update profile", err)
	}
	return out, nil
}

func (b *sqliteBackend) deleteProfile(ctx context.Context, tenantID, profileID uuid.UUID) error {
	if tenantID == uuid.Nil || profileID == uuid.Nil {
		return invalidIdentity("delete profile", "tenant and profile ids are required")
	}
	return b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`DELETE FROM profiles WHERE tenant_id = ?1 AND profile_id = ?2`,
			tenantID.String(), profileID.String())
		if err != nil {
			return identityWriteError("delete profile", err)
		}
		return identityRowsResult("delete profile", tag.RowsAffected())
	})
}

// scanBotSQLiteProfile and scanTeamBotSQLite are shared by the bot CRUD below.
func scanBotSQLiteProfile(row storage.Row) (BotRecord, error) {
	// The profile id is scanned as text and parsed here; the generic scanner
	// above relies on database/sql converting a uuid.UUID destination, which
	// the SQLite driver does not do. This adapter is the one bots use.
	var (
		record       BotRecord
		rawTenant    string
		rawProfile   string
		defaultModel []byte
		mediaModels  []byte
		harness      []byte
		avatar       []byte
		archived     int64
		createdAt    int64
		updatedAt    int64
	)
	if err := row.Scan(&rawTenant, &record.ID, &record.Name, &rawProfile,
		&record.ModelKind, &defaultModel, &record.DefaultReasoning, &mediaModels, &harness, &avatar,
		&archived, &createdAt, &updatedAt); err != nil {
		return BotRecord{}, err
	}
	var err error
	if record.TenantID, err = parseSQLiteUUID(rawTenant); err != nil {
		return BotRecord{}, err
	}
	if record.ProfileID, err = parseSQLiteUUID(rawProfile); err != nil {
		return BotRecord{}, err
	}
	record.DefaultModel = json.RawMessage(defaultModel)
	record.MediaModels = json.RawMessage(mediaModels)
	record.Harness = json.RawMessage(harness)
	// A NULL avatar column scans as nil; json.RawMessage keeps that distinction
	// (nil = "not set", never '{}').
	record.Avatar = json.RawMessage(avatar)
	record.Archived = archived != 0
	record.CreatedAt = microTime(createdAt)
	record.UpdatedAt = microTime(updatedAt)
	return record, nil
}

func scanTeamBotSQLite(row storage.Row) (TeamBotRecord, error) {
	var (
		record    TeamBotRecord
		rawTenant string
		roster    []byte
		archived  int64
		createdAt int64
		updatedAt int64
	)
	if err := row.Scan(&rawTenant, &record.ID, &record.Name, &record.Mission,
		&roster, &record.Revision, &record.ContentHash, &archived, &createdAt, &updatedAt); err != nil {
		return TeamBotRecord{}, err
	}
	var err error
	if record.TenantID, err = parseSQLiteUUID(rawTenant); err != nil {
		return TeamBotRecord{}, err
	}
	record.Roster = json.RawMessage(roster)
	record.Archived = archived != 0
	record.CreatedAt = microTime(createdAt)
	record.UpdatedAt = microTime(updatedAt)
	return record, nil
}

// --- bots -----------------------------------------------------------------

func (b *sqliteBackend) createBot(ctx context.Context, record BotRecord) (BotRecord, error) {
	record = normalizeBotRecordDefaults(record)
	if err := validateBotRecord(record); err != nil {
		return BotRecord{}, err
	}
	now := microsNow()
	var out BotRecord
	err := b.withTenantWriteTx(ctx, record.TenantID, func(tx storage.Tx) error {
		var err error
		out, err = scanBotSQLiteProfile(tx.QueryRow(ctx,
			`INSERT INTO bots
			    (tenant_id, bot_id, name, profile_id, model_kind, default_model,
			     default_reasoning, media_models, harness, avatar, archived, created_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?12)
			 RETURNING `+botColumns,
			record.TenantID.String(), record.ID, record.Name, record.ProfileID.String(),
			record.ModelKind, string(record.DefaultModel), record.DefaultReasoning,
			string(record.MediaModels), string(record.Harness), sqliteAvatarArg(record.Avatar),
			sqliteBoolArg(record.Archived), now))
		if err != nil {
			return err
		}
		return syncIdentityResourceBlob(ctx, tx, record.TenantID,
			resourceTypeBot, record.ID, uuid.Nil, botAvatarBlobID(record.Avatar))
	})
	if err != nil {
		return BotRecord{}, identityWriteError("create bot", err)
	}
	return out, nil
}

func (b *sqliteBackend) createBotWithOwner(ctx context.Context, record BotRecord, ownerAccountID, createdBy uuid.UUID) (BotRecord, error) {
	record = normalizeBotRecordDefaults(record)
	if err := validateBotRecord(record); err != nil {
		return BotRecord{}, err
	}
	if ownerAccountID == uuid.Nil || createdBy == uuid.Nil {
		return BotRecord{}, invalidIdentity("create bot", "owner and creator accounts are required")
	}
	now := microsNow()
	var out BotRecord
	err := b.withTenantWriteTx(ctx, record.TenantID, func(tx storage.Tx) error {
		var rawAccount string
		if err := tx.QueryRow(ctx,
			`SELECT account_id FROM profiles WHERE tenant_id = ?1 AND profile_id = ?2`,
			record.TenantID.String(), record.ProfileID.String()).Scan(&rawAccount); err != nil {
			return identityWriteError("lock profile", err)
		}
		profileAccount, err := parseSQLiteUUID(rawAccount)
		if err != nil {
			return err
		}
		if profileAccount != ownerAccountID {
			return conflictIdentity("create bot", "profile owner changed concurrently")
		}
		out, err = scanBotSQLiteProfile(tx.QueryRow(ctx,
			`INSERT INTO bots
			    (tenant_id, bot_id, name, profile_id, model_kind, default_model,
			     default_reasoning, media_models, harness, avatar, archived, created_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?12)
			 RETURNING `+botColumns,
			record.TenantID.String(), record.ID, record.Name, record.ProfileID.String(),
			record.ModelKind, string(record.DefaultModel), record.DefaultReasoning,
			string(record.MediaModels), string(record.Harness), sqliteAvatarArg(record.Avatar),
			sqliteBoolArg(record.Archived), now))
		if err != nil {
			return err
		}
		if err := syncIdentityResourceBlob(ctx, tx, record.TenantID,
			resourceTypeBot, record.ID, uuid.Nil, botAvatarBlobID(record.Avatar)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO resource_relations
			    (tenant_id, resource_type, resource_id, relation, subject_type, subject_id, created_by)
			 VALUES (?1, 'bot', ?2, ?3, ?4, ?5, ?6)
			 ON CONFLICT (tenant_id, resource_type, resource_id, relation, subject_type, subject_id)
			 DO NOTHING`,
			record.TenantID.String(), out.ID, RelationOwner, RelationSubjectAccount,
			ownerAccountID.String(), createdBy.String()); err != nil {
			return fmt.Errorf("store: create bot owner relation: %w", err)
		}
		return nil
	})
	if err != nil {
		return BotRecord{}, identityWriteError("create bot", err)
	}
	return out, nil
}

// createBotWithAccountProfile is the SQLite form of the one-flow Bot identity
// create: account, role, profile, bot and owner relation in one tenant-file
// transaction. Any duplicate or invalid write rolls the whole set back.
func (b *sqliteBackend) createBotWithAccountProfile(
	ctx context.Context,
	account AccountRecord,
	role RoleRecord,
	profile ProfileRecord,
	bot BotRecord,
	createdBy uuid.UUID,
) (BotRecord, error) {
	if err := validateAccountRecord(account); err != nil {
		return BotRecord{}, err
	}
	if err := validateRoleRecord(role); err != nil {
		return BotRecord{}, err
	}
	if err := validateProfileRecord(profile); err != nil {
		return BotRecord{}, err
	}
	bot = normalizeBotRecordDefaults(bot)
	if err := validateBotRecord(bot); err != nil {
		return BotRecord{}, err
	}
	switch {
	case account.Kind != "bot":
		return BotRecord{}, invalidIdentity("create bot identity", "the inline account must be kind bot")
	case account.PasswordHash != "":
		return BotRecord{}, invalidIdentity("create bot identity", "a bot account must not carry a password hash")
	case createdBy == uuid.Nil:
		return BotRecord{}, invalidIdentity("create bot identity", "creator account is required")
	case account.TenantID != role.TenantID || account.TenantID != profile.TenantID || account.TenantID != bot.TenantID:
		return BotRecord{}, invalidIdentity("create bot identity", "account, role, profile and bot must share one tenant")
	case profile.AccountID != account.ID:
		return BotRecord{}, invalidIdentity("create bot identity", "profile account must be the inline account")
	case profile.RoleID != role.ID:
		return BotRecord{}, invalidIdentity("create bot identity", "profile role must be the inline role")
	case bot.ProfileID != profile.ID:
		return BotRecord{}, invalidIdentity("create bot identity", "bot profile must be the inline profile")
	}
	now := microsNow()
	var out BotRecord
	err := b.withTenantWriteTx(ctx, account.TenantID, func(tx storage.Tx) error {
		if _, err := scanAccountSQLite(tx.QueryRow(ctx,
			`INSERT INTO accounts
			    (tenant_id, account_id, username, display_name, kind, password_hash,
			     is_super_admin, created_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, NULL, 0, ?6, ?6)
			 RETURNING `+accountColumns,
			account.TenantID.String(), account.ID.String(), account.Username, account.DisplayName,
			account.Kind, now)); err != nil {
			return fmt.Errorf("create bot account: %w", err)
		}
		detail, _ := json.Marshal(map[string]any{
			"username": account.Username,
			"kind":     account.Kind,
			"via":      "bot.create",
		})
		if _, err := tx.Exec(ctx,
			`INSERT INTO auth_events (tenant_id, account_id, actor_account_id, kind, result, detail, created_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)`,
			account.TenantID.String(), account.ID.String(), createdBy.String(), AuthEventAccountCreated,
			AuthResultOK, string(detail), now); err != nil {
			return fmt.Errorf("audit bot account create: %w", err)
		}
		if _, err := scanRoleSQLite(tx.QueryRow(ctx,
			`INSERT INTO roles (tenant_id, role_id, name, instruction, created_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?5)
			 RETURNING `+roleColumns,
			role.TenantID.String(), role.ID.String(), role.Name, role.Instruction, now)); err != nil {
			return fmt.Errorf("create bot persona: %w", err)
		}
		if _, err := scanProfileSQLite(tx.QueryRow(ctx,
			`INSERT INTO profiles (tenant_id, profile_id, account_id, role_id, created_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?5)
			 RETURNING `+profileColumns,
			profile.TenantID.String(), profile.ID.String(), profile.AccountID.String(),
			profile.RoleID.String(), now)); err != nil {
			return fmt.Errorf("create bot profile: %w", err)
		}
		created, err := scanBotSQLiteProfile(tx.QueryRow(ctx,
			`INSERT INTO bots
			    (tenant_id, bot_id, name, profile_id, model_kind, default_model,
			     default_reasoning, media_models, harness, avatar, archived, created_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, 0, ?11, ?11)
			 RETURNING `+botColumns,
			bot.TenantID.String(), bot.ID, bot.Name, bot.ProfileID.String(),
			bot.ModelKind, string(bot.DefaultModel), bot.DefaultReasoning,
			string(bot.MediaModels), string(bot.Harness), sqliteAvatarArg(bot.Avatar), now))
		if err != nil {
			return fmt.Errorf("create bot: %w", err)
		}
		out = created
		if err := syncIdentityResourceBlob(ctx, tx, bot.TenantID,
			resourceTypeBot, bot.ID, uuid.Nil, botAvatarBlobID(bot.Avatar)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO resource_relations
			    (tenant_id, resource_type, resource_id, relation, subject_type, subject_id, created_by)
			 VALUES (?1, 'bot', ?2, ?3, ?4, ?5, ?6)
			 ON CONFLICT (tenant_id, resource_type, resource_id, relation, subject_type, subject_id)
			 DO NOTHING`,
			bot.TenantID.String(), out.ID, RelationOwner, RelationSubjectAccount,
			account.ID.String(), createdBy.String()); err != nil {
			return fmt.Errorf("create bot owner relation: %w", err)
		}
		// The creator also owns what it just created: bot.manage is owner-tier,
		// so without this tuple a non-super-admin creator could not read, manage
		// or issue the first key of the Bot it created.
		if createdBy != account.ID {
			if _, err := tx.Exec(ctx,
				`INSERT INTO resource_relations
				    (tenant_id, resource_type, resource_id, relation, subject_type, subject_id, created_by)
				 VALUES (?1, 'bot', ?2, ?3, ?4, ?5, ?6)
				 ON CONFLICT (tenant_id, resource_type, resource_id, relation, subject_type, subject_id)
				 DO NOTHING`,
				bot.TenantID.String(), out.ID, RelationOwner, RelationSubjectAccount,
				createdBy.String(), createdBy.String()); err != nil {
				return fmt.Errorf("create bot creator relation: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return BotRecord{}, identityWriteError("create bot identity", err)
	}
	return out, nil
}

func (b *sqliteBackend) getBot(ctx context.Context, tenantID uuid.UUID, botID string) (BotRecord, error) {
	botID = strings.TrimSpace(botID)
	if tenantID == uuid.Nil || botID == "" {
		return BotRecord{}, invalidIdentity("get bot", "tenant and bot ids are required")
	}
	var out BotRecord
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		var err error
		out, err = scanBotSQLiteProfile(q.QueryRow(ctx,
			`SELECT `+botColumns+` FROM bots WHERE tenant_id = ?1 AND bot_id = ?2`,
			tenantID.String(), botID))
		return err
	})
	if err != nil {
		return BotRecord{}, identityReadError("get bot", err)
	}
	return out, nil
}

func (b *sqliteBackend) listBots(ctx context.Context, tenantID uuid.UUID, includeArchived bool, limit int) ([]BotRecord, error) {
	if tenantID == uuid.Nil {
		return nil, invalidIdentity("list bots", "tenant id is required")
	}
	var out []BotRecord
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		rows, err := q.Query(ctx,
			`SELECT `+botColumns+` FROM bots
			  WHERE tenant_id = ?1 AND (?2 = 1 OR archived = 0)
			  ORDER BY bot_id
			  LIMIT ?3`, tenantID.String(), sqliteBoolArg(includeArchived), identityListLimit(limit))
		if err != nil {
			return err
		}
		defer rows.Close()
		out = make([]BotRecord, 0, 8)
		for rows.Next() {
			record, err := scanBotSQLiteProfile(rows)
			if err != nil {
				return err
			}
			out = append(out, record)
		}
		return rows.Err()
	})
	return identityReadList(out, err, "list bots")
}

// botExists reports whether the tenant has the bot handle. It distinguishes a
// stale lifecycle CAS from a missing row after an update affected nothing.
func (b *sqliteBackend) botExists(ctx context.Context, tenantID uuid.UUID, botID string) (bool, error) {
	var exists int64
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM bots WHERE tenant_id = ?1 AND bot_id = ?2)`,
			tenantID.String(), botID).Scan(&exists)
	})
	if err != nil {
		return false, err
	}
	return exists != 0, nil
}

func (b *sqliteBackend) updateBot(ctx context.Context, record BotRecord, expectedArchived bool) (BotRecord, error) {
	record = normalizeBotRecordDefaults(record)
	if err := validateBotRecord(record); err != nil {
		return BotRecord{}, err
	}
	var updated BotRecord
	err := b.withTenantWriteTx(ctx, record.TenantID, func(tx storage.Tx) error {
		oldAvatar, err := botAvatarBlobInTx(ctx, tx, record.TenantID, record.ID)
		if err != nil {
			return err
		}
		updated, err = scanBotSQLiteProfile(tx.QueryRow(ctx,
			`UPDATE bots
			    SET name = ?3, profile_id = ?4, model_kind = ?5,
			        default_model = ?6, default_reasoning = ?7, media_models = ?8, harness = ?9,
			        avatar = ?10, archived = ?11, updated_at = ?12
			  WHERE tenant_id = ?1 AND bot_id = ?2 AND archived = ?13
			    AND (?11 = 1 OR archived = 0)
			  RETURNING `+botColumns,
			record.TenantID.String(), record.ID, record.Name, record.ProfileID.String(),
			record.ModelKind, string(record.DefaultModel), record.DefaultReasoning,
			string(record.MediaModels), string(record.Harness), sqliteAvatarArg(record.Avatar),
			sqliteBoolArg(record.Archived), microsNow(), sqliteBoolArg(expectedArchived)))
		if err != nil {
			return err
		}
		return syncIdentityResourceBlob(ctx, tx, record.TenantID,
			resourceTypeBot, record.ID, oldAvatar, botAvatarBlobID(record.Avatar))
	})
	if err == nil {
		return updated, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return BotRecord{}, identityWriteError("update bot", err)
	}
	exists, existsErr := b.botExists(ctx, record.TenantID, record.ID)
	if existsErr != nil {
		return BotRecord{}, identityWriteError("update bot", existsErr)
	}
	if !exists {
		return BotRecord{}, identityWriteError("update bot", ErrNotFound)
	}
	return BotRecord{}, conflictIdentity("update bot", "lifecycle changed concurrently (archived=%v)", expectedArchived)
}

func (b *sqliteBackend) updateBotWithOwner(ctx context.Context, record BotRecord, expectedArchived bool, newOwner, oldOwner, actor uuid.UUID) (BotRecord, error) {
	record = normalizeBotRecordDefaults(record)
	if err := validateBotRecord(record); err != nil {
		return BotRecord{}, err
	}
	var updated BotRecord
	err := b.withTenantWriteTx(ctx, record.TenantID, func(tx storage.Tx) error {
		if newOwner != uuid.Nil {
			var rawAccount string
			if err := tx.QueryRow(ctx,
				`SELECT account_id FROM profiles WHERE tenant_id = ?1 AND profile_id = ?2`,
				record.TenantID.String(), record.ProfileID.String()).Scan(&rawAccount); err != nil {
				return identityWriteError("lock profile", err)
			}
			profileAccount, err := parseSQLiteUUID(rawAccount)
			if err != nil {
				return err
			}
			if profileAccount != newOwner {
				return conflictIdentity("update bot", "profile owner changed concurrently")
			}
		}
		oldAvatar, err := botAvatarBlobInTx(ctx, tx, record.TenantID, record.ID)
		if err != nil {
			return err
		}
		updated, err = scanBotSQLiteProfile(tx.QueryRow(ctx,
			`UPDATE bots
			    SET name = ?3, profile_id = ?4, model_kind = ?5,
			        default_model = ?6, default_reasoning = ?7, media_models = ?8, harness = ?9,
			        avatar = ?10, archived = ?11, updated_at = ?12
			  WHERE tenant_id = ?1 AND bot_id = ?2 AND archived = ?13
			    AND (?11 = 1 OR archived = 0)
			  RETURNING `+botColumns,
			record.TenantID.String(), record.ID, record.Name, record.ProfileID.String(),
			record.ModelKind, string(record.DefaultModel), record.DefaultReasoning,
			string(record.MediaModels), string(record.Harness), sqliteAvatarArg(record.Avatar),
			sqliteBoolArg(record.Archived), microsNow(), sqliteBoolArg(expectedArchived)))
		if err != nil {
			return err
		}
		if err := syncIdentityResourceBlob(ctx, tx, record.TenantID,
			resourceTypeBot, record.ID, oldAvatar, botAvatarBlobID(record.Avatar)); err != nil {
			return err
		}
		if newOwner != uuid.Nil && newOwner != oldOwner {
			if _, err := tx.Exec(ctx,
				`INSERT INTO resource_relations
				    (tenant_id, resource_type, resource_id, relation, subject_type, subject_id, created_by)
				 VALUES (?1, 'bot', ?2, ?3, ?4, ?5, ?6)
				 ON CONFLICT (tenant_id, resource_type, resource_id, relation, subject_type, subject_id)
				 DO NOTHING`,
				record.TenantID.String(), updated.ID, RelationOwner, RelationSubjectAccount,
				newOwner.String(), actor.String()); err != nil {
				return fmt.Errorf("store: update bot owner relation: %w", err)
			}
			if oldOwner != uuid.Nil {
				if _, err := tx.Exec(ctx,
					`DELETE FROM resource_relations
					  WHERE tenant_id = ?1 AND resource_type = 'bot' AND resource_id = ?2
					    AND relation = ?3 AND subject_type = ?4 AND subject_id = ?5`,
					record.TenantID.String(), updated.ID, RelationOwner,
					RelationSubjectAccount, oldOwner.String()); err != nil {
					return fmt.Errorf("store: delete stale bot owner relation: %w", err)
				}
			}
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrConflict) {
			return BotRecord{}, err
		}
		if !errors.Is(err, ErrNotFound) {
			return BotRecord{}, identityWriteError("update bot", err)
		}
		exists, existsErr := b.botExists(ctx, record.TenantID, record.ID)
		if existsErr != nil {
			return BotRecord{}, identityWriteError("update bot", existsErr)
		}
		if !exists {
			return BotRecord{}, identityWriteError("update bot", ErrNotFound)
		}
		return BotRecord{}, conflictIdentity("update bot", "lifecycle changed concurrently (archived=%v)", expectedArchived)
	}
	return updated, nil
}

func (b *sqliteBackend) archiveBot(ctx context.Context, tenantID uuid.UUID, botID string) error {
	botID = strings.TrimSpace(botID)
	if tenantID == uuid.Nil || botID == "" {
		return invalidIdentity("archive bot", "tenant and bot ids are required")
	}
	var affected int64
	err := b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`UPDATE bots SET archived = 1, updated_at = ?3
			  WHERE tenant_id = ?1 AND bot_id = ?2`,
			tenantID.String(), botID, microsNow())
		if err != nil {
			return identityWriteError("archive bot", err)
		}
		affected = tag.RowsAffected()
		return nil
	})
	if err != nil {
		return err
	}
	if affected > 0 {
		return nil
	}
	exists, err := b.botExists(ctx, tenantID, botID)
	if err != nil {
		return identityWriteError("archive bot", err)
	}
	if !exists {
		return identityWriteError("archive bot", ErrNotFound)
	}
	return nil
}

func (b *sqliteBackend) deleteBot(ctx context.Context, tenantID uuid.UUID, botID string) error {
	botID = strings.TrimSpace(botID)
	if tenantID == uuid.Nil || botID == "" {
		return invalidIdentity("delete bot", "tenant and bot ids are required")
	}
	return b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		var one int64
		if err := tx.QueryRow(ctx,
			`SELECT 1 FROM bots WHERE tenant_id = ?1 AND bot_id = ?2`,
			tenantID.String(), botID).Scan(&one); err != nil {
			return identityWriteError("delete bot", err)
		}
		oldAvatar, err := botAvatarBlobInTx(ctx, tx, tenantID, botID)
		if err != nil {
			return identityWriteError("delete bot", err)
		}
		var ownedSandboxes int64
		if err := tx.QueryRow(ctx,
			`SELECT COUNT(*) FROM sandboxes WHERE tenant_id = ?1 AND owner_bot_id = ?2`,
			tenantID.String(), botID).Scan(&ownedSandboxes); err != nil {
			return identityWriteError("delete bot", err)
		}
		if ownedSandboxes > 0 {
			return identityWriteError("delete bot",
				fmt.Errorf("%w: %d sandbox(es) still name %s as owner", ErrBotOwnsSandboxes, ownedSandboxes, botID))
		}
		var rosters int64
		if err := tx.QueryRow(ctx,
			`SELECT COUNT(*) FROM team_bots tb
			  WHERE tb.tenant_id = ?1
			    AND json_valid(tb.roster)
			    AND json_type(tb.roster) = 'array'
			    AND EXISTS (
			        SELECT 1 FROM json_each(tb.roster) AS entry
			         WHERE json_extract(entry.value, '$.botId') = ?2)`,
			tenantID.String(), botID).Scan(&rosters); err != nil {
			return identityWriteError("delete bot", err)
		}
		if rosters > 0 {
			return identityWriteError("delete bot",
				fmt.Errorf("%w: %d team roster(s) still name %s", ErrBotInTeamRoster, rosters, botID))
		}
		if _, err := tx.Exec(ctx,
			`DELETE FROM resource_relations
			  WHERE tenant_id = ?1 AND resource_type = 'bot' AND resource_id = ?2`,
			tenantID.String(), botID); err != nil {
			return identityWriteError("delete bot", err)
		}
		tag, err := tx.Exec(ctx,
			`DELETE FROM bots WHERE tenant_id = ?1 AND bot_id = ?2`,
			tenantID.String(), botID)
		if err != nil {
			return identityWriteError("delete bot", err)
		}
		if tag.RowsAffected() == 0 {
			return identityWriteError("delete bot", ErrNotFound)
		}
		if err := syncIdentityResourceBlob(ctx, tx, tenantID, resourceTypeBot, botID, oldAvatar, uuid.Nil); err != nil {
			return identityWriteError("delete bot", err)
		}
		return nil
	})
}

func (b *sqliteBackend) providersReferencingProvider(ctx context.Context, tenantID uuid.UUID, providerID string) ([]ProviderReference, error) {
	if tenantID == uuid.Nil {
		return nil, invalidIdentity("providers referencing provider", "tenant id is required")
	}
	var out []ProviderReference
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		rows, err := q.Query(ctx,
			`SELECT reference.kind, reference.id, reference.name, reference.field
			   FROM (
			        SELECT 'bot' AS kind, bot_id AS id, name, 'defaultModel' AS field
			          FROM bots
			         WHERE tenant_id = ?1 AND json_extract(default_model, '$.providerId') = ?2
			        UNION ALL
			        SELECT 'bot', bot_id, name, 'media.image'
			          FROM bots
			         WHERE tenant_id = ?1 AND json_extract(media_models, '$.image.providerId') = ?2
			        UNION ALL
			        SELECT 'bot', bot_id, name, 'media.video'
			          FROM bots
			         WHERE tenant_id = ?1 AND json_extract(media_models, '$.video.providerId') = ?2
			       ) AS reference
			  ORDER BY reference.kind, reference.id, reference.field`,
			tenantID.String(), providerID)
		if err != nil {
			return err
		}
		defer rows.Close()
		out = make([]ProviderReference, 0)
		for rows.Next() {
			var reference ProviderReference
			if err := rows.Scan(&reference.Kind, &reference.ID, &reference.Name, &reference.Field); err != nil {
				return err
			}
			out = append(out, reference)
		}
		return rows.Err()
	})
	if errors.Is(err, ErrNoTenant) {
		return []ProviderReference{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: providers referencing provider: %w", err)
	}
	return out, nil
}

// --- team bots ------------------------------------------------------------

func (b *sqliteBackend) createTeamBot(ctx context.Context, record TeamBotRecord) (TeamBotRecord, error) {
	if err := validateTeamBotRecord(record); err != nil {
		return TeamBotRecord{}, err
	}
	now := microsNow()
	var out TeamBotRecord
	err := b.withTenantWriteTx(ctx, record.TenantID, func(tx storage.Tx) error {
		var err error
		out, err = scanTeamBotSQLite(tx.QueryRow(ctx,
			`INSERT INTO team_bots
			    (tenant_id, team_bot_id, name, mission, roster, revision, content_hash,
			     archived, created_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?9)
			 RETURNING `+teamBotColumns,
			record.TenantID.String(), record.ID, record.Name, record.Mission,
			string(record.Roster), record.Revision, record.ContentHash,
			sqliteBoolArg(record.Archived), now))
		return err
	})
	if err != nil {
		return TeamBotRecord{}, identityWriteError("create team bot", err)
	}
	return out, nil
}

func (b *sqliteBackend) validateRosterBots(ctx context.Context, tx storage.Tx, tenantID uuid.UUID, roster json.RawMessage) error {
	for _, botID := range rosterBotIDs(roster) {
		var one int64
		err := tx.QueryRow(ctx,
			`SELECT 1 FROM bots WHERE tenant_id = ?1 AND bot_id = ?2`,
			tenantID.String(), botID).Scan(&one)
		if errors.Is(err, ErrNotFound) {
			return identityWriteError("team roster", fmt.Errorf("%w: bot %s", ErrBotNotFound, botID))
		}
		if err != nil {
			return identityWriteError("team roster", err)
		}
	}
	return nil
}

func (b *sqliteBackend) createTeamBotWithOwner(ctx context.Context, record TeamBotRecord, ownerAccountID, createdBy uuid.UUID) (TeamBotRecord, error) {
	if err := validateTeamBotRecord(record); err != nil {
		return TeamBotRecord{}, err
	}
	if ownerAccountID == uuid.Nil || createdBy == uuid.Nil {
		return TeamBotRecord{}, invalidIdentity("create team bot", "owner and creator accounts are required")
	}
	now := microsNow()
	var out TeamBotRecord
	err := b.withTenantWriteTx(ctx, record.TenantID, func(tx storage.Tx) error {
		if err := b.validateRosterBots(ctx, tx, record.TenantID, record.Roster); err != nil {
			return err
		}
		var err error
		out, err = scanTeamBotSQLite(tx.QueryRow(ctx,
			`INSERT INTO team_bots
			    (tenant_id, team_bot_id, name, mission, roster, revision, content_hash,
			     archived, created_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?9)
			 RETURNING `+teamBotColumns,
			record.TenantID.String(), record.ID, record.Name, record.Mission,
			string(record.Roster), record.Revision, record.ContentHash,
			sqliteBoolArg(record.Archived), now))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO resource_relations
			    (tenant_id, resource_type, resource_id, relation, subject_type, subject_id, created_by)
			 VALUES (?1, 'team_bot', ?2, ?3, ?4, ?5, ?6)
			 ON CONFLICT (tenant_id, resource_type, resource_id, relation, subject_type, subject_id)
			 DO NOTHING`,
			record.TenantID.String(), out.ID, RelationOwner, RelationSubjectAccount,
			ownerAccountID.String(), createdBy.String()); err != nil {
			return fmt.Errorf("store: create team bot owner relation: %w", err)
		}
		return nil
	})
	if err != nil {
		return TeamBotRecord{}, identityWriteError("create team bot", err)
	}
	return out, nil
}

func (b *sqliteBackend) getTeamBot(ctx context.Context, tenantID uuid.UUID, teamBotID string) (TeamBotRecord, error) {
	teamBotID = strings.TrimSpace(teamBotID)
	if tenantID == uuid.Nil || teamBotID == "" {
		return TeamBotRecord{}, invalidIdentity("get team bot", "tenant and team bot ids are required")
	}
	var out TeamBotRecord
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		var err error
		out, err = scanTeamBotSQLite(q.QueryRow(ctx,
			`SELECT `+teamBotColumns+` FROM team_bots WHERE tenant_id = ?1 AND team_bot_id = ?2`,
			tenantID.String(), teamBotID))
		return err
	})
	if err != nil {
		return TeamBotRecord{}, identityReadError("get team bot", err)
	}
	return out, nil
}

func (b *sqliteBackend) listTeamBots(ctx context.Context, tenantID uuid.UUID, includeArchived bool, limit int) ([]TeamBotRecord, error) {
	if tenantID == uuid.Nil {
		return nil, invalidIdentity("list team bots", "tenant id is required")
	}
	var out []TeamBotRecord
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		rows, err := q.Query(ctx,
			`SELECT `+teamBotColumns+` FROM team_bots
			  WHERE tenant_id = ?1 AND (?2 = 1 OR archived = 0)
			  ORDER BY team_bot_id
			  LIMIT ?3`, tenantID.String(), sqliteBoolArg(includeArchived), identityListLimit(limit))
		if err != nil {
			return err
		}
		defer rows.Close()
		out = make([]TeamBotRecord, 0, 8)
		for rows.Next() {
			record, err := scanTeamBotSQLite(rows)
			if err != nil {
				return err
			}
			out = append(out, record)
		}
		return rows.Err()
	})
	return identityReadList(out, err, "list team bots")
}

func (b *sqliteBackend) teamBotExists(ctx context.Context, tenantID uuid.UUID, teamBotID string) (bool, error) {
	var exists int64
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM team_bots WHERE tenant_id = ?1 AND team_bot_id = ?2)`,
			tenantID.String(), teamBotID).Scan(&exists)
	})
	return exists != 0, err
}

func (b *sqliteBackend) updateTeamBot(ctx context.Context, record TeamBotRecord, expectedRevision int64) (TeamBotRecord, error) {
	if err := validateTeamBotRecord(record); err != nil {
		return TeamBotRecord{}, err
	}
	var updated TeamBotRecord
	err := b.withTenantWriteTx(ctx, record.TenantID, func(tx storage.Tx) error {
		if err := b.validateRosterBots(ctx, tx, record.TenantID, record.Roster); err != nil {
			return err
		}
		var err error
		updated, err = scanTeamBotSQLite(tx.QueryRow(ctx,
			`UPDATE team_bots
			    SET name = ?3, mission = ?4, roster = ?5,
			        revision = ?6, content_hash = ?7, archived = ?8, updated_at = ?9
			  WHERE tenant_id = ?1 AND team_bot_id = ?2 AND revision = ?10
			    AND (?8 = 1 OR archived = 0)
			  RETURNING `+teamBotColumns,
			record.TenantID.String(), record.ID, record.Name, record.Mission,
			string(record.Roster), record.Revision, record.ContentHash,
			sqliteBoolArg(record.Archived), microsNow(), expectedRevision))
		return err
	})
	if err == nil {
		return updated, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return TeamBotRecord{}, identityWriteError("update team bot", err)
	}
	exists, existsErr := b.teamBotExists(ctx, record.TenantID, record.ID)
	if existsErr != nil {
		return TeamBotRecord{}, identityWriteError("update team bot", existsErr)
	}
	if !exists {
		return TeamBotRecord{}, identityWriteError("update team bot", ErrNotFound)
	}
	return TeamBotRecord{}, conflictIdentity("update team bot", "revision moved (expected %d)", expectedRevision)
}

func (b *sqliteBackend) archiveTeamBot(ctx context.Context, tenantID uuid.UUID, teamBotID string) error {
	teamBotID = strings.TrimSpace(teamBotID)
	if tenantID == uuid.Nil || teamBotID == "" {
		return invalidIdentity("archive team bot", "tenant and team bot ids are required")
	}
	var affected int64
	err := b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`UPDATE team_bots SET archived = 1, updated_at = ?3
			  WHERE tenant_id = ?1 AND team_bot_id = ?2`,
			tenantID.String(), teamBotID, microsNow())
		if err != nil {
			return identityWriteError("archive team bot", err)
		}
		affected = tag.RowsAffected()
		return nil
	})
	if err != nil {
		return err
	}
	if affected > 0 {
		return nil
	}
	exists, err := b.teamBotExists(ctx, tenantID, teamBotID)
	if err != nil {
		return identityWriteError("archive team bot", err)
	}
	if !exists {
		return identityWriteError("archive team bot", ErrNotFound)
	}
	return nil
}

func (b *sqliteBackend) deleteTeamBot(ctx context.Context, tenantID uuid.UUID, teamBotID string) error {
	teamBotID = strings.TrimSpace(teamBotID)
	if tenantID == uuid.Nil || teamBotID == "" {
		return invalidIdentity("delete team bot", "tenant and team bot ids are required")
	}
	var affected int64
	err := b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		if _, err := tx.Exec(ctx,
			`DELETE FROM resource_relations
			  WHERE tenant_id = ?1 AND resource_type = 'team_bot' AND resource_id = ?2`,
			tenantID.String(), teamBotID); err != nil {
			return identityWriteError("delete team bot relations", err)
		}
		tag, err := tx.Exec(ctx,
			`DELETE FROM team_bots WHERE tenant_id = ?1 AND team_bot_id = ?2`,
			tenantID.String(), teamBotID)
		if err != nil {
			return identityWriteError("delete team bot", err)
		}
		affected = tag.RowsAffected()
		return nil
	})
	if err != nil {
		return err
	}
	if affected == 0 {
		return identityWriteError("delete team bot", ErrNotFound)
	}
	return nil
}

// --- bot API keys ---------------------------------------------------------

// scanBotAPIKeySQLite reads one metadata row. The hash is deliberately not
// selected: the projection never carries a credential secret.
func scanBotAPIKeySQLite(row storage.Row) (BotAPIKey, error) {
	var (
		record    BotAPIKey
		rawTenant string
		rawKey    string
		rawAcct   string
		createdAt int64
		updatedAt int64
		revoked   sql.NullInt64
		lastUsed  sql.NullInt64
	)
	if err := row.Scan(&rawTenant, &rawKey, &record.Prefix, &rawAcct, &record.BotID,
		&record.Label, &createdAt, &updatedAt, &revoked, &lastUsed); err != nil {
		return BotAPIKey{}, err
	}
	var err error
	if record.TenantID, err = parseSQLiteUUID(rawTenant); err != nil {
		return BotAPIKey{}, err
	}
	if record.KeyID, err = parseSQLiteUUID(rawKey); err != nil {
		return BotAPIKey{}, err
	}
	if record.AccountID, err = parseSQLiteUUID(rawAcct); err != nil {
		return BotAPIKey{}, err
	}
	record.CreatedAt = microTime(createdAt)
	record.UpdatedAt = microTime(updatedAt)
	record.RevokedAt = microsPointer(revoked)
	record.LastUsedAt = microsPointer(lastUsed)
	return record, nil
}

const botAPIKeyColumns = `tenant_id, key_id, key_prefix, account_id, bot_id, label,
	created_at, updated_at, revoked_at, last_used_at`

// findBotAPIKeyHash resolves the global hash index by scanning the initialized
// tenant catalog. liveOnly is the auth lookup (revoked keys are not found); a
// create uses the full row only to report a conflict.
//
// The scan is O(initialized tenants): SQLite has one file per tenant and no
// cross-file unique index. Every per-file statement still carries
// tenant_id = <this file>, so a mislabeled row cannot answer for another
// tenant. Cross-file uniqueness is best effort within one process: create
// checks this scan, but two processes opening the same file set (unsupported)
// could still create the same hash in two tenant files.
func (b *sqliteBackend) findBotAPIKeyHash(ctx context.Context, hash []byte, liveOnly bool) (BotAPIKey, bool, error) {
	tenants, err := b.initializedTenantIDs(ctx)
	if err != nil {
		return BotAPIKey{}, false, err
	}
	for _, tenantID := range tenants {
		db, release, err := b.tenantDB(ctx, tenantID)
		if err != nil {
			return BotAPIKey{}, false, err
		}
		query := `SELECT ` + botAPIKeyColumns + ` FROM bot_api_keys
		           WHERE key_hash = ?1 AND tenant_id = ?2`
		if liveOnly {
			query += ` AND revoked_at IS NULL`
		}
		record, scanErr := scanBotAPIKeySQLite(db.QueryRow(ctx, query, hash, tenantID.String()))
		release()
		if errors.Is(scanErr, ErrNotFound) {
			continue
		}
		if scanErr != nil {
			return BotAPIKey{}, false, scanErr
		}
		return record, true, nil
	}
	return BotAPIKey{}, false, nil
}

func (b *sqliteBackend) createBotAPIKey(ctx context.Context, tenantID, keyID uuid.UUID, hash []byte,
	prefix string, accountID uuid.UUID, botID, label string) (BotAPIKey, error) {
	prefix = strings.TrimSpace(prefix)
	botID = strings.TrimSpace(botID)
	label = strings.TrimSpace(label)
	switch {
	case tenantID == uuid.Nil || keyID == uuid.Nil:
		return BotAPIKey{}, invalidIdentity("create bot api key", "tenant and key ids are required")
	case len(hash) != 32:
		return BotAPIKey{}, invalidIdentity("create bot api key", "key hash must be 32 bytes")
	case prefix == "":
		return BotAPIKey{}, invalidIdentity("create bot api key", "key prefix is required")
	case accountID == uuid.Nil:
		return BotAPIKey{}, invalidIdentity("create bot api key", "account id is required")
	case botID == "":
		return BotAPIKey{}, invalidIdentity("create bot api key", "bot id is required (a key always binds to a bot)")
	}
	if _, exists, err := b.findBotAPIKeyHash(ctx, hash, false); err != nil {
		return BotAPIKey{}, identityWriteError("create bot api key", err)
	} else if exists {
		return BotAPIKey{}, identityWriteError("create bot api key", fmt.Errorf("%w: key hash already exists", ErrConflict))
	}
	var out BotAPIKey
	err := b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		var owned int64
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS (
			    SELECT 1
			      FROM bots b
			      JOIN profiles p
			        ON p.tenant_id = b.tenant_id AND p.profile_id = b.profile_id
			     WHERE b.tenant_id = ?1 AND b.bot_id = ?2 AND p.account_id = ?3
			 )`, tenantID.String(), botID, accountID.String()).Scan(&owned); err != nil {
			return err
		}
		if owned == 0 {
			return invalidIdentity("create bot api key",
				"account %s does not own bot %s", accountID, botID)
		}
		now := microsNow()
		var err error
		out, err = scanBotAPIKeySQLite(tx.QueryRow(ctx,
			`INSERT INTO bot_api_keys
			    (tenant_id, key_id, key_hash, key_prefix, account_id, bot_id, label, created_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?8)
			 RETURNING `+botAPIKeyColumns,
			tenantID.String(), keyID.String(), hash, prefix, accountID.String(), botID, label, now))
		return err
	})
	if err != nil {
		if errors.Is(err, ErrInvalid) {
			return BotAPIKey{}, err
		}
		return BotAPIKey{}, identityWriteError("create bot api key", err)
	}
	return out, nil
}

func (b *sqliteBackend) lookupBotAPIKey(ctx context.Context, hash []byte) (BotAPIKey, error) {
	if len(hash) != 32 {
		return BotAPIKey{}, invalidIdentity("lookup bot api key", "key hash must be 32 bytes")
	}
	record, found, err := b.findBotAPIKeyHash(ctx, hash, true)
	if err != nil {
		return BotAPIKey{}, identityWriteError("lookup bot api key", err)
	}
	if !found {
		return BotAPIKey{}, identityWriteError("lookup bot api key", ErrNotFound)
	}
	return record, nil
}

func (b *sqliteBackend) getBotAPIKey(ctx context.Context, tenantID, keyID uuid.UUID) (BotAPIKey, error) {
	if tenantID == uuid.Nil || keyID == uuid.Nil {
		return BotAPIKey{}, invalidIdentity("get bot api key", "tenant and key ids are required")
	}
	var out BotAPIKey
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		var err error
		out, err = scanBotAPIKeySQLite(q.QueryRow(ctx,
			`SELECT `+botAPIKeyColumns+` FROM bot_api_keys WHERE tenant_id = ?1 AND key_id = ?2`,
			tenantID.String(), keyID.String()))
		return err
	})
	if err != nil {
		return BotAPIKey{}, identityReadError("get bot api key", err)
	}
	return out, nil
}

func (b *sqliteBackend) revokeBotAPIKey(ctx context.Context, tenantID, keyID uuid.UUID) error {
	if tenantID == uuid.Nil || keyID == uuid.Nil {
		return invalidIdentity("revoke bot api key", "tenant and key ids are required")
	}
	var affected int64
	err := b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		now := microsNow()
		tag, err := db.Exec(ctx,
			`UPDATE bot_api_keys SET revoked_at = COALESCE(revoked_at, ?3), updated_at = ?3
			  WHERE tenant_id = ?1 AND key_id = ?2`,
			tenantID.String(), keyID.String(), now)
		if err != nil {
			return identityWriteError("revoke bot api key", err)
		}
		affected = tag.RowsAffected()
		return nil
	})
	if err != nil {
		return err
	}
	if affected > 0 {
		return nil
	}
	_, err = b.getBotAPIKey(ctx, tenantID, keyID)
	return err
}

// revokeBotAPIKeyAudited is the SQLite half of the atomic revoke: the row
// read, the conditional UPDATE and its bot_key.revoked event share one
// tenant write transaction, so two concurrent DELETEs cannot both write the
// event and a failed event insert rolls the revoke back for a clean retry.
func (b *sqliteBackend) revokeBotAPIKeyAudited(ctx context.Context, tenantID, keyID, actor uuid.UUID) (BotAPIKey, error) {
	if tenantID == uuid.Nil || keyID == uuid.Nil {
		return BotAPIKey{}, invalidIdentity("revoke bot api key", "tenant and key ids are required")
	}
	var out BotAPIKey
	err := b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		var err error
		out, err = scanBotAPIKeySQLite(tx.QueryRow(ctx,
			`SELECT `+botAPIKeyColumns+` FROM bot_api_keys
			  WHERE tenant_id = ?1 AND key_id = ?2`,
			tenantID.String(), keyID.String()))
		if err != nil {
			return err
		}
		now := microsNow()
		if out.RevokedAt == nil {
			out, err = scanBotAPIKeySQLite(tx.QueryRow(ctx,
				`UPDATE bot_api_keys SET revoked_at = ?3, updated_at = ?3
				  WHERE tenant_id = ?1 AND key_id = ?2
				  RETURNING `+botAPIKeyColumns,
				tenantID.String(), keyID.String(), now))
			if err != nil {
				return err
			}
			if err := insertBotKeyEventSQLite(ctx, tx, out, actor, "revoke", now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return BotAPIKey{}, identityWriteError("revoke bot api key", err)
	}
	return out, nil
}

// insertBotKeyEventSQLite writes one bot_key.issued / bot_key.revoked row with
// the same detail keys accesswire.Auditor.BotKey uses.
func insertBotKeyEventSQLite(ctx context.Context, tx sqliteIdentityQuerier, key BotAPIKey,
	actor uuid.UUID, action string, now int64) error {
	kind := AuthEventBotKeyIssued
	if action == "revoke" {
		kind = AuthEventBotKeyRevoked
	}
	detail, _ := json.Marshal(map[string]any{
		"key_id": key.KeyID.String(), "key_prefix": key.Prefix,
		"bot_id": key.BotID, "label": key.Label, "action": action,
	})
	var actorID any
	if actor != uuid.Nil {
		actorID = actor.String()
	}
	_, err := tx.Exec(ctx,
		`INSERT INTO auth_events (tenant_id, account_id, actor_account_id, kind, result, detail, created_at)
		 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)`,
		key.TenantID.String(), key.AccountID.String(), actorID, kind,
		AuthResultOK, string(detail), now)
	if err != nil {
		return identityWriteError("audit bot key "+action, err)
	}
	return nil
}

func (b *sqliteBackend) touchBotAPIKey(ctx context.Context, tenantID, keyID uuid.UUID, at time.Time) error {
	if tenantID == uuid.Nil || keyID == uuid.Nil || at.IsZero() {
		return invalidIdentity("touch bot api key", "tenant, key id and timestamp are required")
	}
	return b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`UPDATE bot_api_keys
			    SET last_used_at = CASE WHEN last_used_at IS NULL OR last_used_at < ?3 THEN ?3
			                            ELSE last_used_at END,
			        updated_at = ?4
			  WHERE tenant_id = ?1 AND key_id = ?2`,
			tenantID.String(), keyID.String(), at.UTC().UnixMicro(), microsNow())
		if err != nil {
			return identityWriteError("touch bot api key", err)
		}
		return identityRowsResult("touch bot api key", tag.RowsAffected())
	})
}

func (b *sqliteBackend) listBotAPIKeys(ctx context.Context, tenantID uuid.UUID, botID string, limit int) ([]BotAPIKey, error) {
	if tenantID == uuid.Nil {
		return nil, invalidIdentity("list bot api keys", "tenant id is required")
	}
	botID = strings.TrimSpace(botID)
	var out []BotAPIKey
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		query := `SELECT ` + botAPIKeyColumns + ` FROM bot_api_keys WHERE tenant_id = ?1`
		args := []any{tenantID.String()}
		if botID != "" {
			args = append(args, botID)
			query += fmt.Sprintf(" AND bot_id = ?%d", len(args))
		}
		args = append(args, identityListLimit(limit))
		query += fmt.Sprintf(" ORDER BY created_at DESC, key_id LIMIT ?%d", len(args))
		rows, err := q.Query(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		out = make([]BotAPIKey, 0, 8)
		for rows.Next() {
			record, err := scanBotAPIKeySQLite(rows)
			if err != nil {
				return err
			}
			out = append(out, record)
		}
		return rows.Err()
	})
	return identityReadList(out, err, "list bot api keys")
}

// --- account API keys -----------------------------------------------------

// scanAccountAPIKeySQLite reads one metadata row. The hash is deliberately not
// selected: the projection never carries a credential secret.
func scanAccountAPIKeySQLite(row storage.Row) (AccountAPIKey, error) {
	var (
		record    AccountAPIKey
		rawTenant string
		rawKey    string
		rawAcct   string
		createdAt int64
		updatedAt int64
		revoked   sql.NullInt64
		lastUsed  sql.NullInt64
	)
	if err := row.Scan(&rawTenant, &rawKey, &record.Prefix, &rawAcct,
		&record.Label, &createdAt, &updatedAt, &revoked, &lastUsed); err != nil {
		return AccountAPIKey{}, err
	}
	var err error
	if record.TenantID, err = parseSQLiteUUID(rawTenant); err != nil {
		return AccountAPIKey{}, err
	}
	if record.KeyID, err = parseSQLiteUUID(rawKey); err != nil {
		return AccountAPIKey{}, err
	}
	if record.AccountID, err = parseSQLiteUUID(rawAcct); err != nil {
		return AccountAPIKey{}, err
	}
	record.CreatedAt = microTime(createdAt)
	record.UpdatedAt = microTime(updatedAt)
	record.RevokedAt = microsPointer(revoked)
	record.LastUsedAt = microsPointer(lastUsed)
	return record, nil
}

const accountAPIKeyColumns = `tenant_id, key_id, key_prefix, account_id, label,
	created_at, updated_at, revoked_at, last_used_at`

// findAccountAPIKeyHash resolves the global hash index by scanning the
// initialized tenant catalog, exactly like findBotAPIKeyHash. liveOnly is the
// auth lookup (revoked keys are not found); a create uses the full row only to
// report a conflict.
func (b *sqliteBackend) findAccountAPIKeyHash(ctx context.Context, hash []byte, liveOnly bool) (AccountAPIKey, bool, error) {
	tenants, err := b.initializedTenantIDs(ctx)
	if err != nil {
		return AccountAPIKey{}, false, err
	}
	for _, tenantID := range tenants {
		db, release, err := b.tenantDB(ctx, tenantID)
		if err != nil {
			return AccountAPIKey{}, false, err
		}
		query := `SELECT ` + accountAPIKeyColumns + ` FROM account_api_keys
		           WHERE key_hash = ?1 AND tenant_id = ?2`
		if liveOnly {
			query += ` AND revoked_at IS NULL`
		}
		record, scanErr := scanAccountAPIKeySQLite(db.QueryRow(ctx, query, hash, tenantID.String()))
		release()
		if errors.Is(scanErr, ErrNotFound) {
			continue
		}
		if scanErr != nil {
			return AccountAPIKey{}, false, scanErr
		}
		return record, true, nil
	}
	return AccountAPIKey{}, false, nil
}

func (b *sqliteBackend) createAccountAPIKey(ctx context.Context, tenantID, keyID uuid.UUID, hash []byte,
	prefix string, accountID uuid.UUID, label string) (AccountAPIKey, error) {
	if err := validateAccountKeyMaterial(tenantID, keyID, hash, prefix, accountID); err != nil {
		return AccountAPIKey{}, err
	}
	prefix = strings.TrimSpace(prefix)
	label = strings.TrimSpace(label)
	if _, exists, err := b.findAccountAPIKeyHash(ctx, hash, false); err != nil {
		return AccountAPIKey{}, identityWriteError("create account api key", err)
	} else if exists {
		return AccountAPIKey{}, identityWriteError("create account api key", fmt.Errorf("%w: key hash already exists", ErrConflict))
	}
	var out AccountAPIKey
	err := b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		var service int64
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS (
			    SELECT 1 FROM accounts
			     WHERE tenant_id = ?1 AND account_id = ?2 AND kind = 'service'
			 )`, tenantID.String(), accountID.String()).Scan(&service); err != nil {
			return err
		}
		if service == 0 {
			return invalidIdentity("create account api key",
				"account %s is not a service account in this tenant", accountID)
		}
		now := microsNow()
		var err error
		out, err = scanAccountAPIKeySQLite(tx.QueryRow(ctx,
			`INSERT INTO account_api_keys
			    (tenant_id, key_id, key_hash, key_prefix, account_id, label, created_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?7)
			 RETURNING `+accountAPIKeyColumns,
			tenantID.String(), keyID.String(), hash, prefix, accountID.String(), label, now))
		return err
	})
	if err != nil {
		if errors.Is(err, ErrInvalid) {
			return AccountAPIKey{}, err
		}
		return AccountAPIKey{}, identityWriteError("create account api key", err)
	}
	return out, nil
}

func (b *sqliteBackend) createAccountAPIKeyAudited(ctx context.Context, tenantID, keyID uuid.UUID, hash []byte,
	prefix string, accountID uuid.UUID, label string, actor uuid.UUID) (AccountAPIKey, error) {
	if err := validateAccountKeyMaterial(tenantID, keyID, hash, prefix, accountID); err != nil {
		return AccountAPIKey{}, err
	}
	prefix = strings.TrimSpace(prefix)
	label = strings.TrimSpace(label)
	if _, exists, err := b.findAccountAPIKeyHash(ctx, hash, false); err != nil {
		return AccountAPIKey{}, identityWriteError("create account api key", err)
	} else if exists {
		return AccountAPIKey{}, identityWriteError("create account api key", fmt.Errorf("%w: key hash already exists", ErrConflict))
	}
	var out AccountAPIKey
	err := b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		var service int64
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS (
			    SELECT 1 FROM accounts
			     WHERE tenant_id = ?1 AND account_id = ?2 AND kind = 'service'
			 )`, tenantID.String(), accountID.String()).Scan(&service); err != nil {
			return err
		}
		if service == 0 {
			return invalidIdentity("create account api key",
				"account %s is not a service account in this tenant", accountID)
		}
		now := microsNow()
		var err error
		out, err = scanAccountAPIKeySQLite(tx.QueryRow(ctx,
			`INSERT INTO account_api_keys
			    (tenant_id, key_id, key_hash, key_prefix, account_id, label, created_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?7)
			 RETURNING `+accountAPIKeyColumns,
			tenantID.String(), keyID.String(), hash, prefix, accountID.String(), label, now))
		if err != nil {
			return err
		}
		return insertAccountKeyEventSQLite(ctx, tx, out, actor, "issue", now)
	})
	if err != nil {
		if errors.Is(err, ErrInvalid) {
			return AccountAPIKey{}, err
		}
		return AccountAPIKey{}, identityWriteError("create account api key", err)
	}
	return out, nil
}

func (b *sqliteBackend) createAccountWithAPIKeyAudited(ctx context.Context, record AccountRecord,
	keyID uuid.UUID, hash []byte, prefix, label string, actor uuid.UUID, superAdmin bool) (AccountRecord, AccountAPIKey, error) {
	if err := validateAccountRecord(record); err != nil {
		return AccountRecord{}, AccountAPIKey{}, err
	}
	if record.Kind != "service" {
		return AccountRecord{}, AccountAPIKey{}, invalidIdentity("create service account",
			"an account key is only issued to a service account")
	}
	if record.PasswordHash != "" {
		return AccountRecord{}, AccountAPIKey{}, invalidIdentity("create service account",
			"a service account must not carry a password hash")
	}
	if err := validateAccountKeyMaterial(record.TenantID, keyID, hash, prefix, record.ID); err != nil {
		return AccountRecord{}, AccountAPIKey{}, err
	}
	prefix = strings.TrimSpace(prefix)
	label = strings.TrimSpace(label)
	now := microsNow()
	var (
		created AccountRecord
		key     AccountAPIKey
	)
	err := b.withTenantWriteTx(ctx, record.TenantID, func(tx storage.Tx) error {
		var err error
		created, err = scanAccountSQLite(tx.QueryRow(ctx,
			`INSERT INTO accounts
			    (tenant_id, account_id, username, display_name, kind, password_hash,
			     is_super_admin, created_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, NULL, 0, ?6, ?6)
			 RETURNING `+accountColumns,
			record.TenantID.String(), record.ID.String(), record.Username, record.DisplayName,
			record.Kind, now))
		if err != nil {
			return err
		}
		accountDetail, _ := json.Marshal(map[string]any{
			"username": created.Username, "kind": created.Kind, "is_super_admin": false,
		})
		var actorID any
		if actor != uuid.Nil {
			actorID = actor.String()
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO auth_events (tenant_id, account_id, actor_account_id, kind, result, detail, created_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)`,
			created.TenantID.String(), created.ID.String(), actorID, AuthEventAccountCreated,
			AuthResultOK, string(accountDetail), now); err != nil {
			return err
		}
		key, err = scanAccountAPIKeySQLite(tx.QueryRow(ctx,
			`INSERT INTO account_api_keys
			    (tenant_id, key_id, key_hash, key_prefix, account_id, label, created_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?7)
			 RETURNING `+accountAPIKeyColumns,
			created.TenantID.String(), keyID.String(), hash, prefix, created.ID.String(), label, now))
		if err != nil {
			return err
		}
		if err := insertAccountKeyEventSQLite(ctx, tx, key, actor, "issue", now); err != nil {
			return err
		}
		if superAdmin {
			if err := insertSuperAdminAccountCreateEventSQLite(ctx, tx, created, actor, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return AccountRecord{}, AccountAPIKey{}, identityWriteError("create service account", err)
	}
	return created, key, nil
}

func (b *sqliteBackend) lookupAccountAPIKey(ctx context.Context, hash []byte) (AccountAPIKey, error) {
	if len(hash) != 32 {
		return AccountAPIKey{}, invalidIdentity("lookup account api key", "key hash must be 32 bytes")
	}
	record, found, err := b.findAccountAPIKeyHash(ctx, hash, true)
	if err != nil {
		return AccountAPIKey{}, identityWriteError("lookup account api key", err)
	}
	if !found {
		return AccountAPIKey{}, identityWriteError("lookup account api key", ErrNotFound)
	}
	return record, nil
}

func (b *sqliteBackend) getAccountAPIKey(ctx context.Context, tenantID, keyID uuid.UUID) (AccountAPIKey, error) {
	if tenantID == uuid.Nil || keyID == uuid.Nil {
		return AccountAPIKey{}, invalidIdentity("get account api key", "tenant and key ids are required")
	}
	var out AccountAPIKey
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		var err error
		out, err = scanAccountAPIKeySQLite(q.QueryRow(ctx,
			`SELECT `+accountAPIKeyColumns+` FROM account_api_keys WHERE tenant_id = ?1 AND key_id = ?2`,
			tenantID.String(), keyID.String()))
		return err
	})
	if err != nil {
		return AccountAPIKey{}, identityReadError("get account api key", err)
	}
	return out, nil
}

func (b *sqliteBackend) revokeAccountAPIKey(ctx context.Context, tenantID, keyID uuid.UUID) error {
	if tenantID == uuid.Nil || keyID == uuid.Nil {
		return invalidIdentity("revoke account api key", "tenant and key ids are required")
	}
	var affected int64
	err := b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		now := microsNow()
		tag, err := db.Exec(ctx,
			`UPDATE account_api_keys SET revoked_at = COALESCE(revoked_at, ?3), updated_at = ?3
			  WHERE tenant_id = ?1 AND key_id = ?2`,
			tenantID.String(), keyID.String(), now)
		if err != nil {
			return identityWriteError("revoke account api key", err)
		}
		affected = tag.RowsAffected()
		return nil
	})
	if err != nil {
		return err
	}
	if affected > 0 {
		return nil
	}
	_, err = b.getAccountAPIKey(ctx, tenantID, keyID)
	return err
}

func (b *sqliteBackend) revokeAccountAPIKeyAudited(ctx context.Context, tenantID, keyID, actor uuid.UUID) (AccountAPIKey, error) {
	if tenantID == uuid.Nil || keyID == uuid.Nil {
		return AccountAPIKey{}, invalidIdentity("revoke account api key", "tenant and key ids are required")
	}
	var out AccountAPIKey
	err := b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		var err error
		out, err = scanAccountAPIKeySQLite(tx.QueryRow(ctx,
			`SELECT `+accountAPIKeyColumns+` FROM account_api_keys
			  WHERE tenant_id = ?1 AND key_id = ?2`,
			tenantID.String(), keyID.String()))
		if err != nil {
			return err
		}
		now := microsNow()
		if out.RevokedAt == nil {
			out, err = scanAccountAPIKeySQLite(tx.QueryRow(ctx,
				`UPDATE account_api_keys SET revoked_at = ?3, updated_at = ?3
				  WHERE tenant_id = ?1 AND key_id = ?2
				  RETURNING `+accountAPIKeyColumns,
				tenantID.String(), keyID.String(), now))
			if err != nil {
				return err
			}
			if err := insertAccountKeyEventSQLite(ctx, tx, out, actor, "revoke", now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return AccountAPIKey{}, identityWriteError("revoke account api key", err)
	}
	return out, nil
}

func (b *sqliteBackend) touchAccountAPIKey(ctx context.Context, tenantID, keyID uuid.UUID, at time.Time) error {
	if tenantID == uuid.Nil || keyID == uuid.Nil || at.IsZero() {
		return invalidIdentity("touch account api key", "tenant, key id and timestamp are required")
	}
	return b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`UPDATE account_api_keys
			    SET last_used_at = CASE WHEN last_used_at IS NULL OR last_used_at < ?3 THEN ?3
			                            ELSE last_used_at END,
			        updated_at = ?4
			  WHERE tenant_id = ?1 AND key_id = ?2`,
			tenantID.String(), keyID.String(), at.UTC().UnixMicro(), microsNow())
		if err != nil {
			return identityWriteError("touch account api key", err)
		}
		return identityRowsResult("touch account api key", tag.RowsAffected())
	})
}

func (b *sqliteBackend) listAccountAPIKeys(ctx context.Context, tenantID, accountID uuid.UUID, limit int) ([]AccountAPIKey, error) {
	if tenantID == uuid.Nil || accountID == uuid.Nil {
		return nil, invalidIdentity("list account api keys", "tenant and account ids are required")
	}
	var out []AccountAPIKey
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		rows, err := q.Query(ctx,
			`SELECT `+accountAPIKeyColumns+` FROM account_api_keys
			  WHERE tenant_id = ?1 AND account_id = ?2
			  ORDER BY created_at DESC, key_id LIMIT ?3`,
			tenantID.String(), accountID.String(), identityListLimit(limit))
		if err != nil {
			return err
		}
		defer rows.Close()
		out = make([]AccountAPIKey, 0, 8)
		for rows.Next() {
			record, err := scanAccountAPIKeySQLite(rows)
			if err != nil {
				return err
			}
			out = append(out, record)
		}
		return rows.Err()
	})
	return identityReadList(out, err, "list account api keys")
}

// insertAccountKeyEventSQLite appends the account-key lifecycle fact. The
// detail carries identifiers and the display prefix, never the hash.
func insertAccountKeyEventSQLite(ctx context.Context, tx sqliteIdentityQuerier, key AccountAPIKey,
	actor uuid.UUID, action string, now int64) error {
	kind := AuthEventAccountKeyIssued
	if action == "revoke" {
		kind = AuthEventAccountKeyRevoked
	}
	detail, _ := json.Marshal(map[string]any{
		"key_id": key.KeyID.String(), "key_prefix": key.Prefix,
		"label": key.Label, "action": action,
	})
	var actorID any
	if actor != uuid.Nil {
		actorID = actor.String()
	}
	_, err := tx.Exec(ctx,
		`INSERT INTO auth_events (tenant_id, account_id, actor_account_id, kind, result, detail, created_at)
		 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)`,
		key.TenantID.String(), key.AccountID.String(), actorID, kind,
		AuthResultOK, string(detail), now)
	if err != nil {
		return identityWriteError("audit account key "+action, err)
	}
	return nil
}

// insertSuperAdminAccountCreateEventSQLite records the super-admin action in
// the same tenant transaction as the account and key. A failure here rolls all
// three back, so a 500 never leaves a live credential without its audit row.
func insertSuperAdminAccountCreateEventSQLite(ctx context.Context, tx sqliteIdentityQuerier,
	account AccountRecord, actor uuid.UUID, now int64) error {
	if actor == uuid.Nil {
		return invalidIdentity("audit super-admin account create", "actor account is required")
	}
	detail, _ := json.Marshal(map[string]any{
		"action":            "account.create",
		"super_admin":       true,
		"tenant_id":         account.TenantID.String(),
		"target_account_id": account.ID.String(),
		"kind":              account.Kind,
		"issue_key":         true,
	})
	var actorID any
	if actor != uuid.Nil {
		actorID = actor.String()
	}
	_, err := tx.Exec(ctx,
		`INSERT INTO auth_events (tenant_id, account_id, actor_account_id, kind, result, detail, created_at)
		 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)`,
		account.TenantID.String(), account.ID.String(), actorID, AuthEventSuperAdmin,
		AuthResultOK, string(detail), now)
	if err != nil {
		return identityWriteError("audit super-admin account create", err)
	}
	return nil
}

// --- browser auth sessions ------------------------------------------------

func scanAuthSessionSQLite(row storage.Row) (AuthSession, error) {
	var (
		record     AuthSession
		rawTenant  string
		rawSession string
		rawAccount string
		issuedAt   int64
		expiresAt  int64
		revokedAt  sql.NullInt64
		agentHash  []byte
		ipHash     []byte
	)
	if err := row.Scan(&rawTenant, &rawSession, &rawAccount, &issuedAt, &expiresAt,
		&revokedAt, &agentHash, &ipHash); err != nil {
		return AuthSession{}, err
	}
	var err error
	if record.TenantID, err = parseSQLiteUUID(rawTenant); err != nil {
		return AuthSession{}, err
	}
	if record.SessionID, err = parseSQLiteUUID(rawSession); err != nil {
		return AuthSession{}, err
	}
	if record.AccountID, err = parseSQLiteUUID(rawAccount); err != nil {
		return AuthSession{}, err
	}
	record.IssuedAt = microTime(issuedAt)
	record.ExpiresAt = microTime(expiresAt)
	record.RevokedAt = microsPointer(revokedAt)
	record.UserAgentHash = agentHash
	record.IPHash = ipHash
	return record, nil
}

const authSessionColumns = `tenant_id, session_id, account_id, issued_at, expires_at,
	revoked_at, user_agent_hash, ip_hash`

// findAuthSessionAny resolves the cookie's session id before the tenant is
// known. It scans the initialized tenant catalog; the session id is unique per
// tenant set in PostgreSQL and the create path checks the same catalog.
//
// Like findBotAPIKeyHash this is O(initialized tenants), and every per-file
// statement keeps its tenant_id predicate. Cross-file uniqueness is best effort
// in one process; two processes on the same file set are unsupported by the
// SQLite adapter.
func (b *sqliteBackend) findAuthSessionAny(ctx context.Context, sessionID uuid.UUID) (AuthSession, bool, error) {
	tenants, err := b.initializedTenantIDs(ctx)
	if err != nil {
		return AuthSession{}, false, err
	}
	for _, tenantID := range tenants {
		db, release, err := b.tenantDB(ctx, tenantID)
		if err != nil {
			return AuthSession{}, false, err
		}
		record, scanErr := scanAuthSessionSQLite(db.QueryRow(ctx,
			`SELECT `+authSessionColumns+` FROM auth_sessions
			  WHERE session_id = ?1 AND tenant_id = ?2`,
			sessionID.String(), tenantID.String()))
		release()
		if errors.Is(scanErr, ErrNotFound) {
			continue
		}
		if scanErr != nil {
			return AuthSession{}, false, scanErr
		}
		return record, true, nil
	}
	return AuthSession{}, false, nil
}

func (b *sqliteBackend) createAuthSession(ctx context.Context, record AuthSession) (AuthSession, error) {
	if record.TenantID == uuid.Nil || record.SessionID == uuid.Nil || record.AccountID == uuid.Nil {
		return AuthSession{}, invalidIdentity("create auth session", "tenant, session and account ids are required")
	}
	if record.IssuedAt.IsZero() {
		record.IssuedAt = time.Now().UTC()
	}
	if !record.ExpiresAt.After(record.IssuedAt) {
		return AuthSession{}, invalidIdentity("create auth session", "expiry must be after issue time")
	}
	if err := validateDigest("user agent hash", record.UserAgentHash); err != nil {
		return AuthSession{}, err
	}
	if err := validateDigest("ip hash", record.IPHash); err != nil {
		return AuthSession{}, err
	}
	if _, exists, err := b.findAuthSessionAny(ctx, record.SessionID); err != nil {
		return AuthSession{}, identityWriteError("create auth session", err)
	} else if exists {
		return AuthSession{}, identityWriteError("create auth session", fmt.Errorf("%w: session id already exists", ErrConflict))
	}
	var out AuthSession
	err := b.withTenantWriteTx(ctx, record.TenantID, func(tx storage.Tx) error {
		var err error
		out, err = scanAuthSessionSQLite(tx.QueryRow(ctx,
			`INSERT INTO auth_sessions
			    (tenant_id, session_id, account_id, issued_at, expires_at, user_agent_hash, ip_hash)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)
			 RETURNING `+authSessionColumns,
			record.TenantID.String(), record.SessionID.String(), record.AccountID.String(),
			record.IssuedAt.UTC().UnixMicro(), record.ExpiresAt.UTC().UnixMicro(),
			nullableDigest(record.UserAgentHash), nullableDigest(record.IPHash)))
		return err
	})
	if err != nil {
		return AuthSession{}, identityWriteError("create auth session", err)
	}
	return out, nil
}

func (b *sqliteBackend) getAuthSessionByID(ctx context.Context, sessionID uuid.UUID) (AuthSession, error) {
	if sessionID == uuid.Nil {
		return AuthSession{}, invalidIdentity("get auth session", "session id is required")
	}
	record, found, err := b.findAuthSessionAny(ctx, sessionID)
	if err != nil {
		return AuthSession{}, identityReadError("get auth session", err)
	}
	if !found {
		return AuthSession{}, identityWriteError("get auth session", ErrNotFound)
	}
	return record, nil
}

func (b *sqliteBackend) getAuthSession(ctx context.Context, tenantID, sessionID uuid.UUID) (AuthSession, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return AuthSession{}, invalidIdentity("get auth session", "tenant and session ids are required")
	}
	var out AuthSession
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		var err error
		out, err = scanAuthSessionSQLite(q.QueryRow(ctx,
			`SELECT `+authSessionColumns+` FROM auth_sessions
			  WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String()))
		return err
	})
	if err != nil {
		return AuthSession{}, identityReadError("get auth session", err)
	}
	return out, nil
}

func (b *sqliteBackend) revokeAuthSession(ctx context.Context, tenantID, sessionID uuid.UUID) error {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return invalidIdentity("revoke auth session", "tenant and session ids are required")
	}
	var affected int64
	err := b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		now := microsNow()
		tag, err := db.Exec(ctx,
			`UPDATE auth_sessions SET revoked_at = COALESCE(revoked_at, ?3)
			  WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String(), now)
		if err != nil {
			return identityWriteError("revoke auth session", err)
		}
		affected = tag.RowsAffected()
		return nil
	})
	if err != nil {
		return err
	}
	if affected > 0 {
		return nil
	}
	_, err = b.getAuthSession(ctx, tenantID, sessionID)
	return err
}

func revokeAccountSessionsSQLite(ctx context.Context, q storage.Executor, tenantID, accountID uuid.UUID) (int64, error) {
	tag, err := q.Exec(ctx,
		`UPDATE auth_sessions SET revoked_at = ?3
		  WHERE tenant_id = ?1 AND account_id = ?2 AND revoked_at IS NULL`,
		tenantID.String(), accountID.String(), microsNow())
	if err != nil {
		return 0, identityWriteError("revoke account sessions", err)
	}
	return tag.RowsAffected(), nil
}

func (b *sqliteBackend) revokeAuthSessionsForAccount(ctx context.Context, tenantID, accountID uuid.UUID) (int64, error) {
	if tenantID == uuid.Nil || accountID == uuid.Nil {
		return 0, invalidIdentity("revoke account sessions", "tenant and account ids are required")
	}
	var revoked int64
	err := b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		var err error
		revoked, err = revokeAccountSessionsSQLite(ctx, db, tenantID, accountID)
		return err
	})
	return revoked, err
}

func (b *sqliteBackend) listAuthSessionsForAccount(ctx context.Context, tenantID, accountID uuid.UUID, limit int) ([]AuthSession, error) {
	if tenantID == uuid.Nil || accountID == uuid.Nil {
		return nil, invalidIdentity("list auth sessions", "tenant and account ids are required")
	}
	var out []AuthSession
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		rows, err := q.Query(ctx,
			`SELECT `+authSessionColumns+` FROM auth_sessions
			  WHERE tenant_id = ?1 AND account_id = ?2
			  ORDER BY issued_at DESC, session_id
			  LIMIT ?3`, tenantID.String(), accountID.String(), identityListLimit(limit))
		if err != nil {
			return err
		}
		defer rows.Close()
		out = make([]AuthSession, 0, 8)
		for rows.Next() {
			record, err := scanAuthSessionSQLite(rows)
			if err != nil {
				return err
			}
			out = append(out, record)
		}
		return rows.Err()
	})
	return identityReadList(out, err, "list auth sessions")
}

// --- permission groups, members and grants --------------------------------

func scanPermissionGroupSQLite(row storage.Row) (PermissionGroupRecord, error) {
	var (
		record    PermissionGroupRecord
		rawTenant string
		rawGroup  string
		builtin   int64
		createdAt int64
		updatedAt int64
	)
	if err := row.Scan(&rawTenant, &rawGroup, &record.Name, &builtin, &createdAt, &updatedAt); err != nil {
		return PermissionGroupRecord{}, err
	}
	var err error
	if record.TenantID, err = parseSQLiteUUID(rawTenant); err != nil {
		return PermissionGroupRecord{}, err
	}
	if record.ID, err = parseSQLiteUUID(rawGroup); err != nil {
		return PermissionGroupRecord{}, err
	}
	record.Builtin = builtin != 0
	record.CreatedAt = microTime(createdAt)
	record.UpdatedAt = microTime(updatedAt)
	return record, nil
}

const permissionGroupColumns = `tenant_id, group_id, name, builtin, created_at, updated_at`

func (b *sqliteBackend) createPermissionGroup(ctx context.Context, record PermissionGroupRecord) (PermissionGroupRecord, error) {
	if err := validatePermissionGroupRecord(record); err != nil {
		return PermissionGroupRecord{}, err
	}
	now := microsNow()
	var out PermissionGroupRecord
	err := b.withTenantWriteTx(ctx, record.TenantID, func(tx storage.Tx) error {
		var err error
		out, err = scanPermissionGroupSQLite(tx.QueryRow(ctx,
			`INSERT INTO permission_groups (tenant_id, group_id, name, builtin, created_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?5)
			 RETURNING `+permissionGroupColumns,
			record.TenantID.String(), record.ID.String(), record.Name, sqliteBoolArg(record.Builtin), now))
		return err
	})
	if err != nil {
		return PermissionGroupRecord{}, identityWriteError("create permission group", err)
	}
	return out, nil
}

func (b *sqliteBackend) getPermissionGroup(ctx context.Context, tenantID, groupID uuid.UUID) (PermissionGroupRecord, error) {
	var out PermissionGroupRecord
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		var err error
		out, err = scanPermissionGroupSQLite(q.QueryRow(ctx,
			`SELECT `+permissionGroupColumns+` FROM permission_groups
			  WHERE tenant_id = ?1 AND group_id = ?2`, tenantID.String(), groupID.String()))
		return err
	})
	if err != nil {
		return PermissionGroupRecord{}, identityReadError("get permission group", err)
	}
	return out, nil
}

func (b *sqliteBackend) listPermissionGroups(ctx context.Context, tenantID uuid.UUID, limit int) ([]PermissionGroupRecord, error) {
	if tenantID == uuid.Nil {
		return nil, invalidIdentity("list permission groups", "tenant id is required")
	}
	var out []PermissionGroupRecord
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		rows, err := q.Query(ctx,
			`SELECT `+permissionGroupColumns+` FROM permission_groups
			  WHERE tenant_id = ?1 ORDER BY lower(name), group_id LIMIT ?2`,
			tenantID.String(), identityListLimit(limit))
		if err != nil {
			return err
		}
		defer rows.Close()
		out = make([]PermissionGroupRecord, 0, 8)
		for rows.Next() {
			record, err := scanPermissionGroupSQLite(rows)
			if err != nil {
				return err
			}
			out = append(out, record)
		}
		return rows.Err()
	})
	return identityReadList(out, err, "list permission groups")
}

func (b *sqliteBackend) renamePermissionGroup(ctx context.Context, tenantID, groupID uuid.UUID, name string) (PermissionGroupRecord, error) {
	name = strings.TrimSpace(name)
	if tenantID == uuid.Nil || groupID == uuid.Nil || name == "" {
		return PermissionGroupRecord{}, invalidIdentity("rename permission group", "tenant, group and name are required")
	}
	var out PermissionGroupRecord
	err := b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		var err error
		out, err = scanPermissionGroupSQLite(tx.QueryRow(ctx,
			`UPDATE permission_groups SET name = ?3, updated_at = ?4
			  WHERE tenant_id = ?1 AND group_id = ?2
			  RETURNING `+permissionGroupColumns,
			tenantID.String(), groupID.String(), name, microsNow()))
		return err
	})
	if err != nil {
		return PermissionGroupRecord{}, identityWriteError("rename permission group", err)
	}
	return out, nil
}

func (b *sqliteBackend) deletePermissionGroup(ctx context.Context, tenantID, groupID uuid.UUID) error {
	if tenantID == uuid.Nil || groupID == uuid.Nil {
		return invalidIdentity("delete permission group", "tenant and group ids are required")
	}
	return b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`DELETE FROM permission_groups WHERE tenant_id = ?1 AND group_id = ?2`,
			tenantID.String(), groupID.String())
		if err != nil {
			return identityWriteError("delete permission group", err)
		}
		return identityRowsResult("delete permission group", tag.RowsAffected())
	})
}

func (b *sqliteBackend) addPermissionGroupMember(ctx context.Context, tenantID, groupID, accountID, addedBy uuid.UUID) (bool, error) {
	if tenantID == uuid.Nil || groupID == uuid.Nil || accountID == uuid.Nil || addedBy == uuid.Nil {
		return false, invalidIdentity("add permission group member", "tenant, group, account and added-by ids are required")
	}
	var created bool
	err := b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`INSERT INTO permission_group_members (tenant_id, group_id, account_id, added_by, created_at)
			 VALUES (?1, ?2, ?3, ?4, ?5)
			 ON CONFLICT (tenant_id, group_id, account_id) DO NOTHING`,
			tenantID.String(), groupID.String(), accountID.String(), addedBy.String(), microsNow())
		if err != nil {
			return identityWriteError("add permission group member", err)
		}
		created = tag.RowsAffected() == 1
		return nil
	})
	return created, err
}

func (b *sqliteBackend) removePermissionGroupMember(ctx context.Context, tenantID, groupID, accountID uuid.UUID) error {
	if tenantID == uuid.Nil || groupID == uuid.Nil || accountID == uuid.Nil {
		return invalidIdentity("remove permission group member", "tenant, group and account ids are required")
	}
	return b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`DELETE FROM permission_group_members
			  WHERE tenant_id = ?1 AND group_id = ?2 AND account_id = ?3`,
			tenantID.String(), groupID.String(), accountID.String())
		if err != nil {
			return identityWriteError("remove permission group member", err)
		}
		return identityRowsResult("remove permission group member", tag.RowsAffected())
	})
}

func (b *sqliteBackend) listPermissionGroupMembers(ctx context.Context, tenantID, groupID uuid.UUID, limit int) ([]PermissionGroupMemberRecord, error) {
	if tenantID == uuid.Nil || groupID == uuid.Nil {
		return nil, invalidIdentity("list permission group members", "tenant and group ids are required")
	}
	var out []PermissionGroupMemberRecord
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		rows, err := q.Query(ctx,
			`SELECT tenant_id, group_id, account_id, added_by, created_at
			   FROM permission_group_members
			  WHERE tenant_id = ?1 AND group_id = ?2
			  ORDER BY account_id LIMIT ?3`,
			tenantID.String(), groupID.String(), identityListLimit(limit))
		if err != nil {
			return err
		}
		defer rows.Close()
		out = make([]PermissionGroupMemberRecord, 0, 8)
		for rows.Next() {
			var (
				record                       PermissionGroupMemberRecord
				rawTenant, rawGroup, rawAcct string
				rawAddedBy                   string
				createdAt                    int64
			)
			if err := rows.Scan(&rawTenant, &rawGroup, &rawAcct, &rawAddedBy, &createdAt); err != nil {
				return err
			}
			var err error
			if record.TenantID, err = parseSQLiteUUID(rawTenant); err != nil {
				return err
			}
			if record.GroupID, err = parseSQLiteUUID(rawGroup); err != nil {
				return err
			}
			if record.AccountID, err = parseSQLiteUUID(rawAcct); err != nil {
				return err
			}
			if record.AddedBy, err = parseSQLiteUUID(rawAddedBy); err != nil {
				return err
			}
			record.CreatedAt = microTime(createdAt)
			out = append(out, record)
		}
		return rows.Err()
	})
	return identityReadList(out, err, "list permission group members")
}

func (b *sqliteBackend) addPermissionGroupGrant(ctx context.Context, tenantID, groupID uuid.UUID, permissionKey, scope string) (bool, error) {
	permissionKey = strings.TrimSpace(permissionKey)
	if tenantID == uuid.Nil || groupID == uuid.Nil {
		return false, invalidIdentity("add permission group grant", "tenant and group ids are required")
	}
	if err := validatePermissionGrantFields(permissionKey, scope); err != nil {
		return false, err
	}
	var created bool
	err := b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`INSERT INTO permission_group_grants (tenant_id, group_id, permission_key, scope)
			 VALUES (?1, ?2, ?3, ?4)
			 ON CONFLICT (tenant_id, group_id, permission_key, scope) DO NOTHING`,
			tenantID.String(), groupID.String(), permissionKey, scope)
		if err != nil {
			return identityWriteError("add permission group grant", err)
		}
		created = tag.RowsAffected() == 1
		return nil
	})
	return created, err
}

func (b *sqliteBackend) removePermissionGroupGrant(ctx context.Context, tenantID, groupID uuid.UUID, permissionKey, scope string) error {
	permissionKey = strings.TrimSpace(permissionKey)
	if tenantID == uuid.Nil || groupID == uuid.Nil {
		return invalidIdentity("remove permission group grant", "tenant and group ids are required")
	}
	return b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`DELETE FROM permission_group_grants
			  WHERE tenant_id = ?1 AND group_id = ?2 AND permission_key = ?3 AND scope = ?4`,
			tenantID.String(), groupID.String(), permissionKey, scope)
		if err != nil {
			return identityWriteError("remove permission group grant", err)
		}
		return identityRowsResult("remove permission group grant", tag.RowsAffected())
	})
}

func (b *sqliteBackend) listPermissionGroupGrants(ctx context.Context, tenantID, groupID uuid.UUID, limit int) ([]PermissionGroupGrantRecord, error) {
	if tenantID == uuid.Nil || groupID == uuid.Nil {
		return nil, invalidIdentity("list permission group grants", "tenant and group ids are required")
	}
	var out []PermissionGroupGrantRecord
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		rows, err := q.Query(ctx,
			`SELECT tenant_id, group_id, permission_key, scope
			   FROM permission_group_grants
			  WHERE tenant_id = ?1 AND group_id = ?2
			  ORDER BY permission_key, scope LIMIT ?3`,
			tenantID.String(), groupID.String(), identityListLimit(limit))
		if err != nil {
			return err
		}
		defer rows.Close()
		out = make([]PermissionGroupGrantRecord, 0, 8)
		for rows.Next() {
			var record PermissionGroupGrantRecord
			var rawTenant, rawGroup string
			if err := rows.Scan(&rawTenant, &rawGroup, &record.PermissionKey, &record.Scope); err != nil {
				return err
			}
			var err error
			if record.TenantID, err = parseSQLiteUUID(rawTenant); err != nil {
				return err
			}
			if record.GroupID, err = parseSQLiteUUID(rawGroup); err != nil {
				return err
			}
			out = append(out, record)
		}
		return rows.Err()
	})
	return identityReadList(out, err, "list permission group grants")
}

func scanPermissionGrantSQLite(row storage.Row) (PermissionGrantRecord, error) {
	var (
		record     PermissionGrantRecord
		rawTenant  string
		rawGrant   string
		rawSubject string
		rawGranter string
		createdAt  int64
	)
	if err := row.Scan(&rawTenant, &rawGrant, &record.SubjectType, &rawSubject,
		&record.PermissionKey, &record.Scope, &rawGranter, &createdAt); err != nil {
		return PermissionGrantRecord{}, err
	}
	var err error
	if record.TenantID, err = parseSQLiteUUID(rawTenant); err != nil {
		return PermissionGrantRecord{}, err
	}
	if record.ID, err = parseSQLiteUUID(rawGrant); err != nil {
		return PermissionGrantRecord{}, err
	}
	if record.SubjectID, err = parseSQLiteUUID(rawSubject); err != nil {
		return PermissionGrantRecord{}, err
	}
	if record.GrantedBy, err = parseSQLiteUUID(rawGranter); err != nil {
		return PermissionGrantRecord{}, err
	}
	record.CreatedAt = microTime(createdAt)
	return record, nil
}

const permissionGrantColumns = `tenant_id, grant_id, subject_type, subject_id,
	permission_key, scope, granted_by, created_at`

func (b *sqliteBackend) createPermissionGrant(ctx context.Context, record PermissionGrantRecord) (PermissionGrantRecord, error) {
	record.PermissionKey = strings.TrimSpace(record.PermissionKey)
	record.SubjectType = strings.TrimSpace(record.SubjectType)
	switch {
	case record.TenantID == uuid.Nil:
		return PermissionGrantRecord{}, invalidIdentity("permission grant", "tenant id is required")
	case record.ID == uuid.Nil:
		return PermissionGrantRecord{}, invalidIdentity("permission grant", "grant id is required")
	case !ValidPermissionSubject(record.SubjectType):
		return PermissionGrantRecord{}, invalidIdentity("permission grant", "unknown subject type %q (direct grants are account-only; use permission_group_grants for groups)", record.SubjectType)
	case record.SubjectID == uuid.Nil:
		return PermissionGrantRecord{}, invalidIdentity("permission grant", "subject id is required")
	case record.GrantedBy == uuid.Nil:
		return PermissionGrantRecord{}, invalidIdentity("permission grant", "granted-by id is required")
	}
	if err := validatePermissionGrantFields(record.PermissionKey, record.Scope); err != nil {
		return PermissionGrantRecord{}, err
	}
	now := microsNow()
	var out PermissionGrantRecord
	err := b.withTenantWriteTx(ctx, record.TenantID, func(tx storage.Tx) error {
		var err error
		out, err = scanPermissionGrantSQLite(tx.QueryRow(ctx,
			`INSERT INTO permission_grants
			    (tenant_id, grant_id, subject_type, subject_id, permission_key, scope, granted_by, created_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8)
			 RETURNING `+permissionGrantColumns,
			record.TenantID.String(), record.ID.String(), record.SubjectType,
			record.SubjectID.String(), record.PermissionKey, record.Scope,
			record.GrantedBy.String(), now))
		return err
	})
	if err != nil {
		return PermissionGrantRecord{}, identityWriteError("create permission grant", err)
	}
	return out, nil
}

func (b *sqliteBackend) listPermissionGrants(ctx context.Context, tenantID uuid.UUID, subjectType string, subjectID uuid.UUID, limit int) ([]PermissionGrantRecord, error) {
	subjectType = strings.TrimSpace(subjectType)
	if tenantID == uuid.Nil || !ValidPermissionSubject(subjectType) || subjectID == uuid.Nil {
		return nil, invalidIdentity("list permission grants", "tenant, subject type and subject id are required")
	}
	bounded := identityListLimit(limit)
	var out []PermissionGrantRecord
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		rows, err := q.Query(ctx,
			`SELECT `+permissionGrantColumns+` FROM permission_grants
			  WHERE tenant_id = ?1 AND subject_type = ?2 AND subject_id = ?3
			  ORDER BY permission_key, scope, grant_id LIMIT ?4`,
			tenantID.String(), subjectType, subjectID.String(), bounded+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		out = make([]PermissionGrantRecord, 0, 8)
		for rows.Next() {
			record, err := scanPermissionGrantSQLite(rows)
			if err != nil {
				return err
			}
			out = append(out, record)
		}
		return rows.Err()
	})
	if errors.Is(err, ErrNoTenant) {
		return []PermissionGrantRecord{}, nil
	}
	if err != nil {
		return nil, identityWriteError("list permission grants", err)
	}
	if len(out) > bounded {
		return nil, fmt.Errorf("list permission grants: more than %d direct grants (refusing to truncate authority)", bounded)
	}
	return out, nil
}

func (b *sqliteBackend) deletePermissionGrant(ctx context.Context, tenantID, grantID uuid.UUID) error {
	if tenantID == uuid.Nil || grantID == uuid.Nil {
		return invalidIdentity("delete permission grant", "tenant and grant ids are required")
	}
	return b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`DELETE FROM permission_grants WHERE tenant_id = ?1 AND grant_id = ?2`,
			tenantID.String(), grantID.String())
		if err != nil {
			return identityWriteError("delete permission grant", err)
		}
		return identityRowsResult("delete permission grant", tag.RowsAffected())
	})
}

func (b *sqliteBackend) listPermissionGroupGrantsForAccount(ctx context.Context, tenantID, accountID uuid.UUID, limit int) ([]PermissionGroupGrantRecord, error) {
	if tenantID == uuid.Nil || accountID == uuid.Nil {
		return nil, invalidIdentity("list account group grants", "tenant and account ids are required")
	}
	if limit <= 0 || limit > maxAccountGroupGrants {
		limit = maxAccountGroupGrants
	}
	var out []PermissionGroupGrantRecord
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		rows, err := q.Query(ctx,
			`SELECT g.tenant_id, g.group_id, g.permission_key, g.scope
			   FROM permission_group_members m
			   JOIN permission_group_grants g
			     ON g.tenant_id = m.tenant_id AND g.group_id = m.group_id
			  WHERE m.tenant_id = ?1 AND m.account_id = ?2
			  ORDER BY g.permission_key, g.scope, g.group_id
			  LIMIT ?3`, tenantID.String(), accountID.String(), limit+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		out = make([]PermissionGroupGrantRecord, 0, 8)
		for rows.Next() {
			var record PermissionGroupGrantRecord
			var rawTenant, rawGroup string
			if err := rows.Scan(&rawTenant, &rawGroup, &record.PermissionKey, &record.Scope); err != nil {
				return err
			}
			var err error
			if record.TenantID, err = parseSQLiteUUID(rawTenant); err != nil {
				return err
			}
			if record.GroupID, err = parseSQLiteUUID(rawGroup); err != nil {
				return err
			}
			out = append(out, record)
		}
		return rows.Err()
	})
	if errors.Is(err, ErrNoTenant) {
		return []PermissionGroupGrantRecord{}, nil
	}
	if err != nil {
		return nil, identityWriteError("list account group grants", err)
	}
	if len(out) > limit {
		return nil, fmt.Errorf("list account group grants: more than %d grants (refusing to truncate authority)", limit)
	}
	return out, nil
}

func (b *sqliteBackend) listPermissionGroupsForAccount(ctx context.Context, tenantID, accountID uuid.UUID, limit int) ([]PermissionGroupRecord, error) {
	if tenantID == uuid.Nil || accountID == uuid.Nil {
		return nil, invalidIdentity("list account groups", "tenant and account ids are required")
	}
	var out []PermissionGroupRecord
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		rows, err := q.Query(ctx,
			`SELECT g.tenant_id, g.group_id, g.name, g.builtin, g.created_at, g.updated_at
			   FROM permission_group_members m
			   JOIN permission_groups g
			     ON g.tenant_id = m.tenant_id AND g.group_id = m.group_id
			  WHERE m.tenant_id = ?1 AND m.account_id = ?2
			  ORDER BY lower(g.name), g.group_id LIMIT ?3`,
			tenantID.String(), accountID.String(), identityListLimit(limit))
		if err != nil {
			return err
		}
		defer rows.Close()
		out = make([]PermissionGroupRecord, 0, 8)
		for rows.Next() {
			record, err := scanPermissionGroupSQLite(rows)
			if err != nil {
				return err
			}
			out = append(out, record)
		}
		return rows.Err()
	})
	return identityReadList(out, err, "list account groups")
}

func (b *sqliteBackend) permissionGroupMembership(ctx context.Context, tenantID, groupID, accountID uuid.UUID) (bool, error) {
	if tenantID == uuid.Nil || groupID == uuid.Nil || accountID == uuid.Nil {
		return false, invalidIdentity("permission group membership", "tenant, group and account ids are required")
	}
	var member int64
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT EXISTS (
			   SELECT 1 FROM permission_group_members
			    WHERE tenant_id = ?1 AND group_id = ?2 AND account_id = ?3)`,
			tenantID.String(), groupID.String(), accountID.String()).Scan(&member)
	})
	if err != nil {
		return false, identityReadError("permission group membership", err)
	}
	if member != 0 {
		return true, nil
	}
	if _, err := b.getPermissionGroup(ctx, tenantID, groupID); err != nil {
		return false, err
	}
	return false, nil
}

func (b *sqliteBackend) permissionGroupHasEnabledMember(ctx context.Context, tenantID, groupID uuid.UUID) (bool, error) {
	if tenantID == uuid.Nil || groupID == uuid.Nil {
		return false, invalidIdentity("group enabled member", "tenant and group ids are required")
	}
	var enabled int64
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT EXISTS (
			   SELECT 1
			     FROM permission_groups g
			     JOIN permission_group_members m
			       ON m.tenant_id = g.tenant_id AND m.group_id = g.group_id
			     JOIN accounts a
			       ON a.tenant_id = m.tenant_id AND a.account_id = m.account_id
			    WHERE g.tenant_id = ?1 AND g.group_id = ?2
			      AND a.disabled_at IS NULL)`,
			tenantID.String(), groupID.String()).Scan(&enabled)
	})
	if err != nil {
		return false, identityReadError("group enabled member", err)
	}
	return enabled != 0, nil
}

func (b *sqliteBackend) upsertBuiltinPermissionGroup(ctx context.Context, tenantID, groupID uuid.UUID, name string) (PermissionGroupRecord, error) {
	name = strings.TrimSpace(name)
	if tenantID == uuid.Nil || groupID == uuid.Nil || name == "" {
		return PermissionGroupRecord{}, invalidIdentity("upsert builtin group", "tenant, group and name are required")
	}
	now := microsNow()
	var out PermissionGroupRecord
	err := b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		var err error
		out, err = scanPermissionGroupSQLite(tx.QueryRow(ctx,
			`INSERT INTO permission_groups (tenant_id, group_id, name, builtin, created_at, updated_at)
			 VALUES (?1, ?2, ?3, 1, ?4, ?4)
			 ON CONFLICT (tenant_id, group_id)
			 DO UPDATE SET name = excluded.name, builtin = 1, updated_at = excluded.updated_at
			 RETURNING `+permissionGroupColumns,
			tenantID.String(), groupID.String(), name, now))
		return err
	})
	if err != nil {
		return PermissionGroupRecord{}, identityWriteError("upsert builtin group", err)
	}
	return out, nil
}

func (b *sqliteBackend) replacePermissionGroupGrants(ctx context.Context, tenantID, groupID uuid.UUID, grants []PermissionGroupGrantRecord) error {
	if tenantID == uuid.Nil || groupID == uuid.Nil {
		return invalidIdentity("replace group grants", "tenant and group ids are required")
	}
	for _, grant := range grants {
		if err := validatePermissionGrantFields(strings.TrimSpace(grant.PermissionKey), grant.Scope); err != nil {
			return err
		}
	}
	err := b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		if _, err := tx.Exec(ctx,
			`DELETE FROM permission_group_grants WHERE tenant_id = ?1 AND group_id = ?2`,
			tenantID.String(), groupID.String()); err != nil {
			return err
		}
		for _, grant := range grants {
			if _, err := tx.Exec(ctx,
				`INSERT INTO permission_group_grants (tenant_id, group_id, permission_key, scope)
				 VALUES (?1, ?2, ?3, ?4)`,
				tenantID.String(), groupID.String(), strings.TrimSpace(grant.PermissionKey), grant.Scope); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return identityWriteError("replace group grants", err)
	}
	return nil
}

// --- resource relations ---------------------------------------------------

func scanResourceRelationSQLite(row storage.Row) (ResourceRelation, error) {
	var (
		relation  ResourceRelation
		rawTenant string
		rawOwner  string
		createdAt int64
	)
	if err := row.Scan(&rawTenant, &relation.ResourceType, &relation.ResourceID,
		&relation.Relation, &relation.SubjectType, &relation.SubjectID,
		&rawOwner, &createdAt); err != nil {
		return ResourceRelation{}, err
	}
	var err error
	if relation.TenantID, err = parseSQLiteUUID(rawTenant); err != nil {
		return ResourceRelation{}, err
	}
	if relation.CreatedBy, err = parseSQLiteUUID(rawOwner); err != nil {
		return ResourceRelation{}, err
	}
	relation.CreatedAt = microTime(createdAt)
	return relation, nil
}

const resourceRelationColumns = `tenant_id, resource_type, resource_id, relation,
	subject_type, subject_id, created_by, created_at`

func (b *sqliteBackend) putResourceRelation(ctx context.Context, relation ResourceRelation) (bool, error) {
	relation.ResourceType = strings.TrimSpace(relation.ResourceType)
	relation.ResourceID = strings.TrimSpace(relation.ResourceID)
	relation.Relation = strings.TrimSpace(relation.Relation)
	relation.SubjectType = strings.TrimSpace(relation.SubjectType)
	relation.SubjectID = strings.TrimSpace(relation.SubjectID)
	if err := validateResourceRelation(relation); err != nil {
		return false, err
	}
	var created bool
	err := b.withTenantWrite(ctx, relation.TenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`INSERT INTO resource_relations
			    (tenant_id, resource_type, resource_id, relation, subject_type, subject_id, created_by, created_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8)
			 ON CONFLICT (tenant_id, resource_type, resource_id, relation, subject_type, subject_id)
			 DO NOTHING`,
			relation.TenantID.String(), relation.ResourceType, relation.ResourceID,
			relation.Relation, relation.SubjectType, relation.SubjectID,
			relation.CreatedBy.String(), microsNow())
		if err != nil {
			return identityWriteError("put resource relation", err)
		}
		created = tag.RowsAffected() == 1
		return nil
	})
	return created, err
}

func (b *sqliteBackend) deleteResourceRelation(ctx context.Context, tenantID uuid.UUID, resourceType, resourceID, relation, subjectType, subjectID string) error {
	candidate := ResourceRelation{
		TenantID: tenantID, ResourceType: strings.TrimSpace(resourceType),
		ResourceID: strings.TrimSpace(resourceID), Relation: strings.TrimSpace(relation),
		SubjectType: strings.TrimSpace(subjectType), SubjectID: strings.TrimSpace(subjectID),
	}
	if err := validateResourceRelationTuple(candidate); err != nil {
		return err
	}
	return b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		tag, err := db.Exec(ctx,
			`DELETE FROM resource_relations
			  WHERE tenant_id = ?1 AND resource_type = ?2 AND resource_id = ?3
			    AND relation = ?4 AND subject_type = ?5 AND subject_id = ?6`,
			candidate.TenantID.String(), candidate.ResourceType, candidate.ResourceID,
			candidate.Relation, candidate.SubjectType, candidate.SubjectID)
		if err != nil {
			return identityWriteError("delete resource relation", err)
		}
		return identityRowsResult("delete resource relation", tag.RowsAffected())
	})
}

func (b *sqliteBackend) deleteResourceRelationGuarded(ctx context.Context, relation ResourceRelation, ancestorIDs []string, keep func(RelationGuardReader, []ResourceRelation) (bool, error)) error {
	relation.ResourceType = strings.TrimSpace(relation.ResourceType)
	relation.ResourceID = strings.TrimSpace(relation.ResourceID)
	relation.Relation = strings.TrimSpace(relation.Relation)
	relation.SubjectType = strings.TrimSpace(relation.SubjectType)
	relation.SubjectID = strings.TrimSpace(relation.SubjectID)
	if err := validateResourceRelation(relation); err != nil {
		return err
	}
	if keep == nil {
		return fmt.Errorf("store: guarded relation delete needs a keeper")
	}
	ids := normalizedIDs(append([]string{relation.ResourceID}, ancestorIDs...))
	return b.withTenantWriteTx(ctx, relation.TenantID, func(tx storage.Tx) error {
		tag, err := tx.Exec(ctx,
			`DELETE FROM resource_relations
			  WHERE tenant_id = ?1 AND resource_type = ?2 AND resource_id = ?3
			    AND relation = ?4 AND subject_type = ?5 AND subject_id = ?6`,
			relation.TenantID.String(), relation.ResourceType, relation.ResourceID,
			relation.Relation, relation.SubjectType, relation.SubjectID)
		if err != nil {
			return identityWriteError("delete guarded relation", err)
		}
		if err := identityRowsResult("delete guarded relation", tag.RowsAffected()); err != nil {
			return err
		}
		args := []any{relation.TenantID.String(), relation.ResourceType}
		placeholders := make([]string, 0, len(ids))
		for _, id := range ids {
			args = append(args, id)
			placeholders = append(placeholders, fmt.Sprintf("?%d", len(args)))
		}
		args = append(args, maxBatchRelationRows+1)
		rows, err := tx.Query(ctx,
			`SELECT `+resourceRelationColumns+` FROM resource_relations
			  WHERE tenant_id = ?1 AND resource_type = ?2 AND resource_id IN (`+strings.Join(placeholders, ",")+`)
			  ORDER BY resource_id, relation, subject_type, subject_id
			  LIMIT ?`+fmt.Sprint(len(args)), args...)
		if err != nil {
			return identityWriteError("read guarded relation set", err)
		}
		defer rows.Close()
		remaining := make([]ResourceRelation, 0, 8)
		for rows.Next() {
			row, scanErr := scanResourceRelationSQLite(rows)
			if scanErr != nil {
				return identityWriteError("scan guarded relation set", scanErr)
			}
			remaining = append(remaining, row)
			if len(remaining) > maxBatchRelationRows {
				return fmt.Errorf("store: guarded relation set fan-in exceeds bound")
			}
		}
		if err := rows.Err(); err != nil {
			return identityWriteError("read guarded relation set", err)
		}
		ok, err := keep(sqliteRelationGuardReader{tx: tx}, remaining)
		if err != nil {
			return err
		}
		if !ok {
			return ErrRelationGuardRejected
		}
		return nil
	})
}

// sqliteRelationGuardReader reads identity state through the guarded-delete
// transaction.
type sqliteRelationGuardReader struct {
	tx storage.Tx
}

func (r sqliteRelationGuardReader) Account(ctx context.Context, tenantID, accountID uuid.UUID) (AccountRecord, bool, error) {
	record, err := scanAccountSQLite(r.tx.QueryRow(ctx,
		`SELECT `+accountColumns+` FROM accounts WHERE tenant_id = ?1 AND account_id = ?2`,
		tenantID.String(), accountID.String()))
	if errors.Is(err, sql.ErrNoRows) {
		return AccountRecord{}, false, nil
	}
	if err != nil {
		return AccountRecord{}, false, identityReadError("guard account", err)
	}
	return record, true, nil
}

func (r sqliteRelationGuardReader) GroupHasEnabledMember(ctx context.Context, tenantID, groupID uuid.UUID) (bool, error) {
	var enabled int64
	if err := r.tx.QueryRow(ctx,
		`SELECT EXISTS (
		   SELECT 1
		     FROM permission_groups g
		     JOIN permission_group_members m
		       ON m.tenant_id = g.tenant_id AND m.group_id = g.group_id
		     JOIN accounts a
		       ON a.tenant_id = m.tenant_id AND a.account_id = m.account_id
		    WHERE g.tenant_id = ?1 AND g.group_id = ?2
		      AND a.disabled_at IS NULL)`,
		tenantID.String(), groupID.String()).Scan(&enabled); err != nil {
		return false, identityReadError("guard group", err)
	}
	return enabled != 0, nil
}

func (r sqliteRelationGuardReader) TeamBotHasRoster(ctx context.Context, tenantID uuid.UUID, teamBotID string) (bool, error) {
	var roster string
	err := r.tx.QueryRow(ctx,
		`SELECT roster FROM team_bots WHERE tenant_id = ?1 AND team_bot_id = ?2`,
		tenantID.String(), teamBotID).Scan(&roster)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, identityReadError("guard team bot", err)
	}
	var entries []json.RawMessage
	if err := json.Unmarshal([]byte(roster), &entries); err != nil {
		return false, nil
	}
	return len(entries) > 0, nil
}

func (b *sqliteBackend) putResourceRelationIfOrphan(ctx context.Context, relation ResourceRelation, ancestorIDs []string) (bool, error) {
	relation.ResourceType = strings.TrimSpace(relation.ResourceType)
	relation.ResourceID = strings.TrimSpace(relation.ResourceID)
	relation.Relation = strings.TrimSpace(relation.Relation)
	relation.SubjectType = strings.TrimSpace(relation.SubjectType)
	relation.SubjectID = strings.TrimSpace(relation.SubjectID)
	if err := validateResourceRelation(relation); err != nil {
		return false, err
	}
	ids := normalizedIDs(append([]string{relation.ResourceID}, ancestorIDs...))
	prefix := relation.ResourceID + "/"
	var created bool
	err := b.withTenantWriteTx(ctx, relation.TenantID, func(tx storage.Tx) error {
		args := []any{relation.TenantID.String(), relation.ResourceType, prefix}
		placeholders := make([]string, 0, len(ids))
		for _, id := range ids {
			args = append(args, id)
			placeholders = append(placeholders, fmt.Sprintf("?%d", len(args)))
		}
		var exists int64
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS (
			   SELECT 1 FROM resource_relations
			    WHERE tenant_id = ?1 AND resource_type = ?2
			      AND (substr(resource_id, 1, length(?3)) = ?3
			           OR resource_id IN (`+strings.Join(placeholders, ",")+`)))`,
			args...).Scan(&exists); err != nil {
			return identityWriteError("check orphan relation", err)
		}
		if exists != 0 {
			return nil
		}
		tag, err := tx.Exec(ctx,
			`INSERT INTO resource_relations
			    (tenant_id, resource_type, resource_id, relation, subject_type, subject_id, created_by, created_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8)
			 ON CONFLICT (tenant_id, resource_type, resource_id, relation, subject_type, subject_id)
			 DO NOTHING`,
			relation.TenantID.String(), relation.ResourceType, relation.ResourceID,
			relation.Relation, relation.SubjectType, relation.SubjectID,
			relation.CreatedBy.String(), microsNow())
		if err != nil {
			return identityWriteError("adopt orphan resource", err)
		}
		created = tag.RowsAffected() == 1
		return nil
	})
	if err != nil {
		return false, err
	}
	return created, nil
}

func (b *sqliteBackend) hasResourceRelation(ctx context.Context, tenantID uuid.UUID, resourceType, resourceID, relation, subjectType, subjectID string) (bool, error) {
	candidate := ResourceRelation{
		TenantID: tenantID, ResourceType: strings.TrimSpace(resourceType),
		ResourceID: strings.TrimSpace(resourceID), Relation: strings.TrimSpace(relation),
		SubjectType: strings.TrimSpace(subjectType), SubjectID: strings.TrimSpace(subjectID),
	}
	if err := validateResourceRelationTuple(candidate); err != nil {
		return false, err
	}
	var exists int64
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT EXISTS (
			   SELECT 1 FROM resource_relations
			    WHERE tenant_id = ?1 AND resource_type = ?2 AND resource_id = ?3
			      AND relation = ?4 AND subject_type = ?5 AND subject_id = ?6)`,
			candidate.TenantID.String(), candidate.ResourceType, candidate.ResourceID,
			candidate.Relation, candidate.SubjectType, candidate.SubjectID).Scan(&exists)
	})
	if errors.Is(err, ErrNoTenant) {
		return false, nil
	}
	if err != nil {
		return false, identityWriteError("has resource relation", err)
	}
	return exists != 0, nil
}

func (b *sqliteBackend) listResourceRelations(ctx context.Context, tenantID uuid.UUID, resourceType, resourceID string, limit int) ([]ResourceRelation, error) {
	resourceType = strings.TrimSpace(resourceType)
	resourceID = strings.TrimSpace(resourceID)
	if tenantID == uuid.Nil || resourceType == "" || resourceID == "" {
		return nil, invalidIdentity("list resource relations", "tenant, resource type and resource id are required")
	}
	var out []ResourceRelation
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		rows, err := q.Query(ctx,
			`SELECT `+resourceRelationColumns+` FROM resource_relations
			  WHERE tenant_id = ?1 AND resource_type = ?2 AND resource_id = ?3
			  ORDER BY relation, subject_type, subject_id LIMIT ?4`,
			tenantID.String(), resourceType, resourceID, identityListLimit(limit))
		if err != nil {
			return err
		}
		defer rows.Close()
		out = make([]ResourceRelation, 0, 8)
		for rows.Next() {
			relation, err := scanResourceRelationSQLite(rows)
			if err != nil {
				return err
			}
			out = append(out, relation)
		}
		return rows.Err()
	})
	return identityReadList(out, err, "list resource relations")
}

func (b *sqliteBackend) listResourceRelationsForSubject(ctx context.Context, tenantID uuid.UUID, subjectType, subjectID, resourceType string, limit int) ([]ResourceRelation, error) {
	subjectType = strings.TrimSpace(subjectType)
	subjectID = strings.TrimSpace(subjectID)
	resourceType = strings.TrimSpace(resourceType)
	if tenantID == uuid.Nil || !ValidRelationSubject(subjectType) || subjectID == "" {
		return nil, invalidIdentity("list subject relations", "tenant, subject type and subject id are required")
	}
	var out []ResourceRelation
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		query := `SELECT ` + resourceRelationColumns + ` FROM resource_relations
		           WHERE tenant_id = ?1 AND subject_type = ?2 AND subject_id = ?3`
		args := []any{tenantID.String(), subjectType, subjectID}
		if resourceType != "" {
			args = append(args, resourceType)
			query += fmt.Sprintf(" AND resource_type = ?%d", len(args))
		}
		args = append(args, identityListLimit(limit))
		query += fmt.Sprintf(" ORDER BY resource_type, resource_id, relation LIMIT ?%d", len(args))
		rows, err := q.Query(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		out = make([]ResourceRelation, 0, 8)
		for rows.Next() {
			relation, err := scanResourceRelationSQLite(rows)
			if err != nil {
				return err
			}
			out = append(out, relation)
		}
		return rows.Err()
	})
	return identityReadList(out, err, "list subject relations")
}

func (b *sqliteBackend) resourceOwnerAccounts(ctx context.Context, tenantID uuid.UUID, resourceType string, resourceIDs []string) (map[string]uuid.UUID, error) {
	resourceType = strings.TrimSpace(resourceType)
	ids := normalizedIDs(resourceIDs)
	if tenantID == uuid.Nil || resourceType == "" {
		return nil, invalidIdentity("resource owners", "tenant and resource type are required")
	}
	out := make(map[string]uuid.UUID, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		args := []any{tenantID.String(), resourceType, RelationOwner, RelationSubjectAccount}
		placeholders := make([]string, 0, len(ids))
		for _, id := range ids {
			args = append(args, id)
			placeholders = append(placeholders, fmt.Sprintf("?%d", len(args)))
		}
		rows, err := q.Query(ctx,
			`SELECT resource_id, subject_id
			   FROM resource_relations
			  WHERE tenant_id = ?1 AND resource_type = ?2
			    AND relation = ?3 AND subject_type = ?4
			    AND resource_id IN (`+strings.Join(placeholders, ",")+`)`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var resourceID, subjectID string
			if err := rows.Scan(&resourceID, &subjectID); err != nil {
				return err
			}
			accountID, err := parseSQLiteUUID(subjectID)
			if err != nil {
				return err
			}
			out[resourceID] = accountID
		}
		return rows.Err()
	})
	return identityReadMap(out, err, "resource owners")
}

func (b *sqliteBackend) resourceRelationCounts(ctx context.Context, tenantID uuid.UUID, resourceType string, resourceIDs []string, relations []string) (map[string]int, error) {
	resourceType = strings.TrimSpace(resourceType)
	ids := normalizedIDs(resourceIDs)
	if tenantID == uuid.Nil || resourceType == "" {
		return nil, invalidIdentity("resource relation counts", "tenant and resource type are required")
	}
	out := make(map[string]int, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	relationSet := make([]string, 0, len(relations))
	for _, relation := range relations {
		relation = strings.TrimSpace(relation)
		if !ValidRelation(relation) {
			return nil, invalidIdentity("resource relation counts", "unknown relation %q", relation)
		}
		relationSet = append(relationSet, relation)
	}
	if len(relationSet) == 0 {
		relationSet = []string{RelationViewer, RelationEditor}
	}
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		args := []any{tenantID.String(), resourceType}
		relationPlaceholders := make([]string, 0, len(relationSet))
		for _, relation := range relationSet {
			args = append(args, relation)
			relationPlaceholders = append(relationPlaceholders, fmt.Sprintf("?%d", len(args)))
		}
		resourcePlaceholders := make([]string, 0, len(ids))
		for _, id := range ids {
			args = append(args, id)
			resourcePlaceholders = append(resourcePlaceholders, fmt.Sprintf("?%d", len(args)))
		}
		rows, err := q.Query(ctx,
			`SELECT resource_id, count(*)
			   FROM resource_relations
			  WHERE tenant_id = ?1 AND resource_type = ?2
			    AND relation IN (`+strings.Join(relationPlaceholders, ",")+`)
			    AND resource_id IN (`+strings.Join(resourcePlaceholders, ",")+`)
			  GROUP BY resource_id`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var resourceID string
			var count int
			if err := rows.Scan(&resourceID, &count); err != nil {
				return err
			}
			out[resourceID] = count
		}
		return rows.Err()
	})
	return identityReadMap(out, err, "resource relation counts")
}

func (b *sqliteBackend) listResourceRelationsForResources(ctx context.Context, tenantID uuid.UUID, resourceType string, ids []string, limit int) (map[string][]ResourceRelation, error) {
	resourceType = strings.TrimSpace(resourceType)
	if tenantID == uuid.Nil || resourceType == "" {
		return nil, invalidIdentity("list batch relations", "tenant and resource type are required")
	}
	out := make(map[string][]ResourceRelation, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	if limit <= 0 || limit > maxBatchRelationRows {
		limit = maxBatchRelationRows
	}
	normalized := normalizedIDs(ids)
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		args := []any{tenantID.String(), resourceType}
		placeholders := make([]string, 0, len(normalized))
		for _, id := range normalized {
			args = append(args, id)
			placeholders = append(placeholders, fmt.Sprintf("?%d", len(args)))
		}
		args = append(args, limit+1)
		rows, err := q.Query(ctx,
			`SELECT `+resourceRelationColumns+` FROM resource_relations
			  WHERE tenant_id = ?1 AND resource_type = ?2 AND resource_id IN (`+strings.Join(placeholders, ",")+`)
			  ORDER BY resource_id, relation, subject_type, subject_id
			  LIMIT ?`+fmt.Sprint(len(args)), args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		count := 0
		for rows.Next() {
			relation, err := scanResourceRelationSQLite(rows)
			if err != nil {
				return err
			}
			count++
			if count > limit {
				return fmt.Errorf("list batch relations: relation fan-in exceeds %d", limit)
			}
			out[relation.ResourceID] = append(out[relation.ResourceID], relation)
		}
		return rows.Err()
	})
	return identityReadMap(out, err, "list batch relations")
}

// --- auth audit and bootstrap facts ---------------------------------------

func scanAuthEventSQLite(row storage.Row) (AuthEvent, error) {
	var (
		event     AuthEvent
		rawTenant string
		account   sql.NullString
		actor     sql.NullString
		raw       []byte
		createdAt int64
	)
	if err := row.Scan(&rawTenant, &event.EventID, &account, &actor,
		&event.Kind, &event.Result, &raw, &createdAt); err != nil {
		return AuthEvent{}, err
	}
	var err error
	if event.TenantID, err = parseSQLiteUUID(rawTenant); err != nil {
		return AuthEvent{}, err
	}
	if account.Valid && account.String != "" {
		parsed, err := parseSQLiteUUID(account.String)
		if err != nil {
			return AuthEvent{}, err
		}
		event.AccountID = &parsed
	}
	if actor.Valid && actor.String != "" {
		parsed, err := parseSQLiteUUID(actor.String)
		if err != nil {
			return AuthEvent{}, err
		}
		event.ActorAccountID = &parsed
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &event.Detail); err != nil {
			return AuthEvent{}, err
		}
	}
	if event.Detail == nil {
		event.Detail = map[string]any{}
	}
	event.CreatedAt = microTime(createdAt)
	return event, nil
}

func (b *sqliteBackend) recordAuthEvent(ctx context.Context, event AuthEvent) (int64, error) {
	if event.TenantID == uuid.Nil {
		return 0, invalidIdentity("record auth event", "tenant id is required")
	}
	event.Kind = strings.TrimSpace(event.Kind)
	if event.Kind == "" {
		return 0, invalidIdentity("record auth event", "kind is required")
	}
	if event.Result == "" {
		event.Result = AuthResultOK
	}
	detail := event.Detail
	if detail == nil {
		detail = map[string]any{}
	}
	raw, err := json.Marshal(detail)
	if err != nil {
		return 0, invalidIdentity("record auth event", "detail is not JSON: %v", err)
	}
	var id int64
	err = b.withTenantWrite(ctx, event.TenantID, func(db *sqliteadapter.Tx) error {
		var accountID, actorID any
		if event.AccountID != nil {
			accountID = event.AccountID.String()
		}
		if event.ActorAccountID != nil {
			actorID = event.ActorAccountID.String()
		}
		return db.QueryRow(ctx,
			`INSERT INTO auth_events
			    (tenant_id, account_id, actor_account_id, kind, result, detail, created_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)
			 RETURNING event_id`,
			event.TenantID.String(), accountID, actorID, event.Kind, event.Result,
			string(raw), microsNow()).Scan(&id)
	})
	if err != nil {
		return 0, identityWriteError("record auth event", err)
	}
	return id, nil
}

func (b *sqliteBackend) listAuthEvents(ctx context.Context, tenantID uuid.UUID, filter AuthEventFilter, limit int) ([]AuthEvent, error) {
	if tenantID == uuid.Nil {
		return nil, invalidIdentity("list auth events", "tenant id is required")
	}
	var out []AuthEvent
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		query := `SELECT tenant_id, event_id, account_id, actor_account_id, kind, result, detail, created_at
		           FROM auth_events WHERE tenant_id = ?1`
		args := []any{tenantID.String()}
		if filter.AccountID != uuid.Nil {
			args = append(args, filter.AccountID.String())
			query += fmt.Sprintf(" AND account_id = ?%d", len(args))
		}
		if kind := strings.TrimSpace(filter.Kind); kind != "" {
			args = append(args, kind)
			query += fmt.Sprintf(" AND kind = ?%d", len(args))
		}
		if !filter.Since.IsZero() {
			args = append(args, filter.Since.UTC().UnixMicro())
			query += fmt.Sprintf(" AND created_at >= ?%d", len(args))
		}
		args = append(args, identityListLimit(limit))
		query += fmt.Sprintf(" ORDER BY event_id DESC LIMIT ?%d", len(args))
		rows, err := q.Query(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		out = make([]AuthEvent, 0, 16)
		for rows.Next() {
			event, err := scanAuthEventSQLite(rows)
			if err != nil {
				return err
			}
			out = append(out, event)
		}
		return rows.Err()
	})
	return identityReadList(out, err, "list auth events")
}

// hasSuperAdminAnyTenant preserves PostgreSQL's deployment-wide predicate.
func (b *sqliteBackend) hasSuperAdminAnyTenant(ctx context.Context) (bool, error) {
	tenants, err := b.initializedTenantIDs(ctx)
	if err != nil {
		return false, err
	}
	for _, tenantID := range tenants {
		var exists int64
		err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
			return q.QueryRow(ctx,
				`SELECT EXISTS (SELECT 1 FROM accounts
				                 WHERE is_super_admin = 1 AND disabled_at IS NULL
				                   AND password_hash IS NOT NULL)`).Scan(&exists)
		})
		if err != nil {
			return false, err
		}
		if exists != 0 {
			return true, nil
		}
	}
	return false, nil
}

func (b *sqliteBackend) hasSuperAdmin(ctx context.Context) (bool, error) {
	exists, err := b.hasSuperAdminAnyTenant(ctx)
	if err != nil {
		return false, identityWriteError("has super admin", err)
	}
	return exists, nil
}

func (b *sqliteBackend) tenantHasSuperAdmin(ctx context.Context, q TenantQuerier, tenantID uuid.UUID) (bool, error) {
	var exists int64
	err := q.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM accounts
		                 WHERE tenant_id = ?1 AND is_super_admin = 1
		                   AND disabled_at IS NULL AND password_hash IS NOT NULL)`,
		tenantID.String()).Scan(&exists)
	if err != nil {
		return false, err
	}
	return exists != 0, nil
}

func (b *sqliteBackend) accountMustChangePassword(ctx context.Context, tenantID, accountID uuid.UUID) (bool, error) {
	if tenantID == uuid.Nil || accountID == uuid.Nil {
		return false, invalidIdentity("account must change password", "tenant and account ids are required")
	}
	var must int64
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT EXISTS (
			    SELECT 1 FROM auth_events b
			     WHERE b.tenant_id = ?1 AND b.account_id = ?2
			       AND b.kind = ?3
			       AND NOT EXISTS (
			           SELECT 1 FROM auth_events c
			            WHERE c.tenant_id = b.tenant_id AND c.account_id = b.account_id
			              AND c.kind = ?4 AND c.result = ?5 AND c.event_id > b.event_id
			       )
			 )`,
			tenantID.String(), accountID.String(), AuthEventPasswordReset,
			AuthEventPasswordChange, AuthResultOK).Scan(&must)
	})
	if errors.Is(err, ErrNoTenant) {
		return false, nil
	}
	if err != nil {
		return false, identityWriteError("account must change password", err)
	}
	return must != 0, nil
}

func (b *sqliteBackend) createBootstrapToken(ctx context.Context, tenantID uuid.UUID, tokenHash []byte,
	expiresAt time.Time, actor string) (int64, error) {
	if tenantID == uuid.Nil {
		return 0, invalidIdentity("create bootstrap token", "tenant id is required")
	}
	if len(tokenHash) != 32 {
		return 0, invalidIdentity("create bootstrap token", "token hash must be 32 bytes")
	}
	if !expiresAt.After(time.Now().UTC()) {
		return 0, invalidIdentity("create bootstrap token", "expiry must be in the future")
	}
	detail, err := json.Marshal(scaffoldTokenDetail{
		TokenHash: hex.EncodeToString(tokenHash),
		ExpiresAt: expiresAt.UTC().Format(time.RFC3339Nano),
		Actor:     strings.TrimSpace(actor),
	})
	if err != nil {
		return 0, err
	}
	var id int64
	err = b.withTenantWrite(ctx, tenantID, func(db *sqliteadapter.Tx) error {
		return db.QueryRow(ctx,
			`INSERT INTO auth_events (tenant_id, kind, result, detail, created_at)
			 VALUES (?1, ?2, ?3, ?4, ?5) RETURNING event_id`,
			tenantID.String(), AuthEventBootstrapToken, AuthResultOK,
			string(detail), microsNow()).Scan(&id)
	})
	if err != nil {
		return 0, identityWriteError("create bootstrap token", err)
	}
	return id, nil
}

func (b *sqliteBackend) ensureBootstrapToken(ctx context.Context, tenantID uuid.UUID, tokenHash []byte,
	expiresAt time.Time, actor string) (bool, error) {
	if tenantID == uuid.Nil || len(tokenHash) != 32 {
		return false, invalidIdentity("ensure bootstrap token", "tenant and a 32-byte token hash are required")
	}
	var exists int64
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT EXISTS (
			    SELECT 1 FROM auth_events
			     WHERE tenant_id = ?1 AND kind = ?2
			       AND json_extract(detail, '$.token_hash') = ?3
			 )`, tenantID.String(), AuthEventBootstrapToken,
			hex.EncodeToString(tokenHash)).Scan(&exists)
	})
	if err != nil {
		return false, identityWriteError("ensure bootstrap token", err)
	}
	if exists != 0 {
		return false, nil
	}
	if _, err := b.createBootstrapToken(ctx, tenantID, tokenHash, expiresAt, actor); err != nil {
		return false, err
	}
	return true, nil
}

func (b *sqliteBackend) ensureLiveBootstrapToken(ctx context.Context, tenantID uuid.UUID, tokenHash []byte,
	now time.Time, ttl time.Duration) (bool, error) {
	if tenantID == uuid.Nil || len(tokenHash) != 32 {
		return false, invalidIdentity("ensure live bootstrap token", "tenant and a 32-byte token hash are required")
	}
	if ttl <= 0 {
		ttl = BootstrapEnvTokenTTL
	}
	state, err := b.bootstrapTokenState(ctx, tenantID, tokenHash, now)
	if err != nil {
		return false, err
	}
	if state == BootstrapTokenValid {
		return false, nil
	}
	if _, err := b.createBootstrapToken(ctx, tenantID, tokenHash, now.Add(ttl), "environment"); err != nil {
		return false, err
	}
	return true, nil
}

// bootstrapTokenRows returns the recent token events and whether each was
// redeemed. It mirrors the two JSON predicates PostgreSQL reads.
//
// unredeemedOnly is the LiveBootstrapToken query: PostgreSQL applies its
// NOT EXISTS(used) predicate before ORDER BY/LIMIT 20, so a live token older
// than twenty redeemed ones is still found. BootstrapTokenState deliberately
// keeps the unfiltered 20-row window: it must still distinguish used from
// unknown for a replayed token.
func (b *sqliteBackend) bootstrapTokenRows(ctx context.Context, tenantID uuid.UUID, unredeemedOnly bool) ([]bootstrapTokenRow, error) {
	var out []bootstrapTokenRow
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		query := `SELECT t.event_id, t.detail,
			        EXISTS (
			            SELECT 1 FROM auth_events u
			             WHERE u.tenant_id = t.tenant_id AND u.kind = ?2
			               AND CAST(json_extract(u.detail, '$.token_event_id') AS INTEGER) = t.event_id
			        )
			   FROM auth_events t
			  WHERE t.tenant_id = ?1 AND t.kind = ?3`
		if unredeemedOnly {
			query += ` AND NOT EXISTS (
			            SELECT 1 FROM auth_events u
			             WHERE u.tenant_id = t.tenant_id AND u.kind = ?2
			               AND CAST(json_extract(u.detail, '$.token_event_id') AS INTEGER) = t.event_id
			        )`
		}
		query += ` ORDER BY t.event_id DESC LIMIT 20`
		rows, err := q.Query(ctx, query,
			tenantID.String(), AuthEventBootstrapUsed, AuthEventBootstrapToken)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var row bootstrapTokenRow
			var raw []byte
			if err := rows.Scan(&row.eventID, &raw, &row.used); err != nil {
				return err
			}
			row.detail = raw
			out = append(out, row)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, identityWriteError("bootstrap token state", err)
	}
	return out, nil
}

type bootstrapTokenRow struct {
	eventID int64
	detail  []byte
	used    int64
}

func (b *sqliteBackend) liveBootstrapToken(ctx context.Context, tenantID uuid.UUID, now time.Time) (bool, error) {
	if tenantID == uuid.Nil {
		return false, invalidIdentity("live bootstrap token", "tenant id is required")
	}
	rows, err := b.bootstrapTokenRows(ctx, tenantID, true)
	if errors.Is(err, ErrNoTenant) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, row := range rows {
		var detail scaffoldTokenDetail
		if err := json.Unmarshal(row.detail, &detail); err != nil {
			continue
		}
		expires, err := time.Parse(time.RFC3339Nano, detail.ExpiresAt)
		if err != nil || !now.Before(expires) {
			continue
		}
		return true, nil
	}
	return false, nil
}

func (b *sqliteBackend) bootstrapTokenState(ctx context.Context, tenantID uuid.UUID, tokenHash []byte, now time.Time) (BootstrapTokenState, error) {
	if tenantID == uuid.Nil || len(tokenHash) != 32 {
		return "", invalidIdentity("bootstrap token state", "tenant and a 32-byte token hash are required")
	}
	rows, err := b.bootstrapTokenRows(ctx, tenantID, false)
	if errors.Is(err, ErrNoTenant) {
		return BootstrapTokenUnknown, nil
	}
	if err != nil {
		return "", err
	}
	want := []byte(hex.EncodeToString(tokenHash))
	for _, row := range rows {
		var detail scaffoldTokenDetail
		if err := json.Unmarshal(row.detail, &detail); err != nil {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(detail.TokenHash), want) != 1 {
			continue
		}
		if row.used != 0 {
			return BootstrapTokenUsed, nil
		}
		expires, err := time.Parse(time.RFC3339Nano, detail.ExpiresAt)
		if err != nil || !now.Before(expires) {
			return BootstrapTokenExpired, nil
		}
		return BootstrapTokenValid, nil
	}
	return BootstrapTokenUnknown, nil
}

// findBootstrapTokenSQLite returns the matching token event inside the
// bootstrap transaction. BEGIN IMMEDIATE already holds the tenant writer lock,
// so the PostgreSQL row lock is not needed.
func findBootstrapTokenSQLite(ctx context.Context, tx storage.Tx, tenantID uuid.UUID, hash []byte) (int64, time.Time, error) {
	rows, err := tx.Query(ctx,
		`SELECT event_id, detail FROM auth_events
		  WHERE tenant_id = ?1 AND kind = ?2
		  ORDER BY event_id DESC LIMIT 50`,
		tenantID.String(), AuthEventBootstrapToken)
	if err != nil {
		return 0, time.Time{}, identityWriteError("bootstrap find token", err)
	}
	defer rows.Close()
	want := []byte(hex.EncodeToString(hash))
	for rows.Next() {
		var (
			id  int64
			raw []byte
		)
		if err := rows.Scan(&id, &raw); err != nil {
			return 0, time.Time{}, identityWriteError("bootstrap scan token", err)
		}
		var detail scaffoldTokenDetail
		if err := json.Unmarshal(raw, &detail); err != nil {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(detail.TokenHash), want) != 1 {
			continue
		}
		expires, err := time.Parse(time.RFC3339Nano, detail.ExpiresAt)
		if err != nil {
			return 0, time.Time{}, invalidIdentity("bootstrap", "stored token expiry is invalid")
		}
		return id, expires, nil
	}
	if err := rows.Err(); err != nil {
		return 0, time.Time{}, identityWriteError("bootstrap find token", err)
	}
	return 0, time.Time{}, invalidIdentity("bootstrap", "setup token is invalid")
}

func (b *sqliteBackend) bootstrapSuperAdmin(ctx context.Context, params BootstrapParams) (AccountRecord, error) {
	username := strings.TrimSpace(params.Username)
	displayName := strings.TrimSpace(params.DisplayName)
	if displayName == "" {
		displayName = username
	}
	switch {
	case params.TenantID == uuid.Nil:
		return AccountRecord{}, invalidIdentity("bootstrap", "tenant id is required")
	case len(params.TokenHash) != 32:
		return AccountRecord{}, invalidIdentity("bootstrap", "token hash must be 32 bytes")
	case username == "":
		return AccountRecord{}, invalidIdentity("bootstrap", "username is required")
	case strings.TrimSpace(params.PasswordHash) == "":
		return AccountRecord{}, invalidIdentity("bootstrap", "password hash is required")
	}
	now := params.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	globalSuper, err := b.hasSuperAdminAnyTenant(ctx)
	if err != nil {
		return AccountRecord{}, identityWriteError("bootstrap super admin check", err)
	}
	var (
		created AccountRecord
	)
	err = b.withTenantWriteTx(ctx, params.TenantID, func(tx storage.Tx) error {
		tokenEventID, expiresAt, err := findBootstrapTokenSQLite(ctx, tx, params.TenantID, params.TokenHash)
		if err != nil {
			if errors.Is(err, ErrInvalid) && globalSuper {
				return fmt.Errorf("%w: %w", ErrConflict, ErrBootstrapAlreadyComplete)
			}
			return err
		}
		if !now.Before(expiresAt) {
			return invalidIdentity("bootstrap", "setup token has expired")
		}
		var used int64
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS (
			    SELECT 1 FROM auth_events
			     WHERE tenant_id = ?1 AND kind = ?2
			       AND CAST(json_extract(detail, '$.token_event_id') AS INTEGER) = ?3
			 )`, params.TenantID.String(), AuthEventBootstrapUsed,
			tokenEventID).Scan(&used); err != nil {
			return identityWriteError("bootstrap token used check", err)
		}
		if used != 0 {
			return invalidIdentity("bootstrap", "setup token has already been used")
		}
		localSuper, err := b.tenantHasSuperAdmin(ctx, tx, params.TenantID)
		if err != nil {
			return identityWriteError("bootstrap super admin check", err)
		}
		if localSuper || globalSuper {
			return fmt.Errorf("%w: %w", ErrConflict, ErrBootstrapAlreadyComplete)
		}
		accountID := uuid.New()
		created, err = scanAccountSQLite(tx.QueryRow(ctx,
			`INSERT INTO accounts
			    (tenant_id, account_id, username, display_name, kind, password_hash,
			     is_super_admin, created_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, 'human', ?5, 1, ?6, ?6)
			 RETURNING `+accountColumns,
			params.TenantID.String(), accountID.String(), username, displayName,
			params.PasswordHash, now.UnixMicro()))
		if err != nil {
			return identityWriteError("bootstrap create account", err)
		}
		bootDetail, _ := json.Marshal(map[string]any{
			"username":                 created.Username,
			"bootstrap_token_event_id": tokenEventID,
		})
		if _, err := tx.Exec(ctx,
			`INSERT INTO auth_events (tenant_id, account_id, kind, result, detail, created_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6)`,
			params.TenantID.String(), created.ID.String(), AuthEventAccountBoot,
			AuthResultOK, string(bootDetail), now.UnixMicro()); err != nil {
			return identityWriteError("bootstrap audit account", err)
		}
		usedDetail, _ := json.Marshal(map[string]any{
			"token_event_id": tokenEventID,
			"account_id":     created.ID.String(),
			"username":       created.Username,
		})
		if _, err := tx.Exec(ctx,
			`INSERT INTO auth_events (tenant_id, account_id, kind, result, detail, created_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6)`,
			params.TenantID.String(), created.ID.String(), AuthEventBootstrapUsed,
			AuthResultOK, string(usedDetail), now.UnixMicro()); err != nil {
			return identityWriteError("bootstrap audit token use", err)
		}
		return nil
	})
	if err != nil {
		return AccountRecord{}, identityWriteError("bootstrap", err)
	}
	return created, nil
}

func (b *sqliteBackend) createAccountAudited(ctx context.Context, record AccountRecord, actor uuid.UUID) (AccountRecord, error) {
	if err := validateAccountRecord(record); err != nil {
		return AccountRecord{}, err
	}
	now := microsNow()
	var created AccountRecord
	err := b.withTenantWriteTx(ctx, record.TenantID, func(tx storage.Tx) error {
		var err error
		created, err = scanAccountSQLite(tx.QueryRow(ctx,
			`INSERT INTO accounts
			    (tenant_id, account_id, username, display_name, kind, password_hash,
			     is_super_admin, created_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, NULLIF(?6, ''), ?7, ?8, ?8)
			 RETURNING `+accountColumns,
			record.TenantID.String(), record.ID.String(), record.Username, record.DisplayName,
			record.Kind, record.PasswordHash, sqliteBoolArg(record.IsSuperAdmin), now))
		if err != nil {
			return err
		}
		detail, _ := json.Marshal(map[string]any{
			"username":       created.Username,
			"kind":           created.Kind,
			"is_super_admin": created.IsSuperAdmin,
		})
		var actorID any
		if actor != uuid.Nil {
			actorID = actor.String()
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO auth_events (tenant_id, account_id, actor_account_id, kind, result, detail, created_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)`,
			created.TenantID.String(), created.ID.String(), actorID, AuthEventAccountCreated,
			AuthResultOK, string(detail), now); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return AccountRecord{}, identityWriteError("create account", err)
	}
	return created, nil
}

func (b *sqliteBackend) changeAccountPassword(ctx context.Context, tenantID, accountID uuid.UUID,
	passwordHash string, actor uuid.UUID) (AccountRecord, error) {
	if tenantID == uuid.Nil || accountID == uuid.Nil || strings.TrimSpace(passwordHash) == "" {
		return AccountRecord{}, invalidIdentity("change password", "tenant, account and password hash are required")
	}
	now := microsNow()
	var record AccountRecord
	err := b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		var err error
		record, err = scanAccountSQLite(tx.QueryRow(ctx,
			`UPDATE accounts SET password_hash = ?3, updated_at = ?4
			  WHERE tenant_id = ?1 AND account_id = ?2
			  RETURNING `+accountColumns,
			tenantID.String(), accountID.String(), passwordHash, now))
		if err != nil {
			return err
		}
		if _, err := revokeAccountSessionsSQLite(ctx, tx, tenantID, accountID); err != nil {
			return err
		}
		detail, _ := json.Marshal(map[string]any{"by": "account"})
		var actorID any
		if actor != uuid.Nil {
			actorID = actor.String()
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO auth_events (tenant_id, account_id, actor_account_id, kind, result, detail, created_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)`,
			tenantID.String(), accountID.String(), actorID, AuthEventPasswordChange,
			AuthResultOK, string(detail), now); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return AccountRecord{}, identityWriteError("change password", err)
	}
	return record, nil
}

func (b *sqliteBackend) resetAccountPassword(ctx context.Context, tenantID, accountID uuid.UUID, username,
	passwordHash string, actor uuid.UUID, by, actorLabel string) (AccountRecord, error) {
	username = strings.TrimSpace(username)
	switch {
	case tenantID == uuid.Nil:
		return AccountRecord{}, invalidIdentity("reset password", "tenant id is required")
	case accountID == uuid.Nil && username == "":
		return AccountRecord{}, invalidIdentity("reset password", "an account id or username is required")
	case strings.TrimSpace(passwordHash) == "":
		return AccountRecord{}, invalidIdentity("reset password", "password hash is required")
	}
	now := microsNow()
	var record AccountRecord
	err := b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		query := `UPDATE accounts SET password_hash = ?3, updated_at = ?4
		           WHERE tenant_id = ?1 AND account_id = ?2
		           RETURNING ` + accountColumns
		var target any = accountID.String()
		if username != "" {
			query = `UPDATE accounts SET password_hash = ?3, updated_at = ?4
			          WHERE tenant_id = ?1 AND lower(username) = lower(?2)
			          RETURNING ` + accountColumns
			target = username
		}
		var err error
		record, err = scanAccountSQLite(tx.QueryRow(ctx, query, tenantID.String(), target, passwordHash, now))
		if err != nil {
			return err
		}
		if _, err := revokeAccountSessionsSQLite(ctx, tx, tenantID, record.ID); err != nil {
			return err
		}
		detail := map[string]any{"by": by, "must_change_password": true}
		if actorLabel != "" {
			detail["actor"] = actorLabel
		}
		raw, _ := json.Marshal(detail)
		var actorID any
		if actor != uuid.Nil {
			actorID = actor.String()
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO auth_events (tenant_id, account_id, actor_account_id, kind, result, detail, created_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)`,
			tenantID.String(), record.ID.String(), actorID, AuthEventPasswordReset,
			AuthResultOK, string(raw), now); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return AccountRecord{}, identityWriteError("reset password", err)
	}
	return record, nil
}

func (b *sqliteBackend) disableAccountAudited(ctx context.Context, tenantID, accountID, actor uuid.UUID,
	disable bool, reason string) (AccountRecord, error) {
	if tenantID == uuid.Nil || accountID == uuid.Nil {
		return AccountRecord{}, invalidIdentity("disable account", "tenant and account ids are required")
	}
	now := microsNow()
	var record AccountRecord
	err := b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		current, err := scanAccountSQLite(tx.QueryRow(ctx,
			`SELECT `+accountColumns+` FROM accounts WHERE tenant_id = ?1 AND account_id = ?2`,
			tenantID.String(), accountID.String()))
		if err != nil {
			return err
		}
		if disable && current.IsSuperAdmin {
			return fmt.Errorf("%w: %w: a super admin cannot be disabled", ErrConflict, ErrSuperAdminProtected)
		}
		record, err = scanAccountSQLite(tx.QueryRow(ctx,
			`UPDATE accounts
			    SET disabled_at = CASE WHEN ?3 = 1 THEN COALESCE(disabled_at, ?4) ELSE NULL END,
			        updated_at = ?4
			  WHERE tenant_id = ?1 AND account_id = ?2
			  RETURNING `+accountColumns,
			tenantID.String(), accountID.String(), sqliteBoolArg(disable), now))
		if err != nil {
			return err
		}
		if disable {
			if _, err := revokeAccountSessionsSQLite(ctx, tx, tenantID, accountID); err != nil {
				return err
			}
		}
		kind := AuthEventAccountEnable
		if disable {
			kind = AuthEventAccountDisable
		}
		detail, _ := json.Marshal(map[string]any{
			"reason":   strings.TrimSpace(reason),
			"username": record.Username,
		})
		var actorID any
		if actor != uuid.Nil {
			actorID = actor.String()
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO auth_events (tenant_id, account_id, actor_account_id, kind, result, detail, created_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)`,
			tenantID.String(), accountID.String(), actorID, kind,
			AuthResultOK, string(detail), now); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return AccountRecord{}, identityWriteError("disable account", err)
	}
	return record, nil
}

// --- session ownership ----------------------------------------------------

func scanSessionOwnershipSQLite(row storage.Row) (SessionOwnership, error) {
	var (
		ownership SessionOwnership
		rawTenant string
		rawSess   string
		botID     sql.NullString
		account   sql.NullString
		createdBy sql.NullString
		team      sql.NullString
	)
	if err := row.Scan(&rawTenant, &rawSess, &botID, &account, &createdBy, &team); err != nil {
		return SessionOwnership{}, err
	}
	var err error
	if ownership.TenantID, err = parseSQLiteUUID(rawTenant); err != nil {
		return SessionOwnership{}, err
	}
	if ownership.SessionID, err = parseSQLiteUUID(rawSess); err != nil {
		return SessionOwnership{}, err
	}
	if botID.Valid {
		ownership.BotID = botID.String
	}
	if account.Valid && account.String != "" {
		parsed, err := parseSQLiteUUID(account.String)
		if err != nil {
			return SessionOwnership{}, err
		}
		ownership.AccountID = parsed
	}
	if createdBy.Valid && createdBy.String != "" {
		parsed, err := parseSQLiteUUID(createdBy.String)
		if err != nil {
			return SessionOwnership{}, err
		}
		ownership.CreatedByAccountID = parsed
	}
	if team.Valid {
		ownership.TeamBotID = team.String
	}
	return ownership, nil
}

func readSessionOwnershipSQLite(ctx context.Context, q sqliteIdentityQuerier, tenantID, sessionID uuid.UUID) (SessionOwnership, error) {
	ownership, err := scanSessionOwnershipSQLite(q.QueryRow(ctx,
		`SELECT tenant_id, session_id, bot_id, account_id, created_by_account_id, team_bot_id
		   FROM sessions WHERE tenant_id = ?1 AND session_id = ?2`,
		tenantID.String(), sessionID.String()))
	if errors.Is(err, ErrNotFound) {
		return SessionOwnership{}, identityWriteError("get session ownership", err)
	}
	if err != nil {
		return SessionOwnership{}, identityWriteError("get session ownership", err)
	}
	return ownership, nil
}

// verifyClaimableSessionOwnerSQLite mirrors verifyClaimableSessionOwner for the
// SQLite tenant file: a legacy account-owned session (owner relation, null
// ownership columns) can only be claimed by its owner; claiming by someone
// else is a conflict. The claimer's legacy owner tuple is converted to the
// creator editor self-grant written by createOwnedSession, so the Bot's Account
// remains the sole owner.
func verifyClaimableSessionOwnerSQLite(ctx context.Context, tx storage.Tx, ownership SessionOwnership) error {
	rows, err := tx.Query(ctx,
		`SELECT subject_id FROM resource_relations
		  WHERE tenant_id = ?1 AND resource_type = 'session' AND resource_id = ?2
		    AND relation = ?3 AND subject_type = ?4`,
		ownership.TenantID.String(), ownership.SessionID.String(), RelationOwner, RelationSubjectAccount)
	if err != nil {
		return identityWriteError("create owned session", err)
	}
	var owners []uuid.UUID
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			rows.Close()
			return identityWriteError("create owned session", err)
		}
		owner, parseErr := parseSQLiteUUID(raw)
		if parseErr != nil {
			rows.Close()
			return identityWriteError("create owned session", parseErr)
		}
		owners = append(owners, owner)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return identityWriteError("create owned session", err)
	}
	rows.Close()
	for _, owner := range owners {
		if owner == ownership.CreatedByAccountID {
			continue
		}
		return conflictIdentity("create owned session",
			"session %s already has an owner relation for account %s; claim refused",
			ownership.SessionID, owner)
	}
	if len(owners) == 1 && owners[0] != ownership.AccountID {
		if _, err := tx.Exec(ctx,
			`DELETE FROM resource_relations
			  WHERE tenant_id = ?1 AND resource_type = 'session' AND resource_id = ?2
			    AND relation = ?3 AND subject_type = ?4 AND subject_id = ?5`,
			ownership.TenantID.String(), ownership.SessionID.String(), RelationOwner,
			RelationSubjectAccount, ownership.CreatedByAccountID.String()); err != nil {
			return identityWriteError("create owned session", err)
		}
	}
	return nil
}

func verifySessionOwnerTargetsSQLite(ctx context.Context, tx storage.Tx, ownership SessionOwnership) error {
	var (
		archived  int64
		rawOwner  string
		modelKind string
	)
	err := tx.QueryRow(ctx,
		`SELECT b.archived, p.account_id, b.model_kind
		   FROM bots b
		   JOIN profiles p ON p.tenant_id = b.tenant_id AND p.profile_id = b.profile_id
		  WHERE b.tenant_id = ?1 AND b.bot_id = ?2`,
		ownership.TenantID.String(), ownership.BotID).Scan(&archived, &rawOwner, &modelKind)
	if errors.Is(err, ErrNotFound) {
		return identityWriteError("create owned session", err)
	}
	if err != nil {
		return identityWriteError("create owned session", err)
	}
	ownerAcct, err := parseSQLiteUUID(rawOwner)
	if err != nil {
		return err
	}
	if archived != 0 {
		return fmt.Errorf("%w: bot %q is archived and refuses new sessions", ErrConflict, ownership.BotID)
	}
	if isDecisionModelKind(modelKind) {
		return fmt.Errorf("%w: bot %q is a decision model; call it through the decision_ask tool",
			ErrDecisionModelSessionSubject, ownership.BotID)
	}
	if ownerAcct != ownership.AccountID {
		return conflictIdentity("create owned session",
			"bot %q belongs to account %s, not %s", ownership.BotID, ownerAcct, ownership.AccountID)
	}
	if ownership.TeamBotID != "" {
		var teamArchived int64
		err := tx.QueryRow(ctx,
			`SELECT archived FROM team_bots WHERE tenant_id = ?1 AND team_bot_id = ?2`,
			ownership.TenantID.String(), ownership.TeamBotID).Scan(&teamArchived)
		if errors.Is(err, ErrNotFound) {
			return identityWriteError("create owned session", err)
		}
		if err != nil {
			return identityWriteError("create owned session", err)
		}
		if teamArchived != 0 {
			return fmt.Errorf("%w: team bot %q is archived and refuses new sessions", ErrConflict, ownership.TeamBotID)
		}
	}
	return nil
}

func (b *sqliteBackend) createOwnedSession(ctx context.Context, ownership SessionOwnership) error {
	ownership.BotID = strings.TrimSpace(ownership.BotID)
	ownership.TeamBotID = strings.TrimSpace(ownership.TeamBotID)
	accessMode := NormalizeAccessMode(ownership.AccessMode)
	if !ValidAccessMode(accessMode) {
		return invalidIdentity("create owned session", "unknown access mode %q", ownership.AccessMode)
	}
	switch {
	case ownership.TenantID == uuid.Nil || ownership.SessionID == uuid.Nil:
		return invalidIdentity("create owned session", "tenant and session ids are required")
	case ownership.BotID == "":
		return invalidIdentity("create owned session", "bot id is required (every session belongs to a bot)")
	case ownership.AccountID == uuid.Nil:
		return invalidIdentity("create owned session", "account id is required")
	case ownership.CreatedByAccountID == uuid.Nil:
		return invalidIdentity("create owned session", "created-by account id is required")
	}
	now := microsNow()
	err := b.withTenantWriteTx(ctx, ownership.TenantID, func(tx storage.Tx) error {
		if err := verifySessionOwnerTargetsSQLite(ctx, tx, ownership); err != nil {
			return err
		}
		var team any
		if ownership.TeamBotID != "" {
			team = ownership.TeamBotID
		}
		tag, err := tx.Exec(ctx,
			`INSERT INTO sessions
			    (tenant_id, session_id, bot_id, account_id, created_by_account_id, team_bot_id, access_mode, created_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?8)
			 ON CONFLICT (tenant_id, session_id) DO NOTHING`,
			ownership.TenantID.String(), ownership.SessionID.String(), ownership.BotID,
			ownership.AccountID.String(), ownership.CreatedByAccountID.String(), team, accessMode, now)
		if err != nil {
			return identityWriteError("create owned session", err)
		}
		inserted := tag.RowsAffected() == 1
		grantCreatorEditor := inserted
		if !inserted {
			existing, err := readSessionOwnershipSQLite(ctx, tx, ownership.TenantID, ownership.SessionID)
			if err != nil {
				return err
			}
			switch {
			case existing.BotID == ownership.BotID && existing.AccountID == ownership.AccountID:
				// Idempotent repeat of the same ownership and the same creator.
				// A different created-by is a conflict: repeating someone else's
				// ownership must never mint an editor relation for the caller.
				if existing.CreatedByAccountID != ownership.CreatedByAccountID {
					return conflictIdentity("create owned session",
						"session %s was created by account %s, not %s",
						ownership.SessionID, existing.CreatedByAccountID, ownership.CreatedByAccountID)
				}
				grantCreatorEditor = true
			case existing.BotID == "" && existing.AccountID == uuid.Nil && existing.CreatedByAccountID == uuid.Nil:
				// A legacy account-owned session has only an owner relation. It
				// may only be claimed by that owner (or an entirely unowned
				// pre-A4 row); otherwise the claim would hand the session to
				// another account.
				if err := verifyClaimableSessionOwnerSQLite(ctx, tx, ownership); err != nil {
					return err
				}
				claimed, err := tx.Exec(ctx,
					`UPDATE sessions
					    SET bot_id = ?3, account_id = ?4, created_by_account_id = ?5,
					        team_bot_id = ?6, updated_at = ?7
					  WHERE tenant_id = ?1 AND session_id = ?2 AND bot_id IS NULL`,
					ownership.TenantID.String(), ownership.SessionID.String(), ownership.BotID,
					ownership.AccountID.String(), ownership.CreatedByAccountID.String(), team, now)
				if err != nil {
					return identityWriteError("create owned session", err)
				}
				if claimed.RowsAffected() == 0 {
					return conflictIdentity("create owned session", "session %s was claimed concurrently", ownership.SessionID)
				}
				grantCreatorEditor = true
			default:
				return conflictIdentity("create owned session",
					"session %s is already owned by bot %q account %s", ownership.SessionID, existing.BotID, existing.AccountID)
			}
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO resource_relations
			    (tenant_id, resource_type, resource_id, relation, subject_type, subject_id, created_by, created_at)
			 VALUES (?1, 'session', ?2, ?3, ?4, ?5, ?6, ?7)
			 ON CONFLICT (tenant_id, resource_type, resource_id, relation, subject_type, subject_id)
			 DO NOTHING`,
			ownership.TenantID.String(), ownership.SessionID.String(), RelationOwner,
			RelationSubjectAccount, ownership.AccountID.String(),
			ownership.CreatedByAccountID.String(), now); err != nil {
			return identityWriteError("create owned session", err)
		}
		// A non-owner creator gets an editor relation so their own Bot session
		// is readable and continuable (#715); the owner relation stays with the
		// Bot's Account. created_by equals subject_id, marking this tuple as an
		// ownership-derived self-grant that the "shared" predicates skip. Only
		// a newly inserted, idempotently repeated (same creator) or freshly
		// claimed session grants it; an existing session never gains a new
		// editor.
		if grantCreatorEditor && ownership.CreatedByAccountID != ownership.AccountID {
			if _, err := tx.Exec(ctx,
				`INSERT INTO resource_relations
				    (tenant_id, resource_type, resource_id, relation, subject_type, subject_id, created_by, created_at)
				 VALUES (?1, 'session', ?2, ?3, ?4, ?5, ?5, ?6)
				 ON CONFLICT (tenant_id, resource_type, resource_id, relation, subject_type, subject_id)
				 DO NOTHING`,
				ownership.TenantID.String(), ownership.SessionID.String(), RelationEditor,
				RelationSubjectAccount, ownership.CreatedByAccountID.String(), now); err != nil {
				return identityWriteError("create owned session creator relation", err)
			}
		}
		return nil
	})
	if err != nil {
		return identityWriteError("create owned session", err)
	}
	return nil
}

func (b *sqliteBackend) createAccountOwnedSession(ctx context.Context, tenantID, sessionID, accountID uuid.UUID, accessMode string) error {
	accessMode = NormalizeAccessMode(accessMode)
	if !ValidAccessMode(accessMode) {
		return invalidIdentity("create account session", "unknown access mode %q", accessMode)
	}
	if tenantID == uuid.Nil || sessionID == uuid.Nil || accountID == uuid.Nil {
		return invalidIdentity("create account session", "tenant, session and account ids are required")
	}
	now := microsNow()
	err := b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		tag, err := tx.Exec(ctx,
			`INSERT INTO sessions (tenant_id, session_id, access_mode, created_at, updated_at)
			 VALUES (?1, ?2, ?3, ?4, ?4)
			 ON CONFLICT (tenant_id, session_id) DO NOTHING`,
			tenantID.String(), sessionID.String(), accessMode, now)
		if err != nil {
			return identityWriteError("create account session", err)
		}
		if tag.RowsAffected() == 0 {
			existing, err := readSessionOwnershipSQLite(ctx, tx, tenantID, sessionID)
			if err != nil {
				return err
			}
			if existing.BotID != "" || existing.AccountID != uuid.Nil {
				return conflictIdentity("create account session",
					"session %s is already owned by bot %q account %s",
					sessionID, existing.BotID, existing.AccountID)
			}
		}
		var rawOwner string
		err = tx.QueryRow(ctx,
			`SELECT subject_id FROM resource_relations
			  WHERE tenant_id = ?1 AND resource_type = 'session' AND resource_id = ?2
			    AND relation = ?3 AND subject_type = ?4
			  LIMIT 1`,
			tenantID.String(), sessionID.String(), RelationOwner, RelationSubjectAccount).Scan(&rawOwner)
		switch {
		case err == nil:
			owner, parseErr := parseSQLiteUUID(rawOwner)
			if parseErr != nil {
				return parseErr
			}
			if owner != accountID {
				return conflictIdentity("create account session",
					"session %s already has a different owner relation", sessionID)
			}
		case errors.Is(err, ErrNotFound):
			if _, err := tx.Exec(ctx,
				`INSERT INTO resource_relations
				    (tenant_id, resource_type, resource_id, relation, subject_type, subject_id, created_by, created_at)
				 VALUES (?1, 'session', ?2, ?3, ?4, ?5, ?5, ?6)
				 ON CONFLICT (tenant_id, resource_type, resource_id, relation, subject_type, subject_id)
				 DO NOTHING`,
				tenantID.String(), sessionID.String(), RelationOwner,
				RelationSubjectAccount, accountID.String(), now); err != nil {
				return identityWriteError("create account session", err)
			}
		default:
			return identityWriteError("create account session", err)
		}
		return nil
	})
	if err != nil {
		return identityWriteError("create account session", err)
	}
	return nil
}

func (b *sqliteBackend) sessionOwnerAccount(ctx context.Context, tenantID, sessionID uuid.UUID) (uuid.UUID, bool, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return uuid.Nil, false, invalidIdentity("session owner account", "tenant and session ids are required")
	}
	var (
		raw   string
		found bool
	)
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		err := q.QueryRow(ctx,
			`SELECT subject_id FROM resource_relations
			  WHERE tenant_id = ?1 AND resource_type = 'session' AND resource_id = ?2
			    AND relation = ?3 AND subject_type = ?4
			  LIMIT 1`,
			tenantID.String(), sessionID.String(), RelationOwner, RelationSubjectAccount).Scan(&raw)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		found = true
		return nil
	})
	if errors.Is(err, ErrNoTenant) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, identityWriteError("session owner account", err)
	}
	if !found {
		return uuid.Nil, false, nil
	}
	accountID, err := parseSQLiteUUID(raw)
	if err != nil {
		return uuid.Nil, false, identityWriteError("session owner account", err)
	}
	return accountID, true, nil
}

// --- tenant quota (control database) --------------------------------------

func (b *sqliteBackend) getTenantQuota(ctx context.Context, tenantID uuid.UUID) (TenantQuota, error) {
	var (
		rawTenant string
		streams   int64
		bytesPerS int64
		storageB  int64
	)
	err := b.control.QueryRow(ctx,
		`SELECT tenant_id, quota_streams, quota_bytes_per_sec, quota_storage_bytes
		 FROM tenants WHERE tenant_id = ?1`, tenantID.String()).
		Scan(&rawTenant, &streams, &bytesPerS, &storageB)
	if errors.Is(err, ErrNotFound) {
		return TenantQuota{}, ErrNoTenant
	}
	if err != nil {
		return TenantQuota{}, fmt.Errorf("store: get tenant quota: %w", err)
	}
	parsed, err := parseSQLiteUUID(rawTenant)
	if err != nil {
		return TenantQuota{}, fmt.Errorf("store: get tenant quota: %w", err)
	}
	return TenantQuota{
		TenantID:     parsed,
		Streams:      int(streams),
		BytesPerSec:  bytesPerS,
		StorageBytes: storageB,
	}, nil
}

func (b *sqliteBackend) setTenantQuota(ctx context.Context, tenantID uuid.UUID, streams int, bytesPerSec, storageBytes int64) error {
	if streams < 0 || bytesPerSec < 0 || storageBytes < 0 {
		return errors.New("store: quota values must be >= 0")
	}
	var affected int64
	err := b.withControlWrite(ctx, func(db storage.DB) error {
		tag, err := db.Exec(ctx,
			`UPDATE tenants SET quota_streams = ?2, quota_bytes_per_sec = ?3, quota_storage_bytes = ?4
			 WHERE tenant_id = ?1`, tenantID.String(), int64(streams), bytesPerSec, storageBytes)
		if err != nil {
			return fmt.Errorf("store: set tenant quota: %w", err)
		}
		affected = tag.RowsAffected()
		return nil
	})
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNoTenant
	}
	return nil
}
