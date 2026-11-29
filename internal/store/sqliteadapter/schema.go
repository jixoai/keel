package sqliteadapter

// The SQLite schema is adapter-owned and split into two independent files:
//
//   - the control database holds the tenant registry and the catalog that maps
//     a tenant to its database file (and future cell);
//   - each tenant database holds that tenant's sessions, events, checkpoints,
//     task cards, submissions and run-queue rows. All rows that must be atomic
//     with each other live in the same tenant file, so an
//     append/checkpoint/task/claim transaction never crosses files.
//
// The two schemas carry distinct PRAGMA application_id values, so opening one
// as the other is refused instead of silently mixing tenants into a control
// file. Migrations are ordered and appended, never edited in place.
//
// Conventions:
//   - UUIDs and JSON documents are TEXT (SQLite has no uuid/jsonb type).
//   - Every time column is INTEGER Unix microseconds. Names that end in _at are
//     timestamps; nothing stores time as TEXT or as a time.Time.
//   - Every tenant-owned table carries tenant_id first in its primary key and
//     in every index that serves a tenant-scoped read. SQLite has no RLS, so
//     the repository predicate is the isolation boundary.
//   - There are no PostgreSQL-only constructs: no arrays, no jsonb operators,
//     no make_interval, no advisory locks, no triggers.

type migration struct {
	version    int64
	statements []string
}

// Schema selects which file's schema an adapter opens.
type Schema int

const (
	// TenantSchema is one tenant/cell database. It is the zero value because
	// most direct adapter users (and tests) open a single tenant file.
	TenantSchema Schema = iota
	// ControlSchema is the tenant registry and tenant-database catalog.
	ControlSchema
)

type schemaSpec struct {
	name           string
	applicationID  int64
	version        int64
	migrations     []migration
	requiredTables []string
}

var controlSpec = schemaSpec{
	name:          "control",
	applicationID: 0x4B454C43, // "KELC"
	version:       1,
	migrations:    []migration{{version: 1, statements: controlSchemaV1}},
	requiredTables: []string{
		"schema_migrations",
		"tenants",
		"tenant_databases",
	},
}

var tenantSpec = schemaSpec{
	name:          "tenant",
	applicationID: 0x4B454C54, // "KELT"
	version:       2,
	migrations: []migration{
		{version: 1, statements: tenantSchemaV1},
		{version: 2, statements: tenantSchemaV2},
	},
	requiredTables: []string{
		"schema_migrations",
		"tenant_meta",
		"sessions",
		"events",
		"checkpoints",
		"checkpoint_requests",
		"submissions",
		"task_cards",
		"runs",
	},
}

func specFor(schema Schema) schemaSpec {
	if schema == ControlSchema {
		return controlSpec
	}
	return tenantSpec
}

// controlSchemaV1 is the tenant registry and the catalog used to route a
// tenant id to its file. Creating a tenant writes both rows in one control
// transaction; it never opens the tenant file.
var controlSchemaV1 = []string{
	`CREATE TABLE IF NOT EXISTS schema_migrations (
		version    INTEGER PRIMARY KEY NOT NULL,
		checksum   TEXT NOT NULL,
		applied_at INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER))
	)`,

	`CREATE TABLE IF NOT EXISTS tenants (
		tenant_id           TEXT PRIMARY KEY NOT NULL,
		name                TEXT NOT NULL,
		quota_streams       INTEGER NOT NULL DEFAULT 20,
		quota_bytes_per_sec INTEGER NOT NULL DEFAULT 0,
		quota_storage_bytes INTEGER NOT NULL DEFAULT 0,
		created_at          INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER))
	)`,

	// cell is the future routing dimension (one file per tenant/cell). This
	// slice always writes 'default'; the column and its index exist so a later
	// migration can move a tenant to another cell without redesigning the
	// catalog. database_file is a plain file name under the configured tenant
	// directory, never an absolute path chosen by a request.
	//
	// initialized flips to 1 after the tenant file has been opened and its
	// tenant_meta pinned. A missing file whose row says initialized means data
	// loss; the router refuses to create an empty replacement.
	`CREATE TABLE IF NOT EXISTS tenant_databases (
		tenant_id     TEXT PRIMARY KEY NOT NULL,
		cell          TEXT NOT NULL DEFAULT 'default',
		database_file TEXT NOT NULL,
		initialized   INTEGER NOT NULL DEFAULT 0,
		created_at    INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER))
	)`,

	`CREATE UNIQUE INDEX IF NOT EXISTS tenant_databases_file
		ON tenant_databases (database_file)`,

	`CREATE INDEX IF NOT EXISTS tenant_databases_cell
		ON tenant_databases (cell)`,
}

// tenantSchemaV1 is one tenant/cell file. tenant_meta pins the file's identity:
// the routing layer compares it with the catalog entry before using the file,
// so a renamed or mis-cataloged file is refused instead of mixing two tenants'
// ledgers.
var tenantSchemaV1 = []string{
	`CREATE TABLE IF NOT EXISTS schema_migrations (
		version    INTEGER PRIMARY KEY NOT NULL,
		checksum   TEXT NOT NULL,
		applied_at INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER))
	)`,

	`CREATE TABLE IF NOT EXISTS tenant_meta (
		id        INTEGER PRIMARY KEY CHECK (id = 1),
		tenant_id TEXT NOT NULL
	)`,

	`CREATE TABLE IF NOT EXISTS sessions (
		tenant_id             TEXT NOT NULL,
		session_id            TEXT NOT NULL,
		next_seq              INTEGER NOT NULL DEFAULT 1,
		state                 TEXT NOT NULL DEFAULT 'active',
		bot_id                TEXT,
		account_id            TEXT,
		created_by_account_id TEXT,
		team_bot_id           TEXT,
		archived_at           INTEGER,
		created_at            INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		updated_at            INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, session_id)
	)`,

	`CREATE INDEX IF NOT EXISTS sessions_by_tenant
		ON sessions (tenant_id, updated_at DESC)`,

	// events is the ledger truth. seq is allocated inside the same
	// BEGIN IMMEDIATE transaction that increments sessions.next_seq, so two
	// writers cannot interleave and a reader never sees a gap.
	`CREATE TABLE IF NOT EXISTS events (
		tenant_id  TEXT NOT NULL,
		session_id TEXT NOT NULL,
		seq        INTEGER NOT NULL,
		kind       TEXT NOT NULL,
		payload    TEXT NOT NULL,
		dedupe_key TEXT,
		created_at INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, session_id, seq)
	)`,

	`CREATE UNIQUE INDEX IF NOT EXISTS events_dedupe
		ON events (tenant_id, session_id, dedupe_key)
		WHERE dedupe_key IS NOT NULL`,

	`CREATE TABLE IF NOT EXISTS checkpoints (
		tenant_id      TEXT NOT NULL,
		session_id     TEXT NOT NULL,
		upto_seq       INTEGER NOT NULL,
		kept_from_seq  INTEGER,
		summary        TEXT NOT NULL,
		tokens_before  INTEGER NOT NULL DEFAULT 0,
		tokens_after   INTEGER NOT NULL DEFAULT 0,
		policy_version TEXT NOT NULL DEFAULT '',
		summary_hash   TEXT NOT NULL DEFAULT '',
		request_id     TEXT,
		created_at     INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, session_id, upto_seq)
	)`,

	`CREATE UNIQUE INDEX IF NOT EXISTS checkpoints_request_id
		ON checkpoints (tenant_id, session_id, request_id)
		WHERE request_id IS NOT NULL`,

	// checkpoint_requests is the manual-compaction idempotency ledger. It stays
	// independent of the prunable checkpoints projection.
	`CREATE TABLE IF NOT EXISTS checkpoint_requests (
		tenant_id      TEXT NOT NULL,
		session_id     TEXT NOT NULL,
		request_id     TEXT NOT NULL,
		upto_seq       INTEGER NOT NULL,
		kept_from_seq  INTEGER NOT NULL DEFAULT 0,
		summary        TEXT NOT NULL DEFAULT '',
		summary_hash   TEXT NOT NULL DEFAULT '',
		tokens_before  INTEGER NOT NULL DEFAULT 0,
		tokens_after   INTEGER NOT NULL DEFAULT 0,
		policy_version TEXT NOT NULL DEFAULT '',
		created_at     INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, session_id, request_id)
	)`,

	`CREATE TABLE IF NOT EXISTS submissions (
		tenant_id     TEXT NOT NULL,
		request_id    TEXT NOT NULL,
		session_id    TEXT NOT NULL,
		submission_id TEXT NOT NULL,
		status        TEXT NOT NULL DEFAULT 'pending',
		type          TEXT,
		entry_id      INTEGER,
		answer_id     INTEGER,
		reason        TEXT,
		detail        TEXT,
		seq           INTEGER,
		created_at    INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		updated_at    INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, session_id, request_id)
	)`,

	`CREATE INDEX IF NOT EXISTS submissions_by_session
		ON submissions (tenant_id, session_id, created_at)`,

	// task_cards is the current-state projection of the task ledger. A task id
	// is a tenant-wide handle, so it is unique per tenant rather than per
	// session (a parent card may live in another session).
	`CREATE TABLE IF NOT EXISTS task_cards (
		tenant_id      TEXT NOT NULL,
		session_id     TEXT NOT NULL,
		task_id        TEXT NOT NULL,
		parent_task_id TEXT,
		title          TEXT NOT NULL DEFAULT '',
		status         TEXT NOT NULL DEFAULT 'open',
		origin         TEXT NOT NULL DEFAULT 'session',
		origin_seq     INTEGER NOT NULL DEFAULT 0,
		created_seq    INTEGER NOT NULL DEFAULT 0,
		updated_seq    INTEGER NOT NULL DEFAULT 0,
		closed_seq     INTEGER NOT NULL DEFAULT 0,
		created_at     INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		updated_at     INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, session_id, task_id)
	)`,

	`CREATE UNIQUE INDEX IF NOT EXISTS task_cards_tenant_task
		ON task_cards (tenant_id, task_id)`,

	`CREATE INDEX IF NOT EXISTS task_cards_parent
		ON task_cards (tenant_id, parent_task_id)`,

	`CREATE INDEX IF NOT EXISTS task_cards_session
		ON task_cards (tenant_id, session_id, updated_at DESC)`,
}

// tenantSchemaV2 adds the tenant-local run queue and the session mark the
// native run path reads.
//
// runs is the queue's durable truth, mirroring PostgreSQL's runs row for the
// fields internal/store/runs.go, resume.go, ready.go and supervision.go use:
//
//   - status is queued|pending|running|done|failed; it is plain TEXT with no
//     CHECK, exactly like PostgreSQL, so an unexpected status is a typed
//     RequeueRun error rather than a constraint violation.
//   - lease_until/owner/owner_epoch are the lease marks. This slice's legacy
//     claim/renew writes lease_until only; owner/owner_epoch are present so the
//     kernel's fenced lease mirror has the same shape when it is ported.
//   - attempts is the durable attempt count. maxAttempts is deliberately NOT a
//     column: the PG API passes it per FinishRun call and never persists it, so
//     a column here would create a second, possibly stale, budget.
//   - cursor_seq is the read watermark; last_error keeps the failure text.
//   - pending_input is the durable "unread input" flag RequeueRun sets.
//   - queue_seq is the placement FIFO key. Placement admission/promotion is not
//     in this slice, so nothing assigns it yet; the nullable column and its
//     partial index exist so the queue there does not need a schema rewrite.
//
// The indexes cover the three readers the methods have: the claim candidate
// (status,updated_at), expired-lease takeover (status,lease_until), the pending
// depth count, the supervisor's (updated_at,tenant_id,session_id) keyset scan
// and the queued FIFO.
//
// sessions.state_owner is the external-session mark EnqueueRun refuses and a
// claim must never return. It defaults to 'keel' (the native owner), so every
// pre-existing row keeps native semantics after the ALTER.
var tenantSchemaV2 = []string{
	`ALTER TABLE sessions ADD COLUMN state_owner TEXT NOT NULL DEFAULT 'keel'`,

	`CREATE TABLE IF NOT EXISTS runs (
		tenant_id     TEXT NOT NULL,
		session_id    TEXT NOT NULL,
		status        TEXT NOT NULL DEFAULT 'pending',
		lease_until   INTEGER,
		owner         TEXT,
		owner_epoch   INTEGER NOT NULL DEFAULT 0,
		attempts      INTEGER NOT NULL DEFAULT 0,
		cursor_seq    INTEGER NOT NULL DEFAULT 0,
		pending_input INTEGER NOT NULL DEFAULT 0,
		last_error    TEXT,
		queue_seq     INTEGER,
		created_at    INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		updated_at    INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, session_id)
	)`,

	`CREATE INDEX IF NOT EXISTS runs_claim
		ON runs (tenant_id, status, updated_at)`,

	`CREATE INDEX IF NOT EXISTS runs_lease_reclaim
		ON runs (tenant_id, status, lease_until)`,

	`CREATE INDEX IF NOT EXISTS runs_pending_depth
		ON runs (tenant_id, status)
		WHERE status = 'pending'`,

	`CREATE INDEX IF NOT EXISTS runs_supervisor
		ON runs (tenant_id, updated_at, session_id)`,

	`CREATE INDEX IF NOT EXISTS runs_queued_fifo
		ON runs (tenant_id, queue_seq)
		WHERE status = 'queued'`,
}
