//go:build pgtest

package store

// The PostgreSQL readiness schema probe needs a role that may CREATE SCHEMA and
// ALTER TABLE (it builds a throwaway schema and drops one column at a time), so
// it is tagged pgtest: the default suite stays runnable against a least-privilege
// test role, and CI runs this suite explicitly with -tags pgtest. The required
// SQLite path is never behind a tag, so this split cannot hide a SQLite skip.

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jixoai/keel/internal/store/pgadapter"
)

// TestCheckReadyRequiresEveryKernelColumn proves the readiness probe tracks
// every migrated column, not just owner_epoch. It uses an isolated temp schema:
// the table probe is anchored on public (migrated by readyTestStore), while the
// column probe follows current_schema(). The temp schema is created with
// exactly the columns the probe names, so it reports ready; dropping any one of
// them must flip it back to not-ready.
func TestCheckReadyRequiresEveryKernelColumn(t *testing.T) {
	st := readyTestStore(t) // migrate public schema and kernel columns first
	applyHandoffSchema(t, st)
	dsn := os.Getenv("KEEL_TEST_DSN")
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := "ready_probe_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	ident := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+ident); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+ident+" CASCADE")
	})
	statements := []string{
		`CREATE TABLE ` + ident + `.events (dedupe_key text)`,
		`CREATE TABLE ` + ident + `.runs (status text, owner text, owner_epoch bigint,
		                                            loadout_id text, loadout_revision bigint,
		                                            pending_input boolean, read_watermark bigint,
		                                            loadout_generation bigint, loadout_owner_epoch bigint)`,
		`CREATE TABLE ` + ident + `.tasks (status text)`,
		`CREATE TABLE ` + ident + `.checkpoints (tokens_before bigint, tokens_after bigint,
		                                              policy_version text, summary_hash text,
		                                              request_id text)`,
		`CREATE TABLE ` + ident + `.sessions (owner text, owner_epoch bigint, lease_until timestamptz,
		                                              state_owner text, external_backend text,
		                                              external_ref text, external_status text,
		                                              external_recovery text, external_updated_at timestamptz,
		                                              metering text)`,
	}
	for _, statement := range statements {
		if _, err := admin.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	searchPath, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	query := searchPath.Query()
	query.Set("search_path", schema)
	searchPath.RawQuery = query.Encode()
	pool, err := pgxpool.New(ctx, searchPath.String())
	if err != nil {
		t.Fatal(err)
	}
	tempStore := &Store{pool: pgadapter.Wrap(pool), acquireTimeout: time.Second}
	defer tempStore.Close()
	if err := tempStore.CheckReady(ctx); err != nil {
		t.Fatalf("complete temp schema not ready: %v", err)
	}
	for _, column := range []struct {
		table  string
		name   string
		sqlTyp string
	}{
		{"sessions", "lease_until", "timestamptz"},
		{"sessions", "state_owner", "text"},
		{"sessions", "external_backend", "text"},
		{"runs", "owner", "text"},
		{"runs", "loadout_id", "text"},
		{"runs", "loadout_revision", "bigint"},
		{"runs", "pending_input", "boolean"},
		{"runs", "read_watermark", "bigint"},
		{"runs", "loadout_generation", "bigint"},
		{"runs", "loadout_owner_epoch", "bigint"},
		{"checkpoints", "summary_hash", "text"},
	} {
		if _, err := admin.Exec(ctx,
			"ALTER TABLE "+ident+"."+column.table+" DROP COLUMN "+column.name); err != nil {
			t.Fatal(err)
		}
		if err := tempStore.CheckReady(ctx); err == nil {
			t.Fatalf("schema without %s.%s reported ready", column.table, column.name)
		}
		if _, err := admin.Exec(ctx,
			"ALTER TABLE "+ident+"."+column.table+" ADD COLUMN "+column.name+" "+column.sqlTyp); err != nil {
			t.Fatal(err)
		}
	}
	if err := tempStore.CheckReady(ctx); err != nil {
		t.Fatalf("restored temp schema not ready: %v", err)
	}
}
