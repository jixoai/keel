package boardintegration

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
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
			name:    "postgres inferred from libpq keyword dsn",
			options: Options{DSN: "host=/var/run/postgresql dbname=keel"},
			want: storageSelection{
				backend: BackendPostgres, profile: ProfileCluster, dsn: "host=/var/run/postgresql dbname=keel",
			},
		},
		{
			name:    "postgres inferred from pgxpool keyword dsn",
			options: Options{DSN: "pool_max_conns=10 host=/tmp dbname=keel"},
			want: storageSelection{
				backend: BackendPostgres, profile: ProfileCluster, dsn: "pool_max_conns=10 host=/tmp dbname=keel",
			},
		},
		{
			name:    "postgres inferred from pgx statement cache keyword",
			options: Options{DSN: "statement_cache_capacity=100 host=localhost dbname=keel"},
			want: storageSelection{
				backend: BackendPostgres, profile: ProfileCluster, dsn: "statement_cache_capacity=100 host=localhost dbname=keel",
			},
		},
		{
			name:    "postgres inferred from database keyword",
			options: Options{DSN: "database=keel host=/tmp"},
			want: storageSelection{
				backend: BackendPostgres, profile: ProfileCluster, dsn: "database=keel host=/tmp",
			},
		},
		{
			name:    "postgres inferred from keyword dsn with password",
			options: Options{DSN: "host=localhost dbname=keel password=s3cret"},
			want: storageSelection{
				backend: BackendPostgres, profile: ProfileCluster, dsn: "host=localhost dbname=keel password=s3cret",
			},
		},
		{
			name:    "postgres explicit keyword dsn",
			options: Options{Backend: BackendPostgres, Profile: ProfileSingle, DSN: "host=localhost dbname=keel"},
			want: storageSelection{
				backend: BackendPostgres, profile: ProfileSingle, dsn: "host=localhost dbname=keel",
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
			name:    "sqlite inferred from sqlite dsn with equals",
			options: Options{DSN: "sqlite:/tmp/a=b.db"},
			want: storageSelection{
				backend: BackendSQLite, profile: ProfileCluster, sqlitePath: "/tmp/a=b.db",
			},
		},
		{
			name:    "sqlite inferred from sqlite dsn with whitespace",
			options: Options{DSN: "sqlite:/tmp/a b.db"},
			want: storageSelection{
				backend: BackendSQLite, profile: ProfileCluster, sqlitePath: "/tmp/a b.db",
			},
		},
		{
			name:    "sqlite inferred from file dsn with equals",
			options: Options{DSN: "file:/tmp/a=b.db"},
			want: storageSelection{
				backend: BackendSQLite, profile: ProfileCluster, sqlitePath: "/tmp/a=b.db",
			},
		},
		{
			name:    "sqlite inferred from file dsn with whitespace",
			options: Options{DSN: "file:/tmp/a b.db"},
			want: storageSelection{
				backend: BackendSQLite, profile: ProfileCluster, sqlitePath: "/tmp/a b.db",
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
			name:    "sqlite scheme allows an equals in the path",
			options: Options{Backend: BackendSQLite, Profile: ProfileSingle, DSN: "sqlite:/tmp/a=b.db"},
			want: storageSelection{
				backend: BackendSQLite, profile: ProfileSingle, sqlitePath: "/tmp/a=b.db",
			},
		},
		{
			name:    "sqlite scheme allows whitespace in the path",
			options: Options{Backend: BackendSQLite, Profile: ProfileSingle, DSN: "sqlite:/tmp/a b.db"},
			want: storageSelection{
				backend: BackendSQLite, profile: ProfileSingle, sqlitePath: "/tmp/a b.db",
			},
		},
		{
			name:    "sqlite path named memory is a file",
			options: Options{Backend: BackendSQLite, Profile: ProfileSingle, DSN: "sqlite:/tmp/:memory:"},
			want: storageSelection{
				backend: BackendSQLite, profile: ProfileSingle, sqlitePath: "/tmp/:memory:",
			},
		},
		{
			name:    "sqlite whole-millisecond busy timeout carries",
			options: Options{Backend: BackendSQLite, Profile: ProfileSingle, SQLitePath: "/tmp/board.db", SQLiteBusyTimeout: 2 * time.Millisecond},
			want: storageSelection{
				backend: BackendSQLite, profile: ProfileSingle, sqlitePath: "/tmp/board.db", sqliteBusyTimeout: 2 * time.Millisecond,
			},
		},
		{name: "no storage config", options: Options{}, errIs: ErrNotConfigured},
		{name: "unknown backend", options: Options{Backend: "duckdb", DSN: "duckdb://x"}, errIs: ErrInvalidStorageConfig},
		{name: "unknown profile", options: Options{DSN: "postgres://x", Profile: "ha"}, errIs: ErrInvalidStorageConfig},
		{name: "unknown dsn scheme", options: Options{DSN: "duckdb://x"}, errIs: ErrInvalidStorageConfig},
		{name: "ambiguous bare token without backend", options: Options{DSN: "board"}, errIs: ErrInvalidStorageConfig},
		{name: "unknown keyword pair is not PostgreSQL", options: Options{DSN: "a=b.db"}, errIs: ErrInvalidStorageConfig, errContains: "plain SQLite path"},
		{name: "unknown keyword token is not PostgreSQL", options: Options{DSN: "foo=bar"}, errIs: ErrInvalidStorageConfig},
		{name: "unknown keyword pair explicit postgres", options: Options{Backend: BackendPostgres, DSN: "foo=bar"}, errIs: ErrInvalidStorageConfig},
		{name: "sqlite url form", options: Options{DSN: "sqlite:///tmp/board.db"}, errIs: ErrInvalidStorageConfig, errContains: "not a :// URL"},
		{name: "sqlite empty scheme path", options: Options{DSN: "sqlite:"}, errIs: ErrInvalidStorageConfig, errContains: "file path"},
		{name: "sqlite NUL scheme path", options: Options{DSN: "sqlite:/tmp/a\x00b.db"}, errIs: ErrInvalidStorageConfig, errContains: "NUL"},
		{name: "sqlite trailing separator", options: Options{DSN: "sqlite:/tmp/board/"}, errIs: ErrInvalidStorageConfig, errContains: "directory separator"},
		{name: "sqlite memory target", options: Options{DSN: "sqlite::memory:"}, errIs: ErrInvalidStorageConfig, errContains: ":memory:"},
		{name: "SQLitePath memory target", options: Options{Backend: BackendSQLite, Profile: ProfileSingle, SQLitePath: ":memory:"}, errIs: ErrInvalidStorageConfig, errContains: ":memory:"},
		{name: "sqlite query parameters", options: Options{DSN: "sqlite:/tmp/board.db?mode=ro"}, errIs: ErrInvalidStorageConfig, errContains: "fragment or query"},
		{name: "plain path with equals", options: Options{DSN: "/tmp/a=b.db"}, errIs: ErrInvalidStorageConfig, errContains: "plain SQLite path"},
		{name: "plain path with whitespace", options: Options{DSN: "/tmp/my board.db"}, errIs: ErrInvalidStorageConfig, errContains: "whitespace"},
		{name: "plain path with query marker", options: Options{DSN: "/tmp/a?b.db"}, errIs: ErrInvalidStorageConfig, errContains: "plain SQLite path"},
		{name: "SQLitePath with equals", options: Options{Backend: BackendSQLite, Profile: ProfileSingle, SQLitePath: "/tmp/a=b.db"}, errIs: ErrInvalidStorageConfig, errContains: "SQLitePath"},
		{name: "SQLitePath with whitespace", options: Options{Backend: BackendSQLite, Profile: ProfileSingle, SQLitePath: "/tmp/my board.db"}, errIs: ErrInvalidStorageConfig, errContains: "SQLitePath"},
		{name: "SQLitePath with fragment", options: Options{Backend: BackendSQLite, Profile: ProfileSingle, SQLitePath: "/tmp/a#b.db"}, errIs: ErrInvalidStorageConfig, errContains: "SQLitePath"},
		{name: "SQLitePath as URL", options: Options{Backend: BackendSQLite, Profile: ProfileSingle, SQLitePath: "postgres://x"}, errIs: ErrInvalidStorageConfig, errContains: "not a URL"},
		{name: "sqlite with postgres dsn", options: Options{Backend: BackendSQLite, Profile: ProfileSingle, DSN: "postgres://x"}, errIs: ErrMixedStorageSources},
		{name: "sqlite with keyword dsn", options: Options{Backend: BackendSQLite, Profile: ProfileSingle, DSN: "host=localhost dbname=keel"}, errIs: ErrMixedStorageSources},
		{name: "postgres backend with sqlite dsn", options: Options{Backend: BackendPostgres, DSN: "sqlite:/tmp/board.db"}, errIs: ErrMixedStorageSources},
		{name: "postgres backend with plain sqlite path", options: Options{Backend: BackendPostgres, DSN: "/tmp/board.db"}, errIs: ErrMixedStorageSources},
		{name: "sqlite with schema", options: Options{Backend: BackendSQLite, Profile: ProfileSingle, Schema: "board", SQLitePath: "/tmp/board.db"}, errIs: ErrInvalidStorageConfig},
		{name: "sqlite inferred dsn with schema", options: Options{DSN: "sqlite:/tmp/board.db", Schema: "board"}, errIs: ErrInvalidStorageConfig},
		{name: "sqlite without path", options: Options{Backend: BackendSQLite, Profile: ProfileSingle}, errIs: ErrInvalidStorageConfig},
		{name: "sqlite negative busy timeout", options: Options{Backend: BackendSQLite, Profile: ProfileSingle, SQLitePath: "/tmp/board.db", SQLiteBusyTimeout: -time.Second}, errIs: ErrInvalidStorageConfig},
		{name: "sqlite sub-millisecond busy timeout", options: Options{Backend: BackendSQLite, Profile: ProfileSingle, SQLitePath: "/tmp/board.db", SQLiteBusyTimeout: 500 * time.Microsecond}, errIs: ErrInvalidStorageConfig, errContains: "at least 1ms"},
		{name: "sqlite fractional-millisecond busy timeout", options: Options{Backend: BackendSQLite, Profile: ProfileSingle, SQLitePath: "/tmp/board.db", SQLiteBusyTimeout: 1500 * time.Microsecond}, errIs: ErrInvalidStorageConfig, errContains: "whole number of milliseconds"},
		{name: "both dsn and path without backend", options: Options{DSN: "postgres://x", SQLitePath: "/tmp/board.db"}, errIs: ErrMixedStorageSources},
		{name: "keyword dsn and sqlite path", options: Options{DSN: "host=localhost dbname=keel", SQLitePath: "/tmp/board.db"}, errIs: ErrMixedStorageSources},
		{name: "postgres with sqlite path", options: Options{Backend: BackendPostgres, DSN: "postgres://x", SQLitePath: "/tmp/board.db"}, errIs: ErrMixedStorageSources},
		{name: "postgres with sqlite busy timeout", options: Options{DSN: "postgres://x", SQLiteBusyTimeout: time.Second}, errIs: ErrInvalidStorageConfig},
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

// TestOpenErrorRedactsSecrets covers both driver DSN forms. A URL password and
// a libpq keyword password must not survive an open error, and a path passed
// as the redaction source must not be echoed.
func TestOpenErrorRedactsSecrets(t *testing.T) {
	urlDSN := "postgres://user:s3cret@host/db"
	if err := openError("open", errors.New("boom "+urlDSN), urlDSN); strings.Contains(err.Error(), "s3cret") || strings.Contains(err.Error(), urlDSN) {
		t.Fatalf("URL DSN was not redacted: %v", err)
	}
	keyword := "host=/var/run/postgresql dbname=keel password=s3cret"
	if err := openError("open", errors.New("boom "+keyword), keyword); strings.Contains(err.Error(), "s3cret") {
		t.Fatalf("keyword password was not redacted: %v", err)
	}
	quoted := "host=localhost password='two words'"
	if err := openError("open", errors.New("boom password='two words'"), quoted); strings.Contains(err.Error(), "two words") {
		t.Fatalf("quoted keyword password was not redacted: %v", err)
	}
	escaped := `host=localhost password='it\'s s3cret'`
	if err := openError("open", errors.New(`boom password='it\'s s3cret'`), escaped); strings.Contains(err.Error(), "s3cret") {
		t.Fatalf("escaped quoted keyword password was not redacted: %v", err)
	}
	if err := openError("open", errors.New(`boom password=it's s3cret`), escaped); strings.Contains(err.Error(), "s3cret") {
		t.Fatalf("unescaped form of a quoted keyword password was not redacted: %v", err)
	}
	// pgx's ParseConfigError redacts up to the escaped quote and leaves the
	// suffix; the driver-truncated form must be scrubbed too.
	if err := openError("open", errors.New("cannot parse `host=localhost password=xxxxx s3cret' sslmode=bogus`"), escaped); strings.Contains(err.Error(), "s3cret") {
		t.Fatalf("driver-truncated password suffix was not redacted: %v", err)
	}
	doubleQuoted := `host=localhost password="it\"s s3cret"`
	if err := openError("open", errors.New(`boom password="it\"s s3cret"`), doubleQuoted); strings.Contains(err.Error(), "s3cret") {
		t.Fatalf("double-quoted escaped password was not redacted: %v", err)
	}
	trailingQuote := `host=localhost password='abc\''`
	if err := openError("open", errors.New(`boom password='abc\''`), trailingQuote); strings.Contains(err.Error(), "abc") {
		t.Fatalf("password ending in an escaped quote was not redacted: %v", err)
	}
	for _, keyword := range []string{
		"host=localhost PASSWORD=S3CRET",
		"host=localhost password = 'two words'",
		"host=localhost password=a=b",
	} {
		secret := "S3CRET"
		if strings.Contains(strings.ToLower(keyword), "two words") {
			secret = "two words"
		} else if strings.Contains(keyword, "a=b") {
			secret = "a=b"
		}
		if err := openError("open", errors.New("boom "+secret), keyword); strings.Contains(err.Error(), secret) {
			t.Fatalf("keyword password edge case was not redacted: %v", err)
		}
	}
	path := "/tmp/board.db"
	if err := openError("open", errors.New("cannot open "+path+": permission denied"), path); strings.Contains(err.Error(), path) {
		t.Fatalf("path was not redacted: %v", err)
	}
	for _, relative := range []string{"./s3cret-relative/board.db", "../s3cret-parent/board.db"} {
		absolute, err := filepath.Abs(relative)
		if err != nil {
			t.Fatalf("abs %s: %v", relative, err)
		}
		if redacted := openError("open", errors.New("cannot open "+absolute), relative); strings.Contains(redacted.Error(), "s3cret") {
			t.Fatalf("absolute form of %s was not redacted: %v", relative, redacted)
		}
	}
}

// TestOpenErrorRedactsRealDriverParseError drives pgx's own ParseConfig error,
// which redacts only up to an escaped quote and leaves the password suffix.
func TestOpenErrorRedactsRealDriverParseError(t *testing.T) {
	dsn := `host=localhost password='it\'s s3cret' sslmode=bogus`
	_, parseErr := pgconn.ParseConfig(dsn)
	if parseErr == nil {
		t.Fatal("the malformed DSN unexpectedly parsed")
	}
	if err := openError("open", parseErr, dsn); strings.Contains(err.Error(), "s3cret") {
		t.Fatalf("real driver parse error leaked the password suffix: %v", err)
	}
}

// TestSQLiteSchemePathRejectsDirectory proves scheme inference does not skip
// the target type check just because the path came from sqlite:/file:.
func TestSQLiteSchemePathRejectsDirectory(t *testing.T) {
	dir := t.TempDir()
	for _, dsn := range []string{"sqlite:" + dir, "file:" + dir} {
		if _, err := resolveStorageOptions(Options{DSN: dsn}); !errors.Is(err, ErrInvalidStorageConfig) {
			t.Fatalf("%s directory error = %v, want ErrInvalidStorageConfig", dsn, err)
		}
	}
}

// TestPreflightEmptySelectionIsNotConfigured keeps a zero selection from
// reaching an adapter with an empty dialect.
func TestPreflightEmptySelectionIsNotConfigured(t *testing.T) {
	if err := preflightStorage(storageSelection{}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("preflight error = %v, want ErrNotConfigured", err)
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
// before any SQLite file is created. The specific refusal differs by build
// (cross-process leases when the adapter is compiled in; the build-tag refusal
// otherwise), so either typed error is accepted here.
func TestNewRefusesSQLiteClusterBeforeFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cluster-refused.db")
	_, err := New(context.Background(), Options{
		Backend: BackendSQLite, Profile: ProfileCluster, SQLitePath: path,
	})
	if !errors.Is(err, ErrUnsupported) && !errors.Is(err, ErrSQLiteNotCompiled) {
		t.Fatalf("cluster/SQLite New error = %v, want ErrUnsupported or ErrSQLiteNotCompiled", err)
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

// TestBoardNamespaceRejectsHostSchemas pins the isolation guard at the mount:
// the board configuration rows may not share public/the host schema, and a
// PostgreSQL board must name its schema explicitly so a backup includes them.
func TestBoardNamespaceRejectsHostSchemas(t *testing.T) {
	ctx := context.Background()
	if _, _, err := openBoardNamespace(ctx, Options{}, storageSelection{
		backend: BackendPostgres,
		dsn:     "postgres://example/db",
	}); !errors.Is(err, ErrInvalidStorageConfig) {
		t.Fatalf("board namespace without a schema = %v, want ErrInvalidStorageConfig", err)
	}
	if _, _, err := openBoardNamespace(ctx, Options{}, storageSelection{
		backend: BackendPostgres,
		dsn:     "postgres://example/db",
		schema:  "public",
	}); err == nil {
		t.Fatal("the host public schema was accepted for board configuration rows")
	}
}
