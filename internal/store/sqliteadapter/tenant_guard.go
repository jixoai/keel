package sqliteadapter

// Database-enforced tenant isolation for one tenant file.
//
// SQLite has no row-level security, so isolation is enforced by triggers on
// every tenant-owned table (a table with a tenant_id column). A trigger aborts
// any INSERT/UPDATE/DELETE whose row tenant is not the single row in
// keel_scope. An empty or missing scope row makes the subquery NULL and every
// non-NULL row tenant aborts: fail closed, never "no scope means allowed".
//
// The scope table lives in the main schema, not in temp. SQLite refuses a
// persistent trigger in main that references a temp object:
//
//	trigger ... cannot reference objects in database temp
//
// A temp scope table would therefore require temp triggers, which exist only
// on the connection that created them and would not cover pooled connections
// or tables added later. The main-table row is transaction-local instead: it
// is written after BEGIN IMMEDIATE and deleted again before COMMIT, so it is
// never visible to readers (WAL readers see the pre-transaction snapshot),
// never survives a commit or rollback, and every pooled transaction installs a
// fresh value before its first statement. Outside a tenant write transaction
// the row is absent, which is exactly the fail-closed state.
//
// Triggers are installed dynamically at open, after migrations, by scanning
// sqlite_schema for tables with a tenant_id column. They are deliberately not
// a versioned migration: a later placement/identity migration that adds a
// tenant-owned table is covered by the next open (and the scope table is
// created/scrubbed in the same migration transaction). Control/catalog tables
// are outside the guard, as is tenant_meta: it is the file identity pin and is
// written by the pool's own scoped pin transaction, not tenant business data.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

const (
	// tenantScopeTable is the single-row scope table inside each tenant file.
	tenantScopeTable = "keel_scope"
	// tenantMetaTable is the file identity pin; it is deliberately outside the
	// guard (the pin transaction sets the scope, the trigger does not judge it).
	tenantMetaTable = "tenant_meta"
	// tenantScopeMismatch is the abort message every guard trigger raises.
	// Tests and callers match on this text.
	tenantScopeMismatch = "keel: tenant scope mismatch"
)

// ErrTenantScopeRequired reports an empty tenant id where a scoped write
// transaction needs one.
var ErrTenantScopeRequired = errors.New("sqliteadapter: tenant scope requires a tenant id")

// schemaExecer is satisfied by *sql.Tx and *sql.DB. Migrations use *sql.Tx;
// the adapter's BeginTenant uses *sql.Tx too.
type schemaExecer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// ensureTenantScopeTable creates the (empty) scope table if this file predates
// the guard.
func ensureTenantScopeTable(ctx context.Context, ex schemaExecer) error {
	if _, err := ex.ExecContext(ctx,
		`CREATE TABLE IF NOT EXISTS `+tenantScopeTable+` (tenant_id TEXT PRIMARY KEY)`); err != nil {
		return fmt.Errorf("sqliteadapter: create tenant scope table: %w", classifySchema(err))
	}
	return nil
}

// setTenantScope resets the scope to exactly one tenant on this transaction.
// DELETE first makes a reused pooled connection start clean; the INSERT leaves
// exactly one row, which every guard trigger reads.
func setTenantScope(ctx context.Context, ex schemaExecer, tenantID string) error {
	tenantID = strings.TrimSpace(tenantID)
	if tenantID == "" {
		return ErrTenantScopeRequired
	}
	if err := ensureTenantScopeTable(ctx, ex); err != nil {
		return err
	}
	if _, err := ex.ExecContext(ctx, `DELETE FROM `+tenantScopeTable); err != nil {
		return fmt.Errorf("sqliteadapter: reset tenant scope: %w", classifySchema(err))
	}
	if _, err := ex.ExecContext(ctx,
		`INSERT INTO `+tenantScopeTable+` (tenant_id) VALUES (?)`, tenantID); err != nil {
		return fmt.Errorf("sqliteadapter: set tenant scope: %w", classifySchema(err))
	}
	return nil
}

// clearTenantScope removes the scope row before COMMIT so no later unscoped
// statement (or a reused pooled connection) can inherit it.
func clearTenantScope(ctx context.Context, ex schemaExecer) error {
	if _, err := ex.ExecContext(ctx, `DELETE FROM `+tenantScopeTable); err != nil {
		return fmt.Errorf("sqliteadapter: clear tenant scope: %w", classifySchema(err))
	}
	return nil
}

// installTenantGuard creates the guard triggers for every current tenant-owned
// table. It is idempotent (CREATE TRIGGER IF NOT EXISTS) and runs in the
// migration transaction after the migrations, so a file upgraded from an older
// schema gets the guard in the same commit that changed its tables.
func installTenantGuard(ctx context.Context, ex schemaExecer) error {
	if err := ensureTenantScopeTable(ctx, ex); err != nil {
		return err
	}
	// Migrate clears the scope after this call, so a migration transaction's
	// backfill scope never commits. Creating triggers is DDL and does not
	// depend on the scope row.
	tables, err := tenantOwnedTables(ctx, ex)
	if err != nil {
		return err
	}
	for _, table := range tables {
		for _, kind := range []string{"insert", "update", "delete"} {
			if _, err := ex.ExecContext(ctx, tenantGuardTriggerSQL(table, kind)); err != nil {
				return fmt.Errorf("sqliteadapter: install tenant guard on %s (%s): %w", table, kind, classifySchema(err))
			}
		}
	}
	return nil
}

// tenantOwnedTables lists main-schema tables that carry a tenant_id column.
// system tables (sqlite_%) are excluded by their name. Two special tables also
// have a tenant_id column but are not tenant data:
//
//   - keel_scope is the scope itself (guarding it would make setting the scope
//     recursive);
//   - tenant_meta is the file identity pin, written once by the pool's scoped
//     pin transaction (an uninitialized file has no identity yet).
//
// schema_migrations has no tenant_id column and is naturally excluded.
func tenantOwnedTables(ctx context.Context, ex schemaExecer) ([]string, error) {
	rows, err := ex.QueryContext(ctx,
		`SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("sqliteadapter: list tenant tables: %w", classifySchema(err))
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return nil, fmt.Errorf("sqliteadapter: scan tenant table: %w", classifySchema(err))
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("sqliteadapter: list tenant tables: %w", classifySchema(err))
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("sqliteadapter: list tenant tables: %w", classifySchema(err))
	}
	var owned []string
	for _, name := range names {
		// The scope and the identity pin are the authority the guard relies
		// on, not data it guards.
		if name == tenantMetaTable || name == tenantScopeTable {
			continue
		}
		var columns int64
		if err := ex.QueryRowContext(ctx,
			`SELECT count(*) FROM pragma_table_info(`+sqlString(name)+`) WHERE name = 'tenant_id'`).Scan(&columns); err != nil {
			return nil, fmt.Errorf("sqliteadapter: inspect columns of %s: %w", name, classifySchema(err))
		}
		if columns > 0 {
			owned = append(owned, name)
		}
	}
	return owned, nil
}

// tenantGuardTriggerSQL builds one BEFORE trigger for table.
//
// INSERT and UPDATE compare NEW.tenant_id; DELETE compares OLD.tenant_id.
// UPDATE also checks OLD so a row cannot be "moved" between tenants by
// rewriting its tenant_id (the weaker check would accept NEW == scope even
// when OLD belonged to another tenant). The comparison uses IS NOT so a NULL
// row tenant is treated as a mismatch and an absent scope (subquery NULL) is
// not permission.
func tenantGuardTriggerSQL(table, kind string) string {
	scope := `(SELECT tenant_id FROM ` + tenantScopeTable + ` LIMIT 1)`
	var body string
	switch kind {
	case "insert":
		body = `NEW.tenant_id IS NOT ` + scope
	case "update":
		body = `NEW.tenant_id IS NOT ` + scope + `
		     OR OLD.tenant_id IS NOT ` + scope
	case "delete":
		body = `OLD.tenant_id IS NOT ` + scope
	}
	return fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS %s
BEFORE %s ON %s
BEGIN
	SELECT RAISE(ABORT, '%s')
	WHERE %s;
END`,
		quoteIdent("keel_guard_"+table+"_"+kind),
		strings.ToUpper(kind),
		quoteIdent(table),
		tenantScopeMismatch,
		body)
}

// quoteIdent quotes a SQLite identifier (double quotes, doubled inside).
func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// sqlString quotes a string literal for the table-valued pragma argument.
// Table names come from sqlite_schema, never from a request, but they can
// contain characters that need quoting.
func sqlString(value string) string {
	return `'` + strings.ReplaceAll(value, `'`, `''`) + `'`
}
