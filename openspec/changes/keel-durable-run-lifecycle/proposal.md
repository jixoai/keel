# Proposal: keel-durable-run-lifecycle

## Why

Keel 目前的执行身份不是一等对象：

- `runs` 是每 `(tenant, session)` 一行的可复用状态投影（状态、cursor、lease、attempts 都写在这一行），同一会话的后续逻辑任务复用同一行；
- `internal/harnessext` 用临时字段袋 `RunScope{TenantID, SessionID, RunID, ...}` 和 session-keyed 的 `RunControl` local map 表示运行身份，PR #516 又在其上堆叠 AttemptID/RunGeneration/Automatic/LatchState/SkipCancel 等业务字段；
- stop/cancel 只有 session scope，没有“停止批次/目标 run 集合”的事务语义；跨进程 attempt 取消返回 `not_wired`；业务层（Desk 事件 supervisor）只能靠 snapshot 重读、时间戳/状态/generation 等启发式判断“哪些是停止前的旧任务”；
- CU 的稳定 `task_id`（`docs/cu-contract.md` §11.7）和逻辑动作幂等台账（§11.8）也缺少持久 Task/Run 身份来源。

PR #516 多轮独立复核持续暴露的“pre/post-latch、retry/requeue/takeover、known/remote attempt、停止后新任务”问题，本质不是事件消费者层的取舍，而是底层 Run/Task 身份与取消协议不支持。继续在 harnessext 补 heuristic 只会不断加字段且跨进程不可靠。

Owner 2026-12-19 指示：提供一个具有通用性的提案，从更高维度提交允许破坏性更新的 PR 给 Keel。本 change 记录 `jixoai/keel#538`；`jixoai/keel#516` 作为 superseded 不合并。

## What Changes

本 change 允许破坏性更新（Alpha 零兼容：不做双写、旧形状兼容层或迁移垫片），把执行生命周期提升为 kernel/store 的一等模型与显式接口：

1. **Run / RunAttempt / Task 一等身份**
   - `Task`：持久逻辑任务身份（`task_id`，供 CU pin / 幂等台账 / 任务面板关联）；同一任务跨 attempt/retry 保持不变。
   - `Run`：一次逻辑执行（`run_id` 不可变、不复用）；创建即绑定 `tenant_id`、`session_id`、`task_id`、`kind`、`parent_run_id`、`root_run_id`、`created_epoch`、状态机；同一会话的后续任务创建新 Run，不覆盖旧 Run 行。
   - `RunAttempt`：一次 worker 执行尝试（不可变 `attempt_id`、`run_id`、owner、lease/fencing epoch）；重试/lease 接管创建新 attempt 但仍是同一 Run/Task。
   - 会话与队列只保存指针/关系（如 `active_run_id`、per-session queue），不再是身份本身。
2. **事务化停止协议（StopBatch / StopEpoch）**
   - per-tenant 单调 `stop_epoch`（持久化，PostgreSQL/SQLite 一致）。
   - `BeginStop(scope)` 在单事务中递增 `stop_epoch`、按不可变 scope/lineage（`root_run_id`/`parent_run_id`/显式目标 run_id）快照选中目标 Run；queued/pending 直接终态化，running 写 durable cancel tombstone（`stop_id`、`epoch`、`reason`、`requested_at`）；返回精确 `stop_id`、`epoch` 与 target `run_id`/`attempt_id` 列表。
   - 事务后新建 Run 的 `created_epoch` 必然晚于该停止批次，天然不属于旧目标；retry/reclaim/lease 不改变 Run 的 `run_id`/`task_id`/`created_epoch`，仍属于旧目标。无需时间戳、generation、automatic/latch/skip 等业务层分类。
3. **取消收敛与租约/工具边界**
   - `kernel.Lease` 携带 `RunID`、`AttemptID`、`TaskID`、`Epoch`；worker 在 lease renew/checkpoint 和副作用工具边界读取 durable cancel/stop fence；跨进程旧 attempt 必须看到并停止，不允许“本进程没有内存 gate 就继续注入”。
   - `RunControl`/取消/子代理/团队接口按精确 `run_id`/`attempt_id` 操作，不再用 session scope 猜测；本地 attempt 仍立即 context cancel，远程 attempt 通过 durable fence 收敛并由后续 commit/lease 拒绝。
   - 工具调用（含 `computer_use`）只能携带当前 `RunIdentity`；stop/cancel 后不得开始新的副作用调用或自动重试旧 run。
4. **显式身份上下文与统一 Tool 注入**
   - 用 typed `RunIdentity` 替换 `RunScope` 临时字段袋；kernel/worker/hooks/subagent/team/tool 上下文统一传递；`OnRunStart/OnRunFinish`、事件、HTTP cancel/stop 响应均带 Run/Attempt 身份。
   - `command.task_id` 从持久化 Task 身份 + app/segment 派生（禁止 session_id/run_id/request_id 冒充），并为逻辑动作幂等台账提供稳定的 `(task_id, operation)` 基础。
5. **API/事件/存储破坏性变更**
   - 新 schema 表（runs/run_attempts/tasks/stop_batches/run_cancels 或等价模型）+ PostgreSQL/SQLite/内存一致性实现；旧 per-session `runs` 行形状不保留兼容层。
   - stop/cancel API 与事件升级为 `stop_id`/`epoch`/`run_id`/`attempt_id`；旧 session-scoped 推断字段、harnessext heuristic（AttemptID/RunGeneration/Automatic/LatchState/SkipCancel/DurableOnly）与 PR #516 sweep 逻辑直接删除。
   - 升级策略：Alpha 零兼容；旧 in-flight 行在升级迁移时明确标记 canceled/failed 并说明需要用户重开任务；不保留双写/旧字段别名/旧语义 fallback。
6. **验收与不变量**
   - 形式化说明并测试：stop 事务后旧 Run 不得再产生新的副作用；新 Run（`created_epoch > stop_epoch` 且不属于目标 lineage）不被误取消；同一 Task 的 retry/takeover 仍被旧 stop 精确取消；子代理/Team lineage 由不可变 root/parent 精确覆盖；多 worker/Postgres/SQLite/kill -9 下收敛；任务身份与幂等 key 跨重试稳定；旧 heuristic 字段全部移除。
   - 非目标：不改 Desk 共享 CU contract 的 v1 字段语义；本 change 只提供 Keel 侧通用身份/取消底座，CU 适配器工具映射在后续任务落地。

## Capabilities

### New Capabilities

- `run-lifecycle`：Run/Task/RunAttempt 一等不可变身份与 lineage、事务化 StopBatch/StopEpoch（Pre/Post 由持久 epoch + run_id 决定）、durable cancel fence 在 worker/lease/工具边界的本地与跨进程收敛、破坏性 stop/cancel API/事件身份字段，以及 Task 身份作为 CU `task_id` 与逻辑动作幂等台账的唯一来源。

### Modified Capabilities

无。Desk 共享 CU contract v1 不变；`command.task_id` 的注入来源在后续适配任务中实现，本 change 先冻结其通用身份来源与不变量。

## Impact

- 破坏性范围：
  - `internal/store` schema（PostgreSQL `schema.sql` + SQLite tenant schema/migrations + mem backend）、`internal/kernel` lease/claim/finish/reclaim、`internal/agent` worker/runner、`internal/harnessext` RunControl/SubagentRunner/hooks/sessions/events、`internal/httpapi` cancel/stop/event payload、`cmd/keel` 装配、`plugins/keel.computer-use` 的 task_id 来源。
  - 直接删除旧 session-keyed `runs` 语义和 harnessext 临时身份字段/sweep 启发式；无兼容 shim。
  - OpenAPI/Web/TUI 事件消费需同步升级为 `stop_id/epoch/run_id/attempt_id`；旧客户端在 Alpha 直接升级。
- 跨仓：Desk 共享 contract 的 v1 API 字段不变；本 change 仅提供 Keel 内部通用底座与 `task_id` 稳定来源，Desk 侧无需同步破坏。
- 迁移：Alpha 零兼容；升级事务将旧非终态 run 行标记为 canceled 并保留事件日志；新任务重新创建 Run/Task。PostgreSQL/SQLite 均提供幂等 schema 初始化/迁移测试。
- 依赖：无新增外部依赖；需要内核 lease/runner/tool boundary 同步改动，禁止半迁移双模型并存。
- 关联：`jixoai/keel#538`；替代 `jixoai/keel#516`；CU 任务身份依据 `jixoai/desk#5` / `docs/cu-contract.md` §11.7/§11.8。
