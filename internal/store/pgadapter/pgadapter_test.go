package pgadapter

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jixoai/keel/internal/store/storage"
)

func TestClassify(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		category error
	}{
		{"no rows", pgx.ErrNoRows, storage.ErrNotFound},
		{"wrapped no rows", fmt.Errorf("scan: %w", pgx.ErrNoRows), storage.ErrNotFound},
		{"unique violation", &pgconn.PgError{Code: "23505"}, storage.ErrConflict},
		{"serialization failure", &pgconn.PgError{Code: "40001"}, storage.ErrTransient},
		{"deadlock detected", &pgconn.PgError{Code: "40P01"}, storage.ErrTransient},
		{"lock not available", &pgconn.PgError{Code: "55P03"}, storage.ErrTransient},
		{"invalid text representation", &pgconn.PgError{Code: "22P02"}, nil},
		{"plain error", errors.New("boom"), nil},
		{"context canceled", context.Canceled, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Classify(tc.err)
			if tc.category == nil {
				for _, category := range []error{storage.ErrNotFound, storage.ErrConflict, storage.ErrTransient, storage.ErrUnsupported} {
					if errors.Is(got, category) {
						t.Fatalf("Classify(%v) = %v, unexpectedly classified as %v", tc.err, got, category)
					}
				}
				return
			}
			if !errors.Is(got, tc.category) {
				t.Fatalf("Classify(%v) = %v, want %v", tc.err, got, tc.category)
			}
		})
	}
}

// TestClassifyPreservesCause: PostgreSQL-only diagnostics (identity error
// mapping, RLS migration, advisory locks) still inspect the SQLSTATE, so the
// original driver error must remain in the chain.
func TestClassifyPreservesCause(t *testing.T) {
	raw := &pgconn.PgError{Code: "23505", Message: "duplicate key"}
	got := Classify(fmt.Errorf("insert: %w", raw))
	if !errors.Is(got, storage.ErrConflict) {
		t.Fatalf("classified error = %v, want ErrConflict", got)
	}
	var pgErr *pgconn.PgError
	if !errors.As(got, &pgErr) || pgErr.Code != "23505" {
		t.Fatalf("cause not preserved: %#v", got)
	}
	if SQLState(got) != "23505" {
		t.Fatalf("SQLState = %q, want 23505", SQLState(got))
	}
	if !IsForeignKeyViolation(fmt.Errorf("fk: %w", &pgconn.PgError{Code: "23503"})) {
		t.Fatal("IsForeignKeyViolation missed a wrapped 23503")
	}
}

func TestPostgresCapabilities(t *testing.T) {
	caps := Wrap(nil).Capabilities()
	if err := caps.Require(caps); err != nil {
		t.Fatalf("PostgreSQL capability set rejected itself: %v", err)
	}
	for name, ok := range map[string]bool{
		"durable":              caps.Durable,
		"migrations":           caps.Migrations,
		"row_level_security":   caps.RowLevelSecurity,
		"cross_process_leases": caps.CrossProcessLeases,
		"listen_notify":        caps.ListenNotify,
	} {
		if !ok {
			t.Errorf("PostgreSQL adapter does not declare %s", name)
		}
	}
}

// testDB opens the adapter against KEEL_TEST_DSN and creates a scratch schema
// so commit/rollback tests never touch keel's tables. It returns the schema
// name the caller must qualify its SQL with.
func testDB(t *testing.T) (*DB, string) {
	t.Helper()
	dsn := os.Getenv("KEEL_TEST_DSN")
	if dsn == "" {
		t.Skip("KEEL_TEST_DSN not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	db := Wrap(pool)
	schema := "pgadapter_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	ident := pgx.Identifier{schema}.Sanitize()
	if _, err := db.Exec(ctx, "CREATE SCHEMA "+ident); err != nil {
		pool.Close()
		t.Fatalf("create scratch schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = db.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+ident+" CASCADE")
		db.Close()
	})
	if _, err := db.Exec(ctx, "CREATE TABLE "+ident+".items (id integer PRIMARY KEY)"); err != nil {
		t.Fatalf("create scratch table: %v", err)
	}
	return db, schema
}

func itemCount(t *testing.T, db *DB, schema string) int {
	t.Helper()
	var n int
	table := pgx.Identifier{schema, "items"}.Sanitize()
	if err := db.QueryRow(context.Background(), "SELECT count(*) FROM "+table).Scan(&n); err != nil {
		t.Fatalf("count items: %v", err)
	}
	return n
}

func TestTxCommitAndRollback(t *testing.T) {
	db, schema := testDB(t)
	ctx := context.Background()
	table := pgx.Identifier{schema, "items"}.Sanitize()

	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := tx.Exec(ctx, "INSERT INTO "+table+" (id) VALUES ($1)", 1); err != nil {
		t.Fatalf("insert in rolled-back tx: %v", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if n := itemCount(t, db, schema); n != 0 {
		t.Fatalf("rolled-back insert persisted: count = %d", n)
	}

	tx, err = db.Begin(ctx)
	if err != nil {
		t.Fatalf("begin committed tx: %v", err)
	}
	if _, err := tx.Exec(ctx, "INSERT INTO "+table+" (id) VALUES ($1)", 1); err != nil {
		t.Fatalf("insert in committed tx: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if n := itemCount(t, db, schema); n != 1 {
		t.Fatalf("committed insert missing: count = %d", n)
	}
}

func TestTxSavepointRollback(t *testing.T) {
	db, schema := testDB(t)
	ctx := context.Background()
	table := pgx.Identifier{schema, "items"}.Sanitize()

	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := tx.Exec(ctx, "INSERT INTO "+table+" (id) VALUES ($1)", 10); err != nil {
		t.Fatalf("outer insert: %v", err)
	}
	sp, err := tx.Begin(ctx)
	if err != nil {
		t.Fatalf("begin savepoint: %v", err)
	}
	if _, err := sp.Exec(ctx, "INSERT INTO "+table+" (id) VALUES ($1)", 11); err != nil {
		t.Fatalf("inner insert: %v", err)
	}
	if err := sp.Rollback(ctx); err != nil {
		t.Fatalf("rollback savepoint: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit outer: %v", err)
	}

	var kept, gone int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM "+table+" WHERE id = 10").Scan(&kept); err != nil {
		t.Fatalf("count kept: %v", err)
	}
	if err := db.QueryRow(ctx, "SELECT count(*) FROM "+table+" WHERE id = 11").Scan(&gone); err != nil {
		t.Fatalf("count gone: %v", err)
	}
	if kept != 1 || gone != 0 {
		t.Fatalf("savepoint semantics: id10=%d id11=%d, want 1/0", kept, gone)
	}
}

func TestQueryRowNormalization(t *testing.T) {
	db, schema := testDB(t)
	ctx := context.Background()
	table := pgx.Identifier{schema, "items"}.Sanitize()

	var id int
	err := db.QueryRow(ctx, "SELECT id FROM "+table+" WHERE id = $1", 7).Scan(&id)
	if !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("missing row error = %v, want ErrNotFound", err)
	}

	if _, err := db.Exec(ctx, "INSERT INTO "+table+" (id) VALUES ($1)", 7); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if _, err := db.Exec(ctx, "INSERT INTO "+table+" (id) VALUES ($1)", 7); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("duplicate key error = %v, want ErrConflict", err)
	}
}
