// Package storagemount, part two: the runtime Manager.
//
// Manager owns exactly one opened core store and the registry that records
// which mount each data scope is bound to. It is the single place that decides
// what gets opened: the core mount always, and nothing else in this slice
// (board/superagent namespaces still open through their own constructors in
// slice 6).
//
// # What is opened
//
// Only the core mount gets a store.Store. An unbound or non-core mount is
// described (Layout, Status, Probe) but never opened, so an unreachable archive
// mount cannot fail startup and cannot create a file.
//
// # Identity
//
// The guard against pointing core at the wrong database is a pair:
//
//	storage_meta.deployment_id   a random id written on first init
//	<anchor>/storage-identity.json  the same id plus the core mount name and
//	                             a non-secret location hash
//
// On boot the anchor and the database must agree. The matrix:
//
//	anchor   database   result
//	absent   empty      first init: write both
//	absent   populated  adopt: write the anchor from the database
//	present  empty      refuse (ErrIdentityMismatch): the anchor names an
//	                    existing deployment the core path no longer holds
//	present  populated  the ids, core mount and location hash must match
//
// The hash is diagnostic, never a credential.
package storagemount

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/storageengine"
	"github.com/jixoai/keel/internal/storageregistry"

	"github.com/jixoai/keel/internal/store"
	"github.com/jixoai/keel/internal/store/storage"
)

// Manager errors. Each is a deliberate refusal an operator can act on.
var (
	// ErrMountUnconfigured reports a mount name referenced by a binding that the
	// config does not declare.
	ErrMountUnconfigured = errors.New("storagemount: mount is bound but not configured")
	// ErrIdentityMismatch reports an anchor/database disagreement. It covers a
	// present anchor with an empty database and any field mismatch.
	ErrIdentityMismatch = errors.New("storagemount: storage identity mismatch")
	// ErrAnchorInvalid reports an unreadable or malformed anchor file.
	ErrAnchorInvalid = errors.New("storagemount: storage identity anchor is invalid")
	// ErrCoreDSNMissing reports a postgres core mount with no resolved DSN.
	ErrCoreDSNMissing = errors.New("storagemount: core mount DSN is missing")
	// ErrClosed reports an operation on a closed Manager.
	ErrClosed = errors.New("storagemount: manager is closed")
)

// Config is everything Manager needs to open the core mount and explain the
// rest. It mirrors the deployment document's storage section plus the resolved
// secrets and the anchor location.
type Config struct {
	// CoreMount is the mount holding the core namespace. Required.
	CoreMount string
	// Mounts is the declared mount list (already validated by the config loader
	// or by Manager.Open).
	Mounts []storageengine.MountSpec
	// DSNs maps a postgres mount name to its resolved DSN. A sqlite mount needs
	// no entry.
	DSNs map[string]string
	// IdentityFile is the storage-identity.json path. Empty resolves the default
	// (<project>/.keel/storage-identity.json, or $KEEL_HOME/ for keel start).
	IdentityFile string
}

// Deps are the host-supplied seams Manager cannot construct itself.
type Deps struct {
	// TenantID is the serving tenant, adopted into the core catalog on first
	// open (upgrade of the deployment-level plugin inventory).
	TenantID   uuid.UUID
	DisableRLS bool
	// SQLiteObserver receives SQLite engine metrics from the core store.
	SQLiteObserver storage.SQLiteObserver
	// Logger receives mount-named narration. Nil uses slog.Default().
	Logger *slog.Logger
	// Now is the clock for status timestamps. Nil uses time.Now.
	Now func() time.Time
	// OpenStore is a test seam replacing store.Open for the core mount. Nil
	// uses store.Open.
	OpenStore func(ctx context.Context, cfg store.Config) (coreStore, error)
}

// coreStore is the subset of *store.Store Manager uses. It exists so a test can
// substitute a double without a real database.
type coreStore interface {
	ControlDB() storage.DB
	Backend() store.Backend
	Migrate(ctx context.Context) error
	Close()
	CloseError() error
}

// MountStatus is the non-secret health projection of one mount. Location is the
// redacted description (a SQLite path, or a postgres host/database + schema +
// dsn env name); it never carries a DSN value, a user or a password.
type MountStatus struct {
	Name      string             `json:"name"`
	Engine    storageengine.Kind `json:"engine"`
	Core      bool               `json:"core"`
	Bound     []string           `json:"boundScopes,omitempty"`
	Location  string             `json:"location"`
	Health    string             `json:"health"`
	Detail    string             `json:"detail,omitempty"`
	CheckedAt time.Time          `json:"checkedAt,omitempty"`
}

// Mount health values.
const (
	HealthHealthy     = "healthy"
	HealthDegraded    = "degraded"
	HealthUnavailable = "unavailable"
	HealthUnchecked   = "unchecked"
)

// Manager holds the opened core store and the registry rows. It is safe for
// concurrent Status/Probe/Bindings reads.
type Manager struct {
	cfg    Config
	deps   Deps
	logger *slog.Logger
	now    func() time.Time

	core       coreStore
	coreMount  storageengine.MountSpec
	coreLayout Layout
	coreHash   string
	bindings   storageregistry.BindingSet
	dialect    storageregistry.Dialect
	anchor     Anchor

	mu     sync.Mutex
	health map[string]MountStatus
	closed bool
	// subscriptions are the live change-event readers (see events.go). They are
	// woken by Close so an SSE handler never leaks a goroutine.
	subscriptions  map[uint64]*EventSubscription
	nextSubscriber uint64
}

// Anchor is the on-disk identity record. It is written once and then compared;
// it is never a credential.
type Anchor struct {
	DeploymentID string `json:"deployment_id"`
	CoreMount    string `json:"core_mount"`
	CoreIdentity string `json:"core_identity"`
	CreatedAt    string `json:"created_at,omitempty"`
}

// Open validates the mount set, opens the core mount, applies the registry
// migration, seeds defaults, and reconciles the anchor with the database.
// Nothing else is opened.
func Open(ctx context.Context, cfg Config, deps Deps) (*Manager, error) {
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	cfg.CoreMount = strings.TrimSpace(cfg.CoreMount)
	if cfg.CoreMount == "" {
		return nil, fmt.Errorf("storagemount: core mount is required")
	}
	if len(cfg.Mounts) == 0 {
		return nil, fmt.Errorf("storagemount: at least one mount is required")
	}
	if err := storageengine.ValidateMounts(storageengine.Builtins(), cfg.CoreMount, cfg.Mounts); err != nil {
		return nil, fmt.Errorf("storagemount: %w", err)
	}
	coreMount, ok := mountByName(cfg.Mounts, cfg.CoreMount)
	if !ok {
		// ValidateMounts already refused this; the lookup is defensive.
		return nil, fmt.Errorf("storagemount: core mount %q is not declared", cfg.CoreMount)
	}
	layout, err := NewLayout(coreMount)
	if err != nil {
		return nil, err
	}
	identity, err := Identity(coreMount)
	if err != nil {
		return nil, err
	}
	// As a second, redundant uniqueness pass: two mounts resolving to one
	// canonical location would open one database twice.
	if err := checkMountUniqueness(cfg.Mounts); err != nil {
		return nil, err
	}

	storeCfg, err := coreStoreConfig(coreMount, layout, cfg.DSNs, deps)
	if err != nil {
		return nil, err
	}
	// Refuse a known-bad pairing BEFORE opening anything. store.Open creates a
	// missing SQLite file, so a check that ran after it could not promise "no
	// database file was created". This pre-flight covers the case an on-disk
	// anchor can decide without a database: an anchor present while the control
	// file is absent means the anchor names a deployment whose database is gone.
	// A populated database that disagrees on its id is caught after opening,
	// because only the database can say what it is.
	anchorPath, err := resolveAnchorPath(cfg.IdentityFile)
	if err != nil {
		return nil, err
	}
	preflightAnchor, preflightErr := readAnchor(anchorPath)
	if preflightErr != nil && !errors.Is(preflightErr, errAnchorMissing) {
		return nil, preflightErr
	}
	if preflightErr == nil {
		if err := preflightAnchorAgainstLocation(preflightAnchor, cfg.CoreMount, coreMount, layout); err != nil {
			return nil, err
		}
	}

	// A named PostgreSQL schema must exist before the core store's unqualified
	// migration resolves there, and PostgreSQL does not create it for us. This
	// runs only on the open path and only after the on-disk pre-flight, so a
	// refused boot leaves no schema behind; Probe never runs DDL at all.
	if err := ensureCoreSchema(ctx, coreMount, cfg.DSNs); err != nil {
		return nil, err
	}

	openStore := deps.OpenStore
	if openStore == nil {
		openStore = func(ctx context.Context, cfg store.Config) (coreStore, error) {
			return store.Open(ctx, cfg)
		}
	}
	core, err := openStore(ctx, storeCfg)
	if err != nil {
		return nil, fmt.Errorf("storagemount: open core mount %q (%s): %w", cfg.CoreMount, mountKind(coreMount), err)
	}
	fail := func(err error) (*Manager, error) {
		core.Close()
		return nil, err
	}
	if err := core.Migrate(ctx); err != nil {
		return fail(fmt.Errorf("storagemount: migrate core mount %q: %w", cfg.CoreMount, err))
	}
	dialect := storageregistry.Dialect(core.Backend())
	switch dialect {
	case storageregistry.DialectPostgres, storageregistry.DialectSQLite:
	default:
		return fail(fmt.Errorf("storagemount: core mount %q has unsupported backend %q",
			cfg.CoreMount, core.Backend()))
	}
	control := core.ControlDB()
	if control == nil {
		return fail(fmt.Errorf("storagemount: core mount %q exposes no control database", cfg.CoreMount))
	}
	if err := storageregistry.Migrate(ctx, control, dialect); err != nil {
		return fail(err)
	}
	if err := storageregistry.CheckSchema(ctx, control, dialect); err != nil {
		return fail(err)
	}
	// When an anchor exists, the database must already carry the same random
	// deployment id. Check before reconcileCoreMeta/EnsureDefaults: those write
	// defaults, and a fresh database under an existing anchor must be refused
	// without first minting a new id or seeding bindings.
	if preflightErr == nil {
		deploymentID, found, err := storageregistry.DeploymentID(ctx, control, dialect)
		if err != nil {
			return fail(err)
		}
		if !found {
			return fail(fmt.Errorf("%w: anchor %s expects deployment_id %s but the core database has no deployment_id; restore the database or run the reset procedure",
				ErrIdentityMismatch, anchorPath, preflightAnchor.DeploymentID))
		}
		if deploymentID != preflightAnchor.DeploymentID {
			return fail(fmt.Errorf("%w: anchor %s has deployment_id %s but the core database has %s",
				ErrIdentityMismatch, anchorPath, preflightAnchor.DeploymentID, deploymentID))
		}
	}
	// The core identity and mount are recorded before defaults so a
	// half-initialized database can never claim a different core later.
	if err := reconcileCoreMeta(ctx, control, dialect, cfg.CoreMount, identity); err != nil {
		return fail(err)
	}
	bindings, _, err := storageregistry.EnsureDefaults(ctx, control, dialect, cfg.CoreMount,
		[]string{storageregistry.ScopeCore, storageregistry.ScopeBoard, storageregistry.ScopeSuperagent})
	if err != nil {
		return fail(fmt.Errorf("storagemount: seed bindings: %w", err))
	}
	// A binding may name a mount the config no longer declares. That is a
	// startup failure in slice 3.6; here it is reported as a degraded status so
	// the core still serves and the operator can see the drift.
	manager := &Manager{
		cfg:        cfg,
		deps:       deps,
		logger:     logger,
		now:        now,
		core:       core,
		coreMount:  coreMount,
		coreLayout: layout,
		coreHash:   identity,
		bindings:   bindings,
		dialect:    dialect,
		health:     map[string]MountStatus{},
	}
	anchor, err := manager.reconcileAnchor(ctx, control)
	if err != nil {
		return fail(err)
	}
	manager.anchor = anchor
	manager.initialHealth()
	for _, binding := range bindings.Bindings {
		if _, ok := mountByName(cfg.Mounts, binding.Mount); !ok {
			logger.Warn("storage binding references an undeclared mount",
				"scope", binding.Scope, "mount", binding.Mount)
		}
	}
	logger.Info("core storage ready",
		"mount", cfg.CoreMount,
		"engine", string(coreMount.Engine),
		"backend", string(core.Backend()),
		"revision", bindings.Revision)
	return manager, nil
}

// Core returns the opened core store. It is the handle kernel/placement/board
// wiring keeps using.
func (m *Manager) Core() coreStore {
	if m == nil {
		return nil
	}
	return m.core
}

// CoreMount returns the configured core mount name.
func (m *Manager) CoreMount() string {
	if m == nil {
		return ""
	}
	return m.cfg.CoreMount
}

// CoreLayout returns the core mount's derived layout.
func (m *Manager) CoreLayout() Layout { return m.coreLayout }

// Bindings returns the persisted binding set as last read or written.
func (m *Manager) Bindings() storageregistry.BindingSet {
	if m == nil {
		return storageregistry.BindingSet{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.bindings
}

// RefreshBindings re-reads the registry through the core control handle and
// updates the cached set. A binding write performed through another handle (the
// CLI/API path) must call this so Bindings()/List() reflect it; the running
// process still uses the namespaces it already opened (bindings are
// restart-required).
func (m *Manager) RefreshBindings(ctx context.Context) (storageregistry.BindingSet, error) {
	if m == nil {
		return storageregistry.BindingSet{}, ErrClosed
	}
	if m.isClosed() {
		return storageregistry.BindingSet{}, ErrClosed
	}
	set, err := storageregistry.GetBindings(ctx, m.core.ControlDB(), m.dialect)
	if err != nil {
		return storageregistry.BindingSet{}, err
	}
	m.mu.Lock()
	m.bindings = set
	m.mu.Unlock()
	return set, nil
}

// PutBindings applies a rebind through the manager: it validates that every
// target names a DECLARED mount, refuses core (fixed by storage.core_mount),
// delegates the compare-and-swap to the registry inside one transaction and
// refreshes the cached snapshot so BindingFor/List see the new values.
//
// The returned revision is the registry's new global revision. A failed write
// leaves both the registry rows and the cache untouched; a successful one is
// restart-required by design (the running process keeps the namespaces it
// already opened).
func (m *Manager) PutBindings(ctx context.Context, updates map[string]string, expectedRevision int64, actor string) (int64, error) {
	if m == nil {
		return 0, ErrClosed
	}
	if m.isClosed() {
		return 0, ErrClosed
	}
	if len(updates) == 0 {
		return 0, storageregistry.ErrNoBindings
	}
	// Validate scope and target before touching the registry. The registry
	// deliberately does not know the configured mounts, so this is the layer
	// that can say "mount X is not declared".
	for scope, target := range updates {
		if err := storageregistry.ValidateScope(scope); err != nil {
			return 0, err
		}
		if scope == storageregistry.ScopeCore {
			return 0, fmt.Errorf("%w: scope %q is fixed to storage.core_mount", storageregistry.ErrCoreImmutable, scope)
		}
		target = strings.TrimSpace(target)
		if target == "" {
			return 0, fmt.Errorf("%w: scope %q needs a mount name", storageregistry.ErrInvalidMountName, scope)
		}
		if _, ok := m.spec(target); !ok {
			return 0, fmt.Errorf("%w: scope %q targets mount %q, which the config does not declare",
				ErrMountUnconfigured, scope, target)
		}
	}
	revision, err := storageregistry.PutBindings(ctx, m.core.ControlDB(), m.dialect, updates, expectedRevision, actor)
	if err != nil {
		return 0, err
	}
	// The commit is durable: publish before the cache refresh so a reader never
	// sees the new revision on the wire while the event is still missing.
	m.publish(Event{Type: EventBindings, Revision: revision, Scopes: sortedKeys(updates)})
	if _, err := m.RefreshBindings(ctx); err != nil {
		// The write committed; the cache refresh failed. Report the new
		// revision but surface the read failure so a caller does not assume the
		// in-memory view matches.
		return revision, fmt.Errorf("storagemount: bindings committed at revision %d but the cache refresh failed: %w",
			revision, err)
	}
	return revision, nil
}

// Engines returns the compiled-in engine descriptors. It reads no database.
func (m *Manager) Engines() []storageengine.Descriptor {
	return storageengine.Builtins().List()
}

// BindingFor resolves one scope to its bound mount, layout and PostgreSQL DSN.
//
// It reads the cached binding set (RefreshBindings updates it after a write
// through another handle) and answers for core, board and superagent only: a
// plugins query is a programming error, because plugin data follows the mount
// of the module that owns it. A binding naming a mount the config does not
// declare fails with ErrMountUnconfigured; the DSN is empty for a SQLite mount
// and is the resolved secret for a PostgreSQL one, so a caller can hand it to
// an adapter without ever reading the environment.
func (m *Manager) BindingFor(scope string) (storageengine.MountSpec, Layout, string, error) {
	if m == nil {
		return storageengine.MountSpec{}, Layout{}, "", ErrClosed
	}
	switch scope {
	case storageregistry.ScopeCore, storageregistry.ScopeBoard, storageregistry.ScopeSuperagent:
	default:
		return storageengine.MountSpec{}, Layout{}, "", fmt.Errorf("%w: %q is not a binding scope",
			storageregistry.ErrInvalidScope, scope)
	}
	bindings := m.Bindings()
	mountName := ""
	for _, binding := range bindings.Bindings {
		if binding.Scope == scope {
			mountName = binding.Mount
			break
		}
	}
	if mountName == "" {
		// A scope with no row means the registry was not seeded for it. Naming
		// the scope is the useful part: the operator reruns the default seed.
		return storageengine.MountSpec{}, Layout{}, "", fmt.Errorf(
			"%w: no binding row for scope %q (the defaults seed core/board/superagent to the core mount)",
			ErrMountUnconfigured, scope)
	}
	mount, ok := m.spec(mountName)
	if !ok {
		return storageengine.MountSpec{}, Layout{}, "", fmt.Errorf(
			"%w: scope %q is bound to mount %q, which the config does not declare; rebind it or restore the mount",
			ErrMountUnconfigured, scope, mountName)
	}
	layout, err := NewLayout(mount)
	if err != nil {
		return storageengine.MountSpec{}, Layout{}, "", fmt.Errorf(
			"storagemount: scope %q mount %q: %w", scope, mountName, err)
	}
	dsn := ""
	if mount.Engine == storageengine.KindPostgres {
		dsn = strings.TrimSpace(m.cfg.DSNs[mountName])
		if dsn == "" {
			return storageengine.MountSpec{}, Layout{}, "", fmt.Errorf(
				"%w: scope %q mount %q reads %s, which is not resolved",
				ErrCoreDSNMissing, scope, mountName, mount.Postgres.DSNEnv)
		}
	}
	return mount, layout, dsn, nil
}

// RequireEnabledBindings validates the bindings of the modules this process
// actually opens enabled. Only the scopes in enabledScopes are checked, which is
// the point: a disabled module's stale binding must not fail a boot it does not
// affect.
//
//   - core is always required to resolve; without it nothing can serve.
//   - an enabled board/superagent binding must name a declared mount and, when
//     the mount is PostgreSQL, have a resolved DSN.
//   - a scope not listed in enabledScopes is reported through the logger as a
//     warning when its binding names an undeclared mount, and otherwise
//     ignored.
//
// The returned error names the scope and the mount so an operator knows which
// TOML line or binding to fix.
func (m *Manager) RequireEnabledBindings(enabledScopes []string) error {
	if m == nil {
		return ErrClosed
	}
	enabled := make(map[string]bool, len(enabledScopes))
	for _, scope := range enabledScopes {
		switch scope {
		case storageregistry.ScopeCore, storageregistry.ScopeBoard, storageregistry.ScopeSuperagent:
			enabled[scope] = true
		default:
			return fmt.Errorf("%w: %q is not a binding scope", storageregistry.ErrInvalidScope, scope)
		}
	}
	// Core is never optional: the process cannot run without its own store.
	if _, _, _, err := m.BindingFor(storageregistry.ScopeCore); err != nil {
		return fmt.Errorf("storagemount: core binding: %w", err)
	}
	for _, scope := range []string{storageregistry.ScopeBoard, storageregistry.ScopeSuperagent} {
		_, _, _, err := m.BindingFor(scope)
		switch {
		case err == nil:
		case enabled[scope]:
			// An enabled module that cannot resolve its namespace fails startup.
			return fmt.Errorf("storagemount: %s binding: %w", scope, err)
		case errors.Is(err, ErrMountUnconfigured):
			// A disabled module's stale binding is drift, not a startup failure:
			// say so once and keep serving.
			if m.logger != nil {
				m.logger.Warn("storage binding for a disabled module is stale; it is ignored until the module is enabled",
					"scope", scope, "err", err)
			}
		default:
			// A resolved mount with a broken DSN is not a disabled-module case:
			// it is a configuration problem worth surfacing.
			if m.logger != nil {
				m.logger.Warn("storage binding for a disabled module is unusable",
					"scope", scope, "err", err)
			}
		}
	}
	return nil
}

// EnabledBindingsScopes returns the scopes a caller must require given the
// module flags. It exists so the serve graph and a test agree on the mapping
// (core is always included; board/superagent only when their module is on).
func EnabledBindingsScopes(boardEnabled, superagentEnabled bool) []string {
	scopes := []string{storageregistry.ScopeCore}
	if boardEnabled {
		scopes = append(scopes, storageregistry.ScopeBoard)
	}
	if superagentEnabled {
		scopes = append(scopes, storageregistry.ScopeSuperagent)
	}
	return scopes
}

// Layout returns the derived layout of a declared mount.
func (m *Manager) Layout(name string) (Layout, bool) {
	mount, ok := m.spec(name)
	if !ok {
		return Layout{}, false
	}
	layout, err := NewLayout(mount)
	if err != nil {
		return Layout{}, false
	}
	return layout, true
}

// List returns one non-secret status per declared mount in name order.
func (m *Manager) List() []MountStatus {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]MountStatus, 0, len(m.cfg.Mounts))
	for _, mount := range m.cfg.Mounts {
		status, ok := m.health[mount.Name]
		if !ok {
			// A mount declared after Open (or one initialHealth skipped) must
			// still carry the redacted location: the mount list is the page's
			// only source, and a blank location would read as "unknown engine".
			status = MountStatus{
				Name: mount.Name, Engine: mount.Engine, Health: HealthUnchecked,
				Location: redactedLocationOf(mount, m.cfg.DSNs),
			}
		}
		status.Core = mount.Name == m.cfg.CoreMount
		status.Bound = boundScopes(m.bindings, mount.Name)
		out = append(out, status)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Status returns one mount's status and whether it is declared.
func (m *Manager) Status(name string) (MountStatus, bool) {
	for _, status := range m.List() {
		if status.Name == name {
			return status, true
		}
	}
	return MountStatus{}, false
}

// Probe checks one declared mount read-only. SQLite stats the control file and
// checks the parent directory is writable; PostgreSQL parses the DSN and pings
// with a short-lived pool. It never calls store.Open, never migrates and never
// creates a file or schema, so probing an unbound mount stays side-effect free.
func (m *Manager) Probe(ctx context.Context, name string) (MountStatus, error) {
	if m == nil {
		return MountStatus{}, ErrClosed
	}
	if m.isClosed() {
		return MountStatus{}, ErrClosed
	}
	mount, ok := m.spec(name)
	if !ok {
		return MountStatus{}, fmt.Errorf("%w: %q", ErrMountUnconfigured, name)
	}
	status := MountStatus{
		Name: mount.Name, Engine: mount.Engine, Core: mount.Name == m.cfg.CoreMount,
		Bound: boundScopes(m.Bindings(), mount.Name), Health: HealthHealthy, CheckedAt: m.now().UTC(),
	}
	switch mount.Engine {
	case storageengine.KindSQLite:
		status.Location = mount.SQLite.Path
		detail, err := probeSQLite(mount)
		if err != nil {
			status.Health = HealthUnavailable
			status.Detail = err.Error()
		} else {
			status.Detail = detail
		}
	case storageengine.KindPostgres:
		status.Location = postgresLocation(mount, m.cfg.DSNs)
		detail, err := probePostgres(ctx, mount, m.cfg.DSNs)
		if err != nil {
			status.Health = HealthUnavailable
			status.Detail = err.Error()
		} else {
			status.Detail = detail
		}
	default:
		return MountStatus{}, fmt.Errorf("%w: mount %q has engine %q",
			ErrMountUnconfigured, mount.Name, mount.Engine)
	}
	m.mu.Lock()
	m.health[mount.Name] = status
	m.mu.Unlock()
	// Probe success and failure both publish: the health value is the fact, and
	// a degraded mount is exactly what the page must show without a refresh.
	m.publish(Event{Type: EventMount, Mount: status.Name, Health: status.Health})
	return status, nil
}

// Close releases the core store. It is idempotent and reports a close-time
// checkpoint failure (the SQLite adapter latches it).
func (m *Manager) Close() error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	// Wake every change reader: an SSE handler blocked on Events/Done must
	// return when the manager goes away, not when the client disconnects.
	m.closeSubscriptions()
	m.mu.Unlock()
	if m.core != nil {
		m.core.Close()
		if err := m.core.CloseError(); err != nil {
			return fmt.Errorf("storagemount: close core mount %q: %w", m.cfg.CoreMount, err)
		}
	}
	return nil
}

func (m *Manager) isClosed() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.closed
}

// spec returns the declared mount spec by name.
func (m *Manager) spec(name string) (storageengine.MountSpec, bool) {
	if m == nil {
		return storageengine.MountSpec{}, false
	}
	return mountByName(m.cfg.Mounts, name)
}

// initialHealth records the health of every mount without probing: the core is
// healthy because it opened, everything else is unchecked until someone probes.
func (m *Manager) initialHealth() {
	status := MountStatus{
		Name: m.coreMount.Name, Engine: m.coreMount.Engine, Core: true,
		Health: HealthHealthy, Location: redactedLocationOf(m.coreMount, m.cfg.DSNs), CheckedAt: m.now().UTC(),
	}
	m.health[m.coreMount.Name] = status
	for _, mount := range m.cfg.Mounts {
		if mount.Name == m.coreMount.Name {
			continue
		}
		m.health[mount.Name] = MountStatus{
			Name: mount.Name, Engine: mount.Engine, Health: HealthUnchecked,
			Location: redactedLocationOf(mount, m.cfg.DSNs),
		}
	}
}

// preflightAnchorAgainstLocation refuses two conditions an anchor can settle
// before any database is opened:
//
//   - the anchor names a different core mount (a rename is a config error, not
//     a migration);
//   - a SQLite control file the anchor expects is absent (the database is gone
//     and a fresh open would create an empty one under an existing identity).
func preflightAnchorAgainstLocation(anchor Anchor, configuredCore string, mount storageengine.MountSpec, layout Layout) error {
	if anchor.CoreMount != configuredCore {
		return fmt.Errorf("%w: anchor names core mount %q but the config names %q",
			ErrIdentityMismatch, anchor.CoreMount, configuredCore)
	}
	if mount.Engine != storageengine.KindSQLite {
		// A PostgreSQL mount's database lives elsewhere; its emptiness is only
		// knowable by connecting.
		return nil
	}
	info, err := os.Stat(layout.Core())
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: anchor records an existing deployment but the core control file %s is absent; restore the database or move the anchor with it",
			ErrIdentityMismatch, layout.Core())
	}
	if err != nil {
		return fmt.Errorf("%w: stat core control file %s: %v", ErrIdentityMismatch, layout.Core(), err)
	}
	if info.Size() == 0 {
		return fmt.Errorf("%w: anchor records an existing deployment but the core control file %s is empty; restore the database or move the anchor with it",
			ErrIdentityMismatch, layout.Core())
	}
	return nil
}

// reconcileAnchor applies the anchor matrix and returns the winner.
func (m *Manager) reconcileAnchor(ctx context.Context, control storage.DB) (Anchor, error) {
	path, err := m.anchorPath()
	if err != nil {
		return Anchor{}, err
	}
	deploymentID, found, err := storageregistry.DeploymentID(ctx, control, m.dialect)
	if err != nil {
		return Anchor{}, err
	}
	current := Anchor{DeploymentID: deploymentID, CoreMount: m.cfg.CoreMount, CoreIdentity: m.coreHash}
	onDisk, readErr := readAnchor(path)
	switch {
	case errors.Is(readErr, errAnchorMissing):
		// No anchor: first init writes both; a populated database is adopted.
		if !found {
			// A database with no deployment id but existing tables cannot be
			// adopted safely: it is either foreign or half-initialized.
			return Anchor{}, fmt.Errorf("%w: core mount %q has no deployment_id", ErrIdentityMismatch, m.cfg.CoreMount)
		}
		current.CreatedAt = m.now().UTC().Format(time.RFC3339)
		if err := writeAnchor(path, current); err != nil {
			return Anchor{}, err
		}
		m.logger.Info("storage identity adopted from the core database", "anchor", path, "mount", m.cfg.CoreMount)
		return current, nil
	case readErr != nil:
		return Anchor{}, readErr
	}
	// An anchor exists: the database must agree with it.
	if !found {
		return Anchor{}, fmt.Errorf("%w: anchor %s names deployment %s but the core database is empty; move the anchor with the database or run the reset procedure",
			ErrIdentityMismatch, path, onDisk.DeploymentID)
	}
	for _, field := range []struct{ name, want, got string }{
		{"deployment_id", onDisk.DeploymentID, deploymentID},
		{"core_mount", onDisk.CoreMount, m.cfg.CoreMount},
		{"core_identity", onDisk.CoreIdentity, m.coreHash},
	} {
		if field.want != field.got {
			return Anchor{}, fmt.Errorf("%w: anchor %s has %s %q but the core database has %q",
				ErrIdentityMismatch, path, field.name, field.want, field.got)
		}
	}
	// A matching anchor is authoritative for CreatedAt; fill it if the file
	// predates the field.
	if onDisk.CreatedAt == "" {
		onDisk.CreatedAt = m.now().UTC().Format(time.RFC3339)
		if err := writeAnchor(path, onDisk); err != nil {
			return Anchor{}, err
		}
	}
	return onDisk, nil
}

// anchorPath resolves the anchor file.
func (m *Manager) anchorPath() (string, error) {
	return resolveAnchorPath(m.cfg.IdentityFile)
}

// resolveAnchorPath resolves the anchor file from the explicit config value or
// the default location.
func resolveAnchorPath(identityFile string) (string, error) {
	if path := strings.TrimSpace(identityFile); path != "" {
		return path, nil
	}
	home := strings.TrimSpace(os.Getenv("KEEL_HOME"))
	if home == "" {
		return "", fmt.Errorf("%w: no identity file and KEEL_HOME is empty", ErrAnchorInvalid)
	}
	return filepath.Join(home, AnchorFileName), nil
}

// AnchorFileName is the default anchor name inside the resolved directory.
const AnchorFileName = "storage-identity.json"

// errAnchorMissing marks a not-yet-written anchor; it never escapes the package.
var errAnchorMissing = errors.New("storagemount: anchor missing")

// readAnchor reads the anchor. A missing file is errAnchorMissing, not a
// failure.
func readAnchor(path string) (Anchor, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Anchor{}, errAnchorMissing
	}
	if err != nil {
		return Anchor{}, fmt.Errorf("%w: read %s: %w", ErrAnchorInvalid, path, err)
	}
	var anchor Anchor
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&anchor); err != nil {
		return Anchor{}, fmt.Errorf("%w: parse %s: %w", ErrAnchorInvalid, path, err)
	}
	if strings.TrimSpace(anchor.DeploymentID) == "" {
		return Anchor{}, fmt.Errorf("%w: %s has no deployment_id", ErrAnchorInvalid, path)
	}
	return anchor, nil
}

// writeAnchor writes the anchor atomically (temp + rename) so a crash never
// leaves a half-written identity file.
func writeAnchor(path string, anchor Anchor) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("storagemount: create anchor directory: %w", err)
	}
	data, err := json.MarshalIndent(anchor, "", "  ")
	if err != nil {
		return fmt.Errorf("storagemount: encode anchor: %w", err)
	}
	data = append(data, '\n')
	temp, err := os.CreateTemp(filepath.Dir(path), ".storage-identity-*")
	if err != nil {
		return fmt.Errorf("storagemount: create anchor temp: %w", err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return fmt.Errorf("storagemount: write anchor: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("storagemount: close anchor temp: %w", err)
	}
	if err := os.Chmod(tempName, 0o600); err != nil {
		return fmt.Errorf("storagemount: chmod anchor: %w", err)
	}
	if err := os.Rename(tempName, path); err != nil {
		return fmt.Errorf("storagemount: install anchor: %w", err)
	}
	return nil
}

// reconcileCoreMeta writes core_mount and core_identity on first init and
// refuses a disagreement afterwards. The deployment id is not compared here; it
// is the anchor's job.
func reconcileCoreMeta(ctx context.Context, control storage.DB, dialect storageregistry.Dialect,
	coreMount, identity string) error {
	storedMount, foundMount, err := storageregistry.CoreMount(ctx, control, dialect)
	if err != nil {
		return err
	}
	storedIdentity, foundIdentity, err := storageregistry.CoreIdentity(ctx, control, dialect)
	if err != nil {
		return err
	}
	switch {
	case !foundMount && !foundIdentity:
		if err := storageregistry.SetMeta(ctx, control, dialect, storageregistry.KeyCoreMount, coreMount); err != nil {
			return err
		}
		return storageregistry.SetMeta(ctx, control, dialect, storageregistry.KeyCoreIdentity, identity)
	case !foundMount || !foundIdentity:
		return fmt.Errorf("%w: core mount %q has a partial registry; one of core_mount/core_identity is missing",
			ErrIdentityMismatch, coreMount)
	}
	if storedMount != coreMount {
		return fmt.Errorf("%w: core_mount is %q but the config names %q; renaming a bound mount is a configuration error",
			ErrIdentityMismatch, storedMount, coreMount)
	}
	if storedIdentity != identity {
		return fmt.Errorf("%w: core_identity differs for mount %q; the core location changed",
			ErrIdentityMismatch, coreMount)
	}
	return nil
}

// coreStoreConfig maps a mount to the core store constructor. This is the only
// bridge from mount semantics to the legacy store.Config.
// StoreConfig maps a mount to the core store constructor: the one bridge from
// mount semantics to the legacy store.Config. The CLI and the Manager both call
// it, so the mapping cannot drift between the serve path and the admin path.
//
// A postgres mount's DSN is looked up by mount name in dsn; the value is
// interpolated into the connection string here and nowhere else.
func StoreConfig(mount storageengine.MountSpec, layout Layout, dsn map[string]string) (store.Config, error) {
	cfg := store.Config{MountName: mount.Name}
	switch mount.Engine {
	case storageengine.KindSQLite:
		cfg.Backend = store.BackendSQLite
		cfg.DSN = "sqlite:" + layout.Core()
		cfg.SQLiteTenantDir = layout.Tenants()
		cfg.SQLiteBusyTimeout = mount.SQLite.BusyTimeout
		cfg.SQLiteWALLimit = mount.SQLite.WALLimit
		cfg.SQLiteFailClosedOnSyncError = mount.SQLite.FailClosedOnSyncError
		cfg.SQLiteSynchronous = mount.SQLite.Synchronous
		return cfg, nil
	case storageengine.KindPostgres:
		value := strings.TrimSpace(dsn[mount.Name])
		if value == "" {
			return store.Config{}, fmt.Errorf("%w: mount %q reads %s",
				ErrCoreDSNMissing, mount.Name, mount.Postgres.DSNEnv)
		}
		schema := strings.TrimSpace(mount.Postgres.Schema)
		cfg.Backend = store.BackendPostgres
		cfg.DSN = postgresDSNWithSchema(value, schema)
		if mount.Postgres.MaxConns > 0 {
			cfg.MaxConns = int32(mount.Postgres.MaxConns)
		}
		cfg.DisableRLS = mount.Postgres.DisableRLS
		return cfg, nil
	default:
		return store.Config{}, fmt.Errorf("%w: mount %q has engine %q", ErrUnsupportedMount, mount.Name, mount.Engine)
	}
}

// coreStoreConfig layers the host's runtime overrides (tenant, RLS switch,
// engine metrics) onto StoreConfig.
func coreStoreConfig(mount storageengine.MountSpec, layout Layout, dsn map[string]string, deps Deps) (store.Config, error) {
	cfg, err := StoreConfig(mount, layout, dsn)
	if err != nil {
		return store.Config{}, err
	}
	cfg.PluginTenant = deps.TenantID
	cfg.SQLiteObserver = deps.SQLiteObserver
	cfg.DisableRLS = cfg.DisableRLS || deps.DisableRLS
	return cfg, nil
}

// ErrUnsupportedMount reports a mount whose engine has no store mapping.
var ErrUnsupportedMount = errors.New("storagemount: unsupported mount engine")

// postgresDSNWithSchema returns the DSN with search_path pinned to the mount's
// core schema. pgx passes an unknown URL query key as a run-time parameter
// (the server's search_path), so keel's unqualified core SQL resolves in that
// schema. public is the default and needs no parameter.
func postgresDSNWithSchema(dsn, schema string) string {
	if schema == "" || schema == "public" {
		return dsn
	}
	// pgx accepts both forms. A URL DSN gets the parameter through the query
	// string; a keyword DSN appends it as a keyword. Concatenating "?search_path"
	// onto "host=… dbname=…" would produce an invalid DSN, which is why the two
	// forms are handled separately.
	if isPostgresURL(dsn) {
		parsed, err := url.Parse(dsn)
		if err != nil {
			// A malformed URL is a caller error the open path will surface;
			// returning the input unchanged keeps this helper a pure transform.
			return dsn
		}
		query := parsed.Query()
		query.Set("search_path", schema)
		parsed.RawQuery = query.Encode()
		return parsed.String()
	}
	// Keyword form. schema already matches [a-z_][a-z0-9_]*, so it needs no
	// quoting. pgx carries an unknown keyword into RuntimeParams, which the
	// server applies as search_path.
	return strings.TrimSpace(dsn) + " search_path=" + schema
}

// isPostgresURL reports whether dsn uses the URL form pgx parses with
// net/url, rather than the keyword form.
func isPostgresURL(dsn string) bool {
	trimmed := strings.TrimSpace(dsn)
	return strings.HasPrefix(trimmed, "postgres://") || strings.HasPrefix(trimmed, "postgresql://")
}

// mountByName finds a declared mount.
func mountByName(mounts []storageengine.MountSpec, name string) (storageengine.MountSpec, bool) {
	for _, mount := range mounts {
		if mount.Name == name {
			return mount, true
		}
	}
	return storageengine.MountSpec{}, false
}

// mountKind renders an engine for an error message.
func mountKind(mount storageengine.MountSpec) string { return string(mount.Engine) }

// boundScopes lists the scopes a mount currently holds, sorted.
func boundScopes(bindings storageregistry.BindingSet, mount string) []string {
	var scopes []string
	for _, binding := range bindings.Bindings {
		if binding.Mount == mount {
			scopes = append(scopes, binding.Scope)
		}
	}
	sort.Strings(scopes)
	return scopes
}

// sortedKeys returns the sorted keys of an update map for an event payload.
func sortedKeys(updates map[string]string) []string {
	keys := make([]string, 0, len(updates))
	for key := range updates {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// redactedLocationOf describes a mount without a secret. A SQLite mount shows its
// path; a PostgreSQL mount shows host/database and the schema plus the variable
// NAME, never the value or a credential.
func redactedLocationOf(mount storageengine.MountSpec, dsn map[string]string) string {
	switch mount.Engine {
	case storageengine.KindSQLite:
		if mount.SQLite != nil {
			return mount.SQLite.Path
		}
	case storageengine.KindPostgres:
		if mount.Postgres != nil {
			return postgresLocation(mount, dsn)
		}
	}
	return ""
}

// checkMountUniqueness refuses two mounts resolving to one canonical location.
// It duplicates the config loader's check on purpose: Manager is also opened by
// tests and embedders that build a Config directly.
func checkMountUniqueness(mounts []storageengine.MountSpec) error {
	seen := make(map[string]string, len(mounts))
	for _, mount := range mounts {
		key := mountLocationKey(mount)
		if previous, ok := seen[key]; ok {
			return fmt.Errorf("%w: mounts %q and %q open the same location", ErrDuplicateLocation, previous, mount.Name)
		}
		seen[key] = mount.Name
	}
	return nil
}

// ErrDuplicateLocation reports two mounts opening one canonical location.
var ErrDuplicateLocation = errors.New("storagemount: duplicate mount location")

// mountLocationKey mirrors the config loader's uniqueness key.
func mountLocationKey(mount storageengine.MountSpec) string {
	switch {
	case mount.Engine == storageengine.KindSQLite && mount.SQLite != nil:
		if layout, err := NewLayout(mount); err == nil {
			return "sqlite|" + layout.Core()
		}
		return "sqlite|" + mount.SQLite.Path
	case mount.Engine == storageengine.KindPostgres && mount.Postgres != nil:
		schema := strings.TrimSpace(mount.Postgres.Schema)
		if schema == "" {
			schema = "public"
		}
		return "postgres|" + strings.TrimSpace(mount.Postgres.DSNEnv) + "|" + schema
	default:
		return "invalid|" + mount.Name
	}
}
