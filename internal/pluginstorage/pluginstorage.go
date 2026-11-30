// Package pluginstorage is the static storage-plugin boundary: a provider opens
// named namespaces, and each namespace owns one file (SQLite) or one schema
// (PostgreSQL), its own migration ledger and its own capabilities.
//
// The namespace set is deliberately small:
//
//	core        the host catalog and tenant files. It is opened by
//	            internal/store, which owns the tenant registry and routing; no
//	            Provider in this package can open it. A plugin never receives
//	            the core handle.
//	board       board's own database. Board opens this namespace and owns the
//	            keel-side board configuration rows that used to live in the host
//	            catalog.
//	superagent  superagent's own database. superagentstore opens it and owns the
//	            eleven superagent_* tables.
//
// Rules this package enforces at the API boundary:
//
//   - A namespace handle exposes exactly one storage.DB. There is no method
//     returning another namespace, the host ControlDB or a tenant-file handle.
//   - A transaction is begun on exactly one handle; no API combines two
//     handles into one transaction. This is an interface guarantee, not a
//     database privilege boundary: a caller that deliberately writes a
//     schema-qualified name can still reach another PostgreSQL schema when the
//     same role owns both. A hard boundary needs separate databases or roles.
//   - Capabilities and migrations are per namespace. A caller that needs a
//     missing capability fails closed with storage.ErrUnsupported.
//   - SQLite reports CrossProcessLeases=false; a plugin's process-local lease
//     is its own business and must not be described as cross-process.
//
// The provider itself is host/assembly scaffolding. Modules receive the single
// Namespace they own, never the Provider.
package pluginstorage

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/jixoai/keel/internal/store/storage"
)

// NamespaceName identifies one namespace. The three built-in names are fixed;
// a future plugin may declare its own explicit name.
type NamespaceName string

const (
	// NamespaceCore is the host catalog/registry plus tenant files. It is
	// opened by internal/store and is intentionally not available from a
	// Provider in this package.
	NamespaceCore NamespaceName = "core"
	// NamespaceBoard is the board module's own namespace.
	NamespaceBoard NamespaceName = "board"
	// NamespaceSuperagent is the superagent plugin's own namespace.
	NamespaceSuperagent NamespaceName = "superagent"
)

// Kind is the storage implementation behind a namespace.
type Kind string

const (
	KindSQLite   Kind = "sqlite"
	KindPostgres Kind = "postgres"
)

// ErrUnknownNamespace reports a name this provider was not configured with.
var ErrUnknownNamespace = errors.New("pluginstorage: unknown namespace")

// ErrClosed reports an operation on a closed provider or namespace.
var ErrClosed = errors.New("pluginstorage: closed")

// Migration is one append-only schema step. Version starts at 1 and strictly
// increases; the adapter stores a SHA-256 checksum so an edited historical step
// is refused instead of silently diverging between processes.
type Migration struct {
	Version    int64
	Statements []string
}

// Definition declares one namespace's identity, schema and migrations. The
// owning package returns it (for example superagentstore.Definition); the host
// passes the definitions it wants to the provider.
type Definition struct {
	Name NamespaceName
	// PostgresSchema is the PostgreSQL schema the namespace owns. Empty uses
	// "keel_<name>". The schema is created by the migration if absent.
	PostgresSchema string
	// SQLiteFile is the default file name inside the provider's base directory.
	// An explicit per-namespace path overrides it.
	SQLiteFile string
	// SharedSQLiteFile marks a file another adapter already owns (board). The
	// namespace then only adds its own tables/ledger and never asserts or
	// changes the file's application_id. SharedOwner must be set so the adapter
	// can prove the owner initialized the file before this namespace migrates.
	SharedSQLiteFile bool
	// SharedOwner is the owning adapter's SQLite identity. A shared namespace
	// refuses to create tables until the owner's application_id matches and its
	// migration ledger has at least one row. It is required for a shared file
	// and ignored otherwise.
	SharedOwner *SQLiteOwner
	// ApplicationID identifies a namespace-owned SQLite file. Zero derives one
	// from the name. It is ignored for a shared file.
	ApplicationID int64
	// PostgresMigrations and SQLiteMigrations are independent ledgers; they are
	// never versions of the core tenant schema.
	PostgresMigrations []Migration
	SQLiteMigrations   []Migration
	// TenantTables are the tables carrying tenant_id. PostgreSQL namespaces get
	// FORCE ROW LEVEL SECURITY and the tenant_isolation policy on each, mirroring
	// the core catalog's guard.
	TenantTables []string
}

// SQLiteOwner identifies the adapter that owns a shared SQLite file. The shared
// namespace only migrates after the owner has created the file, written its
// application_id and recorded at least one migration in LedgerTable.
type SQLiteOwner struct {
	ApplicationID int64
	LedgerTable   string
}

// CloseHook is implemented by namespace handles that let in-process components
// drop state tied to the handle (for example a process-local lease registry).
// The callback runs after the handle is closed and is never called before.
type CloseHook interface {
	OnClose(func())
}

// Namespace is one opened namespace. DB is the namespace's only storage handle;
// there is deliberately no method returning a host catalog or another
// namespace.
type Namespace interface {
	Name() NamespaceName
	Kind() Kind
	// Identity is a stable, secret-free identity (file path or schema) used for
	// process-local leases. It is not a connection string.
	Identity() string
	// DB is the namespace-owned handle. Safe for concurrent use.
	DB() storage.DB
	Capabilities() storage.Capabilities
	// Migrate applies the namespace's own ledger idempotently.
	Migrate(ctx context.Context) error
	// Close releases the handle. It is idempotent.
	Close() error
}

// Provider opens the definitions it was configured with. Only the host keeps a
// Provider; each module receives its own Namespace.
type Provider interface {
	Open(ctx context.Context, name NamespaceName) (Namespace, error)
	Namespaces() []NamespaceName
	Close() error
}

func validateDefinitions(defs []Definition) (map[NamespaceName]Definition, error) {
	if len(defs) == 0 {
		return nil, errors.New("pluginstorage: at least one namespace definition is required")
	}
	out := make(map[NamespaceName]Definition, len(defs))
	for _, def := range defs {
		if err := validateDefinition(def); err != nil {
			return nil, err
		}
		if _, exists := out[def.Name]; exists {
			return nil, fmt.Errorf("pluginstorage: duplicate namespace %q", def.Name)
		}
		out[def.Name] = def
	}
	return out, nil
}

func validateDefinition(def Definition) error {
	name := strings.TrimSpace(string(def.Name))
	if name == "" {
		return errors.New("pluginstorage: a namespace name is required")
	}
	if !validNamespaceName(name) {
		return fmt.Errorf("pluginstorage: namespace name %q is not a lowercase identifier", def.Name)
	}
	if name == string(NamespaceCore) {
		// The core namespace belongs to internal/store. Registering it here
		// would hand a plugin a second catalog path.
		return fmt.Errorf("%w: namespace %q is owned by the core store", storage.ErrUnsupported, def.Name)
	}
	if def.PostgresSchema != "" && !validIdentifier(def.PostgresSchema) {
		return fmt.Errorf("pluginstorage: namespace %q has an unsafe PostgreSQL schema name %q", def.Name, def.PostgresSchema)
	}
	if !validIdentifier(postgresSchema(def)) {
		return fmt.Errorf("pluginstorage: namespace %q derives an unsafe PostgreSQL schema name %q", def.Name, postgresSchema(def))
	}
	for _, table := range def.TenantTables {
		if !validIdentifier(table) {
			return fmt.Errorf("pluginstorage: namespace %q has an unsafe tenant table name %q", def.Name, table)
		}
	}
	if def.SQLiteFile != "" {
		if filepath.IsAbs(def.SQLiteFile) || strings.ContainsAny(def.SQLiteFile, `/\`) ||
			def.SQLiteFile == "." || def.SQLiteFile == ".." {
			return fmt.Errorf("pluginstorage: namespace %q SQLite file %q must be a plain file name inside the base directory", def.Name, def.SQLiteFile)
		}
	}
	if def.SharedSQLiteFile {
		if def.SharedOwner == nil {
			return fmt.Errorf("pluginstorage: namespace %q shares a SQLite file but declares no owner identity", def.Name)
		}
		if def.SharedOwner.ApplicationID == 0 {
			return fmt.Errorf("pluginstorage: namespace %q shared owner has no application_id", def.Name)
		}
		if !validIdentifier(def.SharedOwner.LedgerTable) {
			return fmt.Errorf("pluginstorage: namespace %q shared owner has an unsafe ledger table %q", def.Name, def.SharedOwner.LedgerTable)
		}
	} else if def.SharedOwner != nil {
		return fmt.Errorf("pluginstorage: namespace %q declares SharedOwner without SharedSQLiteFile", def.Name)
	}
	for label, migrations := range map[string][]Migration{
		"postgres": def.PostgresMigrations,
		"sqlite":   def.SQLiteMigrations,
	} {
		var last int64
		for _, migration := range migrations {
			if migration.Version <= last {
				return fmt.Errorf("pluginstorage: namespace %q %s migrations are not strictly increasing (%d after %d)",
					def.Name, label, migration.Version, last)
			}
			if migration.Version < 1 {
				return fmt.Errorf("pluginstorage: namespace %q %s migration version %d is not positive", def.Name, label, migration.Version)
			}
			if len(migration.Statements) == 0 {
				return fmt.Errorf("pluginstorage: namespace %q %s migration %d has no statements", def.Name, label, migration.Version)
			}
			last = migration.Version
		}
	}
	return nil
}

func validNamespaceName(value string) bool {
	if value == "" || len(value) > 63 {
		return false
	}
	for index, r := range value {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9', r == '_':
			if index == 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func validIdentifier(value string) bool {
	if value == "" || len(value) > 63 {
		return false
	}
	for index, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '_':
		case r >= '0' && r <= '9':
			if index == 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func postgresSchema(def Definition) string {
	if def.PostgresSchema != "" {
		return def.PostgresSchema
	}
	return "keel_" + string(def.Name)
}

func derivedApplicationID(name NamespaceName) int64 {
	hash := fnv.New32a()
	_, _ = hash.Write([]byte("keel.namespace|" + string(name)))
	// Keep the value non-zero and in the signed 31-bit range SQLite reports.
	return int64(hash.Sum32()&0x3FFFFFFF) | 0x40000000
}

func sortedNames[T any](m map[NamespaceName]T) []NamespaceName {
	names := make([]NamespaceName, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool { return names[i] < names[j] })
	return names
}

// handleBase holds the fields shared by the SQLite and PostgreSQL handles.
type handleBase struct {
	name      NamespaceName
	kind      Kind
	identity  string
	db        storage.DB
	caps      storage.Capabilities
	migrateFn func(context.Context) error
	closeFn   func() error

	closeOnce sync.Once
	closeErr  error

	hooksMu sync.Mutex
	hooks   []func()
	closed  bool
}

func (h *handleBase) Name() NamespaceName                { return h.name }
func (h *handleBase) Kind() Kind                         { return h.kind }
func (h *handleBase) Identity() string                   { return h.identity }
func (h *handleBase) DB() storage.DB                     { return h.db }
func (h *handleBase) Capabilities() storage.Capabilities { return h.caps }
func (h *handleBase) Migrate(ctx context.Context) error {
	if h.migrateFn == nil {
		return nil
	}
	return h.migrateFn(ctx)
}
func (h *handleBase) OnClose(fn func()) {
	if h == nil || fn == nil {
		return
	}
	h.hooksMu.Lock()
	if h.closed {
		h.hooksMu.Unlock()
		fn()
		return
	}
	h.hooks = append(h.hooks, fn)
	h.hooksMu.Unlock()
}

func (h *handleBase) Close() error {
	h.closeOnce.Do(func() {
		if h.closeFn != nil {
			h.closeErr = h.closeFn()
		}
		h.hooksMu.Lock()
		h.closed = true
		hooks := h.hooks
		h.hooks = nil
		h.hooksMu.Unlock()
		for _, hook := range hooks {
			hook()
		}
	})
	return h.closeErr
}
