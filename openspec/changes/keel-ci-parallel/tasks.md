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

## 6. keel-ci-speed slice (issue #376, Owner plan P0 → P2)

Measured baseline and the equivalence proof: `evidence/ci-speed-376.md`.

- [x] 6.1 Baseline: six completed runs (49584616783, 49585336623, 49585627959,
      49585655706, 49581384847, 49586252274); run wall 35.5–45.2m; `race`
      30.0–36.2m is the critical path, `web-tests` 16.0–26.1m, `gates` 4.2–5.4m,
      `test-windows` 10.2–17.4m, `image` 1.2–1.6m and starts only after `race`.
- [x] 6.2 P0-1 `ci.yml` `web-tests`: one cache identity, key
      `nsh-web-tests-<os>-0.9.0-<sha256(web/nsh.lock, web/nsh.json)>` (no
      `-<shard>` suffix; the old suffix stored three 132 MB copies).
- [x] 6.3 P0-2: `actions/cache/restore@v4` + `actions/cache/save@v4` gated on
      `matrix.shard == 'a' && github.ref == 'refs/heads/main' && cache-hit != 'true'`;
      PRs restore only.
- [x] 6.4 P0-3 `release.yml` `native-macos`/`native-windows`: restore-only on a
      tag (`!startsWith(github.ref, 'refs/tags/')`); tag-scoped duplicates were
      6.90 GB of the 10.41 GB quota.
- [x] 6.5 P2 `ci.yml` `race`: three groups (`a`,`b`,`c`), each own PostgreSQL
      service (created per job, so each group gets a fresh `runtime` database), `-p 1` kept;
      `scripts/race-shards.json` balanced by measured durations
      (now 575.8/575.8/574.8s ≈ 9.6m each after regenerating for the rebased
      main), `scripts/race-shards.mjs --check` proves the union against
      `go list ./...` (146 packages, a=48/b=49/c=49, including
      `internal/webpush`).
- [x] 6.6 Equivalence proof: 36 DSN-using packages at the shipped manifest
      (a=12 / b=10 / c=14), baseline in one database vs split across three
      fresh databases; `OUTCOME DIFFS 0`, `split FAILs []`.
- [x] 6.7 `ci.yml` `image` no longer `needs [gates, race]`: it builds `keel:ci`
      only and consumed no artifact or output, so it ran at 33.8–43.8m queue
      just to add 1.2–1.6m at the end of the run.
- [x] 6.8 P3 `scripts/ci-timings.mjs` (new): per-job queue/duration/steps plus
      the critical path from one command.
- [x] 6.9 P1-4 deferred with evidence: a warm host binary makes the 10m09s TUI
      build 0.4s, but nsh's "built already" trust could not be cited as
      hash-keyed; a stale host would be false green, so the binary is not
      cached or handed off. `web/nsh.json` is added to the cache key.
- [x] 6.10 Validation: `actionlint` clean on both workflows; Ruby YAML parse;
      `node scripts/race-shards.test.mjs` and `--check`;
      `node scripts/web-tests-shards.test.mjs` and `--check` (158 files);
      `openspec validate keel-ci-parallel --strict`.
- [x] 6.11 First PR run (49618415013, head 1e52c71f): green. `race (a)` 13.4m,
      `race (b)` 13.7m, `race (c)` 13.7m (pre-rebase weights
      567.0/565.0/566.0s; shipped 575.8/575.8/574.8s + ~4m setup/compile); `image` started at 0.1m (was queued 33.8–43.8m);
      run wall 23.1m (was 35.5–45.2m). That run was the pre-rebase head.
      6.16 records the delivered head's own number.
- [x] 6.16 Delivered head (05ad827e, run 49643782327, green): run wall
      **23.1m**, `web-tests (a)` **22.7m**, (b) 22.3m, (c) 20.4m; race
      (a) 10.5m, (b) 12.8m, (c) 13.9m. An earlier green head `aa3c877b`
      (run 49631692828) measured **26m46s** with `web-tests (a)` 26.4m — over
      the one-job split trigger — so the spec's budget text says the 25m
      number is the one-job trigger and requires the sharded gate's measured
      wall time to be reported per run. Next lever stays the per-shard NSH
      host build (P1-4, deferred with evidence).
- [x] 6.18 Review B axis (stale numbers): `docs/workflow.md` row 376 updated
      to shipped weights/counts; DSN package counts recomputed from the
      shipped manifest (a=12 / b=10 / c=14 = 36) with the command recorded in
      evidence; delivered-head numbers/run id updated to the green final head
      05ad827e / 49643782327 after it completed.
- [x] 6.17 Review P1 (A axis): the cache save ran BEFORE the suite, so a
      prefix restore uploaded pre-build bytes under the primary key and a
      total miss failed the job. Moved after the build in `ci.yml` (and both
      release jobs) and gated on an explicit `produced` existence check.
- [x] 6.12 4-way split measured (7.08m weight) but not taken: at 3-way the race
      lane ends by 16.3m, already under the web shards (~23.1m final head, 26.4m at aa3c877b), so a fourth
      runner per PR buys no wall clock. Recorded in evidence §7.
- [x] 6.14 **Recurrence guard (learned the hard way):** the first #392 run went
      red on all three race groups with
      `race-shards: not assigned to any group: github.com/jixoai/keel/internal/webpush`.
      Cause: the guard is correct — CI checks out the PR *merge* ref, and
      `origin/main` had advanced three commits (#379/#380/#377) while this
      branch predated them, so `internal/webpush` existed in the merge tree but
      not in the branch tree. Fixed by rebasing onto `origin/main` and
      regenerating. To make the rule mechanical rather than remembered:
      `--generate` is now the only writer of the manifest (LPT over
      `scripts/race-shards-weights.json`, byte-stable output), the failure names
      `node scripts/race-shards.mjs --generate`, and the script header plus
      `docs/WEBUI.md` state that adding a Go package requires regeneration.
- [x] 6.15 Web shard manifest gets a writer too (#376 follow-up): three PRs
      (#377/#388 among them) hand-merged `scripts/web-tests-shards.json` in
      sequence because it had `--check` and `run` but no `--generate`. The
      command is **additive**: it keeps every existing assignment (verified
      56/55/51 in and out, membership set-identical), drops only stale paths,
      appends new files to the shard with the fewest files, and writes `basis`
      back verbatim so a complete manifest regenerates byte-identically.
      Rebalancing stays a deliberate reviewed edit (the split is
      duration-balanced from runtimes that are not a machine-readable file).
- [x] 6.13 Runner occupancy: `gh api .../actions/runners` → `total_count: 0`;
      every job is GitHub-hosted (`ubuntu-latest`/`windows-latest`, distinct
      `runner_name`), so local self-hosted contention is not in this path.

## 7. Issue #400: undeclared shard entries auto-place

The friction that motivated this slice: `internal/webpush` (from #380) red #392
and `internal/fetchurl` (from #393) red #399, both because a branch cut from an
older `main` met a sibling branch's package that the static manifest had no
group for (`race-shards: not assigned to any group: …`).
6.14 made `--generate` the only writer; 7.1-7.5 remove the regeneration
requirement for a *new* entry while keeping every proof.

- [x] 7.1 `scripts/shard-autogroup.mjs` (new): the rule in one place —
      digest = sha256 of the UTF-8 path; weights from the declared baseline
      only (`cap = max(load) + 1`, `weight = cap - load`, tenths divided by
      gcd); `x = digest mod sum(weight)` walked over sorted group names to the
      first cumulative bound above `x`; plus `REGENERATE_COMMAND` and the
      failure block that always ends with it.
- [x] 7.2 `scripts/race-shards.mjs`: `resolveGroups` = declared + auto, a
      declared package outside `go list ./...` still errors, `--check`,
      `--diff`, `--print` and `run` all use the effective split, and
      `--generate` records it. Weights unchanged (`-p 1`, own PG, `-race`).
- [x] 7.3 `scripts/web-tests-shards.mjs`: the same rule on `web/`-relative
      paths with declared file counts as the baseline load; `--check` and `run`
      share `checkManifest`, `--generate` stays additive and byte-stable.
- [x] 7.4 Fixtures: `scripts/shard-autogroup.test.mjs` pins the arithmetic
      (fixed digests; equal and skewed baselines), the ordered-pair sweep
      (200 synthetic entries, all 79,600 ordered pairs, zero moves), the
      add-only property, 3-run and shuffled determinism, and the failure text.
      `scripts/race-shards.test.mjs` adds the real
      `internal/webpush`/`internal/fetchurl` regression (pinned groups c/b and
      pinned digests; each alone lands in the same group as together, in
      either input order), 3-run reversal stability, and the `--check`
      failure text. `scripts/web-tests-shards.test.mjs` adds the unknown-file
      fixture (3 runs, shuffled), add-only regeneration and the failure text.
- [x] 7.5 Effect: a branch whose manifest is one commit behind no longer reds
      on a sibling's package. The new package is printed with its digest and
      group and runs under the same `-race -p 1` lane; the manifest catches up
      on the next `--generate` without moving a declared member.
- [x] 7.6 Gates: `node scripts/shard-autogroup.test.mjs`,
      `node scripts/race-shards.test.mjs`,
      `node scripts/web-tests-shards.test.mjs`,
      `node scripts/race-shards.mjs --check`,
      `node scripts/web-tests-shards.mjs --check`,
      `node scripts/race-shards.mjs --diff`,
      `openspec validate keel-ci-parallel --strict`, `go build ./...`,
      `node site/scripts/check-citations.mjs`.
- [x] 7.7 Review P0 (first CI run 49691978231): all three race jobs went red on
      my own fixture — `a missing go binary fails the check: 0 !== 1`. The
      fixture trimmed `PATH`, which passed locally because `go` lives at
      `/Users/admin/sdk/go/bin`, but the runner resolved `go` through its own
      GOROOT/absolute link and the check exited 0. Fixed by adding a real seam
      (`KEEL_GO_BIN`, unset in CI) that the script honours for both `go list`
      and `go test`, with an unmistakable path (`/nonexistent/...`) and a
      positive control (the same CLI passes with the real toolchain, and with
      `KEEL_GO_BIN=go`). The failure now names the binary, the command and
      `KEEL_GO_BIN`, and ends with the regenerate command. Assertion unchanged
      at exit 1: the failure mode is real, not weakened.
- [x] 7.8 Review P1 (sibling dependence): the first rule re-balanced a
      running load after each placement, so an unknown entry's group depended
      on which other unknowns existed (reviewer sweep: 435 of 870 ordered
      pairs moved; pre-#400 manifest, `fetchurl` alone -> b, with `webpush`
      -> c). Fixed by making placement a pure function of the entry plus the
      DECLARED baseline: `placementWeights` computes `cap = max(declared
      load) + 1`, `weight = cap - load` (tenths, gcd-reduced) once, and
      `placeDigest` maps `digest mod sum(weight)` through the cumulative
      bounds over sorted group names. No state between entries. Evidence:
      sweep over 200 synthetic entries, all 79,600 ordered pairs, 0 moves;
      `webpush -> c`, `fetchurl -> b` alone, together and reversed, at the
      shipped weights; the spec requirement now states the rule and a
      scenario for the sweep.
