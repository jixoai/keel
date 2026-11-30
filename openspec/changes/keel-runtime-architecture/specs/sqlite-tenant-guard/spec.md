# sqlite-tenant-guard Specification

## ADDED Requirements

### Requirement: Every tenant write transaction has a connection-local scope

Before any tenant row write, the SQLite backend MUST set a connection-local
scope on the same connection and inside the same transaction:

```sql
CREATE TEMP TABLE IF NOT EXISTS keel_scope (tenant_id TEXT PRIMARY KEY);
DELETE FROM keel_scope;
INSERT INTO keel_scope (tenant_id) VALUES (?);
```

The scope MUST be set for `TenantScoped`, `BeginTenantTransaction`/
`TenantTransaction`, every Store write helper and the kernel write paths. A
pooled connection reused by another transaction MUST get a fresh scope.

#### Scenario: reused connection
- **WHEN** a pooled connection served tenant A and is reused for tenant B
- **THEN** the new transaction's scope is tenant B before its first write
- **AND** tenant A's scope is not observable in tenant B's transaction

### Requirement: Triggers reject cross-tenant INSERT, UPDATE and DELETE

Every tenant-owned table MUST have `BEFORE INSERT`, `BEFORE UPDATE` and
`BEFORE DELETE` triggers. INSERT/UPDATE MUST compare `NEW.tenant_id`; DELETE
MUST compare `OLD.tenant_id`; any mismatch MUST abort the statement.

#### Scenario: cross-tenant insert
- **WHEN** a transaction scoped to tenant A inserts a row with tenant B's id
- **THEN** the statement fails with a tenant-scope error
- **AND** no row is written

#### Scenario: cross-tenant update and delete
- **WHEN** a transaction scoped to tenant A updates or deletes a tenant B row
- **THEN** the statement fails
- **AND** tenant B's row is unchanged

### Requirement: Missing scope fails closed

If the scope table is missing or empty, a tenant row write MUST fail. The
trigger MUST NOT treat an absent scope as permission.

#### Scenario: unset scope
- **WHEN** a tenant table write runs without a scope row
- **THEN** the write aborts
- **AND** no row is written

### Requirement: Migrations and identity pins set scope explicitly

Schema migrations, backfills and the `tenant_meta` identity pin MUST set the
scope before any guarded DML, or run before the guard triggers exist. The
adapter MUST receive the tenant id needed to do so. Future backfills MUST NOT
disable or drop the guard to succeed.

#### Scenario: v11 to v12 upgrade
- **WHEN** a tenant file upgrades from schema v11 to v12
- **THEN** the guard triggers are created and a backfill with the correct scope
  succeeds
- **AND** an attempt to backfill a different tenant id aborts

### Requirement: Raw tenant callbacks are not trusted for identity

`TenantScoped`/`TenantTransaction` MAY execute raw SQL, but the database scope
and triggers MUST be the authority. A callback that supplies another tenant id
MUST fail; the API MUST NOT be documented as a trusted exception.

#### Scenario: malicious callback
- **WHEN** a callback scoped to tenant A writes `tenant_id = B`
- **THEN** the database aborts the statement
- **AND** the error is returned to the caller

### Requirement: Catalog and cross-tenant tables are outside the tenant guard

The core catalog/registry MUST NOT be tenant-guarded: it holds routing/runtime
facts. Plugin namespaces with cross-tenant or plugin-scoped tables MUST define
their own guard or explicitly document their isolation model; they MUST NOT
claim the core tenant guard applies to them.

#### Scenario: catalog write
- **WHEN** the daemon writes a tenant routing row in the core catalog
- **THEN** no tenant-file trigger runs
- **AND** the catalog is not reachable through a tenant file handle
