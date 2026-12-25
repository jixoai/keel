# Tasks: keel-sqlite-parity-hardening

> 验收命令见每项。实现完成后归档；未完成项必须写明原因。

## 1. WAL 治理

- [x] 1.1 `sqliteadapter.Config` 增加 `WALLimit *int64`、`FailClosedOnSyncError *bool`、
  `Observer`；nil `WALLimit` 默认 64 MiB，`0` 关闭尺寸触发。
- [x] 1.2 `store.Config`、`deploymentconfig.StorageConfig`、`keel serve` 透传
  `storage.wal_limit` 与 `storage.sqlite_fail_closed_on_sync_error`。
- [x] 1.3 写槽释放后异步检查 `PRAGMA wal_checkpoint(PASSIVE)` 的帧数 × page_size；
  超限执行 `RESTART`，最多等 reader 100ms；失败按 `+limit/4` 退避。
- [x] 1.4 checkpoint 使用独立 1 连接池，不占 tenant 主连接；同一 DB 只允许一个
  在途检查。
- [x] 1.5 `CloseWithCheckpoint` 改为 `TRUNCATE`；失败进入 `Store.CloseError()`。
  TRUNCATE 在主连接池执行：独立 checkpoint 连接自身的 read mark 会阻塞 TRUNCATE。
- [x] 1.6 测试：`TestWALGovernorBoundsGrowthWithOverlappingReader`（≤1.25×limit、
  行不丢不乱序）、`TestWALLimitZeroDisablesSizeCheckpoints`、
  `TestWALCheckpointBackoffOnBusyReader`、`TestCloseTruncatesWAL`。

## 2. sync/I-O 失败 fail-closed

- [x] 2.1 `Classify` 识别 `SQLITE_IOERR`；新增 `ErrSyncFailed`（同时满足
  `storage.ErrTransient`）。
- [x] 2.2 `*DB` 增加 per-file latch；Query/QueryRow/Exec/Begin/Ping 在 latch 后
  一律返回 typed transient error；`Tx.Commit` 在 latch 后回滚并拒绝提交。
- [x] 2.3 tenant 文件在最后一个引用释放时丢弃并重建；control 文件 fail-closed
  直到进程重启。
- [x] 2.4 `sqlite_fail_closed_on_sync_error=false` 可关闭 latch，但保留原始错误与指标。
- [x] 2.5 测试：`TestSyncFailureLatchStateMachine`（latch → 全部拒绝 → close →
  新 DB 恢复）、`TestSyncFailureLatchCanBeDisabled`。真实 fsync 失败无法在
  modernc 上稳定注入；检测边界与限制见 `docs/SQLITE.md`。
- [x] 2.6 文档：`docs/SQLITE.md` 写清 modernc 的检测边界、control 不自动重建、
  以及“已报告提交不丢”的依据。

## 3. 能力收口

- [x] 3.1 新增 `internal/store/sqlite_capability_matrix.go`：逐项
  `implemented | accepted-501 | not-applicable`，含理由与复核日期 `2026-12-03`。
- [x] 3.2 覆盖 `docs/SQLITE.md` 的 PG-only 面：transcript search/export、command
  invocation、subagent-link/external-session projections、supervisor counters /
  checkpoint pruning、operator-scoped、LISTEN/NOTIFY、cross-process leases、
  ControlDB、PoolForTest、PoolStats/ListenNotifications。
- [x] 3.3 `TestSQLiteSurfaceDecisionTableIsWellFormed` +
  `TestSQLiteSurfaceConformance`：accepted-501 断言 `ErrUnsupported`（HTTP 501 由
  `cmd/keel` 的 lite E2E 覆盖），implemented 跑通，not-applicable 断言能力位/显式拒绝。
- [x] 3.4 `docs/SQLITE.md` 的矩阵加状态、理由、复核日期列。

## 4. 驱动替换闸门

- [x] 4.1 `specs/storage-sqlite` 增加 requirement：替换引擎前必须评估
  authorizer / DSN / 错误码 / 驱动名共存 / 每连接内存（含 Windows commit）/
  Go 版本耦合，并留下评估记录。
- [x] 4.2 `design.md` 记录本次 liustack v0.4.1 结论与证据摘要（表格，不粘贴长报告）。

## 5. 观测

- [x] 5.1 `internal/metrics` 新增 `sqlite_wal_bytes{db_kind}`、
  `sqlite_checkpoint_total{db_kind,result}`、`sqlite_sync_failures_total`；
  `db_kind` 白名单 `control|tenant|board|plugin`。
- [x] 5.2 `cmd/keel serve` 在打开 store 前创建 metrics registry 并注入；
  `db_kind` 不出现 tenant/path。
- [x] 5.3 `internal/metrics/sqlite_test.go`：固定 series 数；未知 `db_kind` /
  `result` 被丢弃；sync 计数可见。
- [ ] 5.4 board 适配器在外部 `keel-board` 模块、plugin namespace 由独立的
  `pluginstorage` 适配器打开；本次只给 core control/tenant 文件接线。两者复用
  `db_kind` 词表，但未在本 change 内改造（见“未实现项”）。

## 6. 验证

- [x] 6.1 `go test -tags sqlite ./internal/store/... ./internal/pluginstorage/...`
- [x] 6.2 `go test -tags sqlite ./internal/metrics/... ./internal/deploymentconfig/...`
- [x] 6.3 `go vet -tags sqlite ./internal/store/... ./internal/pluginstorage/...`
- [x] 6.4 `GOOS=windows GOARCH=amd64 go build -tags sqlite ./cmd/keel`
- [x] 6.5 commit（消息带 🤖），不 push / 不 merge；汇报 commit hash、逐项证据、
  未实现项与理由、对 lite 体积/重启 SLO 的影响。

## 7. 独立复核修复（2026-12-03）

- [x] 7.1 P1-1 能力表补 `command execution`、`trigger catch-up cursor`、
  `ListenNotifications()`；SQLite 上 `/v1/capabilities` 报
  `triggers.catchup=false` / `commands.execute=false`，并写启动日志。
  `TestSQLiteSurfaceDecisionTableMatchesDocs` 比较 docs 与代码表条目集合；
  `TestTriggerCatchUpAvailable`、`TestCapabilities`、lite E2E 断言能力位。
- [x] 7.2 P1-2 WAL `measure`/`RESTART` 错误接入 `noteSyncFailure` + 指标 + 退避；
  `TestWALGovernorErrorFeedsLatchAndBackoff` 覆盖 IOERR latch 与真实 measure 失败。
- [x] 7.3 P1-3 WAL 上界文案收窄：spec/docs/测试改为“reader 允许 checkpoint 时有界；
  旧快照期间可增长，由退避与 busy/timeout 指标治理”，测试改名
  `TestWALGovernorBoundsGrowthAfterReaderReleases`。
- [x] 7.4 P1-4 `keel serve` 关停调用 `CloseError` 并写 `close sqlite store` 日志；
  `TestCloseStoreAndLog` 覆盖错误/干净两条路径；docs 明确 metrics endpoint 可能已停。
- [x] 7.5 P2 `d.db`/`d.wal`/`g.db` 不再在关闭路径置 nil；`resetFailure` 只用于
  Open 重试；tenant 丢弃 latch 时过滤 `ErrSyncFailed`。`-race` 覆盖
  `TestConcurrentCloseAndUse`、WAL/sync/close 用例与 store 配置/能力用例。

## 8. 增量复核修复（2026-12-03）

- [x] 8.1 P1-A `command execution` 的 nil-store 分支改为 typed `store.ErrUnsupported`
  + 501（保留 `code=not_wired`）；`TestCommandExecuteNotWiredIs501` 与 lite E2E
  对 SQLite 路由断言 501；矩阵/docs 的 reason 同步为真实状态。
- [x] 8.2 P1-A `TestSQLiteSurfaceDecisionTableMatchesDocs` 现在逐行比较
  surface + status + reason + review date，不只比较 surface 集合。
- [x] 8.3 P1-B 新增 `accepted-capability` 状态，trigger catch-up 使用它；
  spec/design/docs/代码注释统一为“能力位 false + 启动日志，不假装有 501 路由”。
  `TestSQLiteSurfaceConformance` 区分 accepted-501 与 accepted-capability；
  harnessapi/lite E2E 用 `, ok := features[...]` 断言 `triggers.catchup` 键存在。
- [x] 8.4 P1-C `run()` 在 measure 前检查 `retryAfter`；measure 失败设置短时间
  退避，`maybeCheckpoint` 也门控；`TestWALGovernorMeasureBackoffSkipsMeasure`
  验证第二次 run 不调用 measure、backoff 到期恢复、sync-class 仍 latch。
- [x] 8.5 P2 `CloseWithCheckpoint` 幂等（共享 `closeOnce`，重复调用返回首次结果）；
  tenant eviction 的 busy TRUNCATE 不再进 `closeErrs`（仅最终关停记录）；
  `resetFailure` 不再重置 `syncReported`（冷开失败只计一次）。
