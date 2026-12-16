# Proposal: keel-ci-speed

> Issue: jixoai/keel#424. Base: `origin/main` @ `6079eaf9` (2026-12-16).
> This change is a decision record and a policy delta. It does not edit
> `.github/workflows/**`; the in-flight `task/keel-nsh-010` lane owns those
> lines.

## Why

CI takes 21.6–45.9 minutes on recent runs, and the Owner observes frequent
queueing. Recent run data shows three different problems, not one:

- The visible queue is `test-windows`: at 2026-12-16T15:29Z, three CI runs had
  every Linux job green while `test-windows` had been queued for 1h16m, 1h50m
  and 3h27m. `WIN_POOL` selects `self-hosted` Windows, but the four online
  Windows runners are in the org `Default` group, which disallows public
  repositories; the `Pub` group allows public repositories but has no
  repository selected and only a macOS runner.
- The post-#392 critical path is `web-tests (a)`: it serializes the full TUI
  suite with a 6.5m browser gate and a 3.5–5.4m headless gate, making it
  26.6–34.8m against 17.3–24.4m for shards b/c.
- The nightly `schedule` runs every CI job, not just the chaos soak, and holds
  the `main` concurrency group.

The repository also has no native queued-fallback, a weak fork-PR approval
policy (`first_time_contributors`), no branch/tag protection, no CODEOWNERS and
no release environment. The Owner asked whether a self-hosted linux-arm64
machine can be a fallback when hosted queues are long, and whether external
pull-request CI can require approval.

## What Changes

- Add `docs/ci-speed.md`: the measured audit, the queued-fallback analysis, the
  external-contribution policy, and a low-risk reduction backlog.
- Add this OpenSpec change with policy requirements for runner selection and
  queue safety, fork-PR approval, the web critical path, nightly isolation, and
  cache identity/quota.
- Add follow-up tasks; implementation is intentionally split into later PRs so
  it does not conflict with the nsh 0.10.0 upgrade.
- No workflow, script, runner, repository-setting, tag or release change in this
  PR.

## Capabilities

### New Capabilities

(none)

### Modified Capabilities

- `ci`: runner-pool selection and queue safety; external-contributor approval;
  the web/TUI critical-path shape; nightly isolation; cache identity and quota.

## Impact

- Documentation only: `docs/ci-speed.md`, `docs/workflow.md` (link/status),
  `docs/WEBUI.md` (link).
- OpenSpec: `openspec/changes/keel-ci-speed/` (proposal, design, tasks, `ci`
  spec delta).
- No runtime, product, test, workflow or release behavior changes.
- Follow-ups: fix the Windows runner group or unset `WIN_POOL`; split the web
  extras; gate the nightly; clean the cache quota; apply the security settings;
  implement the CI changes after nsh 0.10.0.
