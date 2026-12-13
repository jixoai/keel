# Tasks: keel-ci-dedup

> Issue: jixoai/keel#212. Base: `origin/main` @ `f7dfe20b`. This PR is the
> duplicate-trigger slice only; self-hosted Windows, parallel cross-compile and
> stateful cache remain in #212.

## 1. Evidence

- [x] 1.1 Duplicate runs for the same SHA on PR #213 head `5b22bbf7`: push run
      `48848133856` and pull_request run `48848143033`; `test` took 23m11s.
- [x] 1.2 Trigger audit of `.github/workflows/`: `ci.yml` had a bare `push`;
      `conformance.yml` has a path-filtered `push` plus the same
      `pull_request` paths (also duplicates PR runs; reported, not changed);
      `site.yml` pushes on `main` only; `release.yml` pushes on `v*` tags only.

## 2. Change

- [x] 2.1 `ci.yml`: `push:` becomes `push: branches: [main]`.
- [x] 2.2 Trigger comment explains the dedup and that tag builds stay
      `release.yml`-only.
- [x] 2.3 No jobs, steps, timeouts or runner labels changed; `release.yml`
      untouched.

## 3. Proof

- [x] 3.1 Ruby YAML parse of the old (HEAD) and new file:
      old `{"push"=>nil, "pull_request"=>nil, "workflow_dispatch"=>nil,
      "schedule"=>[{"cron"=>"0 4 * * *"}]}`;
      new `{"push"=>{"branches"=>["main"]}, "pull_request"=>nil,
      "workflow_dispatch"=>nil, "schedule"=>[{"cron"=>"0 4 * * *"}]}`.
- [x] 3.2 Job names identical before/after (`diff` empty): `test`,
      `test-windows`, `image`, `citations`, `chaos-nightly`.
- [x] 3.3 `openspec validate keel-ci-dedup --strict` green.
- [x] 3.4 After the PR opens, its checks page MUST show exactly one `test` /
      `test-windows` pair for the head SHA. Verified on #263's run
      (`citations`/`gates`/`test-windows`/`web-tests a,b,c` each appear once;
      the concurrency block from #262 then supersedes rather than duplicates).

## 4. Remaining #212 scope (not this PR)

- Self-hosted Windows runner with the Owner-provided label.
- Parallel cross-compile / job splitting.
- Stateful cache warm on the stateful runner.
- Optional `conformance.yml` duplicate-trigger cleanup.

## 5. Concurrency slice (landed after the trigger slice, same change)

> The code landed as `878a7087` (PR #262) before this delta was written; the
> delta records it rather than pretending it was planned first. This is the
> honest order, not the prescribed one — recorded on #212.

- [x] 5.1 `ci.yml` declares a workflow-level concurrency group
      `ci-${{ github.workflow }}-${{ github.ref }}` with
      `cancel-in-progress: ${{ github.event_name == 'pull_request' }}`.
- [x] 5.2 Motivating measurement: eight runs queued at 09:36:12Z; `gates` waited
      13.5 min then worked 3.0 min; `race` waited 13.8 min then worked 27.4 min
      (run `49093549085`, old workflow file).
- [x] 5.3 Live proof of supersession: four commits on one PR branch produced four
      `pull_request` runs; each superseded run was cancelled within ~20–30s and
      the last ran green (8/9, `chaos-nightly` skipped) at 11:15:06Z.
- [x] 5.4 Cross-workflow isolation audited by reading each workflow's `name:`
      (`site-pages`, `release-<ref>`, and `conformance.yml` has no block), so the
      groups cannot collide. **Isolation itself is reasoned from per-group
      semantics, not observed** — no push/nightly/PR collision happened in the
      window. The earlier claim that run `49098775107` proved isolation is
      retracted: that run executed main's pre-change workflow.
- [x] 5.5 Correction recorded: a `schedule` event runs EVERY job without an
      `if:`, so the nightly holds the shared `main` group for ~23.3 min
      (run `49014898679`), not the 10-minute chaos budget. A main push in that
      window queues rather than cancels.
- [x] 5.6 actionlint v1.7.12 from source: 0 errors on all four workflows;
      negative control (`cancel-in-progress: ${{ github.event_name }}`) fails
      with `type of expression must be bool`, proving the lint is not vacuous.
- [x] 5.7 A `CONFLICTING` pull request produces **no** `pull_request` run at all
      (GitHub cannot compute the merge ref). Verified with
      `gh api .../actions/runs?head_sha=<sha>` → `total_count: 0` while
      `mergeable=CONFLICTING`. Rebase first; `workflow_dispatch` is a stopgap
      only. Recorded in the `github-collab` skill §8.2.
