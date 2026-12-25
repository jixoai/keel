package storagemount

// PostgreSQL core-schema bootstrap and the redacted location projection.
//
// A postgres mount names its core schema, and keel's core schema SQL is
// unqualified. store.Open pins search_path to that schema (postgresDSNWithSchema),
// so the migration's CREATE TABLE resolves there — but PostgreSQL only creates
// objects in an EXISTING schema: `ERROR: no schema has been selected to create in`
// when the operator never ran CREATE SCHEMA. The documented form
// (`schema = "keel"`) therefore depended on an undocumented operator step.
//
// Only the startup path creates the schema. Probe stays read-only: a probe of an
// unbound mount must leave no trace, so it never runs DDL.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jixoai/keel/internal/storageengine"
)

// ErrCoreSchemaBootstrap reports a failure to create the core schema at startup.
var ErrCoreSchemaBootstrap = errors.New("storagemount: create core schema")

// coreSchemaBootstrapTimeout bounds the one DDL statement the open path runs.
const coreSchemaBootstrapTimeout = 15 * time.Second

// ensureCoreSchema creates the mount's core schema before the core store opens.
// It is a no-op for SQLite, for the default (empty) schema and for public, so a
// deployment that never named a schema takes exactly the same path as before.
//
// A mount with no resolved DSN is already refused by StoreConfig, so the
// bootstrap only sees a real DSN.
func ensureCoreSchema(ctx context.Context, mount storageengine.MountSpec, dsn map[string]string) error {
	if mount.Engine != storageengine.KindPostgres {
		return nil
	}
	schema := ""
	if mount.Postgres != nil {
		schema = strings.TrimSpace(mount.Postgres.Schema)
	}
	if schema == "" || schema == "public" {
		return nil
	}
	raw := strings.TrimSpace(dsn[mount.Name])
	if raw == "" {
		return fmt.Errorf("%w: mount %q reads %s, which is not resolved",
			ErrCoreSchemaBootstrap, mount.Name, mount.Postgres.DSNEnv)
	}
	return createPostgresSchema(ctx, mount.Name, mount.Postgres.DSNEnv, raw, schema)
}

// createPostgresSchema runs one CREATE SCHEMA IF NOT EXISTS over a short-lived
// connection. It never uses the pool store.Open builds (that pool does not exist
// yet) and it closes the connection on every path.
//
// The error deliberately names the mount, the schema and the variable holding the
// DSN, and never the DSN itself: a pgx error can echo the connection string.
func createPostgresSchema(ctx context.Context, mountName, dsnEnv, rawDSN, schema string) error {
	fail := func(err error) error {
		return fmt.Errorf("%w: mount %q schema %q (%s): %w; the role named by %s needs CREATE on the database (or pre-create the schema)",
			ErrCoreSchemaBootstrap, mountName, schema, dsnEnv, redactError(err, rawDSN), dsnEnv)
	}
	cfg, err := pgx.ParseConfig(rawDSN)
	if err != nil {
		return fail(err)
	}
	// A DSN may name its own search_path; the bootstrap must not depend on it.
	cfg.RuntimeParams["search_path"] = "public"
	connectCtx, cancel := context.WithTimeout(ctx, coreSchemaBootstrapTimeout)
	defer cancel()
	conn, err := pgx.ConnectConfig(connectCtx, cfg)
	if err != nil {
		return fail(err)
	}
	defer conn.Close(context.Background())
	statement := "CREATE SCHEMA IF NOT EXISTS " + pgx.Identifier{schema}.Sanitize()
	if _, err := conn.Exec(connectCtx, statement); err != nil {
		return fail(err)
	}
	return nil
}

// redactError removes the DSN value (and, for a URL DSN, the password) from an
// error text. pgx includes the connection string in some parse/connect errors.
func redactError(err error, dsn string) error {
	if err == nil {
		return nil
	}
	text := err.Error()
	if trimmed := strings.TrimSpace(dsn); trimmed != "" {
		text = strings.ReplaceAll(text, trimmed, "[redacted-dsn]")
		if password := dsnPassword(dsn); password != "" {
			text = strings.ReplaceAll(text, password, "[redacted]")
		}
	}
	return errors.New(text)
}

// dsnPassword extracts the password from a URL or keyword DSN for redaction.
// It is used only to strip a value from an error, never to connect.
func dsnPassword(dsn string) string {
	if isPostgresURL(dsn) {
		cfg, err := pgx.ParseConfig(dsn)
		if err != nil || cfg.Password == "" {
			return ""
		}
		return cfg.Password
	}
	// Keyword form: find `password=<value>` up to the next whitespace or a
	// quoted value.
	if cfg, err := pgx.ParseConfig(dsn); err == nil && cfg.Password != "" {
		return cfg.Password
	}
	return ""
}

// postgresLocation renders a PostgreSQL mount's redacted location: host and
// database from the resolved DSN plus the core schema and the VARIABLE name
// holding the DSN. It never includes the user or the password.
//
//	A redacted location must say WHERE the database is without saying HOW to
//	reach it. `host db.example:5432 db keel schema keel (dsn_env KEEL_TEAM_DSN)`
//
// A missing or unparseable DSN falls back to the schema-only form, because a
// location is a diagnostic projection: a mount whose DSN is not resolved still
// has a schema an operator can see, and a probe must not fail because the
// projection could not be built.
func postgresLocation(mount storageengine.MountSpec, dsn map[string]string) string {
	schema, env := "", ""
	if mount.Postgres != nil {
		schema = strings.TrimSpace(mount.Postgres.Schema)
		env = strings.TrimSpace(mount.Postgres.DSNEnv)
	}
	if schema == "" {
		schema = "public"
	}
	fallback := "schema " + schema + " (dsn_env " + env + ")"
	raw := strings.TrimSpace(dsn[mount.Name])
	if raw == "" {
		return fallback
	}
	cfg, err := pgxpool.ParseConfig(raw)
	if err != nil {
		return fallback
	}
	host := cfg.ConnConfig.Host
	if port := cfg.ConnConfig.Port; port != 0 {
		host = net.JoinHostPort(host, strconv.Itoa(int(port)))
	}
	database := cfg.ConnConfig.Database
	switch {
	case host == "" && database == "":
		return fallback
	case database == "":
		return "host " + host + " schema " + schema + " (dsn_env " + env + ")"
	case host == "":
		return "db " + database + " schema " + schema + " (dsn_env " + env + ")"
	}
	return "host " + host + " db " + database + " schema " + schema + " (dsn_env " + env + ")"
}
