# Tasks: keel-ci-release-pools

> Issue: jixoai/keel#212. Base: `main` @ `9044fa53`. Release-chain slice;
> separate from `task/keel-ci-212` (test-time work) because it touches the
> publish path.

## 1. Baseline (measured)

- [x] 1.1 v0.17.0 run `48964530790`: `native-macos` 33m34s total — arm64 0.1m,
      x86_64 14.9m, cargo-xwin install 1.4m, Windows cross-build 15.7m — and
      `release` 3.9m with `build the single keel binary` 2.87m.
- [x] 1.2 No repository runners or variables exist today: `total_count: 0` for
      both `/actions/runners` and `/actions/variables`. Org visibility is
      unavailable (403, needs `admin:org`).

## 2. Runners as variables, fail-open

- [x] 2.1 `WIN_POOL` drives ci `test-windows` and release `native-windows`:
      `runs-on: ${{ fromJSON(vars.WIN_POOL || '["windows-latest"]') }}`.
- [x] 2.2 `MACOS_POOL` drives release `native-macos`:
      `runs-on: ${{ fromJSON(vars.MACOS_POOL || '["macos-15"]') }}`.
- [x] 2.3 Documented defaults live in the workflow comments and
      `docs/RELEASE.md` (`["self-hosted","Windows","X64"]` / `["self-hosted","macOS"]`);
      an unset variable never requests a self-hosted label.
- [x] 2.4 `clean: false` only when `runner.environment == 'self-hosted'`.

## 3. Native split

- [x] 3.1 `native-macos` builds arm64 + x86_64 only; the Windows steps and the
      cargo-xwin install are gone from it.
- [x] 3.2 `native-windows` job on `WIN_POOL` with fixed
      `~/.cache/keel/nsh-target-windows`, hosted `actions/cache` keyed on the
      NSH version, Rust toolchain, arch and `web/nsh.lock`.
- [x] 3.3 `scripts/native-client-package` packs/verifies the archive in pure Go and
      `scripts/package-native-windows.sh` calls it; tests cover the PE
      machine/format, the capability grants, the version gate, the flat
      archive shape and the refusal cases.
- [x] 3.4 `reuse_run_id` still accepts a run without the Windows artifact
      (warns, web fallback), so an older reused run keeps working.

## 4. Parallel Go targets

- [x] 4.1 `version-gate` job: tag points at the checkout and the binary reports
      the tag; its outputs feed every leg.
- [x] 4.2 `go-build` matrix: one target per leg, `fail-fast: false`, no
      continue-on-error, no allowed failure.
- [x] 4.3 Each leg writes `<archive>.sha256` beside its archive and uploads
      both; the Windows leg verifies its PE icon in place.
- [x] 4.4 `release` re-runs `sha256sum -c` for every sidecar, checks every non
      `keel-web` archive has one, then applies the size guardrail, writes
      `SHA256SUMS.txt` and publishes.
- [x] 4.5 No target is built in two legs; the aggregate builds none.

## 5. Proof

- [x] 5.1 Ruby YAML parse: `ci.yml` jobs `test, web-tests, test-windows, image,
      citations, chaos-nightly`; `release.yml` jobs `native-macos,
      native-windows, web-client, version-gate, go-build, release`.
- [x] 5.2 `go test ./scripts/native-client-package/`, `go vet`, `go build ./...`
      green.
- [x] 5.3 Local end-to-end run of the leg script for linux/amd64,
      windows/amd64 and darwin/arm64 against a synthetic web payload and the
      NSH macOS app produced by `nsh package --target macos`; each produced its
      archive and sidecar, and `sha256sum -c` verified them:
      `keel-0.17.0-linux-amd64.tar.gz` 18M
      `6a1d5777c93dfd2a2eaf3578611004c612a8465eaae54233d2e0ae025f8a2c25`,
      `keel-0.17.0-windows-amd64.zip` 19M
      `90b7616ced9c82fb94594982ce6fbc9d4c14706fa139351537dda2b8b32df531` (PE
      icon verification ran in the same leg: 7 sizes, 16..256),
      `keel-0.17.0-darwin-arm64.tar.gz` 37M
      `9406a0650abbdc8982a5bb1e9cb765352a75873eacc03047bee44e80194ed899`.
      The local run wrote the archives under `build/` and `dist/`; both were
      removed afterwards and are not committed.
- [x] 5.4 `bash -n scripts/package-native-windows.sh`.
- [ ] 5.5 A real tag run with the new workflow is required before the next
      release (Owner/release review). The expected numbers are in
      `tasks.md` §6.
- [ ] 5.6 Owner sets `WIN_POOL` / `MACOS_POOL` after registering the runners;
      until then every pool job runs on the hosted fallback.

## 6. Expected effect (estimate unless marked measured)

- Release wall clock before: 42m end to end (v0.16.0 run 48813813774),
  `native-macos` 33m34s measured (v0.17.0).
- `native-macos` after: ~18m expected (arm64 0.1m + x86_64 14.9m measured, plus
  ~2m setup/upload); the 15.7m Windows cross-build is measured to leave.
- `native-windows` after: ~17m expected on a hosted Windows runner (18.4m
  measured for the same cross-build on macOS, minus the cross-compile overhead
  a native host avoids, plus the native-client-package step). On a self-hosted
  Windows pool with a warm `~/.cache/keel/nsh-target-windows`, only the
  incremental relink remains (estimate; no pool exists to measure).
- Go targets: 2.87m serial measured → one parallel step bounded by the slowest
  leg (arm64 builds are usually the slowest; estimate ~1.5m), plus the
  aggregator's checksum pass.
- Overall release: ~42m baseline → ~20m expected (bounded by the macOS job),
  measured only after the first tag run.
