# Evidence for #376 (keel-ci-speed slice)

All numbers are from `gh run view <id> --json jobs` / `scripts/ci-timings.mjs`
and local runs on this machine. No estimate is presented as a measurement.

## 1. Baseline: six completed runs

Run wall and per-job duration (minutes). Queue waits are excluded; they are
runner-capacity noise, not work.

| job | 49584616783 | 49585336623 | 49585627959 | 49585655706 | 49581384847 | 49586252274 |
|---|---:|---:|---:|---:|---:|---:|
| `race` | 30.0 | 36.2 | 35.0 | 31.9 | 33.1 | 35.6 |
| `web-tests (a)` | 22.4 | 22.4 | 26.1 | 22.8 | 25.6 | 22.8 |
| `web-tests (b)` | 16.0 | 18.9 | 19.0 | 21.6 | 18.2 | 18.7 |
| `web-tests (c)` | 23.3 | 19.8 | 23.6 | 20.1 | 23.1 | 20.1 |
| `test-windows` | 15.5 | 11.7 | 14.8 | 10.2 | 17.4 | 10.8 |
| `gates` | 4.8 | 4.2 | 4.9 | 4.5 | 5.3 | 5.4 |
| `citations` | 0.3 | 0.3 | 0.5 | 0.4 | 0.3 | 0.3 |
| `image` | 1.6 | 1.3 | 1.4 | 1.4 | 1.4 | 1.2 |
| run wall | 35.5 | 43.3 | 40.3 | 45.2 | 40.7 | 40.4 |

## 2. Race lane composition (run 49585655706)

`go test -race` step: **30m52s**. Per-package durations: 119 of 145 packages
reported one; the sum is **25.9 minutes**, so ~5 minutes is compile/link and
~26 minutes is real test work that `-p 1` serializes.

Longest packages: `internal/store` 306.1s, `internal/harnessapi` 246.6s,
`cmd/keel` 186.6s, `internal/kernel` 102.0s,
`internal/store/sqliteadapter` 80.1s, `internal/harnessext` 55.0s,
`internal/boardintegration` 53.2s, `internal/httpapi` 46.3s,
`internal/pluginhost` 45.2s, `internal/agent` 40.5s.

## 3. Race group split (scripts/race-shards.json)

Greedy longest-processing-time over the measured durations, 1s margin, all 145
packages (26 without a duration get the same 1s margin).

Pre-rebase measurement (145 packages, from run 49585655706):

| group | weight | packages | DSN-using packages |
|---|---:|---:|---:|
| a | 567.0s (9.45m) | 48 | 12 |
| b | 565.0s (9.43m) | 48 | 9 |
| c | 566.0s (9.43m) | 49 | 15 |

Shipped manifest after rebasing onto main @ `fdb99532` (which added
`internal/webpush`) and running `--generate` — 146 packages:

| group | weight | packages | DSN-using packages |
|---|---:|---:|---:|
| a | 575.8s (9.60m) | 48 | 12 |
| b | 575.8s (9.60m) | 49 | 10 |
| c | 574.8s (9.58m) | 49 | 14 |

The DSN column is the count of manifest packages whose own directory has a
`.go` file containing `KEEL_TEST_DSN`, computed against the shipped head as:

```
grep -rl 'KEEL_TEST_DSN' --include='*.go' . \
  | sed 's|/[^/]*$||' | sed 's|^\./||' | sort -u
# then map each path to github.com/jixoai/keel/<path> and count per
# scripts/race-shards.json group -> 12 / 10 / 14, total 36
```

(Only files directly in the package directory count; a recursive walk would
also attribute `internal/pluginstore/storeadapter` to its parent
`internal/pluginstore` and overcount by one.)

`node scripts/race-shards.mjs --check`: `146 packages (a=48, b=49, c=49);
union equals go list ./... and no package is duplicated`; `--diff` prints
`0 missing, 0 extra`. Both lines are in every race job's CI log.

### Equivalence proof (split vs one database)

The 36 DSN-using packages at the shipped manifest (12 / 10 / 14), run twice
against fresh PostgreSQL 18 containers: baseline against one database, then
the same packages split across three databases (`g_a`/`g_b`/`g_c`) exactly as
the three jobs will.

```
DSN packages per group 12 10 14 total 36
baseline pkgs 36 split pkgs 36
OUTCOME DIFFS 0
split FAILs []
```

Per-package `ok`/`FAIL` outcomes are identical, and no package failed. `-race`
was not enabled for this run (it adds instrumentation only, not different test
bodies or different PostgreSQL access); the CI jobs keep `-race` on every
package.

## 4. Cache audit (P0)

`gh api repos/jixoai/keel/actions/cache/usage`: **10,405,871,706 bytes in 27
entries** against a 10 GB limit.

| prefix | size | note |
|---|---:|---|
| `nsh-native-windows-…` | 4.95 GB | 5 entries (4 tag-scoped, ~989 MB each) |
| `nsh-native-macOS-…` | 2.10 GB | 3 entries (all tag-scoped, ~700 MB each) |
| `setup-go-*` | 1.50 GB | shared by every Go job |
| `setup-nsh-*` | 1.20 GB | the action's own distribution cache |
| `nsh-web-tests-*` | 0.40 GB | 3 entries, one per shard |
| `wasm-bindgen-*` | 0.24 GB | release web client |
| `node-cache-*` | 0.02 GB | site |

Tag-scoped total: **6.90 GB** (4 × 989 MB Windows + 4 × 700 MB macOS + 4 ×
setup-nsh copies).

The three `nsh-web-tests-…-a/-b/-c` entries were 132.26 / 132.25 / 132.05 MB
for byte-identical inputs: the only difference was the `-<shard>` suffix.
396 MB of quota for one identity.

Release tag runs already restore the default-branch cache (v0.21.0 log:
`Cache restored from key: nsh-native-windows-…` and the same for macOS,
`setup-nsh-*`, `setup-go-*`, `wasm-bindgen-*`), so a tag save is unreadable
afterwards while still counting toward the quota.

## 5. NSH host-binary caching: probed, deferred as unsafe

The 10m09s "development host for the terminal" build is the per-shard fixed
cost. Investigating whether it can be cached/distributed (Owner plan P1-4):

- A home containing `builds` + `nshms` + `target/debug/{tui-host,describe}`
  (77 MB) starts warm: `✓ built the development host for the terminal (426ms)`.
- Changing `web/nsh.json`'s `nsh-extra` features (`speech` → `speech,camera`)
  **does** rebuild (`Compiling nsh-extra … 4.6s`, host `12.2s`) — so the skip is
  not a bare file-existence check for this input.
- Changing `web/nsh.json`'s `version` correctly does **not** rebuild.

Conclusion: a stale host is not reachable by changing the app manifest, but the
check that produces "built already" is not documented in a way this change can
cite as hash-keyed, and a false-green TUI gate is worse than a 10-minute build.
The binary is therefore **not** cached or handed off in this change. It stays a
per-shard build, recorded as the next lever with the evidence above.

## 6. What the change does not claim

- Real CI durations after the change: measured only after this PR's first run
  (tasks §5). Local equivalence proof is not a CI measurement.
- Runner total minutes rise from the three race jobs (each pays setup-go and
  compile); wall clock is the metric this change targets.

## 7. After: the PR's own run (49618415013, head 1e52c71f)

`node scripts/ci-timings.mjs 49618415013`:

| job | before (6 runs) | after |
|---|---|---|
| `race` | 30.0–36.2m, one job | `race (a)` 13.4m, `race (b)` 13.7m, `race (c)` 13.7m (3 jobs) |
| `image` | 1.2–1.6m but queued 33.8–43.8m | 1.4m, started at 0.1m (first wave) |
| `gates` | 4.2–5.4m | 4.5m |
| `test-windows` | 10.2–17.4m | 14.1m |
| `web-tests (a)` | 22.4–26.1m | 22.8m |
| `web-tests (b)` | 16.0–21.6m | 17.4m |
| `web-tests (c)` | 19.8–23.6m | 18.3m |
| **run wall** | **35.5–45.2m** | **23.1m** |

Critical path moved from `race` to `web-tests (a)` (ends 23.1m), longest step
`full web/TUI suite (shard a)` 18.13m. Race groups are 3 × ~13.5m; the web
shards are now the floor, so a 4-way race split would not shorten the run.

### Delivered head (05ad827e, run 49643782327, green): **23.1m**

`node scripts/ci-timings.mjs 49643782327` at the final head `05ad827e`:
**23.1m** run wall, `web-tests (a)` **22.7m** (ends 23.1m), `web-tests (b)`
22.3m, `web-tests (c)` 20.4m; race groups (a) 10.5m, (b) 12.8m, (c) 13.9m;
`image` 1.2m (ends 1.5m); `gates` 4.9m; `test-windows` 15.0m. Longest step:
`full web/TUI suite (shard b)` 22.05m. Against the 35.5–45.2m baseline, the
honest "after" at the head that carries main's three extra commits
(#379/#380/#377), the `--generate` manifest, and the review P1 fixes is
**23.1m against 35.5–45.2m before**, with the web shard — not race — the
ceiling.

The wall clock is not flat run to run: an earlier green head at `aa3c877b`
(run `49631692828`, same 146-package manifest before the review P1 fixes)
measured **26m46s** end to end with `web-tests (a)` **26.4m**; race groups
were (a) 10.5m, (b) 12.5m, (c) 10.9m. That 26.4m shard is over the 25-minute
trigger, which is why the spec's 25-minute text is stated as the one-job
split trigger and the sharded gate's measured wall time must be reported per
run rather than claimed as a ceiling the gate is always under.

### 4-way split is measured but not taken

Same manifest weights (28.3m total, 1s margin): 2-way max 14.15m, 3-way max
9.45m, 4-way max 7.08m, 5-way max 5.67m. The observed job time is the weight
plus ~4m of setup + test-binary compile (13.4m observed against 9.45m weight).
At 3-way the whole race lane (~14.2–16.3m end) is already under the web
shards (~23.1m at the final head, 26.4m shard at `aa3c877b`), so a fourth
group would add a runner to every PR and change nothing in wall clock. That is why the split stops at three; the next lever is the
per-shard NSH build (§5).

### Cache in the live run

`web-tests (b)` restored `restore-key:
nsh-web-tests-Linux-0.9.0-f710db0f…-c` (the old shard-suffixed entry) because
the primary key now hashes `web/nsh.lock` + `web/nsh.json` and therefore
differs from the old lock-only keys. The restore-key fallback is what kept all
three shards warm during the transition; from the next main push on, the
primary key itself is the entry. The save step is correctly skipped on a PR
ref (`if` false), so no PR-scoped entry was written.

### Runner occupancy

`gh api repos/jixoai/keel/actions/runners` → `total_count: 0`: **no
self-hosted runners are registered on this repository.** Every job in
`49618415013` reports `labels: ["ubuntu-latest"]` or `["windows-latest"]` with
a distinct `runner_name` (`GitHub Actions 1000021162`…), i.e. GitHub-hosted
capacity. So the `gaubee-m6-local-02` contention observed by the coordinator is
not in this workflow's path; the Linux web shards and the macOS release legs do
not share a machine. Queue waits in the before-runs (up to 18.1m) are
hosted-capacity scheduling, not local CPU contention.
