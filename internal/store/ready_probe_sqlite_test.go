package store

// SQLite readiness state tests. They run without KEEL_TEST_DSN and without the
// pgtest tag: the SQLite profile is a first-class backend, and the mapping from
// sqliteadapter's probe onto the store's ReadyState vocabulary must be covered
// on every `go test ./internal/store` run, not only in a PG job.

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

// sqliteRawExec runs one statement against the control file outside the
// adapter, so a test can corrupt the file the way a bad deployment would.
func sqliteRawExec(t *testing.T, path, statement string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(statement); err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
}

// TestSQLiteProbeReadyReportsStates pins all four SQLite outcomes and the fact
// that the SQLite probe times migration separately (the version PRAGMA is its
// own round trip, unlike PostgreSQL's merged catalog query).
func TestSQLiteProbeReadyReportsStates(t *testing.T) {
	ctx := context.Background()

	t.Run("ok", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "ok.db")
		st := openSQLiteTestStore(t, path)
		report := st.ProbeReady(ctx)
		if report.State != ReadyOK || !report.Ready() {
			t.Fatalf("state = %q err = %v, want ok", report.State, report.Err)
		}
		if report.Err != nil {
			t.Fatalf("healthy report carries err %v", report.Err)
		}
		// Presence in Measured is the contract. A step shorter than the
		// monotonic clock's resolution can read as exactly 0 (observed on
		// Windows), so a >0 assertion would be testing the clock, not the probe.
		for _, step := range []ReadyStep{ReadyStepPing, ReadyStepSchema, ReadyStepMigration, ReadyStepTotal} {
			if _, ok := report.DurationOf(step); !ok {
				t.Fatalf("step %q not measured: %v", step, report.Measured)
			}
		}
	})

	t.Run("migration", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "migration.db")
		st := openSQLiteTestStore(t, path)
		// The control schema is version 4; claim a different one, as an older or
		// foreign file would.
		sqliteRawExec(t, path, "PRAGMA user_version = 99")
		report := st.ProbeReady(ctx)
		if report.State != ReadyMigration {
			t.Fatalf("state = %q err = %v, want migration", report.State, report.Err)
		}
		if report.Ready() {
			t.Fatal("version-mismatched control database reported ready")
		}
		if report.Err == nil || !strings.Contains(report.Err.Error(), "schema version") {
			t.Fatalf("migration detail = %v, want the version mismatch named", report.Err)
		}
		if _, ok := report.DurationOf(ReadyStepMigration); !ok {
			t.Fatalf("migration state did not time the version step: %v", report.Measured)
		}
	})

	t.Run("schema", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "schema.db")
		st := openSQLiteTestStore(t, path)
		// Drop a required control table; the version still matches, so the state
		// must be schema rather than migration.
		sqliteRawExec(t, path, "DROP TABLE plugin_audit")
		report := st.ProbeReady(ctx)
		if report.State != ReadySchema {
			t.Fatalf("state = %q err = %v, want schema", report.State, report.Err)
		}
		if report.Err == nil || !strings.Contains(report.Err.Error(), "plugin_audit") {
			t.Fatalf("schema detail = %v, want the missing table named", report.Err)
		}
	})

	t.Run("ping", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "ping.db")
		st := openSQLiteTestStore(t, path)
		// Close only the control handle: an unresponsive database is exactly the
		// ping state, and the store must report it without blaming a later step.
		sqliteBackendOf(t, st).control.Close()
		report := st.ProbeReady(ctx)
		if report.State != ReadyPing {
			t.Fatalf("state = %q err = %v, want ping", report.State, report.Err)
		}
		if report.Ready() {
			t.Fatal("closed control database reported ready")
		}
		if report.Err == nil {
			t.Fatal("ping failure carries no error detail")
		}
		if _, ok := report.DurationOf(ReadyStepPing); !ok {
			t.Fatalf("ping state did not time the ping step: %v", report.Measured)
		}
	})
}

// TestSQLiteCheckReadyStillMatchesProbeReady pins the compatibility wrapper:
// the boolean seam keeps the same acceptance semantics for its existing
// callers (serve-lite's boot assertion, cmd tests).
func TestSQLiteCheckReadyStillMatchesProbeReady(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "wrapper.db")
	st := openSQLiteTestStore(t, path)
	if err := st.CheckReady(ctx); err != nil {
		t.Fatalf("healthy CheckReady: %v", err)
	}
	sqliteRawExec(t, path, "PRAGMA user_version = 0")
	if err := st.CheckReady(ctx); err == nil {
		t.Fatal("version-mismatched CheckReady reported ready")
	}
	report := st.ProbeReady(ctx)
	if report.State != ReadyMigration {
		t.Fatalf("state = %q err = %v, want migration", report.State, report.Err)
	}
}
