# Tasks: keel-tasklog-projection-repair

> Issue: jixoai/keel#137 · 基线 `origin/main` @ `2878dc0e` · 分支 `task/keel-137-tasklog-repair`
> 每步验证默认在仓库根执行；集成套件需要 `KEEL_TEST_DSN`。

## 1. 账本与投影的探测缝

- [x] 1.1 `kernel.Reader` / `LogStore` 新增 `TaskLedgerSeq(scope, beforeSeq)`，三种后端实现
      （PG 走 `events_task_seq` 部分索引；SQLite 同；Mem 反向扫描）。
- [x] 1.2 `store.Store.TaskProjectionSeq`：投影自身最新 seq（PG/SQLite）。
- [x] 1.3 PG `schema.sql` 与 SQLite tenant v29 增加 `events_task_seq`（六类 `task.*` 的部分索引）。
- [x] 1.4 `schema_v29_test.go`（v28→v29 增量、索引谓词）与 `docs/SQLITE.md` 说明。

验证：`go test ./internal/store ./internal/store/sqliteadapter -count=1`；
`TestSQLiteTaskProjectionProbe` / `TestPostgresTaskProjectionProbe`。

## 2. 原子投影写

- [x] 2.1 `Store.ApplyTaskProjection(tenant, session, event, card)`：事件行 + 卡行同一事务
      （PG `BEGIN`；SQLite `withTenantWrite`）。
- [x] 2.2 `tasklog.Projection` 增加 `ApplyEvent` 与 `ProjectedSeq`，移除 `UpsertCard`；
      `PgProjection` 与两处内存夹具同步。
- [x] 2.3 `project` 改用 `ApplyEvent`，并从投影读回当前卡（`cardAfterEvent`）。

验证：`TestSQLiteApplyTaskProjectionIsAtomic` / `TestPostgresApplyTaskProjectionIsAtomic`
（卡行违反租户内 task 唯一性 → 事件行回滚）。

## 3. 新鲜度门禁

- [x] 3.1 `ensureProjectionFresh(scope, beforeSeq)` + `ProjectionHealth` + `VerifyProjection`。
- [x] 3.2 `requireCard`：先认证再读卡；not-found 仍保留一次重建兜底。
- [x] 3.3 `EnsureCard`：先认证，崩溃过的初始卡不重复 `task.created`。
- [x] 3.4 `Panel`：读前认证并修复；只接投影（无 reader）时保持纯读。
- [x] 3.5 `project`：commit 后以 `beforeSeq=event.Seq` 认证，重建时不再重复 apply。
- [x] 3.6 `replayCard`（去重重放路径，`Create` 的幂等重试不经过 `requireCard`）：读卡前先认证，
      崩溃窗口后的幂等重试也修复投影，而不是返回旧卡。复核（PR #411）指出的 P1。

验证：`TestPanelRepairsAProjectionBehindTheLedger`、`TestWritePathRepairsBeforeValidating`、
`TestWritePathRepairsAMiddleGap`、`TestEnsureCardRepairsACrashedInitialCreate`、
`TestProjectionRepairIsScopedToOneSession`、`TestVerifyProjectionReportsTheProbe`、
`TestDedupedCreateRetryRepairsTheCrashWindow`。

## 4. 崩溃窗口（kill -9）

- [x] 4.1 `TestTaskProjectionCrashHelper`：re-exec 子进程，真 commit 后阻塞在 `ApplyEvent`，
      父进程 `Process.Kill()`（SIGKILL）。沿用 `internal/agent/recovery_process_test.go` 的模式。
- [x] 4.2 `TestProjectionRepairsAfterKill9BetweenCommitAndProjection`：父进程重开 store/kernel/
      service，断言崩溃态（账本有、投影无）、下一次面板读修复、投影 seq 集合 = 账本 task seq 集合、
      无重复、再次探测不重建、后续写只追加一条。
- [x] 4.3 `TestProjectionRepairsOnNextWriteAfterKill9`：同一崩溃态由下一次写修复，
      历史标题顺序 = 初始卡 → 崩溃前提交 → 重启后写入。

## 5. HTTP 面

- [x] 5.1 `TestTaskPanelRepairsAProjectionBehindTheLedger`：GET task-panel 在投影落后时
      返回账本已提交的标题/状态与事件，投影行数 = 账本行数。

## 6. Mutation 证据

- [x] 6.1 临时让 `ensureProjectionFresh` 直接返回（等同移除修复），运行 1/3/4/5 的用例：
      7 个用例全部失败，症状与 issue 描述一致（面板旧卡、中间洞 [1 3] vs [1 2 3]、
      已关闭卡仍可 update、初始卡重复创建 409）。恢复后全绿。

## 7. 收口

- [x] 7.1 `openspec validate --strict keel-tasklog-projection-repair`。
- [x] 7.2 `go test -p 1 -count=1` 覆盖 `tasklog/store/store/sqliteadapter/harnessapi/kernel/
      httpapi/harnessext`（KEEL_TEST_DSN）全 ok；`-race -p 1` 覆盖
      `tasklog/store/harnessapi`（3.3s/166.1s/149.3s）与最终树上的 `tasklog/kernel`（3.5s/54.2s）全 ok。
      注：多包并行共用一个 scratch 库会在 DDL 上死锁，故用 `-p 1`。
- [x] 7.3 `go vet ./...`、`gofmt -l internal cmd`（空）、`go build ./...`、
      `node site/scripts/check-citations.mjs` → CITATIONS OK (1506)、
      `node scripts/race-shards.mjs --check` → 147 包并集一致、
      `node scripts/web-tests-shards.mjs --check` → 165 文件并集一致。
