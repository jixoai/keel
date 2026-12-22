# storage-dialects Specification

## ADDED Requirements

### Requirement: MCP OAuth pending operations retry transient PostgreSQL contention

On PostgreSQL, `PruneMCPOAuthPending` and `StartMCPOAuthPending` MUST retry
transient concurrency failures (`40P01`, `40001`, `55P03`, and `57014` scoped
to these two operations) with a budget of 4 attempts and a `10+attempt*20ms`
backoff between attempts. Non-transient failures and a done context MUST return
immediately; `57014` MUST NOT enter the adapter-wide `storage.ErrTransient`
taxonomy.

#### Scenario: concurrent prune and start hit a PostgreSQL deadlock

- **WHEN** concurrent pruners and pending starts contend on
  `mcp_oauth_pending` and PostgreSQL aborts one statement with `40P01`
- **THEN** the store replays the DELETE or the whole start transaction within
  the 4-attempt budget and returns success

#### Scenario: retry budget is exhausted or context cancels

- **WHEN** every attempt fails transiently, or the caller's context is canceled
- **THEN** the method stops after at most 4 attempts (or immediately on
  cancellation) and returns the last transient error (or `ctx.Err()`)
- **AND** permanent failures (e.g. `23505`) surface on the first attempt

### Requirement: MCP OAuth pending operations keep their idempotent semantics

`PruneMCPOAuthPending` MUST remain an idempotent DELETE with the same predicate
and report the successful attempt's `RowsAffected`; an unexpired, unconsumed
row MUST NOT be deleted by any attempt. `StartMCPOAuthPending` MUST replay the
whole transaction from a fresh `Begin` (advisory lock, supersede, insert,
commit), keeping the one-active partial unique index. SQLite MUST NOT retry
either method.

#### Scenario: start replay leaves no partial state

- **WHEN** a start transaction aborts transiently after the supersede or insert
- **THEN** the replay begins a fresh transaction and leaves exactly one active
  pending row per (tenant, server)
- **AND** an unexpired, unconsumed pending row survives the churn

#### Scenario: SQLite path unchanged

- **WHEN** the store runs on SQLite
- **THEN** `PruneMCPOAuthPending` and `StartMCPOAuthPending` keep their existing
  behavior without the PostgreSQL retry loop
