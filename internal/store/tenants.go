package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

// ErrNoTenant is returned when a tenant-scoped row does not exist.
var ErrNoTenant = errors.New("store: tenant not found")

// TenantConfigRecord is the persisted configuration document and its revision. The
// store treats Config as opaque JSON: the document schema lives in
// internal/host, not in SQL, so adding a config field never needs a migration.
type TenantConfigRecord struct {
	Config   json.RawMessage
	Revision int64
}

// GetTenantConfig reads a tenant's configuration document. A tenant created
// before the config column existed (or without a write) reports "{}" at
// revision 1.
func (s *Store) GetTenantConfig(ctx context.Context, tenantID uuid.UUID) (TenantConfigRecord, error) {

	return s.getSQLiteTenantConfig(ctx, tenantID)

}

// SetTenantConfig replaces a tenant's configuration and bumps the revision in
// one statement. It returns the new revision; concurrent writers therefore see
// distinct, monotonically increasing values (the revision is an update counter,
// not a compare-and-swap token).
func (s *Store) SetTenantConfig(ctx context.Context, tenantID uuid.UUID, config json.RawMessage) (int64, error) {
	if len(config) == 0 {
		config = json.RawMessage("{}")
	}
	if !json.Valid(config) {
		return 0, fmt.Errorf("store: tenant config is not valid JSON")
	}

	return s.setSQLiteTenantConfig(ctx, tenantID, config)

}

// GetTenantRevision returns just the config revision, for callers that poll
// for changes without loading the document.
func (s *Store) GetTenantRevision(ctx context.Context, tenantID uuid.UUID) (int64, error) {

	return s.getSQLiteTenantRevision(ctx, tenantID)

}
