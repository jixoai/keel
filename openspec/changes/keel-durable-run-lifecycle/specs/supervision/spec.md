# supervision delta (keel-durable-run-lifecycle)

## MODIFIED Requirements

### Requirement: 自动恢复是默认行为

Harness 进程启动 MUST 扫描所有非终态且可恢复的 Run 并自动恢复，MUST NOT 需要人工点击或显式命令；恢复 MUST 从账本重建，MUST NOT 依赖进程内状态；每个 Run 幂等，已提交工具结果不重放，未完成调用按幂等键重试。恢复 MUST 以同一 Run/Task 的新 Attempt 进行，MUST NOT 创建替代 Run 或 Task；正常中断的旧 Attempt MUST 被置 `abandoned`。

#### Scenario: 崩溃后续跑
- **WHEN** 内核进程在 run 中途被 `kill -9`，Harness 重新启动
- **THEN** 该会话以同一 Run 的新 Attempt 自动继续，事件 seq 连续，客户端按 `Last-Event-ID` 续传，无需用户操作

#### Scenario: 容器重启
- **WHEN** 部署在服务器上的 Docker 容器重启
- **THEN** 所有可恢复的 running/pending Run 在启动后自动恢复，恢复事实写入账本（含原因与次数）

## ADDED Requirements

### Requirement: 取消状态不参与自动恢复

`canceled` Run MUST NOT 被恢复；`canceling` Run MUST 收敛为 `canceled`，MUST NOT 续跑：无活跃 Attempt 或 Attempt 租约过期时，恢复扫描 MUST 在同一 Run 行锁内把旧 Attempt 置 `abandoned`、Run 置 `canceled`、写 `run.canceled`、释放槽位并晋升会话队列。带 `run_cancels` 的 Run MUST NOT 启动新 Attempt；`queued` Run 只等待 promotion/Attach，spawn placeholder 超时由扫描取消。取消 Run 的未完成 tool call MUST NOT 被自动重试或伪造成 `tool.result`。

#### Scenario: 取消后不恢复
- **GIVEN** Run R 在进程死亡前已 canceling
- **WHEN** Harness 重启扫描
- **THEN** R 被收敛为 canceled，不启动新 Attempt
- **AND** 其未完成 tool call 不被重新执行

#### Scenario: canceling 无活跃 Attempt
- **GIVEN** Run R 为 canceling 且没有活跃/未过期 Attempt
- **WHEN** 恢复扫描运行
- **THEN** R 直接终态 canceled，旧 Attempt 置 abandoned
- **AND** 组槽位释放并晋升队列

#### Scenario: queued 只等待晋升
- **GIVEN** Run R 在 session 或 placement 队列中
- **WHEN** 恢复扫描运行
- **THEN** 它不直接执行 R
- **AND** 只有 promotion 能把 R 变为 pending
