# trigger-definitions

## Purpose

Keel 的持久触发定义契约：把周期/手动/webhook 触发从进程内注册变成数据库可查询、可审计的定义，引擎从数据库装载并以单租户 lease 调度，fire 继续复用幂等、审计、所有权与任务卡语义。

## ADDED Requirements

### Requirement: Trigger definitions are durable and queryable

Keel MUST persist trigger definitions with tenant, Bot, kind (`interval`/`cron`/`webhook`),
schedule, prompt, enabled, owner, `idempotency` policy (`window|caller`), `maxConcurrent`,
`catchUpLimit`, attempt/backoff settings, optional pinned session, `webhookSecretEnv`,
`webhookToleranceSec` and a revision.
The wire shape MUST be the existing `TriggerSpec`; storage columns MUST be its projection,
not a second public schema. A definition MUST be readable, creatable, updatable and
deletable through the API; the API MUST NOT return a webhook secret value. Updates MUST
support optimistic concurrency so a stale editor cannot overwrite a newer definition.

#### Scenario: create and read a weekly trigger
- **WHEN** a caller creates a cron trigger for a Bot with a prompt and weekly schedule
- **THEN** `GET /v1/triggers/{id}` returns the same definition with a revision and no secret value

#### Scenario: stale update
- **WHEN** an update carries a revision older than the stored definition
- **THEN** the update is refused with a conflict and the stored definition is unchanged

### Requirement: The database is the only scheduler source of truth

The engine MUST load enabled definitions from the database at boot and apply create,
update, delete and enable/disable changes without a restart. Product triggers MUST NOT
depend on in-process plugin registration. The canonical `plugin-system` trigger-registration
clause is replaced by the `specs/plugin-system/spec.md` delta in this change. A definition whose Bot is missing, archived or
in another tenant MUST fail closed at fire time and remain visible with a failure status.

#### Scenario: definition change takes effect live
- **WHEN** a definition is disabled while the process is running
- **THEN** no new window is scheduled, a manual fire is refused as disabled and the change is audited

#### Scenario: missing Bot
- **WHEN** a scheduled definition's Bot is archived
- **THEN** the fire fails closed with the existing Bot error and the definition reports the failure

### Requirement: One scheduler per tenant with idempotent fires

At most one scheduler per tenant MUST be active. It MUST acquire and renew a durable
lease; a process that loses the lease MUST stop scheduling immediately. On a backend with a
durable catch-up cursor (v1: PostgreSQL), a new holder MUST continue from that cursor. On
SQLite, which reports `triggers.catchup=false`, the holder MUST resume at the current
window, mark definitions `catchup=unsupported`, and MUST NOT fabricate catch-up or skipped
audit. Fire MUST keep the existing idempotency key/window semantics so a brief lease overlap
cannot commit the same turn twice. Catch-up MUST remain bounded; manual and webhook fires
MUST NOT catch up.

#### Scenario: lease takeover
- **WHEN** the active PostgreSQL scheduler stops and another process takes the lease
- **THEN** the new holder continues from the last processed window and no turn is duplicated

#### Scenario: SQLite lease takeover is bounded
- **WHEN** a SQLite scheduler restarts
- **THEN** `triggers.catchup=false` and `catchup=unsupported` are reported, scheduling resumes
  at the current window, and no catch-up or skipped audit is fabricated

#### Scenario: overlap does not double-fire
- **WHEN** two processes briefly believe they hold the scheduler lease
- **THEN** the same scheduled window still commits at most one turn via the idempotency key

### Requirement: Ownership and declaration are explicit

Every definition MUST have a server-set immutable owner from the v1 set:
`builtin`, `pack:<id>` or `user:<account>`. A client MUST NOT choose another owner. A
product-pack schedule template MUST use the same definition service with `owner=pack:<id>`.
A sidecar plugin MUST NOT declare definitions in v1; the manifest's `provides.triggers` ids
are a static inventory claim, MUST NOT be consumed into definitions, and the `plugin:<id>`
owner value MUST NOT be written. A pack-owned definition MAY be paused by a user, and that
pause MUST be visible as a user edit.

#### Scenario: client cannot forge an owner
- **WHEN** a create request carries an owner field
- **THEN** the server ignores it and records the caller as `user:<account>`

#### Scenario: pack declaration
- **WHEN** a pack applies a schedule template
- **THEN** the definition is created with `owner=pack:<id>` and is visible in the trigger list

#### Scenario: sidecar ids are not auto-declared
- **WHEN** a sidecar manifest lists `provides.triggers` ids
- **THEN** activation does not create definitions from those ids, and the ids remain inventory only

### Requirement: Fire reuses durable execution semantics

A fire MUST reuse the existing durable path: idempotent key, audit row, task card on the
fired session, Bot/account/created-by ownership and the existing typed failures for a
missing/archived Bot, disabled trigger and concurrency cap. The audit MUST identify the
definition revision and owner. Deleting a definition MUST stop future windows and remove
its cursor; an in-flight fire MAY finish under its existing idempotency key.

#### Scenario: fire creates an owned session and card
- **WHEN** a scheduled window fires
- **THEN** the turn runs as the definition's Bot with created-by attribution and an initial task card, and the audit names the definition revision

#### Scenario: delete during a fire
- **WHEN** a definition is deleted while a fire is in flight
- **THEN** the in-flight fire is not duplicated, no new window is scheduled and the cursor is removed

### Requirement: Trigger admission and cost are visible

Every fire MUST consume the existing run admission quota and respect the definition's
`maxConcurrent`; excess fires MUST receive the existing bounded busy refusal. Per-trigger
status MUST expose fires, failures, dedupes, throttled/skipped counts, the last status and
error, and `catchup` (`ok|unsupported`). Cost MUST be visible through the existing usage ledger and provider telemetry,
without inventing a price.

#### Scenario: concurrency cap
- **WHEN** a definition has `maxConcurrent: 1` and a second fire arrives while one is running
- **THEN** the second fire gets the bounded busy refusal and the throttled count increases

#### Scenario: cost visibility
- **WHEN** a scheduled turn runs
- **THEN** its model usage is recorded in the ledger under the tenant/Bot/session and is queryable without a new pricing model
