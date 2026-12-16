# Spec delta: ci（keel-ci-speed）

## ADDED Requirements

### Requirement: CI runner selection defaults to GitHub-hosted

A CI job MUST use GitHub-hosted runners by default. A self-hosted pool MUST be
selected only through a repository variable that names a runner group reachable
by this public repository, and only for trusted events: a push to `main`, a
pull request whose head repository is `jixoai/keel`, or a schedule/dispatch run.
The workflow MUST NOT claim or implement an automatic hosted-to-self-hosted
fallback.

#### Scenario: hosted default

- **WHEN** a repository variable selecting a self-hosted pool is unset
- **THEN** the job selects its GitHub-hosted default and does not wait for a
  self-hosted runner

#### Scenario: trusted event uses a healthy pool

- **WHEN** a push to `main` or a same-repository pull request runs and the
  selected runner group contains an online runner for the requested labels
- **THEN** the job may run on that self-hosted pool, and the hosted default
  remains available by unsetting the variable

### Requirement: Fork pull request routing is not a security control

A fork pull request MUST route to a GitHub-hosted runner by default, but the
repository MUST NOT describe that `runs-on` routing as the fork-PR security
control. A `pull_request` run uses the PR merge commit's workflow file, so a
fork can edit `.github/workflows/**` to target self-hosted labels. The
enforceable controls are the approval, workflow-review and isolation
requirements, not the base branch's `runs-on` expression.

#### Scenario: fork PR routes to hosted

- **WHEN** a pull request's head repository is not `jixoai/keel`
- **THEN** the default routing selects a GitHub-hosted label and never a
  self-hosted label

#### Scenario: base expression does not contain a fork-edited workflow

- **WHEN** a fork pull request changes `.github/workflows/**` to target
  self-hosted labels
- **THEN** the base branch's fork-PR `runs-on` expression is not claimed to
  prevent it; the approval, Code Owner review and isolation requirements apply

### Requirement: An unhealthy self-hosted pool is not left queued

`runs-on` has no alternates: a self-hosted job whose pool is unreachable queues
until a runner appears or the platform cancels it after 24 hours. A pool whose
group has no online runner MUST be treated as unhealthy: the variable MUST be
unset or reset to the hosted default, and an already-queued job MUST be
cancelled and re-run on the hosted default instead of being left queued.

#### Scenario: unhealthy pool is not left queued

- **WHEN** the selected runner group does not include this repository or has no
  online runner
- **THEN** the pool is treated as unhealthy, the variable is unset or reset,
  and the job runs on the hosted default rather than waiting for the 24-hour
  platform cancellation

### Requirement: linux-arm64 is additional coverage

When linux-arm64 runners are used, at least one x86_64 job per affected lane
MUST still run. The arm64 lane MUST NOT replace the x86_64 native target or
silently change the architecture of the `image` build.

#### Scenario: arm64 is additional coverage

- **WHEN** linux-arm64 runners are used
- **THEN** at least one x86_64 job per affected lane still runs, and the arm64
  lane does not replace the x86_64 native target or silently change the
  `image` build architecture

### Requirement: Fork pull request workflows require approval

Every workflow run triggered by a pull request from an external contributor
MUST require maintainer approval before it executes. A fork pull request
workflow MUST receive a read-only `GITHUB_TOKEN` and MUST NOT receive
repository or environment secrets. A fork pull request that changes
`.github/workflows/**` MUST require Code Owner review before merge. The
repository MUST NOT use `pull_request_target` or `workflow_run` to check out or
execute fork code.

#### Scenario: external contributor opens a pull request

- **WHEN** a contributor without write access opens or updates a pull request
  from a fork
- **THEN** the run waits for a maintainer's "Approve workflows to run" and does
  not execute before approval

#### Scenario: no secrets on a fork pull request

- **WHEN** a fork pull request workflow runs
- **THEN** its token has read-only contents permission and it has no repository
  or environment secrets

#### Scenario: privileged trigger is not used for untrusted code

- **WHEN** the workflow files are inspected
- **THEN** no `pull_request_target` or `workflow_run` job checks out the pull
  request head

### Requirement: Self-hosted runners on this public repository require isolation

A self-hosted pool MUST NOT be enabled for this public repository unless every
external contributor's workflow run requires approval, every
`.github/workflows/**` change requires Code Owner review, and the runners are
ephemeral/JIT or equivalently isolated from untrusted fork code. A `runs-on`
fork expression is defense-in-depth only and MUST NOT be cited as the isolation.

#### Scenario: self-hosted pool stays unset without the controls

- **WHEN** a self-hosted pool is requested for this public repository and the
  approval policy, required workflow-diff review or ephemeral/JIT isolation is
  absent
- **THEN** the pool remains unset and jobs use the GitHub-hosted default

#### Scenario: fork workflow change requires review

- **WHEN** a fork pull request changes `.github/workflows/**`
- **THEN** the change requires Code Owner review before merge and the run
  requires maintainer approval before execution

#### Scenario: expression is not isolation

- **WHEN** the base branch has a fork-PR `runs-on` expression
- **THEN** it is not cited as the control that prevents a fork from targeting
  self-hosted runners

### Requirement: The web/TUI critical path isolates one-file target gates

The `web-tests` shard jobs MUST run the full TUI suite only. The headless
mount-count gate and the browser board-geometry gate MUST run in a separate job
that starts in parallel with the suite shards, so a one-file gate does not
serialize a full target build after a shard's suite. The gates MUST remain
fail-closed and MUST NOT be deleted, filtered or converted to an allowed
failure.

#### Scenario: shard a runs only the suite

- **WHEN** the `web-tests (a)` job's steps are inspected
- **THEN** its only test step is the full TUI suite; the mount-count and
  browser-geometry steps are in a different job

#### Scenario: extras start in the first wave

- **WHEN** a pull request run starts
- **THEN** the extras job starts with the suite shards, not after
  `web-tests (a)` completes

#### Scenario: extras remain fail-closed

- **WHEN** the mount-count or browser-geometry assertion fails
- **THEN** the extras job fails the change, with no retry, allowed-failure list
  or `continue-on-error`

### Requirement: The nightly schedule runs only the nightly soak

The `schedule` trigger MUST NOT run the pull-request gates (`gates`, `race`,
`web-tests`, `test-windows`, `image`, `citations`). The nightly soak MUST run
in its own workflow or behind an event condition that excludes every other job.

#### Scenario: nightly does not run the CI gates

- **WHEN** the 04:00 schedule fires
- **THEN** only the chaos soak starts; no pull-request job is created

#### Scenario: main push is not blocked by a pending nightly

- **WHEN** a main push arrives while a scheduled run is pending or running
- **THEN** the main run does not share a concurrency group with the nightly and
  is not displaced by it

### Requirement: CI caches have one live web-test identity

The NSH web-test cache MUST use one key per `web/nsh.lock`/`web/nsh.json`
identity, with no per-shard suffix. A cache save MUST verify that the cacheable
paths exist after the build and MUST report a named skip when they do not. A
path-set change MUST invalidate the old identity instead of silently restoring
an old shard cache. Tag-scoped release caches MUST NOT be saved; existing
tag-scoped and shard-suffixed entries MUST be treated as quota debt to remove.

#### Scenario: one identity for all shards

- **WHEN** the three web shards' cache keys are inspected
- **THEN** they request the same key, with no `-a`, `-b` or `-c` suffix

#### Scenario: save only after a produced build

- **WHEN** a main run misses the primary key and the suite finishes
- **THEN** the save runs only if the cacheable directories exist, and a missing
  directory is reported as a named skip rather than uploaded as a poisoned
  cache

#### Scenario: no tag-scoped release cache

- **WHEN** the repository's cache list is inspected after a release
- **THEN** no cache entry is scoped to a `refs/tags/v*` ref
