package store

import "github.com/jixoai/keel/internal/store/sqliteadapter"

// The SQLite build installs the constraint classifier used by
// identityWriteError. Keeping the hook in a tagged file is what lets the
// untagged PostgreSQL build stay free of the SQLite driver link.
func init() {
	sqliteConstraintInvalid = sqliteadapter.ConstraintInvalid
}
