# ci Specification

## Purpose

Continuous compile and unit coverage for the Windows product, so platform
regressions are caught on every push without treating a green CI job as
published-asset real-machine acceptance.

## Requirements

### Requirement: Windows compile and unit gate

Every push and pull request MUST run a native Windows amd64 job that executes
`gofmt`, `go vet`, `go test` and `go build`. The shipped commands MUST build on
Windows. The job MUST NOT require a PostgreSQL service; tests that need
`KEEL_TEST_DSN` MUST skip instead of failing. Unix-only developer harnesses MAY
be excluded by build tags.

#### Scenario: push and pull request
- **WHEN** a commit is pushed or a pull request is opened
- **THEN** the Windows job runs and fails the change on a gofmt, vet, test or
  build error

#### Scenario: no PostgreSQL service
- **WHEN** the Windows job runs without `KEEL_TEST_DSN`
- **THEN** PostgreSQL integration tests skip and the unit tests plus the build
  still gate the change

#### Scenario: shipping commands build
- **WHEN** the Unix-only chaos/e2e/r1diff/mcpappload harnesses are excluded
- **THEN** `cmd/keel` and `cmd/runtime` still build on Windows amd64

### Requirement: Windows CI is not release verification

A green Windows CI job MUST NOT be described as verification of a published
Windows asset. Real-asset launch, runtime extraction and `/v1/ready` acceptance
remain a separate real-machine gate.

#### Scenario: release claim
- **WHEN** the Windows CI job passes but no published asset was launched on a
  real Windows machine
- **THEN** the release is not described as Windows-verified
