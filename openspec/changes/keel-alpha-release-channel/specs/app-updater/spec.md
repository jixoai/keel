# app-updater delta (keel-alpha-release-channel)

## ADDED Requirements

### Requirement: Update channel selection

The updater MUST support a `stable` (default) and an `alpha` channel via the
`--channel` flag, `KEEL_UPDATE_CHANNEL`, and `update.json` `channel`.
Precedence MUST be flag > persisted > environment > stable; an unknown channel
MUST fail the check instead of silently staying on stable.

#### Scenario: invalid channel fails

- **WHEN** `--channel nightly` or `KEEL_UPDATE_CHANNEL=nightly` is used
- **THEN** the command exits with a usage error / the check fails naming the
  channel

#### Scenario: settings persist the channel

- **WHEN** the Settings → About channel selector is saved
- **THEN** `update.json` records `channel` and the status reports it
- **AND** a settings write without `channel` keeps the current channel

### Requirement: Alpha channel discovery

The alpha channel MUST discover the newest `vX.Y.Z-alpha.N` prerelease in the
configured repository from its Atom release feed (no API token, no 60/h API
limit), considering only GitHub-hosted links in that repository. Asset and
checksum URLs MUST come from the configured release prefix, never from feed
URLs. Only `darwin/arm64` and `windows/amd64` are installable on alpha. The
stable channel MUST NOT install a prerelease and MUST NOT fetch the feed.

#### Scenario: alpha check discovers the highest alpha tag

- **WHEN** a 0.40.0 user runs `keel update --check --channel alpha`
- **THEN** the check reads the Atom feed and selects the `0.40.0-alpha.N` with
  the highest N
- **AND** the output reports the alpha channel and that it is a prerelease
- **AND** the asset and `SHA256SUMS.txt` URLs are built from
  `/releases/download/<tag>/` under the configured release prefix

#### Scenario: alpha identity uses the full version

- **WHEN** an alpha archive named `keel-0.40.0-alpha.1-*` is applied
- **THEN** the downloaded binary must report `0.40.0-alpha.1` (the full tag)
- **AND** after installing it, the same feed reports up to date
- **AND** switching to stable offers `0.40.0`

#### Scenario: stable channel skips prereleases

- **WHEN** the stable channel reads a page, manifest or API document naming a
  prerelease
- **THEN** the check refuses the prerelease instead of installing it
