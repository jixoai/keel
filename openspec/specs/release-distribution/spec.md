# release-distribution Specification

## Purpose

Keep Keel releases independent: the repository's own GitHub Release is the only distribution outlet, with no aggregate mirror, cross-repository token, or second release page to drift.

## Requirements

### Requirement: Keel releases are independent

Keel MUST publish only to `github.com/jixoai/keel` Releases. The release workflow MUST NOT require or read `FDE2E_RELEASES_TOKEN`, and MUST NOT mirror to `jixoai/fde2e-releases`.

#### Scenario: release without fde2e secrets
- **WHEN** a `v*` tag is pushed and no fde2e secrets exist
- **THEN** the release workflow builds the single `keel` product archive per platform, publishes `SHA256SUMS.txt`, and succeeds without a mirror step
- **AND** no PostgreSQL runtime archive is built or published

### Requirement: Release acceptance is recorded

A release is not complete until its assets, checksums, website download page and binary version are verified. A published SHA MUST NOT be rebuilt to make acceptance pass.

#### Scenario: v0.5.0 acceptance
- **WHEN** v0.5.0 is checked
- **THEN** the release assets, SHA256SUMS, download page and `keel version` output agree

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
(`assets/web.tar.gz`), not as a raw file tree. The embedded archive MUST contain
the raw web files only: it MUST list `index.html` and MUST NOT contain any
`.gz` or `.br` sidecar member. The standalone `keel-web-<version>.zip` MUST
keep the complete static-hosting tree, including the raw files and the `.gz` /
`.br` sidecars produced by the web build. The runtime MUST serve an embedded
raw asset with its original MIME type and without `Content-Encoding`; sidecar
negotiation MUST remain available for external builds that contain sidecars.
Extraction MUST be path-safe, idempotent per binary signature, and MUST keep a
source checkout (placeholder assets only) building and falling back to
`web/dist`.

#### Scenario: raw-only embedded payload
- **WHEN** the release workflow builds `web.tar.gz` for embedding
- **THEN** `tar -tzf web.tar.gz` lists no `.gz` or `.br` entry and lists `index.html`
- **AND** the standalone `keel-web-<version>.zip` still contains the raw, `.gz` and `.br` files

#### Scenario: raw asset request
- **WHEN** a client requests an embedded hashed asset with `Accept-Encoding: br, gzip`
- **THEN** the response is 200 with the raw body, the asset's original MIME type and no `Content-Encoding`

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
