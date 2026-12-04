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
- [x] 2.3 `bench/run.sh`: 2-connection production-pool shapes (500 and 2,000
  inserts/worker), 64-connection stress shapes, and a `busy_timeout=0` probe;
  3 repeats each. It removes old benchmark JSONs before a run, and
  `bench/summarize.py` reads only run.sh filenames, so stale runs cannot enter
  the medians.

## 3. Measurements

- [x] 3.1 Run 2 workers × 500 and 2 workers × 2,000 inserts for `tx batch=1`
  (the store's tenant pool clamp); 64 workers × 500 for `tx batch=1`/`tx
  batch=10`; 64 workers × 2,000 for autocommit; 3 repeats each. Raw JSON is
  committed, including the separate 2-connection files.
- [x] 3.2 Record throughput, p50/p95/p99, BUSY/LOCKED, peak RSS and WAL/DB
  size in `bench/results/*.json` and `bench/results/TABLE.md`; summarize in
  `REPORT.md`. The table labels per-operation latency, 3-run sums and the
  2-conn/64-conn distinction.

## 4. Authorizer / connection hook

- [x] 4.1 Source review of liustack v0.5.0: `goClassify` is installed on every
  connection in `engine/os.c` for group-commit classification and replication
  guarding; package `sqlite` exports no `Authorizer`, `RegisterConnectionHook`
  or raw connection hook (`WithModule` is part of the enumerated option
  surface; it does not change the no-authorizer conclusion).
- [x] 4.2 A/B negative controls: `bench/authorizer/modernc` (real adapter
  guarded pool) denies all ten attacks with `SQLITE_AUTH`;
  `bench/authorizer/liustack` allows drop-trigger, identity rewrite, ATTACH,
  `writable_schema`, temp shadow and DDL, and rewrites the identity to
  tenant-B. Both probes run the same ten statements; modernc uses the real
  `TenantSchema`, liustack a minimal fixture.
- [x] 4.3 Record the loss and feasible upstream shape, but classify it as
  **non-blocking**: the storage layer exposes semantic interfaces and no raw
  SQL concatenation (Owner clarification on #22). It becomes a blocker only if
  raw SQL or a caller-held connection becomes reachable.

## 5. Minimal driver swap

- [x] 5.1 Build `bench/swap/modernc-shim`: a `modernc.org/sqlite` API shim over
  liustack whose authorizer surface is a documented no-op, plus a `lib`
  result-code package.
- [x] 5.2 Run the unmodified suites in a temporary worktree with `go.work`
  replacing `modernc.org/sqlite` with the shim, using `go test -json`:
  `./internal/store/sqliteadapter`, `-tags sqlite ./internal/store/...`, and
  `-tags sqlite ./internal/pluginstorage`. Raw JSON and
  `bench/results/swap-counts.txt` are committed.
- [x] 5.3 Record the exact failures: adapter 64 pass / 3 fail / 0 skip; store
  glob 150 pass / 64 top-level fail / 125 skip (includes the adapter's 3; store
  alone 80/61/122); pluginstorage 9 pass / 0 fail / 5 skip. The 64 failures are
  unique (61 store + 3 adapter); 68 entries include 4 subtests. Group them into
  `$N` binding, result-code mapping and missing authorizer (see `REPORT.md`).
  Do not patch the adapter to hide them.

## 6. Recommendation and report

- [x] 6.1 Write `REPORT.md`: production-pool and 64-connection benchmark tables,
  authorizer conclusion (non-blocking), swap failures with exact counts, and a
  keep/adopt/hybrid recommendation with named upstream work.
- [x] 6.2 Keep the recommendation scoped: production stays modernc; no
  `go.mod`, build-tag or release change.

## 7. Delivery

- [x] 7.1 Commit the change + benchmark/report with the `🤖` marker; push
  `feat/sqlite-driver-spike` (initial commit `e753fde4`, review fixes follow).
- [x] 7.2 Open PR #30 referencing #22 and comment the
  results/recommendation on the issue
  ([comment](https://github.com/jixoai/keel/issues/22#issuecomment-7411554043));
  keep the PR open for independent review.

## 8. Review follow-up (PR #30 review 6189256887)

- [x] 8.1 P1-1: add 2-connection production-pool runs (500 and 2,000
  inserts/worker, 3 repeats, raw JSON), scope the 1.57x to 64-connection
  stress, and state that the production pool has no reliable liustack win.
- [x] 8.2 P1-2: rerun conformance with `go test -json`, commit raw output and
  counts, include `internal/pluginstorage`, and correct the pass/fail/skip
  counts and overlap.
- [x] 8.3 P1-3: correct the autocommit group-commit numbers to 128,000 measured
  + 6,400 warmup statements and the actual commits/merged counts.
- [x] 8.4 P2: align the A/B statement list to ten, add `?N` evidence, label
  TABLE units and 3-run sums, clean stale results, disclose the shim's
  `Error.Code()`/no-op authorizer, add pluginstorage, fix adapter-failure
  wording, add `WithModule`, and record git/driver versions.
- [x] 8.5 Update the PR body and issue comment, and post an itemized review
  reply on PR #30
  ([comment](https://github.com/jixoai/keel/pull/30#issuecomment-7412905436)).

## 9. Second review follow-up (head `79d0fe1f`)

- [x] 9.1 Make the authorizer non-blocking in both the `storage-sqlite` spec
  delta and the revisit conditions: authorizer-denial tests may become
  trigger-only semantics under the Owner's semantic-interface exception; the
  hard blockers are `$N` binding and no reliable production-pool advantage.
- [x] 9.2 Record the conformance run at `79d0fe1f`; make `swap-meta.txt` use a
  relative shim path plus modernc/liustack versions.
- [x] 9.3 Replace "parity" with "no reliable advantage" and state the point
  estimates (+6.3%/+13.5%) with overlapping ranges and the independent
  direction reversal.
