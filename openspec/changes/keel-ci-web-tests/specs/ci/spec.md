# Spec delta: ci（keel-ci-web-tests）

## ADDED Requirements

### Requirement: Web/TUI suite gates pull requests

Every pull request and every push to `main` MUST run the full
`nsh test --target tui` suite in a CI job named `web-tests`. The job MUST run on
`ubuntu-latest` with `timeout-minutes: 40`, install NSH with
`native-shell/setup-nsh@v1` pinned to `v0.9.0`, and fail when the resolved
version output is not exactly `0.9.0`. The suite invocation MUST NOT name a path
or use `--filter`, so every test file under `web/` runs.

#### Scenario: pull request runs the full suite

- **WHEN** a pull request is opened or updated
- **THEN** the `web-tests` job checks out the revision and runs
  `cd web && nsh test --target tui` with no path and no `--filter`

#### Scenario: a drifted NSH version fails

- **WHEN** `native-shell/setup-nsh` resolves an NSH whose `version` output is not
  `0.9.0`
- **THEN** the job fails at the version assertion before the suite starts

#### Scenario: a runaway suite stops

- **WHEN** the suite runs longer than the job's `timeout-minutes: 40`
- **THEN** the job is cancelled and reported as failed, not as a pass

### Requirement: The web/TUI gate fails closed

The `web-tests` job MUST fail the change on any failing test. It MUST NOT carry
an allowed-failure or quarantine list, MUST NOT retry failing tests to turn a
failure green, and MUST NOT set `continue-on-error` on the suite step. A
native-only test that cannot run under the TUI host MUST remain visible in the
runner output and totals; it MUST NOT be deleted, filtered out, or counted as a
pass.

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

- **WHEN** the `web-tests` job is inspected
- **THEN** the suite step has no `continue-on-error`, no retry wrapper and no
  allowed-failure list

### Requirement: Web/TUI gate runs beside the Go gates

The `web-tests` job MUST NOT be a `needs` dependency of the Go `test`,
`test-windows` or `image` jobs, and those jobs MUST NOT wait for it. The job
MUST appear as its own pull-request check whose log reports the suite totals and
wall time.

#### Scenario: both gates start together

- **WHEN** a pull request revision starts CI
- **THEN** `web-tests`, `test` and `test-windows` can all run concurrently, and
  no Go job lists `web-tests` under `needs`

#### Scenario: the gate is visible on the PR

- **WHEN** the run finishes
- **THEN** the pull request's checks show a `web-tests` job with its conclusion,
  duration and the suite's totals line

### Requirement: Runtime budget and deterministic sharding

The full suite MUST stay in one job while a CI run takes at most 25 minutes. If
a CI run exceeds 25 minutes, the suite MUST be split into two deterministic
shards that together run every test file exactly once, proven by a checked-in or
generated manifest and a local dry run. No test file may be dropped or assigned
to no shard, and both shards MUST keep the fail-closed rules.

#### Scenario: under budget, one job

- **WHEN** the measured wall time of the single `web-tests` job is at most 25
  minutes
- **THEN** the job stays single and the measured time and budget decision are
  recorded

#### Scenario: over budget, two exhaustive shards

- **WHEN** the measured wall time exceeds 25 minutes
- **THEN** a two-shard matrix runs and the union of the shard manifests equals
  the full test-file list, with no overlap and no missing file

#### Scenario: no silent drop

- **WHEN** a shard manifest is compared with the full test-file list
- **THEN** every file appears exactly once; a file assigned to no shard fails
  the proof

### Requirement: Documentation records the wired gate

`docs/WEBUI.md` MUST document the `web-tests` CI job, its runtime budget and
shard decision, and that issue #199 is wired. It MUST distinguish the two
native-only skips from native acceptance: a green TUI job is not a substitute
for the `--target macos` native evidence.

#### Scenario: a reader finds the gate

- **WHEN** a reader opens the web test-evidence section of `docs/WEBUI.md`
- **THEN** it names the `web-tests` job, the pinned NSH version, the skip rule
  and the 25-minute budget decision
