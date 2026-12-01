# app-updater Specification

## Purpose

Defines the in-app updater: discovery, custom UI, download progress, checksummed
install, mirror/proxy configuration and the NSH-native adapter boundary.

## ADDED Requirements

### Requirement: The updater is usable without a terminal

The product MUST expose an owner-gated update API and a custom UI showing the
current version, latest version, release notes, check action, download progress,
install/relaunch action and typed errors. A second apply while one is running
MUST be refused.

#### Scenario: check and apply
- **WHEN** the user opens Settings/About and checks for updates
- **THEN** the UI reports up-to-date or the latest version and notes
- **AND** applying downloads with progress, verifies SHA-256 and stages the update

### Requirement: Mirror and proxy are configurable per installation

The updater MUST honor a flag, an environment variable and persisted
per-install settings for a mirror and custom manifest. It MUST support a
gh-proxy-style prefix and a `{url}` template, rewrite every release/asset URL
consistently, and allow HTTPS only (loopback HTTP for tests).

#### Scenario: gh-proxy
- **WHEN** the mirror is `https://gh-proxy.com`
- **THEN** a GitHub release asset URL is requested through that prefix
- **AND** the checksum in `SHA256SUMS.txt` is still verified against the bytes

### Requirement: Install is atomic and app-aware

On macOS the updater MUST replace the binary atomically, re-sign the `.app`
ad-hoc, verify the signature, and require a relaunch. It MUST NOT leave a
half-written binary.

#### Scenario: macOS .app update
- **WHEN** an update is applied to the installed `.app`
- **THEN** the new `keel-bin` is staged and atomically swapped
- **AND** the app signature verifies before the relaunch is offered

### Requirement: NSH integration is capability-gated

Where an NSH-native host and `nsh/updater` are available, the app MAY use it
for update discovery/download/install. On web or the current Go `.app` it MUST
use the Keel updater. The implementation MUST NOT claim a runtime mirror/origin
override that NSH does not provide.

#### Scenario: web fallback
- **WHEN** the web build checks for updates
- **THEN** it calls the Keel API
- **AND** it does not import an unavailable NSH-native module
