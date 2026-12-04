# Proposal: keel-sqlite-driver-spike

> Spike for issue [#22](https://github.com/jixoai/keel/issues/22). Baseline:
> `main` at `b31015a3`. This change is an evaluation, not a production switch.
> No production default, root `go.mod`, or release configuration changes.

## Why

Keel's SQLite adapter uses `modernc.org/sqlite v1.63.0` (pure Go, no cgo). The
owner asked whether `github.com/liustack/sqlite v0.5.0` should replace it,
specifically because liustack claims in-process writer serialization and group
commit. The earlier v0.4.1 review was desk research: it recorded authorizer,
DSN and error-code gates but did not measure the concurrent-write claim, and it
did not test the current adapter against the driver.

The decision needs evidence, not a driver README: measured throughput and tail
latency for 64 concurrent writers in WAL mode, the actual `SQLITE_BUSY` rate,
process memory, whether liustack exposes a per-connection authorizer equivalent
to modernc's `Driver.RegisterConnectionHook` + `Authorizer`, and whether the
existing adapter/store conformance suite passes after a minimal driver swap.

## What Changes

This change adds only evaluation code and a decision record:

- Two independent benchmark modules (`bench/modernc`, `bench/liustack`) because
  both drivers register the process-global `sqlite` driver name and cannot be
  linked into one binary. Each runs 64 goroutines inserting into one WAL
  database in three shapes: explicit `BEGIN IMMEDIATE` per insert (Keel's
  runtime shape), explicit transactions batching 10 inserts, and autocommit
  (the only shape liustack's group commit merges).
- An A/B authorizer probe: the real `internal/store/sqliteadapter` guarded pool
  against the same statements on a bare liustack connection (drop guard
  trigger, rewrite `tenant_meta`, `ATTACH`, `PRAGMA writable_schema`, temp
  shadow table, DDL).
- A minimal driver swap: a `modernc.org/sqlite` API shim over liustack (authorizer
  a deliberate no-op) in a temporary worktree, so the unmodified adapter and
  store tests compile and run. The shim exposes incompatibilities instead of
  hiding them.
- `REPORT.md` with the benchmark table, authorizer conclusion, swap-test
  failures and a recommendation: keep modernc, adopt liustack with named
  upstream work, or hybrid.

The change does **not** modify `internal/store/sqliteadapter`, the root
`go.mod`, build tags, CI or release assets.

## Capabilities

### New Capabilities

- `sqlite-driver-evaluation`: repeatable benchmark modules, an authorizer
  parity probe, a minimal-swap conformance exercise, and the recorded
  recommendation.

### Modified Capabilities

- `storage-sqlite`: the existing engine-replacement gate gains explicit,
  testable requirements for measured parity, `$N` parameter semantics and a
  recorded authorizer-difference requirement that is non-blocking under the
  semantic-only storage interface. The production baseline stays modernc.

## Impact

- Code: only `openspec/changes/keel-sqlite-driver-spike/bench/**` (nested
  modules, not part of the root module graph).
- Runtime: none. No `internal/` or `cmd/` change.
- Dependencies: root `go.mod`/`go.sum` unchanged; benchmark modules pin
  `modernc.org/sqlite v1.63.0` and `github.com/liustack/sqlite v0.5.0`.
- Release/CI: unchanged.
- Risk: none to production; the benchmark and probes are evidence artifacts.

## Non-goals

- Switching the default SQLite driver.
- Changing the `sqliteadapter` API or adding a runtime driver plugin system.
- Replacing PostgreSQL support or the lite/full build split.
- Filing or implementing the upstream liustack hook/named-parameter fixes;
  this spike documents what they would need to be.
