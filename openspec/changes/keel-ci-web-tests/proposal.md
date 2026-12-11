# Proposal: keel-ci-web-tests

> Issue: jixoai/keel#199 (P1, `track:infra`). Base: `origin/main` @ `b4827cb9`
> (includes #218's zero baseline and #221's PR-trigger dedup). This change only
> adds the missing web/TUI CI gate; no product code changes.

## Why

Issue #199 reports that `.github/workflows/ci.yml` runs `nsh check` and the Go
suites, but never `nsh test`. A pull request can therefore be all green while a
board, chat, settings or TUI behavior regresses: the data/TUI cases added by
#196 (30 `board.test.ts` cases and 16 `board.tui.test.tsx` cases) and the native
fallback cases only ran on developer machines.

The prerequisite work has landed:

- #218 zeroed the TUI baseline: 962 tests, 960 passed, 0 failed, 2 native-only
  skips (`nsh test --target tui`, 20m59s). The two skips are `native-shell` and
  `native-settings` cases that need a real AppKit host; the runner prints them
  as `○ ... skipped`, not as passes.
- #221 restricts the `push` trigger to `main`, so one PR revision produces one
  full workflow run; adding a job does not reintroduce duplicate runs.

Without a CI job, the zero baseline is a local fact, not a merge gate.

## What Changes

- `.github/workflows/ci.yml`: add a `web-tests` job (`ubuntu-latest`,
  `timeout-minutes: 40`) that checks out, installs NSH with
  `native-shell/setup-nsh@v1` pinned to `v0.9.0`, asserts the action's resolved
  `version` output is exactly `0.9.0`, then runs `cd web && nsh test --target
  tui`.
- The job runs the full suite (no path, no `--filter`) and fails closed: no
  allowed-failure list, no retry, no `continue-on-error`.
- The job has no `needs` and is not a dependency of the existing Go jobs; it
  runs in parallel with `test` and `test-windows`, and `image` still depends
  only on `test`.
- `docs/WEBUI.md`: replace the "CI 不运行这些 native 测试 / 跟踪 issue #199"
  paragraph with the wired job, its runtime budget, the skip-visibility rule and
  the 25-minute single-job/shard decision.
- Record the real CI run: wall time, totals, the two skip names and the red-path
  proof (a temporary broken `web/src/data/board.test.ts` assertion) in
  `evidence/`.

## Capabilities

### New Capabilities

(none)

### Modified Capabilities

- `ci`: add the required web/TUI gate, its fail-closed rules, its parallelism
  with the Go gates, the native-skip visibility rule, the 25-minute runtime
  budget and the deterministic two-shard fallback.

## Impact

- `.github/workflows/ci.yml`: one new job; existing jobs, steps, timeouts and
  triggers are unchanged.
- `docs/WEBUI.md`: the CI/test-evidence section.
- `openspec/specs/ci/spec.md` via this change's delta (merged on archive).
- No Go, product, web source, `nsh.json`, `nsh.lock` or release-workflow change.
- Cost: one extra ~20-minute hosted runner per PR/main push; it is the merge
  gate for `web/` behavior, and it runs beside the Go job rather than after it.
