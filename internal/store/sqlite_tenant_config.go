package store

// Tenant configuration documents on the SQLite control database.
//
// PostgreSQL keeps tenants.config / config_revision in the control schema:
// board switches, telemetry and model-selection policy are operator/topology
// data, not tenant ledger rows. SQLite's catalog carries the same columns
// (control schema v3), so the board flag gate, the superagent config reader and
// the settings surfaces read and write one document without opening a tenant
// file.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/store/storage"
)

func (s *Store) getSQLiteTenantConfig(ctx context.Context, tenantID uuid.UUID) (TenantConfigRecord, error) {
	var (
		raw string
		rev int64
	)
	err := s.ControlDB().QueryRow(ctx,
		`SELECT config, config_revision FROM tenants WHERE tenant_id = $1`,
		tenantID.String()).Scan(&raw, &rev)
	if errors.Is(err, storage.ErrNotFound) {
		return TenantConfigRecord{}, ErrNoTenant
	}
	if err != nil {
		return TenantConfigRecord{}, fmt.Errorf("store: get tenant config: %w", err)
	}
	if raw == "" {
		raw = "{}"
	}
	return TenantConfigRecord{Config: json.RawMessage(raw), Revision: rev}, nil
}

func (s *Store) setSQLiteTenantConfig(ctx context.Context, tenantID uuid.UUID, config json.RawMessage) (int64, error) {
	tx, err := s.ControlDB().Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("store: set tenant config: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var revision int64
	err = tx.QueryRow(ctx,
		`UPDATE tenants
		    SET config = $2, config_revision = config_revision + 1
		  WHERE tenant_id = $1
		  RETURNING config_revision`,
		tenantID.String(), string(config)).Scan(&revision)
	if errors.Is(err, storage.ErrNotFound) {
		return 0, ErrNoTenant
	}
	if err != nil {
		return 0, fmt.Errorf("store: set tenant config: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("store: set tenant config: %w", err)
	}
	return revision, nil
}

func (s *Store) getSQLiteTenantRevision(ctx context.Context, tenantID uuid.UUID) (int64, error) {
	var revision int64
	err := s.ControlDB().QueryRow(ctx,
		`SELECT config_revision FROM tenants WHERE tenant_id = $1`,
		tenantID.String()).Scan(&revision)
	if errors.Is(err, storage.ErrNotFound) {
		return 0, ErrNoTenant
	}
	if err != nil {
		return 0, fmt.Errorf("store: get tenant revision: %w", err)
	}
	return revision, nil
}
