# Spec delta: release-distribution（keel-ci-release-pools）

## ADDED Requirements

### Requirement: Native and Go builds are parallel, not serialized

The release MUST build the macOS native client in `native-macos`, the Windows
native client in its own `native-windows` job, the web client in `web-client`,
and the five product targets in a `go-build` matrix where each leg builds
exactly one target. No target may be built twice, no job may serialize behind
an unrelated platform's build, and a failed leg MUST fail the release.

#### Scenario: windows does not wait for macOS

- **WHEN** a tag is pushed
- **THEN** `native-windows` and `native-macos` start independently, and the
  macOS job no longer contains the Windows cross-build or its cargo-xwin
  install

#### Scenario: the matrix fails closed

- **WHEN** the `go-build` job is inspected
- **THEN** it has no `continue-on-error` and no allowed-failure list, and
  `fail-fast: false` is used only to keep the failing leg attributable

#### Scenario: one build per target

- **WHEN** the `go-build` matrix runs
- **THEN** each of linux/amd64, linux/arm64, darwin/amd64, darwin/arm64 and
  windows/amd64 appears in exactly one leg, and the aggregate job builds none

#### Scenario: a failed leg fails the release

- **WHEN** any `go-build` leg fails
- **THEN** the aggregate `release` job does not publish, because it requires
  that matrix's success

### Requirement: The artifact handoff is hash-verified

Each `go-build` leg MUST write a SHA-256 sidecar beside its archive and upload
both. The aggregate job MUST recompute every sidecar (`sha256sum -c`) and MUST
fail when an archive arrives without one, before the size guardrail, the
`SHA256SUMS.txt` file and the publish. The published SHA-256 values MUST be
computed once, in the aggregate, from the archives that were verified.

#### Scenario: swapped artifact

- **WHEN** an archive arrives with bytes different from the sidecar its build
  leg wrote
- **THEN** the aggregate fails before publishing, naming the archive

#### Scenario: missing sidecar

- **WHEN** an archive arrives without a `.sha256` sidecar
- **THEN** the aggregate fails with `no build-leg hash` instead of publishing an
  unverified download

### Requirement: Native client packaging is verified by the building job

The Windows native client archive MUST be packed and verified by the job that
builds it, with the same checks the macOS job applies to its bundles: PE32+
x86-64 runner, `nsh/bundle.nshc`, the tray icon asset, the `application`
capability and `KEEL_DESKTOP_EXIT_TOKEN`, plus the tagged version in
`nsh/app.json`. A mismatch MUST fail the release before publish.

#### Scenario: wrong version

- **WHEN** the packaged Windows client reports a version different from the
  release tag
- **THEN** `native-windows` fails at `native-client-package verify <zip> <version>`
