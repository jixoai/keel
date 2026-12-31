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
	"encoding/json"
	"errors"
	"fmt"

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
// is ErrNoSession.
func (s *Store) GetSessionAccessMode(ctx context.Context, tenantID, sessionID uuid.UUID) (string, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return "", ErrNoSession
	}
	if s.sqlite != nil {
		return s.sqlite.getSessionAccessMode(ctx, tenantID, sessionID)
	}
	var mode string
	err := s.pool.QueryRow(ctx,
		`SELECT COALESCE(access_mode, 'ask') FROM sessions WHERE tenant_id = $1 AND session_id = $2`,
		tenantID, sessionID).Scan(&mode)
	if errors.Is(err, ErrNotFound) {
		return "", ErrNoSession
	}
	if err != nil {
		return "", fmt.Errorf("store: get session access mode: %w", err)
	}
	return NormalizeAccessMode(mode), nil
}

// TransitionSessionAccessModeWithAudit writes the mode and appends the audit
// row in ONE transaction: either both the mode change and its auth_events row
// land, or neither does (change keel-composer-model-context-access, #745
// review P2). The audit event's Detail is filled in with sessionId/before/after
// by the store; a caller only supplies Kind, Result, Actor ids and any actor
// detail. An unchanged write writes no audit row and returns changed=false.
func (s *Store) TransitionSessionAccessModeWithAudit(ctx context.Context, tenantID, sessionID uuid.UUID, mode string, audit AuthEvent) (string, string, bool, error) {
	mode = NormalizeAccessMode(mode)
	if !ValidAccessMode(mode) {
		return "", "", false, ErrInvalidAccessMode
	}
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return "", "", false, ErrNoSession
	}
	if s.sqlite != nil {
		return s.sqlite.transitionSessionAccessModeWithAudit(ctx, tenantID, sessionID, mode, audit)
	}
	// PostgreSQL path (kept for the pre-#749 behavior): the mode update and the
	// audit insert share the same transaction.
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", "", false, fmt.Errorf("store: set session access mode begin: %w", err)
	}
	defer tx.Rollback(ctx)
	var current string
	err = tx.QueryRow(ctx,
		`SELECT COALESCE(access_mode, 'ask') FROM sessions WHERE tenant_id = $1 AND session_id = $2 FOR UPDATE`,
		tenantID, sessionID).Scan(&current)
	if errors.Is(err, ErrNotFound) {
		return "", "", false, ErrNoSession
	}
	if err != nil {
		return "", "", false, fmt.Errorf("store: set session access mode lock: %w", err)
	}
	current = NormalizeAccessMode(current)
	if current == mode {
		if err := tx.Commit(ctx); err != nil {
			return "", "", false, fmt.Errorf("store: set session access mode commit: %w", err)
		}
		return current, current, false, nil
	}
	if _, err := tx.Exec(ctx,
		`UPDATE sessions SET access_mode = $3, updated_at = now() WHERE tenant_id = $1 AND session_id = $2`,
		tenantID, sessionID, mode); err != nil {
		return "", "", false, fmt.Errorf("store: set session access mode update: %w", err)
	}
	audit.TenantID = tenantID
	if audit.Kind == "" {
		audit.Kind = "session.access_mode"
	}
	if audit.Detail == nil {
		audit.Detail = map[string]any{}
	}
	audit.Detail["sessionId"] = sessionID.String()
	audit.Detail["before"] = current
	audit.Detail["after"] = mode
	if audit.Result == "" {
		audit.Result = AuthResultOK
	}
	raw, err := json.Marshal(audit.Detail)
	if err != nil {
		return "", "", false, fmt.Errorf("store: access mode audit detail: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO auth_events (tenant_id, account_id, actor_account_id, kind, result, detail)
		 VALUES ($1, $2, $3, $4, $5, $6::jsonb)`,
		tenantID, audit.AccountID, audit.ActorAccountID, audit.Kind, audit.Result, raw); err != nil {
		return "", "", false, fmt.Errorf("%w: %v", ErrAuditWriteFailed, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return "", "", false, fmt.Errorf("store: set session access mode commit: %w", err)
	}
	return current, mode, true, nil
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
// update share one transaction (PostgreSQL row lock / SQLite write slot), so
// the audit row the caller writes next always carries the exact before/after
// pair even under concurrent writers. An unchanged write returns
// before==after, changed=false and writes nothing.
func (s *Store) TransitionSessionAccessMode(ctx context.Context, tenantID, sessionID uuid.UUID, mode string) (string, string, bool, error) {
	mode = NormalizeAccessMode(mode)
	if !ValidAccessMode(mode) {
		return "", "", false, ErrInvalidAccessMode
	}
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return "", "", false, ErrNoSession
	}
	if s.sqlite != nil {
		return s.sqlite.transitionSessionAccessMode(ctx, tenantID, sessionID, mode)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", "", false, fmt.Errorf("store: set session access mode begin: %w", err)
	}
	defer tx.Rollback(ctx)
	var current string
	err = tx.QueryRow(ctx,
		`SELECT COALESCE(access_mode, 'ask') FROM sessions WHERE tenant_id = $1 AND session_id = $2 FOR UPDATE`,
		tenantID, sessionID).Scan(&current)
	if errors.Is(err, ErrNotFound) {
		return "", "", false, ErrNoSession
	}
	if err != nil {
		return "", "", false, fmt.Errorf("store: set session access mode lock: %w", err)
	}
	current = NormalizeAccessMode(current)
	if current == mode {
		if err := tx.Commit(ctx); err != nil {
			return "", "", false, fmt.Errorf("store: set session access mode commit: %w", err)
		}
		return current, current, false, nil
	}
	if _, err := tx.Exec(ctx,
		`UPDATE sessions SET access_mode = $3, updated_at = now() WHERE tenant_id = $1 AND session_id = $2`,
		tenantID, sessionID, mode); err != nil {
		return "", "", false, fmt.Errorf("store: set session access mode update: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return "", "", false, fmt.Errorf("store: set session access mode commit: %w", err)
	}
	return current, mode, true, nil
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
