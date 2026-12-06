package harnessapi

// The storage seam: /v1/storage/* reads and writes the deployment's mount and
// binding topology.
//
// The API does not import the Manager (that would pull the store stack into the
// HTTP contract), and the Manager does not import this package. The host wires
// an adapter in cmd/keel. Every DTO here is a redacted projection: a mount
// carries a location a reader may see (a SQLite path, or a PostgreSQL schema plus
// the environment VARIABLE name) and never a DSN value.
//
// Scope is deliberately narrow:
//   - reads: engines (compiled-in descriptors), mounts, one mount, bindings;
//   - one probe: a read-only health check of a declared mount;
//   - one write: the binding matrix under a global revision compare-and-swap;
//   - one stream: mount/binding change facts over SSE (StorageEventSource).
// There is no mount CRUD (mounts are infrastructure config).

import (
	"context"
	"errors"

	"github.com/jixoai/keel/internal/storageengine"
	"github.com/jixoai/keel/internal/storageregistry"
)

// StorageService is the seam the host implements over storagemount.Manager.
type StorageService interface {
	// Engines lists the compiled-in engine descriptors. It must not touch a
	// database: the route works on a deployment whose core is unreachable.
	Engines() []storageengine.Descriptor
	// Mounts is the redacted projection of every declared mount plus the core
	// mount name and the current global binding revision.
	Mounts() []StorageMount
	// Mount returns one declared mount by name. ok=false means "not declared".
	Mount(name string) (StorageMount, bool)
	// Probe checks one declared mount read-only. A returned error is the probe
	// failure; the returned status still describes what was seen.
	Probe(ctx context.Context, name string) (StorageMount, error)
	// Bindings returns the persisted matrix and the global revision.
	Bindings() StorageBindings
	// PutBindings applies a rebind under a global revision compare-and-swap.
	// It returns the new revision.
	PutBindings(ctx context.Context, updates map[string]string, expectedRevision int64, actor string) (int64, error)
}

// StorageEventSource is the optional realtime half of the storage seam: a
// super-admin client tails mount/binding facts instead of polling. A host that
// does not implement it (or does not pass StorageEvents) reports
// storage.events=false and the SSE route answers 503.
//
// The seam is a cursor rather than a channel of a package-owned type so the
// host adapter converts one fact at read time: no relay goroutine is created
// per connection.
type StorageEventSource interface {
	// SubscribeStorageEvents registers one reader. The deployment subscriber
	// budget is finite; exceeding it is an error the route maps to 503.
	SubscribeStorageEvents() (StorageEventCursor, error)
}

// StorageEventCursor is one live reader of storage change facts.
type StorageEventCursor interface {
	// Next blocks until one fact is available, the subscription ends, or ctx is
	// done. ok=false means the stream is over; the caller returns.
	Next(ctx context.Context) (event StorageEvent, ok bool)
	// Close releases the subscription. It is idempotent and must be called by
	// the handler (defer).
	Close()
}

// StorageEvent is one topology change fact on the wire. It is deliberately
// coarse: a mount name, a health value, the binding revision and the scope
// names a write touched. A client re-reads the projections; the event never
// carries a DSN, a row or a path beyond what StorageMount already redacts.
type StorageEvent struct {
	// Type is "bindings" (a committed write) or "mount" (a completed probe).
	Type     string   `json:"type"`
	Revision int64    `json:"revision,omitempty"`
	Mount    string   `json:"mount,omitempty"`
	Health   string   `json:"health,omitempty"`
	Scopes   []string `json:"scopes,omitempty"`
	At       string   `json:"at,omitempty"`
}

// StorageEventsSnapshot is the first SSE frame: the current projections, so a
// reconnected client does not need a second GET round trip before rendering.
type StorageEventsSnapshot struct {
	CoreMount string               `json:"coreMount"`
	Revision  int64                `json:"bindingsRevision"`
	Mounts    []StorageMount       `json:"mounts"`
	Bindings  []StorageBindingView `json:"bindings"`
}

// Storage write refusals the HTTP layer maps to statuses. The registry owns the
// scope/revision vocabulary; a host adapter returns these sentinels (or wraps
// them) so the mapping stays typed instead of matching error text.
var (
	// ErrStorageCoreImmutable reports a request to rebind core.
	ErrStorageCoreImmutable = storageregistry.ErrCoreImmutable
	// ErrStorageRevisionConflict reports a stale expectedRevision.
	ErrStorageRevisionConflict = storageregistry.ErrRevisionConflict
	// ErrStorageInvalidScope reports a scope outside the v1 binding set.
	ErrStorageInvalidScope = storageregistry.ErrInvalidScope
	// ErrStorageInvalidMountName reports an empty target mount.
	ErrStorageInvalidMountName = storageregistry.ErrInvalidMountName
	// ErrStorageNoBindings reports an empty update set.
	ErrStorageNoBindings = storageregistry.ErrNoBindings
	// ErrStorageUndeclaredMount reports a target mount the config does not
	// declare. The host adapter maps its own mount-level refusal onto it.
	ErrStorageUndeclaredMount = errors.New("harnessapi: the target mount is not declared")
)

// StorageMount is one mount's public view. CheckedAt is empty when the mount has
// not been probed since the process started.
type StorageMount struct {
	Name        string   `json:"name"`
	Engine      string   `json:"engine"`
	Core        bool     `json:"core"`
	BoundScopes []string `json:"boundScopes,omitempty"`
	Location    string   `json:"location"`
	Health      string   `json:"health"`
	Detail      string   `json:"detail,omitempty"`
	CheckedAt   string   `json:"checkedAt,omitempty"`
}

// StorageBindings is the scope -> mount matrix and the revision a write compares.
type StorageBindings struct {
	Revision int64                `json:"revision"`
	Bindings []StorageBindingView `json:"bindings"`
}

// StorageBindingView is one scope bound to a mount.
type StorageBindingView struct {
	Scope     string `json:"scope"`
	Mount     string `json:"mount"`
	Revision  int64  `json:"revision"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

// StorageEnginesResponse is GET /v1/storage/engines.
type StorageEnginesResponse struct {
	Engines []StorageEngineView `json:"engines"`
}

// StorageEngineView is one engine descriptor on the wire. It mirrors
// storageengine.Descriptor without exposing Go types, so the contract does not
// move when the engine package does.
type StorageEngineView struct {
	Kind         string                      `json:"kind"`
	DisplayName  string                      `json:"displayName"`
	Version      string                      `json:"version,omitempty"`
	BuiltIn      bool                        `json:"builtIn"`
	Capabilities StorageEngineCapabilities   `json:"capabilities"`
	Settings     []StorageEngineSettingField `json:"settings"`
}

// StorageEngineCapabilities is the truthful capability set of one engine.
type StorageEngineCapabilities struct {
	Durable            bool `json:"durable"`
	Migrations         bool `json:"migrations"`
	RowLevelSecurity   bool `json:"rowLevelSecurity"`
	CrossProcessLeases bool `json:"crossProcessLeases"`
	ListenNotify       bool `json:"listenNotify"`
	Embedded           bool `json:"embedded"`
	MultiProcess       bool `json:"multiProcess"`
	RequiresDSN        bool `json:"requiresDSN"`
}

// StorageEngineSettingField is one operator-facing setting of an engine.
type StorageEngineSettingField struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Kind     string   `json:"kind"`
	Required bool     `json:"required"`
	Secret   bool     `json:"secret"`
	Enum     []string `json:"enum,omitempty"`
	Default  any      `json:"default,omitempty"`
}

// storageEngineViews converts engine descriptors to the wire shape. The
// conversion is one-way and field-by-field so a new engine field is a conscious
// contract change, not a silent addition to a client's payload.
func storageEngineViews(descriptors []storageengine.Descriptor) []StorageEngineView {
	views := make([]StorageEngineView, 0, len(descriptors))
	for _, descriptor := range descriptors {
		view := StorageEngineView{
			Kind:        string(descriptor.Kind),
			DisplayName: descriptor.DisplayName,
			Version:     descriptor.Version,
			BuiltIn:     descriptor.BuiltIn,
			Capabilities: StorageEngineCapabilities{
				Durable:            descriptor.Capabilities.Durable,
				Migrations:         descriptor.Capabilities.Migrations,
				RowLevelSecurity:   descriptor.Capabilities.RowLevelSecurity,
				CrossProcessLeases: descriptor.Capabilities.CrossProcessLeases,
				ListenNotify:       descriptor.Capabilities.ListenNotify,
				Embedded:           descriptor.Capabilities.Embedded,
				MultiProcess:       descriptor.Capabilities.MultiProcess,
				RequiresDSN:        descriptor.Capabilities.RequiresDSN,
			},
		}
		for _, field := range descriptor.Settings {
			view.Settings = append(view.Settings, StorageEngineSettingField{
				Key: field.Key, Label: field.Label, Kind: field.Kind,
				Required: field.Required, Secret: field.Secret,
				Enum: field.Enum, Default: field.Default,
			})
		}
		views = append(views, view)
	}
	return views
}

// storageBindingsView converts the seam's matrix to the wire shape.
func storageBindingsView(set StorageBindings) StorageBindings {
	out := StorageBindings{Revision: set.Revision, Bindings: make([]StorageBindingView, 0, len(set.Bindings))}
	out.Bindings = append(out.Bindings, set.Bindings...)
	sortBindingsByScope(out.Bindings)
	return out
}

// sortBindingsByScope orders rows so a response is byte-stable.
func sortBindingsByScope(bindings []StorageBindingView) {
	for i := 1; i < len(bindings); i++ {
		for j := i; j > 0 && bindings[j].Scope < bindings[j-1].Scope; j-- {
			bindings[j], bindings[j-1] = bindings[j-1], bindings[j]
		}
	}
}

// StorageMountsResponse is GET /v1/storage/mounts.
type StorageMountsResponse struct {
	CoreMount string         `json:"coreMount"`
	Revision  int64          `json:"bindingsRevision"`
	Mounts    []StorageMount `json:"mounts"`
}

// StorageProbeResponse is POST /v1/storage/mounts/{name}/probe.
type StorageProbeResponse struct {
	Mount StorageMount `json:"mount"`
	// Error is the probe failure, if any. The HTTP status is 200 when the mount
	// was probed and 503 when the probe itself failed: the response still
	// describes the mount either way.
	Error string `json:"error,omitempty"`
	// Code is set to storage_probe_failed on a failed probe so a client can tell
	// the failure apart from an unwired deployment (also 503).
	Code string `json:"code,omitempty"`
}

// StorageBindingsResponse is GET /v1/storage/bindings.
type StorageBindingsResponse = StorageBindings

// StorageBindingsWriteRequest is PUT /v1/storage/bindings.
type StorageBindingsWriteRequest struct {
	// Bindings maps a scope to a mount name. core is refused.
	Bindings map[string]string `json:"bindings"`
	// ExpectedRevision is the global revision the caller read. A stale value is
	// a 409 and changes nothing.
	ExpectedRevision int64 `json:"expectedRevision"`
}

// StorageBindingsWriteResponse is the answer to a committed rebind. It always
// says restart_required: the running process keeps the namespaces it opened.
type StorageBindingsWriteResponse struct {
	Revision        int64                `json:"revision"`
	RestartRequired bool                 `json:"restartRequired"`
	Bindings        []StorageBindingView `json:"bindings"`
}
