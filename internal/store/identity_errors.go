// Error classification for the bot-identity persistence layer
// (change keel-bot-identity-access, A1).
//
// The identity store methods answer three questions a caller must be able to
// tell apart without parsing prose:
//
//   - ErrNotFound: the tenant-scoped row does not exist (another tenant's row
//     answers the same way);
//   - ErrConflict: a uniqueness/foreign-key conflict with stored state (a
//     duplicate username, a profile that does not exist, a moved revision);
//   - ErrInvalid: the caller-supplied value fails store-level validation (a
//     nil tenant id, a non-JSON document, an unknown scope).
//
// Every returned error wraps the sentinel, so errors.Is is the contract.
package store

import (
	"errors"
	"fmt"
)

// ErrInvalid reports a caller-supplied value that fails store validation. It is
// a store-level classification, not a storage-contract one: no adapter can
// decide that a value is semantically invalid for its domain.
//
// ErrNotFound and ErrConflict are the contract's sentinels, re-exported in
// contract.go; the identity store's semantics are now the same normalized
// taxonomy every backend produces.
var ErrInvalid = errors.New("store: invalid input")

// ErrDecisionModelSessionSubject reports a session-ownership write whose Bot is
// a decision model. A decision model is a capability endpoint (called through
// the decision_ask tool), not a conversation, so it can never own or inherit a
// session. The match is case-insensitive because rows written before the write
// path normalized modelKind may carry "Decision"/"DECISION".
var ErrDecisionModelSessionSubject = errors.New("store: a decision model cannot own a session")

// sqliteConstraintInvalid reports a SQLite CHECK/NOT NULL violation, which is
// caller input the store's validation did not catch. The SQLite build installs
// this hook (sqlite_identity_errors.go); the indirection keeps the
// driver-specific classifier out of this file.
var sqliteConstraintInvalid func(error) bool

// sqliteConstraintConflict reports a SQLite UNIQUE/PRIMARYKEY/FOREIGN KEY
// violation (the conflict class) on a raw driver error. It is installed beside
// sqliteConstraintInvalid by sqlite_identity_errors.go.
var sqliteConstraintConflict func(error) bool

// identityWriteError classifies one write error. No rows is "not found", unique
// and foreign-key violations are conflicts, not-null/check/format violations
// are invalid input, and everything else is returned wrapped but unclassified.
func identityWriteError(op string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrNotFound) {
		return fmt.Errorf("%s: %w", op, ErrNotFound)
	}
	if errors.Is(err, ErrConflict) || errors.Is(err, ErrInvalid) {
		// Already classified inside the transaction (for example the
		// super-admin protection wraps both ErrConflict and
		// ErrSuperAdminProtected): keep the whole chain intact instead of
		// flattening it into the generic conflict branch below.
		return fmt.Errorf("%s: %w", op, err)
	}
	if sqliteConstraintInvalid != nil && sqliteConstraintInvalid(err) {
		return fmt.Errorf("%s: %w: %v", op, ErrInvalid, err)
	}
	if sqliteConstraintConflict != nil && sqliteConstraintConflict(err) {
		return fmt.Errorf("%s: %w: %v", op, ErrConflict, err)
	}
	return fmt.Errorf("%s: %w", op, err)
}

// invalidIdentity wraps a caller-validation failure with ErrInvalid.
func invalidIdentity(op, format string, args ...any) error {
	return fmt.Errorf("%s: %w: %s", op, ErrInvalid, fmt.Sprintf(format, args...))
}

// conflictIdentity wraps a compare-and-swap failure with ErrConflict.
func conflictIdentity(op, format string, args ...any) error {
	return fmt.Errorf("%s: %w: %s", op, ErrConflict, fmt.Sprintf(format, args...))
}

// identityListLimit bounds every identity listing. Zero uses the default; a
// larger value is clamped, never honoured unbounded. Keyset pagination can be
// added later without changing the "bounded" contract.
const (
	defaultIdentityListLimit = 100
	maxIdentityListLimit     = 500
)

func identityListLimit(limit int) int {
	switch {
	case limit <= 0:
		return defaultIdentityListLimit
	case limit > maxIdentityListLimit:
		return maxIdentityListLimit
	default:
		return limit
	}
}
