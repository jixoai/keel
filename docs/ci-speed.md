# CI speed, runner queues, and fork-run approval (#424)

> Status: decision record. Docs-only; no `.github/workflows/**` change in this
> PR. Base: `origin/main` @ `6079eaf9` (2026-12-16).
> Companion change: `openspec/changes/keel-ci-speed/`.
> Scope: audit the current critical path, decide whether a queued self-hosted
> fallback is possible, define the external-contributor approval policy, and
> list low-risk reductions for later PRs.

## 0. 结论（给 Owner）

- **当前看到的排队不是 Linux 容量，而是 `test-windows` 指到了一个 public repo
  用不了的 self-hosted runner 组。** 2026-12-16T15:29Z 时三个 CI run 的 Linux job
  全部 success，只有 `test-windows` 分别排队 1h16m、1h50m、3h27m；四个 Windows
  runner 在线，但都在只允许 private repo 的 `Default` 组；允许 public repo 的
  `Pub` 组没有选 `jixoai/keel`，且组里只有一个 macOS runner。
- **修法不需要 queued-fallback。** 先把 keel 加进 `Pub` 组并把 Windows runner 移进去，
  或者直接 `DELETE vars.WIN_POOL`（退回 `windows-latest`）。这是 ops 修复，不改 workflow。
- **修完 Windows 后，关键路径是 `web-tests (a)`：** 它把 full TUI suite 和
  headless mount-count（3.5–5.4m）、board browser geometry（6.5m）、wasm toolchain
  （1.8m）串在同一个 job，实测 26.6–34.8m；同轮 b/c 为 17.3–24.4m，串行附加门本身
  占 5.4–11.8m。把两个 one-file gate 移到并行的 `web-extras` job，墙钟可回到
  ~21–24m。
- **Nightly 在跑全量 CI。** `schedule` 会执行除 chaos 外的全部 10 个 job；它占住 main
  的 concurrency group，main push 只能排队（run 49014898679 占 23.3m；run 49827129030
  在 20.9m 后被 main push 顶掉，一个 job 都没起）。nightly 只应跑 chaos。
- **GitHub Actions 没有原生 hosted → self-hosted 排队回退。** 不建议 probe + dispatch
  （需要 PAT/App、会重复 run、check 名冲突、原 run 的 check 变 cancelled）。若 Linux
  以后也排队，优先升级 Team（60 concurrent），或只对受信任事件静态路由到 self-hosted
  **x64**；linux-arm64 只做附加覆盖，不能静默替换 x86_64。
- **外部 PR：** 仓库当前是 `first_time_contributors`，建议改为
  `all_external_contributors`；fork PR 只读 token / 无 secret；同时补 main/tag 保护、
  `release` environment 和 CODEOWNERS。

---

## 1. What CI runs today

### 1.1 Triggers and concurrency

`.github/workflows/ci.yml`:

- `push: branches: [main]` (a PR branch is covered once by `pull_request`; #212).
- `pull_request` (all branches, including forks).
- `workflow_dispatch`.
- `schedule: 0 4 * * *` — the nightly chaos trigger.
- Workflow-level concurrency `ci-CI-${{ github.ref }}`; `cancel-in-progress` is
  true only for `pull_request`. Push to main and schedule are uncancellable.

One `schedule` event executes **every job without an `if:`**, not only
`chaos-nightly` (the `if:` is on the chaos job alone). That is measured: run
`49014898679` held `ci-CI-refs/heads/main` for 23.3m, and run `49827129030`
(2026-12-16 15:01Z) was displaced with zero jobs after 20.9m.

### 1.2 Job graph

| Job | Runner | Typical duration (recent) | Notes |
|---|---|---:|---|
| `gates` | `ubuntu-latest` | 4.2–5.7m | 20 static gates, `nsh check`, pgtest, binary-size gate |
| `race (a/b/c)` | `ubuntu-latest` | 9.3–17.4m | 3 package groups, own PostgreSQL service each |
| `web-tests (a/b/c)` | `ubuntu-latest` | 17.3–34.8m | full TUI suite; shard a also runs extras |
| `test-windows` | `fromJSON(vars.WIN_POOL)` | 10.5–16.5m work | currently queues indefinitely (see §3.1) |
| `image` | `ubuntu-latest` | 1.0–1.7m | `docker build -t keel:ci .`, no push/artifact |
| `citations` | `ubuntu-latest` | 0.2–0.4m | site path:line lock, EN purity, gate tests |
| `chaos-nightly` | `ubuntu-latest` | 10m work (schedule/dispatch only) | skipped on PR/push |

Ten jobs run per PR/main revision (chaos skipped). The org is on the **Free**
plan: GitHub's published concurrency table is 20 concurrent GitHub-hosted jobs
(per plan) and 5 macOS; two overlapping 10-job CI runs can therefore saturate
the hosted pool. The table is for GitHub-hosted runners; self-hosted jobs are
bounded by the runners you register.

### 1.3 Runner selection

- Linux jobs are hard-coded `ubuntu-latest`; there is no Linux pool variable.
- `test-windows`: `runs-on: ${{ fromJSON(vars.WIN_POOL || '["windows-latest"]') }}`.
  The repo variable is currently `["self-hosted","Windows","X64"]`.
- `release.yml` native macOS: `fromJSON(vars.MACOS_POOL || '["macos-15"]')`;
  the repo variable is currently `["self-hosted","macOS","ARM64"]`.
- `release.yml` native Windows: same `WIN_POOL` variable.

This design was introduced in #212/#239 to make the runner pool a repository
variable rather than a fixed label. Its failure mode is §3.1: the variable is
set, but the selected runner group is not reachable by this public repository.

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
queue in these samples.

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

- `gh api orgs/jixoai/actions/runners` lists four online Windows runners
  (`win-ext-1`, `win-ext-2`, `win-bfs-01`, `win-bfs-02`), all with labels
  `self-hosted`, `Windows`, `X64`, and all `busy:false`.
- All of them are in the org runner group **`Default`**, which has
  `allows_public_repositories:false`.
- `jixoai/keel` is **public** (`private:false`, `visibility:public`).
- The only group that allows public repositories is **`Pub`**
  (`allows_public_repositories:true`, `visibility:selected`), but
  `GET /orgs/jixoai/actions/runner-groups/3/repositories` is empty: keel is not
  selected. `Pub` contains only `gaubee-m6-pub-01` (macOS ARM64), no Windows
  runner.
- Therefore `test-windows`'s `runs-on` matches a group the repo cannot use. It
  queues; the job's `timeout-minutes: 30` does not start until a runner picks
  it up, and GitHub only cancels an unassigned job after 24h.

This is the exact failure the `WIN_POOL` comment warned about, except the
comment's fallback only covers an **unset** variable, not a set variable that
points at an unreachable group.

**Why it is the top cost.** It is 1h16m–3h27m of wall time in the three current
runs, while the actual Windows work is 10.5–14.8m. It also makes the whole run
look "queued" even though every Linux gate is green, and it blocks the release
gate's ability to say "CI finished".

**Fix (ops, no workflow edit).** Pick one:

1. Add `jixoai/keel` to the `Pub` group and move the four Windows runners into
   `Pub` (or create a public-repo group containing them). Verify:
   `gh api orgs/jixoai/actions/runner-groups/3/repositories` contains keel and
   `.../3/runners` contains the Windows runners.
2. Or unset the pool variable so the existing fallback runs:
   `gh api --method DELETE repos/jixoai/keel/actions/variables/WIN_POOL`.
   `runs-on` then resolves to `["windows-latest"]`; the job runs on hosted
   Windows (10.5–14.8m work, 0.1–1.2m queue in the samples where hosted Windows
   started in the first wave).

Do not enable public repositories on `Default`: it would expose every public
repo in the org to those runners.

**Estimated saving.** 1h16m–3h27m of queue now; the run wall becomes the web
lane (~21–24m) once Windows starts in the first wave. Runner-minutes are
unchanged (the Windows work still happens).

**Risk.** Low for option 2 (hosted Windows is a known quantity). Option 1 is
also low, but only after the runner group is verified; self-hosted Windows on a
public repo must not run fork PR code (see §5).

### 3.2 `web-tests (a)` serializes two one-file target gates after the full suite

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

This changes one 34.8m job into a ~21–23m job plus a ~13–14m job that starts in
the first wave. The critical path becomes the slowest suite shard (~21–24m),
not the extras.

**Estimated saving.** 4–11m per run in the measured samples. The extras add
5.4–11.8m of step time, but the wall is bounded by the slowest remaining suite
shard: `49786017924` would end at ~30.4m instead of 40.8m (save ~10m), and
`49776344754` at ~33.2m instead of 37.8m (save ~4.6m, with its 11.2m shard-a
queue still present). With a warm queue the saving is closer to the extras'
own duration.

**Risk.** Medium: one extra job (10 → 11) works against the 20-job hosted cap;
offset it by folding `citations` and `image` into `gates` (§3.4) or by making
`web-extras` the only new job. The extras job must keep the same fail-closed
rules, run against a normal checkout (no shard move), and must not run the full
suite.

### 3.3 The nightly schedule runs the entire pull-request pipeline

**Evidence.** The `schedule` trigger has no job-level filter; only
`chaos-nightly` has `if: github.event_name == 'schedule' || ...`. The other ten
jobs run on the schedule. `ci.yml`'s own comment records run `49014898679`
holding `ci-CI-refs/heads/main` for 23.3m; run `49827129030` was displaced
after 20.9m with zero jobs when a main push queued. A nightly therefore burns a
full PR suite (~100–130 runner-minutes by the durations above) and can block a
main push.

**Fix.** Either add `if: github.event_name != 'schedule'` to every non-chaos job
(or an equivalent job-level condition), or move the chaos soak to its own
workflow with its own schedule. The separate workflow is cleaner: it removes the
shared concurrency group, so a pending nightly can never displace a main push.

**Estimated saving.** ~100–130 runner-minutes/night; 20–45m of main-group
blocking removed. No PR wall-clock change.

**Risk.** Low: the nightly soak coverage is unchanged; it just stops running
the PR gates at 04:00. The chaos job already has its own PostgreSQL container
and evidence upload.

### 3.4 Next tier: small jobs and cache/quota

These are lower wall-clock impact but cheap to fix.

- **`citations` + `image` are tiny standalone jobs.** `citations` is 0.2–0.4m
  of work; `image` is 1.0–1.7m. They consume two runner slots and two checkouts,
  and their queue can be 5.1–14.2m when the pool is busy (`49776344754`,
  `49775802805`). Folding both into `gates` adds ~1.5–2m to a 5m job (still far
  below the web lane) and cuts the job count from 10 to 8. Keep them
  fail-closed; do not make `gates` `continue-on-error`. If independent verdicts
  are required, keep them as jobs but run them only on main/nightly.
- **The NSH cache is not doing what the comment claims.** After #309 added
  `~/.keel-tools/bin` to the cache paths, `actions/cache`'s path-set version
  changed. In `49786017924`, the restore logs
  `Cache not found for input keys: nsh-web-tests-Linux-0.9.0-<hash>,
  nsh-web-tests-Linux-0.9.0-`; the old three shard-suffixed caches (132.1/132.3/
  132.3 MB) are listed by the API but are not restorable by the new path set.
  The new key is never saved: the post-suite check logs
  `no ~/.cargo/targets or ~/.nsh/builds after the suite: nothing to save`, so
  `produced=false` and the save step is skipped. The 132 MB entries are
  consistent with crate downloads/NSH dirs, not a multi-GB Rust target; #392
  measured a 77 MB host binary but deferred trusting a cached host because
  nsh's built-already check is not input-hash keyed. Do not claim a 10-minute
  saving from this cache without a fresh measurement.
- **Quota is over the 10 GB limit.** `GET /repos/jixoai/keel/actions/caches`
  totals 10.41 GB across 27 entries. ~6.9 GB is tag-scoped `nsh-native-*` /
  `setup-nsh-*` release caches from v0.18–v0.20.1; ~397 MB is the three
  orphaned shard-suffixed web caches. #392 stopped new tag saves, but the old
  entries remain and LRU eviction can push out the live CI cache. Delete the
  tag-scoped and shard-suffixed entries now; then decide whether to repair the
  save gate or remove the cache step.
- **Docs-only PRs run the full pipeline.** A change touching only `docs/` or
  `site/` still runs 10 jobs. `paths-ignore` at the workflow trigger would leave
  required checks pending; use a `changes` job plus job-level `if:` and an
  aggregate `ci-ok` check. Estimated saving ~100–120 runner-minutes and 20–40m
  wall per docs-only PR. Risk medium because the required-check names must stay
  stable.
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
cancellation is 24h. This is not a hypothesis: §3.1 is a live instance.

### 4.2 Options considered

| Option | What it does | Cost | Failure modes | Verdict |
|---|---|---|---|---|
| A. Fixed self-hosted labels/groups | `runs-on: [self-hosted, Linux, X64]` | Hardware/electricity/maintenance | Own finite queue; offline runner = 24h queue; fork PR code on your machine | Only for trusted events, after group health |
| B. Event/branch routing | hosted for fork PRs, self-hosted for same-repo/main; one job with dynamic `runs-on` or two jobs | Low code change | Two jobs = different check names; dynamic expression needs careful fork test; self-hosted still has its own queue | Recommended if self-hosted is used |
| C. ARC / autoscaling (Kubernetes/cloud) | Ephemeral runners, scale to queue | Cloud + ops | Complexity; image maintenance; cost | Overkill for this repo today |
| D. Larger runners / plan upgrade | Team = 60 concurrent hosted; larger runners on Team/Enterprise | Paid plan/runner minutes | Budget approval; still hosted capacity, but much less queue | Best low-risk fix if queue persists |
| E. Probe + dispatch | Scheduled workflow checks queue API, dispatches a self-hosted workflow | PAT/App + duplicate run | `GITHUB_TOKEN` cannot trigger a new run (needs PAT/App); original run stays queued; two runs/check-run names; canceling the original turns its checks cancelled/red; duplicated setup | **Reject** |
| F. Pool-variable steering | A monitor flips `WEB_POOL`/`WIN_POOL` between hosted and self-hosted for future runs | PAT + monitor | Does not rescue the already-queued run (its `runs-on` is already evaluated); can oscillate; needs health check | Optional emergency lever, not fallback |

**Why probe + dispatch is not a fallback.** It cannot change the runner of a job
that is already queued. To "fall back" you must cancel the hosted run and start
a second one; the second run has a different workflow/check-run identity, so
branch protection that requires the first check name can never go green. If you
keep the same workflow name/job names in a second file, GitHub still scopes
check runs by workflow run and the required-check matching becomes ambiguous.
And the dispatch token itself is a privileged secret, which is exactly what a
public repo's fork PRs must not get.

### 4.3 Recommendation

**Do not build automatic queued-fallback.** Adopt this design:

1. **Hosted is the default.** All jobs, and every fork PR, use
   `ubuntu-latest`/`windows-latest`/`macos-15`.
2. **Repair the existing Windows pool first.** Add keel to `Pub` and move the
   Windows runners, or unset `WIN_POOL` (§3.1). This removes the queue you see
   today without any fallback machinery.
3. **Self-hosted only for trusted events.** If you want self-hosted Linux, use
   the existing x64 Linux runner (`instabox-ci`, online) after it is placed in a
   group that allows public repositories, for same-repo PRs and pushes to main,
   never for fork PRs. Use one job with a dynamic `runs-on`; do not create a
   second job with a different check name:

   ```yaml
   runs-on: >-
     ${{ (github.event_name == 'pull_request'
           && github.event.pull_request.head.repo.full_name != github.repository)
         && fromJSON('["ubuntu-latest"]')
         || fromJSON(vars.WEB_POOL || '["ubuntu-latest"]') }}
   ```

   For `test-windows`, the same pattern with `WIN_POOL`/`windows-latest`.
   `WEB_POOL`/`WIN_POOL` are only set after the group is verified reachable;
   the default is hosted.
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
   for x86_64. After the same group fix, running the suite on arm64 changes the
   native target under test (`keel-linux-arm64`); keep at least one x86_64 job
   per lane and add arm64 as a separate nightly/extra matrix entry. If the
   `image` job ever runs on arm64, build with `--platform linux/amd64` or keep
   it on x86_64; otherwise the smoke image changes architecture.
7. **Manual overflow is acceptable.** A `workflow_dispatch`-only workflow that
   runs the same job steps on self-hosted labels is a legitimate emergency
   lever: a maintainer cancels the stuck hosted run and dispatches the overflow
   run. It has no automatic duplicate and no check-name conflict if the hosted
   run is cancelled deliberately.

## 5. External-contribution approval

### 5.1 Current state (2026-12-16)

| Setting | Current value | Assessment |
|---|---|---|
| Repo visibility | public, 0 forks | fork PRs are possible |
| Fork PR approval | `first_time_contributors` | too weak for a public repo with self-hosted runners |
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
   - require the CI status checks (or an aggregate `ci-ok` job added later);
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
         "required_status_checks": [{"context": "gates"}]
       }}
     ]
   }
   ```

6. **Protect release tags.** Add a tag ruleset for `refs/tags/v*` that blocks
   creation/update/deletion except for the maintainer bypass actors. The
   release workflow is tag-only; a tag is the release trigger, so tag creation
   is the release permission.

7. **Gate the release environment.** Create a `release` environment with
   required reviewers and a tag deployment policy for `v*`; add
   `environment: release` to the packaging jobs in `release.yml`. This is the
   last line of defense if a tag is pushed by a compromised account. (The
   `release.yml` change is part of the implementation follow-up, after the nsh
   0.10.0 lane.)

8. **Add CODEOWNERS.** At minimum:

   ```
   /.github/workflows/  @jixoai/maintainers
   /.github/CODEOWNERS  @jixoai/maintainers
   /scripts/            @jixoai/maintainers
   ```

   Replace the team with the real maintainer team. CODEOWNERS only requests
   review; the branch ruleset's "require Code Owner review" makes it blocking.

9. **Keep self-hosted runners off fork PRs.** Do not enable public repositories
   on the `Default` group. If Windows/macOS runners move to `Pub`, select only
   this repository and gate the `runs-on` expression by event/repo as in §4.3.
   Prefer ephemeral/JIT runners if the machine can run untrusted code; the
   current static runners are not a sandbox.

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
| Fix `WIN_POOL` runner group or unset `WIN_POOL` | 1h16m–3h27m queue now; run ends with the web lane | Low (ops) | None; do first |
| Move shard-a extras to a parallel `web-extras` job | 4–11m wall in the measured runs | Medium | After nsh 0.10.0 (same `web-tests` block); offset job count by folding citations/image |
| Gate non-chaos jobs on `schedule` (or split chaos workflow) | ~100–130 runner-min/night; 20–45m main-group block | Low | Independent |
| Delete tag-scoped and shard-suffixed caches; repair/remove the save step | 1–2m/shard crate download when a hit works; frees ~7 GB quota | Low–medium | Ops + small CI change |
| Fold `citations` and `image` into `gates` | ~2–4 runner-min/run; 10 → 8 jobs | Low | Check names if they are required |
| Docs/site-only path filter with aggregate `ci-ok` | 20–40m wall + ~100–120 runner-min per docs-only PR | Medium | Needs required-check design |
| Windows hosted fallback (`WIN_POOL` unset) while self-hosted is repaired | Removes the current queue | Low | Immediate ops |
| Build-once NSH artifact fan-out | Up to ~10m/shard, unproven | Medium–high | After the simpler fixes; needs a same-run artifact proof |
| Fourth race shard | 0 | — | Do not: race is already below the web lane |
| Cross-run prebuilt NSH host cache | ~10m, unproven | High | Do not: #392's input-hash trust problem is unresolved |

## 7. Sequencing with the nsh 0.10.0 lane

The in-flight upgrade lane is `task/keel-nsh-010` (worktree
`.worktrees/keel-nsh-010`, at `f2409a57` with no branch-specific commits at the
time of this audit). It will touch:

- the `native-shell/setup-nsh` pins (`v0.9.0` → the 0.10.0 release) in
  `ci.yml` and `release.yml`;
- the NSH cache keys (`0.9.0` → `0.10.0`);
- the `nsh-testing 0.9.0` wasm32 patch step and `scripts/patch-nsh-testing-wasm.mjs`
  (remove when nsh-testing >= 0.10.0 is available);
- `web/nsh.json`, `web/nsh.lock`, and the packaging version gates.

This PR is **docs-only** and deliberately does not edit `ci.yml`, so it cannot
conflict with that lane. Merge order:

1. this decision record (no workflow change);
2. nsh 0.10.0 upgrade (owns `ci.yml`/`release.yml` pins and the patch step);
3. CI speed implementation PRs, rebased on the upgraded pin. The `web-extras`
   split and the cache/save changes must be based on the nsh lane's head; the
   Windows runner-group fix is ops-only and can happen now.

## 8. Decisions needed from the Owner

1. For the immediate queue: add the repo/runners to `Pub`, or unset
   `WIN_POOL` and use hosted Windows? (Recommended: unset `WIN_POOL` now; fix
   the group and re-enable only after verification.)
2. If hosted Linux queue becomes a real problem: upgrade to Team (60
   concurrent) or adopt a static trusted-event self-hosted x64 lane? (Do not
   build probe + dispatch.)
3. Is linux-arm64 wanted as additional nightly coverage? If yes, it is a
   separate matrix entry, not a replacement for x86_64.
4. Approve the security policy in §5: all-external-contributor approval,
   read-only fork token, main/tag rulesets, CODEOWNERS, release environment.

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
```

Run references: `49783235713`, `49776344754`, `49780187646`, `49786017924`,
`49764804652`, `49778317969`, `49809950784`, `49816770563`, `49791858991`,
`49827129030`. The queue snapshot is 2026-12-16T15:29Z.
