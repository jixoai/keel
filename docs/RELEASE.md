# Release artifacts and size guardrails

The release workflow (`.github/workflows/release.yml`) publishes one archive per
variant and platform, plus the PostgreSQL runtime archives the thin variant
downloads. A tag is the only trigger; nothing is built from a laptop.

## Variants

| Asset | Build tag | Embedded | PostgreSQL |
|---|---|---|---|
| `keel-<version>-<os>-<arch>` (default) | `keel_thin` | web.tar.gz, icon, README | downloaded on first `start`/`install`, SHA-256 verified |
| `keel-full-<version>-<os>-<arch>` | `keel_pg_embedded` | web.tar.gz, icon, README, `pgassets/pg.txz` | embedded, fully offline |
| `keel-lite-<version>-<os>-<arch>` | `sqlite keel_board_sqlite keel_lite` | SQLite core, board adapters, web.tar.gz | none (never embedded, never downloaded) |
| `keel-pg-<pg-version>-<os>-<arch>.txz` | — | PostgreSQL 18 runtime | thin download source |

A plain `go build ./cmd/keel` is the source variant: no bundled runtime, uses
PostgreSQL on `PATH`/`KEEL_PG_DIR` and `web/dist`. `cmd/keel/pgassets/` is a
separate embedded tree so a stray PostgreSQL archive can never leak into a
thin or lite build.

## Runtime download (thin default)

On first `start`, `install`, or local-DB start, the thin binary fetches:

- `https://github.com/jixoai/keel/releases/download/v<version>/SHA256SUMS.txt`
- `https://github.com/jixoai/keel/releases/download/v<version>/keel-pg-<pg>-<os>-<arch>.txz`

It verifies the asset against the checksum, extracts it to
`$KEEL_HOME/runtime/<version>/pg`, and writes `.pg-ready`. A matching marker
makes later starts a no-op. The archive is streamed to a temp file (never held
in RAM) and is limited to 256 MiB.

## Mirrors and the in-app updater

The same mirror setting covers the runtime download and `keel update`. Mirror
precedence, highest first:

1. `--mirror` on `keel update`
2. `$KEEL_HOME/update.json` (written by **Settings → About → Update**, mode 0600)
3. `KEEL_UPDATE_MIRROR`
4. `KEEL_DOWNLOAD_MIRROR`
5. `KEEL_GH_PROXY`

A value is a gh-proxy prefix or a `{url}` template; the template target is
URL-escaped:

```bash
# prefix form, e.g. a gh-proxy
KEEL_DOWNLOAD_MIRROR=https://ghproxy.example/ ./keel start

# template form
KEEL_DOWNLOAD_MIRROR='https://mirror.example/fetch?url={url}' ./keel start

# per-run CLI override
./keel update --mirror https://ghproxy.example/
```

Only GitHub hosts are rewritten; local/self-hosted URLs pass through unchanged.
Plain HTTP is accepted only for loopback (`localhost`, `127.0.0.1`, `::1`);
every other runtime or update URL must be HTTPS. The checksum and the archive
are both fetched through the configured mirror, so a mirror is trusted
transport — use a mirror you control. The checksum detects truncation,
corruption and a mixed-up asset, not a compromised mirror or release account. A
signed manifest is future work; `keel-full` avoids the runtime download
entirely.

The desktop product exposes the same updater at **Settings → About → Update**
(`/v1/settings/update/*`, behind `update.read` / `update.manage`): current and
latest version, release notes, download progress and the
staged/installing/restart-required/error states. The mirror and an optional
manifest persist in `$KEEL_HOME/update.json`; `--manifest` and
`KEEL_UPDATE_MANIFEST` override the default release page for one run.

On a native NSH host whose app declares an `updater` block, the About card
delegates to `nsh/updater`: that path verifies the signed manifest whose origin
is fixed by the app package (`nsh.json`), so there is no runtime mirror field
and the Keel mirror does not apply. Keel's desktop binary is a Go `.app` with no
such block, so it always uses the Keel update API.

## Native macOS client

The macOS artifacts embed the NSH-compiled AppKit client. The release builds
the native clients in one `native-macos` job (macOS 15) and the wasm web bundle
in a parallel `web-client` job (Ubuntu). GitHub's hosted arm64 capacity is
intermittent; keeping both arches in one macOS job means one queue slot instead
of two jobs that can both expire in the 15-minute queue. The `release` job only
assembles the Go binaries.

```
NSH_NATIVE_ARCH=arm64 CARGO_PROFILE_RELEASE_STRIP=none \
  ./scripts/package-native.sh <out>
```

The script routes `cargo`/`rustc` through rustup (a developer machine may have
a custom cargo fork first on PATH), installs both macOS targets, and tars the
ad-hoc-signed `Keel.app` as `cmd/keel/assets/client.tar.gz`.
`strip=debuginfo` breaks the NSH runner's proc-macro dylibs, so
`CARGO_PROFILE_RELEASE_STRIP=none` is part of the build contract.

At build time the darwin binaries embed that archive; non-darwin binaries get a
text placeholder. On first `start`/`install`, `ensureNativeClient` verifies the
gzip payload, extracts it below `$KEEL_HOME/runtime/<version>/client` with a
hash marker, and reuses it. `keel install` stages
`Contents/{MacOS/keel,Resources/{pg,web,client,icon.png}}` and binds
`Resources/.keel-runtime` to the embedded web/PG/client signatures; a binary
replaced by the updater re-extracts instead of serving the old bundle.

The Go outer app waits for `/v1/ready`, then launches
`Resources/client/Keel.app/Contents/MacOS/Keel` with
`KEEL_AGENT_URL=http://127.0.0.1:<port>` (granted by `nsh.json`
`capabilities.process.env`) and `--api-base`. The native client never opens a
browser. API authentication is a `keel_sess_...` bearer in
`Authorization`; there is no API cookie and no CSRF header. The signed
`keel_plugin_session` cookie is scoped to `/plugins/` WebView assets only, where a
module graph cannot attach a header. Loopback HTTP omits `Secure` on that
cookie because NSURLSession follows RFC 6265; remote HTTP and HTTPS keep it.

The tray icon is a dedicated `web/assets/tray-star.svg` imported by
`web/src/desktop/shell.ts`, so the NSH packager bundles it into the `.app` (and
the web/Windows bundles). NSH treats an SVG tray icon as a template on macOS
(alpha only, menu-bar text color) and keeps its fill on Windows.

## Windows application icon

The Windows product is a zip containing the outer Go executable
(`keel.exe`, `keel-full.exe` or `keel-lite.exe`) plus `README.md`; `keel.exe
install` copies that executable to `%LOCALAPPDATA%\Keel\keel.exe` and creates
the Start Menu shortcut. Explorer, the taskbar and the shortcut read the icon
from the outer executable's PE resource section. The nested NSH client
(`client/Keel.exe`) has its own window icon from `nsh.json`, which is a
different binary and does not satisfy this path.

`cmd/keel/rsrc_windows_amd64.syso` is committed and linked automatically by Go
for `windows/amd64`. It holds `RT_ICON` images at 16, 24, 32, 48, 64, 128 and
256 px plus one `RT_GROUP_ICON`. Regenerate it from the product PNG with the
pure-Go generator (no ImageMagick, windres, Windows SDK or Wine):

```bash
cd <repo root>
go run ./scripts/gen-win-icon          # writes cmd/keel/rsrc_windows_amd64.syso
```

The generator is deterministic (zero COFF timestamp, fixed PNG encoder) and
reads `web/icon.png`; rerun and commit the `.syso` whenever that PNG changes.
`-source` and `-out` override the paths; `-ico path` also writes the same icon
set as a standalone `.ico`.

Verify a built executable by walking `IMAGE_DIRECTORY_ENTRY_RESOURCE`, not by
looking for the PNG in the repository:

```bash
GOOS=windows GOARCH=amd64 go build -o /tmp/keel.exe ./cmd/keel
go run ./scripts/verify-pe-icon /tmp/keel.exe
```

The verifier cross-checks each group entry's dimensions and byte count against
its `RT_ICON` payload and prints the resource RVA plus every size. The release
workflow runs it on all three `windows/amd64` variants, so a variant that lost
its icon fails before publication. `cmd/keel/windows_icon_test.go` additionally
parses the committed `.syso` on any host, and
`cmd/keel/install_test.go` pins the shortcut's `IconLocation=<exe>,0`.

There is no MSI/Inno installer in this product, so the Start Menu shortcut is
the only shell entry; it and the executable therefore share one icon resource.


## Build flags

All release builds use:

```
CGO_ENABLED=0 GOOS=<os> GOARCH=<arch> go build \
  -tags <variant> \
  -buildvcs=false -trimpath -ldflags "-s -w -X main.version=<version>"
```

No UPX or unsafe binary packer. `-tags` is the only difference between the
variants; the web payload is always the same compressed archive.

## Measured sizes (macOS arm64, keel 0.9.2, PG 18.7.0)

Measured from the published v0.9.2 `darwin-arm64` assets: archives downloaded
from the Release, binaries extracted and `stat`ed. The web and native payloads
inside those archives are the ones CI published; a local rebuild can differ in
the last bytes.

| Artifact | Binary | Archive |
|---|---:|---:|
| `keel` (thin default) | 74,081,954 B (70.7 MiB) | 49,392,785 B (47.1 MiB) |
| `keel-full` (self-contained) | 145,843,122 B (139.1 MiB) | 121,174,766 B (115.6 MiB) |
| `keel-lite` (SQLite) | 78,890,498 B (75.2 MiB) | 51,416,149 B (49.0 MiB) |
| `keel-pg-18.7.0-darwin-arm64.txz` | — | 71,220,732 B (67.9 MiB) |
| `keel-web-0.9.2.zip` | — | 15,802,813 B (15.1 MiB) |
| `client-arm64.tar.gz` (NSH `.app`, local build) | 42,303,344 B runner | 18,748,161 B (17.9 MiB) |

The download page and release notes round these to 74.1 MB / 49.4 MB,
145.8 MB / 121.2 MB, 78.9 MB / 51.4 MB and 67.9 MB. The separately published
`keel-web-0.9.2.zip` is 15,802,813 B.

The macOS thin archive grows by the embedded NSH client (18.7 MB arm64 /
20.5 MB x86_64), which is the price of a single download that opens a native
window. The published labels make the thin first run about 117.3 MB (49.4 MB
archive + 67.9 MB runtime); `keel-full` remains the single-download offline
option. Non-darwin builds embed a text placeholder instead of the client, so
their archives stay at the previous thin scale.

Archive bytes move slightly with tar timestamps; binary bytes can differ when
a rebuild changes the embedded web/native payload or build metadata, so the
guardrails use MiB-scale limits, not exact equality.

### v0.7.1 history

The earlier v0.7.1 measurement (`b1b52f7c`, before project roots and the
updater) recorded the web-compression change: full binary 139,893,394 B →
129,291,362 B, full archive 104,999,516 B → 104,901,408 B; lite binary
72,993,570 B → 62,272,146 B, lite archive 35,248,259 B → 35,097,308 B; thin
binary 57,513,682 B / archive 33,104,220 B; PostgreSQL runtime 71,220,732 B;
web payload 29,139,808 B raw → 18,632,641 B tar.gz. The compressed web payload
removed ~10.5 MB from every binary. The `.tar.gz` release archives were roughly
unchanged because the old archive gzip already compressed the raw web files
inside the binary; the win is binary size and the default download, not a
second compression of an already-compressed payload.

## Guardrails

`release.yml` fails the build when an archive exceeds:

| Asset class | Limit |
|---|---:|
| default `keel-*` archive | 60 MB |
| `keel-lite-*` archive | 60 MB |
| `keel-full-*` archive | 140 MB |
| `keel-pg-*` runtime archive | 100 MB |

The step prints every artifact size before checking, so a regression is visible
even below the limit. `scripts/binary-size.sh` separately gates Go binary growth
per dependency change; it measures the source variant without release assets.

## Remaining hotspots / next options

- The PostgreSQL runtime is still ~68 MiB compressed (~300 MiB extracted) and
  dominates `keel-full`. It is now optional and verified.
- The web payload is ~15.8 MB (17.8 MiB) compressed and dominates the thin
  binary. Next options: drop duplicate `.gz` sidecars when `.br` exists (the
  server already prefers Brotli), or move the largest wasm chunks behind a
  first-run cache.
- Go code + runtime is ~39 MiB stripped; further gains need dependency audit,
  not packing.
