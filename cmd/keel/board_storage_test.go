package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/boardintegration"
)

// TestBoardStorageConfigFromEnv pins the environment mapping. It never chooses
// a backend: an empty Backend is resolved from the DSN scheme or SQLite path by
// boardintegration.New, and no source at all keeps the board disabled.
func TestBoardStorageConfigFromEnv(t *testing.T) {
	cases := []struct {
		name        string
		backend     string
		profile     string
		path        string
		dsn         string
		schema      string
		busy        string
		wantBackend boardintegration.Backend
		wantProfile boardintegration.Profile
		wantDSN     string
		wantPath    string
		wantBusy    time.Duration
		errContains string
		fail        bool
	}{
		{
			name: "no source at all",
		},
		{
			name: "board postgres dsn", dsn: "postgres://board/db",
			wantDSN: "postgres://board/db",
		},
		{
			name: "explicit postgres single", backend: "postgres", profile: "single", dsn: "postgres://board/db",
			wantBackend: boardintegration.BackendPostgres, wantProfile: boardintegration.ProfileSingle,
			wantDSN: "postgres://board/db",
		},
		{
			name: "board sqlite dsn is inferred later", dsn: "sqlite:/tmp/board.db",
			wantDSN: "sqlite:/tmp/board.db",
		},
		{
			name: "sqlite single", backend: "sqlite", profile: "single", path: "/tmp/board.db", busy: "250ms",
			wantBackend: boardintegration.BackendSQLite, wantProfile: boardintegration.ProfileSingle,
			wantPath: "/tmp/board.db", wantBusy: 250 * time.Millisecond,
		},
		{
			name: "sqlite path", backend: "SQLite", path: "/tmp/board.db",
			wantBackend: boardintegration.BackendSQLite, wantPath: "/tmp/board.db",
		},
		{
			name: "sqlite dedicated dsn", backend: "sqlite", profile: "single", dsn: "sqlite:/tmp/board.db",
			wantBackend: boardintegration.BackendSQLite, wantProfile: boardintegration.ProfileSingle,
			wantDSN: "sqlite:/tmp/board.db",
		},
		{name: "unknown backend", backend: "duckdb", errContains: "KEEL_BOARD_BACKEND", fail: true},
		{name: "unknown profile", backend: "postgres", profile: "ha", errContains: "KEEL_BOARD_PROFILE", fail: true},
		{name: "invalid busy", backend: "sqlite", profile: "single", path: "/tmp/board.db", busy: "soon", errContains: "KEEL_BOARD_SQLITE_BUSY_TIMEOUT", fail: true},
		{name: "negative busy", backend: "sqlite", profile: "single", path: "/tmp/board.db", busy: "-1s", errContains: "KEEL_BOARD_SQLITE_BUSY_TIMEOUT", fail: true},
		{name: "sub-millisecond busy", backend: "sqlite", profile: "single", path: "/tmp/board.db", busy: "500us", errContains: "KEEL_BOARD_SQLITE_BUSY_TIMEOUT", fail: true},
		{name: "fractional-millisecond busy", backend: "sqlite", profile: "single", path: "/tmp/board.db", busy: "1500us", errContains: "KEEL_BOARD_SQLITE_BUSY_TIMEOUT", fail: true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("KEEL_BOARD_BACKEND", test.backend)
			t.Setenv("KEEL_BOARD_PROFILE", test.profile)
			t.Setenv("KEEL_BOARD_SQLITE_PATH", test.path)
			t.Setenv("KEEL_BOARD_DSN", test.dsn)
			t.Setenv("KEEL_BOARD_SCHEMA", test.schema)
			t.Setenv("KEEL_BOARD_SQLITE_BUSY_TIMEOUT", test.busy)
			cfg, err := boardStorageConfigFromEnv()
			if test.fail {
				if err == nil {
					t.Fatalf("backend=%q profile=%q path=%q dsn=%q schema=%q busy=%q was accepted",
						test.backend, test.profile, test.path, test.dsn, test.schema, test.busy)
				}
				if !errors.Is(err, boardintegration.ErrInvalidStorageConfig) {
					t.Fatalf("error = %v, want ErrInvalidStorageConfig", err)
				}
				if test.errContains != "" && !strings.Contains(err.Error(), test.errContains) {
					t.Fatalf("error = %v, want %q", err, test.errContains)
				}
				return
			}
			if err != nil {
				t.Fatalf("boardStorageConfigFromEnv: %v", err)
			}
			if cfg.Backend != test.wantBackend || cfg.Profile != test.wantProfile ||
				cfg.DSN != test.wantDSN || cfg.SQLitePath != test.wantPath ||
				cfg.SQLiteBusyTimeout != test.wantBusy {
				t.Fatalf("config = %+v, want backend=%s profile=%s dsn=%q path=%q busy=%v",
					cfg, test.wantBackend, test.wantProfile, test.wantDSN, test.wantPath, test.wantBusy)
			}
		})
	}
}

// TestBoardEnabledWithOnlyKeelDSNIsDisabled is the P1 wiring behavior: a
// non-empty keel DSN is not a board source, so the mount stays disabled instead
// of inheriting PostgreSQL.
func TestBoardEnabledWithOnlyKeelDSNIsDisabled(t *testing.T) {
	t.Setenv("KEEL_BOARD_ENABLED", "1")
	t.Setenv("KEEL_BOARD_BACKEND", "")
	t.Setenv("KEEL_BOARD_PROFILE", "")
	t.Setenv("KEEL_BOARD_DSN", "")
	t.Setenv("KEEL_BOARD_SQLITE_PATH", "")
	t.Setenv("KEEL_BOARD_SCHEMA", "")
	wiring, err := newBoardWiringWithOptions(context.Background(), "postgres://keel/db", uuid.Nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("newBoardWiringWithOptions: %v", err)
	}
	if wiring.Surface != nil {
		t.Fatal("an enabled board with no storage opened a surface")
	}
}

// TestBoardDefaultOffIgnoresBackendEnv keeps a disabled deployment from
// validating (or opening) a backend it never mounts.
func TestBoardDefaultOffIgnoresBackendEnv(t *testing.T) {
	t.Setenv("KEEL_BOARD_ENABLED", "")
	t.Setenv("KEEL_BOARD_BACKEND", "duckdb")
	wiring, err := newBoardWiring(context.Background(), "", uuid.Nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("newBoardWiring: %v", err)
	}
	if wiring.Surface != nil {
		t.Fatal("a disabled deployment opened a board surface")
	}
}
