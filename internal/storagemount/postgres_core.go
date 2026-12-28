package storagemount

import (
	"errors"
	"net"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jixoai/keel/internal/storageengine"
)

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
