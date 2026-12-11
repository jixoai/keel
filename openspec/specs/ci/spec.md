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

### Requirement: NSH installs through the official setup action

CI and release jobs that need NSH MUST install the official action
`native-shell/setup-nsh` (the ref is pinned separately). The workflows MUST NOT pipe
`https://nsh.dev/install.sh` into a shell. The action MUST retry the download with
backoff — the one thing the shell installer lacks — MUST verify the asset against its
`.sha256`, and MUST put `nsh` on `PATH` itself.

#### Scenario: no shell installer left

- **WHEN** the workflow files under `.github/workflows/` are searched for `nsh.dev/install.sh`
- **THEN** no match exists, and every NSH install site is the official setup action

#### Scenario: retry is the gap, not the checksum

- **WHEN** a runner's first connection to the NSH release asset is reset
- **THEN** the action retries the download, then verifies the asset against its `.sha256`
  and fails the step only after the retries are exhausted
- **AND** the retry is what the shell installer lacked: it already verified the `.sha256`
  (`Verifying checksum` in `install.sh`), so the installed action keeps that and adds retry

### Requirement: NSH is pinned to one exact version everywhere

Every install site MUST declare one exact release version, and all sites MUST agree on it.
The workflows MUST NOT use `stable` or `nightly`. `nightly` MUST stay excluded because it
is a rolling target: the web client compiles the `nsh-extra` Rust/wasm module, so a nightly
drift changes shipped bytes, and an earlier nightly dropped the `Speech` export and broke
the web build.

#### Scenario: one pin across jobs

- **WHEN** the `with: version:` of every setup action step is read
- **THEN** every value is the same exact release (`v0.9.0` today), and that value matches
  the version `web/README.md` pins and the `0.9.x` gate in `scripts/package-*.sh`

#### Scenario: no channel selector

- **WHEN** any install site is searched for a version input
- **THEN** no site passes `stable`, `nightly`, or a partial version such as `0.9`

#### Scenario: a drifted toolchain is refused

- **WHEN** a runner resolves an NSH outside the major/minor the packaging scripts accept
  and proceeds to packaging
- **THEN** `scripts/package-web.sh`, `package-native.sh` or `package-native-windows.sh`
  exits with its version error instead of producing a partial artifact

### Requirement: Version evidence and PATH are the action's, not hand-written

Each install site MUST leave a step that prints the running NSH version (`nsh --version`,
or the action's `nsh-version` output) so a run states which toolchain built the artifact.
Workflows MUST NOT write `export PATH` or append `$HOME/.nsh/bin` to `GITHUB_PATH` for NSH.

#### Scenario: version visible in the log

- **WHEN** an install step completes
- **THEN** the job log shows the resolved NSH version string before packaging starts

#### Scenario: no duplicated PATH maintenance

- **WHEN** the workflows are searched for `$HOME/.nsh/bin`
- **THEN** no match exists, and `nsh` still resolves in the packaging steps

### Requirement: A failed NSH install fails the job

An NSH install failure MUST fail the job that needs it. A release build MUST NOT continue
past a failed install and publish a release missing its web client.

#### Scenario: install failure stops packaging

- **WHEN** the setup action cannot install NSH after its retries
- **THEN** the step fails and the job stops before packaging, so no artifact is produced
  or published from that run

#### Scenario: web build failure blocks the release

- **WHEN** the web client job fails after a successful install
- **THEN** the release job does not run, because it requires that job's success

### Requirement: Documentation names the real install path

`web/README.md` MUST document the install method the workflows use, at the pinned version.
It MUST NOT document a shell pipe that no workflow runs.

#### Scenario: README matches the workflow

- **WHEN** a reader follows `web/README.md`'s install row
- **THEN** it names the official setup action with the pinned version, the same install
  the workflow sites use

#### Scenario: a stale install row is a defect

- **WHEN** the README still documents a shell pipe or a version the workflows no longer use
- **THEN** that row is treated as a documentation defect to fix in the same change, not as
  neutral historical text
