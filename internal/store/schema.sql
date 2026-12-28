-- Keel agent runtime schema (PostgreSQL 18).
-- One database, tenant_id on every row, composite indexes. No schema-per-tenant.
-- See openspec/changes/runtime-foundation/specs/tenant-isolation/spec.md.

CREATE TABLE IF NOT EXISTS tenants (
    tenant_id            uuid PRIMARY KEY,
    name                 text NOT NULL,
    quota_streams        int  NOT NULL DEFAULT 20,
    quota_bytes_per_sec  bigint NOT NULL DEFAULT 0,
    created_at           timestamptz NOT NULL DEFAULT now()
);

-- Tenant configuration document (internal/host defines its schema) and the
-- revision that changes on every accepted write. The revision is the change
-- identity consumers compare; no mtime/ETag semantics are layered on top.
ALTER TABLE tenants ADD COLUMN IF NOT EXISTS config jsonb NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE tenants ADD COLUMN IF NOT EXISTS config_revision bigint NOT NULL DEFAULT 1;

CREATE TABLE IF NOT EXISTS sessions (
    tenant_id   uuid NOT NULL,
    session_id  uuid NOT NULL,
    next_seq    bigint NOT NULL DEFAULT 1,
    state       text NOT NULL DEFAULT 'active',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, session_id)
);

-- External sessions (change keel-service-graph, workflow W4; external-gateway
-- spec: 外部会话数据模型). A session whose state an external backend owns
-- carries its marks here: state_owner keel|external, the backend name and its
-- opaque session handle, the external_status lifecycle, and the metering mark
-- (external|none — a missing usage report is never recorded as zero).
--
-- External sessions never enter the native run/lease flow: they get no runs
-- row, store.EnqueueRun refuses them and no claim can return them. The kernel's
-- ExternalStore seam (internal/kernel/external.go) reads and writes the same
-- columns; they live in this base schema because the native queue path's guard
-- reads them.
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS state_owner        text NOT NULL DEFAULT 'keel';
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS external_backend   text;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS external_ref       text;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS external_status    text;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS metering           text;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS external_recovery  text;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS external_updated_at timestamptz;

CREATE INDEX IF NOT EXISTS sessions_external_backend
    ON sessions (tenant_id, external_backend)
    WHERE state_owner = 'external';

-- Sessions are deleted from the user's view as a soft delete
-- (DELETE /v1/sessions/{id}): the session leaves the list while every
-- event/run/usage row stays — the ledger is the metering and audit truth and
-- is never deleted by a product call. archived_at is that mark; it is set
-- once and never cleared by the delete route (idempotent).
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS archived_at timestamptz;

-- Freeze (change keel-session-freeze): a frozen session stays visible and
-- readable but accepts no content/execution writes. The four columns are one
-- record: a non-null frozen_at is the lock, and the actor/scope/reason say who
-- placed it and with which grant. They live on sessions, so the existing RLS
-- policy covers them and no new tenant table is needed.
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS frozen_at timestamptz;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS frozen_by_account_id uuid;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS frozen_by_scope text;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS freeze_reason text;

-- Session execution binding (change keel-bot-identity-access, A4.2b3a).
-- The pre-A4 newest-selection projection (bound_agent_id / bound_team_id /
-- bound_seq / bound_at) is retired: a Session belongs to exactly one Bot
-- (sessions.bot_id, added with the A1 identity columns) and an input cannot
-- move that ownership. The columns and their partial indexes are dropped
-- outright — alpha zero compatibility: no shim, no dual read, no backfill.
ALTER TABLE sessions DROP COLUMN IF EXISTS bound_agent_id;
ALTER TABLE sessions DROP COLUMN IF EXISTS bound_team_id;
ALTER TABLE sessions DROP COLUMN IF EXISTS bound_seq;
ALTER TABLE sessions DROP COLUMN IF EXISTS bound_at;
DROP INDEX IF EXISTS sessions_bound_agent;
DROP INDEX IF EXISTS sessions_bound_team;

-- Fork origin (change keel-harness-v2, W8). A forked session inherits the
-- parent's ledger prefix up to fork_origin_seq and its file view from
-- fork_tree_hash (a layerfs tree object). The columns are a reference, not a
-- copy: no parent manifest rows and no bytes are duplicated, which is what
-- makes fork O(1) and keeps a parent deletion from freeing a child's blobs.
-- fork_config_hash / fork_tool_manifest_hash / fork_anchor_seq freeze the
-- parent attempt's run snapshot values at the origin, so the child can answer
-- "which configuration did I inherit" without replaying the parent log.
-- RLS: the columns live on sessions, which already carries FORCE ROW LEVEL
-- SECURITY and the tenant_isolation policy; no new table or policy is needed.
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS fork_parent_session_id uuid;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS fork_origin_seq bigint NOT NULL DEFAULT 0;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS fork_tree_hash text;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS fork_config_hash text;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS fork_tool_manifest_hash text;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS fork_anchor_seq bigint NOT NULL DEFAULT 0;

CREATE INDEX IF NOT EXISTS sessions_fork_parent
    ON sessions (tenant_id, fork_parent_session_id)
    WHERE fork_parent_session_id IS NOT NULL;

-- Sub-agent spawn link (change keel-collab-subagent). The child's first
-- user.message carries the semantic link (mode/parentSessionId/depth); these
-- columns are the queryable projection, exactly like fork_parent_session_id:
-- they let the guarded Host count direct children and recover a session's
-- depth after a restart without replaying every child ledger. A fork never
-- writes them (a ledger branch is not a delegation and does not consume depth).
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS subagent_parent_session_id uuid;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS subagent_depth int;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS subagent_mode text;
-- The caps and budget in force at spawn time are part of the link: a subtree
-- maxDepth is inherited by every descendant, and a cold idempotent retry must
-- recover the effective budget it originally ran under.
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS subagent_max_depth int;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS subagent_max_children int;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS subagent_budget jsonb;

CREATE INDEX IF NOT EXISTS sessions_subagent_parent
    ON sessions (tenant_id, subagent_parent_session_id)
    WHERE subagent_parent_session_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS sessions_subagent_mode
    ON sessions (tenant_id, subagent_mode)
    WHERE subagent_mode IS NOT NULL;

CREATE TABLE IF NOT EXISTS events (
    tenant_id   uuid NOT NULL,
    session_id  uuid NOT NULL,
    seq         bigint NOT NULL,
    kind        text NOT NULL,
    payload     jsonb NOT NULL,
    dedupe_key  text,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, session_id, seq)
);

-- The W12 transcript reads (`keel.session-query`): message search pages order by
-- (created_at, session_id, seq) over user/assistant messages only. A partial
-- index keeps that scan on transcript rows and off tool payloads; the text
-- predicate itself is a parameterized strpos (no extension required).
CREATE INDEX IF NOT EXISTS events_transcript_created
    ON events (tenant_id, created_at DESC, session_id DESC, seq DESC)
    WHERE kind IN ('user.message', 'assistant.message');

-- Tool results (and other replayable effects) are at-least-once at the execution
-- layer but exactly-once in the log: the same dedupe key can only be inserted
-- once per session.
ALTER TABLE events ADD COLUMN IF NOT EXISTS dedupe_key text;
CREATE UNIQUE INDEX IF NOT EXISTS events_dedupe
    ON events (tenant_id, session_id, dedupe_key)
    WHERE dedupe_key IS NOT NULL;

-- assistant_drafts holds bounded streaming draft chunks (issue #680): model
-- text/thinking/tool deltas persisted incrementally by attempt so a crash
-- mid-stream leaves the streaming fact behind. Drafts are NEVER visible in the
-- transcript, checkpoints, model context or SSE replay; they are deleted when
-- the assistant.message commits, when a later attempt discards stale attempts,
-- and by the per-session byte cap.
CREATE TABLE IF NOT EXISTS assistant_drafts (
    tenant_id  uuid NOT NULL,
    session_id uuid NOT NULL,
    attempt_id text NOT NULL,
    seq        bigint NOT NULL,
    kind       text NOT NULL,
    payload    text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, session_id, attempt_id, seq),
    CONSTRAINT assistant_drafts_kind_check CHECK (kind IN ('text', 'thinking', 'tool'))
);
CREATE INDEX IF NOT EXISTS assistant_drafts_session
    ON assistant_drafts (tenant_id, session_id, created_at, attempt_id, seq);

-- Bounded fact indexes (issue #680): newest of one kind, compaction recovery
-- and selection reads stay indexed on decades-long logs instead of scanning
-- the session transcript.
CREATE INDEX IF NOT EXISTS events_user_seq
    ON events (tenant_id, session_id, seq)
    WHERE kind = 'user.message';
CREATE INDEX IF NOT EXISTS events_compaction_seq
    ON events (tenant_id, session_id, seq)
    WHERE kind = 'compaction';
CREATE INDEX IF NOT EXISTS events_config_rotated_seq
    ON events (tenant_id, session_id, seq)
    WHERE kind = 'config.rotated';
CREATE INDEX IF NOT EXISTS events_skill_loaded_seq
    ON events (tenant_id, session_id, seq)
    WHERE kind = 'skill.loaded';

-- checkpoints are compaction projections, never a source of truth: the event
-- log stays complete and readable. upto_seq is the seq of the compaction event
-- that produced the row (the checkpoint is aligned with that fact); summary is
-- that event's summary. kept_from_seq is the seq of the first event the
-- compaction retained (the tail that must follow the summary on replay), NULL
-- until the host anchors it to committed events. tokens_before/tokens_after and
-- policy_version record the projection's accounting and policy identity; a
-- manual compaction's request_id is unique per session so a replay cannot
-- create a second projection.
CREATE TABLE IF NOT EXISTS checkpoints (
    tenant_id      uuid NOT NULL,
    session_id     uuid NOT NULL,
    upto_seq       bigint NOT NULL,
    kept_from_seq  bigint,
    summary        text NOT NULL,
    tokens_before  bigint NOT NULL DEFAULT 0,
    tokens_after   bigint NOT NULL DEFAULT 0,
    policy_version text NOT NULL DEFAULT '',
    summary_hash   text NOT NULL DEFAULT '',
    request_id     text,
    created_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, session_id, upto_seq)
);

ALTER TABLE checkpoints ADD COLUMN IF NOT EXISTS kept_from_seq bigint;
ALTER TABLE checkpoints ADD COLUMN IF NOT EXISTS tokens_before bigint NOT NULL DEFAULT 0;
ALTER TABLE checkpoints ADD COLUMN IF NOT EXISTS tokens_after bigint NOT NULL DEFAULT 0;
ALTER TABLE checkpoints ADD COLUMN IF NOT EXISTS policy_version text NOT NULL DEFAULT '';
ALTER TABLE checkpoints ADD COLUMN IF NOT EXISTS summary_hash text NOT NULL DEFAULT '';
ALTER TABLE checkpoints ADD COLUMN IF NOT EXISTS request_id text;
CREATE UNIQUE INDEX IF NOT EXISTS checkpoints_request_id
    ON checkpoints (tenant_id, session_id, request_id)
    WHERE request_id IS NOT NULL;

-- checkpoint_requests is the manual-compaction idempotency ledger. It is
-- deliberately independent of the checkpoints projection: pruning or expiring a
-- projection must not turn the same requestId into a second compaction. The row
-- carries the result a replay returns (seq, accounting, summary identity), so
-- CheckpointByRequest does not depend on the projection still existing.
CREATE TABLE IF NOT EXISTS checkpoint_requests (
    tenant_id      uuid NOT NULL,
    session_id     uuid NOT NULL,
    request_id     text NOT NULL,
    upto_seq       bigint NOT NULL,
    kept_from_seq  bigint NOT NULL DEFAULT 0,
    summary        text NOT NULL DEFAULT '',
    summary_hash   text NOT NULL DEFAULT '',
    tokens_before  bigint NOT NULL DEFAULT 0,
    tokens_after   bigint NOT NULL DEFAULT 0,
    policy_version text NOT NULL DEFAULT '',
    created_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, session_id, request_id)
);

-- compaction_tasks is the in-flight recovery checkpoint of one compaction
-- task, mirroring PI's CompactionCheckpoint phases (select / summarize /
-- retry). It is NOT a projection of the transcript: it never carries a
-- summary, and a finished task is deleted once the compaction event and its
-- checkpoint are durable. The row is what lets a restarted manual compaction
-- re-use the range it pinned instead of selecting a new cut, and what makes a
-- crash after the event commit recoverable without compacting twice.
CREATE TABLE IF NOT EXISTS compaction_tasks (
    tenant_id      uuid NOT NULL,
    session_id     uuid NOT NULL,
    request_id     text NOT NULL,
    phase          text NOT NULL,
    first_kept_seq bigint NOT NULL DEFAULT 0,
    tail_seq       bigint NOT NULL DEFAULT 0,
    tokens_before  bigint NOT NULL DEFAULT 0,
    policy_version text NOT NULL DEFAULT '',
    attempt        integer NOT NULL DEFAULT 0,
    retry_until    timestamptz,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, session_id, request_id),
    CONSTRAINT compaction_tasks_phase_check
        CHECK (phase IN ('select', 'summarize', 'retry')),
    CONSTRAINT compaction_tasks_range_check CHECK (
        (phase = 'select' AND first_kept_seq = 0 AND tail_seq = 0)
        OR (phase IN ('summarize', 'retry') AND first_kept_seq > 0 AND tail_seq >= first_kept_seq)
    ),
    CONSTRAINT compaction_tasks_tokens_check CHECK (tokens_before >= 0 AND attempt >= 0),
    CONSTRAINT compaction_tasks_retry_check CHECK (phase <> 'retry' OR retry_until IS NOT NULL)
);

CREATE INDEX IF NOT EXISTS compaction_tasks_by_session
    ON compaction_tasks (tenant_id, session_id, updated_at DESC);

-- session_checkpoint_policies is the per-session narrowing override of the
-- tenant checkpoint policy. The document is opaque JSON (internal/compaction
-- owns its schema); the effective policy is always the tenant policy narrowed
-- by this document, so a session can never widen a tenant ceiling. revision
-- bumps on every accepted write. This table is a policy input, not a
-- checkpoint: deleting it changes future decisions only and never touches the
-- event log or existing checkpoint projections.
CREATE TABLE IF NOT EXISTS session_checkpoint_policies (
    tenant_id  uuid NOT NULL,
    session_id uuid NOT NULL,
    policy     jsonb NOT NULL DEFAULT '{}'::jsonb,
    revision   bigint NOT NULL DEFAULT 1,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, session_id)
);

CREATE TABLE IF NOT EXISTS submissions (
    tenant_id     uuid NOT NULL,
    request_id    text NOT NULL,
    session_id    uuid NOT NULL,
    submission_id uuid NOT NULL,
    status        text NOT NULL DEFAULT 'pending',
    seq           bigint,
    created_at    timestamptz NOT NULL DEFAULT now(),
    -- requestId idempotency is per session, exactly like the event log's
    -- dedupe scope. A tenant-wide key would let a requestId reused by another
    -- session return the first session's submission/seq (M3).
    PRIMARY KEY (tenant_id, session_id, request_id)
);

CREATE TABLE IF NOT EXISTS tasks (
    tenant_id   uuid NOT NULL,
    session_id  uuid NOT NULL,
    task_id     uuid NOT NULL,
    kind        text NOT NULL,
    state       jsonb NOT NULL DEFAULT '{}'::jsonb,
    restarts    int NOT NULL DEFAULT 0,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, session_id, task_id)
);

-- Durable task state machine (internal/durable). `state` stays the live
-- checkpoint envelope; these columns carry the identity and lifecycle fields
-- the scheduler needs without rewriting the whole JSON document.
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS version  int NOT NULL DEFAULT 1;
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS input    jsonb NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS checkpoint jsonb;
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS outcome  jsonb;
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS status   text NOT NULL DEFAULT 'pending';
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS owner    uuid;
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS started_at timestamptz;
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS ended_at   timestamptz;
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS abort_requested    boolean NOT NULL DEFAULT false;
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS background        boolean NOT NULL DEFAULT false;
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS abandon_on_restart boolean NOT NULL DEFAULT false;

CREATE INDEX IF NOT EXISTS tasks_live ON tasks (tenant_id, session_id, status)
    WHERE status IN ('pending', 'running', 'waiting', 'sleeping', 'completing');

ALTER TABLE submissions ADD COLUMN IF NOT EXISTS type      text;
ALTER TABLE submissions ADD COLUMN IF NOT EXISTS entry_id  bigint;
ALTER TABLE submissions ADD COLUMN IF NOT EXISTS answer_id bigint;
ALTER TABLE submissions ADD COLUMN IF NOT EXISTS reason    text;
ALTER TABLE submissions ADD COLUMN IF NOT EXISTS detail    jsonb;
ALTER TABLE submissions ADD COLUMN IF NOT EXISTS updated_at timestamptz NOT NULL DEFAULT now();

-- The requestId scope moved from (tenant, request_id) to
-- (tenant, session_id, request_id): submissions mirror the event log's
-- per-session idempotency, so the same requestId in two sessions is two
-- submissions. Existing rows are already unique under the new, wider key, so
-- the migration cannot lose or merge data. Idempotent across restarts.
DO $$
DECLARE
    pk_name text;
    pk_def  text;
BEGIN
    SELECT c.conname, pg_get_constraintdef(c.oid)
      INTO pk_name, pk_def
      FROM pg_constraint c
     WHERE c.conrelid = 'submissions'::regclass
       AND c.contype = 'p'
     LIMIT 1;
    IF pk_name IS NOT NULL AND pk_def NOT LIKE '%(tenant_id, session_id, request_id)%' THEN
        EXECUTE format('ALTER TABLE submissions DROP CONSTRAINT %I', pk_name);
        pk_name := NULL;
    END IF;
    IF pk_name IS NULL THEN
        ALTER TABLE submissions
            ADD CONSTRAINT submissions_pkey
            PRIMARY KEY (tenant_id, session_id, request_id);
    END IF;
END
$$;

CREATE INDEX IF NOT EXISTS submissions_by_session ON submissions (tenant_id, session_id, created_at);

CREATE TABLE IF NOT EXISTS blobs (
    tenant_id     uuid NOT NULL,
    blob_id       uuid NOT NULL,
    sha256        bytea NOT NULL,
    size          bigint NOT NULL,
    mime          text NOT NULL,
    storage_kind  smallint NOT NULL,             -- 1=pg_chunked 2=local_cas
    lane_class    smallint NOT NULL,             -- 1=small 2=large
    ref_count     int NOT NULL DEFAULT 0,
    complete      boolean NOT NULL DEFAULT false,
    expires_at    timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, blob_id),
    UNIQUE (tenant_id, sha256)
);

-- Thumbnail lifecycle (change keel-ga §5 blob-lifecycle). thumb_status is
-- none (not an image / not requested), pending (queued), ready (thumb_blob_id
-- points at a blob row of its own) or failed (terminal; no retry storm). The
-- thumbnail bytes are an ordinary blob, so they use the same storage/read path
-- and sharing rules as every other object. thumb_updated_at is audit only.
ALTER TABLE blobs ADD COLUMN IF NOT EXISTS thumb_status text NOT NULL DEFAULT 'none';
ALTER TABLE blobs ADD COLUMN IF NOT EXISTS thumb_blob_id uuid;
ALTER TABLE blobs ADD COLUMN IF NOT EXISTS thumb_updated_at timestamptz;

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint
                   WHERE conname = 'blobs_thumb_status_check'
                     AND conrelid = 'blobs'::regclass) THEN
        ALTER TABLE blobs ADD CONSTRAINT blobs_thumb_status_check
            CHECK (thumb_status IN ('none', 'pending', 'ready', 'failed'));
    END IF;
END
$$;

-- The thumbnailer scans pending rows in creation order; the partial index keeps
-- the scan proportional to the queue, not to the table.
CREATE INDEX IF NOT EXISTS blobs_thumb_pending ON blobs (created_at)
    WHERE thumb_status = 'pending';

-- 64KiB chunks. STORAGE EXTERNAL keeps already-compressed image bytes out of
-- pglz/TOAST compression (the CPU cost buys nothing for PNG/JPEG/WebP).
CREATE TABLE IF NOT EXISTS blob_chunks (
    tenant_id   uuid NOT NULL,
    blob_id     uuid NOT NULL,
    seq         int NOT NULL,
    bytes       bytea NOT NULL,
    PRIMARY KEY (tenant_id, blob_id, seq)
);

ALTER TABLE blob_chunks ALTER COLUMN bytes SET STORAGE EXTERNAL;

-- Refcount bookkeeping is keyed by the owning event so double-increment is
-- impossible (an event can reference a blob once).
CREATE TABLE IF NOT EXISTS blob_refs (
    tenant_id   uuid NOT NULL,
    blob_id     uuid NOT NULL,
    session_id  uuid NOT NULL,
    event_seq   bigint NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, blob_id, session_id, event_seq)
);

-- The FK protects the "reference first, sweep later" direction: the reference
-- INSERT takes a KEY SHARE lock on the blob row, so a sweeper's FOR UPDATE
-- cannot delete the row between the reference insert and the event commit.
-- The opposite interleaving (sweeper already holds the lock, reference INSERT
-- waits on the FK check after the delete commits) is a tolerated race: the store
-- treats SQLSTATE 23503 as "blob already gone" and the event commits with zero
-- refs (see blob_refs.go). ON DELETE CASCADE is the backstop for any delete
-- path that forgets to clear refs first.
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint
                   WHERE conname = 'blob_refs_blob_fk'
                     AND conrelid = 'blob_refs'::regclass) THEN
        ALTER TABLE blob_refs ADD CONSTRAINT blob_refs_blob_fk
            FOREIGN KEY (tenant_id, blob_id)
            REFERENCES blobs (tenant_id, blob_id)
            ON DELETE CASCADE;
    END IF;
END
$$;

-- Identity-document blob references (issue #139). A Project logo or Bot image
-- avatar is held by a row, not by an event, so the event-driven blob_refs table
-- cannot name it. One row pins the blob to one identity resource; the sweeper
-- excludes any blob still named here even when retention set expires_at, and
-- the same transaction that replaces/clears the identity document rewrites or
-- deletes the reference and expires the old blob when it has no other owner.
-- The resource id is text so both Project and Bot handles share the table; the
-- composite FK protects the reference -> blob direction and cascades as the
-- backstop, exactly like blob_refs. resource_type/resource_id deliberately have
-- no bots/projects FK (the type is polymorphic): the DeleteBot/DeleteProject
-- transaction is the invariant owner and must delete this row with the identity
-- row; the foreign key here only guarantees the blob side.
CREATE TABLE IF NOT EXISTS resource_blobs (
    tenant_id     uuid NOT NULL,
    blob_id       uuid NOT NULL,
    resource_type text NOT NULL,
    resource_id   text NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, resource_type, resource_id),
    CONSTRAINT resource_blobs_blob_fk FOREIGN KEY (tenant_id, blob_id)
        REFERENCES blobs (tenant_id, blob_id) ON DELETE CASCADE,
    CONSTRAINT resource_blobs_resource_type_check
        CHECK (resource_type IN ('bot', 'project'))
);

CREATE INDEX IF NOT EXISTS resource_blobs_by_blob
    ON resource_blobs (tenant_id, blob_id);

-- Session listings and quota checks.
CREATE INDEX IF NOT EXISTS sessions_by_tenant ON sessions (tenant_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS blobs_by_expiry ON blobs (expires_at) WHERE ref_count = 0;

-- Wakeup channel for SSE. The payload is "tenant:session:seq"; it is only a
-- hint (the subscriber re-reads events after its cursor), so a dropped
-- notification costs one heartbeat interval, never data.
CREATE OR REPLACE FUNCTION notify_event() RETURNS trigger AS $$
BEGIN
    PERFORM pg_notify('keel_events',
        NEW.tenant_id::text || ':' || NEW.session_id::text || ':' || NEW.seq::text);
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS events_notify ON events;
CREATE TRIGGER events_notify AFTER INSERT ON events
FOR EACH ROW EXECUTE FUNCTION notify_event();

-- --- durable run lifecycle (change: keel-durable-run-lifecycle) ------------
--
-- The legacy per-session runs row is replaced by immutable Run/RunAttempt
-- identities plus a durable session queue and transactionally linearized stop
-- batches. Alpha zero-compatibility: the old shape is renamed out of the way
-- once and its rows migrate into the new tables (see the migration block at the
-- end of this file); no legacy column alias or dual write survives.
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM information_schema.tables
        WHERE table_schema = current_schema() AND table_name = 'runs'
    ) AND NOT EXISTS (
        SELECT 1 FROM information_schema.columns
        WHERE table_schema = current_schema() AND table_name = 'runs' AND column_name = 'run_id'
    ) THEN
        ALTER TABLE runs RENAME TO runs_v1_legacy;
        -- Old index/constraint names are schema-global in PostgreSQL; release
        -- them so the new lifecycle indexes can claim the published names.
        DROP INDEX IF EXISTS runs_claim;
        DROP INDEX IF EXISTS runs_lease_reclaim;
        DROP INDEX IF EXISTS runs_pending_depth;
        DROP INDEX IF EXISTS runs_supervisor;
        DROP INDEX IF EXISTS runs_queued_fifo;
        DROP INDEX IF EXISTS runs_queued_group_fifo;
        DROP INDEX IF EXISTS runs_active_group;
        DROP INDEX IF EXISTS runs_active_tenant;
        IF EXISTS (
            SELECT 1 FROM pg_constraint
            WHERE conname = 'runs_pkey' AND conrelid = 'runs_v1_legacy'::regclass
        ) THEN
            ALTER TABLE runs_v1_legacy RENAME CONSTRAINT runs_pkey TO runs_v1_legacy_pkey;
        END IF;
    END IF;
END
$$;

ALTER TABLE sessions ADD COLUMN IF NOT EXISTS active_task_id uuid;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS head_run_id uuid;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS last_run_id uuid;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS next_run_queue_seq bigint NOT NULL DEFAULT 0;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS lineage_root_run_id uuid;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS spawn_parent_session_id uuid;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS spawn_parent_run_id uuid;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS spawn_root_run_id uuid;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS spawn_state text NOT NULL DEFAULT 'none';

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'sessions_spawn_state_check' AND conrelid = 'sessions'::regclass
    ) THEN
        ALTER TABLE sessions ADD CONSTRAINT sessions_spawn_state_check
            CHECK (spawn_state IN ('none', 'pending', 'consumed', 'canceled'));
    END IF;
END
$$;

CREATE TABLE IF NOT EXISTS runs (
    tenant_id            uuid NOT NULL,
    run_id               uuid NOT NULL,
    session_id           uuid NOT NULL,
    task_id              uuid NOT NULL,
    kind                 text NOT NULL,
    status               text NOT NULL,
    queue_reason         text,
    queue_block_reason   text,
    parent_run_id        uuid,
    root_run_id          uuid NOT NULL,
    created_epoch        bigint NOT NULL,
    start_seq            bigint NOT NULL DEFAULT 0,
    cursor_seq           bigint NOT NULL DEFAULT 0,
    read_watermark       bigint NOT NULL DEFAULT 0,
    pending_input        boolean NOT NULL DEFAULT false,
    attempt_count        int NOT NULL DEFAULT 0,
    group_id             uuid,
    queue_seq            bigint,
    memory_bytes         bigint NOT NULL DEFAULT 0,
    last_error           text,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, run_id),
    FOREIGN KEY (tenant_id, session_id) REFERENCES sessions (tenant_id, session_id),
    CONSTRAINT runs_kind_check CHECK (kind IN
        ('user_turn', 'trigger', 'subagent', 'team', 'compaction', 'migration')),
    CONSTRAINT runs_status_check CHECK (status IN
        ('queued', 'pending', 'running', 'canceling', 'canceled', 'done', 'failed')),
    CONSTRAINT runs_queue_reason_check CHECK
        (queue_reason IS NULL OR queue_reason IN ('session', 'placement', 'spawn')),
    CONSTRAINT runs_queue_status_check CHECK
        ((status = 'queued') = (queue_reason IS NOT NULL)),
    CONSTRAINT runs_queue_block_reason_check CHECK
        (queue_block_reason IS NULL OR queue_block_reason IN
            ('tenant_quota', 'group_concurrency', 'group_memory', 'group_status',
             'placement_unavailable', 'placement_lease_expired', 'placement_lease_held',
             'placement_epoch_mismatch')),
    CONSTRAINT runs_queue_block_status_check CHECK
        (queue_block_reason IS NULL OR (status = 'queued' AND queue_reason = 'placement'))
);

CREATE UNIQUE INDEX IF NOT EXISTS runs_one_active_per_session
    ON runs (tenant_id, session_id)
    WHERE status IN ('pending', 'running', 'canceling');
CREATE INDEX IF NOT EXISTS runs_lineage_root ON runs (tenant_id, root_run_id);
CREATE INDEX IF NOT EXISTS runs_lineage_parent ON runs (tenant_id, parent_run_id)
    WHERE parent_run_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS runs_scope_session ON runs (tenant_id, session_id, status);
CREATE INDEX IF NOT EXISTS runs_task ON runs (tenant_id, task_id, created_at);
CREATE INDEX IF NOT EXISTS runs_active_group ON runs (tenant_id, group_id)
    WHERE group_id IS NOT NULL AND status IN ('pending', 'running', 'canceling');
CREATE INDEX IF NOT EXISTS runs_active_tenant ON runs (tenant_id)
    WHERE status IN ('pending', 'running', 'canceling');
CREATE INDEX IF NOT EXISTS runs_queued_fifo ON runs (tenant_id, group_id, queue_seq)
    WHERE status = 'queued' AND queue_reason = 'placement';

CREATE TABLE IF NOT EXISTS run_attempts (
    tenant_id          uuid NOT NULL,
    attempt_id         uuid NOT NULL,
    run_id             uuid NOT NULL,
    owner              text NOT NULL,
    lease_epoch        bigint NOT NULL,
    status             text NOT NULL,
    lease_until        timestamptz,
    loadout_id         text NOT NULL DEFAULT '',
    loadout_revision   bigint NOT NULL DEFAULT 0,
    loadout_generation bigint NOT NULL DEFAULT 0,
    outcome            text NOT NULL DEFAULT '',
    started_at         timestamptz NOT NULL DEFAULT now(),
    ended_at           timestamptz,
    PRIMARY KEY (tenant_id, attempt_id),
    FOREIGN KEY (tenant_id, run_id) REFERENCES runs (tenant_id, run_id),
    CONSTRAINT run_attempts_status_check CHECK
        (status IN ('running', 'canceling', 'settled', 'canceled', 'abandoned', 'failed'))
);

CREATE UNIQUE INDEX IF NOT EXISTS run_attempts_one_active
    ON run_attempts (tenant_id, run_id)
    WHERE status IN ('running', 'canceling');
CREATE UNIQUE INDEX IF NOT EXISTS run_attempts_lease_epoch
    ON run_attempts (tenant_id, run_id, lease_epoch);
CREATE INDEX IF NOT EXISTS run_attempts_run
    ON run_attempts (tenant_id, run_id, started_at);

CREATE TABLE IF NOT EXISTS session_run_queue (
    tenant_id     uuid NOT NULL,
    session_id    uuid NOT NULL,
    seq           bigint NOT NULL,
    run_id        uuid NOT NULL,
    status        text NOT NULL,
    created_epoch bigint NOT NULL,
    enqueued_at   timestamptz NOT NULL DEFAULT now(),
    promoted_at   timestamptz,
    PRIMARY KEY (tenant_id, session_id, seq),
    UNIQUE (tenant_id, run_id),
    FOREIGN KEY (tenant_id, run_id) REFERENCES runs (tenant_id, run_id),
    FOREIGN KEY (tenant_id, session_id) REFERENCES sessions (tenant_id, session_id),
    CONSTRAINT session_run_queue_status_check CHECK
        (status IN ('queued', 'promoted', 'canceled'))
);

CREATE INDEX IF NOT EXISTS session_run_queue_order
    ON session_run_queue (tenant_id, session_id, seq)
    WHERE status = 'queued';

CREATE TABLE IF NOT EXISTS tenant_stop_epochs (
    tenant_id uuid PRIMARY KEY,
    epoch     bigint NOT NULL DEFAULT 0,
    CONSTRAINT tenant_stop_epochs_epoch_check CHECK (epoch >= 0)
);

INSERT INTO tenant_stop_epochs (tenant_id, epoch)
SELECT tenant_id, 0 FROM tenants
ON CONFLICT (tenant_id) DO NOTHING;

CREATE TABLE IF NOT EXISTS stop_batches (
    tenant_id        uuid NOT NULL,
    stop_id          uuid NOT NULL,
    request_id       text NOT NULL,
    scope_hash       text NOT NULL,
    scope_kind       text NOT NULL,
    scope_run_id     uuid,
    scope_session_id uuid,
    epoch            bigint,
    reason           text NOT NULL DEFAULT '',
    created_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, stop_id),
    UNIQUE (tenant_id, request_id),
    FOREIGN KEY (tenant_id, scope_run_id) REFERENCES runs (tenant_id, run_id),
    FOREIGN KEY (tenant_id, scope_session_id) REFERENCES sessions (tenant_id, session_id),
    CONSTRAINT stop_batches_scope_check CHECK (
        (scope_kind = 'tenant' AND scope_run_id IS NULL AND scope_session_id IS NULL)
        OR (scope_kind IN ('run', 'root_run') AND scope_run_id IS NOT NULL AND scope_session_id IS NULL)
        OR (scope_kind IN ('session', 'session_subtree') AND scope_session_id IS NOT NULL AND scope_run_id IS NULL)
    ),
    CONSTRAINT stop_batches_scope_kind_check CHECK (scope_kind IN
        ('run', 'root_run', 'session', 'session_subtree', 'tenant')),
    CONSTRAINT stop_batches_epoch_check CHECK (epoch IS NULL OR epoch > 0)
);

CREATE UNIQUE INDEX IF NOT EXISTS stop_batches_epoch
    ON stop_batches (tenant_id, epoch) WHERE epoch IS NOT NULL;

CREATE TABLE IF NOT EXISTS run_cancels (
    tenant_id       uuid NOT NULL,
    stop_id         uuid NOT NULL,
    run_id          uuid NOT NULL,
    attempt_id      uuid,
    epoch           bigint NOT NULL,
    status_before   text NOT NULL,
    status_after    text NOT NULL,
    reason          text NOT NULL DEFAULT '',
    requested_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, stop_id, run_id),
    FOREIGN KEY (tenant_id, stop_id) REFERENCES stop_batches (tenant_id, stop_id),
    FOREIGN KEY (tenant_id, run_id) REFERENCES runs (tenant_id, run_id),
    FOREIGN KEY (tenant_id, attempt_id) REFERENCES run_attempts (tenant_id, attempt_id),
    CONSTRAINT run_cancels_before_check CHECK
        (status_before IN ('queued', 'pending', 'running', 'canceling')),
    CONSTRAINT run_cancels_after_check CHECK
        (status_after IN ('canceling', 'canceled'))
);

CREATE INDEX IF NOT EXISTS run_cancels_run ON run_cancels (tenant_id, run_id);

CREATE TABLE IF NOT EXISTS cu_action_ledger (
    tenant_id           uuid NOT NULL,
    task_id             uuid NOT NULL,
    logical_action_id   text NOT NULL,
    idempotency_key     text NOT NULL,
    run_id              uuid,
    attempt_id          uuid,
    owner               text NOT NULL DEFAULT '',
    owner_epoch         bigint NOT NULL DEFAULT 0,
    owner_lease_until   timestamptz,
    state               text NOT NULL,
    command_fingerprint text NOT NULL DEFAULT '',
    result_payload      text NOT NULL DEFAULT '',
    failure_payload     text NOT NULL DEFAULT '',
    resend_count        int NOT NULL DEFAULT 0,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, task_id, logical_action_id),
    UNIQUE (tenant_id, idempotency_key),
    CONSTRAINT cu_action_ledger_key_len_check CHECK (char_length(idempotency_key) <= 200),
    CONSTRAINT cu_action_ledger_resend_check CHECK (resend_count >= 0 AND resend_count <= 1),
    CONSTRAINT cu_action_ledger_result_check CHECK
        ((state = 'succeeded' AND result_payload <> '') OR (state <> 'succeeded' AND result_payload = '')),
    CONSTRAINT cu_action_ledger_failure_check CHECK
        ((state = 'failed' AND failure_payload <> '') OR (state <> 'failed' AND failure_payload = '')),
    CONSTRAINT cu_action_ledger_owner_lease_check CHECK
        (state NOT IN ('prepared', 'dispatched') OR owner_lease_until IS NOT NULL),
    CONSTRAINT cu_action_ledger_state_check CHECK
        (state IN ('prepared', 'dispatched', 'succeeded', 'failed', 'unknown'))
);

-- Bash background jobs (change keel-harness-v2, W2.2). The job itself is an
-- in-process goroutine plus its own gbash session; this table is the durable
-- fact a status query, a restart and the UI read. A restart cannot re-attach
-- the goroutine (it died with the process), so recovery converges every
-- running row to a terminal state with a reason. Output stays readable through
-- the blob references and the bounded head/tail snapshot.
CREATE TABLE IF NOT EXISTS bash_jobs (
    tenant_id        uuid NOT NULL,
    job_id           uuid NOT NULL,
    session_id       uuid,
    group_key        text NOT NULL DEFAULT '',
    command          text NOT NULL,
    cwd              text NOT NULL DEFAULT '',
    status           text NOT NULL,             -- running|exited|interrupted|canceled|failed
    exit_code        int,
    stdout_blob_id   uuid,
    stderr_blob_id   uuid,
    stdout_bytes     bigint NOT NULL DEFAULT 0,
    stderr_bytes     bigint NOT NULL DEFAULT 0,
    stdout_head      text NOT NULL DEFAULT '',
    stdout_tail      text NOT NULL DEFAULT '',
    stderr_head      text NOT NULL DEFAULT '',
    stderr_tail      text NOT NULL DEFAULT '',
    output_truncated boolean NOT NULL DEFAULT false,
    reason           text NOT NULL DEFAULT '',
    created_at       timestamptz NOT NULL DEFAULT now(),
    started_at       timestamptz NOT NULL DEFAULT now(),
    finished_at      timestamptz,
    PRIMARY KEY (tenant_id, job_id)
);

CREATE INDEX IF NOT EXISTS bash_jobs_running
    ON bash_jobs (tenant_id, status) WHERE status = 'running';
CREATE INDEX IF NOT EXISTS bash_jobs_session
    ON bash_jobs (tenant_id, session_id);
CREATE INDEX IF NOT EXISTS bash_jobs_created
    ON bash_jobs (tenant_id, created_at DESC);

-- Usage ledger: one row per provider request. request_id is generated by the
-- runner before the request is sent and persisted in the request metadata
-- event, so a replay reuses it and the ledger stays exactly-once. seq records
-- the event sequence that carried the request metadata (useful for audit but
-- not the identity: one seq can start several provider requests, e.g. the main
-- turn plus a compaction summary). There are deliberately no price columns:
-- prices live in contracts, the runtime only records objective token counts.
-- status is 'settled' for provider-reported usage and 'unaccounted' for a
-- request that may have been billed but whose usage was lost; an unaccounted
-- row is upgraded in place when the usage is recovered.
CREATE TABLE IF NOT EXISTS usage_ledger (
    tenant_id          uuid NOT NULL,
    session_id         uuid NOT NULL,
    request_id         text NOT NULL,
    seq                bigint NOT NULL,
    provider           text NOT NULL DEFAULT '',
    model              text NOT NULL DEFAULT '',
    input_tokens       bigint NOT NULL DEFAULT 0,
    output_tokens      bigint NOT NULL DEFAULT 0,
    cache_read_tokens  bigint NOT NULL DEFAULT 0,
    cache_write_tokens bigint NOT NULL DEFAULT 0,
    reasoning_tokens   bigint NOT NULL DEFAULT 0,
    status             text NOT NULL DEFAULT 'settled',
    created_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT usage_ledger_request_pkey PRIMARY KEY (tenant_id, session_id, request_id),
    CONSTRAINT usage_ledger_status_check CHECK (status IN ('settled', 'unaccounted')),
    CONSTRAINT usage_ledger_tokens_check CHECK (
        input_tokens >= 0 AND output_tokens >= 0 AND cache_read_tokens >= 0
        AND cache_write_tokens >= 0 AND reasoning_tokens >= 0
    )
);

-- Idempotent migration from the unreleased seq-keyed shape. The table had no
-- production writer, but developer databases and tests may already contain it.
ALTER TABLE usage_ledger ADD COLUMN IF NOT EXISTS request_id text;
ALTER TABLE usage_ledger ADD COLUMN IF NOT EXISTS status text NOT NULL DEFAULT 'settled';
UPDATE usage_ledger
SET request_id = 'legacy-' || tenant_id::text || '-' || session_id::text || '-' || seq::text
WHERE request_id IS NULL;
ALTER TABLE usage_ledger ALTER COLUMN request_id SET NOT NULL;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'usage_ledger'::regclass
          AND conname = 'usage_ledger_pkey'
          AND pg_get_constraintdef(oid) LIKE '%(tenant_id, session_id, seq)%'
    ) THEN
        ALTER TABLE usage_ledger DROP CONSTRAINT usage_ledger_pkey;
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'usage_ledger'::regclass
          AND conname = 'usage_ledger_request_pkey'
    ) THEN
        ALTER TABLE usage_ledger
            ADD CONSTRAINT usage_ledger_request_pkey
            PRIMARY KEY (tenant_id, session_id, request_id);
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'usage_ledger'::regclass
          AND conname = 'usage_ledger_status_check'
    ) THEN
        ALTER TABLE usage_ledger
            ADD CONSTRAINT usage_ledger_status_check
            CHECK (status IN ('settled', 'unaccounted'));
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'usage_ledger'::regclass
          AND conname = 'usage_ledger_tokens_check'
    ) THEN
        ALTER TABLE usage_ledger
            ADD CONSTRAINT usage_ledger_tokens_check
            CHECK (
                input_tokens >= 0 AND output_tokens >= 0 AND cache_read_tokens >= 0
                AND cache_write_tokens >= 0 AND reasoning_tokens >= 0
            );
    END IF;
END
$$;

CREATE INDEX IF NOT EXISTS usage_ledger_by_tenant_time
    ON usage_ledger (tenant_id, created_at DESC);
CREATE INDEX IF NOT EXISTS usage_ledger_by_session_seq
    ON usage_ledger (tenant_id, session_id, seq);
-- MCP OAuth (internal/mcp/oauth). Pending rows are the browser step of one
-- sign-in: PKCE verifier, redirect URI, and expiry. They are consumed exactly
-- once, so a replayed authorization response cannot exchange a code twice.
CREATE TABLE IF NOT EXISTS mcp_oauth_pending (
    tenant_id         uuid NOT NULL,
    server            text NOT NULL,
    state             text NOT NULL,
    code_verifier     text NOT NULL,
    redirect_uri      text NOT NULL,
    authorization_url text NOT NULL,
    scopes            text,
    expires_at        timestamptz NOT NULL,
    consumed_at       timestamptz,
    created_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, server, state)
);

-- The callback route of the browser redirect cannot carry X-Tenant-ID, so a
-- state (32 random bytes) is the capability that finds its pending row.
CREATE UNIQUE INDEX IF NOT EXISTS mcp_oauth_pending_state ON mcp_oauth_pending (state);

-- At most one active browser step per server. Concurrent sign-in starts are
-- also serialized by a transaction advisory lock; this index is the backstop.
-- Leftover duplicates (from before this index existed) are consumed first.
UPDATE mcp_oauth_pending p SET consumed_at = now()
WHERE p.consumed_at IS NULL AND EXISTS (
    SELECT 1 FROM mcp_oauth_pending q
    WHERE q.tenant_id = p.tenant_id AND q.server = p.server AND q.consumed_at IS NULL
      AND (q.created_at, q.state) > (p.created_at, p.state)
);
CREATE UNIQUE INDEX IF NOT EXISTS mcp_oauth_pending_one_active
    ON mcp_oauth_pending (tenant_id, server)
    WHERE consumed_at IS NULL;
CREATE INDEX IF NOT EXISTS mcp_oauth_pending_active
    ON mcp_oauth_pending (tenant_id, server, expires_at DESC)
    WHERE consumed_at IS NULL;

-- Tenant model settings (change keel-model-settings): one row per tenant holds
-- the accepted models-document override; the history table is the append-only
-- audit of every accepted transition (source 'stored' for a write,
-- 'deployment' for the reset that cleared the override). The revision is the
-- change identity clients compare and it never decreases: it is derived over
-- both tables, so a cleared override still advances it. No foreign key ties the
-- rows to `tenants`: the settings belong to the tenant the session names, and a
-- deployment that never created a tenants row still has settings.
CREATE TABLE IF NOT EXISTS model_settings (
    tenant_id  uuid PRIMARY KEY,
    revision   bigint NOT NULL,
    document   jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- document is NULL for a reset row: at that revision the override was cleared
-- and the deployment document applies again. The removed override stays
-- readable in the previous history row, so the chain reconstructs every state.
CREATE TABLE IF NOT EXISTS model_settings_history (
    tenant_id  uuid NOT NULL,
    revision   bigint NOT NULL,
    document   jsonb,
    source     text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, revision)
);

-- Tenant secrets (change keel-model-settings, 密钥管理): named credentials a
-- tenant's model configuration references with `secret:NAME`. ciphertext is
-- AES-256-GCM (the same store.SecretBox envelope as MCP OAuth, keyed by
-- KEEL_SECRET_KEY and bound to (tenant, name) as additional authenticated
-- data); the plaintext never appears in a column, a response, a log or an
-- error. A deployment without KEEL_SECRET_KEY has no secret storage at all:
-- nothing is ever written in plaintext as a fallback.
CREATE TABLE IF NOT EXISTS tenant_secrets (
    tenant_id  uuid NOT NULL,
    name       text NOT NULL,
    ciphertext bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, name)
);

-- Additive (change keel-model-catalog A): the masked preview a settings list
-- renders next to a credential name. It is computed at write time by
-- store.SecretPreview (first6 + "…" + last6 for values longer than 18 runes,
-- a fixed mask otherwise) and carries no length, full value or hash. NULL means
-- the row predates this column; a reader shows "已保存" instead of inventing a
-- preview. ADD COLUMN IF NOT EXISTS keeps the migration idempotent on both a
-- fresh database and an existing one.
ALTER TABLE tenant_secrets ADD COLUMN IF NOT EXISTS preview text;

-- Encrypted OAuth state: client registration, tokens, PKCE verifier, discovery.
-- payload is AES-256-GCM ciphertext (nonce prepended); the key comes from
-- KEEL_SECRET_KEY and is never stored next to the row. scopes and expires_at
-- are plaintext for operators; both are derived from the encrypted document.
CREATE TABLE IF NOT EXISTS mcp_oauth_credentials (
    tenant_id  uuid NOT NULL,
    server     text NOT NULL,
    payload    bytea NOT NULL,
    scopes     text,
    expires_at timestamptz,
    version    int NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, server)
);


-- Plugin inventory (change keel-plugin-core; tenant-scoped by keel-creation):
-- one row per (tenant, plugin id). User-created/installed plugin state belongs
-- to the tenant that installed it; bundled plugins are seeded per tenant, so a
-- single-tenant deployment is still exactly one tenant and there is no
-- deployment-level second write path. path is always inside the managed
-- plugins root; a row whose package is missing or invalid keeps its state so
-- the reason is visible instead of the plugin silently disappearing.
CREATE TABLE IF NOT EXISTS plugins (
    tenant_id    uuid NOT NULL,
    id           text NOT NULL,
    version      text NOT NULL,
    kind         text NOT NULL,
    state        text NOT NULL DEFAULT 'installed',
    bundled      boolean NOT NULL DEFAULT false,
    source       jsonb NOT NULL DEFAULT '{}'::jsonb,
    manifest     jsonb NOT NULL DEFAULT '{}'::jsonb,
    content_hash text NOT NULL DEFAULT '',
    path         text NOT NULL DEFAULT '',
    diagnostics  jsonb NOT NULL DEFAULT '[]'::jsonb,
    installed_at timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    enabled_at   timestamptz,
    disabled_at  timestamptz,
    PRIMARY KEY (tenant_id, id)
);

-- Plugin lifecycle audit: one row per state-changing action (install / enable /
-- disable / uninstall / update) and per refused action, written before the HTTP
-- response. audit_id is the keyset cursor of GET /v1/plugins/audit: it orders
-- identically to ts and never repeats. tenant_id is NOT NULL: every row names
-- the tenant whose lifecycle it describes, including boot/discovery rows (the
-- manager is bound to one tenant).
CREATE TABLE IF NOT EXISTS plugin_audit (
    audit_id  bigserial PRIMARY KEY,
    ts        timestamptz NOT NULL DEFAULT now(),
    tenant_id uuid NOT NULL,
    actor     text NOT NULL DEFAULT '',
    plugin_id text NOT NULL,
    version   text NOT NULL DEFAULT '',
    action    text NOT NULL,
    result    text NOT NULL,
    detail    jsonb NOT NULL DEFAULT '{}'::jsonb
);

CREATE INDEX IF NOT EXISTS plugin_audit_tenant ON plugin_audit (tenant_id, audit_id);
CREATE INDEX IF NOT EXISTS plugin_audit_plugin ON plugin_audit (plugin_id, audit_id);

-- Plugin platform storage (change keel-plugin-split). The platform owns one
-- tenant-scoped surface for every plugin: opaque state keys, one opaque JSON
-- configuration document and the dependency status the host computed at the
-- last assembly. The inventory row remains `plugins` above. Board and
-- superagent own independent storage namespaces (internal/pluginstorage); their
-- domain tables are not part of this catalog, and no other plugin adds a schema
-- of its own. There is no SQLite adapter here: the pluginstore.Store interface
-- is the adapter boundary.
CREATE TABLE IF NOT EXISTS plugin_state (
    tenant_id  uuid NOT NULL,
    plugin_id  text NOT NULL,
    key        text NOT NULL,
    value      text NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, plugin_id, key)
);

CREATE TABLE IF NOT EXISTS plugin_config (
    tenant_id  uuid NOT NULL,
    plugin_id  text NOT NULL,
    document   jsonb NOT NULL DEFAULT '{}'::jsonb,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, plugin_id)
);

CREATE TABLE IF NOT EXISTS plugin_dependency (
    tenant_id  uuid NOT NULL,
    plugin_id  text NOT NULL,
    requires   jsonb NOT NULL DEFAULT '[]'::jsonb,
    state      text NOT NULL,
    reason     text NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, plugin_id)
);

CREATE INDEX IF NOT EXISTS plugin_dependency_state ON plugin_dependency (tenant_id, state);

-- Durable plugin action tasks (change keel-plugin-runtime, capability
-- plugin-action-tasks). One row per logical mutating plugin call; the state
-- machine is pending -> running (leased) -> succeeded | failed | unknown.
-- Enqueue is idempotent by the unique (tenant, plugin, method, idempotency_key)
-- and a payload fingerprint: reusing a key for a different payload is a typed
-- conflict, never a replayed success. PostgreSQL claims with FOR UPDATE SKIP
-- LOCKED; SQLite claims under BEGIN IMMEDIATE (tenant schema v15).
CREATE TABLE IF NOT EXISTS plugin_action_tasks (
    id               uuid PRIMARY KEY,
    tenant_id        uuid NOT NULL,
    plugin_id        text NOT NULL,
    method           text NOT NULL,
    capability       text NOT NULL DEFAULT '',
    idempotency_key  text NOT NULL,
    payload          jsonb NOT NULL DEFAULT '{}'::jsonb,
    payload_sha256   text NOT NULL,
    retry_safe       boolean NOT NULL DEFAULT false,
    state            text NOT NULL DEFAULT 'pending'
                     CHECK (state IN ('pending', 'running', 'succeeded', 'failed', 'unknown')),
    attempts         int NOT NULL DEFAULT 0,
    lease_owner      text,
    lease_expires_at timestamptz,
    result           jsonb,
    error_code       text NOT NULL DEFAULT '',
    error_message    text NOT NULL DEFAULT '',
    previous_owner   text NOT NULL DEFAULT '',
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    settled_at       timestamptz,
    UNIQUE (tenant_id, plugin_id, method, idempotency_key)
);

CREATE INDEX IF NOT EXISTS plugin_action_tasks_claim
    ON plugin_action_tasks (tenant_id, state, created_at, id);
CREATE INDEX IF NOT EXISTS plugin_action_tasks_lease
    ON plugin_action_tasks (tenant_id, state, lease_expires_at);

-- Compatibility for the pre-keel-creation shape. The schema only makes the new
-- columns addressable: it must not assign a tenant to an old deployment-level
-- row (only the serving process knows that tenant) and it must not retire audit
-- history. Store.Migrate adopts the rows to Config.PluginTenant when one is
-- configured; a store opened without a tenant leaves old NULL rows inert (new
-- manager reads are tenant-scoped) and refuses only when it is asked to manage
-- plugin state.
DO $$
DECLARE
    pk_def text;
BEGIN
    IF to_regclass('public.plugins') IS NOT NULL THEN
        IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                        WHERE table_schema = 'public' AND table_name = 'plugins'
                          AND column_name = 'tenant_id') THEN
            ALTER TABLE public.plugins ADD COLUMN tenant_id uuid;
        END IF;
        SELECT pg_get_constraintdef(oid) INTO pk_def
          FROM pg_constraint
         WHERE conrelid = 'public.plugins'::regclass AND contype = 'p';
        -- The old id-only primary key would collide the same plugin across
        -- tenants. Replace it with a tenant-scoped unique index (NULL rows stay
        -- distinct until adoption) so ON CONFLICT (tenant_id,id) works.
        IF pk_def IS NULL OR pk_def NOT LIKE '%tenant_id%' THEN
            ALTER TABLE public.plugins DROP CONSTRAINT IF EXISTS plugins_pkey;
            CREATE UNIQUE INDEX IF NOT EXISTS plugins_tenant_id_uidx ON public.plugins (tenant_id, id);
        END IF;
    END IF;
    IF to_regclass('public.plugin_audit') IS NOT NULL THEN
        IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                        WHERE table_schema = 'public' AND table_name = 'plugin_audit'
                          AND column_name = 'tenant_id') THEN
            ALTER TABLE public.plugin_audit ADD COLUMN tenant_id uuid;
        END IF;
    END IF;
END
$$;

-- MCP App audit (change feat-mcp-apps-events, P3.7): one row per bridged app
-- action and per refusal (document fetch/validation, tools/call,
-- resources/read, ui/message, ui/open-link, permission decisions, protocol
-- violations). detail is a bounded, identifier-only summary: message bodies,
-- credentials, tokens and full URL query strings MUST NOT enter this table
-- (spec「安全、同意与审计」). audit_id is the keyset cursor of
-- GET /v1/mcp/apps/audit.
CREATE TABLE IF NOT EXISTS mcp_app_audit (
    audit_id   bigserial PRIMARY KEY,
    ts         timestamptz NOT NULL DEFAULT now(),
    tenant_id  uuid,
    session_id uuid,
    server     text NOT NULL DEFAULT '',
    app_id     text NOT NULL DEFAULT '',
    action     text NOT NULL,
    result     text NOT NULL,
    detail     text NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS mcp_app_audit_tenant ON mcp_app_audit (tenant_id, audit_id);
CREATE INDEX IF NOT EXISTS mcp_app_audit_app ON mcp_app_audit (app_id, audit_id);

-- MCP app model context (change feat-mcp-apps-events, P5.5). One overwrite-only
-- row per (tenant, session, app): ui/update-model-context replaces the previous
-- value, and the next attempt merges it into the prompt as <mcp_app_context>.
-- Deliberately NOT an event: app context is not a session fact, it has no
-- replay semantics and no run may depend on a historical version (design §3.6.3,
-- §7-R5 explicitly rejects the ledger approach).
CREATE TABLE IF NOT EXISTS mcp_app_contexts (
    tenant_id  uuid NOT NULL,
    session_id uuid NOT NULL,
    app_id     text NOT NULL,
    content    jsonb,
    structured jsonb,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, session_id, app_id)
);

CREATE INDEX IF NOT EXISTS mcp_app_contexts_session
    ON mcp_app_contexts (tenant_id, session_id, updated_at);

-- --- retired product tables (change keel-bot-identity-access, A4.2b) --------
--
-- The Agent registry, its team document and the tenant api_keys credential are
-- retired. Alpha zero compatibility (L19): the product only reads bots /
-- team_bots / bot_api_keys, so the old tables are removed instead of being kept
-- as a second truth.
--
-- Policy at startup (this migration IS the startup path):
--   * an empty leftover table is dropped (no data is lost);
--   * a table that still holds rows refuses the migration with a rebuild
--     instruction, so a process can never start half-migrated and silently
--     ignore the operator's data. Deployments were told the upgrade is a
--     rebuild; a backup is the operator's responsibility.
-- No compatibility view, no dual read and no data backfill is written.
DO $$
BEGIN
    IF to_regclass('public.agents') IS NOT NULL THEN
        IF EXISTS (SELECT 1 FROM public.agents) THEN
            RAISE EXCEPTION 'agents: the legacy agent registry still holds rows; this build has no migration path. Back up the database, drop the agents/agent_teams/api_keys tables (or recreate the database) and re-create Bots/TeamBots through /v1/bots and /v1/team-bots';
        END IF;
        DROP TABLE public.agents CASCADE;
    END IF;
    IF to_regclass('public.agent_teams') IS NOT NULL THEN
        IF EXISTS (SELECT 1 FROM public.agent_teams) THEN
            RAISE EXCEPTION 'agent_teams: the legacy agent-team table still holds rows; this build has no migration path. Back up the database, drop the agents/agent_teams/api_keys tables (or recreate the database) and re-create Bots/TeamBots through /v1/bots and /v1/team-bots';
        END IF;
        DROP TABLE public.agent_teams CASCADE;
    END IF;
    IF to_regclass('public.api_keys') IS NOT NULL THEN
        IF EXISTS (SELECT 1 FROM public.api_keys) THEN
            RAISE EXCEPTION 'api_keys: the legacy tenant key table still holds rows; this build has no migration path. Back up the database, drop the agents/agent_teams/api_keys tables (or recreate the database) and authenticate with account passwords or Bot keys (bot_api_keys) instead';
        END IF;
        DROP TABLE public.api_keys CASCADE;
    END IF;
END
$$;

-- Per-tenant quota row. The run-concurrency and admitted-event budgets live in
-- the tenant configuration document (host.QuotaConfig, one vocabulary the admin
-- API writes); these columns are the dimensions the process edge enforces
-- before a request reaches a session: concurrent streams, outbound bytes per
-- second and the storage ceiling. Zero means unlimited for every column.
ALTER TABLE tenants ADD COLUMN IF NOT EXISTS quota_streams int NOT NULL DEFAULT 20;
ALTER TABLE tenants ADD COLUMN IF NOT EXISTS quota_bytes_per_sec bigint NOT NULL DEFAULT 0;
ALTER TABLE tenants ADD COLUMN IF NOT EXISTS quota_storage_bytes bigint NOT NULL DEFAULT 0;

-- Objective usage facts that are not provider token counts (spec: tenancy-
-- quotas / 计量事件). Token accounting has exactly one home — usage_ledger
-- above — and is never duplicated here; this table carries the byte dimensions
-- the ledger has no column for:
--
--   image_bytes   bytes of an image blob a tenant stored (upload completion);
--   storage_bytes bytes of any blob a tenant stored (upload completion).
--
-- dedupe_key makes recording idempotent: one row per (tenant, kind, blob).
-- There is deliberately no price, amount or currency column: prices live in
-- contracts, the runtime records objective quantities only.
CREATE TABLE IF NOT EXISTS tenant_usage (
    usage_id    bigserial PRIMARY KEY,
    tenant_id   uuid NOT NULL,
    kind        text NOT NULL,
    quantity    bigint NOT NULL,
    source      text NOT NULL DEFAULT '',
    session_id  uuid,
    blob_id     uuid,
    dedupe_key  text,
    recorded_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT tenant_usage_kind_check CHECK (kind IN ('image_bytes', 'storage_bytes')),
    CONSTRAINT tenant_usage_quantity_check CHECK (quantity >= 0)
);

CREATE UNIQUE INDEX IF NOT EXISTS tenant_usage_dedupe
    ON tenant_usage (tenant_id, kind, dedupe_key)
    WHERE dedupe_key IS NOT NULL;
CREATE INDEX IF NOT EXISTS tenant_usage_by_tenant_time
    ON tenant_usage (tenant_id, recorded_at DESC);
CREATE INDEX IF NOT EXISTS tenant_usage_by_kind
    ON tenant_usage (tenant_id, kind, recorded_at DESC);

-- --- task-log (change keel-harness-v2, spec task-log) -----------------------
--
-- Two read models, one truth. task_cards is the current state of a card and
-- task_events is the materialized projection of the six task.* ledger kinds;
-- both are rebuilt from the session ledger by internal/tasklog and neither is a
-- second source of truth (spec: 任务事件是账本投影). Writes go through the
-- ledger first: the projection is repaired from the log, never edited by hand.
--
-- The dependency tables (tasks/submissions) above are the durable state machine
-- of internal/durable and are unrelated: a "task card" is memory, a durable
-- "task" is scheduling bookkeeping.
CREATE TABLE IF NOT EXISTS task_cards (
    tenant_id      uuid NOT NULL,
    session_id     uuid NOT NULL,
    task_id        uuid NOT NULL,
    parent_task_id uuid,
    title          text NOT NULL DEFAULT '',
    status         text NOT NULL DEFAULT 'open',
    origin         text NOT NULL DEFAULT 'session',
    origin_seq     bigint NOT NULL DEFAULT 0,
    created_seq    bigint NOT NULL DEFAULT 0,
    updated_seq    bigint NOT NULL DEFAULT 0,
    closed_seq     bigint NOT NULL DEFAULT 0,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, session_id, task_id)
);

-- A task id is a tenant-wide handle (parentTaskId resolves across sessions), so
-- it is unique per tenant, not merely per session.
CREATE UNIQUE INDEX IF NOT EXISTS task_cards_tenant_task ON task_cards (tenant_id, task_id);
CREATE INDEX IF NOT EXISTS task_cards_parent ON task_cards (tenant_id, parent_task_id);
CREATE INDEX IF NOT EXISTS task_cards_session
    ON task_cards (tenant_id, session_id, updated_at DESC);

-- Durable Task identity (change keel-durable-run-lifecycle): new task ids are
-- minted, never derived from session/run/request ids. Idempotent creation uses
-- the caller key (written to task_cards and the task.created payload); the
-- session's initial card is one partial unique row, with the ledger key
-- <session>:init providing the cross-process winner.
ALTER TABLE task_cards ADD COLUMN IF NOT EXISTS idempotency_key text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX IF NOT EXISTS task_cards_session_idempotent
    ON task_cards (tenant_id, session_id, idempotency_key)
    WHERE idempotency_key <> '';
CREATE UNIQUE INDEX IF NOT EXISTS task_cards_one_initial
    ON task_cards (tenant_id, session_id)
    WHERE origin = 'session' AND parent_task_id IS NULL;

CREATE TABLE IF NOT EXISTS task_events (
    tenant_id  uuid NOT NULL,
    session_id uuid NOT NULL,
    seq        bigint NOT NULL,
    task_id    uuid NOT NULL,
    kind       text NOT NULL,
    payload    jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, session_id, seq)
);

CREATE INDEX IF NOT EXISTS task_events_task ON task_events (tenant_id, task_id, seq);

-- Approval provenance (change keel-harness-v2, W2.5): who answered an approval
-- question, from which channel, and whether the answer stayed inside the
-- declared answer space. The decision lifecycle itself lives in the decision
-- primitive (tasks rows); this table is the audit projection the HTTP answer
-- route and the approve tool write, so "who approved this, and how" is a
-- queryable fact instead of log archaeology.
CREATE TABLE IF NOT EXISTS approval_provenance (
    tenant_id    uuid NOT NULL,
    session_id   uuid NOT NULL,
    decision_id  uuid NOT NULL,
    kind         text NOT NULL,
    mode         text NOT NULL,
    status       text NOT NULL,
    option_id    text NOT NULL DEFAULT '',
    answer_text  text NOT NULL DEFAULT '',
    validated    boolean NOT NULL DEFAULT false,
    escape       boolean NOT NULL DEFAULT false,
    actor        text NOT NULL DEFAULT '',
    channel      text NOT NULL DEFAULT '',
    context      jsonb NOT NULL DEFAULT '{}'::jsonb,
    opened_at    timestamptz,
    delivered_at timestamptz,
    answered_at  timestamptz,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, session_id, decision_id),
    CONSTRAINT approval_provenance_status_check
        CHECK (status IN ('open', 'answered', 'timed_out', 'cancelled'))
);

CREATE INDEX IF NOT EXISTS approval_provenance_by_session
    ON approval_provenance (tenant_id, session_id, updated_at DESC);

-- Durable Run/Attempt attribution for decisions (change
-- keel-durable-run-lifecycle). Historical rows stay nullable; post-migration
-- writes carry run_id so a stop can cancel only target Run approvals.
-- run_id/attempt_id are historical value references (no FK): retention may clean
-- the Run while provenance follows its own ledger retention policy.
ALTER TABLE approval_provenance ADD COLUMN IF NOT EXISTS run_id uuid;
ALTER TABLE approval_provenance ADD COLUMN IF NOT EXISTS attempt_id uuid;
ALTER TABLE approval_provenance ADD COLUMN IF NOT EXISTS closed_reason text NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS approval_provenance_by_run
    ON approval_provenance (tenant_id, run_id)
    WHERE run_id IS NOT NULL;

-- Notifications (change keel-harness-v2, W2.5): the durable row behind the
-- `notify` aggregate tool. `notification.ack` and `notification.push_sent` are
-- the event-ized facts; this row carries the consumer set and the one fallback
-- push. Consumption tokens are stored only as SHA-256 hashes (the raw token is
-- returned once, by the push that minted it), and push_attempted_at is the
-- compare-and-set that makes "push once" survive restarts.
CREATE TABLE IF NOT EXISTS notifications (
    tenant_id         uuid NOT NULL,
    notification_id   uuid NOT NULL,
    session_id        uuid NOT NULL,
    title             text NOT NULL DEFAULT '',
    body              text NOT NULL,
    status            text NOT NULL DEFAULT 'created',
    created_at        timestamptz NOT NULL,
    deadline          timestamptz NOT NULL,
    consumers         jsonb NOT NULL DEFAULT '[]'::jsonb,
    push_attempted_at timestamptz,
    push              jsonb,
    updated_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, notification_id),
    CONSTRAINT notifications_status_check
        CHECK (status IN ('created', 'delivered', 'consumed'))
);

CREATE INDEX IF NOT EXISTS notifications_by_session
    ON notifications (tenant_id, session_id, created_at DESC);
CREATE INDEX IF NOT EXISTS notifications_due
    ON notifications (deadline)
    WHERE status <> 'consumed' AND push_attempted_at IS NULL;

-- Notification delivery devices (change keel-notify-devices, #349 stage 1):
-- the durable Web Push subscription plane behind
-- GET/POST /v1/notifications/devices. It is deliberately not the `devices`
-- table: that one is the SSH transport target for sandboxes, and mixing the
-- two identities would make "this browser" and "this host" the same row.
--
-- (tenant_id, device_id) is one browser installation. (tenant_id, endpoint) is
-- unique because the browser push subscription is the physical delivery
-- channel: a different account logging in on the same profile rebinds that row
-- to the newest subscriber, so account A's notifications cannot be pushed to a
-- browser now owned by account B.
--
-- endpoint/p256dh/auth are capability material: they are stored because
-- delivery needs them, and no HTTP response returns them (only the endpoint
-- host is projected). disabled_at IS NULL means active; the CHECK keeps the
-- reason empty exactly when the row is active.
CREATE TABLE IF NOT EXISTS notification_devices (
    tenant_id       uuid NOT NULL,
    account_id      uuid NOT NULL,
    device_id       text NOT NULL,
    platform        text NOT NULL DEFAULT 'web',
    endpoint        text NOT NULL,
    p256dh          text NOT NULL,
    auth            text NOT NULL,
    user_agent      text NOT NULL DEFAULT '',
    label           text NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now(),
    last_seen_at    timestamptz NOT NULL DEFAULT now(),
    disabled_at     timestamptz,
    disabled_reason text NOT NULL DEFAULT '',
    PRIMARY KEY (tenant_id, device_id),
    CONSTRAINT notification_devices_platform_check
        CHECK (platform IN ('web','macos','windows','ios','android','other')),
    CONSTRAINT notification_devices_disabled_check
        CHECK ((disabled_at IS NULL) = (disabled_reason = ''))
);

CREATE UNIQUE INDEX IF NOT EXISTS notification_devices_by_endpoint
    ON notification_devices (tenant_id, endpoint);
CREATE INDEX IF NOT EXISTS notification_devices_by_account
    ON notification_devices (tenant_id, account_id, created_at DESC, device_id DESC);
CREATE INDEX IF NOT EXISTS notification_devices_active
    ON notification_devices (tenant_id, account_id)
    WHERE disabled_at IS NULL;

-- --- file-plugin (change keel-harness-v2, W2.3) -----------------------------
--
-- The session's file view. file_manifest is the per-session path → content-hash
-- projection (the bytes live in layerfs/blobs; this row is the mount and the
-- cas precondition); session_snapshot records the tree hash captured at a seq,
-- so a fork/rollback can materialize the prefix. internal/fileplugin owns the
-- reads/writes; the DDL lives here because internal/store is the migration owner.
CREATE TABLE IF NOT EXISTS file_manifest (
    tenant_id    uuid NOT NULL,
    session_id   uuid NOT NULL,
    path         text NOT NULL,
    hash         text NOT NULL,
    mode         integer NOT NULL DEFAULT 420,
    size         bigint NOT NULL DEFAULT 0,
    updated_seq  bigint NOT NULL,
    last_task_id text,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, session_id, path)
);

CREATE INDEX IF NOT EXISTS file_manifest_by_hash
    ON file_manifest (tenant_id, hash);

CREATE TABLE IF NOT EXISTS session_snapshot (
    tenant_id  uuid NOT NULL,
    session_id uuid NOT NULL,
    seq        bigint NOT NULL,
    tree_hash  text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, session_id, seq)
);

-- --- placement (change keel-harness-v2, W2.1) -------------------------------
--
-- A Group is the harness's placement and collaboration unit: one worker process
-- holds it (one group per worker in this change), it carries its own run
-- concurrency slots and memory ceiling, and it may hold sessions of more than
-- one user (project team). Groups are tenant-scoped here because the runtime's
-- tenancy model still equates "user" with tenant; a cross-tenant project group
-- needs a deployment-scoped group row plus a membership table and is deferred.
--
-- max_concurrent_runs = 0 means "no group-level limit" (the deployment's worker
-- concurrency and the tenant quota still apply); memory_limit_bytes = 0 means
-- "unbounded". The memory number is the packing budget used by the pack
-- strategy, not cgroup enforcement: the group worker's cgroup belongs to the
-- process-isolation lane.
CREATE TABLE IF NOT EXISTS groups (
    tenant_id           uuid NOT NULL,
    group_id            uuid NOT NULL,
    name                text NOT NULL,
    max_concurrent_runs int  NOT NULL DEFAULT 0,
    memory_limit_bytes  bigint NOT NULL DEFAULT 0,
    status              text NOT NULL DEFAULT 'active',
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, group_id),
    CONSTRAINT groups_max_runs_check CHECK (max_concurrent_runs >= 0),
    CONSTRAINT groups_memory_check CHECK (memory_limit_bytes >= 0),
    CONSTRAINT groups_status_check CHECK (status IN ('active', 'draining', 'retired'))
);

-- A group always belongs to a provisioned tenant.
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint
                   WHERE conname = 'groups_tenant_fk'
                     AND conrelid = 'groups'::regclass) THEN
        ALTER TABLE groups ADD CONSTRAINT groups_tenant_fk
            FOREIGN KEY (tenant_id) REFERENCES tenants (tenant_id);
    END IF;
END
$$;

-- Names are per tenant so "pack-default" and "user" are stable handles the
-- placement strategies can upsert by.
CREATE UNIQUE INDEX IF NOT EXISTS groups_name ON groups (tenant_id, name);
CREATE INDEX IF NOT EXISTS groups_by_status ON groups (tenant_id, status);

-- One row per session: the session's current placement fact. The row is not a
-- static binding: epoch is monotonic and lease_until bounds how long the named
-- worker may act for the session. An expired lease is adoptable by any worker;
-- a live one can only be renewed by its holder. A move to another group
-- requires the old lease to be expired (drained), so two groups cannot both
-- hold a live placement for the same session.
--
-- lease_until is NOT NULL: "no lease" is expressed as an already-expired
-- timestamp, which keeps the adoption predicate a single comparison.
CREATE TABLE IF NOT EXISTS session_placement (
    tenant_id   uuid NOT NULL,
    session_id  uuid NOT NULL,
    group_id    uuid NOT NULL,
    worker_id   text NOT NULL DEFAULT '',
    epoch       bigint NOT NULL DEFAULT 1,
    lease_until timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, session_id),
    CONSTRAINT session_placement_epoch_check CHECK (epoch > 0),
    CONSTRAINT session_placement_group_fk
        FOREIGN KEY (tenant_id, group_id)
        REFERENCES groups (tenant_id, group_id)
);

CREATE INDEX IF NOT EXISTS session_placement_group
    ON session_placement (tenant_id, group_id);
CREATE INDEX IF NOT EXISTS session_placement_lease
    ON session_placement (lease_until);

-- A run belongs to the group it was admitted into (diagnostic after leaving the
-- placement queue; the run row never carries lease state — that lives on
-- run_attempts). The composite FK is added here because groups is created
-- below the lifecycle block above.
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint
                   WHERE conname = 'runs_group_fk'
                     AND conrelid = 'runs'::regclass) THEN
        ALTER TABLE runs ADD CONSTRAINT runs_group_fk
            FOREIGN KEY (tenant_id, group_id)
            REFERENCES groups (tenant_id, group_id);
    END IF;
END
$$;

-- --- run queue and ETA history (change keel-harness-v2, W2 queue+ETA) -------
-- queue_seq is the per-group arrival order for placement-queued runs. The
-- lifecycle schema's runs_queued_fifo/active indexes are defined in the block
-- above with the public status vocabulary (including canceling).
CREATE SEQUENCE IF NOT EXISTS runs_queue_seq;

-- Observed attempt durations: the ONLY source of the queue ETA average. A
-- sample is written when an attempt settles (the worker's settlement hook); the
-- placement store retains the newest samples per group and averages a window of
-- them. No history means "ETA unknown" (never a fabricated zero).
CREATE TABLE IF NOT EXISTS run_duration_samples (
    tenant_id   uuid NOT NULL,
    group_id    uuid NOT NULL,
    duration_ms bigint NOT NULL,
    observed_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT run_duration_samples_duration_check CHECK (duration_ms > 0),
    CONSTRAINT run_duration_samples_group_fk
        FOREIGN KEY (tenant_id, group_id)
        REFERENCES groups (tenant_id, group_id)
);

CREATE INDEX IF NOT EXISTS run_duration_samples_group
    ON run_duration_samples (tenant_id, group_id, observed_at DESC);

-- Scheduled-trigger catch-up cursor (change keel-harness-v2, W10). One row per
-- (tenant, trigger): the newest scheduled window the engine processed. It is
-- the durable "last-run" a restart compares against, so an interval/cron
-- trigger can replay the windows that elapsed while the process was down
-- (bounded by the engine's catch-up limit/window). A trigger without a row has
-- never fired and MUST NOT catch up from zero.
--
-- No secret material is stored here: webhook HMAC keys are configuration, not
-- runtime state.
CREATE TABLE IF NOT EXISTS trigger_state (
    tenant_id         uuid NOT NULL,
    trigger_id        text NOT NULL,
    last_scheduled_at timestamptz NOT NULL,
    last_fired_at     timestamptz NOT NULL DEFAULT now(),
    last_status       text NOT NULL DEFAULT '',
    updated_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, trigger_id)
);
-- --- bot-identity-access (change keel-bot-identity-access, A1) --------------
--
-- Account / Role / Profile / Bot / TeamBot domain, permission grants,
-- ReBAC-lite relations and the credential/audit tables. Alpha zero-compat:
-- these are new tables. The old agents/agent_teams/api_keys rows are neither
-- read nor migrated here; their retirement is A4/A5.
--
-- Every table below is tenant-scoped and listed in rlsTenantTables
-- (internal/store/rls.go). bot_api_keys and auth_sessions are looked up by a
-- credential before the tenant is known, so those reads use the operator
-- bypass path exactly like api_keys (see store.LookupAPIKey and
-- store.OperatorScoped); their normal request path stays tenant-scoped.
--
-- Identity types are deliberately mixed:
--   * account/role/profile/group/grant ids are uuid;
--   * bot/team_bot ids are text handles ("support-1"), the same stable,
--     URL-safe identity grammar the agent registry used and the presentation
--     the design's Bot/TeamBot examples use;
--   * resource_relations ids are text so one generic relation table can name a
--     uuid resource (session, task) and a text resource (bot, team_bot) without
--     a second column or a widening cast. The design's relation snippet shows
--     uuid; the entity examples and the existing agent-id grammar are text.

CREATE TABLE IF NOT EXISTS accounts (
    tenant_id      uuid NOT NULL,
    account_id     uuid NOT NULL,
    username       text NOT NULL,
    display_name   text NOT NULL,
    kind           text NOT NULL DEFAULT 'human',
    password_hash  text,
    is_super_admin boolean NOT NULL DEFAULT false,
    disabled_at    timestamptz,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, account_id),
    CONSTRAINT accounts_kind_check CHECK (kind IN ('human', 'bot', 'service'))
);

-- Usernames are unique per tenant under case folding; the original spelling is
-- kept for display.
CREATE UNIQUE INDEX IF NOT EXISTS accounts_username
    ON accounts (tenant_id, lower(username));

-- Role is identity and soul only: it never grants a permission (L11/L12).
CREATE TABLE IF NOT EXISTS roles (
    tenant_id   uuid NOT NULL,
    role_id     uuid NOT NULL,
    name        text NOT NULL,
    instruction text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, role_id)
);

CREATE INDEX IF NOT EXISTS roles_by_tenant ON roles (tenant_id, updated_at DESC);

-- A profile is the Account + Role binding; it carries no runtime state.
CREATE TABLE IF NOT EXISTS profiles (
    tenant_id  uuid NOT NULL,
    profile_id uuid NOT NULL,
    account_id uuid NOT NULL,
    role_id    uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, profile_id),
    CONSTRAINT profiles_account_fk FOREIGN KEY (tenant_id, account_id)
        REFERENCES accounts (tenant_id, account_id),
    CONSTRAINT profiles_role_fk FOREIGN KEY (tenant_id, role_id)
        REFERENCES roles (tenant_id, role_id)
);

CREATE INDEX IF NOT EXISTS profiles_by_account ON profiles (tenant_id, account_id);
CREATE INDEX IF NOT EXISTS profiles_by_role ON profiles (tenant_id, role_id);

-- A Bot is Profile + ModelKind + Harness. The document-shaped columns
-- (default_model, harness) are validated by internal/botteam, not by a second
-- SQL dialect: model kinds are extensible, so no CHECK fixes the vocabulary in
-- a migration.
CREATE TABLE IF NOT EXISTS bots (
    tenant_id     uuid NOT NULL,
    bot_id        text NOT NULL,
    name          text NOT NULL,
    profile_id    uuid NOT NULL,
    model_kind    text NOT NULL,
    default_model jsonb NOT NULL,
    harness       jsonb NOT NULL DEFAULT '{}'::jsonb,
    archived      boolean NOT NULL DEFAULT false,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, bot_id),
    CONSTRAINT bots_profile_fk FOREIGN KEY (tenant_id, profile_id)
        REFERENCES profiles (tenant_id, profile_id)
);

CREATE INDEX IF NOT EXISTS bots_by_tenant ON bots (tenant_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS bots_by_profile ON bots (tenant_id, profile_id);

-- Bot identity facts added by keel-bot-reasoning-avatar (issue #66):
--   default_reasoning is the Bot's default thinking level ('' = let the model
--   decide); avatar is the Bot's identity mark document (NULL = not set). Both
--   are ordinary row facts, so a Bot's default identity and avatar travel with
--   the Bot instead of living in a client-side overlay.
ALTER TABLE bots ADD COLUMN IF NOT EXISTS default_reasoning text NOT NULL DEFAULT '';
ALTER TABLE bots ADD COLUMN IF NOT EXISTS avatar jsonb;

-- Bot media model references (change keel-bot-media-models, jixoai/keel#133
-- PR1): one optional {providerId, modelId} per media family, owned by
-- internal/botteam the same way default_model/harness are. '{}' means the Bot
-- declares none, which keeps every pre-media row byte-equivalent. The ALTER is
-- idempotent so an existing database converges on every boot.
ALTER TABLE bots ADD COLUMN IF NOT EXISTS media_models jsonb NOT NULL DEFAULT '{}'::jsonb;

-- A TeamBot is Mission + Roster. It is a resource, not a permission subject:
-- no account_id, no profile_id, no model_kind, no session ownership (L12).
-- revision/content_hash are the optimistic guard and change identity derived by
-- botteam.Seal; the store never invents them.
CREATE TABLE IF NOT EXISTS team_bots (
    tenant_id    uuid NOT NULL,
    team_bot_id  text NOT NULL,
    name         text NOT NULL,
    mission      text NOT NULL,
    roster       jsonb NOT NULL DEFAULT '[]'::jsonb,
    revision     bigint NOT NULL DEFAULT 0,
    content_hash text NOT NULL DEFAULT '',
    archived     boolean NOT NULL DEFAULT false,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, team_bot_id),
    CONSTRAINT team_bots_revision_check CHECK (revision >= 0)
);

CREATE INDEX IF NOT EXISTS team_bots_by_tenant ON team_bots (tenant_id, updated_at DESC);

-- Permission groups are presets of (key, scope) grants. Membership and grants
-- are additive only: there is no deny row and no nested group (L5).
CREATE TABLE IF NOT EXISTS permission_groups (
    tenant_id  uuid NOT NULL,
    group_id   uuid NOT NULL,
    name       text NOT NULL,
    builtin    boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, group_id)
);

CREATE UNIQUE INDEX IF NOT EXISTS permission_groups_name
    ON permission_groups (tenant_id, lower(name));

CREATE TABLE IF NOT EXISTS permission_group_members (
    tenant_id  uuid NOT NULL,
    group_id   uuid NOT NULL,
    account_id uuid NOT NULL,
    added_by   uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, group_id, account_id),
    CONSTRAINT permission_group_members_group_fk FOREIGN KEY (tenant_id, group_id)
        REFERENCES permission_groups (tenant_id, group_id) ON DELETE CASCADE,
    CONSTRAINT permission_group_members_account_fk FOREIGN KEY (tenant_id, account_id)
        REFERENCES accounts (tenant_id, account_id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS permission_group_members_by_account
    ON permission_group_members (tenant_id, account_id);

CREATE TABLE IF NOT EXISTS permission_group_grants (
    tenant_id      uuid NOT NULL,
    group_id       uuid NOT NULL,
    permission_key text NOT NULL,
    scope          text NOT NULL,
    PRIMARY KEY (tenant_id, group_id, permission_key, scope),
    CONSTRAINT permission_group_grants_group_fk FOREIGN KEY (tenant_id, group_id)
        REFERENCES permission_groups (tenant_id, group_id) ON DELETE CASCADE,
    CONSTRAINT permission_group_grants_scope_check
        CHECK (scope IN ('own', 'team', 'tenant', 'all'))
);

-- Direct account grants only. Group authorization lives exclusively in
-- permission_group_grants; allowing a group subject here would create a second
-- truth and a silent no-op write (L5 / A1 decision 5). The effective set is the
-- union of account direct grants and every group's grants; the highest scope per
-- key wins.
CREATE TABLE IF NOT EXISTS permission_grants (
    tenant_id      uuid NOT NULL,
    grant_id       uuid NOT NULL,
    subject_type   text NOT NULL,
    subject_id     uuid NOT NULL,
    permission_key text NOT NULL,
    scope          text NOT NULL,
    granted_by     uuid NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, grant_id),
    CONSTRAINT permission_grants_subject_check
        CHECK (subject_type = 'account'),
    CONSTRAINT permission_grants_scope_check
        CHECK (scope IN ('own', 'team', 'tenant', 'all'))
);

-- Existing alpha databases may carry the earlier two-value CHECK. Tighten it
-- (no compatibility shim: group rows, if any, make startup fail loudly).
ALTER TABLE permission_grants DROP CONSTRAINT IF EXISTS permission_grants_subject_check;
ALTER TABLE permission_grants ADD CONSTRAINT permission_grants_subject_check
    CHECK (subject_type = 'account');

CREATE UNIQUE INDEX IF NOT EXISTS permission_grants_unique
    ON permission_grants (tenant_id, subject_type, subject_id, permission_key, scope);
CREATE INDEX IF NOT EXISTS permission_grants_by_subject
    ON permission_grants (tenant_id, subject_type, subject_id);

-- Executable permission policies (change keel-bash-host-exec, #621). One typed
-- document per (tenant, subject_kind, subject_id, kind): the rule language and
-- evaluator live in internal/execpolicy; this table stores the document plus
-- its revision and audit fields. A policy is not a grant: its deny rules only
-- narrow the executable view. Absence of a row at every scope means the
-- deployment default (all-open). Tenant-scoped and registered in
-- rlsTenantTables like permission_grants.
CREATE TABLE IF NOT EXISTS permission_policies (
    tenant_id      uuid NOT NULL,
    policy_id      uuid NOT NULL,
    subject_kind   text NOT NULL,
    subject_id     text NOT NULL,
    kind           text NOT NULL,
    policy         jsonb NOT NULL DEFAULT '{}'::jsonb,
    revision       bigint NOT NULL DEFAULT 1,
    created_by     uuid NOT NULL,
    updated_by     uuid NOT NULL,
    updated_reason text NOT NULL DEFAULT '',
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, policy_id),
    CONSTRAINT permission_policies_subject_kind_check
        CHECK (subject_kind IN ('tenant', 'account', 'bot', 'session')),
    CONSTRAINT permission_policies_kind_check
        CHECK (kind IN ('shell.host_exec')),
    CONSTRAINT permission_policies_revision_check
        CHECK (revision >= 1)
);

CREATE UNIQUE INDEX IF NOT EXISTS permission_policies_subject_unique
    ON permission_policies (tenant_id, subject_kind, subject_id, kind);
CREATE INDEX IF NOT EXISTS permission_policies_by_subject
    ON permission_policies (tenant_id, subject_kind, subject_id);

-- ReBAC-lite. Relation vocabulary is closed (owner/team_member/viewer/editor)
-- and is checked here; resource_type stays open so new resource kinds need no
-- migration. The primary key covers the five-tuple under the tenant.
CREATE TABLE IF NOT EXISTS resource_relations (
    tenant_id     uuid NOT NULL,
    resource_type text NOT NULL,
    resource_id   text NOT NULL,
    relation      text NOT NULL,
    subject_type  text NOT NULL,
    subject_id    text NOT NULL,
    created_by    uuid NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, resource_type, resource_id, relation, subject_type, subject_id),
    CONSTRAINT resource_relations_relation_check
        CHECK (relation IN ('owner', 'team_member', 'viewer', 'editor')),
    CONSTRAINT resource_relations_subject_check
        CHECK (subject_type IN ('account', 'group', 'team_bot'))
);

-- The evaluator asks "which relations does this subject have?"; the primary key
-- already serves "which subjects relate to this resource?".
CREATE INDEX IF NOT EXISTS resource_relations_by_subject
    ON resource_relations (tenant_id, subject_type, subject_id);

-- Board channel administration metadata (issue #187). The board log owns the
-- channel and its immutable path; this table only carries the display name and
-- archive mark an operator manages from the board UI. A missing row means the
-- defaults (no display name, not archived), so no backfill is needed.
CREATE TABLE IF NOT EXISTS board_channel_meta (
    tenant_id    uuid NOT NULL,
    channel      text NOT NULL,
    display_name text NOT NULL DEFAULT '',
    archived_at  timestamptz,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, channel)
);

CREATE INDEX IF NOT EXISTS board_channel_meta_archived
    ON board_channel_meta (tenant_id, archived_at);

-- Browser auth sessions (A2 owns the cookie/Argon2id path). The unique
-- session_id index is the pre-tenant lookup path; a cookie names its session,
-- not its tenant.
CREATE TABLE IF NOT EXISTS auth_sessions (
    tenant_id      uuid NOT NULL,
    session_id     uuid NOT NULL,
    account_id     uuid NOT NULL,
    issued_at      timestamptz NOT NULL DEFAULT now(),
    expires_at     timestamptz NOT NULL,
    revoked_at     timestamptz,
    user_agent_hash bytea,
    ip_hash         bytea,
    PRIMARY KEY (tenant_id, session_id),
    CONSTRAINT auth_sessions_account_fk FOREIGN KEY (tenant_id, account_id)
        REFERENCES accounts (tenant_id, account_id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX IF NOT EXISTS auth_sessions_id ON auth_sessions (session_id);
CREATE INDEX IF NOT EXISTS auth_sessions_by_account
    ON auth_sessions (tenant_id, account_id, expires_at DESC);

-- Append-only auth audit. account_id is nullable because a failed login may
-- name no existing account; actor_account_id is the operator for super-admin
-- actions. No FK: an audit row must outlive a disabled/renamed account.
CREATE TABLE IF NOT EXISTS auth_events (
    tenant_id        uuid NOT NULL,
    event_id         bigserial NOT NULL,
    account_id       uuid,
    actor_account_id uuid,
    kind             text NOT NULL,
    result           text NOT NULL DEFAULT 'ok',
    detail           jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, event_id)
);

CREATE INDEX IF NOT EXISTS auth_events_by_account
    ON auth_events (tenant_id, account_id, event_id);
CREATE INDEX IF NOT EXISTS auth_events_by_actor
    ON auth_events (tenant_id, actor_account_id, created_at DESC, event_id DESC);
CREATE INDEX IF NOT EXISTS auth_events_by_created
    ON auth_events (tenant_id, created_at DESC);
-- The 记录 read orders by (created_at, event_id) and pages with a keyset cursor;
-- this composite index is the one the bounded query uses.
CREATE INDEX IF NOT EXISTS auth_events_by_created_event
    ON auth_events (tenant_id, created_at DESC, event_id DESC);

-- Bot credentials (L18). A key binds to one (account, bot) pair; the plaintext
-- is returned once and only its SHA-256 hash plus a display prefix are stored.
-- key_hash is unique globally because the lookup happens before the tenant is
-- known; the tenant is the answer, not the question (same shape as api_keys).
CREATE TABLE IF NOT EXISTS bot_api_keys (
    tenant_id   uuid NOT NULL,
    key_id      uuid NOT NULL,
    key_hash    bytea NOT NULL,
    key_prefix  text NOT NULL,
    account_id  uuid NOT NULL,
    bot_id      text NOT NULL,
    label       text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    revoked_at  timestamptz,
    last_used_at timestamptz,
    PRIMARY KEY (tenant_id, key_id),
    CONSTRAINT bot_api_keys_hash_len_check CHECK (octet_length(key_hash) = 32),
    CONSTRAINT bot_api_keys_account_fk FOREIGN KEY (tenant_id, account_id)
        REFERENCES accounts (tenant_id, account_id) ON DELETE CASCADE,
    CONSTRAINT bot_api_keys_bot_fk FOREIGN KEY (tenant_id, bot_id)
        REFERENCES bots (tenant_id, bot_id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX IF NOT EXISTS bot_api_keys_hash ON bot_api_keys (key_hash);
CREATE INDEX IF NOT EXISTS bot_api_keys_by_bot
    ON bot_api_keys (tenant_id, bot_id, created_at DESC);

-- Account credentials (change keel-account-api-keys). A service account key
-- binds to (tenant, account) and never to a Bot: authentication produces an
-- account principal with no Bot Harness narrowing. The plaintext is returned
-- once and only its SHA-256 digest plus a display prefix are stored. key_hash
-- is unique globally because the lookup happens before the tenant is known;
-- the tenant is the answer, not the question (same shape as bot_api_keys).
CREATE TABLE IF NOT EXISTS account_api_keys (
    tenant_id    uuid NOT NULL,
    key_id       uuid NOT NULL,
    key_hash     bytea NOT NULL,
    key_prefix   text NOT NULL,
    account_id   uuid NOT NULL,
    label        text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    revoked_at   timestamptz,
    last_used_at timestamptz,
    PRIMARY KEY (tenant_id, key_id),
    CONSTRAINT account_api_keys_hash_len_check CHECK (octet_length(key_hash) = 32),
    CONSTRAINT account_api_keys_account_fk FOREIGN KEY (tenant_id, account_id)
        REFERENCES accounts (tenant_id, account_id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX IF NOT EXISTS account_api_keys_hash ON account_api_keys (key_hash);
CREATE INDEX IF NOT EXISTS account_api_keys_by_account
    ON account_api_keys (tenant_id, account_id, created_at DESC);

-- Session ownership projections (A4 closes the non-null contract; A1 only adds
-- the nullable columns so new code can start writing them without touching the
-- old run path). account_id is derived from the Bot's profile; created_by
-- records the initiator (human or trigger); team_bot_id is an optional mission
-- snapshot, never a permission subject.
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS bot_id text;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS account_id uuid;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS created_by_account_id uuid;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS team_bot_id text;

CREATE INDEX IF NOT EXISTS sessions_by_bot
    ON sessions (tenant_id, bot_id) WHERE bot_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS sessions_by_account
    ON sessions (tenant_id, account_id) WHERE account_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS sessions_by_created_by
    ON sessions (tenant_id, created_by_account_id) WHERE created_by_account_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS sessions_by_team_bot
    ON sessions (tenant_id, team_bot_id) WHERE team_bot_id IS NOT NULL;

-- --- superagent plugin domain tables (change keel-plugin-split) --------------
--
-- Breaking ownership move: these tables belong to the superagent plugin's own
-- adapter (internal/superagentstore), not to the core keel store. The previous
-- collab_* names and the superagent->board mirror's board_links name are retired
-- outright; there is no compatibility view, dual write or data migration. An
-- alpha deployment that needs its old rows exports them first.
--
-- Policy (the same as the retired agents tables above): an empty leftover is
-- dropped; a table that still holds rows refuses the migration with an explicit
-- export/rebuild instruction, so a process can never start half-migrated and
-- silently discard the operator's data.
DO $$
DECLARE
    legacy      text;
    row_count   bigint;
BEGIN
    FOREACH legacy IN ARRAY ARRAY[
        'board_links',
        'collab_worker_reports', 'collab_assignments', 'collab_attentions',
        'collab_subscriptions', 'collab_outbox', 'collab_source_events',
        'collab_source_cursors', 'collab_links', 'collab_session_index',
        'collab_work_items'
    ] LOOP
        IF to_regclass('public.' || legacy) IS NOT NULL THEN
            EXECUTE format('SELECT count(*) FROM public.%I', legacy) INTO row_count;
            IF row_count > 0 THEN
                RAISE EXCEPTION '%: the legacy table still holds % rows; this build has no migration path. Export or back up these rows, drop the legacy collab_*/board_links tables (or recreate the database), and import the data through the board/superagent APIs', legacy, row_count;
            END IF;
            EXECUTE format('DROP TABLE public.%I CASCADE', legacy);
        END IF;
    END LOOP;
END
$$;

-- --- plugin-namespace tables moved out of the core catalog -------------------
--
-- The 11 superagent_* tables and the two board_tenant_* configuration tables are
-- now owned by their storage namespaces (internal/pluginstorage, opened by
-- internal/superagentstore and internal/boardconfigstore). Their DDL is no
-- longer created here.
--
-- An upgraded database may still carry the old public copies. Leaving them in
-- place would silently orphan the plugin's data: the new namespace starts empty
-- and nothing reads the old rows. Policy (same as the retired collab block
-- above): an empty leftover is dropped; a table that still holds rows refuses
-- the migration with an explicit export instruction, so an operator can move
-- the data into the namespace before starting this build.
DO $$
DECLARE
    legacy      text;
    row_count   bigint;
BEGIN
    FOREACH legacy IN ARRAY ARRAY[
        'superagent_work_items', 'superagent_assignments',
        'superagent_worker_reports', 'superagent_attentions',
        'superagent_links', 'superagent_subscriptions',
        'superagent_source_cursors', 'superagent_source_events',
        'superagent_outbox', 'superagent_session_index',
        'superagent_board_links',
        'board_tenant_sync_entries', 'board_tenant_blob_keys'
    ] LOOP
        IF to_regclass('public.' || legacy) IS NOT NULL THEN
            EXECUTE format('SELECT count(*) FROM public.%I', legacy) INTO row_count;
            IF row_count > 0 THEN
                RAISE EXCEPTION '%: the plugin table still holds % rows; this build has no in-place migration path. Export or back up these rows (for example with COPY), drop the old public.%I table (or recreate the database), then import them through the superagent/board APIs into their storage namespace', legacy, row_count, legacy;
            END IF;
            EXECUTE format('DROP TABLE public.%I CASCADE', legacy);
        END IF;
    END LOOP;
END
$$;

-- Command invocations (change keel-plugin-commands): the durable idempotency
-- and audit row of one chat command call. (tenant, session, requestId) is the
-- idempotency key: a replay reads the first row instead of executing again, and
-- a destructive command's opened decision is remembered in decision_id. The row
-- never carries the argument document: only its hash and length (the audit rule
-- "no argument bodies").
CREATE TABLE IF NOT EXISTS command_invocations (
    tenant_id     uuid NOT NULL,
    session_id    uuid NOT NULL,
    request_id    text NOT NULL,
    command       text NOT NULL,
    source        text NOT NULL,
    actor         text NOT NULL DEFAULT '',
    status        text NOT NULL,
    decision_id   uuid,
    args_hash     text NOT NULL DEFAULT '',
    args_bytes    int  NOT NULL DEFAULT 0,
    duration_ms   bigint NOT NULL DEFAULT 0,
    event_seq     bigint NOT NULL DEFAULT 0,
    lease_until   timestamptz,
    result        jsonb,
    truncated     boolean NOT NULL DEFAULT false,
    error_code    text NOT NULL DEFAULT '',
    error_message text NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, session_id, request_id)
);

-- Idempotent upgrade for a database that already carries the table from an
-- earlier build of this change.
ALTER TABLE command_invocations ADD COLUMN IF NOT EXISTS lease_until timestamptz;

CREATE INDEX IF NOT EXISTS command_invocations_session
    ON command_invocations (tenant_id, session_id, created_at DESC);

-- BrowserPort unknown-outcome journal (change keel-browser-port, task 3.3).
--
-- Only `unknown_outcome` rows are written: an ordinary ok/failed/timeout
-- result is never journalled, and the CHECK constraint below is the database
-- backstop for that rule. A later reconciliation updates the same row (sets
-- reconciled_at/reconciliation); it never inserts a second row and never
-- changes the outcome.
--
-- The row deliberately stores no page body, HTML/text/snapshot bytes, form
-- values, blob references, cookies or credentials. Evidence is represented only
-- by SHA-256 digests; the URL/title and every `*Ref` field stay out.
--
-- purge_at is created_at + the host's configured retention (30 days by
-- default, bounded 7-90 in internal/browserport). Purge deletes by
-- (tenant_id, purge_at) and is tenant-scoped on both dialects.
CREATE TABLE IF NOT EXISTS browser_port_journal (
    tenant_id         uuid NOT NULL,
    journal_id        text NOT NULL,
    request_id        text NOT NULL,
    caller_kind       text NOT NULL DEFAULT '',
    caller_id         text NOT NULL DEFAULT '',
    bot_id            text NOT NULL,
    account_id        uuid NOT NULL,
    session_id        uuid NOT NULL,
    tool_call_id      text NOT NULL,
    account_ref       text NOT NULL,
    profile_ref       text NOT NULL,
    lease_id          text NOT NULL DEFAULT '',
    command           text NOT NULL,
    outcome           text NOT NULL,
    phase             text NOT NULL DEFAULT '',
    attempted         boolean NOT NULL DEFAULT false,
    html_sha256       text NOT NULL DEFAULT '',
    text_sha256       text NOT NULL DEFAULT '',
    snapshot_sha256   text NOT NULL DEFAULT '',
    screenshot_sha256 text NOT NULL DEFAULT '',
    download_sha256   text NOT NULL DEFAULT '',
    created_at        timestamptz NOT NULL DEFAULT now(),
    purge_at          timestamptz NOT NULL,
    reconciled_at     timestamptz,
    reconciliation    text NOT NULL DEFAULT '',
    PRIMARY KEY (tenant_id, journal_id),
    CONSTRAINT browser_port_journal_unknown_only
        CHECK (outcome = 'unknown_outcome'),
    CONSTRAINT browser_port_journal_command
        CHECK (command IN ('open', 'read', 'snapshot', 'click', 'fill', 'press',
                           'scroll', 'waitFor', 'upload', 'download', 'screenshot',
                           'getState', 'resume', 'release', 'close')),
    CONSTRAINT browser_port_journal_phase
        CHECK (phase IN ('', 'connect', 'dispatch', 'observe', 'human', 'download')),
    CONSTRAINT browser_port_journal_reconciliation
        CHECK (reconciliation IN ('', 'ok', 'failed', 'needs_human', 'abandoned')),
    CONSTRAINT browser_port_journal_reconciled_pair
        CHECK ((reconciled_at IS NULL) = (reconciliation = '')),
    CONSTRAINT browser_port_journal_purge_after_created
        CHECK (purge_at > created_at)
);

CREATE INDEX IF NOT EXISTS browser_port_journal_purge
    ON browser_port_journal (tenant_id, purge_at);

CREATE INDEX IF NOT EXISTS browser_port_journal_created
    ON browser_port_journal (tenant_id, created_at DESC);

-- Work IA (change keel-work-ia, T0 S.1): Project is a session container, not a
-- Board parent. Membership is explicit; project_sessions is an independent M2M
-- relation, so removing a member never cascades to sessions. The logo is a
-- composite configuration document (text/emoji, pattern, gradient, shape), not
-- an uploaded blob. All tables are tenant-scoped and join rlsTenantTables.
CREATE TABLE IF NOT EXISTS projects (
    tenant_id   uuid NOT NULL,
    project_id  uuid NOT NULL,
    name        text NOT NULL,
    description text NOT NULL DEFAULT '',
    logo        jsonb NOT NULL DEFAULT '{}'::jsonb,
    archived_at timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, project_id)
);

CREATE INDEX IF NOT EXISTS projects_by_tenant
    ON projects (tenant_id, archived_at, updated_at DESC);

CREATE TABLE IF NOT EXISTS project_members (
    tenant_id  uuid NOT NULL,
    project_id uuid NOT NULL,
    bot_id     text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, project_id, bot_id),
    CONSTRAINT project_members_project_fk FOREIGN KEY (tenant_id, project_id)
        REFERENCES projects (tenant_id, project_id) ON DELETE CASCADE,
    CONSTRAINT project_members_bot_fk FOREIGN KEY (tenant_id, bot_id)
        REFERENCES bots (tenant_id, bot_id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS project_members_by_bot
    ON project_members (tenant_id, bot_id, project_id);

CREATE TABLE IF NOT EXISTS project_sessions (
    tenant_id  uuid NOT NULL,
    session_id uuid NOT NULL,
    project_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, session_id, project_id),
    CONSTRAINT project_sessions_project_fk FOREIGN KEY (tenant_id, project_id)
        REFERENCES projects (tenant_id, project_id) ON DELETE CASCADE,
    CONSTRAINT project_sessions_session_fk FOREIGN KEY (tenant_id, session_id)
        REFERENCES sessions (tenant_id, session_id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS project_sessions_by_project
    ON project_sessions (tenant_id, project_id, created_at DESC);

-- Pin is account-scoped. sort_key is the manual order (larger = higher);
-- sort_version is the optimistic concurrency token for reorder (409 on stale).
CREATE TABLE IF NOT EXISTS session_pins (
    tenant_id        uuid NOT NULL,
    owner_account_id uuid NOT NULL,
    session_id       uuid NOT NULL,
    pinned_at        timestamptz NOT NULL DEFAULT now(),
    sort_key         bigint NOT NULL DEFAULT 0,
    sort_version     bigint NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, owner_account_id, session_id),
    CONSTRAINT session_pins_account_fk FOREIGN KEY (tenant_id, owner_account_id)
        REFERENCES accounts (tenant_id, account_id) ON DELETE CASCADE,
    CONSTRAINT session_pins_session_fk FOREIGN KEY (tenant_id, session_id)
        REFERENCES sessions (tenant_id, session_id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS session_pins_order
    ON session_pins (tenant_id, owner_account_id, sort_key DESC, pinned_at DESC);

-- The last pin-order version issued to one account (change keel-pin-version).
-- The optimistic-concurrency token must be monotonic: deriving it from
-- MAX(sort_version) let it wrap to 0 once every pin was removed, so a client
-- holding a pre-reset version could match again and overwrite a newer order.
-- The counter is seeded from the rows already on disk on first use, so an
-- existing database keeps handing out increasing numbers.
CREATE TABLE IF NOT EXISTS pin_sort_state (
    tenant_id        uuid NOT NULL,
    owner_account_id uuid NOT NULL,
    version          bigint NOT NULL DEFAULT 0,
    updated_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, owner_account_id),
    CONSTRAINT pin_sort_state_account_fk FOREIGN KEY (tenant_id, owner_account_id)
        REFERENCES accounts (tenant_id, account_id) ON DELETE CASCADE
);

-- Devices (change keel-work-ia, slice C; issue #195 Q1). A device is the SSH
-- transport target plus the reachability fact recorded at admission. Two
-- addresses in one address space are the same device, so (tenant, ssh_address)
-- is unique: the product can answer "that device is already here" instead of
-- storing a second row that points at the same host. `probed = false` is a
-- deliberate state (an explicit --no-probe add), never a default that pretends
-- a check ran. There is no credential column: DESIGN §5.5 keeps keys and
-- known_hosts in device management, not in the device row.
CREATE TABLE IF NOT EXISTS devices (
    tenant_id    uuid NOT NULL,
    device_id    text NOT NULL,
    name         text NOT NULL,
    ssh_address  text NOT NULL,
    root_address text NOT NULL,
    probed       boolean NOT NULL DEFAULT false,
    status       text NOT NULL DEFAULT 'unverified',
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, device_id),
    CONSTRAINT devices_status_check
        CHECK (status IN ('online', 'offline', 'unverified')),
    CONSTRAINT devices_root_address_check
        CHECK (root_address = 'device://' || device_id)
);

CREATE UNIQUE INDEX IF NOT EXISTS devices_by_ssh_address
    ON devices (tenant_id, ssh_address);

-- Sandboxes (change keel-work-ia, slice C). A sandbox is pure configuration
-- bound to exactly one device; the device itself is its root sandbox
-- (`device://<device-id>`, parent_address = ''), and every other sandbox is
-- `sandbox://<device-id>/<name>` whose parent_address points at a sandbox on the
-- same device. The parent chain is enforced acyclic and root-terminated by the
-- store inside one transaction (SQL cannot express it as a CHECK). Access is the
-- sandbox's default grant (`read,write`, delete is never implicit); the
-- allow/deny path and command policies are JSON arrays in TEXT. There is no
-- credential column: keys and known_hosts live in device management.
CREATE TABLE IF NOT EXISTS sandboxes (
    tenant_id      uuid NOT NULL,
    sandbox_id     text NOT NULL,
    device_id      text NOT NULL,
    parent_address text NOT NULL DEFAULT '',
    owner_bot_id   text NOT NULL,
    access         text NOT NULL DEFAULT 'read,write',
    allow_paths    text NOT NULL DEFAULT '[]',
    deny_paths     text NOT NULL DEFAULT '[]',
    allow_commands text NOT NULL DEFAULT '[]',
    deny_commands  text NOT NULL DEFAULT '[]',
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, sandbox_id),
    CONSTRAINT sandboxes_device_fk FOREIGN KEY (tenant_id, device_id)
        REFERENCES devices (tenant_id, device_id) ON DELETE RESTRICT,
    CONSTRAINT sandboxes_no_self_parent CHECK (parent_address <> sandbox_id),
    CONSTRAINT sandboxes_access_check CHECK (access <> '')
);

-- A device has exactly one root sandbox. The partial index is the second line:
-- the store reports a duplicate root as a conflict instead of a raw violation.
CREATE UNIQUE INDEX IF NOT EXISTS sandboxes_device_root
    ON sandboxes (tenant_id, device_id) WHERE parent_address = '';

CREATE INDEX IF NOT EXISTS sandboxes_by_device
    ON sandboxes (tenant_id, device_id, parent_address, sandbox_id);

-- Project ↔ sandbox is an authorization group, not ownership: deleting a grant
-- removes only this row; the sandbox and the other two association tables stay.
CREATE TABLE IF NOT EXISTS project_sandboxes (
    tenant_id   uuid NOT NULL,
    project_id  uuid NOT NULL,
    sandbox_id  text NOT NULL,
    access      text NOT NULL DEFAULT 'read,write',
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, project_id, sandbox_id),
    CONSTRAINT project_sandboxes_project_fk FOREIGN KEY (tenant_id, project_id)
        REFERENCES projects (tenant_id, project_id) ON DELETE CASCADE,
    CONSTRAINT project_sandboxes_sandbox_fk FOREIGN KEY (tenant_id, sandbox_id)
        REFERENCES sandboxes (tenant_id, sandbox_id) ON DELETE CASCADE,
    CONSTRAINT project_sandboxes_access_check CHECK (access <> '')
);

CREATE INDEX IF NOT EXISTS project_sandboxes_by_sandbox
    ON project_sandboxes (tenant_id, sandbox_id, project_id);

-- Bot extra grants are a separate table; a direct `sandbox grant` writes here,
-- never into the project group. The union is computed at read time.
CREATE TABLE IF NOT EXISTS bot_sandboxes (
    tenant_id   uuid NOT NULL,
    bot_id      text NOT NULL,
    sandbox_id  text NOT NULL,
    access      text NOT NULL DEFAULT 'read,write',
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, bot_id, sandbox_id),
    CONSTRAINT bot_sandboxes_bot_fk FOREIGN KEY (tenant_id, bot_id)
        REFERENCES bots (tenant_id, bot_id) ON DELETE CASCADE,
    CONSTRAINT bot_sandboxes_sandbox_fk FOREIGN KEY (tenant_id, sandbox_id)
        REFERENCES sandboxes (tenant_id, sandbox_id) ON DELETE CASCADE,
    CONSTRAINT bot_sandboxes_access_check CHECK (access <> '')
);

CREATE INDEX IF NOT EXISTS bot_sandboxes_by_sandbox
    ON bot_sandboxes (tenant_id, sandbox_id, bot_id);

-- The session's explicit Bash set. It is a subset of the Bot's effective access
-- in the service layer; the row itself is the durable selection.
CREATE TABLE IF NOT EXISTS session_sandboxes (
    tenant_id   uuid NOT NULL,
    session_id  uuid NOT NULL,
    sandbox_id  text NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, session_id, sandbox_id),
    CONSTRAINT session_sandboxes_session_fk FOREIGN KEY (tenant_id, session_id)
        REFERENCES sessions (tenant_id, session_id) ON DELETE CASCADE,
    CONSTRAINT session_sandboxes_sandbox_fk FOREIGN KEY (tenant_id, sandbox_id)
        REFERENCES sandboxes (tenant_id, sandbox_id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS session_sandboxes_by_sandbox
    ON session_sandboxes (tenant_id, sandbox_id, session_id);

-- Task-projection staleness probe (jixoai/keel#137). The repair compares the
-- projection's MAX(seq) with the ledger's MAX(seq) over the six task.* kinds;
-- this partial index keeps the ledger half of that probe on the task rows
-- instead of walking the session's transcript. Additive: a deployment whose
-- schema predates this statement still answers correctly, only slower.
CREATE INDEX IF NOT EXISTS events_task_seq
    ON events (tenant_id, session_id, seq)
    WHERE kind IN ('task.created','task.updated','task.attached',
                   'task.detached','task.closed','task.note');

-- Backfill identity-document references for rows written before resource_blobs
-- existed (issue #139). The join proves the referenced blob materializes in
-- this tenant, so a legacy/store-level dangling reference never creates a
-- dangling resource_blobs row. DO NOTHING only fills missing rows; the identity
-- write transaction (not this boot pass) owns keeping an existing row current.
INSERT INTO resource_blobs (tenant_id, blob_id, resource_type, resource_id)
SELECT p.tenant_id, b.blob_id, 'project', p.project_id::text
  FROM projects p
  JOIN blobs b
    ON b.tenant_id = p.tenant_id
   AND b.blob_id::text = lower(p.logo->>'fileId')
 WHERE jsonb_typeof(p.logo) = 'object'
   AND jsonb_typeof(p.logo->'fileId') = 'string'
ON CONFLICT (tenant_id, resource_type, resource_id) DO NOTHING;

INSERT INTO resource_blobs (tenant_id, blob_id, resource_type, resource_id)
SELECT bt.tenant_id, b.blob_id, 'bot', bt.bot_id
  FROM bots bt
  JOIN blobs b
    ON b.tenant_id = bt.tenant_id
   AND b.blob_id::text = lower(bt.avatar->>'fileId')
 WHERE bt.avatar IS NOT NULL
   AND jsonb_typeof(bt.avatar) = 'object'
   AND bt.avatar->>'kind' = 'image'
   AND jsonb_typeof(bt.avatar->'fileId') = 'string'
ON CONFLICT (tenant_id, resource_type, resource_id) DO NOTHING;

-- --- legacy runs migration (change: keel-durable-run-lifecycle) -------------
--
-- The pre-lifecycle per-session runs row is imported as a status-only audit
-- snapshot: done/failed keep their status, in-flight pending/running/queued
-- rows become terminal canceled with the reopen reason (Alpha never resumes a
-- half-executed run). One synthetic attempt row preserves the loadout/outcome
-- audit facts; task cards reuse any existing session card (including a legacy
-- child card), minting an initial card only when the session has none. Only a
-- migrated row that became terminal canceled writes run.canceled (migration
-- outcome, no stop/attempt identity); done/failed stay status-only snapshots.
DO $$
DECLARE
    rec record;
    card_rec record;
    v_run uuid;
    v_card uuid;
    v_seq bigint;
    v_epoch bigint;
    v_status text;
    v_attempt_status text;
    v_created timestamptz;
    v_updated timestamptz;
    v_legacy jsonb;
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM information_schema.tables
        WHERE table_schema = current_schema() AND table_name = 'runs_v1_legacy'
    ) THEN
        RETURN;
    END IF;

    INSERT INTO tenant_stop_epochs (tenant_id, epoch)
    SELECT tenant_id, 0 FROM tenants
    ON CONFLICT (tenant_id) DO NOTHING;

    FOR rec IN
        SELECT DISTINCT tenant_id, session_id FROM runs_v1_legacy
    LOOP
        SELECT task_id INTO v_card
          FROM task_cards
         WHERE tenant_id = rec.tenant_id AND session_id = rec.session_id
           AND origin = 'session' AND parent_task_id IS NULL
         ORDER BY created_at, task_id
         LIMIT 1;
        IF v_card IS NULL THEN
            SELECT task_id INTO v_card
              FROM task_cards
             WHERE tenant_id = rec.tenant_id AND session_id = rec.session_id
             ORDER BY created_at, task_id
             LIMIT 1;
        END IF;
        IF v_card IS NULL THEN
            v_card := gen_random_uuid();
            UPDATE sessions
               SET next_seq = next_seq + 1
             WHERE tenant_id = rec.tenant_id AND session_id = rec.session_id
             RETURNING next_seq - 1 INTO v_seq;
            INSERT INTO task_cards (tenant_id, session_id, task_id, title, status, origin,
                                    origin_seq, created_seq, updated_seq, closed_seq)
            VALUES (rec.tenant_id, rec.session_id, v_card, 'Session', 'open', 'session',
                    0, v_seq, v_seq, 0);
            INSERT INTO events (tenant_id, session_id, seq, kind, payload, dedupe_key)
            VALUES (rec.tenant_id, rec.session_id, v_seq, 'task.created',
                    jsonb_build_object('taskId', v_card::text, 'title', 'Session',
                                       'status', 'open', 'origin', 'session', 'originSeq', 0),
                    rec.session_id::text || ':init');
            INSERT INTO task_events (tenant_id, session_id, seq, task_id, kind, payload)
            VALUES (rec.tenant_id, rec.session_id, v_seq, v_card, 'task.created',
                    jsonb_build_object('taskId', v_card::text, 'title', 'Session',
                                       'status', 'open', 'origin', 'session', 'originSeq', 0));
        END IF;
        UPDATE sessions
           SET active_task_id = COALESCE(active_task_id, v_card)
         WHERE tenant_id = rec.tenant_id AND session_id = rec.session_id;
    END LOOP;

    FOR rec IN
        SELECT l.*
          FROM runs_v1_legacy l
          JOIN sessions s ON s.tenant_id = l.tenant_id AND s.session_id = l.session_id
         ORDER BY l.tenant_id, l.session_id
    LOOP
        v_legacy := to_jsonb(rec);
        SELECT epoch INTO v_epoch FROM tenant_stop_epochs WHERE tenant_id = rec.tenant_id;
        v_epoch := COALESCE(v_epoch, 0);
        SELECT task_id INTO v_card
          FROM task_cards
         WHERE tenant_id = rec.tenant_id AND session_id = rec.session_id
         ORDER BY (origin = 'session' AND parent_task_id IS NULL) DESC, created_at, task_id
         LIMIT 1;
        IF v_card IS NULL THEN
            v_card := gen_random_uuid();
            UPDATE sessions
               SET next_seq = next_seq + 1
             WHERE tenant_id = rec.tenant_id AND session_id = rec.session_id
             RETURNING next_seq - 1 INTO v_seq;
            INSERT INTO task_cards (tenant_id, session_id, task_id, title, status, origin,
                                    origin_seq, created_seq, updated_seq, closed_seq)
            VALUES (rec.tenant_id, rec.session_id, v_card, 'Session', 'open', 'session',
                    0, v_seq, v_seq, 0);
            INSERT INTO events (tenant_id, session_id, seq, kind, payload, dedupe_key)
            VALUES (rec.tenant_id, rec.session_id, v_seq, 'task.created',
                    jsonb_build_object('taskId', v_card::text, 'title', 'Session',
                                       'status', 'open', 'origin', 'session', 'originSeq', 0),
                    rec.session_id::text || ':init');
            INSERT INTO task_events (tenant_id, session_id, seq, task_id, kind, payload)
            VALUES (rec.tenant_id, rec.session_id, v_seq, v_card, 'task.created',
                    jsonb_build_object('taskId', v_card::text, 'title', 'Session',
                                       'status', 'open', 'origin', 'session', 'originSeq', 0));
        END IF;
        v_run := gen_random_uuid();
        v_status := CASE
            WHEN v_legacy->>'status' = 'done' THEN 'done'
            WHEN v_legacy->>'status' = 'failed' THEN 'failed'
            ELSE 'canceled'
        END;
        v_attempt_status := CASE v_status
            WHEN 'done' THEN 'settled'
            WHEN 'failed' THEN 'failed'
            ELSE 'canceled'
        END;
        v_created := COALESCE((v_legacy->>'created_at')::timestamptz, now());
        v_updated := COALESCE((v_legacy->>'updated_at')::timestamptz, v_created);
        INSERT INTO runs (
            tenant_id, run_id, session_id, task_id, kind, status,
            queue_reason, queue_block_reason, parent_run_id, root_run_id,
            created_epoch, start_seq, cursor_seq, read_watermark, pending_input,
            attempt_count, group_id, queue_seq, memory_bytes, last_error,
            created_at, updated_at
        ) VALUES (
            rec.tenant_id, v_run, rec.session_id, v_card, 'migration', v_status,
            NULL, NULL, NULL, v_run,
            v_epoch, 0,
            COALESCE((v_legacy->>'cursor_seq')::bigint, 0),
            COALESCE((v_legacy->>'read_watermark')::bigint, 0),
            COALESCE((v_legacy->>'pending_input')::boolean, false),
            COALESCE((v_legacy->>'attempts')::int, 0),
            NULLIF(v_legacy->>'group_id', '')::uuid,
            NULLIF(v_legacy->>'queue_seq', '')::bigint,
            COALESCE((v_legacy->>'memory_bytes')::bigint, 0),
            CASE WHEN v_status = 'canceled' THEN 'migration: reopen required'
                 ELSE v_legacy->>'last_error' END,
            v_created, v_updated
        );
        INSERT INTO run_attempts (
            tenant_id, attempt_id, run_id, owner, lease_epoch, status,
            lease_until, loadout_id, loadout_revision, loadout_generation,
            outcome, started_at, ended_at
        ) VALUES (
            rec.tenant_id, gen_random_uuid(), v_run, 'migration', 1, v_attempt_status,
            NULL,
            COALESCE(v_legacy->>'loadout_id', ''),
            COALESCE((v_legacy->>'loadout_revision')::bigint, 0),
            COALESCE((v_legacy->>'loadout_generation')::bigint, 0),
            v_attempt_status, v_created, v_updated
        );
        -- Only migrated rows that became terminal canceled write run.canceled;
        -- done/failed stay status-only audit snapshots.
        IF v_status = 'canceled' THEN
            UPDATE sessions
               SET next_seq = next_seq + 1
             WHERE tenant_id = rec.tenant_id AND session_id = rec.session_id
             RETURNING next_seq - 1 INTO v_seq;
            INSERT INTO events (tenant_id, session_id, seq, kind, payload, dedupe_key)
            VALUES (rec.tenant_id, rec.session_id, v_seq, 'run.canceled',
                    jsonb_build_object('runId', v_run::text, 'taskId', v_card::text,
                                       'status', 'canceled',
                                       'statusBefore', v_legacy->>'status',
                                       'statusAfter', 'canceled',
                                       'outcome', 'migration'),
                    'run-canceled:' || v_run::text);
        END IF;
        UPDATE sessions
           SET head_run_id = NULL,
               last_run_id = v_run,
               active_task_id = v_card,
               lineage_root_run_id = NULL,
               spawn_parent_session_id = NULL,
               spawn_parent_run_id = NULL,
               spawn_root_run_id = NULL,
               spawn_state = 'none'
         WHERE tenant_id = rec.tenant_id AND session_id = rec.session_id;
    END LOOP;

    DROP TABLE runs_v1_legacy;
END
$$;
