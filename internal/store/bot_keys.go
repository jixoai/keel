// Bot API keys (change keel-bot-identity-access, A1).
//
// A key binds to one (account, bot) pair. Only the SHA-256 hash and a display
// prefix are stored; the plaintext exists once, in the issue response A2 will
// build, and is never stored, logged or recoverable. The global unique hash
// index is the lookup path: a request presents a key before its tenant is
// known, so LookupBotAPIKey deliberately runs on the operator pool (bypass
// marker), exactly like LookupAPIKey.
package store

import (
	"context"
	"crypto/sha256"
	"encoding/json"

	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// BotAPIKey is one credential's metadata. The hash never leaves the database
// through this type; the prefix is the only part of the plaintext that
// survives.
type BotAPIKey struct {
	TenantID   uuid.UUID
	KeyID      uuid.UUID
	Prefix     string
	AccountID  uuid.UUID
	BotID      string
	Label      string
	CreatedAt  time.Time
	UpdatedAt  time.Time
	RevokedAt  *time.Time
	LastUsedAt *time.Time
}

// BotAPIKeyHash is the lookup identity of a plaintext bot key.
func BotAPIKeyHash(plaintext string) []byte {
	sum := sha256.Sum256([]byte(plaintext))
	return sum[:]
}

// CreateBotAPIKey persists one key hash and returns the stored metadata. The
// caller generated and returned the plaintext; this method never sees it.
func (s *Store) CreateBotAPIKey(ctx context.Context, tenantID, keyID uuid.UUID, hash []byte,
	prefix string, accountID uuid.UUID, botID, label string) (BotAPIKey, error) {

	return s.sqlite.createBotAPIKey(ctx, tenantID, keyID, hash, prefix, accountID, botID, label)

}

// LookupBotAPIKey resolves a key hash to its live credential. A revoked key is
// ErrNotFound, exactly like an unknown one: the caller answers 401 either way
// and must not leak which happened. A2 adds the account-disabled and
// bot-archived checks; the store only answers "is this a live credential row?".
func (s *Store) LookupBotAPIKey(ctx context.Context, hash []byte) (BotAPIKey, error) {

	return s.sqlite.lookupBotAPIKey(ctx, hash)

}

// RevokeBotAPIKey marks a key revoked. It is idempotent: an already-revoked key
// keeps its first revocation time and reports success.
func (s *Store) RevokeBotAPIKey(ctx context.Context, tenantID, keyID uuid.UUID) error {

	return s.sqlite.revokeBotAPIKey(ctx, tenantID, keyID)

}

// RevokeBotAPIKeyAudited revokes a key and records `bot_key.revoked` in one
// transaction (change keel-admin-parity). The row is locked first and the
// event is written only when this call actually moved revoked_at, so two
// concurrent DELETEs serialize on one row and the loser neither rewrites the
// timestamp nor appends a second event. A failure after the revoke leaves the
// row unrevoked and the event unwritten: a retried DELETE redoes both, instead
// of short-circuiting on a state whose audit row is missing.
func (s *Store) RevokeBotAPIKeyAudited(ctx context.Context, tenantID, keyID, actor uuid.UUID) (BotAPIKey, error) {

	return s.sqlite.revokeBotAPIKeyAudited(ctx, tenantID, keyID, actor)

}

// insertBotKeyEvent writes one bot_key.issued / bot_key.revoked audit row. It
// mirrors accesswire.Auditor.BotKey: the same detail keys (key_id, key_prefix,
// bot_id, label, action) so the records page renders both paths identically.
func insertBotKeyEvent(ctx context.Context, tx storage.Executor, key BotAPIKey, actor uuid.UUID, action string) error {
	kind := AuthEventBotKeyIssued
	if action == "revoke" {
		kind = AuthEventBotKeyRevoked
	}
	detail, _ := json.Marshal(map[string]any{
		"key_id":     key.KeyID.String(),
		"key_prefix": key.Prefix,
		"bot_id":     key.BotID,
		"label":      key.Label,
		"action":     action,
	})
	_, err := tx.Exec(ctx,
		`INSERT INTO auth_events (tenant_id, account_id, actor_account_id, kind, result, detail)
		 VALUES ($1, $2, $3, $4, $5, $6::jsonb)`,
		key.TenantID, key.AccountID, nullableUUID(actor), kind, AuthResultOK, detail)
	if err != nil {
		return identityWriteError("audit bot key "+action, err)
	}
	return nil
}

// GetBotAPIKey reads one key's metadata without resolving the credential (the
// management/list path).
func (s *Store) GetBotAPIKey(ctx context.Context, tenantID, keyID uuid.UUID) (BotAPIKey, error) {

	return s.sqlite.getBotAPIKey(ctx, tenantID, keyID)

}

// TouchBotAPIKey records the last successful use. The write never moves the
// timestamp backwards: a delayed call with an older timestamp is ignored.
func (s *Store) TouchBotAPIKey(ctx context.Context, tenantID, keyID uuid.UUID, at time.Time) error {

	return s.sqlite.touchBotAPIKey(ctx, tenantID, keyID, at)

}

// ListBotAPIKeys returns up to limit key metadata rows. An empty botID means
// every bot of the tenant; revoked keys are included so management can see
// them.
func (s *Store) ListBotAPIKeys(ctx context.Context, tenantID uuid.UUID, botID string, limit int) ([]BotAPIKey, error) {

	return s.sqlite.listBotAPIKeys(ctx, tenantID, botID, limit)

}

func scanBotAPIKeyRow(row rowScanner) (BotAPIKey, error) {
	var record BotAPIKey
	err := row.Scan(&record.TenantID, &record.KeyID, &record.Prefix, &record.AccountID,
		&record.BotID, &record.Label, &record.CreatedAt, &record.UpdatedAt,
		&record.RevokedAt, &record.LastUsedAt)
	return record, err
}
