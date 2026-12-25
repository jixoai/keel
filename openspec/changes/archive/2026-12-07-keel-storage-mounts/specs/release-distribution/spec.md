# Spec delta: release-distribution（keel-storage-mounts）

## MODIFIED Requirements

### Requirement: Keel releases are independent

Keel MUST publish only to `github.com/jixoai/keel` Releases. The release workflow MUST NOT require or read `FDE2E_RELEASES_TOKEN`, and MUST NOT mirror to `jixoai/fde2e-releases`.

#### Scenario: release without fde2e secrets
- **WHEN** a `v*` tag is pushed and no fde2e secrets exist
- **THEN** the release workflow builds the single `keel` product archive per platform, publishes `SHA256SUMS.txt`, and succeeds without a mirror step
- **AND** no PostgreSQL runtime archive is built or published

### Requirement: Release variants

The release MUST publish exactly one product variant per platform: `keel`. The binary MUST embed the compressed web client and the native client where the platform supports it, and MUST include the SQLite engine. The release MUST NOT publish `keel-full`, `keel-lite` or `keel-pg-*` assets, and MUST NOT require a PostgreSQL server to start the product. A deployment that wants PostgreSQL MUST configure an external `postgres` mount.

#### Scenario: thin first start
- **WHEN** a user runs `keel start` from the default archive
- **THEN** the binary starts a local SQLite mount and the embedded web client
- **AND** it does not download or start a PostgreSQL runtime

#### Scenario: offline self-contained
- **WHEN** a user runs `keel start` without network
- **THEN** it starts from the embedded SQLite engine and web client
- **AND** no PostgreSQL runtime is required

#### Scenario: single desktop artifact
- **WHEN** a user downloads the `keel` archive for their platform
- **THEN** it contains one binary that starts with an embedded SQLite mount and no network access
- **AND** it contains no PostgreSQL runtime bytes or download step

#### Scenario: external PostgreSQL
- **WHEN** an operator configures a `postgres` mount with a `dsn_env`
- **THEN** the same binary connects to that external server
- **AND** no bundled PostgreSQL process is started

### Requirement: Compressed embedded web payload

Release binaries MUST embed the packaged web client as one compressed archive
(`assets/web.tar.gz`), not as a raw file tree. Extraction MUST be path-safe,
idempotent per binary signature, and MUST keep a source checkout (placeholder
assets only) building and falling back to `web/dist`.

#### Scenario: source checkout
- **WHEN** a developer runs `go build ./cmd/keel` in a clean checkout
- **THEN** the build succeeds with no release assets and `keel start` uses a
  local SQLite mount plus `web/dist`
- **AND** no external PostgreSQL is required

### Requirement: Release size guardrails

The release workflow MUST print the single `keel` artifact size per platform and MUST fail when it exceeds the documented limit. `docs/RELEASE.md` MUST record the build flags, measured sizes and current hotspots for the single-variant release.

#### Scenario: oversized artifact
- **WHEN** the `keel` artifact exceeds its guardrail
- **THEN** the release job fails before publishing

## REMOVED Requirements

### Requirement: Verified, mirror-aware runtime download

**Reason**: The product no longer downloads or embeds a PostgreSQL server runtime; SQLite is the embedded default and PostgreSQL is an external mount.

**Migration**: Remove `keel-pg-*` assets, `KEEL_DOWNLOAD_MIRROR`/`KEEL_GH_PROXY` runtime-download paths and their tests. Operators who need PostgreSQL configure a `postgres` mount with an external DSN; the DSN environment variable remains the only secret input.
