package sqliteadapter

// Per-connection SQLite authorization for the two tenant-file modes.
//
// A tenant file is opened twice:
//
//   - a privileged migration pool (attach-deny only) that may create/drop
//     tables and triggers, pin tenant_meta and run migrations. It exists only
//     for the duration of one Open/Migrate and is never handed to callers.
//   - a guarded runtime pool whose every physical connection carries the
//     authorizer below. It denies main-schema DDL, writes to tenant_meta and
//     PRAGMA writable_schema, so a Store callback can neither drop/replace the
//     guard triggers nor rewrite the file identity.
//
// liustack/sqlite v0.6.0+ exposes a per-connector authorizer
// (WithAuthorizer) plus SQLite's own limits (WithLimit) and defensive mode
// (WithDefensive). Each pool is its own connector, so the policy is bound to
// exactly the pools this package opens. The process-wide connection hook of
// modernc has no equivalent; a raw sql.Open("sqlite", ...) elsewhere in the
// process is not covered (documented as a spike risk).

import (
	"database/sql"
	"strings"

	"github.com/liustack/sqlite"
)

// poolMode selects the connection rules for one pool. The migration, control,
// WAL-checkpoint and watch pools all use the attach-deny policy; only the
// tenant runtime pool installs the full tenant guard.
type poolMode int

const (
	poolAttachDeny poolMode = iota
	poolTenantGuard
)

// attachDenyOnly is the control/migration policy: those writes need DDL, but
// no Keel SQLite connection may ATTACH another database file.
func attachDenyOnly(action sqlite.AuthAction, _, _, _, _ string) (sqlite.AuthResult, error) {
	switch action {
	case sqlite.ActionAttach, sqlite.ActionDetach:
		return sqlite.AuthDeny, nil
	default:
		return sqlite.AuthAllow, nil
	}
}

// tenantGuardAuthorizer is the runtime policy for tenant files. It is
// deliberately limited to the authority boundary:
//
//   - all DDL (tables, triggers, views, virtual tables and explicitly named
//     indexes, including TEMP objects) is denied, so a callback cannot drop or
//     replace a guard trigger, drop tenant_meta, or create a temp table that
//     shadows an unqualified Store query;
//   - INSERT/UPDATE/DELETE on tenant_meta is denied, so a callback cannot
//     rewrite the file identity;
//   - PRAGMA writable_schema and durability/integrity-changing pragmas are
//     denied, so sqlite_schema and the file's durable mode cannot be edited;
//   - ATTACH/DETACH is denied, so another file cannot be reached.
//
// Automatic indexes chosen by the query planner are allowed (arg3 is empty);
// denying them would break ordinary reads. Temp DDL is not needed by any Store
// path and is denied so a temp table cannot shadow the unqualified tenant
// tables.
//
// The driver's own statements (BEGIN/COMMIT/ROLLBACK and PRAGMA data_version)
// are allowed; neededByDriver is the authoritative list for those.
func tenantGuardAuthorizer(action sqlite.AuthAction, arg3, arg4, _, _ string) (sqlite.AuthResult, error) {
	if sqlite.NeededByDriver(action, arg3, arg4) {
		return sqlite.AuthAllow, nil
	}
	switch action {
	case sqlite.ActionAttach, sqlite.ActionDetach:
		return sqlite.AuthDeny, nil
	case sqlite.ActionPragma:
		switch strings.ToLower(arg3) {
		case "writable_schema", "synchronous", "journal_mode", "query_only",
			"foreign_keys", "ignore_check_constraints", "locking_mode",
			"busy_timeout", "user_version", "application_id",
			"schema_version", "legacy_file_format":
			// Reads of these pragmas are used by Open/verification; only a
			// value-setting statement changes durability or integrity.
			if strings.TrimSpace(arg4) != "" {
				return sqlite.AuthDeny, nil
			}
		case "recursive_triggers":
			// A plain read has no value and stays allowed; disabling the
			// setting would let INSERT OR REPLACE delete a conflicting foreign
			// row without firing its DELETE trigger.
			if strings.TrimSpace(arg4) != "" {
				return sqlite.AuthDeny, nil
			}
		}
	case sqlite.ActionInsert, sqlite.ActionUpdate, sqlite.ActionDelete:
		if strings.EqualFold(arg3, tenantMetaTable) || strings.EqualFold(arg3, "schema_migrations") {
			return sqlite.AuthDeny, nil
		}
	case sqlite.ActionCreateTable, sqlite.ActionCreateTempTable,
		sqlite.ActionDropTable, sqlite.ActionDropTempTable,
		sqlite.ActionAlterTable,
		sqlite.ActionCreateTrigger, sqlite.ActionCreateTempTrigger,
		sqlite.ActionDropTrigger, sqlite.ActionDropTempTrigger,
		sqlite.ActionCreateView, sqlite.ActionCreateTempView,
		sqlite.ActionDropView, sqlite.ActionDropTempView,
		sqlite.ActionCreateVtable, sqlite.ActionDropVtable:
		return sqlite.AuthDeny, nil
	case sqlite.ActionCreateIndex, sqlite.ActionCreateTempIndex,
		sqlite.ActionDropIndex, sqlite.ActionDropTempIndex:
		// arg3 is the index name. An empty name is an automatic index the
		// planner creates for a read; any explicit index DDL is denied.
		if arg3 != "" {
			return sqlite.AuthDeny, nil
		}
	}
	return sqlite.AuthAllow, nil
}

// poolOptions returns the connector options for a pool mode. SQLite's own
// LimitAttached=0 and DBCONFIG_DEFENSIVE back up the authorizer: the limit
// refuses a second database at the engine level, and defensive mode makes
// PRAGMA writable_schema a no-op if a path ever bypasses the callback.
func poolOptions(mode poolMode) []sqlite.Option {
	opts := []sqlite.Option{sqlite.WithLimit(sqlite.LimitAttached, 0)}
	switch mode {
	case poolTenantGuard:
		opts = append(opts, sqlite.WithAuthorizer(tenantGuardAuthorizer), sqlite.WithDefensive())
	default:
		opts = append(opts, sqlite.WithAuthorizer(attachDenyOnly))
	}
	return opts
}

// openPool opens a database/sql pool over one connection policy.
func openPool(dsn string, mode poolMode, maxOpen int) (*sql.DB, error) {
	connector, err := sqlite.NewConnector(dsn, poolOptions(mode)...)
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(maxOpen)
	db.SetMaxIdleConns(maxOpen)
	db.SetConnMaxLifetime(0)
	return db, nil
}
