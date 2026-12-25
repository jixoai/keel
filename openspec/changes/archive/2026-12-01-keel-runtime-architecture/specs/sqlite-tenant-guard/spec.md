# sqlite-tenant-guard Specification

## Purpose

Defines the SQLite tenant isolation enforcement: an immutable file identity plus guard triggers and a guarded runtime connection authorizer, with no writable scope table or trusted-callback exception.

## ADDED Requirements

### Requirement: The file identity is the sole tenant authority

Every tenant file MUST pin exactly one tenant in `main.tenant_meta`. Before any
tenant row write, guard triggers MUST compare `NEW.tenant_id` (INSERT/UPDATE) and
`OLD.tenant_id` (UPDATE/DELETE) to that single row. There MUST be no writable
scope table, transaction variable or caller-supplied value that can change the
decision.

```sql
SELECT RAISE(ABORT, 'keel: tenant guard: row tenant differs from tenant_meta')
WHERE NEW.tenant_id IS NULL
   OR NEW.tenant_id IS NOT (SELECT tenant_id FROM main.tenant_meta WHERE id = 1);
```

The reference to `main.tenant_meta` MUST be qualified so a temp table cannot
shadow the authority. UPDATE MUST check both `NEW` and `OLD`, so a row cannot be
moved between tenants by rewriting `tenant_id`.

#### Scenario: cross-tenant insert, update and delete
- **WHEN** a callback on tenant A's file inserts, updates or deletes a row whose
  tenant_id is B
- **THEN** the database aborts the statement
- **AND** B's row is unchanged

#### Scenario: NULL tenant_id
- **WHEN** a write supplies a NULL tenant_id
- **THEN** the guard aborts before the column constraint is considered

#### Scenario: missing identity
- **WHEN** a tenant row write runs against a file with no tenant_meta row
- **THEN** the write aborts (the subquery is NULL); absence is never permission

### Requirement: tenant_meta is immutable after the pin

The identity row MUST NOT be updatable or deletable through any connection.
`BEFORE UPDATE`, `BEFORE DELETE` and `BEFORE INSERT`-when-a-row-exists triggers
MUST abort with a guard error. `INSERT OR REPLACE` MUST NOT be able to replace
the identity; `recursive_triggers` MUST be enabled so REPLACE fires the
DELETE-trigger path.

#### Scenario: identity rewrite
- **WHEN** any statement updates or deletes tenant_meta
- **THEN** the statement aborts with a tenant-guard error
- **AND** the pinned tenant is unchanged

#### Scenario: replace the pin
- **WHEN** `INSERT OR REPLACE INTO tenant_meta` targets the existing row
- **THEN** the insert/delete trigger path aborts
- **AND** the original pin remains

### Requirement: The runtime connection cannot alter the guard

Tenant files MUST be served by a guarded connection mode whose per-connection
authorizer denies:

- main-schema DDL: CREATE/DROP/ALTER TABLE, CREATE/DROP TRIGGER, CREATE/DROP
  VIEW, CREATE/DROP VIRTUAL TABLE and explicitly named CREATE/DROP INDEX;
- INSERT, UPDATE and DELETE on `tenant_meta`;
- `PRAGMA writable_schema`;
- ATTACH and DETACH.

A privileged connection that may DDL and write the identity MUST exist only for
the duration of `Open`/`Migrate` and MUST NOT be handed to callers. Automatic
query-planner indexes MUST remain allowed. The policy applies to
`TenantScoped`, `TenantTransaction`, every Store write helper and a bare
`Exec` on the tenant handle.

#### Scenario: drop or replace a guard trigger
- **WHEN** a callback executes `DROP TRIGGER`, `CREATE TRIGGER` or rewrites
  tenant_meta
- **THEN** the authorizer denies the statement
- **AND** the next open also drops and recreates every guard trigger

#### Scenario: writable schema
- **WHEN** a callback sets `PRAGMA writable_schema = ON`
- **THEN** the authorizer denies it

### Requirement: Identity is verified before migrations

The adapter MUST receive the requested tenant id and whether the catalog says
the file is initialized. Before any migration DDL/DML it MUST:

- refuse an existing Keel tenant file whose `tenant_meta` names another tenant;
- refuse an initialized file with no pin;
- pin a fresh file as soon as the v1 schema creates `tenant_meta`;
- pin an existing-but-unpinned file only when the catalog explicitly says it is
  uninitialized.

A rejected open MUST NOT advance `user_version`, write migration rows or run
pending DML.

#### Scenario: wrong file with a pending migration
- **WHEN** a file pinned to tenant B is opened as tenant A while a migration
  that would insert a row is pending
- **THEN** the open fails with an identity error before the migration
- **AND** `user_version` is unchanged and the migration wrote no rows

#### Scenario: fresh file
- **WHEN** a new tenant file is opened with its tenant id
- **THEN** tenant_meta is pinned inside the migration transaction and the guard
  is installed before the open returns

### Requirement: Triggers are installed and refreshed dynamically

Every table in main with a `tenant_id` column MUST carry BEFORE INSERT, UPDATE
and DELETE triggers. Installation MUST NOT be a versioned migration.

- On every open, all guard triggers (including the identity triggers) MUST be
  dropped and recreated from the current binary's SQL, so a replaced permissive
  body cannot survive.
- During a migration, missing triggers MUST be created immediately after a
  statement that can create or alter a table, so a later statement in the same
  migration cannot insert a foreign tenant id into the new table.
- The legacy writable `keel_scope` table MUST be dropped if present.
- Control/catalog tables MUST NOT be tenant-guarded.

#### Scenario: later migration adds a tenant table
- **WHEN** a migration creates a table with tenant_id and then backfills a
  foreign tenant id in the same migration
- **THEN** the backfill aborts and the whole migration rolls back
- **AND** a backfill with the file's tenant succeeds

#### Scenario: replaced trigger body
- **WHEN** an older binary or an operator replaced a guard trigger with a
  permissive body
- **THEN** the next open drops and recreates it from the authoritative SQL

### Requirement: Non-guardable tenant schemas fail closed

A table with a nullable `tenant_id` MUST fail the open with a typed error
(`ErrNullableTenantID`). A virtual table that declares `tenant_id` MUST fail
with a typed error (`ErrVirtualTenantTable`) because SQLite virtual tables
cannot carry BEFORE triggers. A virtual table without `tenant_id` is not
tenant-owned and MAY be skipped.

#### Scenario: nullable tenant_id
- **WHEN** a tenant-owned table declares `tenant_id` without `NOT NULL`
- **THEN** opening the file fails with the nullable-tenant-id typed error

#### Scenario: virtual table
- **WHEN** a virtual table declares a `tenant_id` column
- **THEN** opening the file fails with the virtual-table typed error

### Requirement: Raw tenant callbacks are not trusted for identity

`TenantScoped`/`TenantTransaction` MAY execute raw SQL, but the database
identity and triggers MUST be the authority. A callback that supplies another
tenant id MUST fail; the API MUST NOT be documented as a trusted exception.
The callbacks still run in one explicit transaction on one file for atomicity
and writer serialization, but no transaction-local scope is involved.
`BeginTenant` MUST re-assert the file identity on that connection.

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
- **THEN** no tenant-file trigger or tenant authorizer runs
- **AND** the catalog is not reachable through a tenant file handle