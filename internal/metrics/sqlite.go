// SQLite engine metric set. The series count is fixed by construction: db_kind
// is a closed vocabulary and unknown values are dropped instead of creating a
// new series. No tenant id, session id or file path is ever a label value.

package metrics

// sqliteDBKinds is the closed db_kind vocabulary. It mirrors
// storage.SQLiteDBKind* but is duplicated here so the metrics package stays
// dependency-free.
var sqliteDBKinds = map[string]bool{
	"control": true,
	"tenant":  true,
	"board":   true,
	"plugin":  true,
}

var sqliteCheckpointResults = map[string]bool{
	"ok":      true,
	"busy":    true,
	"error":   true,
	"timeout": true,
}

// SQLiteSet is the SQLite engine metric set. It is safe for concurrent use.
type SQLiteSet struct {
	walBytes     *GaugeVec
	checkpoints  *CounterVec
	syncFailures *Counter
}

// NewSQLiteSet registers the SQLite engine metric families on reg.
func NewSQLiteSet(reg *Registry) *SQLiteSet {
	return &SQLiteSet{
		walBytes: reg.NewGaugeVec("sqlite_wal_bytes",
			"Last measured SQLite WAL size in bytes, by database kind.", "db_kind"),
		checkpoints: reg.NewCounterVec("sqlite_checkpoint_total",
			"SQLite checkpoint attempts by database kind and result (ok|busy|error|timeout).", "db_kind", "result"),
		syncFailures: reg.NewCounter("sqlite_sync_failures_total",
			"SQLite sync/I-O failures detected by this process."),
	}
}

// WALBytes records the last measured WAL size for dbKind. An unknown kind is
// dropped so a caller bug cannot create an unbounded series.
func (s *SQLiteSet) WALBytes(dbKind string, bytes int64) {
	if s == nil || !sqliteDBKinds[dbKind] {
		return
	}
	if bytes < 0 {
		bytes = 0
	}
	s.walBytes.With(dbKind).Set(float64(bytes))
}

// Checkpoint records one checkpoint attempt. An unknown kind or result is
// dropped.
func (s *SQLiteSet) Checkpoint(dbKind, result string) {
	if s == nil || !sqliteDBKinds[dbKind] || !sqliteCheckpointResults[result] {
		return
	}
	s.checkpoints.With(dbKind, result).Inc()
}

// SyncFailure records one detected sync/I-O failure.
func (s *SQLiteSet) SyncFailure() {
	if s == nil {
		return
	}
	s.syncFailures.Inc()
}
