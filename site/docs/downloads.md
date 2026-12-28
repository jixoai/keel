---
title: Download
---

# Download keel

The release line ships **one `keel` archive per platform**. The binary embeds the
compressed web client, the platform native client where supported, the README
and the **SQLite storage engine**; `keel start` needs no database process, no
DSN and no Docker. PostgreSQL is optional and external: a deployment that needs
it declares a `[[storage.mounts]] engine = "postgres"` mount.

There is no `keel-full`, `keel-lite` or `keel-pg-*` asset, and no PostgreSQL
runtime is embedded or downloaded. The retired variants are not updated in
place; reinstall from the `keel` archive and remove the old binary.

The current release is on [GitHub Releases](https://github.com/jixoai/keel/releases/latest)
(pre-1.0; expect breaking changes between minor versions).

## One-line install

```bash
# macOS / Linux
curl -fsSL https://keel.jixoai.com/install.sh | sh

# Windows PowerShell 5.1 and 7 (served as text/plain by raw.githubusercontent.com)
irm https://raw.githubusercontent.com/jixoai/keel/main/site/docs/public/install.ps1 | iex
```

The scripts are **versionless** and resolve the latest GitHub release at run
time without the GitHub API. They detect the OS and architecture, download the
matching `keel` archive and the same release's `SHA256SUMS.txt` through the
same optional mirror, verify the SHA-256 before extracting, check that the
binary reports the resolved version, and only then touch the install location:

| Platform | Install location | Behaviour |
|---|---|---|
| macOS | `~/Applications/Keel.app` + `~/.local/bin/keel` shim | runs the verified binary with `keel install --no-open --force` (ad-hoc signed, not notarized) |
| Linux | `~/.local/bin/keel` | atomic replace; refuses to overwrite a symlink or non-regular file |
| Windows | `%LOCALAPPDATA%\Keel\keel.exe` | runs `keel.exe install --no-open --force` for the current-user `keel` scheme and Start Menu shortcut |

No `sudo`, no system directories, no interactive prompt. Re-running an
installer is idempotent; a checksum, discovery, download, archive or version
failure leaves an existing install untouched. `KEEL_INSTALL_DRY_RUN=1` runs
every check and prints the planned install without modifying anything.

The shell script lives at the explicit root path `/install.sh`. The canonical
PowerShell download URL is `https://keel.jixoai.com/install.ps1`; GitHub Pages
is a static host and cannot dispatch `/` or `/ps1` by `User-Agent` (the
vite.plus pattern), so use those explicit paths rather than a bare domain.
GitHub Pages serves `.ps1` as `application/octet-stream`. PowerShell 7 decodes
either URL. On Windows PowerShell 5.1, `irm` returned a string for that content
type on the GitHub-hosted windows-latest runner (recorded by the CI test), and
some 5.1 builds have been reported to return `byte[]` there (piping that to
`iex` fails); the documented 5.1 one-liner therefore reads the same file from
`raw.githubusercontent.com`, which serves `text/plain; charset=utf-8`
unambiguously on 5.1. To use the site URL on Windows PowerShell 5.1, decode
explicitly:

```powershell
$s = irm https://keel.jixoai.com/install.ps1
if ($s -is [byte[]]) { $s = [System.Text.Encoding]::UTF8.GetString($s) }
$s | iex
```

On Windows PowerShell 5.1 patched with the December 2025 security update
(KB5074596 / CVE-2025-54100), `Invoke-WebRequest` (also aliased to `curl` in
5.1) shows a "Script Execution Risk" confirmation prompt unless
`-UseBasicParsing` is passed. That prompt is specific to `Invoke-WebRequest`;
the documented one-liner uses `irm` (`Invoke-RestMethod`). If you prefer
`iwr`, pass the switch and the text/plain source:
`iex (iwr -UseBasicParsing https://raw.githubusercontent.com/jixoai/keel/main/site/docs/public/install.ps1).Content`.

Windows `amd64` is the only published Windows asset; a Windows `arm64`/`x86`
host is refused with a clear message.

Mirrors follow the `keel update` rules: set `KEEL_DOWNLOAD_MIRROR` (alias
`KEEL_GH_PROXY`; `KEEL_UPDATE_MIRROR` and `KEEL_INSTALL_MIRROR` are accepted
too, precedence `KEEL_INSTALL_MIRROR` → `KEEL_UPDATE_MIRROR` →
`KEEL_DOWNLOAD_MIRROR` → `KEEL_GH_PROXY`) to a prefix or `{url}` template that
rewrites GitHub hosts, or point `KEEL_INSTALL_BASE` at a self-hosted repository
base using the `.../releases/latest` and `.../releases/download/<tag>/<asset>`
layout. `KEEL_INSTALL_MANIFEST` (or `KEEL_UPDATE_MANIFEST`) selects an explicit
release page or `latest.json` manifest. HTTPS is required except for loopback
(`localhost`, `127.0.0.1`, `::1`).

Uninstall: macOS `keel uninstall` removes the app and keeps data (`--purge`
deletes it); Linux removes `~/.local/bin/keel` (data stays in `$KEEL_HOME`,
default `~/.keel`); Windows `keel.exe uninstall` from `%LOCALAPPDATA%\Keel`.

## Layout

| Asset | Contents | PostgreSQL |
|---|---|---|
| `keel-<version>-<os>-<arch>` (`.tar.gz`; `.zip` on Windows) | `keel` + `README.md`; web client and native client where supported are embedded | none |
| `keel-web-<version>.zip` | the packaged web client (optional, for `serve --web-dir`) | — |
| `SHA256SUMS.txt` | one SHA-256 line per artifact | — |

The build is tag-free: SQLite, the board SQLite adapter and the SQLite
kernel/placement graph are compiled into every binary. The release workflow
enforces a 64 MiB ceiling on the
`keel-*` archives. The single archive is larger than the old thin asset because
it links SQLite; the retired `keel-lite` archive (51.4 MB on macOS arm64) is the
closest historical reference.

macOS archives also embed the **NSH native client** (18.7 MB arm64 / 20.5 MB
x86_64): `keel install` writes `~/Applications/Keel.app`, and a double-click
opens the native AppKit window, not a browser. Linux uses the web client;
Windows embeds its native client when the build produced one. macOS arm64 is
measured; the other platforms are cross-built, and Windows real-machine
verification is still pending — do not treat a green cross-build as Windows
acceptance.

## Download

Pick the archive for your platform from the
[latest release](https://github.com/jixoai/keel/releases/latest):

| Platform | Asset |
|---|---|
| macOS · Apple silicon | `keel-<version>-darwin-arm64.tar.gz` |
| macOS · Intel | `keel-<version>-darwin-amd64.tar.gz` |
| Linux · x86-64 | `keel-<version>-linux-amd64.tar.gz` |
| Linux · arm64 | `keel-<version>-linux-arm64.tar.gz` |
| Windows · x86-64 | `keel-<version>-windows-amd64.zip` |

Also in the same release: `keel-web-<version>.zip` and
[`SHA256SUMS.txt`](https://github.com/jixoai/keel/releases/latest).

## Start

```bash
chmod +x keel
./keel install        # macOS: generate ~/Applications/Keel.app (ad-hoc signed, no notarization)
./keel start          # any platform: run in place (Windows registers on first run)
```

`keel start` creates the local SQLite mount at `$KEEL_HOME/data/keel.db` (control
DB plus per-tenant files), serves the Harness on `http://127.0.0.1:13750` in
local-only mode, and opens the browser or the native window. It does not fetch
a PostgreSQL runtime. `keel install` also writes a `~/.local/bin/keel` launcher
(it only replaces a file it generated), so an installed `.app` can still run
`keel update`; it prints a PATH hint when that directory is not on PATH.
`keel uninstall` removes the app and keeps the data; `--purge` removes it too.
`keel db` and `keel start --dsn` were removed.

### Storage mounts

The default local mount needs no configuration. A project or deployment that
wants an explicit mount, or an external PostgreSQL database, writes:

```toml
version = 1

[storage]
core_mount = "local"

[[storage.mounts]]
name = "local"
engine = "sqlite"
path = "/var/lib/keel/keel.db"

[[storage.mounts]]
name = "team-pg"
engine = "postgres"
dsn_env = "KEEL_TEAM_DSN"      # external PostgreSQL 18; only the variable name
schema = "keel"
profile = "cluster"
```

`keel storage bind board <mount>` / `keel storage bind superagent <mount>`
change which mount a module namespace opens on the next restart; the binding is
stored in the core database's `storage_bindings` table and never moves data.
`keel storage engines|mounts|status|test|bind|bindings|reset-core` and the
`/v1/storage/*` API are implemented in the single `keel` binary. Full rules,
namespaces, identity checks and the migration matrix are in
[docs/STORAGE-MOUNTS.md](https://github.com/jixoai/keel/blob/main/docs/STORAGE-MOUNTS.md).

### Mirrors and update settings

The mirror setting covers `keel update`. The in-app **Settings → About → Update**
card (the local desktop product; guarded by `update.read` / `update.manage`)
writes the mirror and optional manifest to `$KEEL_HOME/update.json` (mode 0600)
and calls the `/v1/settings/update/*` API.

Mirror precedence, highest first:

1. `--mirror` on `keel update`
2. `$KEEL_HOME/update.json`
3. `KEEL_UPDATE_MIRROR`
4. `KEEL_DOWNLOAD_MIRROR`
5. `KEEL_GH_PROXY`

Each value is a gh-proxy prefix or a `{url}` template; `{url}` is URL-escaped:

```bash
./keel update --mirror https://ghproxy.example/
KEEL_DOWNLOAD_MIRROR=https://ghproxy.example/ ./keel update
KEEL_DOWNLOAD_MIRROR='https://mirror.example/fetch?url={url}' ./keel update
```

Only GitHub hosts are rewritten; local/self-hosted URLs pass through unchanged.
The checksum file and the archive both go through the mirror, so use a mirror
you control. Plain HTTP is accepted only for loopback (`localhost`,
`127.0.0.1`, `::1`); every other update URL must be HTTPS. The checksum detects
truncation, corruption or a mixed-up asset, not a compromised mirror or release
account.

#### How a mirror answers "which release is latest?"

A check tries three sources in order:

1. **A JSON manifest** at the release page's `.json` sibling, i.e.
   `https://github.com/jixoai/keel/releases/latest.json` → through a prefix
   mirror `https://mirror.example/https://github.com/jixoai/keel/releases/latest.json`.
   When it answers an object carrying `tag`, that manifest is the canonical
   fact: the page is not fetched and neither is `SHA256SUMS.txt` when the
   manifest declares the digest.
2. **The release page's redirect** to `/releases/tag/<tag>`, which GitHub serves.
3. **The release page inline**, for proxies that answer `200` instead of a
   redirect. Only the page's canonical link or `og:url` is read, and only when
   it names `/jixoai/keel/releases/tag/<tag>` under the tag form `vX.Y.Z`;
   no URL from the page is fetched.

A mirror can therefore make `keel update` work by serving the manifest:

```json
{
  "tag": "v0.21.0",
  "notes": "release notes (optional)",
  "assets": [
    {
      "name": "keel-0.21.0-darwin-arm64.tar.gz",
      "url": "https://github.com/jixoai/keel/releases/download/v0.21.0/keel-0.21.0-darwin-arm64.tar.gz",
      "size": 55000000,
      "sha256": "0123…cdef"
    },
    { "name": "SHA256SUMS.txt", "url": "https://github.com/jixoai/keel/releases/download/v0.21.0/SHA256SUMS.txt" }
  ]
}
```

`tag` is required and must be `v`-prefixed-or-bare `X.Y.Z` without a prerelease
suffix; `assets` is required with at least one entry; `name` must be a plain
file name. An asset `url` may be absolute or relative to the manifest, and must
point at a GitHub host or the manifest's own host — a manifest cannot send the
download anywhere else. A top-level `"sha256": {"<asset name>": "<digest>"}` map
may replace the per-asset digest. Unknown fields, a stray digest name, a bad
digest or an empty tag fail the check with an error naming the manifest; the
updater does not guess from HTML instead. A manifest with neither a digest nor
a `SHA256SUMS.txt` asset is reported as not installable rather than downloaded
unverified.

The inline page (source 3) is transitional and is kept for proxies that inline
the page today. It cannot redirect a download: the asset URL still comes from
the configured manifest and is validated before the request.


On a native NSH host whose app declares an `updater` block, the About card
delegates to `nsh/updater` instead: that path verifies the signed manifest whose
origin is fixed by the app package (`nsh.json`), so there is no runtime mirror
field and the Keel mirror does not apply. Keel's desktop binary is a Go `.app`
with no such block, so it always uses the Keel update API.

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

## Update

```bash
./keel update --check   # report whether a newer release exists
./keel update           # download → verify SHA-256 → replace this binary
```

The updater reads the public release page instead of the GitHub API (which is
limited to 60 unauthenticated requests per hour per IP), selects the single
`keel` asset, and verifies it against that release's `SHA256SUMS.txt`. An old
`keel-full` or `keel-lite` installation is refused with an explicit reinstall
instruction; it is never silently converted to another variant.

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

The image and compose file run `cmd/runtime`, which is a self-contained SQLite
runtime (the kernel binds only github.com/liustack/sqlite) and does not use the
mount model; no PostgreSQL service is required. The image keeps its state in a
`/data` volume (`KEEL_DSN=sqlite:/data/runtime.db`):

```bash
docker compose up -d --build
```

The native binaries and the Docker variant share the server and web client; the
Docker variant is not the `keel serve` product shell.

## Verify what you downloaded

```bash
VER=<version>
curl -LO "https://github.com/jixoai/keel/releases/download/v$VER/SHA256SUMS.txt"
curl -LO "https://github.com/jixoai/keel/releases/download/v$VER/keel-$VER-linux-amd64.tar.gz"
shasum -a 256 -c SHA256SUMS.txt --ignore-missing
```

The archive is the only database-bearing artifact; there is no separate runtime
asset to verify.

## Notes and honest limits

- **The downloaded binary is not code-signed.** macOS may quarantine it; run
  `xattr -dr com.apple.quarantine ./keel` once. The `.app` generated by
  `keel install` is ad-hoc signed on this machine and is not notarized.
- **One binary, one storage default.** `keel` embeds SQLite and starts on a
  local mount. PostgreSQL is an optional external mount; the old
  `keel-full`/`keel-lite` split and the first-run runtime download are gone.
- **Upgrading from a retired variant.** Reinstall from the `keel` archive;
  `keel update` refuses to transform an old full/lite install. An old
  `$KEEL_HOME/dev-pg` or `runtime/*/pg` tree is unused and may be removed.
- **Pre-1.0.** The Harness API is versioned (`apiVersion: v1`) but the product
  surface still moves; the plugin contract is the stable part.
- **Alpha zero compatibility.** Old environment names, old storage keys and old
  account schemas are gone; an old database refuses to start and prints the
  rebuild instruction.
- **Mirrors.** If GitHub is slow, set `KEEL_UPDATE_MIRROR`,
  `KEEL_DOWNLOAD_MIRROR` or `KEEL_GH_PROXY`, or save the mirror in **Settings →
  About → Update** (`$KEEL_HOME/update.json`). Precedence and the HTTPS/loopback
  rule are described above. The generic GitHub proxies
  `https://gh.fde2e.tweb.xin/` and `https://ghfast.top/https://github.com/…`
  follow the same path rules. `keel update` works through
  `https://gh.fde2e.tweb.xin/` even though it answers `/releases/latest` with a
  200 inline page instead of a redirect: the discovery fallback reads the tag
  from that page's canonical link. The manifest source described above is the
  preferred answer for a mirror you control. `ghfast.top` remains unverified
  for `keel update`.
