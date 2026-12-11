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
- [ ] 3.4 After the PR opens, its checks page MUST show exactly one `test` /
      `test-windows` pair for the head SHA (reviewer verifies; `act` is not
      available here).

## 4. Remaining #212 scope (not this PR)

- Self-hosted Windows runner with the Owner-provided label.
- Parallel cross-compile / job splitting.
- Stateful cache warm on the stateful runner.
- Optional `conformance.yml` duplicate-trigger cleanup.
