package storageengine

import (
	"fmt"
	"strings"
	"time"
)

// SQLiteEngine is the embedded, file-backed engine. It is always compiled into
// the binary and is the default core engine: it needs no network and no
// external service.
type SQLiteEngine struct{}

var _ Engine = SQLiteEngine{}

// Descriptor describes the sqlite engine truthfully: durable and
// migration-owning, but single-process, without RLS and without LISTEN/NOTIFY.
func (SQLiteEngine) Descriptor() Descriptor {
	return Descriptor{
		Kind:        KindSQLite,
		DisplayName: "SQLite (embedded)",
		Capabilities: Capabilities{
			Durable:            true,
			Migrations:         true,
			RowLevelSecurity:   false,
			CrossProcessLeases: false,
			ListenNotify:       false,
			Embedded:           true,
			MultiProcess:       false,
			RequiresDSN:        false,
		},
		Settings: []SettingField{
			{
				Key:      "path",
				Label:    "Control database path",
				Kind:     "path",
				Required: true,
			},
			{
				Key:   "tenants",
				Label: "Tenant directory",
				Kind:  "path",
			},
			{
				Key:     "busy_timeout",
				Label:   "Writer busy timeout",
				Kind:    "duration",
				Default: DefaultBusyTimeout.String(),
			},
			{
				Key:   "wal_limit",
				Label: "WAL size limit (bytes)",
				Kind:  "int64",
			},
			{
				Key:     "synchronous",
				Label:   "Synchronous policy",
				Kind:    "enum",
				Enum:    append([]string(nil), SupportedSynchronous...),
				Default: "NORMAL",
			},
			{
				Key:     "fail_closed_on_sync_error",
				Label:   "Fail closed on sync error",
				Kind:    "bool",
				Default: true,
			},
		},
		BuiltIn: true,
	}
}

// Validate enforces the sqlite mount shape: a control path, no PostgreSQL
// settings, a durable synchronous policy and the single-process profile.
func (SQLiteEngine) Validate(spec MountSpec) error {
	if err := validateName(spec); err != nil {
		return err
	}
	if spec.Engine != KindSQLite {
		return fmt.Errorf("%w: mount %q selects engine %q, not %q",
			ErrEngineMismatch, displayName(spec), spec.Engine, KindSQLite)
	}
	if spec.SQLite == nil {
		return fmt.Errorf("%w: mount %q (sqlite) needs a [storage.mounts.sqlite] settings table",
			ErrMissingSetting, displayName(spec))
	}
	if spec.Postgres != nil {
		return fmt.Errorf("%w: mount %q is sqlite but declares postgres settings",
			ErrEngineMismatch, displayName(spec))
	}
	if err := validateNamespaces(spec); err != nil {
		return err
	}

	settings := spec.SQLite
	path := strings.TrimSpace(settings.Path)
	if path == "" {
		return fmt.Errorf("%w: mount %q field %q is required for sqlite",
			ErrMissingSetting, displayName(spec), "path")
	}
	if settings.Tenants != "" && strings.TrimSpace(settings.Tenants) == "" {
		return fmt.Errorf("%w: mount %q field %q is whitespace only",
			ErrInvalidSetting, displayName(spec), "tenants")
	}
	if settings.BusyTimeout < 0 {
		return fmt.Errorf("%w: mount %q field %q must not be negative",
			ErrInvalidSetting, displayName(spec), "busy_timeout")
	}
	if settings.WALLimit != nil && *settings.WALLimit < 0 {
		return fmt.Errorf("%w: mount %q field %q must not be negative",
			ErrInvalidSetting, displayName(spec), "wal_limit")
	}

	synchronous := strings.ToUpper(strings.TrimSpace(settings.Synchronous))
	if synchronous == "" {
		synchronous = "NORMAL"
	}
	switch synchronous {
	case "NORMAL", "FULL", "EXTRA":
	case "OFF":
		return fmt.Errorf("%w: mount %q field %q = %q (OFF) is not durable; use %s",
			ErrInvalidSetting, displayName(spec), "synchronous", settings.Synchronous,
			strings.Join(SupportedSynchronous, ", "))
	default:
		return fmt.Errorf("%w: mount %q field %q = %q; allowed values: %s",
			ErrInvalidSetting, displayName(spec), "synchronous", settings.Synchronous,
			strings.Join(SupportedSynchronous, ", "))
	}
	return nil
}

// DefaultBusyTimeout is the writer wait the engine names when a mount omits
// busy_timeout. It mirrors the SQLite adapter's default so a descriptor-driven
// UI shows the value that will actually be used.
const DefaultBusyTimeout = 5 * time.Second
