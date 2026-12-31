package store

// Per-session access mode (change keel-composer-model-context-access, #745).
//
// The mode is one durable fact on the session row: who answers tool
// confirmations for this session (ask = every confirmation goes to a human,
// the default; auto = non-destructive confirmations are auto-allowed;
// full = guardian and destructive confirmations are auto-allowed under hard
// policy denies). The store owns the closed vocabulary, the tenant-scoped read
// and write and parent→child inheritance; the run path reads it at the moment
// a confirmation is decided.

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/accessmode"
)

// Session access-mode values (the shared closed vocabulary in
// internal/accessmode).
const (
	AccessModeAsk  = accessmode.Ask
	AccessModeAuto = accessmode.Auto
	AccessModeFull = accessmode.Full
)

// ValidAccessMode reports whether mode is one of the closed vocabulary.
func ValidAccessMode(mode string) bool { return accessmode.Valid(mode) }

// NormalizeAccessMode maps an empty value to the default and validates the
// rest. An unknown value is returned unchanged so a caller fails closed.
func NormalizeAccessMode(mode string) string { return accessmode.Normalize(mode) }

// GetSessionAccessMode returns the session's access mode. A session that
// predates the column reads the default (`ask`); a missing or foreign session
// is ErrNoSession. SQLite is the only engine (#749); this delegates to the
// SQLite implementation in sqlite_session_access_mode.go.
func (s *Store) GetSessionAccessMode(ctx context.Context, tenantID, sessionID uuid.UUID) (string, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return "", ErrNoSession
	}
	return s.sqlite.getSessionAccessMode(ctx, tenantID, sessionID)
}

// TransitionSessionAccessModeWithAudit writes the mode and appends the audit
// row in ONE transaction: either both the mode change and its auth_events row
// land, or neither does (change keel-composer-model-context-access, #745
// review P2). The audit event's Detail is filled in with sessionId/before/after
// by the store; a caller only supplies Kind, Result, Actor ids and any actor
// detail. An unchanged write writes no audit row and returns changed=false.
// SQLite is the only engine (#749); the SQLite path does the mode update and
// the auth_events insert inside one tenant transaction.
func (s *Store) TransitionSessionAccessModeWithAudit(ctx context.Context, tenantID, sessionID uuid.UUID, mode string, audit AuthEvent) (string, string, bool, error) {
	mode = NormalizeAccessMode(mode)
	if !ValidAccessMode(mode) {
		return "", "", false, ErrInvalidAccessMode
	}
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return "", "", false, ErrNoSession
	}
	return s.sqlite.transitionSessionAccessModeWithAudit(ctx, tenantID, sessionID, mode, audit)
}

// SetSessionAccessMode writes the session's access mode and reports whether it
// changed. The mode must be one of the closed vocabulary; an unknown value is
// ErrInvalidAccessMode. A missing or foreign session is ErrNoSession.
func (s *Store) SetSessionAccessMode(ctx context.Context, tenantID, sessionID uuid.UUID, mode string) (string, bool, error) {
	_, after, changed, err := s.TransitionSessionAccessMode(ctx, tenantID, sessionID, mode)
	if err != nil {
		return "", false, err
	}
	return after, changed, nil
}

// TransitionSessionAccessMode writes the mode and returns the before value,
// the persisted after value and whether it changed. The before read and the
// update share one transaction (the SQLite write slot), so a concurrent writer
// is serialized and the pair is exact. An unchanged write returns
// before==after, changed=false and writes nothing. SQLite is the only engine
// (#749).
func (s *Store) TransitionSessionAccessMode(ctx context.Context, tenantID, sessionID uuid.UUID, mode string) (string, string, bool, error) {
	mode = NormalizeAccessMode(mode)
	if !ValidAccessMode(mode) {
		return "", "", false, ErrInvalidAccessMode
	}
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return "", "", false, ErrNoSession
	}
	return s.sqlite.transitionSessionAccessMode(ctx, tenantID, sessionID, mode)
}

// inheritedAccessMode reads the parent's mode for a child about to be created
// in the same flow. A missing parent (an unusable parent already refused by
// the caller) or a read error before creation resolves to the default `ask`:
// the row is born at the safe default, never a guessed mode.
func (s *Store) inheritedAccessMode(ctx context.Context, tenantID, parentSessionID uuid.UUID) string {
	mode, err := s.GetSessionAccessMode(ctx, tenantID, parentSessionID)
	if err != nil {
		return AccessModeAsk
	}
	return NormalizeAccessMode(mode)
}

// ErrInvalidAccessMode is the typed refusal for an unknown access mode value.
var ErrInvalidAccessMode = errors.New("store: invalid session access mode")

// SetAccessModeAuditFailForTest installs (or clears) a failure seam for the
// audit insert of TransitionSessionAccessModeWithAudit; nil clears it. A test
// uses it to prove the atomic rollback: the mode change must not persist when
// the audit row cannot be written.
func (s *Store) SetAccessModeAuditFailForTest(fn func() error) {
	if s == nil || s.sqlite == nil {
		return
	}
	if b, ok := s.sqlite.(*sqliteBackend); ok {
		b.accessModeAuditFail = fn
	}
}

// ErrAuditWriteFailed wraps an access-mode transition whose audit row could not
// be written; the whole transaction (mode and audit) was rolled back, so the
// stored mode is unchanged.
var ErrAuditWriteFailed = errors.New("store: session access mode audit write failed")
