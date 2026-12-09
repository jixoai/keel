package store

// SQLite implementation of the per-session checkpoint policy override (tenant
// schema v19).
//
// The semantics are the PostgreSQL ones in session_checkpoint_policy.go:
//
//   - Get: found=false with a nil error means the session exists but has no
//     override; ErrNoSession means the tenant/session pair does not exist. The
//     two-hop read (override, then session probe) keeps "no override" and
//     "missing session" distinguishable, which the UI and the runner rely on.
//   - Set: a guarded upsert cannot create an override for a missing session;
//     every accepted write bumps revision.
//   - Delete: clearing is a delete, not an empty document; a missing session is
//     ErrNoSession, a session without an override is a no-op.
//
// The document is opaque JSON: internal/compaction owns its schema and the
// server always narrows it against the tenant policy before use.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/sqliteadapter"
)

func (b *sqliteBackend) getSessionCheckpointPolicy(ctx context.Context, tenantID, sessionID uuid.UUID) (SessionCheckpointPolicy, bool, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return SessionCheckpointPolicy{}, false, ErrNoSession
	}
	var (
		raw string
		rev int64
	)
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT policy, revision FROM session_checkpoint_policies
			  WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String()).Scan(&raw, &rev)
	})
	if errors.Is(err, ErrNotFound) {
		var exists int64
		if probeErr := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
			return q.QueryRow(ctx,
				`SELECT EXISTS (SELECT 1 FROM sessions WHERE tenant_id = ?1 AND session_id = ?2)`,
				tenantID.String(), sessionID.String()).Scan(&exists)
		}); probeErr != nil {
			if errors.Is(probeErr, ErrNoTenant) || errors.Is(probeErr, ErrNoTenantScope) {
				return SessionCheckpointPolicy{}, false, ErrNoSession
			}
			return SessionCheckpointPolicy{}, false, fmt.Errorf("store: session probe: %w", probeErr)
		}
		if exists == 0 {
			return SessionCheckpointPolicy{}, false, ErrNoSession
		}
		return SessionCheckpointPolicy{}, false, nil
	}
	if err != nil {
		if errors.Is(err, ErrNoTenant) || errors.Is(err, ErrNoTenantScope) {
			return SessionCheckpointPolicy{}, false, ErrNoSession
		}
		return SessionCheckpointPolicy{}, false, fmt.Errorf("store: get session checkpoint policy: %w", err)
	}
	if raw == "" {
		raw = "{}"
	}
	return SessionCheckpointPolicy{Policy: json.RawMessage(raw), Revision: rev}, true, nil
}

func (b *sqliteBackend) setSessionCheckpointPolicy(ctx context.Context, tenantID, sessionID uuid.UUID, document json.RawMessage) (int64, error) {
	if len(document) == 0 {
		document = json.RawMessage("{}")
	}
	if !json.Valid(document) {
		return 0, fmt.Errorf("store: session checkpoint policy is not valid JSON")
	}
	// PostgreSQL stores the document as jsonb, which discards insignificant
	// whitespace. Compact here so a SQLite row has the same stable shape; key
	// order is preserved (jsonb may reorder, but the document is opaque to the
	// store and narrowing never depends on order).
	var compact bytes.Buffer
	if err := json.Compact(&compact, document); err != nil {
		return 0, fmt.Errorf("store: session checkpoint policy is not valid JSON")
	}
	document = compact.Bytes()
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return 0, ErrNoSession
	}
	var revision int64
	err := b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		now := microsNow()
		err := tx.QueryRow(ctx,
			`INSERT INTO session_checkpoint_policies (tenant_id, session_id, policy, revision, updated_at)
			 SELECT ?1, ?2, ?3, 1, ?4
			 WHERE EXISTS (SELECT 1 FROM sessions WHERE tenant_id = ?1 AND session_id = ?2)
			 ON CONFLICT (tenant_id, session_id) DO UPDATE
			 SET policy = excluded.policy,
			     revision = session_checkpoint_policies.revision + 1,
			     updated_at = excluded.updated_at
			 RETURNING revision`,
			tenantID.String(), sessionID.String(), string(document), now).Scan(&revision)
		if errors.Is(err, ErrNotFound) {
			return ErrNoSession
		}
		return err
	})
	if err != nil {
		if errors.Is(err, ErrNoSession) {
			return 0, ErrNoSession
		}
		if errors.Is(err, ErrNoTenant) || errors.Is(err, ErrNoTenantScope) {
			return 0, ErrNoSession
		}
		return 0, fmt.Errorf("store: set session checkpoint policy: %w", err)
	}
	return revision, nil
}

func (b *sqliteBackend) deleteSessionCheckpointPolicy(ctx context.Context, tenantID, sessionID uuid.UUID) error {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return ErrNoSession
	}
	err := b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		tag, err := tx.Exec(ctx,
			`DELETE FROM session_checkpoint_policies
			  WHERE tenant_id = ?1 AND session_id = ?2`,
			tenantID.String(), sessionID.String())
		if err != nil {
			return fmt.Errorf("store: delete session checkpoint policy: %w", err)
		}
		if tag.RowsAffected() > 0 {
			return nil
		}
		var exists int64
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM sessions WHERE tenant_id = ?1 AND session_id = ?2)`,
			tenantID.String(), sessionID.String()).Scan(&exists); err != nil {
			return fmt.Errorf("store: session probe: %w", err)
		}
		if exists == 0 {
			return ErrNoSession
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrNoSession) {
			return ErrNoSession
		}
		if errors.Is(err, ErrNoTenant) || errors.Is(err, ErrNoTenantScope) {
			return ErrNoSession
		}
		return fmt.Errorf("store: delete session checkpoint policy: %w", err)
	}
	return nil
}
