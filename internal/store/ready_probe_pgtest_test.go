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

// TestProbeReadyReportsSchemaAndMigrationStates pins the failure state of the
// merged catalog probe: a missing required table is a schema failure, a missing
// migrated column (in an otherwise complete schema) is a migration failure.
// The temp schema is complete except for the table/column under test; the
// table probe stays anchored on public, so this also proves a probe that runs
// under a temporary search_path still checks public tables.
func TestProbeReadyReportsSchemaAndMigrationStates(t *testing.T) {
	st := readyTestStore(t) // migrate public schema and kernel columns first
	applyHandoffSchema(t, st)
	dsn := os.Getenv("KEEL_TEST_DSN")
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := "ready_state_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	ident := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+ident); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+ident+" CASCADE")
	})
	// The probe checks required columns on the current schema but tables on
	// public; an empty temp schema would report every column missing (migration)
	// before the table check is reachable. Build the complete column set here.
	for _, statement := range []string{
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
	} {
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

	// Healthy: public tables exist and the temp schema carries every column.
	report := tempStore.ProbeReady(ctx)
	if report.State != ReadyOK {
		t.Fatalf("complete schema state = %q err = %v", report.State, report.Err)
	}

	// Missing migrated column: same tables, one column gone → migration.
	if _, err := admin.Exec(ctx, "ALTER TABLE "+ident+`.runs DROP COLUMN loadout_generation`); err != nil {
		t.Fatal(err)
	}
	report = tempStore.ProbeReady(ctx)
	if report.State != ReadyMigration {
		t.Fatalf("missing column state = %q err = %v, want migration", report.State, report.Err)
	}
	if report.Err == nil || !strings.Contains(report.Err.Error(), "loadout_generation") {
		t.Fatalf("missing-column detail = %v, want the column named", report.Err)
	}
	if _, err := admin.Exec(ctx, "ALTER TABLE "+ident+`.runs ADD COLUMN loadout_generation bigint`); err != nil {
		t.Fatal(err)
	}

	// Missing required table: the table probe is anchored on public, so drop one
	// from public (the public copy is recreated by the restored migration below
	// through the same DDL the probe checked; the test DB is disposable).
	if _, err := admin.Exec(ctx, "ALTER TABLE public.runtime_instances RENAME TO runtime_instances_probe_gone"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(),
			"ALTER TABLE public.runtime_instances_probe_gone RENAME TO runtime_instances")
	})
	report = tempStore.ProbeReady(ctx)
	if report.State != ReadySchema {
		t.Fatalf("missing table state = %q err = %v, want schema", report.State, report.Err)
	}
	if report.Err == nil || !strings.Contains(report.Err.Error(), "runtime_instances") {
		t.Fatalf("missing-table detail = %v, want the table named", report.Err)
	}
	if _, err := admin.Exec(ctx,
		"ALTER TABLE public.runtime_instances_probe_gone RENAME TO runtime_instances"); err != nil {
		t.Fatal(err)
	}
	report = tempStore.ProbeReady(ctx)
	if report.State != ReadyOK {
		t.Fatalf("restored schema state = %q err = %v", report.State, report.Err)
	}
}
