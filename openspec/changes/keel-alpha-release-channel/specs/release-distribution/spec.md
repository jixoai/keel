# release-distribution delta (keel-alpha-release-channel)

## ADDED Requirements

### Requirement: The alpha release lane

The release workflow MUST classify a tag before any build: `vX.Y.Z-alpha.N`
(base equal to main's version constant, N a positive serial without leading
zeros) is an alpha release; any other shape MUST fail the plan step. Alpha
MUST build and publish exactly darwin/arm64 and windows/amd64 plus
`SHA256SUMS.txt`, arm64 native client only, no `keel-web` zip.

#### Scenario: alpha tag builds two targets

- **WHEN** a `v0.41.0-alpha.1` tag is pushed or dispatched
- **THEN** the go-build matrix contains only darwin/arm64 and windows/amd64
- **AND** the native-macos x86_64 packaging step and upload are skipped
- **AND** the published assets are `keel-0.41.0-alpha.1-darwin-arm64.tar.gz`,
  `keel-0.41.0-alpha.1-windows-amd64.zip` and `SHA256SUMS.txt`

#### Scenario: invalid alpha tag fails before building

- **WHEN** the tag is `v0.41.0-alpha.0`, `v0.41.0-alpha.01`, `v0.41.0-rc.1`
  or `0.41.0-alpha.1`
- **THEN** the plan step fails with the tag named
- **AND** no build job runs

### Requirement: The alpha release is a prerelease

An alpha release MUST be published as a GitHub prerelease titled
`keel <version> (alpha)` with real notes, never a placeholder. Alpha MUST NOT
require `docs/releases/<tag>.md`, MUST NOT bump the version constant and MUST
NOT need a release-prep PR.

#### Scenario: alpha release is skipped by stable discovery

- **WHEN** the alpha release is published
- **THEN** `releases/latest` still names the latest stable `vX.Y.Z` release
- **AND** the GitHub Release carries the prerelease flag and the title
  `keel <version> (alpha)`
- **AND** its body lists the commits since the previous release tag that
  points at a different commit

### Requirement: Alpha notes baseline

The notes body MUST list the commits since the newest published release tag
that points at a different commit, chosen by `compare` `ahead_by > 0`;
same-commit and newer tags MUST be skipped. With no such baseline the notes
script MUST fail closed without printing a body.

#### Scenario: same-commit stable tag is skipped as baseline

- **WHEN** `v0.41.0` (at the same commit) is the newest published release and
  `v0.41.0-alpha.1` is being published
- **THEN** the baseline is the newest earlier release with at least one commit
  ahead of the tag (for example `v0.40.0`)
- **AND** the body heading is `## Commits since v0.40.0` and lists those
  commits, never `## Commits since v0.41.0` with an empty list

#### Scenario: no baseline with commits fails closed

- **WHEN** every published candidate compares with zero commits ahead
  (`identical` or `behind`)
- **THEN** the notes script exits non-zero with the missing baseline named
- **AND** prints no release body, so no placeholder release is published

### Requirement: The alpha version gate

For an alpha tag the version gate MUST verify the tag commit equals main's
HEAD or is an ancestor of main, the source version constant equals the base
`X.Y.Z` (no bump), and a build stamped with the tag's full `X.Y.Z-alpha.N`
version reports that full version. Alpha builds MUST stamp the full version
(`main.version`, archive names, runtime dir, `keel version`) while the native
client manifest stays at the base. Stable keeps HEAD == tag and full-version
match.

#### Scenario: alpha version gate

- **WHEN** `v0.41.0-alpha.1` points at main and main's version constant is
  `0.41.0`
- **THEN** the gate passes and builds a binary reporting `0.41.0-alpha.1`
- **AND** a source constant other than `0.41.0` or a tag not on main fails the
  gate

### Requirement: Stable path stays stable

A stable `vX.Y.Z` tag MUST keep the existing release-prep contract: all five
targets, `docs/releases/<tag>.md` required with the hard failure when absent,
and the release titled `keel <version>`. It MUST NOT use the alpha lane.

#### Scenario: stable tag unchanged

- **WHEN** a `v0.41.0` tag is released
- **THEN** five platforms are built and the title is `keel 0.41.0`
- **AND** a missing `docs/releases/v0.41.0.md` fails the release
