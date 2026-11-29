// Plugin platform storage: opaque state keys, one JSON configuration document
// per plugin and the dependency status the host computed at the last assembly.
//
// These rows are tenant-scoped and belong to the plugin platform contract
// (internal/pluginstore). The store owns the SQL for both backends; the
// contract adapter (internal/pluginstore/storeadapter) validates inputs and
// translates the result rows. The install inventory (`plugins`) stays in
// plugin.go and is deliberately not written here: two writers would overwrite
// each other's version, state and timestamps.
//
// PostgreSQL keeps the jsonb columns and now(); SQLite stores the same JSON as
// TEXT and the timestamps as INTEGER Unix microseconds in the tenant file
// (sqlite_plugin_platform.go, tenant schema v4). Every SQLite query carries
// tenant_id.

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// PluginStateRow is one opaque plugin state key.
type PluginStateRow struct {
	PluginID  string
	Key       string
	Value     string
	UpdatedAt time.Time
}

// PluginConfigRow is one plugin's opaque configuration document.
type PluginConfigRow struct {
	PluginID  string
	Document  json.RawMessage
	UpdatedAt time.Time
}

// PluginDependencyRow is the assembly answer persisted for one plugin.
type PluginDependencyRow struct {
	PluginID string
	// Requires is the manifest's requirement list, in declaration order.
	Requires []string
	// State is one of pluginstore.DependencyReady/Pending/Failed/Stopped.
	State  string
	Reason string
	// UpdatedAt is set by the backend when the row is written.
	UpdatedAt time.Time
}

// GetPluginState reads one opaque key. found=false is a missing row (not an
// error); a foreign tenant's row and a missing row are indistinguishable.
func (s *Store) GetPluginState(ctx context.Context, tenantID uuid.UUID, pluginID, key string) (string, bool, error) {
	if s.sqlite != nil {
		return s.sqlite.getPluginState(ctx, tenantID, pluginID, key)
	}
	var value string
	err := s.pool.QueryRow(ctx,
		`SELECT value FROM plugin_state
		 WHERE tenant_id = $1 AND plugin_id = $2 AND key = $3`,
		tenantID, pluginID, key).Scan(&value)
	if errors.Is(err, ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("store: get plugin state: %w", err)
	}
	return value, true, nil
}

// PutPluginState writes one opaque key, preserving the row identity and
// refreshing updated_at.
func (s *Store) PutPluginState(ctx context.Context, tenantID uuid.UUID, pluginID, key, value string) error {
	if s.sqlite != nil {
		return s.sqlite.putPluginState(ctx, tenantID, pluginID, key, value)
	}
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO plugin_state (tenant_id, plugin_id, key, value, updated_at)
		 VALUES ($1,$2,$3,$4,now())
		 ON CONFLICT (tenant_id, plugin_id, key)
		 DO UPDATE SET value = EXCLUDED.value, updated_at = now()`,
		tenantID, pluginID, key, value); err != nil {
		return fmt.Errorf("store: put plugin state: %w", err)
	}
	return nil
}

// DeletePluginState removes one opaque key and reports whether a row existed.
func (s *Store) DeletePluginState(ctx context.Context, tenantID uuid.UUID, pluginID, key string) (bool, error) {
	if s.sqlite != nil {
		return s.sqlite.deletePluginState(ctx, tenantID, pluginID, key)
	}
	tag, err := s.pool.Exec(ctx,
		`DELETE FROM plugin_state
		 WHERE tenant_id = $1 AND plugin_id = $2 AND key = $3`,
		tenantID, pluginID, key)
	if err != nil {
		return false, fmt.Errorf("store: delete plugin state: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// ListPluginState lists one plugin's keys ordered by key.
func (s *Store) ListPluginState(ctx context.Context, tenantID uuid.UUID, pluginID string) ([]PluginStateRow, error) {
	if s.sqlite != nil {
		return s.sqlite.listPluginState(ctx, tenantID, pluginID)
	}
	rows, err := s.pool.Query(ctx,
		`SELECT plugin_id, key, value, updated_at FROM plugin_state
		 WHERE tenant_id = $1 AND plugin_id = $2 ORDER BY key COLLATE "C"`,
		tenantID, pluginID)
	if err != nil {
		return nil, fmt.Errorf("store: list plugin state: %w", err)
	}
	defer rows.Close()
	out := make([]PluginStateRow, 0)
	for rows.Next() {
		var row PluginStateRow
		if err := rows.Scan(&row.PluginID, &row.Key, &row.Value, &row.UpdatedAt); err != nil {
			return nil, fmt.Errorf("store: scan plugin state: %w", err)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// GetPluginConfig reads one plugin's configuration document. found=false is a
// missing document (not an error).
func (s *Store) GetPluginConfig(ctx context.Context, tenantID uuid.UUID, pluginID string) (PluginConfigRow, bool, error) {
	if s.sqlite != nil {
		return s.sqlite.getPluginConfig(ctx, tenantID, pluginID)
	}
	var (
		row      PluginConfigRow
		document []byte
	)
	err := s.pool.QueryRow(ctx,
		`SELECT plugin_id, document, updated_at FROM plugin_config
		 WHERE tenant_id = $1 AND plugin_id = $2`,
		tenantID, pluginID).Scan(&row.PluginID, &document, &row.UpdatedAt)
	if errors.Is(err, ErrNotFound) {
		return PluginConfigRow{}, false, nil
	}
	if err != nil {
		return PluginConfigRow{}, false, fmt.Errorf("store: get plugin config: %w", err)
	}
	row.Document = append(json.RawMessage(nil), document...)
	return row, true, nil
}

// PutPluginConfig writes one plugin's configuration document and returns the
// stored row (a jsonb backend normalizes the document).
func (s *Store) PutPluginConfig(ctx context.Context, tenantID uuid.UUID, pluginID string, document json.RawMessage) (PluginConfigRow, error) {
	if s.sqlite != nil {
		return s.sqlite.putPluginConfig(ctx, tenantID, pluginID, document)
	}
	var (
		row    PluginConfigRow
		stored []byte
	)
	err := s.pool.QueryRow(ctx,
		`INSERT INTO plugin_config (tenant_id, plugin_id, document, updated_at)
		 VALUES ($1,$2,$3::jsonb,now())
		 ON CONFLICT (tenant_id, plugin_id)
		 DO UPDATE SET document = EXCLUDED.document, updated_at = now()
		 RETURNING plugin_id, document, updated_at`,
		tenantID, pluginID, document).Scan(&row.PluginID, &stored, &row.UpdatedAt)
	if err != nil {
		return PluginConfigRow{}, fmt.Errorf("store: put plugin config: %w", err)
	}
	row.Document = append(json.RawMessage(nil), stored...)
	return row, nil
}

// PutPluginDependency writes the assembly answer for one plugin and returns the
// stored row.
func (s *Store) PutPluginDependency(ctx context.Context, tenantID uuid.UUID, dependency PluginDependencyRow) (PluginDependencyRow, error) {
	if s.sqlite != nil {
		return s.sqlite.putPluginDependency(ctx, tenantID, dependency)
	}
	requires, err := json.Marshal(dependency.Requires)
	if err != nil {
		return PluginDependencyRow{}, fmt.Errorf("store: encode plugin requires: %w", err)
	}
	var (
		row           PluginDependencyRow
		storedRequire []byte
	)
	err = s.pool.QueryRow(ctx,
		`INSERT INTO plugin_dependency (tenant_id, plugin_id, requires, state, reason, updated_at)
		 VALUES ($1,$2,$3::jsonb,$4,$5,now())
		 ON CONFLICT (tenant_id, plugin_id) DO UPDATE SET
		     requires = EXCLUDED.requires,
		     state = EXCLUDED.state,
		     reason = EXCLUDED.reason,
		     updated_at = now()
		 RETURNING plugin_id, requires, state, reason, updated_at`,
		tenantID, dependency.PluginID, requires, dependency.State, dependency.Reason).Scan(
		&row.PluginID, &storedRequire, &row.State, &row.Reason, &row.UpdatedAt)
	if err != nil {
		return PluginDependencyRow{}, fmt.Errorf("store: put plugin dependency: %w", err)
	}
	if err := json.Unmarshal(storedRequire, &row.Requires); err != nil {
		return PluginDependencyRow{}, fmt.Errorf("store: decode plugin requires: %w", err)
	}
	return row, nil
}

// ListPluginDependencies lists every dependency row for one tenant ordered by
// plugin id.
func (s *Store) ListPluginDependencies(ctx context.Context, tenantID uuid.UUID) ([]PluginDependencyRow, error) {
	if s.sqlite != nil {
		return s.sqlite.listPluginDependencies(ctx, tenantID)
	}
	rows, err := s.pool.Query(ctx,
		`SELECT plugin_id, requires, state, reason, updated_at FROM plugin_dependency
		 WHERE tenant_id = $1 ORDER BY plugin_id COLLATE "C"`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("store: list plugin dependencies: %w", err)
	}
	defer rows.Close()
	out := make([]PluginDependencyRow, 0)
	for rows.Next() {
		var (
			row      PluginDependencyRow
			requires []byte
		)
		if err := rows.Scan(&row.PluginID, &requires, &row.State, &row.Reason, &row.UpdatedAt); err != nil {
			return nil, fmt.Errorf("store: scan plugin dependency: %w", err)
		}
		if err := json.Unmarshal(requires, &row.Requires); err != nil {
			return nil, fmt.Errorf("store: decode plugin requires: %w", err)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
