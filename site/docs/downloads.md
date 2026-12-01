---
title: Download
---

# Download keel

From the next release keel ships **three variants per platform**, all with a
compressed web client and the README embedded:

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

**Current release: `v0.7.1`** (pre-1.0; expect breaking changes between minor
versions.) v0.7.1 predates this variant matrix: each v0.7.1 platform archive
contains the self-contained `keel` (the same role as `keel-full`) and
`keel-lite`; there is no separate `keel-full` or `keel-pg-*` asset for v0.7.1.
The matrix below starts with the next release.

A v0.7.1 binary has no variant stamp, so its `keel update` follows the old
`keel-<version>-<os>-<arch>` asset — the thin default in the next release.
Download and switch to `keel-full` explicitly if you want to stay
self-contained.

## Next release layout

| Asset | Variant / contents | PostgreSQL |
|---|---|---|
| `keel-<version>-<os>-<arch>` (`.tar.gz`; `.zip` on Windows) | `keel` — default thin build, web client and README embedded | downloaded on first `start`/`install`, SHA-256 verified |
| `keel-full-<version>-<os>-<arch>` (`.tar.gz`; `.zip` on Windows) | `keel-full` — self-contained build | embedded, fully offline |
| `keel-lite-<version>-<os>-<arch>` (`.tar.gz`; `.zip` on Windows) | `keel-lite` — SQLite core + board adapters, web client | none (never embedded, never downloaded) |
| `keel-pg-<pg-version>-<os>-<arch>.txz` | the PostgreSQL 18 runtime the thin build downloads | runtime asset |
| `keel-web-<version>.zip` | the packaged web client (optional, for `serve -web-dir`) | — |
| `SHA256SUMS.txt` | one SHA-256 line per artifact | — |

Measured on macOS arm64 (PostgreSQL 18.7.0), from the release packaging change:

| Artifact | Binary | Archive |
|---|---:|---:|
| `keel` (thin default) | 55 MB | 31.6 MB |
| `keel-full` (self-contained) | 123 MB | 100 MB |
| `keel-lite` (SQLite) | 59 MB | 33.5 MB |
| `keel-pg-18.7.0-darwin-arm64.txz` | — | 67.9 MB |

The thin first run is about **104 MB** in total (31.6 MB archive + 67.9 MB
runtime), close to the old self-contained download; users who already have the
runtime, or use `keel-full`, never download it. The embedded web payload is now
one `web.tar.gz` (about 17.8 MB) extracted at startup. macOS arm64 is measured;
the other platforms are cross-built, and Windows real-machine verification is
still pending — do not treat a green cross-build as Windows acceptance.

## Download v0.7.1

Historical v0.7.1 assets remain valid:

| Platform | Archive |
|---|---|
| macOS · Apple silicon | [keel-0.7.1-darwin-arm64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.7.1/keel-0.7.1-darwin-arm64.tar.gz) |
| macOS · Intel | [keel-0.7.1-darwin-amd64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.7.1/keel-0.7.1-darwin-amd64.tar.gz) |
| Linux · x86-64 | [keel-0.7.1-linux-amd64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.7.1/keel-0.7.1-linux-amd64.tar.gz) |
| Linux · arm64 | [keel-0.7.1-linux-arm64.tar.gz](https://github.com/jixoai/keel/releases/download/v0.7.1/keel-0.7.1-linux-arm64.tar.gz) |
| Windows · x86-64 | [keel-0.7.1-windows-amd64.zip](https://github.com/jixoai/keel/releases/download/v0.7.1/keel-0.7.1-windows-amd64.zip) |
| Web client | [keel-web-0.7.1.zip](https://github.com/jixoai/keel/releases/download/v0.7.1/keel-web-0.7.1.zip) |

All assets: [the v0.7.1 release](https://github.com/jixoai/keel/releases/tag/v0.7.1) ·
[`SHA256SUMS.txt`](https://github.com/jixoai/keel/releases/download/v0.7.1/SHA256SUMS.txt)

## Start

```bash
# Default thin build (next release): the first run downloads PostgreSQL.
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
- the embedded `web.tar.gz` is extracted under `$KEEL_HOME/runtime/<version>/web`
  in both cases.

Then the product initializes a loopback-only PostgreSQL cluster, serves the
Harness on `http://127.0.0.1:13750` in local-only mode, and opens the browser.
Data lives in `$KEEL_HOME` (`~/.keel` by default); `keel db status|stop|reset
--yes` manages the cluster. `keel install` also writes a `~/.local/bin/keel`
launcher (it only replaces a file it generated), so an installed `.app` can still
run `keel update` and `keel db`; it prints a PATH hint when that directory is not
on PATH. `keel uninstall` removes the app and keeps the data; `--purge` removes
it too.

### Mirrors for the first-run download

`KEEL_DOWNLOAD_MIRROR` (or its alias `KEEL_GH_PROXY`) rewrites GitHub download
URLs for both the runtime download and `keel update`. It accepts a prefix or a
`{url}` template:

```bash
KEEL_DOWNLOAD_MIRROR=https://ghproxy.example/ ./keel start
KEEL_DOWNLOAD_MIRROR='https://mirror.example/fetch?url={url}' ./keel start
```

Only GitHub hosts are rewritten; local/self-hosted URLs pass through unchanged.
The checksum file and the runtime archive are both fetched through the mirror,
so use HTTPS and a mirror you control. The checksum detects truncation,
corruption or a mixed-up asset, not a compromised mirror or release account.
`keel-full` avoids the runtime download entirely.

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
`KEEL_DOWNLOAD_MIRROR` / `KEEL_GH_PROXY` applies to update downloads too.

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
curl -LO https://github.com/jixoai/keel/releases/download/v0.7.1/SHA256SUMS.txt
curl -LO https://github.com/jixoai/keel/releases/download/v0.7.1/keel-0.7.1-linux-amd64.tar.gz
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
- **First run needs network for the thin default.** The runtime download is
  SHA-256 verified; a failed attempt starts over rather than resuming a partial
  archive. An existing `$KEEL_HOME/runtime/<version>/pg` tree is reused without
  downloading. Choose `keel-full` for offline or controlled internal networks.
- **Pre-1.0.** The Harness API is versioned (`apiVersion: v1`) but the product
  surface still moves; the plugin contract is the stable part.
- **Alpha zero compatibility.** Old environment names and old account schemas
  are gone; an old database refuses to start and prints the rebuild instruction.
- **Mirrors.** If GitHub is slow, set `KEEL_DOWNLOAD_MIRROR` or `KEEL_GH_PROXY`
  (prefix or `{url}` template); the generic GitHub proxies
  `https://gh.fde2e.tweb.xin/` and `https://ghfast.top/https://github.com/…`
  follow the same path rules.
