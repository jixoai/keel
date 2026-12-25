# native-windows Specification

## Purpose

Defines the NSH Windows native client artifact: how it is built, embedded,
safely extracted, resolved and launched. Windows uses the native window when the
client is present; macOS keeps its existing `.app` contract; browser fallback
exists only when a build has no native payload.

## ADDED Requirements

### Requirement: The Windows client is embedded and extracted once

The Windows Keel binary MUST embed the complete NSH Windows app directory as a
ZIP payload and extract it to `$KEEL_HOME/runtime/<version>/client` on first
use. The payload root MUST contain a launchable `Keel.exe`. Extraction MUST be
keyed by the SHA-256 of the embedded archive and recorded in `.client-ready`;
later starts MUST reuse the extracted tree while the marker matches.

#### Scenario: first launch

- **WHEN** a freshly downloaded Windows `keel.exe` starts and no client marker
  exists
- **THEN** it extracts the embedded ZIP under the runtime directory
- **AND** writes `.client-ready` containing the archive hash
- **AND** later starts reuse the extracted `client/` without re-extracting

#### Scenario: stale marker

- **WHEN** `.client-ready` does not match the embedded archive hash
- **THEN** exactly one re-extract replaces the client tree
- **AND** the marker is rewritten

#### Scenario: source build without a payload

- **WHEN** the build has no `client.zip` (source checkout or Linux build)
- **THEN** startup does not extract or launch a native client
- **AND** the build and `keel start` still work with the web/browser path

### Requirement: ZIP extraction refuses unsafe entries

The extractor MUST reject entries whose name is absolute, escapes the target
with `..`, carries a Windows drive or UNC prefix, or whose type is a symlink.
A rejected payload MUST fail startup, MUST leave no usable partial client, and
MUST remove its staging directory.

#### Scenario: path traversal

- **WHEN** the embedded ZIP contains `../escape` or `..\escape`
- **THEN** extraction fails with an unsafe-path error
- **AND** nothing is written outside the extraction root
- **AND** no `client/` tree is installed

#### Scenario: symlink entry

- **WHEN** an entry is a symbolic link
- **THEN** extraction fails instead of materialising the link

### Requirement: Windows launches the native client, not the browser

When the extracted client is present, `keel start`/the installed `keel.exe`
MUST wait for `/v1/ready` and launch `client/Keel.exe` with
`KEEL_AGENT_URL=http://127.0.0.1:<port>` and `--api-base=<origin>`. It MUST NOT
open a browser in that case. The browser fallback MUST apply only when no
native client exists.

#### Scenario: installed app

- **WHEN** the reader launches the installed `%LOCALAPPDATA%\Keel\keel.exe`
- **THEN** the first start extracts the client under `$KEEL_HOME`
- **AND** the NSH native window opens against the local origin
- **AND** no browser process is started by Keel

#### Scenario: custom port

- **WHEN** the kernel listens on a non-default loopback port
- **THEN** both `KEEL_AGENT_URL` and `--api-base` carry that exact origin

### Requirement: The Windows install directory stays small

`keel install` on Windows MUST copy only the kernel executable and README into
`%LOCALAPPDATA%\Keel`. It MUST NOT duplicate the native client or PostgreSQL
runtime there; the first start extracts under `$KEEL_HOME`/the ASCII runtime
cache. Uninstall MUST leave `$KEEL_HOME` in place until `--purge`.

#### Scenario: install and uninstall

- **WHEN** the reader installs and later uninstalls Keel
- **THEN** the install directory contains `keel.exe` and README
- **AND** uninstall removes the install directory but keeps user data

### Requirement: macOS behaviour is unchanged

The darwin binary MUST keep embedding `client.tar.gz`, resolve
`Keel.app/Contents/MacOS/Keel`, and launch it with the same origin contract.
Enabling Windows MUST NOT remove or alter the macOS extraction, marker or
launch paths.

#### Scenario: macOS regression

- **WHEN** the darwin build starts with its client present
- **THEN** it extracts and launches the `.app` exactly as before
- **AND** no ZIP path is consulted

### Requirement: The release builds the Windows client

The release workflow MUST build the Windows native client in its own job and
fail before publishing if the artifact is missing. It MUST copy the ZIP to
`cmd/keel/assets/client.zip` for `GOOS=windows` and keep the macOS archives for
`GOOS=darwin`.

#### Scenario: missing Windows artifact

- **WHEN** `nsh package --target windows` fails or produces no `Keel.exe`
- **THEN** the release fails before publishing

### Requirement: Windows packaging needs no POSIX shell

The release's Windows packaging MUST run without a POSIX shell or POSIX archive
tools. The runner MUST NOT have to provide `bash`, `sh`, `zip`, `unzip`, `grep`,
`sed`, `awk` or `file`, and Git for Windows `bin/bash.exe` MUST NOT be resolved
for the job. The whole path MUST be one Go program
(`go run ./scripts/native-client-package package`) with one argv per tool and
no shell string.

#### Scenario: a pool with no bash at all

- **WHEN** `native-windows` runs on a Windows pool whose `bash` resolves to the
  WSL stub, or where no bash is installed
- **THEN** packaging still produces `client-windows-amd64.zip` and verifies it
- **AND** the job never resolves `bash.exe` and never runs a `.sh` file

#### Scenario: the old shell path is gone

- **WHEN** the repository is searched for `scripts/package-native-windows.sh`,
  `shell: bash` in the `native-windows` job, or a `bash`/`sh` invocation in
  `scripts/native-client-package`
- **THEN** every search is empty, and a workflow test fails if any of them
  returns

### Requirement: Windows packaging is one Go command with a pinned environment

The driver MUST install the pinned toolchain, run `nsh package --target windows`
with the pinned toolchain environment, and archive and verify the payload in
the same invocation.

#### Scenario: pinned toolchain environment

- **WHEN** the driver starts `nsh package --target windows`
- **THEN** the child environment sets `RUSTUP_TOOLCHAIN` to the pinned
  toolchain, `CARGO_TARGET_DIR` to the fixed build dir and
  `CARGO_PROFILE_RELEASE_STRIP=none`
- **AND** it puts the toolchain's rustlib `bin` ahead of the inherited `PATH`,
  keyed by the **host triple** `rustc -vV` reports (`lib/rustlib/<host-triple>/bin`,
  the directory `llvm-tools` installs `llvm-ar` into; the toolchain-name form
  has no such directory)

### Requirement: The build's cargo and rustc are both the pinned toolchain

`RUSTUP_TOOLCHAIN` does not pin a build: it is read by the rustup *proxies*, and
a standalone `cargo` (a fork) ignores it, so a fork ahead of `PATH` would build
with cargo 1.102 and rustc 1.100.1 silently. The driver MUST resolve the pinned
toolchain's own `cargo` and `rustc` with `rustup which` and make those the
binaries a bare `cargo`/`rustc` resolves to, ahead of `~/.cargo/bin`, the
inherited `PATH` and any fork.

#### Scenario: a cargo fork ahead of PATH

- **WHEN** a standalone `cargo` fork ignores `RUSTUP_TOOLCHAIN` and sits earlier
  on the inherited `PATH`
- **THEN** the driver's PATH entry makes the bare `cargo` the toolchain's own
  cargo, and the run proceeds with cargo/rustc both at the pin

### Requirement: A mixed cargo/rustc build fails before packaging

The driver MUST prove the pin by running `cargo --version` and `rustc --version`
under the exact child environment and comparing them with `rustup run <pin> …`.
A mismatch MUST fail before `nsh package` runs, naming both versions and where
rustup says the binary is.

#### Scenario: the pin cannot be enforced

- **WHEN** `cargo --version` under the child environment reports anything but
  the pinned cargo (an unstoppable fork, a broken resolution)
- **THEN** packaging fails with an error naming both versions, the toolchain
  and the expected path
- **AND** `nsh package` is never invoked

#### Scenario: bin resolution follows the child PATH, not the parent's

- **WHEN** the driver runs a bare `cargo`/`rustc` for the version proof
- **THEN** the executable is resolved through the child environment's `PATH`,
  not the parent process PATH (`exec.Command` resolves a bare name before
  `cmd.Env` applies), so a pin in the child PATH cannot be bypassed

### Requirement: A version-drifted NSH fails Windows packaging

Packaging MUST refuse to produce an artifact when `nsh --version` is outside
0.9.x, before `nsh package` runs. A missing pinned toolchain MUST be installed
by the driver, not assumed, so one invocation works on a fresh pool.

#### Scenario: drifted NSH

- **WHEN** `nsh --version` reports 0.8.x
- **THEN** packaging exits with a version error
- **AND** `nsh package` is never invoked

#### Scenario: fresh pool

- **WHEN** `rustup toolchain list` does not list the pinned toolchain
- **THEN** the driver installs it with `rustup toolchain install <pin>
  --profile minimal` and continues

