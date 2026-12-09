# Tasks: spike-liustack-driver-cutover

> Spike for #119/#88. Evaluation and port prototype only; do not merge before
> #119 lands and keel-board leaves modernc.

## 1. Inventory and setup

- [x] 1.1 Create the spike worktree from `origin/main` (`386eae2a`) on branch
  `spike/liustack-driver`; never touch the release worktree or the
  #119 worktree.
- [x] 1.2 Inventory every production modernc reference: `sqliteadapter`
  (driver, `Error`, result codes, `RegisterConnectionHook`, `Authorizer`),
  `sqlite_open.go`, `identity_errors.go`, `sqlite_identity_errors.go`,
  `pluginstorage/sqlite_open.go`, `storagemount/reset_sqlite.go`.
- [x] 1.3 Fetch `github.com/liustack/sqlite v0.6.1`; inspect
  `WithAuthorizer`/`WithLimit`/`WithDefensive`, `Error.Code`/`ExtendedCode`,
  the DSN grammar, and the build constraints.

## 2. Port

- [x] 2.1 `sqliteadapter`: `NewConnector` + `sql.OpenDB` per pool;
  `WithAuthorizer(tenantGuard)` + `WithLimit(LimitAttached,0)` +
  `WithDefensive()` on the tenant runtime pool; attach-deny on
  migration/control/checkpoint/watch pools.
- [x] 2.2 `sqliteadapter`: prefer `ExtendedCode()` for unique/primary-key/
  foreign-key/check/null classification; keep `Code()` fallback for test
  fakes.
- [x] 2.3 DSN: drop `_time_integer_format`/`_inttotime`; add `_wal_limit=0`;
  keep WAL/NORMAL/foreign_keys/recursive_triggers/busy_timeout/cache_size and
  `_txlock=immediate`.
- [x] 2.4 Port `pluginstorage/sqlite_open.go` (driver import, extended codes,
  `_time_format=sqlite` retained) and `storagemount/reset_sqlite.go`
  (`NewConnector` for the snapshot, no process-wide hook).
- [x] 2.5 Update architecture/storage-registry test fixtures and stale comments.
- [x] 2.6 Add build tag `spike_rewrite_dollar` (`$N` to `?N` at the adapter
  boundary) as #119 emulation; default build is a straight replacement.

## 3. Conformance

- [x] 3.1 Run the adapter suite without the shim: one failure,
  `TestTenantSchemaUpgradesFromV9ToV10`, caused by the out-of-order `$N`
  UPDATE; all other adapter tests pass.
- [x] 3.2 Run the adapter suite with the shim: all pass.
- [x] 3.3 Run `go test -race` for `./internal/store/...`, `./internal/agent/...`,
  `./internal/servicehost/...`, `./internal/pluginstorage/...`,
  `./internal/storagemount/...` with the shim and an isolated GOCACHE.
- [x] 3.4 Run the tenant-guard attack matrix (`TestTenantGuard*`) and record
  the pass list.
- [x] 3.5 Two-process WAL probe: writer wait, `busy_timeout=0` BUSY,
  checkpoint under a live reader, cross-process parity with modernc.

## 4. Benchmarks

- [x] 4.1 Extend the archived harness with store-shaped workloads: event
  append (1/8 tenant files, batch 1/10), 1k-event load, checkpoint save/load,
  task list, blob chunks, WAL pressure.
- [x] 4.2 Separate modules for modernc, liustack and ncruces; same DSN, SQL,
  pool sizes and payload.
- [x] 4.3 Run 3 sequential repeats plus 5 paired repeats per shape; report
  p50/p95, throughput, failures/busy, RSS.
- [x] 4.4 Assess ncruces/go-sqlite3 as fallback: cgo-free (WASM), driver name
  `sqlite3`, public `SetAuthorizer`, extended codes, `_pragma`/`_txlock`.

## 5. Decision

- [x] 5.1 Record the blocker: `internal/boardintegration` imports
  `keel-board/sqliteadapter` (modernc), so `cmd/keel` panics with duplicate
  `sqlite` driver registration.
- [x] 5.2 Write `REPORT.md` with go/no-go, exact files/tests for the final PR,
  risk areas and the #119 dependency.
- [ ] 5.3 Commit with the bot marker, push the spike branch, open a draft PR /
  comment on #119 or #88; do not merge.

## 6. Cleanup

- [ ] 6.1 Delete the #119 emulation tag/file in the final cutover PR.
- [ ] 6.2 Re-run the full suite after #119 and the keel-board liustack release;
  remove `modernc.org/sqlite` from the binary and `go.mod` direct requires.
