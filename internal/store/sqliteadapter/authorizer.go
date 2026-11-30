package sqliteadapter

// Per-connection SQLite authorization for the two tenant-file modes.
//
// A tenant file is opened twice:
//
//   - a privileged migration pool (no authorizer) that may create/drop tables
//     and triggers, pin tenant_meta and run migrations. It exists only for the
//     duration of one Open/Migrate and is never handed to callers.
//   - a guarded runtime pool whose every physical connection carries the
//     authorizer below. It denies main-schema DDL, writes to tenant_meta and
//     PRAGMA writable_schema, so a Store callback can neither drop/replace the
//     guard triggers nor rewrite the file identity.
//
// The mode is selected by constructing a private sqlite.Driver per pool and
// registering the policy with Driver.RegisterConnectionHook. The process-level
// driver is untouched, so another package's SQLite database (the board
// adapter) keeps its own policy. The old process-wide ATTACH denial is kept for
// the package-level driver as well.

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"

	"modernc.org/sqlite"
)

// attachDenyOnly is the control-database policy: control writes need DDL, but
// no Keel SQLite connection may ATTACH another database file.
func attachDenyOnly(action sqlite.AuthorizerActionCode, _, _, _, _ string) sqlite.AuthorizerReturnCode {
	switch action {
	case sqlite.AuthAttach, sqlite.AuthDetach:
		return sqlite.AuthorizerDeny
	default:
		return sqlite.AuthorizerOK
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
// Automatic indexes chosen by the query planner are allowed (arg1 is empty);
// denying them would break ordinary reads. Temp DDL is not needed by any Store
// path and is denied so a temp table cannot shadow the unqualified tenant
// tables.
func tenantGuardAuthorizer(action sqlite.AuthorizerActionCode, arg1, arg2, _, _ string) sqlite.AuthorizerReturnCode {
	switch action {
	case sqlite.AuthAttach, sqlite.AuthDetach:
		return sqlite.AuthorizerDeny
	case sqlite.AuthPragma:
		switch strings.ToLower(arg1) {
		case "writable_schema", "synchronous", "journal_mode", "query_only",
			"foreign_keys", "ignore_check_constraints", "locking_mode",
			"busy_timeout", "user_version", "application_id",
			"schema_version", "legacy_file_format":
			// Reads of these pragmas are used by Open/verification; only a
			// value-setting statement changes durability or integrity.
			if strings.TrimSpace(arg2) != "" {
				return sqlite.AuthorizerDeny
			}
		case "recursive_triggers":
			// A plain read has no value and stays allowed; disabling the
			// setting would let INSERT OR REPLACE delete a conflicting foreign
			// row without firing its DELETE trigger.
			if strings.TrimSpace(arg2) != "" {
				return sqlite.AuthorizerDeny
			}
		}
	case sqlite.AuthInsert, sqlite.AuthUpdate, sqlite.AuthDelete:
		if strings.EqualFold(arg1, tenantMetaTable) || strings.EqualFold(arg1, "schema_migrations") {
			return sqlite.AuthorizerDeny
		}
	case sqlite.AuthCreateTable, sqlite.AuthCreateTempTable,
		sqlite.AuthDropTable, sqlite.AuthDropTempTable,
		sqlite.AuthAlterTable,
		sqlite.AuthCreateTrigger, sqlite.AuthCreateTempTrigger,
		sqlite.AuthDropTrigger, sqlite.AuthDropTempTrigger,
		sqlite.AuthCreateView, sqlite.AuthCreateTempView,
		sqlite.AuthDropView, sqlite.AuthDropTempView,
		sqlite.AuthCreateVTable, sqlite.AuthDropVTable:
		return sqlite.AuthorizerDeny
	case sqlite.AuthCreateIndex, sqlite.AuthCreateTempIndex,
		sqlite.AuthDropIndex, sqlite.AuthDropTempIndex:
		// arg1 is the index name. An empty name is an automatic index the
		// planner creates for a read; any explicit index DDL is denied.
		if arg1 != "" {
			return sqlite.AuthorizerDeny
		}
	}
	return sqlite.AuthorizerOK
}

// modeConnector binds one private driver mode to one DSN. It exists because
// modernc's package-level Driver is process-global; a private Driver keeps the
// policy on exactly the pools this package opens.
type modeConnector struct {
	driver *sqlite.Driver
	dsn    string
}

// Connect implements driver.Connector.
func (c *modeConnector) Connect(ctx context.Context) (driver.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return c.driver.Open(c.dsn)
}

// Driver implements driver.Connector.
func (c *modeConnector) Driver() driver.Driver { return c.driver }

// newModeConnector builds a private driver whose new connections install fn
// (nil means no authorizer) and returns a connector for dsn.
func newModeConnector(dsn string, fn sqlite.AuthorizerFn) driver.Connector {
	drv := &sqlite.Driver{}
	if fn != nil {
		drv.RegisterConnectionHook(func(conn sqlite.ExecQuerierContext, _ string) error {
			registerer, ok := conn.(sqlite.AuthorizerRegisterer)
			if !ok {
				return errors.New("sqliteadapter: driver connection does not support authorizers")
			}
			return registerer.RegisterAuthorizer(fn)
		})
	}
	return &modeConnector{driver: drv, dsn: dsn}
}

// openPool opens a database/sql pool over one private driver mode.
func openPool(dsn string, fn sqlite.AuthorizerFn, maxOpen int) *sql.DB {
	db := sql.OpenDB(newModeConnector(dsn, fn))
	db.SetMaxOpenConns(maxOpen)
	db.SetMaxIdleConns(maxOpen)
	db.SetConnMaxLifetime(0)
	return db
}
