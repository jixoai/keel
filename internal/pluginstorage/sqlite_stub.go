//go:build !sqlite && !keel_board_sqlite

package pluginstorage

// The default PostgreSQL artifact does not link the pure-Go SQLite driver. A
// deployment that selects a SQLite namespace must build with `-tags sqlite`
// (the lite artifact) or `-tags keel_board_sqlite` (the board mount); the
// refusal names the missing build instead of pretending the file opened.

import (
	"context"
	"fmt"

	"github.com/jixoai/keel/internal/store/storage"
)

// NewSQLite fails closed: this binary does not contain the SQLite driver.
func NewSQLite(SQLiteConfig, []Definition) (*SQLiteProvider, error) {
	return nil, fmt.Errorf("%w: SQLite namespaces are not compiled into this binary (build with -tags sqlite)", storage.ErrUnsupported)
}

// Open is unreachable because NewSQLite refuses; it exists so the provider type
// satisfies the interface in every build.
func (p *SQLiteProvider) Open(context.Context, NamespaceName) (Namespace, error) {
	return nil, fmt.Errorf("%w: SQLite namespaces are not compiled into this binary", storage.ErrUnsupported)
}

// Close is a no-op for the unlinked build.
func (p *SQLiteProvider) Close() error { return nil }
