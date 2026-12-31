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

	return s.sqlite.getPluginState(ctx, tenantID, pluginID, key)

}

// PutPluginState writes one opaque key, preserving the row identity and
// refreshing updated_at.
func (s *Store) PutPluginState(ctx context.Context, tenantID uuid.UUID, pluginID, key, value string) error {

	return s.sqlite.putPluginState(ctx, tenantID, pluginID, key, value)

}

// DeletePluginState removes one opaque key and reports whether a row existed.
func (s *Store) DeletePluginState(ctx context.Context, tenantID uuid.UUID, pluginID, key string) (bool, error) {

	return s.sqlite.deletePluginState(ctx, tenantID, pluginID, key)

}

// ListPluginState lists one plugin's keys ordered by key.
func (s *Store) ListPluginState(ctx context.Context, tenantID uuid.UUID, pluginID string) ([]PluginStateRow, error) {

	return s.sqlite.listPluginState(ctx, tenantID, pluginID)

}

// GetPluginConfig reads one plugin's configuration document. found=false is a
// missing document (not an error).
func (s *Store) GetPluginConfig(ctx context.Context, tenantID uuid.UUID, pluginID string) (PluginConfigRow, bool, error) {

	return s.sqlite.getPluginConfig(ctx, tenantID, pluginID)

}

// PutPluginConfig writes one plugin's configuration document and returns the
// stored row (a jsonb backend normalizes the document).
func (s *Store) PutPluginConfig(ctx context.Context, tenantID uuid.UUID, pluginID string, document json.RawMessage) (PluginConfigRow, error) {

	return s.sqlite.putPluginConfig(ctx, tenantID, pluginID, document)

}

// PutPluginDependency writes the assembly answer for one plugin and returns the
// stored row.
func (s *Store) PutPluginDependency(ctx context.Context, tenantID uuid.UUID, dependency PluginDependencyRow) (PluginDependencyRow, error) {

	return s.sqlite.putPluginDependency(ctx, tenantID, dependency)

}

// ListPluginDependencies lists every dependency row for one tenant ordered by
// plugin id.
func (s *Store) ListPluginDependencies(ctx context.Context, tenantID uuid.UUID) ([]PluginDependencyRow, error) {

	return s.sqlite.listPluginDependencies(ctx, tenantID)

}
