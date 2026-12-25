package main

// Config-driven board module assembly (change keel-runtime-architecture).
//
// The layered project document is the only source on this path: no
// KEEL_BOARD_* variable is read here. A disabled [modules.board] table opens no
// storage at all; an enabled one either opens the full mount (adapter plus
// namespace) through boardintegration.New, or — for a caller that already
// opened the board adapter — the board configuration namespace through
// internal/pluginstorage and internal/boardconfigstore.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/boardconfigstore"
	"github.com/jixoai/keel/internal/boardintegration"
	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/pluginstorage"
	"github.com/jixoai/keel/internal/storageengine"
	"github.com/jixoai/keel/internal/storagemount"
	"github.com/jixoai/keel/internal/store"
)

// ErrBoardModuleConfig marks a [modules.board] table that cannot be assembled
// from the project document. It is always returned before any store is opened.
var ErrBoardModuleConfig = errors.New("keel: invalid board module configuration")

// ErrModuleStorage marks a module namespace that could not be opened. The
// underlying board/plugin error is wrapped alongside it, so errors.Is also
// answers for the concrete cause (for example
// pluginstorage.ErrSharedSQLiteOwnerMissing).
var ErrModuleStorage = errors.New("keel: module storage")

// boardProjectConfig is the mapped board module for one project. Options is
// exactly the storage/surface input boardintegration.New consumes; no
// environment variable is consulted while building it.
type boardProjectConfig struct {
	Enabled bool
	Options boardintegration.Options
	// DisableBoardConfigRLS releases the board configuration namespace from RLS.
	// The mapping fills it from the BOUND mount's policy (storage.disable_rls is
	// per mount); the serve graph ORs the deployment-wide switch onto it. It is a
	// storage policy, not a [modules.board] key.
	DisableBoardConfigRLS bool
}

// boardConfigFromProject maps [modules.board]'s non-storage fields and the
// board BINDING's mount to the board mount's typed options.
//
// Storage comes from the binding, never from [modules.board]: the board's
// declared module may only say whether it is enabled and how it behaves (hosts,
// limits, timeouts). The mount decides the backend, profile, file or schema and
// DSN, so "board on another mount" needs no board-local storage keys.
//
// A disabled table maps to a disabled config without validating or opening
// anything. An enabled table is validated here (limits, allowlists) so a project
// fails before a file or connection exists.
func boardConfigFromProject(cfg deploymentconfig.BoardModuleConfig, storage boardBinding) (boardProjectConfig, error) {
	if !cfg.Enabled {
		return boardProjectConfig{}, nil
	}
	options, err := boardStorageOptions(storage)
	if err != nil {
		return boardProjectConfig{}, err
	}
	hosts, err := moduleHosts("modules.board.file_hosts", cfg.FileHosts)
	if err != nil {
		return boardProjectConfig{}, err
	}
	options.FileHosts = hosts
	hosts, err = moduleHosts("modules.board.provider_hosts", cfg.ProviderHosts)
	if err != nil {
		return boardProjectConfig{}, err
	}
	options.ProviderHosts = hosts
	if cfg.MaxFileBytes < 0 || cfg.MaxFiles < 0 || cfg.MaxLinks < 0 || cfg.MaxWebhookBytes < 0 {
		return boardProjectConfig{}, fmt.Errorf("%w: modules.board limits must not be negative", ErrBoardModuleConfig)
	}
	if cfg.FileTimeout < 0 {
		return boardProjectConfig{}, fmt.Errorf("%w: modules.board.file_timeout must not be negative", ErrBoardModuleConfig)
	}
	options.MaxFileBytes = cfg.MaxFileBytes
	options.MaxFiles = cfg.MaxFiles
	options.MaxLinks = cfg.MaxLinks
	options.MaxWebhookBody = cfg.MaxWebhookBytes
	options.FileFetchTimeout = cfg.FileTimeout
	options.ChannelScanInterval = cfg.ChannelScan
	// The board configuration namespace follows the policy of the mount the
	// board is BOUND to: storage.disable_rls is per mount, so a SQLite core
	// deployment serving the board from a PostgreSQL mount that forbids CREATE
	// ROLE must release the guard for the board too. The serve graph ORs the
	// deployment-wide switch onto this value.
	return boardProjectConfig{
		Enabled:               true,
		Options:               options,
		DisableBoardConfigRLS: boardConfigDisablesRLS(storage),
	}, nil
}

// boardBindingFor resolves a scope through the open manager. When the legacy
// single-store path is in use (StorageManager nil, a test or embedder that built
// serveOptions directly) there is no registry to consult, so the binding is the
// zero value: an enabled module then fails with a clear "no manager" error
// instead of silently opening the core store as its own namespace.
func boardBindingFor(opts serveOptions, scope string) boardBinding {
	if opts.StorageManager == nil {
		return boardBinding{}
	}
	mount, layout, dsn, err := opts.StorageManager.BindingFor(scope)
	if err != nil {
		return boardBinding{Err: err}
	}
	return boardBinding{Mount: mount, Layout: layout, DSN: dsn}
}

// boardConfigFromBinding is the serve entry point: it names the binding failure
// with the scope, mount and config before mapping the module's non-storage
// fields.
func boardConfigFromBinding(cfg deploymentconfig.BoardModuleConfig, binding boardBinding) (boardProjectConfig, error) {
	if !cfg.Enabled {
		return boardProjectConfig{}, nil
	}
	if binding.Err != nil {
		return boardProjectConfig{}, fmt.Errorf("%w: board namespace: %w", ErrModuleStorage, binding.Err)
	}
	if binding.Mount.Name == "" {
		return boardProjectConfig{}, fmt.Errorf("%w: the board is enabled but no storage manager is open to resolve its binding",
			ErrBoardModuleConfig)
	}
	return boardConfigFromProject(cfg, binding)
}

// boardConfigDisablesRLS answers whether the board configuration namespace may
// skip RLS installation because of the mount it is BOUND to. It is the
// per-mount policy only; the deployment-wide switch is ORed on by the caller,
// which owns that option. A SQLite core deployment whose board lives on a
// PostgreSQL mount that sets disable_rls must release the guard for the board:
// the flag is per mount and the core mount's RLS policy says nothing about the
// board's cluster. The mount settings are nil-safe: a binding that never
// resolved a PostgreSQL spec contributes nothing.
func boardConfigDisablesRLS(binding boardBinding) bool {
	if binding.Mount.Engine != storageengine.KindPostgres || binding.Mount.Postgres == nil {
		return false
	}
	return binding.Mount.Postgres.DisableRLS
}

// boardBinding is the resolved board binding: the mount the scope points at, its
// derived layout and the mount's PostgreSQL DSN (empty for SQLite). It is built
// once by the serve graph from storagemount.Manager.BindingFor.
type boardBinding struct {
	Mount  storageengine.MountSpec
	Layout storagemount.Layout
	DSN    string
	// Err is the binding resolution failure, if any. An enabled module turns it
	// into a startup error; a disabled one ignores the whole binding.
	Err error
}

// boardStorageOptions maps a bound mount to boardintegration.Options. The
// profile comes from the mount: SQLite is always single-process (the board's
// cluster profile needs cross-process leases, which SQLite does not provide),
// while a PostgreSQL mount honours its declared single/cluster profile.
func boardStorageOptions(binding boardBinding) (boardintegration.Options, error) {
	switch binding.Mount.Engine {
	case storageengine.KindPostgres:
		if strings.TrimSpace(binding.DSN) == "" {
			return boardintegration.Options{}, fmt.Errorf("%w: the board mount %q has no resolved DSN",
				ErrBoardModuleConfig, binding.Mount.Name)
		}
		profile := strings.ToLower(strings.TrimSpace(binding.Mount.Postgres.Profile))
		if profile == "" {
			profile = string(boardintegration.ProfileCluster)
		}
		if profile != string(boardintegration.ProfileCluster) && profile != string(boardintegration.ProfileSingle) {
			return boardintegration.Options{}, fmt.Errorf("%w: board mount %q profile %q is not one of %q, %q",
				ErrBoardModuleConfig, binding.Mount.Name, profile,
				boardintegration.ProfileSingle, boardintegration.ProfileCluster)
		}
		schema := binding.Layout.Board()
		if strings.TrimSpace(schema) == "" {
			return boardintegration.Options{}, fmt.Errorf("%w: %w: board mount %q has no board schema",
				ErrBoardModuleConfig, boardintegration.ErrInvalidStorageConfig, binding.Mount.Name)
		}
		return boardintegration.Options{
			Backend: boardintegration.BackendPostgres,
			Profile: boardintegration.Profile(profile),
			DSN:     binding.DSN,
			Schema:  schema,
		}, nil
	case storageengine.KindSQLite:
		path := strings.TrimSpace(binding.Layout.Board())
		if path == "" {
			return boardintegration.Options{}, fmt.Errorf("%w: board mount %q has no board file",
				ErrBoardModuleConfig, binding.Mount.Name)
		}
		// The mount's busy timeout applies to its own namespaces; the board
		// adapter owns the file's durability profile.
		if binding.Mount.SQLite != nil {
			if err := validateModuleBusyTimeout(binding.Mount.SQLite.BusyTimeout); err != nil {
				return boardintegration.Options{}, fmt.Errorf("%w: %w: board mount %q busy_timeout: %v",
					ErrBoardModuleConfig, boardintegration.ErrInvalidStorageConfig, binding.Mount.Name, err)
			}
		}
		return boardintegration.Options{
			Backend:           boardintegration.BackendSQLite,
			Profile:           boardintegration.ProfileSingle,
			SQLitePath:        path,
			SQLiteBusyTimeout: sqliteBusyTimeout(binding.Mount),
		}, nil
	default:
		return boardintegration.Options{}, fmt.Errorf("%w: board mount %q has engine %q",
			ErrBoardModuleConfig, binding.Mount.Name, binding.Mount.Engine)
	}
}

// sqliteBusyTimeout reads the mount's writer wait (zero means the adapter
// default).
func sqliteBusyTimeout(mount storageengine.MountSpec) time.Duration {
	if mount.SQLite == nil {
		return 0
	}
	return mount.SQLite.BusyTimeout
}

// moduleHosts copies a host allowlist, rejecting an entry that is only
// whitespace. An empty list stays nil (the safe default: refuse every host).
func moduleHosts(key string, hosts []string) ([]string, error) {
	if len(hosts) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(hosts))
	for index, host := range hosts {
		host = strings.TrimSpace(host)
		if host == "" {
			return nil, fmt.Errorf("%w: %s[%d] is empty", ErrBoardModuleConfig, key, index)
		}
		out = append(out, host)
	}
	return out, nil
}

// validateModuleBusyTimeout applies SQLite's millisecond contract before the
// adapter sees the value: negative and sub-millisecond values have no
// representable profile and are refused instead of silently rounded. The
// caller adds its module/storage sentinels.
func validateModuleBusyTimeout(value time.Duration) error {
	if value < 0 {
		return errors.New("busy timeout must not be negative")
	}
	if value > 0 && (value < time.Millisecond || value%time.Millisecond != 0) {
		return errors.New("busy timeout must be a whole number of milliseconds and at least 1ms")
	}
	return nil
}

// boardProjectStorage is the opened board configuration namespace: the plugin
// namespace handle, its boardconfigstore adapter and the provider that owns
// them. Close releases the provider and every namespace it opened.
type boardProjectStorage struct {
	Namespace pluginstorage.Namespace
	Entries   *boardconfigstore.Store
	Provider  pluginstorage.Provider
}

// Close releases the namespace provider. It is safe on a nil receiver and on
// a disabled (nil) module.
func (s *boardProjectStorage) Close() error {
	if s == nil || s.Provider == nil {
		return nil
	}
	return s.Provider.Close()
}

// openBoardProjectStorage opens the board's configuration namespace for an
// enabled project config. A disabled module returns (nil, nil) and opens
// nothing.
//
// The board namespace shares the board's own storage: its PostgreSQL schema or
// the board adapter's SQLite file. For SQLite the board adapter must have
// created and migrated the file first (boardintegration.New does that before it
// opens the namespace); an uninitialized file fails with
// pluginstorage.ErrSharedSQLiteOwnerMissing. Callers that want the full mount
// should use openBoardProjectModule, which owns both halves.
func openBoardProjectStorage(ctx context.Context, cfg boardProjectConfig) (*boardProjectStorage, error) {
	if !cfg.Enabled {
		return nil, nil
	}
	defs := []pluginstorage.Definition{boardconfigstore.Definition()}
	var (
		provider pluginstorage.Provider
		err      error
	)
	switch cfg.Options.Backend {
	case boardintegration.BackendPostgres:
		schema := strings.TrimSpace(cfg.Options.Schema)
		if schema == "" {
			// The schema comes from the bound mount's layout; an empty one means
			// the binding was built without it, never that a config key is missing.
			return nil, fmt.Errorf("%w: %w: the board mount has no board schema",
				ErrModuleStorage, boardintegration.ErrInvalidStorageConfig)
		}
		provider, err = pluginstorage.NewPostgres(pluginstorage.PostgresConfig{
			DSN:        cfg.Options.DSN,
			DisableRLS: cfg.DisableBoardConfigRLS,
			Schemas: map[pluginstorage.NamespaceName]string{
				pluginstorage.NamespaceBoard: schema,
			},
		}, defs)
	case boardintegration.BackendSQLite:
		path := strings.TrimSpace(cfg.Options.SQLitePath)
		if path == "" {
			return nil, fmt.Errorf("%w: the board mount has no board file", ErrModuleStorage)
		}
		provider, err = pluginstorage.NewSQLite(pluginstorage.SQLiteConfig{
			Paths: map[pluginstorage.NamespaceName]string{
				pluginstorage.NamespaceBoard: path,
			},
			BusyTimeout: cfg.Options.SQLiteBusyTimeout,
			// The board adapter owns the file with synchronous=FULL; the
			// configuration rows use the same durability profile.
			Synchronous: "FULL",
		}, defs)
	default:
		return nil, fmt.Errorf("%w: board backend %q", ErrBoardModuleConfig, cfg.Options.Backend)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: board namespace: %w", ErrModuleStorage, err)
	}
	ns, err := provider.Open(ctx, pluginstorage.NamespaceBoard)
	if err != nil {
		_ = provider.Close()
		return nil, fmt.Errorf("%w: board namespace: %w", ErrModuleStorage, err)
	}
	entries, err := boardconfigstore.New(ns)
	if err != nil {
		_ = provider.Close()
		return nil, fmt.Errorf("%w: board namespace: %w", ErrModuleStorage, err)
	}
	return &boardProjectStorage{Namespace: ns, Entries: entries, Provider: provider}, nil
}

// boardModuleDeps is the runtime wiring the full board mount needs beyond
// storage. The serve graph supplies it once; storage comes from the project
// document only.
type boardModuleDeps struct {
	Access    *accesswire.Bridge
	Store     *store.Store
	TenantID  uuid.UUID
	Logger    *slog.Logger
	SecretBox *store.SecretBox
	BlobDir   string
}

// openBoardProjectModule opens the board mount for an enabled project config:
// the board storage adapter (PostgreSQL or SQLite) and the board configuration
// namespace, plus the HTTP handlers the serve graph mounts. A disabled module
// returns (nil, nil) and opens nothing.
//
// The returned Surface owns every opened store; the caller must Close it during
// shutdown. This helper does not mount routes: serving them remains the serve
// graph's job.
func openBoardProjectModule(ctx context.Context, cfg boardProjectConfig, deps boardModuleDeps) (*boardintegration.Surface, error) {
	if !cfg.Enabled {
		return nil, nil
	}
	options := cfg.Options
	options.Access = deps.Access
	options.Store = deps.Store
	options.TenantID = deps.TenantID
	options.Logger = deps.Logger
	options.SecretBox = deps.SecretBox
	options.BlobDir = deps.BlobDir
	options.DisableBoardConfigRLS = cfg.DisableBoardConfigRLS
	surface, err := boardintegration.New(ctx, options)
	if err != nil {
		return nil, fmt.Errorf("%w: board mount: %w", ErrModuleStorage, err)
	}
	return surface, nil
}
