# Implementation evidence for #434

> Issue: jixoai/keel#434, from the #424/#426 decision record
> (`docs/ci-speed.md`, OpenSpec `keel-ci-speed` tasks 3.3–3.5).
> Branch: `task/keel-ci-impl`; PR: #436.
> Base: `origin/main` @ `3de8f831` (#426; includes #429 nsh 0.10.0). The branch
> was later rebased onto `576ca4d0` (after #439); the workflow content is
> unchanged.

## 1. Web-extras split

- Before: `web-tests (a)` ran the full TUI suite, then the wasm toolchain, the
  board browser gate and the headless mount-count gate in the same job.
- After: `web-extras` runs the toolchain, the board browser gate
  (`--target web src/screens/board/board.web.test.tsx`) and the headless gate
  (`src/screens/conversation.mounts.test.tsx`) in the first wave; each
  `web-tests` shard runs only the full TUI suite. The browser file runs once in
  the browser target (in `web-extras`), and still once in the TUI suite.
- Before run (same branch, old workflow): `49875019735` (PR #436 head
  `f19facd5`, a docs-only task-scope commit; `web-tests (a)` ran the suite and
  both extras in one job).
- After run (same branch, new workflow): `49903943220` (PR #436 head
  `bd2ce208`).
- Before steps (run `49875019735`): wasm toolchain 1.73m, full TUI suite
  21.10m, board browser gate 6.37m, headless mount gate 5.43m.
  `web-tests (a)` 35.0m; run wall 35.0m (0m queue).
- After steps (run `49903943220`):
  `web-extras` 17.00m (board browser gate 8.00m, headless mount gate 7.31m);
  `web-tests (a)` 18.0m (suite 17.62m), `web-tests (b/c)` 19.8/20.9m;
  `gates` 6.4m, `race (a/b/c)` 15.0/15.7/13.9m, `test-windows` 11.2m. Run wall
  21.2m (0.3m queue); the critical path is `web-tests (c)` 20m52s. The shard-a
  produced check: `~/.nsh/target` 4.0G, `~/.nsh/builds` 528K,
  `~/.nsh/nshms` 800K, no `web/target`; `produced=true`.
- Intermediate run `49882729076` (11-job draft before the citations/image
  fold) measured 24.8m to the last job and was cancelled externally at 28.1m
  after its steps had completed; `web-tests (c)` and `race (a)` show
  `cancelled`, so it is not the clean comparison. Its `web-tests (a)` was
  18.57m (suite 18.28m) and `web-extras` 17.00m (toolchain 1.32m, board
  8.03m, headless 7.35m).
- Low-risk offset: `citations` and `image` are now steps in `gates`, not
  separate jobs. The PR graph is 9 jobs (`gates`, `race (a/b/c)`,
  `web-tests (a/b/c)`, `web-extras`, `test-windows`), so two overlapping runs
  fit the 20-job hosted cap. The `citations`/`image` check names are removed;
  no branch protection currently requires them. The image step uses plain
  `docker build` (the old `docker/setup-buildx-action` pulled `moby/buildkit`
  from Docker Hub and the first fold run hit a 429 there; the Dockerfile is a
  standard multi-stage build and does not need it).

## 2. Nightly isolation

- `ci.yml` no longer has a `schedule` trigger or the chaos job.
- `.github/workflows/chaos.yml` owns `chaos-nightly` on its own
  `0 4 * * *` schedule, `workflow_dispatch`, and `chaos-*` concurrency group.
- `ci.yml` keeps the full push-main / pull-request gates; `release.yml` is
  unchanged.

## 3. Cache cleanup (ops action, 2026-12-16)

Before: 30 entries, 10132.8 MiB (9.9 GiB) against the 10 GB quota.

Deleted 18 clearly dead entries (7,060.9 MiB) after confirming the two active
runs (`49872072718` main push, `49875019735` PR baseline) were on
`refs/heads/main` / `refs/pull/436/merge` with nsh 0.10, and therefore did not
need any tag-scoped or old 0.9 shard entry:

- 15 tag-scoped release entries under `refs/heads/refs/tags/v0.18.0`,
  `v0.19.0`, `v0.20.0`, `v0.20.1`, `v0.22.0`:
  `nsh-native-macOS-ARM64-0.9.0-*` (3 × 667.2 MB),
  `nsh-native-windows-Windows-X64-v0.9.0-*` (4 × 943.3–943.9 MB),
  `setup-nsh-macos-arm64@v0.9.0@base` (4 × 99.2 MB),
  `setup-nsh-windows-x86_64@v0.9.0@base` (4 × 127.5–127.6 MB).
  IDs: 12054405418, 12054408863, 12054456050, 12054461814, 12063766698,
  12063770180, 12064020505, 12064028753, 12098629388, 12098636062,
  12099131568, 12099143488, 12113575124, 12113589076, 12244008159.
- 3 shard-suffixed `nsh-web-tests-Linux-0.9.0-<hash>-a/-b/-c` entries
  (126.1 + 126.1 + 125.9 MB). IDs: 12012092507, 12012161345, 12034595086.

After: 12 entries, 3071.9 MiB; no `refs/.../tags/` entry remains.

The `produced=false` save path is corrected from `~/.cargo/targets` (never
written by nsh 0.10) to `~/.nsh/target` plus `~/.nsh/builds`; the check now runs
on every shard-a run so a PR log proves the directories exist, while the save
remains main + cache-miss only. The key now carries an explicit path-set
version, `nsh-web-tests-<os>-0.10.0-ps2-<hash>` (the `ps2` segment): actions/cache
already invalidates on a path-set change, and the key records the same fact so
the pre-#434 0.9 shard entries cannot be restored by a 0.10 runner. The
read-only PR restores and the main-only single writer are unchanged.

## 4. Red path

- Temp branch `task/keel-ci-impl-red` at `ea8be3c9` + `ceb6c55e` changed the
  first browser clipping assertion in
  `web/src/screens/board/board.web.test.tsx` from `toBe(false)` to `toBe(true)`.
  Run `49888847375` (`workflow_dispatch`) recorded `web-extras` **failed** at
  the board browser gate: `expected false to be true`, 11 tests / 10 passed /
  1 failed; the headless gate was skipped. The TUI shards (a) and (b) stayed
  green (the TUI target returns before that browser-only assertion by design);
  (c) was still running when the browser gate failed and the red run was
  cancelled to free the hosted pool. The temp branch and worktree were
  deleted; the PR branch was restored to the implementation commit and re-run
  clean.

## 5. Local gates

- `node scripts/web-tests-shards.mjs --check`: 165 files (a=58, b=55, c=52).
- `node scripts/web-tests-shards.test.mjs`, `node scripts/shard-autogroup.test.mjs`: ok.
- `node scripts/race-shards.mjs --check`: 148 packages (a=49, b=49, c=50).
- `node scripts/race-shards.test.mjs`: ok.
- Workflow YAML parse: `ci.yml`, `chaos.yml` ok.
- `node site/scripts/check-citations.mjs`: 1506 citations, ok.
- `node site/scripts/check-en-cjk.mjs --source`: 38 pages, 0 CJK.
- `git diff --check`: clean.

## 6. Residual risks

- The cache payload is now the real `~/.nsh/target`; its CI size is measured in
  the after run. The save is main-only, so the first main run after merge is the
  first real upload; if the archive is too large for the quota, the save step
  fails visibly rather than poisoning the key.
- The cache key names the NSH version and `web/nsh.lock`/`web/nsh.json`; it does
  not name the Rust toolchain. A cached host binary is framework-only and the
  key still binds the nsh/nshm inputs, but a fresh timing (not claimed here from
  the old 132 MB entries) is required before claiming a build-time saving.
- `citations`/`image` were folded into `gates`: both steps fail the `gates` job
  on a stale citation, EN purity leak, broken site gate test or Docker build
  error. The two check names are gone; a future branch ruleset must require
  `gates` (plus the web/race/windows/web-extras contexts) or an aggregate
  `ci-ok`, not the old names.
- A docs-only path filter with `ci-ok` was not added; it needs a required-check
  design that cannot hide a citations failure on a docs change.
- The final pre-rebase check is run `49903943220` on head `bd2ce208` (21.2m
  wall, 9 jobs green). The earlier 11-job run `49882729076` was cancelled
  externally after its successful steps and is quoted only as the intermediate
  split measurement. The rebased head was re-run after the docs cleanup; its
  run id is in PR #436.

## 7. Docker Hub mirror (#444)

- The implementation-head run `49895623604` failed `gates` and `race (a/b/c)` at
  Initialize containers on all three attempts (20:20, 20:42, 20:50): the runner
  could not pull `postgres:18` from Docker Hub
  (`authentication required - incorrect username or password`,
  `ubuntu-26.04`/`eastus2`). The workflow `services:` image/ports and the
  Dockerfile were unchanged from `main`; the same run's web jobs were green,
  and earlier 19:51/19:56 runs pulled the image normally.
- `ci.yml` (gates, race) and `chaos.yml` now pull
  `public.ecr.aws/docker/library/postgres:18`, the AWS-maintained mirror of the
  same Docker Official Image. Port, healthcheck and credential settings are
  unchanged.
- After the service mirror, the `gates` job reached the folded `docker build`
  but its build stage still pulled `golang:1.27.3` from Docker Hub and failed:
  `429 Too Many Requests: too many failed login attempts for username or IP
  address` (`auth.docker.io`). The Dockerfile build stage now uses
  `public.ecr.aws/docker/library/golang:1.27.3` (the same Docker Official
  Image); the distroless runtime stage (`gcr.io`) is unchanged. This is still
  the #444 reliability fix, not a product image change.
- The mirror-fix implementation run is `49903943220` (head `bd2ce208`,
  pre-rebase): success, all 9 jobs green, 21.2m wall. If `public.ecr.aws` also
  fails to pull, the fallback is `mirror.gcr.io/library/postgres:18`, with both
  failure logs recorded in the PR before any further change.
