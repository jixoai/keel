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

## Build flags

All release builds use:

```
CGO_ENABLED=0 GOOS=<os> GOARCH=<arch> go build \
  -tags <variant> \
  -buildvcs=false -trimpath -ldflags "-s -w -X main.version=<version>"
```

No UPX or unsafe binary packer. `-tags` is the only difference between the
variants; the web payload is always the same compressed archive.

## Measured sizes (macOS arm64, keel 0.8.0, PG 18.7.0)

Reproduced locally with the real packaged web client (`scripts/package-web.sh`)
and the zonky `darwin-arm64v8` PostgreSQL artifact, including project roots and
the updater. Exact bytes:

| Artifact | Binary | Archive |
|---|---:|---:|
| `keel` (thin default) | 57,800,978 B (55.1 MiB) | 33,255,514 B (31.7 MiB) |
| `keel-full` (self-contained) | 129,578,658 B (123.6 MiB) | 105,037,683 B (100.2 MiB) |
| `keel-lite` (SQLite) | 62,626,002 B (59.7 MiB) | 35,273,896 B (33.6 MiB) |
| `keel-pg-18.7.0-darwin-arm64.txz` | — | 71,220,732 B (67.9 MiB) |
| `keel-web-0.8.0.zip` | — | 18,673,750 B (17.8 MiB) |

The download page and release notes round these to 58 MB / 33.2 MB,
130 MB / 105 MB, 63 MB / 35.2 MB and 67.9 MB. The embedded `web.tar.gz` is
about 18.6 MB; the separately published `keel-web-0.8.0.zip` is 18,673,750 B.
The published labels make the thin first run about 101 MB (33.2 MB archive +
67.9 MB runtime), close to the old self-contained 105 MB archive; exact bytes
above are authoritative. The difference is that the default artifact is
33.2 MB and users with an existing runtime or external PostgreSQL never
download PostgreSQL. `keel-full` remains the single-download offline option.

Binary bytes are stable across rebuilds; archive bytes move slightly with tar
timestamps, so the guardrails use MiB-scale limits, not exact equality.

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
- The web payload is ~18.6 MB (17.8 MiB) compressed and dominates the thin
  binary. Next options: drop duplicate `.gz` sidecars when `.br` exists (the
  server already prefers Brotli), or move the largest wasm chunks behind a
  first-run cache.
- Go code + runtime is ~39 MiB stripped; further gains need dependency audit,
  not packing.
