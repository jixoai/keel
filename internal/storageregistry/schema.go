package storageregistry

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jixoai/keel/internal/store/storage"
)

// ddl returns the idempotent creation statements. SQLite columns are INTEGER
// Unix microseconds, TEXT JSON and a SQLite AUTOINCREMENT audit id.
func ddl(dialect Dialect) ([]string, error) {
	if dialect != DialectSQLite {
		return nil, fmt.Errorf("%w: %q", ErrInvalidDialect, dialect)
	}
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
}

// Migrate creates the three registry tables if absent. It is idempotent and
// safe to run on every boot. The DDL is additive only: an existing table keeps
// its rows and columns. SQLite executes each statement directly, because its
// adapter already serializes control-file writers and its DDL is transactional.
func Migrate(ctx context.Context, db storage.DB, dialect Dialect) error {
	if db == nil {
		return errors.New("storageregistry: database is required")
	}
	statements, err := ddl(dialect)
	if err != nil {
		return err
	}
	for _, statement := range statements {
		if _, err := db.Exec(ctx, statement); err != nil {
			return fmt.Errorf("storageregistry: migrate %s: %w", dialect, err)
		}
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
