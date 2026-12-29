package main

// Cross-engine acceptance tests: the two domains resolve to different engines
// in one process. These are the real deployments of the mount model — no
// stubs — so they need an external PostgreSQL and skip cleanly without
// KEEL_TEST_DSN. Every test owns a throwaway schema set and drops it even when
// an assertion fails.

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	boardlog "github.com/jixoai/keel-board/log"

	"github.com/jixoai/keel/internal/accesswire"
	"github.com/jixoai/keel/internal/boardintegration"
	"github.com/jixoai/keel/internal/deploymentconfig"
	"github.com/jixoai/keel/internal/storageengine"
	"github.com/jixoai/keel/internal/storagemount"
	"github.com/jixoai/keel/internal/storageregistry"
	"github.com/jixoai/keel/internal/store"
)

// crossEngineDSN returns the PostgreSQL DSN the integration tests run against.
// It skips the test when none is configured, so `go test ./...` stays green on
// a machine without a server.
func crossEngineDSN(t *testing.T) string {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("KEEL_TEST_DSN"))
	if dsn == "" {
		t.Skip("KEEL_TEST_DSN is not set; the cross-engine integration tests need a real PostgreSQL")
	}
	// The project document reads dsn_env from the process environment; pin it
	// so a parallel test cannot change the value under this fixture.
	t.Setenv("KEEL_TEST_DSN", dsn)
	return dsn
}

// crossEngineUniqueName returns a lowercase identifier fragment derived from a
// random UUID, safe for both a PostgreSQL schema and a file stem.
func crossEngineUniqueName() string {
	return strings.ReplaceAll(uuid.NewString(), "-", "")[:8]
}

// dropCrossEngineSchemas drops every named schema CASCADE. It runs from
// t.Cleanup with a bounded context, so a failing test still releases its
// server-side objects.
func dropCrossEngineSchemas(t *testing.T, dsn string, schemas ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Errorf("cleanup: connect: %v", err)
		return
	}
	defer conn.Close(context.Background())
	for _, schema := range schemas {
		if _, err := conn.Exec(ctx,
			"DROP SCHEMA IF EXISTS "+pgx.Identifier{schema}.Sanitize()+" CASCADE"); err != nil {
			t.Errorf("cleanup: drop schema %q: %v", schema, err)
		}
	}
	// A leaked schema is a failed cleanup; say so instead of leaving it for the
	// next run to trip over. This query deliberately does not go through
	// crossEngineSchemaExists: a Fatal inside a cleanup would abort the
	// remaining cleanup functions.
	for _, schema := range schemas {
		var exists bool
		if err := conn.QueryRow(ctx,
			//sqlplaceholder:allow PostgreSQL-only pg_namespace control query (conn is a pgx connection)
			`SELECT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = $1)`, schema).Scan(&exists); err != nil {
			t.Errorf("cleanup: verify schema %q was dropped: %v", schema, err)
			continue
		}
		if exists {
			t.Errorf("cleanup left schema %q behind", schema)
		}
	}
}

// crossEngineSchemaExists reports which of the named schemas still exist.
func crossEngineSchemaExists(t *testing.T, dsn string, schemas ...string) []string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close(context.Background())
	var present []string
	for _, schema := range schemas {
		var exists bool
		if err := conn.QueryRow(ctx,
			//sqlplaceholder:allow PostgreSQL-only pg_namespace control query (conn is a pgx connection)
			`SELECT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = $1)`, schema).Scan(&exists); err != nil {
			t.Fatalf("schema existence %q: %v", schema, err)
		}
		if exists {
			present = append(present, schema)
		}
	}
	return present
}

// crossEnginePGTables lists the base tables of one schema. It is the
// information_schema contract the task asks for: a table that exists in the
// mount's schema must show up here.
func crossEnginePGTables(t *testing.T, dsn, schema string) map[string]bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close(context.Background())
	rows, err := conn.Query(ctx,
		//sqlplaceholder:allow PostgreSQL-only information_schema control query (conn is a pgx connection)
		`SELECT table_name FROM information_schema.tables
		  WHERE table_schema = $1 AND table_type = 'BASE TABLE'`, schema)
	if err != nil {
		t.Fatalf("list tables in schema %q: %v", schema, err)
	}
	defer rows.Close()
	tables := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan table name: %v", err)
		}
		tables[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("list tables in schema %q: %v", schema, err)
	}
	return tables
}

// crossEnginePGCount runs a scalar query over a short-lived connection.
func crossEnginePGCount(t *testing.T, dsn, query string, args ...any) int64 {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close(context.Background())
	var count int64
	if err := conn.QueryRow(ctx, query, args...).Scan(&count); err != nil {
		t.Fatalf("count query: %v", err)
	}
	return count
}

// crossEngineSQLiteTables lists the tables of a SQLite file.
func crossEngineSQLiteTables(t *testing.T, path string) map[string]bool {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open sqlite %q: %v", path, err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		t.Fatalf("list sqlite tables: %v", err)
	}
	defer rows.Close()
	tables := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan sqlite table: %v", err)
		}
		tables[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("list sqlite tables: %v", err)
	}
	return tables
}

// crossEngineSQLiteCount runs a scalar query over a SQLite file.
func crossEngineSQLiteCount(t *testing.T, path, query string, args ...any) int64 {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open sqlite %q: %v", path, err)
	}
	defer db.Close()
	var count int64
	if err := db.QueryRow(query, args...).Scan(&count); err != nil {
		t.Fatalf("count query: %v", err)
	}
	return count
}

// crossEngineProject writes one project document, loads it through the layered
// config and applies it to the serve options, exactly as `keel serve` does.
func crossEngineProject(t *testing.T, dir, document string) (*deploymentconfig.Project, serveOptions) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "keel.toml"), []byte(document), 0o644); err != nil {
		t.Fatal(err)
	}
	project, err := deploymentconfig.LoadProject(dir,
		deploymentconfig.WithGlobalPath(filepath.Join(dir, "no-global.toml")))
	if err != nil {
		t.Fatalf("load project: %v", err)
	}
	opts, err := applyProjectConfig(defaultServeOptions(), project)
	if err != nil {
		t.Fatalf("apply project config: %v", err)
	}
	opts.NoSignal = true
	opts.NoWorker = true
	opts.Log = slogDiscard()
	return project, opts
}

// openCrossEngineManager opens the manager for the loaded options and registers
// its close as cleanup.
func openCrossEngineManager(t *testing.T, opts serveOptions) *storagemount.Manager {
	t.Helper()
	manager, err := storagemount.Open(context.Background(), opts.Storage, storagemount.Deps{
		TenantID: localTenantID, Logger: slogDiscard(),
	})
	if err != nil {
		t.Fatalf("open manager: %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Close(); err != nil {
			t.Errorf("close manager: %v", err)
		}
	})
	return manager
}

// bindCrossEngineBoard writes the board binding through the registry and
// refreshes the manager's cached set, the way a `keel storage bind` write
// followed by a restart presents the value.
func bindCrossEngineBoard(t *testing.T, manager *storagemount.Manager, target string) {
	t.Helper()
	dialect := storageregistry.Dialect(manager.Core().Backend())
	if _, err := storageregistry.PutBindings(context.Background(), manager.Core().ControlDB(), dialect,
		map[string]string{storageregistry.ScopeBoard: target},
		manager.Bindings().Revision, "cross-engine-test"); err != nil {
		t.Fatalf("bind board to %q: %v", target, err)
	}
	if _, err := manager.RefreshBindings(context.Background()); err != nil {
		t.Fatalf("refresh bindings: %v", err)
	}
}

// appendCrossEngineBoardRow writes one channel.created event through the opened
// board surface, so persistence is proven by the module's own write path.
func appendCrossEngineBoardRow(t *testing.T, surface *boardintegration.Surface, tenant uuid.UUID, channel string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	result, err := surface.Board().Append(ctx, boardlog.AppendRequest{
		Tenant:  tenant.String(),
		Channel: channel,
		Events: []boardlog.Event{{
			Type: boardlog.EventChannelCreated,
			Payload: &boardlog.ChannelCreatedPayload{
				Channel: channel,
				By:      boardlog.Author{Actor: "local:user:cross-engine", Principal: "local:user:cross-engine"},
			},
		}},
	})
	if err != nil {
		t.Fatalf("append board row: %v", err)
	}
	if result.LastSeq == 0 {
		t.Fatalf("append returned no sequence: %+v", result)
	}
}

// boardHeadAfterRestart reads a tenant's head through the reopened board
// surface: the log's own ledger must survive the restart, not just the file.
func boardHeadAfterRestart(t *testing.T, surface *boardintegration.Surface, tenant uuid.UUID) uint64 {
	t.Helper()
	head, err := surface.Board().Head(tenant.String())
	if err != nil {
		t.Fatalf("board head after restart: %v", err)
	}
	return head
}

// TestCrossEngineSQLiteCorePostgresBoard proves the headline cross-engine
// deployment: core runs on SQLite, the board lands in a PostgreSQL mount's
// derived schema, the core's board file is never created, and the binding plus
// data survive a restart.
func TestCrossEngineSQLiteCorePostgresBoard(t *testing.T) {
	dsn := crossEngineDSN(t)
	ctx := context.Background()
	unique := crossEngineUniqueName()
	coreSchema := "keel_it_" + unique
	boardSchema := coreSchema + "_board"
	t.Cleanup(func() { dropCrossEngineSchemas(t, dsn, coreSchema, boardSchema) })
	if present := crossEngineSchemaExists(t, dsn, coreSchema, boardSchema); len(present) > 0 {
		t.Fatalf("scratch schemas already exist: %v", present)
	}

	dir := t.TempDir()
	corePath := filepath.Join(dir, "core", "keel.db")
	if err := os.MkdirAll(filepath.Dir(corePath), 0o700); err != nil {
		t.Fatal(err)
	}
	document := `version = 1

[server]
addr = "127.0.0.1:0"
auth = "local-only"

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = ` + tomlPath(corePath) + `

[[storage.mounts]]
name = "team-pg"
engine = "postgres"
dsn_env = "KEEL_TEST_DSN"
schema = "` + coreSchema + `"
disable_rls = true

[modules.board]
enabled = true
`
	project, opts := crossEngineProject(t, dir, document)
	// The core is SQLite, so the deployment-wide switch stays off: the board's
	// PostgreSQL namespace must be released by the BOUND MOUNT's disable_rls.
	if opts.DisableRLS {
		t.Fatal("a SQLite core selected disable_rls")
	}
	if !opts.Modules.Board.Enabled {
		t.Fatal("the project document did not enable the board")
	}
	// LoadProject resolved the mount's dsn_env into the secrets map; the config
	// itself keeps only the variable name.
	if got, ok := project.Secrets.DSNFor("team-pg"); !ok || got != dsn {
		t.Fatalf("project secrets did not resolve team-pg's DSN (ok=%t)", ok)
	}
	var team *storageengine.MountSpec
	for index := range project.Config.Storage.Mounts {
		if project.Config.Storage.Mounts[index].Name == "team-pg" {
			team = &project.Config.Storage.Mounts[index]
		}
	}
	if team == nil || team.Postgres == nil {
		t.Fatal("the project document did not keep the team-pg postgres mount")
	}
	if env := team.Postgres.DSNEnv; env != "KEEL_TEST_DSN" {
		t.Fatalf("config kept dsn_env = %q, want the variable name", env)
	}
	if !team.Postgres.DisableRLS {
		t.Fatal("the project document dropped the mount's disable_rls")
	}

	manager := openCrossEngineManager(t, opts)
	opts.StorageManager = manager
	if backend := manager.Core().Backend(); backend != store.BackendSQLite {
		t.Fatalf("core backend = %q, want sqlite", backend)
	}
	bindCrossEngineBoard(t, manager, "team-pg")
	if err := manager.RequireEnabledBindings(storagemount.EnabledBindingsScopes(true, false)); err != nil {
		t.Fatalf("enabled board binding does not resolve: %v", err)
	}

	// The serve helpers resolve the board through the cached binding.
	binding := boardBindingFor(opts, storageregistry.ScopeBoard)
	if binding.Err != nil {
		t.Fatalf("boardBindingFor: %v", binding.Err)
	}
	if binding.Mount.Name != "team-pg" || binding.Mount.Engine != storageengine.KindPostgres {
		t.Fatalf("board binding = %q/%q, want team-pg/postgres", binding.Mount.Name, binding.Mount.Engine)
	}
	if got := binding.Layout.Board(); got != boardSchema {
		t.Fatalf("board schema = %q, want the mount's derived %q", got, boardSchema)
	}
	if binding.DSN != dsn {
		t.Fatalf("board binding did not carry the resolved DSN")
	}
	cfg, err := boardConfigFromBinding(opts.Modules.Board, binding)
	if err != nil {
		t.Fatalf("board config: %v", err)
	}
	if !cfg.DisableBoardConfigRLS {
		t.Fatal("the bound mount's disable_rls did not reach the board config namespace")
	}
	if cfg.Options.Backend != boardintegration.BackendPostgres ||
		cfg.Options.Schema != boardSchema || cfg.Options.DSN != dsn {
		t.Fatalf("board options = backend %q schema %q dsn-set %t, want postgres/%q/resolved",
			cfg.Options.Backend, cfg.Options.Schema, cfg.Options.DSN != "", boardSchema)
	}
	// No SQLite field may leak into a PostgreSQL board mount.
	if cfg.Options.SQLitePath != "" || cfg.Options.SQLiteBusyTimeout != 0 {
		t.Fatalf("board options carry SQLite fields: path %q timeout %v",
			cfg.Options.SQLitePath, cfg.Options.SQLiteBusyTimeout)
	}

	// The core mount's own board file must never be used or created.
	coreBoard := manager.CoreLayout().Board()
	if _, err := os.Stat(coreBoard); err == nil {
		t.Fatalf("the core mount's board file was created: %s", coreBoard)
	}

	core, ok := manager.Core().(*store.Store)
	if !ok {
		t.Fatal("manager core is not a *store.Store")
	}
	tenant := uuid.New()
	if err := core.CreateTenant(ctx, tenant, "cross-engine"); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	bridge, err := accesswire.NewBridge(core, slogDiscard())
	if err != nil {
		t.Fatalf("access bridge: %v", err)
	}
	surface, err := openBoardProjectModule(ctx, cfg, boardModuleDeps{
		Access: bridge, Store: core, TenantID: tenant, Logger: slogDiscard(), BlobDir: dir,
	})
	if err != nil {
		t.Fatalf("open board module: %v", err)
	}
	if surface == nil || surface.Board() == nil {
		t.Fatal("enabled board returned no surface")
	}
	if surface.Backend() != boardintegration.BackendPostgres {
		t.Fatalf("board surface backend = %q, want postgres", surface.Backend())
	}

	// The board schema and its tables exist in PostgreSQL, not on disk.
	tables := crossEnginePGTables(t, dsn, boardSchema)
	for _, want := range []string{"board_heads", "board_events", "board_requests", "board_tenant_sync_entries"} {
		if !tables[want] {
			t.Fatalf("board schema %q lacks table %q; has %v", boardSchema, want, tables)
		}
	}
	// The board mount's core schema was never opened: only its board schema.
	if present := crossEngineSchemaExists(t, dsn, coreSchema); len(present) > 0 {
		t.Fatalf("the board mount's core schema %q was created", coreSchema)
	}
	// The per-mount disable_rls released the board configuration namespace: no
	// tenant_isolation policy was installed by pluginstorage.
	if policies := crossEnginePGCount(t, dsn,
		//sqlplaceholder:allow PostgreSQL-only pg_policies control query
		`SELECT count(*) FROM pg_policies WHERE schemaname = $1 AND tablename = 'board_tenant_sync_entries'`,
		boardSchema); policies != 0 {
		t.Fatalf("board config namespace installed %d RLS policies despite the mount's disable_rls", policies)
	}

	appendCrossEngineBoardRow(t, surface, tenant, "cross-engine")
	surface.Close()

	// Restart: a fresh manager over the same document and SQLite core resolves
	// the same board schema, and the row is still there.
	manager.Close()
	restarted := openCrossEngineManager(t, opts)
	opts.StorageManager = restarted
	binding = boardBindingFor(opts, storageregistry.ScopeBoard)
	if binding.Err != nil {
		t.Fatalf("boardBindingFor after restart: %v", binding.Err)
	}
	if got := binding.Layout.Board(); got != boardSchema {
		t.Fatalf("board schema after restart = %q, want %q", got, boardSchema)
	}
	cfg, err = boardConfigFromBinding(opts.Modules.Board, binding)
	if err != nil {
		t.Fatalf("board config after restart: %v", err)
	}
	// The reopened manager owns a fresh core handle; the board module must use
	// it, never the closed one.
	core, ok = restarted.Core().(*store.Store)
	if !ok {
		t.Fatal("restarted manager core is not a *store.Store")
	}
	bridge, err = accesswire.NewBridge(core, slogDiscard())
	if err != nil {
		t.Fatalf("access bridge after restart: %v", err)
	}
	surface, err = openBoardProjectModule(ctx, cfg, boardModuleDeps{
		Access: bridge, Store: core, TenantID: tenant, Logger: slogDiscard(), BlobDir: dir,
	})
	if err != nil {
		t.Fatalf("reopen board module: %v", err)
	}
	defer surface.Close()
	if head := boardHeadAfterRestart(t, surface, tenant); head < 1 {
		t.Fatalf("board head after restart = %d, want at least 1", head)
	}
	if count := crossEnginePGCount(t, dsn,
		//sqlplaceholder:allow PostgreSQL-only board_events query
		`SELECT count(*) FROM `+pgx.Identifier{boardSchema, "board_events"}.Sanitize()+` WHERE tenant_id = $1`,
		tenant.String()); count < 1 {
		t.Fatalf("board_events rows after restart = %d, want at least 1", count)
	}
	if _, err := os.Stat(coreBoard); err == nil {
		t.Fatalf("the core mount's board file appeared after restart: %s", coreBoard)
	}
}

// TestCrossEngineUnboundPGMountIsNotOpened pins the last 6.3 clause on the real
// fixture: a declared PostgreSQL mount that nothing is bound to is never opened
// — no schema, no connection error — while the core and the bound board run.
func TestCrossEngineUnboundPGMountIsNotOpened(t *testing.T) {
	dsn := crossEngineDSN(t)
	unique := crossEngineUniqueName()
	unboundSchema := "keel_it_unbound_" + unique
	t.Cleanup(func() { dropCrossEngineSchemas(t, dsn, unboundSchema) })
	if present := crossEngineSchemaExists(t, dsn, unboundSchema); len(present) > 0 {
		t.Fatalf("scratch schema already exists: %v", present)
	}

	dir := t.TempDir()
	corePath := filepath.Join(dir, "core", "keel.db")
	if err := os.MkdirAll(filepath.Dir(corePath), 0o700); err != nil {
		t.Fatal(err)
	}
	document := `version = 1

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = ` + tomlPath(corePath) + `

[[storage.mounts]]
name = "archive"
engine = "postgres"
dsn_env = "KEEL_TEST_UNBOUND_DSN"
schema = "` + unboundSchema + `"

[modules.board]
enabled = false
`
	// The unbound mount declares its own DSN variable. LoadProject resolves
	// every declared mount's secret, so the variable must exist; the point is
	// that the process never CONNECTS to it.
	t.Setenv("KEEL_TEST_UNBOUND_DSN", dsn)

	_, opts := crossEngineProject(t, dir, document)
	manager := openCrossEngineManager(t, opts)
	if backend := manager.Core().Backend(); backend != store.BackendSQLite {
		t.Fatalf("core backend = %q, want sqlite", backend)
	}
	if present := crossEngineSchemaExists(t, dsn, unboundSchema); len(present) > 0 {
		t.Fatalf("the unbound mount's schema %q was created at open", unboundSchema)
	}
	// Its status is the non-secret "unchecked" projection until someone probes:
	// opening did not touch it.
	status, ok := manager.Status("archive")
	if !ok {
		t.Fatal("the unbound mount is missing from the status list")
	}
	if status.Health != storagemount.HealthUnchecked {
		t.Fatalf("unbound mount health = %q, want %q", status.Health, storagemount.HealthUnchecked)
	}
	if len(status.Bound) > 0 {
		t.Fatalf("unbound mount reports scopes %v", status.Bound)
	}
	// The enabled-module check does not consult it either: with the board
	// disabled there is no enabled scope to resolve.
	if err := manager.RequireEnabledBindings(storagemount.EnabledBindingsScopes(false, false)); err != nil {
		t.Fatalf("a disabled module must not fail on unbound mounts: %v", err)
	}
}

// TestCrossEnginePostgresCoreIsRejected pins the kernel SQLite-only invariant
// at the cross-engine fixture level: a project declaring a PostgreSQL core
// mount fails config load with the typed ErrPostgresCoreMount and the
// storage.core_mount key, before any schema or connection is touched.
func TestCrossEnginePostgresCoreIsRejected(t *testing.T) {
	dir := t.TempDir()
	document := `version = 1

[server]
addr = "127.0.0.1:0"
auth = "local-only"

[storage]
core_mount = "pg-core"

[[storage.mounts]]
name = "pg-core"
engine = "postgres"
dsn_env = "KEEL_TEST_DSN"
schema = "keel_it_core_rejected"

[[storage.mounts]]
name = "board-local"
engine = "sqlite"
path = ` + tomlPath(filepath.Join(dir, "board.db")) + `

[modules.board]
enabled = true
`
	if err := os.WriteFile(filepath.Join(dir, "keel.toml"), []byte(document), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := deploymentconfig.LoadProject(dir,
		deploymentconfig.WithGlobalPath(filepath.Join(dir, "no-global.toml")))
	if err == nil {
		t.Fatal("project with a PostgreSQL core mount loaded, want rejection")
	}
	if !errors.Is(err, storageengine.ErrPostgresCoreMount) {
		t.Fatalf("LoadProject = %v, want ErrPostgresCoreMount", err)
	}
	var cfgErr *deploymentconfig.Error
	if !errors.As(err, &cfgErr) || cfgErr.Key != "storage.core_mount" {
		t.Fatalf("config error = %v, want key storage.core_mount", err)
	}
}

// TestBoardConfigDisableRLSRespectsTheBoundMount is the flag-mapping unit test:
// the board configuration namespace must skip RLS when the mount it is BOUND to
// forbids the guard, and must not claim it otherwise. The deployment-wide switch
// is a separate OR applied by the serve graph and pinned by
// TestDisableBoardConfigRLSFromMapping.
func TestBoardConfigDisableRLSRespectsTheBoundMount(t *testing.T) {
	sqlite := storageengine.MountSpec{
		Name: "local", Engine: storageengine.KindSQLite,
		SQLite: &storageengine.SQLiteSettings{Path: "/tmp/board.db"},
	}
	pgDisabled := storageengine.MountSpec{
		Name: "team-pg", Engine: storageengine.KindPostgres,
		Postgres: &storageengine.PostgresSettings{DSNEnv: "TEAM_DSN", Schema: "keel_team", DisableRLS: true},
	}
	pgEnabled := storageengine.MountSpec{
		Name: "team-pg", Engine: storageengine.KindPostgres,
		Postgres: &storageengine.PostgresSettings{DSNEnv: "TEAM_DSN", Schema: "keel_team"},
	}
	pgMissingSettings := storageengine.MountSpec{Name: "broken", Engine: storageengine.KindPostgres}
	cases := []struct {
		name    string
		binding boardBinding
		want    bool
	}{
		{name: "sqlite board", binding: boardBinding{Mount: sqlite}, want: false},
		{name: "postgres mount with disable_rls", binding: boardBinding{Mount: pgDisabled}, want: true},
		{name: "postgres mount without disable_rls", binding: boardBinding{Mount: pgEnabled}, want: false},
		{name: "postgres mount without settings", binding: boardBinding{Mount: pgMissingSettings}, want: false},
		{name: "empty binding", binding: boardBinding{}, want: false},
		{name: "sqlite mount carrying postgres settings", binding: boardBinding{Mount: storageengine.MountSpec{
			Name: "odd", Engine: storageengine.KindSQLite,
			SQLite:   &storageengine.SQLiteSettings{Path: "/tmp/odd.db"},
			Postgres: &storageengine.PostgresSettings{DSNEnv: "ODD_DSN", DisableRLS: true},
		}}, want: false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := boardConfigDisablesRLS(test.binding); got != test.want {
				t.Fatalf("boardConfigDisablesRLS = %t, want %t", got, test.want)
			}
		})
	}
}

// TestDisableBoardConfigRLSFromMapping pins the end-to-end flag: mapping an
// enabled [modules.board] through a binding whose mount sets disable_rls yields
// a config that releases the namespace, without any deployment-wide switch.
func TestDisableBoardConfigRLSFromMapping(t *testing.T) {
	disabled := postgresBoardBinding(t, "postgres://board/db", "keel_team")
	disabled.Mount.Postgres.DisableRLS = true
	cfg, err := boardConfigFromBinding(deploymentconfig.BoardModuleConfig{Enabled: true}, disabled)
	if err != nil {
		t.Fatalf("postgres config with disable_rls: %v", err)
	}
	if !cfg.DisableBoardConfigRLS {
		t.Fatal("the mount's disable_rls did not reach the board config")
	}

	// A SQLite board never carries the guard at all.
	sqliteCfg, err := boardConfigFromBinding(deploymentconfig.BoardModuleConfig{Enabled: true},
		sqliteBoardBinding(t, "/tmp/project/board.db"))
	if err != nil {
		t.Fatalf("sqlite config: %v", err)
	}
	if sqliteCfg.DisableBoardConfigRLS {
		t.Fatal("a SQLite board claimed disable_rls")
	}

	// An enabled PostgreSQL mount without the flag keeps the guard.
	enabled, err := boardConfigFromBinding(deploymentconfig.BoardModuleConfig{Enabled: true},
		postgresBoardBinding(t, "postgres://board/db", "keel_team"))
	if err != nil {
		t.Fatalf("postgres config: %v", err)
	}
	if enabled.DisableBoardConfigRLS {
		t.Fatal("a PostgreSQL board without disable_rls released the guard")
	}
}
