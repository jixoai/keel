package pluginstorage

// SQLite namespace provider configuration. The implementation that links the
// pure-Go SQLite driver lives in sqlite_open.go (build tags sqlite or
// keel_board_sqlite); a default build gets the typed refusal in sqlite_stub.go.

import (
	"sync"
	"time"
)

// SQLiteConfig names the files. Paths overrides a definition's SQLiteFile; a
// namespace without either fails Open. BaseDir is where default file names
// live. One file per namespace is the rule; SharedSQLiteFile is the documented
// board exception, where the board adapter already owns the file.
type SQLiteConfig struct {
	BaseDir string
	Paths   map[NamespaceName]string
	// BusyTimeout bounds a writer's wait for SQLite's writer lock. Zero uses 5s.
	BusyTimeout time.Duration
	// Synchronous is NORMAL, FULL or EXTRA. Zero uses NORMAL; OFF is refused
	// because it would make the Durable capability false.
	Synchronous string
	// MaxOpenConns bounds each namespace file's pool. Zero uses 4.
	MaxOpenConns int
}

// SQLiteProvider opens SQLite namespace files. It caches one handle per name.
type SQLiteProvider struct {
	cfg SQLiteConfig

	mu      sync.Mutex
	defs    map[NamespaceName]Definition
	handles map[NamespaceName]Namespace
	closed  bool
}

// Namespaces lists the configured names in stable order.
func (p *SQLiteProvider) Namespaces() []NamespaceName {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return sortedNames(p.defs)
}
