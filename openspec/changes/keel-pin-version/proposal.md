# Proposal: keel-pin-version

## Why

`keel-work-ia` shipped account-scoped session pins with an optimistic-concurrency
token (`session_pins.sort_version`) so a second device's stale `sortVersion`
gets `409 pin_version_conflict` instead of silently overwriting someone else's
order. The A-axis review of that change found the token can **wrap**: the
current version is derived as `MAX(sort_version)` over the owner's live pin rows
(`internal/store/projects.go` `pinVersion`), so

1. unpinning every session leaves no rows;
2. `MAX(...)` over an empty set is `NULL`, and the code reports version `0`;
3. pinning the same sessions again starts from `0` and climbs back through the
   same integers.

A client that held `sortVersion = 2` from before the reset therefore matches
again and succeeds, overwriting the order another device just established.
Correctness of the guard depends on the version being **monotonic for the
account**, not on the current row set.

Recorded as open item **A6** in `openspec/changes/keel-work-ia/tasks-addendum.md`
during that change's review; it was deliberately left out of the merging lane
because it needs a schema change of its own.

## What Changes

- New tenant-scoped table `pin_sort_state(tenant_id, owner_account_id,
  version, updated_at)` holding the **last issued** version per account.
- `PinSession`, `UnpinSession` and `ReorderSessionPins` read and bump that row
  instead of deriving the version from `MAX(sort_version)`. The version is
  issued under the same owner advisory lock that already serialises these
  mutations, so the read-modify-write is safe.
- The issued version is also written onto each `session_pins` row
  (`sort_version`), so "the version of the pin set" stays readable from the rows
  for audit, but **authority moves to `pin_sort_state`**.
- A first mutation for an account with no state row seeds it from the highest
  `sort_version` already on disk, so an existing database continues to hand out
  increasing numbers rather than restarting at 1.
- PostgreSQL and SQLite both get the table; SQLite bumps its tenant schema
  version; the table joins `rlsTenantTables`.

## Impact

- Affected specs: `work-navigation` (the pin ordering requirement's concurrency
  scenario gains the reset case).
- Affected code: `internal/store/projects.go`, `internal/store/schema.sql`,
  `internal/store/sqliteadapter/schema.go`, `internal/store/rls.go`, plus the
  store tests (SQLite and PG parity).
- No HTTP route, error code, CLI surface or web contract changes: the token is
  opaque to clients and a stale one still answers `409 pin_version_conflict`.
- Alpha stage: no compatibility shim. A database without the table is expected
  to be migrated by the normal SQLite schema step / PG `CREATE TABLE IF NOT
  EXISTS` on boot.
