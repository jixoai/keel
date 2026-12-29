# distribution Specification

## Purpose
Keel 的分发契约：每个平台一个自包含二进制，内嵌 SQLite 引擎、web 客户端与图标/README；`keel start` 用本地 SQLite mount 初始化仅回环的数据目录，`keel install` 注册平台应用，卸载默认保留数据；发布只产出于本仓 GitHub Release，不镜像聚合仓。需要 PostgreSQL 的部署通过外部 `postgres` mount。

## Requirements

### Requirement: 单体二进制分发

每个平台 SHALL 提供一个单体 `keel` 二进制，内嵌 web 客户端、平台原生客户端（如支持）、
图标/README 和 SQLite 存储引擎；它 MUST NOT 内嵌 PostgreSQL 18 运行树，MUST NOT 要求用户
另行安装数据库、设置 `KEEL_DSN` 或运行 Docker 才能启动。`keel start` MUST 用本地 SQLite
mount 自动初始化数据目录（仅回环）、以 `auth=local-only` 启动 `keel serve` 并打开浏览器；
`--no-open` MUST 只跳过浏览器。需要 PostgreSQL 的部署 MUST 通过 `[[storage.mounts]]` 配置
外部 `postgres` mount，且只能绑给 board/superagent/plugins 等非 core 命名空间。

`keel install` MUST 把单体二进制注册为平台应用：macOS 生成 `.app`（含 `keel` scheme 与
ad-hoc 签名，不公证）、Linux 生成 `.desktop`/`x-scheme-handler=keel`、Windows 生成开始菜单
快捷方式与 HKCU `keel` scheme。`keel uninstall` MUST 可移除注册；用户数据默认保留，
只有 `--purge` 才删除。

内嵌资产缺失（开发构建）时 MUST 回退到 `web/dist` 和本地 SQLite mount，并给出可读提示；
Docker 变体是自包含的 SQLite `cmd/runtime`（`/data/runtime.db` 卷），MUST NOT 依赖外部
PostgreSQL 服务，也不是 `keel` 的 mount 图。

#### Scenario: 下载后一键启动
- **WHEN** 用户下载平台单体二进制并运行 `./keel start`
- **THEN** 自动解压 web 运行时、初始化本地 SQLite mount、启动服务并打开浏览器；无需任何环境变量

#### Scenario: 生成 macOS 应用
- **WHEN** 用户运行 `./keel install`
- **THEN** `~/Applications/Keel.app` 生成并注册 `keel` scheme，可双击启动；不触发公证

### Requirement: Windows non-ASCII KEEL_HOME uses an ASCII runtime cache

On Windows, when `$KEEL_HOME/runtime/<version>` contains non-ASCII characters, the embedded
web/native runtime MUST be extracted to an ASCII cache path (for example
`%LOCALAPPDATA%\Keel\runtime\<version>`). The SQLite database and tenant files MAY remain
under `KEEL_HOME`; the mount path MUST be passed as a UTF-8 path and MUST NOT be converted
through an ANSI code page. `keel start` MUST work with a `KEEL_HOME` containing spaces and
Chinese characters.

#### Scenario: Chinese home first start
- **WHEN** a Windows `keel.exe` starts with a `KEEL_HOME` containing Chinese characters and no
  local SQLite mount
- **THEN** the runtime is extracted to an ASCII cache, the SQLite control file and tenant
  directory are created under the Chinese `KEEL_HOME`, and `/v1/ready` returns 200

#### Scenario: ASCII home unchanged
- **WHEN** `KEEL_HOME` is ASCII
- **THEN** the runtime remains under `$KEEL_HOME/runtime/<version>`

#### Scenario: data survives restart
- **WHEN** the process is stopped and started again
- **THEN** the SQLite control file and tenant files still live under the configured mount
  path, sessions are readable, and the runtime cache is reused without re-extraction

### Requirement: Windows release runtime verification

A published Windows amd64 release SHALL NOT be described as Windows-verified until the
published asset has been launched on a real Windows machine. CI build success alone MUST
NOT count as runtime verification. A release whose first start leaves `/v1/ready` non-200
MUST be reported as not verified. A published asset MUST NOT be rebuilt or replaced to make
acceptance pass.

#### Scenario: clean Windows launch
- **WHEN** the published Windows zip is extracted on a Windows machine with no Keel data
- **AND** its SHA-256 matches the release `SHA256SUMS.txt`
- **AND** `keel version` reports the release version
- **THEN** launching `keel.exe` with no arguments, without `KEEL_DSN`, Docker, or a manual
  database install, extracts the web runtime, creates the local SQLite mount, starts the web
  client, and answers `/v1/ready` with 200

#### Scenario: first start never reaches ready
- **WHEN** no-argument start creates the SQLite mount but `/v1/ready` never returns 200
- **THEN** the release is reported as not Windows-verified and the failure is recorded

#### Scenario: restart persistence
- **WHEN** a session is created, the process is stopped and started again with no
  external database or environment variable
- **THEN** the session is still readable and remains in the same `KEEL_HOME`

#### Scenario: non-ASCII path
- **WHEN** the zip is extracted under a directory containing spaces and Chinese characters
- **THEN** runtime extraction, SQLite mount creation, and startup succeed

### Requirement: Windows acceptance evidence is recorded

Windows acceptance MUST be recorded as an OpenSpec change with reproducible commands and
captured output, not only as a narrative claim. A defect found during acceptance MUST be
recorded with the Windows version, path, exit code, and logs.

#### Scenario: evidence review
- **WHEN** a reviewer opens the Windows acceptance change
- **THEN** the recorded commands and outputs reproduce the PASS/FAIL table without
  access to the accepting machine

#### Scenario: defect found
- **WHEN** acceptance finds a real Windows defect
- **THEN** the defect is recorded without rewriting the released asset, and a separate
  fix change owns the code change

### Requirement: First start waits for readiness within a first-run budget

`keel start` MUST wait for `GET /v1/ready` before launching the native client
or opening the browser, using one shared bounded timeout that covers a cold
first run (schema migration and plugin assembly happen after the listener
binds but before the HTTP server accepts, so the endpoint is unreachable in
that window). The wait MUST outlast the old 20-second bound; a server whose
readiness endpoint is still unreachable when the primary bound elapses MUST be
given one additional bounded window instead of losing its client. Only after
the total bound may the wait give up, and then it MUST report the probe URL and
the manual launch/open command. The server MUST keep running in every timeout
case.

#### Scenario: slow first run
- **WHEN** `/v1/ready` refuses connections or times out past the old 20-second
  bound and then answers 200 within the new budget
- **THEN** the native client (or browser) opens without any manual command
  once readiness flips

#### Scenario: listener bound but not serving yet
- **WHEN** a readiness request exceeds the per-probe timeout before the server
  starts accepting
- **THEN** that probe is abandoned and retried, not treated as a final launch
  failure

#### Scenario: still starting at the primary bound
- **WHEN** the primary bound elapses while `/v1/ready` is still unreachable or
  not ready
- **THEN** `keel start` reports that the server is still starting and keeps
  waiting for one additional bounded window
- **AND** opens the client if readiness flips in that window

#### Scenario: never ready
- **WHEN** `/v1/ready` does not answer 200 before the total bound
- **THEN** the message names the probe URL and the manual launch/open command
- **AND** the server process keeps running

#### Scenario: shared bound for both surfaces
- **WHEN** the build has a native client or falls back to the browser
- **THEN** both paths use the same readiness timeout constants

### Requirement: First launch registers the macOS app

A bare `keel` on macOS MUST register `~/Applications/Keel.app` and the user CLI
shim on first launch when the build has installable assets, before starting the
product. It MUST NOT replace an existing app automatically and MUST NOT recurse
when the executable already is the installed app.

#### Scenario: downloaded binary first launch
- **WHEN** a full `keel` binary outside `~/Applications/Keel.app` starts with no
  arguments and no installed app exists
- **THEN** `~/Applications/Keel.app` is created and `~/.local/bin/keel` points
  at it (a pre-existing unrelated file or symlink at that path stays untouched)
- **AND** the product then starts normally

#### Scenario: already installed
- **WHEN** the executable is `~/Applications/Keel.app/Contents/MacOS/keel`
- **THEN** no install is attempted and the product starts directly

#### Scenario: existing app is not replaced
- **WHEN** the app exists and a downloaded binary starts bare
- **THEN** the existing app is left untouched; `keel install --force` is the
  explicit replacement path

#### Scenario: install failure stops the first run
- **WHEN** the first-run install cannot create the app (permissions, disk, copy)
- **THEN** the product does not start and the installer's message explains why

#### Scenario: concurrent first launch
- **WHEN** two bare launches race and the other one installs the app first
- **THEN** the loser sees the app now exists and continues to start the product

### Requirement: A downloaded binary never replaces a running instance's runtime

`keel start` (and a bare `keel` on a desktop release) MUST probe the instance
already serving its address through the process's own `/v1/health` before it
touches the runtime directory. The health response MUST report the install
identity (`homeId`: the absolute, cleaned `KEEL_HOME`) and `version` when it
serves a single-user desktop; a deployment that is not locally owned MAY omit
them. There MUST NOT be a second running-instance fact source (no second
lockfile, pidfile or port registry).

Decision order:

- no answer → normal first start;
- same `homeId` and this binary's runtime already installed (source builds
  carry no embedded payload and always count as installed) → reuse the
  instance: report it, open its UI, install nothing;
- a different `homeId` → refuse, naming the foreign home;
- same `homeId` and this binary's runtime not installed → the upgrade flow.

A source build (`go build`, no embedded web/native payload) MUST therefore never
enter the upgrade flow: it has nothing to install, so it either starts normally
(when nothing answers) or reuses and opens the instance it found. It MUST NOT
stop, replace or kill a running instance.

#### Scenario: source build over a running instance

- **WHEN** a source-built `keel start` finds a live instance for the same
  `KEEL_HOME`
- **THEN** it reuses and opens that instance, stops nothing and installs nothing

#### Scenario: double-click over a running older release

- **WHEN** a downloaded binary starts with no store of its own runtime while an
  older Keel serves the same `KEEL_HOME`
- **THEN** it reports `running` with the old version and pid
- **AND** it does not extract, rename or delete the running instance's runtime
  before the confirmation

#### Scenario: same build started twice

- **WHEN** the same build's runtime is already installed and its instance is
  running
- **THEN** the second run reports `running`, opens the existing UI, and installs
  nothing

#### Scenario: foreign instance

- **WHEN** the answering instance reports a different `homeId`
- **THEN** the start refuses and stops nothing

### Requirement: The upgrade asks, and a non-interactive run refuses

The upgrade MUST ask one explicit confirmation naming the running version, pid
and address, and state that the window closes and the new version starts
after the install. The answer MUST default to No. `--yes` MUST skip the
question. A run without a terminal and without `--yes` MUST refuse and print
the manual sequence (close Keel from the tray, then start again) together with
`--yes`; a host with a native dialog MUST raise the same text and treat an
unanswered dialog as a refusal. Declining, refusing, or failing to ask MUST NOT
stop the instance, extract, rename or delete its runtime.

#### Scenario: non-interactive refusal

- **WHEN** a start has no terminal, no `--yes`, and a live instance for the same
  home
- **THEN** it prints `failed-retryable` with the manual sequence and `--yes`
- **AND** the running instance and its runtime are unchanged

#### Scenario: interactive decline

- **WHEN** the reader answers No at the prompt
- **THEN** nothing is stopped or installed and the output says the instance and
  runtime are unchanged

#### Scenario: `--yes`

- **WHEN** `--yes` is passed
- **THEN** no prompt is shown and the stop/install flow runs

### Requirement: Confirmed upgrade stops, waits for the release, installs, restarts

The confirmed upgrade MUST stop the instance through its runtime control
surface (a shutdown drain), wait for all of: health no longer answering, the
reported pid dead, and the address refusing connections (bounded, with the pid
and retry command in the timeout), then install the runtime, then continue
into this build's start. A running instance whose control surface lacks the
stop route MUST still be stoppable locally, but only on a loopback address and
only once the reported pid is PROVEN to be the process serving that address:
either the peer reports this install's `homeId`, or the platform's listener
table names the same pid as the address's listener (a peer released before
`homeId` existed reports only `ok`/`pid` — all 0.11.0 and earlier — and is the
case `#74` exists for, so it MUST be stoppable when that proof holds). When the
proof is unavailable the upgrade MUST refuse and name the tray-exit workaround
instead of ending an unattributed process. The stop MUST be refused for a
different `homeId`. A `keel stop` command MUST expose the same stop/wait
contract.

#### Scenario: confirmed upgrade

- **WHEN** the reader confirms, or `--yes` is passed
- **THEN** the output shows `running`, `waiting-for-exit`, `installing`,
  `success` in order
- **AND** the new version starts and `/v1/health` reports it

#### Scenario: the old process does not exit

- **WHEN** the pid is still alive after the bounded wait
- **THEN** the upgrade reports `failed-retryable` naming the pid and the retry
  command and does not install

#### Scenario: older peer without the stop route

- **WHEN** the answering instance has no `POST /v1/runtime/stop`, is on
  loopback, and its reported pid owns the listening socket
- **THEN** the upgrade stops it through that pid

#### Scenario: older peer whose pid cannot be attributed

- **WHEN** an older peer's reported pid is not the address's listener (or the
  platform cannot read the listener table)
- **THEN** the upgrade refuses, kills nothing, and names the tray exit

### Requirement: A runtime lock is diagnosable and the old tree survives

When moving the old runtime aside fails because a file is open, the rename
MUST be retried a bounded number of times (a native client may still be
exiting), and a final failure MUST name the directory, the rename target and
the holding pids with their image paths where the platform can report them.
The old tree MUST NOT be deleted on either a failed move or a failed install;
the previous generation MUST remain at `<runtime-dir>.previous` for rollback,
and rerunning the same command MUST resume once the holder exits.

#### Scenario: locked client on Windows

- **WHEN** `client/Keel.exe` is open by another process and the rename fails
- **THEN** the error names the directory, the target and `pid <n> (<image>)`
- **AND** `client/` and the staged new tree are left as they were

#### Scenario: the lock is released during the retry

- **WHEN** the holding process exits inside the bounded retry window
- **THEN** the install succeeds without a second command

#### Scenario: retry after the holder is closed

- **WHEN** the failed command is rerun after the holder exits
- **THEN** the install completes and the previous tree is at
  `<runtime-dir>.previous`

### Requirement: The desktop window owns the server

The native client's exit and `POST /v1/runtime/stop` MUST both end the desktop
server through the same drain a SIGTERM uses, so closing the window cannot
leave a headless process holding the runtime directory. The in-app update
stages, replaces and relaunches exactly as before.

#### Scenario: window closed

- **WHEN** the user picks 退出 Keel from the tray
- **THEN** the server drains and exits and releases the runtime directory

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
