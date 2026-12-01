//go:build sqlite

// Stored tenant model settings on SQLite (tenant schema v13).
//
// The semantics are PostgreSQL's (internal/store/model_settings.go): one row per
// tenant holds the accepted models-document override, the history table is an
// append-only audit of every accepted transition, and the revision is the
// change identity that never decreases — it is derived over both tables, so a
// reset still advances it. A read with no override reports the history head, so
// a client's change identity never moves backwards after a reset.
//
// SQLite has no advisory lock. The read-derive-write runs inside one
// BEGIN IMMEDIATE transaction on the tenant file (with the tenant's FIFO write
// slot held), which is the same serialization point every other tenant write
// uses: two concurrent writers cannot both claim the same revision.

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

// getModelSettings reads the tenant's stored override, or the history head when
// there is none. A tenant that was never provisioned (no catalog row) answers
// found=false, exactly like PostgreSQL's "no settings row": settings are keyed
// by the tenant a session names, independent of the tenants row.
func (b *sqliteBackend) getModelSettings(ctx context.Context, tenantID uuid.UUID) (json.RawMessage, int64, time.Time, bool, error) {
	var (
		document  []byte
		revision  int64
		updatedAt int64
		found     bool
	)
	err := b.tenantRead(ctx, tenantID, func(db TenantQuerier) error {
		err := db.QueryRow(ctx,
			`SELECT document, revision, updated_at FROM model_settings WHERE tenant_id = $1`,
			tenantID.String()).Scan(&document, &revision, &updatedAt)
		if err == nil {
			found = true
			return nil
		}
		if !errors.Is(err, ErrNotFound) {
			return fmt.Errorf("store: get model settings: %w", err)
		}
		// No override: the revision is the history head (0 before anything was
		// ever written), and updated_at is the newest history transition.
		var headRevision, headAt int64
		if err := db.QueryRow(ctx,
			`SELECT COALESCE(MAX(revision), 0), COALESCE(MAX(created_at), 0)
			 FROM model_settings_history WHERE tenant_id = $1`,
			tenantID.String()).Scan(&headRevision, &headAt); err != nil {
			return fmt.Errorf("store: get model settings history head: %w", err)
		}
		revision = headRevision
		updatedAt = headAt
		return nil
	})
	if errors.Is(err, ErrNoTenant) {
		return nil, 0, time.Time{}, false, nil
	}
	if err != nil {
		return nil, 0, time.Time{}, false, err
	}
	if !found {
		var at time.Time
		if updatedAt > 0 {
			at = microTime(updatedAt)
		}
		return nil, revision, at, false, nil
	}
	return json.RawMessage(document), revision, microTime(updatedAt), true, nil
}

// setModelSettings stores the tenant's override as the next revision and
// appends the matching history row in one tenant transaction. expectedRevision
// guards the write exactly like PostgreSQL (0 means "no expectation").
func (b *sqliteBackend) setModelSettings(ctx context.Context, tenantID uuid.UUID, expectedRevision int64, document json.RawMessage) (int64, error) {
	if len(document) == 0 || !json.Valid(document) {
		return 0, fmt.Errorf("store: model settings document is not valid JSON")
	}
	var (
		next    int64
		current int64
	)
	now := microsNow()
	err := b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		var err error
		current, err = sqliteModelSettingsRevision(ctx, tx, tenantID)
		if err != nil {
			return err
		}
		if expectedRevision > 0 && expectedRevision != current {
			return &ModelSettingsConflictError{Current: current}
		}
		next = current + 1
		if _, err := tx.Exec(ctx,
			`INSERT INTO model_settings (tenant_id, revision, document, updated_at)
			 VALUES ($1, $2, $3, $4)
			 ON CONFLICT (tenant_id) DO UPDATE
			 SET revision = excluded.revision, document = excluded.document, updated_at = excluded.updated_at`,
			tenantID.String(), next, string(document), now); err != nil {
			return fmt.Errorf("store: set model settings: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO model_settings_history (tenant_id, revision, document, source, created_at)
			 VALUES ($1, $2, $3, $4, $5)`,
			tenantID.String(), next, string(document), ModelSettingsSourceStored, now); err != nil {
			return fmt.Errorf("store: write model settings history: %w", err)
		}
		return nil
	})
	if err != nil {
		return current, err
	}
	return next, nil
}

// deleteModelSettings clears the override and appends the reset to the history.
// A tenant with no override is ErrNoModelSettings; the expected revision is
// checked against the override row's revision first, exactly as on PostgreSQL.
func (b *sqliteBackend) deleteModelSettings(ctx context.Context, tenantID uuid.UUID, expectedRevision int64) (int64, error) {
	var (
		next      int64
		rowRev    int64
		conflict  int64
		noRow     bool
		committed bool
	)
	now := microsNow()
	err := b.withTenantWriteTx(ctx, tenantID, func(tx storage.Tx) error {
		err := tx.QueryRow(ctx,
			`SELECT revision FROM model_settings WHERE tenant_id = $1`,
			tenantID.String()).Scan(&rowRev)
		if errors.Is(err, ErrNotFound) {
			noRow = true
			return nil
		}
		if err != nil {
			return fmt.Errorf("store: read model settings: %w", err)
		}
		if expectedRevision > 0 && expectedRevision != rowRev {
			conflict = rowRev
			return nil
		}
		current, err := sqliteModelSettingsRevision(ctx, tx, tenantID)
		if err != nil {
			return err
		}
		next = current + 1
		if _, err := tx.Exec(ctx,
			`DELETE FROM model_settings WHERE tenant_id = $1`, tenantID.String()); err != nil {
			return fmt.Errorf("store: delete model settings: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO model_settings_history (tenant_id, revision, document, source, created_at)
			 VALUES ($1, $2, NULL, $3, $4)`,
			tenantID.String(), next, ModelSettingsSourceDeployment, now); err != nil {
			return fmt.Errorf("store: write model settings history: %w", err)
		}
		committed = true
		return nil
	})
	if err != nil {
		return 0, err
	}
	if noRow {
		return 0, ErrNoModelSettings
	}
	if conflict > 0 {
		return conflict, &ModelSettingsConflictError{Current: conflict}
	}
	if !committed {
		return 0, ErrNoModelSettings
	}
	return next, nil
}

// sqliteModelSettingsRevision derives the tenant's current revision: the
// override row's revision, or the history head when no override is stored.
func sqliteModelSettingsRevision(ctx context.Context, tx storage.Tx, tenantID uuid.UUID) (int64, error) {
	var current int64
	if err := tx.QueryRow(ctx,
		`SELECT MAX(
		     COALESCE((SELECT revision FROM model_settings WHERE tenant_id = $1), 0),
		     COALESCE((SELECT MAX(revision) FROM model_settings_history WHERE tenant_id = $1), 0)
		 )`, tenantID.String()).Scan(&current); err != nil {
		return 0, fmt.Errorf("store: read model settings revision: %w", err)
	}
	return current, nil
}
