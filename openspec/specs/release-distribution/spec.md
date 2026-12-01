# release-distribution Specification

## Purpose

Keep Keel releases independent: the repository's own GitHub Release is the only distribution outlet, with no aggregate mirror, cross-repository token, or second release page to drift.

## Requirements

### Requirement: Keel releases are independent

Keel MUST publish only to `github.com/jixoai/keel` Releases. The release workflow MUST NOT require or read `FDE2E_RELEASES_TOKEN`, and MUST NOT mirror to `jixoai/fde2e-releases`.

#### Scenario: release without fde2e secrets
- **WHEN** a `v*` tag is pushed and no fde2e secrets exist
- **THEN** the release workflow builds the three variants and PostgreSQL runtime assets, publishes `SHA256SUMS.txt`, and succeeds without a mirror step

### Requirement: Release acceptance is recorded

A release is not complete until its assets, checksums, website download page and binary version are verified. A published SHA MUST NOT be rebuilt to make acceptance pass.

#### Scenario: v0.5.0 acceptance
- **WHEN** v0.5.0 is checked
- **THEN** the release assets, SHA256SUMS, download page and `keel version` output agree

### Requirement: Release variants

The release MUST publish three product variants per platform: `keel` (thin
default: compressed web client embedded, no PostgreSQL bytes), `keel-full`
(self-contained: PostgreSQL runtime embedded), and `keel-lite` (SQLite core and
board adapters, no PostgreSQL embedded or downloaded). The release MUST also
publish the PostgreSQL runtime archive used by the thin variant.

#### Scenario: thin first start
- **WHEN** a user runs `keel start` from the default archive
- **THEN** the binary downloads the matching `keel-pg-*` asset from the same
  release, verifies it against `SHA256SUMS.txt`, extracts it under
  `$KEEL_HOME/runtime/<version>`, and starts the local product

#### Scenario: offline self-contained
- **WHEN** a user runs `keel-full start` without network
- **THEN** it starts from the embedded PostgreSQL runtime

### Requirement: Compressed embedded web payload

Release binaries MUST embed the packaged web client as one compressed archive
(`assets/web.tar.gz`), not as a raw file tree. Extraction MUST be path-safe,
idempotent per binary signature, and MUST keep a source checkout (placeholder
assets only) building and falling back to `web/dist`.

#### Scenario: source checkout
- **WHEN** a developer runs `go build ./cmd/keel` in a clean checkout
- **THEN** the build succeeds with no release assets and `keel start` falls back
  to an external PostgreSQL/web with a readable message

### Requirement: Verified, mirror-aware runtime download

The thin runtime download MUST verify SHA-256 from the same release and MUST
honor `KEEL_DOWNLOAD_MIRROR` or `KEEL_GH_PROXY` through the same URL-rewrite
helper used by `keel update`. A checksum mismatch MUST NOT install a runtime.

#### Scenario: checksum mismatch
- **WHEN** the downloaded PostgreSQL archive does not match the release sum
- **THEN** the command fails, removes the temporary tree, and installs nothing

### Requirement: Release size guardrails

The release workflow MUST print every artifact size and MUST fail when the
default, lite, full or PostgreSQL archive exceeds its documented limit.
`docs/RELEASE.md` MUST record the build flags, measured sizes and current
hotspots.

#### Scenario: oversized artifact
- **WHEN** an artifact exceeds its guardrail
- **THEN** the release job fails before publishing
