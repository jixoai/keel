# Proposal: keel-native-windows

## Why

macOS already ships the NSH AppKit client: the release embeds `Keel.app`, the
kernel extracts it under `$KEEL_HOME/runtime/<version>/client` and launches it
with an explicit API origin. Windows embeds a text placeholder and falls back
to the default browser, so a downloaded Windows build looks like a website in a
browser window instead of a native desktop app.

NSH 0.8 can cross-package a Windows runner from macOS. Embedding that runner as
a ZIP and reusing the existing extract/launch contract gives Windows the same
native window without a second runtime download and without changing the macOS
path.

## What Changes

- Windows builds embed the complete NSH Windows app directory as
  `cmd/keel/assets/client.zip`; macOS keeps `cmd/keel/assets/client.tar.gz`.
- Native client resolution becomes OS-aware: archive name and magic (gzip tar
  vs ZIP), payload runner (`Keel.app/Contents/MacOS/Keel` vs `Keel.exe`), and
  the `.client-ready` marker keyed to the embedded archive's SHA-256.
- ZIP extraction is guarded like the existing tar path: absolute paths, `..`
  components, drive/UNC paths and symlink entries are refused; extraction is
  staged and installed atomically, so a failed payload leaves no launchable
  partial client.
- `keel start` (and the installed Windows `keel.exe`) launches the extracted
  `Keel.exe` after `/v1/ready`, passing
  `KEEL_AGENT_URL=http://127.0.0.1:<port>` and `--api-base=<origin>`. The
  browser remains the fallback only when no native client is present.
- The Windows installer still copies only `keel.exe` (plus README) into
  `%LOCALAPPDATA%\Keel`; the first start extracts the client under
  `$KEEL_HOME/runtime/<version>`, so the install directory does not duplicate
  the payload.
- The release workflow gains a `native-windows` job that packages
  `client-windows-amd64.zip`, and the release assembler copies it into
  `cmd/keel/assets/client.zip` for `GOOS=windows` while keeping the macOS
  archives unchanged.

## Impact

- `cmd/keel/bundle.go`: OS-aware asset/runner resolution, safe ZIP extraction,
  marker reuse.
- `cmd/keel/start.go`: Windows native launch and browser-fallback boundary.
- `cmd/keel/native_client_platform_test.go` (new) and small test-seam updates in
  `cmd/keel/native_client_test.go`.
- `.github/workflows/release.yml`: `native-windows` job and Windows asset
  staging. Packaging is one pure-Go command,
  `go run ./scripts/native-client-package package`, with no POSIX shell (issue
  #245); `scripts/package-native-windows.sh` is deleted rather than kept as a
  local convenience, so there is only one packaging path.
- `.gitignore` / `cmd/keel/assets/README.txt`: document `client.zip` as a
  generated, non-committed asset.

## Residual from issue #245 (this change's second slice)

The merged #250 zeroed `shell: bash` and moved probing, archiving and
verification into the Go helper, but `release.yml` still resolved Git for
Windows' own `bin/bash.exe` and ran the 120-line
`scripts/package-native-windows.sh` through it. A pool without Git for Windows
could not package, so the strong reading of the spec ("Windows packaging needs
no POSIX shell") was unmet.

This slice removes the last dependency:

- `scripts/native-client-package package` absorbs the script's whole body
  (toolchain resolution and installs, `llvm-tools`, cargo-xwin, the `nsh
  package` call with the pinned-toolchain environment, the app-directory
  checks) and no longer writes the `#!/bin/sh` cargo/rustc shim.
- `scripts/package-native-windows.sh` is deleted.
- `release.yml`'s `native-windows` job is pwsh only: the Rust toolchain,
  target, `llvm-tools`, cargo-xwin and `nsh package` steps are now the driver's,
  so the job is one `go run ... package` plus one `go run ... verify`.
- A repo test pins the promise: no `shell: bash`, no `bash`/`sh` invocation and
  no `zip`/`unzip`/`grep`/`sed`/`awk`/`file` in the job, and the script absent.

Review of the first revision found a P1: removing the shim without replacing
its function leaves the pinned toolchain unpinned. `RUSTUP_TOOLCHAIN` is read by
the rustup *proxies*; NSH execs a bare `cargo`, and a standalone `cargo` fork
(this repository's packaging host has a `huacnlee/cargo` fork in `~/.cargo/bin`)
ignores the variable, so cargo 1.102 would be paired with rustc 1.100.1 and the
build would succeed silently. The fix, now in place:

- `rustup which cargo/rustc --toolchain <pin>` resolves the toolchain's own
  binaries and their directory leads `PATH` (staged into one directory when
  rustup reports them in different places).
- `cargo --version` and `rustc --version` are then run under the exact child
  environment and compared with `rustup run <pin> …`; a mismatch fails before
  packaging, naming both versions and the path rustup reports.
- `execRun` resolves a bare name through the child environment's `PATH`,
  because `exec.Command` resolves it with the parent's before `cmd.Env` applies
  (the real-process fixture caught this).

The rustlib `bin` is keyed by the host triple (`lib/rustlib/<host-triple>/bin`);
the toolchain name has no such directory.

Every check the driver performs is testable without a Windows machine or a
Rust toolchain: the tests inject the command runner and assert the exact argv,
the child environment (`RUSTUP_TOOLCHAIN`, `CARGO_TARGET_DIR`,
`CARGO_PROFILE_RELEASE_STRIP`, the `PATH` order), the version gate, the
fresh-pool toolchain install and the negative cases (drifted nsh, a fork cargo,
a fork rustc, missing runner, missing cargo-xwin). A `!windows` test runs real
`#!/bin/sh` stubs through `execRun` for the PATH ordering itself.

## Verified NSH 0.8 Windows output

`nsh package --target windows -o <out>` on macOS writes:

- `<out>/Keel/Keel.exe`: PE32+ GUI x86-64, 49,285,632 bytes
- `<out>/Keel/nsh/`: the runtime bundle (`app.json`, `bundle.nshc`,
  `capabilities.json`, `icon.ico`, `assets/assets/demo-shot.png`), ~2.1 MiB
- `<out>/Keel.zip`: 21,556,538 bytes, wrapping a top-level `Keel/`
- `<out>/Keel.iss`: an Inno Setup script; no installer is built without ISCC

`scripts/native-client-package archive` zips the *contents* of `<out>/Keel`, so
the embedded payload is flat: 20,850,044 bytes with `Keel.exe` and `nsh/` at the
ZIP root. Extraction therefore yields `client/Keel.exe` and `client/nsh/...`.

## Out of scope

- Code signing, MSIX packaging or Store distribution. The Windows runner is
  unsigned like the macOS ad-hoc-signed app.
- A Windows GUI was not run on the packaging host. Real-machine acceptance
  (window opens, WebView2 available, API origin reachable) remains with the
  Owner.
