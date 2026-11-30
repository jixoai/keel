package main

// Config-driven super-agent module assembly (change keel-runtime-architecture).
//
// [modules.superagent] and the resolved secret values are the only source on
// this path: no KEEL_SUPERAGENT_* variable (and no GITHUB_TOKEN fallback) is
// read here. A disabled module maps to a disabled config and opens no storage;
// an enabled one opens the plugin's own SQLite namespace and keeps its provider
// alive for the caller.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/pluginstorage"
	"github.com/jixoai/keel/internal/superagent"
	"github.com/jixoai/keel/internal/superagentstore"
)

// ErrSuperagentModuleConfig marks a [modules.superagent] table that cannot be
// assembled from the project document. It is always returned before any store
// is opened.
var ErrSuperagentModuleConfig = errors.New("keel: invalid super-agent module configuration")

// superagentConfigFromProject maps [modules.superagent] and the resolved token
// to the runtime's typed config. A disabled table maps to a disabled config
// without validating the remaining fields. The interval/slots defaults match
// the layered loader (30s / 2 workers); human_slots keeps an explicit 0.
func superagentConfigFromProject(cfg deploymentconfig.SuperagentModuleConfig, secrets deploymentconfig.Secrets) (superagentConfig, error) {
	if !cfg.Enabled {
		return superagentConfig{}, nil
	}
	source := strings.ToLower(strings.TrimSpace(cfg.Source))
	switch source {
	case superagent.SourceGitHub, superagent.SourceFixture:
	case "":
		return superagentConfig{}, fmt.Errorf("%w: modules.superagent.source is required when the super-agent is enabled", ErrSuperagentModuleConfig)
	default:
		return superagentConfig{}, fmt.Errorf("%w: modules.superagent.source %q is not %q or %q",
			ErrSuperagentModuleConfig, cfg.Source, superagent.SourceGitHub, superagent.SourceFixture)
	}
	orchestratorBot := strings.TrimSpace(cfg.OrchestratorBot)
	workerBot := strings.TrimSpace(cfg.WorkerBot)
	if orchestratorBot == "" || workerBot == "" {
		return superagentConfig{}, fmt.Errorf("%w: modules.superagent.orchestrator_bot and worker_bot are required",
			ErrSuperagentModuleConfig)
	}
	result := superagentConfig{
		Enabled:         true,
		Source:          source,
		OrchestratorBot: orchestratorBot,
		WorkerBot:       workerBot,
		Interval:        cfg.Interval,
		Slots:           cfg.Slots,
		HumanSlots:      cfg.HumanSlots,
	}
	if source == superagent.SourceGitHub {
		result.Repo = strings.TrimSpace(cfg.Repo)
		if result.Repo == "" {
			return superagentConfig{}, fmt.Errorf("%w: modules.superagent.repo is required for the github source",
				ErrSuperagentModuleConfig)
		}
		result.Token = strings.TrimSpace(secrets.SuperagentToken)
		result.InitialCursor = strings.TrimSpace(cfg.InitialCursor)
	}
	actors, err := moduleActorSet(cfg.AllowedActors)
	if err != nil {
		return superagentConfig{}, err
	}
	result.AllowedActors = actors
	if result.Interval < 0 {
		return superagentConfig{}, fmt.Errorf("%w: modules.superagent.interval must not be negative", ErrSuperagentModuleConfig)
	}
	if result.Interval == 0 {
		result.Interval = 30 * time.Second
	} else if result.Interval < time.Second {
		return superagentConfig{}, fmt.Errorf("%w: modules.superagent.interval must be at least 1s", ErrSuperagentModuleConfig)
	}
	if result.Slots < 0 {
		return superagentConfig{}, fmt.Errorf("%w: modules.superagent.slots must not be negative", ErrSuperagentModuleConfig)
	}
	if result.Slots == 0 {
		result.Slots = 2
	}
	if result.HumanSlots < 0 {
		return superagentConfig{}, fmt.Errorf("%w: modules.superagent.human_slots must not be negative", ErrSuperagentModuleConfig)
	}
	if raw := strings.TrimSpace(cfg.OrchestratorSession); raw != "" {
		parsed, parseErr := uuid.Parse(raw)
		if parseErr != nil {
			return superagentConfig{}, fmt.Errorf("%w: modules.superagent.orchestrator_session %q is not a UUID: %v",
				ErrSuperagentModuleConfig, raw, parseErr)
		}
		result.OrchestratorSession = parsed
	}
	return result, nil
}

// moduleActorSet copies the allowed-actor list into the orchestrator's
// allowlist map, rejecting an entry that is only whitespace.
func moduleActorSet(actors []string) (map[string]bool, error) {
	if len(actors) == 0 {
		return nil, nil
	}
	out := make(map[string]bool, len(actors))
	for index, actor := range actors {
		actor = strings.TrimSpace(actor)
		if actor == "" {
			return nil, fmt.Errorf("%w: modules.superagent.allowed_actors[%d] is empty", ErrSuperagentModuleConfig, index)
		}
		out[actor] = true
	}
	return out, nil
}

// superagentProjectStorageConfig names the plugin's SQLite namespace. The
// superagent namespace never shares the core catalog or the board file: it owns
// one file with its own ledger.
type superagentProjectStorageConfig struct {
	// SQLitePath is the namespace file. When empty, BaseDir plus the
	// superagentstore default file name is used.
	SQLitePath string
	// BaseDir is the directory default SQLite file names live in.
	BaseDir string
	// BusyTimeout bounds a writer's wait for SQLite's writer lock. Zero uses
	// the plugin storage default (5s).
	BusyTimeout time.Duration
	// Synchronous is NORMAL, FULL or EXTRA. Empty uses FULL: the queue and its
	// lease state are durable facts.
	Synchronous string
}

// superagentProjectStorage is the opened superagent plugin storage: the domain
// store, its namespace handle and the provider that owns them. The caller must
// keep Provider alive for as long as Domain is used and Close it afterwards.
type superagentProjectStorage struct {
	Domain    *superagentstore.Store
	Namespace pluginstorage.Namespace
	Provider  pluginstorage.Provider
}

// Close releases the namespace provider. The domain store holds no connection
// of its own. Safe on a nil receiver and on a disabled (nil) module.
func (s *superagentProjectStorage) Close() error {
	if s == nil || s.Provider == nil {
		return nil
	}
	return s.Provider.Close()
}

// openSuperagentProjectStorage opens the super-agent plugin's SQLite namespace
// for an enabled project config and returns the domain store plus the provider
// that must outlive it. A disabled module returns (nil, nil) and opens nothing.
func openSuperagentProjectStorage(ctx context.Context, cfg superagentConfig, storage superagentProjectStorageConfig) (*superagentProjectStorage, error) {
	if !cfg.Enabled {
		return nil, nil
	}
	path := strings.TrimSpace(storage.SQLitePath)
	base := strings.TrimSpace(storage.BaseDir)
	if path == "" && base == "" {
		return nil, fmt.Errorf("%w: modules.superagent needs a sqlite_path or base directory", ErrSuperagentModuleConfig)
	}
	if err := validateModuleBusyTimeout(storage.BusyTimeout); err != nil {
		return nil, fmt.Errorf("%w: super-agent sqlite_busy_timeout: %w", ErrSuperagentModuleConfig, err)
	}
	synchronous := strings.ToUpper(strings.TrimSpace(storage.Synchronous))
	if synchronous == "" {
		synchronous = "FULL"
	}
	sqliteConfig := pluginstorage.SQLiteConfig{
		BusyTimeout: storage.BusyTimeout,
		Synchronous: synchronous,
	}
	if path != "" {
		sqliteConfig.Paths = map[pluginstorage.NamespaceName]string{
			pluginstorage.NamespaceSuperagent: path,
		}
	} else {
		sqliteConfig.BaseDir = base
	}
	provider, err := pluginstorage.NewSQLite(sqliteConfig, []pluginstorage.Definition{superagentstore.Definition()})
	if err != nil {
		return nil, fmt.Errorf("%w: super-agent namespace: %w", ErrModuleStorage, err)
	}
	ns, err := provider.Open(ctx, pluginstorage.NamespaceSuperagent)
	if err != nil {
		_ = provider.Close()
		return nil, fmt.Errorf("%w: super-agent namespace: %w", ErrModuleStorage, err)
	}
	domain, err := superagentstore.New(ns)
	if err != nil {
		_ = provider.Close()
		return nil, fmt.Errorf("%w: super-agent namespace: %w", ErrModuleStorage, err)
	}
	return &superagentProjectStorage{Domain: domain, Namespace: ns, Provider: provider}, nil
}
