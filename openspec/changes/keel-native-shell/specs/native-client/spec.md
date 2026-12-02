# native-client Specification

## Purpose

Defines the NSH macOS native client artifact: build, embedding, safe extraction
and readiness. The native client is the desktop surface; there is no webview
fallback on macOS.

## ADDED Requirements

### Requirement: The native client is embedded and extracted

The macOS Keel binary MUST embed the NSH native `.app` payload and extract it to
`$KEEL_HOME/runtime/<version>/client` on first use. The extraction MUST reject
absolute paths, `..` components and unsafe links, and MUST leave no usable
partial client on failure. A marker plus payload hash MUST make later starts a
read.

#### Scenario: first launch
- **WHEN** a freshly installed Keel starts and no client marker exists
- **THEN** it extracts the embedded client and writes the marker
- **AND** later starts reuse the extracted client

#### Scenario: corrupt payload
- **WHEN** the embedded payload fails its hash or extraction
- **THEN** startup fails with a typed error
- **AND** no partial client is launched

### Requirement: The native client is the macOS default

On macOS, when the native client is present, `keel start`/the installed app MUST
launch it and MUST NOT open a browser. The web client remains available for
browser/remote use, but it is not the desktop default.

#### Scenario: installed app
- **WHEN** the reader opens `~/Applications/Keel.app`
- **THEN** an NSH native window appears
- **AND** no browser process is started by Keel

### Requirement: Native client build is release-gated

The release workflow MUST build the native client for each macOS architecture
and fail if the artifact is missing. The client MUST be built from the same
TSX/design system as the web surface.

#### Scenario: missing native artifact
- **WHEN** `nsh package --target macos` fails or produces no `.app`
- **THEN** the release fails before publishing
