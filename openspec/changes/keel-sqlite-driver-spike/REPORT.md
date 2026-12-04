# SQLite driver spike: modernc.org/sqlite v1.63.0 vs liustack/sqlite v0.5.0

> Issue: [jixoai/keel#22](https://github.com/jixoai/keel/issues/22)
> Verdict: **keep `modernc.org/sqlite` for the production SQLite adapter.**
> liustack is faster (1.57× in Keel's write shape, more when batching) but not
> a drop-in: v0.5.0 binds `$N` parameters by appearance order instead of by
> index, and it exposes no public per-connection authorizer. Do not switch
> until the upstream work in [Recommendation](#recommendation) lands and the
> conformance suite passes.

## Scope and method

- Drivers: `modernc.org/sqlite v1.63.0` and `github.com/liustack/sqlite v0.5.0`.
- Host: Apple M1, 16 GiB, macOS 27.2.0 arm64; Go 1.27.4
  (`bench/results/environment.txt`).
- Each driver is its own module: both register the process-global `sqlite`
  driver name, so a single binary would panic at init. The shared workload is
  in `bench/harness`; driver modules are `bench/modernc` and `bench/liustack`.
- Workload: one WAL database, 64 worker goroutines over one `*sql.DB` with 64
  connections, 256-byte payload, a `UNIQUE(worker, seq)` index and a
  `(tenant_id, seq)` index. DSN mirror: `journal_mode(WAL)`,
  `synchronous(NORMAL)`, `foreign_keys(1)`, `recursive_triggers(1)`,
  `cache_size(-2000)`, `busy_timeout(5000)`, `_txlock=immediate`. The 64
  connections are the issue's stress concurrency, not the adapter's production
  tenant pool (1-2 connections); they make SQLite lock contention visible.
- Shapes:
  - `tx batch=1`: one `BEGIN IMMEDIATE` transaction per insert; this is Keel's
    runtime write shape.
  - `tx batch=10`: ten inserts per explicit transaction.
  - `autocommit`: one statement per insert; the only shape liustack's group
    commit merges (`Writes.Merged > 0`).
- 3 repeats per shape; the table reports the median and min-max. Each run has
  its own JSON under `bench/results/`. One earlier run happened while the host
  was under heavy external load (rustc builds, load average above 200); it was
  discarded. The recorded run started after a 1-minute load average below 8,
  but the host is a developer laptop, not a benchmark rig. Treat absolute
  numbers as indicative and rerun on a quiet host for a capacity decision.

## Benchmark results

| shape | driver | runs | inserts/s median (min-max) | tx/s median | p50 us | p95 us | p99 us | peak RSS MiB | failures | busy |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| tx batch=1 | modernc | 3 | 7,112 (6,196-8,395) | 7,112 | 48 | 98 | 269 | 56 | 2 | 2 |
| tx batch=1 | liustack | 3 | 11,137 (9,982-11,416) | 11,137 | 4,831 | 10,559 | 14,481 | 42 | 0 | 0 |
| tx batch=10 | modernc | 3 | 6,272 (6,138-6,290) | 627 | 176 | 708 | 2,263,955 | 55 | 5 | 5 |
| tx batch=10 | liustack | 3 | 53,714 (45,549-54,702) | 5,371 | 11,366 | 18,600 | 20,918 | 41 | 0 | 0 |
| autocommit | modernc | 3 | 15,079 (12,664-15,974) | 15,080 | 44 | 109 | 4,484 | 42 | 11 | 11 |
| autocommit | liustack | 3 | 21,405 (20,725-22,248) | 21,405 | 1,814 | 9,816 | 12,360 | 96 | 0 | 0 |

busy_timeout=0 probe (one run per driver, tx batch=1):

| driver | inserts/s | successes | failures | SQLITE_BUSY | SQLITE_LOCKED |
|---|---:|---:|---:|---:|---:|
| modernc | 2,887 | 56 | 6,344 | 6,344 | 0 |
| liustack | 8,054 | 58 | 6,342 | 6,342 | 0 |

Interpretation:

- Performance is a real liustack win, including Keel's shape. In `tx batch=1`
  liustack is ~1.57× faster (11.1k vs 7.1k inserts/s). Modernc has the lower
  median and p99 (48µs / 269µs vs 4.8ms / 14.5ms), but every modernc `tx` run
  contains a 3.7-5.1s stall (a 5s busy wait that usually succeeds; the r3 run
  produced 2 `SQLITE_BUSY`). Liustack makes every writer wait ~5ms but bounds
  the maximum at 14-22ms, so its distribution is flatter with no 5s cliff.
- The batched shape is the largest gap: 53.7k vs 6.3k inserts/s (~8.6×), with
  modernc showing 5 busy failures and a 2.26s p99. If Keel ever batches writes
  per transaction, liustack is materially better.
- Autocommit is liustack's group-commit showcase: 21.4k vs 15.1k inserts/s
  (~1.42×), with `sqlite.Stats()` showing `Writes.Merged` in the thousands and
  only about 1k commits for 32k statements. Keel's explicit `BEGIN IMMEDIATE`
  path shows `Writes.Merged = 0`, so that specific benefit does not reach
  Keel's normal write API, but the fair-queue benefit still does.
- Memory is mixed: liustack peak RSS is lower for `tx` (41-42 MiB vs 55-56 MiB)
  and much higher for autocommit (96 MiB vs 42 MiB), where its 64 connections,
  statement cache and group-commit queue grow. `sqlite.Stats().Memory.InUseBytes`
  reports hundreds of MiB allocated for liustack; that is its SQLite heap, not
  resident memory. Modernc exposes no exported SQLite heap gauge; its Go heap
  plus RSS is the comparable number.
- At `busy_timeout=0` both drivers return `SQLITE_BUSY` in the thousands; the
  Go queue does not replace SQLite's lock when the timeout is zero. At 5s,
  liustack returned zero busy errors; modernc returned 2/5/11 in the three
  shapes, including 5s waits. That tail is a real operational difference in
  liustack's favor.

## Authorizer / connection-hook evaluation

### What Keel relies on today

`internal/store/sqliteadapter` opens a private `sqlite.Driver` per pool
(`authorizer.go`). The guarded runtime pool installs
`RegisterConnectionHook` + `Authorizer` on every physical connection and
denies:

- main-schema and TEMP DDL: table, trigger, view, virtual table and explicit
  index CREATE/DROP/ALTER (automatic planner indexes stay allowed);
- INSERT/UPDATE/DELETE on `tenant_meta` and `schema_migrations`;
- `PRAGMA writable_schema` and value-setting durability/integrity pragmas
  (including `recursive_triggers`);
- `ATTACH` / `DETACH`.

The privileged migration pool is created only for `Open`/`Migrate`, has no
tenant authorizer, and is never handed to callers. The guard triggers are the
first lock; the authorizer is the second lock that survives a caller with
arbitrary SQL.

### What liustack v0.5.0 exposes

No public equivalent:

- The only exported connection-customization surface is `Option` for Go
  functions, aggregates, windows and collations (`WithFunction`,
  `WithAggregate`, `WithWindow`, `WithCollation`, `Register`, `Join`).
- There is no `Authorizer`, `AuthorizerFn`, `RegisterConnectionHook`, raw
  `*sql.Conn` unwrap, or exported driver connection. The `database/sql`
  connection is the unexported `*conn`.
- `engine/os.c` does install an authorizer on every connection: `goClassify`.
  Its own comment says "goClassify is the authorizer the host installs on every
  connection". It classifies statements for group commit (`GO_WRITES_MAIN`,
  `GO_PRIVATE`, `GO_STATE`, `GO_WAL_AUTO`, `GO_WRITES`) and guards a replicated
  database's checkpoints (`goGuarded`). It is not a tenant policy and is not
  composable by callers. `sqlite3_set_authorizer` exists in the generated
  engine declarations but has no exported Go wrapper; like modernc, SQLite
  allows only one authorizer per connection, so a caller cannot install a
  second one without replacing `goClassify` and breaking merge classification.

### A/B negative controls

Both probes build the same `tenant_meta`, `sessions` and guard triggers, then
run the same statements. The modernc probe uses the real adapter's guarded
pool; the liustack probe uses a bare driver connection.

| Statement | modernc guarded runtime pool | liustack bare connection |
|---|---|---|
| `UPDATE tenant_meta SET tenant_id='tenant-B'` | denied, `SQLITE_AUTH` (23) | trigger aborts while the trigger exists |
| `DROP TRIGGER keel_guard_sessions_insert` | denied | **allowed** |
| `DROP TRIGGER keel_tenant_meta_update` | denied | **allowed** |
| `UPDATE tenant_meta` after trigger drops | denied | **allowed; identity becomes `tenant-B`** |
| `ATTACH DATABASE 'other.db'` | denied | **allowed** |
| `PRAGMA writable_schema = ON` | denied | **allowed** |
| `CREATE TEMP TABLE sessions ...` | denied | **allowed** |
| `CREATE TABLE evil_table ...` | denied | **allowed** |
| `PRAGMA recursive_triggers = 0` | denied | **allowed** |
| `DROP TABLE tenant_meta` | denied | **allowed** |

Evidence: `bench/results/authorizer-modernc.json` and
`bench/results/authorizer-liustack.json`. The liustack probe records
`public_authorizer_api: false`, `public_connection_hook: false`, and an
`identity_after_update` of `tenant-B`; its `sqlite.Stats().Errors` shows no
`SQLITE_AUTH` error because no authorizer denied anything.

### What would be lost, and whether an upstream hook is feasible

Lost: the second lock. Trigger-only isolation still rejects ordinary
cross-tenant rows, but any caller that can issue DDL can drop the triggers,
rewrite the identity, attach another file, set `writable_schema`, or disable
`recursive_triggers` (which the REPLACE path depends on). Keel's plugins can
run SQL, so this is a real boundary, not decoration.

Feasible upstream work, but not a small patch:

1. Add a per-connection hook or authorizer chain in package `sqlite`, owned by
   the `Connector`/`Option` so the migration and runtime connectors can carry
   different policies.
2. Keep `goClassify` as the first authorizer and call the user hook only for
   deny-relevant actions (`SQLITE_PRAGMA`, `SQLITE_ATTACH/DETACH`, DDL,
   INSERT/UPDATE/DELETE on named tables). Calling Go for every `SQLITE_READ`
   column would be a performance regression.
3. Preserve merge semantics: a statement the user hook allows must still get
   `goClassify`'s flags; a user denial must fail preparation without changing
   `goClassify`'s state.
4. Cover it with tests that prove (a) the user denial is enforced on every
   pooled connection, (b) group commit still merges allowed autocommit writes,
   and (c) the migration connector can opt out.

liustack's contribution policy says it **does not accept pull requests**
(`README.md`, "Contributing"). This work must be filed as an upstream issue
with a reproducer/API proposal, or maintained in a fork. A fork of the storage
engine is not a reasonable Keel dependency for a core boundary.

## Minimal driver swap and conformance

Method: `bench/swap/modernc-shim` implements the modernc API surface the
adapter uses (`Driver`, `RegisterConnectionHook`, `Authorizer*`, `Error`, and
`lib` result codes) over liustack. The authorizer hook is intentionally a
no-op; `cleanDSN` strips modernc-only `_time_integer_format`/`_inttotime` and
sets liustack `_wal_limit=0` so the adapter's WAL governor is the only one.
`bench/swap/run.sh` extracts a clean `git archive HEAD`, adds a `go.work`
replace, and runs the unmodified suites.

Results (saved in `bench/results/swap-adapter.txt` and `swap-store.txt`):

- Adapter: **66 pass, 3 fail**.
- Store (`-tags sqlite ./internal/store/...`): **144 pass, 64 top-level test
  failures (68 entries including 4 subtests)** in the saved run. The count
  varies slightly with timing; the causes below are stable.

### Adapter failures

1. `TestClassify`: `sqlite.UNIQUE constraint failed` returns liustack's primary
   code; Keel's `Classify` compares extended constants and returns the raw
   error instead of `ErrConflict`. Adapter-local fix: prefer `ExtendedCode()`
   when available, or use the driver's primary/extended accessor explicitly.
2. `TestTenantGuardTenantMetaIsImmutable`: a trigger abort is not an authorizer
   denial; with the authorizer no-op, the test's `DROP TRIGGER` step would
   succeed. Requires the public hook above.
3. `TestTenantSchemaUpgradesFromV9ToV10`: the Keel-style
   `UPDATE ... SET ... = $3, ... = $4 WHERE ... = $1 AND ... = $2` affects zero
   rows. This is the parameter-binding bug below, not a migration bug.

### Store failures by cause

- **Numbered parameter binding (dominant, hard blocker).** liustack binds
  `database/sql` arguments by `NamedValue.Ordinal` (appearance order), not by
  SQLite's `$N` index. `SELECT $2, $1` with `("one", "two")` returns
  `("one", "two")` instead of `("two", "one")`, and the Keel UPDATE above
  affects zero rows. A direct check of `SELECT ?2, ?1` returns the correct
  order; the defect is specific to `$N` placeholders. Evidence:
  `bench/results/paramprobe-liustack.json` vs `paramprobe-modernc.json`.
  Keel's `internal/store` contains 1,352 lines with `$N` placeholders; a crude
  scan finds 113 SQL literals with out-of-order numbering, including identity,
  runs, tasks, approvals, notifications and jobs. Symptoms in the suite include
  `storage: not found`, `no claimable run`, `next_seq = 1, want 17`,
  `checkpoint requestId already produced a different checkpoint`, and
  `UNIQUE constraint failed: events...`.
  Adapter-local workaround: rewrite every affected statement to `?` in
  appearance order, or map `$N` before binding. That is a large, risky sweep
  across the storage layer and must not be sold as a driver drop-in.
- **Result-code mapping (adapter-local).** `UNIQUE`/`PRIMARY KEY` and `CHECK`
  errors keep liustack's primary code; `Classify`/`ConstraintInvalid` expect
  extended codes. Examples: `TestSQLiteIdentityAccountRoleProfileBotCRUD`,
  `TestSQLiteConstraintViolationsMapToInvalid`.
- **Missing authorizer (upstream blocker).** `TestSQLiteTenantScopedDeniesAttach`,
  `TestSQLiteTenantMetaIdentityIsImmutable`,
  `TestSQLiteTenantScopedRejectsCrossTenantWrites`. ATTACH succeeds; the
  trigger-only tests fail on the expected error message.
- **Cascading failures.** The run/queue/task/checkpoint tests fail because a
  prior out-of-order UPDATE matched zero rows; they are not independent driver
  bugs. The saved output is the evidence, not a per-test waiver.

A full swap is therefore **not** a build-tag exercise. It requires either an
upstream fix or a storage-wide SQL rewrite, plus an upstream authorizer hook,
plus the adapter-local error-code work.

## Recommendation

**Keep `modernc.org/sqlite` as the production SQLite driver.** Do not switch
the default, `go.mod`, build tags or release config in this change.

Why:

1. **Correctness first:** liustack v0.5.0 violates SQLite `$N` parameter
   semantics, and Keel's store uses numbered placeholders pervasively. The
   unmodified suite fails 64 top-level store tests, mostly from this.
2. **Security second:** there is no public per-connection authorizer. The
   runtime tenant guard would lose its second lock; trigger-only isolation can
   be dismantled with DDL.
3. **Performance is a real liustack win:** ~1.57× in Keel's `tx batch=1`
   shape, ~8.6× for batched transactions and ~1.42× for autocommit, with no
   busy-timeout cliff (modernc had 3.7-5.1s stalls in every `tx` run). That is
   not enough to offset a parameter-binding correctness bug and a missing
   security boundary, but it makes liustack a credible future candidate once
   the two blockers are fixed. Modernc's tail could also be improved inside
   the current adapter with a write queue, which is a smaller change than a
   driver swap.
4. **Upstream friction:** liustack does not accept pull requests. Both fixes
   must go through its issue process or a fork, which is heavy for a core
   dependency.

Conditions to revisit (all required):

- Upstream fixes `$N` binding to honor parameter indices, with tests for
  out-of-order placeholders (`?N` was tested and works; only `$N` is broken).
- Upstream exposes a documented per-connection authorizer/connection hook that
  chains with `goClassify` and preserves group commit.
- The unmodified `internal/store/sqliteadapter` and `internal/store` SQLite
  suites pass behind a minimal swap (error-code adapter change allowed and
  listed).
- The performance win holds at production concurrency and on Windows/Linux,
  not only on this M1 host.
- Windows and power-loss/crash behavior are measured, not assumed.

A hybrid (liustack for autocommit-heavy paths, modernc for tenant files) is
rejected: the driver name is process-global, so coexistence requires separate
processes, which breaks the single-process storage contract and the tenant
file/lease model. Borrowing ideas, not the driver, is the useful hybrid:
Keel already adopted WAL governance and fail-closed sync semantics from the
same design space.

## Reproduction

```sh
# Benchmarks (3 repeats per shape; writes results/TABLE.md)
openspec/changes/keel-sqlite-driver-spike/bench/run.sh

# Authorizer A/B
(cd openspec/changes/keel-sqlite-driver-spike/bench/authorizer/modernc && go run .)
(cd openspec/changes/keel-sqlite-driver-spike/bench/authorizer/liustack && go run .)

# Numbered-parameter A/B
(cd openspec/changes/keel-sqlite-driver-spike/bench/paramprobe/modernc && go run .)
(cd openspec/changes/keel-sqlite-driver-spike/bench/paramprobe/liustack && go run .)

# Unmodified adapter/store suites against liustack via the modernc shim
openspec/changes/keel-sqlite-driver-spike/bench/swap/run.sh
```

## Limitations

- One host (Apple M1), one Go version, one SQLite build; absolute throughput is
  not a capacity promise. The host had heavy external load during part of the
  work; rerun on a quiet host before using the numbers for sizing.
- No Windows run, no power-loss/crash injection, no multi-process writer, no
  long soak, no FD/connection-leak measurement.
- The benchmark's autocommit shape is intentionally the best case for
  liustack's group commit; it is reported separately and is not Keel's normal
  write path.
- The shim is an evaluation seam, not a production adapter. It deliberately
  no-ops the authorizer and strips modernc-only DSN parameters; do not ship it.
