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

	return s.sqlite.createBot(ctx, record)

}

// CreateBotWithOwner inserts a Bot and its owner relation in one transaction
// (A4.2a §7). The owner account is the one named by the Bot's Profile; the
// relation is what single-resource Bot routes authorize against. A failure
// leaves neither row behind, so no Bot can exist without an owner.
func (s *Store) CreateBotWithOwner(ctx context.Context, record BotRecord, ownerAccountID, createdBy uuid.UUID) (BotRecord, error) {

	return s.sqlite.createBotWithOwner(ctx, record, ownerAccountID, createdBy)

	// The handler decided ownerAccountID from an earlier read. Re-read the
	// profile under a share lock so a concurrent profile rebind either commits
	// before this check (we see it and refuse) or waits until this transaction
	// ends (then it moves the new bot too).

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

	return s.sqlite.createBotWithAccountProfile(ctx, account, role, profile, bot, createdBy)

	// The creator also owns what it just created. `bot.manage` is owner-tier
	// (manage -> owner relation), so without this tuple a non-super-admin
	// creator could create the Bot but could not read it, manage it or issue
	// its first key. The owner is still the Profile's account; this second
	// tuple grants the creator the same full control.

}

// UpdateBotWithOwner replaces a Bot's editable content and moves its owner
// relation in the same transaction (Profile rebind). newOwner/oldOwner are
// zero when the Profile did not change. A stale CAS or a relation failure rolls
// the whole write back, so the Bot never reports a new owner it does not have.
func (s *Store) UpdateBotWithOwner(ctx context.Context, record BotRecord, expectedArchived bool, newOwner, oldOwner, actor uuid.UUID) (BotRecord, error) {

	return s.sqlite.updateBotWithOwner(ctx, record, expectedArchived, newOwner, oldOwner, actor)

	// Same lock/check as CreateBotWithOwner: the new owner came from an
	// earlier profile read, and a concurrent rebind must not leave this Bot
	// pointing at an account its profile no longer names.

	// Distinguish "no such bot" from "the lifecycle bit moved first".

}

// GetBot reads one bot. Another tenant's bot is ErrNotFound.
func (s *Store) GetBot(ctx context.Context, tenantID uuid.UUID, botID string) (BotRecord, error) {

	return s.sqlite.getBot(ctx, tenantID, botID)

}

// ListBots returns up to limit bots ordered by handle. Archived bots are
// excluded unless includeArchived is true.
func (s *Store) ListBots(ctx context.Context, tenantID uuid.UUID, includeArchived bool, limit int) ([]BotRecord, error) {

	return s.sqlite.listBots(ctx, tenantID, includeArchived, limit)

}

// UpdateBot replaces a bot's editable content. expectedArchived is the
// lifecycle bit the caller read: a concurrent archive turns the write into
// ErrConflict instead of silently resurrecting the bot. A bot can be archived
// through this call but never unarchived by it; ArchiveBot is the one-way
// lifecycle write.
func (s *Store) UpdateBot(ctx context.Context, record BotRecord, expectedArchived bool) (BotRecord, error) {

	return s.sqlite.updateBot(ctx, record, expectedArchived)

	// Distinguish "no such bot" from "the lifecycle bit moved first".

}

// ArchiveBot marks a bot archived. It is idempotent: archiving an already
// archived bot reports success. Existing sessions are kept; new sessions are
// A4's rule.
func (s *Store) ArchiveBot(ctx context.Context, tenantID uuid.UUID, botID string) error {

	return s.sqlite.archiveBot(ctx, tenantID, botID)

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

	return s.sqlite.deleteBot(ctx, tenantID, botID)

	// Lock the Bot row first so a concurrent delete/update serializes; no row
	// is ErrNotFound rather than a silent no-op.

	// Test seam: the Bot row lock is held and both guard reads are done.
	// A concurrency test can drive a sandbox/roster writer here.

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

	return s.sqlite.providersReferencingProvider(ctx, tenantID, providerID)

}
