# Direct cutover spike: modernc.org/sqlite v1.63.0 -> github.com/liustack/sqlite v0.6.1

> Issues: #119 (placeholder normalization), #88 (driver/supply chain)
> Branch: `spike/liustack-driver`, based on `origin/main` `386eae2a`
> Verdict: **technically go for a straight replacement after #119 and a
> keel-board release; no-go today because `github.com/jixoai/keel-board v0.2.0`
> still links modernc, so the binary panics at init.** No other semantic
> blocker was found. #119's own ≥25% p95 improvement gate is **not met**, so a
> cutover now would be a supply-chain decision, not a performance one.

## 1. The premise correction

The first spike (archive `2026-12-05-keel-sqlite-driver-spike`) rejected
liustack v0.5.0 because `SELECT $2, $1` with `("one","two")` returned
`("one","two")` instead of `("two","one")`. That is **core SQLite behavior**:
`$N` is a named parameter bound in appearance order; `?N` is the positional
parameter with index N. modernc's "`$N` is positional index N" is the private
extension. Confirmed against stock SQLite 3.54.1 (ncruces WASM):

```
$2,$1 (one,two) -> "one","two"
?2,?1 (one,two) -> "two","one"
```

liustack v0.6.1 matches core. The adapter suite on `origin/main` has exactly
one failure, and it is the one statement written against modernc's extension:

```
--- FAIL: TestTenantSchemaUpgradesFromV9ToV10 (3.12s)
    schema_v10_test.go:286: run placement after reopen = { false}/0/{0 false}, want ...
```

The statement is `UPDATE runs SET group_id = $3 ... WHERE tenant_id = $1 AND
session_id = $2` (appearance order `$3,$1,$2`). Issue #119 rewrites these
sites to `?N`; that is semantics-preserving under modernc and portable to
liustack. The spike therefore tests both shapes: as-is on `origin/main`, and
with a build-tagged `$N`->`?N` rewrite (`spike_rewrite_dollar`) that emulates
#119 at the adapter boundary. The default build has no rewrite.

## 2. Inventory: every production modernc surface

| File | modernc surface | liustack mapping |
|---|---|---|
| `internal/store/sqliteadapter/sqliteadapter.go` | `sqlite.RegisterConnectionHook`, `sqlite.Error.Code`, `sqlite3.SQLITE_*`, `_time_integer_format`, `_inttotime` | per-pool `NewConnector`; `Error.ExtendedCode`; `sqlite.IOERR/BUSY/LOCKED/CONSTRAINT*`; drop modernc-only DSN params, add `_wal_limit=0` |
| `internal/store/sqliteadapter/authorizer.go` | `AuthorizerActionCode`, `AuthorizerReturnCode`, `Auth*`, private `sqlite.Driver` + hook, `AuthorizerFn`, `AuthorizerRegisterer` | `AuthAction`, `AuthResult`, `Action*`, `WithAuthorizer`/`WithLimit`/`WithDefensive` |
| `internal/store/sqliteadapter/watch.go` | `openPool(dsn, authorizer, 1)` | `openPool(dsn, poolMode, 1)` |
| `internal/store/sqlite_open.go` | comment only (adapter API unchanged) | text updated |
| `internal/store/identity_errors.go`, `sqlite_identity_errors.go` | comment/hook only (`sqliteadapter.ConstraintInvalid`) | unchanged API; `ConstraintInvalid` uses `ExtendedCode` |
| `internal/pluginstorage/sqlite_open.go` | `sqlite.Error.Code`, `sqlite3.SQLITE_*`, `sql.Open("sqlite", ...)` | `Error.ExtendedCode`, `sqlite.CONSTRAINT*`; package driver still registers `sqlite` |
| `internal/storagemount/reset_sqlite.go` | private `sqlite.Driver` to bypass the process-wide ATTACH hook | `sqlite.NewConnector` with no authorizer |
| `internal/storageregistry/testsupport_test.go` | blank `modernc.org/sqlite` import | blank `github.com/liustack/sqlite` |
| `internal/architecture/plugin_split_boundary_test.go` | driver-import boundary on `modernc.org/sqlite` | checks liustack and modernc through board adapters |

No other production package imports modernc. `go list -deps` for
`./internal/store`, `./internal/agent`, `./internal/servicehost`,
`./internal/pluginstorage`, `./internal/storagemount` and
`./internal/store/sqliteadapter` now contains liustack and **not** modernc.

## 3. Port details

### 3.1 Pools and authorizer

Each pool is its own `sqlite.NewConnector` + `sql.OpenDB`:

- tenant runtime: `WithAuthorizer(tenantGuardAuthorizer)`,
  `WithLimit(LimitAttached, 0)`, `WithDefensive()`;
- migration/control/checkpoint/watch: attach-deny authorizer +
  `LimitAttached=0`.

The tenant policy is the same boundary as modernc: DDL (incl. TEMP), writes to
`tenant_meta`/`schema_migrations`, value-setting durability/integrity pragmas
and ATTACH/DETACH are denied; `sqlite.NeededByDriver` keeps BEGIN/COMMIT/
ROLLBACK and `PRAGMA data_version` allowed. liustack has no process-wide
connection hook; only the pools this package opens carry the policy. A raw
`sql.Open("sqlite", ...)` elsewhere in the process is no longer attach-denied.

### 3.2 Error taxonomy

liustack `Error.Code()` is the primary code; `ExtendedCode()` carries
UNIQUE/PRIMARYKEY/FOREIGNKEY. The adapter now prefers `ExtendedCode()` and
falls back to `Code()` for test fakes. Verified codes:

```
unique: code=19 extended=2067
pk:     code=19 extended=1555
notnull:code=19 extended=1299
check:  code=19 extended=275
```

`Classify`, `ConstraintInvalid` and `IsSyncFailure` use the extended accessor;
`pluginstorage.classifySQLite` does too.

### 3.3 DSN

Kept: `_pragma=busy_timeout/foreign_keys/recursive_triggers/journal_mode/
synchronous/cache_size`, `_txlock=immediate`.
Dropped: `_time_integer_format=unix_micro`, `_inttotime=1` (liustack rejects
unknown `_` parameters; the subset binds int64 micros itself).
Added: `_wal_limit=0` so the adapter's WAL governor is the only
size-triggered restart policy.

### 3.4 Other openers

- `pluginstorage`: keeps `sql.Open("sqlite", dsn)` and `_time_format=sqlite`;
  only the error-code accessor changed. `_time_format=sqlite` is liustack's
  supported format.
- `storagemount`: `VACUUM INTO ?` uses `sqlite.NewConnector` with no
  authorizer, so the store's attach-deny policy does not apply to the snapshot
  statement.
- `cmd/keel` builds with `CGO_ENABLED=0`; so do the adapter, plugin storage and
  storage mount packages.

## 4. Conformance

Commands and results. Host: Apple M1, 16 GiB, macOS 27.2.0 arm64, Go 1.27.4;
load average 280-370 during the runs because the host is shared with unrelated
rust builds.

| Command | Result |
|---|---|
| `go test ./internal/store/sqliteadapter -count=1` (no #119 shim) | **FAIL** 1 test: `TestTenantSchemaUpgradesFromV9ToV10`, out-of-order `$N`; 123.5s |
| `go test -tags spike_rewrite_dollar ./internal/store/sqliteadapter -count=1` | **ok**, 16.3s |
| `go test -tags spike_rewrite_dollar ./internal/pluginstorage/... ./internal/storagemount/...` | **ok**, 0.6s / 1.5s |
| `go test -tags spike_rewrite_dollar ./internal/architecture ./internal/storageregistry` | **ok**, 23.5s / 0.6s |
| `go test -tags spike_rewrite_dollar ./internal/kernel -count=1` | **ok**, 93.3s |
| `go test -tags spike_rewrite_dollar ./internal/placement -count=1` | **ok**, 18.1s |
| `go test -tags spike_rewrite_dollar ./internal/store -count=1` | **ok**, 358.5s (SQLite tests pass; PostgreSQL tests skip without `KEEL_TEST_DSN`) |
| `go test -tags spike_rewrite_dollar ./internal/agent ./internal/servicehost -count=1` | **ok**, 3.1s / 10.5s |
| `go test -tags spike_rewrite_dollar -race ... ./internal/store/... ./internal/agent/... ./internal/servicehost/... ./internal/pluginstorage/... ./internal/storagemount/...` | see §4.1 |
| `TestTenantGuard*` (15 tests) | **all PASS**; trigger overhead 2.56x at 2,000 inserts |

### 4.1 Race suite

The first race run hit Go build-cache corruption (`could not import
encoding/json ... no such file or directory`) for `internal/store`,
`internal/agent` and `internal/servicehost`; `sqliteadapter`,
`pluginstorage`, `storagemount`, `pgadapter` and `storage` passed. The rerun
used `GOCACHE=/tmp/keel-spike-gocache` and `-p 2`; on a host at load 480 it
produced:

```
ok   .../internal/store/sqliteadapter   370.024s
ok   .../internal/store/pgadapter        1.615s
ok   .../internal/store/storage          1.705s
ok   .../internal/agent                  9.360s
ok   .../internal/servicehost          161.522s
ok   .../internal/pluginstorage          3.191s
ok   .../internal/storagemount           9.245s
--- FAIL: TestSQLiteAppendEventWaitsForCoordinatorSlot (16.82s)
    sqlite_write_coordinator_append_test.go:18: acquire: context deadline exceeded
FAIL .../internal/store  1747.023s
```

The single failure is environmental: the test opens the store and acquires a
write slot inside a 10s context; under the race detector plus load 480 that
open+acquire exceeded 10s. The same test passes in 19.9s when its context is
raised to 60s (diagnostic only; the file was reverted), and the non-race
`./internal/store` suite passes in 358s. Every other package and every other
store test passed under race. No data race was reported.

## 5. Authorizer attack matrix

`TestTenantGuardTenantMetaIsImmutable` and the other `TestTenantGuard*` tests
pass on the liustack connector. The attack list covers `UPDATE tenant_meta`,
`DROP TRIGGER`, `DROP TABLE tenant_meta`, `PRAGMA writable_schema=ON`,
`PRAGMA recursive_triggers=0`, TEMP shadow tables, `CREATE/DROP` DDL,
virtual tables and `ATTACH`. All are denied; identity and guard triggers are
unchanged.

The only modernc behavior not reproduced is the process-wide
`RegisterConnectionHook`: liustack's authorizer is per connector. Every pool
this package owns is guarded; the board adapter and any raw `sql.Open` are
not. The final cutover must make that a single policy.

## 6. Two-process WAL / busy-timeout / checkpoint probe

Probe: `/tmp/keel-spike-bin/walprobe` (liustack) and
`/tmp/keel-spike-bin/walprobe-modernc`, same SQL, WAL + `synchronous=NORMAL`,
`_txlock=immediate`, 5s busy timeout unless stated.

| Scenario | liustack | modernc |
|---|---|---|
| writer holds `BEGIN IMMEDIATE` 1.2s; second process writes 20 rows | 20 ok, 0 fail, 1072ms | parity (same shape) |
| `busy_timeout=0` against a held writer | 5 fail, `sqlite: database is locked (5)` | same |
| RESTART checkpoint with a live reader cursor and 221 WAL frames | `busy=0 log=221 checkpointed=221`, 281ms | `busy=0 log=221 checkpointed=221`, 371ms |
| checkpoint after reader released | 0/221/221, 4ms | 0/221/221, 0ms |

The checkpoint result and cross-process wait behavior match. `_wal_limit=0`
keeps the adapter's governor in charge; liustack's driver-level WAL restart is
disabled in the adapter.

## 7. Benchmarks

Method: copied archived harness (`bench/harness`) extended with store-shaped
workloads; separate modules for modernc, liustack and ncruces because modernc
and liustack both register `sqlite`. Same DSN (`journal_mode=WAL`,
`synchronous=NORMAL`, `foreign_keys=1`, `recursive_triggers=1`,
`cache_size(-2000)`, 5s busy timeout, `_txlock=immediate`) and same SQL. Five
paired repeats per shape; driver order alternates each repeat. Host load
280-370, so these are indicative, not clean-room numbers.

| Shape | liustack ops/s (p50/p95 us) | modernc ops/s (p50/p95 us) | Read |
|---|---:|---:|---|
| event append, 1 tenant, batch 1 | 3,791 (545/5,330) | 3,914 (448/4,075) | parity; modernc tail better |
| event append, 8 tenants, batch 1 | 9,885 (68/896) | 7,592 (82/2,356) | liustack +30% |
| 1k-event session load | 287 (3,615/119,299) | 147 (20,491/204,630) | liustack ~2x |
| checkpoint save/load 64 KiB | 941 (867/21,071) | 1,025 (203/8,850) | modernc p50/p95 better |
| task list (1,000 rows/session, LIMIT 50) | 15,025 (53/240) | 2,921 (271/6,102) | liustack ~5x |
| blob 16 x 64 KiB write + read | 58 (35,880/197,947) | 58 (19,713/213,893) | parity; modernc p50 better |
| WAL pressure (4 writers + 2 readers) | 1,241 (1,158/5,848) | 945 (309/2,467) | liustack throughput; modernc latency |
| insert, 2 conns, batch 1 | 3,755 rows/s (131/640) | 3,558 rows/s (66/430) | parity; modernc p50 better |

- No shape shows a consistent, material liustack regression; the large wins
  (task list, event load, 8-tenant append) and losses (checkpoint p50, WAL p95)
  do not agree across workloads. Performance is **not** a cutover argument in
  either direction; under this host load the ranges overlap for the shapes
  that matter most.
- Issue #119's gate says a driver switch is considered only with a **p95
  improvement of at least 25%**. That gate is **not met**: the 1-tenant append
  p95 is worse (5,330 vs 4,075 us), checkpoint p95 is worse (21,071 vs 8,850
  us), WAL p95 is worse (5,848 vs 2,467 us), and the wins (task list, event
  load, 8-tenant append) are workload-specific. A cutover now would be a
  supply-chain/cgo decision, not a performance decision.
- Peak RSS is similar (liustack 15-81 MiB, modernc 18-54 MiB depending on the
  shape); liustack's event-load run holds more page cache.
- Zero failures/busy errors in every paired run.
- The production pools carry an authorizer, which disables liustack's group
  commit. Keel's write path uses explicit `BEGIN IMMEDIATE` transactions, where
  group commit does not apply; the bare-driver numbers above are therefore
  representative for the transactional path, not for autocommit control writes.

Raw JSON: `bench/paired/` (new) and `bench/results/` (three sequential
repeats). Scripts: `bench/run-paired.sh`, `bench/run-store-workloads.sh`.

## 8. ncruces/go-sqlite3 fallback

`github.com/ncruces/go-sqlite3 v0.38.2`:

- **cgo-free:** yes. It embeds a WASM SQLite and translates it with wasm2go;
  only Go and `golang.org/x/sys` are required.
- **Driver name:** `sqlite3` (configurable at build time), so it does **not**
  collide with modernc's `sqlite`. It can therefore coexist with the board's
  modernc today, but that leaves two SQLite engines in one process.
- **API:** `_pragma` and `_txlock` in the DSN, `Error.Code()`/`ExtendedCode()`,
  and `(*sqlite3.Conn).SetAuthorizer`. The database/sql driver has no
  connector-level authorizer option; a port needs a `driver.Connector` wrapper
  that type-asserts the connection to `interface{ Raw() *sqlite3.Conn }` and
  calls `SetAuthorizer` after `Connect`. No `WithLimit`/`WithDefensive`, but
  the same PRAGMAs and `LimitAttached` are available on the raw connection.
- **Performance:** paired 3-repeat smoke: insert batch 1 on 2 conns 2,327
  rows/s (liustack 3,755, modernc 3,558); 1-tenant event append 1,317 ops/s
  (liustack 3,791, modernc 3,914). Roughly 0.35-0.65x the native drivers.

Verdict: a valid cgo-free fallback that avoids the duplicate `sqlite` name, but
materially slower and requires a connector wrapper plus a DSN/time-format
port. Do not use it unless the board cannot move and a keel-only cutover is
mandatory.

## 9. Go/no-go and blockers

**No-go today; go after two prerequisites.** A direct replacement (no dual
driver, no flag, no runtime selection) is feasible: the adapter, plugin
storage and storage-mount ports pass their suites with the #119 emulation, the
authorizer matrix passes, error classification matches, and cross-process WAL
behavior matches. The remaining blockers are not in liustack:

1. **#119 must land first.** On `origin/main` the adapter suite fails exactly
   on the modernc-only out-of-order `$N` statement. Do not merge before #119;
   the spike's `spike_rewrite_dollar` tag is only test evidence and must be
   deleted in the cutover PR.
2. **`github.com/jixoai/keel-board v0.2.0` still links modernc.**
   `internal/boardintegration/storage_sqlite.go` imports
   `keel-board/sqliteadapter`, which imports `modernc.org/sqlite`. The binary
   then contains both registrations and panics before any command:

   ```
   panic: sql: Register called twice for driver sqlite
   goroutine 1 [running]:
   database/sql.Register(...)
   modernc.org/sqlite.init.0()
   ```

   This is a hard blocker. keel-board must release a liustack (or ncruces)
   build first, or the board SQLite adapter must be split behind a separate
   binary/process. A build tag that removes the board SQLite path would change
   production behavior and is not the intended cutover.

### 9.1 Final PR file list

- `go.mod`, `go.sum`: add `github.com/liustack/sqlite`; after the board move,
  remove `modernc.org/sqlite` and its indirect-only dependencies.
- `internal/store/sqliteadapter/sqliteadapter.go`: imports, `denyAttach`
  removal, `openPool` connector mode, `sqliteCode` extended-code preference,
  `ConstraintInvalid`, DSN.
- `internal/store/sqliteadapter/authorizer.go`: action/result types, tenant
  authorizer, `WithAuthorizer`/`WithLimit`/`WithDefensive`, `openPool`.
- `internal/store/sqliteadapter/watch.go`: `openPool` mode/error.
- `internal/pluginstorage/sqlite_open.go`: import, `ExtendedCode`, constants.
- `internal/storagemount/reset_sqlite.go`: `NewConnector` snapshot.
- `internal/storageregistry/testsupport_test.go`: driver import.
- `internal/architecture/plugin_split_boundary_test.go`: driver boundary.
- Delete `internal/store/sqliteadapter/placeholder_spike.go` and
  `placeholder_straight.go` after #119.
- The tests the PR must run: `go test -race ./internal/store/...
  ./internal/agent/... ./internal/servicehost/... ./internal/pluginstorage/...
  ./internal/storagemount/...`, the adapter suite, `./internal/kernel`,
  `./internal/placement`, `./internal/architecture`,
  `./internal/storageregistry`, plus `CGO_ENABLED=0 go build ./cmd/keel` and
  the release target matrix (darwin/arm64, darwin/amd64, linux/amd64,
  linux/arm64, windows/amd64 — all within liustack's build constraints).

### 9.2 Risk areas

- **Authorizer scope:** per-connector, no process-wide hook. All raw SQLite
  openers (board adapter, tests, future helpers) must use a guarded connector
  or the tenant guard has a hole.
- **Error-code accessor:** liustack `Code()` is primary. Any new code that
  switches on `Code()` for UNIQUE/CHECK/NOTNULL is wrong; use `ExtendedCode`.
- **WAL settings:** `_wal_limit=0` disables the driver's restart; the adapter
  governor owns it. liustack's automatic checkpoint/queue behavior differs
  internally from modernc; the two-process probe matches, but a long soak and
  power-loss run are still required.
- **Plugin storage:** it opens its own package-driver pools with no authorizer;
  its tests pass, but its `sql.Open("sqlite")` must not be mistaken for a
  guarded store pool.
- **Release:** liustack supports the five release targets; verify
  `CGO_ENABLED=0` and the final binary size/time in CI.
- **`$N`:** the cutover is only safe after #119; the emulation tag is not a
  production feature.

## 10. Reproduction

```sh
# Build/port
go test ./internal/store/sqliteadapter -count=1
go test -tags spike_rewrite_dollar ./internal/store/sqliteadapter -count=1

# Requested suites with #119 emulation (isolated cache if the host cache is noisy)
GOCACHE=/tmp/keel-spike-gocache go test -tags spike_rewrite_dollar -race -count=1 -p 2 \
  ./internal/store/... ./internal/agent/... ./internal/servicehost/... \
  ./internal/pluginstorage/... ./internal/storagemount/...

# Authorizer matrix
go test -tags spike_rewrite_dollar ./internal/store/sqliteadapter -run TestTenantGuard -v

# Benchmarks
openspec/changes/spike-liustack-driver-cutover/bench/run-paired.sh
```

## 11. Limitations

- The host was under heavy external load (load average 280-370) for all
  measurements; the paired runs alternate driver order but do not make the host
  quiet. Rerun on a quiet host for capacity decisions.
- No Windows run, no power-loss/crash injection, no multi-hour soak, no
  long-lived two-process writer over many checkpoints.
- The #119 emulation rewrites `$N` at the adapter boundary, not in the static
  SQL; the real #119 patch must be reviewed for SQL literals outside the
  adapter path (PostgreSQL `$N` must not be rewritten). #119's stated scope is
  `internal/store/**`, which includes `sqliteadapter/schema_v10_test.go` (the
  one failing fixture); if its sweep excludes `_test.go`, the cutover PR must
  rewrite that fixture itself.
- ncruces was assessed with a smoke benchmark, not a port.
