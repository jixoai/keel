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
  staging; `scripts/package-native-windows.sh` (new) documents the local/CI
  build command.
- `.gitignore` / `cmd/keel/assets/README.txt`: document `client.zip` as a
  generated, non-committed asset.

## Verified NSH 0.8 Windows output

`nsh package --target windows -o <out>` on macOS writes:

- `<out>/Keel/Keel.exe`: PE32+ GUI x86-64, 49,285,632 bytes
- `<out>/Keel/nsh/`: the runtime bundle (`app.json`, `bundle.nshc`,
  `capabilities.json`, `icon.ico`, `assets/assets/demo-shot.png`), ~2.1 MiB
- `<out>/Keel.zip`: 21,556,538 bytes, wrapping a top-level `Keel/`
- `<out>/Keel.iss`: an Inno Setup script; no installer is built without ISCC

`scripts/package-native-windows.sh` zips the *contents* of `<out>/Keel`, so the
embedded payload is flat: 20,850,044 bytes with `Keel.exe` and `nsh/` at the
ZIP root. Extraction therefore yields `client/Keel.exe` and `client/nsh/...`.

## Out of scope

- Code signing, MSIX packaging or Store distribution. The Windows runner is
  unsigned like the macOS ad-hoc-signed app.
- A Windows GUI was not run on the packaging host. Real-machine acceptance
  (window opens, WebView2 available, API origin reachable) remains with the
  Owner.
