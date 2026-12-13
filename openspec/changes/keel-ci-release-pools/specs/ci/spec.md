# Spec delta: ci（keel-ci-release-pools）

## ADDED Requirements

### Requirement: Runner pools are repository variables with hosted fallbacks

Every job that can use a self-hosted runner MUST select it through a repository
variable holding a JSON label array, never through a hardcoded self-hosted
label. An unset variable MUST resolve to the GitHub-hosted runner, so a pool
that was never configured cannot leave a job queued. A job's `timeout-minutes`
MUST NOT be treated as protection against a missing runner: it starts at
pickup, and a mismatched self-hosted job is only cancelled after 24 hours.

#### Scenario: the expressions are the fallback

- **WHEN** `.github/workflows/` is searched for the pool jobs' `runs-on`
- **THEN** each one is `${{ fromJSON(vars.WIN_POOL || '["windows-latest"]') }}`
  or `${{ fromJSON(vars.MACOS_POOL || '["macos-15"]') }}`, and the documented
  defaults (`["self-hosted","Windows","X64"]`, `["self-hosted","macOS"]`) appear
  only in comments and `docs/RELEASE.md`

#### Scenario: no variables set

- **WHEN** `WIN_POOL` and `MACOS_POOL` are unset and a tag is pushed
- **THEN** `test-windows` runs on `windows-latest`, `native-windows` on
  `windows-latest` and `native-macos` on `macos-15`, with no job waiting for a
  self-hosted runner

#### Scenario: pool configured

- **WHEN** `WIN_POOL` is `["self-hosted","Windows","X64"]`
- **THEN** `test-windows` and `native-windows` request exactly those labels, and
  a label mismatch fails at job start instead of silently matching another pool

#### Scenario: stateful checkout

- **WHEN** the job runs on a self-hosted runner
- **THEN** the checkout uses `clean: false`, keeps the fixed
  `~/.cache/keel/nsh-target-*` build dirs in place, and skips the archive
  `actions/cache`; a hosted runner still gets `clean: true` and the cache action

### Requirement: Windows gate needs no POSIX shell

The `test-windows` job MUST run its checks with commands that exist on a
Windows runner for every self-hosted pool: no `shell: bash` gate, and no
`zip`/`unzip`/`grep` dependency in the release's Windows client packaging.

#### Scenario: restricted pool

- **WHEN** the Windows job runs on a pool whose `bash` resolves to the WSL stub
  or whose PowerShell policy refuses scripts
- **THEN** `gofmt` still runs through `pwsh`, and the native client archive is
  packed and verified by `scripts/native-client-package` (pure Go)
