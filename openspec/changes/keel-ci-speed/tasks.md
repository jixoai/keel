# Tasks: keel-ci-speed

> Issue: jixoai/keel#424. Base: `origin/main` @ `3de8f831` (includes #429 nsh
> 0.10.0 and #426's decision record). The decision-record PR was docs-only;
> #434's implementation landed in PR #436 and is tracked in §5. The
> implementation branch was rebased onto `576ca4d0` after #439.

## 1. Evidence

- [x] 1.1 Collect recent CI job/step timings with
      `node scripts/ci-timings.mjs <run>` and
      `gh run view <run> --json jobs`: runs `49783235713`, `49776344754`,
      `49780187646`, `49786017924`, `49764804652`, `49778317969`.
- [x] 1.2 Measure the historical queue: at 2026-12-16T15:29Z, `49809950784`,
      `49816770563` and `49791858991` had all Linux jobs green and only
      `test-windows` queued (1h16m, 1h50m, 3h27m). `49827129030` (schedule) was
      displaced with zero jobs after 20.9m.
- [x] 1.3 Inspect the org runner groups: Windows runners were in `Default`
      (`allows_public_repositories:false`); `Pub` allows public repositories
      but had no repository selected and only a macOS runner.
- [x] 1.4 Inspect the cache: the post-#309 path set makes the old shard caches
      unrestorable; the new key is never saved (`produced=false`); the
      repository total is 10.41 GB against a 10 GB quota, with ~6.9 GB of
      tag-scoped release caches.
- [x] 1.5 Inspect the security settings: fork approval was
      `first_time_contributors`; `main` was unprotected; no tag ruleset, no
      CODEOWNERS, no `release` environment; `can_approve_pull_request_reviews`
      was true.
- [x] 1.6 Record the 15:44Z ops update: `WIN_POOL`/`MACOS_POOL` deleted
      (`GET .../actions/variables` total_count 0); Release rerun on hosted;
      #426's stale run `49835737185` cancelled; the other stale runs still need
      cancel/rerun.

## 2. Decision record

- [x] 2.1 Write `docs/ci-speed.md` with the critical path, top removable costs,
      queued-fallback analysis, external-contribution policy and low-risk
      backlog.
- [x] 2.2 Record the decisions in `design.md` and the policy delta in
      `specs/ci/spec.md`.

## 3. Follow-ups (implemented by #434 in PR #436)

- [x] 3.1 Ops: `WIN_POOL`/`MACOS_POOL` deleted at 2026-12-16T15:44Z; Release
      rerun on hosted; #426's stale run `49835737185` cancelled. The other
      stale runs (`49809950784`, `49816770563`, `49791858991`) need their
      owners to cancel/rerun.
- [ ] 3.1b Re-enable a self-hosted pool only after `all_external_contributors`,
      required workflow-diff review (CODEOWNERS), `Pub` group membership for
      this repository, and ephemeral/JIT isolation; a `runs-on` fork expression
      is not a boundary.
- [ ] 3.2 Add the fork-PR guard to the self-hosted `runs-on` expressions as
      defense-in-depth: fork PRs route to hosted; same-repo/main may use the
      pool variable. This does not replace approval, workflow-diff review or
      runner isolation.
- [x] 3.3 Move the board browser gate and headless mount gate into one
      `web-extras` job that starts with the three suite shards; keep shard a to
      the full TUI suite only. Implemented in #434: implementation run
      `49903943220` has `web-extras` 17.0m in parallel with `web-tests (a)`
      18.0m (suite 17.62m).
- [x] 3.4 Gate the non-chaos jobs on `schedule` or move `chaos-nightly` to its
      own workflow with its own schedule. Implemented in #434: `chaos.yml`
      owns `0 4 * * *`, `workflow_dispatch` and the `chaos-*` concurrency
      group; `ci.yml` has no `schedule` trigger.
- [x] 3.5 Delete tag-scoped and shard-suffixed cache entries; repair or remove
      the post-suite save step. Done 2026-12-16: 18 entries / 7,060.9 MiB
      deleted (15 tag-scoped, 3 shard-suffixed), 30 entries / 10,132.8 MiB ->
      12 / 3,071.9 MiB; save path corrected to `~/.nsh/target` +
      `~/.nsh/builds`, `produced=true` in `49903943220`.
- [x] 3.6 Fold `citations` and `image` into `gates` (or run them only on main
      pushes, not the chaos-only nightly) and measure the job-count/check-name
      effect. Implemented in #434: both are steps in `gates`, the PR graph is
      9 jobs, and the `citations`/`image` check names are gone (no branch
      protection currently requires them).
- [ ] 3.7 Add a docs/site-only path filter with a stable aggregate `ci-ok`
      check.
- [ ] 3.8 Apply the security policy: `all_external_contributors`, read-only
      token, `can_approve_pull_request_reviews=false`, main/tag rulesets,
      CODEOWNERS, `release` environment, SHA pinning.
- [ ] 3.9 Evaluate the same-run NSH build artifact fan-out after 3.3; do not
      revive the cross-run host cache without an input-hash proof.
- [ ] 3.10 Rebase the implementation PRs on `e510867e` (nsh 0.10.0).

## 4. Sequencing and gates

- [x] 4.1 The decision-record PR made no `.github/workflows/**` edit. #434's
      implementation (PR #436) changes `.github/workflows/ci.yml` and adds
      `chaos.yml`; the branch is rebased on `3de8f831` (nsh 0.10.0 + #426).
- [x] 4.2 `openspec validate keel-ci-speed --strict` green.
- [x] 4.3 `node site/scripts/check-citations.mjs` green (no site citation lock
      change; new doc is not a site page).
- [x] 4.4 Not applicable: this PR does not change `AGENTS.md`, a routing
      document or a skill, so `pnpm agents:check` is not required. Run it if a
      follow-up touches the routing table or `.agents/skills/`.
- [x] 4.5 Markdown links in the changed docs checked; no local dead links.

## 5. Implementation (#434, this PR)

- [x] 5.1 `web-extras`: move the wasm toolchain, board browser geometry gate and
      headless mount-count gate out of `web-tests (a)` into one parallel job
      that starts with the suite shards; keep shard a to the full TUI suite.
      Same fail-closed steps, same cold-cache build, no second browser run.
- [x] 5.2 Nightly: move `chaos-nightly` to its own `chaos.yml` workflow with its
      own schedule and concurrency group; remove `schedule` from `ci.yml` so a
      nightly cannot run or displace the pull-request gates / main push.
- [x] 5.3 Cache: delete the tag-scoped release entries and the shard-suffixed
      `nsh-web-tests-*` entries after confirming no active run needs them; fix
      the post-suite save path to the directories nsh 0.10 actually produces,
      with a named skip when they are absent.
- [x] 5.4 Evidence: record the before/after PR run ids and wall times, the
      red-path run (broken board browser assertion -> `web-extras` red), the
      cache ids/names/sizes deleted, and the local gates. Recorded in
      `evidence/impl-434.md`: before `49875019735` 35.0m, after `49903943220`
      21.2m, red path `49888847375`, cache IDs/sizes, local gates.
- [x] 5.5 Run `node scripts/web-tests-shards.mjs --check`,
      `node scripts/race-shards.mjs --check`, workflow YAML parse,
      `node site/scripts/check-citations.mjs`, and `git diff --check`.
- [x] 5.6 Do not change `release.yml` tag triggers/assets, do not add a fourth
      race shard, do not re-chain `needs`, and do not merge.
- [x] 5.7 Low-risk offset: fold `citations` and `image` into `gates` (steps,
      not jobs), keeping the PR graph at 9 jobs with `web-extras` and
      preserving fail-closed behavior; the two check names are removed and no
      branch protection currently requires them.
- [x] 5.8 Docker Hub mirror (#444): `gates`/`race` and `chaos.yml` pull
      `public.ecr.aws/docker/library/postgres:18`, and the Dockerfile build
      stage pulls `public.ecr.aws/docker/library/golang:1.27.3`, after Docker
      Hub anonymous pulls failed with `authentication required` / 429 on hosted
      runners; no port, healthcheck or credential change.
