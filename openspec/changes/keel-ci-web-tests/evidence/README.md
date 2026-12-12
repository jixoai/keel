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
  stale/renamed path, or to a path outside `web/`; `scripts/web-tests-shards.test.mjs`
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
- The runner restored the tree after both shards: `git status` shows no deleted
  test files and no `.shard-hold-*` directory remains.

## 4. CI proof of the sharded gate

- First sharded PR run: PENDING (both job URLs, wall times, per-shard totals).
- Red path: PENDING (a temporary broken assertion in
  `web/src/data/board.test.ts`, SHAs and the failing run URL).
- Revert / final head: PENDING (both shards green, final head SHA).

## 5. Reproduce locally

```bash
node scripts/web-tests-shards.test.mjs
node scripts/web-tests-shards.mjs --check
node scripts/web-tests-shards.mjs run a
node scripts/web-tests-shards.mjs run b
```

The runner restores the moved files even when the suite fails. If a run is
killed with SIGKILL, the files stay in `.shard-hold-*/`; move them back or
`git checkout -- web/` before re-running (`.shard-hold-*/` is gitignored).
