# Proposal: keel-ci-parallel

> Issue: jixoai/keel#212 (P1, `track:infra`). Slice 2 and 3 of #212: split the
> one long Go job into a fast gate lane and a race lane, and cut the web/TUI
> gate's wall time by widening the measured shards from two to three, without
> weakening any check. Slices 1 (`keel-ci-dedup`) is already on `main`.
>
> This delta also carries the #376 slice (Owner plan, 2026-12-15): cache
> ownership (P0), the race lane split into measured package groups (P2), image
> independence, and per-run timing (P3), and the #400 slice (2026-12-16): an
> undeclared shard entry auto-places deterministically instead of reddening a
> PR, and every shard failure ends with the exact regenerate command. All three
> issues modify the same `ci` requirements, so they share one pending delta
> rather than stacking deltas that would overwrite each other at archive.

## Why

Issue #212 is "CI takes too long". The measured baseline for the two most
recent full runs is:

| job | run 48974028108 (PR) | run 48976643418 (push to main) |
|---|---:|---:|
| `test` | 25m45s, of which `go test -race` 21m24s | `go test -race` 21m29s |
| `web-tests (a)` | 18m54s, suite 17m25s | 23m52.8s, suite 20m22.0s |
| `web-tests (b)` | 20m14s, suite 18m34s | 22m39.7s, suite 19m15.0s |
| `test-windows` | 11m57s | 10m24s (go test 10m24s) |
| `citations`, `image` | <2m | <2m |

The critical path is therefore two ~23-minute web shards and one ~21-minute
race step, not the Windows machine. Two structural wastes:

1. The single `test` job serializes 20 sub-minute static gates behind
   `go test -race`. A lint failure waits ~21 minutes for the race verdict; a
   race failure waits behind every lint step. Nothing about either half needs
   the other's result.
2. Every `web-tests` shard pays ~13-14 minutes of the *same* NSH `nsh-extra`
   Rust build plus the TUI development host before its first test, even with a
   warm `actions/cache` restore. With two shards, the parallelizable test work
   is ~10 minutes each, so the shard count, not the machine, is the lever: a
   third shard cuts that to ~6.3 minutes.

## What Changes

- `.github/workflows/ci.yml`: split `test` into `gates` (all Node/NSH lints,
  gofmt, vet, hotrestart platform builds, `go test -tags pgtest`, `go build`,
  size/RSS fixtures, plugin catalog) and `race` (`go test -race -p 1 -timeout
  30m ./...`). `image` requires both. Same commands, one job each; no
  `continue-on-error`, no filtering, no retry.
- `.github/workflows/ci.yml`: `web-tests` matrix grows to `[a, b, c]`, and a
  self-hosted runner reuses `~/.cargo/targets` and `~/.nsh/{nshms,builds}` in
  place instead of restoring an archive (`if: runner.environment ==
  'self-hosted'`); hosted runners keep `actions/cache@v4`.
- `scripts/shard-autogroup.mjs` (new, issue #400): one deterministic rule for
  both manifests — digest = sha256 of the UTF-8 entry path; weights from the
  DECLARED baseline only (`cap = max(load) + 1`, `weight_g = cap - load_g`,
  tenths divided by gcd); `x = digest mod sum(weight)` walked over the sorted
  group names to the first cumulative weight above `x` (equal loads reduce to
  `digest mod groupCount`) — plus the exact regenerate command every failure
  block ends with. The placement depends on the entry and the declared manifest
  only, never on sibling undeclared entries.
- `scripts/race-shards.mjs` and `scripts/web-tests-shards.mjs`: `--check`,
  `--diff`, `--print` and `run` resolve the effective split (declared + auto),
  so an undeclared package or test file is covered instead of failing; a
  declared entry outside the tree, a duplicate or a bad group set still fails;
  `--generate` records the effective split additively (no declared member
  moves, byte-stable output).
- `scripts/web-tests-shards.json` + `scripts/web-tests-shards.mjs` +
  `scripts/web-tests-shards.test.mjs`: three disjoint, exhaustive shards
  balanced from the per-file runtimes of run 48976643418 by greedy
  longest-processing-time with a 1s-per-file margin; `SHARD_NAMES`, the manifest
  and the `ci.yml` matrix must agree or `--check` fails.
- `openspec/specs/ci/spec.md` (via this delta): the `test` job becomes the
  `gates` + `race` pair, and the observed fixed per-shard cost becomes a
  recorded constraint on the shard count.
- `docs/WEBUI.md`: records the three-shard decision, the fixed-cost arithmetic
  and the expected ~21 minute wall time, replacing the two-shard paragraph.
- `docs/PLUGIN-CATALOG.md`: names the `gates` job (the catalog check moved with
  the split).

## Capabilities

### New Capabilities

(none)

### Modified Capabilities

- `ci`: requirement "Web/TUI gate runs beside the Go gates" now names `gates`,
  the three `race` groups and `image` (which no longer waits for a Go lane);
  requirement "Runtime budget and deterministic sharding" records the fixed
  per-shard build cost and the three-shard decision.
- `ci` (issue #376 slice): "The Go gate is two parallel lanes" now describes
  the race lane as three package groups with their own PostgreSQL databases;
  two new requirements fix cache ownership (one identity, main-only saves) and
  restore-only release caches on a tag.
- `ci` (issue #400 slice): "The race lane runs in three package groups" now
  says an undeclared package auto-places (rather than reds) while a duplicate
  still fails; two new requirements pin the deterministic auto rule and the
  failure text that ends with the exact regenerate command.

## Impact

- Issue #376 slice (measured baseline 35.5–45.2m): the race lane's 30.0–36.2m
  one-job serial run becomes three groups of 575.8/575.8/574.8s (≈9.6m each)
  of measured per-package weight, so the run's end is set by the web shards
  (~23–26m measured) instead of `race` + a trailing `image`. `image`'s 1.2–1.6m moves into the
  first wave. Cache: 396 MB of duplicate shard entries collapse to one
  main-owned identity, and tag saves stop growing a 6.90 GB tag-scoped pile.
  The full numbers and the local equivalence proof are in
  `evidence/ci-speed-376.md`.
- CI wall clock: 35.5–45.2m before; the race lane now ends in ~10.5–14m and
  the web shards set the floor. The pre-rebase run measured 23.1m; the final
  delivered head (05ad827e, run 49643782327) measured 23.1m wall with
  `web-tests (a)` 22.7m, while an earlier green head `aa3c877b` measured
  26m46s / 26.4m (all recorded in `evidence/ci-speed-376.md`).
- Runner minutes: +2 extra `web-tests` jobs (~13 min build each, ~6 min tests
  each) against two jobs of ~23 and ~20 minutes. Costs rise on hosted runners
  while the critical path falls; on a self-hosted pool the build cache is
  reused in place and only the test work repeats.
- Issue #400 slice: an undeclared entry no longer reds a PR. Before, a branch
  cut from an older main failed on a sibling's new package
  (`internal/webpush` red #392, `internal/fetchurl` red #399); now `--check`
  places it (pure function of the path against the declared baseline: digest
  mod the summed deficit weights, walked over sorted group names), prints the
  placement with its digest, and the job runs
  it under the same `-race -p 1` lane. A regeneration becomes optional for a
  new entry and remains the way to record it; a declared entry outside the
  tree, a duplicate or a bad group set still fails, and every failure block
  ends with
  `node scripts/race-shards.mjs --generate && node scripts/web-tests-shards.mjs --generate`.
  No gate is lowered: same `-p 1`, same own PostgreSQL per race job, `-race`
  on every package, no web `--filter` or retry.
- No product code, no test file content, no release behavior changes.
