# Harness-core delta (keel-composer-model-context-access)

## ADDED Requirements

### Requirement: Session access mode is durable and inherited

The session record MUST persist `accessMode` (`ask|auto|full`, default `ask`)
on SQLite (tenant schema migration v35; SQLite is the only engine, #749).
Reads and writes MUST be tenant-scoped; a foreign or missing session MUST be
`ErrNoSession`. Child sessions created by `CreateSessionLikeParent` or
`CreateSpawnedSession` MUST start with their parent's mode, written in the same
INSERT/first transaction as the child row (never a separate inheriting write);
the store exposes `TransitionSessionAccessMode` returning the exact
before/after pair read and written in one transaction.

#### Scenario: round-trip

- **WHEN** a session's mode is set to `auto` and read back
- **THEN** the read reports `auto`; setting `auto` again reports `changed:false`

#### Scenario: inheritance

- **WHEN** a parent session in `full` mode creates a sub-agent child (spawned
  with a member Bot, or a bindingless fork)
- **THEN** the child session reports `full` from the moment it exists

#### Scenario: foreign tenant invisible

- **WHEN** a tenant A caller sets or reads tenant B's session mode
- **THEN** the result is not found / refused, and tenant B's row is unchanged

### Requirement: Access mode changes are audited

Every accepted change MUST append one `auth_events` row kind
`session.access_mode` carrying the old and new mode and the actor, never
content; an unchanged write MUST write no duplicate audit row.

#### Scenario: accepted change audited once

- **WHEN** the mode changes from `ask` to `full` and then is written `full` again
- **THEN** exactly one `session.access_mode` audit row exists with before
  `ask` and after `full`
