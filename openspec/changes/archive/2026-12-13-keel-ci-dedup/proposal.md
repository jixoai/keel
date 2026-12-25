# Proposal: keel-ci-dedup

> Issue: jixoai/keel#212 (P1, `track:infra`). Base: `origin/main` @ `f7dfe20b`.
> This is slice 1 of #212: remove the duplicate full run. The self-hosted
> Windows runner, parallel cross-compile and stateful cache stay out.
>
> Slice 1b (concurrency, §5 of `tasks.md`) landed separately as `878a7087`
> before this delta was written. It is recorded here because it belongs to the
> same requirement family and this change is still open; the landing-order
> deviation is recorded on #212 rather than hidden.

## Why

Issue #212 reports that CI takes too long. One measurable waste: PR #213 head
`5b22bbf7` produced two full CI runs for the same SHA — push run `48848133856`
and pull_request run `48848143033`. The `test` job took 23m11s, so the duplicate
burned about 23 runner-minutes and queued the same revision twice.

Root cause: `ci.yml` declares a bare `on: push:`, so every commit on a PR branch
emits both a `push` event and a `pull_request` event, and both start the full
workflow (`test`, `test-windows`, `image`, `citations`). The branch push is
already covered by the PR event.

Trigger audit of the other workflows (reported, not changed here):

- `conformance.yml` has a path-filtered `push:` plus the same `pull_request:`
  paths, so it independently duplicates PR runs on those paths. Out of scope.
- `site.yml` is `push: branches: [main]` with site paths; it never runs for PR
  branches.
- `release.yml` is `push: tags: ["v*"]` plus manual dispatch; tag-only.

## What Changes

- `.github/workflows/ci.yml`: `push:` gains `branches: [main]`. A PR branch is
  covered once by `pull_request`; pushes to `main` still run; `workflow_dispatch`
  and the nightly `schedule` are unchanged.
- Add a short trigger comment recording the dedup and that release packaging
  stays tag-only in `release.yml`.
- No job, step, timeout, runner label or release workflow changes.

## Capabilities

### New Capabilities

(none)

### Modified Capabilities

- `ci`: add a one-run-per-PR-revision trigger requirement, and narrow the
  Windows gate's push wording from every push to pushes to `main` plus pull
  requests.

## Impact

- `.github/workflows/ci.yml` (trigger only).
- `openspec/specs/ci/spec.md` via this change's delta (merged on archive).
- No runtime, product, test or release behavior.
