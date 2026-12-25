# macOS native shell evidence — v0.9.0

Date: 2026-12-02
Host: macOS 27.2 arm64
Toolchain: rustc/cargo 1.100.1 (rustup stable), NSH 0.8.0 (9a8afff),
nsh-extra 0.8.0.

## Artifact

`scripts/package-native.sh` runs `nsh package --target macos --arch <arch>`
with a rustup `cargo`/`rustc` shim and `CARGO_PROFILE_RELEASE_STRIP=none`.
Both arches were built from the same tree:

| arch | runner | client.tar.gz | bundle id | version |
|---|---|---|---|---|
| arm64 | Mach-O 64-bit arm64, 40 MB | 18 MB | com.fde2e.keel | 0.9.0 (build 10) |
| x86_64 | Mach-O 64-bit x86_64 | 20 MB | com.fde2e.keel | 0.9.0 (build 10) |

The `.app` is ad-hoc signed and carries
`Contents/Resources/nsh/{bundle.nshc,app.json,capabilities.json,assets}`.

## Installed bundle

`keel install --dir <tmp>/apps --no-open` produced:

```
Keel.app/Contents/Info.plist
Keel.app/Contents/MacOS/keel                 Go kernel (157 MB full test build)
Keel.app/Contents/Resources/pg/              PostgreSQL 18 runtime
Keel.app/Contents/Resources/web/             packaged web client
Keel.app/Contents/Resources/client/Keel.app/ native NSH client
Keel.app/Contents/Resources/icon.png
Keel.app/Contents/Resources/.keel-runtime    web/pg/client signature
```

`LSMinimumSystemVersion` is 14.0, matching the NSH 0.8 runner.

## Launch

With a fresh `KEEL_HOME`, the installed binary:

1. served `/v1/ready` in 5 s;
2. logged `web_ready:true` with `web` pointing at
   `.../Contents/Resources/web` (not a re-extracted runtime);
3. launched
   `.../Contents/Resources/client/Keel.app/Contents/MacOS/Keel --api-base=http://127.0.0.1:13795`
   with `KEEL_AGENT_URL` set;
4. never invoked the browser path.

The kernel request log recorded the native client's calls:
`/v1/capabilities`, `/v1/plugins`, `/v1/auth/whoami`, `/v1/bots`,
`/v1/team-bots`, `/v1/accounts`, `/v1/sessions`, and after selecting a
session `/v1/sessions/{id}/events` + `/decisions`.

CGWindowList reported a 1200x832 on-screen window owned by `Keel`; the
screenshot in this directory is that window.

## Remaining note

Mouse/keyboard automation for an end-to-end SSE run was blocked by macOS
Accessibility (CGEvent clicks to the session row were accepted; keystrokes
were not). Native streaming uses the same NSH native `fetch`/`ReadableStream`
path recorded in the 0.9.0 host spike; the shared `HttpEventSource` unit tests
stay green.

## Published artifact check

v0.9.0 has 22 release assets; `SHA256SUMS.txt` verified both
`keel-0.9.0-darwin-arm64.tar.gz` and `keel-full-0.9.0-darwin-arm64.tar.gz`.
The downloaded full binary was installed into a clean `KEEL_HOME`; it served
`Contents/Resources/web`, launched `Contents/Resources/client/Keel.app`, and the
native window plus `/v1/sessions` traffic were observed.
