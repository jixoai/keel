# release-distribution delta (keel-liustack-sqlite-only)

## MODIFIED Requirements

### Requirement: Keel releases are independent

Keel MUST publish only to `github.com/jixoai/keel` Releases. The release workflow MUST NOT require or read `FDE2E_RELEASES_TOKEN`, and MUST NOT mirror to `jixoai/fde2e-releases`.

#### Scenario: release without fde2e secrets
- **WHEN** a `v*` tag is pushed and no fde2e secrets exist
- **THEN** the release workflow builds the single `keel` product archive per platform, publishes `SHA256SUMS.txt`, and succeeds without a mirror step
- **AND** no database runtime archive is built or published

### Requirement: Release variants

The release MUST publish exactly one product variant per platform: `keel`. The binary MUST embed the compressed web client and the native client where the platform supports it, and MUST include the SQLite engine. The release MUST NOT publish `keel-full`, `keel-lite` or `keel-pg-*` assets, and MUST NOT require an external database server to start the product. PostgreSQL was removed (issue #749): `engine = "postgres"` is rejected at config load.

#### Scenario: thin first start
- **WHEN** a user runs `keel start` from the default archive
- **THEN** the binary starts a local SQLite mount and the embedded web client
- **AND** it does not download or start any database runtime

#### Scenario: offline self-contained
- **WHEN** a user runs `keel start` without network
- **THEN** it starts from the embedded SQLite engine and web client
- **AND** no database runtime is required

#### Scenario: single desktop artifact
- **WHEN** a user downloads the `keel` archive for their platform
- **THEN** it contains one binary that starts with an embedded SQLite mount and no network access
- **AND** it contains no database runtime bytes or download step

#### Scenario: external PostgreSQL
- **WHEN** an operator configures a `postgres` mount with a `dsn_env`
- **THEN** config load rejects the mount naming the removed engine/key and SQLite as the only engine
- **AND** the binary never connects to an external PostgreSQL server

### Requirement: Compressed embedded web payload

Release binaries MUST embed the packaged web client as one compressed archive (`assets/web.tar.gz`), not as a raw file tree. The embedded archive MUST contain the raw web files only: it MUST list `index.html` and MUST NOT contain any `.gz` or `.br` sidecar member. The standalone `keel-web-<version>.zip` MUST keep the complete static-hosting tree, including the raw files and the `.gz` / `.br` sidecars produced by the web build. The runtime MUST serve an embedded raw asset with its original MIME type and without `Content-Encoding`; sidecar negotiation MUST remain available for external builds that contain sidecars. Extraction MUST be path-safe, idempotent per binary signature, and MUST keep a source checkout (placeholder assets only) building and falling back to `web/dist`.

#### Scenario: raw-only embedded payload
- **WHEN** the release workflow builds `web.tar.gz` for embedding
- **THEN** `tar -tzf web.tar.gz` lists no `.gz` or `.br` entry and lists `index.html`
- **AND** the standalone `keel-web-<version>.zip` still contains the raw, `.gz` and `.br` files

#### Scenario: raw asset request
- **WHEN** a client requests an embedded hashed asset with `Accept-Encoding: br, gzip`
- **THEN** the response is 200 with the raw body, the asset's original MIME type and no `Content-Encoding`

#### Scenario: source checkout
- **WHEN** a developer runs `go build ./cmd/keel` in a clean checkout
- **THEN** the build succeeds with no release assets and `keel start` uses a local SQLite mount plus `web/dist`
- **AND** no external database is required
