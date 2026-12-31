package store

// SQLite implementation of the per-session access mode (change
// keel-composer-model-context-access, #745). Same semantics as the store's
// public surface in session_access_mode.go: the mode is one TEXT column on the
// tenant's sessions row (schema v35), reads default a pre-column row to `ask`,
// writes are tenant-scoped and a missing or foreign session is ErrNoSession.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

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

// transitionSessionAccessMode writes the mode inside one tenant transaction and
// returns the before value, the persisted after value and whether it changed.
// The before read and the update share the transaction, so the audit row the
// caller writes next can never attribute a change to a stale "before" value
// under concurrent writers (the write slot serializes them).
func (b *sqliteBackend) transitionSessionAccessMode(ctx context.Context, tenantID, sessionID uuid.UUID, mode string) (string, string, bool, error) {
	var before string
	var changed bool
	err := b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		err := tx.QueryRow(ctx,
			`SELECT COALESCE(access_mode, 'ask') FROM sessions WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String()).Scan(&before)
		if errors.Is(err, ErrNotFound) {
			return ErrNoSession
		}
		if err != nil {
			return err
		}
		before = NormalizeAccessMode(before)
		if before == mode {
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
			return "", "", false, ErrNoSession
		}
		return "", "", false, fmt.Errorf("store: set session access mode: %w", err)
	}
	if changed {
		return before, mode, true, nil
	}
	return before, before, false, nil
}

// transitionSessionAccessModeWithAudit writes the mode and appends the
// session.access_mode audit row in ONE tenant transaction (change
// keel-composer-model-context-access, #745 review P2): a crash or a failing
// audit insert can never leave `full` stored without its audit row, and there
// is no compensating rollback that could overwrite a concurrent human change.
// An unchanged write writes neither row (changed=false). The before value is
// read and used inside the same transaction, so the audit row always carries
// the exact before/after pair even under concurrent writers.
func (b *sqliteBackend) transitionSessionAccessModeWithAudit(ctx context.Context, tenantID, sessionID uuid.UUID, mode string, audit AuthEvent) (string, string, bool, error) {
	var before string
	var changed bool
	err := b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		err := tx.QueryRow(ctx,
			`SELECT COALESCE(access_mode, 'ask') FROM sessions WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String()).Scan(&before)
		if errors.Is(err, ErrNotFound) {
			return ErrNoSession
		}
		if err != nil {
			return err
		}
		before = NormalizeAccessMode(before)
		if before == mode {
			return nil
		}
		if _, err := tx.Exec(ctx,
			`UPDATE sessions SET access_mode = ?3, updated_at = ?4 WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String(), mode, microsNow()); err != nil {
			return err
		}
		audit.TenantID = tenantID
		if audit.Detail == nil {
			audit.Detail = map[string]any{}
		}
		audit.Detail["sessionId"] = sessionID.String()
		audit.Detail["before"] = before
		audit.Detail["after"] = mode
		if b.accessModeAuditFail != nil {
			if err := b.accessModeAuditFail(); err != nil {
				return fmt.Errorf("%w: %v", ErrAuditWriteFailed, err)
			}
		}
		if err := insertAuthEventTx(ctx, tx, audit); err != nil {
			return fmt.Errorf("%w: %v", ErrAuditWriteFailed, err)
		}
		changed = true
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrAuditWriteFailed) {
			return "", "", false, err
		}
		if errors.Is(err, ErrNoSession) || errors.Is(err, ErrNoTenant) || errors.Is(err, ErrNoTenantScope) {
			return "", "", false, ErrNoSession
		}
		return "", "", false, fmt.Errorf("store: set session access mode with audit: %w", err)
	}
	if changed {
		return before, mode, true, nil
	}
	return before, before, false, nil
}

// insertAuthEventTx appends one auth_events row inside the caller's tenant
// transaction. It mirrors recordAuthEvent's validation and JSON encoding so a
// store-level atomic write produces the exact same row shape.
func insertAuthEventTx(ctx context.Context, tx *sqliteadapter.Tx, event AuthEvent) error {
	if event.TenantID == uuid.Nil {
		return invalidIdentity("record auth event", "tenant id is required")
	}
	event.Kind = strings.TrimSpace(event.Kind)
	if event.Kind == "" {
		return invalidIdentity("record auth event", "kind is required")
	}
	if event.Result == "" {
		event.Result = AuthResultOK
	}
	detail := event.Detail
	if detail == nil {
		detail = map[string]any{}
	}
	raw, err := json.Marshal(detail)
	if err != nil {
		return invalidIdentity("record auth event", "detail is not JSON: %v", err)
	}
	var accountID, actorID any
	if event.AccountID != nil {
		accountID = event.AccountID.String()
	}
	if event.ActorAccountID != nil {
		actorID = event.ActorAccountID.String()
	}
	var id int64
	if err := tx.QueryRow(ctx,
		`INSERT INTO auth_events
		    (tenant_id, account_id, actor_account_id, kind, result, detail, created_at)
		 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)
		 RETURNING event_id`,
		event.TenantID.String(), accountID, actorID, event.Kind, event.Result,
		string(raw), microsNow()).Scan(&id); err != nil {
		return err
	}
	return nil
}
