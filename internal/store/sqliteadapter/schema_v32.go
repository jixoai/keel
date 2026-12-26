package sqliteadapter

// tenantSchemaV32 adds permission_policies (change keel-bash-host-exec, #621):
// one typed executable permission policy per (tenant, subject_kind, subject_id,
// kind), with the revision and audit columns and the unique subject+kind index.
// It is the SQLite mirror of PostgreSQL's permission_policies table; the policy
// document itself is opaque JSON owned by internal/execpolicy/access here, and
// the tenant guard covers the new table automatically (it carries tenant_id).
var tenantSchemaV32 = []string{
	`CREATE TABLE permission_policies (
		tenant_id      TEXT NOT NULL,
		policy_id      TEXT NOT NULL,
		subject_kind   TEXT NOT NULL CHECK (subject_kind IN ('tenant', 'account', 'bot', 'session')),
		subject_id     TEXT NOT NULL,
		kind           TEXT NOT NULL CHECK (kind IN ('shell.host_exec')),
		policy         TEXT NOT NULL DEFAULT '{}',
		revision       INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
		created_by     TEXT NOT NULL,
		updated_by     TEXT NOT NULL,
		updated_reason TEXT NOT NULL DEFAULT '',
		created_at     INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		updated_at     INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		PRIMARY KEY (tenant_id, policy_id)
	)`,

	`CREATE UNIQUE INDEX permission_policies_subject_unique
		ON permission_policies (tenant_id, subject_kind, subject_id, kind)`,

	`CREATE INDEX permission_policies_by_subject
		ON permission_policies (tenant_id, subject_kind, subject_id)`,
}
