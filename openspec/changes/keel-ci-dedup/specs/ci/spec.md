# Spec delta: ci（keel-ci-dedup）

## MODIFIED Requirements

### Requirement: Windows compile and unit gate

Every push to `main` and every pull request MUST run a native Windows amd64 job
that executes `gofmt`, `go vet`, `go test` and `go build`. The shipped commands
MUST build on Windows. The job MUST NOT require a PostgreSQL service; tests that
need `KEEL_TEST_DSN` MUST skip instead of failing. Unix-only developer harnesses
MAY be excluded by build tags.

#### Scenario: push and pull request

- **WHEN** a commit is pushed to `main` or a pull request is opened or updated
- **THEN** the Windows job runs and fails the change on a gofmt, vet, test or
  build error

#### Scenario: no PostgreSQL service

- **WHEN** the Windows job runs without `KEEL_TEST_DSN`
- **THEN** PostgreSQL integration tests skip and the unit tests plus the build
  still gate the change

#### Scenario: shipping commands build

- **WHEN** the Unix-only chaos/e2e/r1diff/mcpappload harnesses are excluded
- **THEN** `cmd/keel` and `cmd/runtime` still build on Windows amd64

## ADDED Requirements

### Requirement: One full CI run per pull request revision

The CI workflow MUST run once per pull request revision. Its `push` trigger
MUST be limited to `main`; a PR branch commit MUST be covered by `pull_request`
and MUST NOT also start a duplicate `push` run. `workflow_dispatch` and the
nightly `schedule` MUST stay. Release packaging MUST remain tag-only in
`release.yml`; a pull request MUST NOT trigger packaging.

#### Scenario: PR branch commit

- **WHEN** a commit lands on a branch with an open pull request
- **THEN** exactly one CI run starts for that revision, from `pull_request`, and
  the same SHA has no second `push` run

#### Scenario: main push

- **WHEN** a commit lands on `main`
- **THEN** the CI workflow still starts from the `push` event

#### Scenario: tag push

- **WHEN** a `v*` tag is pushed
- **THEN** `release.yml` runs and `ci.yml` does not start from that tag
