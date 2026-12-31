package store

// SQLite implementation of the per-session access mode (change
// keel-composer-model-context-access, #745). Same semantics as the PostgreSQL
// path in session_access_mode.go: the mode is one TEXT column on the tenant's
// sessions row (schema v35), reads default a pre-column row to `ask`, writes
// are tenant-scoped and a missing or foreign session is ErrNoSession.

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/sqliteadapter"
)

func (b *sqliteBackend) getSessionAccessMode(ctx context.Context, tenantID, sessionID uuid.UUID) (string, error) {
	var mode string
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT COALESCE(access_mode, 'ask') FROM sessions WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String()).Scan(&mode)
	})
	if errors.Is(err, ErrNoTenant) || errors.Is(err, ErrNoTenantScope) || errors.Is(err, ErrNotFound) {
		return "", ErrNoSession
	}
	if err != nil {
		return "", fmt.Errorf("store: get session access mode: %w", err)
	}
	return NormalizeAccessMode(mode), nil
}

func (b *sqliteBackend) setSessionAccessMode(ctx context.Context, tenantID, sessionID uuid.UUID, mode string) (string, bool, error) {
	var current string
	var changed bool
	err := b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		err := tx.QueryRow(ctx,
			`SELECT COALESCE(access_mode, 'ask') FROM sessions WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String()).Scan(&current)
		if errors.Is(err, ErrNotFound) {
			return ErrNoSession
		}
		if err != nil {
			return err
		}
		current = NormalizeAccessMode(current)
		if current == mode {
			return nil
		}
		if _, err := tx.Exec(ctx,
			`UPDATE sessions SET access_mode = ?3, updated_at = ?4 WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String(), mode, microsNow()); err != nil {
			return err
		}
		changed = true
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrNoSession) || errors.Is(err, ErrNoTenant) || errors.Is(err, ErrNoTenantScope) {
			return "", false, ErrNoSession
		}
		return "", false, fmt.Errorf("store: set session access mode: %w", err)
	}
	if changed {
		return mode, true, nil
	}
	return current, false, nil
}

func (b *sqliteBackend) setChildAccessMode(ctx context.Context, tenantID, childSessionID uuid.UUID, mode string) error {
	return b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		_, err := tx.Exec(ctx,
			`UPDATE sessions SET access_mode = ?3 WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), childSessionID.String(), mode)
		return err
	})
}
