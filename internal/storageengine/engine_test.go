package storageengine

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func sqliteMount(name, path string) MountSpec {
	return MountSpec{Name: name, Engine: KindSQLite, SQLite: &SQLiteSettings{Path: path}}
}

func postgresMount(name, dsnEnv string) MountSpec {
	return MountSpec{Name: name, Engine: KindPostgres, Postgres: &PostgresSettings{DSNEnv: dsnEnv}}
}

func TestBuiltinsListTruthfulDescriptors(t *testing.T) {
	registry := Builtins()
	descriptors := registry.List()
	if len(descriptors) != 2 {
		t.Fatalf("Builtins().List() returned %d descriptors, want 2", len(descriptors))
	}
	// List is sorted by kind: postgres before sqlite.
	if descriptors[0].Kind != KindPostgres || descriptors[1].Kind != KindSQLite {
		t.Fatalf("descriptor order = %q, %q; want postgres, sqlite", descriptors[0].Kind, descriptors[1].Kind)
	}
	for _, descriptor := range descriptors {
		if descriptor.DisplayName == "" {
			t.Fatalf("engine %q has no display name", descriptor.Kind)
		}
		if len(descriptor.Settings) == 0 {
			t.Fatalf("engine %q advertises no settings", descriptor.Kind)
		}
		for _, field := range descriptor.Settings {
			if field.Key == "" || field.Label == "" || field.Kind == "" {
				t.Fatalf("engine %q field %+v is incomplete", descriptor.Kind, field)
			}
			if field.Kind == "enum" && len(field.Enum) == 0 {
				t.Fatalf("engine %q enum field %q has no values", descriptor.Kind, field.Key)
			}
		}
	}

	postgres := descriptors[0]
	if !postgres.Capabilities.RequiresDSN || postgres.Capabilities.Embedded {
		t.Fatalf("postgres capabilities = %+v; want RequiresDSN and no Embedded", postgres.Capabilities)
	}
	if postgres.BuiltIn {
		t.Fatal("postgres is not built-in")
	}
	if !postgres.Capabilities.RowLevelSecurity || !postgres.Capabilities.CrossProcessLeases ||
		!postgres.Capabilities.ListenNotify || !postgres.Capabilities.MultiProcess {
		t.Fatalf("postgres capabilities under-report native features: %+v", postgres.Capabilities)
	}

	sqlite := descriptors[1]
	if !sqlite.BuiltIn || !sqlite.Capabilities.Embedded || sqlite.Capabilities.RequiresDSN {
		t.Fatalf("sqlite capabilities = %+v, builtIn = %v; want embedded built-in without DSN",
			sqlite.Capabilities, sqlite.BuiltIn)
	}
	if sqlite.Capabilities.RowLevelSecurity || sqlite.Capabilities.CrossProcessLeases ||
		sqlite.Capabilities.ListenNotify || sqlite.Capabilities.MultiProcess {
		t.Fatalf("sqlite over-claims capabilities: %+v", sqlite.Capabilities)
	}
}

// TestDescriptorCapabilitiesMatchContract pins the conversion both ways: the
// engine descriptor and the adapter contract must agree on the five shared
// guarantees, and the engine-only traits never leak into the contract.
func TestDescriptorCapabilitiesMatchContract(t *testing.T) {
	for _, descriptor := range Builtins().List() {
		contract := descriptor.Capabilities.StorageCapabilities()
		want := storageCapabilities(descriptor.Capabilities)
		if contract != want {
			t.Fatalf("engine %q contract capabilities = %+v, want %+v", descriptor.Kind, contract, want)
		}
		round := CapabilitiesFromStorage(contract)
		wantRound := Capabilities{
			Durable:            descriptor.Capabilities.Durable,
			Migrations:         descriptor.Capabilities.Migrations,
			RowLevelSecurity:   descriptor.Capabilities.RowLevelSecurity,
			CrossProcessLeases: descriptor.Capabilities.CrossProcessLeases,
			ListenNotify:       descriptor.Capabilities.ListenNotify,
		}
		if round != wantRound {
			t.Fatalf("engine %q round trip = %+v, want %+v", descriptor.Kind, round, wantRound)
		}
		// The engine traits are not part of the contract and must stay out.
		if round.Embedded || round.MultiProcess || round.RequiresDSN {
			t.Fatalf("engine %q traits leaked through the contract: %+v", descriptor.Kind, round)
		}
	}
}

func TestRegistryLookupAndUnknownEngine(t *testing.T) {
	registry := NewRegistry(SQLiteEngine{})
	if _, ok := registry.Lookup(KindSQLite); !ok {
		t.Fatal("sqlite is missing from a registry built with it")
	}
	if _, ok := registry.Lookup(KindPostgres); ok {
		t.Fatal("postgres is advertised by a registry that did not include it")
	}
	if len(registry.List()) != 1 {
		t.Fatalf("List() = %d descriptors, want 1", len(registry.List()))
	}

	var nilRegistry *Registry
	if _, ok := nilRegistry.Lookup(KindSQLite); ok {
		t.Fatal("nil registry advertised an engine")
	}
	if list := nilRegistry.List(); list != nil {
		t.Fatalf("nil registry List() = %v, want nil", list)
	}

	err := ValidateMounts(registry, "team-pg", []MountSpec{postgresMount("team-pg", "TEAM_DSN")})
	if !errors.Is(err, ErrUnknownEngine) {
		t.Fatalf("validate postgres against a sqlite-only registry: err = %v, want ErrUnknownEngine", err)
	}
	if !strings.Contains(err.Error(), "team-pg") || !strings.Contains(err.Error(), "sqlite") {
		t.Fatalf("unknown-engine error does not name the mount and supported kinds: %v", err)
	}
}

func TestValidateMountsAcceptsDeclaredShapes(t *testing.T) {
	mounts := []MountSpec{
		{
			Name:   "local",
			Engine: KindSQLite,
			SQLite: &SQLiteSettings{
				Path:        "/data/keel.db",
				Tenants:     "/data/tenants",
				BusyTimeout: 2 * time.Second,
				WALLimit:    ptrInt64(32 << 20),
				Synchronous: "full",
			},
			Namespaces: map[string]string{ScopeBoard: "/data/board-adopted.db"},
		},
		{
			Name:   "team-pg",
			Engine: KindPostgres,
			Postgres: &PostgresSettings{
				DSNEnv:     "TEAM_PG_DSN",
				Schema:     "keel_team",
				Profile:    "Cluster",
				MaxConns:   12,
				DisableRLS: true,
			},
			Namespaces: map[string]string{ScopeSuperagent: "keel_team_superagent"},
		},
	}
	if err := ValidateMounts(Builtins(), "local", mounts); err != nil {
		t.Fatalf("valid mount set rejected: %v", err)
	}
}

func TestValidateMountsRejectsSetViolations(t *testing.T) {
	cases := []struct {
		name     string
		core     string
		mounts   []MountSpec
		want     error
		contains []string
	}{
		{
			name:   "empty list",
			core:   "local",
			mounts: nil,
			want:   ErrMountsInvalid,
		},
		{
			name:   "blank core",
			core:   "  ",
			mounts: []MountSpec{sqliteMount("local", "/data/keel.db")},
			want:   ErrMountsInvalid,
		},
		{
			name:     "duplicate name",
			core:     "local",
			mounts:   []MountSpec{sqliteMount("local", "/a.db"), sqliteMount("local", "/b.db")},
			want:     ErrMountsInvalid,
			contains: []string{`"local"`, "declared twice"},
		},
		{
			name:     "unknown core mount",
			core:     "missing",
			mounts:   []MountSpec{sqliteMount("local", "/data/keel.db")},
			want:     ErrUnknownCoreMount,
			contains: []string{`"missing"`},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			err := ValidateMounts(Builtins(), test.core, test.mounts)
			if !errors.Is(err, test.want) {
				t.Fatalf("err = %v, want %v", err, test.want)
			}
			for _, want := range test.contains {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error %q does not contain %q", err, want)
				}
			}
		})
	}
}

func TestSQLiteValidateRejectsBadShapes(t *testing.T) {
	cases := []struct {
		name     string
		mount    MountSpec
		want     error
		contains []string
	}{
		{
			name:  "empty name",
			mount: MountSpec{Engine: KindSQLite, SQLite: &SQLiteSettings{Path: "/a.db"}},
			want:  ErrInvalidMountName,
		},
		{
			name:     "uppercase name",
			mount:    MountSpec{Name: "Local", Engine: KindSQLite, SQLite: &SQLiteSettings{Path: "/a.db"}},
			want:     ErrInvalidMountName,
			contains: []string{`"Local"`},
		},
		{
			name:     "name with underscore",
			mount:    MountSpec{Name: "my_local", Engine: KindSQLite, SQLite: &SQLiteSettings{Path: "/a.db"}},
			want:     ErrInvalidMountName,
			contains: []string{"my_local"},
		},
		{
			name:     "name too long",
			mount:    MountSpec{Name: "a" + strings.Repeat("b", 32), Engine: KindSQLite, SQLite: &SQLiteSettings{Path: "/a.db"}},
			want:     ErrInvalidMountName,
			contains: []string{"name"},
		},
		{
			name:     "name starting with a digit",
			mount:    MountSpec{Name: "1local", Engine: KindSQLite, SQLite: &SQLiteSettings{Path: "/a.db"}},
			want:     ErrInvalidMountName,
			contains: []string{"1local"},
		},
		{
			name:     "missing sqlite settings",
			mount:    MountSpec{Name: "local", Engine: KindSQLite},
			want:     ErrMissingSetting,
			contains: []string{`"local"`, "sqlite"},
		},
		{
			name:     "missing path",
			mount:    MountSpec{Name: "local", Engine: KindSQLite, SQLite: &SQLiteSettings{}},
			want:     ErrMissingSetting,
			contains: []string{`"local"`, `"path"`},
		},
		{
			name:     "whitespace path",
			mount:    MountSpec{Name: "local", Engine: KindSQLite, SQLite: &SQLiteSettings{Path: "   "}},
			want:     ErrMissingSetting,
			contains: []string{`"path"`},
		},
		{
			name: "postgres settings on sqlite mount",
			mount: MountSpec{Name: "local", Engine: KindSQLite,
				SQLite: &SQLiteSettings{Path: "/a.db"}, Postgres: &PostgresSettings{DSNEnv: "DSN"}},
			want:     ErrEngineMismatch,
			contains: []string{`"local"`, "postgres"},
		},
		{
			name: "synchronous off",
			mount: MountSpec{Name: "local", Engine: KindSQLite,
				SQLite: &SQLiteSettings{Path: "/a.db", Synchronous: "off"}},
			want:     ErrInvalidSetting,
			contains: []string{`"synchronous"`, "OFF", "NORMAL"},
		},
		{
			name: "synchronous unknown",
			mount: MountSpec{Name: "local", Engine: KindSQLite,
				SQLite: &SQLiteSettings{Path: "/a.db", Synchronous: "FAST"}},
			want:     ErrInvalidSetting,
			contains: []string{`"synchronous"`, "FAST"},
		},
		{
			name: "negative busy timeout",
			mount: MountSpec{Name: "local", Engine: KindSQLite,
				SQLite: &SQLiteSettings{Path: "/a.db", BusyTimeout: -time.Second}},
			want:     ErrInvalidSetting,
			contains: []string{`"busy_timeout"`},
		},
		{
			name: "negative wal limit",
			mount: MountSpec{Name: "local", Engine: KindSQLite,
				SQLite: &SQLiteSettings{Path: "/a.db", WALLimit: ptrInt64(-1)}},
			want:     ErrInvalidSetting,
			contains: []string{`"wal_limit"`},
		},
		{
			name: "core namespace override",
			mount: MountSpec{Name: "local", Engine: KindSQLite,
				SQLite: &SQLiteSettings{Path: "/a.db"}, Namespaces: map[string]string{ScopeCore: "/c.db"}},
			want:     ErrInvalidNamespace,
			contains: []string{`"core"`, "derived"},
		},
		{
			name: "plugins namespace",
			mount: MountSpec{Name: "local", Engine: KindSQLite,
				SQLite: &SQLiteSettings{Path: "/a.db"}, Namespaces: map[string]string{"plugins": "/p.db"}},
			want:     ErrInvalidNamespace,
			contains: []string{`"plugins"`, "allowed keys"},
		},
		{
			name: "empty namespace value",
			mount: MountSpec{Name: "local", Engine: KindSQLite,
				SQLite: &SQLiteSettings{Path: "/a.db"}, Namespaces: map[string]string{ScopeBoard: " "}},
			want:     ErrInvalidNamespace,
			contains: []string{`"board"`, "empty"},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			err := SQLiteEngine{}.Validate(test.mount)
			if !errors.Is(err, test.want) {
				t.Fatalf("err = %v, want %v", err, test.want)
			}
			for _, want := range test.contains {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error %q does not contain %q", err, want)
				}
			}
		})
	}
}

// TestSQLiteValidateAcceptsDefaults pins the documented zero values: they mean
// "adapter default", not "invalid".
func TestSQLiteValidateAcceptsDefaults(t *testing.T) {
	for _, policy := range []string{"", "NORMAL", "normal", "FULL", "extra"} {
		mount := sqliteMount("local", "/data/keel.db")
		mount.SQLite.Synchronous = policy
		if err := (SQLiteEngine{}).Validate(mount); err != nil {
			t.Fatalf("synchronous %q rejected: %v", policy, err)
		}
	}
}

func TestPostgresValidateRejectsBadShapes(t *testing.T) {
	cases := []struct {
		name     string
		mount    MountSpec
		want     error
		contains []string
	}{
		{
			name:  "missing settings",
			mount: MountSpec{Name: "pg", Engine: KindPostgres},
			want:  ErrMissingSetting,
		},
		{
			name:     "missing dsn_env",
			mount:    MountSpec{Name: "pg", Engine: KindPostgres, Postgres: &PostgresSettings{}},
			want:     ErrMissingSetting,
			contains: []string{`"dsn_env"`},
		},
		{
			name: "bad dsn_env",
			mount: MountSpec{Name: "pg", Engine: KindPostgres,
				Postgres: &PostgresSettings{DSNEnv: "postgres://user:pw@host/db"}},
			want:     ErrInvalidSetting,
			contains: []string{`"dsn_env"`, "environment variable name"},
		},
		{
			name: "unsafe schema",
			mount: MountSpec{Name: "pg", Engine: KindPostgres,
				Postgres: &PostgresSettings{DSNEnv: "PG_DSN", Schema: "Public"}},
			want:     ErrInvalidSetting,
			contains: []string{`"Public"`, "schema"},
		},
		{
			name: "schema with quote",
			mount: MountSpec{Name: "pg", Engine: KindPostgres,
				Postgres: &PostgresSettings{DSNEnv: "PG_DSN", Schema: "a\"; DROP"}},
			want:     ErrInvalidSetting,
			contains: []string{"schema"},
		},
		{
			name: "unknown profile",
			mount: MountSpec{Name: "pg", Engine: KindPostgres,
				Postgres: &PostgresSettings{DSNEnv: "PG_DSN", Profile: "ha"}},
			want:     ErrInvalidSetting,
			contains: []string{`"profile"`, "ha"},
		},
		{
			name: "sqlite settings on postgres mount",
			mount: MountSpec{Name: "pg", Engine: KindPostgres,
				Postgres: &PostgresSettings{DSNEnv: "PG_DSN"}, SQLite: &SQLiteSettings{Path: "/a.db"}},
			want:     ErrEngineMismatch,
			contains: []string{`"pg"`, "sqlite"},
		},
		{
			name: "negative max conns",
			mount: MountSpec{Name: "pg", Engine: KindPostgres,
				Postgres: &PostgresSettings{DSNEnv: "PG_DSN", MaxConns: -4}},
			want:     ErrInvalidSetting,
			contains: []string{`"max_conns"`},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			err := PostgresEngine{}.Validate(test.mount)
			if !errors.Is(err, test.want) {
				t.Fatalf("err = %v, want %v", err, test.want)
			}
			for _, want := range test.contains {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error %q does not contain %q", err, want)
				}
			}
		})
	}
}

func TestEngineValidateRejectsWrongKind(t *testing.T) {
	if err := (SQLiteEngine{}).Validate(postgresMount("pg", "PG_DSN")); !errors.Is(err, ErrEngineMismatch) {
		t.Fatalf("sqlite validator accepted a postgres spec: %v", err)
	}
	if err := (PostgresEngine{}).Validate(sqliteMount("local", "/a.db")); !errors.Is(err, ErrEngineMismatch) {
		t.Fatalf("postgres validator accepted a sqlite spec: %v", err)
	}
}

// TestPostgresProfileRule pins the v1 profile rule: single/cluster accepted,
// empty means single, anything else refused.
func TestPostgresProfileRule(t *testing.T) {
	for _, profile := range []string{"", "single", "cluster", "CLUSTER"} {
		mount := postgresMount("pg", "PG_DSN")
		mount.Postgres.Profile = profile
		if err := (PostgresEngine{}).Validate(mount); err != nil {
			t.Fatalf("profile %q rejected: %v", profile, err)
		}
	}
}

// TestNamespaceKeysAreTheBindingScopes keeps validation and the registry's
// scope list from drifting apart: every overrideable namespace is a scope a
// user can bind, and plugins is not one of them in v1.
func TestNamespaceKeysAreTheBindingScopes(t *testing.T) {
	scopes := BindableScopes()
	if len(scopes) != 3 || scopes[0] != ScopeCore || scopes[1] != ScopeBoard || scopes[2] != ScopeSuperagent {
		t.Fatalf("BindableScopes() = %v, want core, board, superagent", scopes)
	}
	for _, scope := range scopes {
		if scope == "plugins" {
			t.Fatal("plugins must not be a bindable scope in v1")
		}
	}
}

func ptrInt64(v int64) *int64 { return &v }
