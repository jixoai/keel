package pluginstorage

// PostgreSQL namespace provider. One namespace owns one schema; the provider
// opens a dedicated pool per namespace whose search_path is pinned to that
// schema, so a query cannot address another namespace's tables by an
// unqualified name. Capabilities are the PostgreSQL full set; the namespace
// migration installs the same FORCE ROW LEVEL SECURITY policy the core catalog
// uses, qualified to the namespace schema.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/fnv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jixoai/keel/internal/store/pgadapter"
	"github.com/jixoai/keel/internal/store/storage"
)

// PostgresConfig names the database and tunes each namespace pool. Schemas
// selects an explicit schema per namespace; a definition's PostgresSchema (or
// its default keel_<name>) applies otherwise.
type PostgresConfig struct {
	DSN string
	// Schemas overrides the schema per namespace. This is how one database can
	// host several projects' namespaces.
	Schemas map[NamespaceName]string
	// CoreSchema is the schema the core store uses (public by default). A
	// namespace may not claim it: plugin rows must not land in the host catalog.
	CoreSchema string
	// DisableRLS skips the namespace tenant_isolation policies. It exists for a
	// managed cluster that forbids CREATE ROLE; the namespace then reports
	// RowLevelSecurity=false instead of claiming a guard it did not apply.
	DisableRLS bool
	// MaxConns bounds each namespace pool. Zero uses 8.
	MaxConns int32
	// MinConns keeps idle connections ready. Zero uses 0.
	MinConns int32
	// StatementTimeout is applied to every namespace connection. Zero uses 5s.
	StatementTimeout time.Duration
}

// PostgresProvider opens PostgreSQL namespaces. It caches one handle per name;
// Close releases them all.
type PostgresProvider struct {
	cfg PostgresConfig

	mu      sync.Mutex
	defs    map[NamespaceName]Definition
	schemas map[NamespaceName]string
	handles map[NamespaceName]Namespace
	closed  bool
}

var _ Provider = (*PostgresProvider)(nil)

// NewPostgres validates the definitions and prepares the provider. A DSN is
// required; the provider does not infer a backend from anything else.
func NewPostgres(cfg PostgresConfig, defs []Definition) (*PostgresProvider, error) {
	if strings.TrimSpace(cfg.DSN) == "" {
		return nil, errors.New("pluginstorage: a PostgreSQL DSN is required")
	}
	validated, err := validateDefinitions(defs)
	if err != nil {
		return nil, err
	}
	for name, def := range validated {
		if len(def.PostgresMigrations) == 0 {
			return nil, fmt.Errorf("pluginstorage: namespace %q has no PostgreSQL migrations", name)
		}
	}
	schemas, err := resolvePostgresSchemas(cfg, validated)
	if err != nil {
		return nil, err
	}
	return &PostgresProvider{cfg: cfg, defs: validated, schemas: schemas, handles: make(map[NamespaceName]Namespace)}, nil
}

// resolvePostgresSchemas fixes each namespace's effective schema and refuses a
// reserved or duplicated one. A provider that opened two namespaces into the
// same schema would silently let one read the other's tables.
func resolvePostgresSchemas(cfg PostgresConfig, defs map[NamespaceName]Definition) (map[NamespaceName]string, error) {
	core := strings.TrimSpace(cfg.CoreSchema)
	if core == "" {
		core = "public"
	}
	if !validIdentifier(core) {
		return nil, fmt.Errorf("pluginstorage: unsafe core schema name %q", cfg.CoreSchema)
	}
	reserved := map[string]string{
		"public":              "public is the default host catalog schema",
		"pg_catalog":          "pg_catalog is reserved by PostgreSQL",
		"information_schema":  "information_schema is reserved by PostgreSQL",
		"pg_toast":            "pg_toast is reserved by PostgreSQL",
		strings.ToLower(core): "the core catalog schema is not a plugin namespace",
	}
	schemas := make(map[NamespaceName]string, len(defs))
	seen := make(map[string]NamespaceName, len(defs))
	for name, def := range defs {
		schema := postgresSchema(def)
		if override := strings.TrimSpace(string(cfg.Schemas[name])); override != "" {
			if !validIdentifier(override) {
				return nil, fmt.Errorf("pluginstorage: unsafe PostgreSQL schema %q for namespace %q", override, name)
			}
			schema = override
		}
		if reason, ok := reserved[strings.ToLower(schema)]; ok {
			return nil, fmt.Errorf("pluginstorage: namespace %q may not use schema %q: %s", name, schema, reason)
		}
		if other, ok := seen[strings.ToLower(schema)]; ok {
			return nil, fmt.Errorf("pluginstorage: namespaces %q and %q resolve to the same PostgreSQL schema %q", other, name, schema)
		}
		seen[strings.ToLower(schema)] = name
		schemas[name] = schema
	}
	return schemas, nil
}

// Namespaces lists the configured names in stable order.
func (p *PostgresProvider) Namespaces() []NamespaceName { return sortedNames(p.defs) }

// Open opens (or returns the cached handle for) one namespace.
func (p *PostgresProvider) Open(ctx context.Context, name NamespaceName) (Namespace, error) {
	if p == nil {
		return nil, errors.New("pluginstorage: nil provider")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, fmt.Errorf("%w: provider", ErrClosed)
	}
	if handle, ok := p.handles[name]; ok {
		return handle, nil
	}
	def, ok := p.defs[name]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownNamespace, name)
	}
	schema := p.schemas[name]

	poolConfig, err := pgxpool.ParseConfig(p.cfg.DSN)
	if err != nil {
		return nil, fmt.Errorf("pluginstorage: parse dsn: %w", err)
	}
	maxConns := p.cfg.MaxConns
	if maxConns <= 0 {
		maxConns = 8
	}
	poolConfig.MaxConns = maxConns
	poolConfig.MinConns = p.cfg.MinConns
	poolConfig.MaxConnLifetime = 30 * time.Minute
	poolConfig.MaxConnIdleTime = 5 * time.Minute
	poolConfig.HealthCheckPeriod = 30 * time.Second
	statementTimeout := p.cfg.StatementTimeout
	if statementTimeout <= 0 {
		statementTimeout = 5 * time.Second
	}
	poolConfig.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		// The namespace pool is the namespace owner's operator path: every
		// query carries its tenant predicate and the RLS bypass marker matches
		// the core operator pool. Isolation between namespaces is the separate
		// schema and the separate pool, not a session variable.
		_, err := conn.Exec(ctx, fmt.Sprintf(
			"SET statement_timeout = %d; SET idle_in_transaction_session_timeout = '3s'; SET app.bypass_rls = 'on'; SET search_path TO %s",
			statementTimeout.Milliseconds(), quoteIdent(schema)))
		return err
	}
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, fmt.Errorf("pluginstorage: open namespace %q: %w", name, err)
	}
	db := pgadapter.Wrap(pool)
	handle := &handleBase{
		name:     name,
		kind:     KindPostgres,
		identity: "postgres:" + schema,
		db:       db,
		caps:     postgresNamespaceCapabilitiesFor(p.cfg.DisableRLS),
		closeFn:  func() error { db.Close(); return nil },
	}
	handle.migrateFn = func(ctx context.Context) error {
		return migratePostgres(ctx, db, def, schema)
	}
	if err := handle.Migrate(ctx); err != nil {
		_ = handle.Close()
		return nil, err
	}
	if len(def.TenantTables) > 0 && !p.cfg.DisableRLS {
		if err := applyPostgresRLS(ctx, db, schema, def.TenantTables); err != nil {
			_ = handle.Close()
			return nil, err
		}
	}
	p.handles[name] = handle
	return handle, nil
}

// Close releases every opened namespace. It is idempotent.
func (p *PostgresProvider) Close() error {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	p.closed = true
	var errs []error
	for _, name := range sortedNames(p.handles) {
		if err := p.handles[name].Close(); err != nil {
			errs = append(errs, err)
		}
	}
	p.handles = nil
	return errors.Join(errs...)
}

func postgresNamespaceCapabilitiesFor(disableRLS bool) storage.Capabilities {
	return storage.Capabilities{
		Durable:            true,
		Migrations:         true,
		RowLevelSecurity:   !disableRLS,
		CrossProcessLeases: true,
		ListenNotify:       true,
	}
}

const namespaceLedgerTable = "namespace_migrations"

func migrationChecksum(migration Migration) string {
	hash := sha256.New()
	for _, statement := range migration.Statements {
		_, _ = hash.Write([]byte(strings.TrimSpace(statement)))
		_, _ = hash.Write([]byte{0})
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func namespaceLockKey(name NamespaceName) int64 {
	hash := fnv.New64a()
	_, _ = hash.Write([]byte("keel.namespace.migrate|" + string(name)))
	return int64(hash.Sum64())
}

func migratePostgres(ctx context.Context, db storage.DB, def Definition, schema string) error {
	tx, err := db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("pluginstorage: migrate %q begin: %w", def.Name, err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = 0; SET LOCAL lock_timeout = '30s'"); err != nil {
		return fmt.Errorf("pluginstorage: migrate %q settings: %w", def.Name, err)
	}
	// Serialize before CREATE SCHEMA: two replicas/processes opening the same
	// namespace concurrently must not race the schema creation (PostgreSQL can
	// report a duplicate key from CREATE SCHEMA IF NOT EXISTS).
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", namespaceLockKey(def.Name)); err != nil {
		return fmt.Errorf("pluginstorage: migrate %q lock: %w", def.Name, err)
	}
	if _, err := tx.Exec(ctx, "CREATE SCHEMA IF NOT EXISTS "+quoteIdent(schema)); err != nil {
		return fmt.Errorf("pluginstorage: migrate %q create schema: %w", def.Name, err)
	}
	if _, err := tx.Exec(ctx, "SET LOCAL search_path TO "+quoteIdent(schema)); err != nil {
		return fmt.Errorf("pluginstorage: migrate %q search_path: %w", def.Name, err)
	}
	if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS `+namespaceLedgerTable+` (
		namespace  text NOT NULL,
		version    bigint NOT NULL,
		checksum   text NOT NULL,
		applied_at timestamptz NOT NULL DEFAULT now(),
		PRIMARY KEY (namespace, version)
	)`); err != nil {
		return fmt.Errorf("pluginstorage: migrate %q ledger: %w", def.Name, err)
	}

	stored := make(map[int64]string, len(def.PostgresMigrations))
	rows, err := tx.Query(ctx,
		`SELECT version, checksum FROM `+namespaceLedgerTable+` WHERE namespace = $1 ORDER BY version`,
		string(def.Name))
	if err != nil {
		return fmt.Errorf("pluginstorage: migrate %q read ledger: %w", def.Name, err)
	}
	for rows.Next() {
		var version int64
		var checksum string
		if err := rows.Scan(&version, &checksum); err != nil {
			rows.Close()
			return fmt.Errorf("pluginstorage: migrate %q scan ledger: %w", def.Name, err)
		}
		stored[version] = checksum
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("pluginstorage: migrate %q read ledger: %w", def.Name, err)
	}
	rows.Close()

	highest := int64(0)
	for _, migration := range def.PostgresMigrations {
		checksum := migrationChecksum(migration)
		if applied, ok := stored[migration.Version]; ok {
			if applied != checksum {
				return fmt.Errorf("pluginstorage: namespace %q migration %d checksum mismatch (stored %s, binary %s)",
					def.Name, migration.Version, applied, checksum)
			}
		} else {
			for _, statement := range migration.Statements {
				if _, err := tx.Exec(ctx, statement); err != nil {
					return fmt.Errorf("pluginstorage: namespace %q migration %d: %w", def.Name, migration.Version, err)
				}
			}
			if _, err := tx.Exec(ctx,
				`INSERT INTO `+namespaceLedgerTable+` (namespace, version, checksum) VALUES ($1, $2, $3)`,
				string(def.Name), migration.Version, checksum); err != nil {
				return fmt.Errorf("pluginstorage: namespace %q record migration %d: %w", def.Name, migration.Version, err)
			}
		}
		if migration.Version > highest {
			highest = migration.Version
		}
	}
	for version := range stored {
		if version > highest {
			return fmt.Errorf("pluginstorage: namespace %q database is newer than this binary (schema version %d, binary %d)",
				def.Name, version, highest)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("pluginstorage: migrate %q commit: %w", def.Name, err)
	}
	return nil
}

// applyPostgresRLS installs the tenant guard on the namespace's tenant tables.
// It mirrors the core catalog's policy (app.tenant_id / app.bypass_rls) but is
// schema-qualified, so two namespaces never share a policy or a table.
func applyPostgresRLS(ctx context.Context, db storage.DB, schema string, tables []string) error {
	applied, err := postgresRLSApplied(ctx, db, schema, tables)
	if err != nil {
		return err
	}
	if applied {
		return nil
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("pluginstorage: rls %s begin: %w", schema, err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = 0; SET LOCAL lock_timeout = '30s'"); err != nil {
		return fmt.Errorf("pluginstorage: rls %s settings: %w", schema, err)
	}
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", namespaceLockKey("rls:"+NamespaceName(schema))); err != nil {
		return fmt.Errorf("pluginstorage: rls %s lock: %w", schema, err)
	}
	// The RLS role is database-global while policies are namespace-local. Use
	// the core RLS migration's lock key so a boot that applies the core catalog
	// and a plugin namespace at the same time cannot race CREATE ROLE.
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(714323)"); err != nil {
		return fmt.Errorf("pluginstorage: rls %s role lock: %w", schema, err)
	}
	for _, statement := range postgresRLSStatements(schema, tables) {
		if _, err := tx.Exec(ctx, statement); err != nil {
			return fmt.Errorf("pluginstorage: rls %s: %w", schema, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("pluginstorage: rls %s commit: %w", schema, err)
	}
	return nil
}

func postgresRLSApplied(ctx context.Context, db storage.DB, schema string, tables []string) (bool, error) {
	for _, table := range tables {
		var ok bool
		if err := db.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1
				  FROM pg_class c
				  JOIN pg_namespace n ON n.oid = c.relnamespace
				 WHERE n.nspname = $1
				   AND c.relname = $2
				   AND c.relkind = 'r'
				   AND c.relrowsecurity
				   AND c.relforcerowsecurity
				   AND EXISTS (SELECT 1 FROM pg_policy p
				                WHERE p.polrelid = c.oid AND p.polname = 'tenant_isolation')
			)`, schema, table).Scan(&ok); err != nil {
			return false, fmt.Errorf("pluginstorage: rls probe %s.%s: %w", schema, table, err)
		}
		if !ok {
			return false, nil
		}
	}
	return true, nil
}

// postgresRLSRole mirrors store.RLSRoleName. The role is shared by the
// database; the policy and grantees are namespace-local.
const postgresRLSRole = "keel_app"

func postgresRLSStatements(schema string, tables []string) []string {
	qualifiedSchema := quoteIdent(schema)
	statements := []string{
		fmt.Sprintf(`DO $$
BEGIN
    EXECUTE format('GRANT %%I TO CURRENT_USER', %s);
EXCEPTION WHEN OTHERS THEN
    RAISE WARNING 'keel: cannot grant %s to the current user; grant it out of band for tenant-scoped connections';
END
$$`, quoteLiteral(postgresRLSRole), postgresRLSRole),
		fmt.Sprintf(`DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = %s) THEN
        EXECUTE format('CREATE ROLE %%I NOLOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE', %s);
    END IF;
END
$$`, quoteLiteral(postgresRLSRole), quoteLiteral(postgresRLSRole)),
		fmt.Sprintf(`DO $$
BEGIN
    EXECUTE format('ALTER ROLE %%I NOSUPERUSER NOBYPASSRLS', %s);
EXCEPTION WHEN insufficient_privilege THEN
    RAISE WARNING 'keel: cannot assert RLS role attributes on %s (managed cluster?); RLS stays enabled';
END
$$`, quoteLiteral(postgresRLSRole), postgresRLSRole),
		fmt.Sprintf(`GRANT USAGE ON SCHEMA %s TO %s`, qualifiedSchema, quoteIdent(postgresRLSRole)),
		fmt.Sprintf(`GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA %s TO %s`, qualifiedSchema, quoteIdent(postgresRLSRole)),
	}
	for _, table := range tables {
		qualified := qualifiedSchema + "." + quoteIdent(table)
		statements = append(statements,
			fmt.Sprintf(`GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE %s TO %s`, qualified, quoteIdent(postgresRLSRole)),
			fmt.Sprintf(`ALTER TABLE %s ENABLE ROW LEVEL SECURITY`, qualified),
			fmt.Sprintf(`ALTER TABLE %s FORCE ROW LEVEL SECURITY`, qualified),
			fmt.Sprintf(`DROP POLICY IF EXISTS tenant_isolation ON %s`, qualified),
			fmt.Sprintf(`CREATE POLICY tenant_isolation ON %s
    USING (
        current_setting('app.bypass_rls', true) = 'on'
        OR (
            COALESCE(current_setting('app.tenant_id', true), '') <> ''
            AND tenant_id::text = current_setting('app.tenant_id', true)
        )
    )
    WITH CHECK (
        current_setting('app.bypass_rls', true) = 'on'
        OR (
            COALESCE(current_setting('app.tenant_id', true), '') <> ''
            AND tenant_id::text = current_setting('app.tenant_id', true)
        )
    )`, qualified),
		)
	}
	return statements
}

func quoteIdent(name string) string { return `"` + name + `"` }

func quoteLiteral(value string) string { return `'` + value + `'` }
