# distribution Specification

## ADDED Requirements

### Requirement: First launch registers the macOS app

A bare `keel` on macOS MUST register `~/Applications/Keel.app` and the user CLI
shim on first launch when the build has installable assets, before starting the
product. It MUST NOT replace an existing app automatically and MUST NOT recurse
when the executable already is the installed app.

#### Scenario: downloaded binary first launch
- **WHEN** a full `keel` binary outside `~/Applications/Keel.app` starts with no
  arguments and no installed app exists
- **THEN** `~/Applications/Keel.app` is created and `~/.local/bin/keel` points
  at it
- **AND** the product then starts normally

#### Scenario: already installed
- **WHEN** the executable is `~/Applications/Keel.app/Contents/MacOS/keel`
- **THEN** no install is attempted and the product starts directly

#### Scenario: existing app is not replaced
- **WHEN** the app exists and a downloaded binary starts bare
- **THEN** the existing app is left untouched; `keel install --force` is the
  explicit replacement path
