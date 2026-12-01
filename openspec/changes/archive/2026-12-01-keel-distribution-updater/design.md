# Design: keel-distribution-updater

## 1. Artifact layout

Three native variants may be produced:

| Variant | PostgreSQL | Web | Intended use |
|---|---|---|---|
| `keel` (thin) | downloaded on first use | embedded compressed | default desktop |
| `keel-full` | embedded | embedded compressed | offline/self-contained |
| `keel-lite` | none | embedded compressed | SQLite project runtime |

Each archive contains exactly one binary plus README. The release publishes
per-platform archives for every variant it builds, plus the web zip and
`SHA256SUMS.txt`.

The embedded web payload is a single compressed asset (`assets/web.tar.gz` or
zip) extracted once under `$KEEL_HOME/runtime/<version>`; the raw tree is never
embedded. The extraction is path-safe and idempotent, keyed by version and
content size.

## 2. Thin PostgreSQL runtime

The thin binary embeds no `pg.txz`. On first `keel start`/`keel install` it:

1. resolves the runtime asset for `GOOS/GOARCH` (`pg-<os>-<arch>.txz` or the
   release's actual name);
2. downloads through the same URL-rewriting helper as the updater;
3. verifies SHA-256 from `SHA256SUMS.txt` (or an embedded/signed manifest);
4. extracts safely under `$KEEL_HOME/runtime/<version>`;
5. writes the same readiness marker as the embedded path.

Failure leaves no partial runtime directory and reports a retryable error.
Offline users choose `keel-full`.

## 3. Self-update service

`internal/selfupdate` owns:

- release discovery from the GitHub release page (no API rate limit) or a custom
  JSON manifest;
- `MirrorURL` rewriting: `{url}` template with URL-escaped original, otherwise
  prefix style (`mirror + "/" + original`);
- SHA-256 verification, archive extraction, staged atomic replace;
- macOS `.app` ad-hoc re-sign/verify and restart-required state;
- progress callbacks and typed errors.

The CLI and HTTP API are adapters over this service. The API is owner-gated and
streams progress (SSE or bounded polling). A second apply while one is running
is a conflict.

Settings live in `$KEEL_HOME/update.json` (0600): `manifest`, `mirror`. For one
invocation, a flag beats the persisted setting, which beats the environment
(`KEEL_UPDATE_MIRROR`, then `KEEL_DOWNLOAD_MIRROR`, then `KEEL_GH_PROXY`), which
beats the default. The UI edits the persisted file; a deployment-wide env value
does not silently override an operator's explicit UI choice.

## 4. NSH boundary

`nsh/updater` is used only where `nsh/updater` is available (NSH-native host).
NSH supports `updater.github` or a signed custom manifest URL, and code may
select only a named channel; it cannot take a runtime mirror URL. Keel's Go
`.app` therefore uses the Keel service. The web build falls back to the Keel
API; it never imports an unavailable native module on web.

## 5. Acceptance

- macOS arm64: thin and lite archives download, start, and install; self-update
  check/apply from a local fixture release works; `.app` is re-signed.
- Before/after sizes recorded; lite has no PostgreSQL bytes.
- Mirror tests cover prefix, `{url}`, custom manifest, HTTPS/loopback rules and
  checksum mismatch.
- Windows compiles; real-machine verification is deferred to the Owner.
