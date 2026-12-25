# Design: keel-ci-speed

> Issue: jixoai/keel#424. Full evidence, run IDs and tables are in
> `docs/ci-speed.md`; this file records the decisions and the rejected
> alternatives the spec delta depends on.

## Context

The measured facts at audit base `origin/main` @ `6079eaf9` (2026-12-16); the
branch is rebased on `e510867e` (nsh 0.10.0).

- `test-windows` was the only queued job: 1h16m–3h27m while its work is
  10.5–16.5m. Until 2026-12-16T15:44Z, `WIN_POOL` selected self-hosted Windows
  labels, but the runners are in the org `Default` group
  (`allows_public_repositories:false`), and this repository is public. The
  `Pub` group allows public repositories but has zero selected repositories and
  only a macOS runner. The Owner deleted `WIN_POOL`/`MACOS_POOL` at 15:44Z;
  `test-windows` and Release now use hosted runners.
- After the #392 split, a clean run is 21.6m (`49783235713`). The slow runs are
  40.8m (`49786017924`, #417/#309 merge, cold cache) and 37.8m (`49776344754`,
  11.2m shard-a queue). `web-tests (a)` is the critical path at 26.6–34.8m
  because it runs the suite plus the board browser gate (6.53m) and the headless
  mount gate (5.23m) serially.
- The `schedule` event runs the whole workflow: run `49014898679` held the
  `main` group for 23.3m; run `49827129030` was displaced with zero jobs after
  20.9m when a main push arrived.
- The cache is not restorable after #309's path-list change and is never saved
  (`produced=false`); the repository cache total is 10.41 GB against a 10 GB
  quota, with ~6.9 GB of tag-scoped release caches.

## Decisions

### D1: No automatic hosted-to-self-hosted fallback

`runs-on` has no alternates. A self-hosted job whose labels match no reachable
runner queues until a runner appears (24h platform cancellation), and a queued
job cannot be re-targeted. Probe + dispatch is rejected for real blockers, not
authentication: `GITHUB_TOKEN` with the required `actions: write`/`contents:
write` permission can create `workflow_dispatch`/`repository_dispatch` runs. It
still cannot retarget a job whose `runs-on` is already evaluated; it duplicates
the run; the second run has different check-run identities; cancelling the
original leaves its checks cancelled/red; and the dispatch workflow is a
privileged trusted surface that must not process untrusted fork input.

Instead:

- GitHub-hosted is the default for all jobs. Self-hosted is used only for
  trusted events (push to `main`, same-repository pull requests,
  schedule/dispatch) and only through a repository variable whose runner group
  is verified reachable.
- A `runs-on` fork-PR expression is routing, not a security boundary. A
  `pull_request` run uses the PR merge commit's workflow file, so a fork can
  edit `.github/workflows/**` to target self-hosted labels after approval. Do
  not re-enable `WIN_POOL`/`MACOS_POOL` for this public repository until
  `all_external_contributors` approval, required workflow-diff review,
  runner-group access (the `Pub` group must include this repository), and
  ephemeral/JIT isolation are in place; the variables are unset now.
- A health check (scheduled or pre-release) alerts or resets the variable when
  the selected group has no online runner. This steers future runs; it is not a
  per-job fallback.
- If queue remains a problem, the next lever is a plan upgrade (Team = 60
  concurrent hosted jobs) or a static trusted-event self-hosted x64 lane, not
  probe + dispatch.
- linux-arm64 is additional coverage. It must not replace the x86_64 lane, and
  it must not silently change native build targets (`keel-linux-arm64`) or the
  `image` target.

### D2: External contributions require approval for every outside contributor

Set the repository policy to `all_external_contributors` (UI: "Require approval
for all external contributors"; older label: "all outside collaborators").
Keep fork PRs on a read-only `GITHUB_TOKEN` with no secrets. Never use
`pull_request_target` or `workflow_run` to check out or execute fork code.
Protect `main` and `v*` tags, require Code Owner review for
`.github/workflows/**` and `scripts/**`, and add a `release` environment with
required reviewers for the packaging jobs (both tag push and manual dispatch).
Approval is not a substitute for reviewing the workflow diff: an approved
malicious workflow can still run. The approval policy, required workflow-diff
review, and ephemeral/JIT runner isolation are the fork-PR controls; a
`runs-on` expression is not.

### D3: The web critical path must isolate one-file target gates

The three suite shards run `nsh test --target tui` only. The board browser
geometry gate (`--target web`) and the headless mount-count gate run in a
separate `web-extras` job that starts in the first wave. The gates stay
fail-closed and keep their current coverage; they are not deleted, filtered or
made `continue-on-error`. The extras job may run both one-file gates
sequentially; it is still off the critical path because each suite shard is
longer than the extras.

### D4: The nightly schedule runs only the nightly soak

The 04:00 schedule must not run `gates`, `race`, `web-tests`, `test-windows`,
`image` or `citations`. Either add an event condition to those jobs or move
`chaos-nightly` to its own workflow. A separate workflow is preferred because
it also removes the shared `ci-CI-refs/heads/main` concurrency group, so a
pending nightly cannot displace a main push.

### D5: CI cache identity and quota

The web-test cache keeps one identity per `web/nsh.lock`/`web/nsh.json` (no
per-shard suffix). A save verifies that the cacheable paths exist after the
build and reports a named skip otherwise. Tag-scoped release caches are not
saved; existing tag-scoped and shard-suffixed entries are removed so they
cannot evict live CI caches. The cache is not described as removing the NSH
compile: the measured cache contains crate downloads/NSH dirs, and the
workspace Rust build remains the dominant cost.

## Rejected alternatives

- **Fourth race shard.** Race is 9.3–17.4m, already below the web lane; a fourth
  job adds a runner without reducing wall time.
- **Re-adding `needs` to `image`.** #392 correctly removed it; `image` builds
  nothing downstream consumes.
- **Re-introducing per-shard cache suffixes.** They duplicate ~132 MB three
  times and caused the current stale-cache confusion.
- **Cross-run prebuilt NSH host cache.** #392 deferred it because the "built
  already" trust is not input-hash keyed. A stale host would make the TUI gate
  false-green. A same-run artifact fan-out is a different, unproven option and
  is left as a follow-up.
- **Probe + dispatch fallback.** See D1.
- **Running fork PRs on self-hosted runners.** GitHub's own guidance says
  self-hosted runners should almost never be used for public repositories; the
  current static runners are not an ephemeral sandbox.

## Failure modes and mitigations

| Failure | Mitigation |
|---|---|
| Pool variable points at an unreachable group | Default to hosted; health check resets/alert; verify group selected repositories before setting the variable |
| Self-hosted runner offline | Job queues up to 24h; health check + documented cancel/rerun; keep hosted default for untrusted events |
| Fork PR reaches a self-hosted label | Approval + required workflow-diff review + ephemeral/JIT isolation; keep the pool unset; a `runs-on` expression is not a boundary |
| arm64 becomes the only coverage | Keep x86_64 jobs; arm64 is an additional matrix/nightly entry |
| Web extras lengthen the run | Combine extras into one job; offset job count by folding `citations`/`image` into `gates` |
| Cache save fails after a path change | Explicit `produced` check; delete stale identities; do not poison the primary key |
| Nightly blocks main | Separate workflow or per-job schedule condition |

## Sequencing

1. nsh 0.10.0 landed as `e510867e` (#429); it owns the `setup-nsh` pins, cache
   keys and the `nsh-testing` wasm patch removal.
2. Merge this docs-only change, rebased onto `e510867e`.
3. Implement the CI speed PRs rebased on `e510867e`. Re-enabling self-hosted is
   a separate, security-gated decision, not an ops step.

## Open questions

- Whether and when to re-enable a self-hosted pool under the approval,
  workflow-review and ephemeral/JIT controls.
- Owner choice between a Team plan upgrade and a self-hosted x64 Linux lane if
  the hosted queue becomes real for Linux.
- Whether linux-arm64 is wanted as additional nightly coverage.
