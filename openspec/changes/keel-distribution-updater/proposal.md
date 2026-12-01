# Proposal: keel-distribution-updater

## Why

The v0.7.1 macOS archive is 212 MB because it contains two binaries
(`keel` and `keel-lite`) and each embeds the PostgreSQL runtime (68 MB
compressed on macOS) and the raw web client (~29 MB). This is not Go/native
bloat; it is duplicated embedded payload. A native app should not require a
200 MB download, especially when the web client is only ~18 MB compressed.

Keel also has only a command-line `keel update`. The product needs a custom
in-app upgrade UI, GitHub Releases checks, download progress, and a configurable
mirror for users in mainland China (gh-proxy-style or a custom endpoint).
NSH's native `nsh/updater` exists and supports a custom UI, but its update
origin is fixed at package time and it has no runtime mirror/proxy override;
Keel's current desktop app is a Go `.app`, not an NSH-packaged app. The updater
must therefore be owned by Keel, with an NSH adapter where the native module is
actually available.

## What Changes

### 1. Slim, honest artifacts

- Ship one variant per archive: full and lite are no longer packed together.
- `keel-lite` must not embed the PostgreSQL runtime; it is SQLite-only.
- Compress the embedded web payload instead of embedding the raw tree.
- Add a thin full variant that downloads the checksummed PostgreSQL runtime on
  first use, with the same mirror rules as the updater. Keep a self-contained
  full artifact as an explicit option.
- Record before/after binary and archive sizes; no UPX or unsafe packers.
- macOS is the acceptance platform; Windows remains compile-only until the
  Owner's real Windows machine.

### 2. In-app updater

- A reusable self-update service (check, notes, download progress, SHA-256,
  atomic stage/replace, macOS ad-hoc re-sign, relaunch) used by both the CLI and
  the HTTP API.
- Custom Settings/About UI: current/latest version, release notes, check,
  download progress, install/relaunch, errors.
- Mirror configuration: `--mirror`, `KEEL_UPDATE_MIRROR`, and persisted
  per-install settings. Support gh-proxy prefix (`https://gh-proxy.com/https://github.com/...`)
  and `{url}` templates; allow a fully custom manifest URL. HTTPS except loopback.
- NSH adapter: use `nsh/updater` only when the native module is available; do
  not claim runtime origin override that NSH does not provide.

## Capabilities

### New Capabilities

- `runtime-packaging`: variant/archive layout, embedded payload compression,
  thin PostgreSQL runtime download and size evidence.
- `app-updater`: update discovery, mirror/proxy rewriting, download progress,
  install/relaunch, custom UI and NSH adapter boundary.

### Modified Capabilities

None. Existing runtime and plugin contracts are unchanged.

## Impact

- `.github/workflows/release.yml`, `scripts/package-self-contained.sh`
- `cmd/keel/bundle.go`, `start.go`, `install.go`, `db.go`, `update.go`
- new `internal/selfupdate` and `/v1/update/*` API
- `web/src` settings/about surface
- release README/site docs and size evidence
