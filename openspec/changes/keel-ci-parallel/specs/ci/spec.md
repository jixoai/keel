# Spec delta: ci（keel-ci-parallel + keel-ci-speed）

> Two issue slices share this delta because both modify the same `ci`
> requirements: #212 (split the Go job, widen the shards) and #376 (cache
> ownership, the race-lane package split, image independence). One pending
> delta is what keeps a later archive from overwriting the other.

## MODIFIED Requirements

### Requirement: Web/TUI gate runs beside the Go gates

The `web-tests` job group MUST NOT be a `needs` dependency of the Go `gates`,
`race`, `test-windows` or `image` jobs, and those jobs MUST NOT wait for it. The
job MUST appear as its own pull-request checks (`web-tests (a)`,
`web-tests (b)` and `web-tests (c)` in the sharded form) whose logs report the
shard totals and wall time. The `image` job MUST NOT wait for the Go lanes
either: it builds an image, publishes no artifact and hands no output to
another job, so a `needs` there only moves its ~1.4 minutes of work to the end
of the run.

#### Scenario: both gates start together

- **WHEN** a pull request revision starts CI
- **THEN** `web-tests`, `gates`, `race` and `test-windows` can all run
  concurrently, and no Go job lists `web-tests` under `needs`

#### Scenario: the image does not wait for a lane

- **WHEN** a pull request revision starts CI
- **THEN** `image` starts beside `gates` and the `race` groups instead of
  queueing behind them, and still builds only `keel:ci`

#### Scenario: the gate is visible on the PR

- **WHEN** the run finishes
- **THEN** the pull request's checks show the `web-tests` jobs with their
  conclusions, durations and each shard's totals line

### Requirement: Runtime budget and deterministic sharding

The single `web-tests` job MUST stay one job while it measures at most 25
minutes; over that it MUST be split into deterministic shards that together run
every test file exactly once, proven by a checked-in manifest and a local dry
run. No test file may be unassigned or duplicated, and every shard MUST stay
fail-closed. The shard count MUST be chosen from a measured fixed per-shard cost,
not by halving the file list: every shard pays the same NSH `nsh-extra`/TUI host
build before its first test, so adding shards lowers the parallelizable test work
without lowering that build.

The 25-minute number is the budget for the *one-job* form and the trigger for
splitting; it is not a ceiling the delivered sharded gate is proven under. The
sharded gate's measured wall time MUST be recorded per run and MUST NOT be
described as "under budget" unless a green run at the delivered head supports
it. A shard over 25 minutes is a recorded fact to act on (the next lever is the
NSH host build), not a reason to filter files, raise a timeout or add shards
that cannot beat the fixed build.

#### Scenario: under budget, one job

- **WHEN** the measured wall time of a single `web-tests` job is at most 25
  minutes
- **THEN** the gate stays one job and the measured time and budget decision are
  recorded

#### Scenario: the sharded gate's wall time is reported honestly

- **WHEN** a green run at the delivered head measures a shard over 25 minutes
  (measured 26m46s run wall with `web-tests (a)` 26.4m at head `aa3c877b`;
  the final head `05ad827e` run 49643782327 measured 23.1m wall with
  `web-tests (a)` 22.7m)
- **THEN** the specs, tasks and docs record that number and name the remaining
  lever, instead of claiming the gate is under a budget it exceeded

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
  the expected wall time to about 21 minutes rather than a linear halving; the shard count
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

The Linux Go gate MUST be two independent lanes: `gates` (static/behavior
checks that need neither `-race` nor a product build) and the race lane
(`go test -race -p 1 -timeout 30m`). Both MUST run the same commands as the
former single job, MUST fail the change on any failure, and MUST NOT carry
`continue-on-error`, an allowed-failure list, a retry, a `--filter` or a raised
`timeout-minutes`.

#### Scenario: parallel lanes

- **WHEN** a pull request revision starts CI
- **THEN** `gates` and the three `race` groups start together and a failure in
  either lane fails the run, with the failing lane named in the check list

#### Scenario: no check was dropped in the split

- **WHEN** the `gates` steps are compared with the former `test` job
- **THEN** every step except `go test -race` is present once, and the race
  command appears once per group over the group's packages

#### Scenario: the image cannot bypass a lane

- **WHEN** `gates` or any `race` group fails
- **THEN** the run fails; `image` is not a gate on either lane because it only
  builds `keel:ci`, and a failed lane never becomes a green run

### Requirement: The race lane runs in three package groups

The race lane MUST be split into three package groups, each its own job with
its own PostgreSQL service and its own database. `-p 1` MUST stay: integration
packages share a database and their migration suites must not interleave, so
package-level parallelism across jobs is the only lever that keeps `-race` on
every package. Every package in `go list ./...` MUST run in exactly one group.

#### Scenario: a package cannot miss the race lane

- **WHEN** a package is added to the module without a group, or assigned to two
  groups
- **THEN** `scripts/race-shards.mjs --check` fails before any test runs, naming
  the unassigned or duplicated package

#### Scenario: race groups cannot see each other's migrations

- **WHEN** the three race jobs run
- **THEN** each connects to its own database and its own PostgreSQL service,
  and `-p 1` still serializes the packages within it

#### Scenario: a race failure names its group

- **WHEN** a test in one group fails under the race detector
- **THEN** that group's job fails the run and the other groups' verdicts are
  kept (`fail-fast: false`), with no retry to green

### Requirement: CI caches are keyed once

The NSH/Cargo build cache shared by the `web-tests` shards MUST use one cache
identity whose key carries no per-shard suffix, because the shards perform the
same `nsh-extra` crate and TUI-host build from the same `web/nsh.lock` and
`web/nsh.json`. The key MUST include both files, since the manifest's
`dependencies`/`features` change the built crate.

#### Scenario: three shards, one identity

- **WHEN** the `web-tests` cache steps are inspected
- **THEN** all three shards restore the same key (no shard suffix), and only
  `web-tests (a)` on `refs/heads/main` saves it

#### Scenario: a manifest change rebuilds

- **WHEN** `web/nsh.json`'s `nsh-extra` `features` change
- **THEN** the cache key changes, so the crate is built for the new feature set
  instead of restoring objects built for the old one

### Requirement: Only the default branch saves the build cache

Only the default branch MAY save the NSH/Cargo build cache. Exactly one shard
MUST do the saving, so parallel shards cannot race to write one key. A save
MUST be skipped when the key already hit.

#### Scenario: a pull request does not write cache

- **WHEN** a pull request run completes
- **THEN** its log shows the restore step and no cache save, so a ref-scoped
  entry that no later run can read is never created

### Requirement: A release tag restores caches and never saves them

A `Release` run triggered by a `v*` tag MUST restore the native NSH build caches
and MUST NOT save them: a cache saved on a tag ref cannot be read by a later
run, while the default branch's cache is readable from a tag. Non-tag and
`workflow_dispatch` refs MAY save, so the cache stays warm for tags.

#### Scenario: a tag adds no cache entry

- **WHEN** a release run on a `v*` tag completes
- **THEN** its native NSH cache steps restore only, and no new tag-scoped
  `nsh-native-*` entry appears

#### Scenario: the tag still benefits

- **WHEN** a tag run starts with a warm default-branch cache
- **THEN** it restores that cache instead of rebuilding `nsh-extra` from cold

#### Scenario: quota pressure does not evict the daily cache

- **WHEN** several releases run in one week
- **THEN** they add no tag-scoped native entries, so the daily CI cache is not
  displaced by least-recently-accessed eviction
