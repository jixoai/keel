// Package storeadapter implements pluginstore.Store over the dialect-neutral
// core store (internal/store). It is the only adapter the serving graph wires:
// PostgreSQL and SQLite are selected by the core store, so the plugin platform
// never holds a driver pool (PostgreSQL was removed in issue #749).
//
// The adapter owns the contract's input rules (empty plugin id/key rejection,
// dependency vocabulary, the `{}` default document) and translates between
// pluginstore types and the store's plugin-platform rows. It adds no caching
// and no second source of truth.
package storeadapter

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/pluginstore"
	"github.com/jixoai/keel/internal/store"
)

// Store adapts *store.Store to pluginstore.Store.
type Store struct {
	core *store.Store
}

var _ pluginstore.Store = (*Store)(nil)

// New builds the adapter over an opened store. The core store owns the backend
// choice and the schema (PostgreSQL schema.sql or the SQLite tenant v4 file).
func New(core *store.Store) *Store {
	return &Store{core: core}
}

// errStateKey is the contract's empty-id refusal, worded like the in-memory
// adapter so a caller cannot tell the two apart.
var errStateKey = errors.New("pluginstore: plugin id and state key are required")

var errPluginID = errors.New("pluginstore: plugin id is required")

func (s *Store) GetState(ctx context.Context, tenantID uuid.UUID, pluginID, key string) (string, bool, error) {
	value, found, err := s.core.GetPluginState(ctx, tenantID, pluginID, key)
	return value, found, contractError(err)
}

func (s *Store) PutState(ctx context.Context, tenantID uuid.UUID, pluginID, key, value string) error {
	if pluginID == "" || key == "" {
		return errStateKey
	}
	return contractError(s.core.PutPluginState(ctx, tenantID, pluginID, key, value))
}

func (s *Store) DeleteState(ctx context.Context, tenantID uuid.UUID, pluginID, key string) (bool, error) {
	deleted, err := s.core.DeletePluginState(ctx, tenantID, pluginID, key)
	return deleted, contractError(err)
}

func (s *Store) ListState(ctx context.Context, tenantID uuid.UUID, pluginID string) ([]pluginstore.StateEntry, error) {
	rows, err := s.core.ListPluginState(ctx, tenantID, pluginID)
	if err != nil {
		return nil, contractError(err)
	}
	out := make([]pluginstore.StateEntry, 0, len(rows))
	for _, row := range rows {
		out = append(out, pluginstore.StateEntry{
			PluginID: row.PluginID, Key: row.Key, Value: row.Value, UpdatedAt: row.UpdatedAt,
		})
	}
	return out, nil
}

func (s *Store) GetConfig(ctx context.Context, tenantID uuid.UUID, pluginID string) (pluginstore.Config, bool, error) {
	row, found, err := s.core.GetPluginConfig(ctx, tenantID, pluginID)
	if err != nil {
		return pluginstore.Config{}, false, contractError(err)
	}
	if !found {
		return pluginstore.Config{}, false, nil
	}
	return pluginstore.Config{
		PluginID: row.PluginID, Document: row.Document, UpdatedAt: row.UpdatedAt,
	}, true, nil
}

func (s *Store) PutConfig(ctx context.Context, tenantID uuid.UUID, pluginID string, document json.RawMessage) (pluginstore.Config, error) {
	if pluginID == "" {
		return pluginstore.Config{}, errPluginID
	}
	if len(document) == 0 {
		document = json.RawMessage(`{}`)
	}
	if !json.Valid(document) {
		return pluginstore.Config{}, errors.New("pluginstore: config document is not valid JSON")
	}
	row, err := s.core.PutPluginConfig(ctx, tenantID, pluginID, document)
	if err != nil {
		return pluginstore.Config{}, contractError(err)
	}
	return pluginstore.Config{
		PluginID: row.PluginID, Document: row.Document, UpdatedAt: row.UpdatedAt,
	}, nil
}

func (s *Store) PutDependency(ctx context.Context, tenantID uuid.UUID, dependency pluginstore.Dependency) (pluginstore.Dependency, error) {
	if err := pluginstore.ValidateDependency(dependency); err != nil {
		return pluginstore.Dependency{}, err
	}
	if dependency.State == "" {
		dependency.State = pluginstore.DependencyPending
	}
	row, err := s.core.PutPluginDependency(ctx, tenantID, store.PluginDependencyRow{
		PluginID: dependency.PluginID,
		Requires: dependency.Requires,
		State:    dependency.State,
		Reason:   dependency.Reason,
	})
	if err != nil {
		return pluginstore.Dependency{}, contractError(err)
	}
	return pluginstore.Dependency{
		PluginID: row.PluginID, Requires: row.Requires, State: row.State,
		Reason: row.Reason, UpdatedAt: row.UpdatedAt,
	}, nil
}

func (s *Store) ListDependencies(ctx context.Context, tenantID uuid.UUID) ([]pluginstore.Dependency, error) {
	rows, err := s.core.ListPluginDependencies(ctx, tenantID)
	if err != nil {
		return nil, contractError(err)
	}
	out := make([]pluginstore.Dependency, 0, len(rows))
	for _, row := range rows {
		out = append(out, pluginstore.Dependency{
			PluginID: row.PluginID, Requires: row.Requires, State: row.State,
			Reason: row.Reason, UpdatedAt: row.UpdatedAt,
		})
	}
	return out, nil
}

// contractError maps the core store's not-found sentinel onto the plugin
// contract's. No current method surfaces not-found as an error (the read
// methods report found=false), but a future store implementation must not leak
// the core taxonomy through this port.
func contractError(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return pluginstore.ErrNotFound
	}
	return err
}
