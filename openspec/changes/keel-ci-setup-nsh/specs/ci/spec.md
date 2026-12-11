# Spec delta: ci（keel-ci-setup-nsh）

## ADDED Requirements

### Requirement: NSH installs through the official setup action

CI and release jobs that need NSH MUST install it with `native-shell/setup-nsh@v1`.
The workflows MUST NOT pipe `https://nsh.dev/install.sh` into a shell. The action MUST
provide the download retry/backoff and SHA-256 verification that the shell installer
lacks, and MUST put `nsh` on `PATH` itself.

#### Scenario: no shell installer left

- **WHEN** the workflow files under `.github/workflows/` are searched for `nsh.dev/install.sh`
- **THEN** no match exists, and every NSH install site is a `native-shell/setup-nsh@v1` step

#### Scenario: retry and checksum are the action's job

- **WHEN** a runner's first connection to the NSH release asset is reset
- **THEN** the action retries the download, then verifies the asset against its `.sha256`
  and fails the step only after the retries are exhausted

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

### Requirement: The web runtime component is declared, not discovered

Install sites whose job packages the web client MUST pass `components: web`. They MUST NOT
rely on NSH adding the component on first use: that path downloads the component with no
retry of its own, which is the failure mode this change removes.

#### Scenario: component cached with the distribution

- **WHEN** a job that packages the web client installs NSH
- **THEN** `components: web` is set, and the install is a `runtime/web` distribution
  already present after `actions/cache` restores the tool cache

#### Scenario: web packaging needs no component download

- **WHEN** `nsh package --target web` runs after the install step
- **THEN** the web runtime is already in place, so the command performs no component
  download and cannot fail on one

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
- **THEN** it names `native-shell/setup-nsh@v1` with `version: v0.9.0`, the same install
  the three workflow sites use
