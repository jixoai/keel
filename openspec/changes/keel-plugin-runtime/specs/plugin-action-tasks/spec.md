# plugin-action-tasks Specification

## Purpose

Defines the durable envelope for mutating plugin actions: state, lease,
idempotency, settlement, unknown outcomes and recovery. The task table is
tenant data, not a general workflow engine.

## ADDED Requirements

### Requirement: Every mutating plugin action is a durable task

Before any mutating call is sent to a process plugin, the host MUST persist a
task in the tenant database with a plugin ID, method, payload, payload
fingerprint and idempotency key. Enqueue MUST be idempotent by
`(tenant, plugin, method, idempotency_key)`: a duplicate returns the existing
task, including a settled outcome. Reusing a key with a different payload MUST
fail with an idempotency-conflict error.

#### Scenario: duplicate enqueue
- **WHEN** the same action is enqueued twice with the same key and payload
- **THEN** exactly one task row exists
- **AND** both calls return the same task ID

#### Scenario: key reuse with different payload
- **WHEN** an existing key is enqueued with a different payload
- **THEN** the request fails with an idempotency-conflict error
- **AND** the existing task is unchanged

### Requirement: Execution is leased and single-owner

A dispatcher MUST move `pending` to `running` only by acquiring a lease with an
owner and expiry, using a database-level single-winner operation. A second
dispatcher MUST NOT execute a task already leased. Settlement from a stale or
expired lease MUST be refused. The lease MUST be renewable while the call is in
flight.

#### Scenario: concurrent dispatchers
- **WHEN** two dispatchers claim the same pending task
- **THEN** one receives the task and the other receives none
- **AND** the plugin is called at most once

### Requirement: Unknown outcomes are explicit

If a call returns `ErrOutcomeUnknown`, the connection is lost after sending, or
a lease expires, the task MUST enter `unknown`; it MUST NOT be silently retried.
`Resolve(plugin, method, key)` MUST settle it from the plugin's durable
idempotency record. If the plugin has no record, the task MAY return to
`pending` only when the action is declared retry-safe; otherwise it MUST fail
with `outcome_unknown`.

#### Scenario: kernel crash during a call
- **WHEN** the kernel dies while a task is `running`
- **THEN** the next startup marks the task `unknown`
- **AND** resolving it consults the plugin's stored outcome

#### Scenario: non-idempotent unknown
- **WHEN** a non-retry-safe task is `unknown` and the plugin has no record
- **THEN** the task fails with `outcome_unknown`
- **AND** the plugin is not called again automatically

### Requirement: Recovery is bounded and tenant-scoped

A startup reclaimer MUST mark expired `running` tasks `unknown`, settle or
requeue eligible tasks, and fail tasks that exceed the retry budget with
`attempts_exhausted`. Every query and transition MUST be scoped by tenant; a task
MUST never be visible or claimable by another tenant.

#### Scenario: attempts exhausted
- **WHEN** a retry-safe task reaches its maximum attempts without success
- **THEN** it ends `failed` with `attempts_exhausted`
- **AND** it is not silently dropped

### Requirement: External services do not write primary tables

MCP connection pools, BU/CU bridges and SSE fan-out MUST keep only ephemeral
in-memory connection state. A mutating operation from those services MUST go
through the task enqueue path; it MUST NOT write session, event or task tables
directly.

#### Scenario: SSE fan-out
- **WHEN** an external event needs a plugin mutation
- **THEN** the service enqueues a task
- **AND** the dispatcher, not the SSE handler, performs the plugin call
