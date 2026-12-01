package pluginstorage_test

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jixoai/keel/internal/pluginstorage"
	"github.com/jixoai/keel/internal/store/storage"
)

func testDefinitions(prefix string) []pluginstorage.Definition {
	return []pluginstorage.Definition{
		{
			Name:           "alpha",
			PostgresSchema: prefix + "_alpha",
			SQLiteFile:     "alpha.db",
			ApplicationID:  0x414C5048, // "ALPH"
			PostgresMigrations: []pluginstorage.Migration{{
				Version: 1,
				Statements: []string{
					`CREATE TABLE IF NOT EXISTS alpha_items (tenant_id text NOT NULL, id text NOT NULL, PRIMARY KEY (tenant_id, id))`,
				},
			}},
			SQLiteMigrations: []pluginstorage.Migration{{
				Version: 1,
				Statements: []string{
					`CREATE TABLE alpha_items (tenant_id TEXT NOT NULL, id TEXT NOT NULL, PRIMARY KEY (tenant_id, id))`,
				},
			}},
			TenantTables: []string{"alpha_items"},
		},
		{
			Name:           "beta",
			PostgresSchema: prefix + "_beta",
			SQLiteFile:     "beta.db",
			ApplicationID:  0x42455441, // "BETA"
			PostgresMigrations: []pluginstorage.Migration{{
				Version: 1,
				Statements: []string{
					`CREATE TABLE IF NOT EXISTS beta_items (tenant_id text NOT NULL, id text NOT NULL, PRIMARY KEY (tenant_id, id))`,
				},
			}},
			SQLiteMigrations: []pluginstorage.Migration{{
				Version: 1,
				Statements: []string{
					`CREATE TABLE beta_items (tenant_id TEXT NOT NULL, id TEXT NOT NULL, PRIMARY KEY (tenant_id, id))`,
				},
			}},
			TenantTables: []string{"beta_items"},
		},
	}
}

// TestCoreNamespaceIsNotAvailableFromTheProvider pins the ownership rule: the
// core namespace belongs to internal/store, so a plugin storage provider cannot
// register or open it.
func TestCoreNamespaceIsNotAvailableFromTheProvider(t *testing.T) {
	def := testDefinitions("corecheck")[0]
	def.Name = pluginstorage.NamespaceCore
	_, err := pluginstorage.NewPostgres(pluginstorage.PostgresConfig{DSN: "postgres://example/db"},
		[]pluginstorage.Definition{def})
	if !errors.Is(err, storage.ErrUnsupported) {
		t.Fatalf("core definition = %v, want ErrUnsupported", err)
	}
}

// TestNamespaceInterfaceHasNoHostEscapeHatch pins the API boundary: a namespace
// exposes its own handle and metadata only. ControlDB, Pool and a tenant-file
// accessor must never appear.
func TestNamespaceInterfaceHasNoHostEscapeHatch(t *testing.T) {
	typ := reflect.TypeOf((*pluginstorage.Namespace)(nil)).Elem()
	allowed := map[string]bool{
		"Name": true, "Kind": true, "Identity": true, "DB": true,
		"Capabilities": true, "Migrate": true, "Close": true,
	}
	for index := 0; index < typ.NumMethod(); index++ {
		method := typ.Method(index).Name
		if !allowed[method] {
			t.Errorf("Namespace exposes unexpected method %s", method)
		}
	}
	for _, forbidden := range []string{"ControlDB", "Pool", "TenantDB", "TenantFile"} {
		if _, ok := typ.MethodByName(forbidden); ok {
			t.Errorf("Namespace exposes host escape hatch %s", forbidden)
		}
	}
}

// TestPostgresNamespacesAreIndependent runs two namespaces in one database and
// proves they own separate schemas, ledgers and transactions.
func TestPostgresNamespacesAreIndependent(t *testing.T) {
	dsn := os.Getenv("KEEL_TEST_DSN")
	if dsn == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	ctx := context.Background()
	prefix := "ps_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	defs := testDefinitions(prefix)
	provider, err := pluginstorage.NewPostgres(pluginstorage.PostgresConfig{DSN: dsn}, defs)
	if err != nil {
		t.Fatalf("new provider: %v", err)
	}
	defer provider.Close()
	alpha, err := provider.Open(ctx, "alpha")
	if err != nil {
		t.Fatalf("open alpha: %v", err)
	}
	var betaSchemaPresent bool
	if err := alpha.DB().QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = $1)`, prefix+"_beta").Scan(&betaSchemaPresent); err != nil {
		t.Fatalf("probe beta schema: %v", err)
	}
	if betaSchemaPresent {
		t.Fatal("opening alpha created the beta schema")
	}
	if _, err := alpha.DB().Exec(ctx, `SELECT 1 FROM beta_items`); err == nil {
		t.Fatal("alpha namespace can read a beta table")
	}
	tx, err := alpha.DB().Begin(ctx)
	if err != nil {
		t.Fatalf("begin alpha tx: %v", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO beta_items (tenant_id, id) VALUES ('t', 'x')`); err == nil {
		t.Fatal("cross-namespace transaction reached the beta namespace")
	}
	_ = tx.Rollback(ctx)
	if _, err := alpha.DB().Exec(ctx, `INSERT INTO alpha_items (tenant_id, id) VALUES ('t', 'x')`); err != nil {
		t.Fatalf("alpha insert: %v", err)
	}

	beta, err := provider.Open(ctx, "beta")
	if err != nil {
		t.Fatalf("open beta: %v", err)
	}
	var alphaRows, betaRows int
	if err := alpha.DB().QueryRow(ctx, `SELECT count(*) FROM alpha_items`).Scan(&alphaRows); err != nil {
		t.Fatalf("count alpha: %v", err)
	}
	if err := beta.DB().QueryRow(ctx, `SELECT count(*) FROM beta_items`).Scan(&betaRows); err != nil {
		t.Fatalf("count beta: %v", err)
	}
	if alphaRows != 1 || betaRows != 0 {
		t.Fatalf("rows alpha=%d beta=%d, want 1 and 0", alphaRows, betaRows)
	}
	for name, expected := range map[string]int64{"alpha": 1, "beta": 1} {
		var version int64
		handle, err := provider.Open(ctx, pluginstorage.NamespaceName(name))
		if err != nil {
			t.Fatalf("reopen %s: %v", name, err)
		}
		if err := handle.DB().QueryRow(ctx,
			`SELECT max(version) FROM namespace_migrations WHERE namespace = $1`, name).Scan(&version); err != nil {
			t.Fatalf("read %s ledger: %v", name, err)
		}
		if version != expected {
			t.Fatalf("%s ledger version = %d, want %d", name, version, expected)
		}
	}
	if err := provider.Close(); err != nil {
		t.Fatalf("close provider: %v", err)
	}
	// Reopening converges (migrations are idempotent) and keeps the rows.
	reopened, err := pluginstorage.NewPostgres(pluginstorage.PostgresConfig{DSN: dsn}, defs)
	if err != nil {
		t.Fatalf("reopen provider: %v", err)
	}
	defer reopened.Close()
	again, err := reopened.Open(ctx, "alpha")
	if err != nil {
		t.Fatalf("reopen alpha: %v", err)
	}
	if err := again.DB().QueryRow(ctx, `SELECT count(*) FROM alpha_items`).Scan(&alphaRows); err != nil {
		t.Fatalf("recount alpha: %v", err)
	}
	if alphaRows != 1 {
		t.Fatalf("alpha rows after restart = %d, want 1", alphaRows)
	}
	t.Cleanup(func() {
		cleanup, err := pluginstorage.NewPostgres(pluginstorage.PostgresConfig{DSN: dsn}, defs)
		if err != nil {
			return
		}
		defer cleanup.Close()
		handle, err := cleanup.Open(ctx, "alpha")
		if err != nil {
			return
		}
		_, _ = handle.DB().Exec(ctx, `DROP SCHEMA IF EXISTS `+quote(prefix+"_alpha")+` CASCADE`)
		_, _ = handle.DB().Exec(ctx, `DROP SCHEMA IF EXISTS `+quote(prefix+"_beta")+` CASCADE`)
	})
}

func quote(value string) string { return `"` + strings.ReplaceAll(value, `"`, `""`) + `"` }

// TestPostgresReservedAndDuplicateSchemas pins the isolation guard: a provider
// refuses the host catalog schema (public or a configured core schema), the
// PostgreSQL reserved schemas, and two namespaces resolving to one schema.
func TestPostgresReservedAndDuplicateSchemas(t *testing.T) {
	for _, reserved := range []string{"public", "pg_catalog", "information_schema", "pg_toast"} {
		changed := testDefinitions("guard")
		changed[0].PostgresSchema = reserved
		if _, err := pluginstorage.NewPostgres(pluginstorage.PostgresConfig{
			DSN: "postgres://example/db",
		}, changed); err == nil {
			t.Fatalf("schema %q was accepted", reserved)
		}
	}
	changed := testDefinitions("guard")
	changed[0].PostgresSchema = "custom_core"
	if _, err := pluginstorage.NewPostgres(pluginstorage.PostgresConfig{
		DSN: "postgres://example/db", CoreSchema: "custom_core",
	}, changed); err == nil {
		t.Fatal("the configured core schema was accepted as a plugin namespace")
	}
	duplicate := testDefinitions("guard")
	duplicate[1].PostgresSchema = duplicate[0].PostgresSchema
	if _, err := pluginstorage.NewPostgres(pluginstorage.PostgresConfig{
		DSN: "postgres://example/db",
	}, duplicate); err == nil {
		t.Fatal("two namespaces resolving to one schema were accepted")
	}
	// An override that collides with another namespace's default is caught.
	overridden := testDefinitions("guard")
	if _, err := pluginstorage.NewPostgres(pluginstorage.PostgresConfig{
		DSN:     "postgres://example/db",
		Schemas: map[pluginstorage.NamespaceName]string{"beta": overridden[0].PostgresSchema},
	}, overridden); err == nil {
		t.Fatal("a schema override colliding with another namespace was accepted")
	}
}

// TestPostgresChecksumConcurrentOpenAndRemovedLedger covers the migration
// ledger contract against a real database.
func TestPostgresChecksumConcurrentOpenAndRemovedLedger(t *testing.T) {
	dsn := os.Getenv("KEEL_TEST_DSN")
	if dsn == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	ctx := context.Background()
	prefix := "ps_ledger_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	defs := testDefinitions(prefix)
	t.Cleanup(func() {
		cleanup, err := pluginstorage.NewPostgres(pluginstorage.PostgresConfig{DSN: dsn}, defs)
		if err != nil {
			return
		}
		defer cleanup.Close()
		if handle, err := cleanup.Open(context.Background(), "alpha"); err == nil {
			_, _ = handle.DB().Exec(context.Background(), `DROP SCHEMA IF EXISTS "`+prefix+`_alpha" CASCADE`)
		}
		if handle, err := cleanup.Open(context.Background(), "beta"); err == nil {
			_, _ = handle.DB().Exec(context.Background(), `DROP SCHEMA IF EXISTS "`+prefix+`_beta" CASCADE`)
		}
	})

	// Concurrent opens of the same namespace serialize on the migration lock.
	first, err := pluginstorage.NewPostgres(pluginstorage.PostgresConfig{DSN: dsn}, defs)
	if err != nil {
		t.Fatal(err)
	}
	second, err := pluginstorage.NewPostgres(pluginstorage.PostgresConfig{DSN: dsn}, defs)
	if err != nil {
		_ = first.Close()
		t.Fatal(err)
	}
	errs := make(chan error, 4)
	for _, provider := range []pluginstorage.Provider{first, second} {
		go func(p pluginstorage.Provider) {
			_, err := p.Open(ctx, "alpha")
			errs <- err
		}(provider)
	}
	for index := 0; index < 2; index++ {
		if err := <-errs; err != nil {
			t.Fatalf("concurrent open: %v", err)
		}
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}

	// An edited historical migration is refused by checksum.
	edited := testDefinitions(prefix)
	edited[0].PostgresMigrations[0].Statements = []string{
		`CREATE TABLE IF NOT EXISTS alpha_items (tenant_id text NOT NULL, id text NOT NULL, extra text, PRIMARY KEY (tenant_id, id))`,
	}
	changedProvider, err := pluginstorage.NewPostgres(pluginstorage.PostgresConfig{DSN: dsn}, edited)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := changedProvider.Open(ctx, "alpha"); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		_ = changedProvider.Close()
		t.Fatalf("edited migration = %v, want checksum mismatch", err)
	}
	_ = changedProvider.Close()

	// Losing the ledger row re-applies the (idempotent) migration rather than
	// failing or silently accepting an unrecorded schema.
	reopened, err := pluginstorage.NewPostgres(pluginstorage.PostgresConfig{DSN: dsn}, defs)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := reopened.Open(ctx, "alpha")
	if err != nil {
		_ = reopened.Close()
		t.Fatal(err)
	}
	if _, err := handle.DB().Exec(ctx,
		`DELETE FROM namespace_migrations WHERE namespace = 'alpha' AND version = 1`); err != nil {
		_ = reopened.Close()
		t.Fatal(err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := pluginstorage.NewPostgres(pluginstorage.PostgresConfig{DSN: dsn}, defs)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	restored, err := again.Open(ctx, "alpha")
	if err != nil {
		t.Fatalf("reopen after ledger loss: %v", err)
	}
	var version int64
	if err := restored.DB().QueryRow(ctx,
		`SELECT max(version) FROM namespace_migrations WHERE namespace = 'alpha'`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != 1 {
		t.Fatalf("restored ledger version = %d, want 1", version)
	}
}

// TestPostgresDisableRLS pins the managed-cluster escape hatch: no policies are
// installed and the namespace reports RowLevelSecurity=false.
func TestPostgresDisableRLS(t *testing.T) {
	dsn := os.Getenv("KEEL_TEST_DSN")
	if dsn == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	ctx := context.Background()
	prefix := "ps_norls_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	defs := testDefinitions(prefix)
	provider, err := pluginstorage.NewPostgres(pluginstorage.PostgresConfig{
		DSN: dsn, DisableRLS: true,
	}, defs)
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()
	handle, err := provider.Open(ctx, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if handle.Capabilities().RowLevelSecurity {
		t.Fatal("DisableRLS namespace still claims row-level security")
	}
	var enabled bool
	if err := handle.DB().QueryRow(ctx, `
		SELECT c.relrowsecurity FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		 WHERE n.nspname = $1 AND c.relname = 'alpha_items'`, prefix+"_alpha").Scan(&enabled); err != nil {
		t.Fatal(err)
	}
	if enabled {
		t.Fatal("DisableRLS namespace enabled row security")
	}
	t.Cleanup(func() {
		cleanup, err := pluginstorage.NewPostgres(pluginstorage.PostgresConfig{DSN: dsn, DisableRLS: true}, defs)
		if err != nil {
			return
		}
		defer cleanup.Close()
		handle, err := cleanup.Open(context.Background(), "alpha")
		if err != nil {
			return
		}
		_, _ = handle.DB().Exec(context.Background(), `DROP SCHEMA IF EXISTS "`+prefix+`_alpha" CASCADE`)
	})
}

// TestPostgresQualifiedNameIsNotAnAPIBoundary narrows the isolation claim: the
// public API gives no way to combine namespaces, but one database role can
// still write a qualified name. A hard boundary needs separate roles/databases.
func TestPostgresQualifiedNameIsNotAnAPIBoundary(t *testing.T) {
	dsn := os.Getenv("KEEL_TEST_DSN")
	if dsn == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	ctx := context.Background()
	prefix := "ps_qual_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	defs := testDefinitions(prefix)
	provider, err := pluginstorage.NewPostgres(pluginstorage.PostgresConfig{DSN: dsn}, defs)
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()
	alpha, err := provider.Open(ctx, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	beta, err := provider.Open(ctx, "beta")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := beta.DB().Exec(ctx, `INSERT INTO beta_items (tenant_id, id) VALUES ('t', 'x')`); err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := alpha.DB().QueryRow(ctx,
		`SELECT count(*) FROM "`+prefix+`_beta".beta_items`).Scan(&rows); err != nil {
		t.Fatalf("qualified cross-schema read: %v", err)
	}
	if rows != 1 {
		t.Fatalf("qualified cross-schema rows = %d, want 1", rows)
	}
	t.Cleanup(func() {
		cleanup, err := pluginstorage.NewPostgres(pluginstorage.PostgresConfig{DSN: dsn}, defs)
		if err != nil {
			return
		}
		defer cleanup.Close()
		for _, name := range []string{"alpha", "beta"} {
			if handle, err := cleanup.Open(context.Background(), pluginstorage.NamespaceName(name)); err == nil {
				_, _ = handle.DB().Exec(context.Background(), `DROP SCHEMA IF EXISTS "`+prefix+`_`+name+`" CASCADE`)
			}
		}
	})
}

// TestPostgresNamespaceRLSEnforcedForRestrictedRole proves the namespace
// policies are real database enforcement, not only query predicates: without
// app.tenant_id a restricted role sees nothing, with it sees only its tenant,
// and a cross-tenant insert is refused.
func TestPostgresNamespaceRLSEnforcedForRestrictedRole(t *testing.T) {
	dsn := os.Getenv("KEEL_TEST_DSN")
	if dsn == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	ctx := context.Background()
	prefix := "ps_rls_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	defs := testDefinitions(prefix)
	provider, err := pluginstorage.NewPostgres(pluginstorage.PostgresConfig{DSN: dsn}, defs)
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()
	alpha, err := provider.Open(ctx, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := alpha.DB().Exec(ctx,
		`INSERT INTO alpha_items (tenant_id, id) VALUES ('tenant-a', 'a1'), ('tenant-a', 'a2'), ('tenant-b', 'b1')`); err != nil {
		t.Fatal(err)
	}

	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	role := "ps_rls_role_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	roleIdent := `"` + role + `"`
	var currentUser string
	if err := admin.QueryRow(ctx, `SELECT current_user`).Scan(&currentUser); err != nil {
		t.Fatal(err)
	}
	userIdent := `"` + strings.ReplaceAll(currentUser, `"`, `""`) + `"`
	if _, err := admin.Exec(ctx, `CREATE ROLE `+roleIdent+` NOLOGIN`); err != nil {
		admin.Close(ctx)
		t.Fatalf("create restricted role: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		conn, err := pgx.Connect(cleanupCtx, dsn)
		if err == nil {
			_, _ = conn.Exec(cleanupCtx, `RESET ROLE`)
			_, _ = conn.Exec(cleanupCtx, `DROP OWNED BY `+roleIdent)
			_, _ = conn.Exec(cleanupCtx, `REVOKE `+roleIdent+` FROM `+userIdent)
			_, _ = conn.Exec(cleanupCtx, `DROP ROLE `+roleIdent)
			conn.Close(cleanupCtx)
		}
		cleanup, err := pluginstorage.NewPostgres(pluginstorage.PostgresConfig{DSN: dsn}, defs)
		if err != nil {
			return
		}
		defer cleanup.Close()
		if handle, err := cleanup.Open(context.Background(), "alpha"); err == nil {
			_, _ = handle.DB().Exec(context.Background(), `DROP SCHEMA IF EXISTS "`+prefix+`_alpha" CASCADE`)
		}
	})
	if _, err := admin.Exec(ctx, `GRANT `+roleIdent+` TO `+userIdent); err != nil {
		t.Fatalf("grant role: %v", err)
	}
	if _, err := admin.Exec(ctx, `GRANT USAGE ON SCHEMA "`+prefix+`_alpha" TO `+roleIdent); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA "`+prefix+`_alpha" TO `+roleIdent); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `SET search_path TO "`+prefix+`_alpha"`); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `SET ROLE `+roleIdent); err != nil {
		t.Fatal(err)
	}
	var withoutScope int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM alpha_items`).Scan(&withoutScope); err != nil {
		t.Fatalf("count without scope: %v", err)
	}
	if withoutScope != 0 {
		t.Fatalf("unset tenant saw %d rows, want 0", withoutScope)
	}
	if _, err := admin.Exec(ctx, `SELECT set_config('app.tenant_id', 'tenant-a', false)`); err != nil {
		t.Fatal(err)
	}
	var withScope int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM alpha_items`).Scan(&withScope); err != nil {
		t.Fatalf("count with scope: %v", err)
	}
	if withScope != 2 {
		t.Fatalf("tenant-a saw %d rows, want 2", withScope)
	}
	if _, err := admin.Exec(ctx,
		`INSERT INTO alpha_items (tenant_id, id) VALUES ('tenant-b', 'forged')`); err == nil {
		t.Fatal("cross-tenant insert was accepted under tenant-a's scope")
	}
	admin.Close(ctx)
}

// TestDefinitionValidation pins the identifier/file rules that keep migrations
// and derived names safe.
func TestDefinitionValidation(t *testing.T) {
	base := testDefinitions("valid")[0]
	cases := []struct {
		name string
		edit func(*pluginstorage.Definition)
	}{
		{"unsafe namespace", func(def *pluginstorage.Definition) { def.Name = "Bad-Name" }},
		{"unsafe tenant table", func(def *pluginstorage.Definition) { def.TenantTables = []string{"items; DROP TABLE x"} }},
		{"absolute sqlite file", func(def *pluginstorage.Definition) { def.SQLiteFile = "/tmp/escape.db" }},
		{"separator sqlite file", func(def *pluginstorage.Definition) { def.SQLiteFile = "../escape.db" }},
		{"shared without owner", func(def *pluginstorage.Definition) { def.SharedSQLiteFile = true }},
		{"shared unsafe ledger", func(def *pluginstorage.Definition) {
			def.SharedSQLiteFile = true
			def.SharedOwner = &pluginstorage.SQLiteOwner{ApplicationID: 1, LedgerTable: "x; DROP"}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			def := base
			tc.edit(&def)
			if _, err := pluginstorage.NewPostgres(pluginstorage.PostgresConfig{DSN: "postgres://example/db"},
				[]pluginstorage.Definition{def}); err == nil {
				t.Fatal("invalid definition was accepted by the PostgreSQL provider")
			}
			if _, err := pluginstorage.NewSQLite(pluginstorage.SQLiteConfig{BaseDir: t.TempDir()},
				[]pluginstorage.Definition{def}); err == nil {
				t.Fatal("invalid definition was accepted by the SQLite provider")
			}
		})
	}
	// A single-letter namespace derives a valid schema and is accepted.
	valid := testDefinitions("valid")[0]
	valid.PostgresSchema = ""
	valid.Name = "a"
	if _, err := pluginstorage.NewPostgres(pluginstorage.PostgresConfig{DSN: "postgres://example/db"},
		[]pluginstorage.Definition{valid}); err != nil {
		t.Fatalf("valid single-letter namespace: %v", err)
	}
}

// TestUnknownNamespaceFailsClosed pins the missing-namespace negative path: a
// provider only opens the definitions it was configured with.
func TestUnknownNamespaceFailsClosed(t *testing.T) {
	provider, err := pluginstorage.NewPostgres(
		pluginstorage.PostgresConfig{DSN: "postgres://example.invalid/keel"},
		testDefinitions("unknown"),
	)
	if err != nil {
		t.Fatalf("new provider: %v", err)
	}
	if _, err := provider.Open(context.Background(), pluginstorage.NamespaceName("gamma")); !errors.Is(err, pluginstorage.ErrUnknownNamespace) {
		t.Fatalf("open unknown namespace = %v, want ErrUnknownNamespace", err)
	}
}
