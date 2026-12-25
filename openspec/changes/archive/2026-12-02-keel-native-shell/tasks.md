# Tasks: keel-native-shell

## 1. Native artifact

- [x] 1.1 Add `scripts/package-native.sh`: `nsh package --target macos --arch
      <arm64|x86_64>` with the app id/version/icon, deterministic tar of the
      `.app`; fail closed on any build error.
- [x] 1.2 Pin Rust 1.100.1 and NSH 0.8 for the native runner; document the
      toolchain in `docs/RELEASE.md` and CI.
- [x] 1.3 Confirm the native `.app` launches against a local `keel serve`
      origin and can open a session (host params/env/base URL).
- [x] 1.4 Add the native build to the release workflow for both macOS arches;
      fail the release if the client archive is missing.

## 2. Embed and extract

- [x] 2.1 Add `cmd/keel/assets/client.tar.gz` (built by
      `scripts/package-native.sh`) and a non-darwin text placeholder; embed the
      assets directory with `go:embed`.
- [x] 2.2 Implement `ensureNativeClient()`: hash/marker, safe extraction,
      atomic rename, no partial client; reuse the web/PG archive helpers.
- [x] 2.3 Tests: embedded decode, traversal/symlink refusal, marker reuse,
      corrupt/missing payload, concurrent start.
- [x] 2.4 Wire `ensureNativeClient()` into `start`/`install` for macOS; the web
      download path stays for browsers.

## 3. macOS app

- [x] 3.1 Generate `Info.plist` from the version/build and write the full
      `Contents/{MacOS,Resources}` layout; copy the Go binary, client payload,
      icon and README.
- [x] 3.2 Stage/rename the bundle atomically; preserve the existing app on a
      failed install; `--force` from inside the running app works.
- [x] 3.3 Launch the native client with the resolved origin after `/v1/ready`;
      never open the browser when the client is present.
- [x] 3.4 Go tests for plist values, layout, staging, launch args, and no
      browser fallback.

## 4. Native host bridge

- [x] 4.1 Add a native origin branch to the data layer: launch arg ->
      `KEEL_AGENT_URL` -> loopback default; no `window`/`location` dependency.
- [x] 4.2 Make `keel.route`/`keel.notify` optional on native; use the NSH
      notification capability where available.
- [x] 4.3 SSE/streaming over the native host's HTTP; verify events update the
      session without a browser.

## 5. Verification and release

- [x] 5.1 `nsh check`, full TUI suite, `go test ./cmd/keel`, `go build` for
      darwin/arm64/amd64 and Windows/Linux cross-builds.
- [x] 5.2 macOS smoke: install, open `~/Applications/Keel.app`, native window,
      session list/dialog/credential modes, no browser process.
- [x] 5.3 Release v0.9.0 with native client assets; verify SHA/manifests and
      update docs/site to the native launch path.

## Evidence

- `evidence/macos-native-window.png`: installed `Keel.app` (NSH 0.8.0, Rust
  1.100.1) showing the native AppKit window; kernel log records
  `/v1/ready`, `/v1/capabilities`, `/v1/auth/whoami` and `/v1/sessions`.
- `evidence/macos-native-0.9.0.md`: bundle layout, toolchain, archive sizes and
  launch contract.
