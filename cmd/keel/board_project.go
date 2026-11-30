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
	"github.com/jixoai/keel/internal/store"
)

// ErrBoardModuleConfig marks a [modules.board] table that cannot be assembled
// from the project document. It is always returned before any store is opened.
var ErrBoardModuleConfig = errors.New("keel: invalid board module configuration")

// ErrModuleStorage marks a module namespace that could not be opened. The
// underlying board/plugin error is wrapped alongside it, so errors.Is also
// answers for the concrete cause (for example
// boardintegration.ErrSQLiteNotCompiled or pluginstorage.ErrSharedSQLiteOwnerMissing).
var ErrModuleStorage = errors.New("keel: module storage")

// boardProjectConfig is the mapped board module for one project. Options is
// exactly the storage/surface input boardintegration.New consumes; no
// environment variable is consulted while building it.
type boardProjectConfig struct {
	Enabled bool
	Options boardintegration.Options
	// DisableBoardConfigRLS mirrors the core storage.disable_rls policy for the
	// board configuration namespace. It is a deployment policy, not a
	// [modules.board] key, so the caller sets it after mapping.
	DisableBoardConfigRLS bool
}

// boardConfigFromProject maps [modules.board] and the resolved secret values to
// the board mount's typed options. A disabled table maps to a disabled config
// without validating or opening anything. An enabled table is validated here
// (backend, profile, source, limits, allowlists) so a project fails before a
// file or connection exists.
func boardConfigFromProject(cfg deploymentconfig.BoardModuleConfig, secrets deploymentconfig.Secrets) (boardProjectConfig, error) {
	if !cfg.Enabled {
		return boardProjectConfig{}, nil
	}
	options := boardintegration.Options{}
	switch cfg.Backend {
	case deploymentconfig.StoragePostgres:
		options.Backend = boardintegration.BackendPostgres
		options.DSN = strings.TrimSpace(secrets.BoardDSN)
		if strings.TrimSpace(cfg.DSNEnv) == "" {
			return boardProjectConfig{}, fmt.Errorf("%w: modules.board.dsn_env is required for the postgres backend", ErrBoardModuleConfig)
		}
		if options.DSN == "" {
			return boardProjectConfig{}, fmt.Errorf("%w: modules.board.dsn_env %q is not resolved", ErrBoardModuleConfig, strings.TrimSpace(cfg.DSNEnv))
		}
		options.Schema = strings.TrimSpace(cfg.Schema)
		if options.Schema == "" {
			// The board configuration rows (board_tenant_*) live in the board's
			// schema; boardintegration refuses to open the namespace without one.
			return boardProjectConfig{}, fmt.Errorf("%w: %w: modules.board.schema is required for the postgres backend",
				ErrBoardModuleConfig, boardintegration.ErrInvalidStorageConfig)
		}
		if err := deploymentconfig.ValidateSchemaName(options.Schema); err != nil {
			// The mapper is defensive too: a directly-constructed serveOptions must
			// fail before boardintegration opens or migrates anything.
			return boardProjectConfig{}, fmt.Errorf("%w: %w: modules.board.schema: %v",
				ErrBoardModuleConfig, boardintegration.ErrInvalidStorageConfig, err)
		}
		if strings.TrimSpace(cfg.SQLitePath) != "" || cfg.SQLiteBusyTimeout != 0 {
			return boardProjectConfig{}, fmt.Errorf("%w: %w: modules.board.sqlite_path and sqlite_busy_timeout are sqlite-only",
				ErrBoardModuleConfig, boardintegration.ErrInvalidStorageConfig)
		}
	case deploymentconfig.StorageSQLite:
		options.Backend = boardintegration.BackendSQLite
		if strings.TrimSpace(cfg.DSNEnv) != "" || strings.TrimSpace(secrets.BoardDSN) != "" {
			return boardProjectConfig{}, fmt.Errorf("%w: modules.board.dsn_env is postgres-only", ErrBoardModuleConfig)
		}
		if strings.TrimSpace(cfg.Schema) != "" {
			return boardProjectConfig{}, fmt.Errorf("%w: modules.board.schema is postgres-only", ErrBoardModuleConfig)
		}
		options.SQLitePath = strings.TrimSpace(cfg.SQLitePath)
		if options.SQLitePath == "" {
			return boardProjectConfig{}, fmt.Errorf("%w: modules.board.sqlite_path is required for the sqlite backend", ErrBoardModuleConfig)
		}
		if err := validateModuleBusyTimeout(cfg.SQLiteBusyTimeout); err != nil {
			return boardProjectConfig{}, fmt.Errorf("%w: %w: modules.board.sqlite_busy_timeout: %v",
				ErrBoardModuleConfig, boardintegration.ErrInvalidStorageConfig, err)
		}
		options.SQLiteBusyTimeout = cfg.SQLiteBusyTimeout
	case "":
		return boardProjectConfig{}, fmt.Errorf("%w: modules.board.backend is required when the board is enabled", ErrBoardModuleConfig)
	default:
		return boardProjectConfig{}, fmt.Errorf("%w: modules.board.backend %q is not one of %q, %q",
			ErrBoardModuleConfig, cfg.Backend, deploymentconfig.StoragePostgres, deploymentconfig.StorageSQLite)
	}
	profile, err := boardProfileFromProject(cfg.Profile, cfg.Backend)
	if err != nil {
		return boardProjectConfig{}, err
	}
	options.Profile = profile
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
	return boardProjectConfig{Enabled: true, Options: options}, nil
}

func boardProfileFromProject(profile deploymentconfig.StorageProfile, backend deploymentconfig.StorageBackend) (boardintegration.Profile, error) {
	switch profile {
	case "":
		if backend == deploymentconfig.StorageSQLite {
			return "", fmt.Errorf("%w: modules.board.profile must be %q for the sqlite backend",
				ErrBoardModuleConfig, deploymentconfig.ProfileSingle)
		}
		// boardintegration's default is the multi-process cluster profile.
		return boardintegration.ProfileCluster, nil
	case deploymentconfig.ProfileSingle:
		return boardintegration.ProfileSingle, nil
	case deploymentconfig.ProfileCluster:
		if backend == deploymentconfig.StorageSQLite {
			return "", fmt.Errorf("%w: modules.board.profile must be %q for the sqlite backend",
				ErrBoardModuleConfig, deploymentconfig.ProfileSingle)
		}
		return boardintegration.ProfileCluster, nil
	default:
		return "", fmt.Errorf("%w: modules.board.profile %q is not one of %q, %q",
			ErrBoardModuleConfig, profile, deploymentconfig.ProfileSingle, deploymentconfig.ProfileCluster)
	}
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
			return nil, fmt.Errorf("%w: %w: modules.board.schema is required for the postgres backend",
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
			return nil, fmt.Errorf("%w: modules.board.sqlite_path is required for the sqlite backend", ErrModuleStorage)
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
		return nil, fmt.Errorf("%w: modules.board.backend %q", ErrBoardModuleConfig, cfg.Options.Backend)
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
