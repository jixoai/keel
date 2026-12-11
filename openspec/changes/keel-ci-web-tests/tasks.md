# Tasks: keel-ci-web-tests

> Issue: jixoai/keel#199. Base: `origin/main` @ `b4827cb9` (#218 baseline,
> #221 trigger dedup). Branch: `task/keel-199-ci-web`.

## 1. Baseline facts

- [x] 1.1 #218 zeroed the TUI baseline: full `nsh test --target tui` reports
      962 tests, 960 passed, 0 failed, 2 native-only skips (20m59s on the
      baseline machine). Source: commit message `a0df01b1` and
      `openspec/changes/keel-web-test-baseline/evidence/`.
- [x] 1.2 The two skips are the native-only cases in
      `web/src/screens/native-shell.test.tsx` and
      `web/src/screens/native-settings.test.tsx`; the runner prints them as
      `○ ... skipped`, not `✓`.
- [x] 1.3 #221 limits `push` to `main`, so adding a job does not add a second
      full run for a PR revision.

## 2. Change

- [x] 2.1 `ci.yml` gains a `web-tests` job: `ubuntu-latest`,
      `timeout-minutes: 40`, `actions/checkout@v7.0.1`,
      `native-shell/setup-nsh@v1` with `version: v0.9.0`, an assertion that the
      action's resolved `version` output is exactly `0.9.0`, then
      `cd web && nsh test --target tui`.
- [x] 2.2 The suite step passes no path and no `--filter`; the job has no
      allowed-failure list, no retry and no `continue-on-error`.
- [x] 2.3 The job has no `needs`; `test`/`test-windows` do not depend on it and
      `image` still depends only on `test`. Existing jobs and triggers are
      unchanged.
- [x] 2.4 `docs/WEBUI.md` records the job, the pinned NSH version, the runtime
      budget, the native-skip distinction and that #199 is wired.

## 3. Local proof

- [x] 3.1 Full local `nsh test --target tui` on the change tree: 962 tests,
      960 passed, 0 failed, 2 native-only skips. Log excerpt in
      `evidence/local-full-tui.txt`.
- [x] 3.2 `openspec validate keel-ci-web-tests --strict` is valid.
- [ ] 3.3 YAML parse of `ci.yml`: job names before/after differ only by the
      added `web-tests`, and no existing job step changed.

## 4. CI proof

- [ ] 4.1 First PR run: `web-tests` green; record the run URL, job wall time,
      totals line and the two skip names in `evidence/README.md`.
- [ ] 4.2 Red path: a temporary commit changes one assertion in
      `web/src/data/board.test.ts`; `web-tests` must fail on that SHA. Record
      the failing run URL and SHA.
- [ ] 4.3 Revert the broken assertion in a follow-up commit; `web-tests` must be
      green on the final head, which does not contain the break.
- [ ] 4.4 Runtime decision: if the job takes at most 25 minutes, keep one job
      and record the decision; if it exceeds 25 minutes, implement two
      deterministic shards with a union/split manifest and a local dry run
      before claiming completion.

## 5. Remaining limits (not this change)

- Native (`--target macos`) acceptance still requires a real AppKit host; the
  TUI gate cannot replace it.
- `nsh test --target web` remains upstream-blocked on NSH 0.9.0
  (`nsh-testing` wasm compile error); this change does not claim web-target
  coverage.
