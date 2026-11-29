package main

import (
	"context"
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
		keelDSN     string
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
		fail        bool
	}{
		{
			name: "keel dsn is the only source", keelDSN: "postgres://keel/db",
			wantDSN: "postgres://keel/db",
		},
		{
			name: "no source at all",
		},
		{
			name: "explicit postgres single", keelDSN: "postgres://keel/db", backend: "postgres", profile: "single",
			wantBackend: boardintegration.BackendPostgres, wantProfile: boardintegration.ProfileSingle,
			wantDSN: "postgres://keel/db",
		},
		{
			name: "dedicated postgres dsn wins", keelDSN: "postgres://keel/db", dsn: "postgres://board/db",
			wantDSN: "postgres://board/db",
		},
		{
			name: "dedicated sqlite dsn is inferred later", keelDSN: "postgres://keel/db", dsn: "sqlite:/tmp/board.db",
			wantDSN: "sqlite:/tmp/board.db",
		},
		{
			name: "sqlite single", keelDSN: "postgres://keel/db", backend: "sqlite", profile: "single", path: "/tmp/board.db", busy: "250ms",
			wantBackend: boardintegration.BackendSQLite, wantProfile: boardintegration.ProfileSingle,
			wantPath: "/tmp/board.db", wantBusy: 250 * time.Millisecond,
		},
		{
			name: "sqlite does not inherit keel dsn", keelDSN: "postgres://keel/db", backend: "SQLite", path: "/tmp/board.db",
			wantBackend: boardintegration.BackendSQLite, wantPath: "/tmp/board.db",
		},
		{
			name: "sqlite dedicated dsn", backend: "sqlite", profile: "single", dsn: "sqlite:/tmp/board.db",
			wantBackend: boardintegration.BackendSQLite, wantProfile: boardintegration.ProfileSingle,
			wantDSN: "sqlite:/tmp/board.db",
		},
		{name: "unknown backend", backend: "duckdb", fail: true},
		{name: "unknown profile", backend: "postgres", profile: "ha", fail: true},
		{name: "invalid busy", backend: "sqlite", profile: "single", path: "/tmp/board.db", busy: "soon", fail: true},
		{name: "negative busy", backend: "sqlite", profile: "single", path: "/tmp/board.db", busy: "-1s", fail: true},
		{name: "sub-millisecond busy", backend: "sqlite", profile: "single", path: "/tmp/board.db", busy: "500us", fail: true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("KEEL_BOARD_BACKEND", test.backend)
			t.Setenv("KEEL_BOARD_PROFILE", test.profile)
			t.Setenv("KEEL_BOARD_SQLITE_PATH", test.path)
			t.Setenv("KEEL_BOARD_DSN", test.dsn)
			t.Setenv("KEEL_BOARD_SCHEMA", test.schema)
			t.Setenv("KEEL_BOARD_SQLITE_BUSY_TIMEOUT", test.busy)
			cfg, err := boardStorageConfigFromEnv(test.keelDSN)
			if test.fail {
				if err == nil {
					t.Fatalf("backend=%q profile=%q path=%q dsn=%q schema=%q busy=%q was accepted",
						test.backend, test.profile, test.path, test.dsn, test.schema, test.busy)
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

// TestBoardEnabledWithoutStorageIsDisabled is the P1 wiring behavior: opting in
// with no board DSN/backend leaves the routes disabled instead of guessing
// PostgreSQL.
func TestBoardEnabledWithoutStorageIsDisabled(t *testing.T) {
	t.Setenv("KEEL_BOARD_ENABLED", "1")
	t.Setenv("KEEL_BOARD_BACKEND", "")
	t.Setenv("KEEL_BOARD_PROFILE", "")
	t.Setenv("KEEL_BOARD_DSN", "")
	t.Setenv("KEEL_BOARD_SQLITE_PATH", "")
	t.Setenv("KEEL_BOARD_SCHEMA", "")
	wiring, err := newBoardWiring(context.Background(), "", uuid.Nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("newBoardWiring: %v", err)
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
