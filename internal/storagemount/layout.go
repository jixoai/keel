// Package storagemount derives a mount's namespace layout from its engine
// settings: which file (SQLite) or schema (PostgreSQL) each data domain uses.
//
// Layout is pure derivation, not I/O. It never opens, creates, stats or
// migrates a file or schema; a Manager does that later with the paths this
// package returns. Two properties matter to callers:
//
//   - No collisions. Two scopes in one mount must never resolve to the same
//     file or schema, and NewLayout refuses that before anything is opened.
//   - No secrets in identity. Identity hashes the location, never a DSN value:
//     a PostgreSQL mount contributes its dsn_env variable name and schema, so
//     the hash is safe in logs, audit rows and UI. It is a diagnostic value; it
//     is not a credential and not an authentication token.
//
// Plugin data namespaces are not part of a binding in v1. They are opened by
// the owning module's pluginstorage provider under that module's mount, so this
// package derives only core, board and superagent locations.
package storagemount

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jixoai/keel/internal/storageengine"
)

// Errors. Each names the mount and the field or scope that caused it.
var (
	// ErrInvalidMount reports a spec an engine validator rejects. NewLayout
	// runs the engine's Validate first, so a layout can never be derived from an
	// invalid mount.
	ErrInvalidMount = errors.New("storagemount: invalid mount")
	// ErrCollision reports two scopes resolving to one file or schema.
	ErrCollision = errors.New("storagemount: namespace collision")
	// ErrUnsafeSchema reports a PostgreSQL schema that is not a plain identifier,
	// or a derived schema that is too long for PostgreSQL.
	ErrUnsafeSchema = errors.New("storagemount: unsafe schema name")
	// ErrUnsafePath reports a SQLite path that would place the control database
	// in an in-memory or otherwise non-file location. The engine needs a file.
	ErrUnsafePath = errors.New("storagemount: unsafe database path")
	// ErrUnknownEngine reports a mount whose engine has no layout derivation.
	ErrUnknownEngine = errors.New("storagemount: unsupported engine")
	// ErrUnknownNamespace reports a scope a layout does not own (plugins in v1).
	ErrUnknownNamespace = errors.New("storagemount: unknown namespace")
)

// Layout is the resolved namespace map of one mount. Exactly one side is
// populated, matching the mount's engine: a SQLite layout carries paths, a
// PostgreSQL layout carries schema names. Accessing the other side returns an
// empty string, so a caller that ignores the engine gets an obviously wrong
// value instead of an accidentally valid one.
type Layout struct {
	// Mount and Engine copy the spec they were derived from.
	Mount  string
	Engine storageengine.Kind

	corePath       string
	tenantsPath    string
	boardPath      string
	superagentPath string

	coreSchema       string
	boardSchema      string
	superagentSchema string
}

// NewLayout validates the mount and derives its namespace layout.
//
// SQLite, for a control path /data/keel.db:
//   - core /data/keel.db
//   - tenants /data/keel.db.tenants (or the explicit directory)
//   - board /data/keel.board.db
//   - superagent /data/keel.superagent.db
//
// PostgreSQL, for schema keel:
//   - core keel (public when the mount leaves schema empty)
//   - board keel_board
//   - superagent keel_superagent
//
// A namespaces override replaces the derived board/superagent location. Core is
// never overridable. Paths are cleaned, never resolved to an absolute path: the
// config loader resolves them against the declaring layer, so this package
// keeps the value the operator wrote (minus redundant separators).
func NewLayout(spec storageengine.MountSpec) (Layout, error) {
	engine, ok := storageengine.Builtins().Lookup(spec.Engine)
	if !ok {
		return Layout{}, fmt.Errorf("%w: mount %q declares engine %q", ErrUnknownEngine, spec.Name, spec.Engine)
	}
	if err := engine.Validate(spec); err != nil {
		return Layout{}, fmt.Errorf("%w: %w", ErrInvalidMount, err)
	}
	layout := Layout{Mount: spec.Name, Engine: spec.Engine}
	switch spec.Engine {
	case storageengine.KindSQLite:
		if err := layout.deriveSQLite(spec); err != nil {
			return Layout{}, err
		}
	default:
		if err := layout.derivePostgres(spec); err != nil {
			return Layout{}, err
		}
	}
	if err := layout.checkCollisions(); err != nil {
		return Layout{}, err
	}
	return layout, nil
}

// Core returns the core location: the SQLite control file or the PostgreSQL
// core schema. It is never empty for a valid layout.
func (l Layout) Core() string {
	if l.Engine == storageengine.KindSQLite {
		return l.corePath
	}
	return l.coreSchema
}

// Tenants returns the SQLite tenant directory. PostgreSQL has no tenant
// directory (tenants share the core schema and are isolated by RLS), so the
// result is empty for a postgres mount.
func (l Layout) Tenants() string {
	if l.Engine == storageengine.KindSQLite {
		return l.tenantsPath
	}
	return ""
}

// Board returns the board file or schema.
func (l Layout) Board() string {
	if l.Engine == storageengine.KindSQLite {
		return l.boardPath
	}
	return l.boardSchema
}

// Superagent returns the superagent file or schema.
func (l Layout) Superagent() string {
	if l.Engine == storageengine.KindSQLite {
		return l.superagentPath
	}
	return l.superagentSchema
}

// Namespace returns the location of one scope. It accepts core, board and
// superagent only; plugins is not a namespace a binding or a layout owns in
// v1.
func (l Layout) Namespace(scope string) (string, error) {
	switch scope {
	case storageengine.ScopeCore:
		return l.Core(), nil
	case storageengine.ScopeBoard:
		return l.Board(), nil
	case storageengine.ScopeSuperagent:
		return l.Superagent(), nil
	default:
		return "", fmt.Errorf("%w: mount %q has no namespace %q", ErrUnknownNamespace, l.Mount, scope)
	}
}

// deriveSQLite fills the five SQLite locations. The tenant directory is the
// one exception to the "board beside the control file" stem: it is a directory
// suffix on the control file name, because a tenant file name is derived from
// the tenant id later and must not collide with the control stem.
func (l *Layout) deriveSQLite(spec storageengine.MountSpec) error {
	settings := spec.SQLite
	control := filepath.Clean(strings.TrimSpace(settings.Path))
	if isMemoryPath(control) {
		return fmt.Errorf("%w: mount %q field \"path\" = %q is not a durable file",
			ErrUnsafePath, spec.Name, settings.Path)
	}
	base := filepath.Dir(control)
	stem := strings.TrimSuffix(filepath.Base(control), filepath.Ext(control))

	l.corePath = control
	l.tenantsPath = filepath.Clean(control + ".tenants")
	if tenants := strings.TrimSpace(settings.Tenants); tenants != "" {
		l.tenantsPath = filepath.Clean(tenants)
	}
	l.boardPath = filepath.Clean(overridePath(spec.Namespaces, storageengine.ScopeBoard,
		filepath.Join(base, stem+".board.db")))
	l.superagentPath = filepath.Clean(overridePath(spec.Namespaces, storageengine.ScopeSuperagent,
		filepath.Join(base, stem+".superagent.db")))
	return nil
}

// derivePostgres fills the three schema locations. An empty schema means
// public, the PostgreSQL default the core store already assumes. Derived and
// overridden schemas are checked against the identifier grammar here, because
// the engine validator only sees the core schema; a namespaces override must
// not be able to smuggle an injection through the layout.
func (l *Layout) derivePostgres(spec storageengine.MountSpec) error {
	core := strings.TrimSpace(spec.Postgres.Schema)
	if core == "" {
		core = "public"
	}
	derive := func(name string) (string, error) {
		value := core + "_" + name
		if len(value) > postgresMaxIdentifier {
			return "", fmt.Errorf("%w: mount %q derived schema %q exceeds %d bytes; set namespaces.%s explicitly",
				ErrUnsafeSchema, spec.Name, value, postgresMaxIdentifier, name)
		}
		return value, nil
	}
	board, err := derive(storageengine.ScopeBoard)
	if err != nil {
		return err
	}
	board = overridePath(spec.Namespaces, storageengine.ScopeBoard, board)
	superagent, err := derive(storageengine.ScopeSuperagent)
	if err != nil {
		return err
	}
	superagent = overridePath(spec.Namespaces, storageengine.ScopeSuperagent, superagent)
	for scope, schema := range map[string]string{
		storageengine.ScopeCore:       core,
		storageengine.ScopeBoard:      board,
		storageengine.ScopeSuperagent: superagent,
	} {
		if !schemaPattern.MatchString(schema) {
			return fmt.Errorf("%w: mount %q %s schema %q is not a plain identifier",
				ErrUnsafeSchema, spec.Name, scope, schema)
		}
		if len(schema) > postgresMaxIdentifier {
			return fmt.Errorf("%w: mount %q %s schema %q exceeds %d bytes",
				ErrUnsafeSchema, spec.Name, scope, schema, postgresMaxIdentifier)
		}
		if _, reserved := reservedSchemas[schema]; reserved {
			return fmt.Errorf("%w: mount %q %s schema %q is a reserved PostgreSQL schema",
				ErrUnsafeSchema, spec.Name, scope, schema)
		}
	}

	l.coreSchema = core
	l.boardSchema = board
	l.superagentSchema = superagent
	return nil
}

// overridePath returns the explicit namespaces value when one is set, and the
// derived value otherwise. Validation already refused empty and core values;
// the trim here keeps a stray whitespace edge out of a filesystem path.
func overridePath(namespaces map[string]string, scope, derived string) string {
	if value, ok := namespaces[scope]; ok {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return derived
}

// checkCollisions refuses two scopes resolving to the same location. SQLite
// compares cleaned paths; PostgreSQL compares lowercased schema names (an
// unquoted identifier folds to lowercase, so Keel_Team and keel_team are the
// same schema). The tenant directory has no scope of its own, but a board or
// superagent file cannot be the tenant directory either: a file and a
// directory cannot share a path.
func (l *Layout) checkCollisions() error {
	switch l.Engine {
	case storageengine.KindSQLite:
		if err := checkPair(l.Mount, storageengine.ScopeCore, l.corePath,
			storageengine.ScopeBoard, l.boardPath); err != nil {
			return err
		}
		if err := checkPair(l.Mount, storageengine.ScopeCore, l.corePath,
			storageengine.ScopeSuperagent, l.superagentPath); err != nil {
			return err
		}
		if err := checkPair(l.Mount, storageengine.ScopeBoard, l.boardPath,
			storageengine.ScopeSuperagent, l.superagentPath); err != nil {
			return err
		}
		// The tenant directory must stay distinct from every file.
		for _, scope := range []string{storageengine.ScopeCore, storageengine.ScopeBoard, storageengine.ScopeSuperagent} {
			location, _ := l.Namespace(scope)
			if l.tenantsPath == location {
				return fmt.Errorf("%w: mount %q tenants directory equals the %s path %q",
					ErrCollision, l.Mount, scope, location)
			}
		}
	default:
		core, board, superagent := foldSchema(l.coreSchema), foldSchema(l.boardSchema), foldSchema(l.superagentSchema)
		if err := checkPair(l.Mount, storageengine.ScopeCore, core,
			storageengine.ScopeBoard, board); err != nil {
			return err
		}
		if err := checkPair(l.Mount, storageengine.ScopeCore, core,
			storageengine.ScopeSuperagent, superagent); err != nil {
			return err
		}
		if err := checkPair(l.Mount, storageengine.ScopeBoard, board,
			storageengine.ScopeSuperagent, superagent); err != nil {
			return err
		}
	}
	return nil
}

// checkPair reports a collision between two scopes. The message names the
// mount, both scopes and the shared location, so an operator can find the
// override that caused it.
func checkPair(mount, first, firstLocation, second, secondLocation string) error {
	if first == second {
		return nil
	}
	if firstLocation == "" || secondLocation == "" {
		return nil
	}
	if firstLocation != secondLocation {
		return nil
	}
	return fmt.Errorf("%w: mount %q resolves %s and %s to the same location %q",
		ErrCollision, mount, first, second, firstLocation)
}

// foldSchema lowercases a schema for collision comparison. PostgreSQL folds
// unquoted identifiers, and Keel only ever writes unquoted ones.
func foldSchema(schema string) string { return strings.ToLower(schema) }

// postgresMaxIdentifier is PostgreSQL's NAMEDATALEN - 1 (or - 3 for a
// multibyte encoding): 63 bytes for an ASCII identifier.
const postgresMaxIdentifier = 63

// reservedSchemas are PostgreSQL's built-in schemas a mount namespace must not
// claim: keel's tables in one of them would share a catalog namespace.
//
// public is deliberately NOT here. An empty PostgreSQL schema means public — it
// is the documented default core schema (design D3) — so refusing public would
// break every default PostgreSQL mount. An operator who explicitly overrides
// board or superagent to public gets the in-mount collision check instead
// (core is already public), which is the same refusal with a truer message.
var reservedSchemas = map[string]struct{}{
	"pg_catalog": {}, "information_schema": {}, "pg_toast": {},
}

// schemaPattern is the PostgreSQL schema grammar restated here so the layout
// checks every derived and overridden schema, not only the core one the engine
// validator sees. It matches storageengine's rule.
var schemaPattern = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// isMemoryPath reports an in-memory SQLite location. The adapter refuses
// these because durability is a claimed capability.
func isMemoryPath(path string) bool {
	return path == ":memory:" || strings.HasPrefix(path, "file::memory:") ||
		strings.Contains(path, "mode=memory")
}

// Identity returns a stable, non-secret fingerprint of a mount's location. It
// is SHA-256 over a canonical, engine-tagged string:
//
//	sqlite|<cleaned absolute control path>
//	postgres|<dsn_env>|<core schema>
//
// The PostgreSQL input deliberately carries the environment variable name, not
// the DSN value: a config file, an audit row, a log line and the UI can hold
// this hash without leaking a password. Two deployments that read the same DSN
// variable with the same schema share an identity, which is intentional: they
// point at the same database.
//
// Identity is diagnostic, not authentication. It answers "is this the database
// I configured?" for an operator; it is not a credential and no access check
// may trust it. The deployment identity that guards a core database is a
// different value (a anchor file plus a random deployment id, implemented by
// the manager slice).
func Identity(spec storageengine.MountSpec) (string, error) {
	if _, err := NewLayout(spec); err != nil {
		return "", err
	}
	var canonical string
	switch spec.Engine {
	case storageengine.KindSQLite:
		abs, err := filepath.Abs(filepath.Clean(strings.TrimSpace(spec.SQLite.Path)))
		if err != nil {
			return "", fmt.Errorf("storagemount: identity path: %w", err)
		}
		canonical = "sqlite|" + filepath.Clean(abs)
	case storageengine.KindPostgres:
		core := strings.TrimSpace(spec.Postgres.Schema)
		if core == "" {
			core = "public"
		}
		canonical = "postgres|" + strings.TrimSpace(spec.Postgres.DSNEnv) + "|" + core
	default:
		return "", fmt.Errorf("%w: mount %q declares engine %q", ErrUnknownEngine, spec.Name, spec.Engine)
	}
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:]), nil
}
