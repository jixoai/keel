# work-navigation delta (keel-pin-version)

## ADDED Requirements

### Requirement: A pin order version never repeats for an account

The `sort_version` a client sends back as its optimistic-concurrency token MUST
be monotonic per account and MUST NOT be derived from the current pin rows.

The version MUST be issued from a durable per-account counter, so removing every
pin and pinning sessions again continues from the last issued number instead of
restarting it.

#### Scenario: unpinning everything does not reset the token

- **WHEN** a reader unpins every session, and then pins sessions again
- **THEN** the `sortVersion` returned by the new pins MUST be greater than the
  highest version issued before the set became empty
- **AND** a client that still holds the pre-reset `sortVersion` MUST get `409
  pin_version_conflict` instead of having its order accepted

#### Scenario: a first mutation on an existing database continues upward

- **WHEN** the account's pin counter row does not exist yet, but
  `session_pins` already holds rows from an earlier build
- **THEN** the counter MUST be seeded from the highest `sort_version` already on
  disk
- **AND** the first mutation MUST issue a version strictly above that seed
