# Tasks: keel-ci-web-tests

> Issue: jixoai/keel#199. Base: `origin/main` @ `f7d69ef3` (#226 merged; #217
> head, #218 baseline, #221 trigger dedup). Branch: `task/keel-199-ci-web`.

## 1. Baseline facts

- [x] 1.1 #218 zeroed the TUI baseline: 962 tests, 960 passed, 0 failed, 2
      native-only skips at `a0df01b1` (20m59s on the baseline machine). At
      `9b80c9ec` the full suite is 986 tests, 984 passed, 0 failed, 2 skipped
      (`48948528550`), because #217 added the board locale cases. Source:
      `openspec/changes/keel-web-test-baseline/evidence/` and the CI log.
- [x] 1.2 The two skips are the native-only cases in
      `web/src/screens/native-shell.test.tsx` and
      `web/src/screens/native-settings.test.tsx`; the runner prints them as
      `○ ... skipped`, not `✓`.
- [x] 1.3 #221 limits `push` to `main`, so adding a job does not add a second
      full run for a PR revision.

## 2. Change

- [x] 2.1 `ci.yml` gains the `web-tests` gate: `ubuntu-latest`,
      `timeout-minutes: 40`, `actions/checkout@v7.0.1`,
      `native-shell/setup-nsh@v1` with `version: v0.9.0`, and an assertion that
      the action's resolved `version` output is exactly `0.9.0`.
- [x] 2.2 Measured single-job run `48948528550` (`e8d7afef`) took 33m27s of job
      wall time (33m09s suite step, 29m35s runner totals), over the 25-minute
      budget, so the gate is a two-shard matrix (`shard: [a, b]`,
      `fail-fast: false`).
- [x] 2.3 `scripts/web-tests-shards.json` assigns every tracked test file under
      `web/` to exactly one shard; `scripts/web-tests-shards.mjs run a|b` moves
      the other shard's files out of `web/`, runs the same no-path
      `nsh test --target tui` invocation, and restores them in `finally`
      (normal failure, setup error, SIGINT/SIGTERM; SIGKILL is documented).
      `--check` compares the union with `git ls-files` and the tree; both shard
      jobs run it before the suite. `scripts/web-tests-shards.test.mjs` pins
      missing/duplicate/stale paths and the totals parser.
- [x] 2.4 Both shards fail closed: no allowed-failure list, no retry, no
      `continue-on-error`; the runner propagates the suite's non-zero exit.
      No `--filter` narrows any invocation.
- [x] 2.5 The shard jobs have no `needs`; `test`/`test-windows` do not depend on
      them and `image` still depends only on `test`. Existing jobs and triggers
      are unchanged. A `~/.cargo/{registry,git,targets}` +
      `~/.nsh/{nshms,builds}` cache removes the ~14-minute cold NSH build from
      later revisions.
- [x] 2.6 `docs/WEBUI.md` records the gate, the pinned NSH version, the runtime
      budget and shard decision, the native-skip distinction and that #199 is
      wired.

## 3. Local proof

- [x] 3.1 `node scripts/web-tests-shards.test.mjs` passes; `--check` reports 129
      tracked test files, `a=64`, `b=65`, no duplicates, union matches
      `git ls-files`.
- [x] 3.2 Local shard dry run on the change tree: shard a `517/517 passed`,
      shard b `469 tests: 467 passed, 2 skipped`; sum 986/984/0/2, equal to the
      single-job run. Raw log in `evidence/local-shards.txt`.
- [x] 3.3 `openspec validate keel-ci-web-tests --strict` is valid.
- [x] 3.4 YAML parse of `ci.yml`: job names before/after differ only by the
      `web-tests` matrix, and no existing job step changed.

## 4. CI proof

- [x] 4.1 First single-job PR run: `web-tests` green at `e8d7afef` (run
      `48948528550`), 33m27s job wall time (33m09s step), totals `986 tests: 984 passed, 0
      failed, 2 skipped (29m 35s)`; skips are `native-shell` and
      `native-settings`. Recorded in `evidence/README.md`.
- [x] 4.2 Red path: `fc17e7cd` changed `boardStateLabel("waiting")` to expect
      `"red-path-must-fail"`; run `48957379976` failed `web-tests (a)`
      (`expected "等待依赖" to be "red-path-must-fail"`, `error 517 tests: 516
      passed, 1 failed`) while `web-tests (b)` stayed green.
- [x] 4.3 Revert the broken assertion in the follow-up commit; the final head
      does not contain the break, and its `web-tests` pair is green (PR checks).
- [x] 4.4 Runtime decision: the measured 29m35s suite / 33m27s job exceeds 25
      minutes, so the suite is two deterministic shards with a union manifest
      and a local dry run (3.1, 3.2); no file may be unassigned or duplicated.
- [x] 4.5 First sharded PR run `48954626640` (`6db1d01c`): `web-tests (a)`
      18m50s, `SHARD a: 517 passed`; `web-tests (b)` 23m37s, `SHARD b: 469
      tests: 467 passed, 2 skipped`; sum 986/984/0/2. Recorded in
      `evidence/README.md`.

## 5. Remaining limits (not this change)

- Native (`--target macos`) acceptance still requires a real AppKit host; the
  TUI gate cannot replace it.
- `nsh test --target web` remains upstream-blocked on NSH 0.9.0
  (`nsh-testing` wasm compile error); this change does not claim web-target
  coverage.
