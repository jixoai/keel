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
			loadout_generation bigint, loadout_owner_epoch bigint, run_generation bigint, attempt_automatic boolean, run_generation_assigned boolean, run_wake_generation bigint)`,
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
		{"runs", "run_generation", "bigint"},
		{"runs", "attempt_automatic", "boolean"},
		{"runs", "run_generation_assigned", "boolean"},
		{"runs", "run_wake_generation", "bigint"},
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

// TestProbeReadyReportsSchemaAndMigrationStates pins the failure state of the
// merged catalog probe: a missing required table is a schema failure, a missing
// migrated column (in an otherwise complete schema) is a migration failure.
//
// It runs in a throwaway database created for this test, so it never drops or
// renames anything in the shared test database. CREATE DATABASE needs a role
// with CREATEDB; a least-privilege role skips the test explicitly rather than
// mutating public.
func TestProbeReadyReportsSchemaAndMigrationStates(t *testing.T) {
	dsn := os.Getenv("KEEL_TEST_DSN")
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	database := "keel_ready_state_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{database}.Sanitize()); err != nil {
		t.Skipf("CREATE DATABASE unavailable (least-privilege role): %v", err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+pgx.Identifier{database}.Sanitize()+" WITH (FORCE)")
	})
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	parsed.Path = "/" + database
	st, err := Open(ctx, Config{DSN: parsed.String()})
	if err != nil {
		t.Fatalf("open throwaway store: %v", err)
	}
	defer st.Close()
	// Open applies the store schema; the kernel and handoff migrations are boot
	// steps, so apply them here exactly as a running process would.
	applyKernelSchema(t, st)
	applyHandoffSchema(t, st)
	// DDL in the throwaway database runs on its own pool; the admin pool is
	// connected to the shared test database and only creates/drops it.
	dbAdmin, err := pgxpool.New(ctx, parsed.String())
	if err != nil {
		t.Fatal(err)
	}
	defer dbAdmin.Close()

	report := st.ProbeReady(ctx)
	if report.State != ReadyOK {
		t.Fatalf("complete schema state = %q err = %v", report.State, report.Err)
	}

	// Missing migrated column in an otherwise complete schema → migration.
	if _, err := dbAdmin.Exec(ctx,
		"ALTER TABLE "+pgx.Identifier{"public"}.Sanitize()+".runs DROP COLUMN loadout_generation"); err != nil {
		t.Fatal(err)
	}
	report = st.ProbeReady(ctx)
	if report.State != ReadyMigration {
		t.Fatalf("missing column state = %q err = %v, want migration", report.State, report.Err)
	}
	if report.Err == nil || !strings.Contains(report.Err.Error(), "loadout_generation") {
		t.Fatalf("missing-column detail = %v, want the column named", report.Err)
	}

	// Missing required table → schema. browser_port_journal is in the readiness
	// contract and no other store test depends on it inside this throwaway DB.
	if _, err := dbAdmin.Exec(ctx,
		"DROP TABLE "+pgx.Identifier{"public"}.Sanitize()+".browser_port_journal CASCADE"); err != nil {
		t.Fatal(err)
	}
	report = st.ProbeReady(ctx)
	if report.State != ReadySchema {
		t.Fatalf("missing table state = %q err = %v, want schema", report.State, report.Err)
	}
	if report.Err == nil || !strings.Contains(report.Err.Error(), "browser_port_journal") {
		t.Fatalf("missing-table detail = %v, want the table named", report.Err)
	}
}
