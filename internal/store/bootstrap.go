// Account bootstrap, reset and audited lifecycle writes (A2).
//
// The A1 schema deliberately has no "must change password" flag and no
// bootstrap-token table. This file uses auth_events as the durable fact instead
// of adding columns: a token is a hashed bootstrap.token event, consumption is
// a bootstrap.used event naming it, and "must change password" is the absence
// of a later password.changed event. That keeps the schema frozen while still
// surviving restarts and staying auditable.
package store

import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"

	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// BootstrapTokenTTL bounds a setup token's life. The CLI passes an explicit
// expiry; this constant is the default the caller uses.
const BootstrapTokenTTL = 30 * time.Minute

// BootstrapEnvTokenTTL is the lifetime of the operator-provided
// KEEL_BOOTSTRAP_TOKEN. It is longer than the CLI token because the environment
// value is meant to survive container restarts until setup is completed; every
// boot refreshes an expired value.
const BootstrapEnvTokenTTL = 24 * time.Hour

// ErrBootstrapAlreadyComplete distinguishes "a real super admin already exists"
// from other conflicts (a duplicate username) during setup.
var ErrBootstrapAlreadyComplete = errors.New("store: bootstrap already complete")

// BootstrapParams is one atomic setup-token redemption. The token hash must be
// 32 bytes (SHA-256 of the plaintext token).
type BootstrapParams struct {
	TenantID     uuid.UUID
	TokenHash    []byte
	Username     string
	DisplayName  string
	PasswordHash string
	Now          time.Time
}

// scaffoldTokenDetail is the JSON stored in a bootstrap.token event.
type scaffoldTokenDetail struct {
	TokenHash string `json:"token_hash"`
	ExpiresAt string `json:"expires_at"`
	Actor     string `json:"actor,omitempty"`
}

// CreateBootstrapToken records one one-time setup token hash. The plaintext is
// never passed here: the CLI mints it, hashes it, prints it once and forgets it.
func (s *Store) CreateBootstrapToken(ctx context.Context, tenantID uuid.UUID, tokenHash []byte,
	expiresAt time.Time, actor string) (int64, error) {

	return s.sqlite.createBootstrapToken(ctx, tenantID, tokenHash, expiresAt, actor)

}

// EnsureBootstrapToken records the token hash only when no bootstrap.token
// event with the same hash exists. It is the KEEL_BOOTSTRAP_TOKEN path: several
// replicas booting with the same env token converge on one event.
func (s *Store) EnsureBootstrapToken(ctx context.Context, tenantID uuid.UUID, tokenHash []byte,
	expiresAt time.Time, actor string) (bool, error) {

	return s.sqlite.ensureBootstrapToken(ctx, tenantID, tokenHash, expiresAt, actor)

}

// EnsureLiveBootstrapToken is the container/env path: it keeps one operator
// token live until setup completes. If the same hash already has an unexpired
// unused event, it does nothing; if it expired (or was consumed without a
// super admin, an inconsistent state), it writes a fresh token event so a
// container restart does not leave the operator with an expired token.
func (s *Store) EnsureLiveBootstrapToken(ctx context.Context, tenantID uuid.UUID, tokenHash []byte,
	now time.Time, ttl time.Duration) (bool, error) {

	return s.sqlite.ensureLiveBootstrapToken(ctx, tenantID, tokenHash, now, ttl)

}

// LiveBootstrapToken reports whether an unconsumed, unexpired setup token
// exists. The CLI uses it to tell the operator a token is already outstanding
// instead of silently minting a second one.
func (s *Store) LiveBootstrapToken(ctx context.Context, tenantID uuid.UUID, now time.Time) (bool, error) {

	return s.sqlite.liveBootstrapToken(ctx, tenantID, now)

}

// BootstrapTokenState is the read-only state of a presented setup token.
type BootstrapTokenState string

const (
	// BootstrapTokenUnknown means no stored token matches the hash.
	BootstrapTokenUnknown BootstrapTokenState = "unknown"
	// BootstrapTokenValid means the token matches, is unexpired and unconsumed.
	BootstrapTokenValid BootstrapTokenState = "valid"
	// BootstrapTokenUsed means the token was already redeemed.
	BootstrapTokenUsed BootstrapTokenState = "used"
	// BootstrapTokenExpired means the token matched but its TTL passed.
	BootstrapTokenExpired BootstrapTokenState = "expired"
)

// BootstrapTokenState checks the presented token before any password hashing:
// an invalid token must not buy a 64MiB Argon2 attempt. The authoritative
// redemption still happens atomically in BootstrapSuperAdmin; this is only an
// early, read-only gate. State is distinguished so a replayed used token still
// answers 401 rather than "already complete" (409).
func (s *Store) BootstrapTokenState(ctx context.Context, tenantID uuid.UUID, tokenHash []byte, now time.Time) (BootstrapTokenState, error) {

	return s.sqlite.bootstrapTokenState(ctx, tenantID, tokenHash, now)

}

// BootstrapSuperAdmin redeems one setup token and creates the first super
// admin atomically. The transaction locks the tenant's bootstrap events, so two
// concurrent redemptions cannot both consume one token or both create the
// first super admin.
func (s *Store) BootstrapSuperAdmin(ctx context.Context, params BootstrapParams) (AccountRecord, error) {

	return s.sqlite.bootstrapSuperAdmin(ctx, params)

	// Serialize bootstrap per tenant: the token row lock below is enough for a
	// single token, but the "no super admin exists" check needs the same gate.

	// Validate the token before the "already bootstrapped" check: replaying a
	// used token must answer "invalid token" (401), not "already complete" (409).

	// The setup form already carries the final credential, so the audit row
	// records creation only. Must-change is a password.reset fact (see
	// AccountMustChangePassword), never an account.bootstrap one.

}

// findBootstrapToken locks the tenant's recent token events and returns the one
// whose hash matches. Hashes are compared in constant time in Go; the SQL
// predicate would otherwise short-circuit on the first differing byte.
func findBootstrapToken(ctx context.Context, tx storage.Tx, tenantID uuid.UUID, hash []byte) (int64, time.Time, error) {
	rows, err := tx.Query(ctx,
		`SELECT event_id, detail FROM auth_events
		  WHERE tenant_id = $1 AND kind = $2
		  ORDER BY event_id DESC LIMIT 50
		  FOR UPDATE`, tenantID, AuthEventBootstrapToken)
	if err != nil {
		return 0, time.Time{}, identityWriteError("bootstrap find token", err)
	}
	defer rows.Close()
	want := []byte(hex.EncodeToString(hash))
	for rows.Next() {
		var (
			id     int64
			raw    []byte
			detail scaffoldTokenDetail
		)
		if err := rows.Scan(&id, &raw); err != nil {
			return 0, time.Time{}, identityWriteError("bootstrap scan token", err)
		}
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

// CreateAccountAudited inserts a human/bot/service account and its
// account.created event in one transaction.
func (s *Store) CreateAccountAudited(ctx context.Context, record AccountRecord, actor uuid.UUID) (AccountRecord, error) {

	return s.sqlite.createAccountAudited(ctx, record, actor)

}

// ChangeAccountPassword stores a new hash, revokes every session of the account
// and records password.changed — all in one transaction. The login that
// performed the change then gets a fresh session; every older cookie is dead.
func (s *Store) ChangeAccountPassword(ctx context.Context, tenantID, accountID uuid.UUID,
	passwordHash string, actor uuid.UUID) (AccountRecord, error) {

	return s.sqlite.changeAccountPassword(ctx, tenantID, accountID, passwordHash, actor)

}

// ResetAccountPassword is the local-CLI recovery path: set a temporary hash,
// revoke every session and record password.reset (which makes the next login
// require a change). It is deliberately not reachable over HTTP.
func (s *Store) ResetAccountPassword(ctx context.Context, tenantID uuid.UUID, username,
	passwordHash, actor string) (AccountRecord, error) {
	username = strings.TrimSpace(username)
	if tenantID == uuid.Nil || username == "" || strings.TrimSpace(passwordHash) == "" {
		return AccountRecord{}, invalidIdentity("reset password", "tenant, username and password hash are required")
	}

	return s.sqlite.resetAccountPassword(ctx, tenantID, uuid.Nil, username, passwordHash, uuid.Nil, "local-cli", strings.TrimSpace(actor))

}

// ResetAccountPasswordByID is the administrator reset path (HTTP
// POST /v1/accounts/{id}/password-reset). It has exactly the CLI reset
// semantics: the new credential is temporary, every live session is revoked and
// a password.reset event (not password.changed) makes the next login require a
// change. actor is the administrator performing the reset; the event carries it
// in actor_account_id.
func (s *Store) ResetAccountPasswordByID(ctx context.Context, tenantID, accountID uuid.UUID,
	passwordHash string, actor uuid.UUID) (AccountRecord, error) {
	if tenantID == uuid.Nil || accountID == uuid.Nil || strings.TrimSpace(passwordHash) == "" {
		return AccountRecord{}, invalidIdentity("reset password", "tenant, account and password hash are required")
	}

	return s.sqlite.resetAccountPassword(ctx, tenantID, accountID, "", passwordHash, actor, "admin", "")

}

// DisableAccountAudited disables or re-enables an account, revokes its sessions
// when disabling and records the change. A super admin cannot be disabled: the
// deployment must always keep at least one enabled super admin, and this is the
// only lifecycle write that could remove one.
func (s *Store) DisableAccountAudited(ctx context.Context, tenantID, accountID, actor uuid.UUID,
	disable bool, reason string) (AccountRecord, error) {

	return s.sqlite.disableAccountAudited(ctx, tenantID, accountID, actor, disable, reason)

}

// UpdateAccountDisplayNameAudited writes the display name and its
// account.updated event in one transaction (change keel-admin-parity). It is
// the HTTP PATCH path; UpdateAccountDisplayName stays the plain write for
// callers that do not need an audit row. The event names the actor so the
// ledger answers "who renamed this" without a second query; detail carries the
// username and the new display name and nothing else.
func (s *Store) UpdateAccountDisplayNameAudited(ctx context.Context, tenantID, accountID uuid.UUID,
	displayName string, actor uuid.UUID) (AccountRecord, error) {

	return s.sqlite.updateAccountDisplayNameAudited(ctx, tenantID, accountID, displayName, actor)

}
