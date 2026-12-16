package store

// Atomic Bot grant repair (review follow-up to change keel-bot-grant-coherence).
//
// `update_bot` replaces a Bot account's direct grants. Two properties must hold
// together or the repair is unsafe:
//
//   - Exclusivity is authoritative. A bounded bot/profile scan cannot prove the
//     account belongs to one identity; the check runs inside the write
//     transaction, counts without a LIMIT and locks the Profile row, so a
//     concurrent create with the same Profile serializes instead of slipping
//     between a scan and the grant write.
//   - Grants and the Bot document commit together. A rejected or failed repair
//     leaves the old grants and the old Harness in place; there is no window
//     where only one half changed.
//
// Bots created through the inline identity flow always own a dedicated account;
// only the legacy `profileId` attach path can share one, which is exactly the
// case this method refuses.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// GrantKeyScope is one direct grant as key+scope. The store owns the grant row
// id, so callers describe the wanted set rather than individual rows.
type GrantKeyScope struct {
	Key   string
	Scope string
}

// GrantReplacement reports the rows one atomic replacement actually changed.
// The caller writes the matching audit rows; the store never invents audit.
type GrantReplacement struct {
	Granted []GrantKeyScope
	Revoked []GrantKeyScope
}

// SharedProfileError reports that a Bot's Profile/Account is not exclusive, so
// replacing the account's direct grants would change another identity's
// authority. It is produced inside the write transaction after the
// authoritative, unbounded count.
type SharedProfileError struct {
	ProfileID       uuid.UUID
	AccountID       uuid.UUID
	AccountKind     string
	OtherBotIDs     []string
	OtherProfileIDs []uuid.UUID
}

func (e *SharedProfileError) Error() string {
	sharers := make([]string, 0, len(e.OtherBotIDs)+len(e.OtherProfileIDs)+1)
	for _, id := range e.OtherProfileIDs {
		sharers = append(sharers, "profile "+id.String())
	}
	for _, id := range e.OtherBotIDs {
		sharers = append(sharers, "bot "+id)
	}
	if e.AccountKind != "" && e.AccountKind != "bot" {
		sharers = append(sharers, fmt.Sprintf("account kind %s", e.AccountKind))
	}
	if len(sharers) == 0 {
		sharers = append(sharers, "another identity")
	}
	return fmt.Sprintf("store: profile %s (account %s) is shared with %s",
		e.ProfileID, e.AccountID, strings.Join(sharers, ", "))
}

// CreateAccountGrants inserts a set of direct grants for one account in one
// transaction. The input names one scope per key: two rows for the same key
// would make a later "replace" ambiguous.
func (s *Store) CreateAccountGrants(ctx context.Context, tenantID, accountID uuid.UUID, grants []GrantKeyScope, grantedBy uuid.UUID) error {
	if tenantID == uuid.Nil || accountID == uuid.Nil || grantedBy == uuid.Nil {
		return invalidIdentity("create account grants", "tenant, account and granted-by ids are required")
	}
	normalized, err := normalizeGrantKeyScopes(grants)
	if err != nil {
		return err
	}
	if len(normalized) == 0 {
		return nil
	}
	if s.identity != nil {
		return s.identity.createAccountGrants(ctx, tenantID, accountID, normalized, grantedBy)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return identityWriteError("create account grants", err)
	}
	defer tx.Rollback(ctx)
	for _, grant := range normalized {
		if _, err := tx.Exec(ctx,
			`INSERT INTO permission_grants
			    (tenant_id, grant_id, subject_type, subject_id, permission_key, scope, granted_by)
			 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			tenantID, uuid.New(), PermissionSubjectAccount, accountID,
			grant.Key, grant.Scope, grantedBy); err != nil {
			return identityWriteError("create account grant", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return identityWriteError("create account grants", err)
	}
	return nil
}

// UpdateBotWithGrantReplacement writes the Bot document and replaces the
// Profile account's direct grants in one transaction. See the package comment
// for the exclusivity contract; a non-exclusive account returns
// *SharedProfileError and writes nothing.
func (s *Store) UpdateBotWithGrantReplacement(
	ctx context.Context,
	record BotRecord,
	expectedArchived bool,
	accountID uuid.UUID,
	grants []GrantKeyScope,
	grantedBy uuid.UUID,
) (BotRecord, GrantReplacement, error) {
	record = normalizeBotRecordDefaults(record)
	if err := validateBotRecord(record); err != nil {
		return BotRecord{}, GrantReplacement{}, err
	}
	if accountID == uuid.Nil || grantedBy == uuid.Nil {
		return BotRecord{}, GrantReplacement{}, invalidIdentity("update bot grants", "account and granted-by ids are required")
	}
	normalized, err := normalizeGrantKeyScopes(grants)
	if err != nil {
		return BotRecord{}, GrantReplacement{}, err
	}
	if s.identity != nil {
		return s.identity.updateBotWithGrantReplacement(ctx, record, expectedArchived, accountID, normalized, grantedBy)
	}
	return s.updateBotWithGrantReplacementPG(ctx, record, expectedArchived, accountID, normalized, grantedBy)
}

func (s *Store) updateBotWithGrantReplacementPG(
	ctx context.Context,
	record BotRecord,
	expectedArchived bool,
	accountID uuid.UUID,
	grants []GrantKeyScope,
	grantedBy uuid.UUID,
) (BotRecord, GrantReplacement, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return BotRecord{}, GrantReplacement{}, identityWriteError("update bot grants", err)
	}
	defer tx.Rollback(ctx)

	// Lock the Account row FIRST, then the Profile row. CreateProfile /
	// UpdateProfile take a share lock on the account and then touch the profile,
	// so a consistent account→profile order avoids a deadlock. The account lock
	// also stops a second Profile from being attached between the exclusivity
	// count and the grant write.
	var accountKind string
	if err := tx.QueryRow(ctx,
		`SELECT kind FROM accounts WHERE tenant_id = $1 AND account_id = $2 FOR UPDATE`,
		record.TenantID, accountID).Scan(&accountKind); err != nil {
		return BotRecord{}, GrantReplacement{}, identityWriteError("read bot account", err)
	}
	// Lock the Profile row for update. CreateBotWithOwner takes a share lock on
	// the same row, so a concurrent create with this Profile either commits
	// before the exclusivity check below or waits until this transaction ends.
	var lockedAccount uuid.UUID
	if err := tx.QueryRow(ctx,
		`SELECT account_id FROM profiles
		  WHERE tenant_id = $1 AND profile_id = $2
		  FOR UPDATE`, record.TenantID, record.ProfileID).Scan(&lockedAccount); err != nil {
		return BotRecord{}, GrantReplacement{}, identityWriteError("lock profile", err)
	}
	if lockedAccount != accountID {
		return BotRecord{}, GrantReplacement{}, conflictIdentity("update bot", "profile owner changed concurrently")
	}
	var profileCount int
	if err := tx.QueryRow(ctx,
		`SELECT COUNT(*) FROM profiles WHERE tenant_id = $1 AND account_id = $2`,
		record.TenantID, accountID).Scan(&profileCount); err != nil {
		return BotRecord{}, GrantReplacement{}, identityWriteError("count bot profiles", err)
	}
	// Authoritative Bot count: no LIMIT, inside the transaction that holds the
	// Profile lock. A bounded list is never proof of exclusivity.
	rows, err := tx.Query(ctx,
		`SELECT bot_id FROM bots WHERE tenant_id = $1 AND profile_id = $2 ORDER BY bot_id`,
		record.TenantID, record.ProfileID)
	if err != nil {
		return BotRecord{}, GrantReplacement{}, identityWriteError("list bots for exclusivity", err)
	}
	var otherBotIDs []string
	hasTarget := false
	for rows.Next() {
		var botID string
		if err := rows.Scan(&botID); err != nil {
			rows.Close()
			return BotRecord{}, GrantReplacement{}, identityWriteError("scan exclusivity bot", err)
		}
		if botID == record.ID {
			hasTarget = true
			continue
		}
		otherBotIDs = append(otherBotIDs, botID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return BotRecord{}, GrantReplacement{}, identityWriteError("list bots for exclusivity", err)
	}
	if !hasTarget {
		return BotRecord{}, GrantReplacement{}, identityWriteError("update bot", ErrNotFound)
	}
	var otherProfileIDs []uuid.UUID
	if profileCount > 1 {
		profileRows, err := tx.Query(ctx,
			`SELECT profile_id FROM profiles
			  WHERE tenant_id = $1 AND account_id = $2 AND profile_id <> $3
			  ORDER BY profile_id`, record.TenantID, accountID, record.ProfileID)
		if err != nil {
			return BotRecord{}, GrantReplacement{}, identityWriteError("list profiles for exclusivity", err)
		}
		for profileRows.Next() {
			var profileID uuid.UUID
			if err := profileRows.Scan(&profileID); err != nil {
				profileRows.Close()
				return BotRecord{}, GrantReplacement{}, identityWriteError("scan exclusivity profile", err)
			}
			otherProfileIDs = append(otherProfileIDs, profileID)
		}
		profileRows.Close()
		if err := profileRows.Err(); err != nil {
			return BotRecord{}, GrantReplacement{}, identityWriteError("list profiles for exclusivity", err)
		}
	}
	if accountKind != "bot" || profileCount != 1 || len(otherBotIDs) > 0 {
		return BotRecord{}, GrantReplacement{}, &SharedProfileError{
			ProfileID: record.ProfileID, AccountID: accountID, AccountKind: accountKind,
			OtherBotIDs: otherBotIDs, OtherProfileIDs: otherProfileIDs,
		}
	}

	replacement, err := replaceAccountGrantsPG(ctx, tx, record.TenantID, accountID, grants, grantedBy)
	if err != nil {
		return BotRecord{}, GrantReplacement{}, err
	}
	updated, err := s.updateBotRecordPG(ctx, tx, record, expectedArchived)
	if err != nil {
		return BotRecord{}, GrantReplacement{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return BotRecord{}, GrantReplacement{}, identityWriteError("update bot grants", err)
	}
	return updated, replacement, nil
}

type existingBotGrant struct {
	ID    uuid.UUID
	Key   string
	Scope string
}

// replaceAccountGrantsPG is the transaction half of a replacement: rows whose
// key is still wanted stay (their scope is the operator's earlier decision),
// rows whose key is not wanted are deleted, and wanted keys without a row are
// inserted at the requested scope.
//
// The SELECT result set is drained and closed BEFORE any DELETE/INSERT: pgx
// rejects a second statement while rows are open ("conn busy"), which silently
// turned every revoke into a rollback.
func replaceAccountGrantsPG(ctx context.Context, tx storage.Tx, tenantID, accountID uuid.UUID, grants []GrantKeyScope, grantedBy uuid.UUID) (GrantReplacement, error) {
	wanted := make(map[string]GrantKeyScope, len(grants))
	for _, grant := range grants {
		wanted[grant.Key] = grant
	}
	rows, err := tx.Query(ctx,
		`SELECT grant_id, permission_key, scope FROM permission_grants
		  WHERE tenant_id = $1 AND subject_type = $2 AND subject_id = $3
		  ORDER BY permission_key, scope, grant_id`,
		tenantID, PermissionSubjectAccount, accountID)
	if err != nil {
		return GrantReplacement{}, identityWriteError("list bot grants", err)
	}
	existing := make([]existingBotGrant, 0, 8)
	for rows.Next() {
		var row existingBotGrant
		if err := rows.Scan(&row.ID, &row.Key, &row.Scope); err != nil {
			rows.Close()
			return GrantReplacement{}, identityWriteError("scan bot grant", err)
		}
		existing = append(existing, row)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return GrantReplacement{}, identityWriteError("list bot grants", err)
	}
	kept := make(map[string]bool, len(grants))
	var revoked []GrantKeyScope
	for _, row := range existing {
		if _, keep := wanted[row.Key]; keep {
			kept[row.Key] = true
			continue
		}
		if _, err := tx.Exec(ctx,
			`DELETE FROM permission_grants WHERE tenant_id = $1 AND grant_id = $2`,
			tenantID, row.ID); err != nil {
			return GrantReplacement{}, identityWriteError("revoke bot grant", err)
		}
		revoked = append(revoked, GrantKeyScope{Key: row.Key, Scope: row.Scope})
	}
	var granted []GrantKeyScope
	for _, grant := range grants {
		if kept[grant.Key] {
			continue
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO permission_grants
			    (tenant_id, grant_id, subject_type, subject_id, permission_key, scope, granted_by)
			 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			tenantID, uuid.New(), PermissionSubjectAccount, accountID,
			grant.Key, grant.Scope, grantedBy); err != nil {
			return GrantReplacement{}, identityWriteError("grant bot permission", err)
		}
		granted = append(granted, grant)
	}
	sortGrantKeyScopes(revoked)
	sortGrantKeyScopes(granted)
	return GrantReplacement{Granted: granted, Revoked: revoked}, nil
}

// updateBotRecordPG applies the Bot document write inside the replacement
// transaction, with the same lifecycle CAS as UpdateBot plus a Profile CAS: a
// concurrent bot.bind rebind must not be reverted by the repair write.
func (s *Store) updateBotRecordPG(ctx context.Context, tx storage.Tx, record BotRecord, expectedArchived bool) (BotRecord, error) {
	oldAvatar, err := botAvatarBlobInTx(ctx, s.sqlite != nil, tx, record.TenantID, record.ID)
	if err != nil {
		return BotRecord{}, identityWriteError("update bot", err)
	}
	updated, err := scanBotRow(tx.QueryRow(ctx,
		`UPDATE bots
		    SET name = $3, profile_id = $4, model_kind = $5,
		        default_model = $6::jsonb, default_reasoning = $7,
		        media_models = $8::jsonb, harness = $9::jsonb, avatar = $10::jsonb,
		        archived = $11, updated_at = now()
		  WHERE tenant_id = $1 AND bot_id = $2 AND archived = $12
		    AND profile_id = $13
		    AND ($11 OR NOT archived)
		  RETURNING `+botRowColumns,
		record.TenantID, record.ID, record.Name, record.ProfileID, record.ModelKind,
		string(record.DefaultModel), record.DefaultReasoning, string(record.MediaModels),
		string(record.Harness), botAvatarArg(record.Avatar), record.Archived, expectedArchived,
		record.ProfileID))
	if err == nil {
		if err := syncIdentityResourceBlob(ctx, s.sqlite != nil, tx, record.TenantID,
			resourceTypeBot, record.ID, oldAvatar, botAvatarBlobID(record.Avatar)); err != nil {
			return BotRecord{}, identityWriteError("update bot", err)
		}
		return updated, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return BotRecord{}, identityWriteError("update bot", err)
	}
	var exists bool
	if existsErr := tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM bots WHERE tenant_id = $1 AND bot_id = $2)`,
		record.TenantID, record.ID).Scan(&exists); existsErr != nil {
		return BotRecord{}, identityWriteError("update bot", existsErr)
	}
	if !exists {
		return BotRecord{}, identityWriteError("update bot", ErrNotFound)
	}
	return BotRecord{}, conflictIdentity("update bot", "lifecycle changed concurrently (archived=%v)", expectedArchived)
}

func normalizeGrantKeyScopes(grants []GrantKeyScope) ([]GrantKeyScope, error) {
	seen := make(map[string]bool, len(grants))
	out := make([]GrantKeyScope, 0, len(grants))
	for _, raw := range grants {
		key := strings.TrimSpace(raw.Key)
		scope := strings.TrimSpace(raw.Scope)
		if err := validatePermissionGrantFields(key, scope); err != nil {
			return nil, err
		}
		if seen[key] {
			return nil, invalidIdentity("grant replacement", "permission key %q appears twice; a replacement names one scope per key", key)
		}
		seen[key] = true
		out = append(out, GrantKeyScope{Key: key, Scope: scope})
	}
	sortGrantKeyScopes(out)
	return out, nil
}

func sortGrantKeyScopes(grants []GrantKeyScope) {
	sort.Slice(grants, func(i, j int) bool {
		if grants[i].Key != grants[j].Key {
			return grants[i].Key < grants[j].Key
		}
		return grants[i].Scope < grants[j].Scope
	})
}
