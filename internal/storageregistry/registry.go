// Package storageregistry owns the core-database registry that records which
// mount each data scope is bound to, plus the metadata and audit rows that
// make a binding change explainable.
//
// It sits on the dialect-neutral storage contract (storage.DB) and never adds a
// method to store.Store: the core store hands it ControlDB(), and every
// statement here is control-level. Two dialects are supported, PostgreSQL and
// SQLite; the only differences are column types (timestamptz vs INTEGER, jsonb
// vs TEXT), the serial column and the placeholder style.
//
// # Revision model
//
// Bindings carry ONE global revision, stored in storage_meta under
// KeyBindingsRevision. GetBindings returns every row plus that revision;
// PutBindings takes the revision the caller read and, in a single transaction,
// compares it before writing. On success the revision increments by one, every
// storage_bindings row is stamped with the new value and the global revision
// row is updated in the same transaction. So the invariant is: every row's
// revision equals the global revision, and a client compare-and-swaps the
// whole matrix with one expected_revision instead of one per scope.
//
// # Secrets
//
// A binding stores a mount NAME. DSN values never enter this package, so an
// audit row, a log line or an API response built from these types cannot leak
// one.
package storageregistry

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Dialect selects the SQL flavor. It mirrors store.Backend's vocabulary without
// importing store: store's tests import registry packages, so a production
// import here would make that test graph cyclic.
type Dialect string

const (
	// DialectPostgres is the pgadapter control database.
	DialectPostgres Dialect = "postgres"
	// DialectSQLite is the sqliteadapter control database.
	DialectSQLite Dialect = "sqlite"
)

// Meta keys.
const (
	// KeyCoreIdentity holds a non-secret canonical hash of the core location.
	KeyCoreIdentity = "core_identity"
	// KeyCoreMount holds the core mount name the database was initialized with.
	KeyCoreMount = "core_mount"
	// KeyBindingsRevision holds the global binding revision as a decimal string.
	KeyBindingsRevision = "bindings_revision"
	// KeyDeploymentID holds a random id generated on first init. It is the value
	// a library-external anchor compares so pointing core at a fresh database
	// is detected.
	KeyDeploymentID = "deployment_id"
	// KeyRegistrySchema holds the registry schema version as a decimal string.
	KeyRegistrySchema = "registry_schema"
)

// RegistrySchemaVersion is the schema version this package writes and accepts.
const RegistrySchemaVersion = 1

// Binding scopes. core is fixed to storage.core_mount; board and superagent may
// be rebound. plugins is not a binding scope in v1: plugin data follows the
// mount of the module that owns it.
const (
	ScopeCore       = "core"
	ScopeBoard      = "board"
	ScopeSuperagent = "superagent"
)

// DefaultScopes is the binding set a fresh registry initializes.
func DefaultScopes() []string { return []string{ScopeCore, ScopeBoard, ScopeSuperagent} }

// Table names, exported so a migration test or a doctor command can assert
// them without restating literals.
const (
	TableBindings = "storage_bindings"
	TableMeta     = "storage_meta"
	TableAudit    = "storage_audit"
)

// Audit action and result vocabulary.
const (
	// ActionPutBindings is one batch binding write.
	ActionPutBindings = "put_bindings"
	// ActionResetIdentity is one explicit core identity reset
	// (`keel storage reset-core`).
	ActionResetIdentity = "reset_identity"
	// ResultOK marks a committed write.
	ResultOK = "ok"
	// ResultDenied marks a refused write.
	ResultDenied = "denied"
)

// Errors. A conflict from a stale revision wraps storage.ErrConflict in spirit:
// callers branch on ErrRevisionConflict, which is stable across dialects.
var (
	// ErrInvalidDialect reports a dialect this package does not implement.
	ErrInvalidDialect = errors.New("storageregistry: invalid dialect")
	// ErrInvalidScope reports a scope outside the binding set.
	ErrInvalidScope = errors.New("storageregistry: invalid scope")
	// ErrInvalidMountName reports an empty mount name in a write.
	ErrInvalidMountName = errors.New("storageregistry: invalid mount name")
	// ErrCoreImmutable reports an attempt to rebind core. Core is fixed by
	// storage.core_mount and is never writable through this API.
	ErrCoreImmutable = errors.New("storageregistry: core binding is immutable")
	// ErrRevisionConflict reports a stale expected revision.
	ErrRevisionConflict = errors.New("storageregistry: binding revision conflict")
	// ErrRegistryEmpty reports a write against an unseeded registry.
	ErrRegistryEmpty = errors.New("storageregistry: registry is not initialized")
	// ErrSchemaVersion reports a foreign or newer registry schema version.
	ErrSchemaVersion = errors.New("storageregistry: unsupported registry schema")
	// ErrNoBindings reports PutBindings called with no updates.
	ErrNoBindings = errors.New("storageregistry: no binding updates")
	// ErrInvalidDetail reports audit detail that is not a JSON object.
	ErrInvalidDetail = errors.New("storageregistry: audit detail must be a JSON object")
	// ErrReadOnlyMeta reports a meta key owned by another writer.
	ErrReadOnlyMeta = errors.New("storageregistry: meta key is written by another operation")
)

// Binding is one scope bound to a mount. Revision is the global revision; every
// consistent registry row shares it.
type Binding struct {
	Scope     string    `json:"scope"`
	Mount     string    `json:"mount"`
	Revision  int64     `json:"revision"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// BindingSet is every binding plus the global revision a CAS write compares.
// Pass Revision back as expectedRevision.
type BindingSet struct {
	Revision int64     `json:"revision"`
	Bindings []Binding `json:"bindings"`
}

// AuditEntry is one append-only audit row. Detail is a JSON object: for a batch
// write it holds the new revision and the scope/mount pairs; for a refusal it
// holds the reason.
type AuditEntry struct {
	ID        int64
	Actor     string
	Action    string
	Scope     string
	Mount     string
	Result    string
	Detail    string
	CreatedAt time.Time
}

// ValidateScope reports whether scope is a binding scope in v1.
func ValidateScope(scope string) error {
	switch scope {
	case ScopeCore, ScopeBoard, ScopeSuperagent:
		return nil
	default:
		return fmt.Errorf("%w: %q (allowed: core, board, superagent)", ErrInvalidScope, scope)
	}
}

// IsWritableScope reports whether a caller may write this scope. core is
// readable but never writable.
func IsWritableScope(scope string) bool {
	return scope == ScopeBoard || scope == ScopeSuperagent
}

// isJSONObject reports whether value starts with "{" and ends with "}". It is a
// cheap shape check, not a full JSON parse: the registry builds its own JSON
// and only needs to refuse obviously non-JSON detail before it reaches a jsonb
// column.
func isJSONObject(value string) bool {
	trimmed := strings.TrimSpace(value)
	return len(trimmed) >= 2 && trimmed[0] == '{' && trimmed[len(trimmed)-1] == '}'
}

// sortStrings is a local insertion sort over the tiny scope list.
func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}
