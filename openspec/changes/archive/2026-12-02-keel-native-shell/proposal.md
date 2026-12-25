# Proposal: keel-native-shell

## Why

Keel's macOS distribution currently launches a browser: the Go binary serves the
web build (`nsh package --target web`) and `keel start` opens the default
browser. That is not the NSH native app the product is supposed to be. NSH
already has a macOS AppKit host; the same TSX compiles to a native `.app`.

The user requirement is explicit: embed the NSH-compiled native client into the
single Go binary, extract it at runtime, and on macOS install a standard
`~/Applications/Keel.app` with `Info.plist`, the Go kernel, and the native
client in `Contents/Resources`. `keel start`/double-click launches the native
window, not a browser. No webview wrapper.

## What Changes

### 1. Native client artifact

- Build the NSH app with `nsh package --target macos --arch <arch>` (ad-hoc
  signed) as a release artifact, alongside the existing web client.
- The native client is the same TSX and design system; no parallel UI.
- The client connects to the local Go kernel's Harness API. The kernel origin
  is passed at launch (launch parameter or environment); the client must not
  depend on `web/host.js`.

### 2. Embed and extract

- Embed the compressed native `.app` (or its payload) in the Go binary with
  `go:embed`, in a separate asset tree like `pgassets` so thin/lite/web builds
  cannot accidentally pick it up.
- On first `start`/`install`, verify the embedded payload, extract it to
  `$KEEL_HOME/runtime/<version>/client/`, write a marker, and reuse it on later
  starts. A partial extraction must leave no usable client.
- Keep the web build for browser/TUI/remote use; the native client is the
  default desktop surface.

### 3. macOS install

- `keel install` creates/replaces `~/Applications/Keel.app` atomically:
  - `Contents/Info.plist` (`CFBundleExecutable=keel`, bundle id, name, version,
    `LSMinimumSystemVersion`, `NSHighResolutionCapable`);
  - `Contents/MacOS/keel` — the Go kernel binary;
  - `Contents/Resources/client/` — the NSH native app payload;
  - `Contents/Resources/icon.icns` (or the existing icon pipeline).
- The outer `.app` is the Go launcher: it starts the local kernel, waits for
  readiness, then launches the native client with the resolved origin.
- `keel uninstall` removes the app and keeps data; `--purge` removes both.

### 4. Native host bridge

- The native client needs the API origin. Use an explicit launch contract
  (`--api-base` / environment / `host.params`) that the Go launcher sets.
- `keel.route`/`keel.info`/`keel.notify` are web-host calls today. The native
  path must either provide an equivalent host module or the data layer must
  fall back to the configured origin and native notification APIs. No browser
  `window`/`location` dependency may remain on the native path.

## Capabilities

### New Capabilities

- `native-client`: NSH macOS artifact build, embedding, extraction and
  readiness.
- `native-shell`: `~/Applications/Keel.app` layout, launch contract and
  lifecycle.

### Modified Capabilities

- `runtime-packaging`: add the native client payload alongside web/PG.

## Impact

- `web/` (`nsh.json`, host/origin boot), `scripts/package-native.sh`
- `cmd/keel/bundle.go`, `start.go`, `install.go`, new `clientassets`
- `.github/workflows/release.yml`
- `docs/RELEASE.md`, `docs/RUNBOOK.md`, site download/release pages
- Go tests for extraction/install/launch; macOS native smoke
