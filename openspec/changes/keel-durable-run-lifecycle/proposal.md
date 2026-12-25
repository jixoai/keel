# Proposal: keel-durable-run-lifecycle

## Why

Keel 目前的执行身份不是一等对象：

- `runs` 是每 `(tenant, session)` 一行的可复用状态投影（状态、cursor、lease、attempts 都写在这一行），同一会话的后续逻辑任务复用同一行；
- `internal/harnessext` 用临时字段袋 `RunScope{TenantID, SessionID, RunID}` 和 session-keyed 的 `RunControl` local map 表示运行身份；
- stop/cancel 只有 session scope，没有“停止批次/目标 run 集合”的事务语义；跨进程 attempt 取消返回 `not_wired`；业务层（Desk 事件 supervisor）只能靠 snapshot 重读、时间戳/状态/generation 等启发式判断“哪些是停止前的旧任务”；
- CU 的稳定 `task_id`（`docs/cu-contract.md` §11.7）和逻辑动作幂等台账（§11.8）也缺少持久 Task/Run 身份来源。

PR #516（已关闭、未合并）在其自身分支上尝试用 `AttemptID/RunGeneration/Automatic/LatchState/SkipCancel/DurableOnly` 等上层字段与快照重读解决“pre/post-latch、retry/requeue/takeover、known/remote attempt、停止后新任务”；main 从未包含这些字段。本 change 不采用、也不新增这些启发式，而是替换底层的 Run/Task 身份与取消协议；`jixoai/keel#516` 保持 closed/unmerged。

Owner 2026-12-19 指示：提供一个具有通用性的提案，从更高维度提交允许破坏性更新的 PR 给 Keel。本 change 记录 `jixoai/keel#538`。

## What Changes

本 change 允许破坏性更新（Alpha 零兼容：不做双写、旧形状兼容层或迁移垫片），把执行生命周期提升为 kernel/store 的一等模型与显式接口。

### 1. Task 身份：复用 `task_cards`，不新建 `tasks`

- 现有 `internal/durable` 的 `tasks` 表（PK `(tenant_id, session_id, task_id)`）是调度 bookkeeping，**不复用、不建 FK、不建第二个 `tasks`**。
- 逻辑 Task 的唯一身份源是 `task_cards`：Task ↔ card 1:1，Task → Runs 1:N。`sessions.active_task_id` 是 active Task 的 durable 指针；Task 粒度是用户/业务目标，不是每个 turn。child session 使用自己的 card（`parentTaskId` 关联），不继承 parent Task。
- Task 创建/关闭归 `tasklog`（账本 `task.created/closed`）。关闭是终态，关闭不取消正在执行的 Run；取消只由 `BeginStop` 负责。close 后新输入建 successor 卡（`parentTaskId=closed`）并 rotate active，不是 second initial card。
- 新 Task id 由 `tasklog` mint，不再由 `session_id/run_id/request_id` 派生：初始卡用 partial unique `(tenant, session) WHERE origin='session' AND parent_task_id IS NULL` + 账本 key `<session>:init` 幂等；HTTP/tool 幂等创建用 `task_cards.idempotency_key` + payload 字段。`InitialTaskID/IdempotentTaskID` 删除；历史 card id 原样保留为 opaque handle。

### 2. Run / RunAttempt 一等不可变身份与明确粒度

- `Run`：一次被接受的逻辑执行（每个接受的 `user.message`、trigger fire、subagent/team spawn 占位 Run、独立后台 compaction）。`run_id` 不可变、不复用；创建即绑定 `tenant/session/task/kind/parent/root/created_epoch`。`status` 可变，但**不是身份**。
- **Run 与触发输入/事实在同一事务创建**：subagent/team 在 spawn link 事务创建 placeholder Run，第一个输入 Attach 到它，不得再建第二个；其他输入在 kernel `Append` 内创建。guide 能加入 head `pending/running` Run 则不新建，否则按 queue。queue 输入在 head 非终态时（含 placement/spawn queued head）创建 `queued` Run + `session_run_queue`，不得新建 pending 绕过 head；head 为空时创建 pending 并设 `sessions.head_run_id`。
- `RunAttempt`：一次 worker 执行（不可变 `attempt_id`、owner、per-Run 单调 `lease_epoch`）。retry/takeover 新建 attempt，保持同一 `run_id/task_id/lineage/created_epoch`；`run_attempts` partial unique 保证同一 Run 最多一个 active attempt。
- 会话只保存 `head_run_id`（可指向 queued head 的单一指针）、`last_run_id`、`session_run_queue`；同一会话最多一个 `pending|running|canceling`，head 为 queued 时不可 claim。

### 3. 事务化停止：StopEpoch / StopBatch

- per-tenant 持久 `tenant_stop_epochs` 行，provisioning + 迁移 + 每条 Run 创建路径的 idempotent insert 保证存在。
- **PostgreSQL 锁协议**：Run 创建使用 `BeginSessionCreatingRun` 在触发事务内先 `INSERT ... ON CONFLICT DO NOTHING`，再 `SELECT epoch ... FOR SHARE`，然后才锁 session、插入 `created_epoch=E0` 的 Run；非 Run owner commit 不取 epoch。`BeginStop` 用单条 `INSERT ... ON CONFLICT DO UPDATE SET epoch=epoch+1 RETURNING` 取得排他锁和 `E`。创建先 → stop 等待并在提交后看见/选中该 Run；stop 先 → 创建等待并读到 `E`，新 Run `created_epoch>=E`，不在本批目标。目标谓词固定为 `created_epoch < E`；BeginStop 固定 `READ COMMITTED`；有 epoch-before-session 死锁测试。
- **SQLite**：BeginStop 与所有 Run 创建/输入 append 使用 `BEGIN IMMEDIATE`，busy 有界重试；不存在 deferred 读旧 epoch 后升级写锁的窗口。
- **placement admission 移到 claim**：`GatedCommitter` MUST NOT 在 `edge.Commit` 前 `gate.Admit`/预写 Run/queue/slot；native input 直接由 `BeginSessionCreatingRun` 创建 Run，claim 在 tenant placement advisory lock 内执行完整合同（claim worker 必须持有 live placement lease 的 worker/epoch、组状态、租户配额、内存 estimate、组并发；`max_concurrent_runs=0` 为无组上限；estimate 缺失 fail closed），可重试失败入 `queued/placement` + `queue_block_reason`，由 placement reconciler 重试/re-home。
- `BeginStop(request_id, scope)` 是单事务：durable `request_id` 幂等（重放返回同一 `stop_id/epoch/targets`，scope 不同 409）；递增 epoch；按 `run`/`root_run`/`session`/`session_subtree`/`tenant` 解析目标 session 并排序加锁；对 Run 用 `SELECT ... FOR UPDATE` 锁定 scope 内 `queued|pending|running|canceling` 候选（已 canceling 用 no-op update 保留），target = 锁定候选集（不是仅状态变化行、也不是未锁快照）；attempt 同事务 `FOR UPDATE` 处理；写 `run_cancels`（status_before/status_after）与停止事件；返回精确 `run_id/attempt_id/status_before/status_after`。
- **lineage 持久化**：`root_run_id`（全局根）、`parent_run_id`（直接创建者）创建时冻结；spawn 事务把 `spawn_parent_session_id`、`spawn_parent_run_id`、`spawn_root_run_id`、`lineage_root_run_id` 原子持久化到子会话。`session` scope 只含本会话；`session_subtree` 以 `spawn_parent_session_id` 为主边（`spawn_parent_run_id` 辅助）扩展 session 集，再取集合内每个 session 的全部 Run（包含 child 后续 user-turn，不误杀父/兄弟），超限 fail closed；fork 不继承 spawn lineage。
- **canceling 恢复**：无活跃 attempt 或租约过期的 canceling Run 由恢复扫描终态化 `canceled`；仅 active `running|canceling` 且 expired/NULL attempt 置 `abandoned`，已 `abandoned`/historical terminal attempt 保持（terminal fail closed `attempt_terminal`），无 attempt 不改写；写终态事件、按 head 规则晋升/清空、释放 group slot。claim 谓词排除 `canceling` 及任何 `run_cancels`。

### 4. 取消收敛、租约与 Commit/Finish fence

- `kernel.Commit`（owner-scoped）在事务内锁 Run 行并检查 `run_cancels/status`：canceled/canceling 返回 `ErrRunCanceled`，不再只依赖 worker 合作。stop 与 Commit 在 Run 行上线性化。
- `Finish` 是唯一写 `run.finished` 的路径：锁 session→run→attempt，校验 `(attempt_id, lease_epoch)`，按 tombstone/result 定终态（done/failed/pending/canceled）；`run.finished` 只在 Run 终态 `done/failed/canceled` 写，moreInput 或可重试失败的 `pending` 只终态化 attempt，moreInput 成功轮不消耗失败预算；`run.finished` 用 attempt-scoped key，并含 `run_id/attempt_id/task_id`。取消后不重新排同一输入；未完成 tool call 不被新 Run 自动重试。
- `kernel.Lease` 携带 typed `RunIdentity/AttemptIdentity`（task/run/attempt/root/parent/created_epoch/lease_epoch）；无 `Automatic` 或任何 heuristic 字段。
- 本地 lease deadline fail-closed；长工具调用持续续租，租约丢失即停止；takeover 仅在旧 attempt 租约过期时发生并先把旧 attempt 终态化；有副作用的工具使用 attempt-independent `(task_id, logical action)` 幂等键，禁止 attempt-scoped key 作为副作用幂等键。
- `RunControl` 改为按 `attempt_id` 精确注册/取消；本地缺失不谎报 settled，不碰同 session 新 Run。

### 5. API / 事件 / 任务与 CU 身份

- `POST /v1/sessions/{id}/stop`、`POST /v1/runs/{id}/stop`、`POST /v1/tenants/{id}/stop`：请求必带 `requestId`；每个路由只接受固定 scope（session 路由 `session|session_subtree`、run 路由 `run|root_run`、tenant 路由 `tenant`），不匹配 400 `scope_route_mismatch`；响应带 `stop_id/epoch/targets`；全部终态 200，仍有非终态 202 + `cancelWaitMs`；绝不把未停止目标报成 200。重放返回同一 stop 身份，`statusBefore/statusAfter` 保持历史、`status/terminal` 按当前重读。旧 session cancel 删除，subagent cancel 映射 child `session_subtree`；open decisions 按 target run/attempt 取消，不做 session-wide 误杀。
- 新增 `run.cancel_requested`（running 目标，dedupe `stop-run:<stop_id>:<run_id>`）与 `run.canceled`（任何目标终态，dedupe `run-canceled:<run_id>`）；两者 payload 带 `run_id/task_id/status_before/status_after`，有 attempt 时带 `attempt_id`（queued/pending/recovery/spawn/migration 不伪造），stop 触发时再带 `stop_id/epoch/scope_kind/scope_id`，写目标 session 账本，SSE 正常回放，无合成事件。admission 不可调度另写 run-scoped `run.admission_failed`（无 attempt，outcome=`admission_unschedulable`），`run.finished` 仍只由 Finish 以 attempt key 写；migration done/failed 是 status-only import。
- `RunIdentity` 统一传给 tools/hooks/subagent/team/plugin context；审计所有原 `scope.RunID` 使用：approve/notify 用 RunID（跨 attempt 收敛），`run.finished` 用 AttemptID。
- CU：durable `TaskID` MUST 胜出，模型只提供 app segment；缺失 segment 或缺失 durable Task 都 fail closed `task_id_required`；组合 id >128 fail closed；模型传完整/冲突 `task_id` 返回 `task_id_conflict`；`DESK_CU_TASK_ID` 只在显式单任务部署使用。新增 `cu_action_ledger`（task_id + logical_action_id → idempotency_key/state/owner lease/fingerprint/result_payload/failure_payload/resend_count）支撑 E_TIMEOUT/断连/崩溃恢复；带 key 时先按 `(tenant,key)` 复用旧行/动作，新 tool-call id + 旧 key 不生成第二个 key。执行中续 owner lease，所有状态转换按 `(owner, owner_epoch)` CAS；live prepared/dispatched 返回 `in_progress` 且不派发，succeeded 返回持久化结果，failed 返回持久化失败，unknown 仅在 `resend_count=0` 时同 key 重发一次，之后返回 `action_unresolved`。

### 6. 迁移、投影与保留

- `runs` 旧 per-session 形状 rename 后迁移到新 Run/Attempt/Queue：旧 done/failed 保留；旧 pending/running/queued 标记 canceled 并要求重开；复制 cursor/read_watermark/pending_input/group/queue/loadout；补齐 task card 时优先复用 session 已有卡（含 legacy child card），无卡才建 initial，禁第二张 initial；legacy open decisions 无 `run_id` 一律关闭 expired 并审计；迁移 canceled 行的 `run.canceled` 带 `statusBefore=legacy.status`/`statusAfter=canceled`；更新 `sessions.head_run_id/last_run_id/active_task_id`；PG/SQLite 都有幂等迁移测试。
- 会话列表从 `LEFT JOIN runs` 一行一 session 改为 `head_run_id`/`last_run_id` 两个 left join；旧 interrupted session 显示 canceled，不重复、不悬空。
- 新表注册 RLS/readiness/SQLite tenant guard；状态 CHECK/partial unique/attempt 状态词汇统一；终态 Run/Attempt/run_cancels 默认保留 90 天，非终态永不清理；引用保护排除候选自身，其它未清理 Run（含审计窗口内终态）的 `parent_run_id/root_run_id` 引用或保留 batch 使整簇（queue/attempts/cancels）跳过；空 stop batch 至少保留 `max(stopReplayWindow,24h)`；Task 账本/CU 台账按自身保留策略，run/attempt 指针仅历史审计。

## Capabilities

### New Capabilities

- `run-lifecycle`：Task（复用 task_cards）/Run/RunAttempt 一等不可变身份、明确 Run 粒度与 session queue、事务化 StopBatch/StopEpoch 锁协议、canceling/lease 恢复、Commit/Finish durable fence、stop/cancel API 与事件、Task/CU 身份与逻辑动作幂等台账。

### Modified Capabilities

- `agent-execution`：`持久 run 与租约`、`同一会话串行`、`工具执行 at-least-once` 改为 Run/Attempt/Queue 模型；取消的 Run 不自动重试未完成工具调用。delta：`specs/agent-execution/spec.md`。
- `harness-core`：`会话归属是 lease，不是静态绑定` 明确 placement lease 与 run attempt lease 分离；`组并发槽位与用户配额` 改为按 `pending/running/canceling` 计数、queued 不占槽、cancel 终态释放。delta：`specs/harness-core/spec.md`。
- `supervision`：`自动恢复是默认行为` 改为同一 Run/Task 新 Attempt 恢复；新增 `取消状态不参与自动恢复`：canceled 永不恢复、canceling 收敛 canceled（无活 attempt 时终态化并释放槽位）、带 `run_cancels` 不启动新 Attempt、`queued` 只等 promotion。delta：`specs/supervision/spec.md`。

## Impact

- 破坏性范围：
  - schema：替换 `runs` 形状；新增 `run_attempts`、`session_run_queue`、`tenant_stop_epochs`、`stop_batches`、`run_cancels`、`cu_action_ledger`；`task_cards`/`sessions`/`runs` 新列与索引；PostgreSQL `schema.sql` + SQLite tenant schema/migrations + mem backend。
  - Go：`kernel.Lease`/`CommitRequest`/`FinishRequest`、`RunControl`、`SubagentRunner`、`RunScope`、`store.Run`、事件结构、worker/runner/hooks/subagent/team/plugin context 全部同 PR 更新；无 deprecated wrapper。
  - API/事件：stop/cancel 路由、响应、SSE payload 升级；旧客户端 Alpha 升级。
  - 迁移：旧 done/failed 保留；旧 pending/running/queued 标记 canceled 并要求重开；不迁移半途 Run；PG/SQLite 幂等迁移与旧 session 列表测试。
  - 运维：新表加入 RLS/readiness/guard；保留 90 天清理任务。
- 跨仓：Desk 共享 CU contract v1 wire 字段不变；本 change 只改 Keel 侧注入优先级与台账，Desk 侧无需同步破坏。`jixoai/keel#538` 追踪；`jixoai/keel#516` 保持 superseded/closed。
- 依赖：无新增外部依赖；禁止半迁移双模型并存。
