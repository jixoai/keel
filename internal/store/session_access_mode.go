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

// SetSessionAccessMode writes the session's access mode and reports whether it
// changed. The mode must be one of the closed vocabulary; an unknown value is
// ErrInvalidAccessMode. A missing or foreign session is ErrNoSession.
func (s *Store) SetSessionAccessMode(ctx context.Context, tenantID, sessionID uuid.UUID, mode string) (string, bool, error) {
	mode = NormalizeAccessMode(mode)
	if !ValidAccessMode(mode) {
		return "", false, ErrInvalidAccessMode
	}
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return "", false, ErrNoSession
	}
	if s.sqlite != nil {
		return s.sqlite.setSessionAccessMode(ctx, tenantID, sessionID, mode)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", false, fmt.Errorf("store: set session access mode begin: %w", err)
	}
	defer tx.Rollback(ctx)
	var current string
	err = tx.QueryRow(ctx,
		`SELECT COALESCE(access_mode, 'ask') FROM sessions WHERE tenant_id = $1 AND session_id = $2 FOR UPDATE`,
		tenantID, sessionID).Scan(&current)
	if errors.Is(err, ErrNotFound) {
		return "", false, ErrNoSession
	}
	if err != nil {
		return "", false, fmt.Errorf("store: set session access mode lock: %w", err)
	}
	current = NormalizeAccessMode(current)
	if current == mode {
		if err := tx.Commit(ctx); err != nil {
			return "", false, fmt.Errorf("store: set session access mode commit: %w", err)
		}
		return current, false, nil
	}
	if _, err := tx.Exec(ctx,
		`UPDATE sessions SET access_mode = $3, updated_at = now() WHERE tenant_id = $1 AND session_id = $2`,
		tenantID, sessionID, mode); err != nil {
		return "", false, fmt.Errorf("store: set session access mode update: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return "", false, fmt.Errorf("store: set session access mode commit: %w", err)
	}
	return mode, true, nil
}

// SetChildAccessMode applies a parent's access mode to a freshly created
// child session (sub-agent spawn or fork). A child created by the same
// transaction that inserted it starts at the default; this is the one
// inheritance write. It is idempotent and a missing child is a no-op since the
// create path already inserted it.
func (s *Store) SetChildAccessMode(ctx context.Context, tenantID, childSessionID uuid.UUID, mode string) error {
	mode = NormalizeAccessMode(mode)
	if !ValidAccessMode(mode) || mode == AccessModeAsk {
		return nil
	}
	if tenantID == uuid.Nil || childSessionID == uuid.Nil {
		return nil
	}
	if s.sqlite != nil {
		return s.sqlite.setChildAccessMode(ctx, tenantID, childSessionID, mode)
	}
	if _, err := s.pool.Exec(ctx,
		`UPDATE sessions SET access_mode = $3 WHERE tenant_id = $1 AND session_id = $2`,
		tenantID, childSessionID, mode); err != nil {
		return fmt.Errorf("store: inherit session access mode: %w", err)
	}
	return nil
}

// ErrInvalidAccessMode is the typed refusal for an unknown access mode value.
var ErrInvalidAccessMode = errors.New("store: invalid session access mode")
