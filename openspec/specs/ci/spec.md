# ci Specification

## Purpose

Continuous compile and unit coverage for the Windows product, so platform
regressions are caught on every push without treating a green CI job as
published-asset real-machine acceptance.

## Requirements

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

### Requirement: One running plus one pending CI run per pull request

The CI workflow MUST declare a concurrency group keyed on `github.workflow` and
`github.ref`. `cancel-in-progress` MUST be true only for `pull_request`, so a
newer push supersedes the run it replaces. Runs on `main`, the nightly
`schedule`, `workflow_dispatch`, and every other workflow MUST remain
uncancellable by a pull request run.

#### Scenario: pull request supersession

- **WHEN** a second commit is pushed to a pull request while the first run is
  running or pending
- **THEN** the first run is cancelled and only the newest revision continues

#### Scenario: main and nightly are not cancelled

- **WHEN** a pull request run starts while a `push` to `main` or the nightly
  `schedule` run is active
- **THEN** the `main` or nightly run keeps running; at most it is displaced
  while still pending, per GitHub's default queue policy

#### Scenario: unrelated workflows are isolated

- **WHEN** `site.yml`, `release.yml` or `conformance.yml` starts
- **THEN** its concurrency group differs from CI's and neither cancels the other

### Requirement: PR version gate reuses the packaging check

Every pull request MUST run the same version check used when packaging the web
client (`scripts/inject-web-version.mjs`), not a second parser. The step MUST
run without an NSH install, a web build or a new CI job. It MUST run
unconditionally: a merge of two individually clean pull requests can still
drift, and a path-filtered gate would skip exactly that case.

#### Scenario: same contract as packaging

- **WHEN** the release web-client job packages the site
- **THEN** its version check calls the same read/compare function as the PR gate
  and reports the same drift message

#### Scenario: unconditional on pull requests

- **WHEN** a pull request changes only files unrelated to the version pair
- **THEN** the gate still runs, so a merge-induced drift cannot pass unnoticed

#### Scenario: no NSH required

- **WHEN** the gate runs on a pull request
- **THEN** it needs no NSH install, no packaged site and no build

### Requirement: Drift and invalid manifest values fail the PR

The gate MUST require `cmd/keel/main.go`'s `var version` and `web/nsh.json`'s
`version` to be equal, and the manifest's `build` to be a positive integer. A
mismatch MUST exit non-zero and name both files and both values, for example
`version drift: cmd/keel/main.go=0.14.0 web/nsh.json=0.13.0`. A missing version,
an absent or unparsable manifest, or a non-positive / non-integer `build` MUST
also fail, naming the offending file and value.

#### Scenario: agreeing versions

- **WHEN** a pull request has the same `version` in `cmd/keel/main.go` and
  `web/nsh.json`, and a positive integer `build`
- **THEN** the gate passes and reports both values

#### Scenario: version drift

- **WHEN** `cmd/keel/main.go` says `0.14.0` and `web/nsh.json` says `0.13.0`
- **THEN** the gate fails with `version drift: cmd/keel/main.go=0.14.0 web/nsh.json=0.13.0`

#### Scenario: missing or invalid version

- **WHEN** `cmd/keel/main.go` has no `var version` constant, or `web/nsh.json` has
  no `version` or is not valid JSON
- **THEN** the gate fails naming that file, instead of passing on an absent value

#### Scenario: invalid build number

- **WHEN** `web/nsh.json`'s `build` is missing, zero, negative, fractional or a string
- **THEN** the gate fails with `web/nsh.json build must be a positive integer (found …)`

### Requirement: Site gates run on every pull request

The `citations` job MUST run on every pull request and every push to `main`,
Node-only (no `pnpm install`, no vitepress build), and MUST run the site gate
unit tests, the `path:line` citation lock and the English-source purity scan.
A CJK character or a moved cited line in a site page MUST fail the pull
request, not the path-filtered main-branch deploy.

#### Scenario: a leak fails the pull request

- **WHEN** a pull request adds a Chinese character to an English page under
  `site/docs/` (for example quoting `docs/RUNBOOK.md` § 决策面)
- **THEN** the `citations` job fails at its EN purity step, naming
  `docs/<page>.md:<line>` and the offending characters, while the site workflow
  has not run yet

#### Scenario: a moved cited line fails the pull request

- **WHEN** a pull request moves or edits a source line that a site page cites
- **THEN** the `citations` job fails at its citation lock step and the anchor
  must be repointed in the same change

#### Scenario: no install cost added

- **WHEN** the `citations` job is inspected
- **THEN** it has no `pnpm install` and no vitepress step, so the added gates
  cost Node startup only

### Requirement: Site gate truth has one home

The rendered form of the English purity gate MUST stay in
`site/scripts/build.mjs`, which is the authoritative build contract. The
`citations` job MUST NOT restate thresholds, skip lists or character classes;
those live in `site/scripts/check-en-cjk.mjs` and its unit tests.

#### Scenario: a broken gate cannot pass as a clean tree

- **WHEN** the purity or citation gate's own logic is broken (a fixture that
  should fail exits 0)
- **THEN** the job's unit-test step fails before either gate is trusted

#### Scenario: the deploy keeps the rendered check

- **WHEN** `pnpm --dir site build` runs
- **THEN** the rendered English pages are checked after vitepress, so the
  authoritative form sees what readers see, not only the markdown sources

### Requirement: gates runs the i18n lint

The `gates` job MUST run the localization gate in the same Node-only tier as
`ui-doctrine lint` and `ui-alignment lint`:

```
node scripts/i18n-lint.mjs --self-test
node scripts/i18n-lint.test.mjs
node scripts/i18n-lint.mjs --web web
```

The step MUST NOT install NSH or the browser and MUST NOT add extra setup. A
non-zero exit from any of the three commands MUST fail the job (fail-closed:
no `continue-on-error`, no filtering).

#### Scenario: a hardcoded string fails the PR
- **WHEN** a pull request adds a hardcoded Chinese or English string in product
  source that is not in `scripts/i18n-baseline.json`
- **THEN** the `i18n lint` step exits 1 and the `gates` job is red

#### Scenario: a catalog key removed from one locale fails the PR
- **WHEN** a pull request deletes a key from `web/locales/en.json` or
  `web/locales/zh-CN.json`
- **THEN** the `i18n lint` step reports `catalog-missing-in-en` or
  `catalog-missing-in-zh` and exits 1

#### Scenario: baseline-only tree stays green
- **WHEN** the product tree contains only the checked-in 2911 baseline hits and
  the reasoned allowlist/inline exemptions (528 allowlist matches: 521 catalogue
  + 7 brand; 5 structural console-log exemptions; 47 dynamic `t()` skipped)
- **THEN** all three commands exit 0 and the step prints keys, scanned files,
  violations, warnings and exemption counts

#### Scenario: the self-test proves the gate is not vacuous
- **WHEN** the `i18n lint` step runs
- **THEN** `--self-test` proves every rule hits its bad fixture and the clean
  fixture is silent, and `i18n-lint.test.mjs` proves each rule fails its planted
  fixture and passes its clean twin through the real CLI

### Requirement: Core kernel is SQLite-only in shipped builds

The shipped commands MUST build and test with `github.com/liustack/sqlite` as
the only kernel backend. A CI/architecture gate MUST fail when production Go
sources under `cmd/keel` or `cmd/runtime` reference the legacy PostgreSQL kernel
constructor or when `internal/kernel`, `internal/placement`,
`internal/placement/wiring`, `cmd/keel` or `cmd/runtime` directly import
`github.com/jackc/pgx` in production code. Windows compile must continue to
build `cmd/keel` and `cmd/runtime`.

#### Scenario: no production PG kernel reference
- **WHEN** a change references `kernel.NewPG`/`PGOption`/`placement.NewPGStore`
  in non-test production boot code
- **THEN** the architecture gate fails

#### Scenario: windows build
- **WHEN** the Windows gate runs
- **THEN** both `cmd/keel` and `cmd/runtime` build without PostgreSQL service
