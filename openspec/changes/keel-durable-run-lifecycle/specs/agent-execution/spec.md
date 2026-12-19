# agent-execution delta (keel-durable-run-lifecycle)

## MODIFIED Requirements

### Requirement: 持久 run 与租约

系统 SHALL 用不可变 `Run(run_id, session_id, task_id, kind, lineage, created_epoch)` 和 `RunAttempt(attempt_id, run_id, owner, lease_epoch, status)` 表示执行身份；status 词汇固定为 `queued|pending|running|canceling|canceled|done|failed` 与 `running|canceling|settled|canceled|abandoned|failed`。worker MUST 只 claim head 指向且 `pending`（或 `running` 租约过期）的 Run；`queued` head/非 claimable/带 `run_cancels` 的 Run MUST NOT 被 claim。owner-scoped 写入 MUST 校验 `(attempt_id, lease_epoch)` 与 cancel 状态。

#### Scenario: 崩溃后回收
- **GIVEN** 一个 run 处于 `running` 且其 Attempt 的 `lease_until` 已过期，且无 cancel 状态
- **WHEN** 任一 worker 轮询
- **THEN** 它领取该 run 并从已提交事件继续，不产生重复 user 事件

#### Scenario: 崩溃后回收同一 Run
- **GIVEN** Run R 处于 running 且其 Attempt 租约已过期，且无 cancel 状态
- **WHEN** 任一 worker 轮询
- **THEN** 它以同一 `run_id/task_id` 新建 Attempt 并从已提交事件继续
- **AND** 不产生重复 user 事件或新 Run

#### Scenario: 停用 Run 不被领取
- **GIVEN** Run R 为 canceling 或已有 `run_cancels` 行
- **WHEN** worker 轮询或旧 Attempt retry
- **THEN** R 不被 claim，也不插入新 Attempt

### Requirement: 同一会话串行

同一会话 MUST 最多一个 `pending|running|canceling` Run 与一个 active Attempt；`sessions.head_run_id` 可指向 queued head。queue 输入在 head 非终态时 MUST 创建新的 queued Run 并写 `session_run_queue`（不得新建 pending 绕过 queued head），按 per-session 单调 `seq` FIFO 晋升，MUST NOT 复用或覆盖旧 Run 行。guide 输入仅在 head 为 `pending|running` 时加入该 Run 而不新建；否则按 queue 处理。head 终态时同一事务 MUST 取最低非 canceled 队列行晋升或清空 head；`queued` Run 不占运行槽且不可 claim。

#### Scenario: 连发两条消息
- **GIVEN** 会话 S 有 active Run R1
- **WHEN** 客户端在 R1 结束前又提交一条 queue 消息
- **THEN** 创建 queued Run R2，顺序晚于 R1
- **AND** R2 只在 R1 终态后才被晋升/执行，事件顺序与 seq 一致

#### Scenario: guide 不产生新 Run
- **GIVEN** Run R 正在 running
- **WHEN** 一条 guide 消息被接受
- **THEN** 它加入 R 的输入事实，不创建新 Run
- **AND** R 的下一次 attempt/边界读取到该输入

### Requirement: 工具执行 at-least-once

工具结果 SHALL 以 `tool.result` 事件提交。进程在工具执行中死亡时，恢复后该工具 MUST 重新执行；框架 MUST NOT 声称 exactly-once。

取消是显式例外：Run 进入 `canceling/canceled` 后 MUST NOT 开始新的工具调用；未完成的 tool call MUST NOT 被同 Run 的 retry/takeover 或后续新 Run 自动重试；无法记录时以 `run.canceled` 收口，MUST NOT 伪造 `tool.result` 或副作用。

#### Scenario: 工具执行中 SIGKILL
- **WHEN** 工具已开始但结果未提交时进程被 kill，且 Run 无 cancel 状态
- **THEN** 恢复后同一 `toolCallId` 重新执行，最终只提交一条 `tool.result`

#### Scenario: 取消后不重试未完成调用
- **GIVEN** Run R 已被 stop 置 canceling，某 tool call 没有结果事件
- **WHEN** 同 Run 或后续 Run 恢复
- **THEN** 该 tool call 不被自动重新执行
- **AND** R 以 canceled 终态收口，账本不出现伪造结果
