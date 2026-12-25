package storage

// SQLite database-kind vocabulary for fixed-cardinality metrics. A label value
// must be one of these four constants; tenant ids, file paths and session ids
// are never label values.
const (
	SQLiteDBKindControl = "control"
	SQLiteDBKindTenant  = "tenant"
	SQLiteDBKindBoard   = "board"
	SQLiteDBKindPlugin  = "plugin"
)

// SQLiteObserver receives the fixed-cardinality engine facts the SQLite
// adapters produce. It is an observability seam, not durable state: a nil
// observer disables reporting without changing behavior. Implementations must
// treat an unknown dbKind as "drop", never as a new series.
type SQLiteObserver interface {
	// WALBytes records the last measured WAL size for one database kind.
	WALBytes(dbKind string, bytes int64)
	// Checkpoint records one checkpoint attempt result
	// (ok|busy|error|timeout).
	Checkpoint(dbKind, result string)
	// SyncFailure records one detected sync/I-O failure.
	SyncFailure()
}
