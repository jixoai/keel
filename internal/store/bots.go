// Bot persistence (change keel-bot-identity-access, A1).
//
// A bots row is tenant + a text handle + the columns the list/guard queries
// need + two JSON documents (default_model, harness). The documents are owned
// by internal/botteam; this layer only proves they are JSON and never imports
// the domain package (the architecture guard keeps that boundary).
package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// OwnerBotID is the seeded Owner Bot's product handle: the tenant's standing
// agent provisioned by cmd/keel's owner-bot bootstrap. The bootstrap and the
// device-root owner fallback must name the same Bot, so both read this constant
// rather than carrying a literal that can drift.
const OwnerBotID = "owner"

var (
	// ErrBotOwnsSandboxes reports a Bot delete refused because a Sandbox row
	// still names the Bot as its owner. owner_bot_id is a plain reference (no
	// FK), so deleting the Bot would leave the owner grant dangling.
	ErrBotOwnsSandboxes = errors.New("store: bot owns sandboxes")
	// ErrBotInTeamRoster reports a Bot delete refused because a TeamBot roster
	// still names the Bot; the team could no longer start.
	ErrBotInTeamRoster = errors.New("store: bot is named in a team roster")
)

// BotRecord is one stored bot row.
type BotRecord struct {
	TenantID uuid.UUID
	// ID is the stable bot handle (bots.bot_id).
	ID string
	// Name is the editable display name.
	Name string
	// ProfileID is the Profile that supplies Account and Role.
	ProfileID uuid.UUID
	// ModelKind is the bot's model working mode (text/image/decision/...).
	ModelKind string
	// DefaultModel is the provider/model JSON document.
	DefaultModel json.RawMessage
	// DefaultReasoning is the Bot's default thinking-level token ('' = unset).
	DefaultReasoning string
	// MediaModels is the optional per-family media model JSON document
	// ({"image":{...},"video":{...}}). An empty value is stored as '{}'.
	MediaModels json.RawMessage
	// Harness is the tools + context JSON document.
	Harness json.RawMessage
	// Avatar is the identity-mark JSON document (nil = not set).
	Avatar json.RawMessage
	// Archived marks a retired bot; the row stays for history and its sessions.
	Archived  bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// botAvatarArg passes the avatar document as a JSON parameter, or SQL NULL when
// the Bot has no avatar. An empty document is not a valid avatar, so it is
// deliberately not turned into '{}' here: NULL is the only "not set".
func botAvatarArg(avatar json.RawMessage) any {
	if len(avatar) == 0 {
		return nil
	}
	return string(avatar)
}

// botRowColumns is the Bot row projection every read/insert/update on
// PostgreSQL shares. The SQLite side has the same list (sqlite_identity.go
// botColumns); a column added to one and not the other is a drift the
// round-trip tests catch. The order MUST match scanBotRow.
const botRowColumns = `tenant_id, bot_id, name, profile_id, model_kind,
	   default_model, default_reasoning, media_models, harness, avatar,
	   archived, created_at, updated_at`

// CreateBot inserts a bot. A duplicate handle is ErrConflict, and so is a
// missing Profile (the composite FK is tenant-consistent). created=false is not
// an outcome: a create that does not insert is always an error.
//
// Test/legacy-only: this method does NOT take the Profile lock, so it must not
// be used for production creates. Production paths use CreateBotWithOwner
// (existing Profile; share-locks the Profile) or CreateBotWithAccountProfile
// (inline identity in one transaction); both serialize with the exclusive-profile
// grant replacement in UpdateBotWithGrantReplacement.
func (s *Store) CreateBot(ctx context.Context, record BotRecord) (BotRecord, error) {
	if s.identity != nil {
		return s.identity.createBot(ctx, record)
	}
	record = normalizeBotRecordDefaults(record)
	if err := validateBotRecord(record); err != nil {
		return BotRecord{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return BotRecord{}, identityWriteError("create bot", err)
	}
	defer tx.Rollback(ctx)
	created, err := scanBotRow(tx.QueryRow(ctx,
		`INSERT INTO bots
		    (tenant_id, bot_id, name, profile_id, model_kind, default_model,
		     default_reasoning, media_models, harness, avatar, archived)
		 VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8::jsonb, $9::jsonb, $10::jsonb, $11)
		 RETURNING `+botRowColumns,
		record.TenantID, record.ID, record.Name, record.ProfileID, record.ModelKind,
		string(record.DefaultModel), record.DefaultReasoning, string(record.MediaModels),
		string(record.Harness), botAvatarArg(record.Avatar), record.Archived))
	if err != nil {
		return BotRecord{}, identityWriteError("create bot", err)
	}
	if err := syncIdentityResourceBlob(ctx, s.sqlite != nil, tx, record.TenantID,
		resourceTypeBot, record.ID, uuid.Nil, botAvatarBlobID(record.Avatar)); err != nil {
		return BotRecord{}, identityWriteError("create bot", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return BotRecord{}, identityWriteError("create bot", err)
	}
	return created, nil
}

// CreateBotWithOwner inserts a Bot and its owner relation in one transaction
// (A4.2a §7). The owner account is the one named by the Bot's Profile; the
// relation is what single-resource Bot routes authorize against. A failure
// leaves neither row behind, so no Bot can exist without an owner.
func (s *Store) CreateBotWithOwner(ctx context.Context, record BotRecord, ownerAccountID, createdBy uuid.UUID) (BotRecord, error) {
	if s.identity != nil {
		return s.identity.createBotWithOwner(ctx, record, ownerAccountID, createdBy)
	}
	record = normalizeBotRecordDefaults(record)
	if err := validateBotRecord(record); err != nil {
		return BotRecord{}, err
	}
	if ownerAccountID == uuid.Nil || createdBy == uuid.Nil {
		return BotRecord{}, invalidIdentity("create bot", "owner and creator accounts are required")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return BotRecord{}, identityWriteError("create bot", err)
	}
	defer tx.Rollback(ctx)
	// The handler decided ownerAccountID from an earlier read. Re-read the
	// profile under a share lock so a concurrent profile rebind either commits
	// before this check (we see it and refuse) or waits until this transaction
	// ends (then it moves the new bot too).
	profileAccount, err := lockProfileAccount(ctx, tx, record.TenantID, record.ProfileID)
	if err != nil {
		return BotRecord{}, err
	}
	if profileAccount != ownerAccountID {
		return BotRecord{}, conflictIdentity("create bot", "profile owner changed concurrently")
	}
	created, err := scanBotRow(tx.QueryRow(ctx,
		`INSERT INTO bots
		    (tenant_id, bot_id, name, profile_id, model_kind, default_model,
		     default_reasoning, media_models, harness, avatar, archived)
		 VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8::jsonb, $9::jsonb, $10::jsonb, $11)
		 RETURNING `+botRowColumns,
		record.TenantID, record.ID, record.Name, record.ProfileID, record.ModelKind,
		string(record.DefaultModel), record.DefaultReasoning, string(record.MediaModels),
		string(record.Harness), botAvatarArg(record.Avatar), record.Archived))
	if err != nil {
		return BotRecord{}, identityWriteError("create bot", err)
	}
	if err := syncIdentityResourceBlob(ctx, s.sqlite != nil, tx, record.TenantID,
		resourceTypeBot, record.ID, uuid.Nil, botAvatarBlobID(record.Avatar)); err != nil {
		return BotRecord{}, identityWriteError("create bot", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO resource_relations
		    (tenant_id, resource_type, resource_id, relation, subject_type, subject_id, created_by)
		 VALUES ($1, 'bot', $2, $3, $4, $5, $6)
		 ON CONFLICT (tenant_id, resource_type, resource_id, relation, subject_type, subject_id)
		 DO NOTHING`,
		record.TenantID, created.ID, RelationOwner, RelationSubjectAccount,
		ownerAccountID.String(), createdBy); err != nil {
		return BotRecord{}, identityWriteError("create bot owner relation", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return BotRecord{}, identityWriteError("create bot", err)
	}
	return created, nil
}

// CreateBotWithAccountProfile is the one-flow Bot identity create: the Bot
// account, its persona Role, the Profile binding them, the Bot and the owner
// relation are inserted in one transaction. Either every row lands or none
// does, so a failed create can never leave a duplicate account or an orphan
// Profile behind.
//
// The caller owns the business validation (the account is kind `bot`, the
// persona is Markdown); this layer proves the ids line up and the records are
// storable.
func (s *Store) CreateBotWithAccountProfile(
	ctx context.Context,
	account AccountRecord,
	role RoleRecord,
	profile ProfileRecord,
	bot BotRecord,
	createdBy uuid.UUID,
) (BotRecord, error) {
	if s.identity != nil {
		return s.identity.createBotWithAccountProfile(ctx, account, role, profile, bot, createdBy)
	}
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
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return BotRecord{}, identityWriteError("create bot identity", err)
	}
	defer tx.Rollback(ctx)
	if _, err := scanAccountRow(tx.QueryRow(ctx,
		`INSERT INTO accounts
		    (tenant_id, account_id, username, display_name, kind, password_hash, is_super_admin)
		 VALUES ($1, $2, $3, $4, $5, NULL, false)
		 RETURNING tenant_id, account_id, username, display_name, kind,
		           COALESCE(password_hash, ''), is_super_admin, disabled_at,
		           created_at, updated_at`,
		account.TenantID, account.ID, account.Username, account.DisplayName, account.Kind)); err != nil {
		return BotRecord{}, identityWriteError("create bot account", err)
	}
	detail, _ := json.Marshal(map[string]any{
		"username": account.Username,
		"kind":     account.Kind,
		"via":      "bot.create",
	})
	if _, err := tx.Exec(ctx,
		`INSERT INTO auth_events (tenant_id, account_id, actor_account_id, kind, result, detail)
		 VALUES ($1, $2, $3, $4, $5, $6::jsonb)`,
		account.TenantID, account.ID, createdBy, AuthEventAccountCreated, AuthResultOK, detail); err != nil {
		return BotRecord{}, identityWriteError("audit bot account create", err)
	}
	if _, err := scanRoleRow(tx.QueryRow(ctx,
		`INSERT INTO roles (tenant_id, role_id, name, instruction)
		 VALUES ($1, $2, $3, $4)
		 RETURNING tenant_id, role_id, name, instruction, created_at, updated_at`,
		role.TenantID, role.ID, role.Name, role.Instruction)); err != nil {
		return BotRecord{}, identityWriteError("create bot persona", err)
	}
	if _, err := scanProfileRow(tx.QueryRow(ctx,
		`INSERT INTO profiles (tenant_id, profile_id, account_id, role_id)
		 VALUES ($1, $2, $3, $4)
		 RETURNING tenant_id, profile_id, account_id, role_id, created_at, updated_at`,
		profile.TenantID, profile.ID, profile.AccountID, profile.RoleID)); err != nil {
		return BotRecord{}, identityWriteError("create bot profile", err)
	}
	created, err := scanBotRow(tx.QueryRow(ctx,
		`INSERT INTO bots
		    (tenant_id, bot_id, name, profile_id, model_kind, default_model,
		     default_reasoning, media_models, harness, avatar, archived)
		 VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8::jsonb, $9::jsonb, $10::jsonb, false)
		 RETURNING `+botRowColumns,
		bot.TenantID, bot.ID, bot.Name, bot.ProfileID, bot.ModelKind,
		string(bot.DefaultModel), bot.DefaultReasoning, string(bot.MediaModels),
		string(bot.Harness), botAvatarArg(bot.Avatar)))
	if err != nil {
		return BotRecord{}, identityWriteError("create bot", err)
	}
	if err := syncIdentityResourceBlob(ctx, s.sqlite != nil, tx, bot.TenantID,
		resourceTypeBot, bot.ID, uuid.Nil, botAvatarBlobID(bot.Avatar)); err != nil {
		return BotRecord{}, identityWriteError("create bot", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO resource_relations
		    (tenant_id, resource_type, resource_id, relation, subject_type, subject_id, created_by)
		 VALUES ($1, 'bot', $2, $3, $4, $5, $6)
		 ON CONFLICT (tenant_id, resource_type, resource_id, relation, subject_type, subject_id)
		 DO NOTHING`,
		bot.TenantID, created.ID, RelationOwner, RelationSubjectAccount,
		account.ID.String(), createdBy); err != nil {
		return BotRecord{}, identityWriteError("create bot owner relation", err)
	}
	// The creator also owns what it just created. `bot.manage` is owner-tier
	// (manage -> owner relation), so without this tuple a non-super-admin
	// creator could create the Bot but could not read it, manage it or issue
	// its first key. The owner is still the Profile's account; this second
	// tuple grants the creator the same full control.
	if createdBy != account.ID {
		if _, err := tx.Exec(ctx,
			`INSERT INTO resource_relations
			    (tenant_id, resource_type, resource_id, relation, subject_type, subject_id, created_by)
			 VALUES ($1, 'bot', $2, $3, $4, $5, $6)
			 ON CONFLICT (tenant_id, resource_type, resource_id, relation, subject_type, subject_id)
			 DO NOTHING`,
			bot.TenantID, created.ID, RelationOwner, RelationSubjectAccount,
			createdBy.String(), createdBy); err != nil {
			return BotRecord{}, identityWriteError("create bot creator relation", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return BotRecord{}, identityWriteError("create bot", err)
	}
	return created, nil
}

// UpdateBotWithOwner replaces a Bot's editable content and moves its owner
// relation in the same transaction (Profile rebind). newOwner/oldOwner are
// zero when the Profile did not change. A stale CAS or a relation failure rolls
// the whole write back, so the Bot never reports a new owner it does not have.
func (s *Store) UpdateBotWithOwner(ctx context.Context, record BotRecord, expectedArchived bool, newOwner, oldOwner, actor uuid.UUID) (BotRecord, error) {
	if s.identity != nil {
		return s.identity.updateBotWithOwner(ctx, record, expectedArchived, newOwner, oldOwner, actor)
	}
	record = normalizeBotRecordDefaults(record)
	if err := validateBotRecord(record); err != nil {
		return BotRecord{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return BotRecord{}, identityWriteError("update bot", err)
	}
	defer tx.Rollback(ctx)
	if newOwner != uuid.Nil {
		// Same lock/check as CreateBotWithOwner: the new owner came from an
		// earlier profile read, and a concurrent rebind must not leave this Bot
		// pointing at an account its profile no longer names.
		profileAccount, err := lockProfileAccount(ctx, tx, record.TenantID, record.ProfileID)
		if err != nil {
			return BotRecord{}, err
		}
		if profileAccount != newOwner {
			return BotRecord{}, conflictIdentity("update bot", "profile owner changed concurrently")
		}
	}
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
		    AND ($11 OR NOT archived)
		  RETURNING `+botRowColumns,
		record.TenantID, record.ID, record.Name, record.ProfileID, record.ModelKind,
		string(record.DefaultModel), record.DefaultReasoning, string(record.MediaModels),
		string(record.Harness), botAvatarArg(record.Avatar), record.Archived, expectedArchived))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			// Distinguish "no such bot" from "the lifecycle bit moved first".
			if _, existsErr := s.GetBot(ctx, record.TenantID, record.ID); existsErr != nil {
				return BotRecord{}, existsErr
			}
			return BotRecord{}, conflictIdentity("update bot", "lifecycle changed concurrently (archived=%v)", expectedArchived)
		}
		return BotRecord{}, identityWriteError("update bot", err)
	}
	if err := syncIdentityResourceBlob(ctx, s.sqlite != nil, tx, record.TenantID,
		resourceTypeBot, record.ID, oldAvatar, botAvatarBlobID(record.Avatar)); err != nil {
		return BotRecord{}, identityWriteError("update bot", err)
	}
	if newOwner != uuid.Nil && newOwner != oldOwner {
		if _, err := tx.Exec(ctx,
			`INSERT INTO resource_relations
			    (tenant_id, resource_type, resource_id, relation, subject_type, subject_id, created_by)
			 VALUES ($1, 'bot', $2, $3, $4, $5, $6)
			 ON CONFLICT (tenant_id, resource_type, resource_id, relation, subject_type, subject_id)
			 DO NOTHING`,
			record.TenantID, updated.ID, RelationOwner, RelationSubjectAccount,
			newOwner.String(), actor); err != nil {
			return BotRecord{}, identityWriteError("update bot owner relation", err)
		}
		if oldOwner != uuid.Nil {
			if _, err := tx.Exec(ctx,
				`DELETE FROM resource_relations
				  WHERE tenant_id = $1 AND resource_type = 'bot' AND resource_id = $2
				    AND relation = $3 AND subject_type = $4 AND subject_id = $5`,
				record.TenantID, updated.ID, RelationOwner, RelationSubjectAccount,
				oldOwner.String()); err != nil {
				return BotRecord{}, identityWriteError("delete stale bot owner relation", err)
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return BotRecord{}, identityWriteError("update bot", err)
	}
	return updated, nil
}

// GetBot reads one bot. Another tenant's bot is ErrNotFound.
func (s *Store) GetBot(ctx context.Context, tenantID uuid.UUID, botID string) (BotRecord, error) {
	if s.identity != nil {
		return s.identity.getBot(ctx, tenantID, botID)
	}
	botID = strings.TrimSpace(botID)
	if tenantID == uuid.Nil || botID == "" {
		return BotRecord{}, invalidIdentity("get bot", "tenant and bot ids are required")
	}
	record, err := scanBotRow(s.pool.QueryRow(ctx,
		`SELECT `+botRowColumns+` FROM bots WHERE tenant_id = $1 AND bot_id = $2`, tenantID, botID))
	if err != nil {
		return BotRecord{}, identityWriteError("get bot", err)
	}
	return record, nil
}

// ListBots returns up to limit bots ordered by handle. Archived bots are
// excluded unless includeArchived is true.
func (s *Store) ListBots(ctx context.Context, tenantID uuid.UUID, includeArchived bool, limit int) ([]BotRecord, error) {
	if s.identity != nil {
		return s.identity.listBots(ctx, tenantID, includeArchived, limit)
	}
	if tenantID == uuid.Nil {
		return nil, invalidIdentity("list bots", "tenant id is required")
	}
	rows, err := s.pool.Query(ctx,
		`SELECT `+botRowColumns+` FROM bots
		  WHERE tenant_id = $1 AND ($2 OR NOT archived)
		  ORDER BY bot_id
		  LIMIT $3`, tenantID, includeArchived, identityListLimit(limit))
	if err != nil {
		return nil, identityWriteError("list bots", err)
	}
	defer rows.Close()
	out := make([]BotRecord, 0, 8)
	for rows.Next() {
		record, err := scanBotRow(rows)
		if err != nil {
			return nil, identityWriteError("scan bot", err)
		}
		out = append(out, record)
	}
	if err := rows.Err(); err != nil {
		return nil, identityWriteError("list bots", err)
	}
	return out, nil
}

// UpdateBot replaces a bot's editable content. expectedArchived is the
// lifecycle bit the caller read: a concurrent archive turns the write into
// ErrConflict instead of silently resurrecting the bot. A bot can be archived
// through this call but never unarchived by it; ArchiveBot is the one-way
// lifecycle write.
func (s *Store) UpdateBot(ctx context.Context, record BotRecord, expectedArchived bool) (BotRecord, error) {
	if s.identity != nil {
		return s.identity.updateBot(ctx, record, expectedArchived)
	}
	record = normalizeBotRecordDefaults(record)
	if err := validateBotRecord(record); err != nil {
		return BotRecord{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return BotRecord{}, identityWriteError("update bot", err)
	}
	defer tx.Rollback(ctx)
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
		    AND ($11 OR NOT archived)
		  RETURNING `+botRowColumns,
		record.TenantID, record.ID, record.Name, record.ProfileID, record.ModelKind,
		string(record.DefaultModel), record.DefaultReasoning, string(record.MediaModels),
		string(record.Harness), botAvatarArg(record.Avatar), record.Archived, expectedArchived))
	if err != nil {
		if !errors.Is(err, ErrNotFound) {
			return BotRecord{}, identityWriteError("update bot", err)
		}
		// Distinguish "no such bot" from "the lifecycle bit moved first".
		if _, existsErr := s.GetBot(ctx, record.TenantID, record.ID); existsErr != nil {
			return BotRecord{}, existsErr
		}
		return BotRecord{}, conflictIdentity("update bot", "lifecycle changed concurrently (archived=%v)", expectedArchived)
	}
	if err := syncIdentityResourceBlob(ctx, s.sqlite != nil, tx, record.TenantID,
		resourceTypeBot, record.ID, oldAvatar, botAvatarBlobID(record.Avatar)); err != nil {
		return BotRecord{}, identityWriteError("update bot", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return BotRecord{}, identityWriteError("update bot", err)
	}
	return updated, nil
}

// ArchiveBot marks a bot archived. It is idempotent: archiving an already
// archived bot reports success. Existing sessions are kept; new sessions are
// A4's rule.
func (s *Store) ArchiveBot(ctx context.Context, tenantID uuid.UUID, botID string) error {
	if s.identity != nil {
		return s.identity.archiveBot(ctx, tenantID, botID)
	}
	botID = strings.TrimSpace(botID)
	if tenantID == uuid.Nil || botID == "" {
		return invalidIdentity("archive bot", "tenant and bot ids are required")
	}
	tag, err := s.pool.Exec(ctx,
		`UPDATE bots SET archived = true, updated_at = now()
		  WHERE tenant_id = $1 AND bot_id = $2`, tenantID, botID)
	if err != nil {
		return identityWriteError("archive bot", err)
	}
	if tag.RowsAffected() > 0 {
		return nil
	}
	if _, err := s.GetBot(ctx, tenantID, botID); err != nil {
		return err
	}
	return nil
}

// DeleteBot removes a Bot row and everything that hangs off its lifecycle: the
// Bot's resource relations (owner/viewer/editor), the schema-cascaded API keys,
// project memberships and Bot sandbox grants, and the image avatar blob
// reference (released only when no other identity document still names it).
// Sessions are deliberately not deleted: sessions.bot_id has no FK and the
// identity contract keeps history after a Bot is removed. The Profile and Role
// stay; once the Bot row is gone the existing profile/role deletes work.
//
// It refuses while the Bot still owns a Sandbox or is named by a TeamBot
// roster, and writes nothing in that case. The HTTP edge owns authorization
// (bot.manage plus the owner relation); this layer checks the tenant-scoped
// rows.
func (s *Store) DeleteBot(ctx context.Context, tenantID uuid.UUID, botID string) error {
	if s.identity != nil {
		return s.identity.deleteBot(ctx, tenantID, botID)
	}
	botID = strings.TrimSpace(botID)
	if tenantID == uuid.Nil || botID == "" {
		return invalidIdentity("delete bot", "tenant and bot ids are required")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return identityWriteError("delete bot", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	// Lock the Bot row first so a concurrent delete/update serializes; no row
	// is ErrNotFound rather than a silent no-op.
	var one int
	if err := tx.QueryRow(ctx,
		`SELECT 1 FROM bots WHERE tenant_id = $1 AND bot_id = $2 FOR UPDATE`,
		tenantID, botID).Scan(&one); err != nil {
		return identityWriteError("delete bot", err)
	}
	var ownedSandboxes int
	if err := tx.QueryRow(ctx,
		`SELECT COUNT(*) FROM sandboxes WHERE tenant_id = $1 AND owner_bot_id = $2`,
		tenantID, botID).Scan(&ownedSandboxes); err != nil {
		return identityWriteError("delete bot", err)
	}
	if ownedSandboxes > 0 {
		return identityWriteError("delete bot",
			fmt.Errorf("%w: %d sandbox(es) still name %s as owner", ErrBotOwnsSandboxes, ownedSandboxes, botID))
	}
	var rosters int
	if err := tx.QueryRow(ctx,
		`SELECT COUNT(*) FROM team_bots tb
		  WHERE tb.tenant_id = $1
		    AND jsonb_typeof(tb.roster) = 'array'
		    AND EXISTS (
		        SELECT 1 FROM jsonb_array_elements(tb.roster) AS entry
		         WHERE entry->>'botId' = $2)`, tenantID, botID).Scan(&rosters); err != nil {
		return identityWriteError("delete bot", err)
	}
	if rosters > 0 {
		return identityWriteError("delete bot",
			fmt.Errorf("%w: %d team roster(s) still name %s", ErrBotInTeamRoster, rosters, botID))
	}
	if s.botDeleteGuardLocked != nil {
		// Test seam: the Bot row lock is held and both guard reads are done.
		// A concurrency test can drive a sandbox/roster writer here.
		s.botDeleteGuardLocked()
	}
	oldAvatar, err := botAvatarBlobInTx(ctx, false, tx, tenantID, botID)
	if err != nil {
		return identityWriteError("delete bot", err)
	}
	if _, err := tx.Exec(ctx,
		`DELETE FROM resource_relations
		  WHERE tenant_id = $1 AND resource_type = 'bot' AND resource_id = $2`,
		tenantID, botID); err != nil {
		return identityWriteError("delete bot", err)
	}
	tag, err := tx.Exec(ctx,
		`DELETE FROM bots WHERE tenant_id = $1 AND bot_id = $2`, tenantID, botID)
	if err != nil {
		return identityWriteError("delete bot", err)
	}
	if tag.RowsAffected() == 0 {
		return identityWriteError("delete bot", ErrNotFound)
	}
	if err := syncIdentityResourceBlob(ctx, false, tx, tenantID, resourceTypeBot, botID, oldAvatar, uuid.Nil); err != nil {
		return identityWriteError("delete bot", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return identityWriteError("delete bot", err)
	}
	return nil
}

// lockProfileAccount reads a profile's account under a share lock. The owner a
// caller wants to write came from an earlier profile read; this lock plus the
// equality check in the caller closes the window where a concurrent profile
// rebind commits between that read and the bot write.
func lockProfileAccount(ctx context.Context, tx storage.Tx, tenantID, profileID uuid.UUID) (uuid.UUID, error) {
	var accountID uuid.UUID
	if err := tx.QueryRow(ctx,
		`SELECT account_id FROM profiles
		  WHERE tenant_id = $1 AND profile_id = $2
		  FOR SHARE`, tenantID, profileID).Scan(&accountID); err != nil {
		return uuid.Nil, identityWriteError("lock profile", err)
	}
	return accountID, nil
}

func validateBotRecord(record BotRecord) error {
	switch {
	case record.TenantID == uuid.Nil:
		return invalidIdentity("bot", "tenant id is required")
	case strings.TrimSpace(record.ID) == "":
		return invalidIdentity("bot", "bot id is required")
	case strings.TrimSpace(record.Name) == "":
		return invalidIdentity("bot", "name is required")
	case record.ProfileID == uuid.Nil:
		return invalidIdentity("bot", "profile id is required")
	case strings.TrimSpace(record.ModelKind) == "":
		return invalidIdentity("bot", "model kind is required")
	case len(record.DefaultModel) == 0 || !json.Valid(record.DefaultModel):
		return invalidIdentity("bot", "default model is not valid JSON")
	case len(record.MediaModels) == 0 || !json.Valid(record.MediaModels):
		return invalidIdentity("bot", "media models is not valid JSON")
	case !isJSONObject(record.MediaModels):
		// The document is a map of media families. JSON null is valid JSON but
		// hides every reference from the JSON path queries, including the
		// provider-deletion protection; refuse it instead of persisting a
		// document the rest of the system cannot read.
		return invalidIdentity("bot", "media models must be a JSON object")
	case len(record.Harness) == 0 || !json.Valid(record.Harness):
		return invalidIdentity("bot", "harness is not valid JSON")
	case len(record.Avatar) > 0 && !json.Valid(record.Avatar):
		return invalidIdentity("bot", "avatar is not valid JSON")
	}
	return nil
}

// isJSONObject reports whether raw is a JSON object. json.Valid already passed;
// this rejects the scalar/array forms, JSON null in particular.
func isJSONObject(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) >= 2 && trimmed[0] == '{' && trimmed[len(trimmed)-1] == '}'
}

// normalizeBotRecordDefaults fills the columns a caller may omit with their
// stored "unset" documents. It runs in every create/update entry point so both
// dialects write the same bytes ('{}') instead of NULL/empty distinctions.
func normalizeBotRecordDefaults(record BotRecord) BotRecord {
	if len(record.MediaModels) == 0 {
		record.MediaModels = json.RawMessage(`{}`)
	}
	return record
}

func scanBotRow(row rowScanner) (BotRecord, error) {
	var (
		record       BotRecord
		defaultModel []byte
		mediaModels  []byte
		harness      []byte
		avatar       []byte
	)
	err := row.Scan(&record.TenantID, &record.ID, &record.Name, &record.ProfileID,
		&record.ModelKind, &defaultModel, &record.DefaultReasoning, &mediaModels, &harness, &avatar,
		&record.Archived, &record.CreatedAt, &record.UpdatedAt)
	record.DefaultModel = json.RawMessage(defaultModel)
	record.MediaModels = json.RawMessage(mediaModels)
	record.Harness = json.RawMessage(harness)
	record.Avatar = json.RawMessage(avatar)
	return record, err
}

// ProviderReference names one Bot that references a model provider instance.
// It is what a refused provider removal reports so the caller can offer
// "repoint that Bot first, or disable the provider instead".
type ProviderReference struct {
	// Kind is the referencing document's domain (always "bot" now; the field
	// stays for the settings API's stable wire shape).
	Kind string
	// ID is the Bot handle.
	ID string
	// Name is the Bot's display name.
	Name string
	// Field is the document field carrying the reference: "defaultModel",
	// "media.image" or "media.video".
	Field string
}

// ProvidersReferencingProvider lists the tenant's Bots whose default model or
// media model names providerID. It is the read behind the provider registry's
// deletion protection: a provider a Bot still points at is not removable, and
// the refusal names every field that points at it. An archived Bot still
// counts: it is restorable and its next session would resolve the missing
// provider.
//
// One Bot can appear more than once (same provider referenced by defaultModel
// and media.video): each row is one field, which is what the operator has to
// repoint. The UNION ALL keeps the scan in one statement so the ordered list
// is stable.
func (s *Store) ProvidersReferencingProvider(ctx context.Context, tenantID uuid.UUID, providerID string) ([]ProviderReference, error) {
	if s.identity != nil {
		return s.identity.providersReferencingProvider(ctx, tenantID, providerID)
	}
	rows, err := s.pool.Query(ctx,
		`SELECT reference.kind, reference.id, reference.name, reference.field
		   FROM (
		        SELECT 'bot'::text AS kind, bot_id AS id, name, 'defaultModel'::text AS field
		          FROM bots
		         WHERE tenant_id = $1 AND (default_model->>'providerId') = $2
		        UNION ALL
		        SELECT 'bot', bot_id, name, 'media.image'
		          FROM bots
		         WHERE tenant_id = $1 AND (media_models->'image'->>'providerId') = $2
		        UNION ALL
		        SELECT 'bot', bot_id, name, 'media.video'
		          FROM bots
		         WHERE tenant_id = $1 AND (media_models->'video'->>'providerId') = $2
		       ) AS reference
		  ORDER BY reference.kind, reference.id, reference.field`, tenantID, providerID)
	if err != nil {
		return nil, fmt.Errorf("store: providers referencing provider: %w", err)
	}
	defer rows.Close()
	out := make([]ProviderReference, 0)
	for rows.Next() {
		var reference ProviderReference
		if err := rows.Scan(&reference.Kind, &reference.ID, &reference.Name, &reference.Field); err != nil {
			return nil, fmt.Errorf("store: scan provider reference: %w", err)
		}
		out = append(out, reference)
	}
	return out, rows.Err()
}
