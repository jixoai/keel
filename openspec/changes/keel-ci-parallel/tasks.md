# Tasks: keel-ci-parallel

> Issue: jixoai/keel#212. Base: `main` @ `9044fa53` (`feat(ui): Quiet Workshop`).
> Slices 2 (split the Go job) and 3 (widen the measured shards). Slice 1
> (`keel-ci-dedup`) already removed the duplicate PR run.

## 1. Baseline (measured, not estimated)

- [x] 1.1 PR run `48974028108`: `test` 25m45s (race step 21m24s), `web-tests
      (a)` 18m54s, `web-tests (b)` 20m14s, `test-windows` 11m57s, run wall
      27.2m.
- [x] 1.2 Push run `48976643418`: `test` race step 21m29s, `web-tests (a)`
      23m52.8s wall / 20m22.0s suite, `web-tests (b)` 22m39.7s / 19m15.0s,
      `test-windows` 10m24s.
- [x] 1.3 Per-file suite runtimes parsed from both shard logs of run
      `48976643418` (128 of 129 files report a duration; the native-only
      `src/screens/native-settings.test.tsx` skips and carries the 1s margin).

## 2. Split the Go gate (slice 2)

- [x] 2.1 `gates` job: the existing steps minus `go test -race`, plus
      `timeout-minutes: 20`; keeps the PostgreSQL service for the ~1m
      `go test -tags pgtest` suite.
- [x] 2.2 `race` job: checkout, `setup-go`, `go test -race -p 1 -timeout 30m
      ./...` with the PostgreSQL service; `timeout-minutes: 40`; no
      full-history checkout (only the size gate needs the base tree).
- [x] 2.3 `image` needs `[gates, race]`.
- [x] 2.4 No step is dropped, filtered, retried or marked continue-on-error.

## 3. Widen the web shards (slice 3)

- [x] 3.1 Rebalance `scripts/web-tests-shards.json` to three shards from the
      measured weights (LPT greedy, 1s per file): `a=42`, `b=44`, `c=43` files,
      ~6.3m of test work each.
- [x] 3.2 `SHARD_NAMES = ["a","b","c"]` and `ci.yml` matrix `[a, b, c]`; the
      `--check` cross-check keeps the manifest and the matrix from drifting.
- [x] 3.3 Update `scripts/web-tests-shards.test.mjs` fixtures for the third
      shard (outside-matrix, missing-shard, empty-shard, duplicate, stale,
      traversal and non-test cases).
- [x] 3.4 Self-hosted runners reuse the persistent NSH/Cargo dirs in place;
      hosted runners keep `actions/cache@v4` with the toolchain+lockfile key.

## 4. Proof

- [x] 4.1 Ruby YAML parse of `ci.yml`: jobs `gates, race, web-tests,
      test-windows, image, citations, chaos-nightly`; `image.needs ==
      ["gates","race"]`; `web-tests` matrix `[a,b,c]`.
- [x] 4.2 `node scripts/web-tests-shards.test.mjs` green.
- [x] 4.3 `node scripts/web-tests-shards.mjs --check`: 129 files
      (`a=42`, `b=44`, `c=43`), union equals `git ls-files`, no duplicates.
- [x] 4.4 `openspec validate keel-ci-parallel --strict` green.
- [ ] 4.5 The next PR run's check list MUST show `gates`, `race` and
      `web-tests (c)` with the durations recorded against the estimate below
      (reviewer verifies on the PR; `act` is not available here).

## 5. Expected effect (estimate, to be replaced by the next run)

- Key path before: 27.2m (PR run 48974028108), set by `test` 25m45s and the
  ~23.9m shard.
- Key path after: **~21m**, set by `race` (~21m including setup, now parallel to
  `gates` ~3m) and the three shards (~14m fixed NSH build + ~6.3m tests + ~0.7m
  handoff, serial; the 14m is measured as 23m52.8s shard wall minus 9m28s of
  per-file test execution).
- Correction to this slice's first estimate: three shards do **not** reach
  14-16m. The fixed build is the floor, so the web gate can only approach 14m;
  the 22m40s/23m53s two-shard baseline drops by ~2-3m, not ~8m. The remaining
  lever is sharing one build across shards, not adding shards.
- The shard count stops at three: a fourth shard buys ~2.4m and cannot go below
  the fixed build, which must be removed first (recorded in the `ci` spec).
