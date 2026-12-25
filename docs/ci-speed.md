# CI speed, runner queues, and fork-run approval (#424)

> Status: decision record + implementation record. Audit base: `origin/main` @
> `e510867e` (nsh 0.10.0); the audit timing data was collected at `6079eaf9` on
> 2026-12-16. The implemented state is recorded in §0.2 and
> `openspec/changes/keel-ci-speed/evidence/impl-434.md` (pre-rebase
> implementation run `49903943220`, 21.2m wall).
> Companion change: `openspec/changes/keel-ci-speed/`.
> Scope: audit the pre-#434 critical path, the runner-queue and fork-approval
> decisions, and the implemented reductions (web-extras, `chaos.yml`, cache
> cleanup/save path, and the #444 image mirrors).

## 0. 结论（给 Owner）

- **当前看到的排队不是 Linux 容量，而是 `test-windows` 指到了一个 public repo
  用不了的 self-hosted runner 组。** 2026-12-16T15:29Z 时三个 CI run 的 Linux job
  全部 success，只有 `test-windows` 分别排队 1h16m、1h50m、3h27m；四个 Windows
  runner 在线，但都在只允许 private repo 的 `Default` 组；允许 public repo 的
  `Pub` 组没有选 `jixoai/keel`，且组里只有一个 macOS runner。Owner 已在 15:44Z
  删除 `WIN_POOL`/`MACOS_POOL`，Release 已回到 hosted；旧 queued runs 需
  cancel/rerun（见 §0.1）。
- **修法不需要 queued-fallback。** 当前用 hosted `windows-latest` 即可解除排队。
  重新启用 self-hosted 不是 ops-only：必须先有 `all_external_contributors`、
  workflow diff 强制 review 和 ephemeral/JIT（或等价隔离）；`runs-on` 的 fork
  expression 只是路由，不是安全边界（§4.3）。
- **修完 Windows 后，pre-#434 的关键路径是 `web-tests (a)`：** 它把 full TUI suite 和
  headless mount-count（3.5–5.4m）、board browser geometry（6.5m）、wasm toolchain
  （1.8m）串在同一个 job，实测 26.6–34.8m；同轮 b/c 为 17.3–24.4m，串行附加门本身
  占 5.4–11.8m。**#434 已把两个 one-file gate 移到并行的 `web-extras` job**；9-job
  implementation run `49903943220` 墙钟 21.2m，关键路径是 `web-tests (c)` 20m52s，不再是
  shard a。
- **Nightly 曾跑全量 CI（#434 已修）。** pre-#434 的 `schedule` 会执行除 chaos 外的
  全部 10 个 job；它占住 main 的 concurrency group，main push 只能排队（run
  `49014898679` 占 23.3m；run `49827129030` 在 20.9m 后被 main push 顶掉，一个 job
  都没起）。#434 把 nightly 移到 `chaos.yml`，`ci.yml` 不再有 `schedule`。
- **GitHub Actions 没有原生 hosted → self-hosted 排队回退。** 不建议 probe + dispatch：
  `GITHUB_TOKEN` 配 `actions: write`（`workflow_dispatch`）/`contents: write`
  （`repository_dispatch`）确实能建新的 run，所以阻塞不在鉴权，而在：已排队 job 的
  `runs-on` 已求值、重复 run、check 名称歧义、24h queue、以及一个必须被信任的
  dispatch workflow。若 Linux 以后也排队，优先升级 Team（60 concurrent），或只对
  受信任事件静态路由到 self-hosted **x64**；linux-arm64 只做附加覆盖，不能静默替换
  x86_64。
- **外部 PR：** 仓库当前是 `first_time_contributors`，建议改为
  `all_external_contributors`；fork PR 只读 token / 无 secret；同时补 main/tag 保护、
  `release` environment 和 CODEOWNERS。

## 0.1 Ops update (2026-12-16T15:44Z)

- The Owner deleted the repository variables `WIN_POOL` and `MACOS_POOL`;
  `GET /repos/jixoai/keel/actions/variables` now returns `total_count: 0`.
- The Release workflow rerun used `macos-15` / `windows-latest`; the
  self-hosted pools are no longer selected.
- Stale queued runs from the old pool still need cancel/rerun:
  `49809950784` (main #421), `49816770563` (PR v0.22.0), `49791858991`
  (PR #421), and `49835737185` (#426). #426's stale run was cancelled as part
  of this fix; the other three belong to their lanes.
- Re-enabling a self-hosted pool for this public repository is not ops-only.
  It requires the `all_external_contributors` approval policy, required
  workflow-diff review (CODEOWNERS), runner-group access (the `Pub` group must
  include this repository), and ideally ephemeral/JIT runners; the §4.3
  `runs-on` expression is routing, not a security boundary.

## 0.2 Implementation update (#434)

The web-extras, nightly and cache items from §3.2–§3.4 were implemented on top
of `3de8f831` (#426 + #429 nsh 0.10.0); the full before/after run ids and the
red-path evidence live in
`openspec/changes/keel-ci-speed/evidence/impl-434.md`.

- `web-tests (a)` now runs the full TUI suite only. A new `web-extras` job runs
  the wasm toolchain, the board browser geometry gate and the headless
  mount-count gate in the first wave, beside the three shards. The browser
  target still runs `board.web.test.tsx` exactly once; the TUI suite still
  covers it in shard a. The extras job restores the same NSH cache identity
  read-only and is fail-closed.
- The nightly chaos soak moved to `.github/workflows/chaos.yml` with its own
  `0 4 * * *` schedule and `chaos-*` concurrency group. `ci.yml` no longer has
  a `schedule` trigger, so the 04:00 run cannot execute or displace the
  pull-request gates; main pushes keep the full gates and `release.yml` is
  untouched.
- Cache cleanup (ops): 18 dead entries were deleted after confirming no active
  run needed them — 15 tag-scoped release entries from v0.18.0–v0.22.0
  (6,682.7 MiB) and the three `nsh-web-tests-*-a/-b/-c` 0.9 shard entries
  (378.2 MiB). The repository went from 30 entries / 9.9 GiB to 12 entries /
  3.0 GiB, and no tag-scoped entry remains.
- The `produced=false` save path was wrong: nsh 0.10 writes the generated
  workspace's Cargo target to `~/.nsh/target`, not `~/.cargo/targets`. The
  restore/save path now lists `~/.nsh/target` with `~/.nsh/{nshms,builds}`;
  the existence check runs on every shard-a run (so a PR log proves the
  directories exist) while the save stays main + cache-miss only. The PR
  shard-a check measured `~/.nsh/target` at 4.0G uncompressed (plus 528K
  `builds` and 800K `nshms`); the first real upload is the first main run after
  merge, and its compressed size/quota effect is not claimed here.
- `citations` and `image` were folded into `gates` (the §3.4 low-risk offset):
  after #434 the PR graph was 9 jobs (`gates`, `race (a/b/c)`, `web-tests
  (a/b/c)`, `web-extras`, `test-windows`); #445 adds the parallel `kit` job
  (web/kit check + suite, Apple check, preview-boundary package), so the
  current graph is 10 jobs and two overlapping runs exactly fill the 20-job
  hosted cap with no headroom. The gates job grows by ~1.5–2m, still far below
  the web lane. The
  `citations`/`image` check names are gone; no branch protection currently
  requires them. The docs-only `ci-ok` filter remains in the backlog (§6,
  `keel-ci-speed` task 3.7) because it needs a required-check design that
  cannot hide a citations failure on a docs change.
- Docker Hub anonymous pulls failed intermittently on hosted runners
  (`gates`/`race` could not pull `postgres:18`; three attempts at 20:20, 20:42
  and 20:50 all stopped at Initialize containers). The `gates`/`race` services
  and `chaos.yml` now use `public.ecr.aws/docker/library/postgres:18`, and the
  Dockerfile build stage uses
  `public.ecr.aws/docker/library/golang:1.27.3`; both are the AWS-maintained
  mirrors of the same Docker Official Images. The distroless runtime stage,
  ports, healthchecks and credentials are unchanged. This is the first landing
  item for #444.

---

## 1. What CI runs today

### 1.1 Triggers and concurrency

`.github/workflows/ci.yml`:

- `push: branches: [main]` (a PR branch is covered once by `pull_request`; #212).
- `pull_request` (all branches, including forks).
- `workflow_dispatch`.
- No `schedule` trigger since #434: the 04:00 nightly is `chaos.yml`'s
  `schedule: 0 4 * * *`.
- Workflow-level concurrency `ci-CI-${{ github.ref }}`; `cancel-in-progress` is
  true only for `pull_request`. Push to main is uncancellable; the chaos
  workflow has its own `chaos-*` group.

Before #434, one `schedule` event executed **every job without an `if:`**, not
only `chaos-nightly` (the `if:` was on the chaos job alone). That is measured:
run `49014898679` held `ci-CI-refs/heads/main` for 23.3m, and run `49827129030`
(2026-12-16 15:01Z) was displaced with zero jobs after 20.9m. `chaos.yml` now
owns the schedule and cannot run or displace the CI gates.

### 1.2 Job graph

| Job | Runner | Typical duration (recent) | Notes |
|---|---|---:|---|
| `gates` | `ubuntu-latest` | 6.4m in run `49903943220` (4.2–5.7m before #434) | 20 static gates, `nsh check`, pgtest, binary-size gate; since #434 also site citations and the `keel:ci` image |
| `race (a/b/c)` | `ubuntu-latest` | 13.9–15.7m in run `49903943220` | 3 package groups, own PostgreSQL service each |
| `web-tests (a/b/c)` | `ubuntu-latest` | 18.0–20.9m in run `49903943220` (17.3–34.8m pre-#434) | full TUI suite; before #434 shard a also ran the extras |
| `web-extras` | `ubuntu-latest` | 17.0m in run `49903943220` | moved browser/headless gates; started with the shards |
| `test-windows` | `fromJSON(vars.WIN_POOL \|\| '["windows-latest"]')` | 11.2m in run `49903943220` | queued until the 15:44Z variable deletion; now hosted (see §0.1) |
| `image` | `ubuntu-latest` | 1.0–1.7m historically | folded into `gates` by #434; `docker build -t keel:ci .` with no push/artifact |
| `citations` | `ubuntu-latest` | 0.2–0.4m historically | folded into `gates` by #434; site path:line lock, EN purity, gate tests |
| `chaos-nightly` | `ubuntu-latest` | 10m work (schedule/dispatch only) | skipped on PR/push; since #434 it runs from `chaos.yml`, not this workflow |

Ten jobs run per PR/main revision (chaos is in `chaos.yml`): #445 adds the
parallel `kit` job to #434's nine-job graph (before #434 the count was also
ten, and the first #434 draft had eleven before the citations/image fold). The
org is on the **Free** plan: GitHub's published concurrency table is
20 concurrent GitHub-hosted jobs (per plan) and 5 macOS; two overlapping 10-job
CI runs exactly fill the 20-job cap with no headroom, while two 11-job runs
saturated the pool (observed on 2026-12-16:
the #434 after run queued 2–10.7m behind two other 11-job PR runs). The table is
for GitHub-hosted runners; self-hosted jobs are bounded by the runners you
register.

### 1.3 Runner selection

- Linux jobs are hard-coded `ubuntu-latest`; there is no Linux pool variable.
- `test-windows`: `runs-on: ${{ fromJSON(vars.WIN_POOL || '["windows-latest"]') }}`.
  The repo variable was `["self-hosted","Windows","X64"]` until
  2026-12-16T15:44Z; it is now deleted, so the expression resolves to
  `["windows-latest"]`.
- `release.yml` native macOS: `fromJSON(vars.MACOS_POOL || '["macos-15"]')`;
  the variable was `["self-hosted","macOS","ARM64"]` until 15:44Z and is now
  deleted, so the job uses `macos-15`.
- `release.yml` native Windows: same `WIN_POOL` variable; it is now deleted,
  so the job uses `windows-latest`.

This design was introduced in #212/#239 to make the runner pool a repository
variable rather than a fixed label. Its failure mode was §3.1: when the
variable was set, the selected runner group was not reachable by this public
repository. The variables are now deleted (15:44Z), so the hosted fallback is
the active path.

### 1.4 Deterministic sharding

- `scripts/web-tests-shards.mjs` + `scripts/web-tests-shards.json`: three
  deterministic shards; the job moves the other shards' files out of `web/` and
  runs the same no-path `nsh test --target tui`. `--check` proves the union
  equals every tracked `web/*.test.ts(x)` file.
- `scripts/race-shards.mjs` + `scripts/race-shards.json` (+
  `race-shards-weights.json`): three package groups, `-p 1`, `-race`, own
  PostgreSQL per job. `scripts/shard-autogroup.mjs` places a package a branch
  added without editing the manifest; `--check`/`--diff` prove the effective
  split.

## 2. Measured critical path

All durations are job wall time from `gh run view <id> --json jobs` and
`node scripts/ci-timings.mjs <id>`; queue is measured from run creation to job
start and is not part of the job duration.

### 2.1 Recent runs

| Run | Event / head | Wall | Queue | Critical job (end) | Longest step |
|---|---|---:|---:|---|---|
| [49783235713](https://github.com/jixoai/keel/actions/runs/49783235713) | main `ccb5bf68` | **21.6m** | 0.1m | `web-tests (a)` 21.1m end 21.5m | suite c 18.72m |
| [49776344754](https://github.com/jixoai/keel/actions/runs/49776344754) | PR #416 (issue #159) `7c77528e` | 37.8m | 0.1–11.9m | `web-tests (a)` 26.6m end 37.8m | suite b 21.77m |
| [49780187646](https://github.com/jixoai/keel/actions/runs/49780187646) | PR #417 (issue #309) `a4371f5e` | 30.9m | 0.3–3.2m | `web-tests (a)` 27.6m end 30.8m | suite c 23.37m |
| [49786017924](https://github.com/jixoai/keel/actions/runs/49786017924) | main `5936b19b` (#417 merge) | **40.8m** | 6.0m | `web-tests (a)` 34.8m end 40.8m | suite c 24.08m |
| [49764804652](https://github.com/jixoai/keel/actions/runs/49764804652) | main `75216b2b` | 45.9m | 23.7m (all jobs) | `web-tests (a)` 22.2m end 45.9m | suite c 20.32m |
| [49778317969](https://github.com/jixoai/keel/actions/runs/49778317969) | PR #420 (issue #418) `ba8066a6` | 35.3m | 0.3–9.0m | `web-tests (a)` 26.3m end 35.3m | suite c 23.13m |

The #392 baseline is reproducible: run `49783235713` is 21.6m with the race
lane at 9.3–13.8m and shard a at 21.1m. The runs above 30m are not a regression
of #392's split; they are (a) queue, (b) the extra one-file gates added to shard
a by #309, and (c) the post-#309 cache miss.

### 2.2 Where shard a spends its time

`49786017924` (the #417/#309 merge, a cold cache) is the clearest breakdown:

| `web-tests (a)` step | Duration |
|---|---:|
| web test toolchain (shard a) | 1.78m |
| full web/TUI suite (shard a) | 20.95m |
| board browser geometry gate (shard a) | 6.53m |
| headless mount-count gate (shard a) | 5.23m |
| total job | **34.80m** |

For comparison, the same run's `web-tests (b)` was 19.13m and `web-tests (c)`
24.40m; the `full web/TUI suite` steps were 18.83m and 24.08m. The extras are
two one-file gates, and each pays a full target build after the shard suite
finishes; they are serialized on the critical path.

`49776344754` (before the board browser gate existed) shows the same shape:
suite a 20.87m + headless 5.38m = 26.55m, while b was 22.05m and c 21.22m.

### 2.3 Queue data (2026-12-16T15:29Z)

| Run | Event | What completed | What queued |
|---|---|---|---|
| [49809950784](https://github.com/jixoai/keel/actions/runs/49809950784) | main #421 `f2409a57` | all 9 Linux jobs success | `test-windows` queued since 13:39Z (1h50m) |
| [49816770563](https://github.com/jixoai/keel/actions/runs/49816770563) | PR v0.22.0 `b55bccdd` | all 9 Linux jobs success | `test-windows` queued since 14:13Z (1h16m) |
| [49791858991](https://github.com/jixoai/keel/actions/runs/49791858991) | PR #421 `7eae59fb` | all 9 Linux jobs success | `test-windows` queued since 12:02Z (3h27m) |
| [49827129030](https://github.com/jixoai/keel/actions/runs/49827129030) | schedule | none | cancelled after 20.9m when a main push arrived |

The run-level `queued` status is entirely `test-windows`. The Linux web/race/
gates lanes started in the first wave and finished; there is no Linux capacity
queue in these samples. These runs predate the 15:44Z variable deletion and are
still stale; they need cancel/rerun (see §0.1).

### 2.4 What #392 already delivered (not reopened here)

PR #392 (`09e6fa78`) cut the old 35.5–45.2m wall to 23.1m by:

- splitting `race` into three package groups (own PostgreSQL per job);
- removing `needs: [gates, race]` from `image` (it builds and publishes nothing);
- replacing the three shard-suffixed NSH cache saves with one identity and
  restore-only PRs / main-only save;
- making tag-native release caches restore-only.

This document does **not** propose a fourth race shard, re-adding `needs`, or
re-splitting web shards. The next levers are different and measured below.

## 3. Top removable / deduplicable costs

### 3.1 The `test-windows` queue: a self-hosted pool that this public repo cannot reach

**Evidence.**

- At audit time, `gh api orgs/jixoai/actions/runners` listed four online Windows
  runners (`win-ext-1`, `win-ext-2`, `win-bfs-01`, `win-bfs-02`), all with
  labels `self-hosted`, `Windows`, `X64`, and all `busy:false`.
- All of them were in the org runner group **`Default`**, which has
  `allows_public_repositories:false`.
- `jixoai/keel` is **public** (`private:false`, `visibility:public`).
- The only group that allowed public repositories was **`Pub`**
  (`allows_public_repositories:true`, `visibility:selected`), but
  `GET /orgs/jixoai/actions/runner-groups/3/repositories` was empty: keel was
  not selected. `Pub` contained only `gaubee-m6-pub-01` (macOS ARM64), no
  Windows runner.
- Therefore `test-windows`'s `runs-on` matched a group the repo could not use.
  It queued; the job's `timeout-minutes: 30` does not start until a runner picks
  it up, and GitHub only cancels an unassigned job after 24h.

This is the exact failure the `WIN_POOL` comment warned about, except the
comment's fallback only covers an **unset** variable, not a set variable that
points at an unreachable group.

**Why it is the top cost.** It is 1h16m–3h27m of wall time in the three
historical runs, while the actual Windows work is 10.5–16.5m (§1.2). It also
makes the whole run look "queued" even though every Linux gate is green, and it
blocks the release gate's ability to say "CI finished".

**Fix (already executed).** The Owner deleted `WIN_POOL`/`MACOS_POOL` at
2026-12-16T15:44Z; `test-windows` now falls back to `windows-latest` and the
Release uses `macos-15`/`windows-latest`. Old queued runs need cancel/rerun;
#426's stale run was cancelled. Do not re-enable self-hosted on this public
repository as an "ops-only" change: the enforceable order is
`all_external_contributors` + required workflow-diff review (CODEOWNERS) +
ephemeral/JIT runners (or equivalent isolation), or keep the pool unset. The
§4.3 dynamic `runs-on` expression is routing, not a security boundary: a
`pull_request` run uses the PR merge commit's workflow, so a fork can edit
`.github/workflows/**` to target self-hosted labels after approval.

**Estimated saving.** 1h16m–3h27m of queue removed. With `WIN_POOL` unset,
`test-windows` ran on hosted Windows in 11.8–16.6m in the samples; the run
wall was then bounded by `web-tests (a)` at 26.6–34.8m before #434. The
9-job implementation run `49903943220` is 21.2m wall, with `web-tests (c)`
20m52s as the critical path and `web-tests (a)` 17m58s.

**Risk.** Low for the current hosted fallback. Re-enabling self-hosted on this
public repo is high risk unless the approval, workflow-review and
ephemeral/JIT controls are in place; do not describe it as ops-only.

### 3.2 `web-tests (a)` serialized two one-file target gates after the full suite (fixed in #434)

**Evidence.** §2.2: in `49786017924`, `web-tests (a)` is 34.8m while b/c are
19.1/24.4m; the suite is 20.95m, then `board browser geometry` adds 6.53m and
`headless mount-count` adds 5.23m. In `49776344754`, suite 20.87m + headless
5.38m = 26.55m vs b 22.05m / c 21.22m. The board and mount gates are each one
file, but each runs a separate `nsh test` target and therefore a separate
host/browser build.

**Why it is deduplicable, not removable.** The gates are real coverage (#303,
#309): the TUI target cannot measure browser clipping or `workCounts()`. Do not
delete them and do not add an allowed-failure. Move them to a parallel job:

- shard a runs only `full web/TUI suite (shard a)` (plus the cache/setup steps);
- a new `web-extras` job runs the wasm toolchain, the board browser gate, and
  the headless mount gate (in that order) while the three suite shards run.

This was implemented in #434: one 34.8m job became a ~18m shard-a job plus a
~17.0m `web-extras` job that starts in the first wave. The 9-job
implementation run `49903943220` is 21.2m wall; the critical path is the slowest
suite shard (`web-tests (c)` 20m52s), not the extras.

**Estimated saving.** 4–11m per run in the measured samples. The final same-
branch comparison is 35.0m (`49875019735`) to 21.2m (`49903943220`), a 13.8m
wall reduction (~39%). The extras add 8.0m/7.3m of step time, but run in
parallel; the wall is bounded by the slowest remaining suite shard.

**Risk.** Medium: one extra job (10 → 11 before the citations/image fold; the
final graph is 9) works against the 20-job hosted cap; offset it by folding
`citations` and `image` into `gates` (§3.4). The extras job must keep the same
fail-closed rules, run against a normal checkout (no shard move), and must not
run the full suite.

### 3.3 The nightly schedule ran the entire pull-request pipeline (fixed in #434)

**Evidence (pre-#434).** The `schedule` trigger had no job-level filter; only
`chaos-nightly` had `if: github.event_name == 'schedule' || ...`. The other ten
jobs ran on the schedule. `ci.yml`'s own comment records run `49014898679`
holding `ci-CI-refs/heads/main` for 23.3m; run `49827129030` was displaced
after 20.9m with zero jobs when a main push queued. A nightly therefore burned
a full PR suite (~100–130 runner-minutes by the durations above) and could
block a main push.

**Fix (implemented in #434).** `chaos-nightly` moved to `chaos.yml` with its
own `0 4 * * *` schedule and `chaos-*` concurrency group; `ci.yml` has no
`schedule` trigger. The 9-job implementation run `49903943220` contains no
scheduled CI jobs, so a nightly cannot run or displace the PR gates.

**Estimated saving.** ~100–130 runner-minutes/night; 20–45m of main-group
blocking removed. No PR wall-clock change.

**Risk.** Low: the nightly soak coverage is unchanged; it stopped running the
PR gates at 04:00. The chaos job already has its own PostgreSQL container and
evidence upload.

### 3.4 Next tier: small jobs and cache/quota

These are lower wall-clock impact but cheap to fix.

- **`citations` + `image` were tiny standalone jobs (folded in #434).**
  `citations` was 0.2–0.4m of work; `image` was 1.0–1.7m. They consumed two
  runner slots and two checkouts, and their queue could be 5.1–14.2m when the
  pool was busy (`49776344754`, `49775802805`). They are now steps in `gates`;
  the final 9-job graph with `web-extras` fits two overlapping runs under the
  20-job cap. Keep them fail-closed; do not make `gates` `continue-on-error`.
  Because the site citation/site-gate steps moved into `gates`, the whole job
  now uses Node 26 (`actions/setup-node` with `node-version: "26"`), not just
  those steps. That is intentional: one job, one Node major, the version the
  site itself builds with; it is not a behavior change in the other gates.
  If independent verdicts are required, keep them as jobs but run them only on
  main pushes.
- **The NSH cache had the wrong path set (fixed in #434).** At the audit,
  after #309 added `~/.keel-tools/bin` to the cache paths, `actions/cache`'s
  path-set version changed. In `49786017924`, the restore logged
  `Cache not found for input keys: nsh-web-tests-Linux-0.9.0-<hash>,
  nsh-web-tests-Linux-0.9.0-`; the three old shard-suffixed caches
  (132.1/132.3/132.3 MB) were listed by the API but not restorable by the new
  path set. The new key was never saved: the post-suite check logged
  `no ~/.cargo/targets or ~/.nsh/builds after the suite: nothing to save`, so
  `produced=false` and the save step was skipped. #434 deleted those entries,
  corrected the path to `~/.nsh/target` + `~/.nsh/builds`, added `-ps2-` to
  the key so the path-set change is explicit, and the final shard-a log says
  `produced=true` (`~/.nsh/target` 4.0G, `builds` 528K, `nshms` 800K, no
  `web/target`). The old 132 MB entries were crate downloads/NSH dirs, not a
  multi-GB Rust target; do not claim a 10-minute saving without a fresh main-run
  measurement.
- **Cache quota was over the 10 GB limit (cleaned in #434).** The pre-cleanup
  API total was 10.41 GB across 27 entries; #434 deleted 18 dead entries
  (7,060.9 MiB: 15 tag-scoped, 3 shard-suffixed), leaving 12 entries /
  3,071.90 MiB and no tag-scoped entry. The first main-run save after merge is
  the next quota check.
- **Docs-only PRs run the full pipeline.** A change touching only `docs/` or
  `site/` still runs the full 9-job pipeline (the filter was not added).
  `paths-ignore` at the workflow trigger would leave required checks pending;
  use a `changes` job plus job-level `if:` and an aggregate `ci-ok` check.
  Estimated saving ~100–120 runner-minutes and 20–40m wall per docs-only PR.
  Risk medium because the required-check names must stay stable.
- **Build-once NSH artifact fan-out.** The 10–14m Rust/host build is paid by
  each suite shard (and again by the extras). A same-run build job that
  uploads the built workspace/host and lets the shards restore it avoids #392's
  cross-run trust problem (the inputs are the same commit and NSH version by
  construction). It is promising but unproven and touches the most delicate
  part of the suite; keep it as a follow-up after the simpler fixes. Do not
  revive #392's cross-run host-binary cache without an input-hash proof.

## 4. Queued-fallback feasibility

### 4.1 Native semantics

GitHub Actions has no "run on GitHub-hosted, else self-hosted" rule. `runs-on`
names a single target: a GitHub-hosted label, a larger runner, or a set of
self-hosted labels/runner group. A self-hosted job whose labels match no
available runner is queued; it is not reassigned. `timeout-minutes` does not
start until a runner picks the job up, and the platform's unassigned-job
cancellation is 24h. This is not a hypothesis: §3.1 records a live instance.

### 4.2 Options considered

| Option | What it does | Cost | Failure modes | Verdict |
|---|---|---|---|---|
| A. Fixed self-hosted labels/groups | `runs-on: [self-hosted, Linux, X64]` | Hardware/electricity/maintenance | Own finite queue; offline runner = 24h queue; fork PR code on your machine | Only for trusted events, after group health and isolation controls |
| B. Event/branch routing | hosted for fork PRs, self-hosted for same-repo/main; one job with dynamic `runs-on` or two jobs | Low code change | Two jobs = different check names; routing only, not a security control; self-hosted still has its own queue | Routing only; approval + workflow review + isolation are the controls |
| C. ARC / autoscaling (Kubernetes/cloud) | Ephemeral runners, scale to queue | Cloud + ops | Complexity; image maintenance; cost | Overkill for this repo today |
| D. Larger runners / plan upgrade | Team = 60 concurrent hosted; larger runners on Team/Enterprise | Paid plan/runner minutes | Budget approval; still hosted capacity, but much less queue | Best low-risk fix if queue persists |
| E. Probe + dispatch | Scheduled workflow checks queue API, dispatches a self-hosted workflow | A trusted workflow with the required `actions: write`/`contents: write` permission + duplicate run | `GITHUB_TOKEN` can create the dispatch, so auth is not the blocker; the original run stays queued; two runs/check-run names; cancelling the original turns its checks cancelled/red; duplicated setup; privileged trusted workflow must handle untrusted input | **Reject** |
| F. Pool-variable steering | A monitor flips `WEB_POOL`/`WIN_POOL` between hosted and self-hosted for future runs | PAT + monitor | Does not rescue the already-queued run (its `runs-on` is already evaluated); can oscillate; needs health check | Optional emergency lever, not fallback |

**Why probe + dispatch is not a fallback.** It cannot change the runner of a job
that is already queued. To "fall back" you must cancel the hosted run and start
a second one; the second run has a different workflow/check-run identity, so
branch protection that requires the first check name can never go green. If you
keep the same workflow name/job names in a second file, GitHub still scopes
check runs by workflow run and the required-check matching becomes ambiguous.
The blocker is not authentication: `GITHUB_TOKEN` with the required permission
(`actions: write` for `workflow_dispatch`, `contents: write` for
`repository_dispatch`) can create a run. The blockers are that the queued job's
`runs-on` is already evaluated, the second run duplicates the first, the
check-run identities differ, cancelling the original leaves its checks
cancelled/red, and the dispatch workflow is a privileged trusted surface that
must never process untrusted fork input.

### 4.3 Recommendation

**Do not build automatic queued-fallback.** Adopt this design:

1. **Hosted is the default.** With `WIN_POOL`/`MACOS_POOL` unset, all jobs use
   `ubuntu-latest`/`windows-latest`/`macos-15`; every fork PR uses hosted.
2. **Keep the Windows pool unset.** `WIN_POOL`/`MACOS_POOL` were deleted at
   15:44Z; `test-windows` and Release use hosted runners. Do not re-enable the
   pool until the security controls in item 3 and §5 are in place.
3. **Self-hosted only for trusted events, and never as a security boundary.**
   The dynamic `runs-on` below is routing, not isolation: a `pull_request` run
   uses the PR merge commit's workflow file, so a fork can edit
   `.github/workflows/**` to target self-hosted labels after approval. Do not
   enable self-hosted on this public repo unless `all_external_contributors` is
   on, workflow diffs require Code Owner review, and the runners are
   ephemeral/JIT (or equally isolated). Keep `WIN_POOL`/`MACOS_POOL` unset
   until then. Use one job with the dynamic expression; do not create a second
   job with a different check name:

   ```yaml
   runs-on: >-
     ${{ (github.event_name == 'pull_request'
           && github.event.pull_request.head.repo.full_name != github.repository)
         && fromJSON('["ubuntu-latest"]')
         || fromJSON(vars.WEB_POOL || '["ubuntu-latest"]') }}
   ```

   For `test-windows`, the same pattern with `WIN_POOL`/`windows-latest`.
   `WEB_POOL`/`WIN_POOL` are only set after the group is verified reachable;
   the default is hosted. After those controls, if a Linux pool is still
   wanted, use the x64 runner (`instabox-ci`) for parity (and make it
   ephemeral/isolated), not the arm64 proot tablets (item 6).
4. **Add a health check, not a fallback.** A small scheduled workflow (or an
   ops check before a release) queries the selected runner group and alerts /
   resets the variable when it has no online runner. A job cannot re-route
   itself after it is queued; the health check must act on future runs or on a
   deliberate cancel-and-rerun.
5. **Upgrade to Team if queue persists.** 60 concurrent hosted jobs removes the
   two-run saturation and does not put fork PR code on your machines. Compare
   its per-seat cost with the ops/security cost of a self-hosted fleet before
   choosing self-hosted Linux.
6. **linux-arm64 is additional coverage, not a fallback.** The arm64 runners
   (`y700g4-proot-01/02`, currently in the `Default` group) are proot
   environments on tablets; a 20m web build there is not a parity substitute
   for x86_64. After the approval/review/isolation controls and group access,
   running the suite on arm64 changes the native target under test
   (`keel-linux-arm64`); keep at least one x86_64 job per lane and add arm64 as
   a separate nightly/extra matrix entry. If the `image` job ever runs on
   arm64, build with `--platform linux/amd64` or keep it on x86_64; otherwise
   the smoke image changes architecture.
7. **Manual overflow has a check-name cost.** A `workflow_dispatch`-only
   workflow that runs the same steps on self-hosted labels is an emergency
   lever, but it is not transparent: cancelling the stuck hosted run leaves its
   checks cancelled/red, and the overflow run has a different check identity.
   Use it only with an aggregate required check or after accepting the red
   hosted check; it is not a seamless fallback.

## 5. External-contribution approval

### 5.1 Current state (2026-12-16)

| Setting | Current value | Assessment |
|---|---|---|
| Repo visibility | public, 0 forks | fork PRs are possible |
| Fork PR approval | `first_time_contributors` | too weak for a public repo with any self-hosted runner exposure |
| Default workflow token | `read` | good |
| `can_approve_pull_request_reviews` | `true` | workflows can create/approve PRs; set false |
| Branch protection on `main` | none (`protected:false`) | no required review/checks |
| Tag protection/ruleset | none | any writer can push `v*` |
| Environments | only `github-pages` | no `release` reviewer gate |
| CODEOWNERS | absent | no workflow-file review enforcement |
| `pull_request_target` / `workflow_run` | not used | good |

### 5.2 Policy

1. **Require approval for all external contributors.** Repository
   Settings → Actions → General → "Approval for running fork pull request
   workflows from contributors" → "Require approval for all external
   contributors" (older label: "all outside collaborators"). API:

   ```bash
   gh api --method PUT \
     repos/jixoai/keel/actions/permissions/fork-pr-contributor-approval \
     -f approval_policy=all_external_contributors
   ```

   An approval is a review of the run, not a merge. Maintainers must inspect
   `.github/workflows/` in the PR before clicking "Approve workflows to run".

2. **Keep fork PRs read-only and secret-free.** `pull_request` from a fork gets
   a read-only `GITHUB_TOKEN` and no repository/environment secrets. Do not add
   `secrets: inherit` or write permissions to PR jobs. Keep the global
   `permissions: contents: read`.

3. **Never use `pull_request_target` or `workflow_run` to check out or execute
   fork code.** If either is needed for labeling/commenting, do not check out
   the PR head in that job and do not expose secrets. The current workflows do
   not use them; keep it that way.

4. **Set `can_approve_pull_request_reviews` to false.** A workflow token should
   not be able to approve a PR that then runs more workflows:

   ```bash
   gh api --method PUT repos/jixoai/keel/actions/permissions/workflow \
     -f default_workflow_permissions=read \
     -F can_approve_pull_request_reviews=false
   ```

5. **Protect `main`.** Add a branch ruleset (repo rulesets API is available on
   this repo; `GET /repos/jixoai/keel/rulesets` returns `[]`):
   - require a pull request before merging;
   - require at least one approval and Code Owner review for
     `.github/workflows/**` and `scripts/**`;
   - require the CI status checks: all 10 job contexts (`gates`, `race (a/b/c)`,
     `web-tests (a/b/c)`, `web-extras`, `kit`, `test-windows`), or replace the list
     with an aggregate `ci-ok` job after adding it; requiring only `gates`
     would miss the web/race/windows lanes. `citations` and `image` are steps
     inside `gates` since #434, not separate contexts;
   - dismiss stale approvals on push; require conversation resolution;
   - block force pushes and deletions; require linear history.

   Example body (fill in the team id / check names):

   ```json
   {
     "name": "protect-main",
     "target": "branch",
     "enforcement": "active",
     "conditions": {"ref_name": {"include": ["refs/heads/main"], "exclude": []}},
     "rules": [
       {"type": "deletion"},
       {"type": "non_fast_forward"},
       {"type": "required_linear_history"},
       {"type": "pull_request", "parameters": {
         "required_approving_review_count": 1,
         "dismiss_stale_reviews_on_push": true,
         "require_code_owner_review": true,
         "require_last_push_approval": false,
         "required_review_thread_resolution": true
       }},
       {"type": "required_status_checks", "parameters": {
         "strict_required_status_checks_policy": true,
         "required_status_checks": [
           {"context": "gates"},
           {"context": "race (a)"}, {"context": "race (b)"}, {"context": "race (c)"},
           {"context": "web-tests (a)"}, {"context": "web-tests (b)"}, {"context": "web-tests (c)"},
           {"context": "web-extras"}, {"context": "test-windows"}
         ]
       }}
     ]
   }
   ```

6. **Protect release tags and manual release dispatch.** `release.yml` runs on
   `push: tags: v*` and on `workflow_dispatch` with a tag input; a tag ruleset
   does not gate the manual-dispatch path. Restrict tag creation/update/deletion
   to maintainer bypass actors, and gate both paths with the `release`
   environment (required reviewers). Manual dispatch is limited to users with
   write access, but it is still a release path and must go through the same
   environment.

7. **Gate the release environment on both paths.** Create a `release`
   environment with required reviewers; add `environment: release` to the
   packaging jobs in `release.yml`. Required reviewers cover both
   `push: tags` and `workflow_dispatch`. If a deployment branch/tag policy is
   used, include `main` as well as `v*` tags, because the environment sees the
   workflow ref, not the manual `tag` input. This is the last line of defense
   if a tag is pushed by a compromised account. (The `release.yml` change is
   part of the implementation follow-up, on top of the landed nsh 0.10.0 head.)

8. **Add CODEOWNERS.** At minimum:

   ```
   /.github/workflows/  @jixoai/maintainers
   /.github/CODEOWNERS  @jixoai/maintainers
   /scripts/            @jixoai/maintainers
   ```

   Replace the team with the real maintainer team. CODEOWNERS only requests
   review; the branch ruleset's "require Code Owner review" makes it blocking.

9. **Keep self-hosted runners off fork PRs; an expression is not enough.**
    Do not enable public repositories on the `Default` group. Do not re-enable
    `WIN_POOL`/`MACOS_POOL` for this public repo until the approval policy,
    required workflow-diff review, and ephemeral/JIT isolation are in place; a
    fork can change `.github/workflows/**` to target self-hosted labels even if
    the base branch has a fork-PR `runs-on` expression. Prefer ephemeral/JIT
    runners if the machine can run untrusted code; the current static runners
    are not a sandbox.

10. **Supply chain.** `sha_pinning_required` is currently false. Pin third-party
    actions (including `native-shell/setup-nsh`) to full commit SHAs and enable
    the repo setting if the action set allows it. This is independent of fork
    approval and does not change the runtime behavior.

### 5.3 What approval does not solve

- Approval is per run (the UI asks for "Approve workflows to run"); it does not
  make a malicious workflow safe after approval. The reviewer must read the
  workflow diff.
- It does not protect a self-hosted runner from a same-repo collaborator with
  write access. Runner group access and branch permissions are the control.
- It does not replace branch protection: a maintainer can still merge a
  workflow change without reviewing it unless CODEOWNERS + ruleset require it.

## 6. Low-risk reduction backlog

| Change | Estimated saving | Risk | Prerequisite / sequencing |
|---|---:|---|---|
| Unset `WIN_POOL`/`MACOS_POOL` (done 15:44Z) | 1h16m–3h27m queue removed; the pre-#434 run ended at `web-tests (a)` 26.6–34.8m; the 9-job implementation run `49903943220` is 21.2m (`web-tests (c)` 20.9m) | Low | Done; old queued runs need cancel/rerun |
| Re-enable a self-hosted pool for this public repo | None until isolation is in place; avoids a future queue only if the pool is healthy | **High** | `all_external_contributors` + required workflow-diff review + ephemeral/JIT; a `runs-on` expression is not a boundary |
| Move shard-a extras to a parallel `web-extras` job | 4–11m in the measured runs; final same-branch 35.0m → 21.2m | Medium | **Implemented in #434** (`web-extras`); citations/image also folded, final graph 9 jobs; evidence file has the run ids |
| Gate non-chaos jobs on `schedule` (or split chaos workflow) | ~100–130 runner-min/night; 20–45m main-group block | Low | **Implemented in #434**: `chaos.yml` owns the 04:00 schedule and its own concurrency group |
| Delete tag-scoped and shard-suffixed caches; repair/remove the save step | 1–2m/shard crate download when a hit works; frees ~7 GB quota | Low–medium | **Done 2026-12-16**: 18 entries / 7,060.9 MiB deleted; save path corrected to `~/.nsh/target` + `~/.nsh/builds`; first real upload is the first main run after merge |
| Fold `citations` and `image` into `gates` | ~2–4 runner-min/run; keeps the graph at 9 jobs with web-extras | Low | **Implemented in #434**: steps live in gates; the `citations`/`image` check names are gone (no branch protection requires them) |
| Docs/site-only path filter with aggregate `ci-ok` | 20–40m wall + ~100–120 runner-min per docs-only PR | Medium | Needs required-check design |
| Build-once NSH artifact fan-out | Up to ~10m/shard, unproven | Medium–high | After the simpler fixes; needs a same-run artifact proof |
| Fourth race shard | 0 | — | Do not: race is already below the web lane |
| Cross-run prebuilt NSH host cache | ~10m, unproven | High | Do not: #392's input-hash trust problem is unresolved |

## 7. Sequencing with the nsh 0.10.0 lane

The nsh 0.10.0 upgrade landed first as `e510867e` (#429, issue #423). It
changed:

- the `native-shell/setup-nsh` pins to `v0.10.0` in `ci.yml` and `release.yml`;
- the NSH cache keys from `0.9.0` to `0.10.0`;
- removed the `nsh-testing 0.9.0` wasm32 patch step and
  `scripts/patch-nsh-testing-wasm.mjs`;
- `web/nsh.json`, `web/nsh.lock`, and the packaging version gates.

The #426 decision record was **docs-only** and rebased onto `e510867e`;
#434/#436 now implement the web-extras split, the cache/save changes, the
`chaos.yml` split and the #444 image mirrors. Merge order was:

1. nsh 0.10.0 (landed as `e510867e`);
2. this decision record (landed as #426);
3. the CI speed implementation PR (#436), rebased on `576ca4d0` (after #439).
   Re-enabling self-hosted is a separate, security-gated decision (§5), not an
   ops step bundled with this PR.

## 8. Decisions needed from the Owner

Already done at 2026-12-16T15:44Z: `WIN_POOL`/`MACOS_POOL` deleted; Release
rerun on hosted; #426's stale run cancelled.

1. If hosted Linux queue becomes a real problem: upgrade to Team (60
   concurrent) or adopt a static trusted-event self-hosted x64 lane? (Do not
   build probe + dispatch.)
2. Is linux-arm64 wanted as additional nightly coverage? If yes, it is a
   separate matrix entry, not a replacement for x86_64.
3. Approve the security policy in §5: all-external-contributor approval,
   read-only fork token, main/tag rulesets, CODEOWNERS, release environment,
   and the isolation requirements before any self-hosted pool is re-enabled.

## Appendix A: how the numbers were produced

```bash
node scripts/ci-timings.mjs <run-id>
gh run view <run-id> --json createdAt,updatedAt,jobs
gh run view <run-id> --log --job <job-id> | grep -iE 'cache|produced|targets'
gh api orgs/jixoai/actions/runners
gh api orgs/jixoai/actions/runner-groups/1
gh api orgs/jixoai/actions/runner-groups/3
gh api orgs/jixoai/actions/runner-groups/3/repositories
gh api 'repos/jixoai/keel/actions/caches?per_page=100'
gh api repos/jixoai/keel/actions/permissions/fork-pr-contributor-approval
gh api repos/jixoai/keel/actions/permissions/workflow
gh api repos/jixoai/keel/branches/main
gh api repos/jixoai/keel/rulesets
gh api repos/jixoai/keel/actions/variables
gh run cancel <run-id>
```

Run references: `49783235713`, `49776344754`, `49780187646`, `49786017924`,
`49764804652`, `49778317969`, `49809950784`, `49816770563`, `49791858991`,
`49827129030`. The queue snapshot is 2026-12-16T15:29Z.
