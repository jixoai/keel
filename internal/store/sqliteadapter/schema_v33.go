package sqliteadapter

// tenantSchemaV33 adds the durable streaming draft table and event-kind
// partial indexes (issue #680, T0 architecture requirement).
//
// assistant_drafts holds bounded streaming chunks (text/thinking/tool delta
// output) keyed by attempt, so a process killed mid-stream leaves the
// streaming fact behind without ever exposing partial text to the transcript,
// checkpoints or SSE replay. Chunks are deleted when the assistant.message
// commits, when a new attempt discards stale attempts, and by a per-session
// byte cap.
//
// The partial kind indexes keep the bounded fact queries (newest config
// rotation, newest skill pin, newest assistant answer, compaction lookups,
// selection facts) off the full log scan on a decades-long session.
var tenantSchemaV33 = []string{
	`CREATE TABLE assistant_drafts (
		tenant_id   TEXT NOT NULL,
		session_id  TEXT NOT NULL,
		attempt_id  TEXT NOT NULL,
		seq         INTEGER NOT NULL,
		kind        TEXT NOT NULL CHECK (kind IN ('text', 'thinking', 'tool')),
		payload     TEXT NOT NULL,
		created_at  INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, session_id, attempt_id, seq)
	)`,

	`CREATE INDEX IF NOT EXISTS assistant_drafts_session
		ON assistant_drafts (tenant_id, session_id, created_at, attempt_id, seq)`,

	`CREATE INDEX IF NOT EXISTS events_user_seq
		ON events (tenant_id, session_id, seq)
		WHERE kind = 'user.message'`,

	`CREATE INDEX IF NOT EXISTS events_compaction_seq
		ON events (tenant_id, session_id, seq)
		WHERE kind = 'compaction'`,

	`CREATE INDEX IF NOT EXISTS events_config_rotated_seq
		ON events (tenant_id, session_id, seq)
		WHERE kind = 'config.rotated'`,

	`CREATE INDEX IF NOT EXISTS events_skill_loaded_seq
		ON events (tenant_id, session_id, seq)
		WHERE kind = 'skill.loaded'`,
}
