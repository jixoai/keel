# ci delta (keel-test-windows-ci-timeout)

## ADDED Requirements

### Requirement: Windows gate timeout matches the measured suite

The Windows compile and unit gate job MUST allow enough wall time for the full
`go test -p 1 ./...` suite on a hosted Windows runner: the job's
`timeout-minutes` MUST be 45, not 30, so a slow runner is not cancelled at the
cap before a test fails; the suite commands and per-test budgets MUST stay
unchanged, and a genuinely hung job still cancels.

#### Scenario: slow runner keeps headroom

- **WHEN** the hosted Windows runner's job wall time reaches 31 minutes (a
  ~28-minute `go test` suite plus job setup)
- **THEN** the job is still running under the 45-minute `timeout-minutes` and
  reports its real pass/fail result instead of being cancelled at a 30-minute
  boundary
- **AND** the `test-windows` job declares `timeout-minutes: 45`

#### Scenario: a hung job still cancels

- **WHEN** a Windows test hangs indefinitely
- **THEN** the job is cancelled at the 45-minute `timeout-minutes` cap and the
  run is reported failed
