package sqliteadapter

// Database-enforced tenant isolation for one tenant file.
//
// SQLite has no row-level security, so the file itself is the authority: the
// single row in main.tenant_meta pins the file to one tenant. Every
// tenant-owned table (a table with a tenant_id column) carries BEFORE
// INSERT/UPDATE/DELETE triggers that abort unless the row tenant is exactly
// that pinned value. A trigger aborts on NULL tenant_id, on a missing
// tenant_meta row (the subquery is NULL), and on any other tenant. The trigger
// is file-bound, not caller-bound: a raw TenantScoped callback that supplies
// another tenant id is rejected by the database, and there is no scope table a
// callback could rewrite to invert the decision.
//
// Why not a TEMP scope table: SQLite rejects a persistent trigger that
// references a temp object ("trigger ... cannot reference objects in database
// temp"). Temp triggers would exist only on the connection that created them
// and would not cover pooled connections or tables added later, so the
// authority must live in main. tenant_meta qualifies as main.tenant_meta in
// every trigger body, so a temp table cannot shadow it.
//
// tenant_meta is immutable after the pin. Three triggers reject INSERT when a
// row exists (which also blocks INSERT OR REPLACE), UPDATE and DELETE. The
// runtime authorizer (authorizer.go) additionally denies those writes and all
// main-schema DDL on the Store connection. Migrations, the pin and trigger
// (re)installation run on a privileged connection that exists only during
// Open/Migrate.
//
// The unknown-file / wrong-file guarantees:
//
//   - an existing Keel tenant file whose tenant_meta does not match the
//     requested tenant is rejected before any migration DDL/DML runs;
//   - an initialized file with no tenant_meta row is rejected unless the
//     caller explicitly declares it uninitialized (the store's catalog flag),
//     in which case the pin happens as soon as the v1 schema creates the
//     table;
//   - a fresh file is pinned while its own migration transaction runs.
//
// Trigger installation is dynamic, never a versioned migration. On every open
// the guard is dropped and recreated (so a replaced permissive body is
// repaired) and every current table with a tenant_id column is covered. During
// migrations, triggers are also created right after a statement that can
// create or alter a table, so a same-migration backfill into the new table is
// guarded. A legacy keel_scope table from the earlier scope design is dropped.
//
// A table with a nullable tenant_id cannot be guarded (NULL would otherwise be
// a hole if the trigger were incomplete); discovery fails closed with a typed
// error. A virtual table that declares tenant_id cannot carry BEFORE triggers;
// it also fails closed with a typed error. Virtual tables without tenant_id
// are skipped: they are not tenant-owned data by the guard's definition.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

const (
	// tenantMetaTable is the file identity pin and the guard's authority.
	tenantMetaTable = "tenant_meta"
	// legacyScopeTable is the removed writable scope cache from the previous
	// design. It is dropped on open if present.
	legacyScopeTable = "keel_scope"
	// tenantGuardRejectPrefix is the stable prefix of every guard abort
	// message. Tests and callers match on it.
	tenantGuardRejectPrefix = "keel: tenant guard"
	// tenantGuardRowMessage is raised by a row-tenant mismatch.
	tenantGuardRowMessage = tenantGuardRejectPrefix + ": row tenant differs from tenant_meta"
	// tenantMetaImmutableMessage is raised by a write to the identity pin.
	tenantMetaImmutableMessage = tenantGuardRejectPrefix + ": tenant_meta is immutable"
)

// Typed guard/identity failures. They are sentinels so a caller can tell a
// schema problem from a busy/locked retry.
var (
	// ErrTenantScopeRequired reports an empty tenant id where a tenant
	// transaction needs one.
	ErrTenantScopeRequired = errors.New("sqliteadapter: tenant scope requires a tenant id")
	// ErrTenantIdentityMismatch reports a file pinned to another tenant.
	ErrTenantIdentityMismatch = errors.New("sqliteadapter: tenant database identity mismatch")
	// ErrTenantIdentityMissing reports an initialized Keel tenant file with no
	// tenant_meta pin.
	ErrTenantIdentityMissing = errors.New("sqliteadapter: tenant database has no tenant_meta identity")
	// ErrNullableTenantID reports a tenant-owned table whose tenant_id column
	// is nullable; the guard cannot fail closed for it.
	ErrNullableTenantID = errors.New("sqliteadapter: tenant-owned table has a nullable tenant_id")
	// ErrVirtualTenantTable reports a virtual table that declares tenant_id;
	// SQLite virtual tables cannot carry BEFORE triggers.
	ErrVirtualTenantTable = errors.New("sqliteadapter: tenant-owned virtual table cannot be guarded")
)

// schemaExecer is satisfied by *sql.Tx and *sql.DB.
type schemaExecer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// tenantMetaExists reports whether the identity table exists in main.
func tenantMetaExists(ctx context.Context, ex schemaExecer) (bool, error) {
	var n int64
	if err := ex.QueryRowContext(ctx,
		`SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name = ?`,
		tenantMetaTable).Scan(&n); err != nil {
		return false, fmt.Errorf("sqliteadapter: inspect tenant_meta: %w", classifySchema(err))
	}
	return n != 0, nil
}

// readTenantMeta returns the pinned tenant, or found=false when the table is
// empty. tenant_meta has a CHECK(id = 1), so at most one row exists.
func readTenantMeta(ctx context.Context, ex schemaExecer) (tenantID string, found bool, err error) {
	err = ex.QueryRowContext(ctx,
		`SELECT tenant_id FROM main.`+tenantMetaTable+` WHERE id = 1`).Scan(&tenantID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("sqliteadapter: read tenant_meta: %w", classifySchema(err))
	}
	return tenantID, true, nil
}

// pinTenantMeta writes the identity row. It must only run when the table is
// empty (verified by the caller); the immutability trigger also rejects an
// insert over an existing row.
func pinTenantMeta(ctx context.Context, ex schemaExecer, tenantID string) error {
	tenantID = strings.TrimSpace(tenantID)
	if tenantID == "" {
		return ErrTenantScopeRequired
	}
	if _, err := ex.ExecContext(ctx,
		`INSERT INTO main.`+tenantMetaTable+` (id, tenant_id) VALUES (1, ?)`, tenantID); err != nil {
		return fmt.Errorf("sqliteadapter: pin tenant_meta: %w", classifySchema(err))
	}
	return nil
}

// verifyTenantIdentity checks the pinned tenant before any migration DDL/DML.
// An existing file must already carry a matching pin; an uninitialized file
// may be pinned only when initialize is true.
func verifyTenantIdentity(ctx context.Context, ex schemaExecer, tenantID string, initialize bool) error {
	tenantID = strings.TrimSpace(tenantID)
	if tenantID == "" {
		// Direct adapter opens may inspect/build a file without naming its
		// tenant. The guard still installs and fails closed for row writes
		// while tenant_meta is empty; only the identity assertion is skipped.
		return nil
	}
	has, err := tenantMetaExists(ctx, ex)
	if err != nil {
		return err
	}
	if !has {
		// A fresh file has no tables at all; the pin happens after v1 creates
		// tenant_meta. An older Keel file must have the table.
		return nil
	}
	stored, found, err := readTenantMeta(ctx, ex)
	if err != nil {
		return err
	}
	if !found {
		if !initialize {
			return fmt.Errorf("%w: initialized tenant database has no tenant_meta", ErrTenantIdentityMissing)
		}
		return pinTenantMeta(ctx, ex, tenantID)
	}
	if stored != tenantID {
		return fmt.Errorf("%w: tenant_meta belongs to %s, not %s", ErrTenantIdentityMismatch, stored, tenantID)
	}
	return nil
}

// verifyPinnedTenant re-reads the pin on a running connection (BeginTenant).
func verifyPinnedTenant(ctx context.Context, ex schemaExecer, tenantID string) error {
	stored, found, err := readTenantMeta(ctx, ex)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("%w: tenant_meta is empty", ErrTenantIdentityMissing)
	}
	if stored != tenantID {
		return fmt.Errorf("%w: tenant_meta belongs to %s, not %s", ErrTenantIdentityMismatch, stored, tenantID)
	}
	return nil
}

// statementMayCreateTable reports whether a migration statement can introduce
// or reshape a tenant-owned table. Triggers are installed right after such a
// statement so a later statement in the same migration is already guarded.
func statementMayCreateTable(statement string) bool {
	upper := strings.ToUpper(strings.TrimSpace(statement))
	return strings.HasPrefix(upper, "CREATE TABLE ") ||
		strings.HasPrefix(upper, "CREATE TABLE IF NOT EXISTS ") ||
		strings.HasPrefix(upper, "CREATE VIRTUAL TABLE ") ||
		strings.HasPrefix(upper, "CREATE VIRTUAL TABLE IF NOT EXISTS ") ||
		strings.HasPrefix(upper, "ALTER TABLE ")
}

// ensureGuardTriggers creates any missing triggers without replacing existing
// bodies. It runs after a migration statement that can create/alter a table:
// the new table is guarded before a later same-migration DML statement. Only
// missing (table, kind) pairs are created, so the repeated calls in a long
// migration do not reissue no-op DDL for every existing table.
func ensureGuardTriggers(ctx context.Context, ex schemaExecer) error {
	if err := ensureTenantMetaGuard(ctx, ex); err != nil {
		return err
	}
	tables, err := tenantOwnedTables(ctx, ex)
	if err != nil {
		return err
	}
	if len(tables) == 0 {
		return nil
	}
	existing, err := existingGuardTriggerKinds(ctx, ex)
	if err != nil {
		return err
	}
	for _, table := range tables {
		for _, kind := range guardTriggerKinds {
			if existing[table][kind] {
				continue
			}
			if _, err := ex.ExecContext(ctx, tenantGuardTriggerSQL(table, kind)); err != nil {
				return fmt.Errorf("sqliteadapter: install tenant guard on %s (%s): %w", table, kind, classifySchema(err))
			}
		}
	}
	return nil
}

// existingGuardTriggerKinds maps table -> trigger kind for the guard triggers
// currently present.
func existingGuardTriggerKinds(ctx context.Context, ex schemaExecer) (map[string]map[string]bool, error) {
	rows, err := ex.QueryContext(ctx,
		`SELECT tbl_name, name FROM sqlite_schema WHERE type = 'trigger' AND name GLOB 'keel_guard_*'`)
	if err != nil {
		return nil, fmt.Errorf("sqliteadapter: list installed guard triggers: %w", classifySchema(err))
	}
	defer rows.Close()
	out := make(map[string]map[string]bool)
	for rows.Next() {
		var table, name string
		if err := rows.Scan(&table, &name); err != nil {
			return nil, fmt.Errorf("sqliteadapter: scan installed guard trigger: %w", classifySchema(err))
		}
		kind := ""
		switch {
		case strings.HasSuffix(name, "_insert"):
			kind = "insert"
		case strings.HasSuffix(name, "_update"):
			kind = "update"
		case strings.HasSuffix(name, "_delete"):
			kind = "delete"
		}
		if kind == "" {
			continue
		}
		if out[table] == nil {
			out[table] = make(map[string]bool, len(guardTriggerKinds))
		}
		out[table][kind] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqliteadapter: list installed guard triggers: %w", classifySchema(err))
	}
	return out, nil
}

// refreshGuardTriggers is the open-time repair: it drops every guard trigger
// (so a replaced permissive body cannot survive) and the legacy keel_scope
// table, then recreates the identity and row triggers from this binary's SQL.
func refreshGuardTriggers(ctx context.Context, ex schemaExecer) error {
	if err := dropGuardTriggers(ctx, ex); err != nil {
		return err
	}
	if err := dropLegacyScopeTable(ctx, ex); err != nil {
		return err
	}
	return ensureGuardTriggers(ctx, ex)
}

func dropGuardTriggers(ctx context.Context, ex schemaExecer) error {
	rows, err := ex.QueryContext(ctx,
		`SELECT name FROM sqlite_schema WHERE type = 'trigger' AND (name GLOB 'keel_guard_*' OR name GLOB 'keel_tenant_meta_*')`)
	if err != nil {
		return fmt.Errorf("sqliteadapter: list guard triggers: %w", classifySchema(err))
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return fmt.Errorf("sqliteadapter: scan guard trigger: %w", classifySchema(err))
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("sqliteadapter: list guard triggers: %w", classifySchema(err))
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("sqliteadapter: list guard triggers: %w", classifySchema(err))
	}
	for _, name := range names {
		if _, err := ex.ExecContext(ctx, "DROP TRIGGER IF EXISTS "+quoteIdent(name)); err != nil {
			return fmt.Errorf("sqliteadapter: drop guard trigger %s: %w", name, classifySchema(err))
		}
	}
	return nil
}

func dropLegacyScopeTable(ctx context.Context, ex schemaExecer) error {
	var n int64
	if err := ex.QueryRowContext(ctx,
		`SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name = ?`,
		legacyScopeTable).Scan(&n); err != nil {
		return fmt.Errorf("sqliteadapter: inspect legacy scope table: %w", classifySchema(err))
	}
	if n == 0 {
		return nil
	}
	if _, err := ex.ExecContext(ctx, "DROP TABLE main."+quoteIdent(legacyScopeTable)); err != nil {
		return fmt.Errorf("sqliteadapter: drop legacy scope table: %w", classifySchema(err))
	}
	return nil
}

var guardTriggerKinds = []string{"insert", "update", "delete"}

// ensureTenantMetaGuard installs the identity immutability triggers. The
// INSERT trigger allows the initial pin (no row yet) and rejects every later
// insert, including INSERT OR REPLACE.
func ensureTenantMetaGuard(ctx context.Context, ex schemaExecer) error {
	for _, statement := range tenantMetaGuardSQL() {
		if _, err := ex.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("sqliteadapter: install tenant_meta guard: %w", classifySchema(err))
		}
	}
	return nil
}

func tenantMetaGuardSQL() []string {
	create := func(name, event, body string) string {
		return fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS %s
BEFORE %s ON %s
BEGIN
	%s
END`,
			quoteIdent("keel_tenant_meta_"+name),
			event,
			quoteIdent(tenantMetaTable),
			body)
	}
	return []string{
		// The pin inserts when the table is empty; any later INSERT (including
		// INSERT OR REPLACE, which fires INSERT before its delete) aborts.
		create("insert", "INSERT",
			`SELECT RAISE(ABORT, '`+tenantMetaImmutableMessage+`')
	WHERE EXISTS (SELECT 1 FROM main.`+tenantMetaTable+` WHERE id = 1);`),
		create("update", "UPDATE",
			`SELECT RAISE(ABORT, '`+tenantMetaImmutableMessage+`');`),
		create("delete", "DELETE",
			`SELECT RAISE(ABORT, '`+tenantMetaImmutableMessage+`');`),
	}
}

// tenantOwnedTables lists main-schema tables that carry a tenant_id column.
// tenant_meta and the legacy scope table are excluded; virtual tables without
// tenant_id are not tenant-owned and are skipped. A nullable tenant_id or a
// virtual table with tenant_id fails closed with a typed error.
func tenantOwnedTables(ctx context.Context, ex schemaExecer) ([]string, error) {
	rows, err := ex.QueryContext(ctx,
		`SELECT name, COALESCE(sql, '') FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("sqliteadapter: list tenant tables: %w", classifySchema(err))
	}
	type tableDef struct {
		name string
		sql  string
	}
	var defs []tableDef
	for rows.Next() {
		var def tableDef
		if err := rows.Scan(&def.name, &def.sql); err != nil {
			rows.Close()
			return nil, fmt.Errorf("sqliteadapter: scan tenant table: %w", classifySchema(err))
		}
		defs = append(defs, def)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("sqliteadapter: list tenant tables: %w", classifySchema(err))
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("sqliteadapter: list tenant tables: %w", classifySchema(err))
	}
	var owned []string
	for _, def := range defs {
		if def.name == tenantMetaTable || def.name == legacyScopeTable {
			continue
		}
		virtual := isVirtualTableSQL(def.sql)
		hasTenant, nullable, err := tenantIDColumn(ctx, ex, def.name)
		if err != nil {
			return nil, err
		}
		if !hasTenant {
			continue
		}
		if virtual {
			return nil, fmt.Errorf("%w: %s", ErrVirtualTenantTable, def.name)
		}
		if nullable {
			return nil, fmt.Errorf("%w: %s.tenant_id", ErrNullableTenantID, def.name)
		}
		owned = append(owned, def.name)
	}
	return owned, nil
}

func isVirtualTableSQL(createSQL string) bool {
	return strings.HasPrefix(strings.ToUpper(strings.TrimSpace(createSQL)), "CREATE VIRTUAL TABLE")
}

// tenantIDColumn reports whether table has a tenant_id column and whether that
// column is nullable. The table-valued pragma is fed a string literal, so a
// table name never becomes SQL.
func tenantIDColumn(ctx context.Context, ex schemaExecer, table string) (has, nullable bool, err error) {
	rows, err := ex.QueryContext(ctx,
		`SELECT name, "notnull" FROM pragma_table_info(`+sqlString(table)+`)`)
	if err != nil {
		return false, false, fmt.Errorf("sqliteadapter: inspect columns of %s: %w", table, classifySchema(err))
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var notNull int64
		if err := rows.Scan(&name, &notNull); err != nil {
			return false, false, fmt.Errorf("sqliteadapter: inspect columns of %s: %w", table, classifySchema(err))
		}
		if strings.EqualFold(name, "tenant_id") {
			has = true
			nullable = notNull == 0
		}
	}
	if err := rows.Err(); err != nil {
		return false, false, fmt.Errorf("sqliteadapter: inspect columns of %s: %w", table, classifySchema(err))
	}
	return has, nullable, nil
}

// tenantGuardTriggerSQL builds one BEFORE trigger for table.
//
// INSERT compares NEW.tenant_id to the pinned identity; DELETE compares OLD;
// UPDATE compares both, so a row cannot be moved between tenants by rewriting
// tenant_id. Every branch aborts on NULL explicitly and the subquery is
// qualified main.tenant_meta, so neither a NULL row tenant nor a temp shadow
// table can pass. The body always reads the authoritative identity row.
func tenantGuardTriggerSQL(table, kind string) string {
	identity := `(SELECT tenant_id FROM main.` + tenantMetaTable + ` WHERE id = 1)`
	var mismatch string
	switch kind {
	case "insert":
		mismatch = `NEW.tenant_id IS NULL
		OR NEW.tenant_id IS NOT ` + identity
	case "update":
		mismatch = `NEW.tenant_id IS NULL
		OR OLD.tenant_id IS NULL
		OR NEW.tenant_id IS NOT ` + identity + `
		OR OLD.tenant_id IS NOT ` + identity
	case "delete":
		mismatch = `OLD.tenant_id IS NULL
		OR OLD.tenant_id IS NOT ` + identity
	}
	return fmt.Sprintf(`CREATE TRIGGER %s
BEFORE %s ON %s
BEGIN
	SELECT RAISE(ABORT, '%s')
	WHERE %s;
END`,
		quoteIdent("keel_guard_"+table+"_"+kind),
		strings.ToUpper(kind),
		quoteIdent(table),
		tenantGuardRowMessage,
		mismatch)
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
