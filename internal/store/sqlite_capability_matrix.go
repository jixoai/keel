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
	SQLiteProbeClaimCommand        SQLiteSurfaceProbe = "claim-command-invocation"
	SQLiteProbeRecordSubagentLink  SQLiteSurfaceProbe = "record-subagent-link"
	SQLiteProbeGetSessionInfo      SQLiteSurfaceProbe = "get-session-info"
	SQLiteProbeResumeAttemptCount  SQLiteSurfaceProbe = "resume-attempt-count"
	SQLiteProbePruneCheckpoints    SQLiteSurfaceProbe = "prune-checkpoints"
	SQLiteProbeAddRefTx            SQLiteSurfaceProbe = "add-ref-tx"
	SQLiteProbeOperatorScoped      SQLiteSurfaceProbe = "operator-scoped"
	SQLiteProbeListenNotifications SQLiteSurfaceProbe = "listen-notifications"
	SQLiteProbeCapabilities        SQLiteSurfaceProbe = "capabilities"
	SQLiteProbeControlDB           SQLiteSurfaceProbe = "control-db"
	SQLiteProbePoolForTest         SQLiteSurfaceProbe = "pool-for-test"
	SQLiteProbePoolStats           SQLiteSurfaceProbe = "pool-stats"
)

// SQLiteCapabilityReviewDate is the date the decisions below were reviewed.
const SQLiteCapabilityReviewDate = "2026-12-03"

// SQLiteSurfaceDecision is one row of the decision table.
type SQLiteSurfaceDecision struct {
	Surface    string
	Status     SQLiteSurfaceStatus
	Reason     string
	ReviewDate string
	Probe      SQLiteSurfaceProbe
}

// SQLiteSurfaceDecisions is the authoritative SQLite capability table.
var SQLiteSurfaceDecisions = []SQLiteSurfaceDecision{
	{
		Surface: "transcript search/export",
		Status:  SQLiteSurfaceAccepted501,
		Reason: "the serve graph leaves SessionSearch/SessionExport nil on SQLite; " +
			"/v1/sessions/search and export answer 501 instead of sending PostgreSQL SQL to the control file",
		ReviewDate: SQLiteCapabilityReviewDate,
		Probe:      SQLiteProbeServeSeam,
	},
	{
		Surface:    "command invocation state machine",
		Status:     SQLiteSurfaceAccepted501,
		Reason:     "no tenant-file table or lease semantics are implemented; the store method fails closed before writing",
		ReviewDate: SQLiteCapabilityReviewDate,
		Probe:      SQLiteProbeClaimCommand,
	},
	{
		Surface:    "command execution",
		Status:     SQLiteSurfaceAccepted501,
		Reason:     "the serve graph leaves CommandInvocationStore nil on SQLite; /v1/capabilities reports commands.execute=false and the route answers 501 with code=not_wired",
		ReviewDate: SQLiteCapabilityReviewDate,
		Probe:      SQLiteProbeServeSeam,
	},
	{
		Surface:    "trigger catch-up cursor",
		Status:     SQLiteSurfaceAcceptedCapability,
		Reason:     "the serve graph leaves TriggerState nil on SQLite; scheduled fires still work but restart catch-up is unavailable. There is no request route to refuse: /v1/capabilities reports triggers.catchup=false and startup logs the reason",
		ReviewDate: SQLiteCapabilityReviewDate,
		Probe:      SQLiteProbeServeSeam,
	},
	{
		Surface:    "subagent-link projection",
		Status:     SQLiteSurfaceAccepted501,
		Reason:     "the projection SQL is PostgreSQL-only; no SQLite table exists in this slice",
		ReviewDate: SQLiteCapabilityReviewDate,
		Probe:      SQLiteProbeRecordSubagentLink,
	},
	{
		Surface:    "external-session projection",
		Status:     SQLiteSurfaceAccepted501,
		Reason:     "the external-session read joins PostgreSQL-only state; SQLite keeps the typed refusal",
		ReviewDate: SQLiteCapabilityReviewDate,
		Probe:      SQLiteProbeGetSessionInfo,
	},
	{
		Surface:    "supervisor event-JSON counters",
		Status:     SQLiteSurfaceAccepted501,
		Reason:     "the supervisor counters are computed from PostgreSQL event JSON; no SQLite implementation",
		ReviewDate: SQLiteCapabilityReviewDate,
		Probe:      SQLiteProbeResumeAttemptCount,
	},
	{
		Surface:    "checkpoint pruning",
		Status:     SQLiteSurfaceAccepted501,
		Reason:     "the PostgreSQL prune SQL has no tenant-file port; events remain the source of truth and are never deleted",
		ReviewDate: SQLiteCapabilityReviewDate,
		Probe:      SQLiteProbePruneCheckpoints,
	},
	{
		Surface:    "in-transaction blob references (AddRefTx)",
		Status:     SQLiteSurfaceAccepted501,
		Reason:     "AddRefTx depends on a PostgreSQL savepoint and FK/KEY SHARE race; the supported AddRef records its own tenant-file transaction",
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
		Reason:     "SQLite has no database-level pub/sub; the lite profile uses the in-process commit bus plus SSE resume",
		ReviewDate: SQLiteCapabilityReviewDate,
		Probe:      SQLiteProbeListenNotifications,
	},
	{
		Surface:    "cross-process leases",
		Status:     SQLiteSurfaceNotApplicable,
		Reason:     "the supported SQLite profile is one process; the in-process write coordinator plus SQLite's writer lock is the boundary",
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
		Reason:     "typed ErrUnsupported; SSE uses the in-process commit bus",
		ReviewDate: SQLiteCapabilityReviewDate,
		Probe:      SQLiteProbeListenNotifications,
	},
}
