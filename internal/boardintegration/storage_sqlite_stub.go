//go:build !keel_board_sqlite

package boardintegration

// The default keel build is PostgreSQL-only. Selecting the SQLite board
// backend still fails explicitly and before any file is created; it never
// falls back to PostgreSQL, memory or an unopened store. Rebuilding with
// `-tags keel_board_sqlite` links the board module's SQLite adapter.

import (
	"context"
	"fmt"

	"github.com/jixoai/keel-board/storage"
)

const sqliteBuildTag = "keel_board_sqlite"

// sqliteDeclaredCapabilities reports that this build has no SQLite adapter to
// declare capabilities for.
func sqliteDeclaredCapabilities() (storage.Capabilities, bool) {
	return storage.Capabilities{}, false
}

// openSQLiteBoardStorage is unreachable through New because preflightStorage
// refuses first; it returns the same typed refusal if called directly.
func openSQLiteBoardStorage(context.Context, Options, storageSelection) (*boardStorage, error) {
	return nil, fmt.Errorf("boardintegration: sqlite board storage is not compiled into this build (build with -tags %s): %w", sqliteBuildTag, storage.ErrUnsupported)
}
