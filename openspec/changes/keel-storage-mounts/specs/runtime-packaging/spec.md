# Spec delta: runtime-packaging（keel-storage-mounts）

## MODIFIED Requirements

### Requirement: One binary per archive

Each release archive MUST contain exactly one `keel` binary and its README. There MUST be no
`keel-full` or `keel-lite` variants, and a single archive MUST NOT contain a PostgreSQL
server runtime. The binary MAY embed the compressed web client and the platform native client.

#### Scenario: lite download
- **WHEN** a user downloads the platform archive
- **THEN** it contains only the single `keel` binary
- **AND** it contains no PostgreSQL runtime bytes

#### Scenario: desktop download

- **WHEN** a user downloads the platform archive
- **THEN** it contains only the `keel` binary and README
- **AND** it contains no PostgreSQL runtime bytes

#### Scenario: source checkout

- **WHEN** a developer runs `go build ./cmd/keel` in a clean checkout
- **THEN** the build succeeds without release assets and starts with a local SQLite mount
- **AND** no PostgreSQL binary is required

### Requirement: Embedded web payload is compressed

The raw web tree MUST NOT be embedded directly. It MUST be packaged as one compressed archive and extracted once under the runtime directory with the same path-safety and idempotence as before.

#### Scenario: first start
- **WHEN** a binary with a compressed web payload starts for the first time
- **THEN** it extracts the web tree under `$KEEL_HOME/runtime/<version>`
- **AND** a later start reuses the extracted tree

### Requirement: Size evidence is recorded

Each release MUST record the `keel` binary and archive sizes per platform. No unsafe packer
(UPX or equivalent) may be used. PostgreSQL server bytes MUST NOT appear in the size table
because they are no longer packaged.

#### Scenario: release report
- **WHEN** a release is published
- **THEN** the size table names the single `keel` artifact per platform
- **AND** the macOS numbers are measured from the actual built artifacts

## REMOVED Requirements

### Requirement: Lite has no PostgreSQL payload

**Reason**: There is no longer a lite variant; every build excludes the PostgreSQL server runtime and includes SQLite.

**Migration**: Remove `keel_lite`/`keel_pg_embedded`/`keel_thin` build tags and the variant-specific build/test matrix. Use `go build ./cmd/keel` for every platform.

### Requirement: Thin PostgreSQL runtime is checksummed and mirrorable

**Reason**: The product no longer downloads a PostgreSQL server runtime. PostgreSQL is an optional external mount.

**Migration**: Delete `downloadPGRuntime`, `pgSignature`, `ensurePGRuntime`, `pgassets/**` and the release PG assembly. Configure an external `postgres` mount with `dsn_env` when PostgreSQL is required.
