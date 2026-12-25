# Design: keel-native-shell

## 1. Artifacts

| Artifact | Build | Host |
|---|---|---|
| `keel-<ver>-darwin-<arch>` (thin) | Go `keel_thin` + embedded `client.tar.zst` | NSH AppKit window; PG downloaded |
| `keel-full` | Go `keel_pg_embedded` + embedded native client | NSH AppKit window; PG embedded |
| `keel-lite` | Go SQLite + embedded native client | NSH AppKit window; SQLite |
| `keel-web-<ver>.zip` | `nsh package --target web` | browser / remote |

`scripts/package-native.sh` runs `nsh package --target macos --arch <arch>
--icon web/icon.png` and archives the `.app` payload as
`client.tar.gz` (deterministic tar, no absolute paths). The Go release build
embeds it under `cmd/keel/clientassets/client.tar.gz` only for `darwin`
targets; a placeholder keeps other targets buildable. Linux/Windows keep the
web surface in this change; their NSH native targets are a follow-up.

The native build pins Rust `1.100.1` and NSH 0.8.x (the runner build
requirement) and fails the release if `nsh package` cannot produce the `.app`.
No browser fallback on macOS.

## 2. Runtime layout

```
$KEEL_HOME/runtime/<version>/
  web/            existing web client
  pg/             existing PostgreSQL runtime
  client/         Keel.app payload (native client)
    .client-ready
```

`ensureClient()`:
1. If `.client-ready` exists and the payload hash matches, return the path.
2. Extract into `client.tmp.<pid>` with the same path checks as the web
   archive; refuse absolute/.. links.
3. Atomically rename to `client`; write the marker.
4. Never leave a partial `client`.

The native app payload is read-only; its state lives in `$KEEL_HOME`.

## 3. macOS app layout

```
~/Applications/Keel.app/
  Contents/
    Info.plist
    MacOS/keel                 Go kernel binary
    Resources/
      client/                  NSH native .app payload
      icon.icns
      README.md
```

`Info.plist` keys:

```
CFBundleExecutable = keel
CFBundleIdentifier = com.fde2e.keel
CFBundleName = Keel
CFBundleDisplayName = Keel
CFBundlePackageType = APPL
CFBundleShortVersionString = <version>
CFBundleVersion = <build>
LSMinimumSystemVersion = 13.0
NSHighResolutionCapable = true
```

Install is staged (`Keel.app.new-<pid>`), signed ad-hoc if the existing pipeline
does, then renamed over the old bundle with a backup. A running app is not
deleted underneath itself; `keel install --force` stages before replacing.

## 4. Launch contract

The Go kernel is the outer `.app` executable. On launch it:

1. resolves/creates the local database and listener (existing `start` path);
2. waits for `/v1/ready`;
3. launches the native client from `Resources/client/Keel.app/Contents/MacOS/...`
   with the origin:
   - preferred: launch argument `--api-base=http://127.0.0.1:<port>` (NSH
     `host.params` if the native host exposes args);
   - fallback: environment `KEEL_AGENT_URL`;
   - fallback: `http://127.0.0.1:13750` (the documented local default).
4. does not open the browser when a native client exists.

When the outer app exits, it stops the client (or leaves it to the OS) and
keeps the kernel/PG alive per the existing lifecycle; `keel stop` handles the
daemon.

The native client must not rely on `web/host.js`. The data layer's origin
resolution gets a native branch: if `host.available()` is false and no page
route exists, use `KEEL_AGENT_URL`/`--api-base`/loopback default. `keel.route`
and `keel.notify` remain web-only; native uses the in-app route and the NSH
notification capability.

## 5. Verification

- `nsh package --target macos` produced a runnable `.app`; `nsh check` and the
  full TUI suite stay green.
- Go unit tests: embed/decode, safe extraction, marker/hash, staged install,
  plist values, launch argument construction.
- macOS smoke: `keel install` creates `~/Applications/Keel.app`; opening it
  shows the NSH native window (no browser process), the window talks to
  `/v1/ready`, and a session can be opened.
- Release asset contains the native client; thin/lite/full all launch it.
- No `webview`/browser fallback on macOS in the success path.

## 6. Boundaries

- No webview wrapper. If NSH's native host cannot provide a needed capability
  (e.g. streaming HTTP), fix the host bridge; do not fall back to a browser.
- The native client is the same TSX/design system; no fork.
- Windows/Linux native packaging is a follow-up; macOS is the acceptance
  platform.
