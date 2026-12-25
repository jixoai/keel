package main

// Board module mapping tests for the binding-based contract. The board's module
// table now carries behaviour only (enable, host allowlists, limits, timeouts);
// WHERE it stores data comes from a resolved `board` binding.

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
	"github.com/jixoai/keel/internal/storageengine"
	"github.com/jixoai/keel/internal/storagemount"
)

// sqliteBoardBinding builds the binding a SQLite mount resolves for board.
func sqliteBoardBinding(t *testing.T, path string) boardBinding {
	t.Helper()
	mount := storageengine.MountSpec{
		Name: "local", Engine: storageengine.KindSQLite,
		SQLite: &storageengine.SQLiteSettings{Path: path},
	}
	layout, err := storagemount.NewLayout(mount)
	if err != nil {
		t.Fatalf("NewLayout: %v", err)
	}
	return boardBinding{Mount: mount, Layout: layout}
}

// postgresBoardBinding builds the binding a PostgreSQL mount resolves for board.
func postgresBoardBinding(t *testing.T, dsn, schema string) boardBinding {
	t.Helper()
	mount := storageengine.MountSpec{
		Name: "team-pg", Engine: storageengine.KindPostgres,
		Postgres: &storageengine.PostgresSettings{DSNEnv: "TEAM_DSN", Schema: schema},
	}
	layout, err := storagemount.NewLayout(mount)
	if err != nil {
		t.Fatalf("NewLayout: %v", err)
	}
	return boardBinding{Mount: mount, Layout: layout, DSN: dsn}
}

// TestBoardConfigFromBindingMapping pins the two halves: behaviour comes from
// [modules.board], storage comes from the bound mount.
func TestBoardConfigFromBindingMapping(t *testing.T) {
	sqlite, err := boardConfigFromProject(deploymentconfig.BoardModuleConfig{
		Enabled:         true,
		FileHosts:       []string{" files.example.com ", "files2.example.com"},
		ProviderHosts:   []string{"api.example.com"},
		MaxFileBytes:    10 << 20,
		MaxFiles:        5,
		MaxLinks:        6,
		MaxWebhookBytes: 1 << 20,
		FileTimeout:     15 * time.Second,
		ChannelScan:     30 * time.Second,
	}, sqliteBoardBinding(t, "/tmp/project/board.db"))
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
	// The namespace path is the mount's derived board file, not a module key.
	// Build the expectation with filepath so the assertion holds on Windows
	// (filepath.Clean turns "/tmp/project/board.db" into "\tmp\project\board.db").
	wantBoardFile := filepath.Join(filepath.Dir(filepath.Clean("/tmp/project/board.db")), "board.board.db")
	if sqlite.Options.SQLitePath != wantBoardFile {
		t.Fatalf("sqlite path = %q, want the mount's derived board file %q", sqlite.Options.SQLitePath, wantBoardFile)
	}
	if sqlite.Options.ChannelScanInterval != 30*time.Second {
		t.Fatalf("channel scan = %v", sqlite.Options.ChannelScanInterval)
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

	postgres, err := boardConfigFromProject(deploymentconfig.BoardModuleConfig{Enabled: true},
		postgresBoardBinding(t, "postgres://board/db", "keel_team"))
	if err != nil {
		t.Fatalf("postgres config: %v", err)
	}
	if postgres.Options.Backend != boardintegration.BackendPostgres {
		t.Fatalf("postgres backend = %q", postgres.Options.Backend)
	}
	// The profile comes from the mount; an omitted one is the cluster default.
	if postgres.Options.Profile != boardintegration.ProfileCluster {
		t.Fatalf("postgres profile = %q, want cluster", postgres.Options.Profile)
	}
	// The schema is the mount's derived board schema, and the DSN is the
	// binding's resolved secret.
	if postgres.Options.Schema != "keel_team_board" {
		t.Fatalf("postgres schema = %q, want the mount's derived board schema", postgres.Options.Schema)
	}
	if postgres.Options.DSN != "postgres://board/db" {
		t.Fatal("postgres DSN was not taken from the binding")
	}
	if postgres.Options.SQLitePath != "" || postgres.Options.SQLiteBusyTimeout != 0 {
		t.Fatal("postgres config carries sqlite fields")
	}
}

// TestBoardConfigFromProjectDisabledSkipsValidation pins the disabled path: a
// module that is off is not validated and maps to a disabled config.
func TestBoardConfigFromProjectDisabledSkipsValidation(t *testing.T) {
	cfg, err := boardConfigFromProject(deploymentconfig.BoardModuleConfig{
		Enabled:     false,
		FileHosts:   []string{""},
		MaxFiles:    -1,
		FileTimeout: -time.Second,
	}, boardBinding{})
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

// TestBoardEnabledRequiresAResolvedBinding proves an enabled module cannot be
// mapped without a binding: no silent fallback to the core store.
func TestBoardEnabledRequiresAResolvedBinding(t *testing.T) {
	_, err := boardConfigFromBinding(deploymentconfig.BoardModuleConfig{Enabled: true}, boardBinding{})
	if !errors.Is(err, ErrBoardModuleConfig) {
		t.Fatalf("error = %v, want ErrBoardModuleConfig", err)
	}
	if !strings.Contains(err.Error(), "no storage manager") {
		t.Fatalf("error %q does not explain the missing manager", err)
	}
}

// TestBoardEnabledUndeclaredMountFails proves a binding error is a startup
// failure naming the scope and mount.
func TestBoardEnabledUndeclaredMountFails(t *testing.T) {
	stale := errors.New("storagemount: mount is bound but not configured: scope \"board\" is bound to mount \"gone\"")
	_, err := boardConfigFromBinding(deploymentconfig.BoardModuleConfig{Enabled: true},
		boardBinding{Err: stale})
	if !errors.Is(err, ErrModuleStorage) || !errors.Is(err, stale) {
		t.Fatalf("error = %v, want ErrModuleStorage wrapping the binding error", err)
	}
}

// TestBoardConfigFromProjectValidation covers the module-behaviour refusals and
// the binding shapes that cannot produce options.
func TestBoardConfigFromProjectValidation(t *testing.T) {
	cases := []struct {
		name    string
		cfg     deploymentconfig.BoardModuleConfig
		binding func(*testing.T) boardBinding
		want    error
	}{
		{
			name:    "negative limit",
			cfg:     deploymentconfig.BoardModuleConfig{Enabled: true, MaxFiles: -1},
			binding: func(t *testing.T) boardBinding { return sqliteBoardBinding(t, "/tmp/board.db") },
			want:    ErrBoardModuleConfig,
		},
		{
			name:    "negative timeout",
			cfg:     deploymentconfig.BoardModuleConfig{Enabled: true, FileTimeout: -time.Second},
			binding: func(t *testing.T) boardBinding { return sqliteBoardBinding(t, "/tmp/board.db") },
			want:    ErrBoardModuleConfig,
		},
		{
			name:    "empty file host",
			cfg:     deploymentconfig.BoardModuleConfig{Enabled: true, FileHosts: []string{" "}},
			binding: func(t *testing.T) boardBinding { return sqliteBoardBinding(t, "/tmp/board.db") },
			want:    ErrBoardModuleConfig,
		},
		{
			name:    "empty provider host",
			cfg:     deploymentconfig.BoardModuleConfig{Enabled: true, ProviderHosts: []string{""}},
			binding: func(t *testing.T) boardBinding { return sqliteBoardBinding(t, "/tmp/board.db") },
			want:    ErrBoardModuleConfig,
		},
		{
			name: "postgres mount without a resolved dsn",
			cfg:  deploymentconfig.BoardModuleConfig{Enabled: true},
			binding: func(t *testing.T) boardBinding {
				return postgresBoardBinding(t, "", "keel_team")
			},
			want: ErrBoardModuleConfig,
		},
		{
			name: "sqlite mount with a sub-millisecond busy timeout",
			cfg:  deploymentconfig.BoardModuleConfig{Enabled: true},
			binding: func(t *testing.T) boardBinding {
				mount := storageengine.MountSpec{
					Name: "local", Engine: storageengine.KindSQLite,
					SQLite: &storageengine.SQLiteSettings{
						Path: "/tmp/board.db", BusyTimeout: 500 * time.Microsecond,
					},
				}
				layout, err := storagemount.NewLayout(mount)
				if err != nil {
					t.Fatalf("NewLayout: %v", err)
				}
				return boardBinding{Mount: mount, Layout: layout}
			},
			want: boardintegration.ErrInvalidStorageConfig,
		},
		{
			name: "postgres mount with an unknown profile",
			cfg:  deploymentconfig.BoardModuleConfig{Enabled: true},
			binding: func(t *testing.T) boardBinding {
				// Build the spec directly: the engine validator would refuse "ha",
				// and this test pins the mapper's own defence.
				mount := storageengine.MountSpec{
					Name: "team-pg", Engine: storageengine.KindPostgres,
					Postgres: &storageengine.PostgresSettings{DSNEnv: "TEAM_DSN", Schema: "keel_team", Profile: "ha"},
				}
				layout, err := storagemount.NewLayout(storageengine.MountSpec{
					Name: "team-pg", Engine: storageengine.KindPostgres,
					Postgres: &storageengine.PostgresSettings{DSNEnv: "TEAM_DSN", Schema: "keel_team"},
				})
				if err != nil {
					t.Fatalf("NewLayout: %v", err)
				}
				return boardBinding{Mount: mount, Layout: layout, DSN: "postgres://board/db"}
			},
			want: ErrBoardModuleConfig,
		},
		{
			name: "binding for an unknown engine",
			cfg:  deploymentconfig.BoardModuleConfig{Enabled: true},
			binding: func(t *testing.T) boardBinding {
				return boardBinding{Mount: storageengine.MountSpec{Name: "x", Engine: "mysql"}}
			},
			want: ErrBoardModuleConfig,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			cfg, err := boardConfigFromProject(test.cfg, test.binding(t))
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
// KEEL_BOARD_* variable and proves the binding and module table win.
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
		Enabled:       true,
		FileHosts:     []string{"project.example.com"},
		ProviderHosts: []string{"project-api.example.com"},
		MaxFiles:      3,
	}, sqliteBoardBinding(t, "/project/board.db"))
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	wantEnvBoardFile := filepath.Join(filepath.Dir(filepath.Clean("/project/board.db")), "board.board.db")
	if cfg.Options.Backend != boardintegration.BackendSQLite ||
		cfg.Options.SQLitePath != wantEnvBoardFile ||
		cfg.Options.Schema != "" || cfg.Options.DSN != "" {
		t.Fatalf("environment leaked into the project mapping: %+v", cfg.Options)
	}
	if want := []string{"project.example.com"}; !reflect.DeepEqual(cfg.Options.FileHosts, want) {
		t.Fatalf("file hosts = %v, want %v", cfg.Options.FileHosts, want)
	}
	if cfg.Options.MaxFiles != 3 || cfg.Options.MaxFileBytes != 0 {
		t.Fatalf("limits = %d/%d, want 3/0", cfg.Options.MaxFiles, cfg.Options.MaxFileBytes)
	}

	disabled, err := boardConfigFromProject(deploymentconfig.BoardModuleConfig{Enabled: false}, boardBinding{})
	if err != nil {
		t.Fatalf("disabled config: %v", err)
	}
	if disabled.Enabled {
		t.Fatal("KEEL_BOARD_ENABLED=1 enabled a disabled project table")
	}
}

// TestBoardDisabledOpensNoStorage proves a disabled module creates no file and
// opens no mount, even when a mount is bound to it.
func TestBoardDisabledOpensNoStorage(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	binding := sqliteBoardBinding(t, filepath.Join(dir, "board.db"))
	cfg, err := boardConfigFromProject(deploymentconfig.BoardModuleConfig{Enabled: false}, binding)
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

// TestBoardUnsafeSchemaFailsBeforeOpen proves an unsafe schema in the BINDING is
// refused by the layout, before boardintegration can create a schema or table.
func TestBoardUnsafeSchemaFailsBeforeOpen(t *testing.T) {
	for name, schema := range map[string]string{
		"public":      "public",
		"pg_catalog":  "PG_CATALOG",
		"too long":    strings.Repeat("a", 64),
		"information": "information_schema",
		"toast":       "pg_toast",
	} {
		t.Run(name, func(t *testing.T) {
			// A namespaces override is checked by the layout; an unsafe one must
			// never reach an adapter.
			mount := storageengine.MountSpec{
				Name: "team-pg", Engine: storageengine.KindPostgres,
				Postgres:   &storageengine.PostgresSettings{DSNEnv: "TEAM_DSN"},
				Namespaces: map[string]string{storageengine.ScopeBoard: schema},
			}
			if _, err := storagemount.NewLayout(mount); err == nil {
				t.Fatalf("layout accepted unsafe board schema %q", schema)
			}
		})
	}
}
