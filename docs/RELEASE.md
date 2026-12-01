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

`KEEL_DOWNLOAD_MIRROR` (or `KEEL_GH_PROXY`) applies to runtime and `keel update`
downloads:

```bash
# prefix form, e.g. a gh-proxy
KEEL_DOWNLOAD_MIRROR=https://ghproxy.example/ ./keel start

# template form
KEEL_DOWNLOAD_MIRROR='https://mirror.example/fetch?url={url}' ./keel start
```

Only GitHub hosts are rewritten; local/self-hosted URLs pass through unchanged.
The checksum and the archive are both fetched through the configured mirror, so
a mirror is trusted transport — use HTTPS and a mirror you control. The
checksum detects truncation/corruption and a mixed-up asset, not a compromised
mirror or release account. A signed manifest is future work; `keel-full` avoids
the runtime download entirely.

## Build flags

All release builds use:

```
CGO_ENABLED=0 GOOS=<os> GOARCH=<arch> go build \
  -tags <variant> \
  -buildvcs=false -trimpath -ldflags "-s -w -X main.version=<version>"
```

No UPX or unsafe binary packer. `-tags` is the only difference between the
variants; the web payload is always the same compressed archive.

## Measured sizes (macOS arm64, keel 0.7.1, PG 18.7.0)

Reproduced locally with the real packaged web client (`scripts/package-web.sh`)
and the zonky `darwin-arm64v8` PostgreSQL artifact.

| Artifact | Before (raw web tree) | After (web.tar.gz) | Delta |
|---|---:|---:|---:|
| full binary | 139,893,394 B (133.4 MiB) | 129,291,362 B (123.3 MiB) | −10,602,032 B (−7.6%) |
| full archive | 104,999,516 B (100.1 MiB) | 104,901,408 B (100.0 MiB) | −98,108 B (neutral) |
| lite binary | 72,993,570 B (69.6 MiB) | 62,272,146 B (59.4 MiB) | −10,721,424 B (−14.7%) |
| lite archive | 35,248,259 B (33.6 MiB) | 35,097,308 B (33.5 MiB) | −150,951 B (neutral) |
| thin binary (new default) | — | 57,513,682 B (54.8 MiB) | −82,379,712 B vs old full |
| thin archive (new default) | — | 33,104,220 B (31.6 MiB) | −71,895,296 B vs old full archive |
| PostgreSQL runtime asset | — | 71,220,732 B (67.9 MiB) | downloaded only when needed |
| web payload | 29,139,808 B raw | 18,632,641 B tar.gz | −10,507,167 B (−36.1%) |

Binary bytes are stable across rebuilds; archive bytes move slightly with tar
timestamps, so the guardrails use MiB-scale limits, not exact equality.

Integrated branch measurement (project roots + updater; macOS arm64, web+PG
assets present): thin `keel` 57,784,434 B (55.1 MiB) / 33,204,577 B archive;
`keel-full` 129,562,098 B (123.6 MiB) / 105,000,749 B archive; `keel-lite`
62,609,442 B (59.7 MiB) / 35,229,594 B archive; PostgreSQL runtime asset
71,220,732 B. First-run thin total is ~101 MB. The table above records the
earlier `b1b52f7c` measurement (pre-project-roots/updater); use the integrated
numbers for the next release.

The compressed web payload removes ~10.5 MB from every binary. The `.tar.gz`
release archives are roughly unchanged because the old archive gzip already
compressed the raw web files inside the binary; the win is binary size and the
default download, not a second compression of already-compressed payload.

First-run network total for the thin default is about 104.3 MB (33.1 MB archive
+ 71.2 MB PostgreSQL), close to the old self-contained 105.0 MB archive; the
difference is that the default artifact is 31.6 MB and users with an existing
runtime or external PostgreSQL never download PostgreSQL. `keel-full` remains
the single-download offline option.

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
