package sqliteadapter

// tenantSchemaV31 replaces the per-session runs row with the durable
// Run/RunAttempt/session-queue/stop-epoch/stop-batch/cancel/action-ledger model
// (change: keel-durable-run-lifecycle). It is a breaking Alpha zero-compat
// migration:
//
//   - the legacy runs table is renamed, its old guard triggers/indexes are
//     released (SQLite object names are file-global), and the new lifecycle
//     tables are created with closed CHECK vocabularies and partial uniques;
//   - sessions gains the head/last/queue-sequence pointers, active task pointer,
//     lineage/spawn columns and spawn_state; task_cards gains idempotency_key
//     with the one-initial / one-idempotent-key partial uniques;
//     approval_provenance gains run_id/attempt_id/closed_reason;
//   - legacy run rows are imported as status-only audit snapshots: done/failed
//     keep their status, pending/running/queued become terminal canceled with
//     the reopen reason; existing task cards (including a legacy child card)
//     are reused and an initial card is minted only for a session with none.
var tenantSchemaV31 = []string{
	`ALTER TABLE runs RENAME TO runs_v1_legacy`,

	// Old table-scoped guard triggers keep their names across RENAME; release
	// them so the new runs table can receive the standard keel_guard_runs_* set.
	`DROP TRIGGER IF EXISTS keel_guard_runs_insert`,
	`DROP TRIGGER IF EXISTS keel_guard_runs_update`,
	`DROP TRIGGER IF EXISTS keel_guard_runs_delete`,

	// Old runs indexes share file-global names with the new lifecycle indexes.
	`DROP INDEX IF EXISTS runs_claim`,
	`DROP INDEX IF EXISTS runs_lease_reclaim`,
	`DROP INDEX IF EXISTS runs_pending_depth`,
	`DROP INDEX IF EXISTS runs_supervisor`,
	`DROP INDEX IF EXISTS runs_queued_fifo`,
	`DROP INDEX IF EXISTS runs_queued_group_fifo`,
	`DROP INDEX IF EXISTS runs_active_group`,
	`DROP INDEX IF EXISTS runs_active_tenant`,

	`ALTER TABLE sessions ADD COLUMN active_task_id TEXT`,
	`ALTER TABLE sessions ADD COLUMN head_run_id TEXT`,
	`ALTER TABLE sessions ADD COLUMN last_run_id TEXT`,
	`ALTER TABLE sessions ADD COLUMN next_run_queue_seq INTEGER NOT NULL DEFAULT 0`,
	`ALTER TABLE sessions ADD COLUMN lineage_root_run_id TEXT`,
	`ALTER TABLE sessions ADD COLUMN spawn_parent_session_id TEXT`,
	`ALTER TABLE sessions ADD COLUMN spawn_parent_run_id TEXT`,
	`ALTER TABLE sessions ADD COLUMN spawn_root_run_id TEXT`,
	`ALTER TABLE sessions ADD COLUMN spawn_state TEXT NOT NULL DEFAULT 'none'
		CHECK (spawn_state IN ('none', 'pending', 'consumed', 'canceled'))`,

	`CREATE INDEX sessions_spawn_parent
		ON sessions (tenant_id, spawn_parent_session_id)
		WHERE spawn_parent_session_id IS NOT NULL`,

	`CREATE TABLE runs (
		tenant_id            TEXT NOT NULL,
		run_id               TEXT NOT NULL,
		session_id           TEXT NOT NULL,
		task_id              TEXT NOT NULL,
		kind                 TEXT NOT NULL,
		status               TEXT NOT NULL,
		queue_reason         TEXT,
		queue_block_reason   TEXT,
		parent_run_id        TEXT,
		root_run_id          TEXT NOT NULL,
		created_epoch        INTEGER NOT NULL,
		start_seq            INTEGER NOT NULL DEFAULT 0,
		cursor_seq           INTEGER NOT NULL DEFAULT 0,
		read_watermark       INTEGER NOT NULL DEFAULT 0,
		pending_input        INTEGER NOT NULL DEFAULT 0 CHECK (pending_input IN (0, 1)),
		attempt_count        INTEGER NOT NULL DEFAULT 0,
		group_id             TEXT,
		queue_seq            INTEGER,
		memory_bytes         INTEGER NOT NULL DEFAULT 0,
		last_error           TEXT,
		created_at           INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		updated_at           INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, run_id),
		FOREIGN KEY (tenant_id, session_id) REFERENCES sessions (tenant_id, session_id),
		FOREIGN KEY (tenant_id, group_id) REFERENCES groups (tenant_id, group_id),
		CONSTRAINT runs_kind_check CHECK (kind IN
			('user_turn', 'trigger', 'subagent', 'team', 'compaction', 'migration')),
		CONSTRAINT runs_status_check CHECK (status IN
			('queued', 'pending', 'running', 'canceling', 'canceled', 'done', 'failed')),
		CONSTRAINT runs_queue_reason_check CHECK
			(queue_reason IS NULL OR queue_reason IN ('session', 'placement', 'spawn')),
		CONSTRAINT runs_queue_status_check CHECK
			((status = 'queued' AND queue_reason IS NOT NULL)
			 OR (status <> 'queued' AND queue_reason IS NULL)),
		CONSTRAINT runs_queue_block_reason_check CHECK
			(queue_block_reason IS NULL OR queue_block_reason IN
				('tenant_quota', 'group_concurrency', 'group_memory', 'group_status',
				 'placement_unavailable', 'placement_lease_expired', 'placement_lease_held',
				 'placement_epoch_mismatch')),
		CONSTRAINT runs_queue_block_status_check CHECK
			(queue_block_reason IS NULL OR (status = 'queued' AND queue_reason = 'placement'))
	)`,

	`CREATE UNIQUE INDEX runs_one_active_per_session
		ON runs (tenant_id, session_id)
		WHERE status IN ('pending', 'running', 'canceling')`,
	`CREATE INDEX runs_lineage_root ON runs (tenant_id, root_run_id)`,
	`CREATE INDEX runs_lineage_parent ON runs (tenant_id, parent_run_id)
		WHERE parent_run_id IS NOT NULL`,
	`CREATE INDEX runs_scope_session ON runs (tenant_id, session_id, status)`,
	`CREATE INDEX runs_task ON runs (tenant_id, task_id, created_at)`,
	`CREATE INDEX runs_active_group ON runs (tenant_id, group_id)
		WHERE group_id IS NOT NULL AND status IN ('pending', 'running', 'canceling')`,
	`CREATE INDEX runs_active_tenant ON runs (tenant_id)
		WHERE status IN ('pending', 'running', 'canceling')`,
	`CREATE INDEX runs_queued_fifo ON runs (tenant_id, group_id, queue_seq)
		WHERE status = 'queued' AND queue_reason = 'placement'`,

	`CREATE TABLE run_attempts (
		tenant_id          TEXT NOT NULL,
		attempt_id         TEXT NOT NULL,
		run_id             TEXT NOT NULL,
		owner              TEXT NOT NULL,
		lease_epoch        INTEGER NOT NULL,
		status             TEXT NOT NULL,
		lease_until        INTEGER,
		loadout_id         TEXT NOT NULL DEFAULT '',
		loadout_revision   INTEGER NOT NULL DEFAULT 0,
		loadout_generation INTEGER NOT NULL DEFAULT 0,
		outcome            TEXT NOT NULL DEFAULT '',
		started_at         INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		ended_at           INTEGER,
		PRIMARY KEY (tenant_id, attempt_id),
		FOREIGN KEY (tenant_id, run_id) REFERENCES runs (tenant_id, run_id),
		CONSTRAINT run_attempts_status_check CHECK
			(status IN ('running', 'canceling', 'settled', 'canceled', 'abandoned', 'failed'))
	)`,
	`CREATE UNIQUE INDEX run_attempts_one_active
		ON run_attempts (tenant_id, run_id)
		WHERE status IN ('running', 'canceling')`,
	`CREATE UNIQUE INDEX run_attempts_lease_epoch
		ON run_attempts (tenant_id, run_id, lease_epoch)`,
	`CREATE INDEX run_attempts_run
		ON run_attempts (tenant_id, run_id, started_at)`,

	`CREATE TABLE session_run_queue (
		tenant_id     TEXT NOT NULL,
		session_id    TEXT NOT NULL,
		seq           INTEGER NOT NULL,
		run_id        TEXT NOT NULL,
		status        TEXT NOT NULL,
		created_epoch INTEGER NOT NULL,
		enqueued_at   INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		promoted_at   INTEGER,
		PRIMARY KEY (tenant_id, session_id, seq),
		UNIQUE (tenant_id, run_id),
		FOREIGN KEY (tenant_id, run_id) REFERENCES runs (tenant_id, run_id),
		FOREIGN KEY (tenant_id, session_id) REFERENCES sessions (tenant_id, session_id),
		CONSTRAINT session_run_queue_status_check CHECK (status IN ('queued', 'promoted', 'canceled'))
	)`,
	`CREATE INDEX session_run_queue_order
		ON session_run_queue (tenant_id, session_id, seq)
		WHERE status = 'queued'`,

	`CREATE TABLE tenant_stop_epochs (
		tenant_id TEXT PRIMARY KEY NOT NULL,
		epoch     INTEGER NOT NULL DEFAULT 0,
		CONSTRAINT tenant_stop_epochs_epoch_check CHECK (epoch >= 0)
	)`,

	`CREATE TABLE stop_batches (
		tenant_id        TEXT NOT NULL,
		stop_id          TEXT NOT NULL,
		request_id       TEXT NOT NULL,
		scope_hash       TEXT NOT NULL,
		scope_kind       TEXT NOT NULL,
		scope_run_id     TEXT,
		scope_session_id TEXT,
		epoch            INTEGER,
		reason           TEXT NOT NULL DEFAULT '',
		created_at       INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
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
	)`,
	`CREATE UNIQUE INDEX stop_batches_epoch
		ON stop_batches (tenant_id, epoch) WHERE epoch IS NOT NULL`,

	`CREATE TABLE run_cancels (
		tenant_id     TEXT NOT NULL,
		stop_id       TEXT NOT NULL,
		run_id        TEXT NOT NULL,
		attempt_id    TEXT,
		epoch         INTEGER NOT NULL,
		status_before TEXT NOT NULL,
		status_after  TEXT NOT NULL,
		reason        TEXT NOT NULL DEFAULT '',
		requested_at  INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, stop_id, run_id),
		FOREIGN KEY (tenant_id, stop_id) REFERENCES stop_batches (tenant_id, stop_id),
		FOREIGN KEY (tenant_id, run_id) REFERENCES runs (tenant_id, run_id),
		FOREIGN KEY (tenant_id, attempt_id) REFERENCES run_attempts (tenant_id, attempt_id),
		CONSTRAINT run_cancels_before_check CHECK
			(status_before IN ('queued', 'pending', 'running', 'canceling')),
		CONSTRAINT run_cancels_after_check CHECK
			(status_after IN ('canceling', 'canceled'))
	)`,
	`CREATE INDEX run_cancels_run ON run_cancels (tenant_id, run_id)`,

	`CREATE TABLE cu_action_ledger (
		tenant_id           TEXT NOT NULL,
		task_id             TEXT NOT NULL,
		logical_action_id   TEXT NOT NULL,
		idempotency_key     TEXT NOT NULL,
		run_id              TEXT,
		attempt_id          TEXT,
		owner               TEXT NOT NULL DEFAULT '',
		owner_epoch         INTEGER NOT NULL DEFAULT 0,
		owner_lease_until   INTEGER,
		state               TEXT NOT NULL,
		command_fingerprint TEXT NOT NULL DEFAULT '',
		result_payload      TEXT NOT NULL DEFAULT '',
		failure_payload     TEXT NOT NULL DEFAULT '',
		resend_count        INTEGER NOT NULL DEFAULT 0,
		created_at          INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		updated_at          INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, task_id, logical_action_id),
		UNIQUE (tenant_id, idempotency_key),
		CONSTRAINT cu_action_ledger_key_len_check CHECK (length(idempotency_key) <= 200),
		CONSTRAINT cu_action_ledger_resend_check CHECK (resend_count >= 0 AND resend_count <= 1),
		CONSTRAINT cu_action_ledger_result_check CHECK
			((state = 'succeeded' AND result_payload <> '') OR (state <> 'succeeded' AND result_payload = '')),
		CONSTRAINT cu_action_ledger_failure_check CHECK
			((state = 'failed' AND failure_payload <> '') OR (state <> 'failed' AND failure_payload = '')),
		CONSTRAINT cu_action_ledger_owner_lease_check CHECK
			(state NOT IN ('prepared', 'dispatched') OR owner_lease_until IS NOT NULL),
		CONSTRAINT cu_action_ledger_state_check CHECK
			(state IN ('prepared', 'dispatched', 'succeeded', 'failed', 'unknown'))
	)`,

	`ALTER TABLE task_cards ADD COLUMN idempotency_key TEXT NOT NULL DEFAULT ''`,
	`CREATE UNIQUE INDEX task_cards_session_idempotent
		ON task_cards (tenant_id, session_id, idempotency_key)
		WHERE idempotency_key <> ''`,
	`CREATE UNIQUE INDEX task_cards_one_initial
		ON task_cards (tenant_id, session_id)
		WHERE origin = 'session' AND parent_task_id IS NULL`,

	`ALTER TABLE approval_provenance ADD COLUMN run_id TEXT`,
	`ALTER TABLE approval_provenance ADD COLUMN attempt_id TEXT`,
	`ALTER TABLE approval_provenance ADD COLUMN closed_reason TEXT NOT NULL DEFAULT ''`,
	`CREATE INDEX approval_provenance_by_run
		ON approval_provenance (tenant_id, run_id)
		WHERE run_id IS NOT NULL`,

	`INSERT OR IGNORE INTO tenant_stop_epochs (tenant_id, epoch)
		SELECT tenant_id, 0 FROM tenant_meta WHERE id = 1`,

	// Mint an initial card only for legacy sessions that have no card at all;
	// a legacy child card is reused as the session's active task. Every newly
	// minted card also writes its task.created ledger event + task_events
	// projection in the same migration transaction, so a projection rebuild
	// reproduces the card (no raw task_cards insert bypasses tasklog).
	`CREATE TEMP TABLE runs_v1_new_cards (
		tenant_id  TEXT NOT NULL,
		session_id TEXT NOT NULL,
		task_id    TEXT NOT NULL,
		PRIMARY KEY (tenant_id, session_id)
	)`,
	`INSERT INTO runs_v1_new_cards (tenant_id, session_id, task_id)
		SELECT DISTINCT l.tenant_id, l.session_id, ` + sqliteRandomUUIDExpr + `
		  FROM runs_v1_legacy l
		  JOIN sessions s ON s.tenant_id = l.tenant_id AND s.session_id = l.session_id
		 WHERE NOT EXISTS (
		       SELECT 1 FROM task_cards c
		        WHERE c.tenant_id = l.tenant_id AND c.session_id = l.session_id)`,
	`CREATE TEMP TABLE runs_v1_new_card_seqs (
		tenant_id  TEXT NOT NULL,
		session_id TEXT NOT NULL,
		seq        INTEGER NOT NULL,
		PRIMARY KEY (tenant_id, session_id)
	)`,
	`INSERT INTO runs_v1_new_card_seqs (tenant_id, session_id, seq)
		SELECT c.tenant_id, c.session_id, s.next_seq
		  FROM runs_v1_new_cards c
		  JOIN sessions s ON s.tenant_id = c.tenant_id AND s.session_id = c.session_id`,
	`UPDATE sessions
	    SET next_seq = next_seq + 1
	  WHERE EXISTS (SELECT 1 FROM runs_v1_new_card_seqs q
	                 WHERE q.tenant_id = sessions.tenant_id AND q.session_id = sessions.session_id)`,
	`INSERT INTO task_cards (tenant_id, session_id, task_id, title, status, origin,
	                        origin_seq, created_seq, updated_seq, closed_seq, idempotency_key)
		SELECT c.tenant_id, c.session_id, c.task_id, 'Session', 'open', 'session',
		       0, q.seq, q.seq, 0, ''
		  FROM runs_v1_new_cards c
		  JOIN runs_v1_new_card_seqs q
		    ON q.tenant_id = c.tenant_id AND q.session_id = c.session_id`,
	`INSERT INTO events (tenant_id, session_id, seq, kind, payload, dedupe_key, created_at)
		SELECT c.tenant_id, c.session_id, q.seq, 'task.created',
		       json_object('taskId', c.task_id, 'title', 'Session', 'status', 'open',
		                   'origin', 'session', 'originSeq', 0),
		       c.session_id || ':init',
		       CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)
		  FROM runs_v1_new_cards c
		  JOIN runs_v1_new_card_seqs q
		    ON q.tenant_id = c.tenant_id AND q.session_id = c.session_id`,
	`INSERT INTO task_events (tenant_id, session_id, seq, task_id, kind, payload, created_at)
		SELECT c.tenant_id, c.session_id, q.seq, c.task_id, 'task.created',
		       json_object('taskId', c.task_id, 'title', 'Session', 'status', 'open',
		                   'origin', 'session', 'originSeq', 0),
		       CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)
		  FROM runs_v1_new_cards c
		  JOIN runs_v1_new_card_seqs q
		    ON q.tenant_id = c.tenant_id AND q.session_id = c.session_id`,
	`DROP TABLE runs_v1_new_card_seqs`,
	`DROP TABLE runs_v1_new_cards`,

	`UPDATE sessions
	    SET active_task_id = COALESCE(active_task_id,
	        (SELECT c.task_id FROM task_cards c
	          WHERE c.tenant_id = sessions.tenant_id AND c.session_id = sessions.session_id
	            AND c.origin = 'session' AND c.parent_task_id IS NULL
	          ORDER BY c.created_at, c.task_id LIMIT 1),
	        (SELECT c.task_id FROM task_cards c
	          WHERE c.tenant_id = sessions.tenant_id AND c.session_id = sessions.session_id
	          ORDER BY c.created_at, c.task_id LIMIT 1))
	  WHERE EXISTS (SELECT 1 FROM runs_v1_legacy l
	                 WHERE l.tenant_id = sessions.tenant_id AND l.session_id = sessions.session_id)`,

	// Materialize the minted Run ids once: run_id and root_run_id must be the
	// same UUID (SQLite would re-evaluate a nondeterministic expression if the
	// CTE column were referenced twice).
	`CREATE TEMP TABLE runs_v1_ids (
		tenant_id  TEXT NOT NULL,
		session_id TEXT NOT NULL,
		run_id     TEXT NOT NULL,
		PRIMARY KEY (tenant_id, session_id)
	)`,
	`INSERT INTO runs_v1_ids (tenant_id, session_id, run_id)
		SELECT tenant_id, session_id, ` + sqliteRandomUUIDExpr + `
		  FROM runs_v1_legacy`,

	`INSERT INTO runs (
		tenant_id, run_id, session_id, task_id, kind, status,
		queue_reason, queue_block_reason, parent_run_id, root_run_id,
		created_epoch, start_seq, cursor_seq, read_watermark, pending_input,
		attempt_count, group_id, queue_seq, memory_bytes, last_error,
		created_at, updated_at)
	SELECT l.tenant_id, i.run_id, l.session_id, c.task_id, 'migration',
	       CASE l.status WHEN 'done' THEN 'done' WHEN 'failed' THEN 'failed' ELSE 'canceled' END,
	       NULL, NULL, NULL, i.run_id, 0, 0,
	       COALESCE(l.cursor_seq, 0), COALESCE(l.read_watermark, 0), COALESCE(l.pending_input, 0),
	       COALESCE(l.attempts, 0), l.group_id, l.queue_seq, COALESCE(l.memory_bytes, 0),
	       CASE WHEN l.status IN ('done', 'failed') THEN l.last_error
	            ELSE 'migration: reopen required' END,
	       COALESCE(l.created_at, CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
	       COALESCE(l.updated_at, l.created_at, CAST(unixepoch('now','subsec') * 1000000 AS INTEGER))
	  FROM runs_v1_legacy l
	  JOIN sessions s ON s.tenant_id = l.tenant_id AND s.session_id = l.session_id
	  JOIN runs_v1_ids i ON i.tenant_id = l.tenant_id AND i.session_id = l.session_id
	  JOIN task_cards c ON c.tenant_id = l.tenant_id AND c.session_id = l.session_id
	 WHERE c.task_id = (SELECT c2.task_id FROM task_cards c2
	                     WHERE c2.tenant_id = l.tenant_id AND c2.session_id = l.session_id
	                     ORDER BY (c2.origin = 'session' AND c2.parent_task_id IS NULL) DESC,
	                              c2.created_at, c2.task_id LIMIT 1)`,

	`INSERT INTO run_attempts (
		tenant_id, attempt_id, run_id, owner, lease_epoch, status, lease_until,
		loadout_id, loadout_revision, loadout_generation, outcome, started_at, ended_at)
	 SELECT r.tenant_id, ` + sqliteRandomUUIDExpr + `, r.run_id, 'migration', 1,
	        CASE r.status WHEN 'done' THEN 'settled' WHEN 'failed' THEN 'failed' ELSE 'canceled' END,
	        NULL, COALESCE(l.loadout_id, ''), COALESCE(l.loadout_revision, 0),
	        COALESCE(l.loadout_generation, 0),
	        CASE r.status WHEN 'done' THEN 'settled' WHEN 'failed' THEN 'failed' ELSE 'canceled' END,
	        COALESCE(l.created_at, r.created_at), COALESCE(l.updated_at, r.updated_at)
		   FROM runs r
		   JOIN runs_v1_legacy l
		     ON l.tenant_id = r.tenant_id AND l.session_id = r.session_id
		  WHERE r.kind = 'migration'`,

	// Only migrated rows that became terminal canceled write run.canceled;
	// done/failed stay status-only audit snapshots and synthetic migration
	// attempts never appear in the event payload.
	`INSERT INTO events (tenant_id, session_id, seq, kind, payload, dedupe_key, created_at)
	 SELECT r.tenant_id, r.session_id, s.next_seq, 'run.canceled',
	        json_object('runId', r.run_id, 'taskId', r.task_id, 'status', 'canceled',
	                    'statusBefore', l.status, 'statusAfter', 'canceled',
	                    'outcome', 'migration'),
	        'run-canceled:' || r.run_id,
	        CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)
	   FROM runs r
	   JOIN runs_v1_legacy l
	     ON l.tenant_id = r.tenant_id AND l.session_id = r.session_id
	   JOIN sessions s
	     ON s.tenant_id = r.tenant_id AND s.session_id = r.session_id
	  WHERE r.kind = 'migration' AND r.status = 'canceled'`,
	`UPDATE sessions
	    SET next_seq = next_seq + 1
	  WHERE EXISTS (SELECT 1 FROM runs r
	                 WHERE r.tenant_id = sessions.tenant_id
	                   AND r.session_id = sessions.session_id
	                   AND r.kind = 'migration' AND r.status = 'canceled')`,

	`UPDATE sessions
	    SET head_run_id = NULL,
	        last_run_id = (SELECT r.run_id FROM runs r
	                        WHERE r.tenant_id = sessions.tenant_id
	                          AND r.session_id = sessions.session_id
	                          AND r.kind = 'migration'
	                        ORDER BY r.created_at DESC, r.run_id DESC LIMIT 1),
	        active_task_id = COALESCE(active_task_id,
	            (SELECT task_id FROM task_cards c
	              WHERE c.tenant_id = sessions.tenant_id AND c.session_id = sessions.session_id
	              ORDER BY (c.origin = 'session' AND c.parent_task_id IS NULL) DESC,
	                       c.created_at, c.task_id LIMIT 1)),
	        lineage_root_run_id = NULL,
	        spawn_parent_session_id = NULL,
	        spawn_parent_run_id = NULL,
	        spawn_root_run_id = NULL,
	        spawn_state = 'none'
	  WHERE EXISTS (SELECT 1 FROM runs_v1_legacy l
	                 WHERE l.tenant_id = sessions.tenant_id AND l.session_id = sessions.session_id)`,

	`DROP TABLE runs_v1_legacy`,
	`DROP TABLE runs_v1_ids`,
}

const sqliteRandomUUIDExpr = `lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', abs(random()) % 4 + 1, 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6)))`
