# Tasks: keel-sqlite-driver-spike

> Spike for #22. Evaluation only: no production driver switch. Each item names
> its evidence so a reviewer can rerun it.

## 1. Scope and change

- [x] 1.1 Create this OpenSpec change with proposal, tasks and a
  `storage-sqlite` spec delta; state explicitly that the production default,
  root `go.mod` and release config are out of scope.
- [x] 1.2 Pin the comparison to `modernc.org/sqlite v1.63.0` and
  `github.com/liustack/sqlite v0.5.0`; record the Go/host baseline in
  `bench/results/environment.txt`.

## 2. Benchmark harness

- [x] 2.1 `bench/harness`: shared 64-goroutine workload over `database/sql`
  (WAL, `synchronous=NORMAL`, `foreign_keys=1`, `recursive_triggers=1`,
  2 MiB `cache_size`, 5s `busy_timeout`, `_txlock=immediate`); measures
  throughput, per-operation p50/p95/p99/max, `SQLITE_BUSY`/`SQLITE_LOCKED`,
  process RSS peak and DB/WAL size.
- [x] 2.2 `bench/modernc` and `bench/liustack`: independent modules because
  both drivers register `sqlite`; each reports driver-specific error codes
  (modernc extended `Code()`, liustack `Code()` + `ExtendedCode`).
- [x] 2.3 `bench/run.sh`: 3 repeats per shape, plus a `busy_timeout=0` probe;
  `bench/summarize.py` emits the median table.

## 3. Measurements

- [x] 3.1 Run 64 workers × 500 inserts for `tx batch=1` and `tx batch=10`;
  64 workers × 2000 inserts for autocommit; 3 repeats each.
- [x] 3.2 Record throughput, p50/p95/p99, BUSY/LOCKED, peak RSS and WAL/DB
  size in `bench/results/*.json` and `bench/results/TABLE.md`; summarize in
  `REPORT.md`.

## 4. Authorizer / connection hook

- [x] 4.1 Source review of liustack v0.5.0: `goClassify` is installed on every
  connection in `engine/os.c` for group-commit classification and replication
  guarding; package `sqlite` exports no `Authorizer`, `RegisterConnectionHook`
  or raw connection hook.
- [x] 4.2 A/B negative controls: `bench/authorizer/modernc` (real adapter
  guarded pool) denies all eight attacks with `SQLITE_AUTH`; 
  `bench/authorizer/liustack` allows drop-trigger, identity rewrite, ATTACH,
  `writable_schema`, temp shadow and DDL, and rewrites the identity to
  tenant-B.
- [x] 4.3 Document the exact loss and the feasible upstream shape: an exported
  per-connection option/hook that chains a user callback with `goClassify`
  (C-side filter for the deny-relevant ops so READ authorization does not
  become a Go callback on every column).

## 5. Minimal driver swap

- [x] 5.1 Build `bench/swap/modernc-shim`: a `modernc.org/sqlite` API shim over
  liustack whose authorizer surface is a documented no-op, plus a `lib`
  result-code package.
- [x] 5.2 Run the unmodified adapter suite in a temporary worktree with
  `go.work` replacing `modernc.org/sqlite` with the shim:
  `go test -tags sqlite ./internal/store/...`.
- [x] 5.3 Record the exact failures: 3 adapter tests and 64 top-level store
  tests (68 entries including subtests) in the saved run; group them into `$N`
  binding, result-code mapping and missing authorizer (see `REPORT.md`). Do
  not patch the adapter to hide them.

## 6. Recommendation and report

- [x] 6.1 Write `REPORT.md`: benchmark table, authorizer conclusion, swap
  failures, and a keep/adopt/hybrid recommendation with named upstream work.
- [x] 6.2 Keep the recommendation scoped: production stays modernc; no
  `go.mod`, build-tag or release change.

## 7. Delivery

- [x] 7.1 Commit the change + benchmark/report with the `🤖` marker; push
  `feat/sqlite-driver-spike` (commit `e753fde4`).
- [x] 7.2 Open PR #30 referencing #22 and comment the
  results/recommendation on the issue
  ([comment](https://github.com/jixoai/keel/issues/22#issuecomment-7411554043));
  keep the PR open for independent review.
