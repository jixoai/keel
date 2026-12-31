package sqliteadapter

// The SQLite schema is adapter-owned and split into two independent files:
//
//   - the control database holds the tenant registry and the catalog that maps
//     a tenant to its database file (and future cell);
//   - each tenant database holds that tenant's sessions, events, checkpoints,
//     task cards, submissions, run-queue rows, plugin platform state, file
//     manifest/snapshots, approval provenance and notifications. All rows that
//     must be atomic with each other live in the same tenant file, so an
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
//   - Every tenant-owned table filters tenant_id in its queries and carries it
//     first in each composite primary/unique key and tenant-scoped index.
//     `tenant_usage` is an append-only ledger with an autoincrement row id; its
//     queries still filter tenant_id. SQLite has no RLS, so database-enforced
//     triggers (tenant_guard.go) reject a row whose tenant_id differs from the
//     immutable main.tenant_meta identity, in addition to the repository
//     predicate.
//   - There are no PostgreSQL-only constructs: no arrays, no jsonb operators,
//     no make_interval, no advisory locks. The only triggers are the tenant
//     guard and tenant_meta immutability triggers, installed dynamically at
//     open, not by a versioned migration.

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

type requiredColumn struct {
	table  string
	column string
}

type schemaSpec struct {
	name            string
	applicationID   int64
	version         int64
	migrations      []migration
	requiredTables  []string
	requiredColumns []requiredColumn
	// tenantGuard makes Migrate verify/pin tenant_meta and install the
	// tenant-guard and identity-immutability triggers. Only tenant files are
	// guarded; the control catalog/registry is operator routing data and stays
	// outside the guard.
	tenantGuard bool
}

var controlSpec = schemaSpec{
	name:          "control",
	applicationID: 0x4B454C43, // "KELC"
	version:       5,
	migrations: []migration{
		{version: 1, statements: controlSchemaV1},
		{version: 2, statements: controlSchemaV2},
		{version: 3, statements: controlSchemaV3},
		{version: 4, statements: controlSchemaV4},
		{version: 5, statements: controlSchemaV5},
	},
	requiredTables: []string{
		"schema_migrations",
		"tenants",
		"tenant_databases",
		"runtime_instances",
		"handoffs",
		"plugins",
		"plugin_audit",
		"mcp_app_audit",
	},
}

var tenantSpec = schemaSpec{
	name:          "tenant",
	applicationID: 0x4B454C54, // "KELT"
	version:       36,
	tenantGuard:   true,
	migrations: []migration{
		{version: 1, statements: tenantSchemaV1},
		{version: 2, statements: tenantSchemaV2},
		{version: 3, statements: tenantSchemaV3},
		{version: 4, statements: tenantSchemaV4},
		{version: 5, statements: tenantSchemaV5},
		{version: 6, statements: tenantSchemaV6},
		{version: 7, statements: tenantSchemaV7},
		{version: 8, statements: tenantSchemaV8},
		{version: 9, statements: tenantSchemaV9},
		{version: 10, statements: tenantSchemaV10},
		{version: 11, statements: tenantSchemaV11},
		{version: 12, statements: tenantSchemaV12},
		{version: 13, statements: tenantSchemaV13},
		{version: 14, statements: tenantSchemaV14},
		{version: 15, statements: tenantSchemaV15},
		{version: 16, statements: tenantSchemaV16},
		{version: 17, statements: tenantSchemaV17},
		{version: 18, statements: tenantSchemaV18},
		{version: 19, statements: tenantSchemaV19},
		{version: 20, statements: tenantSchemaV20},
		{version: 21, statements: tenantSchemaV21},
		{version: 22, statements: tenantSchemaV22},
		{version: 23, statements: tenantSchemaV23},
		{version: 24, statements: tenantSchemaV24},
		{version: 25, statements: tenantSchemaV25},
		{version: 26, statements: tenantSchemaV26},
		{version: 27, statements: tenantSchemaV27},
		{version: 28, statements: tenantSchemaV28},
		{version: 29, statements: tenantSchemaV29},
		{version: 30, statements: tenantSchemaV30},
		{version: 31, statements: tenantSchemaV31},
		{version: 32, statements: tenantSchemaV32},
		{version: 33, statements: tenantSchemaV33},
		{version: 34, statements: tenantSchemaV34},
		{version: 35, statements: tenantSchemaV35},
		{version: 36, statements: tenantSchemaV36},
	},
	requiredTables: []string{
		"schema_migrations",
		"tenant_meta",
		"sessions",
		"events",
		"checkpoints",
		"checkpoint_requests",
		"assistant_drafts",
		"session_checkpoint_policies",
		"submissions",
		"task_cards",
		"runs",
		"run_attempts",
		"session_run_queue",
		"tenant_stop_epochs",
		"stop_batches",
		"run_cancels",
		"cu_action_ledger",
		"blobs",
		"blob_chunks",
		"blob_refs",
		"resource_blobs",
		"bash_jobs",
		"tenant_usage",
		// Provider token usage ledger (runtime SQLite port).
		"usage_ledger",
		"tasks",
		"task_events",
		"plugin_state",
		"plugin_config",
		"plugin_dependency",
		"plugin_action_tasks",
		"browser_port_journal",
		"board_channel_meta",
		"command_invocations",
		"compaction_tasks",
		"file_manifest",
		"session_snapshot",
		"approval_provenance",
		"notifications",
		// Notification delivery devices (change keel-notify-devices, #349).
		"notification_devices",
		"groups",
		"session_placement",
		"placement_sequence",
		"run_duration_samples",
		"trigger_state",
		"accounts",
		"roles",
		"profiles",
		"bots",
		"team_bots",
		"permission_groups",
		"permission_group_members",
		"permission_group_grants",
		"permission_grants",
		"permission_policies",
		"resource_relations",
		"auth_sessions",
		"auth_events",
		"bot_api_keys",
		"account_api_keys",
		"model_settings",
		"model_settings_history",
		"tenant_secrets",
		"mcp_oauth_credentials",
		"mcp_oauth_pending",
		"mcp_app_contexts",
		// Work IA (keel-work-ia T0).
		"projects",
		"project_members",
		"project_sessions",
		"session_pins",
		// Devices (keel-work-ia slice C, issue #195 Q1).
		"devices",
	},
	// Migrated-column contract (keel-durable-run-lifecycle). A backend missing
	// one of these columns must fail readiness instead of silently reading zero
	// rows or an old shape.
	requiredColumns: []requiredColumn{
		{"sessions", "active_task_id"},
		{"sessions", "head_run_id"},
		{"sessions", "last_run_id"},
		{"sessions", "next_run_queue_seq"},
		{"sessions", "lineage_root_run_id"},
		{"sessions", "spawn_parent_session_id"},
		{"sessions", "spawn_parent_run_id"},
		{"sessions", "spawn_root_run_id"},
		{"sessions", "spawn_state"},
		{"sessions", "access_mode"},
		{"usage_ledger", "web_search_requests"},
		{"task_cards", "idempotency_key"},
		{"runs", "run_id"},
		{"runs", "session_id"},
		{"runs", "task_id"},
		{"runs", "kind"},
		{"runs", "status"},
		{"runs", "queue_reason"},
		{"runs", "queue_block_reason"},
		{"runs", "root_run_id"},
		{"runs", "created_epoch"},
		{"runs", "start_seq"},
		{"runs", "read_watermark"},
		{"runs", "pending_input"},
		{"runs", "attempt_count"},
		{"runs", "parent_run_id"},
		{"runs", "cursor_seq"},
		{"runs", "group_id"},
		{"runs", "queue_seq"},
		{"runs", "memory_bytes"},
		{"runs", "last_error"},
		{"runs", "created_at"},
		{"runs", "updated_at"},
		{"run_attempts", "attempt_id"},
		{"run_attempts", "run_id"},
		{"run_attempts", "owner"},
		{"run_attempts", "lease_epoch"},
		{"run_attempts", "status"},
		{"run_attempts", "lease_until"},
		{"run_attempts", "loadout_id"},
		{"run_attempts", "loadout_revision"},
		{"run_attempts", "loadout_generation"},
		{"run_attempts", "outcome"},
		{"run_attempts", "started_at"},
		{"run_attempts", "ended_at"},
		{"session_run_queue", "session_id"},
		{"session_run_queue", "seq"},
		{"session_run_queue", "run_id"},
		{"session_run_queue", "status"},
		{"session_run_queue", "created_epoch"},
		{"session_run_queue", "enqueued_at"},
		{"session_run_queue", "promoted_at"},
		{"tenant_stop_epochs", "epoch"},
		{"stop_batches", "stop_id"},
		{"stop_batches", "request_id"},
		{"stop_batches", "scope_hash"},
		{"stop_batches", "scope_kind"},
		{"stop_batches", "scope_run_id"},
		{"stop_batches", "scope_session_id"},
		{"stop_batches", "epoch"},
		{"stop_batches", "reason"},
		{"stop_batches", "created_at"},
		{"run_cancels", "stop_id"},
		{"run_cancels", "run_id"},
		{"run_cancels", "attempt_id"},
		{"run_cancels", "epoch"},
		{"run_cancels", "status_before"},
		{"run_cancels", "status_after"},
		{"run_cancels", "reason"},
		{"run_cancels", "requested_at"},
		{"cu_action_ledger", "task_id"},
		{"cu_action_ledger", "logical_action_id"},
		{"cu_action_ledger", "idempotency_key"},
		{"cu_action_ledger", "state"},
		{"cu_action_ledger", "run_id"},
		{"cu_action_ledger", "attempt_id"},
		{"cu_action_ledger", "owner"},
		{"cu_action_ledger", "owner_epoch"},
		{"cu_action_ledger", "owner_lease_until"},
		{"cu_action_ledger", "command_fingerprint"},
		{"cu_action_ledger", "result_payload"},
		{"cu_action_ledger", "failure_payload"},
		{"cu_action_ledger", "resend_count"},
		{"cu_action_ledger", "created_at"},
		{"cu_action_ledger", "updated_at"},
		{"approval_provenance", "run_id"},
		{"approval_provenance", "attempt_id"},
		{"approval_provenance", "closed_reason"},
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

// controlSchemaV2 adds the durable handoff audit to the control file:
// runtime_instances (one row per runtime process) and handoffs (runtime-level
// drains and per-session adoptions). They mirror
// internal/handoff/schema/0001-runtime-handoff.sql with SQLite conventions:
// UUIDs are TEXT, every timestamp is INTEGER Unix microseconds, and the
// keys/indexes match PostgreSQL (runtime id / handoff id primary keys,
// runtime_instances_by_status, handoffs_by_session, handoffs_by_runtime).
//
// Both tables are control-level: a handoff row carries tenant_id but is not a
// tenant-file table, so writing one never opens a tenant file and no handoff
// transaction spans files. The registry deletes/upserts never touch tenant
// ledgers.
//
// The statements are deliberately CREATE TABLE without IF NOT EXISTS, like
// tenantSchemaV3/V4: an official version-1 control file cannot contain these
// names, so an ad-hoc table is refused by the migration instead of being
// silently adopted with the wrong columns.
var controlSchemaV2 = []string{
	`CREATE TABLE runtime_instances (
		runtime_id       TEXT PRIMARY KEY NOT NULL,
		loadout_id       TEXT NOT NULL DEFAULT '',
		loadout_revision INTEGER NOT NULL DEFAULT 0,
		status           TEXT NOT NULL DEFAULT 'starting',
		drain_mode       TEXT,
		drain_deadline   INTEGER,
		in_flight_runs   INTEGER NOT NULL DEFAULT 0,
		started_at       INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		ready_at         INTEGER,
		drain_started_at INTEGER,
		stopped_at       INTEGER,
		reason           TEXT
	)`,

	`CREATE INDEX runtime_instances_by_status
		ON runtime_instances (status, started_at DESC)`,

	`CREATE TABLE handoffs (
		handoff_id       TEXT PRIMARY KEY NOT NULL,
		tenant_id        TEXT,
		session_id       TEXT,
		mode             TEXT NOT NULL DEFAULT 'handoff',
		from_runtime     TEXT NOT NULL DEFAULT '',
		to_runtime       TEXT NOT NULL DEFAULT '',
		from_epoch       INTEGER NOT NULL DEFAULT 0,
		to_epoch         INTEGER NOT NULL DEFAULT 0,
		loadout_id       TEXT NOT NULL DEFAULT '',
		loadout_revision INTEGER NOT NULL DEFAULT 0,
		status           TEXT NOT NULL DEFAULT 'started',
		in_flight_runs   INTEGER NOT NULL DEFAULT 0,
		started_at       INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		finished_at      INTEGER,
		detail           TEXT NOT NULL DEFAULT ''
	)`,

	`CREATE INDEX handoffs_by_session
		ON handoffs (tenant_id, session_id, started_at DESC)
		WHERE session_id IS NOT NULL`,

	`CREATE INDEX handoffs_by_runtime
		ON handoffs (from_runtime, started_at DESC)`,
}

// controlSchemaV3 adds the tenant configuration document to the control file.
//
// PostgreSQL keeps tenants.config / config_revision in the control schema: the
// document is operator/topology data (board switches, telemetry, model
// selection policy), not a tenant ledger row. SQLite's catalog carries the same
// columns so a lite deployment's board gate and settings surfaces can read and
// write the same document without opening a tenant file. The ALTERs are
// append-only and defaulted; a version-1/2 control file keeps every row and
// reads as an empty document at revision 1.
var controlSchemaV3 = []string{
	`ALTER TABLE tenants ADD COLUMN config TEXT NOT NULL DEFAULT '{}'`,

	`ALTER TABLE tenants ADD COLUMN config_revision INTEGER NOT NULL DEFAULT 1`,
}

// controlSchemaV4 adds the tenant-scoped plugin inventory and lifecycle audit
// to the control file. PostgreSQL keeps both in the catalog schema; SQLite's
// control file is the equivalent catalog. The tables carry tenant_id on every
// row, but they are not tenant-file ledgers: a plugin lifecycle write never
// opens a tenant file, and the manager's boot read does not initialize one.
var controlSchemaV4 = []string{
	`CREATE TABLE plugins (
		tenant_id    TEXT NOT NULL,
		id           TEXT NOT NULL,
		version      TEXT NOT NULL,
		kind         TEXT NOT NULL,
		state        TEXT NOT NULL DEFAULT 'installed',
		bundled      INTEGER NOT NULL DEFAULT 0,
		source       TEXT NOT NULL DEFAULT '{}',
		manifest     TEXT NOT NULL DEFAULT '{}',
		content_hash TEXT NOT NULL DEFAULT '',
		path         TEXT NOT NULL DEFAULT '',
		diagnostics  TEXT NOT NULL DEFAULT '[]',
		installed_at INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		updated_at   INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		enabled_at   INTEGER,
		disabled_at  INTEGER,
		PRIMARY KEY (tenant_id, id)
	)`,

	`CREATE TABLE plugin_audit (
		audit_id  INTEGER PRIMARY KEY AUTOINCREMENT,
		ts        INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		tenant_id TEXT NOT NULL,
		actor     TEXT NOT NULL DEFAULT '',
		plugin_id TEXT NOT NULL,
		version   TEXT NOT NULL DEFAULT '',
		action    TEXT NOT NULL,
		result    TEXT NOT NULL,
		detail    TEXT NOT NULL DEFAULT '{}'
	)`,

	`CREATE INDEX plugin_audit_tenant ON plugin_audit (tenant_id, audit_id)`,

	`CREATE INDEX plugin_audit_plugin ON plugin_audit (plugin_id, audit_id)`,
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
//   - cursor_seq is the attempt's cursor; last_error keeps the failure text.
//     read_watermark (the kernel's proven read point) is appended by v8 and the
//     run-loadout pin columns by v9, so the store run API and the kernel lease
//     keep their PostgreSQL-shaped columns.
//   - pending_input is the durable "unread input" flag RequeueRun sets.
//   - queue_seq is the placement FIFO key. Tenant v10 adds the placement tables
//     and the grouped wake branch, so placement admission/promotion and the
//     kernel's terminal-grouped user.message wake assign it for queued rows.
//     The column stays nullable because a pending/running row has no queue key
//     and a legacy/ungrouped row may never have been queued; the partial index
//     keeps the queued scan ordered.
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

// tenantSchemaV3 adds the blob store, the byte-usage ledger, the durable task
// state machine and the task-event projection to the tenant file.
//
// Blobs mirror PostgreSQL's three tables and their admission rules:
//
//   - blobs: one metadata row per (tenant, blob) plus a unique (tenant, sha256)
//     dedupe key. storage_kind is 1=pg_chunked / 2=local_cas and lane_class is
//     1=small / 2=large, exactly the PostgreSQL vocabulary. sha256 is BLOB
//     because it is raw digest bytes, not text.
//   - blob_chunks: 64KiB chunk rows keyed by (tenant, blob, seq). No foreign key
//     to blobs: the sweeper deletes metadata before the bytes it describes.
//   - blob_refs: one row per (blob, session, event seq), so a replayed event
//     cannot increment ref_count twice. The composite foreign key to blobs is
//     the PostgreSQL ON DELETE CASCADE backstop; SQLite writer serialization
//     means the tolerated PostgreSQL KEY SHARE race cannot happen here.
//
// tenant_usage carries the two objective byte facts CompleteBlob records
// (storage_bytes for every blob, image_bytes for images). The dedupe index
// mirrors PostgreSQL's partial unique index, and the CHECK constraints mirror
// its kind/quantity constraints.
//
// tasks is the durable task state machine (internal/durable): status is plain
// TEXT like PostgreSQL (no CHECK), state is the legacy checkpoint envelope kept
// for shape parity, and every nullable field is nullable here too. task_events
// is the task.* ledger projection: (tenant, session, seq) is the identity and
// payload is a JSON document in TEXT.
//
// These statements are deliberately CREATE TABLE without IF NOT EXISTS: an
// official version-2 tenant file cannot contain these names, so an ad-hoc table
// with one of them is refused by the migration instead of being silently
// adopted with the wrong columns.
var tenantSchemaV3 = []string{
	`CREATE TABLE blobs (
		tenant_id        TEXT NOT NULL,
		blob_id          TEXT NOT NULL,
		sha256           BLOB NOT NULL,
		size             INTEGER NOT NULL,
		mime             TEXT NOT NULL,
		storage_kind     INTEGER NOT NULL,
		lane_class       INTEGER NOT NULL,
		ref_count        INTEGER NOT NULL DEFAULT 0,
		complete         INTEGER NOT NULL DEFAULT 0 CHECK (complete IN (0, 1)),
		expires_at       INTEGER,
		created_at       INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		thumb_status     TEXT NOT NULL DEFAULT 'none'
		                 CHECK (thumb_status IN ('none', 'pending', 'ready', 'failed')),
		thumb_blob_id    TEXT,
		thumb_updated_at INTEGER,
		PRIMARY KEY (tenant_id, blob_id),
		UNIQUE (tenant_id, sha256)
	)`,

	// The sweeper scans unreferenced expired rows; the thumbnail generator scans
	// pending rows in upload order. Both lead with tenant_id so one tenant's
	// scan never touches another tenant's index range.
	`CREATE INDEX blobs_expiry
		ON blobs (tenant_id, expires_at)
		WHERE ref_count = 0`,

	`CREATE INDEX blobs_thumb_pending
		ON blobs (tenant_id, created_at)
		WHERE thumb_status = 'pending'`,

	`CREATE TABLE blob_chunks (
		tenant_id TEXT NOT NULL,
		blob_id   TEXT NOT NULL,
		seq       INTEGER NOT NULL,
		bytes     BLOB NOT NULL,
		PRIMARY KEY (tenant_id, blob_id, seq)
	)`,

	`CREATE TABLE blob_refs (
		tenant_id  TEXT NOT NULL,
		blob_id    TEXT NOT NULL,
		session_id TEXT NOT NULL,
		event_seq  INTEGER NOT NULL,
		created_at INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, blob_id, session_id, event_seq),
		FOREIGN KEY (tenant_id, blob_id) REFERENCES blobs (tenant_id, blob_id) ON DELETE CASCADE
	)`,

	`CREATE TABLE tenant_usage (
		usage_id    INTEGER PRIMARY KEY AUTOINCREMENT,
		tenant_id   TEXT NOT NULL,
		kind        TEXT NOT NULL,
		quantity    INTEGER NOT NULL,
		source      TEXT NOT NULL DEFAULT '',
		session_id  TEXT,
		blob_id     TEXT,
		dedupe_key  TEXT,
		recorded_at INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		CHECK (kind IN ('image_bytes', 'storage_bytes')),
		CHECK (quantity >= 0)
	)`,

	`CREATE UNIQUE INDEX tenant_usage_dedupe
		ON tenant_usage (tenant_id, kind, dedupe_key)
		WHERE dedupe_key IS NOT NULL`,

	`CREATE INDEX tenant_usage_by_tenant_time
		ON tenant_usage (tenant_id, recorded_at DESC)`,

	`CREATE INDEX tenant_usage_by_kind
		ON tenant_usage (tenant_id, kind, recorded_at DESC)`,

	`CREATE TABLE tasks (
		tenant_id          TEXT NOT NULL,
		session_id         TEXT NOT NULL,
		task_id            TEXT NOT NULL,
		kind               TEXT NOT NULL,
		state              TEXT NOT NULL DEFAULT '{}',
		restarts           INTEGER NOT NULL DEFAULT 0,
		created_at         INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		updated_at         INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		version            INTEGER NOT NULL DEFAULT 1,
		input              TEXT NOT NULL DEFAULT '{}',
		checkpoint         TEXT,
		outcome            TEXT,
		status             TEXT NOT NULL DEFAULT 'pending',
		owner              TEXT,
		started_at         INTEGER,
		ended_at           INTEGER,
		abort_requested    INTEGER NOT NULL DEFAULT 0 CHECK (abort_requested IN (0, 1)),
		background         INTEGER NOT NULL DEFAULT 0 CHECK (background IN (0, 1)),
		abandon_on_restart INTEGER NOT NULL DEFAULT 0 CHECK (abandon_on_restart IN (0, 1)),
		PRIMARY KEY (tenant_id, session_id, task_id)
	)`,

	`CREATE INDEX tasks_live
		ON tasks (tenant_id, session_id, status)
		WHERE status IN ('pending', 'running', 'waiting', 'sleeping', 'completing')`,

	`CREATE TABLE task_events (
		tenant_id  TEXT NOT NULL,
		session_id TEXT NOT NULL,
		seq        INTEGER NOT NULL,
		task_id    TEXT NOT NULL,
		kind       TEXT NOT NULL,
		payload    TEXT NOT NULL DEFAULT '{}',
		created_at INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, session_id, seq)
	)`,

	`CREATE INDEX task_events_task
		ON task_events (tenant_id, task_id, seq)`,
}

// tenantSchemaV4 adds the plugin platform's tenant-scoped state surface:
// opaque state keys, one opaque JSON configuration document and the dependency
// status the host computed at the last assembly. The names and columns mirror
// PostgreSQL's plugin_state/plugin_config/plugin_dependency in
// internal/store/schema.sql.
//
//   - plugin_state: one row per (tenant, plugin, key); value is TEXT (the
//     contract calls it opaque).
//   - plugin_config: one JSON document per (tenant, plugin), stored as TEXT.
//   - plugin_dependency: the requirement list is JSON TEXT, state is the
//     assembly vocabulary, reason is the host diagnostic.
//
// The dependency-state index leads with tenant_id so a tenant's list never
// touches another tenant's index range. CREATE TABLE without IF NOT EXISTS is
// deliberate: an official version-3 tenant file cannot contain these names, so
// an ad-hoc table with one of them is refused instead of adopted with the wrong
// columns.
var tenantSchemaV4 = []string{
	`CREATE TABLE plugin_state (
		tenant_id  TEXT NOT NULL,
		plugin_id  TEXT NOT NULL,
		key        TEXT NOT NULL,
		value      TEXT NOT NULL DEFAULT '',
		updated_at INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, plugin_id, key)
	)`,

	`CREATE TABLE plugin_config (
		tenant_id  TEXT NOT NULL,
		plugin_id  TEXT NOT NULL,
		document   TEXT NOT NULL DEFAULT '{}',
		updated_at INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, plugin_id)
	)`,

	`CREATE TABLE plugin_dependency (
		tenant_id  TEXT NOT NULL,
		plugin_id  TEXT NOT NULL,
		requires   TEXT NOT NULL DEFAULT '[]',
		state      TEXT NOT NULL,
		reason     TEXT NOT NULL DEFAULT '',
		updated_at INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, plugin_id)
	)`,

	`CREATE INDEX plugin_dependency_state
		ON plugin_dependency (tenant_id, state)`,
}

// tenantSchemaV5 adds the file plugin's session path → content-hash manifest
// and the per-session tree snapshot, mirroring PostgreSQL's file_manifest and
// session_snapshot in internal/store/schema.sql.
//
//   - file_manifest: one row per (tenant, session, path). hash is the bare
//     sha256 hex digest in TEXT; mode and size are the same numbering as
//     PostgreSQL (a file mode such as 420 for 0644); updated_at is INTEGER Unix
//     microseconds.
//   - file_manifest_by_hash leads with tenant_id so the byte-sharing lookup
//     never scans another tenant's index range.
//   - session_snapshot: the tree hash captured at an event seq. Its key is
//     (tenant_id, session_id, seq), so the at-or-before read is an ordered
//     range scan inside one tenant file.
//
// CREATE TABLE without IF NOT EXISTS is deliberate, like v3/v4: an official
// version-4 tenant file cannot contain these names, so an ad-hoc table with one
// of them is refused instead of adopted with the wrong columns.
var tenantSchemaV5 = []string{
	`CREATE TABLE file_manifest (
		tenant_id    TEXT NOT NULL,
		session_id   TEXT NOT NULL,
		path         TEXT NOT NULL,
		hash         TEXT NOT NULL,
		mode         INTEGER NOT NULL DEFAULT 420,
		size         INTEGER NOT NULL DEFAULT 0,
		updated_seq  INTEGER NOT NULL,
		last_task_id TEXT,
		updated_at   INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, session_id, path)
	)`,

	`CREATE INDEX file_manifest_by_hash
		ON file_manifest (tenant_id, hash)`,

	`CREATE TABLE session_snapshot (
		tenant_id  TEXT NOT NULL,
		session_id TEXT NOT NULL,
		seq        INTEGER NOT NULL,
		tree_hash  TEXT NOT NULL,
		created_at INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, session_id, seq)
	)`,
}

// tenantSchemaV6 adds approval provenance and durable notifications, mirroring
// PostgreSQL's approval_provenance and notifications in internal/store/schema.sql.
//
//   - approval_provenance: the audit projection of who answered an approval
//     question. UUIDs are TEXT, the bounded request context is a JSON object in
//     TEXT (empty rows keep '{}'), validated/escape are INTEGER 0/1, and the
//     lifecycle instants are nullable INTEGER Unix microseconds. The status
//     CHECK is the same closed set as PostgreSQL's constraint.
//   - notifications: the durable row behind the notify tool. Consumers and the
//     optional push record are JSON in TEXT, every timestamp is INTEGER Unix
//     microseconds, and the status CHECK mirrors PostgreSQL.
//   - approval_provenance_by_session leads with tenant_id so a session list is
//     one ordered range scan inside the tenant file. notifications_by_session
//     does the same for the newest-first list. notifications_due covers the
//     per-tenant due selection (status, push_attempted_at, deadline).
//
// The global PostgreSQL reads (notification id alone for a capability URL, and
// the cross-tenant due sweep) cannot become a single-file query; the store
// scans the initialized tenant files one at a time in sqlite_notifications.go,
// and each per-file statement still filters tenant_id.
//
// CREATE TABLE without IF NOT EXISTS is deliberate, like v3/v4/v5: an official
// version-5 tenant file cannot contain these names, so an ad-hoc table with one
// of them is refused instead of adopted with the wrong columns.
var tenantSchemaV6 = []string{
	`CREATE TABLE approval_provenance (
		tenant_id    TEXT NOT NULL,
		session_id   TEXT NOT NULL,
		decision_id  TEXT NOT NULL,
		kind         TEXT NOT NULL,
		mode         TEXT NOT NULL,
		status       TEXT NOT NULL,
		option_id    TEXT NOT NULL DEFAULT '',
		answer_text  TEXT NOT NULL DEFAULT '',
		validated    INTEGER NOT NULL DEFAULT 0 CHECK (validated IN (0, 1)),
		"escape"     INTEGER NOT NULL DEFAULT 0 CHECK ("escape" IN (0, 1)),
		actor        TEXT NOT NULL DEFAULT '',
		channel      TEXT NOT NULL DEFAULT '',
		context      TEXT NOT NULL DEFAULT '{}',
		opened_at    INTEGER,
		delivered_at INTEGER,
		answered_at  INTEGER,
		updated_at   INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, session_id, decision_id),
		CONSTRAINT approval_provenance_status_check
			CHECK (status IN ('open', 'answered', 'timed_out', 'cancelled'))
	)`,

	`CREATE INDEX approval_provenance_by_session
		ON approval_provenance (tenant_id, session_id, updated_at DESC)`,

	`CREATE TABLE notifications (
		tenant_id         TEXT NOT NULL,
		notification_id   TEXT NOT NULL,
		session_id        TEXT NOT NULL,
		title             TEXT NOT NULL DEFAULT '',
		body              TEXT NOT NULL,
		status            TEXT NOT NULL DEFAULT 'created',
		created_at        INTEGER NOT NULL,
		deadline          INTEGER NOT NULL,
		consumers         TEXT NOT NULL DEFAULT '[]',
		push_attempted_at INTEGER,
		push              TEXT,
		updated_at        INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, notification_id),
		CONSTRAINT notifications_status_check
			CHECK (status IN ('created', 'delivered', 'consumed'))
	)`,

	`CREATE INDEX notifications_by_session
		ON notifications (tenant_id, session_id, created_at DESC)`,

	`CREATE INDEX notifications_due
		ON notifications (tenant_id, deadline)
		WHERE status <> 'consumed' AND push_attempted_at IS NULL`,
}

// tenantSchemaV7 adds the kernel core-session-log reads to the tenant file.
//
// The contract kernel's SessionTxn reads the session row once, under the
// transaction that serializes sequence allocation, and answers Lease,
// ExternalState and the next sequence from that row. PostgreSQL keeps these
// columns in internal/store/schema.sql (state_owner, external_status) and the
// kernel's additive schema/0001-0003 (owner, owner_epoch, lease_until); the
// SQLite tenant file carried only state_owner until now.
//
//   - external_status: the external-session lifecycle mark (” for a native
//     session). It is NOT NULL with an empty default so every existing row
//     reads as native without a data rewrite.
//   - owner / owner_epoch / lease_until: the fencing authority read by
//     SessionTxn.Lease. This slice adds the columns for an exact row read but
//     does not implement Claim/Renew/Finish/Release; those methods stay typed
//     ErrUnsupported, and a fresh row therefore reads as "no live lease".
//   - events_assistant_scan mirrors PostgreSQL kernel migration 0002: the
//     partial index makes FindToolCall's newest-match walk step only over
//     assistant messages. The json_each probe still filters the payload; the
//     index bounds the candidate window without a PostgreSQL jsonb GIN
//     equivalent (SQLite has no JSON index operator class).
//
// The ALTER statements append nullable/defaulted columns, so a v6 file keeps
// every row and every value. CREATE INDEX without IF NOT EXISTS follows the
// v3-v6 convention: an ad-hoc index with this name is refused, not adopted.
var tenantSchemaV7 = []string{
	`ALTER TABLE sessions ADD COLUMN external_status TEXT NOT NULL DEFAULT ''`,

	`ALTER TABLE sessions ADD COLUMN owner TEXT`,

	`ALTER TABLE sessions ADD COLUMN owner_epoch INTEGER NOT NULL DEFAULT 0`,

	`ALTER TABLE sessions ADD COLUMN lease_until INTEGER`,

	`CREATE INDEX events_assistant_scan
		ON events (tenant_id, session_id, seq DESC)
		WHERE kind = 'assistant.message'`,
}

// tenantSchemaV8 adds the kernel lease's proven read point to the tenant file.
//
// PostgreSQL keeps runs.cursor_seq (the attempt's cursor) and
// runs.read_watermark (the highest committed seq the attempt's transcript was
// built from) as separate monotonic columns; the claim delivers the watermark
// so the successor presents unread input last, and a finish proves a new one
// without folding it into the cursor. SQLite's tenant runs table carried only
// cursor_seq, so the earlier lease slice delivered the cursor as the read
// point. v8 appends the dedicated column with a zero default, so every existing
// row reads "no attempt has proven a read point" without a data rewrite.
//
// The ALTER is append-only: v7 is untouched and a v7 file keeps every row and
// value. No index is needed; the kernel reads the column by primary key and
// writes it in the settle transaction.
var tenantSchemaV8 = []string{
	`ALTER TABLE runs ADD COLUMN read_watermark INTEGER NOT NULL DEFAULT 0`,
}

// tenantSchemaV9 adds the kernel's run-loadout pin to the tenant file.
//
// PostgreSQL keeps the claimed run's service-loadout identity in
// runs.loadout_id / loadout_revision (kernel migrations 0003 and 0005) and the
// settle metadata in loadout_generation / loadout_owner_epoch. The kernel's
// PinRunLoadout writes the claim's pin, a claim clears the previous owner's
// pin, and FinishLease records the identity/generation/epoch the attempt
// finished under. SQLite's runs table carried none of these columns, so the
// earlier lease slice refused a non-empty FinishRequest.Loadout with
// storage.ErrUnsupported instead of dropping it.
//
// The four ALTERs are append-only and defaulted, so a v8 file keeps every row
// and value: an unpinned run reads “/0, exactly PostgreSQL's normalized
// empty snapshot. No index is needed; the kernel reads and writes the columns
// by run primary key.
var tenantSchemaV9 = []string{
	`ALTER TABLE runs ADD COLUMN loadout_id TEXT NOT NULL DEFAULT ''`,

	`ALTER TABLE runs ADD COLUMN loadout_revision INTEGER NOT NULL DEFAULT 0`,

	`ALTER TABLE runs ADD COLUMN loadout_generation INTEGER NOT NULL DEFAULT 0`,

	`ALTER TABLE runs ADD COLUMN loadout_owner_epoch INTEGER NOT NULL DEFAULT 0`,
}

// tenantSchemaV10 adds the placement model to the tenant file: groups,
// session_placement, the durable admission/promotion queue on runs, the ETA
// history and the scheduled-trigger catch-up cursor.
//
// It is the SQLite counterpart of the PostgreSQL placement DDL in
// internal/store/schema.sql, translated to the tenant-file conventions:
//
//   - UUIDs are TEXT, every instant is INTEGER Unix microseconds;
//   - every tenant-owned table keys on (tenant_id, ...) and every index leads
//     with tenant_id, because SQLite has no RLS and the file is the isolation
//     boundary;
//   - no PostgreSQL-only syntax: no advisory locks, ::interval, ctid or
//     nextval. The queue order is a per-tenant counter row in
//     placement_sequence; the ETA window order uses the sample_id
//     autoincrement as the PostgreSQL ctid tie-breaker.
//
// rows:
//
//   - groups mirrors PostgreSQL's groups row (per-tenant unique name; a
//     negative or unknown status is refused by CHECK).
//
//   - session_placement mirrors PostgreSQL: epoch is the monotonic fence,
//     lease_until bounds the named worker's authority and a composite FK
//     keeps the group in the same tenant.
//
//   - runs gains group_id (nullable: an ungrouped legacy wake row still counts
//     against the tenant quota, never a group slot) and memory_bytes (the
//     admission estimate the memory ceiling and pack strategy sum). The
//     composite FK (tenant_id, group_id) cannot be added by ALTER TABLE in
//     SQLite (a single-column ADD COLUMN reference cannot name a composite
//     parent key), so the placement store checks the group row itself, exactly
//     as it does before every admission.
//
//     Follow-up (not blocking this slice): a later append-only migration can
//     rebuild runs and add the composite FK. No code path deletes a group
//     today (groups are retired, never removed), and every claim/admission
//     re-validates the group row, so the missing FK cannot orphan a run in
//     practice. The rebuild is a size-of-runs operation and gets its own
//     migration/task rather than an implicit ALTER here.
//
//   - run_duration_samples is append-only with sample_id as the arrival order;
//     it retains only the newest per-group window (the store prunes it).
//     trigger_state is the durable last-scheduled cursor one row per
//     (tenant, trigger). Neither table has a soft-delete or TTL column: the
//     store decides retention.
//
// The migration is append-only: a v9 file keeps every row and value, and the
// new runs columns read as NULL/0 (no group, no estimate), which the placement
// store treats as an ungrouped legacy row.
var tenantSchemaV10 = []string{
	`CREATE TABLE groups (
		tenant_id           TEXT NOT NULL,
		group_id            TEXT NOT NULL,
		name                TEXT NOT NULL,
		max_concurrent_runs INTEGER NOT NULL DEFAULT 0,
		memory_limit_bytes  INTEGER NOT NULL DEFAULT 0,
		status              TEXT NOT NULL DEFAULT 'active',
		created_at          INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		updated_at          INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, group_id),
		CONSTRAINT groups_max_runs_check CHECK (max_concurrent_runs >= 0),
		CONSTRAINT groups_memory_check CHECK (memory_limit_bytes >= 0),
		CONSTRAINT groups_status_check CHECK (status IN ('active', 'draining', 'retired'))
	)`,

	`CREATE UNIQUE INDEX groups_name
		ON groups (tenant_id, name)`,

	`CREATE INDEX groups_by_status
		ON groups (tenant_id, status)`,

	`CREATE TABLE session_placement (
		tenant_id   TEXT NOT NULL,
		session_id  TEXT NOT NULL,
		group_id    TEXT NOT NULL,
		worker_id   TEXT NOT NULL DEFAULT '',
		epoch       INTEGER NOT NULL DEFAULT 1,
		lease_until INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		updated_at  INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, session_id),
		CONSTRAINT session_placement_epoch_check CHECK (epoch > 0),
		CONSTRAINT session_placement_group_fk FOREIGN KEY (tenant_id, group_id)
			REFERENCES groups (tenant_id, group_id)
	)`,

	`CREATE INDEX session_placement_group
		ON session_placement (tenant_id, group_id)`,

	`CREATE INDEX session_placement_lease
		ON session_placement (tenant_id, lease_until)`,

	// The single-column reference cannot name the composite parent key; the
	// placement store re-checks the group row before every write.
	`ALTER TABLE runs ADD COLUMN group_id TEXT`,

	`ALTER TABLE runs ADD COLUMN memory_bytes INTEGER NOT NULL DEFAULT 0`,

	`CREATE INDEX runs_active_group
		ON runs (tenant_id, group_id)
		WHERE group_id IS NOT NULL AND status IN ('pending', 'running')`,

	`CREATE INDEX runs_active_tenant
		ON runs (tenant_id)
		WHERE status IN ('pending', 'running')`,

	`CREATE INDEX runs_queued_group_fifo
		ON runs (tenant_id, group_id, queue_seq)
		WHERE status = 'queued'`,

	// Per-tenant FIFO allocation. A row's next_seq is incremented in the same
	// BEGIN IMMEDIATE transaction that writes the queued run, so arrival order
	// is durable and never reused (unlike MAX(queue_seq)+1 after promotion).
	`CREATE TABLE placement_sequence (
		tenant_id TEXT PRIMARY KEY NOT NULL,
		next_seq  INTEGER NOT NULL DEFAULT 0
	)`,

	`CREATE TABLE run_duration_samples (
		sample_id   INTEGER PRIMARY KEY AUTOINCREMENT,
		tenant_id   TEXT NOT NULL,
		group_id    TEXT NOT NULL,
		duration_ms INTEGER NOT NULL,
		observed_at INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		CONSTRAINT run_duration_samples_duration_check CHECK (duration_ms > 0),
		CONSTRAINT run_duration_samples_group_fk FOREIGN KEY (tenant_id, group_id)
			REFERENCES groups (tenant_id, group_id)
	)`,

	`CREATE INDEX run_duration_samples_group
		ON run_duration_samples (tenant_id, group_id, observed_at DESC)`,

	`CREATE INDEX run_duration_samples_tenant
		ON run_duration_samples (tenant_id, observed_at DESC)`,

	`CREATE TABLE trigger_state (
		tenant_id         TEXT NOT NULL,
		trigger_id        TEXT NOT NULL,
		last_scheduled_at INTEGER NOT NULL,
		last_fired_at     INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		last_status       TEXT NOT NULL DEFAULT '',
		updated_at        INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, trigger_id)
	)`,
}

// tenantSchemaV11 adds the identity, permission and credential tables
// (change keel-bot-identity-access; SQLite parity slice). It mirrors
// internal/store/schema.sql's accounts/roles/profiles/bots/team_bots/
// permission_*/resource_relations/auth_sessions/auth_events/bot_api_keys
// tables with SQLite conventions:
//
//   - ids and JSON documents are TEXT; byte digests (key_hash) are BLOB;
//   - every timestamp is INTEGER Unix microseconds;
//   - booleans are INTEGER 0/1 with the same closed CHECKs PostgreSQL uses;
//   - composite foreign keys repeat tenant_id, so a row can never reference
//     another tenant's identity even inside one file.
//
// The identity grammar is unchanged: account/role/profile/group/grant ids are
// UUID text; bot and team_bot ids are stable text handles; resource_relations
// keeps a text resource_id so one table names both uuid and text resources.
// auth_sessions.session_id and bot_api_keys.key_hash are globally unique in
// PostgreSQL because a cookie/key is presented before the tenant is known. A
// SQLite file per tenant cannot enforce that in one index; the backend checks
// the initialized tenant set on create and resolves the lookup by scanning it
// (the same explicit operator scan the run queue uses).
//
// CREATE TABLE without IF NOT EXISTS is deliberate, like v3-v6: an official
// version-10 tenant file cannot contain these names, so an ad-hoc table with one
// of them is refused instead of adopted with the wrong columns. The ALTERs on
// sessions only add partial indexes; the ownership columns already exist since
// v1.
var tenantSchemaV11 = []string{
	`CREATE TABLE accounts (
		tenant_id      TEXT NOT NULL,
		account_id     TEXT NOT NULL,
		username       TEXT NOT NULL,
		display_name   TEXT NOT NULL,
		kind           TEXT NOT NULL DEFAULT 'human'
		               CHECK (kind IN ('human', 'bot', 'service')),
		password_hash  TEXT,
		is_super_admin INTEGER NOT NULL DEFAULT 0 CHECK (is_super_admin IN (0, 1)),
		disabled_at    INTEGER,
		created_at     INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		updated_at     INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, account_id)
	)`,

	// Usernames are unique per tenant under case folding; the original spelling
	// is kept for display. SQLite's lower() folds ASCII only (PostgreSQL folds
	// Unicode); account usernames are the ASCII credential grammar the login
	// path accepts, so the two indexes agree on real input.
	`CREATE UNIQUE INDEX accounts_username
		ON accounts (tenant_id, lower(username))`,

	`CREATE TABLE roles (
		tenant_id   TEXT NOT NULL,
		role_id     TEXT NOT NULL,
		name        TEXT NOT NULL,
		instruction TEXT NOT NULL DEFAULT '',
		created_at  INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		updated_at  INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, role_id)
	)`,

	`CREATE INDEX roles_by_tenant
		ON roles (tenant_id, updated_at DESC)`,

	`CREATE TABLE profiles (
		tenant_id  TEXT NOT NULL,
		profile_id TEXT NOT NULL,
		account_id TEXT NOT NULL,
		role_id    TEXT NOT NULL,
		created_at INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		updated_at INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, profile_id),
		FOREIGN KEY (tenant_id, account_id) REFERENCES accounts (tenant_id, account_id),
		FOREIGN KEY (tenant_id, role_id) REFERENCES roles (tenant_id, role_id)
	)`,

	`CREATE INDEX profiles_by_account
		ON profiles (tenant_id, account_id)`,

	`CREATE INDEX profiles_by_role
		ON profiles (tenant_id, role_id)`,

	`CREATE TABLE bots (
		tenant_id     TEXT NOT NULL,
		bot_id        TEXT NOT NULL,
		name          TEXT NOT NULL,
		profile_id    TEXT NOT NULL,
		model_kind    TEXT NOT NULL,
		default_model TEXT NOT NULL,
		harness       TEXT NOT NULL DEFAULT '{}',
		archived      INTEGER NOT NULL DEFAULT 0 CHECK (archived IN (0, 1)),
		created_at    INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		updated_at    INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, bot_id),
		FOREIGN KEY (tenant_id, profile_id) REFERENCES profiles (tenant_id, profile_id)
	)`,

	`CREATE INDEX bots_by_tenant
		ON bots (tenant_id, updated_at DESC)`,

	`CREATE INDEX bots_by_profile
		ON bots (tenant_id, profile_id)`,

	`CREATE TABLE team_bots (
		tenant_id    TEXT NOT NULL,
		team_bot_id  TEXT NOT NULL,
		name         TEXT NOT NULL,
		mission      TEXT NOT NULL,
		roster       TEXT NOT NULL DEFAULT '[]',
		revision     INTEGER NOT NULL DEFAULT 0 CHECK (revision >= 0),
		content_hash TEXT NOT NULL DEFAULT '',
		archived     INTEGER NOT NULL DEFAULT 0 CHECK (archived IN (0, 1)),
		created_at   INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		updated_at   INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, team_bot_id)
	)`,

	`CREATE INDEX team_bots_by_tenant
		ON team_bots (tenant_id, updated_at DESC)`,

	`CREATE TABLE permission_groups (
		tenant_id  TEXT NOT NULL,
		group_id   TEXT NOT NULL,
		name       TEXT NOT NULL,
		builtin    INTEGER NOT NULL DEFAULT 0 CHECK (builtin IN (0, 1)),
		created_at INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		updated_at INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, group_id)
	)`,

	`CREATE UNIQUE INDEX permission_groups_name
		ON permission_groups (tenant_id, lower(name))`,

	`CREATE TABLE permission_group_members (
		tenant_id  TEXT NOT NULL,
		group_id   TEXT NOT NULL,
		account_id TEXT NOT NULL,
		added_by   TEXT NOT NULL,
		created_at INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, group_id, account_id),
		FOREIGN KEY (tenant_id, group_id)
			REFERENCES permission_groups (tenant_id, group_id) ON DELETE CASCADE,
		FOREIGN KEY (tenant_id, account_id)
			REFERENCES accounts (tenant_id, account_id) ON DELETE CASCADE
	)`,

	`CREATE INDEX permission_group_members_by_account
		ON permission_group_members (tenant_id, account_id)`,

	`CREATE TABLE permission_group_grants (
		tenant_id      TEXT NOT NULL,
		group_id       TEXT NOT NULL,
		permission_key TEXT NOT NULL,
		scope          TEXT NOT NULL CHECK (scope IN ('own', 'team', 'tenant', 'all')),
		PRIMARY KEY (tenant_id, group_id, permission_key, scope),
		FOREIGN KEY (tenant_id, group_id)
			REFERENCES permission_groups (tenant_id, group_id) ON DELETE CASCADE
	)`,

	`CREATE TABLE permission_grants (
		tenant_id      TEXT NOT NULL,
		grant_id       TEXT NOT NULL,
		subject_type   TEXT NOT NULL CHECK (subject_type = 'account'),
		subject_id     TEXT NOT NULL,
		permission_key TEXT NOT NULL,
		scope          TEXT NOT NULL CHECK (scope IN ('own', 'team', 'tenant', 'all')),
		granted_by     TEXT NOT NULL,
		created_at     INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, grant_id)
	)`,

	`CREATE UNIQUE INDEX permission_grants_unique
		ON permission_grants (tenant_id, subject_type, subject_id, permission_key, scope)`,

	`CREATE INDEX permission_grants_by_subject
		ON permission_grants (tenant_id, subject_type, subject_id)`,

	`CREATE TABLE resource_relations (
		tenant_id     TEXT NOT NULL,
		resource_type TEXT NOT NULL,
		resource_id   TEXT NOT NULL,
		relation      TEXT NOT NULL
		             CHECK (relation IN ('owner', 'team_member', 'viewer', 'editor')),
		subject_type  TEXT NOT NULL
		             CHECK (subject_type IN ('account', 'group', 'team_bot')),
		subject_id    TEXT NOT NULL,
		created_by    TEXT NOT NULL,
		created_at    INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, resource_type, resource_id, relation, subject_type, subject_id)
	)`,

	`CREATE INDEX resource_relations_by_subject
		ON resource_relations (tenant_id, subject_type, subject_id)`,

	`CREATE TABLE auth_sessions (
		tenant_id       TEXT NOT NULL,
		session_id      TEXT NOT NULL,
		account_id      TEXT NOT NULL,
		issued_at       INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		expires_at      INTEGER NOT NULL,
		revoked_at      INTEGER,
		user_agent_hash BLOB,
		ip_hash         BLOB,
		PRIMARY KEY (tenant_id, session_id),
		FOREIGN KEY (tenant_id, account_id)
			REFERENCES accounts (tenant_id, account_id) ON DELETE CASCADE
	)`,

	`CREATE UNIQUE INDEX auth_sessions_id
		ON auth_sessions (session_id)`,

	`CREATE INDEX auth_sessions_by_account
		ON auth_sessions (tenant_id, account_id, expires_at DESC)`,

	// Append-only auth audit. account_id is nullable because a failed login may
	// name no existing account; actor_account_id is the operator. No FK: an
	// audit row must outlive a disabled/renamed account. PostgreSQL's primary
	// key is (tenant_id, event_id) over one deployment-wide bigserial;
	// SQLite's tenant file supplies the tenant dimension, so event_id alone is
	// the primary key and remains the deployment-wide AUTOINCREMENT sequence
	// (the bigserial equivalent). The tenant_id-first indexes below are the
	// tenant-scoped reads.
	`CREATE TABLE auth_events (
		tenant_id        TEXT NOT NULL,
		event_id         INTEGER PRIMARY KEY AUTOINCREMENT,
		account_id       TEXT,
		actor_account_id TEXT,
		kind             TEXT NOT NULL,
		result           TEXT NOT NULL DEFAULT 'ok',
		detail           TEXT NOT NULL DEFAULT '{}',
		created_at       INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER))
	)`,

	`CREATE INDEX auth_events_by_account
		ON auth_events (tenant_id, account_id, event_id)`,

	`CREATE INDEX auth_events_by_actor
		ON auth_events (tenant_id, actor_account_id, created_at DESC, event_id DESC)`,

	`CREATE INDEX auth_events_by_created
		ON auth_events (tenant_id, created_at DESC)`,

	`CREATE INDEX auth_events_by_created_event
		ON auth_events (tenant_id, created_at DESC, event_id DESC)`,

	`CREATE TABLE bot_api_keys (
		tenant_id    TEXT NOT NULL,
		key_id       TEXT NOT NULL,
		key_hash     BLOB NOT NULL CHECK (length(key_hash) = 32),
		key_prefix   TEXT NOT NULL,
		account_id   TEXT NOT NULL,
		bot_id       TEXT NOT NULL,
		label        TEXT NOT NULL DEFAULT '',
		created_at   INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		updated_at   INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		revoked_at   INTEGER,
		last_used_at INTEGER,
		PRIMARY KEY (tenant_id, key_id),
		FOREIGN KEY (tenant_id, account_id)
			REFERENCES accounts (tenant_id, account_id) ON DELETE CASCADE,
		FOREIGN KEY (tenant_id, bot_id)
			REFERENCES bots (tenant_id, bot_id) ON DELETE CASCADE
	)`,

	`CREATE UNIQUE INDEX bot_api_keys_hash
		ON bot_api_keys (key_hash)`,

	`CREATE INDEX bot_api_keys_by_bot
		ON bot_api_keys (tenant_id, bot_id, created_at DESC)`,

	// Session ownership projections. The columns exist since v1; these partial
	// indexes mirror PostgreSQL's sessions_by_bot/account/created_by/team_bot
	// so the owner list joins do not scan the tenant file.
	`CREATE INDEX sessions_by_bot
		ON sessions (tenant_id, bot_id) WHERE bot_id IS NOT NULL`,

	`CREATE INDEX sessions_by_account
		ON sessions (tenant_id, account_id) WHERE account_id IS NOT NULL`,

	`CREATE INDEX sessions_by_created_by
		ON sessions (tenant_id, created_by_account_id) WHERE created_by_account_id IS NOT NULL`,

	`CREATE INDEX sessions_by_team_bot
		ON sessions (tenant_id, team_bot_id) WHERE team_bot_id IS NOT NULL`,
}

// tenantSchemaV12 adds the durable bash-job facts (keel.shell's timeout-to-
// background jobs) to the tenant file. PostgreSQL keeps bash_jobs in the
// control schema; a SQLite deployment has no shared control table for tenant
// rows, so the job rows live beside the session they belong to. The columns
// mirror internal/store/jobs.go: UUIDs are TEXT, timestamps are INTEGER Unix
// microseconds, byte counts are INTEGER and the nullable exit/blob columns keep
// NULL for "not finished yet".
//
// This is an append-only table creation; v1-v11 are untouched. The
// database-enforced tenant guard is installed by the adapter beside the schema
// (tenantGuard, design §4), so no later migration number is reserved for it.
var tenantSchemaV12 = []string{
	`CREATE TABLE bash_jobs (
		tenant_id        TEXT NOT NULL,
		job_id           TEXT NOT NULL,
		session_id       TEXT,
		group_key        TEXT NOT NULL DEFAULT '',
		command          TEXT NOT NULL,
		cwd              TEXT NOT NULL DEFAULT '',
		status           TEXT NOT NULL
		                 CHECK (status IN ('running', 'exited', 'interrupted', 'canceled', 'failed')),
		exit_code        INTEGER,
		stdout_blob_id   TEXT,
		stderr_blob_id   TEXT,
		stdout_bytes     INTEGER NOT NULL DEFAULT 0,
		stderr_bytes     INTEGER NOT NULL DEFAULT 0,
		stdout_head      TEXT NOT NULL DEFAULT '',
		stdout_tail      TEXT NOT NULL DEFAULT '',
		stderr_head      TEXT NOT NULL DEFAULT '',
		stderr_tail      TEXT NOT NULL DEFAULT '',
		output_truncated INTEGER NOT NULL DEFAULT 0 CHECK (output_truncated IN (0, 1)),
		reason           TEXT NOT NULL DEFAULT '',
		created_at       INTEGER NOT NULL,
		started_at       INTEGER NOT NULL,
		finished_at      INTEGER,
		PRIMARY KEY (tenant_id, job_id)
	)`,

	`CREATE INDEX bash_jobs_running
		ON bash_jobs (tenant_id, status, created_at)`,

	`CREATE INDEX bash_jobs_by_session
		ON bash_jobs (tenant_id, session_id, status)`,
}

// tenantSchemaV13 adds the remaining tenant-local product tables that were
// PostgreSQL-only in earlier slices: the stored models-document override and
// its append-only history, encrypted tenant secrets, MCP OAuth credentials and
// pending browser steps, and MCP app model contexts. They are tenant-local by
// construction — each row belongs to the tenant whose file it lives in — so
// they follow the tenant-file conventions: TEXT UUIDs/JSON, BLOB ciphertext,
// INTEGER Unix-microsecond times, tenant_id first in every key/index, and the
// database-enforced tenant guard from tenant_guard.go.
//
// The DDL mirrors internal/store/schema.sql one-for-one. The partial unique
// index keeps at most one active pending sign-in per server, exactly like the
// PostgreSQL index; the global state lookup becomes a bounded scan over the
// catalog's initialized tenant files (a state is a capability, so no caller
// knows the tenant), never a cross-file transaction.
//
// This is an append-only migration: v1-v12 are untouched.
var tenantSchemaV13 = []string{
	`CREATE TABLE model_settings (
		tenant_id  TEXT NOT NULL PRIMARY KEY,
		revision   INTEGER NOT NULL,
		document   TEXT NOT NULL,
		updated_at INTEGER NOT NULL
	)`,

	`CREATE TABLE model_settings_history (
		tenant_id  TEXT NOT NULL,
		revision   INTEGER NOT NULL,
		document   TEXT,
		source     TEXT NOT NULL,
		created_at INTEGER NOT NULL,
		PRIMARY KEY (tenant_id, revision)
	)`,

	`CREATE TABLE tenant_secrets (
		tenant_id  TEXT NOT NULL,
		name       TEXT NOT NULL,
		ciphertext BLOB NOT NULL,
		preview    TEXT,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL,
		PRIMARY KEY (tenant_id, name)
	)`,

	`CREATE TABLE mcp_oauth_credentials (
		tenant_id  TEXT NOT NULL,
		server     TEXT NOT NULL,
		payload    BLOB NOT NULL,
		scopes     TEXT,
		expires_at INTEGER,
		version    INTEGER NOT NULL DEFAULT 1,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL,
		PRIMARY KEY (tenant_id, server)
	)`,

	`CREATE TABLE mcp_oauth_pending (
		tenant_id         TEXT NOT NULL,
		server            TEXT NOT NULL,
		state             TEXT NOT NULL,
		code_verifier     TEXT NOT NULL,
		redirect_uri      TEXT NOT NULL,
		authorization_url TEXT NOT NULL,
		scopes            TEXT,
		expires_at        INTEGER NOT NULL,
		consumed_at       INTEGER,
		created_at        INTEGER NOT NULL,
		PRIMARY KEY (tenant_id, server, state)
	)`,

	// A state is the unguessable capability the browser callback carries; it is
	// unique within a tenant file (the file holds one tenant, so this is the
	// deployment-wide unique index PostgreSQL keeps).
	`CREATE UNIQUE INDEX mcp_oauth_pending_state
		ON mcp_oauth_pending (state)`,

	`CREATE UNIQUE INDEX mcp_oauth_pending_one_active
		ON mcp_oauth_pending (tenant_id, server)
		WHERE consumed_at IS NULL`,

	`CREATE INDEX mcp_oauth_pending_active
		ON mcp_oauth_pending (tenant_id, server, expires_at DESC)
		WHERE consumed_at IS NULL`,

	`CREATE TABLE mcp_app_contexts (
		tenant_id  TEXT NOT NULL,
		session_id TEXT NOT NULL,
		app_id     TEXT NOT NULL,
		content    TEXT,
		structured TEXT,
		updated_at INTEGER NOT NULL,
		PRIMARY KEY (tenant_id, session_id, app_id)
	)`,

	`CREATE INDEX mcp_app_contexts_session
		ON mcp_app_contexts (tenant_id, session_id, updated_at)`,
}

// tenantSchemaV14 adds account-level service credentials
// (change keel-account-api-keys). It mirrors PostgreSQL's account_api_keys:
// a key binds to (tenant, account) and never to a Bot, and only its SHA-256
// digest plus a display prefix are stored. key_hash is unique within the
// tenant file; the backend resolves the pre-tenant lookup by scanning the
// initialized tenant catalog, exactly like bot_api_keys.
//
// This is an append-only migration: v1-v13 are untouched.
var tenantSchemaV14 = []string{
	`CREATE TABLE account_api_keys (
		tenant_id    TEXT NOT NULL,
		key_id       TEXT NOT NULL,
		key_hash     BLOB NOT NULL CHECK (length(key_hash) = 32),
		key_prefix   TEXT NOT NULL,
		account_id   TEXT NOT NULL,
		label        TEXT NOT NULL DEFAULT '',
		created_at   INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		updated_at   INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		revoked_at   INTEGER,
		last_used_at INTEGER,
		PRIMARY KEY (tenant_id, key_id),
		FOREIGN KEY (tenant_id, account_id)
			REFERENCES accounts (tenant_id, account_id) ON DELETE CASCADE
	)`,

	`CREATE UNIQUE INDEX account_api_keys_hash
		ON account_api_keys (key_hash)`,

	`CREATE INDEX account_api_keys_by_account
		ON account_api_keys (tenant_id, account_id, created_at DESC)`,
}

// tenantSchemaV15 adds the durable plugin action task table (change
// keel-plugin-runtime, capability plugin-action-tasks). It mirrors
// PostgreSQL's plugin_action_tasks one-for-one: TEXT UUIDs/JSON, INTEGER Unix
// microseconds, tenant_id first in the primary key and every index, and the
// unique (tenant, plugin, method, idempotency_key) key that makes enqueue
// idempotent. The claim index orders pending rows; the lease index lets the
// reclaimer find expired running rows.
//
// This is an append-only migration: v1-v14 are untouched.
var tenantSchemaV15 = []string{
	`CREATE TABLE plugin_action_tasks (
		id              TEXT PRIMARY KEY NOT NULL,
		tenant_id       TEXT NOT NULL,
		plugin_id       TEXT NOT NULL,
		method          TEXT NOT NULL,
		capability      TEXT NOT NULL DEFAULT '',
		idempotency_key TEXT NOT NULL,
		payload         TEXT NOT NULL DEFAULT '{}',
		payload_sha256  TEXT NOT NULL,
		retry_safe      INTEGER NOT NULL DEFAULT 0 CHECK (retry_safe IN (0, 1)),
		state           TEXT NOT NULL DEFAULT 'pending'
		                CHECK (state IN ('pending', 'running', 'succeeded', 'failed', 'unknown')),
		attempts        INTEGER NOT NULL DEFAULT 0,
		lease_owner     TEXT,
		lease_expires_at INTEGER,
		result          TEXT,
		error_code      TEXT NOT NULL DEFAULT '',
		error_message   TEXT NOT NULL DEFAULT '',
		previous_owner  TEXT NOT NULL DEFAULT '',
		created_at      INTEGER NOT NULL,
		updated_at      INTEGER NOT NULL,
		settled_at      INTEGER
	)`,

	`CREATE UNIQUE INDEX plugin_action_tasks_idempotency
		ON plugin_action_tasks (tenant_id, plugin_id, method, idempotency_key)`,

	`CREATE INDEX plugin_action_tasks_claim
		ON plugin_action_tasks (tenant_id, state, created_at, id)`,

	`CREATE INDEX plugin_action_tasks_lease
		ON plugin_action_tasks (tenant_id, state, lease_expires_at)`,
}

// tenantSchemaV16 adds the BrowserPort unknown-outcome journal (change
// keel-browser-port, task 3.3). It mirrors PostgreSQL's
// browser_port_journal one-for-one: TEXT UUIDs, INTEGER Unix microseconds,
// tenant_id first in the primary key and every index.
//
// Only unknown_outcome rows are written; the CHECK constraint is the database
// backstop. A reconciliation updates the same row, it never inserts a second
// kind of row. No page body, HTML/text/snapshot bytes, form values, blob
// references, cookies or credentials have a column here: evidence is only the
// five SHA-256 digests. purge_at is created_at + the host's configured
// retention; the purge index supports the tenant + time delete on both
// dialects.
//
// This is an append-only migration: v1-v15 are untouched.
var tenantSchemaV16 = []string{
	`CREATE TABLE browser_port_journal (
		tenant_id         TEXT NOT NULL,
		journal_id        TEXT NOT NULL,
		request_id        TEXT NOT NULL,
		caller_kind       TEXT NOT NULL DEFAULT '',
		caller_id         TEXT NOT NULL DEFAULT '',
		bot_id            TEXT NOT NULL,
		account_id        TEXT NOT NULL,
		session_id        TEXT NOT NULL,
		tool_call_id      TEXT NOT NULL,
		account_ref       TEXT NOT NULL,
		profile_ref       TEXT NOT NULL,
		lease_id          TEXT NOT NULL DEFAULT '',
		command           TEXT NOT NULL,
		outcome           TEXT NOT NULL CHECK (outcome = 'unknown_outcome'),
		phase             TEXT NOT NULL DEFAULT ''
		                  CHECK (phase IN ('', 'connect', 'dispatch', 'observe', 'human', 'download')),
		attempted         INTEGER NOT NULL DEFAULT 0 CHECK (attempted IN (0, 1)),
		html_sha256       TEXT NOT NULL DEFAULT '',
		text_sha256       TEXT NOT NULL DEFAULT '',
		snapshot_sha256   TEXT NOT NULL DEFAULT '',
		screenshot_sha256 TEXT NOT NULL DEFAULT '',
		download_sha256   TEXT NOT NULL DEFAULT '',
		created_at        INTEGER NOT NULL,
		purge_at          INTEGER NOT NULL,
		reconciled_at     INTEGER,
		reconciliation    TEXT NOT NULL DEFAULT ''
		                  CHECK (reconciliation IN ('', 'ok', 'failed', 'needs_human', 'abandoned')),
		PRIMARY KEY (tenant_id, journal_id),
		CHECK (command IN ('open', 'read', 'snapshot', 'click', 'fill', 'press',
		                   'scroll', 'waitFor', 'upload', 'download', 'screenshot',
		                   'getState', 'resume', 'release', 'close')),
		CHECK ((reconciled_at IS NULL) = (reconciliation = '')),
		CHECK (purge_at > created_at)
	)`,

	`CREATE INDEX browser_port_journal_purge
		ON browser_port_journal (tenant_id, purge_at)`,

	`CREATE INDEX browser_port_journal_created
		ON browser_port_journal (tenant_id, created_at DESC)`,
}

// tenantSchemaV17 closes the remaining PostgreSQL-only product surfaces on the
// tenant file: the command-invocation state machine, the sub-agent spawn-link
// projection, the external-session marks and the transcript search index.
//
// Every table mirrors its PostgreSQL counterpart in internal/store/schema.sql
// field for field, translated to the tenant-file conventions (TEXT uuids/JSON,
// INTEGER Unix microseconds, tenant_id first in every key/index):
//
//   - command_invocations: one row per (tenant, session, requestId). It is the
//     durable idempotency/audit truth of a chat command; the state machine's
//     lease is an INTEGER microsecond deadline renewed by the live executor.
//     There is deliberately no status CHECK, exactly like PostgreSQL, so an
//     unexpected status is a typed state error rather than a constraint
//     violation.
//   - sessions.subagent_*: the queryable spawn-link projection beside the
//     semantic link in the child's first user.message (same columns as
//     PostgreSQL's sessions projection). A fork never writes them.
//   - sessions.external_*: the external-session lifecycle marks the projection
//     route and EnqueueRun read. They default to ”/NULL so every existing
//     native row reads unchanged.
//   - events_transcript_created: the partial index behind the bounded
//     transcript reads, mirroring PostgreSQL's events_transcript_created. The
//     text predicate remains a per-row instr() (PostgreSQL uses strpos); the
//     index keeps the ordered page scan on user/assistant rows, and the page's
//     keyset cursor bounds the read.
//
// This is an append-only migration: v1-v16 are untouched, and every ALTER adds
// a defaulted/NULL column so an existing v16 file keeps every row and value.
var tenantSchemaV17 = []string{
	`CREATE TABLE command_invocations (
		tenant_id     TEXT NOT NULL,
		session_id    TEXT NOT NULL,
		request_id    TEXT NOT NULL,
		command       TEXT NOT NULL,
		source        TEXT NOT NULL,
		actor         TEXT NOT NULL DEFAULT '',
		status        TEXT NOT NULL,
		decision_id   TEXT,
		args_hash     TEXT NOT NULL DEFAULT '',
		args_bytes    INTEGER NOT NULL DEFAULT 0,
		duration_ms   INTEGER NOT NULL DEFAULT 0,
		event_seq     INTEGER NOT NULL DEFAULT 0,
		lease_until   INTEGER,
		result        TEXT,
		truncated     INTEGER NOT NULL DEFAULT 0 CHECK (truncated IN (0, 1)),
		error_code    TEXT NOT NULL DEFAULT '',
		error_message TEXT NOT NULL DEFAULT '',
		created_at    INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		updated_at    INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, session_id, request_id)
	)`,

	`CREATE INDEX command_invocations_session
		ON command_invocations (tenant_id, session_id, created_at DESC)`,

	`ALTER TABLE sessions ADD COLUMN subagent_parent_session_id TEXT`,

	`ALTER TABLE sessions ADD COLUMN subagent_depth INTEGER`,

	`ALTER TABLE sessions ADD COLUMN subagent_mode TEXT`,

	`ALTER TABLE sessions ADD COLUMN subagent_max_depth INTEGER`,

	`ALTER TABLE sessions ADD COLUMN subagent_max_children INTEGER`,

	`ALTER TABLE sessions ADD COLUMN subagent_budget TEXT`,

	`CREATE INDEX sessions_subagent_parent
		ON sessions (tenant_id, subagent_parent_session_id)
		WHERE subagent_parent_session_id IS NOT NULL`,

	`CREATE INDEX sessions_subagent_mode
		ON sessions (tenant_id, subagent_mode)
		WHERE subagent_mode IS NOT NULL`,

	`ALTER TABLE sessions ADD COLUMN external_backend TEXT`,

	`ALTER TABLE sessions ADD COLUMN external_ref TEXT`,

	`ALTER TABLE sessions ADD COLUMN metering TEXT`,

	`ALTER TABLE sessions ADD COLUMN external_recovery TEXT`,

	`ALTER TABLE sessions ADD COLUMN external_updated_at INTEGER`,

	`CREATE INDEX events_transcript_created
		ON events (tenant_id, created_at DESC, session_id DESC, seq DESC)
		WHERE kind IN ('user.message', 'assistant.message')`,
}

// tenantSchemaV18 adds the in-flight compaction-task recovery ledger
// (internal/kernel's CompactionTaskStore). It mirrors PostgreSQL's
// compaction_tasks row for row: the same three phases (select / summarize /
// retry), the same range and retry CHECKs, no summary column (a task is
// recovery state, never a projection of the transcript), and (tenant, session,
// request) as the key. A finished task is deleted once the compaction event and
// its checkpoint are durable, so this table stays small.
//
// This is an append-only migration: v1-v17 are untouched. The table is
// tenant-owned (tenant_id leads the key and the session index), so the guard
// triggers cover it automatically.
var tenantSchemaV18 = []string{
	`CREATE TABLE compaction_tasks (
		tenant_id      TEXT NOT NULL,
		session_id     TEXT NOT NULL,
		request_id     TEXT NOT NULL,
		phase          TEXT NOT NULL,
		first_kept_seq INTEGER NOT NULL DEFAULT 0,
		tail_seq       INTEGER NOT NULL DEFAULT 0,
		tokens_before  INTEGER NOT NULL DEFAULT 0,
		policy_version TEXT NOT NULL DEFAULT '',
		attempt        INTEGER NOT NULL DEFAULT 0,
		retry_until    INTEGER,
		created_at     INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		updated_at     INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, session_id, request_id),
		CONSTRAINT compaction_tasks_phase_check
			CHECK (phase IN ('select', 'summarize', 'retry')),
		CONSTRAINT compaction_tasks_range_check CHECK (
			(phase = 'select' AND first_kept_seq = 0 AND tail_seq = 0)
			OR (phase IN ('summarize', 'retry') AND first_kept_seq > 0 AND tail_seq >= first_kept_seq)
		),
		CONSTRAINT compaction_tasks_tokens_check CHECK (tokens_before >= 0 AND attempt >= 0),
		CONSTRAINT compaction_tasks_retry_check CHECK (phase <> 'retry' OR retry_until IS NOT NULL)
	)`,

	`CREATE INDEX compaction_tasks_by_session
		ON compaction_tasks (tenant_id, session_id, updated_at DESC)`,
}

// tenantSchemaV19 adds the SQLite half of the agent-run Store surface that the
// desktop-local kernel previously lacked: the session fork origin and the
// per-session checkpoint policy override.
//
// It mirrors PostgreSQL field for field:
//
//   - sessions.fork_*: the reference to the parent ledger prefix (parent id,
//     origin seq, tree/config/tool-manifest hashes and the run-snapshot anchor).
//     It is a reference, never a copy: the child reads the parent's committed
//     events at run time. A session that is not a fork keeps NULL/0.
//   - session_checkpoint_policies: the opaque JSON override and its monotonic
//     revision. The effective policy is the tenant policy narrowed by this
//     document; the table is a policy input, not a checkpoint, so deleting it
//     never touches the event ledger or existing checkpoint projections.
//
// This is an append-only migration: v1-v18 are untouched. Every ALTER adds a
// defaulted/NULL column, so an existing v18 file keeps every row and value.
var tenantSchemaV19 = []string{
	`ALTER TABLE sessions ADD COLUMN fork_parent_session_id TEXT`,

	`ALTER TABLE sessions ADD COLUMN fork_origin_seq INTEGER NOT NULL DEFAULT 0`,

	`ALTER TABLE sessions ADD COLUMN fork_tree_hash TEXT`,

	`ALTER TABLE sessions ADD COLUMN fork_config_hash TEXT`,

	`ALTER TABLE sessions ADD COLUMN fork_tool_manifest_hash TEXT`,

	`ALTER TABLE sessions ADD COLUMN fork_anchor_seq INTEGER NOT NULL DEFAULT 0`,

	`CREATE INDEX sessions_fork_parent
		ON sessions (tenant_id, fork_parent_session_id)
		WHERE fork_parent_session_id IS NOT NULL`,

	`CREATE TABLE session_checkpoint_policies (
		tenant_id  TEXT NOT NULL,
		session_id TEXT NOT NULL,
		policy     TEXT NOT NULL DEFAULT '{}',
		revision   INTEGER NOT NULL DEFAULT 1,
		updated_at INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, session_id)
	)`,
}

// tenantSchemaV20 adds the two Bot identity facts of issue #66: the Bot's
// default thinking level and its avatar document.
//
// It mirrors PostgreSQL field for field:
//
//   - bots.default_reasoning: the unified thinking-level token (” = unset);
//   - bots.avatar: the identity-mark JSON document (NULL = not set). A nullable
//     column keeps "not set" distinct from an empty document.
//
// This is an append-only migration: v1-v19 are untouched. Every ALTER adds a
// defaulted/NULL column, so an existing v19 file keeps every row and value.
var tenantSchemaV20 = []string{
	`ALTER TABLE bots ADD COLUMN default_reasoning TEXT NOT NULL DEFAULT ''`,

	`ALTER TABLE bots ADD COLUMN avatar TEXT`,
}

// tenantSchemaV21 adds the Bot media model document (change
// keel-bot-media-models, jixoai/keel#133 PR1): one optional
// {providerId, modelId} per media family, owned by internal/botteam exactly as
// default_model is.
//
// It mirrors PostgreSQL field for field (internal/store/schema.sql:
// `ALTER TABLE bots ADD COLUMN IF NOT EXISTS media_models jsonb NOT NULL
// DEFAULT '{}'::jsonb`). SQLite has no jsonb and no IF NOT EXISTS on ADD
// COLUMN, so the column is TEXT NOT NULL DEFAULT '{}': every v20 row reads the
// empty document, which is the "declares no media model" fact, and the store's
// scanner hands it back as json.RawMessage untouched.
//
// This is an append-only migration: v1-v20 are untouched. A v20 file keeps
// every bots row and value, including default_reasoning and avatar; the new
// column is the only change.
var tenantSchemaV21 = []string{
	`ALTER TABLE bots ADD COLUMN media_models TEXT NOT NULL DEFAULT '{}'`,
}

// tenantSchemaV22 adds the board channel administration metadata (issue #187).
// It mirrors PostgreSQL's board_channel_meta one-for-one: TEXT UUIDs, INTEGER
// Unix microseconds, tenant_id first in the key and the archive index. The
// row is keyed by the board's immutable channel path; a missing row means the
// defaults (no display name, not archived). updated_at keeps PostgreSQL's
// DEFAULT now() parity so a SQL insert that omits it still gets a timestamp.
// This is an append-only migration: v1-v21 are untouched.
var tenantSchemaV22 = []string{
	`CREATE TABLE board_channel_meta (
		tenant_id    TEXT NOT NULL,
		channel      TEXT NOT NULL,
		display_name TEXT NOT NULL DEFAULT '',
		archived_at  INTEGER,
		updated_at   INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, channel)
	)`,

	`CREATE INDEX board_channel_meta_archived
		ON board_channel_meta (tenant_id, archived_at)`,
}

// tenantSchemaV23 adds the Work IA containers (change keel-work-ia, T0 S.1).
// It mirrors PostgreSQL's projects/project_members/project_sessions/
// session_pins field for field: TEXT UUIDs and JSON, INTEGER Unix microseconds.
// project_sessions is keyed (tenant, session, project) so a session's Project
// chips are one prefix scan. The tenant guard discovers the four tables from
// their tenant_id columns and installs the isolation triggers automatically.
var tenantSchemaV23 = []string{
	`CREATE TABLE projects (
		tenant_id   TEXT NOT NULL,
		project_id  TEXT NOT NULL,
		name        TEXT NOT NULL,
		description TEXT NOT NULL DEFAULT '',
		logo        TEXT NOT NULL DEFAULT '{}',
		archived_at INTEGER,
		created_at  INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		updated_at  INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, project_id)
	)`,

	`CREATE INDEX projects_by_tenant
		ON projects (tenant_id, archived_at, updated_at DESC)`,

	`CREATE TABLE project_members (
		tenant_id  TEXT NOT NULL,
		project_id TEXT NOT NULL,
		bot_id     TEXT NOT NULL,
		created_at INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, project_id, bot_id),
		FOREIGN KEY (tenant_id, project_id) REFERENCES projects (tenant_id, project_id) ON DELETE CASCADE,
		FOREIGN KEY (tenant_id, bot_id) REFERENCES bots (tenant_id, bot_id) ON DELETE CASCADE
	)`,

	`CREATE INDEX project_members_by_bot
		ON project_members (tenant_id, bot_id, project_id)`,

	`CREATE TABLE project_sessions (
		tenant_id  TEXT NOT NULL,
		session_id TEXT NOT NULL,
		project_id TEXT NOT NULL,
		created_at INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, session_id, project_id),
		FOREIGN KEY (tenant_id, project_id) REFERENCES projects (tenant_id, project_id) ON DELETE CASCADE,
		FOREIGN KEY (tenant_id, session_id) REFERENCES sessions (tenant_id, session_id) ON DELETE CASCADE
	)`,

	`CREATE INDEX project_sessions_by_project
		ON project_sessions (tenant_id, project_id, created_at DESC)`,

	`CREATE TABLE session_pins (
		tenant_id        TEXT NOT NULL,
		owner_account_id TEXT NOT NULL,
		session_id       TEXT NOT NULL,
		pinned_at        INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		sort_key         INTEGER NOT NULL DEFAULT 0,
		sort_version     INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (tenant_id, owner_account_id, session_id),
		FOREIGN KEY (tenant_id, owner_account_id) REFERENCES accounts (tenant_id, account_id) ON DELETE CASCADE,
		FOREIGN KEY (tenant_id, session_id) REFERENCES sessions (tenant_id, session_id) ON DELETE CASCADE
	)`,

	`CREATE INDEX session_pins_order
		ON session_pins (tenant_id, owner_account_id, sort_key DESC, pinned_at DESC)`,
}

// tenantSchemaV24 adds the monotonic pin-order counter (change keel-pin-version).
// The optimistic-concurrency token must not be derived from MAX(sort_version):
// removing every pin reset it to 0, so a stale client version could match again
// and overwrite a newer order. The counter is seeded from the rows on disk when
// it is first read, so an upgraded database keeps increasing.
var tenantSchemaV24 = []string{
	`CREATE TABLE pin_sort_state (
		tenant_id        TEXT NOT NULL,
		owner_account_id TEXT NOT NULL,
		version          INTEGER NOT NULL DEFAULT 0,
		updated_at       INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, owner_account_id),
		FOREIGN KEY (tenant_id, owner_account_id) REFERENCES accounts (tenant_id, account_id) ON DELETE CASCADE
	)`,
}

// tenantSchemaV25 adds devices (change keel-work-ia, slice C; issue #195 Q1).
// It mirrors PostgreSQL's devices table field for field, with SQLite's type
// vocabulary: TEXT ids and addresses, INTEGER for the boolean `probed` and for
// Unix-microsecond timestamps. The unique (tenant, ssh_address) index is what
// makes a duplicate address a product answer (device_exists) rather than two
// rows pointing at one host. There is no credential column by design.
var tenantSchemaV25 = []string{
	`CREATE TABLE devices (
		tenant_id    TEXT NOT NULL,
		device_id    TEXT NOT NULL,
		name         TEXT NOT NULL,
		ssh_address  TEXT NOT NULL,
		root_address TEXT NOT NULL,
		probed       INTEGER NOT NULL DEFAULT 0,
		status       TEXT NOT NULL DEFAULT 'unverified',
		created_at   INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		updated_at   INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, device_id),
		CHECK (status IN ('online', 'offline', 'unverified')),
		CHECK (root_address = 'device://' || device_id)
	)`,

	`CREATE UNIQUE INDEX devices_by_ssh_address
		ON devices (tenant_id, ssh_address)`,
}

// tenantSchemaV26 adds the durable freeze record (change keel-session-freeze).
// It is v26, not v25: `devices` (change keel-work-ia, issue #195 Q1) owns v25
// and landed first. Two migration entries cannot share a version — the
// ledger records a version once, so a shared number would silently skip
// the second statement set. The sets are independent (sessions columns
// vs. a table), so their order does not matter.
// A non-null frozen_at is the lock; the remaining columns name the actor, the
// grant scope used, and the reason. They are additive on sessions, so every
// existing tenant-guard and tenant-isolation path already covers them.
var tenantSchemaV26 = []string{
	`ALTER TABLE sessions ADD COLUMN frozen_at INTEGER`,
	`ALTER TABLE sessions ADD COLUMN frozen_by_account_id TEXT`,
	`ALTER TABLE sessions ADD COLUMN frozen_by_scope TEXT`,
	`ALTER TABLE sessions ADD COLUMN freeze_reason TEXT`,
}

// tenantSchemaV27 adds the Device/Sandbox data layer (change keel-work-ia,
// slice C). It mirrors PostgreSQL field for field: TEXT sandbox addresses
// (`device://<device-id>` roots and `sandbox://<device-id>/<name>` children),
// TEXT access and JSON-array policies, INTEGER timestamps. The partial unique
// index is what makes "one root per device" a database fact on both dialects;
// the parent chain's acyclicity and root termination are enforced by the store
// inside one transaction, because SQLite CHECK cannot walk rows.
var tenantSchemaV27 = []string{
	`CREATE TABLE sandboxes (
		tenant_id      TEXT NOT NULL,
		sandbox_id     TEXT NOT NULL,
		device_id      TEXT NOT NULL,
		parent_address TEXT NOT NULL DEFAULT '',
		owner_bot_id   TEXT NOT NULL,
		access         TEXT NOT NULL DEFAULT 'read,write',
		allow_paths    TEXT NOT NULL DEFAULT '[]',
		deny_paths     TEXT NOT NULL DEFAULT '[]',
		allow_commands TEXT NOT NULL DEFAULT '[]',
		deny_commands  TEXT NOT NULL DEFAULT '[]',
		created_at     INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		updated_at     INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, sandbox_id),
		FOREIGN KEY (tenant_id, device_id) REFERENCES devices (tenant_id, device_id) ON DELETE RESTRICT,
		CHECK (parent_address <> sandbox_id),
		CHECK (access <> '')
	)`,

	`CREATE UNIQUE INDEX sandboxes_device_root
		ON sandboxes (tenant_id, device_id) WHERE parent_address = ''`,

	`CREATE INDEX sandboxes_by_device
		ON sandboxes (tenant_id, device_id, parent_address, sandbox_id)`,

	`CREATE TABLE project_sandboxes (
		tenant_id   TEXT NOT NULL,
		project_id  TEXT NOT NULL,
		sandbox_id  TEXT NOT NULL,
		access      TEXT NOT NULL DEFAULT 'read,write',
		created_at  INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, project_id, sandbox_id),
		FOREIGN KEY (tenant_id, project_id) REFERENCES projects (tenant_id, project_id) ON DELETE CASCADE,
		FOREIGN KEY (tenant_id, sandbox_id) REFERENCES sandboxes (tenant_id, sandbox_id) ON DELETE CASCADE,
		CHECK (access <> '')
	)`,

	`CREATE INDEX project_sandboxes_by_sandbox
		ON project_sandboxes (tenant_id, sandbox_id, project_id)`,

	`CREATE TABLE bot_sandboxes (
		tenant_id   TEXT NOT NULL,
		bot_id      TEXT NOT NULL,
		sandbox_id  TEXT NOT NULL,
		access      TEXT NOT NULL DEFAULT 'read,write',
		created_at  INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, bot_id, sandbox_id),
		FOREIGN KEY (tenant_id, bot_id) REFERENCES bots (tenant_id, bot_id) ON DELETE CASCADE,
		FOREIGN KEY (tenant_id, sandbox_id) REFERENCES sandboxes (tenant_id, sandbox_id) ON DELETE CASCADE,
		CHECK (access <> '')
	)`,

	`CREATE INDEX bot_sandboxes_by_sandbox
		ON bot_sandboxes (tenant_id, sandbox_id, bot_id)`,

	`CREATE TABLE session_sandboxes (
		tenant_id   TEXT NOT NULL,
		session_id  TEXT NOT NULL,
		sandbox_id  TEXT NOT NULL,
		created_at  INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, session_id, sandbox_id),
		FOREIGN KEY (tenant_id, session_id) REFERENCES sessions (tenant_id, session_id) ON DELETE CASCADE,
		FOREIGN KEY (tenant_id, sandbox_id) REFERENCES sandboxes (tenant_id, sandbox_id) ON DELETE CASCADE
	)`,

	`CREATE INDEX session_sandboxes_by_sandbox
		ON session_sandboxes (tenant_id, sandbox_id, session_id)`,
}

// tenantSchemaV28 adds notification delivery devices (change
// keel-notify-devices, #349 stage 1). It mirrors PostgreSQL's
// notification_devices field for field with SQLite's vocabulary: TEXT
// tenant/account/device ids and capability material, INTEGER Unix-microsecond
// timestamps. The platform and disabled-reason checks are the same constraints
// as PostgreSQL, and the three indexes keep the same names and shapes so a
// query plan review transfers between dialects.
//
// (tenant_id, device_id) is one browser installation; (tenant_id, endpoint) is
// unique because the push subscription is the physical delivery channel. The
// partial active index serves the delivery read (active devices of one
// account) without scanning disabled rows.
var tenantSchemaV28 = []string{
	`CREATE TABLE notification_devices (
		tenant_id       TEXT NOT NULL,
		account_id      TEXT NOT NULL,
		device_id       TEXT NOT NULL,
		platform        TEXT NOT NULL DEFAULT 'web',
		endpoint        TEXT NOT NULL,
		p256dh          TEXT NOT NULL,
		auth            TEXT NOT NULL,
		user_agent      TEXT NOT NULL DEFAULT '',
		label           TEXT NOT NULL DEFAULT '',
		created_at      INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		last_seen_at    INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		disabled_at     INTEGER,
		disabled_reason TEXT NOT NULL DEFAULT '',
		PRIMARY KEY (tenant_id, device_id),
		CONSTRAINT notification_devices_platform_check
			CHECK (platform IN ('web','macos','windows','ios','android','other')),
		CONSTRAINT notification_devices_disabled_check
			CHECK ((disabled_at IS NULL) = (disabled_reason = ''))
	)`,

	`CREATE UNIQUE INDEX notification_devices_by_endpoint
		ON notification_devices (tenant_id, endpoint)`,

	`CREATE INDEX notification_devices_by_account
		ON notification_devices (tenant_id, account_id, created_at DESC, device_id DESC)`,

	`CREATE INDEX notification_devices_active
		ON notification_devices (tenant_id, account_id)
		WHERE disabled_at IS NULL`,
}

// tenantSchemaV29 adds the task-projection staleness support (jixoai/keel#137):
// the six task.* ledger kinds are an indexed kind set, and the projection rows
// already key (tenant_id, session_id, seq). The repair compares the projection's
// own MAX(seq) with the ledger's MAX(seq) over this kind set; the partial index
// keeps the ledger half of that probe on the task rows instead of scanning the
// session's transcript.
var tenantSchemaV29 = []string{
	`CREATE INDEX IF NOT EXISTS events_task_seq
		ON events (tenant_id, session_id, seq)
		WHERE kind IN ('task.created','task.updated','task.attached',
		               'task.detached','task.closed','task.note')`,
}

// tenantSchemaV30 adds identity-document blob references (issue #139). A
// Project logo or Bot image avatar is an identity row fact, not an event, so
// resource_blobs pins one blob to one (resource_type, resource_id) resource.
// The sweeper excludes a blob named here; the same transaction that rewrites
// or clears the identity row rewrites/deletes the reference. resource_type/
// resource_id are polymorphic (no bots/projects FK); DeleteBot/DeleteProject
// owns deleting the row with the identity row. The table mirrors PostgreSQL
// field for field, and the backfill joins blobs so a legacy dangling reference
// (store-level writes may name an unmaterialized UUID) never creates a dangling
// resource_blobs row. DO NOTHING fills missing rows only; the write transaction
// owns keeping an existing row current.
var tenantSchemaV30 = []string{
	`CREATE TABLE resource_blobs (
		tenant_id     TEXT NOT NULL,
		blob_id       TEXT NOT NULL,
		resource_type TEXT NOT NULL CHECK (resource_type IN ('bot', 'project')),
		resource_id   TEXT NOT NULL,
		created_at    INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, resource_type, resource_id),
		FOREIGN KEY (tenant_id, blob_id) REFERENCES blobs (tenant_id, blob_id) ON DELETE CASCADE
	)`,

	`CREATE INDEX resource_blobs_by_blob
		ON resource_blobs (tenant_id, blob_id)`,

	`INSERT OR IGNORE INTO resource_blobs (tenant_id, blob_id, resource_type, resource_id)
	 SELECT p.tenant_id, b.blob_id, 'project', p.project_id
	   FROM projects p
	   JOIN blobs b
	     ON b.tenant_id = p.tenant_id
	    AND b.blob_id = CASE WHEN json_valid(p.logo)
	                         THEN lower(json_extract(p.logo, '$.fileId')) END
	  WHERE CASE WHEN json_valid(p.logo)
	             THEN json_type(p.logo) END = 'object'`,

	`INSERT OR IGNORE INTO resource_blobs (tenant_id, blob_id, resource_type, resource_id)
	 SELECT bot.tenant_id, b.blob_id, 'bot', bot.bot_id
	   FROM bots bot
	   JOIN blobs b
	     ON b.tenant_id = bot.tenant_id
	    AND b.blob_id = CASE WHEN bot.avatar IS NOT NULL AND json_valid(bot.avatar)
	                         THEN lower(json_extract(bot.avatar, '$.fileId')) END
	  WHERE bot.avatar IS NOT NULL
	    AND CASE WHEN json_valid(bot.avatar)
	             THEN json_extract(bot.avatar, '$.kind') END = 'image'`,
}
