package store

// SQLite implementation of the session fork fact and its cleanup primitives
// (tenant schema v19).
//
// The fork origin is a projection on the tenant sessions row, exactly like
// PostgreSQL's sessions.fork_* columns: the child references the parent ledger
// prefix (parent id, origin seq, tree/config/tool-manifest hashes, run-snapshot
// anchor); no event, manifest row or byte is copied. Every statement runs in
// the tenant's own file and still carries tenant_id, so a foreign tenant's fork
// can never be read or re-pointed even though the tenant guard is the backstop.
//
// The three outcomes of SessionFork are preserved: found=true is a fork,
// found=false with a nil error is a normal session, and ErrNoSession means the
// session row does not exist for the tenant.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/sessionfork"
	"github.com/jixoai/keel/internal/store/sqliteadapter"
)

func (b *sqliteBackend) sessionFork(ctx context.Context, tenantID, sessionID uuid.UUID) (sessionfork.Fact, bool, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return sessionfork.Fact{}, false, ErrNoSession
	}
	var (
		parent             sql.NullString
		origin, anchor     int64
		tree, config, mani sql.NullString
	)
	err := b.tenantRead(ctx, tenantID, func(q TenantQuerier) error {
		return q.QueryRow(ctx,
			`SELECT fork_parent_session_id, fork_origin_seq, fork_tree_hash,
			        fork_config_hash, fork_tool_manifest_hash, fork_anchor_seq
			   FROM sessions WHERE tenant_id = $1 AND session_id = $2`,
			tenantID.String(), sessionID.String()).
			Scan(&parent, &origin, &tree, &config, &mani, &anchor)
	})
	if err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrNoTenant) || errors.Is(err, ErrNoTenantScope) {
			return sessionfork.Fact{}, false, ErrNoSession
		}
		return sessionfork.Fact{}, false, fmt.Errorf("store: read session fork: %w", err)
	}
	if !parent.Valid || parent.String == "" {
		return sessionfork.Fact{}, false, nil
	}
	parsed, err := uuid.Parse(parent.String)
	if err != nil {
		return sessionfork.Fact{}, false, fmt.Errorf("store: read session fork: parse parent: %w", err)
	}
	fact := sessionfork.Fact{
		ParentSessionID: parsed,
		OriginSeq:       origin,
		AnchorSeq:       anchor,
	}
	if tree.Valid {
		fact.TreeHash = tree.String
	}
	if config.Valid {
		fact.ConfigHash = config.String
	}
	if mani.Valid {
		fact.ToolManifestHash = mani.String
	}
	return fact, true, nil
}

func (b *sqliteBackend) recordSessionFork(ctx context.Context, tenantID, sessionID uuid.UUID, fact sessionfork.Fact) error {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return errors.New("store: fork fact needs tenant and session")
	}
	if !fact.Valid() {
		return errors.New("store: fork fact needs a parent session and a non-negative origin")
	}
	var conflict error
	err := b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		now := microsNow()
		tag, err := tx.Exec(ctx,
			`UPDATE sessions
			    SET fork_parent_session_id = $3,
			        fork_origin_seq = $4,
			        fork_tree_hash = $5,
			        fork_config_hash = $6,
			        fork_tool_manifest_hash = $7,
			        fork_anchor_seq = $8,
			        updated_at = $9
			  WHERE tenant_id = $1 AND session_id = $2
			    AND (fork_parent_session_id IS NULL OR fork_parent_session_id = $3)`,
			tenantID.String(), sessionID.String(), fact.ParentSessionID.String(),
			fact.OriginSeq, fact.TreeHash, fact.ConfigHash, fact.ToolManifestHash,
			fact.AnchorSeq, now)
		if err != nil {
			return fmt.Errorf("store: record session fork: %w", err)
		}
		if tag.RowsAffected() == 1 {
			return nil
		}
		// Either the session is missing or it already belongs to another
		// origin. Both are refusals, never a silent re-point.
		var existing sql.NullString
		err = tx.QueryRow(ctx,
			`SELECT fork_parent_session_id FROM sessions
			  WHERE tenant_id = $1 AND session_id = $2`,
			tenantID.String(), sessionID.String()).Scan(&existing)
		if errors.Is(err, ErrNotFound) {
			return ErrNoSession
		}
		if err != nil {
			return fmt.Errorf("store: read session fork: %w", err)
		}
		existingParent := uuid.Nil
		if existing.Valid && existing.String != "" {
			parsed, parseErr := uuid.Parse(existing.String)
			if parseErr != nil {
				return fmt.Errorf("store: read session fork: parse parent: %w", parseErr)
			}
			existingParent = parsed
		}
		conflict = fmt.Errorf("store: session %s is already forked from %s, not %s",
			sessionID, existingParent, fact.ParentSessionID)
		return nil
	})
	if err != nil {
		return err
	}
	return conflict
}

func (b *sqliteBackend) clearSessionFork(ctx context.Context, tenantID, sessionID uuid.UUID) error {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return errors.New("store: clear fork fact needs tenant and session")
	}
	return b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		if _, err := tx.Exec(ctx,
			`UPDATE sessions
			    SET fork_parent_session_id = NULL, fork_origin_seq = 0,
			        fork_tree_hash = NULL, fork_config_hash = NULL,
			        fork_tool_manifest_hash = NULL, fork_anchor_seq = 0,
			        updated_at = $3
			  WHERE tenant_id = $1 AND session_id = $2`,
			tenantID.String(), sessionID.String(), microsNow()); err != nil {
			return fmt.Errorf("store: clear session fork: %w", err)
		}
		return nil
	})
}

func (b *sqliteBackend) ensureSessionActive(ctx context.Context, tenantID, sessionID uuid.UUID) error {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return errors.New("store: revive session needs tenant and session")
	}
	return b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		if _, err := tx.Exec(ctx,
			`UPDATE sessions SET archived_at = NULL, updated_at = $3
			  WHERE tenant_id = $1 AND session_id = $2`,
			tenantID.String(), sessionID.String(), microsNow()); err != nil {
			return fmt.Errorf("store: revive session: %w", err)
		}
		return nil
	})
}

func (b *sqliteBackend) deleteSessionIfEmpty(ctx context.Context, tenantID, sessionID uuid.UUID) (bool, error) {
	if tenantID == uuid.Nil || sessionID == uuid.Nil {
		return false, errors.New("store: delete session needs tenant and session")
	}
	var deleted bool
	err := b.withTenantWrite(ctx, tenantID, func(tx *sqliteadapter.Tx) error {
		tag, err := tx.Exec(ctx,
			`DELETE FROM sessions
			  WHERE tenant_id = $1 AND session_id = $2
			    AND NOT EXISTS (SELECT 1 FROM events e
			                     WHERE e.tenant_id = $1 AND e.session_id = $2)
			    AND NOT EXISTS (SELECT 1 FROM runs r
			                     WHERE r.tenant_id = $1 AND r.session_id = $2)
			    AND NOT EXISTS (SELECT 1 FROM task_cards c
			                     WHERE c.tenant_id = $1 AND c.session_id = $2)
			    AND NOT EXISTS (SELECT 1 FROM session_placement pl
			                     WHERE pl.tenant_id = $1 AND pl.session_id = $2)
			    AND NOT EXISTS (SELECT 1 FROM submissions sub
			                     WHERE sub.tenant_id = $1 AND sub.session_id = $2)
			    AND NOT EXISTS (SELECT 1 FROM session_checkpoint_policies pol
			                     WHERE pol.tenant_id = $1 AND pol.session_id = $2)`,
			tenantID.String(), sessionID.String())
		if err != nil {
			return fmt.Errorf("store: delete empty session: %w", err)
		}
		deleted = tag.RowsAffected() > 0
		return nil
	})
	if err != nil {
		return false, err
	}
	return deleted, nil
}
