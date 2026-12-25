# Tasks: keel-distribution-updater

## 1. Runtime packaging

> Delivered by `keel-release-slim` (archived) at `b1b52f7c` + `5bddc223`:
> thin default `keel` 31.6 MB archive, `keel-full` 100 MB, `keel-lite` 33.5 MB,
> PostgreSQL runtime 67.9 MB downloaded on demand, web payload compressed to
> 18.6 MB tar.gz, `-buildvcs=false`, split archives. Exact sizes are in
> `docs/RELEASE.md`.

- [x] 1.1 Split release archives and build lite without `pg.txz`; one binary
      plus README per archive. Evidence: macOS arm64 full archive 100 MB, lite
      34 MB after the first split (before web compression/thin).
- [x] 1.2 Compress the embedded web payload and extract it at runtime; no raw
      web tree in the binary.
- [x] 1.3 Publish a checksummed PostgreSQL runtime asset and implement thin
      first-use download with safe extraction, marker, mirror/proxy support and
      offline `keel-full` fallback.
- [x] 1.4 Record binary/archive sizes and add a release size report; no UPX.
- [x] 1.5 macOS thin/full/lite start+install smoke; Windows compile only.

## 2. App updater

> Evidence: `internal/selfupdate` (variant-aware check/apply, mirror, settings,
> atomic replace, .app re-sign, relaunch), `/v1/settings/update*` owner-gated
> API, Settings → About → 更新 UI, `web/src/data/update-nsh.ts` capability-gated
> NSH adapter, and tests in `internal/selfupdate/*_test.go`,
> `internal/harnessapi/updates_test.go`, `web/src/data/update.test.ts`.
> Integrated branch: thin `keel` 55 MB binary / 32 MB archive, `keel-full`
> 124 MB / 100 MB, `keel-lite` 60 MB / 34 MB (macOS arm64, web+PG assets present).
> Thin start/install and full start/install both reached `/v1/health` 200; lite
> serve reached 200 on SQLite. Mirror precedence and escaped `{url}` are shared
> with the thin PostgreSQL downloader.

- [x] 2.1 Extract `internal/selfupdate`: check, notes, download, progress,
      SHA-256, atomic stage/replace, `.app` re-sign/relaunch; CLI uses it.
- [x] 2.2 Mirror/proxy: `--mirror`, `KEEL_UPDATE_MIRROR`, persisted
      `$KEEL_HOME/update.json`; prefix and `{url}` templates; custom manifest.
- [x] 2.3 Owner-gated `/v1/update/status|check|apply|progress`; one apply at a
      time; typed errors.
- [x] 2.4 Settings/About custom UI: version, notes, mirror, check, progress,
      install/relaunch, empty/loading/error/success states.
- [x] 2.5 NSH-native adapter when `nsh/updater` is available; document the
      fixed-origin limitation and never fake a runtime proxy.
- [x] 2.6 Tests: URL rewriting, settings persistence, checksum/version, API
      state machine, UI store; macOS smoke.

## 3. Close-out

- [x] 3.1 Update README/site/RUNBOOK for variant names, mirror setup and the
      macOS-first/Windows-later boundary.
- [x] 3.2 `openspec validate --all --strict`, full macOS tests, tagged lite
      tests, release build and SHA verification.
      Evidence (2026-12-01): `openspec validate --all --strict` → 62 passed,
      0 failed; CI run `46636179376` at `c83a15cc` success (macOS `go test -race
      -p 1 ./...`, `-tags keel_board_sqlite`, `-tags sqlite`, combined
      `sqlite keel_board_sqlite` lite graph, Windows `go test -p 1 ./...`);
      PI Conformance `46636179358` success; Release `46636179513` success
      (22 assets: thin/full/lite for five platforms, five `keel-pg-18.7.0-*`,
      `keel-web-0.8.0.zip`, `SHA256SUMS.txt`). Asset download/SHA/extract and
      thin/lite smoke are recorded by the independent verification run.
- [x] 3.3 Archive only after sizes, updater smoke and docs are green.
      Evidence (2026-12-01): published sizes verified from the actual archives
      (thin macOS arm64 33,255,514 B, full 105,037,683 B, lite 35,273,896 B,
      PG 71,220,732 B); `SHA256SUMS.txt` 21/21 OK; thin first-run through a
      local mirror reached `/v1/health` 200 with PG 18.7; lite SQLite
      `serve --project` reached 200 with control+tenant files and no PostgreSQL
      process; docs commit `bf7dc556` updated README/site/RUNBOOK/RELEASE to
      v0.8.0, and `pnpm build` reports 37 page pairs, 3330 links and 1457
      citations verified.
