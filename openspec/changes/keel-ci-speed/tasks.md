# Tasks: keel-ci-speed

> Issue: jixoai/keel#424. Base: `origin/main` @ `6079eaf9`.
> This PR is docs-only. `ci.yml` is deliberately untouched: `task/keel-nsh-010`
> owns the `setup-nsh` pins, cache keys and the `nsh-testing` wasm patch.

## 1. Evidence

- [x] 1.1 Collect recent CI job/step timings with
      `node scripts/ci-timings.mjs <run>` and
      `gh run view <run> --json jobs`: runs `49783235713`, `49776344754`,
      `49780187646`, `49786017924`, `49764804652`, `49778317969`.
- [x] 1.2 Measure the current queue: at 2026-12-16T15:29Z, `49809950784`,
      `49816770563` and `49791858991` have all Linux jobs green and only
      `test-windows` queued (1h16m, 1h50m, 3h27m). `49827129030` (schedule) was
      displaced with zero jobs after 20.9m.
- [x] 1.3 Inspect the org runner groups: Windows runners are in `Default`
      (`allows_public_repositories:false`); `Pub` allows public repositories
      but has no repository selected and only a macOS runner.
- [x] 1.4 Inspect the cache: the post-#309 path set makes the old shard caches
      unrestorable; the new key is never saved (`produced=false`); the
      repository total is 10.41 GB against a 10 GB quota, with ~6.9 GB of
      tag-scoped release caches.
- [x] 1.5 Inspect the security settings: fork approval is
      `first_time_contributors`; `main` is unprotected; no tag ruleset, no
      CODEOWNERS, no `release` environment; `can_approve_pull_request_reviews`
      is true.

## 2. Decision record

- [x] 2.1 Write `docs/ci-speed.md` with the critical path, top removable costs,
      queued-fallback analysis, external-contribution policy and low-risk
      backlog.
- [x] 2.2 Record the decisions in `design.md` and the policy delta in
      `specs/ci/spec.md`.

## 3. Follow-ups (not this PR)

- [ ] 3.1 Fix the Windows runner group: add `jixoai/keel` to `Pub` and move the
      four Windows runners, or `DELETE vars.WIN_POOL` so the job uses
      `windows-latest`. Verify with
      `gh api orgs/jixoai/actions/runner-groups/3/repositories` and
      `.../3/runners`.
- [ ] 3.2 Add the fork-PR guard to the self-hosted `runs-on` expressions:
      fork PRs go to hosted; same-repo/main may use the pool variable.
- [ ] 3.3 Move the board browser gate and headless mount gate into one
      `web-extras` job that starts with the three suite shards; keep shard a to
      the full TUI suite only.
- [ ] 3.4 Gate the non-chaos jobs on `schedule` or move `chaos-nightly` to its
      own workflow with its own schedule.
- [ ] 3.5 Delete tag-scoped and shard-suffixed cache entries; repair or remove
      the post-suite save step.
- [ ] 3.6 Fold `citations` and `image` into `gates` (or run them only on
      main/nightly) and measure the job-count/check-name effect.
- [ ] 3.7 Add a docs/site-only path filter with a stable aggregate `ci-ok`
      check.
- [ ] 3.8 Apply the security policy: `all_external_contributors`, read-only
      token, `can_approve_pull_request_reviews=false`, main/tag rulesets,
      CODEOWNERS, `release` environment, SHA pinning.
- [ ] 3.9 Evaluate the same-run NSH build artifact fan-out after 3.3; do not
      revive the cross-run host cache without an input-hash proof.
- [ ] 3.10 Rebase the implementation PRs on the nsh 0.10.0 head.

## 4. Sequencing and gates

- [x] 4.1 No `.github/workflows/**` edit in this PR; no `ci.yml` conflict with
      `task/keel-nsh-010`.
- [x] 4.2 `openspec validate keel-ci-speed --strict` green.
- [x] 4.3 `node site/scripts/check-citations.mjs` green (no site citation lock
      change; new doc is not a site page).
- [x] 4.4 Not applicable: this PR does not change `AGENTS.md`, a routing
      document or a skill, so `pnpm agents:check` is not required. Run it if a
      follow-up touches the routing table or `.agents/skills/`.
