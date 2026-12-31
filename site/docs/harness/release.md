---
title: Release and upgrade
---

# Release and upgrade

A keel release is a tagged commit, one binary archive per platform, one
web-client zip, one checksum file,
and a documented handoff for the running process. Nothing is built on a laptop,
so a published SHA means something.

## 1. One version constant, two version numbers

`keel` has a product version and a protocol version, and they are not the same thing:

| Number | Where | Meaning |
|---|---|---|
| product version | `cmd/keel/main.go:28` | the release number; what `keel version` prints |
| HarnessAPI version | `harnessapi.APIVersion` | the `/v1` contract; a client pins the major and asks `/v1/capabilities` |

The comment above the constant states the separation (`cmd/keel/main.go:29`), and `printVersion`
renders `keel <version>` plus build facts (`cmd/keel/main.go:194`). Bumping the product version is
a source change: it is committed, reviewed and tagged like any other.

## 2. The tag is the trigger, and the gate runs first

The release workflow fires on a `v*` tag (or a manual dispatch with an explicit tag). A `plan` job
classifies the tag before anything is built (`scripts/release-plan.sh`):

- **stable `vX.Y.Z`**: all five targets, `docs/releases/<tag>.md` required. Before building, the
  gate compares the tag to the binary's own report:

```bash
# what the gate does, locally
go run ./cmd/keel version          # prints: keel 0.12.0
# tag must be v + that number, or the run fails before publishing
```

- **alpha `vX.Y.Z-alpha.N`** (issue #763): darwin/arm64 + windows/amd64 only, no release-prep PR,
  no version bump, no notes file. The tag commit must be main's HEAD or an ancestor of main, the
  source constant must equal the base `X.Y.Z`, and a build stamped with the full `X.Y.Z-alpha.N`
  version must report that full version (`keel version`, the updater and the archive name all carry
  the full version). The GitHub Release is a prerelease (`--prerelease`), titled
  `keel <version> (alpha)`, with notes generated from the commit list since the previous release;
  it never becomes `releases/latest`. `scripts/release-alpha.sh [N]` tags origin/main and pushes.

The stable gate is the `version gate (tag ↔ keel version)` step in
`.github/workflows/release.yml`: `go run ./cmd/keel version` is parsed, and a mismatch between the tag
and the reported version aborts the run with "bump the version constant before tagging"
(the same `version gate` step). A tag that lies about the binary is worse than a red build.

## 3. What a tag publishes

A stable tag publishes one `keel` archive per platform, one web-client zip and one
checksum file; an alpha tag publishes only the darwin/arm64 and windows/amd64
archives plus `SHA256SUMS.txt`:

| Asset | Build | Contents |
|---|---|---|---|
| `keel-<ver>-<os>-<arch>` (`.tar.gz`; `.zip` on Windows) | `go build ./cmd/keel` (tag-free) | `keel` + `README.md`; web client, native client where supported, liustack/SQLite and board SQLite embedded |
| `keel-web-<ver>.zip` | — | the packaged web client (optional, for `serve --web-dir`) |
| `SHA256SUMS.txt` | — | sorted, one line per artifact |

There are no storage build tags: SQLite and the board SQLite adapter are
compiled into every build unconditionally, so the release build is a plain
`go build ./cmd/keel`. There is no `keel-full`, `keel-lite` or `keel-pg-*` asset
and no first-run runtime download. Each archive
contains only `keel` and `README.md`. The embedded web payload is one raw-only
`web.tar.gz` (about 6.1 MiB compressed); the standalone `keel-web-<ver>.zip`
still carries raw + `.gz` + `.br`. The embedded archive is extracted at startup
under `$KEEL_HOME/runtime/<version>/web`.

The single binary is larger than the old thin artifact because it links SQLite;
the retired `keel-lite` archive (51.4 MB on macOS arm64) is the closest
historical reference. The release fails when a `keel-*` archive exceeds 64 MiB
(`.github/workflows/release.yml`).

**Alpha releases** (`vX.Y.Z-alpha.N`, issue #763) publish only
`keel-<version>-darwin-arm64.tar.gz`, `keel-<version>-windows-amd64.zip` and
`SHA256SUMS.txt` — no Linux, no darwin/amd64, no standalone web zip. The web
client is still built and embedded in both binaries. They are GitHub
prereleases and are skipped by `releases/latest`, the one-line installers and
the stable update channel; `keel update --channel alpha` (or
`KEEL_UPDATE_CHANNEL=alpha`) follows the repository's Atom release feed.

**v0.9.2 and earlier are multi-variant releases.** Their `keel-full`,
`keel-lite`, `keel-pg-*` assets remain on the old Release pages but are no
longer built or updated. Any install of those variants must reinstall from the
single `keel` archive; the updater refuses to transform it in place.

macOS `keel install` generates an ad-hoc signed `.app` from the same binary. **The downloaded
binary is not code-signed**; on macOS clear the quarantine flag once:
`xattr -dr com.apple.quarantine ./keel`.

Sizes are measured on macOS arm64; the other platforms are cross-built, and **Windows
real-machine verification is still pending**. The v0.6.2 Windows acceptance covered
the older self-contained layout and does not certify this artifact. Do not call a
Windows asset verified from a green cross-build alone.

The TUI runs from a development host (`nsh run --target tui`) or an embedded
`nsh-platform-tui` (`web/README.md:298`). NSH 0.9 added `nsh package --target tui`,
but keel's release pipeline does not ship a TUI artifact yet.

## 4. The pipeline, in order

1. **Version gate** — tag ↔ binary (`go run ./cmd/keel version`).
2. **Web client** — install the pinned NSH release and package the site (`scripts/package-web.sh`).
   The NSH version is pinned to a release, not the rolling nightly, because a nightly drift already
   broke this build once. The packaged client is published as `keel-web-<ver>.zip`
   (raw + `.gz` + `.br`) and repacked raw-only as one `web.tar.gz` for embedding.
3. **Release binaries** — for each `GOOS/GOARCH`, build the single tag-free `keel` binary
   and publish one archive per platform. There is no
   database-runtime job and no variant matrix. All builds use `CGO_ENABLED=0`, `-trimpath`,
   `-buildvcs=false`, `-s -w`; each archive contains only `keel` and `README.md`.
4. **Size guardrails** — print every artifact size and fail over the per-class limits listed in
   §3 (`.github/workflows/release.yml`).
5. **Checksums** — `sha256sum` over every artifact in sorted order (`SHA256SUMS.txt`).
6. **Publish** — create the release on this repository, or upload to it on a retry.

The release is published here and nowhere else: there is no aggregate outlet, no mirror into
another repository and no cross-repository token. The GitHub Release for the tag is the single
distribution point, so there is no second page whose checksums could drift.

The web build is deliberately fail-closed: v0.2.0 shipped without its zip because the step was
`continue-on-error`, and a partial release is worse than a red run that can be fixed and re-tagged
(the `web-client` job).

The drift is also caught before a tag exists: CI's `keel version drift gate` step runs
`node scripts/inject-web-version.mjs --check` on every pull request, reusing the packaging step's
own readers. It fails when `cmd/keel/main.go` and `web/nsh.json` disagree, naming both files and
both values; it also fails when the manifest's `build` is not a positive integer, naming
`web/nsh.json` and the value it found. A mixed-version PR therefore never reaches the tag-time
`version gate` below.

Reproducibility is the intent, not a guarantee: `-trimpath` and `-buildvcs=false` with a pinned
toolchain make a rerun of the same source produce the same bytes
(the `build release binaries` step); a different Go patch release or a different NSH pin is a
different input.

## 5. Cutting the site over

The site is a static VitePress build; version strings live in the pages, not in a config constant.
A release cutover is therefore a version bump, the page edits, and then the gates:

```bash
# 1. the version constant (one file, one line)
sed -n '30p' cmd/keel/main.go

# 2. where the site quotes the current version or an asset name
rg -n 'VER=|keel-full|keel-lite|keel-pg-' site/docs/index.md site/docs/zh/index.md \
  site/docs/downloads.md site/docs/zh/downloads.md site/docs/harness/release.md \
  site/docs/zh/harness/release.md

# 3. commit the bump, then tag and push the next version
git tag vX.Y.Z && git push origin vX.Y.Z

# 4. after the release is green, point the pages at the new tag and rebuild the site
cd site && pnpm build
```

`site/scripts/build.mjs` is the build contract: dead links fail the build, EN/ZH parity must hold,
every `path:line` citation must resolve, and neither the English markdown sources nor the built
English pages may carry a Chinese character (`sed -n '1,16p' site/scripts/build.mjs`). A failing step
leaves the previously deployed revision in place (`sed -n '15,16p' site/scripts/build.mjs`), so a bad
cutover is a non-deploy, not a broken page.

Rules for the edit:

- **Checksums are quoted, never guessed.** The page's SHA block and `SHA256SUMS.txt` must be the same
  strings; copy them from the release, do not retype.
- **All six locale surfaces move together**: `index.md` and `downloads.md` and
  `harness/release.md`, each under `site/docs/` and `site/docs/zh/`. The parity gate will not catch a
  stale version string — grep is the check.
- **Describe the single-asset layout.** A cutover must keep the `keel-<ver>-<os>-<arch>`,
  `keel-web-<ver>.zip` and `SHA256SUMS.txt` lines in step; a page that names a retired
  `keel-full`/`keel-lite`/`keel-pg-*` asset is stale.
- **Do not rebuild a published version to make the page match.** If a SHA changed, that is a new
  patch release.

## 6. Mirrors

GitHub is the origin; the self-built mirror carries the full GitHub URL in its path, so a manual
download is the origin URL with the mirror host prefixed:

```bash
VER=<version>
BASE=https://github.com/jixoai/keel/releases/download/v$VER
MIRROR=https://gh.fde2e.tweb.xin/https://github.com/jixoai/keel/releases/download/v$VER

# 1. the mirror's checksum file must be the origin's file, byte for byte
curl -fsSL "$BASE/SHA256SUMS.txt" -o sums.origin
curl -fsSL "$MIRROR/SHA256SUMS.txt" -o sums.mirror
cmp sums.origin sums.mirror

# 2. the artifact must match that checksum file
curl -fsSL "$MIRROR/keel-$VER-linux-amd64.tar.gz" -o "keel-$VER-linux-amd64.tar.gz"
shasum -a 256 -c sums.mirror --ignore-missing
```

The site's one-line installers (`https://keel.jixoai.com/install.sh` and the
canonical `/install.ps1`) are versionless and honor the same
`KEEL_INSTALL_MIRROR` / `KEEL_UPDATE_MIRROR` / `KEEL_DOWNLOAD_MIRROR` /
`KEEL_GH_PROXY` prefix or `{url}` template, plus `KEEL_INSTALL_BASE` (a
self-hosted repo base with the GitHub releases layout) and
`KEEL_INSTALL_MANIFEST`; see [Download](/downloads#one-line-install). Because
GitHub Pages serves `.ps1` as `application/octet-stream`, the documented
Windows PowerShell 5.1 one-liner uses the `raw.githubusercontent.com` copy
(`text/plain; charset=utf-8`), which avoids the 5.1 content-type ambiguity
(windows-latest CI records the observed 5.1 `irm` behavior).

The binary also reads the mirror settings for `keel update`.
Precedence, highest first:

1. `--mirror` on `keel update`
2. `$KEEL_HOME/update.json` (written by **Settings → About → Update**, mode 0600)
3. `KEEL_UPDATE_MIRROR`
4. `KEEL_DOWNLOAD_MIRROR`
5. `KEEL_GH_PROXY`

A value is a prefix or a template containing `{url}`; the template's target is URL-escaped:

```bash
KEEL_DOWNLOAD_MIRROR=https://ghproxy.example/ ./keel update
KEEL_DOWNLOAD_MIRROR='https://mirror.example/fetch?url={url}' ./keel update
./keel update --mirror https://ghproxy.example/
```

Only GitHub hosts are rewritten; local/self-hosted URLs pass through unchanged. Plain HTTP is
accepted only for loopback (`localhost`, `127.0.0.1`, `::1`); every other update URL
must be HTTPS. The checksum file and the archive are both fetched through the configured
mirror, so the mirror is trusted transport: use a mirror you control.

The About card calls `/v1/settings/update/*` behind `update.read` / `update.manage`, shows
current/latest version, release notes, download progress and the staged/installing/
restart-required/error states, and persists the mirror plus an optional manifest in
`$KEEL_HOME/update.json`. On a native NSH host whose app declares an `updater` block, the card
delegates to `nsh/updater`: that path verifies the signed manifest whose origin is fixed by the
app package (`nsh.json`), so there is no runtime mirror field and the Keel mirror does not apply.
Keel's Go `.app` has no such block and always uses the Keel API.

- `https://gh.fde2e.tweb.xin/` — self-built mirror, domestic first choice; it carries the full
  GitHub URL in its path (`https://gh.fde2e.tweb.xin/https://github.com/jixoai/keel/...`).
  `keel update` works through it: `/releases/latest` answers 200 inline instead of redirecting to
  `/releases/tag/<tag>`, and the discovery fallback reads the tag from that page's canonical link
  or `og:url` (under the strict `jixoai/keel` / `vX.Y.Z` checks). A mirror that serves a
  `latest.json` manifest beside the page is answered from the manifest instead — see
  [Download](/downloads#how-a-mirror-answers-which-release-is-latest).
- `https://ghfast.top/https://github.com/…` — public proxy fallback with the same full-URL form;
  use it for manual downloads. `keel update` is not verified through it.

Both mirrors are GitHub proxies: they point at the same `jixoai/keel` release path, not at an
aggregate repository.

A user who verifies the checksum is protected even on a mirror: the file is fetched by hash, not by
trust.

## 7. Upgrading a running deployment

`keel update` selects the single `keel` asset from the latest release
(`cmd/keel/update.go`). It never transforms a retired `keel-full`/`keel-lite`
install; those report an explicit error and require a reinstall from the `keel`
archive.

**Transition caveat:** a pre-mount binary (v0.9.2 or earlier) may still follow
its old variant asset name. Reinstall from the single `keel` archive once; later
updates follow `keel-<ver>-<os>-<arch>` and stay on the one binary.

For a `cmd/runtime` deployment, the upgrade primitive is a **shift change**, not a
hot swap: two `cmd/runtime` processes share one **SQLite** control database
(`cmd/runtime/main.go:231` builds the handoff registry from `st.ControlDB()`), and
the coordinator is wired as the HTTP control surface (`cmd/runtime/main.go:716`).
Drain the old process, then start the new one. New and old writers must never
coexist, because the old write path does not pass through the fencing check
(`docs/HANDOFF.md:30`). `keel serve` never sets `httpapi.Config.Control`
(`cmd/keel/serve.go:1989`), so `/v1/runtime/drain` and `/v1/runtime/status` answer
503 there: with `keel serve` or the desktop product, stop the old process, replace
the binary and start it again. Never point two writers at the same SQLite files.

```bash
# 1. start the new cmd/runtime against the same SQLite control DB (KEEL_RUNTIME_ID required)
# 2. put the old one into handoff drain (cmd/runtime admin key)
curl -sS -X POST "$OLD/v1/runtime/drain" \
  -H "Authorization: Bearer $KEEL_ADMIN_KEY" \
  -d '{"mode":"handoff","deadlineMs":30000}'

# 3. watch it stop claiming and drain in-flight runs
curl -sS "$OLD/v1/runtime/status" -H "Authorization: Bearer $KEEL_ADMIN_KEY"
```

During handoff the old process stops claiming new runs but keeps accepting edge input; in-flight runs
drain to their commit boundary, and uncommitted partials (a half-streamed message, a running tool) are
dropped at the deadline (`docs/HANDOFF.md:84`). The new owner claims with `epoch+1` and rebuilds from
the ledger; SSE clients reconnect with `Last-Event-ID` and the first frame is `cursor+1`.

SIGTERM is **shutdown** drain, not handoff: it refuses new writes and abandons in-flight runs without
finishing or releasing them, so the new process may wait one bounded lease TTL
(`docs/HANDOFF.md:89`).

### Daemon-owned listeners

For `keel daemon` projects with `isolate = true`, the upgrade can skip the rebind entirely on Unix:
the daemon owns the project listener and passes the socket descriptor to each child, so a killed or
idle-restarted child is serving again on the same port in under a second. Windows has no portable
descriptor passing and keeps the documented bounded-rebind fallback: the daemon releases the
listener and the successor retries `net.Listen` on the same address for a bounded window, during
which new connections are refused.

## 8. Rolling back

The rollback is the same protocol in reverse (`docs/HANDOFF.md:45`):

1. **Drain first** — handoff mode, or SIGTERM; confirm `claiming=false` and `inFlightRuns=0`, or wait
   out the deadline.
2. **Stop the new process, start the old binary** against the same SQLite control DB. The old binary tolerates the
   newer columns because migrations are additive.
3. **Never run both writers.** Rollback has the same no-coexistence rule as upgrade.
4. **Do not roll back data.** The ledger is append-only; unknown event kinds are skipped by older
   readers, and a client may need to filter them.
5. **Expect a bounded window**: an old-style `Finish` does not clear `sessions.lease_until`, so a
   session can stay unclaimable for one TTL; `KEEL_LEASE_MS` shrinks it (`docs/HANDOFF.md:57`).

For the release itself: a published tag is immutable. The workflow's upload step uses `--clobber`,
which repairs a partial or failed run; it is not a way to change bytes users already verified. Ship
the fix as a new patch version.

## 9. Verifying a download

```bash
VER=<version>
curl -LO "https://github.com/jixoai/keel/releases/download/v$VER/SHA256SUMS.txt"
curl -LO "https://github.com/jixoai/keel/releases/download/v$VER/keel-$VER-linux-amd64.tar.gz"
shasum -a 256 -c SHA256SUMS.txt --ignore-missing
tar -xzf "keel-$VER-linux-amd64.tar.gz" && ./keel version
```

There is only the `keel` asset to verify; no separate database runtime archive
is downloaded. The archive carries one binary, which must print the version the
tag names — that is the version gate's invariant, checked again on the user's
machine.

Historical note: v0.9.2 and earlier releases used the multi-variant layout
(`keel`, `keel-full`, `keel-lite`, `keel-pg-*`); those assets remain on their old
Release pages but are not part of the current release line.
