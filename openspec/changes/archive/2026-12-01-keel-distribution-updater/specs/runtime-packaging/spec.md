# runtime-packaging Specification

## Purpose

Defines the native artifact variants, embedded payload compression and thin
PostgreSQL runtime download, with explicit size and platform evidence.

## ADDED Requirements

### Requirement: One binary per archive

Each release archive MUST contain exactly one runtime binary and its README.
The full and lite variants MUST NOT be packed into one archive.

#### Scenario: lite download
- **WHEN** a user downloads the lite archive
- **THEN** it contains only the SQLite/board-linked binary
- **AND** it contains no PostgreSQL runtime bytes

### Requirement: Lite has no PostgreSQL payload

The lite build MUST exclude the embedded PostgreSQL archive (and any generated
full-only runtime asset). The web client and icon MAY remain embedded.

#### Scenario: lite build
- **WHEN** the lite artifact is built
- **THEN** `hasEmbeddedPG` is false
- **AND** its size is reported separately from the full artifact

### Requirement: Embedded web payload is compressed

The raw web tree MUST NOT be embedded directly. It MUST be packaged as one
compressed archive and extracted once under the runtime directory with the same
path-safety and idempotence as the PostgreSQL archive.

#### Scenario: first start
- **WHEN** a binary with a compressed web payload starts for the first time
- **THEN** it extracts the web tree under `$KEEL_HOME/runtime/<version>`
- **AND** a later start reuses the extracted tree

### Requirement: Thin PostgreSQL runtime is checksummed and mirrorable

A thin full artifact MAY omit the embedded PostgreSQL runtime. On first use it
MUST download the platform runtime through the update/mirror URL rewriting,
verify SHA-256, extract safely, and fail without leaving a partial runtime on
error. A self-contained full artifact MUST remain available for offline use.

#### Scenario: mirror download
- **WHEN** a mirror or gh-proxy URL is configured
- **THEN** the runtime asset is requested through that mirror
- **AND** a checksum mismatch or extraction failure leaves no usable partial runtime

### Requirement: Size evidence is recorded

Each release MUST record per-variant binary and archive sizes. No unsafe
packer (UPX or equivalent) may be used.

#### Scenario: release report
- **WHEN** a release is published
- **THEN** the size table names the full, thin and lite artifacts per platform
- **AND** the macOS numbers are measured from the actual built artifacts
