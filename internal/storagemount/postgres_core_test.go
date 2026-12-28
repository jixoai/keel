package storagemount

// The redacted PostgreSQL location is pure string work over a DSN map, so these
// tests run in the default build. The schema bootstrap needs a real server and
// is gated on KEEL_TEST_DSN at the bottom of the file.

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"io"
	"log/slog"

	"github.com/jackc/pgx/v5"

	"github.com/jixoai/keel/internal/storageengine"
)

// sqliteMountForLocation builds a SQLite mount for the location projection test.
func sqliteMountForLocation(path string) storageengine.MountSpec {
	return storageengine.MountSpec{
		Name: "local", Engine: storageengine.KindSQLite,
		SQLite: &storageengine.SQLiteSettings{Path: path},
	}
}

// coreSchemaTestLogger keeps the manager's narration out of the test output.
func coreSchemaTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func postgresMount(name, env, schema string) storageengine.MountSpec {
	return storageengine.MountSpec{
		Name: name, Engine: storageengine.KindPostgres,
		Postgres: &storageengine.PostgresSettings{DSNEnv: env, Schema: schema},
	}
}

// TestPostgresLocationIncludesHostAndDatabase is the reported gap: the spec
// requires a redacted host/database projection, and the projection was only
// schema + dsn_env.
func TestPostgresLocationIncludesHostAndDatabase(t *testing.T) {
	cases := []struct {
		name   string
		dsn    string
		schema string
		want   string
	}{
		{
			name:   "url dsn",
			dsn:    "postgres://keel:secret-pw@db.example:5432/keel",
			schema: "keel",
			want:   "host db.example:5432 db keel schema keel (dsn_env KEEL_TEAM_DSN)",
		},
		{
			name:   "url dsn with a query",
			dsn:    "postgres://db.example:6543/keel_team?sslmode=require",
			schema: "keel_team",
			want:   "host db.example:6543 db keel_team schema keel_team (dsn_env KEEL_TEAM_DSN)",
		},
		{
			name:   "keyword dsn",
			dsn:    "host=db.example port=5432 dbname=keel user=keel password=pw",
			schema: "keel",
			want:   "host db.example:5432 db keel schema keel (dsn_env KEEL_TEAM_DSN)",
		},
		{
			name:   "empty schema means public",
			dsn:    "postgres://db.example:5432/keel",
			schema: "",
			want:   "host db.example:5432 db keel schema public (dsn_env KEEL_TEAM_DSN)",
		},
		{
			name:   "missing dsn falls back to the schema projection",
			dsn:    "",
			schema: "keel",
			want:   "schema keel (dsn_env KEEL_TEAM_DSN)",
		},
		{
			name:   "unparseable dsn falls back to the schema projection",
			dsn:    "this is not a dsn",
			schema: "keel",
			want:   "schema keel (dsn_env KEEL_TEAM_DSN)",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			mount := postgresMount("team-pg", "KEEL_TEAM_DSN", test.schema)
			dsns := map[string]string{}
			if test.dsn != "" {
				dsns["team-pg"] = test.dsn
			}
			got := postgresLocation(mount, dsns)
			if got != test.want {
				t.Fatalf("postgresLocation = %q, want %q", got, test.want)
			}
			// A projection must never carry a credential, even when the DSN does.
			for _, secret := range []string{"secret-pw", "password=pw", "keel:secret", "pw"} {
				if secret == "" {
					continue
				}
				if strings.Contains(got, secret) {
					t.Fatalf("location leaked %q: %q", secret, got)
				}
			}
			if strings.Contains(got, " user ") || strings.Contains(got, "user=") {
				t.Fatalf("location names the user: %q", got)
			}
		})
	}
}

// TestRedactedLocationOfKeepsSQLitePath proves the projection did not change the
// SQLite side.
func TestRedactedLocationOfKeepsSQLitePath(t *testing.T) {
	mount := sqliteMountForLocation("/data/keel.db")
	if got := redactedLocationOf(mount, nil); got != "/data/keel.db" {
		t.Fatalf("redactedLocationOf(sqlite) = %q, want the control path", got)
	}
	// An invalid spec has no projection; it must not panic.
	if got := redactedLocationOf(storageengine.MountSpec{Name: "x", Engine: storageengine.KindPostgres}, nil); got != "" {
		t.Fatalf("redactedLocationOf(postgres without settings) = %q, want empty", got)
	}
}

// --- schema bootstrap against a real server -------------------------------

// TestManagerRefusesPostgresCoreMount is the Owner decision (issue #679): the
// contract kernel binds only github.com/liustack/sqlite, so a postgres mount
// can never be the core. Open refuses with the typed sentinel before opening
// anything; a postgres mount stays an external provider for non-core scopes.
func TestManagerRefusesPostgresCoreMount(t *testing.T) {
	ctx := context.Background()
	dsn := os.Getenv("KEEL_TEST_DSN")
	schema := "ks_refused_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if dsn != "" {
		t.Cleanup(func() { dropSchema(t, dsn, schema) })
	}
	mount := postgresMount("pg-core", "KEEL_TEST_DSN", schema)
	cfg := Config{
		CoreMount:    mount.Name,
		Mounts:       []storageengine.MountSpec{mount},
		DSNs:         map[string]string{mount.Name: dsn},
		IdentityFile: filepath.Join(t.TempDir(), AnchorFileName),
	}
	deps := Deps{
		TenantID: uuid.MustParse("11111111-2222-3333-4444-555555555555"),
		Logger:   coreSchemaTestLogger(),
		Now:      func() time.Time { return time.Unix(1_700_000_000, 0).UTC() },
	}
	for _, run := range []struct {
		name string
		fn   func() error
	}{
		{"Open", func() error { _, err := Open(ctx, cfg, deps); return err }},
		{"StoreConfig", func() error {
			layout, err := NewLayout(mount)
			if err != nil {
				return err
			}
			_, err = StoreConfig(mount, layout, cfg.DSNs)
			return err
		}},
	} {
		err := run.fn()
		if !errors.Is(err, storageengine.ErrPostgresCoreMount) {
			t.Fatalf("%s = %v, want ErrPostgresCoreMount", run.name, err)
		}
	}
	if dsn != "" && schemaExists(t, ctx, dsn, schema) {
		t.Fatalf("a refused postgres core created schema %q", schema)
	}
}

// testDSNHostAndDatabase derives the redacted host/database projection the
// tests expect from the SAME DSN they hand the manager. A CI database is not
// localhost/keel_storage_test (the runner's is 127.0.0.1/runtime), so hardcoded
// host or database names assert the developer's machine, not the contract.
func testDSNHostAndDatabase(t *testing.T, dsn string) (host, database string) {
	t.Helper()
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse test DSN: %v", err)
	}
	host = cfg.Host
	if cfg.Port != 0 {
		host = net.JoinHostPort(host, strconv.Itoa(int(cfg.Port)))
	}
	return host, cfg.Database
}

// managerStatusesAfterReopen reopens the manager (the cleanup drops the schema,
// so this reads only the projection) and returns List().
func managerStatusesAfterReopen(t *testing.T, ctx context.Context, cfg Config, deps Deps) []MountStatus {
	t.Helper()
	manager, err := Open(ctx, cfg, deps)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer manager.Close()
	return manager.List()
}

// schemaExists reports whether the schema is present.
func schemaExists(t *testing.T, ctx context.Context, dsn, schema string) bool {
	t.Helper()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close(context.Background())
	var exists bool
	if err := conn.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = $1)`, schema).Scan(&exists); err != nil {
		t.Fatalf("scan schema existence: %v", err)
	}
	return exists
}

// tableExists reports whether a qualified table is present.
func tableExists(t *testing.T, ctx context.Context, dsn, qualified string) bool {
	t.Helper()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close(context.Background())
	var exists bool
	if err := conn.QueryRow(ctx,
		`SELECT to_regclass($1) IS NOT NULL`, qualified).Scan(&exists); err != nil {
		t.Fatalf("scan table existence: %v", err)
	}
	return exists
}

// dropSchema removes the scratch schema. It is deliberately CASCADE: the test
// owns the schema it created.
func dropSchema(t *testing.T, dsn, schema string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Errorf("cleanup connect: %v", err)
		return
	}
	defer conn.Close(context.Background())
	if _, err := conn.Exec(ctx, "DROP SCHEMA IF EXISTS "+pgx.Identifier{schema}.Sanitize()+" CASCADE"); err != nil {
		t.Errorf("cleanup drop schema %q: %v", schema, err)
	}
}

// TestInitialHealthProjectsHostAndDatabase proves the status a Manager records
// for a postgres LESS-than-core mount is the redacted host/database projection,
// not just the schema. The core is SQLite; postgres is an external mount
// provider. It builds the Manager directly: initialHealth is pure projection
// work, so no database is needed.
func TestInitialHealthProjectsHostAndDatabase(t *testing.T) {
	core := sqliteMountForLocation(filepath.Join(t.TempDir(), "keel.db"))
	mount := postgresMount("pg-team", "KEEL_TEAM_DSN", "keel")
	other := postgresMount("pg-archive", "KEEL_ARCHIVE_DSN", "")
	dns := map[string]string{
		"pg-team":    "postgres://keel:hunter2@db.example:5432/keel_team",
		"pg-archive": "",
	}
	manager := &Manager{
		cfg:       Config{CoreMount: core.Name, Mounts: []storageengine.MountSpec{core, mount, other}, DSNs: dns},
		deps:      Deps{Now: func() time.Time { return time.Unix(1_700_000_000, 0).UTC() }},
		now:       func() time.Time { return time.Unix(1_700_000_000, 0).UTC() },
		coreMount: core,
		health:    map[string]MountStatus{},
	}
	manager.initialHealth()
	pg := manager.health["pg-team"]
	if pg.Health != HealthUnchecked || pg.Core {
		t.Fatalf("postgres mount status = %+v", pg)
	}
	if pg.Location == "schema keel (dsn_env KEEL_TEAM_DSN)" {
		t.Fatalf("postgres location is still schema-only: %q", pg.Location)
	}
	for _, want := range []string{"host db.example:5432", "db keel_team", "schema keel", "dsn_env KEEL_TEAM_DSN"} {
		if !strings.Contains(pg.Location, want) {
			t.Fatalf("postgres location %q is missing %q", pg.Location, want)
		}
	}
	if strings.Contains(pg.Location, "hunter2") || strings.Contains(pg.Location, "keel:hunter2") {
		t.Fatalf("postgres location leaked the password: %q", pg.Location)
	}
	// A mount whose DSN is not resolved keeps the schema-only projection.
	unchecked := manager.health["pg-archive"]
	if unchecked.Health != HealthUnchecked {
		t.Fatalf("unchecked status = %+v", unchecked)
	}
	if unchecked.Location != "schema public (dsn_env KEEL_ARCHIVE_DSN)" {
		t.Fatalf("archive location = %q, want the schema fallback", unchecked.Location)
	}
	// List() reports the same projection the health map holds.
	statuses := manager.List()
	for _, status := range statuses {
		if status.Name == "pg-team" {
			if status.Location != pg.Location {
				t.Fatalf("List location = %q, want %q", status.Location, pg.Location)
			}
		}
	}
}

// TestProbeReportsTheHostProjectionAndCreatesNoSchema proves both halves of the
// probe contract: the status carries host/database, and a probe of a mount whose
// schema does not exist neither fails nor creates it.
func TestProbeReportsTheHostProjectionAndCreatesNoSchema(t *testing.T) {
	dsn := os.Getenv("KEEL_TEST_DSN")
	if dsn == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	schema := "ks_probe_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	mount := postgresMount("pg-probe", "KEEL_TEST_DSN", schema)
	t.Cleanup(func() { dropSchema(t, dsn, schema) })

	// A manager-shaped value: Probe reads cfg.DSNs, Bindings and health only.
	// The core is SQLite; the probed postgres mount is external.
	core := sqliteMountForLocation(filepath.Join(t.TempDir(), "keel.db"))
	manager := &Manager{
		cfg:       Config{CoreMount: core.Name, Mounts: []storageengine.MountSpec{core, mount}, DSNs: map[string]string{mount.Name: dsn}},
		deps:      Deps{Now: func() time.Time { return time.Unix(1_700_000_000, 0).UTC() }},
		now:       func() time.Time { return time.Unix(1_700_000_000, 0).UTC() },
		coreMount: core,
		health:    map[string]MountStatus{},
	}
	status, err := manager.Probe(ctx, mount.Name)
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if status.Health != HealthHealthy {
		t.Fatalf("probe health = %q detail %q", status.Health, status.Detail)
	}
	wantHost, wantDatabase := testDSNHostAndDatabase(t, dsn)
	for _, want := range []string{"host " + wantHost, "db " + wantDatabase, "schema " + schema} {
		if !strings.Contains(status.Location, want) {
			t.Fatalf("probe location %q is missing %q", status.Location, want)
		}
	}
	if strings.Contains(status.Location, dsn) {
		t.Fatalf("probe location leaked the DSN: %q", status.Location)
	}
	if schemaExists(t, ctx, dsn, schema) {
		t.Fatalf("Probe created schema %q; a probe must stay read-only", schema)
	}
}

// TestRefusedAnchorOpenCreatesNothing pins the anchor pre-flight on a SQLite
// core: an anchor naming another core mount is refused before any file opens.
func TestRefusedAnchorOpenCreatesNothing(t *testing.T) {
	dir := t.TempDir()
	corePath := filepath.Join(dir, "keel.db")
	core := sqliteMountForLocation(corePath)
	deps := Deps{
		TenantID: uuid.MustParse("11111111-2222-3333-4444-555555555555"),
		Logger:   coreSchemaTestLogger(),
		Now:      func() time.Time { return time.Unix(1_700_000_000, 0).UTC() },
	}
	anchorPath := filepath.Join(dir, AnchorFileName)
	if err := writeAnchor(anchorPath, Anchor{DeploymentID: "deploy-1", CoreMount: "other"}); err != nil {
		t.Fatalf("writeAnchor: %v", err)
	}
	_, err := Open(context.Background(), Config{
		CoreMount:    core.Name,
		Mounts:       []storageengine.MountSpec{core},
		IdentityFile: anchorPath,
	}, deps)
	if !errors.Is(err, ErrIdentityMismatch) {
		t.Fatalf("err = %v, want ErrIdentityMismatch", err)
	}
	if _, statErr := os.Stat(corePath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("a refused boot created %s", corePath)
	}
}

// TestListCarriesTheProjectionForAnUncheckedMount proves the mount list never
// renders a blank location: a mount the health map does not know (declared but
// never recorded) still projects host/database + schema + dsn_env.
func TestListCarriesTheProjectionForAnUncheckedMount(t *testing.T) {
	core := sqliteMountForLocation(filepath.Join(t.TempDir(), "keel.db"))
	mount := postgresMount("pg-team", "KEEL_TEAM_DSN", "keel")
	manager := &Manager{
		cfg:       Config{CoreMount: core.Name, Mounts: []storageengine.MountSpec{core, mount}, DSNs: map[string]string{"pg-team": "postgres://db.example:5432/keel_team"}},
		coreMount: core,
		health:    map[string]MountStatus{}, // deliberately empty: nothing recorded
	}
	statuses := manager.List()
	if len(statuses) != 2 {
		t.Fatalf("List = %+v", statuses)
	}
	var status MountStatus
	for _, entry := range statuses {
		if entry.Name == "pg-team" {
			status = entry
		}
	}
	if status.Health != HealthUnchecked || status.Core {
		t.Fatalf("status = %+v", status)
	}
	for _, want := range []string{"host db.example:5432", "db keel_team", "schema keel", "dsn_env KEEL_TEAM_DSN"} {
		if !strings.Contains(status.Location, want) {
			t.Fatalf("List location %q is missing %q", status.Location, want)
		}
	}
}
