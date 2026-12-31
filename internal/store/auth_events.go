// Auth audit events (change keel-bot-identity-access, A2).
//
// auth_events is append-only: one row per login attempt, logout, credential
// change, account lifecycle change and super-admin action. It is also the
// durable state behind two derived facts that deliberately have no column in
// the A1 schema:
//
//   - "the account must change its password" — a password.reset event with no
//     later password.changed event. account.bootstrap deliberately does not
//     count: bootstrap asks the operator to choose the final credential, while
//     a reset hands out a temporary one;
//   - "this bootstrap token was used" — a bootstrap.used event naming the
//     token event id. Tokens themselves are stored as hashes in a
//     bootstrap.token event, so no schema change is needed and the whole
//     story stays queryable.
//
// Details never carry a password, a password hash, a token plaintext or a raw
// IP/user-agent: hashes and identifiers only.
package store

import (
	"context"
	"encoding/json"
	"errors"

	"time"

	"github.com/google/uuid"
)

// Auth event kinds. The column is free text (A1 schema); these constants are
// the one vocabulary the store, service and CLI share.
const (
	AuthEventLoginSucceeded = "login.succeeded"
	AuthEventLoginFailed    = "login.failed"
	AuthEventLoginRateLimit = "login.rate_limited"
	AuthEventSessionReject  = "session.rejected"
	AuthEventLogout         = "logout"
	AuthEventPasswordChange = "password.changed"
	AuthEventPasswordReset  = "password.reset"
	AuthEventAccountCreated = "account.created"
	AuthEventAccountDisable = "account.disabled"
	AuthEventAccountEnable  = "account.enabled"
	AuthEventAccountBoot    = "account.bootstrap"
	// AuthEventAccountUpdated is the display-name write (change
	// keel-admin-parity). Detail carries username and the new display_name
	// only: the edit is a non-credential identity fact, so there is nothing
	// here to redact.
	AuthEventAccountUpdated = "account.updated"
	AuthEventBootstrapToken = "bootstrap.token"
	AuthEventBootstrapUsed  = "bootstrap.used"
	AuthEventBotKeyIssued   = "bot_key.issued"
	AuthEventBotKeyRevoked  = "bot_key.revoked"
	// Account credentials (change keel-account-api-keys). A service key binds
	// to the account, not a Bot; the rows carry key_id and display prefix only.
	AuthEventAccountKeyIssued  = "account_key.issued"
	AuthEventAccountKeyRevoked = "account_key.revoked"
	AuthEventSuperAdmin        = "superadmin.action"
	// The local desktop's built-in administrator session (change
	// keel-local-admin). Claimed is written by POST /v1/auth/local-session;
	// OptOut by an explicit logout or a successful password login in
	// local-only mode. The newest of the two decides whether anonymous
	// loopback requests may still map to the local admin, so an explicit
	// switch survives a page reload and a process restart.
	AuthEventLocalSessionClaimed = "local.session.claimed"
	AuthEventLocalSessionOptOut  = "local.session.opted_out"
	// Session freeze metadata (change keel-session-freeze).
	AuthEventSessionFrozen   = "session.frozen"
	AuthEventSessionUnfrozen = "session.unfrozen"
	// AuthEventPermissionPolicyWrite is one executable permission policy write
	// (change keel-bash-host-exec, #621): detail carries action, subject,
	// before/after revision and reason. The durable policy row is the truth; the
	// audit row records who changed it and what moved.
	AuthEventPermissionPolicyWrite = "permission_policy.write"
)

// Auth result values.
const (
	AuthResultOK      = "ok"
	AuthResultFailed  = "failed"
	AuthResultDenied  = "denied"
	AuthResultRefused = "refused"
)

// ErrSuperAdminProtected is returned by the account lifecycle writes when the
// target is (or would cease to be) an enabled super admin. It wraps
// ErrConflict, so an HTTP layer can answer 409/403 without parsing prose.
var ErrSuperAdminProtected = errors.New("store: super admin is protected")

// AuthEvent is one audit row. AccountID is nil for a failed login that named
// no account; ActorAccountID is the operator for super-admin actions.
type AuthEvent struct {
	TenantID       uuid.UUID
	EventID        int64
	AccountID      *uuid.UUID
	ActorAccountID *uuid.UUID
	Kind           string
	Result         string
	Detail         map[string]any
	CreatedAt      time.Time
}

// RecordAuthEvent appends one audit row and returns its id. An empty result is
// AuthResultOK; an empty kind is invalid input.
func (s *Store) RecordAuthEvent(ctx context.Context, event AuthEvent) (int64, error) {

	return s.sqlite.recordAuthEvent(ctx, event)

}

// AuthEventFilter bounds a read of the audit trail. A zero field is "any".
type AuthEventFilter struct {
	AccountID uuid.UUID
	Kind      string
	Since     time.Time
}

// ListAuthEvents returns up to limit audit rows, newest first. The result is
// always bounded; there is no unbounded audit export in the request path.
func (s *Store) ListAuthEvents(ctx context.Context, tenantID uuid.UUID, filter AuthEventFilter, limit int) ([]AuthEvent, error) {

	return s.sqlite.listAuthEvents(ctx, tenantID, filter, limit)

}

// HasSuperAdmin reports whether the deployment has at least one enabled super
// admin with a login credential. A password-less built-in local-admin (created
// by auth=local-only/off) does not satisfy the predicate: switching such a
// deployment to auth=required must still be able to bootstrap a real
// administrator instead of locking the operator out.
func (s *Store) HasSuperAdmin(ctx context.Context) (bool, error) {

	return s.sqlite.hasSuperAdmin(ctx)

}

// AccountMustChangePassword reports whether a password reset left a temporary
// credential that no later password change has superseded.
//
// Bootstrap is not a reset: the operator chooses the final password in the
// setup form, so the account is immediately usable and must not be sent to a
// second password screen. Only password.reset (a CLI/admin-issued temporary
// credential) opens the forced-change gate.
func (s *Store) AccountMustChangePassword(ctx context.Context, tenantID, accountID uuid.UUID) (bool, error) {

	return s.sqlite.accountMustChangePassword(ctx, tenantID, accountID)

}

func scanAuthEventRow(row rowScanner) (AuthEvent, error) {
	var (
		event AuthEvent
		raw   []byte
	)
	if err := row.Scan(&event.TenantID, &event.EventID, &event.AccountID,
		&event.ActorAccountID, &event.Kind, &event.Result, &raw, &event.CreatedAt); err != nil {
		return AuthEvent{}, err
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &event.Detail); err != nil {
			return AuthEvent{}, err
		}
	}
	if event.Detail == nil {
		event.Detail = map[string]any{}
	}
	return event, nil
}
