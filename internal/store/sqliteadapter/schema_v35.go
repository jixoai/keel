package sqliteadapter

// tenantSchemaV35 adds the per-session access mode (change
// keel-composer-model-context-access, #745): sessions.access_mode is the
// closed `ask|auto|full` vocabulary governing who answers tool confirmations
// for the session. Existing sessions backfill to `ask` (today's behavior); the
// CHECK makes an unknown value refused by SQL as well as by the Go API.
var tenantSchemaV35 = []string{
	`ALTER TABLE sessions ADD COLUMN access_mode TEXT NOT NULL DEFAULT 'ask'
		CHECK (access_mode IN ('ask', 'auto', 'full'))`,
}
