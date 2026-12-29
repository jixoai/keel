# storage-sqlite delta (keel-mcp-apps-sqlite)

## ADDED Requirements

### Requirement: SQLite control file persists the MCP app audit trail

The control file MUST carry `mcp_app_audit` at control schema v5 with nullable
`tenant_id`/`session_id`, a monotonic `audit_id` cursor and tenant/app indexes,
and readiness MUST require the table. Append MUST require `action`/`result` and
bound and strip `detail`; List MUST support the keyset cursor, app/action
filters and tenant scoping with NULL-tenant rows visible to every tenant and to
a nil-tenant scan. Rows MUST survive close/reopen.

#### Scenario: tenant scoping and NULL-tenant rows

- **WHEN** tenant A writes a scoped row and a process-global (NULL-tenant) row
- **THEN** tenant A and tenant B both see the global row
- **AND** tenant B never sees tenant A's scoped row
- **AND** a nil-tenant scan sees both

#### Scenario: bounded detail and durability

- **WHEN** a hostile `detail` with control bytes and oversized length is appended
- **THEN** the stored detail is stripped and bounded
- **AND** the row is still intact after the control file is closed and reopened

### Requirement: Control schema v4 upgrades to v5 in place

A control file written at schema v4 MUST open and migrate to v5 without losing
the plugin inventory or plugin audit rows; a v5 control file whose
`mcp_app_audit` table is missing MUST fail readiness (not report ready).

#### Scenario: v4 to v5 upgrade

- **WHEN** a v4 control file with a plugin row is opened by the adapter
- **THEN** it migrates to v5 with the existing plugin row intact
- **AND** a NULL-tenant `mcp_app_audit` row inserts with a positive cursor and
  timestamp
- **AND** dropping `mcp_app_audit` makes the readiness probe report not ready
