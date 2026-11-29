package main

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jixoai/keel/internal/boardintegration"
)

// TestBoardBackendEnv pins the explicit board storage selection exposed to
// keel serve: PostgreSQL is the default, SQLite needs its path, and
// PostgreSQL-only settings are refused rather than ignored.
func TestBoardBackendEnv(t *testing.T) {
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
		wantPath    string
		wantBusy    time.Duration
		fail        bool
	}{
		{name: "default is postgres", wantBackend: boardintegration.BackendPostgres},
		{name: "explicit postgres single", backend: "postgres", profile: "single",
			wantBackend: boardintegration.BackendPostgres, wantProfile: boardintegration.ProfileSingle},
		{name: "sqlite single", backend: "sqlite", profile: "single", path: "/tmp/board.db", busy: "250ms",
			wantBackend: boardintegration.BackendSQLite, wantProfile: boardintegration.ProfileSingle,
			wantPath: "/tmp/board.db", wantBusy: 250 * time.Millisecond},
		{name: "sqlite profile omitted", backend: "SQLite", path: "/tmp/board.db",
			wantBackend: boardintegration.BackendSQLite, wantPath: "/tmp/board.db"},
		{name: "unknown backend", backend: "duckdb", fail: true},
		{name: "unknown profile", backend: "postgres", profile: "ha", fail: true},
		{name: "sqlite without path", backend: "sqlite", profile: "single", fail: true},
		{name: "sqlite with postgres dsn", backend: "sqlite", profile: "single", path: "/tmp/board.db", dsn: "postgres://x", fail: true},
		{name: "sqlite with schema", backend: "sqlite", profile: "single", path: "/tmp/board.db", schema: "board", fail: true},
		{name: "postgres with sqlite path", backend: "postgres", path: "/tmp/board.db", fail: true},
		{name: "postgres with sqlite busy", backend: "postgres", busy: "1s", fail: true},
		{name: "sqlite invalid busy", backend: "sqlite", profile: "single", path: "/tmp/board.db", busy: "soon", fail: true},
		{name: "sqlite negative busy", backend: "sqlite", profile: "single", path: "/tmp/board.db", busy: "-1s", fail: true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("KEEL_BOARD_BACKEND", test.backend)
			t.Setenv("KEEL_BOARD_PROFILE", test.profile)
			t.Setenv("KEEL_BOARD_SQLITE_PATH", test.path)
			t.Setenv("KEEL_BOARD_DSN", test.dsn)
			t.Setenv("KEEL_BOARD_SCHEMA", test.schema)
			t.Setenv("KEEL_BOARD_SQLITE_BUSY_TIMEOUT", test.busy)
			backend, profile, path, busy, err := boardBackendEnv()
			if test.fail {
				if err == nil {
					t.Fatalf("backend=%q profile=%q path=%q dsn=%q schema=%q busy=%q was accepted",
						test.backend, test.profile, test.path, test.dsn, test.schema, test.busy)
				}
				return
			}
			if err != nil {
				t.Fatalf("boardBackendEnv: %v", err)
			}
			if backend != test.wantBackend || profile != test.wantProfile || path != test.wantPath || busy != test.wantBusy {
				t.Fatalf("selection = %s/%s/%q/%v, want %s/%s/%q/%v",
					backend, profile, path, busy, test.wantBackend, test.wantProfile, test.wantPath, test.wantBusy)
			}
		})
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
