# Spec delta: ci（keel-ci-parallel）

## MODIFIED Requirements

### Requirement: Web/TUI gate runs beside the Go gates

The `web-tests` job group MUST NOT be a `needs` dependency of the Go `gates`,
`race`, `test-windows` or `image` jobs, and those jobs MUST NOT wait for it. The
job MUST appear as its own pull-request checks (`web-tests (a)`,
`web-tests (b)` and `web-tests (c)` in the sharded form) whose logs report the
shard totals and wall time.

#### Scenario: both gates start together

- **WHEN** a pull request revision starts CI
- **THEN** `web-tests`, `gates`, `race` and `test-windows` can all run
  concurrently, and no Go job lists `web-tests` under `needs`

#### Scenario: the gate is visible on the PR

- **WHEN** the run finishes
- **THEN** the pull request's checks show the `web-tests` jobs with their
  conclusions, durations and each shard's totals line

### Requirement: Runtime budget and deterministic sharding

The full suite MUST stay in one job while a CI run takes at most 25 minutes. A
run over 25 minutes MUST be split into deterministic shards that together
run every test file exactly once, proven by a checked-in manifest and a local
dry run. No test file may be unassigned or duplicated, and every shard MUST stay
fail-closed. The shard count MUST be chosen from a measured fixed per-shard
cost, not by halving the file list: every shard pays the same NSH
`nsh-extra`/TUI host build before its first test, so adding shards lowers the
parallelizable test work without lowering that build.

#### Scenario: under budget, one job

- **WHEN** the measured wall time of the single `web-tests` job is at most 25
  minutes
- **THEN** the job stays single and the measured time and budget decision are
  recorded

#### Scenario: the measured run selects the shards

- **WHEN** the single-job run `48948528550` (`e8d7afef`) is inspected
- **THEN** it shows 33m27s of job wall time (33m09s suite step) and 29m35s in the totals, over the
  budget, so the gate is the sharded form driven by
  `scripts/web-tests-shards.json` and the `--check` union proof

#### Scenario: a fixed per-shard cost bounds the shard count

- **WHEN** the two-shard run `48976643418` is inspected
- **THEN** it shows 20m22.0s suite / 23m52.8s wall for `web-tests (a)` and 19m15.0s / 22m39.7s for
  `web-tests (b)`, of which roughly 13-14 minutes is the same NSH `nsh-extra`/TUI host build in
  both jobs, so a third shard lowers the parallelizable test work to about 6.3 minutes each and
  the expected wall time to about 14-16 minutes rather than a linear halving; the shard count
  MUST NOT be raised again until that fixed build cost is removed

#### Scenario: over budget, two exhaustive shards

- **WHEN** the measured wall time exceeds 25 minutes
- **THEN** the shard matrix runs and the union of the shard manifests
  equals the full test-file list, with no overlap and no missing file; each
  shard runs the no-path suite with exactly its files in the tree

#### Scenario: no silent drop

- **WHEN** a shard manifest is compared with the full test-file list
- **THEN** every file appears exactly once; a file assigned to no shard, to
  both shards, or no longer in the checkout fails the gate before the suite
  starts

### Requirement: Web/TUI suite gates pull requests

Every pull request and main push MUST run the full web/TUI suite in the
`web-tests` job group. It MUST use `ubuntu-latest`, `timeout-minutes: 40`, and
`native-shell/setup-nsh@v1` pinned to `v0.9.0`, failing when the resolved
version is not exactly `0.9.0`. Every tracked test file under `web/` MUST run
exactly once, with no `--filter`; the single-job and multi-shard forms are defined
under "Runtime budget and deterministic sharding".

#### Scenario: pull request runs the full suite

- **WHEN** a pull request is opened or updated
- **THEN** the `web-tests` jobs check out the revision and each moves the other
  shards' test files out of `web/` before running the no-path
  `nsh test --target tui` (or the single job runs the no-path suite while the
  suite is under budget), with no `--filter`

#### Scenario: a drifted NSH version fails

- **WHEN** `native-shell/setup-nsh` resolves an NSH whose `version` output is not
  `0.9.0`
- **THEN** the job fails at the version assertion before the suite starts

#### Scenario: a runaway suite stops

- **WHEN** the suite runs longer than the job's `timeout-minutes: 40`
- **THEN** the job is cancelled and reported as failed, not as a pass

## ADDED Requirements

### Requirement: The Go gate is two parallel lanes

The Linux Go gate MUST be two independent jobs: `gates` (static/behavior checks
that need neither `-race` nor a product build) and `race`
(`go test -race -p 1 -timeout 30m ./...`). Both MUST run the same commands as
the former single job, MUST fail the change on any failure, and MUST NOT carry
`continue-on-error`, an allowed-failure list or a retry. The `image` job MUST
require both, so neither lane can be skipped.

#### Scenario: parallel lanes

- **WHEN** a pull request revision starts CI
- **THEN** `gates` and `race` start together and a failure in either fails the
  run, with the failing lane named in the check list

#### Scenario: no check was dropped in the split

- **WHEN** the `gates` steps are compared with the former `test` job
- **THEN** every step except `go test -race` is present once, and the race
  command appears once in `race` with its PostgreSQL service

#### Scenario: the image cannot bypass a lane

- **WHEN** `gates` or `race` fails
- **THEN** `image` does not build, because it requires both jobs
