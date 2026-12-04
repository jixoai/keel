# SQLite driver spike: modernc.org/sqlite v1.63.0 vs liustack/sqlite v0.5.0

> Issue: [jixoai/keel#22](https://github.com/jixoai/keel/issues/22)
> Verdict: **keep `modernc.org/sqlite` for the production SQLite adapter.**
> liustack is clearly faster only under 64-connection contention stress; at the
> store's 2-connection tenant pool there is no reliable throughput advantage. The hard
> blocker is correctness: liustack v0.5.0 binds `$N` parameters by appearance
> order instead of by index. The missing public authorizer is recorded as a
> defense-in-depth gap, but is **not** a switch gate: the storage layer exposes
> semantic interfaces and does not let callers concatenate raw SQL (Owner
> clarification on #22).

## Scope and method

- Drivers: `modernc.org/sqlite v1.63.0` and `github.com/liustack/sqlite v0.5.0`.
- Host: Apple M1, 16 GiB, macOS 27.2.0 arm64; Go 1.27.4
  (`bench/results/environment.txt`; that file records the benchmark commit and
  both driver versions).
- Each driver is its own module: both register the process-global `sqlite`
  driver name, so a single binary would panic at init. The shared workload is
  in `bench/harness`; driver modules are `bench/modernc` and `bench/liustack`.
- Workload: one WAL database, N worker goroutines over one `*sql.DB` with N
  connections, 256-byte payload, a `UNIQUE(worker, seq)` index and a
  `(tenant_id, seq)` index. DSN mirror: `journal_mode(WAL)`,
  `synchronous(NORMAL)`, `foreign_keys(1)`, `recursive_triggers(1)`,
  `cache_size(-2000)`, `busy_timeout(5000)`, `_txlock=immediate`.
- Pool sizes:
  - `2 conns`: the store clamps a tenant handle to at most 2 connections
    (`internal/store/sqlite_tenant_pool.go:87-91`). This is the production-pool
    shape and the one a switching decision should weight.
  - `64 conns`: the issue's contention stress; it is an upper bound on
    concurrent-writer behavior, not the tenant pool.
- Shapes:
  - `tx batch=1`: one `BEGIN IMMEDIATE` transaction per insert.
  - `tx batch=10`: ten inserts per explicit transaction.
  - `autocommit`: one statement per insert; the only shape liustack's group
    commit merges (`Writes.Merged > 0`).
- 3 repeats per shape; the table reports the median and min-max. Each run has
  its own JSON under `bench/results/`. One earlier 64-connection run happened
  while the host was under heavy external load (rustc builds, load average
  above 200); it was discarded. The recorded 64-connection runs started after a
  1-minute load average below 8. The 2-connection runs were added at 1-minute
  load 6.53 on a shared host with other test agents; they are indicative, not
  clean-room numbers. The independent review's 2-connection runs (different
  load) agree on the no-reliable-advantage conclusion, which is why the report
  does not claim a precise ratio. Rerun on a quiet host for a capacity decision.

## Benchmark results

| shape | driver | runs | inserts/s median (min-max) | tx/s median | p50 us/op | p95 us/op | p99 us/op | peak RSS MiB | failures (3-run sum) | busy (3-run sum) |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| tx batch=1, 2 conns, 500/worker | modernc | 3 | 11,125 (8,446-11,857) | 11,125 | 57 | 155 | 355 | 13 | 0 | 0 |
| tx batch=1, 2 conns, 500/worker | liustack | 3 | 11,823 (10,502-11,979) | 11,823 | 118 | 310 | 758 | 13 | 0 | 0 |
| tx batch=1, 2 conns, 2000/worker | modernc | 3 | 12,803 (8,232-15,269) | 12,803 | 51 | 109 | 244 | 18 | 0 | 0 |
| tx batch=1, 2 conns, 2000/worker | liustack | 3 | 14,534 (11,195-14,974) | 14,534 | 109 | 178 | 424 | 16 | 0 | 0 |
| tx batch=1, 64 conns (stress) | modernc | 3 | 7,112 (6,196-8,395) | 7,112 | 48 | 98 | 269 | 56 | 2 | 2 |
| tx batch=1, 64 conns (stress) | liustack | 3 | 11,137 (9,982-11,416) | 11,137 | 4,831 | 10,559 | 14,481 | 42 | 0 | 0 |
| tx batch=10, 64 conns (stress) | modernc | 3 | 6,272 (6,138-6,290) | 627 | 176 | 708 | 2,263,955 | 55 | 5 | 5 |
| tx batch=10, 64 conns (stress) | liustack | 3 | 53,714 (45,549-54,702) | 5,371 | 11,366 | 18,600 | 20,918 | 41 | 0 | 0 |
| autocommit, 64 conns (stress) | modernc | 3 | 15,079 (12,664-15,974) | 15,080 | 44 | 109 | 4,484 | 42 | 11 | 11 |
| autocommit, 64 conns (stress) | liustack | 3 | 21,405 (20,725-22,248) | 21,405 | 1,814 | 9,816 | 12,360 | 96 | 0 | 0 |

Notes: p50/p95/p99 are per operation. For `tx batch=10` one operation is
a 10-row transaction, so its latency is not comparable to a single
insert. failures/busy are sums over the three runs, not per-run rates.
The 2-conn shapes match the store's tenant pool clamp
(`internal/store/sqlite_tenant_pool.go`); the 64-conn shapes are
contention stress only.

busy_timeout=0 probe (one run per driver, tx batch=1, 64 conns):

| driver | inserts/s | successes | failures | SQLITE_BUSY | SQLITE_LOCKED |
|---|---:|---:|---:|---:|---:|
| modernc | 2,887 | 56 | 6,344 | 6,344 | 0 |
| liustack | 8,054 | 58 | 6,342 | 6,342 | 0 |

Interpretation:

- **Production pool (2 connections): no reliable liustack win.** The 500-insert
  medians are 11,125 (modernc) vs 11,823 (liustack) inserts/s with overlapping
  ranges; the 2,000-insert medians are 12,803 vs 14,534 with overlapping
  ranges (8,232-15,269 vs 11,195-14,974). Modernc has the lower p50 and p99 in
  both shapes (57/355 vs 118/758 µs; 51/244 vs 109/424 µs). The point
  estimate favors liustack by +6.3% at 500 and +13.5% at 2,000, but the ranges
  overlap and the reviewer's independent 500-insert run reverses the direction
  (modernc 9.7k/8.0k/7.2k vs liustack 7.6k/6.7k/7.2k; at 2,000 it is mixed,
  modernc 15.0-16.6k vs liustack 14.9-17.4k). Because both datasets are noisy,
  this is a "no reliable advantage" call, not a precise percentage; it is not a
  performance case for a driver swap.
- **64-connection stress: liustack wins, but this is not Keel's pool.** At 64
  connections liustack is ~1.57x faster in `tx batch=1` (11.1k vs 7.1k
  inserts/s), ~8.6x faster in `tx batch=10` (53.7k vs 6.3k), and ~1.42x faster
  in autocommit (21.4k vs 15.1k). Modernc also produced `SQLITE_BUSY` and
  3.7-5.1s stalls; liustack's Go queue bounds the maximum at 14-49ms. This
  validates the owner's concurrency claim as a stress property, not a
  production-pool win.
- Autocommit is liustack's group-commit showcase. The shape is 64 x 2,000 =
  **128,000 measured statements plus 6,400 warmup rows**. In
  `liustack-auto-r2.json`, `sqlite.Stats()` reports **4,319 commits and 134,097
  merged statements** (~31 statements/commit); the three runs range from
  133,855 to 134,097 merged and 4,312 to 4,553 commits. Keel's explicit
  `BEGIN IMMEDIATE` path shows `Writes.Merged = 0`.
- Memory is mixed: at 64 connections liustack's peak RSS is lower for `tx`
  (41-42 MiB vs 55-56 MiB) and much higher for autocommit (96 MiB vs 42 MiB);
  at 2 connections both are ~13-18 MiB. `sqlite.Stats().Memory.InUseBytes`
  reports liustack's SQLite heap (hundreds of MiB allocated at 64 connections),
  not resident memory. Modernc exposes no exported SQLite heap gauge.
- At `busy_timeout=0` both drivers return `SQLITE_BUSY` in the thousands even at
  64 connections; the Go queue does not replace SQLite's lock when the timeout
  is zero. At 5s, liustack returned zero busy errors; modernc returned 2/5/11
  across the three 64-connection shapes, including 5s waits.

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

**Decision status: non-blocking.** The storage layer exposes semantic
interfaces and does not let callers concatenate raw SQL (Owner clarification on
#22). The authorizer remains valuable defense-in-depth for the current
implementation, but it is not a precondition for considering a future driver.
The OpenSpec delta records the general engine-replacement gate; this report
applies the Owner's narrower semantic-interface rule for #22. If that interface
assumption changes (for example, a plugin gets raw SQL), the gap must be
re-evaluated.

### What liustack v0.5.0 exposes

No public equivalent:

- The exported connection-customization surface is `Option` for Go functions,
  aggregates, windows, modules and collations (`WithFunction`,
  `WithAggregate`, `WithWindow`, `WithModule`, `WithCollation`, `Register`,
  `Join`).
- There is no `Authorizer`, `AuthorizerFn`, `RegisterConnectionHook`, raw
  `*sql.Conn` unwrap, or exported driver connection. The `database/sql`
  connection is the unexported `*conn`.
- `engine/os.c` does install an authorizer on every connection: `goClassify`.
  Its own comment says "goClassify is the authorizer the host installs on every
  connection". It classifies statements for group commit (`GO_WRITES_MAIN`,
  `GO_PRIVATE`, `GO_STATE`, `GO_WAL_AUTO`, `GO_WRITES`) and guards a replicated
  database's checkpoints (`goGuarded`). It is not a tenant policy and is not
  composable by callers. `sqlite3_set_authorizer` exists in the generated
  engine declarations but has no exported Go wrapper; SQLite allows only one
  authorizer per connection, so a caller cannot install a second one without
  replacing `goClassify` and breaking merge classification.

### A/B negative controls

Both probes run the same ten statements. The modernc probe uses the real
adapter's `TenantSchema` and guarded pool; the liustack probe uses a minimal
fixture with the same `tenant_meta`, `sessions` and guard triggers. The two
statements after the trigger drops are real statements in both probes, not
inferred.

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
cross-tenant rows, but a caller that can issue DDL can drop the triggers,
rewrite the identity, attach another file, set `writable_schema`, or disable
`recursive_triggers` (which the REPLACE path depends on). With the semantic-only
storage interface this is not reachable through the supported API; it remains a
defense-in-depth gap.

Feasible upstream work, but not required for this decision and not a small
patch:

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
`lib` result codes) over liustack. The shim is deliberately weakened and is not
a production adapter:

- the authorizer hook is a no-op, so `TestTenantGuard*` denials fail by
  construction;
- `Error` aliases liustack's error, so `Code()` returns the primary code, not
  modernc's extended code; `Classify`/`ConstraintInvalid` failures are expected;
- `cleanDSN` strips modernc-only `_time_integer_format`/`_inttotime` and sets
  `_wal_limit=0` so the adapter's WAL governor is the only one.

The full disclosure is in `bench/swap/modernc-shim/README.md`. The pass counts
below are for this weakened configuration, not a faithful modernc replacement.

`bench/swap/run.sh` extracts a clean `git archive HEAD`, adds a `go.work`
replace, and runs `go test -json` for the adapter, the whole
`./internal/store/...` glob, and `./internal/pluginstorage` (the second
production modernc consumer, `internal/pluginstorage/sqlite_open.go`).
`bench/swap/count.py` produces `bench/results/swap-counts.txt`; the raw JSON is
committed too.

Counts at the conformance run commit (`79d0fe1f`; the later `18a77def` is
spec/report-only, and adapter/store/pluginstorage code is unchanged from
`main`):

| command | top pass | top fail | top skip | notes |
|---|---:|---:|---:|---|
| `./internal/store/sqliteadapter` | 64 | 3 | 0 | 67 top-level tests; 2 subtest passes |
| `./internal/store` | 80 | 61 | 122 | 64 subtest passes, 4 subtest fails |
| `./internal/store/pgadapter` | 3 | 0 | 3 | 9 subtest passes |
| `./internal/store/storage` | 3 | 0 | 0 | |
| `./internal/store/...` (glob) | 150 | 64 | 125 | **includes** the adapter's 64/3 |
| `./internal/pluginstorage` (`-tags sqlite`) | 9 | 0 | 5 | 6 subtest passes; second modernc consumer |

The 64 top-level store-glob failures are **unique**: 61 in `internal/store` +
3 in `sqliteadapter`; there are 68 failing entries including 4 subtests. Do not
add the separate adapter run on top of the glob. The unique store-glob +
pluginstorage total is 159 top-level pass / 64 top-level fail / 130 skip.

### Adapter failures

1. `TestClassify`: `sqlite.UNIQUE constraint failed` returns liustack's primary
   code; Keel's `Classify` compares extended constants and returns the raw
   error instead of `ErrConflict`. Adapter-local fix: prefer `ExtendedCode()`
   when available, or use the driver's primary/extended accessor explicitly.
2. `TestTenantGuardTenantMetaIsImmutable`: the observed failure is the **first
   attack**, `UPDATE tenant_meta`, which aborts on the trigger
   (`tenant_guard_test.go:270-284`); the test wants an authorizer denial. With
   the authorizer no-op the later `DROP TRIGGER` would also succeed, but the
   test does not reach it. Cause: missing authorizer (recorded, non-blocking).
3. `TestTenantSchemaUpgradesFromV9ToV10`: the Keel-style
   `UPDATE ... SET ... = $3, ... = $4 WHERE ... = $1 AND ... = $2` affects zero
   rows. This is the parameter-binding bug below, not a migration bug.

### Store failures by cause

- **Numbered parameter binding (dominant, hard blocker).** liustack binds
  `database/sql` arguments by `NamedValue.Ordinal` (appearance order), not by
  SQLite's `$N` index. `SELECT $2, $1` with `("one", "two")` returns
  `("one", "two")` instead of `("two", "one")`, and the Keel UPDATE above
  affects zero rows. A direct `SELECT ?2, ?1` check is correct in both drivers;
  the defect is specific to `$N` placeholders. Evidence:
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
- **Missing authorizer (recorded, non-blocking).**
  `TestSQLiteTenantScopedDeniesAttach`,
  `TestSQLiteTenantMetaIdentityIsImmutable`,
  `TestSQLiteTenantScopedRejectsCrossTenantWrites`: ATTACH succeeds; the
  trigger-only tests fail on the expected authorizer message. This does not
  block a future switch under the semantic-only storage interface, but the
  failures are recorded.
- **Cascading failures.** The run/queue/task/checkpoint tests fail because a
  prior out-of-order UPDATE matched zero rows; they are not independent driver
  bugs. The saved output is the evidence, not a per-test waiver.

A full swap is therefore **not** a build-tag exercise. It requires either an
upstream `$N` fix or a storage-wide SQL rewrite, plus the adapter-local
error-code work. The authorizer gap is a separate, non-blocking defense-in-depth
item.

## Recommendation

**Keep `modernc.org/sqlite` as the production SQLite driver.** Do not switch
the default, `go.mod`, build tags or release config in this change.

Why:

1. **Correctness first:** liustack v0.5.0 violates SQLite `$N` parameter
   semantics, and Keel's store uses numbered placeholders pervasively. The
   unmodified suite fails 64 top-level store tests (61 store + 3 adapter),
   mostly from this. This is the hard blocker.
2. **No production-pool performance win:** at the store's 2-connection tenant
   pool, modernc and liustack are within noise (our medians 11.1k vs 11.8k at
   500 inserts; 12.8k vs 14.5k at 2,000, with overlapping ranges), and modernc
   has the lower p50/p99. The 1.57x/8.6x/1.42x numbers are 64-connection
   contention stress, not a reason to switch. Modernc's 64-way busy-timeout
   tail is real, but a write/queue policy inside the current adapter is a
   smaller change than a driver swap.
3. **Authorizer is a recorded, non-blocking gap:** liustack has no public
   per-connection authorizer, and the A/B probe shows the lost second lock.
   With the semantic-only storage interface this is defense-in-depth, not a
   switch gate; if raw SQL becomes reachable, revisit it as a blocker.
4. **Upstream friction:** liustack does not accept pull requests. A `$N` fix
   must go through its issue process or a fork, which is heavy for a core
   dependency.

Hard blockers (only these):

- Upstream fixes `$N` binding to honor parameter indices, with tests for
  out-of-order placeholders (`?N` works in both drivers; only `$N` is broken).
- The production-pool benchmark (2 connections) shows a meaningful, repeatable
  advantage, not only the 64-connection stress result. The current data shows
  no reliable advantage.

Evidence to re-run when revisiting (not hard blockers):

- The suites run behind a minimal swap with only allowed adapter changes
  listed: extended/primary error-code mapping; and tenant authorizer-denial
  tests may be changed to trigger-only semantics (file isolation + guard
  triggers + semantic-layer tenant predicate/validation). That test change is
  the Owner's semantic-interface exception and must be recorded, not silent.
  The `$N` failures must be gone via upstream fix or SQL rewrite.
- Windows and power-loss/crash behavior are measured, not assumed.

The authorizer gap is **not** a hard blocker. If Keel's plugin/storage
interface later allows raw SQL or a caller-held connection, add it back as a
blocker.

A hybrid (liustack for autocommit-heavy paths, modernc for tenant files) is
rejected: the driver name is process-global, so coexistence requires separate
processes, which breaks the single-process storage contract and the tenant
file/lease model. Borrowing ideas, not the driver, is the useful hybrid:
Keel already adopted WAL governance and fail-closed sync semantics from the
same design space.

## Reproduction

```sh
# Full benchmark (2-conn production pool + 64-conn stress; writes TABLE.md)
openspec/changes/keel-sqlite-driver-spike/bench/run.sh

# Targeted 2-connection run used for the production-pool evidence
(cd openspec/changes/keel-sqlite-driver-spike/bench/modernc && go build -o /tmp/bench-modernc .)
(cd openspec/changes/keel-sqlite-driver-spike/bench/liustack && go build -o /tmp/bench-liustack .)
/tmp/bench-modernc -mode tx -batch 1 -workers 2 -inserts 500 -warmup 100 -busy 5s -payload 256
/tmp/bench-liustack -mode tx -batch 1 -workers 2 -inserts 500 -warmup 100 -busy 5s -payload 256

# Authorizer A/B (same 10-statement list)
(cd openspec/changes/keel-sqlite-driver-spike/bench/authorizer/modernc && go run .)
(cd openspec/changes/keel-sqlite-driver-spike/bench/authorizer/liustack && go run .)

# Numbered-parameter A/B ($N and ?N)
(cd openspec/changes/keel-sqlite-driver-spike/bench/paramprobe/modernc && go run .)
(cd openspec/changes/keel-sqlite-driver-spike/bench/paramprobe/liustack && go run .)

# Unmodified adapter/store/pluginstorage suites against liustack via the shim
openspec/changes/keel-sqlite-driver-spike/bench/swap/run.sh
```

## Limitations

- One host (Apple M1), one Go version, one SQLite build; absolute throughput is
  not a capacity promise. The host had heavy external load during part of the
  work; rerun on a quiet host before using the numbers for sizing.
- No Windows run, no power-loss/crash injection, no multi-process writer, no
  long soak, no FD/connection-leak measurement.
- The 64-connection shapes are contention stress, not Keel's tenant pool; only
  the 2-connection shapes are production-pool evidence.
- The shim is an evaluation seam, not a production adapter. It deliberately
  no-ops the authorizer, exposes liustack's primary `Error.Code`, strips
  modernc-only DSN parameters and disables liustack's WAL restart; its pass
  counts understate a faithful swap and must not be shipped.
- `internal/pluginstorage` is covered by the swap run (9 pass / 0 fail / 5 skip
  under the shim), but it shares the same weakened configuration. Any future
  full swap must also exercise its time/text and classification paths with a
  real liustack adapter change, not just the shim.
