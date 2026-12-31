# distribution delta (keel-alpha-release-channel)

## ADDED Requirements

### Requirement: Installers stay on the stable channel

The one-line installers MUST stay on the stable channel: `releases/latest`
never returns a prerelease, so an alpha release is naturally skipped. They
MUST NOT need a channel variable to stay safe, and MUST NOT install a
prerelease tag as the latest release.

#### Scenario: alpha release does not change the installed version

- **WHEN** an alpha prerelease exists alongside a stable release
- **THEN** `install.sh` and `install.ps1` resolve the stable `vX.Y.Z` tag
- **AND** the resolved tag is not a prerelease
