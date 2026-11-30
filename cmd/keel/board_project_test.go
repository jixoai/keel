package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jixoai/keel/internal/boardintegration"
	"github.com/jixoai/keel/internal/deploymentconfig"
)

// TestBoardConfigFromProjectMapping pins the typed [modules.board] mapping:
// every deployment option comes from the project document, never from the
// environment.
func TestBoardConfigFromProjectMapping(t *testing.T) {
	sqlite, err := boardConfigFromProject(deploymentconfig.BoardModuleConfig{
		Enabled:           true,
		Backend:           deploymentconfig.StorageSQLite,
		Profile:           deploymentconfig.ProfileSingle,
		SQLitePath:        " /tmp/project/board.db ",
		SQLiteBusyTimeout: 250 * time.Millisecond,
		FileHosts:         []string{" files.example.com ", "files2.example.com"},
		ProviderHosts:     []string{"api.example.com"},
		MaxFileBytes:      10 << 20,
		MaxFiles:          5,
		MaxLinks:          6,
		MaxWebhookBytes:   1 << 20,
		FileTimeout:       15 * time.Second,
		ChannelScan:       30 * time.Second,
	}, deploymentconfig.Secrets{})
	if err != nil {
		t.Fatalf("sqlite config: %v", err)
	}
	if !sqlite.Enabled {
		t.Fatal("enabled board mapped to disabled")
	}
	if sqlite.Options.Backend != boardintegration.BackendSQLite ||
		sqlite.Options.Profile != boardintegration.ProfileSingle {
		t.Fatalf("backend/profile = %q/%q", sqlite.Options.Backend, sqlite.Options.Profile)
	}
	if sqlite.Options.DSN != "" || sqlite.Options.Schema != "" {
		t.Fatalf("sqlite config carries postgres fields: dsn=%t schema=%q", sqlite.Options.DSN != "", sqlite.Options.Schema)
	}
	if sqlite.Options.SQLitePath != "/tmp/project/board.db" ||
		sqlite.Options.SQLiteBusyTimeout != 250*time.Millisecond ||
		sqlite.Options.ChannelScanInterval != 30*time.Second {
		t.Fatalf("sqlite path/busy/scan = %q/%v/%v", sqlite.Options.SQLitePath, sqlite.Options.SQLiteBusyTimeout, sqlite.Options.ChannelScanInterval)
	}
	if want := []string{"files.example.com", "files2.example.com"}; !reflect.DeepEqual(sqlite.Options.FileHosts, want) {
		t.Fatalf("file hosts = %v, want %v", sqlite.Options.FileHosts, want)
	}
	if want := []string{"api.example.com"}; !reflect.DeepEqual(sqlite.Options.ProviderHosts, want) {
		t.Fatalf("provider hosts = %v, want %v", sqlite.Options.ProviderHosts, want)
	}
	if sqlite.Options.MaxFileBytes != 10<<20 || sqlite.Options.MaxFiles != 5 ||
		sqlite.Options.MaxLinks != 6 || sqlite.Options.MaxWebhookBody != 1<<20 ||
		sqlite.Options.FileFetchTimeout != 15*time.Second {
		t.Fatalf("limits/timeout = %+v", sqlite.Options)
	}

	postgres, err := boardConfigFromProject(deploymentconfig.BoardModuleConfig{
		Enabled: true,
		Backend: deploymentconfig.StoragePostgres,
		DSNEnv:  "BOARD_DSN",
		Schema:  " keel_board ",
	}, deploymentconfig.Secrets{BoardDSN: "postgres://board/db"})
	if err != nil {
		t.Fatalf("postgres config: %v", err)
	}
	if postgres.Options.Backend != boardintegration.BackendPostgres ||
		postgres.Options.Profile != boardintegration.ProfileCluster {
		t.Fatalf("postgres backend/profile = %q/%q", postgres.Options.Backend, postgres.Options.Profile)
	}
	if postgres.Options.DSN != "postgres://board/db" || postgres.Options.Schema != "keel_board" {
		t.Fatal("postgres dsn/schema were not mapped from the project secret and table")
	}
	if postgres.Options.SQLitePath != "" || postgres.Options.SQLiteBusyTimeout != 0 {
		t.Fatal("postgres config carries sqlite fields")
	}
}

// TestBoardConfigFromProjectDisabledSkipsValidation pins the disabled path: a
// table that is off is not validated and maps to a disabled config, so a
// project can keep stale board fields without opening storage.
func TestBoardConfigFromProjectDisabledSkipsValidation(t *testing.T) {
	cfg, err := boardConfigFromProject(deploymentconfig.BoardModuleConfig{
		Enabled:     false,
		Backend:     "duckdb",
		Profile:     "ha",
		FileHosts:   []string{""},
		MaxFiles:    -1,
		FileTimeout: -time.Second,
	}, deploymentconfig.Secrets{})
	if err != nil {
		t.Fatalf("disabled config: %v", err)
	}
	if cfg.Enabled {
		t.Fatal("disabled board mapped to enabled")
	}
	if !reflect.DeepEqual(cfg.Options, boardintegration.Options{}) {
		t.Fatalf("disabled board carries options: %+v", cfg.Options)
	}
}

// TestBoardConfigFromProjectValidation covers every typed refusal before a
// store is opened.
func TestBoardConfigFromProjectValidation(t *testing.T) {
	cases := []struct {
		name    string
		cfg     deploymentconfig.BoardModuleConfig
		secrets deploymentconfig.Secrets
		want    error
	}{
		{
			name: "missing backend",
			cfg:  deploymentconfig.BoardModuleConfig{Enabled: true},
			want: ErrBoardModuleConfig,
		},
		{
			name: "unknown backend",
			cfg:  deploymentconfig.BoardModuleConfig{Enabled: true, Backend: "duckdb"},
			want: ErrBoardModuleConfig,
		},
		{
			name: "sqlite missing path",
			cfg: deploymentconfig.BoardModuleConfig{
				Enabled: true, Backend: deploymentconfig.StorageSQLite, Profile: deploymentconfig.ProfileSingle,
			},
			want: ErrBoardModuleConfig,
		},
		{
			name: "sqlite missing profile",
			cfg: deploymentconfig.BoardModuleConfig{
				Enabled: true, Backend: deploymentconfig.StorageSQLite, SQLitePath: "/tmp/board.db",
			},
			want: ErrBoardModuleConfig,
		},
		{
			name: "sqlite cluster profile",
			cfg: deploymentconfig.BoardModuleConfig{
				Enabled: true, Backend: deploymentconfig.StorageSQLite, Profile: deploymentconfig.ProfileCluster,
				SQLitePath: "/tmp/board.db",
			},
			want: ErrBoardModuleConfig,
		},
		{
			name: "sqlite with schema",
			cfg: deploymentconfig.BoardModuleConfig{
				Enabled: true, Backend: deploymentconfig.StorageSQLite, Profile: deploymentconfig.ProfileSingle,
				SQLitePath: "/tmp/board.db", Schema: "board",
			},
			want: ErrBoardModuleConfig,
		},
		{
			name: "sqlite with dsn env",
			cfg: deploymentconfig.BoardModuleConfig{
				Enabled: true, Backend: deploymentconfig.StorageSQLite, Profile: deploymentconfig.ProfileSingle,
				SQLitePath: "/tmp/board.db", DSNEnv: "BOARD_DSN",
			},
			want: ErrBoardModuleConfig,
		},
		{
			name: "postgres missing dsn env",
			cfg: deploymentconfig.BoardModuleConfig{
				Enabled: true, Backend: deploymentconfig.StoragePostgres, Schema: "board",
			},
			want: ErrBoardModuleConfig,
		},
		{
			name: "postgres unresolved dsn",
			cfg: deploymentconfig.BoardModuleConfig{
				Enabled: true, Backend: deploymentconfig.StoragePostgres, DSNEnv: "BOARD_DSN", Schema: "board",
			},
			want: ErrBoardModuleConfig,
		},
		{
			name: "postgres missing schema",
			cfg: deploymentconfig.BoardModuleConfig{
				Enabled: true, Backend: deploymentconfig.StoragePostgres, DSNEnv: "BOARD_DSN",
			},
			secrets: deploymentconfig.Secrets{BoardDSN: "postgres://board/db"},
			want:    boardintegration.ErrInvalidStorageConfig,
		},
		{
			name: "postgres reserved public schema",
			cfg: deploymentconfig.BoardModuleConfig{
				Enabled: true, Backend: deploymentconfig.StoragePostgres, DSNEnv: "BOARD_DSN", Schema: "PUBLIC",
			},
			secrets: deploymentconfig.Secrets{BoardDSN: "postgres://board/db"},
			want:    boardintegration.ErrInvalidStorageConfig,
		},
		{
			name: "postgres 64-byte schema",
			cfg: deploymentconfig.BoardModuleConfig{
				Enabled: true, Backend: deploymentconfig.StoragePostgres, DSNEnv: "BOARD_DSN",
				Schema: strings.Repeat("a", 64),
			},
			secrets: deploymentconfig.Secrets{BoardDSN: "postgres://board/db"},
			want:    boardintegration.ErrInvalidStorageConfig,
		},
		{
			name: "postgres with sqlite path",
			cfg: deploymentconfig.BoardModuleConfig{
				Enabled: true, Backend: deploymentconfig.StoragePostgres, DSNEnv: "BOARD_DSN",
				Schema: "board", SQLitePath: "/tmp/board.db",
			},
			secrets: deploymentconfig.Secrets{BoardDSN: "postgres://board/db"},
			want:    boardintegration.ErrInvalidStorageConfig,
		},
		{
			name: "negative limit",
			cfg: deploymentconfig.BoardModuleConfig{
				Enabled: true, Backend: deploymentconfig.StorageSQLite, Profile: deploymentconfig.ProfileSingle,
				SQLitePath: "/tmp/board.db", MaxFiles: -1,
			},
			want: ErrBoardModuleConfig,
		},
		{
			name: "negative timeout",
			cfg: deploymentconfig.BoardModuleConfig{
				Enabled: true, Backend: deploymentconfig.StorageSQLite, Profile: deploymentconfig.ProfileSingle,
				SQLitePath: "/tmp/board.db", FileTimeout: -time.Second,
			},
			want: ErrBoardModuleConfig,
		},
		{
			name: "empty file host",
			cfg: deploymentconfig.BoardModuleConfig{
				Enabled: true, Backend: deploymentconfig.StorageSQLite, Profile: deploymentconfig.ProfileSingle,
				SQLitePath: "/tmp/board.db", FileHosts: []string{" "},
			},
			want: ErrBoardModuleConfig,
		},
		{
			name: "empty provider host",
			cfg: deploymentconfig.BoardModuleConfig{
				Enabled: true, Backend: deploymentconfig.StorageSQLite, Profile: deploymentconfig.ProfileSingle,
				SQLitePath: "/tmp/board.db", ProviderHosts: []string{""},
			},
			want: ErrBoardModuleConfig,
		},
		{
			name: "negative busy timeout",
			cfg: deploymentconfig.BoardModuleConfig{
				Enabled: true, Backend: deploymentconfig.StorageSQLite, Profile: deploymentconfig.ProfileSingle,
				SQLitePath: "/tmp/board.db", SQLiteBusyTimeout: -time.Second,
			},
			want: boardintegration.ErrInvalidStorageConfig,
		},
		{
			name: "sub-millisecond busy timeout",
			cfg: deploymentconfig.BoardModuleConfig{
				Enabled: true, Backend: deploymentconfig.StorageSQLite, Profile: deploymentconfig.ProfileSingle,
				SQLitePath: "/tmp/board.db", SQLiteBusyTimeout: 500 * time.Microsecond,
			},
			want: boardintegration.ErrInvalidStorageConfig,
		},
		{
			name: "fractional-millisecond busy timeout",
			cfg: deploymentconfig.BoardModuleConfig{
				Enabled: true, Backend: deploymentconfig.StorageSQLite, Profile: deploymentconfig.ProfileSingle,
				SQLitePath: "/tmp/board.db", SQLiteBusyTimeout: 1500 * time.Microsecond,
			},
			want: boardintegration.ErrInvalidStorageConfig,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			cfg, err := boardConfigFromProject(test.cfg, test.secrets)
			if err == nil {
				t.Fatalf("config was accepted: %+v", cfg)
			}
			if !errors.Is(err, test.want) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
			if cfg.Enabled || !reflect.DeepEqual(cfg.Options, boardintegration.Options{}) {
				t.Fatalf("failed mapping returned options: %+v", cfg)
			}
		})
	}
}

// TestBoardConfigFromProjectIgnoresEnvironment poisons every legacy
// KEEL_BOARD_* variable and proves the project document wins.
func TestBoardConfigFromProjectIgnoresEnvironment(t *testing.T) {
	for key, value := range map[string]string{
		"KEEL_BOARD_ENABLED":             "1",
		"KEEL_BOARD_BACKEND":             "postgres",
		"KEEL_BOARD_PROFILE":             "cluster",
		"KEEL_BOARD_DSN":                 "postgres://env/db",
		"KEEL_BOARD_SCHEMA":              "env_schema",
		"KEEL_BOARD_SQLITE_PATH":         "/env/board.db",
		"KEEL_BOARD_SQLITE_BUSY_TIMEOUT": "9s",
		"KEEL_BOARD_FILE_HOSTS":          "env.example.com",
		"KEEL_BOARD_PROVIDER_HOSTS":      "env-api.example.com",
		"KEEL_BOARD_MAX_FILE_BYTES":      "999",
		"KEEL_BOARD_MAX_FILES":           "99",
		"KEEL_BOARD_MAX_LINKS":           "99",
		"KEEL_BOARD_MAX_WEBHOOK_BYTES":   "999",
		"KEEL_BOARD_FILE_TIMEOUT":        "9s",
	} {
		t.Setenv(key, value)
	}
	cfg, err := boardConfigFromProject(deploymentconfig.BoardModuleConfig{
		Enabled:           true,
		Backend:           deploymentconfig.StorageSQLite,
		Profile:           deploymentconfig.ProfileSingle,
		SQLitePath:        "/project/board.db",
		SQLiteBusyTimeout: 100 * time.Millisecond,
		FileHosts:         []string{"project.example.com"},
		ProviderHosts:     []string{"project-api.example.com"},
		MaxFiles:          3,
	}, deploymentconfig.Secrets{})
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	if cfg.Options.Backend != boardintegration.BackendSQLite ||
		cfg.Options.SQLitePath != "/project/board.db" ||
		cfg.Options.SQLiteBusyTimeout != 100*time.Millisecond ||
		cfg.Options.Schema != "" || cfg.Options.DSN != "" {
		t.Fatalf("environment leaked into the project mapping: %+v", cfg.Options)
	}
	if want := []string{"project.example.com"}; !reflect.DeepEqual(cfg.Options.FileHosts, want) {
		t.Fatalf("file hosts = %v, want %v", cfg.Options.FileHosts, want)
	}
	if cfg.Options.MaxFiles != 3 || cfg.Options.MaxFileBytes != 0 {
		t.Fatalf("limits = %d/%d, want 3/0", cfg.Options.MaxFiles, cfg.Options.MaxFileBytes)
	}

	disabled, err := boardConfigFromProject(deploymentconfig.BoardModuleConfig{Enabled: false}, deploymentconfig.Secrets{})
	if err != nil {
		t.Fatalf("disabled config: %v", err)
	}
	if disabled.Enabled {
		t.Fatal("KEEL_BOARD_ENABLED=1 enabled a disabled project table")
	}
}

// TestBoardDisabledOpensNoStorage proves a disabled module creates no file and
// opens no mount, even when a storage path is present in the document.
func TestBoardDisabledOpensNoStorage(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "board.db")
	cfg, err := boardConfigFromProject(deploymentconfig.BoardModuleConfig{
		Enabled: false, Backend: deploymentconfig.StorageSQLite, Profile: deploymentconfig.ProfileSingle,
		SQLitePath: path,
	}, deploymentconfig.Secrets{})
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	storage, err := openBoardProjectStorage(ctx, cfg)
	if err != nil || storage != nil {
		t.Fatalf("disabled storage = %+v/%v, want nil/nil", storage, err)
	}
	surface, err := openBoardProjectModule(ctx, cfg, boardModuleDeps{})
	if err != nil || surface != nil {
		t.Fatalf("disabled mount = %+v/%v, want nil/nil", surface, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("disabled board created %d files", len(entries))
	}
}

// TestBoardUnsafeSchemaFailsBeforeOpen proves the reserved/length check runs in
// the mapper, before boardintegration can create a schema or table. A DSN that
// would fail to dial is used deliberately: the observed error must be the
// config refusal, not a connection failure.
func TestBoardUnsafeSchemaFailsBeforeOpen(t *testing.T) {
	for name, schema := range map[string]string{
		"public":      "public",
		"pg_catalog":  "PG_CATALOG",
		"too long":    strings.Repeat("a", 64),
		"information": "information_schema",
		"toast":       "pg_toast",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := boardConfigFromProject(deploymentconfig.BoardModuleConfig{
				Enabled: true, Backend: deploymentconfig.StoragePostgres, DSNEnv: "BOARD_DSN", Schema: schema,
			}, deploymentconfig.Secrets{BoardDSN: "postgres://unreachable.invalid/db"})
			if !errors.Is(err, ErrBoardModuleConfig) || !errors.Is(err, boardintegration.ErrInvalidStorageConfig) {
				t.Fatalf("schema %q error = %v, want the mapped config refusal", schema, err)
			}
		})
	}
}
