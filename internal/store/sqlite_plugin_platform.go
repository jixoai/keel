//go:build sqlite

// Plugin platform state/config/dependency on SQLite (tenant schema v4).
//
// Every row lives in the owning tenant's file and every statement carries
// tenant_id. UUIDs are TEXT; the configuration document and the requirement
// list are TEXT JSON; updated_at is INTEGER Unix microseconds. The columns and
// defaults mirror PostgreSQL's plugin_state/plugin_config/plugin_dependency, so
// the PostgreSQL SQL in plugin_platform.go and this file answer the same
// contract (internal/pluginstore).
//
// A plugin's state and its dependency row are written by different operations
// and do not need a shared transaction, so each method is one statement on the
// tenant file. Nothing here spans files.

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

func (b *sqliteBackend) getPluginState(ctx context.Context, tenantID uuid.UUID, pluginID, key string) (string, bool, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return "", false, fmt.Errorf("store: get plugin state: %w", err)
	}
	defer release()
	var value string
	err = db.QueryRow(ctx,
		`SELECT value FROM plugin_state
		 WHERE tenant_id = $1 AND plugin_id = $2 AND key = $3`,
		tenantID.String(), pluginID, key).Scan(&value)
	if errors.Is(err, ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("store: get plugin state: %w", err)
	}
	return value, true, nil
}

func (b *sqliteBackend) putPluginState(ctx context.Context, tenantID uuid.UUID, pluginID, key, value string) error {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("store: put plugin state: %w", err)
	}
	defer release()
	now := microsNow()
	if _, err := db.Exec(ctx,
		`INSERT INTO plugin_state (tenant_id, plugin_id, key, value, updated_at)
		 VALUES ($1,$2,$3,$4,$5)
		 ON CONFLICT (tenant_id, plugin_id, key)
		 DO UPDATE SET value = EXCLUDED.value, updated_at = EXCLUDED.updated_at`,
		tenantID.String(), pluginID, key, value, now); err != nil {
		return fmt.Errorf("store: put plugin state: %w", err)
	}
	return nil
}

func (b *sqliteBackend) deletePluginState(ctx context.Context, tenantID uuid.UUID, pluginID, key string) (bool, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return false, fmt.Errorf("store: delete plugin state: %w", err)
	}
	defer release()
	tag, err := db.Exec(ctx,
		`DELETE FROM plugin_state
		 WHERE tenant_id = $1 AND plugin_id = $2 AND key = $3`,
		tenantID.String(), pluginID, key)
	if err != nil {
		return false, fmt.Errorf("store: delete plugin state: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

func (b *sqliteBackend) listPluginState(ctx context.Context, tenantID uuid.UUID, pluginID string) ([]PluginStateRow, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("store: list plugin state: %w", err)
	}
	defer release()
	rows, err := db.Query(ctx,
		`SELECT plugin_id, key, value, updated_at FROM plugin_state
		 WHERE tenant_id = $1 AND plugin_id = $2 ORDER BY key COLLATE BINARY`,
		tenantID.String(), pluginID)
	if err != nil {
		return nil, fmt.Errorf("store: list plugin state: %w", err)
	}
	defer rows.Close()
	out := make([]PluginStateRow, 0)
	for rows.Next() {
		var (
			row       PluginStateRow
			updatedAt int64
		)
		if err := rows.Scan(&row.PluginID, &row.Key, &row.Value, &updatedAt); err != nil {
			return nil, fmt.Errorf("store: scan plugin state: %w", err)
		}
		row.UpdatedAt = microTime(updatedAt)
		out = append(out, row)
	}
	return out, rows.Err()
}

func (b *sqliteBackend) getPluginConfig(ctx context.Context, tenantID uuid.UUID, pluginID string) (PluginConfigRow, bool, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return PluginConfigRow{}, false, fmt.Errorf("store: get plugin config: %w", err)
	}
	defer release()
	var (
		row       PluginConfigRow
		document  string
		updatedAt int64
	)
	err = db.QueryRow(ctx,
		`SELECT plugin_id, document, updated_at FROM plugin_config
		 WHERE tenant_id = $1 AND plugin_id = $2`,
		tenantID.String(), pluginID).Scan(&row.PluginID, &document, &updatedAt)
	if errors.Is(err, ErrNotFound) {
		return PluginConfigRow{}, false, nil
	}
	if err != nil {
		return PluginConfigRow{}, false, fmt.Errorf("store: get plugin config: %w", err)
	}
	row.Document = json.RawMessage(document)
	row.UpdatedAt = microTime(updatedAt)
	return row, true, nil
}

func (b *sqliteBackend) putPluginConfig(ctx context.Context, tenantID uuid.UUID, pluginID string, document json.RawMessage) (PluginConfigRow, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return PluginConfigRow{}, fmt.Errorf("store: put plugin config: %w", err)
	}
	defer release()
	now := microsNow()
	var (
		row       PluginConfigRow
		stored    string
		updatedAt int64
	)
	err = db.QueryRow(ctx,
		`INSERT INTO plugin_config (tenant_id, plugin_id, document, updated_at)
		 VALUES ($1,$2,$3,$4)
		 ON CONFLICT (tenant_id, plugin_id)
		 DO UPDATE SET document = EXCLUDED.document, updated_at = EXCLUDED.updated_at
		 RETURNING plugin_id, document, updated_at`,
		tenantID.String(), pluginID, string(document), now).Scan(
		&row.PluginID, &stored, &updatedAt)
	if err != nil {
		return PluginConfigRow{}, fmt.Errorf("store: put plugin config: %w", err)
	}
	row.Document = json.RawMessage(stored)
	row.UpdatedAt = microTime(updatedAt)
	return row, nil
}

func (b *sqliteBackend) putPluginDependency(ctx context.Context, tenantID uuid.UUID, dependency PluginDependencyRow) (PluginDependencyRow, error) {
	requires, err := json.Marshal(dependency.Requires)
	if err != nil {
		return PluginDependencyRow{}, fmt.Errorf("store: encode plugin requires: %w", err)
	}
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return PluginDependencyRow{}, fmt.Errorf("store: put plugin dependency: %w", err)
	}
	defer release()
	now := microsNow()
	var (
		row           PluginDependencyRow
		storedRequire string
		updatedAt     int64
	)
	err = db.QueryRow(ctx,
		`INSERT INTO plugin_dependency (tenant_id, plugin_id, requires, state, reason, updated_at)
		 VALUES ($1,$2,$3,$4,$5,$6)
		 ON CONFLICT (tenant_id, plugin_id) DO UPDATE SET
		     requires = EXCLUDED.requires,
		     state = EXCLUDED.state,
		     reason = EXCLUDED.reason,
		     updated_at = EXCLUDED.updated_at
		 RETURNING plugin_id, requires, state, reason, updated_at`,
		tenantID.String(), dependency.PluginID, string(requires),
		dependency.State, dependency.Reason, now).Scan(
		&row.PluginID, &storedRequire, &row.State, &row.Reason, &updatedAt)
	if err != nil {
		return PluginDependencyRow{}, fmt.Errorf("store: put plugin dependency: %w", err)
	}
	if err := json.Unmarshal([]byte(storedRequire), &row.Requires); err != nil {
		return PluginDependencyRow{}, fmt.Errorf("store: decode plugin requires: %w", err)
	}
	row.UpdatedAt = microTime(updatedAt)
	return row, nil
}

func (b *sqliteBackend) listPluginDependencies(ctx context.Context, tenantID uuid.UUID) ([]PluginDependencyRow, error) {
	db, release, err := b.tenantDB(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("store: list plugin dependencies: %w", err)
	}
	defer release()
	rows, err := db.Query(ctx,
		`SELECT plugin_id, requires, state, reason, updated_at FROM plugin_dependency
		 WHERE tenant_id = $1 ORDER BY plugin_id COLLATE BINARY`, tenantID.String())
	if err != nil {
		return nil, fmt.Errorf("store: list plugin dependencies: %w", err)
	}
	defer rows.Close()
	out := make([]PluginDependencyRow, 0)
	for rows.Next() {
		var (
			row       PluginDependencyRow
			requires  string
			updatedAt int64
		)
		if err := rows.Scan(&row.PluginID, &requires, &row.State, &row.Reason, &updatedAt); err != nil {
			return nil, fmt.Errorf("store: scan plugin dependency: %w", err)
		}
		if err := json.Unmarshal([]byte(requires), &row.Requires); err != nil {
			return nil, fmt.Errorf("store: decode plugin requires: %w", err)
		}
		row.UpdatedAt = microTime(updatedAt)
		out = append(out, row)
	}
	return out, rows.Err()
}
