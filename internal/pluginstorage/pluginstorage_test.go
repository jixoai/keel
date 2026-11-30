package pluginstorage_test

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"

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
					`CREATE TABLE alpha_items (tenant_id text NOT NULL, id text NOT NULL, PRIMARY KEY (tenant_id, id))`,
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
					`CREATE TABLE beta_items (tenant_id text NOT NULL, id text NOT NULL, PRIMARY KEY (tenant_id, id))`,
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
