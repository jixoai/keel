package boardintegration

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	boardstorage "github.com/jixoai/keel-board/storage"
)

// TestResolveStorageOptions pins the backend rules: an empty backend is
// inferred only from a recognized DSN scheme or SQLite path; no storage config
// is ErrNotConfigured, never PostgreSQL. PostgreSQL behavior for an existing
// postgres:// DSN is unchanged.
func TestResolveStorageOptions(t *testing.T) {
	cases := []struct {
		name        string
		options     Options
		want        storageSelection
		errIs       error
		errContains string
		fail        bool
	}{
		{
			name:    "postgres inferred from dsn scheme",
			options: Options{DSN: "postgres://user@host/db"},
			want: storageSelection{
				backend: BackendPostgres, profile: ProfileCluster, dsn: "postgres://user@host/db",
			},
		},
		{
			name:    "postgresql inferred from dsn scheme",
			options: Options{DSN: "postgresql://user@host/db"},
			want: storageSelection{
				backend: BackendPostgres, profile: ProfileCluster, dsn: "postgresql://user@host/db",
			},
		},
		{
			name:    "postgres explicit single allowed",
			options: Options{Backend: BackendPostgres, Profile: ProfileSingle, DSN: "postgres://user@host/db"},
			want: storageSelection{
				backend: BackendPostgres, profile: ProfileSingle, dsn: "postgres://user@host/db",
			},
		},
		{
			name:    "sqlite inferred from sqlite dsn",
			options: Options{DSN: "sqlite:/tmp/board.db"},
			want: storageSelection{
				backend: BackendSQLite, profile: ProfileCluster, sqlitePath: "/tmp/board.db",
			},
		},
		{
			name:    "sqlite inferred from file dsn",
			options: Options{DSN: "file:/tmp/board.db"},
			want: storageSelection{
				backend: BackendSQLite, profile: ProfileCluster, sqlitePath: "/tmp/board.db",
			},
		},
		{
			name:    "sqlite inferred from plain path dsn",
			options: Options{DSN: "/tmp/board.db"},
			want: storageSelection{
				backend: BackendSQLite, profile: ProfileCluster, sqlitePath: "/tmp/board.db",
			},
		},
		{
			name:    "sqlite inferred from SQLitePath",
			options: Options{SQLitePath: "/tmp/board.db"},
			want: storageSelection{
				backend: BackendSQLite, profile: ProfileCluster, sqlitePath: "/tmp/board.db",
			},
		},
		{
			name:    "sqlite single explicit",
			options: Options{Backend: BackendSQLite, Profile: ProfileSingle, SQLitePath: "/tmp/board.db"},
			want: storageSelection{
				backend: BackendSQLite, profile: ProfileSingle, sqlitePath: "/tmp/board.db",
			},
		},
		{
			name:    "sqlite single with sqlite dsn",
			options: Options{Backend: BackendSQLite, Profile: ProfileSingle, DSN: "sqlite:/tmp/board.db"},
			want: storageSelection{
				backend: BackendSQLite, profile: ProfileSingle, sqlitePath: "/tmp/board.db",
			},
		},
		{
			name:    "sqlite busy timeout carries",
			options: Options{Backend: BackendSQLite, Profile: ProfileSingle, SQLitePath: "/tmp/board.db", SQLiteBusyTimeout: 3 * time.Second},
			want: storageSelection{
				backend: BackendSQLite, profile: ProfileSingle, sqlitePath: "/tmp/board.db", sqliteBusyTimeout: 3 * time.Second,
			},
		},
		{name: "no storage config", options: Options{}, errIs: ErrNotConfigured},
		{name: "unknown backend", options: Options{Backend: "duckdb", DSN: "duckdb://x"}, fail: true},
		{name: "unknown profile", options: Options{DSN: "postgres://x", Profile: "ha"}, fail: true},
		{name: "unknown dsn without backend", options: Options{DSN: "host=localhost dbname=keel"}, fail: true},
		{name: "ambiguous bare token without backend", options: Options{DSN: "board"}, fail: true},
		{name: "sqlite url form", options: Options{DSN: "sqlite:///tmp/board.db"}, fail: true, errContains: "not a :// URL"},
		{name: "sqlite query parameters", options: Options{DSN: "sqlite:/tmp/board.db?mode=ro"}, fail: true, errContains: "fragment or query"},
		{name: "sqlite with postgres dsn", options: Options{Backend: BackendSQLite, Profile: ProfileSingle, DSN: "postgres://x"}, fail: true, errContains: "PostgreSQL DSN is refused"},
		{name: "postgres backend with sqlite dsn", options: Options{Backend: BackendPostgres, DSN: "sqlite:/tmp/board.db"}, fail: true, errContains: "postgres://"},
		{name: "sqlite with schema", options: Options{Backend: BackendSQLite, Profile: ProfileSingle, Schema: "board", SQLitePath: "/tmp/board.db"}, fail: true},
		{name: "sqlite inferred dsn with schema", options: Options{DSN: "sqlite:/tmp/board.db", Schema: "board"}, fail: true},
		{name: "sqlite without path", options: Options{Backend: BackendSQLite, Profile: ProfileSingle}, fail: true},
		{name: "sqlite negative busy timeout", options: Options{Backend: BackendSQLite, Profile: ProfileSingle, SQLitePath: "/tmp/board.db", SQLiteBusyTimeout: -time.Second}, fail: true},
		{name: "sqlite sub-millisecond busy timeout", options: Options{Backend: BackendSQLite, Profile: ProfileSingle, SQLitePath: "/tmp/board.db", SQLiteBusyTimeout: 500 * time.Microsecond}, fail: true, errContains: "at least 1ms"},
		{name: "both dsn and path without backend", options: Options{DSN: "postgres://x", SQLitePath: "/tmp/board.db"}, fail: true},
		{name: "postgres with sqlite path", options: Options{Backend: BackendPostgres, DSN: "postgres://x", SQLitePath: "/tmp/board.db"}, fail: true},
		{name: "postgres with sqlite busy timeout", options: Options{DSN: "postgres://x", SQLiteBusyTimeout: time.Second}, fail: true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got, err := resolveStorageOptions(test.options)
			if test.errIs != nil {
				if !errors.Is(err, test.errIs) {
					t.Fatalf("resolveStorageOptions(%+v) error = %v, want %v", test.options, err, test.errIs)
				}
				return
			}
			if test.fail {
				if err == nil {
					t.Fatalf("resolveStorageOptions(%+v) was accepted", test.options)
				}
				if test.errContains != "" && !strings.Contains(err.Error(), test.errContains) {
					t.Fatalf("error = %v, want %q", err, test.errContains)
				}
				return
			}
			if err != nil {
				t.Fatalf("resolveStorageOptions: %v", err)
			}
			if got.backend != test.want.backend || got.profile != test.want.profile ||
				got.dsn != test.want.dsn || got.sqlitePath != test.want.sqlitePath ||
				got.sqliteBusyTimeout != test.want.sqliteBusyTimeout {
				t.Fatalf("selection = %+v, want %+v", got, test.want)
			}
		})
	}
}

// TestNewWithoutStorageIsNotConfigured is the P1 regression: the constructor
// must not turn an empty Options into a PostgreSQL attempt. A host treats this
// sentinel as a disabled board.
func TestNewWithoutStorageIsNotConfigured(t *testing.T) {
	_, err := New(context.Background(), Options{})
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("New(Options{}) error = %v, want ErrNotConfigured", err)
	}
}

// TestRequireCapabilitiesProfile is the profile contract without any adapter:
// cluster needs cross-process leases, single does not, and every durable
// profile needs durable rows plus adapter-owned migrations.
func TestRequireCapabilitiesProfile(t *testing.T) {
	sqliteCaps := boardstorage.Capabilities{Durable: true, Migrations: true}
	if err := requireCapabilities(sqliteCaps, ProfileSingle); err != nil {
		t.Fatalf("single profile with SQLite capabilities: %v", err)
	}
	err := requireCapabilities(sqliteCaps, ProfileCluster)
	if !errors.Is(err, boardstorage.ErrUnsupported) {
		t.Fatalf("cluster/SQLite error = %v, want ErrUnsupported", err)
	}
	if !strings.Contains(err.Error(), string(boardstorage.CrossProcessLeases)) {
		t.Fatalf("cluster/SQLite error = %v, want the missing capability named", err)
	}
	postgresCaps := boardstorage.Capabilities{Durable: true, Migrations: true, CrossProcessLeases: true}
	if err := requireCapabilities(postgresCaps, ProfileCluster); err != nil {
		t.Fatalf("cluster profile with PostgreSQL capabilities: %v", err)
	}
	memoryCaps := boardstorage.Capabilities{}
	if err := requireCapabilities(memoryCaps, ProfileSingle); !errors.Is(err, boardstorage.ErrUnsupported) {
		t.Fatalf("non-durable single profile error = %v, want ErrUnsupported", err)
	}
	if err := requireCapabilities(memoryCaps, ProfileCluster); !errors.Is(err, boardstorage.ErrUnsupported) {
		t.Fatalf("non-durable cluster profile error = %v, want ErrUnsupported", err)
	}
}

// TestNewRefusesSQLiteClusterBeforeFile is the fail-closed assembly: the
// refusal happens before Access validation, before the adapter is opened and
// before any SQLite file is created. The specific missing capability differs
// by build (cross-process leases when the adapter is compiled in; the
// build-tag refusal otherwise), but both wrap ErrUnsupported.
func TestNewRefusesSQLiteClusterBeforeFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cluster-refused.db")
	_, err := New(context.Background(), Options{
		Backend: BackendSQLite, Profile: ProfileCluster, SQLitePath: path,
	})
	if !errors.Is(err, ErrUnsupported) {
		t.Fatalf("cluster/SQLite New error = %v, want ErrUnsupported", err)
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("cluster/SQLite created the database file: stat err = %v", statErr)
	}
}

// TestNewRefusesUnknownBackend keeps an unknown dialect from falling back to
// PostgreSQL or SQLite.
func TestNewRefusesUnknownBackend(t *testing.T) {
	_, err := New(context.Background(), Options{Backend: "duckdb", DSN: "duckdb://x"})
	if err == nil || !strings.Contains(err.Error(), "unknown board storage backend") {
		t.Fatalf("unknown backend error = %v", err)
	}
}
