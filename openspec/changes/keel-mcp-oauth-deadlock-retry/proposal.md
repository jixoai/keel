# Proposal: keel-mcp-oauth-deadlock-retry

## Why

Issue #580: `gates` 的 `go test -tags pgtest ./internal/store` 偶发失败
`TestMCPOAuthPendingPruneConcurrent`，红输出为
`store: prune MCP OAuth pending: storage: transient: ERROR: deadlock detected (SQLSTATE 40P01)`；
PR #576 的 gates 还出现过一次 `57014`（statement timeout）。

本地 PG 18 复现（`origin/main` `6544183a`，`-count=50`）：1/50 失败，PG 日志显示
三个并发 `DELETE FROM mcp_oauth_pending ...` 之间互相等待 tuple/transaction 锁
（`deadlock detected`，`DETAIL: Process 709 waits for AccessExclusiveLock on tuple ...`）。
`PruneMCPOAuthPending`（`internal/store/mcp_oauth.go:394`）直接 `Exec` 无重试；
`StartMCPOAuthPending`（同文件 `:271`）事务整体失败也无重试。适配器
`internal/store/pgadapter` 已把 `40P01/40001/55P03` 归一为 `storage.ErrTransient`
（`storage: transient` 前缀），但这两个方法没有消费该类错误。

## What changes

- PostgreSQL 路径给 `PruneMCPOAuthPending`（幂等 `DELETE`）和
  `StartMCPOAuthPending`（supersede + insert 全或无事务，可整体重放）加**有界 transient 重试**：
  4 次尝试、`10+attempt*20ms` 退避、`ctx.Done()` 立即返回，与
  `UpsertNotificationDevice`（`internal/store/notification_devices.go:142-170`）范式一致。
- 可重试类别：`isRetryableTx`（adapter 已归一化的 `40P01/40001/55P03`）加 `57014`
  （仅这两个幂等操作；adapter 自身的 transient 分类不变，`internal/kernel/kernel_test.go`
  的 `57014` 非可重试断言不受影响）。
- SQLite 路径不变（写协调器串行化写入，无 transient 竞争）。
- 语义保持：`PruneMCPOAuthPending` 仍只按同一谓词删除，返回成功尝试的
  `RowsAffected`；`StartMCPOAuthPending` 每次重试从全新事务开始，保留
  advisory xact lock、one-active 部分唯一索引与既有返回值/错误文案。
- 新增无 PG 依赖的单测：重试分类（40P01/40001/55P03/57014）、永久错误不重放、
  重试预算有界、取消立即返回、prune 幂等重放、start 整事务重放（含 Begin 瞬态失败重开事务）、
  start 永久错误不重放。
- 复核 P2 修正：Requirement 拆为两条（每条 ≤500 字符，`openspec validate --strict` exit 0）；
  重试最后一次失败后不再 sleep（退避总时长 ~90ms，原 ~140ms）；补齐 `beginFailures` 用例。

## Non-goals

- 不改 schema/索引，不改 `pgadapter` 的 transient 归一化范围（`57014` 不进入全局
  `storage.ErrTransient`）。
- 不改 `internal/mcp/oauth` 调用方与 runtime prune 循环（已按 tick 重试，store 层
  负责单次调用内的有界重试）。
- 不改测试断言；`TestMCPOAuthPendingPruneConcurrent` 仍要求「no sweep may fail」。
