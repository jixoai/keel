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
	"errors"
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
	if s.identity != nil {
		return s.identity.createAccountAPIKey(ctx, tenantID, keyID, hash, prefix, accountID, label)
	}
	if err := validateAccountKeyMaterial(tenantID, keyID, hash, prefix, accountID); err != nil {
		return AccountAPIKey{}, err
	}
	label = strings.TrimSpace(label)
	created, err := scanAccountAPIKeyRow(s.pool.QueryRow(ctx,
		`INSERT INTO account_api_keys
		    (tenant_id, key_id, key_hash, key_prefix, account_id, label)
		 SELECT $1, $2, $3, $4, $5, $6
		  WHERE EXISTS (
		      SELECT 1 FROM accounts
		       WHERE tenant_id = $1 AND account_id = $5 AND kind = 'service'
		  )
		 RETURNING tenant_id, key_id, key_prefix, account_id, label,
		           created_at, updated_at, revoked_at, last_used_at`,
		tenantID, keyID, hash, strings.TrimSpace(prefix), accountID, label))
	if errors.Is(err, ErrNotFound) {
		return AccountAPIKey{}, invalidIdentity("create account api key",
			"account %s is not a service account in this tenant", accountID)
	}
	if err != nil {
		return AccountAPIKey{}, identityWriteError("create account api key", err)
	}
	return created, nil
}

// CreateAccountAPIKeyAudited stores the key and its `account_key.issued`
// event in one transaction. A caller returning a plaintext to a client after
// this call can rely on the audit row existing.
func (s *Store) CreateAccountAPIKeyAudited(ctx context.Context, tenantID, keyID uuid.UUID, hash []byte,
	prefix string, accountID uuid.UUID, label string, actor uuid.UUID) (AccountAPIKey, error) {
	if s.identity != nil {
		return s.identity.createAccountAPIKeyAudited(ctx, tenantID, keyID, hash, prefix, accountID, label, actor)
	}
	if err := validateAccountKeyMaterial(tenantID, keyID, hash, prefix, accountID); err != nil {
		return AccountAPIKey{}, err
	}
	prefix = strings.TrimSpace(prefix)
	label = strings.TrimSpace(label)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return AccountAPIKey{}, identityWriteError("create account api key", err)
	}
	defer tx.Rollback(ctx)
	created, err := scanAccountAPIKeyRow(tx.QueryRow(ctx,
		`INSERT INTO account_api_keys
		    (tenant_id, key_id, key_hash, key_prefix, account_id, label)
		 SELECT $1, $2, $3, $4, $5, $6
		  WHERE EXISTS (
		      SELECT 1 FROM accounts
		       WHERE tenant_id = $1 AND account_id = $5 AND kind = 'service'
		  )
		 RETURNING tenant_id, key_id, key_prefix, account_id, label,
		           created_at, updated_at, revoked_at, last_used_at`,
		tenantID, keyID, hash, prefix, accountID, label))
	if errors.Is(err, ErrNotFound) {
		return AccountAPIKey{}, invalidIdentity("create account api key",
			"account %s is not a service account in this tenant", accountID)
	}
	if err != nil {
		return AccountAPIKey{}, identityWriteError("create account api key", err)
	}
	if err := insertAccountKeyEvent(ctx, tx, created, actor, "issue"); err != nil {
		return AccountAPIKey{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return AccountAPIKey{}, identityWriteError("create account api key commit", err)
	}
	return created, nil
}

// CreateAccountWithAPIKeyAudited creates a service account and its first key
// in one transaction. The account row, key row, `account.created` and
// `account_key.issued` all land or none does, so a successful response always
// carries a usable credential and a failed one leaves nothing to retry around.
func (s *Store) CreateAccountWithAPIKeyAudited(ctx context.Context, record AccountRecord,
	keyID uuid.UUID, hash []byte, prefix, label string, actor uuid.UUID, superAdmin bool) (AccountRecord, AccountAPIKey, error) {
	if s.identity != nil {
		return s.identity.createAccountWithAPIKeyAudited(ctx, record, keyID, hash, prefix, label, actor, superAdmin)
	}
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
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return AccountRecord{}, AccountAPIKey{}, identityWriteError("create service account", err)
	}
	defer tx.Rollback(ctx)
	created, err := scanAccountRow(tx.QueryRow(ctx,
		`INSERT INTO accounts
		    (tenant_id, account_id, username, display_name, kind, password_hash, is_super_admin)
		 VALUES ($1, $2, $3, $4, $5, NULL, false)
		 RETURNING tenant_id, account_id, username, display_name, kind,
		           COALESCE(password_hash, ''), is_super_admin, disabled_at,
		           created_at, updated_at`,
		record.TenantID, record.ID, record.Username, record.DisplayName, record.Kind))
	if err != nil {
		return AccountRecord{}, AccountAPIKey{}, identityWriteError("create service account", err)
	}
	detail, _ := json.Marshal(map[string]any{
		"username": created.Username, "kind": created.Kind, "is_super_admin": false,
	})
	if _, err := tx.Exec(ctx,
		`INSERT INTO auth_events (tenant_id, account_id, actor_account_id, kind, result, detail)
		 VALUES ($1, $2, $3, $4, $5, $6::jsonb)`,
		created.TenantID, created.ID, nullableUUID(actor), AuthEventAccountCreated,
		AuthResultOK, detail); err != nil {
		return AccountRecord{}, AccountAPIKey{}, identityWriteError("audit service account create", err)
	}
	key, err := scanAccountAPIKeyRow(tx.QueryRow(ctx,
		`INSERT INTO account_api_keys
		    (tenant_id, key_id, key_hash, key_prefix, account_id, label)
		 VALUES ($1, $2, $3, $4, $5, $6)
		 RETURNING tenant_id, key_id, key_prefix, account_id, label,
		           created_at, updated_at, revoked_at, last_used_at`,
		created.TenantID, keyID, hash, prefix, created.ID, label))
	if err != nil {
		return AccountRecord{}, AccountAPIKey{}, identityWriteError("create service account key", err)
	}
	if err := insertAccountKeyEvent(ctx, tx, key, actor, "issue"); err != nil {
		return AccountRecord{}, AccountAPIKey{}, err
	}
	if superAdmin {
		if err := insertSuperAdminAccountCreateEvent(ctx, tx, created, actor); err != nil {
			return AccountRecord{}, AccountAPIKey{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return AccountRecord{}, AccountAPIKey{}, identityWriteError("create service account commit", err)
	}
	return created, key, nil
}

// LookupAccountAPIKey resolves a key hash to its live credential. A revoked key
// is ErrNotFound, exactly like an unknown one: the caller answers 401 either
// way and must not leak which happened. Account-disabled and account-kind
// checks belong to the auth service; the store only answers "is this a live
// credential row?".
func (s *Store) LookupAccountAPIKey(ctx context.Context, hash []byte) (AccountAPIKey, error) {
	if s.identity != nil {
		return s.identity.lookupAccountAPIKey(ctx, hash)
	}
	if len(hash) != sha256.Size {
		return AccountAPIKey{}, invalidIdentity("lookup account api key", "key hash must be %d bytes", sha256.Size)
	}
	record, err := scanAccountAPIKeyRow(s.pool.QueryRow(ctx,
		`SELECT tenant_id, key_id, key_prefix, account_id, label,
		        created_at, updated_at, revoked_at, last_used_at
		   FROM account_api_keys
		  WHERE key_hash = $1 AND revoked_at IS NULL`, hash))
	if err != nil {
		return AccountAPIKey{}, identityWriteError("lookup account api key", err)
	}
	return record, nil
}

// GetAccountAPIKey reads one key's metadata without resolving the credential
// (the management/list path).
func (s *Store) GetAccountAPIKey(ctx context.Context, tenantID, keyID uuid.UUID) (AccountAPIKey, error) {
	if s.identity != nil {
		return s.identity.getAccountAPIKey(ctx, tenantID, keyID)
	}
	if tenantID == uuid.Nil || keyID == uuid.Nil {
		return AccountAPIKey{}, invalidIdentity("get account api key", "tenant and key ids are required")
	}
	record, err := scanAccountAPIKeyRow(s.pool.QueryRow(ctx,
		`SELECT tenant_id, key_id, key_prefix, account_id, label,
		        created_at, updated_at, revoked_at, last_used_at
		   FROM account_api_keys WHERE tenant_id = $1 AND key_id = $2`, tenantID, keyID))
	if err != nil {
		return AccountAPIKey{}, identityWriteError("get account api key", err)
	}
	return record, nil
}

// RevokeAccountAPIKey marks a key revoked. It is idempotent: an already-revoked
// key keeps its first revocation time and reports success.
func (s *Store) RevokeAccountAPIKey(ctx context.Context, tenantID, keyID uuid.UUID) error {
	if s.identity != nil {
		return s.identity.revokeAccountAPIKey(ctx, tenantID, keyID)
	}
	if tenantID == uuid.Nil || keyID == uuid.Nil {
		return invalidIdentity("revoke account api key", "tenant and key ids are required")
	}
	tag, err := s.pool.Exec(ctx,
		`UPDATE account_api_keys SET revoked_at = COALESCE(revoked_at, now()), updated_at = now()
		  WHERE tenant_id = $1 AND key_id = $2`, tenantID, keyID)
	if err != nil {
		return identityWriteError("revoke account api key", err)
	}
	if tag.RowsAffected() > 0 {
		return nil
	}
	if _, err := s.GetAccountAPIKey(ctx, tenantID, keyID); err != nil {
		return err
	}
	return nil
}

// RevokeAccountAPIKeyAudited revokes a key and records `account_key.revoked`
// in one transaction. The first revoke writes the event; a repeated revoke is
// idempotent and does not duplicate it.
func (s *Store) RevokeAccountAPIKeyAudited(ctx context.Context, tenantID, keyID, actor uuid.UUID) (AccountAPIKey, error) {
	if s.identity != nil {
		return s.identity.revokeAccountAPIKeyAudited(ctx, tenantID, keyID, actor)
	}
	if tenantID == uuid.Nil || keyID == uuid.Nil {
		return AccountAPIKey{}, invalidIdentity("revoke account api key", "tenant and key ids are required")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return AccountAPIKey{}, identityWriteError("revoke account api key", err)
	}
	defer tx.Rollback(ctx)
	key, err := scanAccountAPIKeyRow(tx.QueryRow(ctx,
		`SELECT tenant_id, key_id, key_prefix, account_id, label,
		        created_at, updated_at, revoked_at, last_used_at
		   FROM account_api_keys WHERE tenant_id = $1 AND key_id = $2
		   FOR UPDATE`, tenantID, keyID))
	if err != nil {
		return AccountAPIKey{}, identityWriteError("revoke account api key", err)
	}
	if key.RevokedAt == nil {
		key, err = scanAccountAPIKeyRow(tx.QueryRow(ctx,
			`UPDATE account_api_keys SET revoked_at = now(), updated_at = now()
			  WHERE tenant_id = $1 AND key_id = $2
			  RETURNING tenant_id, key_id, key_prefix, account_id, label,
			            created_at, updated_at, revoked_at, last_used_at`,
			tenantID, keyID))
		if err != nil {
			return AccountAPIKey{}, identityWriteError("revoke account api key", err)
		}
		if err := insertAccountKeyEvent(ctx, tx, key, actor, "revoke"); err != nil {
			return AccountAPIKey{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return AccountAPIKey{}, identityWriteError("revoke account api key commit", err)
	}
	return key, nil
}

// TouchAccountAPIKey records the last successful use. The write never moves the
// timestamp backwards: a delayed call with an older timestamp is ignored.
func (s *Store) TouchAccountAPIKey(ctx context.Context, tenantID, keyID uuid.UUID, at time.Time) error {
	if s.identity != nil {
		return s.identity.touchAccountAPIKey(ctx, tenantID, keyID, at)
	}
	if tenantID == uuid.Nil || keyID == uuid.Nil || at.IsZero() {
		return invalidIdentity("touch account api key", "tenant, key id and timestamp are required")
	}
	tag, err := s.pool.Exec(ctx,
		`UPDATE account_api_keys
		    SET last_used_at = GREATEST(COALESCE(last_used_at, $3), $3),
		        updated_at = now()
		  WHERE tenant_id = $1 AND key_id = $2`, tenantID, keyID, at)
	if err != nil {
		return identityWriteError("touch account api key", err)
	}
	return identityRowsResult("touch account api key", tag.RowsAffected())
}

// ListAccountAPIKeys returns up to limit key metadata rows for one account.
// Revoked keys are included so management can see them.
func (s *Store) ListAccountAPIKeys(ctx context.Context, tenantID, accountID uuid.UUID, limit int) ([]AccountAPIKey, error) {
	if s.identity != nil {
		return s.identity.listAccountAPIKeys(ctx, tenantID, accountID, limit)
	}
	if tenantID == uuid.Nil || accountID == uuid.Nil {
		return nil, invalidIdentity("list account api keys", "tenant and account ids are required")
	}
	rows, err := s.pool.Query(ctx,
		`SELECT tenant_id, key_id, key_prefix, account_id, label,
		        created_at, updated_at, revoked_at, last_used_at
		   FROM account_api_keys
		  WHERE tenant_id = $1 AND account_id = $2
		  ORDER BY created_at DESC, key_id
		  LIMIT $3`, tenantID, accountID, identityListLimit(limit))
	if err != nil {
		return nil, identityWriteError("list account api keys", err)
	}
	defer rows.Close()
	out := make([]AccountAPIKey, 0, 8)
	for rows.Next() {
		record, err := scanAccountAPIKeyRow(rows)
		if err != nil {
			return nil, identityWriteError("scan account api key", err)
		}
		out = append(out, record)
	}
	if err := rows.Err(); err != nil {
		return nil, identityWriteError("list account api keys", err)
	}
	return out, nil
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
