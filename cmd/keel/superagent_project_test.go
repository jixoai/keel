package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/pluginstorage"
	"github.com/jixoai/keel/internal/storageengine"
	"github.com/jixoai/keel/internal/storagemount"
	"github.com/jixoai/keel/internal/superagent"
)

// TestSuperagentConfigFromProjectMapping pins the typed [modules.superagent]
// mapping and the token coming from the resolved secret, not the environment.
func TestSuperagentConfigFromProjectMapping(t *testing.T) {
	session := uuid.New()
	cfg, err := superagentConfigFromProject(deploymentconfig.SuperagentModuleConfig{
		Enabled:             true,
		Source:              " GitHub ",
		Repo:                " acme/repo ",
		TokenEnv:            "SUPERAGENT_TOKEN",
		InitialCursor:       " 2026-01-01T00:00:00Z ",
		OrchestratorBot:     " orchestrator ",
		WorkerBot:           " worker ",
		AllowedActors:       []string{" alice ", "bob"},
		Interval:            5 * time.Second,
		Slots:               3,
		HumanSlots:          2,
		OrchestratorSession: session.String(),
	}, deploymentconfig.Secrets{SuperagentToken: " token-from-secret "})
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if !cfg.Enabled || cfg.Source != superagent.SourceGitHub || cfg.Repo != "acme/repo" {
		t.Fatalf("source/repo = %q/%q", cfg.Source, cfg.Repo)
	}
	if cfg.Token != "token-from-secret" {
		t.Fatal("token did not come from the resolved secret")
	}
	if cfg.InitialCursor != "2026-01-01T00:00:00Z" {
		t.Fatalf("cursor = %q", cfg.InitialCursor)
	}
	if cfg.OrchestratorBot != "orchestrator" || cfg.WorkerBot != "worker" {
		t.Fatalf("bots = %q/%q", cfg.OrchestratorBot, cfg.WorkerBot)
	}
	if !cfg.AllowedActors["alice"] || !cfg.AllowedActors["bob"] || len(cfg.AllowedActors) != 2 {
		t.Fatalf("actors = %v", cfg.AllowedActors)
	}
	if cfg.Interval != 5*time.Second || cfg.Slots != 3 || cfg.HumanSlots != 2 {
		t.Fatalf("limits = %v/%d/%d", cfg.Interval, cfg.Slots, cfg.HumanSlots)
	}
	if cfg.OrchestratorSession != session {
		t.Fatalf("session = %s, want %s", cfg.OrchestratorSession, session)
	}

	fixture, err := superagentConfigFromProject(deploymentconfig.SuperagentModuleConfig{
		Enabled: true, Source: superagent.SourceFixture,
		OrchestratorBot: "orchestrator", WorkerBot: "worker",
		Interval: time.Second, Slots: 0, HumanSlots: 0,
	}, deploymentconfig.Secrets{SuperagentToken: "ignored-for-fixture"})
	if err != nil {
		t.Fatalf("fixture config: %v", err)
	}
	if fixture.Repo != "" || fixture.Token != "" || fixture.InitialCursor != "" {
		t.Fatal("fixture source inherited github-only fields")
	}
	// Zero values are meaningful and must pass through: SlotPolicy.Max 0 is
	// unbounded and HumanReserved 0 is no human reservation.
	if fixture.Interval != time.Second || fixture.Slots != 0 || fixture.HumanSlots != 0 {
		t.Fatalf("explicit zeros = %v/%d/%d, want 1s/0/0", fixture.Interval, fixture.Slots, fixture.HumanSlots)
	}
}

// TestSuperagentConfigFromProjectDisabledSkipsValidation proves a disabled
// module maps to a disabled config even with stale fields.
func TestSuperagentConfigFromProjectDisabledSkipsValidation(t *testing.T) {
	cfg, err := superagentConfigFromProject(deploymentconfig.SuperagentModuleConfig{
		Enabled: false, Source: "feishu", Interval: -time.Second, Slots: -1,
		AllowedActors: []string{""}, OrchestratorSession: "not-a-uuid",
	}, deploymentconfig.Secrets{})
	if err != nil {
		t.Fatalf("disabled config: %v", err)
	}
	if cfg.Enabled {
		t.Fatal("disabled module mapped to enabled")
	}
	if cfg.Source != "" || cfg.Interval != 0 || cfg.Slots != 0 || cfg.AllowedActors != nil {
		t.Fatalf("disabled config carries fields: %+v", cfg)
	}
}

// TestSuperagentConfigFromProjectValidation covers the typed refusals.
func TestSuperagentConfigFromProjectValidation(t *testing.T) {
	cases := []struct {
		name string
		cfg  deploymentconfig.SuperagentModuleConfig
	}{
		{name: "missing source", cfg: deploymentconfig.SuperagentModuleConfig{
			Enabled: true, OrchestratorBot: "o", WorkerBot: "w",
		}},
		{name: "unknown source", cfg: deploymentconfig.SuperagentModuleConfig{
			Enabled: true, Source: "feishu", OrchestratorBot: "o", WorkerBot: "w",
		}},
		{name: "missing bots", cfg: deploymentconfig.SuperagentModuleConfig{
			Enabled: true, Source: superagent.SourceFixture,
		}},
		{name: "missing repo", cfg: deploymentconfig.SuperagentModuleConfig{
			Enabled: true, Source: superagent.SourceGitHub, OrchestratorBot: "o", WorkerBot: "w",
			TokenEnv: "SUPERAGENT_TOKEN", Interval: time.Second,
		}},
		{name: "missing github token_env", cfg: deploymentconfig.SuperagentModuleConfig{
			Enabled: true, Source: superagent.SourceGitHub, Repo: "acme/repo", OrchestratorBot: "o", WorkerBot: "w",
			Interval: time.Second,
		}},
		{name: "unresolved github token", cfg: deploymentconfig.SuperagentModuleConfig{
			Enabled: true, Source: superagent.SourceGitHub, Repo: "acme/repo", TokenEnv: "SUPERAGENT_TOKEN",
			OrchestratorBot: "o", WorkerBot: "w", Interval: time.Second,
		}},
		{name: "explicit zero interval", cfg: deploymentconfig.SuperagentModuleConfig{
			Enabled: true, Source: superagent.SourceFixture, OrchestratorBot: "o", WorkerBot: "w",
		}},
		{name: "negative interval", cfg: deploymentconfig.SuperagentModuleConfig{
			Enabled: true, Source: superagent.SourceFixture, OrchestratorBot: "o", WorkerBot: "w",
			Interval: -time.Second,
		}},
		{name: "sub-second interval", cfg: deploymentconfig.SuperagentModuleConfig{
			Enabled: true, Source: superagent.SourceFixture, OrchestratorBot: "o", WorkerBot: "w",
			Interval: 500 * time.Millisecond,
		}},
		{name: "negative slots", cfg: deploymentconfig.SuperagentModuleConfig{
			Enabled: true, Source: superagent.SourceFixture, OrchestratorBot: "o", WorkerBot: "w", Interval: time.Second,
			Slots: -1,
		}},
		{name: "negative human slots", cfg: deploymentconfig.SuperagentModuleConfig{
			Enabled: true, Source: superagent.SourceFixture, OrchestratorBot: "o", WorkerBot: "w", Interval: time.Second,
			HumanSlots: -1,
		}},
		{name: "empty actor", cfg: deploymentconfig.SuperagentModuleConfig{
			Enabled: true, Source: superagent.SourceFixture, OrchestratorBot: "o", WorkerBot: "w", Interval: time.Second,
			AllowedActors: []string{" "},
		}},
		{name: "bad session", cfg: deploymentconfig.SuperagentModuleConfig{
			Enabled: true, Source: superagent.SourceFixture, OrchestratorBot: "o", WorkerBot: "w", Interval: time.Second,
			OrchestratorSession: "not-a-uuid",
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			cfg, err := superagentConfigFromProject(test.cfg, deploymentconfig.Secrets{})
			if err == nil {
				t.Fatalf("config was accepted: %+v", cfg)
			}
			if !errors.Is(err, ErrSuperagentModuleConfig) {
				t.Fatalf("error = %v, want ErrSuperagentModuleConfig", err)
			}
			if cfg.Enabled {
				t.Fatalf("failed mapping returned enabled: %+v", cfg)
			}
		})
	}
}

// TestSuperagentConfigFromProjectIgnoresEnvironment poisons every legacy
// KEEL_SUPERAGENT_* variable and GITHUB_TOKEN; the project document and the
// resolved secret are the only sources.
func TestSuperagentConfigFromProjectIgnoresEnvironment(t *testing.T) {
	for key, value := range map[string]string{
		"KEEL_SUPERAGENT_SOURCE":               "github",
		"KEEL_SUPERAGENT_GITHUB_REPO":          "env/repo",
		"KEEL_SUPERAGENT_GITHUB_TOKEN":         "env-token",
		"KEEL_SUPERAGENT_GITHUB_SINCE":         "2020-01-01T00:00:00Z",
		"KEEL_SUPERAGENT_ORCHESTRATOR_BOT":     "env-orchestrator",
		"KEEL_SUPERAGENT_WORKER_BOT":           "env-worker",
		"KEEL_SUPERAGENT_ALLOWED_ACTORS":       "eve",
		"KEEL_SUPERAGENT_INTERVAL":             "1s",
		"KEEL_SUPERAGENT_SLOTS":                "9",
		"KEEL_SUPERAGENT_HUMAN_SLOTS":          "9",
		"KEEL_SUPERAGENT_ORCHESTRATOR_SESSION": uuid.New().String(),
		"GITHUB_TOKEN":                         "env-github-token",
	} {
		t.Setenv(key, value)
	}
	cfg, err := superagentConfigFromProject(deploymentconfig.SuperagentModuleConfig{
		Enabled:         true,
		Source:          superagent.SourceGitHub,
		Repo:            "project/repo",
		TokenEnv:        "PROJECT_SUPERAGENT_TOKEN",
		OrchestratorBot: "project-orchestrator",
		WorkerBot:       "project-worker",
		AllowedActors:   []string{"alice"},
		Interval:        5 * time.Second,
		Slots:           4,
		HumanSlots:      1,
	}, deploymentconfig.Secrets{SuperagentToken: "project-token"})
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if cfg.Repo != "project/repo" || cfg.Token != "project-token" ||
		cfg.OrchestratorBot != "project-orchestrator" || cfg.WorkerBot != "project-worker" {
		t.Fatalf("environment leaked into the project mapping: %+v", cfg)
	}
	if cfg.Interval != 5*time.Second || cfg.Slots != 4 || cfg.HumanSlots != 1 {
		t.Fatalf("limits = %v/%d/%d", cfg.Interval, cfg.Slots, cfg.HumanSlots)
	}
	if !cfg.AllowedActors["alice"] || cfg.AllowedActors["eve"] || len(cfg.AllowedActors) != 1 {
		t.Fatalf("actors = %v", cfg.AllowedActors)
	}
	if cfg.InitialCursor != "" {
		t.Fatalf("cursor = %q, want the project's empty cursor", cfg.InitialCursor)
	}

	fixture, err := superagentConfigFromProject(deploymentconfig.SuperagentModuleConfig{
		Enabled: true, Source: superagent.SourceFixture,
		OrchestratorBot: "o", WorkerBot: "w", Interval: time.Second,
	}, deploymentconfig.Secrets{})
	if err != nil {
		t.Fatalf("fixture config: %v", err)
	}
	if fixture.Source != superagent.SourceFixture || fixture.Repo != "" || fixture.Token != "" {
		t.Fatalf("environment enabled/changed the fixture source: %+v", fixture)
	}
}

// TestSuperagentDisabledOpensNoStorage proves a disabled module creates no
// namespace file.
func TestSuperagentDisabledOpensNoStorage(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "superagent.db")
	cfg, err := superagentConfigFromProject(deploymentconfig.SuperagentModuleConfig{Enabled: false}, deploymentconfig.Secrets{})
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	storage, err := openSuperagentProjectStorage(ctx, cfg, superagentProjectStorageConfig{SQLitePath: path})
	if err != nil || storage != nil {
		t.Fatalf("disabled storage = %+v/%v, want nil/nil", storage, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("disabled super-agent created %d files", len(entries))
	}
}

// TestSuperagentEnabledNeedsStoragePath proves an enabled module never opens
// an implicit in-memory or core-file namespace.
func TestSuperagentEnabledNeedsStoragePath(t *testing.T) {
	cfg := superagentConfig{
		Enabled: true, Source: superagent.SourceFixture, OrchestratorBot: "o", WorkerBot: "w",
	}
	if _, err := openSuperagentProjectStorage(context.Background(), cfg, superagentProjectStorageConfig{}); !errors.Is(err, ErrSuperagentModuleConfig) {
		t.Fatalf("error = %v, want ErrSuperagentModuleConfig", err)
	}
	if _, err := openSuperagentProjectStorage(context.Background(), cfg, superagentProjectStorageConfig{
		SQLitePath: "/tmp/superagent.db", BusyTimeout: -time.Second,
	}); !errors.Is(err, ErrSuperagentModuleConfig) {
		t.Fatalf("negative busy timeout error = %v, want ErrSuperagentModuleConfig", err)
	}
}

// TestSuperagentStorageConfigFromBinding pins the binding contract: the
// namespace comes from the mount (its schema or its derived file), never from
// the core DSN or a module key.
func TestSuperagentStorageConfigFromBinding(t *testing.T) {
	pgMount := storageengine.MountSpec{
		Name: "team-pg", Engine: storageengine.KindPostgres,
		Postgres: &storageengine.PostgresSettings{DSNEnv: "TEAM_DSN", Schema: "keel_team"},
	}
	pgLayout, err := storagemount.NewLayout(pgMount)
	if err != nil {
		t.Fatalf("NewLayout: %v", err)
	}
	pg := superagentStorageConfigForServe(superagentBinding{
		Mount: pgMount, Layout: pgLayout, DSN: "postgres://team/db",
	}, serveOptions{DisableRLS: true})
	if pg.Backend != pluginstorage.KindPostgres || pg.DSN != "postgres://team/db" ||
		pg.Schema != "keel_team_superagent" || !pg.DisableRLS {
		t.Fatalf("postgres mapping = %+v", pg)
	}

	localMount := storageengine.MountSpec{
		Name: "local", Engine: storageengine.KindSQLite,
		SQLite: &storageengine.SQLiteSettings{Path: "/data/keel.db", BusyTimeout: 2 * time.Second},
	}
	localLayout, err := storagemount.NewLayout(localMount)
	if err != nil {
		t.Fatalf("NewLayout: %v", err)
	}
	// The derived namespace file is compared through filepath so the assertion
	// holds on Windows (filepath.Clean("/data/keel.db") is "\data\keel.db").
	wantSuperagentFile := filepath.Join(filepath.Dir(filepath.Clean("/data/keel.db")), "keel.superagent.db")
	sqlite := superagentStorageConfigForServe(superagentBinding{Mount: localMount, Layout: localLayout}, serveOptions{})
	if sqlite.Backend != pluginstorage.KindSQLite || sqlite.SQLitePath != wantSuperagentFile {
		t.Fatalf("sqlite mapping = %+v", sqlite)
	}
	if sqlite.BusyTimeout != 2*time.Second {
		t.Fatalf("busy timeout = %v, want the mount's", sqlite.BusyTimeout)
	}
}

// TestSuperagentEnabledRequiresAResolvedBinding proves an enabled module cannot
// map without a binding.
func TestSuperagentEnabledRequiresAResolvedBinding(t *testing.T) {
	_, err := superagentConfigFromBinding(
		deploymentconfig.SuperagentModuleConfig{Enabled: true}, deploymentconfig.Secrets{}, superagentBinding{})
	if !errors.Is(err, ErrSuperagentModuleConfig) {
		t.Fatalf("error = %v, want ErrSuperagentModuleConfig", err)
	}
	if !strings.Contains(err.Error(), "no storage manager") {
		t.Fatalf("error %q does not explain the missing manager", err)
	}
	stale := errors.New("storagemount: mount is bound but not configured: scope \"superagent\"")
	_, err = superagentConfigFromBinding(
		deploymentconfig.SuperagentModuleConfig{Enabled: true}, deploymentconfig.Secrets{}, superagentBinding{Err: stale})
	if !errors.Is(err, ErrModuleStorage) || !errors.Is(err, stale) {
		t.Fatalf("error = %v, want ErrModuleStorage wrapping the binding error", err)
	}
}
