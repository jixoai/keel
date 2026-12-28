# Tasks: keel-install-scripts

> Issue `jixoai/keel#670` (Owner 2026-12-28). Branch `feat/install-scripts`,
> worktree `/private/tmp/keel-install-scripts`, based on `origin/main`
> `e31f57613`. Scope: site scripts + tests + docs; no Go code, no new
> dependencies, no submodule pointers, no `release.yml` changes.

## 1. OpenSpec

- [x] 1.1 Create `openspec/changes/keel-install-scripts/` (proposal, tasks,
  `specs/distribution/spec.md`, `specs/site/spec.md`).
- [x] 1.2 Run `openspec validate keel-install-scripts --strict` and keep it
  valid.

## 2. Installers

- [x] 2.1 `site/docs/public/install.sh`: POSIX sh (`#!/bin/sh`, `set -eu`,
  temp dir + trap cleanup), OS/arch detection (`uname -s`/`uname -m`, macOS
  bash 3.2 and Linux dash), reject unsupported platforms/architectures.
- [x] 2.2 Versionless mirror-aware discovery: `latest.json` manifest candidate,
  release-page redirect, inline canonical/`og:url`; strict `v?X.Y.Z`; GitHub
  URL rewrite for `KEEL_DOWNLOAD_MIRROR` (`KEEL_GH_PROXY`) prefix/`{url}`
  template; `KEEL_INSTALL_BASE` / `KEEL_INSTALL_MANIFEST`/`KEEL_UPDATE_MANIFEST`.
- [x] 2.3 HTTPS-only except loopback URL validation; bounded redirects; size
  limits; download `SHA256SUMS.txt` through mirror, exact asset entry 64 hex,
  archive SHA-256 match before extraction; tar member allowlist and extract
  only `keel`; verify `keel <version>` before touching install locations.
- [x] 2.4 macOS: run verified binary as `keel install --no-open --force` with
  stdin closed (writes `~/Applications/Keel.app` + `~/.local/bin/keel` shim).
  Linux: atomic stage+verify+rename to `~/.local/bin/keel`, refuse
  symlink/non-regular target. Print PATH/start/update/uninstall hints.
  `KEEL_INSTALL_DRY_RUN=1` plan-only mode.
- [x] 2.5 `site/docs/public/install.ps1`: Windows PowerShell 5.1+/7 ASCII
  script; `amd64` only with clear arm64/x86 refusal; TLS 1.2; manual redirect
  validation; same discovery/checksum/size rules; zip entry allowlist and
  single-entry extraction; atomic `%LOCALAPPDATA%\Keel\keel.exe` replacement
  then `keel.exe install --no-open --force` registration; dry-run; no `exit`
  so `irm | iex` does not close the session on failure (throw instead).

## 3. Tests and gates

- [x] 3.1 `site/scripts/install-scripts.test.mjs`: local HTTP mock release
  server, fake tar.gz/zip + `SHA256SUMS.txt`; `sh -n`; execute `install.sh`
  against mock covering happy path, rerun/replacement, non-regular target,
  checksum mismatch, missing sums/entry, missing release/asset, unexpected
  archive member, unsupported OS/arch, manifest/redirect/inline discovery,
  prefix and `{url}` mirror, dry-run, macOS fake flow.
- [x] 3.2 PowerShell: ASCII + AST parse test; `pwsh` dry-run/failure tests
  against the mock (skipped locally if `pwsh` absent; required in CI).
- [x] 3.3 Wire into existing `node --test site/scripts/` gate in
  `.github/workflows/ci.yml`; add explicit install-script gate in
  `.github/workflows/site.yml` (before `pnpm build`) and root-script check in
  `site/scripts/build.mjs`.
- [x] 3.4 Run `node --test site/scripts/` locally (non-vacuous transcript).
- [x] 3.5 Run `pnpm --dir site install --frozen-lockfile && pnpm --dir site
  build` locally to verify dead links, parity, citations, EN purity and that
  `dist/install.sh` + `dist/install.ps1` are at the output root.

## 4. Docs

- [x] 4.1 `site/docs/downloads.md` + `site/docs/zh/downloads.md`: one-line
  install section at top, explicit `/install.sh` & `/install.ps1` paths and the
  static-host `User-Agent` limitation, versionless resolution, install
  locations, mirror/override env vars, dry-run, uninstall notes.
- [x] 4.2 `site/docs/index.md` + `site/docs/zh/index.md`: quickstart shows
  one-line commands.
- [x] 4.3 `site/docs/harness/release.md` + `site/docs/zh/harness/release.md`:
  installer scripts are versionless and honor the mirror/base env vars.
- [x] 4.4 `README.md` and `docs/RELEASE.md`: one-line install commands and
  mirror note.

## 5. Gates and delivery

- [x] 5.1 `git diff --check`; `openspec validate keel-install-scripts --strict`;
  site tests; full site build.
- [x] 5.2 Push branch `feat/install-scripts` for independent three-axis review;
  PR, merge and archive are outside this implementation lane.
