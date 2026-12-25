# Proposal: keel-web-raw-embed

## Why

Owner decided in jixoai/keel#59 that the single `keel` binary embeds the web
client **raw-only**. The release build currently tars the whole NSH web root
into `web.tar.gz`, so 45 assets travel three times as raw + `.gz` + `.br`.
Measured on the same head (`9e4796fb`), the sidecars are 10,671,492 B of a
17,089,846 B embedded archive and buy nothing in a self-hosted binary: the
payload is already one gzip tar, and the runtime static handler serves the raw
file whenever it does not find a sidecar.

The standalone `keel-web-<version>.zip` is a different product: it is the
static-hosting/CDN build and keeps raw + `.gz` + `.br`. Only the embedded
archive changes.

## What Changes

1. **Raw-only embed.** The `web-client` job in
   `.github/workflows/release.yml` tars `webdist/Keel` with
   `--exclude='*.gz' --exclude='*.br'`, keeps every raw file and `index.html`,
   and still writes the payload as `web.tar.gz` (gzip tar, same extraction
   format). The standalone zip is built before the filter and remains
   unchanged.
2. **Release assertion.** Both the `web-client` job and the `release` job
   (including `reuse_run_id`, which skips `web-client`) run
   `scripts/assert-web-payload.sh` on the archive that will be embedded. It
   fails with an explicit `::error::` on any `.gz`/`.br` entry, a missing
   `index.html`, or a raw file count that differs from the packaged source
   tree, so a regression cannot silently ship the 10 MiB or drop a raw file.
3. **Runtime contract.** `cmd/keel/static.go` already falls back to raw when no
   sidecar exists; its documentation is corrected and a unit test pins
   `Accept-Encoding: br, gzip` on a raw-only tree (200, raw body, original
   MIME, no `Content-Encoding`). Sidecar-first behaviour stays for external
   builds that still contain sidecars.
4. **Docs and specs.** `docs/RELEASE.md` records the decision, measured
   binary/zip sizes, the unchanged standalone zip and the explicit non-goals
   (no P1 client `tar.xz`, no P2 on-demand client download, no installer, no
   multi-module split, no NSH/web build change).

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `release-distribution`: the embedded web payload is raw-only; the standalone
  web zip keeps all encodings.
- `runtime-packaging`: the embedded compressed archive excludes sidecar
  members while keeping the same gzip tar extraction contract.

## Impact

- `.github/workflows/release.yml` (`web-client` and `release` jobs)
- `scripts/assert-web-payload.sh` (new)
- `cmd/keel/static.go` (comments only), `cmd/keel/static_test.go`
- `docs/RELEASE.md`, `docs/RUNBOOK.md`, `site/docs/{,zh/}harness/release.md`
- `openspec/specs/{release-distribution,runtime-packaging}/spec.md`
- no web/NSH build change, no `client.zip`/native client change, no runtime
  extraction format change, no installer or module change
