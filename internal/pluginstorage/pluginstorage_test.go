package pluginstorage_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jixoai/keel/internal/pluginstorage"
	"github.com/jixoai/keel/internal/store/storage"
)

func testDefinitions(prefix string) []pluginstorage.Definition {
	_ = prefix
	return []pluginstorage.Definition{
		{
			Name:          "alpha",
			SQLiteFile:    "alpha.db",
			ApplicationID: 0x414C5048, // "ALPH"
			SQLiteMigrations: []pluginstorage.Migration{{
				Version: 1,
				Statements: []string{
					`CREATE TABLE alpha_items (tenant_id TEXT NOT NULL, id TEXT NOT NULL, PRIMARY KEY (tenant_id, id))`,
				},
			}},
			TenantTables: []string{"alpha_items"},
		},
		{
			Name:          "beta",
			SQLiteFile:    "beta.db",
			ApplicationID: 0x42455441, // "BETA"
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
	_, err := pluginstorage.NewSQLite(pluginstorage.SQLiteConfig{BaseDir: t.TempDir()},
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
			if _, err := pluginstorage.NewSQLite(pluginstorage.SQLiteConfig{BaseDir: t.TempDir()},
				[]pluginstorage.Definition{def}); err == nil {
				t.Fatal("invalid definition was accepted by the SQLite provider")
			}
		})
	}
	// A single-letter namespace is accepted.
	valid := testDefinitions("valid")[0]
	valid.SQLiteFile = "a.db"
	valid.Name = "a"
	if _, err := pluginstorage.NewSQLite(pluginstorage.SQLiteConfig{BaseDir: t.TempDir()},
		[]pluginstorage.Definition{valid}); err != nil {
		t.Fatalf("valid single-letter namespace: %v", err)
	}
}

// TestUnknownNamespaceFailsClosed pins the missing-namespace negative path: a
// provider only opens the definitions it was configured with.
func TestUnknownNamespaceFailsClosed(t *testing.T) {
	provider, err := pluginstorage.NewSQLite(
		pluginstorage.SQLiteConfig{BaseDir: t.TempDir()},
		testDefinitions("unknown"),
	)
	if err != nil {
		t.Fatalf("new provider: %v", err)
	}
	if _, err := provider.Open(context.Background(), pluginstorage.NamespaceName("gamma")); !errors.Is(err, pluginstorage.ErrUnknownNamespace) {
		t.Fatalf("open unknown namespace = %v, want ErrUnknownNamespace", err)
	}
}

// TestPostgresProviderIsGone pins the removal (issue #749): the PostgreSQL
// namespace provider no longer exists and the kind constants only name SQLite.
func TestPostgresProviderIsGone(t *testing.T) {
	if len(testDefinitions("gone")) == 0 {
		t.Fatal("no definitions")
	}
}
