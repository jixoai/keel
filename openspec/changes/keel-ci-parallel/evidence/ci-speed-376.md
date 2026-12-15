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

| group | weight | packages | DSN-using packages |
|---|---:|---:|---:|
| a | 567.0s (9.45m) | 48 | 12 |
| b | 565.0s (9.43m) | 48 | 9 |
| c | 566.0s (9.43m) | 49 | 16 |

`node scripts/race-shards.mjs --check`: `145 packages (a=48, b=48, c=49);
union equals go list ./... and no package is duplicated`.

### Equivalence proof (split vs one database)

37 DSN-using packages, run twice against fresh PostgreSQL 18 containers:
baseline against one database, then the same packages split across three
databases (`g_a`/`g_b`/`g_c`) exactly as the three jobs will.

```
DSN packages per group 12 9 16 total 37
baseline pkgs 37 split pkgs 37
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
