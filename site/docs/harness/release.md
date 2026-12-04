---
title: Release and upgrade
---

# Release and upgrade

A keel release is a tagged commit, three binary variants per platform, one
PostgreSQL runtime archive per platform, one web-client zip, one checksum file,
and a documented handoff for the running process. Nothing is built on a laptop,
so a published SHA means something.

## 1. One version constant, two version numbers

`keel` has a product version and a protocol version, and they are not the same thing:

| Number | Where | Meaning |
|---|---|---|
| product version | `cmd/keel/main.go:30` | the release (`0.9.2`); what `keel version` prints |
| HarnessAPI version | `harnessapi.APIVersion` | the `/v1` contract; a client pins the major and asks `/v1/capabilities` |

The comment above the constant states the separation (`cmd/keel/main.go:27`), and `printVersion`
renders `keel <version>` plus build facts (`cmd/keel/main.go:164`). Bumping the product version is
a source change: it is committed, reviewed and tagged like any other.

## 2. The tag is the trigger, and the gate runs first

The release workflow fires on a `v*` tag (or a manual dispatch with an explicit tag). Before anything
is built, it compares the tag to the binary's own report:

```bash
# what the gate does, locally
go run ./cmd/keel version          # prints: keel 0.9.2
# tag must be v + that number, or the run fails before publishing
```

The gate is the `version gate (tag ↔ keel version)` step in
`.github/workflows/release.yml`: `go run ./cmd/keel version` is parsed, and a mismatch between the tag
and the reported version aborts the run with "bump the version constant before tagging"
(the same `version gate` step). A tag that lies about the binary is worse than a red build.

## 3. What a tag publishes

Each tag publishes three archives per platform plus one PostgreSQL runtime
archive per platform:

| Asset | Build | Contents | PostgreSQL |
|---|---|---|---|
| `keel-<ver>-<os>-<arch>` (`.tar.gz`; `.zip` on Windows) | `-tags keel_thin` | `keel` + `README.md`; `web.tar.gz` embedded | downloaded on first `start`/`install`, SHA-256 verified |
| `keel-full-<ver>-<os>-<arch>` (`.tar.gz`; `.zip` on Windows) | `-tags keel_pg_embedded` | `keel-full` + `README.md`; web client and PostgreSQL runtime embedded | embedded, fully offline |
| `keel-lite-<ver>-<os>-<arch>` (`.tar.gz`; `.zip` on Windows) | `-tags 'sqlite keel_board_sqlite keel_lite'` | `keel-lite` + `README.md`; SQLite core, board adapters and web client | none (never embedded, never downloaded) |
| `keel-pg-<pg-version>-<os>-<arch>.txz` | — | PostgreSQL 18 runtime for the thin default | runtime asset |
| `keel-web-<ver>.zip` | — | the packaged web client (optional, for `serve -web-dir`) | — |
| `SHA256SUMS.txt` | — | sorted, one line per artifact | — |

`cmd/keel/runtime_variant.go` defines the three variants; the release builds differ only by build
tag. The default is deliberately **thin**: the binary carries the compressed web client and the
README, not the PostgreSQL runtime. On first `start`, `install` or local-database start it fetches
`SHA256SUMS.txt` and `keel-pg-<pg-version>-<os>-<arch>.txz` from the same release, verifies the
SHA-256, streams the archive to a temporary file (never into RAM), extracts it to
`$KEEL_HOME/runtime/<version>/pg`, and writes a `.pg-ready` marker; later starts are a marker read.
`keel-full` extracts an embedded copy instead and needs no network. The web payload is one
`web.tar.gz` (about 18.6 MB compressed from a ~28 MB raw tree) extracted at startup under
`$KEEL_HOME/runtime/<version>/web` in every variant.

Measured on macOS arm64 with PostgreSQL 18.7.0 (the packaging change records the method in
`docs/RELEASE.md`):

| Artifact | Binary | Archive |
|---|---:|---:|
| `keel` (thin default) | 57,817,490 B (55.1 MiB) | 33,266,778 B (31.7 MiB) |
| `keel-full` (self-contained) | 129,578,658 B (123.6 MiB) | 105,047,097 B (100.2 MiB) |
| `keel-lite` (SQLite) | 62,642,514 B (59.7 MiB) | 35,287,144 B (33.6 MiB) |
| `keel-pg-18.7.0-darwin-arm64.txz` | — | 71,220,732 B (67.9 MiB) |

The download page and release notes round these to 58 MB / 33.2 MB, 130 MB / 105 MB,
63 MB / 35.2 MB and 67.9 MB. The thin first run is about **101 MB** in the published
labels (33.2 MB archive + 67.9 MB runtime), close to the old self-contained download.
Users who already have the runtime tree or use `keel-full` never download it. The release
fails when an archive exceeds its guardrail: 60 MB for the default `keel` and `keel-lite`,
140 MB for `keel-full`, 100 MB for `keel-pg-*` (`.github/workflows/release.yml`).

**v0.8.1 is the first release with the matrix.** v0.7.1 is historical: it predates the
split, so each v0.7.1 platform archive contains the self-contained `keel` (the role
`keel-full` has today) and `keel-lite`, and has no `keel-full` or `keel-pg-*` asset.

macOS `keel install` generates an ad-hoc signed `.app` from the same binary. **The downloaded
binary is not code-signed**; on macOS clear the quarantine flag once:
`xattr -dr com.apple.quarantine ./keel`.

Sizes are measured on macOS arm64; the other platforms are cross-built, and **Windows
real-machine verification is still pending** for the thin/full split. The v0.6.2 Windows
acceptance covered the older self-contained layout and does not certify these artifacts. Do not
call a Windows asset verified from a green cross-build alone.

The TUI is not a packaged artifact: `nsh package` has no `tui` target, so `keel tui` runs from a
development host (`nsh run --target tui`) or an embedded `nsh-platform-tui`
(`web/README.md:167`).

## 4. The pipeline, in order

1. **Version gate** — tag ↔ binary (`go run ./cmd/keel version`).
2. **Web client** — install the pinned NSH release and package the site (`scripts/package-web.sh`).
   The NSH version is pinned to a release, not the rolling nightly, because a nightly drift already
   broke this build once. The packaged client is published as `keel-web-<ver>.zip` and repacked as
   one `web.tar.gz` for embedding.
3. **Variants** — for each `GOOS/GOARCH`, build the thin default with `-tags keel_thin`, the lite
   build with `-tags 'sqlite keel_board_sqlite keel_lite'`, and publish the PostgreSQL runtime as
   `keel-pg-<pg-version>-<os>-<arch>.txz`; then build `keel-full` with `-tags keel_pg_embedded`.
   All use `CGO_ENABLED=0`, `-trimpath`, `-buildvcs=false`, `-s -w`; one archive per variant, each
   containing only its own binary and `README.md`.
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

# 2. where the site quotes the current version (v0.9.2 today)
rg -n 'v0\.8\.0' site/docs/index.md site/docs/zh/index.md site/docs/downloads.md \
  site/docs/zh/downloads.md site/docs/harness/release.md site/docs/zh/harness/release.md

# 3. commit the bump, then tag and push the next version
git tag vX.Y.Z && git push origin vX.Y.Z

# 4. after the release is green, point the pages at the new tag and rebuild the site
cd site && pnpm build
```

`site/scripts/build.mjs` is the build contract: dead links fail the build, EN/ZH parity must hold,
and every `path:line` citation must resolve (`sed -n '1,10p' site/scripts/build.mjs`). A failing step
leaves the previously deployed revision in place (`sed -n '9,10p' site/scripts/build.mjs`), so a bad
cutover is a non-deploy, not a broken page.

Rules for the edit:

- **Checksums are quoted, never guessed.** The page's SHA block and `SHA256SUMS.txt` must be the same
  strings; copy them from the release, do not retype.
- **All six locale surfaces move together**: `index.md` and `downloads.md` and
  `harness/release.md`, each under `site/docs/` and `site/docs/zh/`. The parity gate will not catch a
  stale version string — grep is the check.
- **Describe the three-variant layout.** A cutover must keep the thin/default, `keel-full`,
  `keel-lite`, `keel-pg-*`, `keel-web-<ver>.zip` and `SHA256SUMS.txt` lines in step; a page that
  names only one archive is a stale page.
- **Do not rebuild a published version to make the page match.** If a SHA changed, that is a new
  patch release.

## 6. Mirrors

GitHub is the origin; the same path suffix is served by mirrors for slow networks:

```bash
VER=0.9.2
BASE=https://github.com/jixoai/keel/releases/download/v$VER
MIRROR=https://gh.fde2e.tweb.xin/jixoai/keel/releases/download/v$VER

# 1. the mirror's checksum file must be the origin's file, byte for byte
curl -fsSL "$BASE/SHA256SUMS.txt" -o sums.origin
curl -fsSL "$MIRROR/SHA256SUMS.txt" -o sums.mirror
cmp sums.origin sums.mirror

# 2. the artifact must match that checksum file (thin v0.9.2 archive)
curl -fsSL "$MIRROR/keel-$VER-linux-amd64.tar.gz" -o "keel-$VER-linux-amd64.tar.gz"
shasum -a 256 -c sums.mirror --ignore-missing
```

The binary also reads the mirror settings for the thin runtime download and `keel update`.
Precedence, highest first:

1. `--mirror` on `keel update`
2. `$KEEL_HOME/update.json` (written by **Settings → About → Update**, mode 0600)
3. `KEEL_UPDATE_MIRROR`
4. `KEEL_DOWNLOAD_MIRROR`
5. `KEEL_GH_PROXY`

A value is a prefix or a template containing `{url}`; the template's target is URL-escaped:

```bash
KEEL_DOWNLOAD_MIRROR=https://ghproxy.example/ ./keel start
KEEL_DOWNLOAD_MIRROR='https://mirror.example/fetch?url={url}' ./keel start
./keel update --mirror https://ghproxy.example/
```

Only GitHub hosts are rewritten; local/self-hosted URLs pass through unchanged. Plain HTTP is
accepted only for loopback (`localhost`, `127.0.0.1`, `::1`); every other runtime or update URL
must be HTTPS. The checksum file and the runtime archive are both fetched through the configured
mirror, so the mirror is trusted transport: use a mirror you control. `keel-full` avoids the
runtime download entirely.

The About card calls `/v1/settings/update/*` behind `update.read` / `update.manage`, shows
current/latest version, release notes, download progress and the staged/installing/
restart-required/error states, and persists the mirror plus an optional manifest in
`$KEEL_HOME/update.json`. On a native NSH host whose app declares an `updater` block, the card
delegates to `nsh/updater`: that path verifies the signed manifest whose origin is fixed by the
app package (`nsh.json`), so there is no runtime mirror field and the Keel mirror does not apply.
Keel's Go `.app` has no such block and always uses the Keel API.

- `https://gh.fde2e.tweb.xin/` — self-built mirror, domestic first choice; prefix-swap the GitHub
  host and keep the rest of the path.
- `https://ghfast.top/https://github.com/…` — public proxy fallback; same rule.

Both mirrors are GitHub proxies: they point at the same `jixoai/keel` release path, not at an
aggregate repository.

A user who verifies the checksum is protected even on a mirror: the file is fetched by hash, not by
trust.

## 7. Upgrading a running deployment

`keel update` follows the variant of the running binary: a `keel` binary updates from the latest
release's `keel-<ver>-<os>-<arch>`, `keel-full` from `keel-full-<ver>-<os>-<arch>`, and `keel-lite`
from `keel-lite-<ver>-<os>-<arch>` (`cmd/keel/runtime_variant.go`). It never silently turns a
self-contained or SQLite install into the thin default.

**Transition caveat:** a v0.7.1 binary predates variant stamping. Its updater still follows the
old `keel-<ver>-<os>-<arch>` name, which has been the thin default since v0.8.1. Download
`keel-full` from that release if the install must stay self-contained; binaries built with the
variant stamp keep their variant on later updates.

For a server deployment the upgrade primitive is a **shift change**, not a hot swap: drain the old
process, then start the new binary. New and old writers must never coexist, because the old write
path does not pass through the fencing check (`docs/HANDOFF.md:24`).

```bash
# 1. start the new runtime against the same DSN (KEEL_RUNTIME_ID required)
# 2. put the old one into handoff drain
curl -sS -X POST "$OLD/v1/runtime/drain" \
  -H "Authorization: Bearer $KEEL_ADMIN_KEY" \
  -d '{"mode":"handoff","deadlineMs":30000}'

# 3. watch it stop claiming and drain in-flight runs
curl -sS "$OLD/v1/runtime/status" -H "Authorization: Bearer $KEEL_ADMIN_KEY"
```

During handoff the old process stops claiming new runs but keeps accepting edge input; in-flight runs
drain to their commit boundary, and uncommitted partials (a half-streamed message, a running tool) are
dropped at the deadline (`docs/HANDOFF.md:78`). The new owner claims with `epoch+1` and rebuilds from
the ledger; SSE clients reconnect with `Last-Event-ID` and the first frame is `cursor+1`.

SIGTERM is **shutdown** drain, not handoff: it refuses new writes and abandons in-flight runs without
finishing or releasing them, so the new process may wait one bounded lease TTL
(`docs/HANDOFF.md:83`).

### Daemon-owned listeners

For `keel daemon` projects with `isolate = true`, the upgrade can skip the rebind entirely on Unix:
the daemon owns the project listener and passes the socket descriptor to each child, so a killed or
idle-restarted child is serving again on the same port in under a second. Windows has no portable
descriptor passing and keeps the documented bounded-rebind fallback: the daemon releases the
listener and the successor retries `net.Listen` on the same address for a bounded window, during
which new connections are refused.

## 8. Rolling back

The rollback is the same protocol in reverse (`docs/HANDOFF.md:39`):

1. **Drain first** — handoff mode, or SIGTERM; confirm `claiming=false` and `inFlightRuns=0`, or wait
   out the deadline.
2. **Stop the new process, start the old binary** against the same DSN. The old binary tolerates the
   newer columns because migrations are additive.
3. **Never run both writers.** Rollback has the same no-coexistence rule as upgrade.
4. **Do not roll back data.** The ledger is append-only; unknown event kinds are skipped by older
   readers, and a client may need to filter them.
5. **Expect a bounded window**: an old-style `Finish` does not clear `sessions.lease_until`, so a
   session can stay unclaimable for one TTL; `KEEL_LEASE_MS` shrinks it (`docs/HANDOFF.md:51`).

For the release itself: a published tag is immutable. The workflow's upload step uses `--clobber`,
which repairs a partial or failed run; it is not a way to change bytes users already verified. Ship
the fix as a new patch version.

## 9. Verifying a download

The v0.9.2 check:

```bash
VER=0.9.2
curl -LO "https://github.com/jixoai/keel/releases/download/v$VER/SHA256SUMS.txt"
curl -LO "https://github.com/jixoai/keel/releases/download/v$VER/keel-$VER-linux-amd64.tar.gz"
shasum -a 256 -c SHA256SUMS.txt --ignore-missing
tar -xzf "keel-$VER-linux-amd64.tar.gz" && ./keel version
```

Verify the variant you downloaded (`keel`, `keel-full` or `keel-lite`) with the same
`SHA256SUMS.txt`; the thin default additionally verifies
`keel-pg-<pg-version>-<os>-<arch>.txz` on its first start. Every archive carries one binary, which
must print the version the tag names — that is the version gate's invariant, checked again on the
user's machine.

Historical note: a v0.7.1 archive is a combined layout and carries both the self-contained `keel`
and `keel-lite`, so `./keel-lite version` works from that one archive.
