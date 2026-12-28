package storageengine

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// MountSpec is one named engine instance as declared in `[[storage.mounts]]`.
// Exactly one of SQLite or Postgres is set, matching Engine; the other must be
// nil. Namespaces overrides the derived board/superagent location. The core
// namespace is never overridable here: it is derived from the control path or
// schema, so a mount cannot silently move its own core.
type MountSpec struct {
	// Name is the mount name, unique in the effective config and stable across
	// restarts: `^[a-z][a-z0-9-]{0,31}$`.
	Name string `json:"name"`
	// Engine selects the compiled-in engine.
	Engine Kind `json:"engine"`
	// SQLite holds the engine settings for KindSQLite; nil for postgres.
	SQLite *SQLiteSettings `json:"sqlite,omitempty"`
	// Postgres holds the engine settings for KindPostgres; nil for sqlite.
	Postgres *PostgresSettings `json:"postgres,omitempty"`
	// Namespaces overrides the derived board/superagent location. The allowed
	// keys are `board` and `superagent`; `core` is not overridable and is
	// rejected. A value is a file path (SQLite) or a schema (PostgreSQL) and
	// must be non-empty.
	Namespaces map[string]string `json:"namespaces,omitempty"`
}

// SQLiteSettings are the settings of a sqlite mount. Control paths resolve
// against the declaring config layer before this struct is built; validation
// checks shape, not existence.
type SQLiteSettings struct {
	// Path is the control database file, required. It holds the tenant
	// registry, catalog and the storage registry itself.
	Path string `json:"path"`
	// Tenants is the directory holding one file per tenant. Empty derives
	// `<path>.tenants`; it is a directory, not a database file.
	Tenants string `json:"tenants,omitempty"`
	// BusyTimeout bounds a writer's wait for the writer lock. Zero uses the
	// adapter default (5s).
	BusyTimeout time.Duration `json:"busyTimeout,omitempty"`
	// WALLimit bounds the WAL size that triggers a RESTART checkpoint. Nil
	// uses the adapter default (64 MiB); 0 disables the size-triggered path.
	WALLimit *int64 `json:"walLimit,omitempty"`
	// Synchronous is NORMAL, FULL or EXTRA. Empty means NORMAL; OFF is
	// refused because it would make the durable capability a lie.
	Synchronous string `json:"synchronous,omitempty"`
	// FailClosedOnSyncError latches the file after a sync/I-O failure. Nil
	// uses true.
	FailClosedOnSyncError *bool `json:"failClosedOnSyncError,omitempty"`
}

// PostgresSettings are the settings of a postgres mount. The DSN value is only
// read from the environment at open time; a mount spec carries its variable
// name, so config and errors never contain a secret.
type PostgresSettings struct {
	// DSNEnv names the environment variable holding the DSN, required and
	// matching `[A-Za-z_][A-Za-z0-9_]*`.
	DSNEnv string `json:"dsnEnv"`
	// Schema is the core schema. Empty uses `public`; an explicit value must
	// match `[a-z_][a-z0-9_]*`.
	Schema string `json:"schema,omitempty"`
	// Profile is single|cluster. Empty means single. SQLite is always
	// single-process; a cluster sqlite mount is a config error.
	Profile string `json:"profile,omitempty"`
	// MaxConns bounds the mount's pool. Zero uses the adapter default.
	MaxConns int `json:"maxConns,omitempty"`
	// DisableRLS skips the RLS migration for a cluster whose role provisioning
	// forbids CREATE ROLE. It applies to this mount only.
	DisableRLS bool `json:"disableRls,omitempty"`
}

// SupportedProfiles lists the PostgreSQL profile values a mount may declare.
var SupportedProfiles = []string{"single", "cluster"}

// SupportedSynchronous lists the accepted SQLite synchronous policies. OFF is
// deliberately absent: it is not durable.
var SupportedSynchronous = []string{"NORMAL", "FULL", "EXTRA"}

// NamespaceScope names one overrideable namespace. It is a string rather than a
// named type so callers can compare it with config keys without a conversion.
const (
	// ScopeCore is the mount's core namespace. It is derived, never overridden.
	ScopeCore = "core"
	// ScopeBoard is the board module's namespace.
	ScopeBoard = "board"
	// ScopeSuperagent is the superagent module's namespace.
	ScopeSuperagent = "superagent"
)

// BindableScopes lists the scopes that storage_bindings may map to a mount.
// Plugin data namespaces are not independently bound in v1: they are opened by
// the owning module's storage provider under that module's mount.
func BindableScopes() []string { return []string{ScopeCore, ScopeBoard, ScopeSuperagent} }

// Validation errors. They are sentinels so a caller can branch on the class
// while still printing the mount- and field-named message built here.
var (
	// ErrInvalidMountName reports a missing or non-conforming mount name.
	ErrInvalidMountName = errors.New("storageengine: invalid mount name")
	// ErrUnknownEngine reports an engine kind the registry does not contain.
	ErrUnknownEngine = errors.New("storageengine: unknown engine")
	// ErrEngineMismatch reports settings for an engine the mount did not select.
	ErrEngineMismatch = errors.New("storageengine: engine setting mismatch")
	// ErrMissingSetting reports an omitted required engine setting.
	ErrMissingSetting = errors.New("storageengine: missing required setting")
	// ErrInvalidSetting reports a present setting whose value is out of range.
	ErrInvalidSetting = errors.New("storageengine: invalid setting value")
	// ErrInvalidNamespace reports a namespaces key or value violation, including
	// an attempt to override core.
	ErrInvalidNamespace = errors.New("storageengine: invalid namespace override")
	// ErrMountsInvalid reports a problem in the mount list itself: duplicate
	// name, missing core mount, or an empty list.
	ErrMountsInvalid = errors.New("storageengine: invalid mount set")
	// ErrUnknownCoreMount reports a core_mount that names no declared mount.
	ErrUnknownCoreMount = errors.New("storageengine: unknown core mount")
	// ErrPostgresCoreMount reports a core_mount that names a postgres mount.
	// The contract kernel binds only github.com/liustack/sqlite; PostgreSQL is
	// allowed solely as an external mount provider for non-core namespaces
	// (board/superagent/plugins), never as the core engine.
	ErrPostgresCoreMount = errors.New("storageengine: postgres cannot be the core mount")
)

// mountNamePattern is the mount-name grammar from D1. Lowercase only: the
// name is an identifier in error messages, SQL values and UI selectors.
var mountNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// envNamePattern is the strict grammar for a DSN environment variable
// reference, identical to deploymentconfig's secret-reference grammar.
var envNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// schemaNamePattern is the PostgreSQL schema grammar. Anything else could
// escape the intended namespace through quoting or path characters.
var schemaNamePattern = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// ValidateMounts validates the whole mount set: at least one mount, names
// unique and well-formed, coreMount non-empty and declared, and every mount
// valid on its own. The registry decides which engine kinds exist; a kind that
// is not registered fails with ErrUnknownEngine before any engine validator
// runs, so an uncompiled engine can never be configured.
func ValidateMounts(registry *Registry, coreMount string, mounts []MountSpec) error {
	if len(mounts) == 0 {
		return fmt.Errorf("%w: at least one [[storage.mounts]] entry is required", ErrMountsInvalid)
	}
	core := strings.TrimSpace(coreMount)
	if core == "" {
		return fmt.Errorf("%w: storage.core_mount is required", ErrMountsInvalid)
	}
	seen := make(map[string]int, len(mounts))
	coreEngine := Kind("")
	coreName := ""
	for index, mount := range mounts {
		if previous, ok := seen[mount.Name]; ok {
			return fmt.Errorf("%w: mount %q is declared twice (entries %d and %d)", ErrMountsInvalid, mount.Name, previous, index)
		}
		seen[mount.Name] = index
	}
	coreIndex, ok := seen[core]
	if !ok {
		return fmt.Errorf("%w: core_mount %q is not a declared mount", ErrUnknownCoreMount, core)
	}
	coreEngine = mounts[coreIndex].Engine
	coreName = mounts[coreIndex].Name
	for index, mount := range mounts {
		engine, ok := registry.Lookup(mount.Engine)
		if !ok {
			return fmt.Errorf("%w: mount %q declares engine %q; supported engines: %s",
				ErrUnknownEngine, displayName(mount), mount.Engine, kindList(registry))
		}
		if err := engine.Validate(mount); err != nil {
			return fmt.Errorf("mount entry %d: %w", index, err)
		}
	}
	if coreEngine == KindPostgres {
		return fmt.Errorf("%w: core_mount %q selects engine %q; the kernel binds only %q (postgres mounts may serve board/superagent/plugins namespaces only)",
			ErrPostgresCoreMount, coreName, KindPostgres, KindSQLite)
	}
	return nil
}

// displayName is the mount name or a placeholder, so an unnamed mount still
// produces a message that identifies the entry.
func displayName(mount MountSpec) string {
	if mount.Name == "" {
		return "(unnamed)"
	}
	return mount.Name
}

// kindList renders the registered kinds for an error message. It sorts so the
// message is stable across map iteration.
func kindList(registry *Registry) string {
	kinds := make([]string, 0)
	if registry != nil {
		for kind := range registry.engines {
			kinds = append(kinds, string(kind))
		}
	}
	sort.Strings(kinds)
	if len(kinds) == 0 {
		return "(none)"
	}
	return strings.Join(kinds, ", ")
}

// validateName is the shared name check of both engines.
func validateName(spec MountSpec) error {
	if spec.Name == "" {
		return fmt.Errorf("%w: name is required", ErrInvalidMountName)
	}
	if !mountNamePattern.MatchString(spec.Name) {
		return fmt.Errorf("%w: %q does not match %s", ErrInvalidMountName, spec.Name, mountNamePattern)
	}
	return nil
}

// validateNamespaces checks the shared namespaces map: known keys only, core
// refused, non-empty values.
func validateNamespaces(spec MountSpec) error {
	for key, value := range spec.Namespaces {
		switch key {
		case ScopeBoard, ScopeSuperagent:
		case ScopeCore:
			return fmt.Errorf("%w: mount %q may not override namespace %q; core is derived from the mount location",
				ErrInvalidNamespace, displayName(spec), key)
		default:
			return fmt.Errorf("%w: mount %q has unknown namespace %q; allowed keys: %s, %s",
				ErrInvalidNamespace, displayName(spec), key, ScopeBoard, ScopeSuperagent)
		}
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("%w: mount %q namespace %q is empty", ErrInvalidNamespace, displayName(spec), key)
		}
	}
	return nil
}

// validatePostgresSchema is shared by the postgres engine validator and the
// layout, so an unsafe schema is refused at the config boundary and again at
// derivation.
func validatePostgresSchema(schema string) error {
	if !schemaNamePattern.MatchString(schema) {
		return fmt.Errorf("%w: PostgreSQL schema %q does not match %s", ErrInvalidSetting, schema, schemaNamePattern)
	}
	return nil
}
