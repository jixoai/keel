package sqliteadapter

// controlSchemaV5 adds the MCP app audit trail to the control file
// (change keel-mcp-apps-sqlite-audit, issue #712).
//
// PostgreSQL keeps mcp_app_audit in the main schema, scoped per tenant by RLS
// with nullable tenant_id for process-global catalogue rows. SQLite's control
// file is the catalog half of the multi-file layout: this table mirrors the
// PostgreSQL shape (nullable tenant_id/session_id, monotonic audit_id cursor,
// bounded detail), and every read carries the explicit tenant predicate
// (tenant_id IS NULL OR tenant_id = ?) so NULL-tenant rows stay visible to
// every tenant exactly like the PostgreSQL product reader. ts is INTEGER Unix
// microseconds; UUIDs are TEXT.
var controlSchemaV5 = []string{
	`CREATE TABLE mcp_app_audit (
		audit_id   INTEGER PRIMARY KEY AUTOINCREMENT,
		ts         INTEGER NOT NULL DEFAULT (CAST(unixepoch('now','subsec') * 1000000 AS INTEGER)),
		tenant_id  TEXT,
		session_id TEXT,
		server     TEXT NOT NULL DEFAULT '',
		app_id     TEXT NOT NULL DEFAULT '',
		action     TEXT NOT NULL,
		result     TEXT NOT NULL,
		detail     TEXT NOT NULL DEFAULT ''
	)`,

	`CREATE INDEX mcp_app_audit_tenant ON mcp_app_audit (tenant_id, audit_id)`,

	`CREATE INDEX mcp_app_audit_app ON mcp_app_audit (app_id, audit_id)`,
}
