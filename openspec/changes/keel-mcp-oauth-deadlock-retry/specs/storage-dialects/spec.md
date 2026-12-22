# storage-dialects Specification

## ADDED Requirements

### Requirement: MCP OAuth pending housekeeping replays transient PostgreSQL contention

On PostgreSQL, `PruneMCPOAuthPending` and `StartMCPOAuthPending` MUST retry the
normalized transient concurrency failures (`40P01` deadlock, `40001`
serialization failure, `55P03` lock unavailable, and `57014` statement timeout
on these two idempotent operations) with a bounded budget of 4 attempts and a
`10 + attempt*20ms` backoff, returning immediately on a non-transient failure or
when the caller's context is done. The retry budget and backoff MUST match the
existing notification-device whole-transaction retry pattern.

`PruneMCPOAuthPending` MUST remain a single-table idempotent DELETE with the same
predicate and MUST report the `RowsAffected` of the successful attempt: an
unexpired, unconsumed row MUST NOT be deleted by any attempt or replay.
`StartMCPOAuthPending` MUST replay the whole transaction from a fresh `Begin`
(the per-(tenant, server) transaction advisory lock, supersede of the active
row, insert of the new row, commit) so an aborted attempt leaves no partial
state; the advisory lock and the one-active partial unique index MUST remain
unchanged. `57014` MUST NOT be added to the adapter-wide `storage.ErrTransient`
classification; it is scoped to these pending operations. SQLite MUST NOT retry
these methods (its write coordinator serializes writers).

#### Scenario: concurrent prune and start hit a PostgreSQL deadlock

- **WHEN** concurrent pruners and pending starts (or direct expired-row inserts)
  contend on `mcp_oauth_pending` and PostgreSQL aborts one statement with
  `40P01`
- **THEN** the store replays the DELETE or the whole start transaction within
  the 4-attempt budget and returns success
- **AND** the unexpired, unconsumed pending row survives and exactly one active
  row per (tenant, server) remains after the churn

#### Scenario: retry budget is exhausted or context cancels

- **WHEN** every attempt fails with a transient error, or the caller's context
  is canceled between attempts
- **THEN** the method stops after at most 4 attempts (or immediately on
  cancellation) and returns the last transient error (or `ctx.Err()`)
- **AND** permanent failures (e.g. `23505` conflict) surface on the first
  attempt without replay

#### Scenario: SQLite path unchanged

- **WHEN** the store runs on SQLite
- **THEN** `PruneMCPOAuthPending` and `StartMCPOAuthPending` keep their existing
  behavior without the PostgreSQL retry loop
