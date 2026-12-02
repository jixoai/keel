# native-shell Specification

## Purpose

Defines the macOS `~/Applications/Keel.app` bundle, its plist/binary/resource
layout, launch contract and lifecycle. The outer app is the Go kernel launcher;
the visible window is the NSH native client.

## ADDED Requirements

### Requirement: The installed app is a standard macOS bundle

`keel install` MUST create `~/Applications/Keel.app` with
`Contents/Info.plist`, `Contents/MacOS/keel` (the Go kernel binary),
`Contents/Resources/client` (the native client payload) and the icon. The
bundle MUST be staged and atomically replaced; a failed install MUST leave the
previous bundle usable.

#### Scenario: fresh install
- **WHEN** `keel install` runs on macOS
- **THEN** `~/Applications/Keel.app` contains the plist, kernel and client
- **AND** the old bundle is not deleted before the new one is ready

#### Scenario: forced reinstall from the running app
- **WHEN** the reader runs `keel install --force` from the installed app
- **THEN** the replacement is staged before the running bundle is moved
- **AND** the installed app remains launchable

### Requirement: Launch starts the kernel and the native window

Opening the app MUST start/attach the local kernel, wait for readiness, then
launch the native client with a resolved API origin. It MUST NOT open a browser
when the native client is present.

#### Scenario: double-click
- **WHEN** the reader opens `~/Applications/Keel.app`
- **THEN** the kernel reaches `/v1/ready`
- **AND** the NSH native window opens against the local origin

### Requirement: The launch origin is explicit

The native client MUST receive the kernel API origin through a documented
contract (`--api-base`, `KEEL_AGENT_URL`, or an equivalent launch parameter),
with `http://127.0.0.1:13750` as the documented local fallback. It MUST NOT
depend on browser `window`/`location` or `web/host.js`.

#### Scenario: custom port
- **WHEN** the kernel listens on a non-default local port
- **THEN** the client receives that origin and its requests reach it

### Requirement: Uninstall is user-data safe

`keel uninstall` MUST remove the app bundle and keep user data; `--purge`
MUST remove both. Uninstall MUST NOT remove a client extracted outside the app
without the data flag.

#### Scenario: uninstall
- **WHEN** the reader runs `keel uninstall`
- **THEN** `~/Applications/Keel.app` is gone
- **AND** `$KEEL_HOME` data remains until `--purge`
