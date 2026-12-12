# Proposal: keel-ci-web-tests

> Issue: jixoai/keel#199 (P1, `track:infra`). Base: `origin/main` @ `f7d69ef3`
> (includes #217's board locale work, #226's artifact readback, #218's zero
> baseline and #221's PR-trigger dedup). This change only adds the missing web/TUI CI gate; no
> product code changes.

## Why

Issue #199 reports that `.github/workflows/ci.yml` runs `nsh check` and the Go
suites, but never `nsh test`. A pull request can therefore be all green while a
board, chat, settings or TUI behavior regresses: the data/TUI cases added by
#196 (30 `board.test.ts` cases and 16 `board.tui.test.tsx` cases) and the native
fallback cases only ran on developer machines.

The prerequisite work has landed:

- #218 zeroed the TUI baseline (962 tests at that commit), and #217 added the
  board locale cases: at `9b80c9ec` the full suite is 986 tests, 984 passed, 0
  failed, 2 native-only skips. The two skips are `native-shell` and
  `native-settings` cases that need a real AppKit host; the runner prints them
  as `○ ... skipped`, not as passes.
- #221 restricts the `push` trigger to `main`, so one PR revision produces one
  full workflow run; adding a job does not reintroduce duplicate runs.

Without a CI job, the zero baseline is a local fact, not a merge gate.

## What Changes

- `.github/workflows/ci.yml`: add the `web-tests` gate (`ubuntu-latest`,
  `timeout-minutes: 40`) that checks out, installs NSH with
  `native-shell/setup-nsh@v1` pinned to `v0.9.0`, and asserts the action's
  resolved `version` output is exactly `0.9.0`.
- The first single-job run (`e8d7afef`, run 48948528550) measured 33m27s of job
  wall time (33m09s step) and 29m35s in the runner's totals, over the 25-minute
  budget, so the gate is two deterministic shards: `scripts/web-tests-shards.json`
  assigns every tracked test file to exactly one shard, and
  `scripts/web-tests-shards.mjs run a|b` moves the other shard's files out of
  `web/`, runs the same no-path `nsh test --target tui` invocation as the
  single-job gate, and restores them. `--check` (run in both jobs) compares the
  union with `git ls-files`; a missing, duplicated or stale file fails before
  the suite starts. `scripts/web-tests-shards.test.mjs` pins those fail-closed
  cases.
- Both shards fail closed: no allowed-failure list, no retry, no
  `continue-on-error`; the runner propagates the suite's non-zero exit.
  `fail-fast: false` preserves the other shard's result.
- The shard jobs have no `needs` and are not a dependency of the existing Go
  jobs; they run in parallel with `test` and `test-windows`, and `image` still
  depends only on `test`. A Cargo-target cache (`~/.cargo/targets`,
  `~/.cargo/registry`) removes the ~14-minute cold NSH build from later
  revisions.
- `docs/WEBUI.md`: replace the "CI 不运行这些 native 测试 / 跟踪 issue #199"
  paragraph with the wired gate, its runtime budget, the skip-visibility rule and
  the measured shard decision.
- Record the real CI run: wall time, totals, the two skip names, the local shard
  dry run and the red-path proof (a temporary broken
  `web/src/data/board.test.ts` assertion) in `evidence/`.

## Capabilities

### New Capabilities

(none)

### Modified Capabilities

- `ci`: add the required web/TUI gate, its fail-closed rules, its parallelism
  with the Go gates, the native-skip visibility rule, the 25-minute runtime
  budget and the deterministic two-shard fallback that the measured run
  selected.

## Impact

- `.github/workflows/ci.yml`: the `web-tests` job becomes a two-shard matrix;
  existing jobs, steps, timeouts and triggers are unchanged.
- `scripts/web-tests-shards.{json,mjs}`, `scripts/web-tests-shards.test.mjs`:
  the manifest, runner and fail-closed fixtures.
- `docs/WEBUI.md`: the CI/test-evidence section.
- `openspec/specs/ci/spec.md` via this change's delta (merged on archive).
- No Go, product, web source, `nsh.json`, `nsh.lock` or release-workflow change.
- Cost: two hosted runners per PR/main push instead of one (~10.5 minutes of
  tests each, plus a cache-aware build); the Cargo cache removes the ~14-minute
  cold build once a revision has populated it. The gate is the merge gate for
  `web/` behavior and runs beside the Go jobs rather than after them.
