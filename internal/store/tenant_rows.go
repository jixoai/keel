// Tenant listing for the operator CLI and the admin surface. Kept separate from
// tenants.go (configuration document) because these are the tenant's identity
// and its quota row — the two facts an operator lists without loading a config
// document.
package store

import (
	"context"

	"fmt"
	"time"

	"github.com/google/uuid"
)

// TenantRecord is a tenant's identity plus its quota row.
type TenantRecord struct {
	TenantID  uuid.UUID
	Name      string
	Quota     TenantQuota
	CreatedAt time.Time
}

// ListTenants returns every tenant ordered by creation time. The operator
// surface lists tenants; tenancy is small (100-200 tenants by architecture
// design), so this is deliberately unpaginated.
func (s *Store) ListTenants(ctx context.Context) ([]TenantRecord, error) {

	return s.sqlite.listTenants(ctx)

}

// ListInitializedTenantIDs returns the tenants whose SQLite tenant file has
// been opened and pinned, ordered by id. It is the routing catalog half of a
// cross-tenant operator scan: a caller fans out over exactly these files and
// never opens an uninitialized tenant (opening one would create its file and
// flip the catalog's initialized mark as a side effect of a read).
//
// A PostgreSQL store fails closed with ErrUnsupported; its global SQL already
// spans all tenants in one database.
func (s *Store) ListInitializedTenantIDs(ctx context.Context) ([]uuid.UUID, error) {
	if s == nil || s.sqlite == nil {
		return nil, fmt.Errorf("%w: initialized tenant ids require the SQLite backend", ErrUnsupported)
	}
	return s.sqlite.initializedTenantIDs(ctx)
}

// GetTenant reads one tenant. found=false is a missing tenant (not an error):
// the CLI reports it and exits non-zero, the HTTP surface answers 404.
func (s *Store) GetTenant(ctx context.Context, tenantID uuid.UUID) (TenantRecord, bool, error) {

	return s.sqlite.getTenant(ctx, tenantID)

}
