package boardintegration

import (
	"net/url"
	"os"
	"strings"
	"testing"
)

// TestBoardSurfaceInfersPostgresFromDSN is the PG regression seam for the
// storage refactor: an Options value that carries the historical postgres://
// DSN infers PostgreSQL under the cluster profile (there is no empty-backend
// default). The rest of the PG suite exercises the same surface through the
// narrow interfaces.
func TestBoardSurfaceInfersPostgresFromDSN(t *testing.T) {
	env := newTestEnv(t, nil)
	if env.surf.Backend() != BackendPostgres {
		t.Fatalf("inferred backend = %q, want postgres", env.surf.Backend())
	}
	if env.surf.Profile() != ProfileCluster {
		t.Fatalf("default profile = %q, want cluster", env.surf.Profile())
	}
	if env.surf.SyncStore() == nil || env.surf.AuditStore() == nil {
		t.Fatal("the PostgreSQL surface did not expose its storage adapters")
	}
}

// TestBoardSurfaceAcceptsKeywordDSN opens the real PostgreSQL surface from a
// libpq keyword DSN, not only from a URL.
func TestBoardSurfaceAcceptsKeywordDSN(t *testing.T) {
	dsn := os.Getenv("KEEL_TEST_DSN")
	if dsn == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	keyword, err := keywordDSN(dsn)
	if err != nil {
		t.Fatalf("build keyword DSN: %v", err)
	}
	env := newTestEnv(t, func(options *Options) {
		options.Backend = ""
		options.DSN = keyword
	})
	if env.surf.Backend() != BackendPostgres {
		t.Fatalf("backend = %q, want postgres", env.surf.Backend())
	}
	if env.surf.DSN() != keyword {
		t.Fatalf("effective DSN = %q, want the keyword source", env.surf.DSN())
	}
	if _, err := env.surf.Board().Head(env.tenant.String()); err != nil {
		t.Fatalf("board head over keyword DSN: %v", err)
	}
}

// keywordDSN turns the test URL into the equivalent libpq keyword string.
func keywordDSN(dsn string) (string, error) {
	parsed, err := url.Parse(dsn)
	if err != nil {
		return "", err
	}
	if parsed.Scheme != "postgres" && parsed.Scheme != "postgresql" {
		return "", errUnsupportedDSNScheme(parsed.Scheme)
	}
	parts := []string{"host=" + parsed.Hostname()}
	if port := parsed.Port(); port != "" {
		parts = append(parts, "port="+port)
	}
	if name := strings.TrimPrefix(parsed.Path, "/"); name != "" {
		parts = append(parts, "dbname="+name)
	}
	if parsed.User != nil {
		parts = append(parts, "user="+parsed.User.Username())
		if password, ok := parsed.User.Password(); ok && password != "" {
			parts = append(parts, "password="+password)
		}
	}
	if sslmode := parsed.Query().Get("sslmode"); sslmode != "" {
		parts = append(parts, "sslmode="+sslmode)
	}
	return strings.Join(parts, " "), nil
}

type unsupportedDSNSchemeError string

func (e unsupportedDSNSchemeError) Error() string { return "unsupported DSN scheme: " + string(e) }

func errUnsupportedDSNScheme(scheme string) error { return unsupportedDSNSchemeError(scheme) }
