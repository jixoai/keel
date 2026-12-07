# runtime-packaging Specification

## Purpose
Defines the single `keel` artifact, embedded payload compression and size
evidence, with no bundled PostgreSQL runtime.

## Requirements

### Requirement: One binary per archive

Each release archive MUST contain exactly one `keel` binary and its README. There MUST be no
`keel-full` or `keel-lite` variants, and a single archive MUST NOT contain a PostgreSQL
server runtime. The binary MAY embed the compressed web client and the platform native client.

#### Scenario: lite download
- **WHEN** a user downloads the platform archive
- **THEN** it contains only the single `keel` binary
- **AND** it contains no PostgreSQL runtime bytes

#### Scenario: source checkout

- **WHEN** a developer runs `go build ./cmd/keel` in a clean checkout
- **THEN** the build succeeds without release assets and starts with a local SQLite mount
- **AND** no PostgreSQL binary is required

### Requirement: Embedded web payload is compressed

The raw web tree MUST NOT be embedded directly. It MUST be packaged as one
gzip tar (`assets/web.tar.gz`) whose members are the raw web files only; the
archive MUST contain `index.html` and MUST NOT contain `.gz` or `.br` sidecar
members. Extraction MUST be path-safe and idempotent, keyed to the binary
payload signature, and MUST keep the existing
`$KEEL_HOME/runtime/<version>` layout. The standalone web zip is out of scope
for this requirement and keeps its three encodings.

#### Scenario: first start
- **WHEN** a binary with a compressed web payload starts for the first time
- **THEN** it extracts the web tree under `$KEEL_HOME/runtime/<version>`
- **AND** a later start reuses the extracted tree

#### Scenario: raw-only archive
- **WHEN** a release binary embeds the packaged web archive
- **THEN** the archive contains `index.html` and no `.gz`/`.br` member
- **AND** serving an embedded asset returns the raw bytes with the original MIME type and no `Content-Encoding`

### Requirement: Size evidence is recorded

Each release MUST record the `keel` binary and archive sizes per platform. No unsafe packer
(UPX or equivalent) may be used. PostgreSQL server bytes MUST NOT appear in the size table
because they are no longer packaged. The report MUST record the raw-only embedded web payload
size and state that the standalone `keel-web-<version>.zip` still carries raw + `.gz` + `.br`.

#### Scenario: release report
- **WHEN** a release is published
- **THEN** the size table names the single `keel` artifact per platform
- **AND** the macOS numbers are measured from the actual built artifacts
- **AND** the embedded web payload size is recorded as raw-only
