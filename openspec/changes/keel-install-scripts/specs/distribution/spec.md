# distribution delta (keel-install-scripts)

## ADDED Requirements

### Requirement: One-line installers are published at the site root

The official site MUST publish `https://keel.jixoai.com/install.sh`
(macOS/Linux) and `https://keel.jixoai.com/install.ps1` (Windows PowerShell) as
root-level static files. GitHub Pages is static and MUST NOT be assumed to
dispatch `/` or `/ps1` by `User-Agent`; the explicit paths are the contract.

#### Scenario: macOS or Linux one-line command
- **WHEN** a reader runs `curl -fsSL https://keel.jixoai.com/install.sh | sh`
- **THEN** the script detects the OS and architecture, resolves the latest
  release tag, downloads and verifies the matching `keel` archive, and installs
  to the user-level location
- **AND** the archive is selected as `keel-<version>-<os>-<arch>.tar.gz`

#### Scenario: Windows one-line command
- **WHEN** a Windows PowerShell reader runs
  `irm https://raw.githubusercontent.com/jixoai/keel/main/site/docs/public/install.ps1 | iex`
- **THEN** the script accepts Windows `amd64`, resolves the latest release tag,
  downloads and verifies `keel-<version>-windows-amd64.zip`, and installs
  `%LOCALAPPDATA%\Keel\keel.exe`
- **AND** a Windows `arm64` or `x86` host is refused with a clear message
  because the release publishes no such Windows asset

#### Scenario: GitHub Pages octet-stream on Windows PowerShell 5.1
- **WHEN** the documented one-liner reads a URL served as
  `application/octet-stream` on Windows PowerShell 5.1
- **THEN** the docs use the `raw.githubusercontent.com` `text/plain; charset=utf-8`
  copy for the 5.1 one-liner and document the `[byte[]]` decode for the
  canonical `https://keel.jixoai.com/install.ps1` URL
- **AND** a windows-latest CI test records the observed 5.1 `irm` type
  (string observed on the runner; the byte[] branch must not execute through
  `| iex`) and pins the matching behavior against the local mock server

#### Scenario: Static host explicit paths
- **WHEN** the site build completes
- **THEN** `dist/install.sh` (executable) and `dist/install.ps1` exist at the
  output root, and a non-executable `install.sh` fails the build
- **AND** the English and Chinese download pages show
  `https://keel.jixoai.com/install.sh`, the canonical
  `https://keel.jixoai.com/install.ps1`, and the raw.githubusercontent.com 5.1 one-liner

### Requirement: Installers are versionless and resolve the latest release without the GitHub API

Both scripts MUST NOT hard-code a Keel version. Each MUST resolve the latest
`v?X.Y.Z` tag through the `latest.json` manifest candidate, the release page
redirect, or an inline page's canonical `link`/`og:url` tag.

#### Scenario: Redirect discovery
- **WHEN** `/releases/latest` redirects to `/releases/tag/v9.9.9`
- **THEN** the selected version is `9.9.9` and the asset names use `9.9.9`

#### Scenario: Manifest discovery
- **WHEN** the release page's `.json` sibling answers a strict manifest with a
  valid `tag`
- **THEN** the manifest's tag is authoritative and the archive comes from the
  configured release base

#### Scenario: v-less manifest tag
- **WHEN** the manifest carries a valid v-less tag such as `1.2.3`
- **THEN** the download URL uses the v-prefixed tag (`/releases/download/v1.2.3/`)
  and the reported release is `v1.2.3`

#### Scenario: Inline page discovery
- **WHEN** a proxy answers `/releases/latest` with 200 HTML containing a
  canonical link to `/jixoai/keel/releases/tag/vX.Y.Z`
- **THEN** the tag is read from that link; a canonical link naming another
  repository or tag form is refused

### Requirement: Installers accept only HTTPS except loopback

Every discovery, checksum and archive URL MUST be HTTPS, except loopback
(`localhost`, `127.0.0.1`, `::1`). Redirects MUST be bounded and each hop MUST
pass the same validation.

#### Scenario: Non-HTTPS URL outside loopback
- **WHEN** a mirror or override resolves a discovery, checksum or download URL
  to plain HTTP on a non-loopback host
- **THEN** the installer refuses that URL and exits non-zero

#### Scenario: Redirect to non-HTTPS
- **WHEN** a release or mirror redirects a request to an invalid URL
- **THEN** the redirected request is not followed

### Requirement: Installers verify SHA-256 before extraction or execution

Each installer MUST fetch `SHA256SUMS.txt` through the same mirror as the
archive, require an entry for the exact asset name that is 64 hex characters,
and match the archive SHA-256 against it before extraction.

#### Scenario: Checksum mismatch
- **WHEN** the archive bytes do not match the `SHA256SUMS.txt` entry
- **THEN** the installer fails with a checksum error before extraction and
  before changing any installed binary or app
- **AND** an existing `~/.local/bin/keel` or `%LOCALAPPDATA%\Keel\keel.exe`
  remains byte-identical

#### Scenario: Checksum file unavailable or missing entry
- **WHEN** `SHA256SUMS.txt` answers 404 or does not list the selected asset
- **THEN** the installer fails closed and the existing install is unchanged

### Requirement: Installers refuse untrusted archive contents and wrong-version binaries

The archive MUST contain only the expected member names. Only the product
binary is extracted, and the extracted binary MUST report `keel <version>`
matching the release tag before any install location is modified.

#### Scenario: Unexpected archive member
- **WHEN** the archive carries a member other than the allowed binary and
  README names
- **THEN** the installer refuses the archive before extraction

#### Scenario: Version mismatch
- **WHEN** the extracted `keel version` output does not report the resolved
  release version
- **THEN** the installer fails and does not install the binary

### Requirement: Discovery, download or staging failures leave the existing install untouched

A failed release lookup, missing asset, failed download, extraction error or
staging error MUST exit non-zero and MUST NOT modify an existing installed
binary or app.

#### Scenario: Missing release or asset
- **WHEN** the release page cannot be resolved or the selected archive is 404
- **THEN** the installer reports the failure and exits non-zero without
  modifying the existing install

### Requirement: Installers target user-level locations consistent with keel install

On macOS the installer MUST run the verified binary as
`keel install --no-open --force` (writes `~/Applications/Keel.app` and the
`~/.local/bin/keel` shim, no TTY required). Linux MUST atomically place the
binary at `~/.local/bin/keel`. Windows MUST atomically place
`%LOCALAPPDATA%\Keel\keel.exe` and run `keel.exe install --no-open --force`.

#### Scenario: macOS app registration
- **WHEN** the macOS installer runs
- **THEN** it invokes the verified `keel` with arguments
  `install --no-open --force` and stdin closed
- **AND** `~/Applications/Keel.app` and the `~/.local/bin/keel` shim result
  without any prompt

#### Scenario: Linux placement
- **WHEN** the Linux installer runs
- **THEN** `~/.local/bin/keel` is the verified binary with mode 0755

#### Scenario: Windows user install
- **WHEN** the Windows installer runs
- **THEN** `%LOCALAPPDATA%\Keel\keel.exe` is the verified binary and
  `keel.exe install --no-open --force` registers the current-user scheme and
  shortcut

#### Scenario: No elevation or system directories
- **WHEN** either installer runs
- **THEN** it never invokes `sudo` and never writes a system directory

### Requirement: Installers are idempotent and protect foreign files

Re-running an installer MUST replace a previous regular install with the
verified binary. Linux and Windows MUST refuse to replace a symlink or other
non-regular target.

#### Scenario: Rerun replaces the previous install
- **WHEN** an installer runs twice against the same release
- **THEN** both runs exit zero and the installed binary equals the verified
  archive binary

#### Scenario: Existing symlink at Linux target
- **WHEN** `~/.local/bin/keel` is a symlink or directory
- **THEN** the installer refuses to replace it, exits non-zero, and leaves the
  path untouched

### Requirement: Installers print next-step hints

Both installers MUST print the install path and PATH, start and update hints,
and a platform-appropriate uninstall hint.

#### Scenario: Linux happy path output
- **WHEN** the Linux installer succeeds
- **THEN** output names `~/.local/bin/keel`, a PATH hint when that directory is
  not on PATH, `keel start`, `keel update`, and the removal hint
  `rm ~/.local/bin/keel` (data stays in `$KEEL_HOME`)

### Requirement: Installers honor mirrors and self-hosted overrides

Both installers MUST honor `KEEL_DOWNLOAD_MIRROR` (alias `KEEL_GH_PROXY`) as a
prefix or `{url}` template that rewrites GitHub hosts only, `KEEL_INSTALL_BASE`
as a self-hosted repo base with the GitHub releases layout, and
`KEEL_INSTALL_MANIFEST` (or `KEEL_UPDATE_MANIFEST`) as an explicit release
page/manifest URL.

#### Scenario: Prefix mirror
- **WHEN** `KEEL_DOWNLOAD_MIRROR` is set to an allowed prefix
- **THEN** discovery, `SHA256SUMS.txt` and the archive requests all go through
  the prefix, and the checksum is verified before install

#### Scenario: Template mirror
- **WHEN** `KEEL_DOWNLOAD_MIRROR` contains `{url}`
- **THEN** the GitHub URL is URL-escaped into the template for every request
  and the checksum is verified before install

#### Scenario: Self-hosted base
- **WHEN** `KEEL_INSTALL_BASE` points at a self-hosted HTTPS repo base
- **THEN** discovery requests `<base>/releases/latest` (and its `.json`
  sibling), downloads come from `<base>/releases/download/<tag>/`, and no
  GitHub host is contacted

### Requirement: Installers support a dry run

With `KEEL_INSTALL_DRY_RUN=1`, either installer MUST run discovery, download,
checksum, archive allowlist, extraction and version verification, print the
planned install path, and leave every install location unmodified.

#### Scenario: Dry run
- **WHEN** `KEEL_INSTALL_DRY_RUN=1` is set for `install.sh`
- **THEN** the output names the planned install path and the existing install
  is unchanged

### Requirement: PowerShell installer does not leak into the caller session

`install.ps1` MUST run its executable body in an isolated scope so that invoking
it through `iex` leaves no functions, variables, `$ErrorActionPreference`
change, strict mode or `LASTEXITCODE` behind in the caller's session, on both
success and failure paths.

#### Scenario: Scope isolation on success and failure
- **WHEN** `install.ps1` is invoked at global scope via `Invoke-Expression`
  for a success (dry-run) and a failure path
- **THEN** the caller's function set, variable set, error-action preference,
  strict-mode state and `LASTEXITCODE` presence are unchanged

### Requirement: Installer logic is testable without network and gated in CI

Tests MUST use only a local HTTP mock release server, tiny fake archives and
`SHA256SUMS.txt`, overridden `HOME`/`TMPDIR`/`PATH`/`KEEL_*`, and MUST NOT hit
the external network or require sudo. CI MUST run them in `node --test
site/scripts/` with `pwsh` available for the PowerShell cases and MUST run the
Windows PowerShell 5.1 test on a Windows runner.

#### Scenario: Installer test gate
- **WHEN** `node --test site/scripts/` runs in CI
- **THEN** the install script tests execute against the local mock server and
  fail the gate on an installer regression

#### Scenario: PowerShell compatibility
- **WHEN** `install.ps1` is checked
- **THEN** it parses under PowerShell 5.1-compatible syntax and contains no
  non-ASCII bytes

#### Scenario: Windows PowerShell 5.1 runner test
- **WHEN** the windows-latest job runs the install-script test with
  `powershell.exe`
- **THEN** the test asserts the 5.1 `irm` type for text/plain vs
  application/octet-stream and that the documented text/plain one-liner reaches
  the installer's dry-run verdict while the octet-stream source does not
