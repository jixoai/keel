# Tasks: keel-release-slim

## 1. Compressed web payload

- [x] 1.1 Package the web tree as `cmd/keel/assets/web.tar.gz` in release.yml and
      embed it instead of `assets/web/`; extract via gzip+tar in
      `ensureRuntime`/`ensureWebRuntime`.
      Evidence: `cmd/keel/bundle.go` (`extractWebPayload`, `ensureEmbeddedWeb`);
      `.github/workflows/release.yml` (build the web client).
- [x] 1.2 Keep source builds working with the placeholder and replace
      `copyEmbeddedDir`.
      Evidence: `go build ./cmd/keel`, `go test ./cmd/keel` pass with only
      `cmd/keel/assets/README.txt`; `copyEmbeddedDir` removed.
- [x] 1.3 Track the archive and PostgreSQL tree as ignored build assets.
      Evidence: `.gitignore` (`assets/web.tar.gz`, `pgassets/`).

## 2. Thin default and self-contained full

- [x] 2.1 Add `keel_thin` / `keel_pg_embedded` / `keel_lite` variants with one
      `buildVariant` per tag; thin downloads, full embeds, lite refuses.
      Evidence: `cmd/keel/runtime_variant*.go`, `pg_embedded*.go`.
- [x] 2.2 Download the PostgreSQL asset from the matching release, verify
      SHA-256, extract under `$KEEL_HOME/runtime/<version>/pg`, and write a
      `.pg-ready` marker; stream to a temp file with a 256 MiB cap.
      Evidence: `downloadPGRuntime`/`downloadPGRuntimeFrom`,
      `TestDownloadPGRuntimeFromVerifiesAndExtracts`,
      `TestDownloadPGRuntimeFromRejectsChecksum`.
- [x] 2.3 Reuse one download/URL-rewrite helper for update and runtime, with
      `KEEL_DOWNLOAD_MIRROR` / `KEEL_GH_PROXY` prefix or `{url}` template.
      Evidence: `cmd/keel/download.go`, `TestRewriteDownloadURL`.
- [x] 2.4 Publish `keel-pg-<pg>-<os>-<arch>.txz` and all three archives from
      release.yml; keep apply/update on the same variant.
      Evidence: `.github/workflows/release.yml`, `updateAssetNameFor`,
      `TestUpdateAssetNameForVariant`, `TestExtractUpdateBinaryUsesVariantName`.

## 3. Behavior and guards

- [x] 3.1 `keel start`/`keel db start`/`keel admin` prepare the runtime for thin
      and full, and report lite/source behavior without claiming a database.
      Evidence: `start.go`, `db.go` (`devDB.ensure`), `TestEnsureRuntimeExtractsEmbeddedWeb`.
- [x] 3.2 `keel install` accepts thin and full, rejects lite/source; Windows
      install does not download PostgreSQL during registration.
      Evidence: `cmd/keel/install.go`, `hasInstallableAssets`.
- [x] 3.3 Release size report + guardrails.
      Evidence: `.github/workflows/release.yml` size step; `docs/RELEASE.md`.

## 4. Verification

- [x] 4.1 `go test ./cmd/keel`, `go test -tags keel_thin ./cmd/keel`,
      `go test -tags "sqlite keel_board_sqlite keel_lite" ./cmd/keel` all pass.
- [x] 4.2 macOS arm64: full binary `start` answers `/v1/health` and `/` (200);
      `install` generates a signed `Keel.app` with pg/web resources in an
      isolated HOME.
- [x] 4.3 Windows/amd64 cross-compiles for source, thin, lite and full tags.
- [x] 4.4 macOS arm64 sizes measured (keel 0.7.1, PG 18.7.0):
      full 139,893,394 -> 129,291,362 B; lite 72,993,570 -> 62,272,146 B;
      thin 57,513,682 B; thin archive 33,104,220 B; PG asset 71,220,732 B.
