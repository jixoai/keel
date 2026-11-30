package superagentstore

// The superagent namespace's own schema. These eleven tables used to live in
// the host catalog (internal/store/schema.sql); they now belong to the
// superagent storage namespace and are never created or read by the core
// catalog. The PostgreSQL and SQLite ledgers are independent: neither is a
// version of the core tenant schema.

import "github.com/jixoai/keel/internal/pluginstorage"

// NamespaceSchema is the default PostgreSQL schema the superagent namespace
// owns. A host may override it per project through pluginstorage.PostgresConfig.
const NamespaceSchema = "keel_superagent"

// NamespaceSQLiteFile is the default file name inside a SQLite base directory.
const NamespaceSQLiteFile = "superagent.db"

// SuperagentTables is the authoritative list of tables this namespace owns.
// The core catalog must not create any of them.
var SuperagentTables = []string{
	"superagent_work_items",
	"superagent_assignments",
	"superagent_worker_reports",
	"superagent_attentions",
	"superagent_links",
	"superagent_subscriptions",
	"superagent_source_cursors",
	"superagent_source_events",
	"superagent_outbox",
	"superagent_session_index",
	"superagent_board_links",
}

// Definition declares the superagent namespace to a storage provider.
func Definition() pluginstorage.Definition {
	return pluginstorage.Definition{
		Name:               pluginstorage.NamespaceSuperagent,
		PostgresSchema:     NamespaceSchema,
		SQLiteFile:         NamespaceSQLiteFile,
		ApplicationID:      0x4B455355, // "KESU"
		PostgresMigrations: []pluginstorage.Migration{{Version: 1, Statements: superagentPostgresV1}},
		SQLiteMigrations:   []pluginstorage.Migration{{Version: 1, Statements: superagentSQLiteV1}},
		TenantTables:       append([]string(nil), SuperagentTables...),
	}
}

var superagentPostgresV1 = []string{
	`CREATE TABLE IF NOT EXISTS superagent_work_items (
    tenant_id        uuid NOT NULL,
    work_item_id     uuid NOT NULL,
    mode_id          text NOT NULL,
    title            text NOT NULL DEFAULT '',
    input            jsonb,
    source           jsonb NOT NULL DEFAULT '{}'::jsonb,
    scope            jsonb NOT NULL DEFAULT '{}'::jsonb,
    limits           jsonb NOT NULL DEFAULT '{}'::jsonb,
    status           text NOT NULL,
    owner_session_id uuid,
    idempotency_key  text NOT NULL DEFAULT '',
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, work_item_id)
)`,
	`CREATE INDEX IF NOT EXISTS superagent_work_items_by_owner
    ON superagent_work_items (tenant_id, owner_session_id)
    WHERE owner_session_id IS NOT NULL`,
	`CREATE UNIQUE INDEX IF NOT EXISTS superagent_work_items_idempotent
    ON superagent_work_items (tenant_id, mode_id, idempotency_key)
    WHERE idempotency_key <> ''`,
	`CREATE INDEX IF NOT EXISTS superagent_work_items_by_status
    ON superagent_work_items (tenant_id, mode_id, status, created_at DESC)`,
	`CREATE TABLE IF NOT EXISTS superagent_assignments (
    tenant_id          uuid NOT NULL,
    assignment_id      uuid NOT NULL,
    work_item_id       uuid NOT NULL,
    mode_id            text NOT NULL,
    bot_id             text NOT NULL DEFAULT '',
    session_id         uuid,
    caller_session_id  uuid,
    status             text NOT NULL,
    title              text NOT NULL DEFAULT '',
    input              jsonb,
    result             jsonb,
    error              text NOT NULL DEFAULT '',
    idempotency_key    text NOT NULL DEFAULT '',
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, assignment_id),
    CONSTRAINT superagent_assignments_work_item_fk FOREIGN KEY (tenant_id, work_item_id)
        REFERENCES superagent_work_items (tenant_id, work_item_id) ON DELETE CASCADE
)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS superagent_assignments_idempotent
    ON superagent_assignments (tenant_id, work_item_id, idempotency_key)
    WHERE idempotency_key <> ''`,
	`CREATE INDEX IF NOT EXISTS superagent_assignments_by_status
    ON superagent_assignments (tenant_id, status, created_at)`,
	`CREATE TABLE IF NOT EXISTS superagent_worker_reports (
    tenant_id      uuid NOT NULL,
    report_id      uuid NOT NULL,
    work_item_id   uuid NOT NULL,
    assignment_id  uuid NOT NULL,
    session_id     uuid,
    request_id     text NOT NULL DEFAULT '',
    state          text NOT NULL,
    summary        text NOT NULL DEFAULT '',
    attention_id   uuid,
    result         jsonb,
    audited_at     timestamptz,
    applied_at     timestamptz,
    created_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, report_id),
    CONSTRAINT superagent_worker_reports_work_item_fk FOREIGN KEY (tenant_id, work_item_id)
        REFERENCES superagent_work_items (tenant_id, work_item_id) ON DELETE CASCADE
)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS superagent_worker_reports_request_scope
    ON superagent_worker_reports (tenant_id, work_item_id, assignment_id, session_id, request_id)
    WHERE request_id <> ''`,
	`CREATE INDEX IF NOT EXISTS superagent_worker_reports_by_ticket
    ON superagent_worker_reports (tenant_id, work_item_id, created_at, report_id)`,
	`CREATE TABLE IF NOT EXISTS superagent_attentions (
    tenant_id       uuid NOT NULL,
    attention_id    uuid NOT NULL,
    work_item_id    uuid NOT NULL,
    assignment_id   uuid,
    mode_id         text NOT NULL,
    session_id      uuid,
    request_id      text NOT NULL DEFAULT '',
    kind            text NOT NULL,
    prompt          text NOT NULL,
    options         jsonb,
    allow_free_text boolean NOT NULL DEFAULT false,
    route           text NOT NULL,
    channel         text NOT NULL DEFAULT '',
    status          text NOT NULL,
    answer          jsonb,
    created_at      timestamptz NOT NULL DEFAULT now(),
    deadline        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, attention_id),
    CONSTRAINT superagent_attentions_work_item_fk FOREIGN KEY (tenant_id, work_item_id)
        REFERENCES superagent_work_items (tenant_id, work_item_id) ON DELETE CASCADE
)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS superagent_attentions_request
    ON superagent_attentions (tenant_id, work_item_id, request_id)
    WHERE request_id <> ''`,
	`CREATE INDEX IF NOT EXISTS superagent_attentions_open
    ON superagent_attentions (tenant_id, created_at)
    WHERE status = 'open'`,
	`CREATE INDEX IF NOT EXISTS superagent_attentions_status_recovery
    ON superagent_attentions (tenant_id, mode_id, status, created_at DESC)`,
	`CREATE TABLE IF NOT EXISTS superagent_links (
    tenant_id     uuid NOT NULL,
    link_id       uuid NOT NULL,
    work_item_id  uuid,
    kind          text NOT NULL,
    from_type     text NOT NULL,
    from_id       text NOT NULL,
    to_type       text NOT NULL,
    to_id         text NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, link_id)
)`,
	`CREATE INDEX IF NOT EXISTS superagent_links_by_work_item
    ON superagent_links (tenant_id, work_item_id)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS superagent_links_natural
    ON superagent_links (tenant_id,
                     COALESCE(work_item_id, '00000000-0000-0000-0000-000000000000'::uuid),
                     kind, from_type, from_id, to_type, to_id)`,
	`CREATE TABLE IF NOT EXISTS superagent_subscriptions (
    tenant_id       uuid NOT NULL,
    subscription_id uuid NOT NULL,
    work_item_id    uuid NOT NULL,
    source_id       text NOT NULL,
    thread_kind     text NOT NULL DEFAULT '',
    thread_id       text NOT NULL,
    active          boolean NOT NULL DEFAULT true,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, subscription_id),
    CONSTRAINT superagent_subscriptions_work_item_fk FOREIGN KEY (tenant_id, work_item_id)
        REFERENCES superagent_work_items (tenant_id, work_item_id) ON DELETE CASCADE
)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS superagent_subscriptions_thread
    ON superagent_subscriptions (tenant_id, work_item_id, source_id, thread_id)`,
	`CREATE INDEX IF NOT EXISTS superagent_subscriptions_by_thread
    ON superagent_subscriptions (tenant_id, source_id, thread_id)
    WHERE active`,
	`CREATE TABLE IF NOT EXISTS superagent_source_cursors (
    tenant_id  uuid NOT NULL,
    source_id  text NOT NULL,
    cursor     text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, source_id)
)`,
	`CREATE TABLE IF NOT EXISTS superagent_source_events (
    tenant_id    uuid NOT NULL,
    source_id    text NOT NULL,
    event_id     text NOT NULL,
    kind         text NOT NULL DEFAULT '',
    actor_id     text NOT NULL DEFAULT '',
    thread_id    text NOT NULL DEFAULT '',
    payload      jsonb,
    decision     text NOT NULL DEFAULT '',
    work_item_id uuid,
    received_at  timestamptz NOT NULL DEFAULT now(),
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, source_id, event_id)
)`,
	`CREATE INDEX IF NOT EXISTS superagent_source_events_by_decision
    ON superagent_source_events (tenant_id, decision, created_at DESC)`,
	`CREATE TABLE IF NOT EXISTS superagent_outbox (
    tenant_id       uuid NOT NULL,
    message_id      uuid NOT NULL,
    work_item_id    uuid,
    attention_id    uuid,
    channel_id      text NOT NULL,
    thread_kind     text NOT NULL DEFAULT '',
    thread_id       text NOT NULL DEFAULT '',
    body            text NOT NULL,
    data            jsonb,
    idempotency_key text NOT NULL DEFAULT '',
    status          text NOT NULL DEFAULT 'pending',
    attempts        int NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    last_error      text NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, message_id)
)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS superagent_outbox_idempotent
    ON superagent_outbox (tenant_id, idempotency_key)
    WHERE idempotency_key <> ''`,
	`CREATE INDEX IF NOT EXISTS superagent_outbox_due
    ON superagent_outbox (tenant_id, created_at)
    WHERE status = 'pending'`,
	`CREATE INDEX IF NOT EXISTS superagent_outbox_sending
    ON superagent_outbox (tenant_id, updated_at)
    WHERE status = 'sending'`,
	`CREATE TABLE IF NOT EXISTS superagent_session_index (
    tenant_id         uuid NOT NULL,
    session_id        uuid NOT NULL,
    parent_session_id uuid,
    bot_id            text NOT NULL DEFAULT '',
    mode_id           text NOT NULL DEFAULT '',
    work_item_id      uuid,
    depth             int NOT NULL DEFAULT 0,
    state             text NOT NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, session_id)
)`,
	`CREATE INDEX IF NOT EXISTS superagent_session_index_children
    ON superagent_session_index (tenant_id, parent_session_id)
    WHERE state = 'active'`,
	`CREATE INDEX IF NOT EXISTS superagent_session_index_mode
    ON superagent_session_index (tenant_id, mode_id)
    WHERE state = 'active'`,
	`CREATE TABLE IF NOT EXISTS superagent_board_links (
    tenant_id     uuid NOT NULL,
    source        text NOT NULL,
    source_id     text NOT NULL,
    kind          text NOT NULL,
    board_task_id bigint NOT NULL,
    claim_epoch   bigint NOT NULL DEFAULT 0,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, source, source_id, kind)
)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS board_links_ticket_by_task
    ON superagent_board_links (tenant_id, source, board_task_id)
    WHERE kind = 'ticket'`,
	`CREATE INDEX IF NOT EXISTS board_links_by_task_any
    ON superagent_board_links (tenant_id, source, kind, board_task_id)`,
}

var superagentSQLiteV1 = []string{
	`CREATE TABLE IF NOT EXISTS superagent_work_items (
    tenant_id        TEXT NOT NULL,
    work_item_id     TEXT NOT NULL,
    mode_id          TEXT NOT NULL,
    title            TEXT NOT NULL DEFAULT '',
    input            TEXT,
    source           TEXT NOT NULL DEFAULT '{}',
    scope            TEXT NOT NULL DEFAULT '{}',
    limits           TEXT NOT NULL DEFAULT '{}',
    status           TEXT NOT NULL,
    owner_session_id TEXT,
    idempotency_key  TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at       TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (tenant_id, work_item_id)
)`,
	`CREATE INDEX IF NOT EXISTS superagent_work_items_by_owner
    ON superagent_work_items (tenant_id, owner_session_id)
    WHERE owner_session_id IS NOT NULL`,
	`CREATE UNIQUE INDEX IF NOT EXISTS superagent_work_items_idempotent
    ON superagent_work_items (tenant_id, mode_id, idempotency_key)
    WHERE idempotency_key <> ''`,
	`CREATE INDEX IF NOT EXISTS superagent_work_items_by_status
    ON superagent_work_items (tenant_id, mode_id, status, created_at DESC)`,
	`CREATE TABLE IF NOT EXISTS superagent_assignments (
    tenant_id          TEXT NOT NULL,
    assignment_id      TEXT NOT NULL,
    work_item_id       TEXT NOT NULL,
    mode_id            TEXT NOT NULL,
    bot_id             TEXT NOT NULL DEFAULT '',
    session_id         TEXT,
    caller_session_id  TEXT,
    status             TEXT NOT NULL,
    title              TEXT NOT NULL DEFAULT '',
    input              TEXT,
    result             TEXT,
    error              TEXT NOT NULL DEFAULT '',
    idempotency_key    TEXT NOT NULL DEFAULT '',
    created_at         TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at         TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (tenant_id, assignment_id),
    CONSTRAINT superagent_assignments_work_item_fk FOREIGN KEY (tenant_id, work_item_id)
        REFERENCES superagent_work_items (tenant_id, work_item_id) ON DELETE CASCADE
)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS superagent_assignments_idempotent
    ON superagent_assignments (tenant_id, work_item_id, idempotency_key)
    WHERE idempotency_key <> ''`,
	`CREATE INDEX IF NOT EXISTS superagent_assignments_by_status
    ON superagent_assignments (tenant_id, status, created_at)`,
	`CREATE TABLE IF NOT EXISTS superagent_worker_reports (
    tenant_id      TEXT NOT NULL,
    report_id      TEXT NOT NULL,
    work_item_id   TEXT NOT NULL,
    assignment_id  TEXT NOT NULL,
    session_id     TEXT,
    request_id     TEXT NOT NULL DEFAULT '',
    state          TEXT NOT NULL,
    summary        TEXT NOT NULL DEFAULT '',
    attention_id   TEXT,
    result         TEXT,
    audited_at     TIMESTAMP,
    applied_at     TIMESTAMP,
    created_at     TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (tenant_id, report_id),
    CONSTRAINT superagent_worker_reports_work_item_fk FOREIGN KEY (tenant_id, work_item_id)
        REFERENCES superagent_work_items (tenant_id, work_item_id) ON DELETE CASCADE
)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS superagent_worker_reports_request_scope
    ON superagent_worker_reports (tenant_id, work_item_id, assignment_id, session_id, request_id)
    WHERE request_id <> ''`,
	`CREATE INDEX IF NOT EXISTS superagent_worker_reports_by_ticket
    ON superagent_worker_reports (tenant_id, work_item_id, created_at, report_id)`,
	`CREATE TABLE IF NOT EXISTS superagent_attentions (
    tenant_id       TEXT NOT NULL,
    attention_id    TEXT NOT NULL,
    work_item_id    TEXT NOT NULL,
    assignment_id   TEXT,
    mode_id         TEXT NOT NULL,
    session_id      TEXT,
    request_id      TEXT NOT NULL DEFAULT '',
    kind            TEXT NOT NULL,
    prompt          TEXT NOT NULL,
    options         TEXT,
    allow_free_text INTEGER NOT NULL DEFAULT 0,
    route           TEXT NOT NULL,
    channel         TEXT NOT NULL DEFAULT '',
    status          TEXT NOT NULL,
    answer          TEXT,
    created_at      TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deadline        TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (tenant_id, attention_id),
    CONSTRAINT superagent_attentions_work_item_fk FOREIGN KEY (tenant_id, work_item_id)
        REFERENCES superagent_work_items (tenant_id, work_item_id) ON DELETE CASCADE
)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS superagent_attentions_request
    ON superagent_attentions (tenant_id, work_item_id, request_id)
    WHERE request_id <> ''`,
	`CREATE INDEX IF NOT EXISTS superagent_attentions_open
    ON superagent_attentions (tenant_id, created_at)
    WHERE status = 'open'`,
	`CREATE INDEX IF NOT EXISTS superagent_attentions_status_recovery
    ON superagent_attentions (tenant_id, mode_id, status, created_at DESC)`,
	`CREATE TABLE IF NOT EXISTS superagent_links (
    tenant_id     TEXT NOT NULL,
    link_id       TEXT NOT NULL,
    work_item_id  TEXT,
    kind          TEXT NOT NULL,
    from_type     TEXT NOT NULL,
    from_id       TEXT NOT NULL,
    to_type       TEXT NOT NULL,
    to_id         TEXT NOT NULL,
    created_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (tenant_id, link_id)
)`,
	`CREATE INDEX IF NOT EXISTS superagent_links_by_work_item
    ON superagent_links (tenant_id, work_item_id)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS superagent_links_natural
    ON superagent_links (tenant_id,
                     COALESCE(work_item_id, '00000000-0000-0000-0000-000000000000'),
                     kind, from_type, from_id, to_type, to_id)`,
	`CREATE TABLE IF NOT EXISTS superagent_subscriptions (
    tenant_id       TEXT NOT NULL,
    subscription_id TEXT NOT NULL,
    work_item_id    TEXT NOT NULL,
    source_id       TEXT NOT NULL,
    thread_kind     TEXT NOT NULL DEFAULT '',
    thread_id       TEXT NOT NULL,
    active          INTEGER NOT NULL DEFAULT 1,
    created_at      TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at      TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (tenant_id, subscription_id),
    CONSTRAINT superagent_subscriptions_work_item_fk FOREIGN KEY (tenant_id, work_item_id)
        REFERENCES superagent_work_items (tenant_id, work_item_id) ON DELETE CASCADE
)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS superagent_subscriptions_thread
    ON superagent_subscriptions (tenant_id, work_item_id, source_id, thread_id)`,
	`CREATE INDEX IF NOT EXISTS superagent_subscriptions_by_thread
    ON superagent_subscriptions (tenant_id, source_id, thread_id)
    WHERE active`,
	`CREATE TABLE IF NOT EXISTS superagent_source_cursors (
    tenant_id  TEXT NOT NULL,
    source_id  TEXT NOT NULL,
    cursor     TEXT NOT NULL,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (tenant_id, source_id)
)`,
	`CREATE TABLE IF NOT EXISTS superagent_source_events (
    tenant_id    TEXT NOT NULL,
    source_id    TEXT NOT NULL,
    event_id     TEXT NOT NULL,
    kind         TEXT NOT NULL DEFAULT '',
    actor_id     TEXT NOT NULL DEFAULT '',
    thread_id    TEXT NOT NULL DEFAULT '',
    payload      TEXT,
    decision     TEXT NOT NULL DEFAULT '',
    work_item_id TEXT,
    received_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_at   TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (tenant_id, source_id, event_id)
)`,
	`CREATE INDEX IF NOT EXISTS superagent_source_events_by_decision
    ON superagent_source_events (tenant_id, decision, created_at DESC)`,
	`CREATE TABLE IF NOT EXISTS superagent_outbox (
    tenant_id       TEXT NOT NULL,
    message_id      TEXT NOT NULL,
    work_item_id    TEXT,
    attention_id    TEXT,
    channel_id      TEXT NOT NULL,
    thread_kind     TEXT NOT NULL DEFAULT '',
    thread_id       TEXT NOT NULL DEFAULT '',
    body            TEXT NOT NULL,
    data            TEXT,
    idempotency_key TEXT NOT NULL DEFAULT '',
    status          TEXT NOT NULL DEFAULT 'pending',
    attempts        INTEGER NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_error      TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at      TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (tenant_id, message_id)
)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS superagent_outbox_idempotent
    ON superagent_outbox (tenant_id, idempotency_key)
    WHERE idempotency_key <> ''`,
	`CREATE INDEX IF NOT EXISTS superagent_outbox_due
    ON superagent_outbox (tenant_id, created_at)
    WHERE status = 'pending'`,
	`CREATE INDEX IF NOT EXISTS superagent_outbox_sending
    ON superagent_outbox (tenant_id, updated_at)
    WHERE status = 'sending'`,
	`CREATE TABLE IF NOT EXISTS superagent_session_index (
    tenant_id         TEXT NOT NULL,
    session_id        TEXT NOT NULL,
    parent_session_id TEXT,
    bot_id            TEXT NOT NULL DEFAULT '',
    mode_id           TEXT NOT NULL DEFAULT '',
    work_item_id      TEXT,
    depth             INTEGER NOT NULL DEFAULT 0,
    state             TEXT NOT NULL,
    created_at        TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at        TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (tenant_id, session_id)
)`,
	`CREATE INDEX IF NOT EXISTS superagent_session_index_children
    ON superagent_session_index (tenant_id, parent_session_id)
    WHERE state = 'active'`,
	`CREATE INDEX IF NOT EXISTS superagent_session_index_mode
    ON superagent_session_index (tenant_id, mode_id)
    WHERE state = 'active'`,
	`CREATE TABLE IF NOT EXISTS superagent_board_links (
    tenant_id     TEXT NOT NULL,
    source        TEXT NOT NULL,
    source_id     TEXT NOT NULL,
    kind          TEXT NOT NULL,
    board_task_id INTEGER NOT NULL,
    claim_epoch   INTEGER NOT NULL DEFAULT 0,
    created_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (tenant_id, source, source_id, kind)
)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS board_links_ticket_by_task
    ON superagent_board_links (tenant_id, source, board_task_id)
    WHERE kind = 'ticket'`,
	`CREATE INDEX IF NOT EXISTS board_links_by_task_any
    ON superagent_board_links (tenant_id, source, kind, board_task_id)`,
}
