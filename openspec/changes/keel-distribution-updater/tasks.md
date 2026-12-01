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
- [ ] 1.5 macOS thin/full/lite start+install smoke; Windows compile only.

## 2. App updater

- [ ] 2.1 Extract `internal/selfupdate`: check, notes, download, progress,
      SHA-256, atomic stage/replace, `.app` re-sign/relaunch; CLI uses it.
- [ ] 2.2 Mirror/proxy: `--mirror`, `KEEL_UPDATE_MIRROR`, persisted
      `$KEEL_HOME/update.json`; prefix and `{url}` templates; custom manifest.
- [ ] 2.3 Owner-gated `/v1/update/status|check|apply|progress`; one apply at a
      time; typed errors.
- [ ] 2.4 Settings/About custom UI: version, notes, mirror, check, progress,
      install/relaunch, empty/loading/error/success states.
- [ ] 2.5 NSH-native adapter when `nsh/updater` is available; document the
      fixed-origin limitation and never fake a runtime proxy.
- [ ] 2.6 Tests: URL rewriting, settings persistence, checksum/version, API
      state machine, UI store; macOS smoke.

## 3. Close-out

- [ ] 3.1 Update README/site/RUNBOOK for variant names, mirror setup and the
      macOS-first/Windows-later boundary.
- [ ] 3.2 `openspec validate --all --strict`, full macOS tests, tagged lite
      tests, release build and SHA verification.
- [ ] 3.3 Archive only after sizes, updater smoke and docs are green.
