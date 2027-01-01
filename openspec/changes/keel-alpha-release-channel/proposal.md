# Proposal: keel-alpha-release-channel

> Issue: `jixoai/keel#763` (Owner 2026-12-31, `track:release`). Base:
> `origin/main` @ `d91fefb2a`.

## Why

The Owner reports that releases are too slow: a stable release takes ~44
minutes (v0.40.0 run 52933925878, 08:46→09:30Z: `native-macos` 33.7m serialising
arm64 18m + x86_64 14m, `native-windows` 28.1m, `web-client` 7.8m, `go-build`
five targets 1.8–2.9m, `release` 1.9m, `version-gate` 1.7m), and every release
needs a release-prep PR (version bump in two places, `docs/releases/vX.Y.Z.md`
with an independent notes review), a squash merge, and a tag.

The Owner asks for a faster **alpha channel** that only publishes macOS arm64
and Windows x64, so iteration does not pay for Linux, macOS x86_64, the notes
review, or a version bump.

## What Changes

- **Alpha tags `v<base>-alpha.<N>`** where `<base>` is main's `version`
  constant (`cmd/keel/main.go`) and `N` is a positive serial (`alpha.1`,
  `alpha.2`, …). The tag points straight at a main commit; there is no
  release-prep PR, no version bump and no hand-written notes file.
- **`scripts/release-plan.sh`** classifies a tag before any build: stable
  `vX.Y.Z` → five targets and `base == version`; alpha `vX.Y.Z-alpha.N` →
  exactly `darwin/arm64` + `windows/amd64`, with `version = base-alpha.N` and
  `base = X.Y.Z`. Anything else (alpha.0, leading zero, rc/beta, v-less) fails
  the run in seconds.
- **`release.yml` alpha mode**: a new `plan` job feeds every job; `native-macos`
  skips the x86_64 packaging step and upload; `go-build` reads the plan's
  target matrix (2 legs instead of 5); `native-windows` and `web-client` still
  run; the Go build stamps the **base** version while asset names carry the
  full `version`; the release publishes only the two platform archives plus
  `SHA256SUMS.txt` (no standalone `keel-web` zip for alpha), marks the GitHub
  Release `--prerelease` with title `keel <version> (alpha)`, and generates
  real notes from the commit list since the previous release tag that points
  at a different commit (`scripts/release-alpha-notes.sh`, fail-closed — never
  a placeholder; #771 skips same-commit stable tags and newer tags and fails
  closed when no baseline has commits).
- **Alpha version gate**: the tag commit must be main's HEAD or an ancestor of
  main (GitHub compare status `identical`/`behind`), the source constant must
  equal the base `X.Y.Z`, and the build stamped with the full
  `X.Y.Z-alpha.N` version must report it (`keel version`, Info.plist, runtime
  dir, web payload and the updater all carry the full version). Stable keeps
  HEAD == tag and version == tag.
- **Anti-mistake**: a `vX.Y.Z-alpha.N` tag never enters the stable path
  (stable still requires `docs/releases/<tag>.md`, all five targets and its
  release-prep flow); a stable `vX.Y.Z` tag never uses alpha assets.
- **Client channel selection**: `keel update --channel stable|alpha` (default
  stable), `KEEL_UPDATE_CHANNEL`, and `update.json` `channel` (precedence:
  flag > persisted > env > stable). The stable channel keeps reading
  `/releases/latest` (skips and refuses prereleases); the alpha channel reads
  the repository Atom release feed (`<repo>/releases.atom`, no token, no API
  60/h limit, includes prereleases) and selects the highest `vX.Y.Z-alpha.N`
  in the configured repository. Asset/checksum URLs are still built from the
  configured release prefix, so a mirror is applied once and feed URLs are
  never downloaded. `--check` (text and `--json`) reports the channel and
  whether the release is a prerelease.
- **Settings → About** minimal wiring: a channel selector in the existing
  advanced disclosure plus a prerelease badge; `PUT /v1/settings/update/settings`
  accepts `channel`. Visual redesign remains with the vision lane.
- **Docs**: `docs/RELEASE.md` gains the alpha channel section (tag form,
  `scripts/release-alpha.sh [N]`, manual `gh workflow run` recipe, expected
  duration vs. the measured stable run). `install.sh` / `install.ps1` keep
  installing stable only, which `releases/latest` already guarantees.

## Non-goals

- No Linux or macOS x86_64 alpha assets, no installer alpha flag, no signed
  manifests, no change to the stable release-prep or notes review.

## Impact

Faster releases (expected ~32m instead of ~44m; see `docs/RELEASE.md`),
prereleases never reach stable installers/updaters, and the updater gains an
explicit opt-in alpha lane. Specs touched: `release-distribution` (alpha lane),
`app-updater` (channel selection), `distribution` (installers stay stable).
