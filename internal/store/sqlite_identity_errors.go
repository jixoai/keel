package store

import "github.com/jixoai/keel/internal/store/sqliteadapter"

// The SQLite build installs the constraint classifier used by
// identityWriteError. This file is the one place that binds the store's
// error taxonomy to the driver-specific adapter.
func init() {
	sqliteConstraintInvalid = sqliteadapter.ConstraintInvalid
}
