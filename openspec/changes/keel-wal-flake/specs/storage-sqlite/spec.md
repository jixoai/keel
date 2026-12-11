# storage-sqlite delta (keel-wal-flake)

## ADDED Requirements

### Requirement: WAL regression coverage waits on state within a bounded deadline

WAL governor and stat-probe regression tests MUST sample the active WAL with
`PRAGMA wal_checkpoint(PASSIVE)` and MUST retry a failed sample with backoff
until a bounded readiness deadline instead of failing on the first context
timeout. A single attempt MUST remain bounded by the production measurement
budget, so a timeout still means a stalled query rather than a shorter test
timeout. A sample MUST be accepted only if it completed within the readiness
deadline. A sample that starts inside the deadline but returns after it MUST be
recorded as an overrun sample and MUST NOT satisfy the assertion, even when its
byte value would otherwise pass. The total readiness deadline MUST be 5s on
non-Windows hosts and MUST be multiplied by an explicit, documented factor
(currently 3×, 15s) on Windows to absorb antivirus and metadata-I/O stalls.

The OS multiplier MUST apply only to readiness/waiting time. It MUST NOT change
the asserted byte bounds: after a successful RESTART the active WAL MUST still
be at most 1.25× the configured limit, and the PASSIVE measurement MUST still be
at most the `-wal` file size (and PASSIVE MUST NOT shrink that file). These
tests MUST NOT be disabled via `testing.Short()`, listed as allowed failures, or
deleted to make CI green.

When the deadline is exceeded, the failure MUST report every observed sample
(duration and byte count or error) and the total elapsed time.

#### Scenario: transient PASSIVE stall

- **WHEN** the first PASSIVE attempt exceeds its bounded attempt timeout, as
  seen under Windows CI I/O stalls
- **THEN** the test retries with backoff until a sample succeeds or the
  readiness deadline expires
- **AND** it asserts the unchanged byte bounds against the successful sample

#### Scenario: sample finishes after the deadline

- **WHEN** a PASSIVE sample starts before the readiness deadline but returns
  after it with a successful byte count
- **THEN** the test records it as an overrun sample and does not accept it
- **AND** it fails with the overrun sample in the trace rather than passing
  silently

#### Scenario: genuine deadline overrun

- **WHEN** every PASSIVE attempt fails until the readiness deadline
- **THEN** the test fails with the per-attempt durations/errors and the elapsed
  time
- **AND** it does not silently pass or skip

#### Scenario: Windows readiness allowance

- **WHEN** the test runs on Windows
- **THEN** the readiness window is the documented 3× base window
- **AND** the governor 1.25× limit and stat upper-bound assertions are
  identical to the ones used on Linux

#### Scenario: stat probe stays conservative

- **WHEN** the active WAL is measured after writes
- **THEN** the active size is at most the `-wal` file size observed before
  PASSIVE
- **AND** the file size after PASSIVE is not smaller than before
