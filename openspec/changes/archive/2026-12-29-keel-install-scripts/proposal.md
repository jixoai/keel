# Proposal: keel-install-scripts

## Why

Owner request 2026-12-28 (`jixoai/keel#670`): the official download flow is not
one-line friendly. A reader has to pick an `os`/`arch` asset on the Release
page, download it, `chmod +x`, then run `./keel install` or `./keel start`. The
site should offer versionless installers modeled on vite.plus:

- macOS / Linux: `curl -fsSL https://keel.jixoai.com/install.sh | sh`
- Windows PowerShell: `irm https://raw.githubusercontent.com/jixoai/keel/main/site/docs/public/install.ps1 | iex`
  (canonical download URL `https://keel.jixoai.com/install.ps1`; GitHub Pages serves it as
  `application/octet-stream`, which Windows PowerShell 5.1 returns as
  `byte[]` — the raw.githubusercontent.com copy is `text/plain; charset=utf-8`)

GitHub Pages is a static host: it cannot choose a script from `User-Agent` at
`/` the way vite.plus serves `/` and `/ps1`. The site therefore publishes the
two scripts at explicit root paths, `/install.sh` and `/install.ps1`, and the
download pages say so.

## What Changes

- Add `site/docs/public/install.sh` (POSIX `sh`: macOS bash 3.2 and Linux dash)
  and `site/docs/public/install.ps1` (Windows PowerShell 5.1 and 7; the
  executable body is scoped in `& { ... }` so `iex` leaks nothing to the
  caller, and v-less manifest tags are normalized to `v`-prefixed download
  URLs).
  VitePress copies `site/docs/public/**` to the output root, so the Pages
  deployment serves them at `https://keel.jixoai.com/install.sh` and
  `https://keel.jixoai.com/install.ps1`.
- Both scripts are versionless and resolve the latest release without the
  GitHub API, mirror-aware: a `latest.json` manifest candidate, the release
  page redirect to `/releases/tag/<tag>`, and an inline page's canonical
  `link`/`og:url` tag under the strict `vX.Y.Z` form (the same three sources
  `keel update` uses). GitHub-host URLs are rewritten by
  `KEEL_DOWNLOAD_MIRROR` (`KEEL_GH_PROXY` alias) as a prefix or `{url}`
  template; `KEEL_INSTALL_BASE` points at a self-hosted repo base with the
  same `/releases/...` layout and `KEEL_INSTALL_MANIFEST` overrides the
  release page/manifest URL.
- Detection and asset selection: macOS/Linux `uname -s`/`uname -m` maps to
  `darwin|linux` and `amd64|arm64`; Windows accepts `amd64` only (the release
  matrix publishes no Windows arm64 asset); every other value fails with a
  clear message before any download. The selected asset is
  `keel-<version>-<os>-<arch>.tar.gz` (`windows-amd64.zip`).
- Security: every URL must be HTTPS except loopback (`localhost`,
  `127.0.0.1`, `::1`); redirects are bounded and re-validated; downloads are
  size-bounded; `SHA256SUMS.txt` is fetched through the same mirror and its
  exact asset entry is validated as 64 hex characters; the archive's SHA-256
  must match before extraction; the archive is restricted to the expected
  member names and only the `keel` binary is extracted; the extracted binary
  must report `keel <version>` before any install location is modified. No
  `sudo`, no system directories, no `eval`/shell interpolation of downloaded
  content.
- Placement follows `keel install`: macOS runs the verified binary as
  `keel install --no-open --force` (generates `~/Applications/Keel.app` and
  the `~/.local/bin/keel` shim; non-interactive); Linux atomically replaces
  `~/.local/bin/keel` (refusing symlinks/non-regular files); Windows atomically
  replaces `%LOCALAPPDATA%\Keel\keel.exe` and runs `keel.exe install --no-open
  --force` for URL-scheme and Start Menu registration. Re-running is
  idempotent; a checksum, discovery, download, extraction, version or staging
  failure leaves the existing install untouched. Both print PATH/start/update
  hints (and platform-appropriate uninstall hints).
- Add `site/scripts/install-scripts.test.mjs`: a local Node HTTP mock release
  server (no external network, no sudo) that builds tiny fake tar.gz/zip
  archives and `SHA256SUMS.txt`, executes `install.sh` with overridden `HOME`,
  `TMPDIR`, `PATH` and `KEEL_*` env vars, and asserts the happy path, rerun
  idempotence/replacement, non-regular target refusal, checksum mismatch,
  missing checksum entry/file, missing release, missing asset, unexpected
  archive member, unsupported OS/arch, manifest/redirect/inline discovery,
  mirror rewrite (prefix and `{url}` template), dry-run, and the macOS flow via
  platform override + fake `keel`. PowerShell gets an ASCII/5.1 compatibility
  check, a parser/AST parse check, and mock dry-run/failure tests when `pwsh`
  is available (required in CI where pwsh is preinstalled on Ubuntu runners).
  The tests run through the existing `node --test site/scripts/` gate in
  `.github/workflows/ci.yml`; `site.yml` adds an explicit install-script gate
  step before the Pages build.
- `site/scripts/build.mjs` adds a post-build check that `dist/install.sh` and
  `dist/install.ps1` exist at the output root; a missing script fails the build
  and therefore leaves the previous Pages revision online.
- Update `site/docs/downloads.md` and `site/docs/zh/downloads.md` (one-line
  install section at top, explicit paths and static-host limitation, mirrors,
  install locations, uninstall), `site/docs/index.md` and
  `site/docs/zh/index.md` quickstart, `site/docs/harness/release.md` and
  `site/docs/zh/harness/release.md` mirror note, `README.md`, and
  `docs/RELEASE.md`. Keep EN/ZH parity, dead-link, citation and EN-purity gates
  green.

## Impact

- Affected specs: `distribution` (new one-line installer contract and tests)
  and `site` (root script publication, bilingual docs, build/test gates).
- New files: `site/docs/public/install.sh`,
  `site/docs/public/install.ps1`, `site/scripts/install-scripts.test.mjs`,
  this change directory.
- Changed files: `site/scripts/build.mjs`, `.github/workflows/site.yml`,
  `.github/workflows/ci.yml` (comment/step), the download/index/release pages
  in both locales, `README.md`, `docs/RELEASE.md`.
- No Go code, no new dependencies, no submodule pointer changes, no
  `release.yml`/release-notes changes. Alpha zero compatibility: only the new
  script paths exist; no legacy install path compatibility layer is added.
