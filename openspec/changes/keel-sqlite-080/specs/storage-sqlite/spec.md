# storage-sqlite

## ADDED Requirements

### Requirement: The production driver is pinned to v0.8.0

`go.mod` MUST require `github.com/liustack/sqlite v0.8.0`. MVS MUST select
v0.8.0 even though `github.com/jixoai/keel-board v0.2.1` requires v0.6.1.
`go mod tidy` MUST leave `go.sum` with only the v0.8.0 module and go.mod
hashes, with no unrelated dependency churn.

#### Scenario: module graph resolves the pinned driver

- **WHEN** `go mod tidy` has run and `go list -m all` is evaluated
- **THEN** `github.com/liustack/sqlite` resolves to `v0.8.0`
- **AND** `github.com/jixoai/keel-board v0.2.1` still resolves
- **AND** `go.sum` gains exactly the v0.8.0 module hash and go.mod hash

### Requirement: The driver upgrade does not change the database format

The v0.8.0 driver MUST keep the embedded SQLite 3.54.1 engine and the existing
on-disk format. The tenant schema MUST stay at v24 and the control schema at
v4. The upgrade MUST NOT add a migration, a schema bump or a DB-format shim.

#### Scenario: a v24 database round-trips across the driver boundary

- **WHEN** a v24 database is created and written by v0.6.1, closed, and reopened
  by v0.8.0
- **THEN** `CheckReady` succeeds and the old row is readable
- **AND** a new row is writable and `PRAGMA integrity_check` returns `ok`

### Requirement: WAL governor invariants hold on the new driver

On v0.8.0 the WAL governor MUST keep its observable invariants: after a
successful RESTART the active WAL is at most 1.25x the configured limit, the
active WAL never exceeds the `-wal` file size, PASSIVE does not shrink `-wal`,
and close TRUNCATE leaves `-wal` at zero bytes.

#### Scenario: governed growth and shutdown

- **WHEN** the WAL governor tests run on v0.8.0
- **THEN** `TestWALGovernorBoundsGrowthAfterReaderReleases` observes active WAL
  at most 1.25x the limit after the reader releases
- **AND** `TestWALStatProbeIsConservative` observes active WAL no larger than
  the `-wal` file and no shrink across PASSIVE
- **AND** `TestCloseTruncatesWAL` leaves `-wal` empty or absent