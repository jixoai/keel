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
  at it (a pre-existing unrelated file or symlink at that path stays untouched)
- **AND** the product then starts normally

#### Scenario: already installed
- **WHEN** the executable is `~/Applications/Keel.app/Contents/MacOS/keel`
- **THEN** no install is attempted and the product starts directly

#### Scenario: existing app is not replaced
- **WHEN** the app exists and a downloaded binary starts bare
- **THEN** the existing app is left untouched; `keel install --force` is the
  explicit replacement path

#### Scenario: install failure stops the first run
- **WHEN** the first-run install cannot create the app (permissions, disk, copy)
- **THEN** the product does not start and the installer's message explains why

#### Scenario: concurrent first launch
- **WHEN** two bare launches race and the other one installs the app first
- **THEN** the loser sees the app now exists and continues to start the product
