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

func TestBuiltinsListTruthfulDescriptors(t *testing.T) {
	registry := Builtins()
	descriptors := registry.List()
	if len(descriptors) != 1 {
		t.Fatalf("Builtins().List() returned %d descriptors, want 1", len(descriptors))
	}
	sqlite := descriptors[0]
	if sqlite.Kind != KindSQLite {
		t.Fatalf("descriptor kind = %q, want sqlite", sqlite.Kind)
	}
	if sqlite.DisplayName == "" {
		t.Fatal("sqlite has no display name")
	}
	if len(sqlite.Settings) == 0 {
		t.Fatal("sqlite advertises no settings")
	}
	for _, field := range sqlite.Settings {
		if field.Key == "" || field.Label == "" || field.Kind == "" {
			t.Fatalf("sqlite field %+v is incomplete", field)
		}
		if field.Kind == "enum" && len(field.Enum) == 0 {
			t.Fatalf("sqlite enum field %q has no values", field.Key)
		}
	}
	if !sqlite.BuiltIn || !sqlite.Capabilities.Embedded || sqlite.Capabilities.RequiresDSN {
		t.Fatalf("sqlite capabilities = %+v, builtIn = %v; want embedded built-in without DSN",
			sqlite.Capabilities, sqlite.BuiltIn)
	}
	if sqlite.Capabilities.RowLevelSecurity || sqlite.Capabilities.CrossProcessLeases ||
		sqlite.Capabilities.ListenNotify || sqlite.Capabilities.MultiProcess {
		t.Fatalf("sqlite over-claims capabilities: %+v", sqlite.Capabilities)
	}
	if !sqlite.Capabilities.Durable || !sqlite.Capabilities.Migrations {
		t.Fatalf("sqlite under-claims durable/migrations: %+v", sqlite.Capabilities)
	}
}

// TestPostgresEngineIsGone pins the owner decision (#749): the postgres engine
// is not compiled in, no engine kind is registered under it, and configuring
// engine = "postgres" fails with ErrUnknownEngine naming the supported kind.
func TestPostgresEngineIsGone(t *testing.T) {
	const removed = Kind("postgres")
	if _, ok := Builtins().Lookup(removed); ok {
		t.Fatal("Builtins() still advertises the removed postgres engine")
	}
	if _, ok := NewRegistry(SQLiteEngine{}).Lookup(removed); ok {
		t.Fatal("a sqlite-only registry advertises postgres")
	}
	err := ValidateMounts(Builtins(), "team-pg", []MountSpec{{Name: "team-pg", Engine: removed}})
	if !errors.Is(err, ErrUnknownEngine) {
		t.Fatalf("validate engine=postgres: err = %v, want ErrUnknownEngine", err)
	}
	if !strings.Contains(err.Error(), "team-pg") || !strings.Contains(err.Error(), "sqlite") {
		t.Fatalf("unknown-engine error does not name the mount and supported kinds: %v", err)
	}
	if strings.Contains(err.Error(), "postgres,") || strings.Contains(err.Error(), "(none)") {
		t.Fatalf("unknown-engine error lists postgres as supported: %v", err)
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

	err := ValidateMounts(registry, "team-pg", []MountSpec{{Name: "team-pg", Engine: Kind("postgres")}})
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
			Name:       "team-board",
			Engine:     KindSQLite,
			SQLite:     &SQLiteSettings{Path: "/data/team.db", Synchronous: "FULL"},
			Namespaces: map[string]string{ScopeSuperagent: "/data/team-superagent.db"},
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

func TestEngineValidateRejectsWrongKind(t *testing.T) {
	mount := sqliteMount("local", "/a.db")
	mount.Engine = Kind("postgres")
	if err := (SQLiteEngine{}).Validate(mount); !errors.Is(err, ErrEngineMismatch) {
		t.Fatalf("sqlite validator accepted a postgres spec: %v", err)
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
