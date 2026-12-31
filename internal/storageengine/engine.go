// Package storageengine describes Keel's compiled-in storage engines: the
// stable kind, the capabilities an engine truthfully provides, the settings an
// operator may set on a mount and a strict validator for one mount's spec.
//
// The package is data and validation only. It converts capabilities to the
// dialect-neutral contract (internal/store/storage) but never opens a database
// and never imports internal/store, so descriptors and validation stay usable
// by config loading before any adapter exists.
//
// v1 compiles exactly one engine: sqlite — github.com/liustack/sqlite, the
// embedded private SQLite that is Keel's built-in data engine. A Registry
// advertises only the engines it was constructed with; configuring an
// unreported kind (for example the removed "postgres" engine) fails validation
// before any connection is opened.
package storageengine

import (
	"sort"

	"github.com/jixoai/keel/internal/store/storage"
)

// Kind is the stable identifier of a storage engine. It is persisted in mount
// config and in the binding audit, so a value never changes once released.
type Kind string

const (
	// KindSQLite is the embedded, file-backed liustack/sqlite engine. It is
	// always compiled in and is the one built-in engine.
	KindSQLite Kind = "sqlite"
)

// Capabilities declares what an engine actually provides. The first five fields
// mirror storage.Capabilities and must stay semantically identical to what the
// adapter declares at runtime; the last three describe how the engine is
// deployed and have no adapter counterpart.
type Capabilities struct {
	// Durable means rows survive a process restart.
	Durable bool `json:"durable"`
	// Migrations means the engine owns and applies its schema idempotently.
	Migrations bool `json:"migrations"`
	// RowLevelSecurity means the engine itself enforces tenant isolation in the
	// database. liustack/sqlite reports false: isolation is the repository's
	// tenant predicates, the tenant-file boundary and the guard triggers.
	RowLevelSecurity bool `json:"rowLevelSecurity"`
	// CrossProcessLeases means a lease/lock is visible to another process.
	// liustack/sqlite reports false: a process-local lease plus the writer lock
	// is the supported single-process profile.
	CrossProcessLeases bool `json:"crossProcessLeases"`
	// ListenNotify means a database-level pub/sub channel (SQL LISTEN/NOTIFY).
	// liustack/sqlite reports false; it pushes change notifications through its
	// own cdc/queue API instead, which is not SQL LISTEN/NOTIFY.
	ListenNotify bool `json:"listenNotify"`
	// Embedded means the engine runs inside the Keel process with no external
	// service to install or configure.
	Embedded bool `json:"embedded"`
	// MultiProcess means more than one process may use the same engine
	// location for leases. liustack/sqlite is single-process for leases; its
	// cdc/queue Follow still sees commits made by other processes.
	MultiProcess bool `json:"multiProcess"`
	// RequiresDSN means an operator must supply a connection string through
	// an environment variable before the engine can open anything.
	RequiresDSN bool `json:"requiresDSN"`
}

// StorageCapabilities converts to the adapter contract's capability set. The
// engine traits (Embedded, MultiProcess, RequiresDSN) have no contract
// counterpart and are dropped.
func (c Capabilities) StorageCapabilities() storage.Capabilities {
	return storageCapabilities(c)
}

// storageCapabilities is the one field-by-field mapping, kept unexported so the
// exported method cannot drift from it.
func storageCapabilities(c Capabilities) storage.Capabilities {
	return storage.Capabilities{
		Durable:            c.Durable,
		Migrations:         c.Migrations,
		RowLevelSecurity:   c.RowLevelSecurity,
		CrossProcessLeases: c.CrossProcessLeases,
		ListenNotify:       c.ListenNotify,
	}
}

// CapabilitiesFromStorage fills the five shared adapter guarantees; the three
// engine traits stay zero and must be declared by the engine itself, because
// they cannot be inferred from the adapter.
func CapabilitiesFromStorage(c storage.Capabilities) Capabilities {
	return Capabilities{
		Durable:            c.Durable,
		Migrations:         c.Migrations,
		RowLevelSecurity:   c.RowLevelSecurity,
		CrossProcessLeases: c.CrossProcessLeases,
		ListenNotify:       c.ListenNotify,
	}
}

// SettingField describes one operator-facing mount setting for API/UI
// rendering. Key is the configuration key (snake_case, matching the TOML key);
// Kind is one of "string", "path", "env", "int", "int64", "duration", "bool"
// or "enum". Enum lists the accepted values for an enum. Default is the value
// an omitted key takes; nil means "no implied value". Secret marks a field
// whose entered value must be masked; no v1 field carries a secret value
// because DSNs are read from the environment by name.
type SettingField struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Kind     string   `json:"kind"`
	Required bool     `json:"required"`
	Secret   bool     `json:"secret"`
	Enum     []string `json:"enum,omitempty"`
	Default  any      `json:"default,omitempty"`
}

// Descriptor is the truthful, read-only description of one engine. Version is
// empty when the version is only known after the engine opens a location;
// BuiltIn marks the compiled-in engine that needs no external service (sqlite).
type Descriptor struct {
	Kind         Kind           `json:"kind"`
	DisplayName  string         `json:"displayName"`
	Version      string         `json:"version,omitempty"`
	Capabilities Capabilities   `json:"capabilities"`
	Settings     []SettingField `json:"settings"`
	BuiltIn      bool           `json:"builtIn"`
}

// Engine is one compiled-in storage engine: its descriptor and the strict
// validator for a mount that selects it. Validate must reject every spec that
// is not exactly this engine's shape, naming the mount and the offending field.
type Engine interface {
	Descriptor() Descriptor
	Validate(spec MountSpec) error
}

// Registry is an immutable set of engines. The zero value is an empty registry;
// use NewRegistry or Builtins to construct one.
type Registry struct {
	engines map[Kind]Engine
}

// NewRegistry builds a registry from the given engines. A later engine with the
// same Kind replaces an earlier one; nil engines are skipped. Validation and
// descriptor listing only ever see the resulting set, so a kind that was not
// passed in cannot be configured.
func NewRegistry(engines ...Engine) *Registry {
	r := &Registry{engines: make(map[Kind]Engine, len(engines))}
	for _, engine := range engines {
		if engine == nil {
			continue
		}
		r.engines[engine.Descriptor().Kind] = engine
	}
	return r
}

// Builtins returns the registry of engines compiled into this binary: sqlite
// only. It is constructed fresh on every call so callers cannot mutate a
// shared set.
func Builtins() *Registry {
	return NewRegistry(SQLiteEngine{})
}

// Lookup returns the engine for kind and whether it is registered. A nil
// registry has no engines.
func (r *Registry) Lookup(kind Kind) (Engine, bool) {
	if r == nil {
		return nil, false
	}
	engine, ok := r.engines[kind]
	return engine, ok
}

// List returns one descriptor per registered engine in stable kind order. The
// descriptors are copies: mutating the returned settings slice does not affect
// the registry.
func (r *Registry) List() []Descriptor {
	if r == nil {
		return nil
	}
	descriptors := make([]Descriptor, 0, len(r.engines))
	for _, engine := range r.engines {
		descriptors = append(descriptors, engine.Descriptor())
	}
	sort.Slice(descriptors, func(i, j int) bool {
		return descriptors[i].Kind < descriptors[j].Kind
	})
	return descriptors
}
