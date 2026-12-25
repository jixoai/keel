package store

// SQLite half of the atomic Bot grant repair (see bot_grants.go). The tenant
// write transaction is exclusive (BEGIN IMMEDIATE on the tenant file), so it is
// the lock that serializes a concurrent bot create with the same Profile; the
// exclusivity counts still run without a LIMIT inside that transaction.

import (
	"context"
	"errors"
	"sort"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

func (b *sqliteBackend) createAccountGrants(ctx context.Context, tenantID, accountID uuid.UUID, grants []GrantKeyScope, grantedBy uuid.UUID) error {
	now := microsNow()
	return b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		for _, grant := range grants {
			if _, err := tx.Exec(ctx,
				`INSERT INTO permission_grants
				    (tenant_id, grant_id, subject_type, subject_id, permission_key, scope, granted_by, created_at)
				 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8)`,
				tenantID.String(), uuid.New().String(), PermissionSubjectAccount, accountID.String(),
				grant.Key, grant.Scope, grantedBy.String(), now); err != nil {
				return identityWriteError("create account grant", err)
			}
		}
		return nil
	})
}

func (b *sqliteBackend) updateBotWithGrantReplacement(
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
	var (
		updated     BotRecord
		replacement GrantReplacement
	)
	now := microsNow()
	err := b.withTenantWriteTx(ctx, record.TenantID, func(tx storage.Tx) error {
		var rawProfileAccount string
		if err := tx.QueryRow(ctx,
			`SELECT account_id FROM profiles WHERE tenant_id = ?1 AND profile_id = ?2`,
			record.TenantID.String(), record.ProfileID.String()).Scan(&rawProfileAccount); err != nil {
			return identityWriteError("lock profile", err)
		}
		lockedAccount, err := parseSQLiteUUID(rawProfileAccount)
		if err != nil {
			return err
		}
		if lockedAccount != accountID {
			return conflictIdentity("update bot", "profile owner changed concurrently")
		}

		var accountKind string
		if err := tx.QueryRow(ctx,
			`SELECT kind FROM accounts WHERE tenant_id = ?1 AND account_id = ?2`,
			record.TenantID.String(), accountID.String()).Scan(&accountKind); err != nil {
			return identityWriteError("read bot account", err)
		}
		var profileCount int
		if err := tx.QueryRow(ctx,
			`SELECT COUNT(*) FROM profiles WHERE tenant_id = ?1 AND account_id = ?2`,
			record.TenantID.String(), accountID.String()).Scan(&profileCount); err != nil {
			return identityWriteError("count bot profiles", err)
		}
		rows, err := tx.Query(ctx,
			`SELECT bot_id FROM bots WHERE tenant_id = ?1 AND profile_id = ?2 ORDER BY bot_id`,
			record.TenantID.String(), record.ProfileID.String())
		if err != nil {
			return identityWriteError("list bots for exclusivity", err)
		}
		var otherBotIDs []string
		hasTarget := false
		for rows.Next() {
			var botID string
			if err := rows.Scan(&botID); err != nil {
				rows.Close()
				return identityWriteError("scan exclusivity bot", err)
			}
			if botID == record.ID {
				hasTarget = true
				continue
			}
			otherBotIDs = append(otherBotIDs, botID)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return identityWriteError("list bots for exclusivity", err)
		}
		if !hasTarget {
			return identityWriteError("update bot", ErrNotFound)
		}
		var otherProfileIDs []uuid.UUID
		if profileCount > 1 {
			profileRows, err := tx.Query(ctx,
				`SELECT profile_id FROM profiles
				  WHERE tenant_id = ?1 AND account_id = ?2 AND profile_id <> ?3
				  ORDER BY profile_id`,
				record.TenantID.String(), accountID.String(), record.ProfileID.String())
			if err != nil {
				return identityWriteError("list profiles for exclusivity", err)
			}
			for profileRows.Next() {
				var rawProfile string
				if err := profileRows.Scan(&rawProfile); err != nil {
					profileRows.Close()
					return identityWriteError("scan exclusivity profile", err)
				}
				profileID, err := parseSQLiteUUID(rawProfile)
				if err != nil {
					profileRows.Close()
					return err
				}
				otherProfileIDs = append(otherProfileIDs, profileID)
			}
			profileRows.Close()
			if err := profileRows.Err(); err != nil {
				return identityWriteError("list profiles for exclusivity", err)
			}
		}
		if accountKind != "bot" || profileCount != 1 || len(otherBotIDs) > 0 {
			return &SharedProfileError{
				ProfileID: record.ProfileID, AccountID: accountID, AccountKind: accountKind,
				OtherBotIDs: otherBotIDs, OtherProfileIDs: otherProfileIDs,
			}
		}

		replacement, err = replaceAccountGrantsSQLite(ctx, tx, record.TenantID, accountID, grants, grantedBy, now)
		if err != nil {
			return err
		}
		oldAvatar, err := botAvatarBlobInTx(ctx, true, tx, record.TenantID, record.ID)
		if err != nil {
			return err
		}
		updated, err = scanBotSQLiteProfile(tx.QueryRow(ctx,
			`UPDATE bots
			    SET name = ?3, profile_id = ?4, model_kind = ?5,
			        default_model = ?6, default_reasoning = ?7, media_models = ?8, harness = ?9,
			        avatar = ?10, archived = ?11, updated_at = ?12
			  WHERE tenant_id = ?1 AND bot_id = ?2 AND archived = ?13
			    AND profile_id = ?14
			    AND (?11 = 1 OR archived = 0)
			  RETURNING `+botColumns,
			record.TenantID.String(), record.ID, record.Name, record.ProfileID.String(),
			record.ModelKind, string(record.DefaultModel), record.DefaultReasoning,
			string(record.MediaModels), string(record.Harness), sqliteAvatarArg(record.Avatar),
			sqliteBoolArg(record.Archived), now, sqliteBoolArg(expectedArchived),
			record.ProfileID.String()))
		if err == nil {
			return syncIdentityResourceBlob(ctx, true, tx, record.TenantID,
				resourceTypeBot, record.ID, oldAvatar, botAvatarBlobID(record.Avatar))
		}
		if !errors.Is(err, ErrNotFound) {
			return identityWriteError("update bot", err)
		}
		var exists int64
		if existsErr := tx.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM bots WHERE tenant_id = ?1 AND bot_id = ?2)`,
			record.TenantID.String(), record.ID).Scan(&exists); existsErr != nil {
			return identityWriteError("update bot", existsErr)
		}
		if exists == 0 {
			return identityWriteError("update bot", ErrNotFound)
		}
		return conflictIdentity("update bot", "lifecycle changed concurrently (archived=%v)", expectedArchived)
	})
	if err != nil {
		return BotRecord{}, GrantReplacement{}, err
	}
	return updated, replacement, nil
}

func replaceAccountGrantsSQLite(ctx context.Context, tx storage.Tx, tenantID, accountID uuid.UUID, grants []GrantKeyScope, grantedBy uuid.UUID, now int64) (GrantReplacement, error) {
	wanted := make(map[string]GrantKeyScope, len(grants))
	for _, grant := range grants {
		wanted[grant.Key] = grant
	}
	rows, err := tx.Query(ctx,
		`SELECT grant_id, permission_key, scope FROM permission_grants
		  WHERE tenant_id = ?1 AND subject_type = ?2 AND subject_id = ?3
		  ORDER BY permission_key, scope, grant_id`,
		tenantID.String(), PermissionSubjectAccount, accountID.String())
	if err != nil {
		return GrantReplacement{}, identityWriteError("list bot grants", err)
	}
	// Drain and close before mutating: the same open-result-set discipline as PG
	// keeps both drivers on one code shape.
	type existingGrant struct{ id, key, scope string }
	existing := make([]existingGrant, 0, 8)
	for rows.Next() {
		var row existingGrant
		if err := rows.Scan(&row.id, &row.key, &row.scope); err != nil {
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
		if _, keep := wanted[row.key]; keep {
			kept[row.key] = true
			continue
		}
		if _, err := tx.Exec(ctx,
			`DELETE FROM permission_grants WHERE tenant_id = ?1 AND grant_id = ?2`,
			tenantID.String(), row.id); err != nil {
			return GrantReplacement{}, identityWriteError("revoke bot grant", err)
		}
		revoked = append(revoked, GrantKeyScope{Key: row.key, Scope: row.scope})
	}
	var granted []GrantKeyScope
	for _, grant := range grants {
		if kept[grant.Key] {
			continue
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO permission_grants
			    (tenant_id, grant_id, subject_type, subject_id, permission_key, scope, granted_by, created_at)
			 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8)`,
			tenantID.String(), uuid.New().String(), PermissionSubjectAccount, accountID.String(),
			grant.Key, grant.Scope, grantedBy.String(), now); err != nil {
			return GrantReplacement{}, identityWriteError("grant bot permission", err)
		}
		granted = append(granted, grant)
	}
	sort.Slice(revoked, func(i, j int) bool { return revoked[i].Key < revoked[j].Key })
	sort.Slice(granted, func(i, j int) bool { return granted[i].Key < granted[j].Key })
	return GrantReplacement{Granted: granted, Revoked: revoked}, nil
}
