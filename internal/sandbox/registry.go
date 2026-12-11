package sandbox

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Definitions is the sandbox definition registry. Slice 1 ships the process-local
// implementation (design §11): a sandbox maps host paths on this node, so a
// shared database row would need an explicit node-affinity story before it may
// exist. The interface is the seam the durable, node-affine store replaces.
type Definitions interface {
	List(ctx context.Context, tenantID uuid.UUID) ([]Definition, error)
	// Get resolves a definition by id or name inside the tenant. A foreign
	// tenant's definition is reported as not found.
	Get(ctx context.Context, tenantID uuid.UUID, ref string) (Definition, bool, error)
	Create(ctx context.Context, def Definition) (Definition, error)
	Update(ctx context.Context, def Definition) (Definition, error)
	Delete(ctx context.Context, tenantID, id uuid.UUID) error
}

// MemoryDefinitions is the process-local registry. It is safe for concurrent
// use; definitions are small documents and the registry is not a hot path.
type MemoryDefinitions struct {
	mu      sync.Mutex
	tenants map[uuid.UUID]map[uuid.UUID]Definition
	now     func() time.Time
}

// NewMemoryDefinitions builds an empty registry.
func NewMemoryDefinitions() *MemoryDefinitions {
	return &MemoryDefinitions{
		tenants: make(map[uuid.UUID]map[uuid.UUID]Definition),
		now:     func() time.Time { return time.Now().UTC() },
	}
}

// List implements Definitions, sorted by name.
func (m *MemoryDefinitions) List(_ context.Context, tenantID uuid.UUID) ([]Definition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	tenant := m.tenants[tenantID]
	out := make([]Definition, 0, len(tenant))
	for _, def := range tenant {
		out = append(out, def)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Get implements Definitions.
func (m *MemoryDefinitions) Get(_ context.Context, tenantID uuid.UUID, ref string) (Definition, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	tenant := m.tenants[tenantID]
	if ref == "" {
		return Definition{}, false, nil
	}
	if id, err := uuid.Parse(ref); err == nil {
		def, ok := tenant[id]
		return def, ok, nil
	}
	for _, def := range tenant {
		if def.Name == ref {
			return def, true, nil
		}
	}
	return Definition{}, false, nil
}

// Create implements Definitions.
func (m *MemoryDefinitions) Create(_ context.Context, def Definition) (Definition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	tenant := m.tenants[def.Owner.TenantID]
	if tenant == nil {
		tenant = make(map[uuid.UUID]Definition)
		m.tenants[def.Owner.TenantID] = tenant
	}
	for _, existing := range tenant {
		if existing.Name == def.Name {
			return Definition{}, errorf(CodeConflict, "a sandbox named %q already exists", def.Name)
		}
	}
	now := m.now()
	if def.ID == uuid.Nil {
		def.ID = uuid.New()
	}
	def.Revision = 1
	def.CreatedAt, def.UpdatedAt = now, now
	tenant[def.ID] = def
	return def, nil
}

// Update implements Definitions. The name may not collide with another sandbox.
func (m *MemoryDefinitions) Update(_ context.Context, def Definition) (Definition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	tenant := m.tenants[def.Owner.TenantID]
	current, ok := tenant[def.ID]
	if !ok {
		return Definition{}, errorf(CodeNotFound, "the sandbox does not exist")
	}
	for id, existing := range tenant {
		if id != def.ID && existing.Name == def.Name {
			return Definition{}, errorf(CodeConflict, "a sandbox named %q already exists", def.Name)
		}
	}
	def.Revision = current.Revision + 1
	def.CreatedAt = current.CreatedAt
	def.UpdatedAt = m.now()
	tenant[def.ID] = def
	return def, nil
}

// Delete implements Definitions.
func (m *MemoryDefinitions) Delete(_ context.Context, tenantID, id uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	tenant := m.tenants[tenantID]
	if _, ok := tenant[id]; !ok {
		return errorf(CodeNotFound, "the sandbox does not exist")
	}
	delete(tenant, id)
	return nil
}
