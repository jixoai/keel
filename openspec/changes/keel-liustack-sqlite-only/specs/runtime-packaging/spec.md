# runtime-packaging delta (keel-liustack-sqlite-only)

## MODIFIED Requirements

### Requirement: One binary per archive

Each release archive MUST contain exactly one `keel` binary and its README. There MUST be no `keel-full` or `keel-lite` variants, and a single archive MUST NOT contain a PostgreSQL server runtime (PostgreSQL was removed in issue #749). The binary MAY embed the compressed web client and the platform native client.

#### Scenario: lite download
- **WHEN** a user downloads the platform archive
- **THEN** it contains only the single `keel` binary
- **AND** it contains no database runtime bytes

#### Scenario: source checkout

- **WHEN** a developer runs `go build ./cmd/keel` in a clean checkout
- **THEN** the build succeeds without release assets and starts with a local SQLite mount
- **AND** no external database binary is required

### Requirement: Size evidence is recorded

Each release MUST record the `keel` binary and archive sizes per platform. No unsafe packer (UPX or equivalent) may be used. PostgreSQL server bytes MUST NOT appear in the size table because they are no longer packaged (PostgreSQL removed in issue #749). The report MUST record the raw-only embedded web payload size and state that the standalone `keel-web-<version>.zip` still carries raw + `.gz` + `.br`.

#### Scenario: release report
- **WHEN** a release is published
- **THEN** the size table names the single `keel` artifact per platform
- **AND** the macOS numbers are measured from the actual built artifacts
- **AND** the embedded web payload size is recorded as raw-only
