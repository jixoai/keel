package storageengine

import (
	"fmt"
	"strings"
)

// PostgresEngine is PostgreSQL reached through an operator-provided DSN. Keel
// ships the client only: the descriptor never implies a bundled server.
type PostgresEngine struct{}

var _ Engine = PostgresEngine{}

// Descriptor describes the postgres engine truthfully: durable,
// migration-owning, with database-enforced RLS, cross-process leases and
// LISTEN/NOTIFY. It requires an external DSN, so RequiresDSN is true and
// Embedded is false.
func (PostgresEngine) Descriptor() Descriptor {
	return Descriptor{
		Kind:        KindPostgres,
		DisplayName: "PostgreSQL (external)",
		Capabilities: Capabilities{
			Durable:            true,
			Migrations:         true,
			RowLevelSecurity:   true,
			CrossProcessLeases: true,
			ListenNotify:       true,
			Embedded:           false,
			MultiProcess:       true,
			RequiresDSN:        true,
		},
		Settings: []SettingField{
			{
				Key:      "dsn_env",
				Label:    "DSN environment variable",
				Kind:     "env",
				Required: true,
			},
			{
				Key:     "schema",
				Label:   "Core schema",
				Kind:    "string",
				Default: "public",
			},
			{
				Key:     "profile",
				Label:   "Deployment profile",
				Kind:    "enum",
				Enum:    append([]string(nil), SupportedProfiles...),
				Default: "single",
			},
			{
				Key:   "max_conns",
				Label: "Pool size limit",
				Kind:  "int",
			},
			{
				Key:     "disable_rls",
				Label:   "Disable row-level security",
				Kind:    "bool",
				Default: false,
			},
		},
		BuiltIn: false,
	}
}

// Validate enforces the postgres mount shape: a DSN variable name, no SQLite
// settings, a known profile and a safe core schema.
func (PostgresEngine) Validate(spec MountSpec) error {
	if err := validateName(spec); err != nil {
		return err
	}
	if spec.Engine != KindPostgres {
		return fmt.Errorf("%w: mount %q selects engine %q, not %q",
			ErrEngineMismatch, displayName(spec), spec.Engine, KindPostgres)
	}
	if spec.Postgres == nil {
		return fmt.Errorf("%w: mount %q (postgres) needs a [storage.mounts.postgres] settings table",
			ErrMissingSetting, displayName(spec))
	}
	if spec.SQLite != nil {
		return fmt.Errorf("%w: mount %q is postgres but declares sqlite settings",
			ErrEngineMismatch, displayName(spec))
	}
	if err := validateNamespaces(spec); err != nil {
		return err
	}

	settings := spec.Postgres
	dsnEnv := strings.TrimSpace(settings.DSNEnv)
	if dsnEnv == "" {
		return fmt.Errorf("%w: mount %q field %q is required for postgres",
			ErrMissingSetting, displayName(spec), "dsn_env")
	}
	if !envNamePattern.MatchString(dsnEnv) {
		// The rejected value is deliberately not echoed: dsn_env is the key a
		// operator is most likely to fill with an actual DSN, and an error
		// travels to logs and HTTP responses.
		return fmt.Errorf("%w: mount %q field %q is not an environment variable name (want [A-Za-z_][A-Za-z0-9_]*)",
			ErrInvalidSetting, displayName(spec), "dsn_env")
	}

	if schema := strings.TrimSpace(settings.Schema); schema != "" {
		if err := validatePostgresSchema(schema); err != nil {
			return fmt.Errorf("mount %q: %w", displayName(spec), err)
		}
	}

	profile := strings.ToLower(strings.TrimSpace(settings.Profile))
	if profile == "" {
		profile = "single"
	}
	switch profile {
	case "single", "cluster":
	default:
		return fmt.Errorf("%w: mount %q field %q = %q; allowed values: %s",
			ErrInvalidSetting, displayName(spec), "profile", settings.Profile,
			strings.Join(SupportedProfiles, ", "))
	}

	if settings.MaxConns < 0 {
		return fmt.Errorf("%w: mount %q field %q must not be negative",
			ErrInvalidSetting, displayName(spec), "max_conns")
	}
	return nil
}
