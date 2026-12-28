package sqliteadapter

// tenantSchemaV34 adds the provider token usage ledger (kernel runtime SQLite
// port): usage_ledger, the SQLite mirror of PostgreSQL's table. One row per
// (tenant, session, request_id); "unaccounted" may be upgraded to "settled" in
// place, a settled row is immutable and a replay is a no-op. Tokens are
// non-negative INTEGERs; created_at is Unix microseconds.
//
// v34 follows main's v33 (assistant_drafts, #680); the two changes each
// claimed v33 on their own branch and #683 merged first, so this change
// renumbers to v34.
var tenantSchemaV34 = []string{
	`CREATE TABLE usage_ledger (
		tenant_id          TEXT NOT NULL,
		session_id         TEXT NOT NULL,
		request_id         TEXT NOT NULL,
		seq                INTEGER NOT NULL,
		provider           TEXT NOT NULL DEFAULT '',
		model              TEXT NOT NULL DEFAULT '',
		input_tokens       INTEGER NOT NULL DEFAULT 0 CHECK (input_tokens >= 0),
		output_tokens      INTEGER NOT NULL DEFAULT 0 CHECK (output_tokens >= 0),
		cache_read_tokens  INTEGER NOT NULL DEFAULT 0 CHECK (cache_read_tokens >= 0),
		cache_write_tokens INTEGER NOT NULL DEFAULT 0 CHECK (cache_write_tokens >= 0),
		reasoning_tokens   INTEGER NOT NULL DEFAULT 0 CHECK (reasoning_tokens >= 0),
		status             TEXT NOT NULL DEFAULT 'settled' CHECK (status IN ('settled', 'unaccounted')),
		created_at         INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, session_id, request_id)
	)`,

	`CREATE INDEX usage_ledger_by_model
		ON usage_ledger (tenant_id, model, session_id)`,

	`CREATE INDEX usage_ledger_by_session
		ON usage_ledger (tenant_id, session_id)`,
}
