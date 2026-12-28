package store

// SQLite surface decisions. Every PostgreSQL-only surface is classified as
// implemented, accepted-501, accepted-capability or not-applicable, with a
// reason and a review date. The conformance test walks this table so a status
// cannot be changed without changing observable behavior. The same table is
// mirrored in docs/SQLITE.md.

// SQLiteSurfaceStatus is the decision vocabulary.
type SQLiteSurfaceStatus string

const (
	// SQLiteSurfaceImplemented means a real SQLite implementation exists.
	SQLiteSurfaceImplemented SQLiteSurfaceStatus = "implemented"
	// SQLiteSurfaceAccepted501 means the surface is intentionally refused with
	// a typed ErrUnsupported (HTTP 501) before any mutation.
	SQLiteSurfaceAccepted501 SQLiteSurfaceStatus = "accepted-501"
	// SQLiteSurfaceAcceptedCapability means there is no request route to
	// refuse: the backend reports a false capability bit and logs the reason at
	// startup. It MUST NOT be described as a 501 route or as implemented.
	SQLiteSurfaceAcceptedCapability SQLiteSurfaceStatus = "accepted-capability"
	// SQLiteSurfaceNotApplicable means the concept does not exist in the
	// SQLite profile.
	SQLiteSurfaceNotApplicable SQLiteSurfaceStatus = "not-applicable"
)

// SQLiteSurfaceProbe names the conformance assertion for one row. It is a test
// hook, not runtime behavior.
type SQLiteSurfaceProbe string

const (
	SQLiteProbeServeSeam           SQLiteSurfaceProbe = "serve-seam"
	SQLiteProbeTranscriptReads     SQLiteSurfaceProbe = "transcript-reads"
	SQLiteProbeClaimCommand        SQLiteSurfaceProbe = "claim-command-invocation"
	SQLiteProbeRecordSubagentLink  SQLiteSurfaceProbe = "record-subagent-link"
	SQLiteProbeGetSessionInfo      SQLiteSurfaceProbe = "get-session-info"
	SQLiteProbeResumeAttemptCount  SQLiteSurfaceProbe = "resume-attempt-count"
	SQLiteProbePruneCheckpoints    SQLiteSurfaceProbe = "prune-checkpoints"
	SQLiteProbeAddRefTx            SQLiteSurfaceProbe = "add-ref-tx"
	SQLiteProbeTriggerCursor       SQLiteSurfaceProbe = "trigger-cursor"
	SQLiteProbeOperatorScoped      SQLiteSurfaceProbe = "operator-scoped"
	SQLiteProbeListenNotifications SQLiteSurfaceProbe = "listen-notifications"
	SQLiteProbeCapabilities        SQLiteSurfaceProbe = "capabilities"
	SQLiteProbeControlDB           SQLiteSurfaceProbe = "control-db"
	SQLiteProbePoolForTest         SQLiteSurfaceProbe = "pool-for-test"
	SQLiteProbePoolStats           SQLiteSurfaceProbe = "pool-stats"
)

// SQLiteCapabilityReviewDate is the date the decisions below were reviewed.
const SQLiteCapabilityReviewDate = "2026-12-06"

// SQLiteSurfaceDecision is one row of the decision table.
type SQLiteSurfaceDecision struct {
	Surface    string
	Status     SQLiteSurfaceStatus
	Reason     string
	ReviewDate string
	Probe      SQLiteSurfaceProbe
}

// SQLiteSurfaceDecisions is the authoritative SQLite capability table. After
// the parity slice (change keel-storage-mounts tasks 4.2-4.5) the default
// desktop flow has no accepted-501 row: every PostgreSQL product surface named
// here is a tenant-file implementation. The remaining rows are the engine
// facts SQLite genuinely lacks (RLS bypass, database-level pub/sub,
// cross-process leases); session SSE wakeups use liustack cdc/queue Follow on
// the tenant file (cdc_watch.go), not a database-level LISTEN/NOTIFY feature.
var SQLiteSurfaceDecisions = []SQLiteSurfaceDecision{
	{
		Surface:    "transcript search/export",
		Status:     SQLiteSurfaceImplemented,
		Reason:     "the serve graph wires SessionSearch/SessionExport on both backends; the SQLite form is a bounded keyset page over the tenant file (session_query_sqlite.go), with the transcript partial index and an explicit LIMIT on every read",
		ReviewDate: SQLiteCapabilityReviewDate,
		Probe:      SQLiteProbeTranscriptReads,
	},
	{
		Surface:    "command invocation state machine",
		Status:     SQLiteSurfaceImplemented,
		Reason:     "tenant table command_invocations (tenant schema v17); the requestId claim is one BEGIN IMMEDIATE read-or-upsert with an expired-lease CAS, and the lease is a row deadline renewed by the live executor, not a cross-process primitive",
		ReviewDate: SQLiteCapabilityReviewDate,
		Probe:      SQLiteProbeClaimCommand,
	},
	{
		Surface:    "command execution",
		Status:     SQLiteSurfaceImplemented,
		Reason:     "the serve graph wires CommandInvocationStore on both backends; /v1/capabilities reports commands.execute=true and the route executes compact/skill/plugin commands through the same seams",
		ReviewDate: SQLiteCapabilityReviewDate,
		Probe:      SQLiteProbeServeSeam,
	},
	{
		Surface:    "trigger catch-up cursor",
		Status:     SQLiteSurfaceImplemented,
		Reason:     "tenant table trigger_state (tenant schema v10) with the monotonic upsert; the serve graph wires TriggerState so /v1/capabilities reports triggers.catchup=true and a restart replays the missed window",
		ReviewDate: SQLiteCapabilityReviewDate,
		Probe:      SQLiteProbeTriggerCursor,
	},
	{
		Surface:    "subagent-link projection",
		Status:     SQLiteSurfaceImplemented,
		Reason:     "the spawn-link columns live on the tenant sessions row (tenant schema v17) with the same idempotent write and re-point refusal as PostgreSQL",
		ReviewDate: SQLiteCapabilityReviewDate,
		Probe:      SQLiteProbeRecordSubagentLink,
	},
	{
		Surface:    "external-session projection",
		Status:     SQLiteSurfaceImplemented,
		Reason:     "the external marks are tenant sessions columns (tenant schema v17); GetSessionInfo reads that row and the projection/enqueue rules are the same closed vocabulary as PostgreSQL",
		ReviewDate: SQLiteCapabilityReviewDate,
		Probe:      SQLiteProbeGetSessionInfo,
	},
	{
		Surface:    "supervisor event-JSON counters",
		Status:     SQLiteSurfaceImplemented,
		Reason:     "the counters evaluate the same resume.attempt/supervision.escalated predicates through json_extract on the tenant event ledger; no second table is introduced",
		ReviewDate: SQLiteCapabilityReviewDate,
		Probe:      SQLiteProbeResumeAttemptCount,
	},
	{
		Surface:    "checkpoint pruning",
		Status:     SQLiteSurfaceImplemented,
		Reason:     "the tenant-file DELETE reproduces the PostgreSQL retention policy (count bound, TTL bound, newest anchor kept); events are never deleted",
		ReviewDate: SQLiteCapabilityReviewDate,
		Probe:      SQLiteProbePruneCheckpoints,
	},
	{
		Surface:    "in-transaction blob references (AddRefTx)",
		Status:     SQLiteSurfaceImplemented,
		Reason:     "AddRefTx runs in a SAVEPOINT on the caller's tenant transaction; a rejected reference rolls back to the savepoint and leaves the outer transaction healthy, exactly like the PostgreSQL form",
		ReviewDate: SQLiteCapabilityReviewDate,
		Probe:      SQLiteProbeAddRefTx,
	},
	{
		Surface:    "operator-scoped (RLS bypass) transactions",
		Status:     SQLiteSurfaceNotApplicable,
		Reason:     "SQLite has no RLS; the tenant file itself is the boundary, so there is no bypass escape hatch",
		ReviewDate: SQLiteCapabilityReviewDate,
		Probe:      SQLiteProbeOperatorScoped,
	},
	{
		Surface:    "LISTEN/NOTIFY",
		Status:     SQLiteSurfaceNotApplicable,
		Reason:     "SQLite has no database-level pub/sub; SQLite uses liustack cdc/queue Follow plus SSE resume",
		ReviewDate: SQLiteCapabilityReviewDate,
		Probe:      SQLiteProbeListenNotifications,
	},
	{
		Surface:    "cross-process leases",
		Status:     SQLiteSurfaceNotApplicable,
		Reason:     "the supported SQLite profile is one process; the in-process write coordinator plus SQLite's writer lock is the boundary (read-side cross-process wakes use cdc/queue Follow)",
		ReviewDate: SQLiteCapabilityReviewDate,
		Probe:      SQLiteProbeCapabilities,
	},
	{
		Surface:    "Store.ControlDB() (control-level handle)",
		Status:     SQLiteSurfaceImplemented,
		Reason:     "the control file is opened at boot and its Exec/Begin writes queue on the control FIFO",
		ReviewDate: SQLiteCapabilityReviewDate,
		Probe:      SQLiteProbeControlDB,
	},
	{
		Surface:    "Store.PoolForTest() (pgx pool, test-only)",
		Status:     SQLiteSurfaceImplemented,
		Reason:     "it is a PostgreSQL test escape hatch and returns nil for SQLite",
		ReviewDate: SQLiteCapabilityReviewDate,
		Probe:      SQLiteProbePoolForTest,
	},
	{
		Surface:    "Store.PoolStats()",
		Status:     SQLiteSurfaceImplemented,
		Reason:     "it returns nil for SQLite; SQLite pool counters are exposed by the adapter's Stats seam",
		ReviewDate: SQLiteCapabilityReviewDate,
		Probe:      SQLiteProbePoolStats,
	},
	{
		Surface:    "ListenNotifications()",
		Status:     SQLiteSurfaceAccepted501,
		Reason:     "typed ErrUnsupported; SSE uses liustack cdc/queue Follow",
		ReviewDate: SQLiteCapabilityReviewDate,
		Probe:      SQLiteProbeListenNotifications,
	},
}
