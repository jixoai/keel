// Account API keys (change keel-account-api-keys).
//
// A service account key binds to one (tenant, account) pair and never to a
// Bot. Only the SHA-256 hash and a display prefix are stored; the plaintext
// exists once, in the issue response, and is never stored, logged or
// recoverable. The global unique hash index is the lookup path: a request
// presents a key before its tenant is known, so LookupAccountAPIKey
// deliberately runs on the operator pool (bypass marker), exactly like
// LookupBotAPIKey.
//
// This table is deliberately separate from bot_api_keys: a Bot key always
// names a Bot and narrows by that Bot's Harness, while an account key never
// does. Keeping the non-null bot_id contract in bot_api_keys avoids weakening
// the existing Bot path.
package store

import (
	"context"
	"crypto/sha256"
	"encoding/json"

	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// AccountAPIKey is one account credential's metadata. The hash never leaves the
// database through this type; the prefix is the only part of the plaintext that
// survives.
type AccountAPIKey struct {
	TenantID   uuid.UUID
	KeyID      uuid.UUID
	Prefix     string
	AccountID  uuid.UUID
	Label      string
	CreatedAt  time.Time
	UpdatedAt  time.Time
	RevokedAt  *time.Time
	LastUsedAt *time.Time
}

// AccountAPIKeyHash is the lookup identity of a plaintext account key.
func AccountAPIKeyHash(plaintext string) []byte {
	sum := sha256.Sum256([]byte(plaintext))
	return sum[:]
}

// CreateAccountAPIKey persists one live account key hash and returns the stored
// metadata. The SQL predicate refuses an account whose kind is not `service`,
// so a caller bug cannot mint a credential for a human or bot-kind account.
// The caller generated and returned the plaintext; this method never sees it.
func (s *Store) CreateAccountAPIKey(ctx context.Context, tenantID, keyID uuid.UUID, hash []byte,
	prefix string, accountID uuid.UUID, label string) (AccountAPIKey, error) {

	return s.sqlite.createAccountAPIKey(ctx, tenantID, keyID, hash, prefix, accountID, label)

}

// CreateAccountAPIKeyAudited stores the key and its `account_key.issued`
// event in one transaction. A caller returning a plaintext to a client after
// this call can rely on the audit row existing.
func (s *Store) CreateAccountAPIKeyAudited(ctx context.Context, tenantID, keyID uuid.UUID, hash []byte,
	prefix string, accountID uuid.UUID, label string, actor uuid.UUID) (AccountAPIKey, error) {

	return s.sqlite.createAccountAPIKeyAudited(ctx, tenantID, keyID, hash, prefix, accountID, label, actor)

}

// CreateAccountWithAPIKeyAudited creates a service account and its first key
// in one transaction. The account row, key row, `account.created` and
// `account_key.issued` all land or none does, so a successful response always
// carries a usable credential and a failed one leaves nothing to retry around.
func (s *Store) CreateAccountWithAPIKeyAudited(ctx context.Context, record AccountRecord,
	keyID uuid.UUID, hash []byte, prefix, label string, actor uuid.UUID, superAdmin bool) (AccountRecord, AccountAPIKey, error) {

	return s.sqlite.createAccountWithAPIKeyAudited(ctx, record, keyID, hash, prefix, label, actor, superAdmin)

}

// LookupAccountAPIKey resolves a key hash to its live credential. A revoked key
// is ErrNotFound, exactly like an unknown one: the caller answers 401 either
// way and must not leak which happened. Account-disabled and account-kind
// checks belong to the auth service; the store only answers "is this a live
// credential row?".
func (s *Store) LookupAccountAPIKey(ctx context.Context, hash []byte) (AccountAPIKey, error) {

	return s.sqlite.lookupAccountAPIKey(ctx, hash)

}

// GetAccountAPIKey reads one key's metadata without resolving the credential
// (the management/list path).
func (s *Store) GetAccountAPIKey(ctx context.Context, tenantID, keyID uuid.UUID) (AccountAPIKey, error) {

	return s.sqlite.getAccountAPIKey(ctx, tenantID, keyID)

}

// RevokeAccountAPIKey marks a key revoked. It is idempotent: an already-revoked
// key keeps its first revocation time and reports success.
func (s *Store) RevokeAccountAPIKey(ctx context.Context, tenantID, keyID uuid.UUID) error {

	return s.sqlite.revokeAccountAPIKey(ctx, tenantID, keyID)

}

// RevokeAccountAPIKeyAudited revokes a key and records `account_key.revoked`
// in one transaction. The first revoke writes the event; a repeated revoke is
// idempotent and does not duplicate it.
func (s *Store) RevokeAccountAPIKeyAudited(ctx context.Context, tenantID, keyID, actor uuid.UUID) (AccountAPIKey, error) {

	return s.sqlite.revokeAccountAPIKeyAudited(ctx, tenantID, keyID, actor)

}

// TouchAccountAPIKey records the last successful use. The write never moves the
// timestamp backwards: a delayed call with an older timestamp is ignored.
func (s *Store) TouchAccountAPIKey(ctx context.Context, tenantID, keyID uuid.UUID, at time.Time) error {

	return s.sqlite.touchAccountAPIKey(ctx, tenantID, keyID, at)

}

// ListAccountAPIKeys returns up to limit key metadata rows for one account.
// Revoked keys are included so management can see them.
func (s *Store) ListAccountAPIKeys(ctx context.Context, tenantID, accountID uuid.UUID, limit int) ([]AccountAPIKey, error) {

	return s.sqlite.listAccountAPIKeys(ctx, tenantID, accountID, limit)

}

func validateAccountKeyMaterial(tenantID, keyID uuid.UUID, hash []byte, prefix string, accountID uuid.UUID) error {
	switch {
	case tenantID == uuid.Nil || keyID == uuid.Nil:
		return invalidIdentity("create account api key", "tenant and key ids are required")
	case len(hash) != sha256.Size:
		return invalidIdentity("create account api key", "key hash must be %d bytes", sha256.Size)
	case strings.TrimSpace(prefix) == "":
		return invalidIdentity("create account api key", "key prefix is required")
	case accountID == uuid.Nil:
		return invalidIdentity("create account api key", "account id is required")
	}
	return nil
}

func scanAccountAPIKeyRow(row rowScanner) (AccountAPIKey, error) {
	var record AccountAPIKey
	err := row.Scan(&record.TenantID, &record.KeyID, &record.Prefix, &record.AccountID,
		&record.Label, &record.CreatedAt, &record.UpdatedAt, &record.RevokedAt,
		&record.LastUsedAt)
	return record, err
}

// insertAccountKeyEvent appends the account-key lifecycle fact. The detail
// deliberately carries identifiers and the display prefix, never the hash.
func insertAccountKeyEvent(ctx context.Context, tx storage.Executor, key AccountAPIKey, actor uuid.UUID, action string) error {
	kind := AuthEventAccountKeyIssued
	if action == "revoke" {
		kind = AuthEventAccountKeyRevoked
	}
	detail, _ := json.Marshal(map[string]any{
		"key_id":     key.KeyID.String(),
		"key_prefix": key.Prefix,
		"label":      key.Label,
		"action":     action,
	})
	_, err := tx.Exec(ctx,
		`INSERT INTO auth_events (tenant_id, account_id, actor_account_id, kind, result, detail)
		 VALUES ($1, $2, $3, $4, $5, $6::jsonb)`,
		key.TenantID, key.AccountID, nullableUUID(actor), kind, AuthResultOK, detail)
	if err != nil {
		return identityWriteError("audit account key "+action, err)
	}
	return nil
}

// insertSuperAdminAccountCreateEvent records the super-admin action in the
// same transaction as the account and key. A failure here rolls all three
// back, so a 500 can never leave a live credential whose audit row is missing.
func insertSuperAdminAccountCreateEvent(ctx context.Context, tx storage.Executor, account AccountRecord, actor uuid.UUID) error {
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
	_, err := tx.Exec(ctx,
		`INSERT INTO auth_events (tenant_id, account_id, actor_account_id, kind, result, detail)
		 VALUES ($1, $2, $3, $4, $5, $6::jsonb)`,
		account.TenantID, account.ID, nullableUUID(actor), AuthEventSuperAdmin,
		AuthResultOK, detail)
	if err != nil {
		return identityWriteError("audit super-admin account create", err)
	}
	return nil
}
