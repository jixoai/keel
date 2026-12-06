package storagemount

// The DSN transform is pure string work, so these tests carry no build tag: a
// regression in it must fail in the default build (which CI runs first), not
// only under -tags sqlite.

import (
	"net/url"
	"strings"
	"testing"

	"github.com/jixoai/keel/internal/storageengine"
)

func TestPostgresDSNWithSchemaURLForms(t *testing.T) {
	cases := []struct {
		name   string
		dsn    string
		schema string
		want   string
	}{
		{
			name:   "url without query",
			dsn:    "postgres://keel:pw@db:5432/keel",
			schema: "keel_team",
			want:   "postgres://keel:pw@db:5432/keel?search_path=keel_team",
		},
		{
			name:   "postgresql scheme",
			dsn:    "postgresql://keel@db/keel",
			schema: "keel_team",
			want:   "postgresql://keel@db/keel?search_path=keel_team",
		},
		{
			// An existing query keeps its other parameters and gains one.
			name:   "url with existing query",
			dsn:    "postgres://db/keel?sslmode=require&application_name=keel",
			schema: "keel_team",
			// url.Values.Encode sorts keys, so application_name comes first.
			want: "postgres://db/keel?application_name=keel&search_path=keel_team&sslmode=require",
		},
		{
			name:   "url already carrying search_path",
			dsn:    "postgres://db/keel?search_path=public",
			schema: "keel_team",
			want:   "postgres://db/keel?search_path=keel_team",
		},
		{
			name:   "public needs no parameter",
			dsn:    "postgres://db/keel",
			schema: "public",
			want:   "postgres://db/keel",
		},
		{
			name:   "empty schema means public",
			dsn:    "postgres://db/keel?sslmode=require",
			schema: "",
			want:   "postgres://db/keel?sslmode=require",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got := postgresDSNWithSchema(test.dsn, test.schema)
			if got != test.want {
				t.Fatalf("postgresDSNWithSchema(%q, %q) = %q, want %q",
					test.dsn, test.schema, got, test.want)
			}
			// A URL result must still parse and must carry exactly one
			// search_path.
			if isPostgresURL(got) {
				parsed, err := url.Parse(got)
				if err != nil {
					t.Fatalf("result does not parse: %v", err)
				}
				values := parsed.Query()["search_path"]
				switch test.schema {
				case "", "public":
					if len(values) != 0 && values[0] != test.schema {
						// The input may already have had one; only a changed
						// value would be a bug.
						if test.schema == "" {
							t.Fatalf("empty schema added a search_path: %v", values)
						}
					}
				default:
					if len(values) != 1 || values[0] != test.schema {
						t.Fatalf("search_path values = %v, want [%s]", values, test.schema)
					}
				}
			}
		})
	}
}

// TestPostgresDSNWithSchemaKeywordForm is the bug this fix addresses:
// "?search_path=" is not valid after a keyword DSN.
func TestPostgresDSNWithSchemaKeywordForm(t *testing.T) {
	cases := []struct {
		name string
		dsn  string
		want string
	}{
		{
			name: "keyword dsn",
			dsn:  "host=db port=5432 dbname=keel user=keel",
			want: "host=db port=5432 dbname=keel user=keel search_path=keel_team",
		},
		{
			name: "trailing whitespace is trimmed before appending",
			dsn:  "host=db dbname=keel ",
			want: "host=db dbname=keel search_path=keel_team",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got := postgresDSNWithSchema(test.dsn, "keel_team")
			if got != test.want {
				t.Fatalf("postgresDSNWithSchema(%q) = %q, want %q", test.dsn, got, test.want)
			}
			// The one thing that must never happen is a '?' separator on a
			// keyword DSN.
			if strings.Contains(got, "?search_path") {
				t.Fatalf("keyword DSN got a query separator: %q", got)
			}
			// The schema is appended as a keyword, not as a URL-escaped value.
			if !strings.HasSuffix(got, "search_path=keel_team") {
				t.Fatalf("keyword DSN does not end with search_path: %q", got)
			}
		})
	}
}

func TestPostgresDSNKeywordAndPublic(t *testing.T) {
	// Social/public mounted keyword DSNs are returned untouched.
	for _, schema := range []string{"", "public"} {
		dsn := "host=db dbname=keel"
		if got := postgresDSNWithSchema(dsn, schema); got != dsn {
			t.Fatalf("schema %q changed the keyword DSN: %q -> %q", schema, dsn, got)
		}
	}
}

// TestCoreStoreConfigUsesScheme pins the one place the store.Config DSN is
// built: a sqlite mount gets the "sqlite:" prefix the adapter accepts, and the
// tenant directory comes from the layout rather than the mount field.
func TestCoreStoreConfigUsesScheme(t *testing.T) {
	mount := storageengine.MountSpec{
		Name: "local", Engine: storageengine.KindSQLite,
		SQLite: &storageengine.SQLiteSettings{
			Path:    "/data/keel.db",
			Tenants: "/data/tenants",
		},
	}
	layout, err := NewLayout(mount)
	if err != nil {
		t.Fatalf("NewLayout: %v", err)
	}
	cfg, err := StoreConfig(mount, layout, nil)
	if err != nil {
		t.Fatalf("StoreConfig: %v", err)
	}
	if !strings.HasPrefix(cfg.DSN, "sqlite:") {
		t.Fatalf("sqlite DSN = %q, want the sqlite: scheme prefix", cfg.DSN)
	}
	if cfg.DSN != "sqlite:"+layout.Core() {
		t.Fatalf("sqlite DSN = %q, want sqlite:%s", cfg.DSN, layout.Core())
	}
	if cfg.SQLiteTenantDir != layout.Tenants() {
		t.Fatalf("tenant dir = %q, want %q", cfg.SQLiteTenantDir, layout.Tenants())
	}
	if cfg.MountName != "local" {
		t.Fatalf("MountName = %q", cfg.MountName)
	}

	// A postgres mount needs a resolved DSN and gets its schema parameter.
	pg := storageengine.MountSpec{
		Name: "team-pg", Engine: storageengine.KindPostgres,
		Postgres: &storageengine.PostgresSettings{DSNEnv: "TEAM_DSN", Schema: "keel_team", MaxConns: 12},
	}
	pgLayout, err := NewLayout(pg)
	if err != nil {
		t.Fatalf("NewLayout: %v", err)
	}
	cfg, err = StoreConfig(pg, pgLayout, map[string]string{"team-pg": "postgres://db/keel"})
	if err != nil {
		t.Fatalf("StoreConfig: %v", err)
	}
	if string(cfg.Backend) != "postgres" {
		t.Fatalf("backend = %q", cfg.Backend)
	}
	if !strings.Contains(cfg.DSN, "search_path=keel_team") {
		t.Fatalf("postgres DSN = %q, want the schema pinned", cfg.DSN)
	}
	if cfg.MaxConns != 12 {
		t.Fatalf("MaxConns = %d, want the mount value", cfg.MaxConns)
	}

	// A postgres mount with no resolved DSN is a typed refusal.
	if _, err := StoreConfig(pg, pgLayout, nil); err == nil {
		t.Fatal("StoreConfig accepted a postgres mount with no DSN")
	}
}
