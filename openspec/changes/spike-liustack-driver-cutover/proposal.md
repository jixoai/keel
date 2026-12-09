# Proposal: spike-liustack-driver-cutover

> Spike: assess a direct cutover from `modernc.org/sqlite v1.63.0` to
> `github.com/liustack/sqlite v0.6.1`, with no dual-driver fallback.
> Base: `origin/main` at `386eae2a`. Branch: `spike/liustack-driver`.
> This change is an evaluation and a port prototype; it does not change the
> production default and must not merge before issue #119 and the keel-board
> driver move.

## Why

The first driver spike (archive `2026-12-05-keel-sqlite-driver-spike`) rejected
liustack v0.5.0 because it bound `$N` by argument appearance order, which the
spike treated as a driver bug. That reading was wrong about SQLite: core
SQLite treats `$N` as a named parameter bound in appearance order; modernc's
"`$N` is positional index N" is the private extension, and Keel's store was
written against it. Issue #119 rewrites the affected sites to `?N`, which is
positional in every driver and therefore portable.

liustack v0.6.0 added a public per-connector authorizer (`WithAuthorizer`),
SQLite limits (`WithLimit`) and defensive mode (`WithDefensive`), removing the
v0.5.0 authorizer gap. v0.6.1 is cgo-free and is the candidate for one direct
replacement: no dual driver, no runtime flag, no fallback.

## What Changes

- Port `internal/store/sqliteadapter` to liustack:
  - connector construction (`NewConnector`/`sql.OpenDB`) instead of a private
    `sqlite.Driver` + `RegisterConnectionHook`;
  - `WithAuthorizer`, `WithLimit(LimitAttached,0)` and `WithDefensive` on the
    tenant runtime pool; attach-deny authorizer on migration/control pools;
  - result-code classification via `ExtendedCode()` (liustack `Code()` is the
    primary code; modernc's returned the extended code);
  - DSN: drop modernc-only `_time_integer_format`/`_inttotime`, add
    `_wal_limit=0` so the adapter's WAL governor is the only restart policy.
- Port `internal/pluginstorage/sqlite_open.go` and
  `internal/storagemount/reset_sqlite.go`; update the architecture boundary
  test and the storage-registry test fixture.
- Add a spike-only build tag `spike_rewrite_dollar` that rewrites `$N` to `?N`
  at the adapter boundary, so the suite can run as if #119 had landed. The
  default build is a straight replacement; the tag and file are deleted after
  #119.
- Extend the archived bench harness with store-shaped workloads (event append
  with 1/8 tenant files, 1k-event load, checkpoint save/load, task list, blob
  chunks, WAL pressure) and run modernc/liustack/ncruces in separate modules.
- Record the go/no-go, the exact blocker (keel-board still links modernc), the
  files the final PR touches, and the ncruces fallback assessment in
  `REPORT.md`.

## Capabilities

### New Capabilities

- `sqlite-driver-cutover`: a direct-replacement port, a build-tagged
  #119 emulation for pre-merge conformance, and store-shaped benchmark
  evidence.

### Modified Capabilities

- `storage-sqlite`: the engine-replacement gate now records the correct
  `$N`/`?N` semantics (`$N` is appearance-order named; `?N` is positional),
  requires an extended-code accessor for conflict classification, and requires
  the authorizer to be a public per-connector policy.

## Impact

- Code: `internal/store/sqliteadapter`, `internal/pluginstorage`,
  `internal/storagemount`, two test fixtures, root `go.mod`/`go.sum` (spike
  branch only).
- Runtime: none until the cutover PR; the spike branch's default build is a
  straight liustack replacement.
- `cmd/keel` cannot run on this branch: `internal/boardintegration` links
  `github.com/jixoai/keel-board/sqliteadapter`, which imports modernc, and both
  drivers register `sqlite`. This is the named blocker.
- Release: liustack's build constraints cover linux/darwin/windows
  amd64/arm64; the release matrix must be checked against them.

## Non-goals

- Merging the cutover in this change.
- Keeping both drivers behind a flag, build tag or runtime selection in the
  final design.
- Rewriting #119 sites here; the spike branch bases on `origin/main` and uses
  the build-tagged rewrite only as test evidence.
- Porting ncruces fully; it is assessed as a fallback only.
