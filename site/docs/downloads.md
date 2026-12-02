---
title: Download
---

# Download keel

keel 0.9.2 ships **three variants per platform**, all with a compressed web
client and the README embedded:

- **`keel`** (default, recommended) — thin: no PostgreSQL bytes. The first
  `start`/`install` downloads the PostgreSQL 18 runtime from the same release,
  verifies its SHA-256 and extracts it under `$KEEL_HOME/runtime/<version>`.
- **`keel-full`** — self-contained: the same app with the PostgreSQL 18 runtime
  embedded. It needs no runtime download and works fully offline.
- **`keel-lite`** — SQLite core + board adapters and the web client. It never
  embeds or downloads PostgreSQL; it serves a project selected by `keel.toml`.

> **Windows users: use v0.6.2 or later.** v0.6.0's first start hangs after
> PostgreSQL becomes ready; v0.6.1 fixes that but still fails when `KEEL_HOME`
> contains Chinese characters. v0.6.2 extracts the embedded runtime to an ASCII
> cache while the database stays under `KEEL_HOME`.

**Current release: `v0.9.2`** (pre-1.0; expect breaking changes between minor
versions.) Every v0.9.2 platform has the full matrix below: the thin `keel`,
the self-contained `keel-full`, the SQLite `keel-lite`, plus a separate
PostgreSQL runtime and the web client.

v0.7.1 is historical: it predates this matrix, so each v0.7.1 platform archive
contains the self-contained `keel` (the role `keel-full` has today) and
`keel-lite`; there is no separate `keel-full` or `keel-pg-*` asset. A v0.7.1
binary has no variant stamp, so its updater follows the old thin asset name.
Download `keel-full` explicitly if that install must stay self-contained.

## v0.9.2 layout

| Asset | Variant / contents | PostgreSQL |
|---|---|---|
| `keel-<version>-<os>-<arch>` (`.tar.gz`; `.zip` on Windows) | `keel` — default thin build, web client and README embedded | downloaded on first `start`/`install`, SHA-256 verified |
| `keel-full-<version>-<os>-<arch>` (`.tar.gz`; `.zip` on Windows) | `keel-full` — self-contained build | embedded, fully offline |
| `keel-lite-<version>-<os>-<arch>` (`.tar.gz`; `.zip` on Windows) | `keel-lite` — SQLite core + board adapters, web client | none (never embedded, never downloaded) |
| `keel-pg-<pg-version>-<os>-<arch>.txz` | the PostgreSQL 18 runtime the thin build downloads | runtime asset |
| `keel-web-<version>.zip` | the packaged web client (optional, for `serve -web-dir`) | — |
| `SHA256SUMS.txt` | one SHA-256 line per artifact | — |

Measured on macOS arm64 with PostgreSQL 18.7.0 for v0.9.2; archive bytes move
slightly with tar timestamps:

| Artifact | Binary | Archive |
|---|---:|---:|
| `keel` (thin default) | 74.1 MB | 49.4 MB |
| `keel-full` (self-contained) | 145.8 MB | 121.2 MB |
| `keel-lite` (SQLite) | 78.9 MB | 51.4 MB |
| `keel-pg-18.7.0-darwin-arm64.txz` | — | 67.9 MB |
| `web.tar.gz` (embedded in every variant) | — | 15.8 MB |

The thin first run is about **117.3 MB** in total (49.4 MB archive + 67.9 MB
runtime); users who already have the runtime, or use `keel-full`, never
download it. The embedded web payload is one `web.tar.gz` (about 15.8 MB)
extracted at startup under `$KEEL_HOME/runtime/<version>/web` in every variant.

macOS archives also embed the **NSH native client** (18.7 MB arm64 / 20.5 MB
x86_64): `keel install` writes `~/Applications/Keel.app`, and a double-click
opens the native AppKit window, not a browser. Linux and Windows use the web
client; their native packaging is a follow-up. macOS arm64 is measured; the
other platforms are cross-built, and Windows real-machine verification is
still pending — do not treat a green cross-build as Windows acceptance.

## Download v0.9.2

Every archive contains only its own binary and `README.md`.

| Platform | `keel` (thin, recommended) | `keel-full` (offline) | `keel-lite` (SQLite) |
|---|---|---|---|
| macOS · Apple silicon | [keel-0.9.2-darwin-arm64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-0.9.2-darwin-arm64.tar.gz) | [keel-full-0.9.2-darwin-arm64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-full-0.9.2-darwin-arm64.tar.gz) | [keel-lite-0.9.2-darwin-arm64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-lite-0.9.2-darwin-arm64.tar.gz) |
| macOS · Intel | [keel-0.9.2-darwin-amd64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-0.9.2-darwin-amd64.tar.gz) | [keel-full-0.9.2-darwin-amd64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-full-0.9.2-darwin-amd64.tar.gz) | [keel-lite-0.9.2-darwin-amd64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-lite-0.9.2-darwin-amd64.tar.gz) |
| Linux · x86-64 | [keel-0.9.2-linux-amd64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-0.9.2-linux-amd64.tar.gz) | [keel-full-0.9.2-linux-amd64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-full-0.9.2-linux-amd64.tar.gz) | [keel-lite-0.9.2-linux-amd64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-lite-0.9.2-linux-amd64.tar.gz) |
| Linux · arm64 | [keel-0.9.2-linux-arm64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-0.9.2-linux-arm64.tar.gz) | [keel-full-0.9.2-linux-arm64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-full-0.9.2-linux-arm64.tar.gz) | [keel-lite-0.9.2-linux-arm64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-lite-0.9.2-linux-arm64.tar.gz) |
| Windows · x86-64 | [keel-0.9.2-windows-amd64.zip](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-0.9.2-windows-amd64.zip) | [keel-full-0.9.2-windows-amd64.zip](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-full-0.9.2-windows-amd64.zip) | [keel-lite-0.9.2-windows-amd64.zip](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-lite-0.9.2-windows-amd64.zip) |

PostgreSQL runtime (thin first run; `keel start` picks the matching asset):

| Platform | Runtime |
|---|---|
| macOS · Apple silicon | [keel-pg-18.7.0-darwin-arm64.txz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-pg-18.7.0-darwin-arm64.txz) |
| macOS · Intel | [keel-pg-18.7.0-darwin-amd64.txz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-pg-18.7.0-darwin-amd64.txz) |
| Linux · x86-64 | [keel-pg-18.7.0-linux-amd64.txz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-pg-18.7.0-linux-amd64.txz) |
| Linux · arm64 | [keel-pg-18.7.0-linux-arm64.txz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-pg-18.7.0-linux-arm64.txz) |
| Windows · x86-64 | [keel-pg-18.7.0-windows-amd64.txz](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-pg-18.7.0-windows-amd64.txz) |

Web client and checksums: [keel-web-0.9.2.zip](https://github.com/jixoai/keel/releases/download/v0.9.2/keel-web-0.9.2.zip) ·
[`SHA256SUMS.txt`](https://github.com/jixoai/keel/releases/download/v0.9.2/SHA256SUMS.txt) ·
[the v0.9.2 release](https://github.com/jixoai/keel/releases/tag/v0.9.2)

## Start

```bash
# Default thin build: the first run downloads PostgreSQL.
chmod +x keel
./keel install        # macOS: generate ~/Applications/Keel.app (ad-hoc signed, no notarization)
./keel start          # any platform: run in place (Windows registers on first run)

# Self-contained / offline: use the keel-full archive instead
chmod +x keel-full
./keel-full start
```

`keel start` / `keel install` prepares the runtime once:

- the thin `keel` fetches `SHA256SUMS.txt` and
  `keel-pg-<pg-version>-<os>-<arch>.txz` from the same release, verifies the
  SHA-256, streams the archive to a temporary file and extracts it to
  `$KEEL_HOME/runtime/<version>/pg` (marker `.pg-ready`);
- `keel-full` extracts its embedded copy with no network access;
- the embedded `web.tar.gz` (about 15.8 MB) is extracted under
  `$KEEL_HOME/runtime/<version>/web` in both cases.

Then the product initializes a loopback-only PostgreSQL cluster, serves the
Harness on `http://127.0.0.1:13750` in local-only mode, and opens the browser.
Data lives in `$KEEL_HOME` (`~/.keel` by default); `keel db status|stop|reset
--yes` manages the cluster. `keel install` also writes a `~/.local/bin/keel`
launcher (it only replaces a file it generated), so an installed `.app` can still
run `keel update` and `keel db`; it prints a PATH hint when that directory is not
on PATH. `keel uninstall` removes the app and keeps the data; `--purge` removes
it too.

### Mirrors and update settings

One mirror setting covers the first-run PostgreSQL download and `keel update`.
The in-app **Settings → About → Update** card (the local desktop product; guarded
by `update.read` / `update.manage`) writes the mirror and optional manifest to
`$KEEL_HOME/update.json` (mode 0600) and calls the `/v1/settings/update/*` API.

Mirror precedence, highest first:

1. `--mirror` on `keel update`
2. `$KEEL_HOME/update.json`
3. `KEEL_UPDATE_MIRROR`
4. `KEEL_DOWNLOAD_MIRROR`
5. `KEEL_GH_PROXY`

Each value is a gh-proxy prefix or a `{url}` template; `{url}` is URL-escaped:

```bash
./keel update --mirror https://ghproxy.example/
./keel start   # with KEEL_DOWNLOAD_MIRROR=https://ghproxy.example/
KEEL_DOWNLOAD_MIRROR='https://mirror.example/fetch?url={url}' ./keel start
```

Only GitHub hosts are rewritten; local/self-hosted URLs pass through unchanged.
The checksum file and the runtime archive both go through the mirror, so use a
mirror you control. Plain HTTP is accepted only for loopback (`localhost`,
`127.0.0.1`, `::1`); every other update or runtime URL must be HTTPS. The
checksum detects truncation, corruption or a mixed-up asset, not a compromised
mirror or release account. `keel-full` avoids the runtime download entirely.

On a native NSH host whose app declares an `updater` block, the About card
delegates to `nsh/updater` instead: that path verifies the signed manifest whose
origin is fixed by the app package (`nsh.json`), so there is no runtime mirror
field and the Keel mirror does not apply. Keel's desktop binary is a Go `.app`
with no such block, so it always uses the Keel update API.

### Lite build (SQLite, no PostgreSQL)

`keel-lite` is the SQLite build. Point it at a project whose `keel.toml` selects
SQLite:

```toml
version = 1

[storage]
backend = "sqlite"
profile = "single"
sqlite_control = "./data/control.db"
sqlite_tenants = "./data/tenants"
```

```bash
./keel-lite serve --project . --config ~/.keel/config.toml
```

The control database is one file; each tenant gets its own file under
`sqlite_tenants`, opened lazily. No PostgreSQL DSN, process, runtime download or
Docker is involved. `keel-lite install` is refused by design (the desktop app
needs a PostgreSQL source); `keel-lite start` is not the SQLite path either —
run `keel-lite serve` for one project or `keel-lite daemon` for the
multi-project mode below.

## Daemon and listener handoff

`keel daemon` hosts every `[[projects]]` entry in the global config
(`~/.keel/config.toml`, or `--config <path>`):

```toml
[daemon]
restart = "on-failure"   # never | on-failure | always
log_dir = "~/.keel/logs" # per-project logs; empty inherits stdio

[[projects]]
root = "/srv/keel/one"   # directory containing keel.toml
isolate = true           # supervised child process
```

With `isolate = true` on Linux and macOS, the daemon binds the project listener
once and passes the listening socket descriptor to each child over an
authenticated Unix socket (SCM_RIGHTS). A killed or idle-restarted child is
serving again on the same port in under a second without rebinding. Windows has
no portable descriptor passing, so it uses a documented **bounded rebind**: the
daemon closes its listener, the successor retries `net.Listen` on the same
address for a bounded window, and new connections are refused during that
window. In-process projects (`isolate` omitted or `false`) bind their own
listener and never use the handoff.

The same mode applies to the lite build: `keel-lite daemon` supervises
`keel-lite serve` children and uses the same listener handoff.

## Update

```bash
./keel update --check   # report whether a newer release exists
./keel update           # download → verify SHA-256 → replace this binary
```

The updater reads the public release page instead of the GitHub API (which is
limited to 60 unauthenticated requests per hour per IP), picks the asset that
matches the **running variant** (`keel`, `keel-full` or `keel-lite`), and
verifies it against that release's `SHA256SUMS.txt`. A thin binary stays thin, a
self-contained binary stays self-contained, and a SQLite binary stays SQLite.

The desktop product exposes the same path at **Settings → About → Update**: it
shows current/latest version, release notes, download progress and
`staged` / `installing` / `restart-required` / `error` states, and saves the
mirror and optional manifest to `$KEEL_HOME/update.json`. Mirror precedence and
the NSH adapter boundary are described under [Mirrors and update
settings](#mirrors-and-update-settings). `--mirror` and `--manifest` override
the persisted settings for one CLI run.

No code signing or notarization is involved: inside a generated `.app` it
re-signs ad hoc after the swap, and on Windows a helper replaces the running
`.exe` after the process exits and restarts it. `--force` reinstalls the same
version; `--manifest URL` points at a self-hosted release. On Windows the
installed binary is `%LOCALAPPDATA%\Keel\keel.exe`. Binaries older than 0.4.0
need one manual upgrade first.

## Docker variant

The image and compose file use PostgreSQL as a service instead of embedding it:

```bash
docker compose up -d --build
```

The native binaries and the Docker variant share the same server and web client.

## Verify what you downloaded

```bash
curl -LO https://github.com/jixoai/keel/releases/download/v0.9.2/SHA256SUMS.txt
curl -LO https://github.com/jixoai/keel/releases/download/v0.9.2/keel-0.9.2-linux-amd64.tar.gz
shasum -a 256 -c SHA256SUMS.txt --ignore-missing
```

The thin runtime asset is verified the same way: its SHA-256 is in the release's
`SHA256SUMS.txt`, and `keel start` refuses to extract a mismatched archive.

## Notes and honest limits

- **The downloaded binary is not code-signed.** macOS may quarantine it; run
  `xattr -dr com.apple.quarantine ./keel` once. The `.app` generated by
  `keel install` is ad-hoc signed on this machine and is not notarized.
- **Three variants, one CLI.** `keel` is thin and downloads the PostgreSQL
  runtime on first use; `keel-full` embeds it and works offline; `keel-lite`
  uses SQLite and never touches PostgreSQL. All three use a loopback-only
  cluster or SQLite file under `$KEEL_HOME`.
- **First run needs network for the thin default.** The ~67.9 MB runtime
  download is SHA-256 verified; a failed attempt starts over rather than
  resuming a partial archive. An existing `$KEEL_HOME/runtime/<version>/pg`
  tree is reused without downloading. Choose `keel-full` for offline or
  controlled internal networks.
- **Pre-1.0.** The Harness API is versioned (`apiVersion: v1`) but the product
  surface still moves; the plugin contract is the stable part.
- **Alpha zero compatibility.** Old environment names and old account schemas
  are gone; an old database refuses to start and prints the rebuild instruction.
- **Mirrors.** If GitHub is slow, set `KEEL_UPDATE_MIRROR`,
  `KEEL_DOWNLOAD_MIRROR` or `KEEL_GH_PROXY`, or save the mirror in **Settings →
  About → Update** (`$KEEL_HOME/update.json`). Precedence and the HTTPS/loopback
  rule are described above. The generic GitHub proxies
  `https://gh.fde2e.tweb.xin/` and `https://ghfast.top/https://github.com/…`
  follow the same path rules.
