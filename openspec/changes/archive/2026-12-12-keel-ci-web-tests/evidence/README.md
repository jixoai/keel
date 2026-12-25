# Evidence: keel-ci-web-tests (#199)

> Branch: `task/keel-199-ci-web`. The measurements were taken on `9b80c9ec`
> (`e8d7afef`); the branch is rebased onto `f7d69ef3` (#226) before merge, which
> adds no web test files. Everything below is copied
> from the named runs; the raw local log is `local-shards.txt` and the manifest
> checker output is `yaml-parse.txt` / `openspec-validate.txt`.

## 1. The single-job run that selected the shards

- PR run: [`48948528550`](https://github.com/jixoai/keel/actions/runs/48948528550),
  head `e8d7afef`, workflow `CI`.
- `web-tests` job: 2026-12-12T07:44:24Z → 08:17:51Z = **33m27s** of job wall
  time; the `full web/TUI suite` step was 07:44:38Z → 08:17:47Z = **33m09s**.
- Runner totals: **`986 tests: 984 passed, 0 failed, 2 skipped (29m 35s)`**.
  The totals grew from #218's 962/960 because #217 added the board locale cases.
- Skips (both native-only, visible as `○ ... skipped`):
  `web/src/screens/native-shell.test.tsx` and
  `web/src/screens/native-settings.test.tsx`.
- The other PR checks were green (`test`, `test-windows`, `citations`, `image`).

The 25-minute budget in `docs/WEBUI.md` is a job wall-time budget, so this run
selected the two-shard fallback in the spec delta. A shard that merely renames
the job but keeps 33 minutes would not satisfy it.

## 2. The split

- Manifest: `scripts/web-tests-shards.json` — **129** tracked test files,
  `a=64`, `b=65`, no duplicates, union equals `git ls-files`. The split is a
  greedy longest-processing-time assignment by each file's measured runtime in
  run `48948528550` plus a 1s-per-file safety margin; the two shards are
  balanced at ~10.5 minutes of test time each.
- Checker: `node scripts/web-tests-shards.mjs --check` (also run inside both CI
  shard jobs). It fails on a file assigned to no shard, to both shards, to a
  stale/renamed path, or to a path outside `web/`; the manifest's shard names
  must also be exactly `a,b` (the CI matrix), so a third shard cannot silently
  live outside the matrix and a missing matrix shard fails. `scripts/web-tests-shards.test.mjs`
  pins those cases.
- Runner: each shard moves the other shard's test files out of `web/` (into a
  repo-root `.shard-hold-*` directory), then runs the same no-path
  `cd web && nsh test --target tui` invocation as the single-job gate, and
  restores the files in `finally`. The runner verifies the remaining tree
  equals the shard manifest before starting NSH, so a move bug cannot silently
  add or drop a file. `web/kit` is a nested app root; keeping it in place is
  why the shards do not invoke files one by one.
- Both shards keep the fail-closed rules: no `--filter`, no retry, no
  allowed-failure list, no `continue-on-error`; `fail-fast: false` keeps the
  other shard's result visible.
- The jobs restore NSH's Cargo/app build output (`~/.cargo/{registry,git,targets}`,
  `~/.nsh/{nshms,builds}`), which removes the ~14-minute cold build (3m28s app
  module + 10m41s TUI host) on later revisions.

## 3. Local proof

- `node scripts/web-tests-shards.test.mjs` → `web-tests shards self-test: ok`.
- `node scripts/web-tests-shards.mjs --check` → `129 files (a=64, b=65); union
  matches git ls-files and the tree; no duplicates`.
- Full local dry run (`local-shards.txt`, head `e8d7afef`): shard a
  `517 tests: 517 passed, 0 failed, 0 skipped (9m 49s)`; shard b
  `469 tests: 467 passed, 0 failed, 2 skipped (9m 0s)`. The sum is
  986/984/0/2, equal to the single-job run; the two native-only skips are in
  shard b.
- Capture note: `local-shards.txt` was produced from the working tree that
  became `6db1d01c`; at capture time the shard scripts were untracked on top of
  `e8d7afef` (the parent). The committed `6db1d01c` `--check` matches the same
  129-file manifest.
- The runner restored the tree after both shards: `git status` shows no deleted
  test files and no `.shard-hold-*` directory remains.

## 4. CI proof of the sharded gate

- First sharded PR run: [run `48954626640`](https://github.com/jixoai/keel/actions/runs/48954626640)
  at `6db1d01c`.
  - `web-tests (a)`: 08:52:53Z → 09:11:43Z (18m50s job); runner totals
    `SHARD a: 64/129 files, 517 tests: 517 passed, 0 failed, 0 skipped
    (16m 2.0s suite, 18m 31.8s wall)`.
  - `web-tests (b)`: 08:52:53Z → 09:16:30Z (23m37s job); runner totals
    `SHARD b: 65/129 files, 469 tests: 467 passed, 0 failed, 2 skipped
    (19m 52.0s suite, 23m 16.7s wall)`. The two skips are the visible
    native-only cases (`native-settings`, `native-shell`).
  - Sum: 986 tests / 984 passed / 0 failed / 2 skipped, equal to the
    single-job run. Both shard jobs are under the 25-minute budget on a cold
    build cache; this run populated the cache for later revisions.
- Red path: `fc17e7cd` deliberately expected `"red-path-must-fail"` for
  `boardStateLabel("waiting")`. Run `48957379976`: `web-tests (a)` **failed**
  at 09:46:14Z on `web/src/data/board.test.ts › board：七态词表与租约到期按
  ready 呈现` (`expected "等待依赖" to be "red-path-must-fail"`, `error 517
  tests: 516 passed, 1 failed (19m 13s)`); `web-tests (b)` stayed green at
  09:43:25Z. This is the required red path: the gate is not a rename of a
  green-only job.
- Revert / final head: this commit restores the assertion, so the final tree
  contains no break. Its run is the PR head's final `web-tests` pair, recorded
  in PR #223 and its checks; `node scripts/web-tests-shards.mjs --check` passes
  on this tree.

## 5. Reproduce locally

```bash
node scripts/web-tests-shards.test.mjs
node scripts/web-tests-shards.mjs --check
node scripts/web-tests-shards.mjs run a
node scripts/web-tests-shards.mjs run b
```

The runner restores the moved files in a `finally` (suite failure, setup
error, SIGINT/SIGTERM). SIGKILL cannot be caught: the files stay in
`.shard-hold-*/`; move them back first (they are the only copy), and only use
`git checkout -- web/` when you have no uncommitted test changes.
(`.shard-hold-*/` is gitignored.)
