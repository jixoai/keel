# Spec delta: ci（keel-ci-web-tests）

## ADDED Requirements

### Requirement: Web/TUI suite gates pull requests

Every pull request and main push MUST run the full web/TUI suite in the
`web-tests` job group. It MUST use `ubuntu-latest`, `timeout-minutes: 40`, and
`native-shell/setup-nsh@v1` pinned to `v0.9.0`, failing when the resolved
version is not exactly `0.9.0`. Every tracked test file under `web/` MUST run
exactly once, with no `--filter`; the single-job and two-shard forms are defined
under "Runtime budget and deterministic sharding".

#### Scenario: pull request runs the full suite

- **WHEN** a pull request is opened or updated
- **THEN** the `web-tests` jobs check out the revision and each moves the other
  shard's test files out of `web/` before running the no-path
  `nsh test --target tui` (or the single job runs the no-path suite while the
  suite is under budget), with no `--filter`

#### Scenario: a drifted NSH version fails

- **WHEN** `native-shell/setup-nsh` resolves an NSH whose `version` output is not
  `0.9.0`
- **THEN** the job fails at the version assertion before the suite starts

#### Scenario: a runaway suite stops

- **WHEN** the suite runs longer than the job's `timeout-minutes: 40`
- **THEN** the job is cancelled and reported as failed, not as a pass

### Requirement: The web/TUI gate fails closed

Every `web-tests` job MUST fail the change on any failing test. Neither the
workflow nor the shard runner may carry an allowed-failure/quarantine list,
retry a failure to green, or use `continue-on-error`; the runner propagates
the suite's non-zero exit. Native-only cases MUST stay visible in the output and
totals, never deleted, filtered out or counted as passes.

#### Scenario: a broken board assertion turns the job red

- **WHEN** one assertion in `web/src/data/board.test.ts` is deliberately broken
  and the revision is pushed
- **THEN** the `web-tests` job fails on that revision, and a follow-up revision
  that restores the assertion passes

#### Scenario: native-only skips are visible

- **WHEN** the suite reaches a case tagged native-only (it needs
  `KEEL_AGENT_URL` and a real AppKit host)
- **THEN** the runner prints it as `○ ... skipped` and the totals report it as
  skipped, separate from the passed count

#### Scenario: no masking configuration

- **WHEN** the `web-tests` job group is inspected
- **THEN** the suite steps have no `continue-on-error`, no retry wrapper and no
  allowed-failure list, and the shard runner propagates a failing suite exit

### Requirement: Web/TUI gate runs beside the Go gates

The `web-tests` job group MUST NOT be a `needs` dependency of the Go `test`,
`test-windows` or `image` jobs, and those jobs MUST NOT wait for it. The job
MUST appear as its own pull-request checks (`web-tests (a)` and
`web-tests (b)` in the sharded form) whose logs report the shard totals and
wall time.

#### Scenario: both gates start together

- **WHEN** a pull request revision starts CI
- **THEN** `web-tests`, `test` and `test-windows` can all run concurrently, and
  no Go job lists `web-tests` under `needs`

#### Scenario: the gate is visible on the PR

- **WHEN** the run finishes
- **THEN** the pull request's checks show the `web-tests` jobs with their
  conclusions, durations and each shard's totals line

### Requirement: Runtime budget and deterministic sharding

The full suite MUST stay in one job while a CI run takes at most 25 minutes. A
run over 25 minutes MUST be split into two deterministic shards that together
run every test file exactly once, proven by a checked-in manifest and a local
dry run. No test file may be unassigned or duplicated, and both shards MUST stay
fail-closed.

#### Scenario: under budget, one job

- **WHEN** the measured wall time of the single `web-tests` job is at most 25
  minutes
- **THEN** the job stays single and the measured time and budget decision are
  recorded

#### Scenario: the measured run selects the shards

- **WHEN** the single-job run `48948528550` (`e8d7afef`) is inspected
- **THEN** it shows 33m27s of job wall time (33m09s suite step) and 29m35s in the totals, over the
  budget, so the gate is the two-shard form with
  `scripts/web-tests-shards.json` and the `--check` union proof

#### Scenario: over budget, two exhaustive shards

- **WHEN** the measured wall time exceeds 25 minutes
- **THEN** the two-shard matrix runs and the union of the shard manifests
  equals the full test-file list, with no overlap and no missing file; each
  shard runs the no-path suite with exactly its files in the tree

#### Scenario: no silent drop

- **WHEN** a shard manifest is compared with the full test-file list
- **THEN** every file appears exactly once; a file assigned to no shard, to
  both shards, or no longer in the checkout fails the gate before the suite
  starts

### Requirement: Documentation records the wired gate

`docs/WEBUI.md` MUST document the `web-tests` CI job, its runtime budget and
shard decision, and that issue #199 is wired. It MUST distinguish the two
native-only skips from native acceptance: a green TUI job is not a substitute
for the `--target macos` native evidence.

#### Scenario: a reader finds the gate

- **WHEN** a reader opens the web test-evidence section of `docs/WEBUI.md`
- **THEN** it names the `web-tests` job, the pinned NSH version, the skip rule
  and the 25-minute budget decision
