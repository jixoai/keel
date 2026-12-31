// Package storagemount derives a mount's namespace layout from its engine
// settings: which file (SQLite — the only compiled engine) each data domain
// uses.
//
// Layout is pure derivation, not I/O. It never opens, creates, stats or
// migrates a file or schema; a Manager does that later with the paths this
// package returns. Two properties matter to callers:
//
//   - No collisions. Two scopes in one mount must never resolve to the same
//     file, and NewLayout refuses that before anything is opened.
//   - No secrets in identity. Identity hashes the control path only, so the
//     hash is safe in logs, audit rows and UI. It is a diagnostic value; it is
//     not a credential and not an authentication token.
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
	"strings"

	"github.com/jixoai/keel/internal/storageengine"
)

// Errors. Each names the mount and the field or scope that caused it.
var (
	// ErrInvalidMount reports a spec an engine validator rejects. NewLayout
	// runs the engine's Validate first, so a layout can never be derived from an
	// invalid mount.
	ErrInvalidMount = errors.New("storagemount: invalid mount")
	// ErrCollision reports two scopes resolving to one file.
	ErrCollision = errors.New("storagemount: namespace collision")
	// ErrUnsafePath reports a SQLite path that would place the control database
	// in an in-memory or otherwise non-file location. The engine needs a file.
	ErrUnsafePath = errors.New("storagemount: unsafe database path")
	// ErrUnknownEngine reports a mount whose engine has no layout derivation.
	ErrUnknownEngine = errors.New("storagemount: unsupported engine")
	// ErrUnknownNamespace reports a scope a layout does not own (plugins in v1).
	ErrUnknownNamespace = errors.New("storagemount: unknown namespace")
)

// Layout is the resolved namespace map of one mount. SQLite is the only
// engine: a layout carries file paths and nothing else.
type Layout struct {
	// Mount and Engine copy the spec they were derived from.
	Mount  string
	Engine storageengine.Kind

	corePath       string
	tenantsPath    string
	boardPath      string
	superagentPath string
}

// NewLayout validates the mount and derives its namespace layout.
//
// SQLite, for a control path /data/keel.db:
//   - core /data/keel.db
//   - tenants /data/keel.db.tenants (or the explicit directory)
//   - board /data/keel.board.db
//   - superagent /data/keel.superagent.db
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
	if err := layout.deriveSQLite(spec); err != nil {
		return Layout{}, err
	}
	if err := layout.checkCollisions(); err != nil {
		return Layout{}, err
	}
	return layout, nil
}

// Core returns the core location: the SQLite control file. It is never empty
// for a valid layout.
func (l Layout) Core() string { return l.corePath }

// Tenants returns the SQLite tenant directory.
func (l Layout) Tenants() string { return l.tenantsPath }

// Board returns the board file.
func (l Layout) Board() string { return l.boardPath }

// Superagent returns the superagent file.
func (l Layout) Superagent() string { return l.superagentPath }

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
// compares cleaned paths. The tenant directory has no scope of its own, but a
// board or superagent file cannot be the tenant directory either: a file and a
// directory cannot share a path.
func (l *Layout) checkCollisions() error {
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

// isMemoryPath reports an in-memory SQLite location. The adapter refuses
// these because durability is a claimed capability.
func isMemoryPath(path string) bool {
	return path == ":memory:" || strings.HasPrefix(path, "file::memory:") ||
		strings.Contains(path, "mode=memory")
}

// Identity returns a stable, non-secret fingerprint of a mount's location. It
// is SHA-256 over the canonical engine-tagged string:
//
//	sqlite|<cleaned absolute control path>
//
// Identity is diagnostic, not authentication. It answers "is this the database
// I configured?" for an operator; it is not a credential and no access check
// may trust it. The deployment identity that guards a core database is a
// different value (an anchor file plus a random deployment id, implemented by
// the manager slice).
func Identity(spec storageengine.MountSpec) (string, error) {
	if _, err := NewLayout(spec); err != nil {
		return "", err
	}
	abs, err := filepath.Abs(filepath.Clean(strings.TrimSpace(spec.SQLite.Path)))
	if err != nil {
		return "", fmt.Errorf("storagemount: identity path: %w", err)
	}
	sum := sha256.Sum256([]byte("sqlite|" + filepath.Clean(abs)))
	return hex.EncodeToString(sum[:]), nil
}
