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
- **THEN** the new package is placed by the deterministic auto rule (below)
  instead of failing the check, a package assigned to two groups still fails
  `scripts/race-shards.mjs --check` before any test runs, and every failure
  block ends with the exact regeneration command

#### Scenario: a race package auto-places

- **WHEN** a branch cut from an older `main` meets a package another branch
  added (`internal/webpush` in #392, `internal/fetchurl` in #399)
- **THEN** `--check` places it in the hash-derived group, prints the package,
  its sha256 and that group, and the job runs it there under the same
  `-race -p 1` flags, so a sibling branch's package never reds a PR by being
  newer than the checked-in manifest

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

### Requirement: An undeclared shard entry auto-places deterministically

A package from `go list ./...` or a test file from `git ls-files` that the
checked-in manifest does not declare MUST be placed by a pure function of its
path and the DECLARED manifest alone, not of other undeclared entries or input
order. The placement MUST be reproducible, adding one undeclared entry MUST NOT
move another, and a declared entry MUST keep its declared group. Every package
still runs under `-race` with `-p 1` and its own PostgreSQL database.

#### Scenario: the exact rule

- **WHEN** an undeclared entry is placed
- **THEN** its digest is sha256 of the UTF-8 path in lowercase hex; the
  baseline is the declared manifest only: a race group's load is the sum of its
  declared packages' costs (measured `-race` duration + 1s margin, as in
  `scripts/race-shards-weights.json`) and a web shard's load is its declared
  file count; the weights use `cap = max(load) + 1` and
  `weight_g = cap - load_g` (integer tenths, divided by their gcd, so equal
  loads give one unit each); `x = digest mod sum(weight_g)`; the group names
  are walked in sorted order and the first whose cumulative weight exceeds `x`
  takes the entry; with equal declared loads this reduces exactly to
  `groupNames[digest mod groupCount]`

#### Scenario: adding one unknown never moves another

- **WHEN** any ordered pair of undeclared entries is resolved together and
  each also alone against the same declared baseline
- **THEN** the earlier-sorted entry's group is identical in both resolutions
  (sweep over 200 synthetic entries, all 200×199×2 ordered pairs: zero moves),
  and the real `internal/webpush` / `internal/fetchurl` pair lands in `c` and
  `b` at the shipped weights whether resolved alone, together, or in either
  input order

#### Scenario: the effective split is still a proof

- **WHEN** `--check` resolves a manifest with an undeclared entry
- **THEN** the effective split is disjoint and its union equals the full
  `go list ./...` / `git ls-files` list exactly, and `--check`, `--diff` and
  `run` resolve the same split from the same checkout

#### Scenario: three runs and a shuffle agree

- **WHEN** the same fixture is resolved three times and once with the entry list
  shuffled
- **THEN** every entry's group and the whole split are identical: no wall-clock,
  randomness, locale-dependent comparison or dependence on the tooling's order

#### Scenario: the real new packages are pinned

- **WHEN** the manifest that predates `internal/webpush` and
  `internal/fetchurl` is checked against a tree containing both
- **THEN** each lands in its fixed hash-derived group
  (`webpush -> c`, `fetchurl -> b` at the shipped weights) and the union still
  covers the module

#### Scenario: a complete manifest regenerates unchanged

- **WHEN** `--generate` runs on a manifest whose entries already match the tree
- **THEN** the manifest file is byte-identical to the one checked in, so the
  effective split a job runs is exactly the committed one

### Requirement: A shard check failure names the regenerate command

`--check` and `run` MUST still fail closed when the effective split cannot be
a proof: a manifest with the wrong group set, a duplicate entry, a declared
entry outside the module, an unfillable empty group, a file on disk but not
tracked, or a missing tool. Every failure block MUST end, last, with the exact
regeneration command so a log tail is actionable:
`node scripts/race-shards.mjs --generate && node scripts/web-tests-shards.mjs --generate`.

#### Scenario: the failure text carries the fix

- **WHEN** `--check` fails for any reason
- **THEN** the last line of the output is exactly the regeneration command, and
  the lines before it name each error

#### Scenario: the failure text has a test

- **WHEN** `node scripts/race-shards.test.mjs` and
  `node scripts/web-tests-shards.test.mjs` run
- **THEN** each asserts that a failing check's output ends with that command

#### Scenario: a missing toolchain is a real failure

- **WHEN** the `go` executable cannot be run
- **THEN** `--check` exits non-zero, names the binary it could not execute and
  the command it tried, and ends with the regeneration command; the seam is
  `KEEL_GO_BIN` (unset in CI and on a developer machine), so the fixture needs
  no PATH rewriting and cannot be bypassed by a runner's GOROOT
