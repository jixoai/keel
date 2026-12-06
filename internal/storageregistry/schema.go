package storageregistry

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jixoai/keel/internal/store/storage"
)

// ddl returns the idempotent creation statements for the dialect.
//
// Dialect differences: time columns are timestamptz on PostgreSQL and INTEGER
// Unix microseconds on SQLite (the SQLite control schema's convention); the
// audit id is BIGSERIAL on PostgreSQL and INTEGER PRIMARY KEY AUTOINCREMENT on
// SQLite; detail is jsonb on PostgreSQL (a free well-formedness check) and TEXT
// on SQLite.
func ddl(dialect Dialect) ([]string, error) {
	switch dialect {
	case DialectPostgres:
		return []string{
			`CREATE TABLE IF NOT EXISTS storage_bindings (
			    scope      TEXT PRIMARY KEY,
			    mount_name TEXT NOT NULL,
			    revision   BIGINT NOT NULL,
			    updated_at timestamptz NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS storage_meta (
			    key   TEXT PRIMARY KEY,
			    value TEXT NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS storage_audit (
			    id         BIGSERIAL PRIMARY KEY,
			    actor      TEXT NOT NULL,
			    action     TEXT NOT NULL,
			    scope      TEXT,
			    mount_name TEXT,
			    result     TEXT NOT NULL,
			    detail     jsonb NOT NULL DEFAULT '{}'::jsonb,
			    created_at timestamptz NOT NULL
			)`,
		}, nil
	case DialectSQLite:
		return []string{
			`CREATE TABLE IF NOT EXISTS storage_bindings (
			    scope      TEXT PRIMARY KEY,
			    mount_name TEXT NOT NULL,
			    revision   INTEGER NOT NULL,
			    updated_at INTEGER NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS storage_meta (
			    key   TEXT PRIMARY KEY,
			    value TEXT NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS storage_audit (
			    id         INTEGER PRIMARY KEY AUTOINCREMENT,
			    actor      TEXT NOT NULL,
			    action     TEXT NOT NULL,
			    scope      TEXT,
			    mount_name TEXT,
			    result     TEXT NOT NULL,
			    detail     TEXT NOT NULL DEFAULT '{}',
			    created_at INTEGER NOT NULL
			)`,
		}, nil
	default:
		return nil, fmt.Errorf("%w: %q", ErrInvalidDialect, dialect)
	}
}

// migrateLockKey is the advisory lock key PostgreSQL migrations take. It is a
// fixed, package-scoped constant (the same discipline internal/store and
// internal/handoff use): concurrent boots serialize instead of racing two
// CREATE TABLE IF NOT EXISTS statements, which PostgreSQL rejects with
// duplicate_table rather than ignoring. It deliberately does not reuse the
// core schema's 714322/714323 locks: the registry has its own lifecycle and
// must not serialize behind an unrelated RLS pass.
const migrateLockKey = 714324

// Migrate creates the three registry tables if absent. It is idempotent and
// safe to run on every boot. The DDL is additive only: an existing table keeps
// its rows and columns.
//
// PostgreSQL runs the DDL in one transaction under an advisory lock; SQLite
// executes each statement directly, because its adapter already serializes
// control-file writers and its DDL is transactional anyway.
func Migrate(ctx context.Context, db storage.DB, dialect Dialect) error {
	if db == nil {
		return errors.New("storageregistry: database is required")
	}
	statements, err := ddl(dialect)
	if err != nil {
		return err
	}
	if dialect != DialectPostgres {
		for _, statement := range statements {
			if _, err := db.Exec(ctx, statement); err != nil {
				return fmt.Errorf("storageregistry: migrate %s: %w", dialect, err)
			}
		}
		return nil
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("storageregistry: migrate begin: %w", err)
	}
	defer tx.Rollback(ctx)
	// DDL cost is data-bounded, not request-bounded: the timeout-free session
	// and lock timeout follow store/kernel/handoff's migration discipline.
	if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = 0; SET LOCAL lock_timeout = '30s'"); err != nil {
		return fmt.Errorf("storageregistry: migrate settings: %w", err)
	}
	if _, err := tx.Exec(ctx, fmt.Sprintf("SELECT pg_advisory_xact_lock(%d)", migrateLockKey)); err != nil {
		return fmt.Errorf("storageregistry: migrate lock: %w", err)
	}
	for _, statement := range statements {
		if _, err := tx.Exec(ctx, statement); err != nil {
			return fmt.Errorf("storageregistry: migrate %s: %w", dialect, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("storageregistry: migrate commit: %w", err)
	}
	return nil
}

// CheckSchema reads the stored registry schema version. An absent row means
// this package created the tables and has not written the version yet (or the
// database predates versioning), which is accepted. A different value fails
// closed: a newer database must not be overwritten, and this package has no
// migration for an older one.
func CheckSchema(ctx context.Context, db storage.DB, dialect Dialect) error {
	raw, found, err := GetMeta(ctx, db, dialect, KeyRegistrySchema)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	version, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return fmt.Errorf("%w: %s = %q", ErrSchemaVersion, KeyRegistrySchema, raw)
	}
	if version != RegistrySchemaVersion {
		return fmt.Errorf("%w: database has %d, this build writes %d",
			ErrSchemaVersion, version, RegistrySchemaVersion)
	}
	return nil
}
