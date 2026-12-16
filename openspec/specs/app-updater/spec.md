# app-updater Specification

## Purpose
Defines the in-app updater: discovery, custom UI, download progress, checksummed
install, mirror/proxy configuration and the NSH-native adapter boundary.

## Requirements

### Requirement: The updater is usable without a terminal

The product MUST expose an owner-gated update API and a custom UI showing the
current version, latest version, release notes, check action, download progress,
install/relaunch action and typed errors. A second apply while one is running
MUST be refused.

#### Scenario: check and apply
- **WHEN** the user opens Settings/About and checks for updates
- **THEN** the UI reports up-to-date or the latest version and notes
- **AND** applying downloads with progress, verifies SHA-256 and stages the update

### Requirement: Mirror and proxy are configurable per installation

The updater MUST honor a flag, an environment variable and persisted
per-install settings for a mirror and custom manifest. It MUST support a
gh-proxy-style prefix and a `{url}` template, rewrite every release/asset URL
consistently, and allow HTTPS only (loopback HTTP for tests).

Mirror rewriting MUST apply to release discovery as well as to downloads: the
manifest candidate, the release page and every asset request go through the
same rewrite, and the download base remains the canonical (pre-mirror) URL so a
prefix mirror is applied exactly once.

Discovery MUST learn the latest tag from the first source that answers, in this
order:

1. a JSON release manifest at `<release page>.json` (the canonical page's
   `latest.json` sibling). When the base serves an object carrying `tag`, that
   manifest is authoritative: it supplies the tag, the asset list with URLs and
   optional sizes, and optional SHA-256 digests. It MUST be validated strictly
   — `tag` matching `v?X.Y.Z`, plain file names for assets, 64-hex digests,
   no unknown fields — and an invalid manifest MUST fail the check naming the
   manifest, never fall back to a page guess.
2. the release page's redirect to `/releases/tag/<tag>`, as GitHub serves it;
3. the release page body when a proxy returns it inline (200, no redirect):
   only the `<link rel="canonical">` or `og:url` under
   `/owner/repo/releases/tag/<tag>` is read. The repository MUST equal the
   configured manifest's repository, an absolute value MUST be on a GitHub
   release-page host, the tag MUST match `v?X.Y.Z`, and a page naming two
   different tags MUST be refused. The inline page MUST NOT contribute a URL
   that is then fetched.

A manifest asset URL MUST pass the same URL policy as a download and MUST
resolve to a GitHub host or the manifest's own host. A digest the manifest
declares for the selected asset MUST be the canonical checksum for the install;
`SHA256SUMS.txt` is fetched only when the manifest does not declare one.

#### Scenario: gh-proxy

- **WHEN** the mirror is `https://gh-proxy.com`
- **THEN** a GitHub release asset URL is requested through that prefix
- **AND** the checksum in `SHA256SUMS.txt` is still verified against the bytes

#### Scenario: 200-inline mirror

- **WHEN** a prefix mirror answers the rewritten `/releases/latest` with 200 and
  an inlined page instead of a redirect
- **THEN** the check reads the tag from the page's canonical link or `og:url`
- **AND** the asset URL is built from the configured manifest and downloaded
  through the mirror like on the 302 path

#### Scenario: canonical manifest

- **WHEN** the release base serves `latest.json` with `tag` and asset digests
- **THEN** the check uses that tag and digest without fetching the page or
  `SHA256SUMS.txt`
- **AND** an apply verifies the archive against the digest the manifest declared

#### Scenario: malformed manifest

- **WHEN** `latest.json` is an object whose `tag` is empty, is not `vX.Y.Z`,
  carries an unknown field or a stray digest name, or declares no assets
- **THEN** the check fails with an error naming the manifest
- **AND** it does not report a tag from the page and does not report only
  `cannot read a release tag`

#### Scenario: manifest cannot redirect the download

- **WHEN** a manifest asset URL points at a host that is neither a GitHub host
  nor the manifest's own host
- **THEN** the manifest is refused

#### Scenario: page from another repository or host

- **WHEN** an inline page's canonical link names another repository, an
  absolute canonical URL is not on a GitHub host, or the page names two tags
- **THEN** no tag is taken from it and the check reports why

### Requirement: Install is atomic and app-aware

On macOS the updater MUST replace the binary atomically, re-sign the `.app`
ad-hoc, verify the signature, and require a relaunch. It MUST NOT leave a
half-written binary.

#### Scenario: macOS .app update
- **WHEN** an update is applied to the installed `.app`
- **THEN** the new `keel-bin` is staged and atomically swapped
- **AND** the app signature verifies before the relaunch is offered

### Requirement: NSH integration is capability-gated

Where an NSH-native host and `nsh/updater` are available, the app MAY use it
for update discovery/download/install. On web or the current Go `.app` it MUST
use the Keel updater. The implementation MUST NOT claim a runtime mirror/origin
override that NSH does not provide.

#### Scenario: web fallback
- **WHEN** the web build checks for updates
- **THEN** it calls the Keel API
- **AND** it does not import an unavailable NSH-native module

### Requirement: The release manifest has a published shape

The updater's manifest contract MUST be documented for a mirror or a self-hosted
release server to implement: `tag` (required, `v?X.Y.Z`), optional
`name`/`notes`/`body`/`html_url`, `assets` (required, at least one entry with
`name` and optional `url`/`size`/`sha256`), and an optional top-level `sha256`
map from asset name to digest. An asset `url` MAY be absolute or relative to the
manifest.

#### Scenario: mirror operator reads the contract

- **WHEN** a mirror operator reads `site/docs/downloads.md` or
  `docs/RELEASE.md`
- **THEN** the manifest shape and its strict validation rules are stated, and
  the inline-page fallback is labelled transitional
