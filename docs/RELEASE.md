# Release artifacts and size guardrails

The release workflow (`.github/workflows/release.yml`) publishes one `keel`
archive per platform, one web-client zip, and one checksum file. A tag is the
only trigger; nothing is built from a laptop.

## Alpha channel (issue #763)

Alongside the stable `vX.Y.Z` lane there is a fast **alpha channel** for
previews. An alpha tag is `v<base>-alpha.<N>` (for example
`v0.41.0-alpha.1`) where `<base>` is `cmd/keel/main.go`'s `version` constant on
main and `N` is a positive serial. The tag points straight at a main commit:
no release-prep PR, no version bump, no hand-written
`docs/releases/<tag>.md`.

One command from a clean checkout:

```bash
./scripts/release-alpha.sh          # next serial, tags origin/main and pushes
./scripts/release-alpha.sh --dry-run
./scripts/release-alpha.sh 3        # explicit serial (must be > existing max)
```

Manual form (same effect):

```bash
git fetch origin main
base=$(git show origin/main:cmd/keel/main.go | sed -n 's/^var version = "\(.*\)"$/\1/p')
git tag -a "v${base}-alpha.1" origin/main -m "keel ${base} alpha 1"
git push origin "refs/tags/v${base}-alpha.1"

# or dispatch an existing tag:
gh workflow run release.yml -f tag=v${base}-alpha.1
```

What the alpha mode does differently (`scripts/release-plan.sh` classifies the
tag before any build):

- **Targets**: only `darwin/arm64` and `windows/amd64` (native macOS packages
  arm64 only, skipping the x86_64 client; go-build runs two legs instead of
  five). `native-windows` and `web-client` still run; the web payload must stay
  embedded in both binaries.
- **Assets**: `keel-<version>-darwin-arm64.tar.gz`,
  `keel-<version>-windows-amd64.zip`, `SHA256SUMS.txt` — no standalone
  `keel-web-<version>.zip`.
- **Version gate**: the tag commit must be main's HEAD or an ancestor of main,
  the source version constant must equal the base `X.Y.Z` (alpha never bumps
  it), and the build is stamped with the full `X.Y.Z-alpha.N` version
  (`main.version`, archive names, `keel version`, Info.plist, runtime dir and
  the updater's `CurrentVersion` all carry the full version; only the native
  client manifest stays at the base because `web/nsh.json` is not bumped). A
  wrong base, a wrong stamp or an off-main tag fails in seconds.
- **Publish**: GitHub Release marked `--prerelease`, title
  `keel <version> (alpha)`, notes generated from the real commit list by
  `scripts/release-alpha-notes.sh`. The baseline is the newest published
  release tag that points at a **different commit**: candidates are probed
  newest-first and skipped when `compare/<candidate>...<tag>` reports
  `ahead_by` 0 — a stable tag of the same commit (`v0.41.0` right before
  `v0.41.0-alpha.1`) is `identical`, a newer tag is `behind`, and this tag
  itself is never a candidate (issue #771). When no candidate has commits the
  script fails closed and prints no body, so the release job fails instead of
  shipping a placeholder. Because it is a
  prerelease it never becomes `releases/latest`: the one-line installers and
  the stable `keel update` channel ignore it. `keel update --channel alpha`
  compares the full version, so installing `alpha.1` reports up-to-date until
  `alpha.2` exists; switching back to the stable channel offers the stable
  release of the same base.

Stable `vX.Y.Z` releases are unchanged: five targets, the
`docs/releases/vX.Y.Z.md` notes file required (hard failure when absent), and
the title `keel <version>`. An alpha tag can never enter the stable path, and
a `vX.Y.Z` tag never uses alpha assets.

**Expected duration.** The v0.40.0 stable run (52933925878) took 43.9 minutes
wall; the critical path was `native-macos` 33.7m (arm64 18.0m + x86_64 14.0m
serial) and `native-windows` 28.1m, with `web-client` 7.8m and `release` 1.9m.
Alpha drops the x86_64 client (14.0m) and three go-build legs (matrix 2.5m →
~2.9m), so the expected wall is about **33m** (arm64 native ~18m dominates;
Windows ~28m and web ~8m run in parallel). A cold-cache build can be longer;
the more important saving is process (no prep PR, squash, notes review or
version bump).

## One artifact per platform

| Asset | Build | Embedded |
|---|---|---|
| `keel-<version>-<os>-<arch>` (`.tar.gz`; `.zip` on Windows) | `go build ./cmd/keel` (tag-free) | web.tar.gz, native client where supported, icon, README, liustack/SQLite engine, board SQLite adapter |
| `keel-web-<version>.zip` | web client | the packaged NSH web build |
| `SHA256SUMS.txt` | — | checksums for every asset |

There is no `keel-full`, `keel-lite`, or `keel-pg-*` asset, and no embedded or
downloaded PostgreSQL runtime (PostgreSQL was removed in issue #749). There are no storage build tags: SQLite and the
board SQLite adapter are compiled into every build unconditionally, so
`go build ./cmd/keel` is the release build. A plain `go build ./cmd/keel` is
also the source build; it embeds no web/native assets but opens a SQLite mount
without any tag.

## Raw-only embedded web payload

Owner decision (jixoai/keel#59): the single `keel` binary embeds the web client
**raw-only**. NSH still produces `.gz` and `.br` sidecars for static hosting; the
release workflow filters them out of the embedded archive:

- embedded `web.tar.gz`: raw files and `index.html` only, with no `.gz`/`.br`
  member; still one gzip tar, the same extraction path and the same
  `$KEEL_HOME/runtime/<version>` layout;
- `keel-web-<version>.zip`: unchanged, raw + `.gz` + `.br` for CDN/browser
  hosting;
- runtime: when no sidecar exists, the static handler serves the raw asset with
  its original MIME type and no `Content-Encoding`. Sidecar-first remains for
  external builds that still contain sidecars.

Raw-only is an Owner-accepted trade-off, not a claim that the payload is
smaller on the wire. A remote/tunnel first load grows because the browser no
longer receives precompressed sidecars: the main wasm is 9,704,022 B raw vs
2,733,975 B brotli, and the app JS is 1,851,391 B raw vs 328,031 B brotli. In
exchange every binary and download drops ~10.2 MiB, and the server can add
compression later. Local loopback serving is unchanged.

`web-client`, every `go-build` leg and the aggregate `release` job run
`scripts/assert-web-payload.sh` on the archive that will be embedded (the
`release` job also covers `reuse_run_id`, which skips `web-client`). All of them
check the structural contract: no `.gz`/`.br` entry and `index.html` present.
Only `web-client` has the packaged source tree, so only it also compares the raw
file count with the archive; the other sites validate the downloaded/reused
archive structurally.

Measured at `751176ef` with the `9e4796fb` preview-artifact web/client payload
(not a tag) and the release flags below:

| Variant | `web.tar.gz` | `keel.exe` | `keel-0.11.0-windows-amd64.zip` |
|---|---:|---:|---:|
| raw + gz + br embedded | 17,089,846 B (16.30 MiB) | 87,729,152 B (83.67 MiB) | 56,742,559 B (54.11 MiB) |
| raw-only embedded | 6,423,231 B (6.13 MiB) | 77,062,144 B (73.49 MiB) | 46,074,293 B (43.94 MiB) |
| saving | 10,666,615 B (10.17 MiB) | 10,667,008 B (10.17 MiB) | 10,668,266 B (10.17 MiB) |

The standalone `keel-web-0.11.0.zip` built from the same web tree is
17,090,916 B and still carries all three encodings. The raw-only payload hash
is `a47cb6df…baca0`; the original three-copy payload is `b0132dc9…31fb6`. On
the preview-artifact head `9e4796fb` (not a tag) the same change measured
83.64→73.46 MiB for `keel.exe` and 54.11→43.93 MiB for the zip.

Explicitly out of scope for this change: P1 native-client `tar.xz`, P2
on-demand client download, installers, multi-module packaging, and any web/NSH
build, `client.zip` or runtime extraction-format change.

## No runtime download

`keel start` creates `$KEEL_HOME/data/keel.db`; it never fetches a database
runtime. The single `keel` archive is the whole product download. An existing
`$KEEL_HOME/dev-pg` or `runtime/*/pg` tree is ignored and may be removed.
PostgreSQL was removed in issue #749: `engine = "postgres"` and `dsn_env` are
rejected at config load; SQLite is the only engine.

## One-line installers on the site

The site publishes versionless installers at explicit root paths
(`https://keel.jixoai.com/install.sh` for macOS/Linux and
`https://keel.jixoai.com/install.ps1` for Windows PowerShell) from
`site/docs/public/`. GitHub Pages serves `.ps1` as `application/octet-stream`;
Windows PowerShell 5.1 `irm` behavior for that content type is pinned by the
windows-latest CI test (the runner observed a string; some 5.1 builds return
`byte[]`, for which `| iex` fails), so the documented 5.1 one-liner reads the
same file from
`https://raw.githubusercontent.com/jixoai/keel/main/site/docs/public/install.ps1` (`text/plain; charset=utf-8`); PowerShell 7 accepts either URL.
They resolve the latest release without the GitHub API,
honor the same mirror settings (`KEEL_INSTALL_MIRROR` / `KEEL_UPDATE_MIRROR` /
`KEEL_DOWNLOAD_MIRROR` / `KEEL_GH_PROXY` prefix or `{url}` template, plus
`KEEL_INSTALL_BASE` and `KEEL_INSTALL_MANIFEST`), verify `SHA256SUMS.txt` before extraction, and write
only user-level locations (`~/Applications/Keel.app` + `~/.local/bin/keel` on
macOS, `~/.local/bin/keel` on Linux, `%LOCALAPPDATA%\Keel\keel.exe` on
Windows). GitHub Pages cannot dispatch `/` or `/ps1` by `User-Agent`, so the
explicit paths are the contract. Tests: `node --test site/scripts/`.

## Mirrors and the in-app updater

The mirror setting covers `keel update`. Mirror precedence, highest first:

1. `--mirror` on `keel update`
2. `$KEEL_HOME/update.json` (written by **Settings → About → Update**, mode 0600)
3. `KEEL_UPDATE_MIRROR`
4. `KEEL_DOWNLOAD_MIRROR`
5. `KEEL_GH_PROXY`

A value is a gh-proxy prefix or a `{url}` template; the template target is
URL-escaped:

```bash
# prefix form, e.g. a gh-proxy
KEEL_DOWNLOAD_MIRROR=https://ghproxy.example/ ./keel update

# template form
KEEL_DOWNLOAD_MIRROR='https://mirror.example/fetch?url={url}' ./keel update

# per-run CLI override
./keel update --mirror https://ghproxy.example/
```

Discovery (which release is latest) goes through the same mirror rewrite and
tries three sources in order: a JSON manifest at the release page's `.json`
sibling (`.../releases/latest.json`), the page's redirect to
`/releases/tag/<tag>`, and the page body when a proxy inlines it (200). A mirror
that serves the manifest is answered from it — the canonical fact:

```json
{"tag": "v0.21.0",
 "assets": [{"name": "keel-0.21.0-darwin-arm64.tar.gz", "url": "...", "size": 55000000, "sha256": "…"}],
 "sha256": {"keel-0.21.0-darwin-arm64.tar.gz": "…"}}
```

`tag` must be `v?X.Y.Z`; asset names must be plain file names; a digest is 64
hex characters. An asset URL must point at a GitHub host or the manifest's own
host. Unknown fields are refused and a malformed manifest fails the check naming
the manifest (it does not fall back to HTML). The inline page yields only a tag,
and only under strict `jixoai/keel` / `vX.Y.Z` repository and domain checks;
asset URLs still come from the configured manifest.

The 302 path and the GitHub API `tag_name` document are unchanged.

Only GitHub hosts are rewritten; local/self-hosted URLs pass through unchanged.
Plain HTTP is accepted only for loopback (`localhost`, `127.0.0.1`, `::1`);
every other update URL must be HTTPS. The checksum and the archive
are both fetched through the configured mirror, so a mirror is trusted
transport — use a mirror you control. The checksum detects truncation,
corruption and a mixed-up asset, not a compromised mirror or release account. A
signed manifest is future work.

The desktop product exposes the same updater at **Settings → About → Update**
(`/v1/settings/update/*`, behind `update.read` / `update.manage`): current and
latest version, release notes, download progress and the
staged/installing/restart-required/error states. The mirror, an optional
manifest and the **update channel** persist in `$KEEL_HOME/update.json`;
`--manifest` and `KEEL_UPDATE_MANIFEST` override the default release page for
one run.

### Update channels (`stable` / `alpha`)

`keel update --channel alpha`, `KEEL_UPDATE_CHANNEL=alpha`, or the persisted
`update.json` `channel` (precedence: flag > persisted > env > stable; default
stable; an unknown value fails the check, including an invalid persisted
`channel`). The stable channel keeps reading `/releases/latest` and reports a
prerelease document as not-an-update (never installs it). The alpha channel
reads the repository's Atom release feed
(`https://github.com/jixoai/keel/releases.atom`) — no token, no API 60/h
limit; GitHub lists only the latest 10 releases, so if ten newer releases push
an alpha out of the feed the check reports that rather than "up to date" — and
selects the highest `vX.Y.Z-alpha.N` in the configured repository (links on
another host or repository are refused). Asset and checksum URLs are still
built from the configured release prefix, so mirrors apply once and feed URLs
are never downloaded. Only `darwin/arm64` and `windows/amd64` are installable
on the alpha lane; other platforms see the tag with `canInstall=false`.
`keel update --check [--json]` reports the channel and whether the candidate is
a prerelease. The one-line installers stay on stable (`releases/latest` never
returns a prerelease); there is no installer alpha flag.

On a native NSH host whose app declares an `updater` block, the About card
delegates to `nsh/updater`: that path verifies the signed manifest whose origin
is fixed by the app package (`nsh.json`), so there is no runtime mirror field
and the Keel mirror does not apply. Keel's desktop binary is a Go `.app` with no
such block, so it always uses the Keel update API.

## Upgrading by running a newer download

A newer `keel.exe`/`keel` started while the same `KEEL_HOME` still serves its
address is an in-place upgrade, not a second install. It is the same sequence
as the in-app update: detect → confirm → close → install → restart.

- **Detect.** `keel start` (and a bare `keel`) probes the running process's own
  `GET /v1/health` before touching `$KEEL_HOME/runtime/<version>`. The health
  body reports `pid` and, on a desktop, `homeId` (the absolute `KEEL_HOME`) and
  `version`; no other running-instance fact source exists.
- **Reuse.** If the runtime for this binary is already installed (the `.ready`
  and `.client-ready` markers match this binary's payload, or the build is a
  source checkout), the start reports the running instance, opens it, and
  installs nothing.
- **Confirmation.** An interactive terminal gets a y/N question (default No)
  naming the running version, pid and address. `--yes` answers it ahead of
  time. A double-click or a run without a terminal and without `--yes`
  **refuses** and prints the manual sequence (close Keel from the tray, run
  again, or add `--yes`); it never replaces a live runtime silently. A window
  without a terminal raises the same question as a native dialog.
- **Stop and wait.** The confirmation stops the instance through
  `POST /v1/runtime/stop` (a shutdown drain that keeps SSE flushed and answers
  new writes 503) and waits, bounded at 30s, until the health probe stops
  answering, the pid is dead and the port refuses connections. A peer released
  before the stop route or `homeId` existed (every 0.11.0 and earlier) is
  stopped by the pid `/v1/health` reports, but only over loopback and only when
  that pid is proven to be the process listening on the address (the peer's
  `homeId`, or the platform listener table). If that cannot be proven, the
  upgrade refuses and asks for the tray exit rather than ending an unattributed
  process.
- **Install.** Only then does `ensureRuntime` move the old tree aside. It moves
  to `<dir>.previous` (the previous generation, kept for rollback) and the
  rename is retried while a just-exiting client still holds it. A final failure
  prints `keel start: failed-retryable: ...` naming the directory, the rename
  target and `pid <n> (<image>)`; the old tree is untouched, so rerun
  `keel start` (or `keel start --yes`) after the holder exits. A failed install
  rename restores the old tree instead of leaving it aside.
- **Restart.** The installed build continues into its own start; `/v1/health`
  then reports the new `version`.

`keel stop [--addr <addr>]` is the explicit form of the stop half (drain, wait
for the release, no install). Closing the desktop window (tray 退出 Keel) ends
its server too, so a headless process no longer keeps the runtime directory
locked between downloads.

Rollback: after an upgrade the previous tree is at
`$KEEL_HOME/runtime/<version>.previous`. To go back, close Keel, move the new
`<version>` tree aside and rename `.previous` in its place, then start that
release's binary; the next upgrade replaces `.previous` (one generation only).

Windows real-machine status: the modeled sequence (fake sharing violation,
refusal non-destructiveness, reuse, foreign-home refusal) is covered by tests on
every OS. The real `Keel.exe` file lock on a running app has **not** been
verified on a Windows machine for this change; see the change's task 8.

## Native macOS client

The macOS artifacts embed the NSH-compiled AppKit client. Issue #212 split the
native work into two jobs that no longer serialize on one machine. `reuse_run_id`
still works: the Windows artifact is optional on reuse (a reused run may predate
the split, and the aggregate warns and falls back to the web client then).

- `native-macos` builds arm64 + x86_64 only. It runs on the repository variable
  `MACOS_POOL` (JSON array, documented default `["self-hosted","macOS"]`) and
  falls back to the GitHub-hosted `macos-15` when the variable is unset, so an
  unconfigured pool can never leave the job queued.
- `native-windows` builds the Windows client with cargo-xwin on `WIN_POOL`
  (`["self-hosted","Windows","X64"]` by default, `windows-latest` when unset).
  It used to be two steps inside `native-macos` (16.2m + 18.4m in v0.17.0 run
  48964530790) and is now a separate queue slot. The job itself is
  `go run ./scripts/native-client-package package` and one `verify` call: a Go
  program, one argv per tool, no POSIX shell, no `zip`/`unzip`/`grep` and no
  Git for Windows `bash.exe`. A pool whose `bash` resolves to the WSL stub, or
  one that has no bash at all, packages identically (issue #245).
  The driver pins the Rust toolchain without a shell shim: it resolves the
  toolchain's own `cargo`/`rustc` with `rustup which` and puts them ahead of
  `PATH` (so a standalone cargo fork is never the `cargo` NSH runs), then proves
  it by comparing `cargo --version`/`rustc --version` under the child
  environment with `rustup run <pin>` — a mismatch fails the release before
  packaging.

The wasm web bundle builds in a parallel `web-client` job (Ubuntu). The `release`
job only aggregates: five `go-build` matrix legs build one product target each
(linux amd64/arm64, darwin amd64/arm64, windows amd64) and hand the archive plus
its SHA-256 sidecar to the aggregate, which re-verifies every hash before
publishing. Nothing is built twice and a failed leg fails the release.

Runners are selected by repository variables, not fixed labels: every
`runs-on` is `${{ fromJSON(vars.X || '["hosted-fallback"]') }}`. When a
variable is unset, the expression resolves to the hosted runner, so a missing
or wrong pool fails open instead of queuing forever (a self-hosted job's
`timeout-minutes` does not start until a runner picks it up; the platform only
cancels a self-hosted job after 24 hours in queue). Setting `WIN_POOL` /
`MACOS_POOL` to a label set is the Owner's switch; pointer labels must match the
registered runners exactly (`runs-on` requires every label).

```
NSH_NATIVE_ARCH=arm64 CARGO_PROFILE_RELEASE_STRIP=none \
  ./scripts/package-native.sh <out>
```

The script routes `cargo`/`rustc` through rustup (a developer machine may have
a custom cargo fork first on PATH), installs both macOS targets, and tars the
ad-hoc-signed `Keel.app` as `cmd/keel/assets/client.tar.gz`.
`strip=debuginfo` breaks the NSH runner's proc-macro dylibs, so
`CARGO_PROFILE_RELEASE_STRIP=none` is part of the build contract.

At build time the darwin binaries embed that archive; non-darwin binaries get a
text placeholder. On first `start`/`install`, `ensureNativeClient` verifies the
gzip payload, extracts it below `$KEEL_HOME/runtime/<version>/client` with a
hash marker, and reuses it. `keel install` stages
`Contents/{MacOS/keel,Resources/{web,client,icon.png,icon.icns}}` and binds
`Resources/.keel-runtime` to the embedded web/client signatures; a binary
replaced by the updater re-extracts instead of serving the old bundle. The
installer warns and skips a legacy `$KEEL_HOME/dev-pg` or `runtime/*/pg` tree;
it is no longer part of the app.

The Go outer app waits for `/v1/ready`, then launches
`Resources/client/Keel.app/Contents/MacOS/Keel` with
`KEEL_AGENT_URL=http://127.0.0.1:<port>` (granted by `nsh.json`
`capabilities.process.env`) and `--api-base`. The native client never opens a
browser. API authentication is a `keel_sess_...` bearer in
`Authorization`; there is no API cookie and no CSRF header. The signed
`keel_plugin_session` cookie is scoped to `/plugins/` WebView assets only, where a
module graph cannot attach a header. Loopback HTTP omits `Secure` on that
cookie because NSURLSession follows RFC 6265; remote HTTP and HTTPS keep it.

The tray icon is a dedicated `web/assets/tray-star.svg` imported by
`web/src/desktop/shell.ts`, so the NSH packager bundles it into the `.app` (and
the web/Windows bundles). NSH treats an SVG tray icon as a template on macOS
(alpha only, menu-bar text color) and keeps its fill on Windows.

## Desktop exit semantics (issue #75)

Both native clients run under `keel start`, which owns the product: the server,
storage, worker, recovery supervisor and the tray client. Quitting the tray must
therefore end the host too, or the window disappears while a server keeps
listening (the orphan reported in issue #75).

The client asks, the host stops: `web/src/desktop/exit.ts` posts
`POST /v1/runtime/shutdown` with the per-launch `X-Keel-Desktop-Token` (exported
by the launcher as `KEEL_DESKTOP_EXIT_TOKEN`, granted by `nsh.json`
`capabilities.process.env`), then calls `Application.quit()`. The host
(`cmd/keel/desktop_shutdown.go`, `internal/httpapi/desktop.go`) runs one ordered
teardown — cancel serve, drain SSE, stop the worker, `http.Server.Shutdown`,
drain notification sweeps, close stores/plugins — all phases drawing from one
63s budget (3s SSE drain + 10s HTTP + 5s notification sweep drain + 45s
context-aware closers: product 10s + service loadout 10s + bash manager 15s +
a 10s store reserve). The store close (SQLite WAL checkpoint) is the deliberate
exception: it still runs after the budget is spent, covered by the reserve and
the supervisor's margin. Blocked job settle is bounded-joined; a stuck goroutine
is recorded as abandoned (AbandonedJoins + warning), as is a handler still active
after a forced close. The forced threshold is the 73s supervisor grace (63s + 10s
margin), not the 63s budget: the native subtree is terminated only past the grace.
Requirements for a release build:

- the request is loopback-only and token-authoritative; `serve`/`daemon` answer
  503, so only a desktop launch can be ended this way;
- the host also observes the client's exit, and terminates the client when serve
  stops first (host signal, update relaunch, failed start); either direction
  must end the product;
- on Windows the client is assigned to a Job Object with
  `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE` so WebView2 children die with the host;
  the detached self-update helper stays outside the job (it must outlive the
  host, change #74);
- `nsh.json` must keep `capabilities.application` true and grant both
  environment names. Without the exit token the client cannot ask the host
  directly; the host still observes the child's exit, so the quit remains
  bounded, but it loses the ordered-request fast path and the `202` ack.

**Windows real-machine verification is still pending for this semantic.** The
release notes must not claim "Windows-verified exit" until a real run shows the
tray quit leaving no `Keel.exe`/`keel.exe` in `tasklist`, no listener on 13750
in `netstat -ano`, and a clean immediate restart.

## App icon pipeline

The app icon is an Icon Composer document rendered by Vitro (issue #702):
`design/app-icon/keel.icon` with layer sources in `design/app-icon/src/`.
`design/app-icon/build.sh` rebuilds it and exports `web/icon.png` (Default
1024, squircle with transparent corners, 8-bit sRGB RGBA), the brand renders
`web/assets/brand/keel-app-{16,24,32,512,1024}.png`, `web/assets/brand/keel.icns`
and the site favicons; see `design/app-icon/README.md`. `scripts/keel-brand.mjs`
owns only the flat vector marks (in-app `KeelMark`, tray template, flat tile
illustration, site `favicon.svg`, 16/24/32 mark PNGs) and the manifest hashes.

`web/nsh.json` `"icon": "icon.png"` is the single source NSH packages from:
macOS gets `AppIcon.icns` (sips + iconutil), the Windows `Keel.exe` and
`nsh/icon.ico` get 16–64 DIB + 256 PNG with alpha preserved, Linux gets
`<id>.png`, the web target gets favicon 32, apple-touch 180 and manifest
192/512. On Windows this means the macOS-style squircle (transparent corners)
is what Explorer, the taskbar and the shortcut show, not a full-bleed square.

The outer `~/Applications/Keel.app` generated by `keel install` copies the
embedded `cmd/keel/assets/icon.icns` (staged by release from
`web/assets/brand/keel.icns`) into `Contents/Resources/icon.icns` and declares
`CFBundleIconFile=icon` in `Info.plist`.

## Windows application icon

The Windows product is a zip containing the outer Go executable
(`keel.exe`) plus `README.md`; `keel.exe install` copies that executable to
`%LOCALAPPDATA%\Keel\keel.exe` and creates the Start Menu shortcut. Explorer,
the taskbar and the shortcut read the icon from the outer executable's PE
resource section. The nested NSH client
(`client/Keel.exe`) has its own window icon from `nsh.json`, which is a
different binary and does not satisfy this path.

`cmd/keel/rsrc_windows_amd64.syso` is committed and linked automatically by Go
for `windows/amd64`. It holds `RT_ICON` images at 16, 24, 32, 48, 64, 128 and
256 px plus one `RT_GROUP_ICON`. Each entry keeps the Vitro icon's alpha, so
the transparent squircle corners survive (the DIB sizes at ≤64 px are 32-bit
with alpha; 128/256 are PNG). Regenerate it from the product PNG with the
pure-Go generator (no ImageMagick, windres, Windows SDK or Wine):

```bash
cd <repo root>
go run ./scripts/gen-win-icon          # writes cmd/keel/rsrc_windows_amd64.syso
```

The generator is deterministic (zero COFF timestamp, fixed PNG encoder) and
reads `web/icon.png`; rerun and commit the `.syso` whenever that PNG changes.
`-source` and `-out` override the paths; `-ico path` also writes the same icon
set as a standalone `.ico`.

Verify a built executable by walking `IMAGE_DIRECTORY_ENTRY_RESOURCE`, not by
looking for the PNG in the repository:

```bash
GOOS=windows GOARCH=amd64 go build -o /tmp/keel.exe ./cmd/keel
go run ./scripts/verify-pe-icon /tmp/keel.exe
```

The verifier cross-checks each group entry's dimensions and byte count against
its `RT_ICON` payload and prints the resource RVA plus every size. The release
workflow runs it on the `windows/amd64` `keel.exe`, so a build that lost
its icon fails before publication. `cmd/keel/windows_icon_test.go` additionally
parses the committed `.syso` on any host, and
`cmd/keel/install_test.go` pins the shortcut's `IconLocation=<exe>,0`.
`scripts/app-icon-vitro-evidence.mjs` records the corner alpha of every DIB in
`design/app-icon-vitro/report.json` (`cornerAlpha: [0,0,0,0]`).

There is no MSI/Inno installer in this product, so the Start Menu shortcut is
the only shell entry; it and the executable therefore share one icon resource.


## Build flags

All release builds use:

```
CGO_ENABLED=0 GOOS=<os> GOARCH=<arch> go build \
  -buildvcs=false -trimpath -ldflags "-s -w -X main.version=<version>"
```

No UPX or unsafe binary packer and no storage build tags: SQLite and board
SQLite are linked unconditionally. The embedded web payload is always one gzip
tar whose members are raw files only; the standalone web zip keeps the sidecars.

## Size baseline and guardrail

v0.9.2 was the last multi-variant release. Its macOS arm64 reference numbers,
kept only for comparison, are: thin `keel` 49.4 MB archive / 74.1 MB binary,
`keel-lite` 51.4 MB / 78.9 MB, `keel-full` 121.2 MB / 145.8 MB, PostgreSQL
runtime 67.9 MB, and `keel-web` 15.8 MB. The single `keel` archive combines the
thin product with the SQLite engine, so the retired `keel-lite` archive is the
closest reference; CI enforces a 64 MiB ceiling. The first single-asset
measurement that raised the ceiling: v0.23.0 Windows
`keel-0.23.0-windows-amd64.zip` 63,142,287 B (NSH 0.10's native client added
`dxcompiler.dll`; v0.22.0 was 49,989,181 B).

The macOS archive grows by the embedded NSH client (18.7 MB arm64 / 20.5 MB
x86_64), which is the price of a single download that opens a native window.
Non-darwin builds embed a text placeholder instead of the client; the Windows
build embeds `client.zip` when the native job produced one.

Archive bytes move slightly with tar timestamps; binary bytes can differ when
a rebuild changes the embedded web/native payload or build metadata, so the
guardrails use MiB-scale limits, not exact equality.

### v0.7.1 history

The earlier v0.7.1 measurement (`b1b52f7c`, before project roots and the
updater) recorded the web-compression change: full binary 139,893,394 B →
129,291,362 B, full archive 104,999,516 B → 104,901,408 B; lite binary
72,993,570 B → 62,272,146 B, lite archive 35,248,259 B → 35,097,308 B; thin
binary 57,513,682 B / archive 33,104,220 B; PostgreSQL runtime 71,220,732 B;
web payload 29,139,808 B raw → 18,632,641 B tar.gz. The compressed web payload
removed ~10.5 MB from every binary. The `.tar.gz` release archives were roughly
unchanged because the old archive gzip already compressed the raw web files
inside the binary; the win is binary size and the default download, not a
second compression of an already-compressed payload.

## Guardrails

`release.yml` fails the build when an archive exceeds:

| Asset class | Limit |
|---|---:|
| `keel-*` archive (`keel` and `keel-web` zip) | 64 MiB |

The step prints every artifact size before checking, so a regression is visible
even below the limit. `scripts/binary-size.sh` separately gates Go binary growth
per dependency change; it measures the source build without release assets.

## Remaining hotspots / next options

- There is no PostgreSQL runtime asset or first-run database download; the
  embedded web payload is now ~6.1 MiB and is no longer the largest asset.
- The macOS native client adds 18.7 MB (arm64) / 20.5 MB (x86_64) and the
  Windows client is 20.2 MiB; the native client is now the dominant payload.
- The single binary is larger than the old thin artifact because it links the
  SQLite engine; the old `keel-lite` archive (51.4 MB) is the closest reference.
  The storage build tags are already gone (the release is `go build ./cmd/keel`),
  so the remaining lever is auditing the Go dependency graph rather than packing.
- Go code + runtime is ~39 MiB stripped before the SQLite engine.
