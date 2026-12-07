# release-distribution delta: keel-web-raw-embed

## MODIFIED Requirements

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
