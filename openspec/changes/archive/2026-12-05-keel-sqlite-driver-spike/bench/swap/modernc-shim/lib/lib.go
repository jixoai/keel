// Package lib re-exports the SQLite result codes the adapter references.
package lib

// Primary result codes.
const (
	SQLITE_BUSY       = 5
	SQLITE_LOCKED     = 6
	SQLITE_IOERR      = 10
	SQLITE_CONSTRAINT = 19
	SQLITE_NOTADB     = 26
)

// Extended constraint result codes used by the adapter's Classify.
const (
	SQLITE_CONSTRAINT_CHECK      = SQLITE_CONSTRAINT | 1<<8
	SQLITE_CONSTRAINT_FOREIGNKEY = SQLITE_CONSTRAINT | 3<<8
	SQLITE_CONSTRAINT_NOTNULL    = SQLITE_CONSTRAINT | 5<<8
	SQLITE_CONSTRAINT_PRIMARYKEY = SQLITE_CONSTRAINT | 6<<8
	SQLITE_CONSTRAINT_UNIQUE     = SQLITE_CONSTRAINT | 8<<8
)
